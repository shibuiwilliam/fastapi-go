// Command opentelemetry ports the FastAPI page "OpenTelemetry"
// (docs/en/docs/advanced/opentelemetry.md, docs_src/opentelemetry/tutorial001.py to
// tutorial003.py).
//
// The core of the framework does not depend on OpenTelemetry: it only has the
// fastapi.Instrumentation interface. The telemetry package implements it, and
// fastapi.Telemetry gives it to an App. With nothing more than that, an App records
//
//   - a server span "GET /items/{item_id}" for every request, with the spans of the
//     dependencies, the endpoint, the serialization and each background task below it,
//   - the metrics http.server.request.duration and http.server.active_requests,
//   - logs for validation failures and unhandled errors,
//
// into the global OpenTelemetry providers, whatever the application or a telemetry
// library configured. To ship the data to a monitoring service, set
//
//	export FASTAPI_OTEL_AUTO_CONFIGURE=true
//	export OTEL_SERVICE_NAME=my-api
//	export OTEL_EXPORTER_OTLP_ENDPOINT=https://collector.example.com
//
// and the App adds OTLP exporters when it starts (see telemetry.AutoConfigure).
//
//	go run ./examples/opentelemetry
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start item
type item struct {
	ItemID int `json:"item_id"`
}

//docs:end item

// readItem is
//
//	@app.get("/items/{item_id}")
//	async def read_item(item_id: int):
//	    return {"item_id": item_id}
//
//docs:start read-item
func readItem(_ context.Context, in struct {
	ItemID int `path:"item_id"`
}) (item, error) {
	return item{in.ItemID}, nil
}

//docs:end read-item

// tutorial001 is the App of the first page: telemetry is on by default for the global
// providers, so nothing but the Telemetry option is needed (FastAPI needs not even that).
//
//	app = FastAPI()
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New(fastapi.Telemetry(telemetry.New()))
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial001

// consoleExporter prints every span to out (the ConsoleSpanExporter of the OpenTelemetry
// Python SDK).
//
//docs:start console-exporter
type consoleExporter struct {
	mu  sync.Mutex
	out io.Writer
}

func (e *consoleExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range spans {
		fmt.Fprintf(e.out, "%s trace_id=%s span_id=%s kind=%s\n", s.Name(), s.SpanContext().TraceID(), s.SpanContext().SpanID(), s.SpanKind())
		for _, kv := range s.Attributes() {
			fmt.Fprintf(e.out, "    %s=%v\n", kv.Key, kv.Value.AsInterface())
		}
	}
	return nil
}

func (e *consoleExporter) Shutdown(context.Context) error { return nil }

//docs:end console-exporter

// spanOut is where tutorial002 prints the spans; the tests replace it.
var spanOut io.Writer = os.Stdout

// tutorial002 passes a tracer provider that prints the spans of the requests to the
// terminal. The provider is the application's: the App never shuts it down.
//
//	tracer_provider = TracerProvider()
//	tracer_provider.add_span_processor(BatchSpanProcessor(ConsoleSpanExporter()))
//	app = FastAPI(telemetry={"tracer_provider": tracer_provider})
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(&consoleExporter{out: spanOut}))
	app := fastapi.New(
		fastapi.Telemetry(telemetry.New(telemetry.WithTracerProvider(tp))),
		// The batch processor sends the spans in the background: flush them when the App
		// stops.
		fastapi.Lifespan(func(context.Context, *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
			return nil, tp.Shutdown, nil
		}),
	)
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial002

// tutorial003 records the HTTP request span only: no spans for the dependencies, the
// endpoint, the serialization and the background tasks.
//
//	app = FastAPI(telemetry={"operation_spans": False})
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New(fastapi.Telemetry(telemetry.New(telemetry.OperationSpans(false))))
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial003

// healthApp is the example of the "Choose what to record" section: metrics only, and
// no telemetry for the health checks.
//
//	app = FastAPI(telemetry={"tracing": False, "exclude": lambda scope: scope["path"] == "/health"})
//
//docs:start health
func healthApp() *fastapi.App {
	app := fastapi.New(fastapi.Telemetry(telemetry.New(
		telemetry.Tracing(false),
		telemetry.Exclude(func(r *http.Request) bool { return r.URL.Path == "/health" }),
	)))
	fastapi.Get(app, "/health", func(context.Context, struct{}) (string, error) { return "ok", nil }, fastapi.Name("health"))
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Name("read_item"))
	return app
}

//docs:end health

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002, "003": tutorial003}

//docs:start main
func main() {
	uvicorn.Main(tutorial001())
}

//docs:end main
