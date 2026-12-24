package graphql

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// What a mounted schema tells the RequestObserver of the request (docs/design/graphql.md
// 8.6.10; the telemetry package is the implementation that turns it into OpenTelemetry).
// The observer is the one that fastapi.Instrumentation put in the context of the
// request, as for the routes (core) and for gRPC (grpcx). An App without Instrumentation has
// none, and then nothing here does anything and nothing is allocated.
//
//   - Operation: one span for each operation, named after its type and name. An observer
//     that implements [TraceObserver] (telemetry's does) is asked for it, and for the
//     resolvers when [FieldSpans] is on; any other observer is told about a generic
//     operation. A subscription is one operation for its whole life, not one for each event.
//   - Operation "graphql.parse" and "graphql.validate": the compilation of a document, which
//     a request does only when the document was not in the cache.
//   - ValidationFailed: a request that cannot be executed, and an argument that does not
//     validate.
//   - Exception: an error of a resolver or a provider that nothing answers (the errors that
//     the server reports like the 500 of a REST route).

// TraceObserver is implemented by a [fastapi.RequestObserver] that understands GraphQL.
// It takes only basic types, so that an implementation (the telemetry package) does not
// import this package. The framework looks for it with a type assertion on the observer of
// the request; the other methods of the observer are used in any case.
type TraceObserver interface {
	// GraphQLOperation starts the span of one operation. document is the text of the query
	// (it can hold sensitive values, which an implementation must not export unless it is
	// asked to), and the returned context is the one that the operation runs with. The
	// returned function ends the span: opType is "query", "mutation" or "subscription"
	// and opName the name of the operation, both empty when the request failed before an
	// operation was selected, and failure is the error that made the operation fail: the
	// first error of a resolver or provider that nothing answered (not a [*Error], not a
	// *fastapi.HTTPException below 500, not a validation error), nil otherwise. A request
	// that is not valid is not a failure of the operation.
	GraphQLOperation(ctx context.Context, document string) (context.Context, func(opType, opName string, failure error))
	// GraphQLField starts the span of one resolver call (only with [FieldSpans], and only
	// for a field that has a resolver). coordinate is the schema coordinate ("Query.item"),
	// parentType and field its parts, returnType the type of the field ("Item!") and path
	// the response path ("items.0.name"). The returned function ends the span with the
	// error that the resolver returned, or nil when it succeeded or when the error is one
	// that answers the client, as for the failure of an operation.
	GraphQLField(ctx context.Context, coordinate, parentType, field, returnType, path string) (context.Context, func(failure error))
}

// opGraphQL is the operation that an observer without [TraceObserver] is told about.
const opGraphQL fastapi.TelemetryOperation = "graphql"

// opTracer is the exec.Tracer of one operation, made from the observer of the request.
type opTracer struct {
	obs    fastapi.RequestObserver
	ext    TraceObserver // nil when obs does not implement it
	fields bool

	endExt func(opType, opName string, failure error)
	endOp  func(error)

	mu      sync.Mutex
	failure error // the first failure of the operation
	done    bool
}

var _ exec.Tracer = (*opTracer)(nil)

// newOpTracer returns the tracer of an operation of the request ctx belongs to, or nil when
// the request is not observed.
func newOpTracer(ctx context.Context, traceFields bool) *opTracer {
	obs := fastapi.RequestObserverFromContext(ctx)
	if obs == nil {
		return nil
	}
	t := &opTracer{obs: obs}
	t.ext, _ = obs.(TraceObserver)
	t.fields = traceFields && t.ext != nil
	return t
}

func (t *opTracer) Start(ctx context.Context, document string) context.Context {
	if t.ext != nil {
		ctx, t.endExt = t.ext.GraphQLOperation(ctx, document)
		return ctx
	}
	ctx, t.endOp = t.obs.Operation(ctx, opGraphQL, "")
	return ctx
}

func (t *opTracer) Phase(ctx context.Context, name string) func() {
	_, end := t.obs.Operation(ctx, fastapi.TelemetryOperation("graphql."+name), "")
	return func() { end(nil) }
}

