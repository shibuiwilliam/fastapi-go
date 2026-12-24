package graphql

import (
	"reflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// The option interfaces are sealed: only this package implements them. One
// option value can satisfy several of them (Description does all four), which
// is how a single call such as Description("...") works for a schema, a type, a
// union and a field.

// SchemaOption configures a [Schema] (graphql-js: GraphQLSchemaConfig;
// Strawberry: strawberry.Schema(config=...)).
type SchemaOption interface{ applySchema(*schemaConfig) }

// TypeOption configures the name or description of an object, input, enum or
// scalar type.
type TypeOption interface{ applyType(*model.TypeMeta) }

// AbstractOption configures a union or an interface: the options of a type and
// the members ([Member]).
type AbstractOption interface{ applyAbstract(*abstractConfig) }

// FieldOption configures a field (a root field or a resolver field).
type FieldOption interface{ applyField(*model.FieldMeta) }

type schemaConfig struct {
	autoCamelCase bool
	description   string
}

type abstractConfig struct {
	meta    model.TypeMeta
	members []reflect.Type
}

type descriptionOption string

func (d descriptionOption) applySchema(c *schemaConfig)     { c.description = string(d) }
func (d descriptionOption) applyType(m *model.TypeMeta)     { m.Description = string(d) }
func (d descriptionOption) applyAbstract(c *abstractConfig) { c.meta.Description = string(d) }
func (d descriptionOption) applyField(m *model.FieldMeta)   { m.Description = string(d) }

// DocOption is an option that can carry a description wherever one is allowed:
// a [FieldOption], a [TypeOption], an [AbstractOption] and a [SchemaOption] at
// once. [Description] returns it.
type DocOption interface {
	FieldOption
	TypeOption
	AbstractOption
	SchemaOption
}

// Description sets the description of a schema, a type, a union or interface,
// or a field. A description given here wins over the `description` tag of the
// struct (Strawberry: description=; graphql-js: description).
func Description(s string) DocOption {
	return descriptionOption(s)
}

type typeNameOption string

func (n typeNameOption) applyType(m *model.TypeMeta)     { m.Name = string(n) }
func (n typeNameOption) applyAbstract(c *abstractConfig) { c.meta.Name = string(n) }

// NameOption is an option that can rename a type: a [TypeOption] and an
// [AbstractOption] at once. [TypeName] returns it.
type NameOption interface {
	TypeOption
	AbstractOption
}

// TypeName overrides the GraphQL name of a type (Strawberry: name=). Without it
// the name is the Go type name without the package; a generic instance is named
// the Strawberry way, with the names of the type arguments first: Page[Item] is
// ItemPage, Page[[]Item] is ItemListPage, Page[*Item] is ItemOptionalPage and
// Edge[int] is IntEdge. Two Go types with the same name (from different
// packages) need a TypeName on one of them. An input object is named
// "<name>Input" unless [Input] is given a TypeName.
func TypeName(name string) NameOption {
	return typeNameOption(name)
}

type memberOption struct{ t reflect.Type }

func (m memberOption) applyAbstract(c *abstractConfig) { c.members = append(c.members, m.t) }

// Member declares T, a struct, as a member of a union or an interface
// (Strawberry: the types of strawberry.union(types=...), or a class that
// inherits an interface). Members are registered explicitly because a Go
// interface is satisfied implicitly and the implementations cannot be found
// deterministically. The order of the members is the order in the schema.
func Member[T any]() AbstractOption { return memberOption{reflect.TypeFor[T]()} }

type deprecatedOption struct{ reason string }

func (d deprecatedOption) applyField(m *model.FieldMeta) {
	r := d.reason
	m.Deprecated = &r
}

// Deprecated marks a field as deprecated (@deprecated(reason: ...); Strawberry:
// deprecation_reason=). An empty reason is the default one, "No longer
// supported", which SDL prints as a bare @deprecated. On a struct field, write
// `deprecated:""` or `graphql:",deprecated=reason"`.
func Deprecated(reason string) FieldOption { return deprecatedOption{reason} }

type costOption int

func (c costOption) applyField(m *model.FieldMeta) { m.Cost = int(c) }

// Cost sets the weight of a field in the complexity limit (default 1). It has
// no effect until the limits are enforced (MaxComplexity).
func Cost(n int) FieldOption { return costOption(n) }

type listSizeArgOption string

func (a listSizeArgOption) applyField(m *model.FieldMeta) { m.ListSizeArg = string(a) }

// ListSizeArg names the argument ("first", "limit") whose value multiplies the
// complexity of the children of a list field. It has no effect until the limits
// are enforced (MaxComplexity).
func ListSizeArg(arg string) FieldOption { return listSizeArgOption(arg) }

type autoCamelCaseOption bool

func (a autoCamelCaseOption) applySchema(c *schemaConfig) { c.autoCamelCase = bool(a) }

// AutoCamelCase turns the REST names of fields and arguments into camelCase
// (item_id becomes itemId). The default is true (Strawberry: auto_camel_case).
// With false the names are the REST names unchanged. A name given with a
// `graphql` or `arg` tag is never converted.
func AutoCamelCase(enabled bool) SchemaOption { return autoCamelCaseOption(enabled) }

type dependenciesOption []fastapi.Dependency

func (dependenciesOption) applyField(*model.FieldMeta) {}

// Dependencies adds side-effect dependencies that are resolved every time the
// resolver is called, before it runs (FastAPI: dependencies=[Depends(...)] of a
// path operation). The values are not passed to the resolver; use it for checks
// such as authorization. Repeated options add up. The App that the schema is
// mounted on checks the dependencies when it is built.
func Dependencies(deps ...fastapi.Dependency) FieldOption {
	return dependenciesOption(deps)
}

// fieldDependencies collects the Dependencies options.
func fieldDependencies(opts []FieldOption) []fastapi.Dependency {
	var out []fastapi.Dependency
	for _, o := range opts {
		if d, ok := o.(dependenciesOption); ok {
			out = append(out, d...)
		}
	}
	return out
}
