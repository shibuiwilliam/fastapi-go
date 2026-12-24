package grpcx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"

	"google.golang.org/grpc/status"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// What grpcx tells the RequestObserver of the call (docs/design/grpc.md section 9.12): the
// observer is the one that fastapi.Instrumentation (the telemetry package) put in the context
// of the request. A call on the dedicated port, or on an App without Instrumentation, has none,
// and then nothing here does anything (and nothing is allocated).
//
//   - RouteSelected: the method of the call, "/package.Service/Method" (the wrapper of the
//     method, wrap.go); the server span of the Instrumentation is named after it;
//   - Operation: the dependencies, the endpoint and the serialization of a code-first method,
//     as the pipeline of a REST route reports them (invoke.go, methods.go);
//   - ValidationFailed: a request that is not valid, and Exception: what no handler or rule
//     answered, a response that is not valid and the panics (errmap.go).

// symbolOf is the symbol of the function h, which an operation span names
// (code.function.name), "" when h is not a function.
func symbolOf(h any) string {
	v := reflect.ValueOf(h)
	if v.Kind() != reflect.Func || v.IsNil() {
		return ""
	}
	if f := runtime.FuncForPC(v.Pointer()); f != nil {
		return f.Name()
	}
	return ""
}

// selectRoute tells the observer of ctx (if any) which method the call is for.
func selectRoute(ctx context.Context, full string) {
	if obs := fastapi.RequestObserverFromContext(ctx); obs != nil {
		obs.RouteSelected(full, false)
	}
}

// observeException tells the observer of ctx (if any) about an error that nobody answered, with
// the stack when the error is a panic.
func observeException(ctx context.Context, err error) {
	obs := fastapi.RequestObserverFromContext(ctx)
	if obs == nil {
		return
	}
	var stack []byte
	var pe *srverr.PanicError
	if errors.As(err, &pe) {
		stack = pe.Stack
	}
	obs.Exception(ctx, err, stack)
}

// observeValidation tells the observer of ctx (if any) that the request was not valid, when err
// is a request validation error. (A response that is not valid is not: it is an exception.)
func observeValidation(ctx context.Context, err error) {
	obs := fastapi.RequestObserverFromContext(ctx)
	if obs == nil {
		return
	}
	var rve *fastapi.RequestValidationError
	if errors.As(err, &rve) {
		obs.ValidationFailed(ctx, rve)
	}
}

// observe runs fn as the operation op of the call (the same names and the same places as the
// pipeline of a REST route), with the context in which the operation's span is current. Without
// an observer it only calls fn, without allocating. A panic or runtime.Goexit of fn ends the
// operation with it as the failure and goes on.
func observe[T any](f *frame, op fastapi.TelemetryOperation, fn func(ctx context.Context) (T, error)) (v T, err error) {
	if f.obs == nil {
		return fn(f.ctx)
	}
	ctx, end := f.obs.Operation(f.ctx, op, f.rt.symbol)
	done := false
	defer func() {
		if done {
			end(opError(err))
			return
		}
		if p := recover(); p != nil {
			end(panicError(p))
			panic(p)
		}
		end(errGoexit)
	}()
	v, err = fn(ctx)
	done = true
	return v, err
}

// operation is observe for a function that has no result.
func (f *frame) operation(op fastapi.TelemetryOperation, fn func(ctx context.Context) error) error {
	_, err := observe(f, op, func(ctx context.Context) (struct{}, error) { return struct{}{}, fn(ctx) })
	return err
}

var errGoexit = errors.New("runtime.Goexit")

// panicError is the error that a panic value stands for.
func panicError(p any) error {
	if err, ok := p.(error); ok {
		return err
	}
	return fmt.Errorf("panic: %v", p)
}

// opError is the error that an operation ends with: a status error is a way of answering (the
// method says NotFound), not a failure of the operation. Other errors, including the
// *fastapi.HTTPException and the validation errors that the telemetry knows to be answers, are
// passed on.
func opError(err error) error {
	if err == nil {
		return nil
	}
	var gs interface{ GRPCStatus() *status.Status }
	if errors.As(err, &gs) {
		return nil
	}
	return err
}