func (t *opTracer) Fields() bool { return t.fields }

func (t *opTracer) Field(ctx context.Context, f exec.FieldTrace) (context.Context, func(error)) {
	ctx, end := t.ext.GraphQLField(ctx, f.Coordinate, f.ParentType, f.Field, f.ReturnType, pathString(f.Path))
	return ctx, func(err error) {
		if classify(err) == kindFailure {
			end(err)
			return
		}
		end(nil)
	}
}

func (t *opTracer) Failed(ctx context.Context, err error) {
	switch classify(err) {
	case kindValidation:
		var rve *fastapi.RequestValidationError
		var ve fastapi.ValidationException
		switch {
		case errors.As(err, &rve):
			t.obs.ValidationFailed(ctx, rve)
		case errors.As(err, &ve):
			t.obs.ValidationFailed(ctx, fastapi.NewRequestValidationError(ve.Errors(), nil))
		}
	case kindFailure:
		t.mu.Lock()
		if t.failure == nil {
			t.failure = err
		}
		t.mu.Unlock()
		var stack []byte
		var pe *srverr.PanicError
		if errors.As(err, &pe) {
			stack = pe.Stack
		}
		t.obs.Exception(ctx, err, stack)
	}
}

func (t *opTracer) RequestFailed(ctx context.Context, errs []*exec.ResponseError) {
	// The details name the kind of request error by its code and say where it is, but
	// carry no input: the query text and the variables can hold sensitive values.
	details := make([]schema.ErrorDetail, len(errs))
	for i, e := range errs {
		code, _ := e.Extensions["code"].(string)
		details[i] = schema.ErrorDetail{Type: strings.ToLower(code), Loc: requestErrorLoc(code), Msg: e.Message}
	}
	t.obs.ValidationFailed(ctx, fastapi.NewRequestValidationError(details, nil))
}

func (t *opTracer) Finish(opType, opName string) {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return
	}
	t.done = true
	failure := t.failure
	t.mu.Unlock()
	switch {
	case t.endExt != nil:
		t.endExt(opType, opName, failure)
	case t.endOp != nil:
		t.endOp(failure)
	}
}

// requestErrorLoc is the location of a request error: the variables for a value that is
// not valid, else the query.
func requestErrorLoc(code string) schema.Loc {
	if code == exec.CodeBadUserInput {
		return schema.Loc{"variables"}
	}
	return schema.Loc{"query"}
}

// pathString writes a response path as "items.0.name".
func pathString(p []any) string {
	var b strings.Builder
	for i, s := range p {
		if i > 0 {
			b.WriteByte('.')
		}
		switch v := s.(type) {
		case string:
			b.WriteString(v)
		case int:
			b.WriteString(strconv.Itoa(v))
		}
	}
	return b.String()
}

type errKind int

const (
	// kindAnswer: the error is a way of answering the client (a *Error, an HTTPException
	// below 500), or the client went away.
	kindAnswer errKind = iota
	// kindValidation: the arguments or the input of the resolver are not valid.
	kindValidation
	// kindFailure: nothing answers the error; the server reports it like a 500.
	kindFailure
)

// classify sorts the error of a resolver or a provider the way the presenter does (see
// bridge.present), without the WithErrorPresenter function: an error that the presenter turns
// into an answer is still a failure here.
func classify(err error) errKind {
	if err == nil {
		return kindAnswer
	}
	var ge *exec.Error
	if errors.As(err, &ge) && ge != nil {
		return kindAnswer
	}
	var rse *fastapi.ResponseValidationError
	if errors.As(err, &rse) {
		return kindFailure // the response of the resolver is not what its type says: the server's fault
	}
	var ve fastapi.ValidationException
	if errors.As(err, &ve) && ve != nil {
		return kindValidation
	}
	var he *fastapi.HTTPException
	if errors.As(err, &he) && he != nil {
		if he.StatusCode >= 500 {
			return kindFailure
		}
		return kindAnswer
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return kindAnswer
	}
	return kindFailure
}
