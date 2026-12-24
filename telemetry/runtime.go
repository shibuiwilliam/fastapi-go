package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	logglobal "go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// The automatic setup (FastAPI: fastapi/telemetry/_runtime.py). When it is enabled
// (AutoConfigure, or FASTAPI_OTEL_AUTO_CONFIGURE=true) the App's startup adds OTLP
// http/protobuf exporters, configured from the OTEL_* environment variables, to the
// providers that are used; the shutdown flushes them.
//
// Existing providers and their exporters are kept. A provider that was given with
// WithTracerProvider gets one more span processor. A signal whose global provider is not
// configured gets a new SDK provider with the exporter, set as the global one. The Go
// SDK has no way to add a metric reader or a log processor to a provider that exists
// (FastAPI's Python SDK has), so a given or already configured meter or logger provider is
// left as it is, with a warning; configure its exporter yourself.

// component is what the setup added and owns: a span processor, or a provider that it
// created. force_flush at the end of the App, shutdown with Close.
type component interface {
	ForceFlush(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// registry remembers what was set up, for the whole process (FastAPI: _configured), so
// that several Apps with the same provider add one exporter, not one per App.
type setupRegistry struct {
	sync.Mutex
	configured []configured
	// owned is what the setup added, process-wide: a provider that two Apps share has one
	// exporter, which either of them flushes.
	owned []component
}

var registry setupRegistry

type configured struct {
	signal   string
	provider any
}

func (r *setupRegistry) has(signal string, p any) bool {
	for _, c := range r.configured {
		if c.signal == signal && sameProvider(c.provider, p) {
			return true
		}
	}
	return false
}

// Startup implements fastapi.Instrumentation: it runs the automatic setup, when enabled.
// A failure is logged and does not stop the App from starting (FastAPI: "FastAPI
// automatic telemetry configuration failed").
func (t *Instrumentation) Startup(ctx context.Context) {
	if err := t.configureFromEnvironment(ctx); err != nil {
		slog.WarnContext(ctx, "fastapi: automatic telemetry configuration failed", "error", err)
	}
}

// Shutdown implements fastapi.Instrumentation: it flushes what the automatic setup added,
// so that the last spans, metrics and logs of the App leave before the process ends.
func (t *Instrumentation) Shutdown(ctx context.Context) {
	registry.Lock()
	owned := append([]component(nil), registry.owned...)
	registry.Unlock()
	for _, c := range owned {
		if err := c.ForceFlush(ctx); err != nil {
			slog.WarnContext(ctx, "fastapi: telemetry cleanup failed", "error", err)
		}
	}
}

// Close stops what the automatic setup added in this process: the exporters it created and
// the providers it set as the global ones (the setup is shared by the Instrumentations of
// the process, as FastAPI's is). It never shuts a provider down that the application gave,
// nor the exporters that the application added to one. Call it when the process ends
// (FastAPI does it at exit); it is safe to call it more than once.
func (t *Instrumentation) Close(ctx context.Context) error {
	registry.Lock()
	owned := registry.owned
	registry.owned, registry.configured = nil, nil
	registry.Unlock()
	var errs []error
	for _, c := range owned {
		errs = append(errs, c.Shutdown(ctx))
	}
	return errors.Join(errs...)
}

// signalEnv is one signal of the setup.
type signalEnv struct {
	signal   string // TRACES, METRICS or LOGS
	enabled  bool
	endpoint string
}

func (t *Instrumentation) configureFromEnvironment(ctx context.Context) error {
	if !t.cfg.autoConfigure || strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return nil
	}
	var requested []signalEnv
	for _, s := range []signalEnv{
		{signal: "TRACES", enabled: t.cfg.tracing},
		{signal: "METRICS", enabled: t.cfg.metrics},
		{signal: "LOGS", enabled: t.cfg.logs},
	} {
		if !s.enabled {
			continue
		}
		endpoint, err := exportEndpoint(s.signal)
		if err != nil {
			return err
		}
		if endpoint != "" {
			s.endpoint = endpoint
			requested = append(requested, s)
		}
	}
	registry.Lock()
	defer registry.Unlock()
	var errs []error
	for _, s := range requested {
		if err := t.setUp(ctx, s); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// exportEndpoint is the OTLP endpoint of a signal from the environment: the signal's own
// variable, else the general one with /v1/<signal> added. "" means no export (no endpoint,
// or the exporter is none). Anything FastAPI cannot set up is an error.
func exportEndpoint(signal string) (string, error) {
	exporter := strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_" + signal + "_EXPORTER")))
	if exporter == "" {
		exporter = "otlp"
	}
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_" + signal + "_ENDPOINT")
	if endpoint == "" {
		if general := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); general != "" {
			endpoint = strings.TrimSuffix(general, "/") + "/v1/" + strings.ToLower(signal)
		}
	}
	if endpoint == "" || exporter == "none" {
		return "", nil
	}
	if exporter != "otlp" {
		return "", fmt.Errorf("automatic telemetry supports OTEL_%s_EXPORTER=otlp or none, not %q: configure other exporters yourself and use telemetry.AutoConfigure(false)", signal, exporter)
	}
	protocol := os.Getenv("OTEL_EXPORTER_OTLP_" + signal + "_PROTOCOL")
	if protocol == "" {
		protocol = os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	if protocol != "" && protocol != "http/protobuf" {
		return "", fmt.Errorf("automatic telemetry requires the OTLP http/protobuf protocol, not %q: configure other transports yourself and use telemetry.AutoConfigure(false)", protocol)
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("invalid OTLP %s endpoint %q: use an absolute HTTP or HTTPS URL", strings.ToLower(signal), endpoint)
	}
	return endpoint, nil
}

// setUp adds the exporter of one signal (registry is locked).
func (t *Instrumentation) setUp(ctx context.Context, s signalEnv) error {
	switch s.signal {
	case "TRACES":
		return t.setUpTraces(ctx, s.endpoint)
	case "METRICS":
		return t.setUpMetrics(ctx, s.endpoint)
	default:
		return t.setUpLogs(ctx, s.endpoint)
	}
}

// own records c (registry is locked).
func (t *Instrumentation) own(c component) { registry.owned = append(registry.owned, c) }

func (t *Instrumentation) setUpTraces(ctx context.Context, endpoint string) error {
	provider, explicit := t.tracerProviderNow()
	if registry.has("TRACES", provider) {
		return nil
	}
	exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint))
	if err != nil {
		return err
	}
	if !explicit && unconfigured(provider) {
		tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp))
		otel.SetTracerProvider(tp)
		if cur := otel.GetTracerProvider(); sameProvider(cur, tp) {
			registry.configured = append(registry.configured, configured{"TRACES", tp})
			t.own(tp)
			return nil
		}
		// Another component set the global provider in the meantime: ours is closed and the
		// exporter goes to theirs.
		_ = tp.Shutdown(ctx)
		provider = otel.GetTracerProvider()
		if exp, err = otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint)); err != nil {
			return err
		}
	}
	reg, ok := provider.(interface {
		RegisterSpanProcessor(sdktrace.SpanProcessor)
	})
	if !ok {
		_ = exp.Shutdown(ctx)
		return fmt.Errorf("the configured tracer provider %T does not support adding an OTLP exporter: configure its export yourself and use telemetry.AutoConfigure(false)", provider)
	}
	sp := sdktrace.NewBatchSpanProcessor(exp)
	reg.RegisterSpanProcessor(sp)
	registry.configured = append(registry.configured, configured{"TRACES", provider})
	t.own(sp)
	return nil
}

