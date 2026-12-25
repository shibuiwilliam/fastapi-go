package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Unit tests of the request pipeline for what the golden test (pipeline_golden_test.go)
// cannot show: errors that are not responses, the plan's decisions, the order of the
// work, background tasks and the build-time checks.

func plDo(a *App, method, target string, body string, hdr ...string) (*httptest.ResponseRecorder, *collector) {
	c := &collector{}
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := serveWithReporter(a, c, req)
	return rec, c
}

func plBuild(t *testing.T, a *App) {
	t.Helper()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
}

// ---- errors -------------------------------------------------------------------

func TestPipelineHandlerErrorKinds(t *testing.T) {
	t.Parallel()
	type wrapped struct{ error }
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
		report bool
	}{
		{"http exception", exceptions.NewHTTPException(404, "gone"), 404, `{"detail":"gone"}`, false},
		{"wrapped http exception", fmt.Errorf("outer: %w", exceptions.NewHTTPException(409, "clash")), 409, `{"detail":"clash"}`, false},
		{"joined http exception", errors.Join(errors.New("x"), exceptions.NewHTTPException(410, "old")), 410, `{"detail":"old"}`, false},
		{"plain error", errors.New("boom"), 500, "Internal Server Error", true},
		{"wrapper of a plain error", wrapped{errors.New("boom")}, 500, "Internal Server Error", true},
		{"max bytes", &http.MaxBytesError{Limit: 10}, 413, `{"detail":"Content Too Large"}`, false},
		{"wrapped max bytes", fmt.Errorf("read: %w", &http.MaxBytesError{Limit: 10}), 413, `{"detail":"Content Too Large"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			Get(a, "/x", func(context.Context, struct{}) (any, error) { return nil, tc.err }, Name("x"))
			rec, c := plDo(a, "GET", "/x", "")
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Fatalf("= %d %q, want %d %q", rec.Code, rec.Body, tc.status, tc.body)
			}
			if (len(c.errs) > 0) != tc.report {
				t.Fatalf("reported %v, want reported=%v", c.errs, tc.report)
			}
		})
	}
}

func TestPipelineHandlerPanic(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (any, error) { panic("handler exploded") }, Name("x"))
	rec, c := plDo(a, "GET", "/x", "")
	if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "handler exploded") {
		t.Fatalf("reported %v", c.errs)
	}
}

func TestPipelineHTTPExceptionBodyless(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (any, error) {
		return nil, &exceptions.HTTPException{StatusCode: 304, Detail: "ignored", Headers: map[string]string{"ETag": "abc"}}
	}, Name("x"))
	rec, _ := plDo(a, "GET", "/x", "")
	if rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("ETag") != "abc" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// plFailReader fails after n bytes with err.
type plFailReader struct {
	n   int
	err error
}

func (r *plFailReader) Read(p []byte) (int, error) {
	if r.n > 0 {
		k := min(len(p), r.n)
		for i := range k {
			p[i] = ' '
		}
		r.n -= k
		return k, nil
	}
	return 0, r.err
}

func TestPipelineClientDisconnectWritesNothing(t *testing.T) {
	t.Parallel()
	called := false
	a := New()
	Post(a, "/x", func(_ context.Context, in struct {
		B pgBody `body:""`
	}) (any, error) {
		called = true
		return nil, nil
	}, Name("x"))
	req := httptest.NewRequest("POST", "/x", &plFailReader{n: 3, err: io.ErrUnexpectedEOF})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if called || rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Fatalf("called=%v body=%q header=%v: a disconnected client gets no response", called, rec.Body, rec.Header())
	}
}

func TestPipelineBodyLimit(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/x", func(_ context.Context, in struct {
		B pgBody `body:""`
	}) (any, error) {
		return nil, nil
	}, Name("x"))
	req := httptest.NewRequest("POST", "/x", strings.NewReader(`{"n":1,"label":"aaaaaaaaaaaaaaaaaaaa"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	req.Body = http.MaxBytesReader(rec, req.Body, 8)
	a.ServeHTTP(rec, req)
	if rec.Code != 413 || rec.Body.String() != `{"detail":"Content Too Large"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

func TestPipelineBodyIsReadBeforeTheHandlerAndOnce(t *testing.T) {
	t.Parallel()
	reads := 0
	a := New()
	Post(a, "/x", func(_ context.Context, in struct {
		B pgBody `body:""`
		R *Request
	}) (pgBody, error) {
		// The handler can still read the body: the pipeline cached it.
		b, err := in.R.BodyBytes()
		if err != nil || len(b) == 0 {
			return pgBody{}, fmt.Errorf("body: %q %v", b, err)
		}
		return in.B, nil
	}, Name("x"))
	req := httptest.NewRequest("POST", "/x", io.NopCloser(readCounter{strings.NewReader(`{"n":2,"label":"l"}`), &reads}))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != `{"n":2,"label":"l"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if reads == 0 || reads > 2 {
		t.Fatalf("the body was read %d times", reads)
	}
}

type readCounter struct {
	r io.Reader
	n *int
}

func (c readCounter) Read(p []byte) (int, error) { *c.n++; return c.r.Read(p) }

// A handler that declares no body parameter does not read the body.
func TestPipelineNoBodyParameterLeavesBodyUntouched(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/x", func(_ context.Context, in struct{ R *Request }) (any, error) {
		b, _ := io.ReadAll(in.R.Body)
		return string(b), nil
	}, Name("x"))
	rec, _ := plDo(a, "POST", "/x", "raw payload")
	if rec.Body.String() != `"raw payload"` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

// ---- response model --------------------------------------------------------------

type plChecked struct {
	Name string `json:"name" min_length:"2"`
	Age  int    `json:"age" ge:"0"`
}

type plPlain struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func TestPipelineResponseValidationModes(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/plain", func(context.Context, struct{}) (plPlain, error) { return plPlain{"x", -1}, nil }, Name("plain"))
	Get(a, "/checked", func(context.Context, struct{}) (plChecked, error) { return plChecked{"x", 1}, nil }, Name("checked"))
	Get(a, "/checked_ok", func(context.Context, struct{}) (plChecked, error) { return plChecked{"xy", 1}, nil }, Name("checked_ok"))
	Get(a, "/list", func(context.Context, struct{}) ([]plChecked, error) {
		return []plChecked{{"ab", 1}, {"c", -2}}, nil
	}, Name("list"))
	Get(a, "/ptr_nil", func(context.Context, struct{}) (*plPlain, error) { return nil, nil }, Name("ptr_nil"))
	Get(a, "/ptr", func(context.Context, struct{}) (*plPlain, error) { return &plPlain{"p", 3}, nil }, Name("ptr"))
	plBuild(t, a)

	// A type without constraints is not validated: the response model is a no-op.
	rec, _ := plDo(a, "GET", "/plain", "")
	if rec.Code != 200 || rec.Body.String() != `{"name":"x","age":-1}` {
		t.Fatalf("/plain = %d %q", rec.Code, rec.Body)
	}
	for path, want := range map[string]string{
		"/checked": `[{"type":"string_too_short","loc":["response","name"],"msg":"String should have at least 2 characters","input":"x","ctx":{"min_length":2}}]`,
		"/list":    `[{"type":"greater_than_equal","loc":["response",1,"age"],"msg":"Input should be greater than or equal to 0","input":-2,"ctx":{"ge":0}},{"type":"string_too_short","loc":["response",1,"name"],"msg":"String should have at least 2 characters","input":"c","ctx":{"min_length":2}}]`,
	} {
		rec, c := plDo(a, "GET", path, "")
		if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
			t.Errorf("%s = %d %q", path, rec.Code, rec.Body)
		}
		var rve *exceptions.ResponseValidationError
		if len(c.errs) != 1 || !errors.As(c.errs[0], &rve) {
			t.Errorf("%s: reported %v", path, c.errs)
			continue
		}
		got, _ := schema.AppendJSONable(nil, rve.Errors())
		if string(got) != want && !errorsSameSet(string(got), want) {
			t.Errorf("%s: errors = %s\nwant %s", path, got, want)
		}
		if !strings.Contains(rve.Error(), "GET /") || rve.Endpoint.Function == "" {
			t.Errorf("%s: error text %q endpoint %+v", path, rve.Error(), rve.Endpoint)
		}
	}
	rec, _ = plDo(a, "GET", "/checked_ok", "")
	if rec.Code != 200 || rec.Body.String() != `{"name":"xy","age":1}` {
		t.Errorf("/checked_ok = %d %q", rec.Code, rec.Body)
	}

	// *T: nil is not a T, a value is documented and written as T.
	rec, c := plDo(a, "GET", "/ptr_nil", "")
	if rec.Code != 500 || len(c.errs) != 1 {
		t.Errorf("/ptr_nil = %d %q reported %v", rec.Code, rec.Body, c.errs)
	}
	var rve *exceptions.ResponseValidationError
	if len(c.errs) == 1 && errors.As(c.errs[0], &rve) {
		if es := rve.Errors(); len(es) != 1 || es[0].Loc[0] != "response" {
			t.Errorf("/ptr_nil errors = %+v", es)
		}
	} else {
		t.Errorf("/ptr_nil reported %v", c.errs)
	}
	rec, _ = plDo(a, "GET", "/ptr", "")
	if rec.Code != 200 || rec.Body.String() != `{"name":"p","age":3}` {
		t.Errorf("/ptr = %d %q", rec.Code, rec.Body)
	}
}

// errorsSameSet compares two JSON lists of errors without regard to their order.
func errorsSameSet(a, b string) bool {
	split := func(s string) []string {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
		return strings.Split(strings.ReplaceAll(s, "},{", "}\x00{"), "\x00")
	}
	x, y := split(a), split(b)
	if len(x) != len(y) {
		return false
	}
	seen := map[string]int{}
	for _, s := range x {
		seen[s]++
	}
	for _, s := range y {
		seen[s]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

func TestPipelinePlanModes(t *testing.T) {
	t.Parallel()
	plan := func(h func(a *App)) *routePlan {
		a := New()
		h(a)
		plBuild(t, a)
		d := a.dispatch.Load()
		for _, it := range d.Items() {
			if p, ok := it.Handler.(*routePlan); ok {
				return p
			}
		}
		t.Fatal("no API route")
		return nil
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (plPlain, error) { return plPlain{}, nil }, Name("x"))
	}); p.model == nil || p.model.mode != respDirect || p.model.dec != nil {
		t.Errorf("a type without constraints must cost nothing: %+v", p.model)
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (plChecked, error) { return plChecked{}, nil }, Name("x"))
	}); p.model == nil || p.model.mode != respValidate {
		t.Errorf("a type with constraints is validated: %+v", p.model)
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (any, error) { return nil, nil }, Name("x"), ResponseModel[plPlain]())
	}); p.model == nil || p.model.mode != respConvert {
		t.Errorf("an explicit model converts: %+v", p.model)
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (any, error) { return nil, nil }, Name("x"))
	}); p.model != nil {
		t.Errorf("any has no response model: %+v", p.model)
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }, Name("x"), Status(204))
	}); p.model != nil {
		t.Errorf("no content has no response model: %+v", p.model)
	}
	if p := plan(func(a *App) {
		Get(a, "/x", func(context.Context, struct{}) (*responses.JSONResponse, error) { return nil, nil }, Name("x"), ResponseModel[plPlain]())
	}); p.model != nil {
		t.Errorf("a Responder is never validated: %+v", p.model)
	}
}

