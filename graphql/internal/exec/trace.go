package exec

import "context"

// The tracing hook of the executor (docs/design/graphql.md 8.6.10). The engine knows
// nothing about OpenTelemetry or about the RequestObserver of the framework: it tells a
// [Tracer] that it finds in the context what it does for an operation. The graphql package
// builds the tracer from the observer of the request (observe.go).
//
// A context without a tracer costs one lookup of the context per operation, one per
// compilation of a document and one per error of a field; a resolver call costs one
// comparison of a field with nil. Nothing is allocated for them.

// FieldTrace describes a resolver call to [Tracer.Field].
type FieldTrace struct {
	// Coordinate is the schema coordinate of the field, "Query.item".
	Coordinate string
	// ParentType and Field are its two parts, ReturnType the type of the field ("Item!").
	ParentType, Field, ReturnType string
	// Path is the response path of the field (names and list indexes).
	Path []any
}

// Tracer follows one operation (a Tracer is made for an operation and used for it only;
// its methods may be called from several goroutines).
type Tracer interface {
	// Start begins the operation; document is the query text. The returned context is
	// the one that the whole operation runs with.
	Start(ctx context.Context, document string) context.Context
	// Phase begins a step of the compilation of the document ("parse" or "validate"),
	// which a request does only when the document was not in the cache. The returned
	// function ends it.
	Phase(ctx context.Context, name string) (end func())
	// Fields reports whether the resolvers are traced one by one (see Field).
	Fields() bool
	// Field begins the call of a resolver (only when Fields is true) and returns the
	// context that the resolver is called with and the function that ends the call with
	// the error that the resolver returned.
	Field(ctx context.Context, f FieldTrace) (context.Context, func(err error))
	// Failed is called for the error of a field, as the resolver returned it (before it
	// is presented to the client), for every field that has an error.
	Failed(ctx context.Context, err error)
	// RequestFailed is called when the request could not be executed (a syntax error,
	// a validation error, a variable that is not valid, a limit): the errors have no data.
	RequestFailed(ctx context.Context, errs []*ResponseError)
	// Finish ends the operation, once. opType is "query", "mutation" or "subscription"
	// and opName the name of the operation; both are empty when no operation was selected.
	Finish(opType, opName string)
}

type tracerKey struct{}

// WithTracer returns ctx with the tracer of the operation that is run with it.
func WithTracer(ctx context.Context, t Tracer) context.Context {
	return context.WithValue(ctx, tracerKey{}, t)
}

// TracerFrom returns the tracer of ctx, or nil.
func TracerFrom(ctx context.Context) Tracer {
	t, _ := ctx.Value(tracerKey{}).(Tracer)
	return t
}

// fieldTracer returns the tracer of ctx when it traces the resolvers, else nil.
func fieldTracer(tr Tracer) Tracer {
	if tr != nil && tr.Fields() {
		return tr
	}
	return nil
}