func (t *Instrumentation) setUpMetrics(ctx context.Context, endpoint string) error {
	provider, explicit := t.meterProviderNow()
	if registry.has("METRICS", provider) {
		return nil
	}
	if explicit || !unconfigured(provider) {
		return fmt.Errorf("the configured meter provider %T does not support adding an OTLP exporter: configure its export yourself", provider)
	}
	exp, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(endpoint))
	if err != nil {
		return err
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp)))
	otel.SetMeterProvider(mp)
	if cur := otel.GetMeterProvider(); !sameProvider(cur, mp) {
		_ = mp.Shutdown(ctx)
		return fmt.Errorf("another component set the global meter provider (%T) during the setup: configure its export yourself", cur)
	}
	registry.configured = append(registry.configured, configured{"METRICS", mp})
	t.own(mp)
	return nil
}

func (t *Instrumentation) setUpLogs(ctx context.Context, endpoint string) error {
	provider, explicit := t.loggerProviderNow()
	if registry.has("LOGS", provider) {
		return nil
	}
	if explicit || !unconfigured(provider) {
		return fmt.Errorf("the configured logger provider %T does not support adding an OTLP exporter: configure its export yourself", provider)
	}
	exp, err := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(endpoint))
	if err != nil {
		return err
	}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)))
	logglobal.SetLoggerProvider(lp)
	if cur := logglobal.GetLoggerProvider(); !sameProvider(cur, lp) {
		_ = lp.Shutdown(ctx)
		return fmt.Errorf("another component set the global logger provider (%T) during the setup: configure its export yourself", cur)
	}
	registry.configured = append(registry.configured, configured{"LOGS", lp})
	t.own(lp)
	return nil
}
