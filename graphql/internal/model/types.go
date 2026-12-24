package model

import (
	"reflect"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Op is a root operation type.
type Op uint8

// The root operation types, in schema order.
const (
	OpQuery Op = iota
	OpMutation
	OpSubscription
)

// RootName is the fixed name of the root type of the operation.
func (o Op) RootName() string {
	switch o {
	case OpMutation:
		return "Mutation"
	case OpSubscription:
		return "Subscription"
	}
	return "Query"
}

// Config is the schema-wide configuration.
type Config struct {
	// AutoCamelCase turns REST names into camelCase (Strawberry: auto_camel_case).
	AutoCamelCase bool
	// Description is the description of the schema (printed in a schema block).
	Description string
	// IDType is the Go type that maps to ID (graphql.ID).
	IDType reflect.Type
	// UploadType is the Go type of an uploaded file (fastapi.UploadFile). When
	// nil, a type named UploadFile in a package whose path ends with
	// "/core/datastructures" is recognised.
	UploadType reflect.Type
}

// FieldMeta is what a field registration carries besides its types.
type FieldMeta struct {
	Description string
	// Deprecated is nil when the field is not deprecated; "" means the default
	// reason.
	Deprecated *string
	// Cost and ListSizeArg feed the complexity limit (P10-08).
	Cost        int
	ListSizeArg string
	// Impl is opaque to the model: the resolver registration (P10-03).
	Impl any
}

// TypeMeta is the name and description of a registered type. An empty field
// means "not set".
type TypeMeta struct {
	Name        string
	Description string
}

// ArgSpec is one argument of a field, before it is mapped.
type ArgSpec struct {
	// Name is the GraphQL name.
	Name string
	// Type is the Go type of the argument.
	Type reflect.Type
	// Default is the raw text of the default tag (nil when there is none).
	Default *string
	// Required marks a pointer / Opt argument that must be sent (the required
	// tag). GraphQL cannot say "required but nullable", so it only matters to
	// the executor.
	Required    bool
	Description string
	// Deprecated is nil, or the reason ("" for the default one).
	Deprecated *string
}

// TypeRef is a reference to a type: a named type, or a list of a type.
type TypeRef struct {
	// Name is the named type; empty for a list.
	Name string
	// Elem is the element of a list.
	Elem *TypeRef
	// NonNull marks "T!" and "[T]!".
	NonNull bool
}

// String returns the type in SDL syntax: "[Item!]!".
func (r *TypeRef) String() string {
	var s string
	if r.Elem != nil {
		s = "[" + r.Elem.String() + "]"
	} else {
		s = r.Name
	}
	if r.NonNull {
		s += "!"
	}
	return s
}

// Named returns the innermost named type.
func (r *TypeRef) Named() string {
	for r.Elem != nil {
		r = r.Elem
	}
	return r.Name
}

func (r *TypeRef) nullable() *TypeRef {
	c := *r
	c.NonNull = false
	return &c
}

func named(name string, nonNull bool) *TypeRef { return &TypeRef{Name: name, NonNull: nonNull} }

func listOf(elem *TypeRef) *TypeRef { return &TypeRef{Elem: elem, NonNull: true} }

// DefKind is the kind of a type definition.
type DefKind uint8

// The kinds of definitions.
const (
	KindScalar DefKind = iota
	KindObject
	KindInterface
	KindUnion
	KindEnum
	KindInputObject
)

var kindKeyword = [...]string{"scalar", "type", "interface", "union", "enum", "input"}

// String returns the SDL keyword.
func (k DefKind) String() string { return kindKeyword[k] }

// Def is a named type of the schema.
type Def struct {
	Kind        DefKind
	Name        string
	Description string
	// GoType is the Go type the definition was built from; nil for the
	// predefined scalars (DateTime, JSON, ...) and the roots.
	GoType reflect.Type
	// SpecifiedBy is the @specifiedBy URL of a scalar.
	SpecifiedBy string
	// Builtin marks Int, Float, String, Boolean and ID, which SDL does not print.
	Builtin bool

	Interfaces  []string      // object: the interfaces it implements
	Fields      []*Field      // object, interface
	Members     []string      // union: the member objects
	InputFields []*InputField // input object
	EnumValues  []*EnumValue  // enum

	line int // first line in the SDL
}

// Field returns the output field with the name, or nil.
func (d *Def) Field(name string) *Field {
	for _, f := range d.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Field is a field of an object or interface type.
type Field struct {
	Name        string
	Description string
	Type        *TypeRef
	Args        []*Arg
	// Deprecated is nil, or the reason ("" for the default one).
	Deprecated *string
	// Index is the path of the Go struct field (reflect.Value.FieldByIndex);
	// nil for a resolver.
	Index []int
	// Resolver marks a field added by a resolver registration.
	Resolver    bool
	Cost        int
	ListSizeArg string
	// Impl is the FieldMeta.Impl of the registration.
	Impl any
}

// Arg is an argument of a field.
type Arg struct {
	Name        string
	Description string
	Type        *TypeRef
	// Default is the default value as a GraphQL literal; HasDefault tells "no
	// default" apart from an empty literal.
	Default    string
	HasDefault bool
	Deprecated *string
	GoType     reflect.Type
	Required   bool
}

// InputField is a field of an input object.
type InputField struct {
	Name        string
	Description string
	Type        *TypeRef
	Default     string
	HasDefault  bool
	Deprecated  *string
	// Alias is the member name in REST (the json name); Index and GoType locate
	// the Go struct field.
	Alias    string
	Index    []int
	GoType   reflect.Type
	Required bool
}

// EnumValue is a value of an enum type.
type EnumValue struct {
	// Name is the GraphQL name.
	Name string
	// Value is the canonical Go value (string, int64, uint64 or float64).
	Value any
}

// Schema is the built schema.
type Schema struct {
	Description string
	// Defs are the defined types in SDL order (builtin scalars are not here).
	Defs []*Def
	// SDL is the printed schema.
	SDL string
	// Loaded is the schema as gqlparser loaded it, for the executor.
	Loaded *ast.Schema

	byName map[string]*Def
}

// Def returns the definition with the name, or nil.
func (s *Schema) Def(name string) *Def { return s.byName[name] }

// goName returns a readable name of a Go type for messages.
func goName(t reflect.Type) string {
	if t == nil {
		return "<nil>"
	}
	s := t.String()
	return strings.ReplaceAll(s, "interface {}", "any")
}