func TestPipelineNoContentStruct(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/ok", func(context.Context, struct{}) (struct{}, error) { return struct{}{}, nil }, Name("ok"))
	plBuild(t, a)
	rec, _ := plDo(a, "GET", "/ok", "")
	if rec.Code != 200 || rec.Body.String() != `{}` {
		t.Fatalf("struct{} with 200 is an empty object model: %d %q", rec.Code, rec.Body)
	}
}

// ---- status and headers ---------------------------------------------------------

func TestPipelineStatusPriority(t *testing.T) {
	t.Parallel()
	a := New()
	set := func(code int, route int) {
		name := fmt.Sprintf("p%d_%d", code, route)
		var opts []RouteOption
		if route != 0 {
			opts = append(opts, Status(route))
		}
		Get(a, "/"+name, func(_ context.Context, in struct{ Resp *responses.Response }) (any, error) {
			in.Resp.StatusCode = code
			return pgAB{1}, nil
		}, append(opts, Name(name))...)
	}
	set(0, 0)
	set(0, 201)
	set(202, 0)
	set(202, 201)
	for path, want := range map[string]int{"/p0_0": 200, "/p0_201": 201, "/p202_0": 202, "/p202_201": 202} {
		if rec, _ := plDo(a, "GET", path, ""); rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestPipelineInvalidStatusIsServerError(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(_ context.Context, in struct{ Resp *responses.Response }) (any, error) {
		in.Resp.StatusCode = 150
		return pgAB{1}, nil
	}, Name("x"))
	rec, c := plDo(a, "GET", "/x", "")
	if rec.Code != 500 || len(c.errs) != 1 {
		t.Fatalf("= %d %q reported %v", rec.Code, rec.Body, c.errs)
	}
}

// 205 sends Content-Length: 0 and no body (deliberately unlike FastAPI, whose
// content-length is the size of a body it dropped, see docs/compat.md).
func TestPipeline205And1xx(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/205", func(context.Context, struct{}) (any, error) { return pgAB{1}, nil }, Name("n205"), Status(205))
	plBuild(t, a)
	rec, _ := plDo(a, "GET", "/205", "")
	if rec.Code != 205 || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "0" {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

func TestPipelineInjectedResponseIsFreshPerRequest(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(_ context.Context, in struct {
		Resp *responses.Response
		Q    int `query:"q"`
	}) (any, error) {
		if len(in.Resp.Headers) != 0 || in.Resp.StatusCode != 0 {
			return nil, errors.New("the injected response is not fresh")
		}
		in.Resp.Headers.Add("X-Q", itoa(in.Q))
		return pgAB{in.Q}, nil
	}, Name("x"))
	plBuild(t, a)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, _ := plDo(a, "GET", "/x?q="+itoa(i), "")
			if rec.Code != 200 || rec.Header().Get("X-Q") != itoa(i) || len(rec.Header().Values("X-Q")) != 1 {
				t.Errorf("q=%d: %d %v", i, rec.Code, rec.Header())
			}
		}()
	}
	wg.Wait()
}

