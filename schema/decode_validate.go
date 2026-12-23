package schema

import (
	"errors"
	"reflect"
)

// This file is the Validate hook of the decoder (P1-06): the counterpart of
// pydantic's model_validator(mode="after") and AfterValidator. Validate is called
// on a value that has been decoded and has passed its constraints, and only then:
// if any error was recorded for the value or anything inside it, the method is not
// called (an after validator runs on success only).
//
// What the method returns becomes validation errors the way pydantic's function
// validators convert the exceptions of an after validator (function.rs
// convert_err):
//
//   - *ValidationError (pydantic: a ValidationError raised inside the validator):
//     its errors, with their own types, messages, inputs and ctx, located below the
//     value (the loc of the value, then the error's own loc);
//   - *CustomError (PydanticCustomError): one error with the custom type and the
//     message rendered from its ctx, input the input of the value;
//   - any other error (ValueError): value_error "Value error, <text>" whose
//     ctx.error is the error itself, input the input of the value.
//
// The location is that of the value: for a model (struct) the model's own path (in
// FastAPI ("body",), or ("body", "item") for an embedded body parameter), not
// a field's. The input is the input the value was decoded from (pydantic: the dict
// of a model).
//
// An error that wraps one of these (fmt.Errorf("...: %w", err)) is read as the
// error it wraps, as errors.As finds it. A joined error (errors.Join, or fmt.Errorf
// with several %w) is read as several: each one of them becomes errors in order,
// which is how a validator reports more than one problem. Python has no equivalent;
// the order is the order of the joined errors.
//
// A panic in Validate is not recovered: pydantic lets an exception that is not a
// ValueError or an AssertionError propagate out of validation, and so does the
// decoder. The panic reaches the server's panic recovery, which answers 500.

// runValidate calls the Validate method of the decoded value, if there is one.
func (d *decoder) runValidate(st *decState, dst reflect.Value, in any) {
	runValidateHook(st, dst, in)
}

// runValidateHook calls dst.Addr().Validate() when dst's type has one and records
// the errors. A value that is not addressable is not validated.
func runValidateHook(st *decState, dst reflect.Value, in any) {
	if !dst.CanAddr() {
		return
	}
	v, ok := dst.Addr().Interface().(Validator)
	if !ok {
		return
	}
	if err := v.Validate(); err != nil {
		st.addValidateError(err, in)
	}
}

// addValidateError records the errors a Validate method returned.
func (st *decState) addValidateError(err error, in any) {
	var leaves []error
	flattenJoined(err, &leaves, 0)
	for _, e := range leaves {
		var ve *ValidationError
		var ce *CustomError
		switch {
		case errors.As(e, &ve) && ve != nil && len(ve.details) > 0:
			for _, d := range ve.details {
				d.Loc = append(st.loc(), d.Loc...)
				st.errs = append(st.errs, d)
			}
		case errors.As(e, &ce) && ce != nil:
			var ctx map[string]any
			if len(ce.Ctx) > 0 {
				ctx = ce.Ctx
			}
			st.errs = append(st.errs, ErrorDetail{Type: ce.Type, Loc: st.loc(), Msg: ce.Error(), Input: in, Ctx: ctx})
		default:
			st.add("value_error", in, "error", e)
		}
	}
}

// maxJoinDepth bounds the walk through joined errors (a cyclic Unwrap would never end).
const maxJoinDepth = 32

// flattenJoined lists the leaves of a tree of joined errors, in order.
func flattenJoined(err error, out *[]error, depth int) {
	if j, ok := err.(interface{ Unwrap() []error }); ok && depth < maxJoinDepth {
		for _, e := range j.Unwrap() {
			if e != nil {
				flattenJoined(e, out, depth+1)
			}
		}
		return
	}
	*out = append(*out, err)
}
