package telemetry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// The cost of the layer. Off is an App without Telemetry; Unconfigured has the layer but
// no provider is configured, so no request is observed (it must not allocate more than
// Off); Observed records everything into in-memory providers.

type discard struct{ h http.Header }

func (d *discard) Header() http.Header         { return d.h }
func (d *discard) Write(p []byte) (int, error) { return len(p), nil }
func (d *discard) WriteHeader(int)             {}

func benchApp(opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	fastapi.Get(app, "/items/{item_id}", func(_ context.Context, in struct {
		ItemID int `path:"item_id"`
	}) (item, error) {
		return item{in.ItemID}, nil
	}, fastapi.Name("read_item"))
	return app
}

func benchRun(b *testing.B, app *fastapi.App) {
	b.Helper()
	if err := app.Build(); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/items/5", nil)
	w := &discard{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		app.ServeHTTP(w, req)
	}
}

func BenchmarkOff(b *testing.B) { benchRun(b, benchApp()) }

func BenchmarkUnconfigured(b *testing.B) {
	benchRun(b, benchApp(fastapi.Telemetry(telemetry.New())))
}

func BenchmarkObserved(b *testing.B) {
	h := newHarness(b)
	benchRun(b, benchApp(fastapi.Telemetry(telemetry.New(h.options()...))))
}