// ---- Responders -----------------------------------------------------------------

func TestPipelineResponderResults(t *testing.T) {
	t.Parallel()
	shared := &responses.JSONResponse{Content: pgAB{1}}
	a := New()
	// The injected headers and status are not merged into a Responder.
	Get(a, "/ptr", func(_ context.Context, in struct{ Resp *responses.Response }) (*responses.JSONResponse, error) {
		in.Resp.Headers.Set("X-Injected", "1")
		in.Resp.StatusCode = 299
		return shared, nil
	}, Name("ptr"))
	// A Responder by value, whose pointer implements the interface.
	Get(a, "/value", func(context.Context, struct{}) (responses.JSONResponse, error) {
		return responses.JSONResponse{StatusCode: 202, Content: pgAB{2}}, nil
	}, Name("value"))
	Get(a, "/iface", func(context.Context, struct{}) (responses.Responder, error) {
		return responses.ResponderFunc(func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("X-Func", "1")
			w.WriteHeader(207)
			return nil
		}), nil
	}, Name("iface"))
	Get(a, "/any", func(context.Context, struct{}) (any, error) {
		return responses.NewPlainTextResponse(203, "via any"), nil
	}, Name("any"))
	Get(a, "/nil_ptr", func(context.Context, struct{}) (*responses.JSONResponse, error) { return nil, nil }, Name("nil_ptr"))
	Get(a, "/nil_iface", func(context.Context, struct{}) (responses.Responder, error) { return nil, nil }, Name("nil_iface"))
	Get(a, "/fails", func(context.Context, struct{}) (responses.Responder, error) {
		return responses.ResponderFunc(func(http.ResponseWriter, *http.Request) error { return errors.New("render failed") }), nil
	}, Name("fails"))
	plBuild(t, a)

	rec, _ := plDo(a, "GET", "/ptr", "")
	if rec.Code != 200 || rec.Header().Get("X-Injected") != "" || rec.Body.String() != `{"a":1}` {
		t.Errorf("/ptr = %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
	rec, _ = plDo(a, "GET", "/value", "")
	if rec.Code != 202 || rec.Body.String() != `{"a":2}` {
		t.Errorf("/value = %d %q", rec.Code, rec.Body)
	}
	rec, _ = plDo(a, "GET", "/iface", "")
	if rec.Code != 207 || rec.Header().Get("X-Func") != "1" {
		t.Errorf("/iface = %d %v", rec.Code, rec.Header())
	}
	rec, _ = plDo(a, "GET", "/any", "")
	if rec.Code != 203 || rec.Body.String() != "via any" {
		t.Errorf("/any = %d %q", rec.Code, rec.Body)
	}
	for _, p := range []string{"/nil_ptr", "/nil_iface", "/fails"} {
		rec, c := plDo(a, "GET", p, "")
		if rec.Code != 500 || len(c.errs) != 1 {
			t.Errorf("%s = %d %q reported %v", p, rec.Code, rec.Body, c.errs)
		}
	}
}

// ---- response classes -------------------------------------------------------------

type plRenderClass struct{}

func (plRenderClass) ResponseClass() responses.ResponseClassInfo {
	return responses.ResponseClassInfo{MediaType: "application/x-custom", Render: func(status int, content any) (responses.Responder, error) {
		return &responses.Response{StatusCode: status, Content: []byte(fmt.Sprintf("custom:%s", mustJSON(content))), MediaType: "application/x-custom"}, nil
	}}
}

type plBadClass struct{}

func (plBadClass) ResponseClass() responses.ResponseClassInfo {
	return responses.ResponseClassInfo{MediaType: "image/png"}
}

func TestPipelineCustomRenderClass(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(_ context.Context, in struct{ Resp *responses.Response }) (any, error) {
		in.Resp.Headers.Set("X-Merged", "1")
		in.Resp.StatusCode = 201
		return map[string]int{"a": 1}, nil
	}, Name("x"), ResponseClass[plRenderClass]())
	rec, _ := plDo(a, "GET", "/x", "")
	if rec.Code != 201 || rec.Body.String() != `custom:{"a":1}` || rec.Header().Get("X-Merged") != "1" ||
		rec.Header().Get("Content-Type") != "application/x-custom" {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

func TestPipelineResponseClassDefinitionErrors(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (any, error) { return nil, nil }, Name("x"), ResponseClass[plBadClass]())
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "plBadClass") {
		t.Fatalf("Build = %v, want an error about the response class", err)
	}
	b := New()
	Get(b, "/x", func(context.Context, struct{}) (any, error) { return nil, nil }, Name("x"),
		ResponseModel[struct{ C chan int }]())
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "response model") {
		t.Fatalf("Build = %v, want an error about the response model", err)
	}
}

