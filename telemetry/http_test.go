package telemetry_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/codes"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// The HTTP side of fastapi/tests/test_telemetry (test_http.py, test_exceptions.py,
// test_semantic_conventions.py, test_tracer.py), with in-memory exporters.

type item struct {
	ItemID int `json:"item_id"`
}

func itemApp(h *harness, extra ...telemetry.Option) *fastapi.App {
	app := h.app(extra...)
	fastapi.Get(app, "/items/{item_id}", func(_ context.Context, in struct {
		ItemID int     `path:"item_id"`
		Q      *string `query:"q"`
	}) (item, error) {
		return item{in.ItemID}, nil
	}, fastapi.Name("read_item"))
	return app
}

func TestServerSpanNameAndAttributes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := itemApp(h)
	rec := do(app, "GET", "/items/5?q=x&sig=secret&X-Amz-Signature=abc&blank=", "traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	if rec.Code != 200 || rec.Body.String() != `{"item_id":5}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	span := h.server(t)
	if span.Name != "GET /items/{item_id}" {
		t.Fatalf("name = %q", span.Name)
	}
	want := map[string]any{
		"url.scheme":                "http",
		"url.path":                  "/items/5",
		"url.query":                 "q=x&sig=REDACTED&X-Amz-Signature=REDACTED&blank=",
		"http.request.method":       "GET",
		"network.protocol.version":  "1.1",
		"server.address":            "example.com",
		"server.port":               int64(80),
		"http.route":                "/items/{item_id}",
		"http.response.status_code": int64(200),
	}
	got := attrMap(span.Attributes)
	if len(got) != len(want) {
		t.Fatalf("attributes = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("attribute %s = %v (%T), want %v", k, got[k], got[k], v)
		}
	}
	if span.Status.Code != codes.Unset {
		t.Fatalf("status = %v", span.Status)
	}
	if span.InstrumentationScope.Name != "fastapi" {
		t.Fatalf("scope = %+v", span.InstrumentationScope)
	}
	// The parent comes from traceparent.
	if span.Parent.TraceID().String() != "0af7651916cd43dd8448eb211c80319c" || span.Parent.SpanID().String() != "b7ad6b7169203331" {
		t.Fatalf("parent = %v", span.Parent)
	}
	if span.SpanContext.TraceID() != span.Parent.TraceID() {
		t.Fatal("the span is not in the trace of its parent")
	}
}

func TestServerSpanOfAnUnmatchedRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, target string
		status               int
		span                 string
		route                string
	}{
		{"404", "GET", "/nothing", 404, "GET", ""},
		{"405 is routed", "POST", "/items/1", 405, "POST /items/{item_id}", "/items/{item_id}"},
		{"unknown method", "FOO", "/nothing", 404, "HTTP", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			rec := do(itemApp(h), tc.method, tc.target)
			if rec.Code != tc.status {
				t.Fatalf("= %d", rec.Code)
			}
			span := h.server(t)
			if span.Name != tc.span {
				t.Fatalf("name = %q, want %q", span.Name, tc.span)
			}
			a := attrMap(span.Attributes)
			if a["http.route"] != nilIfEmpty(tc.route) {
				t.Fatalf("http.route = %v", a["http.route"])
			}
			if a["http.response.status_code"] != int64(tc.status) {
				t.Fatalf("status = %v", a)
			}
			// A client error is not an error of the server span.
			if span.Status.Code != codes.Unset || a["error.type"] != nil {
				t.Fatalf("status = %v, %v", span.Status, a)
			}
			if tc.method == "FOO" {
				if a["http.request.method"] != "_OTHER" || a["http.request.method_original"] != "FOO" {
					t.Fatalf("attributes = %v", a)
				}
			}
		})
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func TestRedirectSlashesSelectsTheRouteItRedirectsTo(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.Get(app, "/dir/", func(context.Context, struct{}) (string, error) { return "d", nil }, fastapi.Name("dir"))
	if rec := do(app, "GET", "/dir"); rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("= %d", rec.Code)
	}
	if span := h.server(t); span.Name != "GET /dir/" {
		t.Fatalf("name = %q", span.Name)
	}
}

