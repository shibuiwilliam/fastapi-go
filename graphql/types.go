package graphql

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// deref returns t, or its element when t is a pointer: Object[*Item] and
// Object[Item] register the same type.
func deref(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

func typeMeta(opts []TypeOption) model.TypeMeta {
	var m model.TypeMeta
	for _, o := range opts {
		o.applyType(&m)
	}
	return m
}

func abstractOptions(opts []AbstractOption) abstractConfig {
	var c abstractConfig
	for _, o := range opts {
		o.applyAbstract(&c)
	}
	return c
}

// Object registers the Go struct T as an object type, to set its name or
// description or to include it in the schema although no field reaches it
// (Strawberry: @strawberry.type). Types that a root field reaches are added
// without a call to Object.
//
// The fields are the exported struct fields, named like in REST (the json tag
// name, else snake_case) converted to camelCase, in declaration order; fields
// tagged `json:"-"` or `graphql:"-"` are left out. The `graphql` tag renames a
// field and adds options: `graphql:"name,deprecated=reason"`. The blank field's
// `description` tag describes the type, a field's `description` tag the field.
func Object[T any](s *Schema, opts ...TypeOption) {
	m, t := typeMeta(opts), deref(reflect.TypeFor[T]())
	s.update(func(b *model.Builder) { b.Object(t, m) })
}

// Input registers the Go struct T as an input object type, to set its name
// (the default is the name of T followed by "Input") or description
// (Strawberry: @strawberry.input). A struct used as an argument or an input
// field is added without a call to Input.
func Input[T any](s *Schema, opts ...TypeOption) {
	m, t := typeMeta(opts), deref(reflect.TypeFor[T]())
	s.update(func(b *model.Builder) { b.Input(t, m) })
}

// Enum registers T, a type that implements schema.Enum, as an enum, to set its
// name or description (Strawberry: @strawberry.enum). The enum values are the
// strings that EnumValues returns, so REST and GraphQL agree. When the values
// are not valid GraphQL names, or are not strings, T implements
// GraphQLEnumNames() []string, which returns the names in the order of
// EnumValues.
func Enum[T any](s *Schema, opts ...TypeOption) {
	m, t := typeMeta(opts), reflect.TypeFor[T]()
	s.update(func(b *model.Builder) { b.Enum(t, m) })
}

// Scalar registers T, a type whose pointer implements encoding.TextUnmarshaler
// (and that implements encoding.TextMarshaler to be returned), as a custom
// scalar named name (Strawberry: strawberry.scalar(name=...)). The value is
// written as the string MarshalText returns. Without a call to Scalar such a
// type is a scalar named after the Go type.
func Scalar[T any](s *Schema, name string, opts ...TypeOption) {
	m, t := typeMeta(opts), reflect.TypeFor[T]()
	m.Name = name
	s.update(func(b *model.Builder) { b.Scalar(t, m) })
}

// Union registers the Go interface U as a union of the types given with
// [Member] (Strawberry: strawberry.union). A field whose type is U (or a slice
// or pointer of it) has the union as its type. At run time the dynamic type of
// the value, a struct or a pointer to one, chooses the member.
//
// When the interface has methods, every member must implement it.
func Union[U any](s *Schema, opts ...AbstractOption) {
	c, t := abstractOptions(opts), reflect.TypeFor[U]()
	s.update(func(b *model.Builder) { b.Union(t, c.meta, c.members) })
}

// Interface registers the Go interface I as a GraphQL interface whose fields
// are the fields of the struct F, and whose implementations are the types given
// with [Member] (Strawberry: @strawberry.interface). A member has all the
// fields of F; embedding F in it does that. Resolver fields registered for F
// are fields of the interface and are inherited by the members that embed F.
func Interface[I, F any](s *Schema, opts ...AbstractOption) {
	c, t, f := abstractOptions(opts), reflect.TypeFor[I](), reflect.TypeFor[F]()
	s.update(func(b *model.Builder) { b.Interface(t, f, c.meta, c.members) })
}