func TestPipelineHTMLClassRendersStringsAndBytes(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/bytes", func(context.Context, struct{}) (any, error) { return []byte("<b>b</b>"), nil }, Name("bytes"), ResponseClass[responses.HTMLResponse]())
	Get(a, "/typed", func(context.Context, struct{}) (string, error) { return "<i>t</i>", nil }, Name("typed"), ResponseClass[responses.HTMLResponse]())
	for p, want := range map[string]string{"/bytes": "<b>b</b>", "/typed": "<i>t</i>"} {
		rec, _ := plDo(a, "GET", p, "")
		if rec.Code != 200 || rec.Body.String() != want || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("%s = %d %q %v", p, rec.Code, rec.Body, rec.Header())
		}
	}
}

// ---- background tasks -----------------------------------------------------------

func plBGApp(tasks func(bg *responses.BackgroundTasks)) *App {
	a := New()
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (pgAB, error) {
		tasks(in.BG)
		return pgAB{1}, nil
	}, Name("x"))
	return a
}

func TestPipelineBackgroundRunsAfterTheResponse(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	var order []string
	var mu sync.Mutex
	rec := func(s string) func(context.Context) error {
		return func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			order = append(order, s)
			return nil
		}
	}
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			close(started)
			<-release
			return rec("first")(ctx)
		})
		bg.AddTask(rec("second"))
	})
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		a.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
		close(done)
	}()
	select {
	case <-done: // the handler returned although the first task is blocked
	case <-time.After(5 * time.Second):
		t.Fatal("the handler waited for the background task")
	}
	<-started
	if w.Code != 200 || w.Body.String() != `{"a":1}` {
		t.Fatalf("= %d %q", w.Code, w.Body)
	}
	mu.Lock()
	if len(order) != 0 {
		t.Fatalf("tasks ran before they were released: %v", order)
	}
	mu.Unlock()
	close(release)
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(order, ",") != "first,second" {
		t.Fatalf("order = %v", order)
	}
}

