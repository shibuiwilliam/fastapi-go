package schema

import (
	"reflect"
	"sync"
)

// Validator is implemented by models and named types that validate themselves
// after decoding (pydantic: model_validator(mode="after") and AfterValidator).
// A plain error becomes a value_error ("Value error, <msg>"); a *CustomError
// keeps its type and message; a *ValidationError is merged with its locations
// made relative to the field.
type Validator interface {
	Validate() error
}

// Enum is implemented by named types that behave like a Python Enum: invalid
// input is reported as an "enum" error and the type is placed in $defs. The
// values must have the type's underlying kind (string, integer or float). Use
// the enum tag instead for Literal-like inline choices (decision D-027 D2).
type Enum interface {
	EnumValues() []any
}

// Mode selects the validation or the serialization JSON Schema (pydantic:
// JsonSchemaMode).
type Mode int

// JSON Schema modes.
const (
	ModeValidation Mode = iota
	ModeSerialization
)

// DumpOption configures serialization (pydantic: model_dump arguments).
type DumpOption interface{ applyDump(c *dumpConfig) }

type dumpConfig struct {
	excludeUnset    bool
	excludeDefaults bool
	excludeNone     bool
	include         []string
	exclude         []string

	// Serializer settings added by P1-08 (see encode_options.go).
	noAlias bool          // ByAlias(false)
	pyFloat bool          // PythonFloats()
	pre     *DumpSettings // precompiled include / exclude, valid while the lists are unchanged
}

type dumpOption func(c *dumpConfig)

func (o dumpOption) applyDump(c *dumpConfig) { o(c) }

// ExcludeUnset omits Opt fields that are unset (pydantic: exclude_unset=True).
func ExcludeUnset() DumpOption { return dumpOption(func(c *dumpConfig) { c.excludeUnset = true }) }

// ExcludeDefaults omits fields equal to their default (pydantic:
// exclude_defaults=True).
func ExcludeDefaults() DumpOption {
	return dumpOption(func(c *dumpConfig) { c.excludeDefaults = true })
}

// ExcludeNone omits null fields (pydantic: exclude_none=True).
func ExcludeNone() DumpOption { return dumpOption(func(c *dumpConfig) { c.excludeNone = true }) }

// Include keeps only the given dotted JSON field paths (pydantic: include=).
func Include(fields ...string) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.include = append(c.include, fields...) })
}

// Exclude drops the given dotted JSON field paths (pydantic: exclude=).
func Exclude(fields ...string) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.exclude = append(c.exclude, fields...) })
}

// TypeAdapter validates, serializes and describes values of T (pydantic:
// TypeAdapter). It is compiled once and safe for concurrent use.
type TypeAdapter[T any] struct {
	t   *Type
	dec *Decoder

	encOnce sync.Once
	enc     *Encoder[T]
	encErr  error
}

// NewTypeAdapter compiles T and builds its decoder. It reports malformed tags,
// unsupported types and defaults that do not validate. The serializer is built on
// first use, so a type that can be validated but not serialized is not rejected here.
func NewTypeAdapter[T any]() (*TypeAdapter[T], error) {
	t, err := Compile(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	dec, err := t.Decoder()
	if err != nil {
		return nil, err
	}
	return &TypeAdapter[T]{t: t, dec: dec}, nil
}

// Validate validates a Go value decoded from JSON or built from request data
// (pydantic: validate_python, lax mode, from_attributes=True). input is a value
// tree: nil, bool, string, int64 or *big.Int, float64, []any, map[string]any or
// *jsonx.Object; other Go numbers, typed slices and maps with string keys are
// converted. The error is a *ValidationError holding every error found.
func (a *TypeAdapter[T]) Validate(input any) (T, error) {
	var out T
	if errs := a.dec.Decode(reflect.ValueOf(&out).Elem(), input, nil); len(errs) > 0 {
		var zero T
		return zero, NewValidationError(errs...)
	}
	return out, nil
}

// ValidateJSON parses and validates JSON the way FastAPI validates a body:
// json.loads, then validate_python. Malformed JSON is a *ValidationError with one
// json_invalid error (loc is the character position, see ParseJSON); input that
// json.loads rejects in another way is a *JSONParseError. (pydantic's own
// validate_json reports parse errors differently; FastAPI does not use it.)
func (a *TypeAdapter[T]) ValidateJSON(data []byte) (T, error) {
	v, err := ParseJSON(data)
	if err != nil {
		var zero T
		return zero, err
	}
	return a.Validate(v)
}

// DumpJSON serializes v (pydantic: dump_json), with the Encoder of T.
func (a *TypeAdapter[T]) DumpJSON(v T, opts ...DumpOption) ([]byte, error) {
	a.encOnce.Do(func() { a.enc, a.encErr = NewEncoder[T]() })
	if a.encErr != nil {
		return nil, a.encErr
	}
	return a.enc.Dump(v, opts...)
}

// JSONSchema returns the JSON Schema of T as ordered JSON (pydantic:
// json_schema).
func (a *TypeAdapter[T]) JSONSchema(mode Mode) ([]byte, error) { panic(notImplemented) }
