package telemetry

import (
	"context"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/log"
	logglobal "go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

const (
	// instrumentationName is the name of the instrumentation scope, the one that FastAPI
	// uses ("fastapi").
	instrumentationName = "fastapi"
	// instrumentationVersion is the version of the scope.
	instrumentationVersion = "0.1.0"
	// schemaURL is the version of the semantic conventions the attributes follow
	// (FastAPI: _SCHEMA_URL).
	schemaURL = "https://opentelemetry.io/schemas/1.44.0"
)

// Instrumentation implements fastapi.Instrumentation with OpenTelemetry (FastAPI:
// FastAPI(telemetry={...}), fastapi/telemetry/*; docs/design/telemetry.md). Give it to an
// App with fastapi.Telemetry:
//
//	tel := telemetry.New(telemetry.WithTracerProvider(tp))
//	app := fastapi.New(fastapi.Telemetry(tel))
//
// It records, for every HTTP request and WebSocket connection of the App:
//
//   - a server span named "{METHOD} {http.route}" ("WS {route}" for a WebSocket), with
//     operation spans below it for resolving the dependencies, the endpoint, the
//     serialization and each background task;
//   - for a schema mounted with graphql.Mount, an internal span for each GraphQL operation
//     ("{graphql.operation.type} {graphql.operation.name}") below the endpoint span, with
//     the steps of the compilation of a document that was not cached and, with
//     graphql.FieldSpans, a span for each resolver (see [GraphQLDocument]);
//   - the metrics http.server.request.duration and http.server.active_requests (HTTP only);
//   - logs for validation failures (a warning with the error count) and for unhandled
//     errors (an error with the exception).
//
// The providers default to the global ones. A signal whose provider is not configured
// (the global default, or a no-op provider) is not recorded; when no signal is, the
// request is not observed at all. An Instrumentation is safe for concurrent use and can
// serve several Apps.
type Instrumentation struct {
	cfg          config
	knownMethods map[string]struct{}

	tracers atomic.Pointer[tracerEntry]
	meters  atomic.Pointer[meterEntry]
	loggers atomic.Pointer[loggerEntry]
}

type config struct {
	tracerProvider trace.TracerProvider
	meterProvider  metric.MeterProvider
	loggerProvider log.LoggerProvider
	propagator     propagation.TextMapPropagator

	tracing, metrics, logs, operationSpans bool
	graphQLDocument                        bool
	autoConfigure, autoConfigureSet        bool
	exclude                                func(*http.Request) bool
}

// Option configures an Instrumentation (FastAPI: the keys of TelemetryConfig).
type Option func(*config)

// WithTracerProvider records spans with tp instead of the global tracer provider
// (FastAPI: tracer_provider).
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(c *config) { c.tracerProvider = tp }
}

// WithMeterProvider records metrics with mp instead of the global meter provider
// (FastAPI: meter_provider).
func WithMeterProvider(mp metric.MeterProvider) Option {
	return func(c *config) { c.meterProvider = mp }
}

// WithLoggerProvider records logs with lp instead of the global logger provider
// (FastAPI: logger_provider).
func WithLoggerProvider(lp log.LoggerProvider) Option {
	return func(c *config) { c.loggerProvider = lp }
}

// WithPropagator extracts the parent context of a request with p. The default is the
// global propagator, or W3C trace context and baggage when none is set (the default of
// the OpenTelemetry Python API, which FastAPI relies on).
func WithPropagator(p propagation.TextMapPropagator) Option {
	return func(c *config) { c.propagator = p }
}

// Tracing enables or disables the server spans of HTTP requests and WebSocket
// connections (FastAPI: tracing). The default is true.
func Tracing(enabled bool) Option { return func(c *config) { c.tracing = enabled } }

// Metrics enables or disables the HTTP request metrics (FastAPI: metrics). The default
// is true.
func Metrics(enabled bool) Option { return func(c *config) { c.metrics = enabled } }

// Logs enables or disables the logs of validation failures and unhandled errors
// (FastAPI: logs). The exception logs carry the message and the stack of the error,
// which can hold sensitive data: filter them with a log processor or turn the logs off.
// The default is true.
func Logs(enabled bool) Option { return func(c *config) { c.logs = enabled } }

