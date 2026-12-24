package telemetry

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// The server span and the metrics of a gRPC call (docs/design/grpc.md section 9.12). A request
// whose Content-Type is application/grpc (or gRPC-Web) is recorded with the semantic
// conventions of RPC, which the schema of this package (1.44.0) defines as:
//
//   - span name: the method, "pkg.Service/Method" (rpc.method); "grpc" until the method is
//     known, and for a method that the server does not have;
//   - attributes: rpc.system.name = "grpc", rpc.method, rpc.response.status_code (the name of
//     the code: "OK", "NOT_FOUND"...), error.type (the same name, for the codes that are the
//     server's failure), server.address, server.port, network.peer.address, network.peer.port;
//   - the span status is Error for UNKNOWN, DEADLINE_EXCEEDED, UNIMPLEMENTED, INTERNAL,
//     UNAVAILABLE and DATA_LOSS, and Unset for the other codes (they are the client's);
//   - the metric rpc.server.call.duration, in seconds.
//
// The Instrumentation does not import grpc: it only looks at the Content-Type and at the
// Grpc-Status header or trailer of the response, and the method is what grpcx reports with
// RouteSelected. The metadata of the call and its messages are never recorded: the span gets
// no attribute but the ones above.

// isGRPCRequest reports whether r is a gRPC call: a POST with the Content-Type
// application/grpc, with an optional "+subtype" or ";parameters" (the same rule as grpcx's), or
// application/grpc-web and grpc-web-text.
func isGRPCRequest(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	ct := r.Header.Get("Content-Type")
	const base = "application/grpc"
	if len(ct) < len(base) || !strings.EqualFold(ct[:len(base)], base) {
		return false
	}
	rest := ct[len(base):]
	if rest == "" || rest[0] == '+' || rest[0] == ';' {
		return true
	}
	const web = "-web"
	if len(rest) < len(web) || !strings.EqualFold(rest[:len(web)], web) {
		return false
	}
	rest = rest[len(web):]
	if len(rest) >= len("-text") && strings.EqualFold(rest[:len("-text")], "-text") {
		rest = rest[len("-text"):]
	}
	return rest == "" || rest[0] == '+' || rest[0] == ';'
}

// grpcStatusNames are the names of the gRPC status codes, in the form that
// rpc.response.status_code has.
var grpcStatusNames = [...]string{
	"OK", "CANCELLED", "UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND",
	"ALREADY_EXISTS", "PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "FAILED_PRECONDITION", "ABORTED",
	"OUT_OF_RANGE", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED",
}

// serverFault reports whether a status code of a gRPC server is a failure of the server (the
// span status is Error and error.type is set) and not a way of answering the client.
func serverFault(name string) bool {
	switch name {
	case "UNKNOWN", "DEADLINE_EXCEEDED", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS":
		return true
	}
	return false
}

// rpcStatusName is the name of the status code of a finished call. The status is the
// Grpc-Status trailer, or a header when the response is Trailers-Only; both are in the header
// map of the response writer, as a declared trailer or as one with the http.TrailerPrefix. A
// response that has none was not made by a gRPC server (the HTTP status is mapped to a code
// as the gRPC specification says), or was cut off (UNKNOWN).
func rpcStatusName(h http.Header, httpStatus int) string {
	v, ok := h["Grpc-Status"]
	if !ok {
		v, ok = h[http.TrailerPrefix+"Grpc-Status"]
	}
	if ok {
		if len(v) > 0 {
			if n, err := strconv.Atoi(v[0]); err == nil && n >= 0 && n < len(grpcStatusNames) {
				return grpcStatusNames[n]
			}
		}
		return "UNKNOWN"
	}
	switch httpStatus {
	case http.StatusBadRequest:
		return "INTERNAL"
	case http.StatusUnauthorized:
		return "UNAUTHENTICATED"
	case http.StatusForbidden:
		return "PERMISSION_DENIED"
	case http.StatusNotFound:
		return "UNIMPLEMENTED"
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "UNAVAILABLE"
	}
	return "UNKNOWN"
}

// rpcSelected is RouteSelected of a gRPC call: grpcx names the method that it is going to run.
func (s *reqState) rpcSelected(route string) {
	method := strings.TrimPrefix(route, "/")
	s.mu.Lock()
	s.rpcMethod = method
	s.mu.Unlock()
	if s.span != nil {
		s.span.SetAttributes(attribute.String("rpc.method", method))
		s.span.SetName(method)
	}
}

