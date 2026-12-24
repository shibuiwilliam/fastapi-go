package telemetry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// harness holds in-memory providers for the three signals. The reference tests
// (fastapi/tests/test_telemetry/conftest.py) do the same with an InMemorySpanExporter,
// an InMemoryMetricReader and an InMemoryLogRecordExporter.
type harness struct {
	spans  *tracetest.InMemoryExporter
	reader *sdkmetric.ManualReader
	logs   *memLogs
	tp     *sdktrace.TracerProvider
	mp     *sdkmetric.MeterProvider
	lp     *sdklog.LoggerProvider
}

func newHarness(t testing.TB, logProcessors ...sdklog.Processor) *harness {
	t.Helper()
	h := &harness{
		spans:  tracetest.NewInMemoryExporter(),
		reader: sdkmetric.NewManualReader(),
		logs:   &memLogs{},
	}
	h.tp = sdktrace.NewTracerProvider(sdktrace.WithSyncer(h.spans))
	h.mp = sdkmetric.NewMeterProvider(sdkmetric.WithReader(h.reader))
	opts := []sdklog.LoggerProviderOption{sdklog.WithProcessor(sdklog.NewSimpleProcessor(h.logs))}
	for _, p := range logProcessors {
		opts = append(opts, sdklog.WithProcessor(p))
	}
	h.lp = sdklog.NewLoggerProvider(opts...)
	t.Cleanup(func() {
		ctx := context.Background()
		_ = h.tp.Shutdown(ctx)
		_ = h.mp.Shutdown(ctx)
		_ = h.lp.Shutdown(ctx)
	})
	return h
}

// options are the providers of the harness followed by extra.
func (h *harness) options(extra ...telemetry.Option) []telemetry.Option {
	return append([]telemetry.Option{
		telemetry.WithTracerProvider(h.tp),
		telemetry.WithMeterProvider(h.mp),
		telemetry.WithLoggerProvider(h.lp),
	}, extra...)
}

func (h *harness) app(extra ...telemetry.Option) *fastapi.App {
	return fastapi.New(fastapi.Telemetry(telemetry.New(h.options(extra...)...)))
}

func (h *harness) finished() tracetest.SpanStubs { return h.spans.GetSpans() }

// server returns the server span, which must be the only one.
func (h *harness) server(t testing.TB) tracetest.SpanStub {
	t.Helper()
	var found []tracetest.SpanStub
	for _, s := range h.finished() {
		if s.SpanKind.String() == "server" {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d server spans: %v", len(found), spanNames(h.finished()))
	}
	return found[0]
}

func (h *harness) metrics(t testing.TB) map[string]metricdata.Metrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := h.reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]metricdata.Metrics{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = m
		}
	}
	return out
}

func spanNames(ss tracetest.SpanStubs) []string {
	names := make([]string, len(ss))
	for i, s := range ss {
		names[i] = s.Name
	}
	return names
}

func attrMap(kvs []attribute.KeyValue) map[string]any {
	m := map[string]any{}
	for _, kv := range kvs {
		m[string(kv.Key)] = kv.Value.AsInterface()
	}
	return m
}

func attrSet(set attribute.Set) map[string]any {
	return attrMap(set.ToSlice())
}

// memLogs is an in-memory log exporter.
type memLogs struct {
	mu      sync.Mutex
	records []sdklog.Record
}

func (m *memLogs) Export(_ context.Context, rs []sdklog.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rs {
		m.records = append(m.records, r.Clone())
	}
	return nil
}
func (m *memLogs) Shutdown(context.Context) error   { return nil }
func (m *memLogs) ForceFlush(context.Context) error { return nil }

func (m *memLogs) all() []sdklog.Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.records)
}

func (m *memLogs) byEvent(name string) []sdklog.Record {
	var out []sdklog.Record
	for _, r := range m.all() {
		if r.EventName() == name {
			out = append(out, r)
		}
	}
	return out
}

func recordAttrs(r sdklog.Record) map[string]any {
	m := map[string]any{}
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		m[string(kv.Key)] = kv.Value.AsInterface()
		return true
	})
	return m
}

func do(app http.Handler, method, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Add(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func httptestPost(target, body string) *http.Request {
	req := httptest.NewRequest("POST", target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