// OperationSpans enables or disables the spans of the dependencies, the endpoint, the
// serialization and the background tasks (FastAPI: operation_spans). The default is true.
func OperationSpans(enabled bool) Option { return func(c *config) { c.operationSpans = enabled } }

// GraphQLDocument adds the text of the query to the span of a GraphQL operation as the
// attribute graphql.document (default false). The document is the query as the client
// wrote it, so it can hold sensitive values (literals in the query, and an operation name
// that identifies a person) and is long; the semantic conventions say to export it only when
// it can be redacted reliably, which a library cannot do for you. The variables of a request
// are never exported, whatever this option says. A document with variables
// ("query ($id: ID!) { user(id: $id) }") has none of their values.
func GraphQLDocument(enabled bool) Option { return func(c *config) { c.graphQLDocument = enabled } }

// AutoConfigure enables or disables adding OTLP exporters from the OTEL_* environment
// variables when the App starts (FastAPI: auto_configure). Without this option it is
// enabled by FASTAPI_OTEL_AUTO_CONFIGURE=true; an explicit value wins over the variable.
// See Startup.
func AutoConfigure(enabled bool) Option {
	return func(c *config) { c.autoConfigure, c.autoConfigureSet = enabled, true }
}

// Exclude skips the requests and connections for which f returns true (FastAPI:
// exclude, which receives the ASGI scope). A mounted App does not observe them either.
func Exclude(f func(r *http.Request) bool) Option { return func(c *config) { c.exclude = f } }

// New returns an Instrumentation. The environment variable
// OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS (a comma separated list) replaces the list of
// HTTP methods that are recorded by name; the others are recorded as _OTHER.
func New(opts ...Option) *Instrumentation {
	t := &Instrumentation{cfg: config{tracing: true, metrics: true, logs: true, operationSpans: true}}
	for _, o := range opts {
		if o != nil {
			o(&t.cfg)
		}
	}
	if !t.cfg.autoConfigureSet {
		t.cfg.autoConfigure = strings.EqualFold(strings.TrimSpace(os.Getenv("FASTAPI_OTEL_AUTO_CONFIGURE")), "true")
	}
	t.knownMethods = knownMethods(os.Getenv("OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS"))
	return t
}

