package schema

import (
	"bytes"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// Opt is a three-state field: unset, null or a value. It is the Go counterpart
// of a pydantic field whose "set" status matters (model_fields_set,
// exclude_unset) and of PATCH-style partial updates.
//
// Opt implements IsZero (true when unset), so `json:"name,omitzero"` omits an
// unset field. In JSON Schema an Opt[T] field is documented like *T.
//
// A member with a `default` tag that the input omits is "defaulted": it holds the
// default (Get returns it) but is not set (IsSet is false), as in pydantic where
// a default is not part of model_fields_set. schema.ExcludeUnset leaves it out,
// schema.FieldsSet does not list it and schema.ApplyPatch does not copy it.
//
// A member with a non-null `default` tag is T, not T | None (pydantic: `tax: float
// = 10.5`): the input cannot give it null (unless T itself takes null, as any and
// *T do), and when the member is unset the serializer writes the default, so a
// value built by hand (Item{Name: Some("x")}) dumps like pydantic's Item(name="x").
// default:"null" on an Opt (or a pointer) is null, `x: T | None = None`.
//
// Pitfalls of the defaulted state: IsSet is false but Get returns the default
// with ok == true, and IsZero is false. A defaulted Opt[float64] is not == (or
// reflect.DeepEqual) to Some(10.5), since the states differ. A defaulted value
// that goes through encoding/json and back is set (JSON cannot tell). Compare
// with Get, not with ==.
type Opt[T any] struct {
	value T
	state optState
}

type optState uint8

const (
	optUnset optState = iota
	optNull
	optValue
	optDefault // not set by the input, but holding the default value
)

// Some returns a set, non-null Opt.
func Some[T any](v T) Opt[T] { return Opt[T]{value: v, state: optValue} }

// Null returns a set Opt holding null.
func Null[T any]() Opt[T] { return Opt[T]{state: optNull} }

// IsSet reports whether the field was present (null or a value). A member that
// holds only its default is not set.
func (o Opt[T]) IsSet() bool { return o.state == optNull || o.state == optValue }

// IsNull reports whether the field was present and null.
func (o Opt[T]) IsNull() bool { return o.state == optNull }

// Get returns the value and true when the field holds a non-null value (also a
// default that the input did not set).
func (o Opt[T]) Get() (T, bool) { return o.value, o.hasValue() }

func (o Opt[T]) hasValue() bool { return o.state == optValue || o.state == optDefault }

// IsZero reports whether the field is unset and has no default (for the omitzero
// json option).
func (o Opt[T]) IsZero() bool { return o.state == optUnset }

// MarshalJSON implements json.Marshaler: null when unset or null, else the JSON
// of the value. encoding/json (and any code that marshals an Opt directly) thus
// sees the same output as the schema serializer, which handles Opt itself. An
// unset field is only omitted by `omitzero` (or schema.ExcludeUnset).
func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if !o.hasValue() {
		return []byte("null"), nil
	}
	return jsonx.Marshal(o.value)
}

// UnmarshalJSON implements json.Unmarshaler: null makes the Opt null, anything
// else a value decoded into T with encoding/json. A field that is absent from the
// JSON is never visited, so it stays unset. (The schema decoder handles Opt itself
// and does not call this.)
func (o *Opt[T]) UnmarshalJSON(data []byte) error {
	if string(bytes.TrimSpace(data)) == "null" {
		o.optSetState(optNull)
		return nil
	}
	var v T
	if err := jsonx.Unmarshal(data, &v); err != nil {
		return err
	}
	o.value, o.state = v, optValue
	return nil
}

// optAccessor lets the decoder and the serializer read and write an Opt[T]
// through reflection, which cannot reach its unexported fields. Use optAccess to
// get one from an addressable reflect.Value of an Opt type.
type optAccessor interface {
	// optStateOf returns whether the field is unset, null or holds a value.
	optStateOf() optState
	// optSetState sets the state; optUnset and optNull also zero the value.
	optSetState(s optState)
	// optHasValue reports whether the field holds a value (set or defaulted).
	optHasValue() bool
	// optMarkDefault turns a field that was just filled from a default into the
	// "defaulted" state; a default null leaves the field unset.
	optMarkDefault()
	// optValuePtr returns a *T pointing at the stored value, for decoding into
	// it or reading from it. The state must be set to optValue by the caller.
	optValuePtr() any
}

func (o *Opt[T]) optStateOf() optState { return o.state }

func (o *Opt[T]) optSetState(s optState) {
	o.state = s
	if s != optValue {
		var zero T
		o.value = zero
	}
}

func (o *Opt[T]) optHasValue() bool { return o.hasValue() }

func (o *Opt[T]) optMarkDefault() {
	switch o.state {
	case optValue:
		o.state = optDefault
	case optNull:
		o.optSetState(optUnset)
	}
}

func (o *Opt[T]) optValuePtr() any { return &o.value }

// optAccess returns the accessor of v, an addressable value of type Opt[T].
func optAccess(v reflect.Value) (optAccessor, bool) {
	if !v.CanAddr() {
		return nil, false
	}
	a, ok := v.Addr().Interface().(optAccessor)
	return a, ok
}
