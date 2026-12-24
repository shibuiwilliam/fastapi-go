package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// The instrumentation hooks of the core (instrument.go). The telemetry package
// implements them with OpenTelemetry (its tests use in-memory exporters); these tests
// use a recording fake, so they show the contract that the core keeps: which hook is
// called, when, with what, and that an App without Instrumentation is not touched.

type fakeInstr struct {
	mu       sync.Mutex
	events   []string
	data     []*TelemetryData
	startups int
	stops    int
	skip     func(*http.Request) bool
	nilWrap  bool
}

func (f *fakeInstr) log(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fmt.Sprintf(format, args...))
}

func (f *fakeInstr) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

func (f *fakeInstr) Wrap(next http.Handler) http.Handler {
	if f.nilWrap {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsObserved(r) || (f.skip != nil && f.skip(r)) {
			f.log("pass-through")
			next.ServeHTTP(w, r)
			return
		}
		o := &fakeObs{f: f, data: &TelemetryData{}}
		f.mu.Lock()
		f.data = append(f.data, o.data)
		f.mu.Unlock()
		f.log("begin")
		defer f.log("finish")
		next.ServeHTTP(w, ObserveRequest(r, o))
	})
}

func (f *fakeInstr) Startup(context.Context)  { f.mu.Lock(); f.startups++; f.mu.Unlock() }
func (f *fakeInstr) Shutdown(context.Context) { f.mu.Lock(); f.stops++; f.mu.Unlock() }

type fakeObs struct {
	f    *fakeInstr
	data *TelemetryData
}

type opCtxKey struct{}

func (o *fakeObs) Operation(ctx context.Context, op TelemetryOperation, function string) (context.Context, func(error)) {
	o.f.log("start %s %s", op, shortSymbol(function))
	return context.WithValue(ctx, opCtxKey{}, string(op)), func(err error) {
		if err != nil {
			o.f.log("end %s error=%v", op, err)
			return
		}
		o.f.log("end %s", op)
	}
}

func (o *fakeObs) RouteSelected(route string, mount bool) {
	o.f.log("route %s mount=%v", route, mount)
}

func (o *fakeObs) ValidationFailed(_ context.Context, err error) {
	o.f.log("validation %T", err)
}

func (o *fakeObs) Exception(_ context.Context, err error, stack []byte) {
	o.f.log("exception %v stack=%v", err, len(stack) > 0)
}

func (o *fakeObs) Data() *TelemetryData { return o.data }