func TestServerErrorMarksTheSpanAndLogsTheException(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.Get(app, "/boom", func(context.Context, struct{}) (string, error) {
		return "", errors.New("database is down")
	}, fastapi.Name("boom"))
	fastapi.Get(app, "/panic", func(context.Context, struct{}) (string, error) {
		panic("kaboom")
	}, fastapi.Name("panics"))
	for _, path := range []string{"/boom", "/panic"} {
		h.spans.Reset()
		if rec := do(app, "GET", path); rec.Code != 500 {
			t.Fatalf("%s = %d", path, rec.Code)
		}
		span := h.server(t)
		a := attrMap(span.Attributes)
		if span.Status.Code != codes.Error {
			t.Fatalf("%s: status = %v", path, span.Status)
		}
		if a["http.response.status_code"] != int64(500) || a["http.route"] != path {
			t.Fatalf("%s: attributes = %v", path, a)
		}
		if a["error.type"] == nil || a["error.type"] == "500" {
			t.Fatalf("%s: error.type = %v: the exception type is known", path, a["error.type"])
		}
	}
	recs := h.logs.byEvent("http.server.request.exception")
	if len(recs) != 2 {
		t.Fatalf("%d exception logs", len(recs))
	}
	r := recs[0]
	attrs := recordAttrs(r)
	if r.SeverityText() != "ERROR" || r.Severity().String() != "ERROR" {
		t.Fatalf("severity = %v %q", r.Severity(), r.SeverityText())
	}
	if attrs["http.route"] != "/boom" || attrs["exception.message"] != "database is down" || attrs["exception.type"] == nil {
		t.Fatalf("attributes = %v", attrs)
	}
	if st, _ := attrs["exception.stacktrace"].(string); st == "" {
		t.Fatalf("no stack trace in %v", attrs)
	}
	if r.Body().AsString() != "Unhandled exception in FastAPI request" {
		t.Fatalf("body = %v", r.Body())
	}
	// The log is linked to the trace of the request.
	if !r.TraceID().IsValid() {
		t.Fatal("the log is not linked to the trace")
	}
}

func TestHandledErrorsAreNotErrors(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.Get(app, "/denied", func(context.Context, struct{}) (string, error) {
		return "", fastapi.NewHTTPException(http.StatusBadRequest, "nope")
	}, fastapi.Name("denied"))
	if rec := do(app, "GET", "/denied"); rec.Code != 400 {
		t.Fatalf("= %d", rec.Code)
	}
	for _, s := range h.finished() {
		if s.Status.Code != codes.Unset || len(s.Events) != 0 {
			t.Fatalf("span %s: status %v, events %v", s.Name, s.Status, s.Events)
		}
	}
	if n := len(h.logs.all()); n != 0 {
		t.Fatalf("%d logs for a handled HTTPException", n)
	}
}

func TestValidationFailureLogsTheCountNotTheInput(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rec := do(itemApp(h), "GET", "/items/not-a-number?q=secret")
	if rec.Code != 422 {
		t.Fatalf("= %d", rec.Code)
	}
	logs := h.logs.byEvent("fastapi.validation.failed")
	if len(logs) != 1 {
		t.Fatalf("%d validation logs: %v", len(logs), h.logs.all())
	}
	r := logs[0]
	attrs := recordAttrs(r)
	if r.SeverityText() != "WARN" || r.Severity().String() != "WARN" || r.Body().AsString() != "Request validation failed" {
		t.Fatalf("record = %v %q %v", r.Severity(), r.SeverityText(), r.Body())
	}
	if attrs["fastapi.validation.error_count"] != int64(1) || attrs["http.route"] != "/items/{item_id}" || len(attrs) != 2 {
		t.Fatalf("attributes = %v", attrs)
	}
	if span := h.server(t); span.Status.Code != codes.Unset {
		t.Fatalf("a validation failure is not an error: %v", span.Status)
	}
}

