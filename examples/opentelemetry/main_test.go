package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The page has no golden test: FastAPI's tests/test_tutorial/test_opentelemetry checks the
// spans, which is what these tests do with an in-memory exporter.

func get(t *testing.T, app http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

// tutorial001 uses the global providers: with one set, the request is a trace.
func TestTutorial001UsesTheGlobalProviders(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })

	rec := get(t, tutorial001(), "/items/1")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"item_id":1}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	var names []string
	for _, s := range exp.GetSpans() {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	want := []string{"GET /items/{item_id}", "fastapi.dependencies", "fastapi.endpoint", "fastapi.serialization"}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("spans = %v, want %v", names, want)
	}
}

func TestTutorial002PrintsTheSpans(t *testing.T) {
	var out bytes.Buffer
	spanOut = &out
	t.Cleanup(func() { spanOut = os.Stdout })
	app := tutorial002()
	c := fastapitest.New(t, app)
	if resp := c.Get("/items/2"); resp.StatusCode != 200 {
		t.Fatalf("= %d", resp.StatusCode)
	}
	c.Close() // shuts the lifespan down, which flushes the batch processor
	got := out.String()
	for _, want := range []string{"GET /items/{item_id} trace_id=", "kind=server", "http.route=/items/{item_id}", "fastapi.endpoint trace_id="} {
		if !strings.Contains(got, want) {
			t.Fatalf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestTutorial003HasTheRequestSpanOnly(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	if rec := get(t, tutorial003(), "/items/3"); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	spans := exp.GetSpans()
	if len(spans) != 1 || spans[0].Name != "GET /items/{item_id}" {
		t.Fatalf("spans = %v", spans)
	}
}

func TestHealthChecksAreExcluded(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	app := healthApp()
	if rec := get(t, app, "/health"); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	get(t, app, "/items/1")
	if n := len(exp.GetSpans()); n != 0 {
		t.Fatalf("%d spans, with tracing off", n)
	}
}
