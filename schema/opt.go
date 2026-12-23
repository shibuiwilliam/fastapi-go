package schema

// Opt is a three-state field: unset, null or a value. It is the Go counterpart
// of a pydantic field whose "set" status matters (model_fields_set,
// exclude_unset) and of PATCH-style partial updates.
//
// Opt implements IsZero (true when unset), so `json:"name,omitzero"` omits an
// unset field. In JSON Schema an Opt[T] field is documented like *T.
type Opt[T any] struct {
	value T
	state optState
}

type optState uint8

const (
	optUnset optState = iota
	optNull
	optValue
)

// Some returns a set, non-null Opt.
func Some[T any](v T) Opt[T] { return Opt[T]{value: v, state: optValue} }

// Null returns a set Opt holding null.
func Null[T any]() Opt[T] { return Opt[T]{state: optNull} }

// IsSet reports whether the field was present (null or a value).
func (o Opt[T]) IsSet() bool { return o.state != optUnset }

// IsNull reports whether the field was present and null.
func (o Opt[T]) IsNull() bool { return o.state == optNull }

// Get returns the value and true when the field holds a non-null value.
func (o Opt[T]) Get() (T, bool) { return o.value, o.state == optValue }

// IsZero reports whether the field is unset (for the omitzero json option).
func (o Opt[T]) IsZero() bool { return o.state == optUnset }

// MarshalJSON implements json.Marshaler.
func (o Opt[T]) MarshalJSON() ([]byte, error) { panic(notImplemented) }

// UnmarshalJSON implements json.Unmarshaler.
func (o *Opt[T]) UnmarshalJSON(data []byte) error { panic(notImplemented) }