func TestPipelineBackgroundFailureStopsTheRestAndIsReported(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		fail func(context.Context) error
		want string
	}{
		{"error", func(context.Context) error { return errors.New("task broke") }, "task broke"},
		{"panic", func(context.Context) error { panic("task exploded") }, "task exploded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var ran atomic.Int32
			a := plBGApp(func(bg *responses.BackgroundTasks) {
				bg.AddTask(func(context.Context) error { ran.Add(1); return nil })
				bg.AddTask(tc.fail)
				bg.AddTask(func(context.Context) error { ran.Add(100); return nil })
			})
			c := &collector{}
			rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
			if err := a.waitBackground(context.Background()); err != nil {
				t.Fatal(err)
			}
			if rec.Code != 200 {
				t.Fatalf("a failing task must not change the response: %d", rec.Code)
			}
			if ran.Load() != 1 {
				t.Fatalf("ran = %d, want only the task before the failure", ran.Load())
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			var be *responses.BackgroundError
			if len(c.errs) != 1 || !errors.As(c.errs[0], &be) || !strings.Contains(be.Error(), tc.want) {
				t.Fatalf("reported %v", c.errs)
			}
		})
	}
}

func TestPipelineBackgroundContextOutlivesTheRequest(t *testing.T) {
	t.Parallel()
	got := make(chan error, 1)
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			time.Sleep(20 * time.Millisecond)
			got <- ctx.Err()
			return nil
		})
	})
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/x", nil).WithContext(ctx)
	a.ServeHTTP(httptest.NewRecorder(), req)
	cancel() // the request is over: its context is cancelled by the server
	if err := <-got; err != nil {
		t.Fatalf("the task context was cancelled with the request: %v", err)
	}
}

func TestShutdownWaitsForBackgroundTasks(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var finished atomic.Bool
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(context.Context) error {
			<-release
			finished.Store(true)
			return nil
		})
	})
	a.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	go func() {
		time.Sleep(30 * time.Millisecond)
		close(release)
	}()
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !finished.Load() {
		t.Fatal("Shutdown returned before the background task finished")
	}
}

func TestShutdownCancelsTasksWhenTheDeadlineExpires(t *testing.T) {
	t.Parallel()
	cancelled := make(chan struct{})
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			<-ctx.Done()
			close(cancelled)
			return ctx.Err()
		})
	})
	c := &collector{}
	serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := a.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want the deadline error", err)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the task was not cancelled")
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The response classes keep running tasks themselves when there is no sink.
func TestPipelineResponderBackgroundIsNotLost(t *testing.T) {
	t.Parallel()
	var ran atomic.Int32
	a := New()
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (responses.Responder, error) {
		in.BG.AddTask(func(context.Context) error { ran.Add(1); return nil })
		// A Responder of a user-defined type has no Background field.
		return responses.ResponderFunc(func(w http.ResponseWriter, r *http.Request) error {
			_, err := io.WriteString(w, "custom")
			return err
		}), nil
	}, Name("x"))
	rec, _ := plDo(a, "GET", "/x", "")
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != "custom" || ran.Load() != 1 {
		t.Fatalf("body %q, ran %d", rec.Body, ran.Load())
	}
}

func TestPipelineSharedResponderIsNotMutated(t *testing.T) {
	t.Parallel()
	shared := responses.NewJSONResponse(0, pgAB{1})
	a := New()
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (*responses.JSONResponse, error) {
		in.BG.AddTask(func(context.Context) error { return nil })
		return shared, nil
	}, Name("x"))
	for range 3 {
		plDo(a, "GET", "/x", "")
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if shared.Background != nil {
		t.Fatal("the pipeline attached the request's tasks to a response the handler shares")
	}
}

// ---- concurrency ------------------------------------------------------------------

