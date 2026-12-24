package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// Wrap implements fastapi.Instrumentation: the outermost layer of the App (FastAPI:
// NativeTelemetry.__call__). It starts the server span, counts the active request,
// installs the observer of the request and, when the request is over, ends the span and
// records the duration.
func (t *Instrumentation) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.serve(w, r, next) })
}

// instruments are the metrics of the HTTP requests.
type instruments struct {
	duration metric.Float64Histogram
	active   metric.Int64UpDownCounter
	// rpcDuration is rpc.server.call.duration, the metric of the gRPC calls (rpc.go).
	rpcDuration metric.Float64Histogram
}

// durationBuckets are the fixed bucket boundaries of http.server.request.duration, in
// seconds (FastAPI: _DURATION_BUCKETS).
var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1.0, 2.5, 5.0, 7.5, 10.0}

func newInstruments(m metric.Meter) *instruments {
	// A failure to create an instrument gives a no-op one (the API never fails), so the
	// errors need no handling here.
	d, _ := m.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of HTTP server requests."),
		metric.WithExplicitBucketBoundaries(durationBuckets...))
	a, _ := m.Int64UpDownCounter("http.server.active_requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Number of active HTTP server requests."))
	r, _ := m.Float64Histogram("rpc.server.call.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Measures the duration of an incoming Remote Procedure Call (RPC)."),
		metric.WithExplicitBucketBoundaries(durationBuckets...))
	return &instruments{duration: d, active: a, rpcDuration: r}
}

// sensitiveQueryParameters are the query parameters whose values are replaced in
// url.query (FastAPI: _SENSITIVE_QUERY_PARAMETERS; the semantic conventions of the HTTP
// server span).
var sensitiveQueryParameters = map[string]struct{}{
	"X-Amz-Signature":      {},
	"X-Amz-Credential":     {},
	"X-Amz-Security-Token": {},
	"sig":                  {},
	"X-Goog-Signature":     {},
}

func (t *Instrumentation) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if fastapi.IsObserved(r) {
		// A mounted App, or the same request served twice: one observer per request.
		next.ServeHTTP(w, r)
		return
	}
	if t.cfg.exclude != nil && t.cfg.exclude(r) {
		// Nothing is recorded, and an App mounted below must not record either.
		next.ServeHTTP(w, fastapi.ObserveRequest(r, noopObserver{}))
		return
	}
	if isGRPCRequest(r) {
		t.serveRPC(w, r, next)
		return
	}
	isWS := isWebSocketUpgrade(r)

	var tracer trace.Tracer
	tracing := false
	if t.cfg.tracing {
		tracer, tracing = t.tracer()
	}
	var inst *instruments
	metering := false
	if t.cfg.metrics && !isWS {
		inst, metering = t.instruments()
	}
	logger := t.loggerIfEnabled()
	if !tracing && !metering && logger == nil {
		next.ServeHTTP(w, r)
		return
	}

	ci := conninfo.Of(r)
	scheme := conninfo.RequestScheme(r, ci, isWS)
	originalMethod := r.Method
	method := originalMethod
	if _, ok := t.knownMethods[method]; !ok {
		method = "_OTHER"
	}
	spanMethod := method
	switch {
	case isWS:
		spanMethod = "WS"
	case method == "_OTHER":
		spanMethod = "HTTP"
	}

	// The attributes that the span and the metrics share; the route and the result are
	// added when the request ends.
	attrs := make([]attribute.KeyValue, 0, 8)
	attrs = append(attrs, attribute.String("url.scheme", scheme))
	if isWS {
		attrs = append(attrs, attribute.String("network.protocol.name", "websocket"))
	} else {
		attrs = append(attrs, attribute.String("http.request.method", method))
		if v := protocolVersion(r); v != "" {
			attrs = append(attrs, attribute.String("network.protocol.version", v))
		}
	}
	activeAttrs := make([]attribute.KeyValue, 0, 2)
	for _, kv := range attrs {
		if kv.Key != "network.protocol.version" {
			activeAttrs = append(activeAttrs, kv)
		}
	}

	ctx := r.Context()
	if metering {
		inst.active.Add(ctx, 1, metric.WithAttributes(activeAttrs...))
	}
	started := time.Now()

	st := &reqState{
		t: t, isWS: isWS, spanMethod: spanMethod, logger: logger,
		mountPrefix: strings.TrimRight(rootPath(ci), "/"),
	}
	st.data.Store(&fastapi.TelemetryData{})
	var span trace.Span
	if tracing {
		parent := t.textMapPropagator().Extract(ctx, headerCarrier(r.Header))
		spanAttrs := append(make([]attribute.KeyValue, 0, len(attrs)+6), attrs...)
		spanAttrs = append(spanAttrs, serverAttributes(r, ci, scheme)...)
		if !isWS {
			spanAttrs = append(spanAttrs, attribute.String("url.path", r.URL.Path))
			if q := r.URL.RawQuery; q != "" {
				spanAttrs = append(spanAttrs, attribute.String("url.query", redactQuery(q)))
			}
			if originalMethod != method {
				spanAttrs = append(spanAttrs, attribute.String("http.request.method_original", originalMethod))
			}
		}
		ctx, span = tracer.Start(parent, spanMethod, trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(spanAttrs...))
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
		st.finish(ctx, finishInfo{
			status: sw.status(), err: perr, disconnected: r.Context().Err() != nil,
			started: started, attrs: attrs, activeAttrs: activeAttrs, inst: inst, metering: metering,
		})
		st.data.Store(nil)
		if v != nil {
			panic(v)
		}
	}()
	next.ServeHTTP(out, r)
}

