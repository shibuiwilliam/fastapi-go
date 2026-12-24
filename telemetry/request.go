package telemetry

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// reqState is the RequestObserver of one observed request or connection (FastAPI:
// _RequestTelemetry).
type reqState struct {
	t          *Instrumentation
	isWS       bool
	rpc        bool // a gRPC call (rpc.go): the route is the method of the call
	spanMethod string
	span       trace.Span   // nil when tracing is off
	opTracer   trace.Tracer // nil when tracing or operation spans are off
	logger     log.Logger   // nil when logs are off

	data atomic.Pointer[fastapi.TelemetryData]

	mu          sync.Mutex
	route       string
	rpcMethod   string // the method that grpcx selected, "pkg.Service/Method"; "" if none
	mountPrefix string
	exceptions  []error
}

var _ fastapi.RequestObserver = (*reqState)(nil)

// noEnd is the end function of an operation that has no span.
func noEnd(error) {}

// Operation implements fastapi.RequestObserver (FastAPI: _operation). HTTPException,
// validation errors, WebSocketException and the normal closes of a WebSocket are the
// ways a request is answered, not failures of the operation; a failing background task is
// always one.
func (s *reqState) Operation(ctx context.Context, op fastapi.TelemetryOperation, function string) (context.Context, func(error)) {
	if s.opTracer == nil {
		return ctx, noEnd
	}
	var opts []trace.SpanStartOption
	if function != "" { // an operation that no function stands for (graphql.parse) has no symbol
		opts = append(opts, trace.WithAttributes(attribute.String("code.function.name", function)))
	}
	ctx, span := s.opTracer.Start(ctx, "fastapi."+string(op), opts...)
	return ctx, func(err error) {
		if err != nil && (op == fastapi.TelemetryOperationBackgroundTask || !isAnswer(err)) {
			span.SetAttributes(attribute.String("error.type", errorType(err)))
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
}

// isAnswer reports whether err is a way of answering a request that is not a failure: an
// HTTPException, a validation error, a WebSocketException, or the client closing a
// WebSocket normally.
func isAnswer(err error) bool {
	var he *fastapi.HTTPException
	var rve *fastapi.RequestValidationError
	var we *fastapi.WebSocketException
	var wve *fastapi.WebSocketRequestValidationError
	return errors.As(err, &he) || errors.As(err, &rve) || errors.As(err, &we) || errors.As(err, &wve) || normalDisconnect(err)
}

// normalDisconnect reports whether err is the client closing a WebSocket with 1000
// (normal) or 1001 (going away).
func normalDisconnect(err error) bool {
	var wd *fastapi.WebSocketDisconnect
	return errors.As(err, &wd) && (wd.Code == 1000 || wd.Code == 1001)
}

// RouteSelected implements fastapi.RequestObserver (FastAPI: _route_selected). A mount's
// format ends in /{path}; the prefix is kept, and what the mounted app selects is added
// to it.
func (s *reqState) RouteSelected(route string, mount bool) {
	if route == "" {
		return
	}
	if s.rpc {
		s.rpcSelected(route)
		return
	}
	s.mu.Lock()
	if mount {
		s.mountPrefix += strings.TrimSuffix(route, "/{path}")
		s.route = s.mountPrefix + "/{path}"
	} else {
		s.route = s.mountPrefix + route
	}
	full := s.route
	s.mu.Unlock()
	if s.span != nil {
		s.span.SetAttributes(attribute.String("http.route", full))
		s.span.SetName(s.spanMethod + " " + full)
	}
}

// routeAttribute is the attribute that tells the logs of a request which route it was
// handled by: http.route, or rpc.method for a gRPC call. ok is false when none is known yet.
func (s *reqState) routeAttribute() (kv attribute.KeyValue, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rpc {
		return attribute.String("rpc.method", s.rpcMethod), s.rpcMethod != ""
	}
	return attribute.String("http.route", s.route), s.route != ""
}

// ValidationFailed implements fastapi.RequestObserver (FastAPI: _validation_failed): the
// errors go to the data of the request, and a warning to the logs, with the number of
// errors and the route but not the invalid input.
func (s *reqState) ValidationFailed(ctx context.Context, err error) {
	var n int
	d := s.data.Load()
	switch e := err.(type) {
	case *fastapi.RequestValidationError:
		n = len(e.Errors())
		if d != nil {
			d.Body, d.Errors = e.Body, e.Errors()
		}
	case *fastapi.WebSocketRequestValidationError:
		n = len(e.Errors())
		if d != nil {
			d.Errors = e.Errors()
		}
	default:
		return
	}
	if s.logger == nil {
		return
	}
	attrs := []attribute.KeyValue{attribute.Int("fastapi.validation.error_count", n)}
	if kv, ok := s.routeAttribute(); ok {
		attrs = append(attrs, kv)
	}
	s.emit(ctx, "fastapi.validation.failed", log.SeverityWarn, "WARN", "Request validation failed", attrs)
}

// Exception implements fastapi.RequestObserver (FastAPI: _exception): an error that
// nothing answered is logged once, however many layers pass it on.
func (s *reqState) Exception(ctx context.Context, err error, stack []byte) {
	if s.isWS && normalDisconnect(err) {
		return
	}
	s.mu.Lock()
	for _, prev := range s.exceptions {
		if sameError(prev, err) {
			s.mu.Unlock()
			return
		}
	}
	s.exceptions = append(s.exceptions, err)
	s.mu.Unlock()
	if s.logger == nil {
		return
	}
	attrs := make([]attribute.KeyValue, 0, 4)
	if kv, ok := s.routeAttribute(); ok {
		attrs = append(attrs, kv)
	}
	attrs = append(attrs,
		attribute.String("exception.type", errorType(err)),
		attribute.String("exception.message", err.Error()))
	if len(stack) > 0 {
		attrs = append(attrs, attribute.String("exception.stacktrace", string(stack)))
	}
	event, body := "http.server.request.exception", "Unhandled exception in FastAPI request"
	switch {
	case s.isWS:
		event, body = "fastapi.websocket.exception", "Unhandled exception in FastAPI WebSocket connection"
	case s.rpc:
		event, body = "rpc.server.call.exception", "Unhandled exception in FastAPI gRPC call"
	}
	s.emit(ctx, event, log.SeverityError, "ERROR", body, attrs)
}

func (s *reqState) emit(ctx context.Context, event string, sev log.Severity, text, body string, attrs []attribute.KeyValue) {
	var rec log.Record
	now := time.Now()
	rec.SetEventName(event)
	rec.SetTimestamp(now)
	rec.SetObservedTimestamp(now)
	rec.SetSeverity(sev)
	rec.SetSeverityText(text)
	rec.SetBody(attribute.StringValue(body))
	rec.AddAttributes(attrs...)
	s.logger.Emit(ctx, rec)
}

// Data implements fastapi.RequestObserver; nil once the request has finished.
func (s *reqState) Data() *fastapi.TelemetryData { return s.data.Load() }

// noopObserver observes nothing. An excluded request carries it, so that an App mounted
// below does not observe the request either.
type noopObserver struct{}

func (noopObserver) Operation(ctx context.Context, _ fastapi.TelemetryOperation, _ string) (context.Context, func(error)) {
	return ctx, noEnd
}
func (noopObserver) RouteSelected(string, bool)               {}
func (noopObserver) ValidationFailed(context.Context, error)  {}
func (noopObserver) Exception(context.Context, error, []byte) {}
func (noopObserver) Data() *fastapi.TelemetryData             { return nil }