func TestOperationSpans(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	type user struct{ Name string }
	fastapi.Provide(app, func(context.Context, struct{}) (user, error) { return user{"private argument"}, nil })
	var depBaggage, endpointBaggage string
	fastapi.Get(app, "/", func(ctx context.Context, in struct {
		U user `depends:""`
	}) (string, error) {
		endpointBaggage = baggage.FromContext(ctx).Member("example").Value()
		return "ok", nil
	}, fastapi.Name("index"))
	_ = depBaggage
	rec := do(app, "GET", "/", "baggage", "example=value")
	if rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if endpointBaggage != "value" {
		t.Fatalf("baggage in the handler = %q", endpointBaggage)
	}
	server := h.server(t)
	var children tracetest.SpanStubs
	for _, s := range h.finished() {
		if s.Name != server.Name {
			children = append(children, s)
		}
	}
	names := spanNames(children)
	slices.Sort(names)
	if !slices.Equal(names, []string{"fastapi.dependencies", "fastapi.endpoint", "fastapi.serialization"}) {
		t.Fatalf("children = %v", names)
	}
	for _, c := range children {
		if c.Parent.SpanID() != server.SpanContext.SpanID() || c.SpanContext.TraceID() != server.SpanContext.TraceID() {
			t.Errorf("%s is not a child of the server span", c.Name)
		}
		a := attrMap(c.Attributes)
		if sym, _ := a["code.function.name"].(string); sym == "" {
			t.Errorf("%s has no code.function.name: %v", c.Name, a)
		}
		if _, ok := a["code.function.name"]; ok && len(a) != 1 {
			t.Errorf("%s: attributes = %v", c.Name, a)
		}
		if c.SpanKind != trace.SpanKindInternal {
			t.Errorf("%s: kind = %v", c.Name, c.SpanKind)
		}
	}
	// The values of the request are not exported.
	for _, s := range h.finished() {
		for _, kv := range s.Attributes {
			if kv.Value.String() == "private argument" {
				t.Fatalf("a value leaked into %s: %v", s.Name, kv)
			}
		}
	}
}

func TestOperationErrors(t *testing.T) {
	t.Parallel()
	type model struct {
		N int `json:"n" ge:"10"`
	}
	type dep struct{}
	for _, failure := range []string{"dependency", "endpoint", "serialization", "handled"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			app := h.app()
			fastapi.Provide(app, func(context.Context, struct{}) (dep, error) {
				if failure == "dependency" {
					return dep{}, errors.New("dependency failure")
				}
				return dep{}, nil
			})
			fastapi.Get(app, "/", func(context.Context, struct {
				D dep `depends:""`
			}) (model, error) {
				switch failure {
				case "endpoint":
					return model{}, errors.New("endpoint failure")
				case "handled":
					return model{}, fastapi.NewHTTPException(400, "bad")
				}
				return model{N: 1}, nil
			}, fastapi.Name("index"), fastapi.ResponseModel[model]())
			rec := do(app, "GET", "/")
			if want := map[bool]int{true: 400, false: 500}[failure == "handled"]; rec.Code != want {
				t.Fatalf("= %d, want %d", rec.Code, want)
			}
			failed := map[string]bool{}
			for _, s := range h.finished() {
				if s.Status.Code == codes.Error {
					failed[s.Name] = true
				}
				if len(s.Events) != 0 {
					t.Errorf("%s has events: %v", s.Name, s.Events)
				}
			}
			if failure == "handled" {
				if len(failed) != 0 {
					t.Fatalf("failed = %v", failed)
				}
				return
			}
			name := map[string]string{"dependency": "dependencies", "endpoint": "endpoint", "serialization": "serialization"}[failure]
			if !failed["fastapi."+name] {
				t.Fatalf("failed = %v, want fastapi.%s", failed, name)
			}
			span := failed
			_ = span
			for _, s := range h.finished() {
				if s.Name == "fastapi."+name {
					if attrMap(s.Attributes)["error.type"] == nil {
						t.Errorf("no error.type on %s: %v", s.Name, s.Attributes)
					}
				}
			}
		})
	}
}

func TestOperationSpansCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rec := do(itemApp(h, telemetry.OperationSpans(false)), "GET", "/items/1")
	if rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if got := spanNames(h.finished()); !slices.Equal(got, []string{"GET /items/{item_id}"}) {
		t.Fatalf("spans = %v", got)
	}
}

func TestMetrics(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := itemApp(h)
	for range 3 {
		do(app, "GET", "/items/1")
	}
	do(app, "GET", "/nothing")
	m := h.metrics(t)

	dur, ok := m["http.server.request.duration"]
	if !ok {
		t.Fatalf("metrics = %v", m)
	}
	if dur.Unit != "s" {
		t.Fatalf("unit = %q", dur.Unit)
	}
	hist := dur.Data.(metricdata.Histogram[float64])
	byRoute := map[string]metricdata.HistogramDataPoint[float64]{}
	for _, dp := range hist.DataPoints {
		a := attrSet(dp.Attributes)
		route, _ := a["http.route"].(string)
		byRoute[route] = dp
		if a["http.request.method"] != "GET" || a["url.scheme"] != "http" || a["network.protocol.version"] != "1.1" {
			t.Errorf("attributes = %v", a)
		}
	}
	if dp := byRoute["/items/{item_id}"]; dp.Count != 3 || attrSet(dp.Attributes)["http.response.status_code"] != int64(200) {
		t.Fatalf("data points = %+v", byRoute)
	}
	if dp := byRoute[""]; dp.Count != 1 || attrSet(dp.Attributes)["http.response.status_code"] != int64(404) {
		t.Fatalf("data points = %+v", byRoute)
	}
	wantBounds := []float64{0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 2.5, 5, 7.5, 10}
	if got := byRoute["/items/{item_id}"].Bounds; !slices.Equal(got, wantBounds) {
		t.Fatalf("bounds = %v", got)
	}

	active, ok := m["http.server.active_requests"]
	if !ok {
		t.Fatalf("metrics = %v", m)
	}
	if active.Unit != "{request}" {
		t.Fatalf("unit = %q", active.Unit)
	}
	var sum int64
	for _, dp := range active.Data.(metricdata.Sum[int64]).DataPoints {
		sum += dp.Value
		a := attrSet(dp.Attributes)
		if _, ok := a["network.protocol.version"]; ok {
			t.Errorf("active_requests has the protocol version: %v", a)
		}
	}
	if sum != 0 {
		t.Fatalf("active requests after the requests = %d", sum)
	}
}

func TestActiveRequestsWhileHandling(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	var during int64
	fastapi.Get(app, "/", func(context.Context, struct{}) (string, error) {
		for _, dp := range activeDataPoints(t, h) {
			during += dp.Value
		}
		return "ok", nil
	}, fastapi.Name("index"))
	do(app, "GET", "/")
	if during != 1 {
		t.Fatalf("active requests inside the handler = %d", during)
	}
}

func activeDataPoints(t testing.TB, h *harness) []metricdata.DataPoint[int64] {
	m, ok := h.metrics(t)["http.server.active_requests"]
	if !ok {
		return nil
	}
	return m.Data.(metricdata.Sum[int64]).DataPoints
}

func TestSignalsCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		opt                  telemetry.Option
		spans, metrics, logs bool
	}{
		{"tracing", telemetry.Tracing(false), false, true, true},
		{"metrics", telemetry.Metrics(false), true, false, true},
		{"logs", telemetry.Logs(false), true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			app := itemApp(h, tc.opt)
			fastapi.Get(app, "/boom", func(context.Context, struct{}) (string, error) { return "", errors.New("boom") }, fastapi.Name("boom"))
			do(app, "GET", "/items/1")
			do(app, "GET", "/boom")
			if got := len(h.finished()) > 0; got != tc.spans {
				t.Errorf("spans = %v", got)
			}
			if got := len(h.metrics(t)) > 0; got != tc.metrics {
				t.Errorf("metrics = %v", got)
			}
			if got := len(h.logs.all()) > 0; got != tc.logs {
				t.Errorf("logs = %v", got)
			}
		})
	}
}

func TestExclude(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := itemApp(h, telemetry.Exclude(func(r *http.Request) bool { return r.URL.Path == "/health" }))
	fastapi.Get(app, "/health", func(ctx context.Context, _ struct{}) (string, error) {
		if telemetry.GetTelemetryData(ctx) != nil {
			return "observed", nil
		}
		return "ok", nil
	}, fastapi.Name("health"))
	if rec := do(app, "GET", "/health"); rec.Code != 200 || rec.Body.String() != `"ok"` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if n := len(h.finished()); n != 0 {
		t.Fatalf("%d spans for an excluded request", n)
	}
	if n := len(h.metrics(t)); n != 0 {
		t.Fatalf("%d metrics for an excluded request", n)
	}
	do(app, "GET", "/items/1")
	if n := len(h.finished()); n == 0 {
		t.Fatal("a request that is not excluded was not observed")
	}
}

func TestTraceContextAndBaggageHeaders(t *testing.T) {
	t.Parallel()
	// Several baggage headers are one list (the baggage propagator reads the first only).
	h := newHarness(t)
	app := h.app()
	var members []string
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (string, error) {
		for _, m := range baggage.FromContext(ctx).Members() {
			members = append(members, m.Key()+"="+m.Value())
		}
		return "ok", nil
	}, fastapi.Name("index"))
	do(app, "GET", "/", "baggage", "a=1", "baggage", "b=2")
	slices.Sort(members)
	if !slices.Equal(members, []string{"a=1", "b=2"}) {
		t.Fatalf("members = %v", members)
	}
}