// loggerIfEnabled is the logger when logs are on and their provider is configured.
func (t *Instrumentation) loggerIfEnabled() log.Logger {
	if t.cfg.logs {
		return t.logger()
	}
	return nil
}

type finishInfo struct {
	status       int
	err          error
	disconnected bool
	started      time.Time
	attrs        []attribute.KeyValue
	activeAttrs  []attribute.KeyValue
	inst         *instruments
	metering     bool
}

// finish ends the request: the route, the status and the failure go to the attributes of
// the span and of the metrics, the span is ended and the duration recorded (FastAPI:
// finish in NativeTelemetry.__call__).
func (s *reqState) finish(ctx context.Context, f finishInfo) {
	attrs := f.attrs
	s.mu.Lock()
	route := s.route
	var lastExc error
	if n := len(s.exceptions); n > 0 {
		lastExc = s.exceptions[n-1]
	}
	s.exceptions = nil
	s.mu.Unlock()
	if route != "" {
		attrs = append(attrs, attribute.String("http.route", route))
	}
	if f.status != 0 {
		attrs = append(attrs, attribute.Int("http.response.status_code", f.status))
	}
	var failed bool
	if s.isWS {
		failed = f.err != nil || lastExc != nil
	} else {
		failed = f.err != nil || lastExc != nil || f.status == 0 || f.status >= 500
	}
	if failed {
		failure := lastExc
		if failure == nil {
			failure = f.err
		}
		var typ string
		switch {
		case failure != nil:
			typ = errorType(failure)
		case f.status != 0:
			typ = strconv.Itoa(f.status)
		case f.disconnected:
			typ = "ConnectionError"
		default:
			typ = "incomplete_response"
		}
		attrs = append(attrs, attribute.String("error.type", typ))
	}
	if s.span != nil {
		s.span.SetAttributes(attrs...)
		if failed {
			s.span.SetStatus(codes.Error, "")
		}
	}
	// Recorded while the span is current, so that exemplars can point at it.
	if f.metering {
		f.inst.duration.Record(ctx, max(0, time.Since(f.started).Seconds()), metric.WithAttributes(attrs...))
		f.inst.active.Add(ctx, -1, metric.WithAttributes(f.activeAttrs...))
	}
	if s.span != nil {
		s.span.End()
	}
}

// rootPath is the root path of the top level app (FastAPI: scope["app_root_path"], else
// ["root_path"]): the start of every route.
func rootPath(ci *conninfo.Info) string {
	if ci == nil {
		return ""
	}
	return ci.AppRoot()
}