var defaultMethods = []string{"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "QUERY", "TRACE"}

func knownMethods(env string) map[string]struct{} {
	m := map[string]struct{}{}
	env = strings.TrimSpace(env)
	if env == "" {
		for _, s := range defaultMethods {
			m[s] = struct{}{}
		}
		return m
	}
	for _, s := range strings.Split(env, ",") {
		if s = strings.TrimSpace(s); s != "" {
			m[s] = struct{}{}
		}
	}
	return m
}

// GetTelemetryData returns the local data of the request or connection that ctx belongs
// to (FastAPI: get_telemetry_data): the request, the body, the parsed input and the
// validation errors, as far as the request has come. It is for synchronous processors, for
// example a log processor that reads the context of the record it receives. The data is
// not added to the exported spans or logs; apply your own capture and redaction rules
// before exporting any of it. It returns nil outside an observed request and once the
// request has finished, also for a context that was kept.
//
// Read the data synchronously, on the goroutine that handles the request (see
// fastapi.TelemetryData): the fields are written by that goroutine without a lock, so a
// processor that is called from another goroutine, after the handler moved on, races with
// the writes.
func GetTelemetryData(ctx context.Context) *fastapi.TelemetryData {
	obs := fastapi.RequestObserverFromContext(ctx)
	if obs == nil {
		return nil
	}
	return obs.Data()
}

// ---------------------------------------------------------------------------
// Providers. They are looked up for every request, because the global ones can be set
// after the App was created (FastAPI: NativeTelemetry.enabled), and cached by provider.

type tracerEntry struct {
	provider trace.TracerProvider
	tracer   trace.Tracer
	active   bool
}

type meterEntry struct {
	provider metric.MeterProvider
	inst     *instruments
	active   bool
}

type loggerEntry struct {
	provider log.LoggerProvider
	logger   log.Logger
	active   bool
}

// sameProvider reports whether a and b are the same provider. Only pointers are compared,
// which is what the SDK providers are; anything else is never the same, so it is never
// served from a cache.
func sameProvider(a, b any) bool {
	ta := reflect.TypeOf(a)
	return ta != nil && ta.Kind() == reflect.Pointer && ta == reflect.TypeOf(b) && a == b
}

func (t *Instrumentation) tracerProviderNow() (trace.TracerProvider, bool) {
	if t.cfg.tracerProvider != nil {
		return t.cfg.tracerProvider, true
	}
	return otel.GetTracerProvider(), false
}

func (t *Instrumentation) meterProviderNow() (metric.MeterProvider, bool) {
	if t.cfg.meterProvider != nil {
		return t.cfg.meterProvider, true
	}
	return otel.GetMeterProvider(), false
}

func (t *Instrumentation) loggerProviderNow() (log.LoggerProvider, bool) {
	if t.cfg.loggerProvider != nil {
		return t.cfg.loggerProvider, true
	}
	return logglobal.GetLoggerProvider(), false
}

// tracer returns the tracer to use, and whether spans are recorded at all: the provider
// is configured (given, or not the unconfigured global one) and not a no-op.
func (t *Instrumentation) tracer() (trace.Tracer, bool) {
	p, explicit := t.tracerProviderNow()
	if e := t.tracers.Load(); e != nil && sameProvider(e.provider, p) {
		return e.tracer, e.active
	}
	e := &tracerEntry{provider: p, active: !isNoop(p) && (explicit || !isGlobalProxy(p))}
	if e.active {
		e.tracer = p.Tracer(instrumentationName, trace.WithInstrumentationVersion(instrumentationVersion), trace.WithSchemaURL(schemaURL))
	}
	t.tracers.Store(e)
	return e.tracer, e.active
}

func (t *Instrumentation) instruments() (*instruments, bool) {
	p, explicit := t.meterProviderNow()
	if e := t.meters.Load(); e != nil && sameProvider(e.provider, p) {
		return e.inst, e.active
	}
	e := &meterEntry{provider: p, active: !isNoop(p) && (explicit || !isGlobalProxy(p))}
	if e.active {
		e.inst = newInstruments(p.Meter(instrumentationName, metric.WithInstrumentationVersion(instrumentationVersion), metric.WithSchemaURL(schemaURL)))
	}
	t.meters.Store(e)
	return e.inst, e.inst != nil
}

func (t *Instrumentation) logger() log.Logger {
	p, explicit := t.loggerProviderNow()
	if e := t.loggers.Load(); e != nil && sameProvider(e.provider, p) {
		return e.logger
	}
	e := &loggerEntry{provider: p, active: !isNoop(p) && (explicit || !isGlobalProxy(p))}
	if e.active {
		e.logger = p.Logger(instrumentationName, log.WithInstrumentationVersion(instrumentationVersion), log.WithSchemaURL(schemaURL))
	}
	t.loggers.Store(e)
	return e.logger
}

// The providers that mean "nobody configured this": the delegating placeholders of the
// global API (until the application sets a provider) and the no-op providers (FastAPI:
// _unconfigured and the NoOp* checks). The Go API has no query for it, so the types are
// compared by name, as FastAPI does.
const (
	globalPkg    = "go.opentelemetry.io/otel/internal/global"
	globalLogPkg = "go.opentelemetry.io/otel/log/internal/global"
)

func isGlobalProxy(p any) bool {
	t := reflect.TypeOf(p)
	if t == nil {
		return true
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if p := t.PkgPath(); p != globalPkg && p != globalLogPkg {
		return false
	}
	switch t.Name() {
	case "tracerProvider", "meterProvider", "loggerProvider":
		return true
	}
	return false
}

func isNoop(p any) bool {
	t := reflect.TypeOf(p)
	if t == nil {
		return true
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.PkgPath() {
	case "go.opentelemetry.io/otel/trace/noop", "go.opentelemetry.io/otel/metric/noop", "go.opentelemetry.io/otel/log/noop":
		return true
	}
	return false
}

// unconfigured reports whether p is a provider that nobody configured: not set (a nil
// value, or the placeholder of the global API) or a no-op provider.
func unconfigured(p any) bool { return isNoop(p) || isGlobalProxy(p) }

// textMapPropagator is the propagator that extracts the parent of a request.
func (t *Instrumentation) textMapPropagator() propagation.TextMapPropagator {
	if t.cfg.propagator != nil {
		return t.cfg.propagator
	}
	if p := otel.GetTextMapPropagator(); len(p.Fields()) > 0 {
		return p
	}
	return defaultPropagator
}

var defaultPropagator = propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{})