// shortSymbol is the last element of a symbol: "pkg/path.name.func1" -> "name.func1" is
// not stable across compilers, so only the part after the last "/" and the package dot.
func shortSymbol(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func instrServe(a *App, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	rec, _ := plDo(a, method, target, body, hdr...)
	return rec
}

type instrDep struct{ N int }

func TestInstrumentationOperationsOfARequest(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	var depCtx, handlerCtx any
	Provide(a, func(ctx context.Context, _ struct{}) (instrDep, error) {
		depCtx = ctx.Value(opCtxKey{})
		return instrDep{N: 7}, nil
	})
	Get(a, "/items/{id}", func(ctx context.Context, in struct {
		ID int      `path:"id"`
		D  instrDep `depends:""`
	}) (map[string]int, error) {
		handlerCtx = ctx.Value(opCtxKey{})
		return map[string]int{"id": in.ID, "n": in.D.N}, nil
	}, Name("read_item"))
	rec := instrServe(a, "GET", "/items/3", "")
	if rec.Code != 200 || rec.Body.String() != `{"id":3,"n":7}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	want := []string{
		"begin",
		"route /items/{id} mount=false",
		"start dependencies",
		"end dependencies",
		"start endpoint",
		"end endpoint",
		"start serialization",
		"end serialization",
		"finish",
	}
	if !slices.Equal(stripFn(f.snapshot()), want) {
		t.Fatalf("events = %q\nwant     %q", f.snapshot(), want)
	}
	if depCtx != "dependencies" {
		t.Fatalf("the provider ran with the context of the operation span: %v", depCtx)
	}
	if handlerCtx != "endpoint" {
		t.Fatalf("the handler ran with the context of the operation span: %v", handlerCtx)
	}
	for _, e := range f.snapshot() {
		if strings.HasPrefix(e, "start endpoint") && !strings.Contains(e, "read_item") && !strings.Contains(e, "func") {
			t.Fatalf("the operation does not name the handler: %q", e)
		}
	}
	d := f.data[0]
	if d.Request == nil || d.Values == nil || d.Errors != nil || d.WebSocket != nil {
		t.Fatalf("data = %+v", d)
	}
}

// stripFn removes the function symbol of the "start" events.
func stripFn(ev []string) []string {
	out := make([]string, len(ev))
	for i, e := range ev {
		if strings.HasPrefix(e, "start ") {
			parts := strings.Fields(e)
			e = parts[0] + " " + parts[1]
		}
		out[i] = e
	}
	return out
}

func TestInstrumentationValidationFailure(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	Post(a, "/items", func(_ context.Context, in struct {
		Body struct {
			Name string `json:"name"`
			N    int    `json:"n"`
		} `body:""`
	}) (any, error) {
		return in.Body, nil
	}, Name("create_item"))
	rec := instrServe(a, "POST", "/items", `{"name":"a","n":"x"}`, "Content-Type", "application/json")
	if rec.Code != 422 {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	want := []string{
		"begin",
		"route /items mount=false",
		"start dependencies",
		"end dependencies",
		"validation *exceptions.RequestValidationError",
		"finish",
	}
	if got := stripFn(f.snapshot()); !slices.Equal(got, want) {
		t.Fatalf("events = %q\nwant     %q", got, want)
	}
	d := f.data[0]
	if len(d.Errors) != 1 || d.Body == nil || d.Values != nil {
		t.Fatalf("data = %+v", d)
	}
}

func TestInstrumentationBadJSONIsAValidationFailureNotAnOperationError(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	Post(a, "/items", func(_ context.Context, in struct {
		Body struct{ N int } `body:""`
	}) (any, error) {
		return in.Body, nil
	}, Name("create_item"))
	rec := instrServe(a, "POST", "/items", `{"n":`, "Content-Type", "application/json")
	if rec.Code != 422 {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	got := f.snapshot()
	for _, e := range got {
		if strings.Contains(e, "error=") {
			t.Fatalf("an unreadable body is not an operation error: %q", got)
		}
	}
	if !slices.Contains(got, "validation *exceptions.RequestValidationError") {
		t.Fatalf("events = %q", got)
	}
}

func TestInstrumentationErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	for _, tc := range []struct {
		name       string
		err        error
		panics     bool
		status     int
		wantEvents []string
	}{
		{"http exception is handled and not reported", exceptions.NewHTTPException(400, "no"), false, 400,
			[]string{"end endpoint error=" + exceptions.NewHTTPException(400, "no").Error()}},
		{"error is reported", boom, false, 500, []string{"end endpoint error=boom", "exception boom stack=true"}},
		{"panic is reported", boom, true, 500, []string{"end endpoint error=boom", "exception boom stack=true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeInstr{}
			a := New(Telemetry(f))
			Get(a, "/x", func(context.Context, struct{}) (any, error) {
				if tc.panics {
					panic(tc.err)
				}
				return nil, tc.err
			}, Name("x"))
			rec := instrServe(a, "GET", "/x", "")
			if rec.Code != tc.status {
				t.Fatalf("= %d %q, want %d", rec.Code, rec.Body, tc.status)
			}
			got := f.snapshot()
			for _, w := range tc.wantEvents {
				if !slices.Contains(got, w) {
					t.Fatalf("missing %q in %q", w, got)
				}
			}
			reported := slices.ContainsFunc(got, func(e string) bool { return strings.HasPrefix(e, "exception ") })
			if reported != (tc.status == 500) {
				t.Fatalf("exception reported = %v in %q", reported, got)
			}
			if got[len(got)-1] != "finish" {
				t.Fatalf("the layer outside the server-error layer finishes last: %q", got)
			}
		})
	}
}

func TestInstrumentationSerializationFailure(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	type model struct {
		N int `json:"n" ge:"10"`
	}
	Get(a, "/x", func(context.Context, struct{}) (model, error) { return model{N: 1}, nil }, Name("x"), ResponseModel[model]())
	rec := instrServe(a, "GET", "/x", "")
	if rec.Code != 500 {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	got := f.snapshot()
	i := slices.IndexFunc(got, func(e string) bool { return strings.HasPrefix(e, "end serialization error=") })
	if i < 0 {
		t.Fatalf("the serialization span has no error: %q", got)
	}
}

func TestInstrumentationRoutes(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	Get(a, "/a", func(context.Context, struct{}) (string, error) { return "a", nil }, Name("a"))
	Get(a, "/b/", func(context.Context, struct{}) (string, error) { return "b", nil }, Name("b"))
	sub := New()
	Get(sub, "/s/{x}", func(context.Context, struct {
		X string `path:"x"`
	}) (string, error) {
		return "s", nil
	}, Name("s"))
	a.Mount("/sub", sub)
	for _, tc := range []struct {
		method, target string
		status         int
		want           string
	}{
		{"POST", "/a", 405, "route /a mount=false"},
		{"GET", "/b", 307, "route /b/ mount=false"},
		{"GET", "/nothing", 404, ""},
		{"GET", "/sub/s/1", 200, "route /sub/{path} mount=true"},
	} {
		f.events = nil
		rec := instrServe(a, tc.method, tc.target, "")
		if rec.Code != tc.status {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.target, rec.Code, tc.status)
		}
		got := f.snapshot()
		if tc.want == "" {
			if slices.ContainsFunc(got, func(e string) bool { return strings.HasPrefix(e, "route ") }) {
				t.Fatalf("%s %s selected a route: %q", tc.method, tc.target, got)
			}
			continue
		}
		if !slices.Contains(got, tc.want) {
			t.Fatalf("%s %s: missing %q in %q", tc.method, tc.target, tc.want, got)
		}
	}
	// The mounted app selects its own route, below the mount; it is not observed twice.
	f.events = nil
	instrServe(a, "GET", "/sub/s/1", "")
	got := f.snapshot()
	if !slices.Contains(got, "route /s/{x} mount=false") {
		t.Fatalf("events = %q", got)
	}
	if slices.Contains(got, "pass-through") {
		t.Fatalf("the sub-application has no instrumentation of its own: %q", got)
	}
}

func TestInstrumentationMountedAppWithItsOwnIsNotObservedTwice(t *testing.T) {
	t.Parallel()
	outer, inner := &fakeInstr{}, &fakeInstr{}
	a := New(Telemetry(outer))
	sub := New(Telemetry(inner))
	Get(sub, "/s", func(context.Context, struct{}) (string, error) { return "s", nil }, Name("s"))
	a.Mount("/sub", sub)
	if rec := instrServe(a, "GET", "/sub/s", ""); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if !slices.Contains(inner.snapshot(), "pass-through") || slices.Contains(inner.snapshot(), "begin") {
		t.Fatalf("inner = %q", inner.snapshot())
	}
	if !slices.Contains(outer.snapshot(), "begin") {
		t.Fatalf("outer = %q", outer.snapshot())
	}
}

func TestInstrumentationSkippedRequest(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{skip: func(r *http.Request) bool { return r.URL.Path == "/health" }}
	a := New(Telemetry(f))
	var sawObserver bool
	Get(a, "/health", func(ctx context.Context, _ struct{}) (string, error) {
		sawObserver = RequestObserverFromContext(ctx) != nil
		return "ok", nil
	}, Name("health"))
	if rec := instrServe(a, "GET", "/health", ""); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if sawObserver {
		t.Fatal("a request that the instrumentation did not observe has an observer")
	}
	if got := f.snapshot(); !slices.Equal(got, []string{"pass-through"}) {
		t.Fatalf("events = %q", got)
	}
}

func TestInstrumentationBackgroundTasks(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (string, error) {
		in.BG.AddTask(func(ctx context.Context) error {
			if ctx.Value(opCtxKey{}) != "background_task" {
				return errors.New("no operation context")
			}
			return nil
		})
		in.BG.AddTask(func(context.Context) error { return errors.New("task failed") })
		in.BG.AddTask(func(context.Context) error { return errors.New("never runs") })
		return "ok", nil
	}, Name("x"))
	rec := instrServe(a, "GET", "/x", "")
	if rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	var starts, ends, failed int
	for _, e := range f.snapshot() {
		switch {
		case strings.HasPrefix(e, "start background_task"):
			starts++
		case e == "end background_task":
			ends++
		case e == "end background_task error=task failed":
			failed++
		}
	}
	if starts != 2 || ends != 1 || failed != 1 {
		t.Fatalf("starts=%d ends=%d failed=%d in %q", starts, ends, failed, f.snapshot())
	}
}

func TestInstrumentationBackgroundTaskPanic(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (string, error) {
		in.BG.AddTask(func(context.Context) error { panic("kaboom") })
		return "ok", nil
	}, Name("x"))
	instrServe(a, "GET", "/x", "")
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(f.snapshot(), func(e string) bool {
		return strings.HasPrefix(e, "end background_task error=") && strings.Contains(e, "kaboom")
	}) {
		t.Fatalf("events = %q", f.snapshot())
	}
}

func TestInstrumentationLifespanHooks(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.startups != 1 || f.stops != 1 {
		t.Fatalf("startups=%d stops=%d", f.startups, f.stops)
	}
}

func TestInstrumentationNilWrapIsABuildError(t *testing.T) {
	t.Parallel()
	a := New(Telemetry(&fakeInstr{nilWrap: true}))
	if err := a.Build(); err == nil || !strings.Contains(err.Error(), "Instrumentation.Wrap") {
		t.Fatalf("Build = %v", err)
	}
}

func TestInstrumentationNilOptionIsIgnored(t *testing.T) {
	t.Parallel()
	a := New(Telemetry(nil))
	Get(a, "/x", func(context.Context, struct{}) (string, error) { return "ok", nil }, Name("x"))
	if rec := instrServe(a, "GET", "/x", ""); rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
}

func TestInstrumentationWebSocket(t *testing.T) {
	t.Parallel()
	f := &fakeInstr{}
	a := New(Telemetry(f))
	WebSocketRoute(a, "/ws/{room}", func(ctx context.Context, ws *WebSocket, in struct {
		Room string `path:"room"`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, in.Room)
	}, Name("chat"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws/r1"})
	if got := wsMustReadText(t, c); got != "r1" {
		t.Fatalf("got %q", got)
	}
	// The connection ends when the handler returned; the layer finishes after that.
	waitFor(t, func() bool { return slices.Contains(f.snapshot(), "finish") })
	want := []string{
		"begin",
		"route /ws/{room} mount=false",
		"start dependencies",
		"end dependencies",
		"start endpoint",
		"end endpoint",
		"finish",
	}
	if got := stripFn(f.snapshot()); !slices.Equal(got, want) {
		t.Fatalf("events = %q\nwant     %q", got, want)
	}
	if d := f.data[0]; d.WebSocket == nil || d.Request != nil {
		t.Fatalf("data = %+v", d)
	}
}
