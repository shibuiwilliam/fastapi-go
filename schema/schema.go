package schema

import (
	"reflect"
	"sync"
)

// Validator is implemented by models and named types that validate themselves
// after decoding (pydantic: model_validator(mode="after") and AfterValidator).
// The method may have a value or a pointer receiver. It is called on a decoded
// value that has passed its constraint tags, and only if no error was found in the
// value or anything inside it. What it returns becomes validation errors, located
// at the path of the value (for a model, the model's own path, as pydantic reports
// an after validator):
//
//   - a plain error is a value_error, "Value error, <msg>", whose ctx.error is the
//     error (pydantic: a ValueError);
//   - a *CustomError keeps its type, message and ctx (PydanticCustomError);
//   - a *ValidationError contributes its errors, each located below the value
//     (a ValidationError raised inside the validator);
//   - errors.Join (or fmt.Errorf with several %w) reports each of its errors in
//     order; an error that wraps one of the above is read as the error it wraps.
//
// The input of the errors it creates is the input the value was decoded from. A
// panic in Validate is not recovered (pydantic lets exceptions other than
// ValueError and AssertionError propagate); the server's recovery answers 500.
// A default value is not validated. See decode_validate.go.
type Validator interface {
	Validate() error
}

// JSONSchemaer is implemented by a type that provides its own JSON Schema, which
// replaces the one generated from its structure (pydantic: a
// __get_pydantic_json_schema__ that does not call the handler, or WithJsonSchema).
// The schema generator (JSONSchema, SchemaGenerator) calls it on a zero value of the
// type, for the given mode, and uses the returned object as the schema of the type,
// with the title, description, default and the other keywords of a field added
// around it as for any other type; for a struct or an Enum it is the body of the
// definition. The map is a JSON Schema object (nested values are map[string]any,
// *Object, []any, strings, numbers and bools). The method may have a value or a
// pointer receiver and must not depend on the value's fields.
//
// Key order: a Go map has none. pydantic's generator sorts the keys of every object
// at the end (GenerateJsonSchema.sort: alphabetical, except under "properties" and
// "default", which keep their order), and the generator here does the same, so the
// order of the keys of a returned map never matters except below those two keys. A
// map's own keys are sorted. To give "properties" (or "default") an order, return
// an *Object (NewObject) as its value:
//
//	return map[string]any{
//		"type": "object",
//		"properties": schema.NewObject(
//			schema.Member{Key: "z", Value: map[string]any{"type": "integer"}},
//			schema.Member{Key: "a", Value: map[string]any{"type": "string"}},
//		),
//	}
//
// The result is exactly what pydantic gives for a dict with that "properties".
// Values the generator does not know (structs, typed slices) are converted with
// encoding/json.
type JSONSchemaer interface {
	JSONSchema(mode Mode) map[string]any
}

// JSONSchemaExtender is implemented by a type that adds keywords to the JSON
// Schema generated for it (pydantic: json_schema_extra, and a
// __get_pydantic_json_schema__ that modifies what the handler returns). The
// generator calls it on a zero value of the type, for the given mode, and merges the
// returned keywords into the generated object (dict.update: a keyword that exists is
// replaced, a new one is added); the keys of the result are then sorted like every
// other object of the schema, as pydantic does (see JSONSchemaer). If the type also
// implements JSONSchemaer, the keywords are merged into the schema it returned. The
// method may have a value or a pointer receiver and must not depend on the value's
// fields.
//
// For example a secret string, which pydantic documents as
// {"type": "string", "format": "password", "writeOnly": true}, extends the
// generated {"type": "string"} with:
//
//	func (Secret) JSONSchemaExtra(schema.Mode) map[string]any {
//		return map[string]any{"format": "password", "writeOnly": true}
//	}
type JSONSchemaExtender interface {
	JSONSchemaExtra(mode Mode) map[string]any
}

// jsonSchemaHooks returns the JSON Schema hooks of the type of t, called on a zero
// value: the replacement schema and the extension, each nil when the type (value
// or pointer receiver) does not have it. Types that have a built-in JSON Schema
// (see the generator) are not exempt: a hook wins. Whether the type has a hook is
// decided from its method set, so a type without one (the usual case, including a
// huge array type) is never instantiated.
func jsonSchemaHooks(t *Type) (JSONSchemaer, JSONSchemaExtender) {
	pt := reflect.PointerTo(t.GoType)
	hasR, hasE := pt.Implements(typeJSONSchemaer), pt.Implements(typeJSONSchemaExtender)
	if !hasR && !hasE {
		return nil, nil
	}
	p := reflect.New(t.GoType).Interface()
	r, _ := p.(JSONSchemaer)
	e, _ := p.(JSONSchemaExtender)
	return r, e
}

var (
	typeJSONSchemaer       = reflect.TypeFor[JSONSchemaer]()
	typeJSONSchemaExtender = reflect.TypeFor[JSONSchemaExtender]()
)

// Enum is implemented by named types that behave like a Python Enum: invalid
// input is reported as an "enum" error and the type is placed in $defs. The
// values must have the type's underlying kind (string, integer or float). Use
// the enum tag instead for Literal-like inline choices.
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
	noAlias       bool          // ByAlias(false)
	pyFloat       bool          // PythonFloats()
	forValidation bool          // ForValidation()
	pre           *DumpSettings // precompiled include / exclude, valid while the lists are unchanged
}

type dumpOption func(c *dumpConfig)

func (o dumpOption) applyDump(c *dumpConfig) { o(c) }

// ExcludeUnset omits Opt fields that are unset when on is true (pydantic:
// exclude_unset=True). With false, the default, they are written; when the option
// is given twice the last one wins.
func ExcludeUnset(on bool) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.excludeUnset = on })
}

// ExcludeDefaults omits fields equal to their default when on is true (pydantic:
// exclude_defaults=True). With false, the default, they are written.
func ExcludeDefaults(on bool) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.excludeDefaults = on })
}

// ExcludeNone omits null fields when on is true (pydantic: exclude_none=True).
// With false, the default, they are written.
func ExcludeNone(on bool) DumpOption {
	return dumpOption(func(c *dumpConfig) { c.excludeNone = on })
}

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
	var out T
	// A document that needs no conversion is read straight into the value; any other
	// goes through the tree below, which is where its errors come from.
	if CheckJSON(data) == nil && a.dec.DecodeJSON(reflect.ValueOf(&out).Elem(), data) {
		return out, nil
	}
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