func TestPipelineConcurrentRequests(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/items/{id}", func(_ context.Context, in struct {
		ID  int    `path:"id"`
		Q   string `query:"q" default:"none"`
		B   pgBody `body:""`
		Res *responses.Response
		BG  *responses.BackgroundTasks
	}) (pgBody, error) {
		in.Res.Headers.Set("X-Id", itoa(in.ID))
		in.BG.AddTask(func(context.Context) error { return nil })
		return pgBody{in.B.N + in.ID, in.Q + in.B.Label}, nil
	}, Name("items"))
	plBuild(t, a)
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, _ := plDo(a, "POST", fmt.Sprintf("/items/%d?q=q%d", i, i), fmt.Sprintf(`{"n":%d,"label":"l"}`, i), "Content-Type", "application/json")
			want := fmt.Sprintf(`{"n":%d,"label":"q%dl"}`, 2*i, i)
			if rec.Code != 200 || rec.Body.String() != want || rec.Header().Get("X-Id") != itoa(i) {
				t.Errorf("i=%d: %d %q %v, want %q", i, rec.Code, rec.Body, rec.Header(), want)
			}
		}()
	}
	wg.Wait()
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The binder's route-level options come from the dependency graph of the whole
// route, which Build compiles on another copy of the route than the one the router
// serves (review of P3-02): a body in a dependency makes the handler's body embedded.
func TestPipelineBindOptionsComeFromTheGraph(t *testing.T) {
	t.Parallel()
	type in struct {
		X grBodyV `body:"x"`
		D *grDepY `depends:""`
	}
	a := New()
	Get(a, "/x", grH[in], Name("x"))
	plBuild(t, a)
	var p *routePlan
	for _, it := range a.dispatch.Load().Items() {
		if rp, ok := it.Handler.(*routePlan); ok {
			p = rp
		}
	}
	if p == nil {
		t.Fatal("no plan")
	}
	if !p.bind.EmbedBody || p.rr.graph != nil {
		t.Fatalf("embedBody = %v (rr.graph must be nil on the served route: %v)", p.bind.EmbedBody, p.rr.graph)
	}
	if pg := p.graphFor(); pg.g == nil || !pg.g.BindOptions().EmbedBody {
		t.Fatalf("graph = %+v", pg)
	}
	// The graph is cached for a generation of the overrides and compiled again when
	// it changes.
	g1 := p.graphFor()
	if p.graphFor() != g1 {
		t.Fatal("the graph was compiled again without a change of overrides")
	}
	a.overrides.Clear() // counts as a change
	if p.graphFor() == g1 {
		t.Fatal("the graph was not compiled again after the overrides changed")
	}
}

// A raw body that is not UTF-8 is the input of a 422. FastAPI cannot encode it and
// answers 500; here the bytes are shown with U+FFFD (docs/compat.md).
func TestPipelineInvalidUTF8RawBodyIs422(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/x", func(_ context.Context, in struct {
		B pgBody `body:""`
	}) (any, error) {
		return nil, nil
	}, Name("x"))
	rec, c := plDo(a, "POST", "/x", "\xc3\x28", "Content-Type", "text/plain")
	if rec.Code != 422 || len(c.errs) != 0 || !strings.Contains(rec.Body.String(), `"input":"�(`) && !strings.Contains(rec.Body.String(), "�(") {
		t.Fatalf("= %d %q reported %v", rec.Code, rec.Body, c.errs)
	}
}

func TestPipelineAttachesTasksToEveryBuiltInResponse(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func() responses.Responder{
		"Response":          func() responses.Responder { return responses.NewResponse(200, []byte("x"), "text/plain") },
		"JSONResponse":      func() responses.Responder { return responses.NewJSONResponse(0, 1) },
		"HTMLResponse":      func() responses.Responder { return responses.NewHTMLResponse(0, "x") },
		"PlainTextResponse": func() responses.Responder { return responses.NewPlainTextResponse(0, "x") },
		"RedirectResponse":  func() responses.Responder { return responses.NewRedirectResponse("/x") },
		"StreamingResponse": func() responses.Responder {
			return responses.NewStreamingResponse(responses.StreamChunks(func(yield func([]byte) bool) { yield([]byte("x")) }), "text/plain")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var ran atomic.Int32
			a := New()
			Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (responses.Responder, error) {
				in.BG.AddTask(func(context.Context) error { ran.Add(1); return nil })
				return mk(), nil
			}, Name("x"))
			plDo(a, "GET", "/x", "")
			if err := a.waitBackground(context.Background()); err != nil {
				t.Fatal(err)
			}
			if ran.Load() != 1 {
				t.Fatalf("the task ran %d times", ran.Load())
			}
		})
	}
}

// A status without a body sends no body and does not even serialize the result
// (here a NaN, which cannot be written as JSON).
func TestPipelineBodylessStatusSkipsSerialization(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (any, error) { return math.NaN(), nil }, Name("x"), Status(204))
	Get(a, "/y", func(context.Context, struct{}) (any, error) { return math.NaN(), nil }, Name("y"))
	rec, _ := plDo(a, "GET", "/x", "")
	if rec.Code != 204 {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if rec, _ := plDo(a, "GET", "/y", ""); rec.Code != 500 {
		t.Fatalf("a result that cannot be serialized is a server error: %d", rec.Code)
	}
}

type plFailWriter struct {
	*httptest.ResponseRecorder
}

func (plFailWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// A write that fails because the client is gone is not a server error.
func TestPipelineWriteFailureOfAGoneClient(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (pgAB, error) { return pgAB{1}, nil }, Name("x"))
	c := &collector{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "/x", nil).WithContext(ctx)
	a.ServeHTTP(plFailWriter{httptest.NewRecorder()}, req.WithContext(srverrCtx(ctx, c)))
	if len(c.errs) != 0 {
		t.Fatalf("reported %v", c.errs)
	}
}

func srverrCtx(ctx context.Context, c *collector) context.Context {
	return srverr.WithReporter(ctx, c.report)
}

// ---- validation of values that the JSON would leave out ----------------------------

type plInner struct {
	N int `json:"n,omitempty" ge:"0"`
}

// plOmit has required members that hold their zero value: omitempty and omitzero keep
// them out of the response JSON, but they are there for the validation, as the
// attributes of a pydantic model are.
type plOmit struct {
	Name  string          `json:"name" min_length:"1"`
	Qty   int             `json:"qty,omitempty" ge:"0"`
	When  time.Time       `json:"when,omitzero"`
	Inner plInner         `json:"inner"`
	List  []plInner       `json:"list,omitempty"`
	Maybe schema.Opt[int] `json:"maybe,omitempty" ge:"0"`
}

