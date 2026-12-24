package graphql

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// resolverKind says how a field was registered.
type resolverKind uint8

const (
	kindQuery resolverKind = iota
	kindMutation
	kindSubscription
	kindField  // graphql.Field
	kindMethod // graphql.Method and graphql.MethodArgs
)

// resolverImpl is what a field registration leaves for the executor (it is the
// Impl of the model field). The analysis is done at registration; the call
// closures hold the typed function, so that running a resolver needs no
// reflect.Call.
type resolverImpl struct {
	kind resolverKind
	// src is the Go struct the resolver is a field of (Field, Method and
	// MethodArgs); nil for a root field.
	src reflect.Type
	// in and out are the input struct type and the result type.
	in, out reflect.Type
	// args, deps and injects come from the analysis of in.
	args    []argBinding
	deps    []depBinding
	injects []injectBinding
	// dependencies are the Dependencies(...) options (side-effect dependencies).
	dependencies []fastapi.Dependency
	// needsSolve is false for a resolver that only has arguments: the executor
	// binds them without the dependency solver.
	needsSolve bool
	// invalid: the analysis of the input found errors (Build reports them), so the
	// resolver is not handed to the dependency engine, which would report them again.
	invalid bool

	// prep is the compiled argument binding (Prepare, bind.go).
	prep    sync.Once
	prepErr error
	bound   []boundArg

	// call runs a query, mutation, field or method resolver. src is the *Src (nil
	// for a root field) and in the *In that holds the arguments.
	call func(ctx context.Context, src, in any) (any, error)
	// stream starts a subscription. in is the *In. The error is a failure to start;
	// the iterator yields the events and the errors of the stream.
	stream func(ctx context.Context, in any) (iter.Seq2[any, error], error)
}

var responderType = reflect.TypeFor[fastapi.Responder]()

// registerRoot analyses and registers a root field. A resolver that is not valid
// is still added to the schema (what could be analysed), so that Build reports
// every error at once; the problems found here are reported by Build too.
func (s *Schema) registerRoot(op model.Op, name string, impl *resolverImpl, opts []FieldOption) {
	label := op.RootName() + "." + name
	m, errs := s.prepare(label, impl, opts)
	s.update(func(b *model.Builder) {
		b.Root(op, name, impl.out, impl.argSpecs(), m)
		s.regErrs = append(s.regErrs, errs...)
		s.resolvers = append(s.resolvers, regResolver{label, impl})
	})
}

// registerResolver analyses and registers a field of the struct impl.src.
func (s *Schema) registerResolver(api, name string, impl *resolverImpl, opts []FieldOption) {
	label := typeLabel(impl.src) + "." + name
	m, errs := s.prepare(label, impl, opts)
	if impl.src.Kind() != reflect.Struct {
		errs = append(errs, fmt.Errorf("graphql field %s: graphql.%s: the source type %v must be a struct", label, api, impl.src))
	}
	s.update(func(b *model.Builder) {
		b.Resolver(impl.src, name, impl.out, impl.argSpecs(), m)
		s.regErrs = append(s.regErrs, errs...)
		s.resolvers = append(s.resolvers, regResolver{label, impl})
	})
}

func (r *resolverImpl) argSpecs() []model.ArgSpec {
	if len(r.args) == 0 {
		return nil
	}
	out := make([]model.ArgSpec, len(r.args))
	for i := range r.args {
		out[i] = r.args[i].spec
	}
	return out
}

