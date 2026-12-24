package graphql

import (
	"errors"
	"reflect"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// ID is the GraphQL ID scalar: a unique identifier serialised as a string
// (Strawberry: strawberry.ID; graphql-js: GraphQLID). A Go field of type ID is
// ID!, and so is a root field result or an argument.
type ID string

// Schema is a GraphQL schema under construction: types and fields are
// registered on it, and the first [Schema.Build] (or [Schema.SDL]) freezes it.
// A Schema is safe for concurrent use; registering after the build panics
// (Strawberry: strawberry.Schema is immutable once created).
type Schema struct {
	mu     sync.Mutex
	b      *model.Builder
	frozen bool
	// autoCamelCase is the AutoCamelCase option: argument names derive from it.
	autoCamelCase bool
	// regErrs are the registration problems that the graphql layer found (the
	// input structs of the resolvers); Build reports them with the builder's.
	regErrs []error
	// resolvers are the registered resolvers in registration order: what the DI
	// bridge hands to the dependency engine (bridge.go).
	resolvers []regResolver

	once  sync.Once
	built *model.Schema
	err   error
}

// regResolver is a registered resolver and its label ("Query.item").
type regResolver struct {
	label string
	impl  *resolverImpl
}

// registered returns the resolvers registered so far.
func (s *Schema) registered() []regResolver {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]regResolver(nil), s.resolvers...)
}

// NewSchema returns an empty schema (Strawberry: strawberry.Schema; graphql-js:
// new GraphQLSchema).
func NewSchema(opts ...SchemaOption) *Schema {
	c := schemaConfig{autoCamelCase: true}
	for _, o := range opts {
		o.applySchema(&c)
	}
	return &Schema{autoCamelCase: c.autoCamelCase, b: model.NewBuilder(model.Config{
		AutoCamelCase: c.autoCamelCase,
		Description:   c.description,
		IDType:        reflect.TypeFor[ID](),
		UploadType:    reflect.TypeFor[fastapi.UploadFile](),
	})}
}

// Build maps the registered Go types to GraphQL types, prints the SDL and
// validates it with gqlparser. It reports every definition error found, joined
// (errors.Join), and returns the same result on every call. The first call
// freezes the schema.
//
// Build does not look at dependency injection; the App that the schema is
// mounted on checks that at its own Build (graphql-js: assertValidSchema;
// Strawberry: the checks that strawberry.Schema.__init__ runs).
func (s *Schema) Build() error {
	s.once.Do(func() {
		s.mu.Lock()
		s.frozen = true
		b, regErrs := s.b, s.regErrs
		s.mu.Unlock()
		s.built, s.err = b.Build()
		if len(regErrs) > 0 {
			s.err = errors.Join(append(regErrs[:len(regErrs):len(regErrs)], s.err)...)
		}
	})
	return s.err
}

// SDL builds the schema and returns it as SDL in the format of graphql-js
// printSchema (Strawberry: str(schema); graphql-core: print_schema). Built-in
// scalars and directives are not printed, and neither is the `schema { ... }`
// block unless the schema has a description.
func (s *Schema) SDL() (string, error) {
	if err := s.Build(); err != nil {
		return "", err
	}
	return s.built.SDL, nil
}

// model returns the built model; nil when Build failed or has not run.
func (s *Schema) model() *model.Schema {
	if s.Build() != nil {
		return nil
	}
	return s.built
}

// update runs a registration on the builder. It panics once the schema is
// built: a registration then would be silently ignored.
func (s *Schema) update(f func(b *model.Builder)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frozen {
		panic("graphql: schema is already built")
	}
	f(s.b)
}

func fieldMeta(opts []FieldOption) model.FieldMeta {
	var m model.FieldMeta
	for _, o := range opts {
		o.applyField(&m)
	}
	return m
}

// addRoot registers a field of the Query, Mutation or Subscription type. It is
// the layer that graphql.Query, Mutation and Subscription (P10-03) build on.
func (s *Schema) addRoot(op model.Op, name string, out reflect.Type, args []model.ArgSpec, opts []FieldOption) {
	m := fieldMeta(opts)
	s.update(func(b *model.Builder) { b.Root(op, name, out, args, m) })
}

// addResolver registers a field of the object type of the Go struct src
// (graphql.Field, Method and MethodArgs, P10-03).
func (s *Schema) addResolver(src reflect.Type, name string, out reflect.Type, args []model.ArgSpec, opts []FieldOption) {
	m := fieldMeta(opts)
	s.update(func(b *model.Builder) { b.Resolver(src, name, out, args, m) })
}