func TestPipelineValidationIgnoresOmitempty(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/direct", func(context.Context, struct{}) (plOmit, error) {
		return plOmit{Name: "a", List: []plInner{{}}}, nil
	}, Name("direct"))
	Get(a, "/convert", func(context.Context, struct{}) (plOmit, error) {
		return plOmit{Name: "a"}, nil
	}, Name("convert"), ResponseModel[plOmit]())
	Get(a, "/any", func(context.Context, struct{}) (any, error) {
		return map[string]any{"name": "a", "qty": 0, "inner": map[string]any{"n": 0}, "when": "2020-01-02T03:04:05Z", "list": []any{}}, nil
	}, Name("any"), ResponseModel[plOmit]())
	Get(a, "/bad", func(context.Context, struct{}) (plOmit, error) {
		return plOmit{Name: "", Qty: -1}, nil
	}, Name("bad"))
	Get(a, "/bad_nested", func(context.Context, struct{}) (plOmit, error) {
		return plOmit{Name: "a", Inner: plInner{N: -5}}, nil
	}, Name("bad_nested"))
	plBuild(t, a)
	if p := plPlanOf(t, a, "/direct"); p.model.mode != respValidate {
		t.Fatalf("mode = %v", p.model.mode)
	}
	// The valid results are answered, with the JSON the client always got.
	for path, want := range map[string]string{
		"/direct":  `{"name":"a","inner":{},"list":[{}],"maybe":null}`,
		"/convert": `{"name":"a","inner":{},"maybe":null}`,
		"/any":     `{"name":"a","when":"2020-01-02T03:04:05Z","inner":{},"maybe":null}`,
	} {
		rec, c := plDo(a, "GET", path, "")
		if rec.Code != 200 || rec.Body.String() != want {
			t.Errorf("%s = %d %q (reported %v), want %q", path, rec.Code, rec.Body, c.errs, want)
		}
	}
	// The invalid ones are still caught, with the location of the value.
	for path, wantLocs := range map[string][]string{
		"/bad":        {"response.name", "response.qty"},
		"/bad_nested": {"response.inner.n"},
	} {
		rec, c := plDo(a, "GET", path, "")
		var rve *exceptions.ResponseValidationError
		if rec.Code != 500 || len(c.errs) != 1 || !errors.As(c.errs[0], &rve) {
			t.Errorf("%s = %d reported %v", path, rec.Code, c.errs)
			continue
		}
		var locs []string
		for _, e := range rve.Errors() {
			parts := make([]string, len(e.Loc))
			for i, l := range e.Loc {
				parts[i] = fmt.Sprint(l)
			}
			locs = append(locs, strings.Join(parts, "."))
		}
		if strings.Join(locs, ",") != strings.Join(wantLocs, ",") {
			t.Errorf("%s: locs = %v, want %v", path, locs, wantLocs)
		}
	}
}

func plPlanOf(t *testing.T, a *App, path string) *routePlan {
	t.Helper()
	for _, it := range a.dispatch.Load().Items() {
		if p, ok := it.Handler.(*routePlan); ok && it.Route.(*resolvedRoute).path == path {
			return p
		}
	}
	t.Fatalf("no plan for %s", path)
	return nil
}

type plColor string

func (plColor) EnumValues() []any { return []any{"red", "green"} }

type plPaint struct {
	Color plColor `json:"color"`
}

func TestPipelineValidatesEnums(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/ok", func(context.Context, struct{}) (plPaint, error) { return plPaint{"red"}, nil }, Name("ok"))
	Get(a, "/bad", func(context.Context, struct{}) (plPaint, error) { return plPaint{"purple"}, nil }, Name("bad"))
	Get(a, "/bad_scalar", func(context.Context, struct{}) (plColor, error) { return "purple", nil }, Name("bad_scalar"))
	if rec, _ := plDo(a, "GET", "/ok", ""); rec.Code != 200 || rec.Body.String() != `{"color":"red"}` {
		t.Fatalf("/ok = %d %q", rec.Code, rec.Body)
	}
	for _, p := range []string{"/bad", "/bad_scalar"} {
		rec, c := plDo(a, "GET", p, "")
		var rve *exceptions.ResponseValidationError
		if rec.Code != 500 || len(c.errs) != 1 || !errors.As(c.errs[0], &rve) || rve.Errors()[0].Type != "enum" {
			t.Errorf("%s = %d reported %v", p, rec.Code, c.errs)
		}
	}
}

// ---- Shutdown order ----------------------------------------------------------------

// uvicorn waits for the requests in flight, background tasks included, before the
// lifespan shutdown: a task can still use what the lifespan closes.
func TestShutdownWaitsForTasksBeforeTheLifespanShutdown(t *testing.T) {
	t.Parallel()
	var resource atomic.Bool // open while true
	var usedAfterClose atomic.Bool
	release := make(chan struct{})
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		resource.Store(true)
		return nil, func(context.Context) error { resource.Store(false); return nil }, nil
	}))
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (pgAB, error) {
		in.BG.AddTask(func(context.Context) error {
			<-release
			if !resource.Load() {
				usedAfterClose.Store(true)
			}
			return nil
		})
		return pgAB{1}, nil
	}, Name("x"))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(release)
	}()
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if usedAfterClose.Load() {
		t.Fatal("the lifespan shut down before the background task finished")
	}
	if resource.Load() {
		t.Fatal("the lifespan shutdown did not run")
	}
}