func TestBackgroundTasksAreSpansOfTheTrace(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.Get(app, "/", func(_ context.Context, in struct{ BG *fastapi.BackgroundTasks }) (string, error) {
		in.BG.AddTask(func(context.Context) error { return nil })
		in.BG.AddTask(func(context.Context) error { return errors.New("task failed") })
		in.BG.AddTask(func(context.Context) error { return nil })
		return "ok", nil
	}, fastapi.Name("index"))
	if rec := do(app, "GET", "/"); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if err := app.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := h.server(t)
	var tasks tracetest.SpanStubs
	for _, s := range h.finished() {
		if s.Name == "fastapi.background_task" {
			tasks = append(tasks, s)
		}
	}
	if len(tasks) != 2 {
		t.Fatalf("%d background task spans (the failure stops the rest): %v", len(tasks), spanNames(h.finished()))
	}
	var failed int
	for _, s := range tasks {
		if s.SpanContext.TraceID() != server.SpanContext.TraceID() || s.Parent.SpanID() != server.SpanContext.SpanID() {
			t.Errorf("a task is not a child of the server span: %+v", s.Parent)
		}
		if sym, _ := attrMap(s.Attributes)["code.function.name"].(string); sym == "" {
			t.Errorf("a task has no code.function.name: %v", s.Attributes)
		}
		if s.Status.Code == codes.Error {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("%d failed task spans", failed)
	}
	// The tasks run after the response: they are not part of the measured time.
	if tasks[0].StartTime.Before(server.StartTime) {
		t.Fatal("a task started before the request")
	}
}

func TestMountedApplication(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	sub := fastapi.New()
	fastapi.Get(sub, "/s/{x}", func(context.Context, struct {
		X string `path:"x"`
	}) (string, error) {
		return "s", nil
	}, fastapi.Name("s"))
	app.Mount("/sub", sub)
	if rec := do(app, "GET", "/sub/s/1"); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	span := h.server(t)
	if span.Name != "GET /sub/s/{x}" || attrMap(span.Attributes)["http.route"] != "/sub/s/{x}" {
		t.Fatalf("span = %q %v", span.Name, attrMap(span.Attributes))
	}
	// The mounted application has its own telemetry: the request is observed once.
	h2 := newHarness(t)
	outer := h2.app()
	inner := h2.app()
	fastapi.Get(inner, "/s", func(context.Context, struct{}) (string, error) { return "s", nil }, fastapi.Name("s"))
	outer.Mount("/sub", inner)
	do(outer, "GET", "/sub/s")
	if got := spanNames(h2.finished()); !slices.Contains(got, "GET /sub/s") {
		t.Fatalf("spans = %v", got)
	}
	servers := 0
	for _, s := range h2.finished() {
		if s.SpanKind == trace.SpanKindServer {
			servers++
		}
	}
	if servers != 1 {
		t.Fatalf("%d server spans for a mounted application with its own telemetry", servers)
	}
}

// A log processor that reads the data of the request when the record is emitted
// (FastAPI: get_telemetry_data(record.context), test_data.py).
type dataProcessor struct {
	seen chan *fastapi.TelemetryData
}

func (p dataProcessor) OnEmit(ctx context.Context, _ *sdklog.Record) error {
	p.seen <- telemetry.GetTelemetryData(ctx)
	return nil
}
func (dataProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }
func (dataProcessor) Shutdown(context.Context) error                         { return nil }
func (dataProcessor) ForceFlush(context.Context) error                       { return nil }

func TestTelemetryDataOfAValidationFailure(t *testing.T) {
	t.Parallel()
	proc := dataProcessor{seen: make(chan *fastapi.TelemetryData, 4)}
	h := newHarness(t, proc)
	app := h.app()
	fastapi.Post(app, "/items", func(_ context.Context, in struct {
		Body struct {
			Name string `json:"name"`
			N    int    `json:"n"`
		} `body:""`
	}) (string, error) {
		return in.Body.Name, nil
	}, fastapi.Name("create"))
	req := httptestPost("/items", `{"name":"a","n":"x"}`)
	rec := serve(app, req)
	if rec.Code != 422 {
		t.Fatalf("= %d", rec.Code)
	}
	d := <-proc.seen
	if d == nil {
		t.Fatal("no data in the context of the log record")
	}
	if d.Request == nil || d.Request.Method != "POST" {
		t.Fatalf("request = %v", d.Request)
	}
	if len(d.Errors) != 1 || d.Errors[0].Type != "int_parsing" {
		t.Fatalf("errors = %+v", d.Errors)
	}
	if d.Body == nil {
		t.Fatal("no body")
	}
	// Once the request has finished, the data is gone, also for a context that is kept.
}

func TestTelemetryDataInTheHandler(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	var kept context.Context
	var data *fastapi.TelemetryData
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int `path:"item_id"`
	}) (item, error) {
		kept, data = ctx, telemetry.GetTelemetryData(ctx)
		return item{in.ItemID}, nil
	}, fastapi.Name("read_item"))
	do(app, "GET", "/items/7")
	if data == nil || data.Request == nil || data.Values == nil || data.WebSocket != nil || len(data.Errors) != 0 {
		t.Fatalf("data = %+v", data)
	}
	if telemetry.GetTelemetryData(kept) != nil {
		t.Fatal("the data of a finished request is still there")
	}
	if telemetry.GetTelemetryData(context.Background()) != nil {
		t.Fatal("data without a request")
	}
}

func TestPropagatorOption(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := itemApp(h)
	do(app, "GET", "/items/1")
	if span := h.server(t); span.Parent.IsValid() {
		t.Fatalf("a request without traceparent has a parent: %v", span.Parent)
	}
}