// prepare analyses the input and the result type of impl, applies the options
// and returns the field metadata (with impl as its Impl) and the errors.
func (s *Schema) prepare(label string, impl *resolverImpl, opts []FieldOption) (model.FieldMeta, []error) {
	spec, errs := analyzeIn(label, impl.in, s.autoCamelCase)
	impl.args, impl.deps, impl.injects = spec.args, spec.deps, spec.injects
	impl.dependencies = fieldDependencies(opts)
	impl.needsSolve = spec.needsSolve() || len(impl.dependencies) > 0
	impl.invalid = len(errs) > 0

	m := fieldMeta(opts)
	m.Impl = impl
	if err := checkOut(impl.out); err != nil {
		errs = append(errs, fmt.Errorf("graphql field %s: %w", label, err))
	}
	if m.Cost < 0 {
		errs = append(errs, fmt.Errorf("graphql field %s: Cost(%d) is negative", label, m.Cost))
	}
	if m.ListSizeArg != "" {
		if err := checkListSizeArg(impl.args, m.ListSizeArg); err != nil {
			errs = append(errs, fmt.Errorf("graphql field %s: %w", label, err))
		}
	}
	return m, errs
}

// checkOut rejects the result types that no GraphQL type can describe and that
// have a better home elsewhere.
func checkOut(out reflect.Type) error {
	switch out.Kind() {
	case reflect.Func:
		return fmt.Errorf("the result type %v is a function (an iterator?); a field returns data, use graphql.Subscription to stream events", out)
	case reflect.Chan:
		return fmt.Errorf("the result type %v is a channel; a field returns data, use graphql.Subscription to stream events", out)
	}
	if out.Implements(responderType) || reflect.PointerTo(out).Implements(responderType) {
		return fmt.Errorf("the result type %v is a fastapi.Responder; a GraphQL field returns data (the transport writes the HTTP response)", out)
	}
	return nil
}

func checkListSizeArg(args []argBinding, name string) error {
	for _, a := range args {
		if a.spec.Name != name {
			continue
		}
		t := deref(a.spec.Type)
		switch t.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return nil
		}
		if reflectx.DefaultIsOpt(t) {
			return nil
		}
		return fmt.Errorf("ListSizeArg(%q): the argument has type %v; it must be an integer", name, a.spec.Type)
	}
	return fmt.Errorf("ListSizeArg(%q): no such argument", name)
}

func mustFn(api, name string, nilFn bool) {
	if nilFn {
		panic(fmt.Sprintf("graphql: %s(%q): the resolver function is nil", api, name))
	}
}

// Query registers the root field name of the Query type (Strawberry: a field of
// the Query class, @strawberry.field; graphql-js: a field of the query
// GraphQLObjectType). fn receives the arguments in In, an input struct whose
// `arg` fields (and path, query, body, form and file fields) become the
// GraphQL arguments, and whose depends and security fields are resolved like
// in a REST route. Out is the type of the field (see the type table of the
// package documentation); a *T is nullable.
//
// name is the GraphQL field name as written. Registration problems that Go
// cannot catch (an input that is not a struct, a forbidden injection such as
// *fastapi.Request, a bad constraint tag) are reported by [Schema.Build], all
// together. A name that is not a GraphQL name and a nil fn panic.
func Query[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption) {
	mustFn("Query", name, fn == nil)
	s.registerRoot(model.OpQuery, name, rootImpl(kindQuery, fn), opts)
}

// Mutation registers the root field name of the Mutation type (Strawberry:
// @strawberry.mutation; graphql-js: a field of the mutation type). The fields of
// a mutation operation are executed one after the other, in the order of the
// document. See [Query] for the arguments.
func Mutation[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption) {
	mustFn("Mutation", name, fn == nil)
	s.registerRoot(model.OpMutation, name, rootImpl(kindMutation, fn), opts)
}

func rootImpl[In, Out any](kind resolverKind, fn func(ctx context.Context, in In) (Out, error)) *resolverImpl {
	return &resolverImpl{
		kind: kind, in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		call: func(ctx context.Context, _, in any) (any, error) {
			out, err := fn(ctx, *in.(*In))
			return out, err
		},
	}
}

