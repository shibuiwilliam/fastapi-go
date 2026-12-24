package schema

import (
	"reflect"
)

// CheckValue checks a Go value of the type t describes against the declarations of
// that one node, and nothing else: the constraint tags (gt, ge, lt, le, multiple_of,
// min_length, max_length, pattern), the members of an `enum` tag (pydantic: Literal)
// and the membership of an Enum type. It does not look into a struct, a slice, an
// array or a map (the caller walks the value and calls CheckValue for each node,
// which is what a codec that reads the values from another format does), and it
// does not call Validate (see CallHook). It returns the errors in pydantic's order
// (at most one: the first violation), with Loc starting with loc, or nil.
//
// The error types, messages and ctx are those the Decoder reports for the same input:
// greater_than, string_too_short, string_pattern_mismatch ... for the constraint tags,
// literal_error for an `enum` tag and enum for an Enum type. v may be a pointer or an
// Opt, as in ValidateValue: a nil pointer and an Opt that is unset or null pass.
//
// input is what the errors report as their input: the raw value v was converted from
// (pydantic reports the input and not the converted value). When it is nil the Go
// value is used; for an `enum` tag and an Enum type it is the canonical value that a
// decoder would have seen in JSON (a string, an int64, a uint64, a float64 or a bool)
// and not the named Go type.
//
// Its counterpart in FastAPI is the validation that pydantic does on the
// constrained and Literal / Enum schemas of one field; ValidateValue is CheckValue
// followed by the Validate hooks for a whole value.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) CheckValue(v reflect.Value, input any, loc Loc) []ErrorDetail {
	node, nv, ok := unwrapValue(t, v)
	if !ok {
		return nil
	}
	var e *ErrorDetail
	switch {
	case node.Literal != nil:
		e = node.checkLiteralValue(nv, input)
	case node.Kind == KindEnum && node.Enum != nil:
		e = node.checkEnumValue(nv, input)
	case node.cons != nil:
		if e = node.cons.checkValue(nv, input); e != nil {
			e.setInput(inputOrValue(input, nv))
		}
	}
	if e == nil {
		return nil
	}
	return []ErrorDetail{withLoc(loc, *e)}
}

// CallHook calls the Validate method of the type t on v and returns its errors as the
// decoder does (see Validator: a *ValidationError, a *CustomError or any other error
// as value_error), with Loc starting with loc, or nil. Only the method of the type
// itself runs: not those of its members, elements or values (the caller walks the
// value, and calls CallHook for a node after the nodes inside it passed, which is the
// order of pydantic's after validators), and no constraint is checked (see
// CheckValue). v may be a pointer or an Opt, as in ValidateValue; a nil pointer and an
// Opt that is unset or null pass. A type without a Validate method passes.
//
// input is what the errors report as their input; the Go value when it is nil. A
// panic in Validate is not recovered, as in the decoder.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) CallHook(v reflect.Value, input any, loc Loc) []ErrorDetail {
	node, nv, ok := unwrapValue(t, v)
	if !ok || !node.Hooks.Validate {
		return nil
	}
	st := decState{prefix: loc}
	runValidateHook(&st, addrOf(nv), orValueInput(input))
	return st.errs
}

// canonicalValue is the value as a decoder sees it in JSON: a string, an int64, a
// uint64, a float64 or a bool. ok is false for any other kind.
func canonicalValue(v reflect.Value) (any, bool) {
	switch v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Bool:
		return v.Bool(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint(), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	}
	return nil, false
}

// sameMember reports whether the canonical value c equals the member m of a Literal or
// an Enum. An int64 and a uint64 are compared by value.
func sameMember(c, m any) bool {
	switch x := c.(type) {
	case int64:
		switch y := m.(type) {
		case int64:
			return x == y
		case uint64:
			return x >= 0 && uint64(x) == y
		}
	case uint64:
		switch y := m.(type) {
		case uint64:
			return x == y
		case int64:
			return y >= 0 && uint64(y) == x
		}
	case float64:
		y, ok := m.(float64)
		return ok && x == y
	case string:
		y, ok := m.(string)
		return ok && x == y
	case bool:
		y, ok := m.(bool)
		return ok && x == y
	}
	return false
}

func memberOf(c any, members []any) bool {
	for _, m := range members {
		if sameMember(c, m) {
			return true
		}
	}
	return false
}

// checkLiteralValue is the membership check of an `enum` tag on a stored value.
func (t *Type) checkLiteralValue(v reflect.Value, input any) *ErrorDetail {
	c, ok := canonicalValue(v)
	if ok && memberOf(c, t.Literal) {
		return nil
	}
	if input == nil {
		input = c
	}
	return errDetail("literal_error", input, "expected", expectedRepr(t.Literal))
}

// checkEnumValue is the membership check of an Enum type on a stored value.
func (t *Type) checkEnumValue(v reflect.Value, input any) *ErrorDetail {
	c, ok := canonicalValue(v)
	if ok {
		for _, m := range t.Enum.Values {
			if sameMember(c, m.Value) {
				return nil
			}
		}
	}
	if input == nil {
		input = c
	}
	vals := make([]any, len(t.Enum.Values))
	for i, m := range t.Enum.Values {
		vals[i] = m.Value
	}
	return errDetail("enum", input, "expected", expectedRepr(vals))
}
