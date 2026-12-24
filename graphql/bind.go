package graphql

import (
	"context"
	"fmt"
	"iter"
	"reflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// resolverImpl implements exec.Resolver: it binds the coerced arguments of a
// field to the resolver's input struct and runs the typed call.

var _ exec.Resolver = (*resolverImpl)(nil)

// boundArg is the compiled binding of one argument.
type boundArg struct {
	name     string
	index    []int
	required bool
	upload   bool
	dec      *schema.Decoder
	// setDefault stores the default tag of an argument that was not given.
	setDefault func(dst reflect.Value)
}

// Prepare compiles the decoders of the arguments (once).
func (r *resolverImpl) Prepare() error {
	r.prep.Do(func() { r.prepErr = r.prepare() })
	return r.prepErr
}

func (r *resolverImpl) prepare() error {
	r.bound = make([]boundArg, 0, len(r.args))
	for i := range r.args {
		a := &r.args[i]
		ba := boundArg{name: a.spec.Name, index: a.index, required: a.spec.Required}
		if a.source == reflectx.SourceFile || isUploadType(a.spec.Type) {
			ba.upload = true
			r.bound = append(r.bound, ba)
			continue
		}
		var typ *schema.Type
		if a.field != nil {
			typ = a.field.Type
		} else {
			t, err := schema.Compile(a.spec.Type)
			if err != nil {
				return fmt.Errorf("argument %s: %w", a.spec.Name, err)
			}
			typ = t
		}
		dec, err := typ.Decoder()
		if err != nil {
			return fmt.Errorf("argument %s: %w", a.spec.Name, err)
		}
		ba.dec = dec
		if a.spec.Default != nil {
			set, err := defaultSetter(typ, dec, *a.spec.Default)
			if err != nil {
				return fmt.Errorf("argument %s: %w", a.spec.Name, err)
			}
			ba.setDefault = set
		}
		r.bound = append(r.bound, ba)
	}
	return nil
}

// isUploadType reports whether t is *UploadFile or a slice of them.
func isUploadType(t reflect.Type) bool {
	uf := reflect.TypeFor[fastapi.UploadFile]()
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	return t == uf
}

// NeedsSolve reports that the input has more than arguments.
func (r *resolverImpl) NeedsSolve() bool { return r.needsSolve }

// SrcType is the struct the resolver belongs to; nil for a root field.
func (r *resolverImpl) SrcType() reflect.Type { return r.src }

// NewIn returns a pointer to a zero input struct.
func (r *resolverImpl) NewIn() reflect.Value { return reflect.New(r.in) }

// Call runs the resolver.
func (r *resolverImpl) Call(ctx context.Context, src, in any) (any, error) {
	return r.call(ctx, src, in)
}

// Stream starts the event iterator of a subscription root field (exec.Streamer).
func (r *resolverImpl) Stream(ctx context.Context, in any) (iter.Seq2[any, error], error) {
	if r.stream == nil {
		return nil, fmt.Errorf("graphql: this field is not a subscription")
	}
	return r.stream(ctx, in)
}

var _ exec.Streamer = (*resolverImpl)(nil)

// Bind decodes the arguments into the input struct, the second stage of
// docs/design/graphql.md 8.4.4: the REST decoder checks constraints, the
// Validate hooks and the format of custom scalars, and applies the defaults.
func (r *resolverImpl) Bind(in reflect.Value, args map[string]any) []schema.ErrorDetail {
	var errs []schema.ErrorDetail
	for i := range r.bound {
		ba := &r.bound[i]
		rf := reflectx.Field{Index: ba.index}
		dst, ok := rf.Value(in, true)
		if !ok {
			continue
		}
		loc := schema.Loc{"args", ba.name}
		val, given := args[ba.name]
		switch {
		case !given:
			if ba.required {
				e := schema.NewErrorDetail("missing", nil, nil)
				e.Loc = loc
				errs = append(errs, e)
			} else if ba.setDefault != nil {
				ba.setDefault(dst)
			}
		case ba.upload:
			if val == nil && ba.required {
				// REST never gives a nil required file: an explicit null is as missing as
				// an absent argument (the argument is typed Upload, nullable, because a
				// Go *UploadFile cannot say otherwise).
				e := schema.NewErrorDetail("missing", nil, nil)
				e.Loc = loc
				errs = append(errs, e)
				continue
			}
			if e, bad := bindUpload(dst, val, loc); bad {
				errs = append(errs, e)
			}
		default:
			errs = append(errs, ba.dec.Decode(dst, val, loc)...)
		}
	}
	return errs
}

// bindUpload stores an uploaded file (put there by the transport) in dst.
func bindUpload(dst reflect.Value, val any, loc schema.Loc) (schema.ErrorDetail, bool) {
	if val == nil {
		return schema.ErrorDetail{}, false
	}
	rv := reflect.ValueOf(val)
	if rv.Type().AssignableTo(dst.Type()) {
		dst.Set(rv)
		return schema.ErrorDetail{}, false
	}
	if list, ok := val.([]any); ok && dst.Kind() == reflect.Slice {
		out := reflect.MakeSlice(dst.Type(), 0, len(list))
		for _, item := range list {
			iv := reflect.ValueOf(item)
			if !iv.IsValid() || !iv.Type().AssignableTo(dst.Type().Elem()) {
				return uploadError(loc, val), true
			}
			out = reflect.Append(out, iv)
		}
		dst.Set(out)
		return schema.ErrorDetail{}, false
	}
	return uploadError(loc, val), true
}

func uploadError(loc schema.Loc, input any) schema.ErrorDetail {
	return schema.ErrorDetail{Type: "value_error", Loc: loc, Msg: "Value error, expected an uploaded file", Input: input}
}

// compositeDefault reports whether the default tag of t is JSON (the rule of the
// REST parameters: slices, arrays, maps, structs and any, and a numeric or boolean
// Literal).
func compositeDefault(t *schema.Type) bool {
	t = stripNullable(t)
	if t.Literal != nil {
		return t.Kind != schema.KindString
	}
	switch t.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindSet, schema.KindMap, schema.KindStruct, schema.KindAny:
		return true
	}
	return false
}

func stripNullable(t *schema.Type) *schema.Type {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	return t
}

// defaultSetter returns the function that stores the default tag text in a
// destination of type t, like the REST parameters do: the default is not
// validated, a scalar is only converted, and a composite default is decoded from
// its JSON afresh for each use.
func defaultSetter(t *schema.Type, dec *schema.Decoder, text string) (func(reflect.Value), error) {
	if compositeDefault(t) {
		tree, err := schema.ParseJSON([]byte(text))
		if err != nil {
			return nil, fmt.Errorf("default %q is not valid JSON: %v", text, err)
		}
		if errs := dec.Decode(reflect.New(t.GoType).Elem(), tree, nil); len(errs) > 0 {
			return nil, fmt.Errorf("default %q is not a valid value: %s", text, schema.NewValidationError(errs...))
		}
		return func(dst reflect.Value) { dec.Decode(dst, tree, nil) }, nil
	}
	if e := t.SetFromStringUnchecked(reflect.New(t.GoType).Elem(), text); e != nil {
		return nil, fmt.Errorf("default %q is not a valid value: %s", text, e.Msg)
	}
	return func(dst reflect.Value) { t.SetFromStringUnchecked(dst, text) }, nil
}