// Subscription registers the root field name of the Subscription type
// (Strawberry: @strawberry.subscription, an async generator; graphql-js: a
// field with subscribe). fn starts the subscription and returns the event
// iterator: an error returned by fn is a failure to start (the operation
// fails), an error that the iterator yields ends the stream. The iterator must
// stop when ctx is cancelled and when yield returns false.
//
// Declare the result as iter.Seq2[Out, error]; a func(func(Out, error) bool)
// does not infer the type parameters.
func Subscription[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...FieldOption) {
	mustFn("Subscription", name, fn == nil)
	impl := &resolverImpl{
		kind: kindSubscription, in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		stream: func(ctx context.Context, in any) (iter.Seq2[any, error], error) {
			seq, err := fn(ctx, *in.(*In))
			if err != nil {
				return nil, err
			}
			if seq == nil {
				return nil, errors.New("graphql: the subscription resolver returned a nil iterator")
			}
			return func(yield func(any, error) bool) {
				for v, err := range seq {
					if !yield(v, err) {
						return
					}
				}
			}, nil
		},
	}
	s.registerRoot(model.OpSubscription, name, impl, opts)
}

// Field adds the resolver field name to the object type of the Go struct Src
// (Strawberry: a method with @strawberry.field on the type, or strawberry.field
// (resolver=...); graphql-js: a field with resolve). fn receives the parent
// value src (always a pointer) and the arguments in In (see [Query]). The type
// of a resolver field is part of the object type, next to its struct fields; a
// resolver with the name of a struct field is a Build error (hide the struct
// field with `graphql:"-"`).
//
// Src is usually given and the other type parameters are inferred:
//
//	graphql.Field[Item](s, "reviews", func(ctx context.Context, it *Item, in ReviewsIn) ([]*Review, error) { ... })
func Field[Src, In, Out any](s *Schema, name string, fn func(ctx context.Context, src *Src, in In) (Out, error), opts ...FieldOption) {
	mustFn("Field", name, fn == nil)
	impl := &resolverImpl{
		kind: kindField, src: reflect.TypeFor[Src](), in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		call: func(ctx context.Context, src, in any) (any, error) {
			out, err := fn(ctx, src.(*Src), *in.(*In))
			return out, err
		},
	}
	s.registerResolver("Field", name, impl, opts)
}

// Method registers the method m of Src, given as a method expression, as the
// resolver field name (Strawberry: a method of the type with @strawberry.field).
// Methods are never exposed automatically: a method such as Delete(ctx) (int,
// error) must not become a query by accident (D-094 G-2). A method with a
// value receiver is passed as (*Item).Owner too.
//
//	graphql.Method(s, "owner", (*Item).Owner) // func (i *Item) Owner(ctx context.Context) (*User, error)
func Method[Src, Out any](s *Schema, name string, m func(src *Src, ctx context.Context) (Out, error), opts ...FieldOption) {
	mustFn("Method", name, m == nil)
	impl := &resolverImpl{
		kind: kindMethod, src: reflect.TypeFor[Src](), in: reflect.TypeFor[struct{}](), out: reflect.TypeFor[Out](),
		call: func(ctx context.Context, src, _ any) (any, error) {
			out, err := m(src.(*Src), ctx)
			return out, err
		},
	}
	s.registerResolver("Method", name, impl, opts)
}

// MethodArgs is [Method] for a method that takes arguments in the input struct
// In: func (i *Item) Reviews(ctx context.Context, in ReviewsIn) ([]*Review, error).
func MethodArgs[Src, In, Out any](s *Schema, name string, m func(src *Src, ctx context.Context, in In) (Out, error), opts ...FieldOption) {
	mustFn("MethodArgs", name, m == nil)
	impl := &resolverImpl{
		kind: kindMethod, src: reflect.TypeFor[Src](), in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		call: func(ctx context.Context, src, in any) (any, error) {
			out, err := m(src.(*Src), ctx, *in.(*In))
			return out, err
		},
	}
	s.registerResolver("MethodArgs", name, impl, opts)
}