// isWebSocketUpgrade reports whether r is a WebSocket opening handshake, which a server
// delivers to an ASGI app as a "websocket" scope.
func isWebSocketUpgrade(r *http.Request) bool {
	return headerHasToken(r.Header["Upgrade"], "websocket") && headerHasToken(r.Header["Connection"], "upgrade")
}

func headerHasToken(vals []string, token string) bool {
	for _, v := range vals {
		for part := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// protocolVersion is network.protocol.version: "1.1", "2" (what ASGI calls http_version).
func protocolVersion(r *http.Request) string {
	switch {
	case r.ProtoMajor == 0:
		return ""
	case r.ProtoMajor >= 2:
		return strconv.Itoa(r.ProtoMajor)
	}
	return fmt.Sprintf("%d.%d", r.ProtoMajor, r.ProtoMinor)
}

// serverAttributes are server.address and server.port: the authority of the Host header,
// else the address the connection was accepted on. A malformed authority gives none, and
// never fails the request.
func serverAttributes(r *http.Request, ci *conninfo.Info, scheme string) []attribute.KeyValue {
	var address string
	var port int
	if r.Host != "" {
		u, err := url.Parse("//" + r.Host)
		if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
			return nil
		}
		address = strings.ToLower(u.Hostname())
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil {
				return nil
			}
			port = n
		} else {
			port = map[string]int{"http": 80, "https": 443, "ws": 80, "wss": 443}[scheme]
		}
	} else {
		srv := conninfo.RequestServer(r, ci)
		if !srv.Has || srv.Host == "" {
			return nil
		}
		address, port = srv.Host, srv.Port
	}
	kvs := []attribute.KeyValue{attribute.String("server.address", address)}
	if port != 0 {
		kvs = append(kvs, attribute.Int("server.port", port))
	}
	return kvs
}

// redactQuery re-encodes the query with the values of the sensitive parameters replaced
// by REDACTED (FastAPI: urlencode of parse_qsl with keep_blank_values). The order and the
// repetitions are kept; an invalid escape is kept as the text it is.
func redactQuery(raw string) string {
	var b strings.Builder
	for part := range strings.SplitSeq(raw, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		name, value = unescapeQuery(name), unescapeQuery(value)
		if _, ok := sensitiveQueryParameters[name]; ok {
			value = "REDACTED"
		}
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(name))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(value))
	}
	return b.String()
}

func unescapeQuery(s string) string {
	if u, err := url.QueryUnescape(s); err == nil {
		return u
	}
	return s
}

// errorType is the error.type of an error: the package path and name of its type
// ("errors.errorString"; FastAPI: module.qualname of the exception class).
func errorType(err error) string {
	t := reflect.TypeOf(err)
	if t == nil {
		return "unknown"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Name() == "" {
		return t.String()
	}
	if t.PkgPath() == "" {
		return t.Name()
	}
	return t.PkgPath() + "." + t.Name()
}

// panicError is the error that a panic value stands for.
func panicError(v any) error {
	if err, ok := v.(error); ok {
		return err
	}
	return fmt.Errorf("panic: %v", v)
}

// headerCarrier lets the propagators read the request headers. Several headers of the
// same name are one list (FastAPI: _HeadersGetter): the baggage propagator reads only the
// first value, so the values of baggage are joined with commas.
type headerCarrier http.Header

func (c headerCarrier) Get(key string) string {
	vals := http.Header(c).Values(key)
	switch len(vals) {
	case 0:
		return ""
	case 1:
		return vals[0]
	}
	if strings.EqualFold(key, "baggage") {
		return strings.Join(vals, ",")
	}
	return vals[0]
}

func (c headerCarrier) Set(key, value string) { http.Header(c).Set(key, value) }

func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

// sameError reports whether a and b are the same error value; errors that are not
// comparable are never the same.
func sameError(a, b error) bool {
	ta := reflect.TypeOf(a)
	return ta != nil && ta == reflect.TypeOf(b) && ta.Comparable() && safeEqual(a, b)
}

func safeEqual(a, b error) (eq bool) {
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	return a == b
}
