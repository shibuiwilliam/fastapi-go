package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The cost of the instrumentation hooks (instrument.go). An App without Instrumentation
// must not pay for them: BenchmarkInstrumentationOff is the same request as
// BenchmarkHello and has the same allocs/op, and TestObserveOpWithoutObserverAllocatesNothing
// pins the helper that every operation goes through. BenchmarkInstrumentationQuiet is the
// cost of the hooks themselves, with an Instrumentation that records nothing.

func benchInstrApp(opts ...AppOption) *App {
	a := New(opts...)
	Get(a, "/", func(context.Context, struct{}) (benchHello, error) { return benchHello{"Hello World"}, nil }, Name("root"))
	return a
}

func BenchmarkInstrumentationOff(b *testing.B) {
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, benchInstrApp(), func() *http.Request { return req })
}

func BenchmarkInstrumentationQuiet(b *testing.B) {
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, benchInstrApp(Telemetry(quietInstr{})), func() *http.Request { return req })
}

// quietInstr observes every request and records nothing.
type quietInstr struct{}

func (quietInstr) Startup(context.Context)  {}
func (quietInstr) Shutdown(context.Context) {}
func (quietInstr) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, ObserveRequest(r, quietObs{}))
	})
}

type quietObs struct{}

func (quietObs) Operation(ctx context.Context, _ TelemetryOperation, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (quietObs) RouteSelected(string, bool)               {}
func (quietObs) ValidationFailed(context.Context, error)  {}
func (quietObs) Exception(context.Context, error, []byte) {}
func (quietObs) Data() *TelemetryData                     { return nil }

func TestObserveOpWithoutObserverAllocatesNothing(t *testing.T) {
	ctx := context.Background()
	x := 41
	n := testing.AllocsPerRun(1000, func() {
		v, err := observeOp(ctx, nil, TelemetryOperationEndpoint, "f", func(context.Context) (int, error) { return x + 1, nil })
		if v != 42 || err != nil {
			t.Fatal(v, err)
		}
	})
	if n != 0 {
		t.Fatalf("observeOp without an observer allocated %v times per call", n)
	}
}