func (t *Instrumentation) serveRPC(w http.ResponseWriter, r *http.Request, next http.Handler) {
	var tracer trace.Tracer
	tracing := false
	if t.cfg.tracing {
		tracer, tracing = t.tracer()
	}
	var inst *instruments
	metering := false
	if t.cfg.metrics {
		inst, metering = t.instruments()
	}
	logger := t.loggerIfEnabled()
	if !tracing && !metering && logger == nil {
		next.ServeHTTP(w, r)
		return
	}

	ci := conninfo.Of(r)
	started := time.Now()
	st := &reqState{t: t, rpc: true, spanMethod: "grpc", logger: logger}
	st.data.Store(&fastapi.TelemetryData{})
	ctx := r.Context()
	var span trace.Span
	if tracing {
		scheme := conninfo.RequestScheme(r, ci, false)
		attrs := make([]attribute.KeyValue, 0, 6)
		attrs = append(attrs, attribute.String("rpc.system.name", "grpc"))
		attrs = append(attrs, serverAttributes(r, ci, scheme)...)
		attrs = append(attrs, peerAttributes(r)...)
		parent := t.textMapPropagator().Extract(ctx, headerCarrier(r.Header))
		ctx, span = tracer.Start(parent, "grpc", trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attrs...))
		st.span = span
		if t.cfg.operationSpans {
			st.opTracer = tracer
		}
	}
	sw, out := newStatusWriter(w)
	r = fastapi.ObserveRequest(r.WithContext(ctx), st)

	defer func() {
		v := recover()
		var perr error
		if v != nil {
			perr = panicError(v)
		}
		st.finishRPC(ctx, rpcFinish{
			http: sw.status(), header: sw.Header(), err: perr, path: r.URL.Path, started: started, inst: inst, metering: metering,
		})
		st.data.Store(nil)
		if v != nil {
			panic(v)
		}
	}()
	next.ServeHTTP(out, r)
}

// peerAttributes are network.peer.address and network.peer.port: the client, from the address
// of the connection (not from a header).
func peerAttributes(r *http.Request) []attribute.KeyValue {
	host, port, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		return nil
	}
	kvs := []attribute.KeyValue{attribute.String("network.peer.address", host)}
	if n, err := strconv.Atoi(port); err == nil {
		kvs = append(kvs, attribute.Int("network.peer.port", n))
	}
	return kvs
}

type rpcFinish struct {
	http     int
	header   http.Header
	err      error // the panic, if the call ended with one
	path     string
	started  time.Time
	inst     *instruments
	metering bool
}

// finishRPC ends a gRPC call: the code goes to the span and the metric, the span is ended and
// the duration recorded.
func (s *reqState) finishRPC(ctx context.Context, f rpcFinish) {
	s.mu.Lock()
	method := s.rpcMethod
	s.exceptions = nil
	s.mu.Unlock()
	code := rpcStatusName(f.header, f.http)
	if f.err != nil {
		code = "INTERNAL"
	}
	failed := serverFault(code)

	// The metric and the span name the methods that the server has; a method that it does not
	// have (the route was not selected) is _OTHER, as the semantic conventions say.
	attrs := make([]attribute.KeyValue, 0, 5)
	attrs = append(attrs, attribute.String("rpc.system.name", "grpc"))
	var spanAttrs []attribute.KeyValue
	if method != "" {
		attrs = append(attrs, attribute.String("rpc.method", method))
	} else {
		attrs = append(attrs, attribute.String("rpc.method", "_OTHER"))
		spanAttrs = append(spanAttrs, attribute.String("rpc.method_original", strings.TrimPrefix(f.path, "/")))
	}
	attrs = append(attrs, attribute.String("rpc.response.status_code", code))
	if failed {
		attrs = append(attrs, attribute.String("error.type", code))
	}
	if s.span != nil {
		s.span.SetAttributes(attrs...)
		s.span.SetAttributes(spanAttrs...)
		if failed {
			s.span.SetStatus(codes.Error, "")
		}
	}
	if f.metering {
		f.inst.rpcDuration.Record(ctx, max(0, time.Since(f.started).Seconds()), metric.WithAttributes(attrs...))
	}
	if s.span != nil {
		s.span.End()
	}
}
