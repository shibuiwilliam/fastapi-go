package telemetry_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	logglobal "go.opentelemetry.io/otel/log/global"
	lognoop "go.opentelemetry.io/otel/log/noop"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// The automatic setup (fastapi/telemetry/_runtime.py, tests/test_telemetry/
// test_runtime.py): OTLP http/protobuf exporters from the environment, added at
// startup, flushed at shutdown. These tests set environment variables and the global
// providers, so none of them runs in parallel.

// collector is an OTLP/HTTP receiver.
type collector struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
	body  map[string]string
	types map[string]string
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{body: map[string]string{}, types: map[string]string{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.paths = append(c.paths, r.URL.Path)
		c.body[r.URL.Path] += string(b)
		c.types[r.URL.Path] = r.Header.Get("Content-Type")
		c.mu.Unlock()
		w.WriteHeader(200)
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *collector) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.paths)
	slices.Sort(out)
	return slices.Compact(out)
}

// resetGlobals puts the global providers back to "not configured".
func resetGlobals(t *testing.T) {
	t.Helper()
	reset := func() {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetMeterProvider(metricnoop.NewMeterProvider())
		logglobal.SetLoggerProvider(lognoop.NewLoggerProvider())
	}
	reset()
	t.Cleanup(reset)
}

func autoEnv(t *testing.T, endpoint string) {
	t.Helper()
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_TRACES_EXPORTER", "OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER",
		"OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_SDK_DISABLED", "FASTAPI_OTEL_AUTO_CONFIGURE"} {
		t.Setenv(k, "")
	}
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)
	t.Setenv("OTEL_SERVICE_NAME", "my-api")
}

func runApp(t *testing.T, tel *telemetry.Instrumentation) {
	t.Helper()
	app := fastapi.New(fastapi.Telemetry(tel))
	fastapi.Get(app, "/", func(context.Context, struct{}) (string, error) { return "ok", nil }, fastapi.Name("index"))
	fastapi.Get(app, "/boom", func(context.Context, struct{}) (string, error) { return "", io.ErrUnexpectedEOF }, fastapi.Name("boom"))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	do(app, "GET", "/")
	do(app, "GET", "/boom")
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAutoConfigureFromTheEnvironment(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	t.Setenv("FASTAPI_OTEL_AUTO_CONFIGURE", "true")
	resetGlobals(t)
	before := runtime.NumGoroutine()

	tel := telemetry.New()
	runApp(t, tel)
	if got, want := c.seen(), []string{"/v1/logs", "/v1/metrics", "/v1/traces"}; !slices.Equal(got, want) {
		t.Fatalf("the collector received %v, want %v", got, want)
	}
	if ct := c.types["/v1/traces"]; ct != "application/x-protobuf" {
		t.Fatalf("content type = %q", ct)
	}
	if !strings.Contains(c.body["/v1/traces"], "my-api") || !strings.Contains(c.body["/v1/traces"], "GET /") {
		t.Fatalf("the trace does not carry the service name and the span name")
	}
	if err := tel.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Everything that was started is stopped again.
	c.CloseClientConnections()
	waitFor(t, func() bool { return runtime.NumGoroutine() <= before+1 })
}

func TestAutoConfigureOffByDefault(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	resetGlobals(t)
	tel := telemetry.New()
	runApp(t, tel)
	if got := c.seen(); len(got) != 0 {
		t.Fatalf("the collector received %v without FASTAPI_OTEL_AUTO_CONFIGURE", got)
	}
	_ = tel.Close(context.Background())
}

func TestAutoConfigureExplicitValueWinsOverTheEnvironment(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	t.Setenv("FASTAPI_OTEL_AUTO_CONFIGURE", "true")
	resetGlobals(t)
	tel := telemetry.New(telemetry.AutoConfigure(false))
	runApp(t, tel)
	if got := c.seen(); len(got) != 0 {
		t.Fatalf("the collector received %v with AutoConfigure(false)", got)
	}
	_ = tel.Close(context.Background())
}

func TestAutoConfigureOptionEnablesIt(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	resetGlobals(t)
	tel := telemetry.New(telemetry.AutoConfigure(true))
	runApp(t, tel)
	if got := c.seen(); !slices.Equal(got, []string{"/v1/traces"}) {
		t.Fatalf("the collector received %v", got)
	}
	_ = tel.Close(context.Background())
}

func TestAutoConfigureAddsAnExporterToAnExplicitTracerProvider(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	resetGlobals(t)
	h := newHarness(t)
	tel := telemetry.New(h.options(telemetry.AutoConfigure(true))...)
	runApp(t, tel)
	if got := c.seen(); !slices.Equal(got, []string{"/v1/traces"}) {
		t.Fatalf("the collector received %v", got)
	}
	// The exporters that the provider had keep receiving.
	if len(h.finished()) == 0 {
		t.Fatal("the existing exporter lost the spans")
	}
	_ = tel.Close(context.Background())
	// The provider is the application's: Close leaves it running.
	_, span := h.tp.Tracer("x").Start(context.Background(), "after")
	span.End()
	if names := spanNames(h.finished()); !slices.Contains(names, "after") {
		t.Fatalf("Close shut the provider of the application down: %v", names)
	}
}

func TestAutoConfigureDoesNotAddTwiceToTheSameProvider(t *testing.T) {
	c := newCollector(t)
	autoEnv(t, c.URL)
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	resetGlobals(t)
	tp := sdktrace.NewTracerProvider()
	a := telemetry.New(telemetry.WithTracerProvider(tp), telemetry.AutoConfigure(true))
	b := telemetry.New(telemetry.WithTracerProvider(tp), telemetry.AutoConfigure(true))
	runApp(t, a)
	runApp(t, b)
	c.mu.Lock()
	n := strings.Count(c.body["/v1/traces"], "GET /boom")
	c.mu.Unlock()
	// Two apps, one request each: every span is exported once, not once per app.
	if n != 2 {
		t.Fatalf("the span of /boom was exported %d times, want 2 (one per request)", n)
	}
	_ = a.Close(context.Background())
	_ = b.Close(context.Background())
}

func TestAutoConfigureSkipsWhatItCannotSetUp(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
	}{
		{"other exporter", map[string]string{"OTEL_TRACES_EXPORTER": "console", "OTEL_METRICS_EXPORTER": "console", "OTEL_LOGS_EXPORTER": "console"}},
		{"grpc", map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc"}},
		{"bad endpoint", map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "collector:4318"}},
		{"sdk disabled", map[string]string{"OTEL_SDK_DISABLED": "true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCollector(t)
			autoEnv(t, c.URL)
			t.Setenv("FASTAPI_OTEL_AUTO_CONFIGURE", "true")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			resetGlobals(t)
			tel := telemetry.New()
			// The startup goes on (FastAPI only warns when the setup fails).
			runApp(t, tel)
			if got := c.seen(); len(got) != 0 {
				t.Fatalf("the collector received %v", got)
			}
			_ = tel.Close(context.Background())
		})
	}
}

func TestNothingIsObservedWithoutProviders(t *testing.T) {
	resetGlobals(t)
	tel := telemetry.New()
	app := fastapi.New(fastapi.Telemetry(tel))
	var data *fastapi.TelemetryData
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (string, error) {
		data = telemetry.GetTelemetryData(ctx)
		return "ok", nil
	}, fastapi.Name("index"))
	if rec := do(app, "GET", "/"); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if data != nil {
		t.Fatal("a request is observed although no provider is configured")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