// ---- HTTPException with a status that cannot be sent --------------------------------

func TestPipelineBadHTTPExceptionStatusIsServerError(t *testing.T) {
	t.Parallel()
	for name, status := range map[string]int{"zero": 0, "interim": 150, "huge": 1000, "negative": -1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			Get(a, "/x", func(context.Context, struct{}) (any, error) {
				return nil, &exceptions.HTTPException{StatusCode: status, Detail: "x"}
			}, Name("x"))
			rec, c := plDo(a, "GET", "/x", "")
			if rec.Code != 500 || rec.Body.String() != "Internal Server Error" || len(c.errs) != 1 {
				t.Fatalf("= %d %q reported %v", rec.Code, rec.Body, c.errs)
			}
		})
	}
	// 101 is the one interim status that can be a final response.
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (any, error) { return nil, exceptions.NewHTTPException(101, nil) }, Name("x"))
	if rec, _ := plDo(a, "GET", "/x", ""); rec.Code != 101 {
		t.Fatalf("101 = %d", rec.Code)
	}
}

// ---- the content of a custom response class is ordered ------------------------------

type plOrderClass struct{}

func (plOrderClass) ResponseClass() responses.ResponseClassInfo {
	return responses.ResponseClassInfo{MediaType: "text/x-order", Render: func(status int, content any) (responses.Responder, error) {
		obj, ok := content.(*schema.Object)
		if !ok {
			return nil, fmt.Errorf("content is %T", content)
		}
		var keys []string
		for k := range obj.Keys() {
			keys = append(keys, k)
		}
		return responses.NewPlainTextResponse(status, strings.Join(keys, ",")), nil
	}}
}

func TestPipelineRenderContentKeepsMemberOrder(t *testing.T) {
	t.Parallel()
	type ordered struct {
		Zed   int `json:"zed"`
		Alpha int `json:"alpha"`
		Mid   int `json:"mid"`
	}
	a := New()
	// no response model: jsonable_encoder
	Get(a, "/plain", func(context.Context, struct{}) (any, error) { return ordered{}, nil }, Name("plain"), ResponseClass[plOrderClass]())
	// a response model
	Get(a, "/model", func(context.Context, struct{}) (ordered, error) { return ordered{}, nil }, Name("model"), ResponseClass[plOrderClass]())
	for _, p := range []string{"/plain", "/model"} {
		if rec, _ := plDo(a, "GET", p, ""); rec.Body.String() != "zed,alpha,mid" {
			t.Errorf("%s = %d %q", p, rec.Code, rec.Body)
		}
	}
}

// ---- losing the client is not a server error -----------------------------------------

func TestPipelineTransportErrorsAreNotReported(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err    error
		report bool
	}{
		"EPIPE":        {&net.OpError{Op: "write", Err: syscall.EPIPE}, false},
		"bare EPIPE":   {syscall.EPIPE, false},
		"ECONNRESET":   {fmt.Errorf("write: %w", syscall.ECONNRESET), false},
		"closed":       {net.ErrClosed, false},
		"closed pipe":  {io.ErrClosedPipe, false},
		"abort":        {http.ErrAbortHandler, false},
		"app bug":      {errors.New("render failed"), true},
		"invalid file": {os.ErrNotExist, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			Get(a, "/x", func(context.Context, struct{}) (responses.Responder, error) {
				return responses.ResponderFunc(func(http.ResponseWriter, *http.Request) error { return tc.err }), nil
			}, Name("x"))
			rec, c := plDo(a, "GET", "/x", "")
			if (len(c.errs) > 0) != tc.report {
				t.Fatalf("%d reported %v, want report=%v (status %d)", len(c.errs), c.errs, tc.report, rec.Code)
			}
		})
	}
}

// A write that fails because the connection broke, while the request context is
// still alive.
type plBrokenWriter struct{ *httptest.ResponseRecorder }

func (plBrokenWriter) Write([]byte) (int, error) {
	return 0, &net.OpError{Op: "write", Net: "tcp", Err: syscall.EPIPE}
}

func TestPipelineBrokenPipeOnWrite(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct{}) (pgAB, error) { return pgAB{1}, nil }, Name("x"))
	Get(a, "/err", func(context.Context, struct{}) (any, error) { return nil, exceptions.NewHTTPException(404, "gone") }, Name("err"))
	Post(a, "/bad", func(_ context.Context, in struct {
		B pgBody `body:""`
	}) (any, error) {
		return nil, nil
	}, Name("bad"))
	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/x", nil),
		httptest.NewRequest("GET", "/err", nil),
		httptest.NewRequest("POST", "/bad", strings.NewReader(`{`)),
	} {
		req.Header.Set("Content-Type", "application/json")
		c := &collector{}
		req = req.WithContext(srverrCtx(req.Context(), c))
		a.ServeHTTP(plBrokenWriter{httptest.NewRecorder()}, req)
		if len(c.errs) != 0 {
			t.Errorf("%s: reported %v", req.URL.Path, c.errs)
		}
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(b)
}
