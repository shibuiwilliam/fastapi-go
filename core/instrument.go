package core

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Instrumentation hooks (FastAPI: the telemetry= argument of FastAPI(), whose
// implementation is fastapi/telemetry/*; docs/design/telemetry.md).
//
// The core knows nothing about OpenTelemetry. It defines two small interfaces and
// calls them at the places where FastAPI's telemetry code is called; the telemetry
// package implements them with OpenTelemetry.
//
//   - Instrumentation is given to the App with the Telemetry option. Its Wrap is the
//     outermost layer of the stack (FastAPI: NativeTelemetry in FastAPI.__call__): it
//     starts the server span, measures the request and puts a RequestObserver in the
//     request context. Startup and Shutdown follow the lifespan (the automatic
//     exporter setup and the flush).
//   - RequestObserver is what the core calls while it handles the request: operation
//     spans around the dependencies, the endpoint, the serialization and each
//     background task, the selected route, validation failures, and the exceptions that
//     reach the layer below the server-error layer (FastAPI: ExceptionTelemetryMiddleware).
//
// An App without Instrumentation pays nothing: no layer is added and each call site is
// one comparison of a field with nil. A request that the Instrumentation did not
// observe (excluded, or served by an App mounted in an observed one) finds no
// RequestObserver in its context and is not observed again.

// TelemetryOperation names the part of the work of a request that an operation span covers
// (FastAPI: the name of _operation, "fastapi.<name>").
type TelemetryOperation string

// The operations that the core reports.
const (
	// TelemetryOperationDependencies is binding the parameters and resolving the dependencies
	// (FastAPI: solve_dependencies).
	TelemetryOperationDependencies TelemetryOperation = "dependencies"
	// TelemetryOperationEndpoint is the call of the handler (FastAPI: run_endpoint_function).
	TelemetryOperationEndpoint TelemetryOperation = "endpoint"
	// TelemetryOperationSerialization is validating the result against the response model and
	// serializing it (FastAPI: serialize_response). A Responder result has none.
	TelemetryOperationSerialization TelemetryOperation = "serialization"
	// TelemetryOperationBackgroundTask is one background task (FastAPI: BackgroundTasks.__call__).
	TelemetryOperationBackgroundTask TelemetryOperation = "background_task"
)

// Instrumentation observes the requests of an App (FastAPI: telemetry=; implemented by
// the telemetry package). The contract is in docs/design/telemetry.md; the telemetry package is the implementation.
type Instrumentation interface {
	// Wrap returns the outermost layer of the App's stack. The layer decides per request
	// whether to observe it; when it does, it installs a RequestObserver with
	// ObserveRequest. A layer that finds an observer in the context already (an App
	// mounted in an observed one) must pass the request through.
	Wrap(next http.Handler) http.Handler
	// Startup is called by App.Startup before the lifespan functions run; a failure is
	// the implementation's to log, as FastAPI only warns when the automatic telemetry
	// setup fails.
	Startup(ctx context.Context)
	// Shutdown is called by App.Shutdown after the lifespan shutdown functions ran.
	Shutdown(ctx context.Context)
}

// RequestObserver is the per-request side of Instrumentation. Every method is called on
// the goroutine that handles the request, except Operation for
// TelemetryOperationBackgroundTask, which is called on the goroutine of the tasks (after
// the response).
type RequestObserver interface {
	// Operation starts an operation span. function is the symbol of the function that
	// the operation runs (FastAPI: code.function.name). It returns the context to run the
	// operation with, in which the span is current, and the function that ends the span:
	// err is nil when the operation succeeded, the error it returned, or the error of the
	// panic when it panicked (the panic goes on).
	Operation(ctx context.Context, op TelemetryOperation, function string) (context.Context, func(err error))
	// RouteSelected is called by the router when it selected a route, including the
	// partial match that answers 405 and the redirect of redirect_slashes. route is the
	// path format of the route ("/items/{item_id}"); mount says that it is a mount
	// ("/sub/{path}"), which the implementation turns into a prefix of what the mounted
	// app selects.
	RouteSelected(route string, mount bool)
	// ValidationFailed is called when the input of the request is invalid, with the
	// *exceptions.RequestValidationError or *exceptions.WebSocketRequestValidationError
	// that is raised (FastAPI: _validation_failed).
	ValidationFailed(ctx context.Context, err error)
	// Exception is called for an error that reached the layer below the server-error
	// layer (FastAPI: ExceptionTelemetryMiddleware): one that no exception handler
	// answered. stack is the stack of the panic, nil when there is none.
	Exception(ctx context.Context, err error, stack []byte)
	// Data returns the data of the request that is being handled (FastAPI:
	// get_telemetry_data), nil once the request has finished. The core writes the
	// fields of the returned value on the goroutine of the request; see
	// TelemetryData for how it may be read.
	Data() *TelemetryData
}

// TelemetryData is the local data of a request or connection, for synchronous
// OpenTelemetry processors (FastAPI: fastapi.telemetry.TelemetryData). The core fills
// the fields in as it goes; treat them as read-only and apply your capture and
// redaction rules before exporting any of them. The telemetry package returns it from
// GetTelemetryData.
//
// Concurrency: the fields are plain fields, written without synchronization by the
// goroutine that handles the request (Request or WebSocket when the route handler
// starts; Body, Values and Errors when the input has been read, or when it failed
// validation). Read the data synchronously, on that goroutine: from a log or span
// processor that is called while the request is handled (from the handler, a
// dependency or a middleware, with the context of the request). A goroutine that the
// handler starts, or an asynchronous processor that reads the data later, must not read
// the fields unless it is ordered after the writes by other synchronization, for
// example by being started after the input was read; the type has no lock and no
// copy-on-read. The values the fields refer to (the body, the input struct, the errors)
// are not copied either, so a handler that changes them is seen by the reader.
// FastAPI's get_telemetry_data has the same contract: read the data synchronously while
// the request is handled.
type TelemetryData struct {
	// Request is the request, set when the route handler starts.
	Request *Request
	// WebSocket is the connection, set when the route handler starts.
	WebSocket *WebSocket
	// Body is what the route read of the body before it validated the parameters: the
	// decoded JSON, the raw bytes or the form data; nil when there is no body.
	Body any
	// Values is the input struct of the handler (a pointer to it), set after the
	// dependencies were resolved and only when they were without errors (FastAPI: the
	// original parsed arguments).
	Values any
	// Errors are the validation errors of the request, including the original input
	// values.
	Errors []schema.ErrorDetail
}

type observerKey struct{}

// ObserveRequest returns r served with obs as its observer: the context carries it
// (RequestObserverFromContext), the request's connection info is marked as observed so that the
// router and the pipeline report to it (also those of an App mounted in this one, which has
// no Instrumentation of its own), and background tasks started from the request are
// reported as TelemetryOperationBackgroundTask. It is for Instrumentation implementations, called
// from the layer that Wrap returns.
func ObserveRequest(r *http.Request, obs RequestObserver) *http.Request {
	ci := conninfo.Of(r)
	if ci == nil {
		ci = &conninfo.Info{}
		r = conninfo.With(r, ci)
	}
	ci.Observer = obs
	return r.WithContext(withObserver(r.Context(), obs))
}

// IsObserved reports whether an Instrumentation already observes r, which a Wrap layer
// asks to leave an App mounted in an observed one alone.
func IsObserved(r *http.Request) bool { return observerIn(conninfo.Of(r)) != nil }

// observerIn returns the observer that ObserveRequest installed in ci, or nil.
func observerIn(ci *conninfo.Info) RequestObserver {
	if ci == nil || ci.Observer == nil {
		return nil
	}
	obs, _ := ci.Observer.(RequestObserver)
	return obs
}

// withObserver is the context part of ObserveRequest.
func withObserver(ctx context.Context, obs RequestObserver) context.Context {
	ctx = context.WithValue(ctx, observerKey{}, obs)
	return afterresp.WithTaskHook(ctx, func(ctx context.Context, task func(context.Context) error) (context.Context, func(error)) {
		ctx, end := obs.Operation(ctx, TelemetryOperationBackgroundTask, taskSymbol(task))
		return ctx, func(err error) {
			// The observer is told what the task did, not the wrapper of the response
			// classes.
			var be *responses.BackgroundError
			if errors.As(err, &be) {
				if be.Panic != nil {
					err = errorOf(be.Panic)
				} else {
					err = be.Err
				}
			}
			end(err)
		}
	})
}

// RequestObserverFromContext returns the observer of the request context, or nil (see
// ObserveRequest). Log processors that receive the context of a record use it to reach
// the data of the request.
func RequestObserverFromContext(ctx context.Context) RequestObserver {
	obs, _ := ctx.Value(observerKey{}).(RequestObserver)
	return obs
}

// taskSymbol is the symbol of a background task: the function that AddTask was given.
func taskSymbol(task func(context.Context) error) string {
	if info, err := reflectx.FuncOf(task); err == nil {
		return info.Symbol
	}
	return reflect.TypeOf(task).String()
}

// Telemetry installs an Instrumentation, which observes the requests of the App with
// traces, metrics and logs (FastAPI: FastAPI(telemetry={...}); the telemetry package
// provides the OpenTelemetry implementation). A nil Instrumentation is ignored.
func Telemetry(inst Instrumentation) AppOption {
	return appOption(func(c *appConfig) { c.instr = inst })
}

// exceptionTelemetryLayer is FastAPI's ExceptionTelemetryMiddleware: between the
// server-error layer and the rest of the stack, it hands every error that the layers
// below did not answer to the observer, and raises it again.
func (a *App) exceptionTelemetryLayer() Middleware {
	if a.cfg.instr == nil {
		return nil
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				observeException(r.Context(), v)
				panic(v)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// observeException reports the panic value v to the observer of ctx. http.ErrAbortHandler
// is net/http's way to abort a response, not an error of the application.
func observeException(ctx context.Context, v any) {
	obs := RequestObserverFromContext(ctx)
	if obs == nil {
		return
	}
	val, pe := panicValue(v)
	if val == http.ErrAbortHandler {
		return
	}
	var stack []byte
	if pe != nil {
		stack = pe.Stack
	} else {
		stack = srverr.NewPanicError(v).Stack
	}
	obs.Exception(ctx, errorOf(v), stack)
}

// observeOp runs f as the operation op of the request that obs observes. With a nil obs
// it only calls f, without allocating.
func observeOp[T any](ctx context.Context, obs RequestObserver, op TelemetryOperation, function string, f func(ctx context.Context) (T, error)) (v T, err error) {
	if obs == nil {
		return f(ctx)
	}
	ctx, end := obs.Operation(ctx, op, function)
	done := false
	defer func() {
		if done {
			end(opError(err))
			return
		}
		// A panic, or runtime.Goexit: the operation failed, and whatever it was goes on.
		if p := recover(); p != nil {
			end(errorOf(p))
			panic(p)
		}
		end(errGoexit)
	}()
	v, err = f(ctx)
	done = true
	return v, err
}

// opFunction is the function name that the operations of a route report: the symbol of
// the handler, or its name when it has none.
func opFunction(e *routeEntry) string {
	if s := e.fn.Symbol; s != "" {
		return s
	}
	return e.funcName()
}

// recordInput puts what the binder read into the telemetry data of the request
// (FastAPI: telemetry_data.body, .values and .errors).
func (p *routePlan) recordInput(obs RequestObserver, res *params.BindResult, err error) {
	d := obs.Data()
	if d == nil {
		return
	}
	d.Body = res.Body.Value()
	d.Errors = res.Errs
	if err == nil && len(res.Errs) == 0 && res.In.IsValid() {
		d.Values = res.In.Addr().Interface()
	}
}

// opError is the error that an operation span is ended with: a request that cannot be
// read (a body that is not valid JSON, one that is too large, a client that is gone) is
// answered by the framework with a 4xx and is not a failure of the operation.
func opError(err error) error {
	if err == nil {
		return nil
	}
	var jerr *params.BodyJSONError
	var mbe *http.MaxBytesError
	if errors.As(err, &jerr) || errors.As(err, &mbe) || errors.Is(err, responses.ErrClientDisconnect) {
		return nil
	}
	return err
}
