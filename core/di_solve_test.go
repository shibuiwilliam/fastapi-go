package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// Unit tests of the dependency solver (pipeline_solve.go) for what the golden test
// (di_golden_test.go) cannot show: panics and the error classification, the identity
// of the shared values, overrides after Build, the held cleanups, security schemes,
// and concurrent requests.

type slNoIn = struct{}

// slServe serves one GET and returns the recorder and the errors that the server-error
// layer reported.
func slServe(a *App, target string) (*httptest.ResponseRecorder, *collector) {
	return plDo(a, "GET", target, "")
}

func TestSolverProviderFailures(t *testing.T) {
	t.Parallel()
	type dep struct{}
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
		report bool
		silent bool
	}{
		{"http exception", exceptions.NewHTTPException(http.StatusForbidden, "no"), 403, `{"detail":"no"}`, false, false},
		{"wrapped http exception", fmt.Errorf("auth: %w", exceptions.NewHTTPException(http.StatusUnauthorized, "who")), 401, `{"detail":"who"}`, false, false},
		{"plain error", errors.New("db down"), 500, "Internal Server Error", true, false},
		{"max bytes", &http.MaxBytesError{Limit: 1}, 413, `{"detail":"Content Too Large"}`, false, false},
		{"client disconnect", fmt.Errorf("read: %w", responses.ErrClientDisconnect), 200, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			ran := false
			Provide(a, func(context.Context, slNoIn) (dep, error) { return dep{}, tc.err })
			Get(a, "/x", func(context.Context, struct {
				D dep `depends:""`
			}) (any, error) {
				ran = true
				return nil, nil
			}, Name("x"))
			rec, c := slServe(a, "/x")
			if ran {
				t.Fatal("the handler ran after a dependency failed")
			}
			if !tc.silent && (rec.Code != tc.status || rec.Body.String() != tc.body) {
				t.Fatalf("= %d %q, want %d %q", rec.Code, rec.Body, tc.status, tc.body)
			}
			if tc.silent && rec.Body.Len() != 0 {
				t.Fatalf("something was written for a client that is gone: %q", rec.Body)
			}
			if got := len(c.errs) > 0; got != tc.report {
				t.Fatalf("reported = %v (%v), want %v", got, c.errs, tc.report)
			}
		})
	}
}

// A dependency that panics is not caught by the solver: the server-error layer
// answers 500 and reports it; the next request is unaffected.
func TestSolverProviderPanicReachesServerErrorLayer(t *testing.T) {
	t.Parallel()
	type dep struct{}
	var boom atomic.Bool
	boom.Store(true)
	a := New()
	Provide(a, func(context.Context, slNoIn) (dep, error) {
		if boom.Load() {
			panic("kaboom")
		}
		return dep{}, nil
	})
	Get(a, "/x", func(context.Context, struct {
		D dep `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	rec, c := slServe(a, "/x")
	if rec.Code != 500 || rec.Body.String() != "Internal Server Error" || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "kaboom") {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, c.errs)
	}
	boom.Store(false)
	if rec, _ := slServe(a, "/x"); rec.Code != 200 {
		t.Fatalf("after the panic = %d", rec.Code)
	}
}

// The handler and every dependency share the Response and the BackgroundTasks of the
// request (FastAPI: sub_response and background_tasks of solve_dependencies), and
// every request has its own.
func TestSolverSharesResponseAndBackgroundTasks(t *testing.T) {
	t.Parallel()
	type depA struct{ resp *responses.Response }
	type depB struct{ bg *responses.BackgroundTasks }
	type seen struct {
		mu          sync.Mutex
		resp        []*responses.Response
		bg          []*responses.BackgroundTasks
		requestOfA  *Request
		requestOfH  *Request
		connIsReq   bool
		scopesOfDep []string
	}
	var s seen
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Resp *responses.Response
		Req  *Request
		Conn HTTPConnection
	}) (depA, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.resp = append(s.resp, in.Resp)
		s.requestOfA = in.Req
		s.connIsReq = any(in.Conn) == any(in.Req)
		return depA{in.Resp}, nil
	})
	Provide(a, func(_ context.Context, in struct {
		BG   *responses.BackgroundTasks
		Resp *responses.Response
	}) (depB, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.bg = append(s.bg, in.BG)
		s.resp = append(s.resp, in.Resp)
		return depB{in.BG}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		A    depA `depends:""`
		B    depB `depends:""`
		Req  *Request
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (string, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.resp = append(s.resp, in.Resp)
		s.bg = append(s.bg, in.BG)
		s.requestOfH = in.Req
		if in.A.resp != in.Resp || in.B.bg != in.BG {
			return "", errors.New("the dependency's value is not the handler's")
		}
		return "ok", nil
	}, Name("x"))
	for i := range 2 {
		s.resp, s.bg = nil, nil
		rec, c := slServe(a, "/x")
		if rec.Code != 200 || len(c.errs) != 0 {
			t.Fatalf("request %d = %d %q %v", i, rec.Code, rec.Body, c.errs)
		}
		if len(s.resp) != 3 || s.resp[0] == nil || s.resp[0] != s.resp[1] || s.resp[1] != s.resp[2] {
			t.Fatalf("Response is not shared: %v", s.resp)
		}
		if len(s.bg) != 2 || s.bg[0] == nil || s.bg[0] != s.bg[1] {
			t.Fatalf("BackgroundTasks is not shared: %v", s.bg)
		}
		if s.requestOfA == nil || s.requestOfA != s.requestOfH || !s.connIsReq {
			t.Fatalf("Request: dependency %p, handler %p, conn is request %v", s.requestOfA, s.requestOfH, s.connIsReq)
		}
	}
}

// A route that nothing asks a Response or BackgroundTasks of does not get them (the
// hello-world budget of the pipeline), and a dependency that asks makes the route get
// them.
func TestSolverCreatesResponseOnlyWhenSomethingAsks(t *testing.T) {
	t.Parallel()
	type needs struct{}
	a := New()
	Provide(a, func(_ context.Context, in struct{ Resp *responses.Response }) (needs, error) {
		in.Resp.Headers.Set("X-Dep", "1")
		return needs{}, nil
	})
	Get(a, "/with", func(context.Context, struct {
		N needs `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("with"))
	Get(a, "/without", func(context.Context, slNoIn) (string, error) { return "ok", nil }, Name("without"))
	plBuild(t, a)
	rec, _ := slServe(a, "/with")
	if rec.Header().Get("X-Dep") != "1" {
		t.Fatalf("the header of the dependency was lost: %v", rec.Header())
	}
	for _, it := range a.dispatch.Load().Items() {
		p, ok := it.Handler.(*routePlan)
		if !ok {
			continue
		}
		pg := p.graphFor()
		switch p.label {
		case "GET /with":
			if !pg.needResp || pg.needBG {
				t.Errorf("with: needResp=%v needBG=%v", pg.needResp, pg.needBG)
			}
		case "GET /without":
			if pg.needResp || pg.needBG {
				t.Errorf("without: needResp=%v needBG=%v", pg.needResp, pg.needBG)
			}
		}
	}
}

type slCounted struct {
	Q *string `query:"q"`
}

// A struct dependency is one object per cache key: two uses share the pointer, a
// nocache use is another object, a value type is a copy.
func TestSolverStructDependencyIdentity(t *testing.T) {
	t.Parallel()
	a := New()
	var got struct {
		a, b, c *slCounted
		v       slCounted
	}
	Get(a, "/x", func(_ context.Context, in struct {
		A *slCounted `depends:""`
		B *slCounted `depends:""`
		C *slCounted `depends:"nocache"`
		V slCounted  `depends:""`
	}) (string, error) {
		got.a, got.b, got.c, got.v = in.A, in.B, in.C, in.V
		return "ok", nil
	}, Name("x"))
	rec, _ := slServe(a, "/x?q=hi")
	if rec.Code != 200 {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if got.a == nil || got.a != got.b {
		t.Fatalf("two uses of *slCounted are not one object: %p %p", got.a, got.b)
	}
	if got.c == got.a || got.c == nil {
		t.Fatalf("a nocache use must be its own object: %p %p", got.c, got.a)
	}
	// *T and T are two keys: the value is its own copy, bound from the same request.
	if got.v.Q == nil || *got.v.Q != "hi" || *got.a.Q != "hi" || *got.c.Q != "hi" {
		t.Fatalf("values = %v %v %v", got.v.Q, got.a.Q, got.c.Q)
	}
}

// A provider of an interface type that returns nil leaves the field nil, and a
// provider of a pointer type that returns a nil pointer gives a nil pointer.
func TestSolverNilValues(t *testing.T) {
	t.Parallel()
	type greeter interface{ Hi() string }
	type ptrDep struct{ x int }
	a := New()
	Provide(a, func(context.Context, slNoIn) (greeter, error) { return nil, nil })
	Provide(a, func(context.Context, slNoIn) (*ptrDep, error) { return nil, nil })
	Get(a, "/x", func(_ context.Context, in struct {
		G greeter `depends:""`
		P *ptrDep `depends:""`
	}) (string, error) {
		if in.G != nil || in.P != nil {
			return "", errors.New("expected nil values")
		}
		return "ok", nil
	}, Name("x"))
	if rec, c := slServe(a, "/x"); rec.Code != 200 || len(c.errs) != 0 {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, c.errs)
	}
}

// An override made after the first request takes effect for the next one and goes
// away with ClearOverrides; an override whose own input cannot be resolved is a
// server error for the request (the dependencies cannot be resolved with the current
// overrides), not a 422 and not a panic, and the next request works again.
func TestSolverOverrideGenerations(t *testing.T) {
	t.Parallel()
	type user string
	type token string
	a := New()
	Provide(a, func(context.Context, slNoIn) (user, error) { return "real", nil })
	Get(a, "/x", func(_ context.Context, in struct {
		U user `depends:""`
	}) (string, error) {
		return string(in.U), nil
	}, Name("x"))
	body := func() (int, string, *collector) {
		rec, c := slServe(a, "/x")
		return rec.Code, rec.Body.String(), c
	}
	if code, b, _ := body(); code != 200 || b != `"real"` {
		t.Fatalf("before = %d %q", code, b)
	}
	OverrideValue[user](a, "fake")
	if code, b, _ := body(); code != 200 || b != `"fake"` {
		t.Fatalf("overridden = %d %q", code, b)
	}
	// The override needs a type that nothing provides.
	Override[user](a, func(_ context.Context, in struct {
		T token `depends:""`
	}) (user, error) {
		return user(in.T), nil
	})
	code, b, c := body()
	if code != 500 || b != "Internal Server Error" || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "cannot be resolved with the current overrides") {
		t.Fatalf("broken override = %d %q %v", code, b, c.errs)
	}
	a.ClearOverrides()
	if code, b, _ := body(); code != 200 || b != `"real"` {
		t.Fatalf("after ClearOverrides = %d %q", code, b)
	}
}

// The teardown that a dependency returns is held, not called, until the cleanup phase
// exists (P3-04), in the order the dependencies were resolved, and also when the
// request does not go on (a failing dependency after it).
func TestSolverHoldsCleanups(t *testing.T) {
	t.Parallel()
	type first struct{}
	type second struct{}
	type third struct{}
	var called []string
	a := New()
	ProvideWithCleanup(a, func(context.Context, slNoIn) (first, di.Cleanup, error) {
		return first{}, func(context.Context, error) error { called = append(called, "first"); return nil }, nil
	})
	ProvideWithCleanup(a, func(_ context.Context, in struct {
		F first `depends:""`
	}) (second, di.Cleanup, error) {
		return second{}, func(context.Context, error) error { called = append(called, "second"); return nil }, nil
	})
	Provide(a, func(context.Context, slNoIn) (third, error) { return third{}, errors.New("stop") })
	Get(a, "/x", func(context.Context, struct {
		S second `depends:""`
		T third  `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	plBuild(t, a)
	var p *routePlan
	for _, it := range a.dispatch.Load().Items() {
		if rp, ok := it.Handler.(*routePlan); ok {
			p = rp
		}
	}
	var iv injectValues
	r := httptest.NewRequest("GET", "/x", nil)
	_, err := p.solve(r.Context(), p.graphFor(), NewRequest(r), &iv)
	if err == nil || err.Error() != "stop" {
		t.Fatalf("err = %v", err)
	}
	if len(iv.cleanups) != 2 || len(called) != 0 {
		t.Fatalf("held %d cleanups, called %v", len(iv.cleanups), called)
	}
	for i, want := range []string{"first", "second"} {
		_ = iv.cleanups[i].fn(context.Background(), nil)
		if called[i] != want {
			t.Fatalf("cleanup %d = %s, want %s", i, called[i], want)
		}
	}
}

// A struct dependency with a CleanupHook holds the hook as its teardown.
type slHooked struct {
	Q *string `query:"q"`
}

func (h *slHooked) Cleanup(context.Context, error) error { return nil }

func TestSolverHoldsCleanupHookOfStructDependency(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(context.Context, struct {
		H *slHooked `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	plBuild(t, a)
	var p *routePlan
	for _, it := range a.dispatch.Load().Items() {
		if rp, ok := it.Handler.(*routePlan); ok {
			p = rp
		}
	}
	var iv injectValues
	r := httptest.NewRequest("GET", "/x", nil)
	if res, err := p.solve(r.Context(), p.graphFor(), NewRequest(r), &iv); err != nil || len(res.Errs) != 0 {
		t.Fatalf("= %v %v", res.Errs, err)
	}
	if len(iv.cleanups) != 1 {
		t.Fatalf("held %d cleanups", len(iv.cleanups))
	}
}

type slScheme struct {
	err   error
	conns *[]HTTPConnection
}

func (s slScheme) Authenticate(_ context.Context, conn HTTPConnection) (slToken, error) {
	*s.conns = append(*s.conns, conn)
	if s.err != nil {
		return "", s.err
	}
	return slToken(conn.HTTPRequest().Header.Get("Authorization")), nil
}
func (slScheme) SecuritySchemeName() string { return "slScheme" }
func (slScheme) OpenAPISecurityScheme() SecuritySchemeObject {
	return &openapi.HTTPBase{Scheme: "bearer"}
}

type slToken string

// The call of a security scheme is made by the solver: the value reaches the field,
// the scheme gets the request as its HTTPConnection, and its error (a 401 with a
// WWW-Authenticate header) is answered. P6 adds the schemes of package security.
func TestSolverCallsSecuritySchemes(t *testing.T) {
	t.Parallel()
	var conns []HTTPConnection
	failure := atomic.Pointer[error]{}
	mk := func() *App {
		a := New()
		var err error
		if p := failure.Load(); p != nil {
			err = *p
		}
		ProvideSecurity[slToken](a, slScheme{err: err, conns: &conns})
		Get(a, "/me", func(_ context.Context, in struct {
			T slToken `security:"me"`
		}) (string, error) {
			return string(in.T), nil
		}, Name("me"))
		return a
	}
	rec, _ := plDo(mk(), "GET", "/me", "", "Authorization", "Bearer abc")
	if rec.Code != 200 || rec.Body.String() != `"Bearer abc"` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if len(conns) != 1 || conns[0] == nil {
		t.Fatalf("conns = %v", conns)
	}
	if _, ok := conns[0].(*Request); !ok {
		t.Fatalf("the scheme got %T, want *Request", conns[0])
	}
	e := exceptions.NewHTTPException(http.StatusUnauthorized, "Not authenticated")
	e.Headers = map[string]string{"WWW-Authenticate": "Bearer"}
	var err error = e
	failure.Store(&err)
	rec, _ = plDo(mk(), "GET", "/me", "")
	if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Body.String() != `{"detail":"Not authenticated"}` {
		t.Fatalf("= %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
}

// Requests do not share anything but the providers: every request has its own cache,
// its own errors and its own Response, also when they run in parallel (run with -race).
func TestSolverConcurrentRequestsAreIndependent(t *testing.T) {
	t.Parallel()
	type unique struct{ n int64 }
	var seq atomic.Int64
	a := New()
	Provide(a, func(_ context.Context, in struct {
		X int `query:"x"`
	}) (*unique, error) {
		return &unique{n: seq.Add(1)*1000 + int64(in.X)}, nil
	})
	type out struct {
		Same bool  `json:"same"`
		X    int64 `json:"x"`
	}
	Get(a, "/x", func(_ context.Context, in struct {
		A *unique `depends:""`
		B *unique `depends:""`
	}) (out, error) {
		return out{Same: in.A == in.B, X: in.A.n % 1000}, nil
	}, Name("x"))
	plBuild(t, a)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 50 {
				x := (i*50 + j) % 997
				rec, _ := slServe(a, fmt.Sprintf("/x?x=%d", x))
				if want := fmt.Sprintf(`{"same":true,"x":%d}`, x); rec.Body.String() != want {
					t.Errorf("= %d %q, want %q", rec.Code, rec.Body, want)
					return
				}
				// The same request with a missing parameter: two reports, no leak into
				// the neighbours.
				rec, _ = slServe(a, "/x")
				if rec.Code != 422 || strings.Count(rec.Body.String(), `"missing"`) != 2 {
					t.Errorf("= %d %q", rec.Code, rec.Body)
					return
				}
			}
		})
	}
	wg.Wait()
}

// A dependency of a dependency that a handler reaches through a nocache use: the node
// runs again but the cache cell keeps the first value (FastAPI: "if key not in cache").
func TestSolverNoCacheKeepsFirstValue(t *testing.T) {
	t.Parallel()
	type counter int
	var n int
	a := New()
	Provide(a, func(context.Context, slNoIn) (counter, error) { n++; return counter(n), nil })
	type out struct{ A, B, C, D int }
	Get(a, "/x", func(_ context.Context, in struct {
		A counter `depends:"nocache"`
		B counter `depends:"nocache"`
		C counter `depends:""`
		D counter `depends:""`
	}) (out, error) {
		return out{int(in.A), int(in.B), int(in.C), int(in.D)}, nil
	}, Name("x"))
	rec, _ := slServe(a, "/x")
	// A runs (1) and fills the slot; B runs again (2) and does not replace it; C and D read 1.
	if rec.Body.String() != `{"a":1,"b":2,"c":1,"d":1}` || n != 2 {
		t.Fatalf("= %q after %d runs", rec.Body, n)
	}
}

// The order of the Dependencies(...) entries and the fields of the input struct.
func TestSolverOrder(t *testing.T) {
	t.Parallel()
	type d1 struct{}
	type d2 struct{}
	type f1 struct{}
	type f2 struct{}
	var log []string
	a := New(Dependencies(di.Dep[d1]()))
	Provide(a, func(context.Context, slNoIn) (d1, error) { log = append(log, "d1"); return d1{}, nil })
	Provide(a, func(context.Context, slNoIn) (d2, error) { log = append(log, "d2"); return d2{}, nil })
	Provide(a, func(context.Context, slNoIn) (f1, error) { log = append(log, "f1"); return f1{}, nil })
	Provide(a, func(context.Context, slNoIn) (f2, error) { log = append(log, "f2"); return f2{}, nil })
	Get(a, "/x", func(context.Context, struct {
		F2 f2 `depends:""`
		F1 f1 `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"), Dependencies(di.Dep[d2]()))
	slServe(a, "/x")
	if want := []string{"d1", "d2", "f2", "f1"}; !slices.Equal(log, want) {
		t.Fatalf("order = %v, want %v", log, want)
	}
}

// slPlan returns the plan of the only API route of a built app.
func slPlan(t testing.TB, a *App) *routePlan {
	t.Helper()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	var p *routePlan
	for _, it := range a.dispatch.Load().Items() {
		if rp, ok := it.Handler.(*routePlan); ok {
			p = rp
		}
	}
	if p == nil {
		t.Fatal("no plan")
	}
	return p
}

// slSolve runs the solver on a GET of target, recovering a panic of a provider.
func slSolve(p *routePlan, target string) (iv *injectValues, res params.BindResult, panicked any, err error) {
	iv = &injectValues{}
	r := httptest.NewRequest("GET", target, nil)
	defer func() { panicked = recover() }()
	res, err = p.solve(r.Context(), p.graphFor(), NewRequest(r), iv)
	return
}

// The scopes a dependency gets are its own copy: whatever a provider does to them
// (append into spare capacity, sort, write an element) stays with that call, also
// with concurrent requests (run with -race).
func TestSolverSecurityScopesAreCopies(t *testing.T) {
	t.Parallel()
	type seen []string
	var bad atomic.Int32
	a := New()
	Provide(a, func(_ context.Context, in struct {
		SC di.SecurityScopes
	}) (seen, error) {
		got := slices.Clone(in.SC.Scopes)
		if !slices.Equal(got, []string{"a", "b", "c"}) {
			bad.Add(1)
		}
		in.SC.Scopes[0] = "x"
		_ = append(in.SC.Scopes, "audit")
		sort.Sort(sort.Reverse(sort.StringSlice(in.SC.Scopes)))
		return got, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		S seen `security:"a b c"`
	}) (seen, error) {
		return in.S, nil
	}, Name("x"))
	plBuild(t, a)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				rec, _ := slServe(a, "/x")
				if rec.Code != 200 || rec.Body.String() != `["a","b","c"]` {
					t.Errorf("= %d %q", rec.Code, rec.Body)
					return
				}
			}
		})
	}
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("%d requests saw scopes changed by another request", bad.Load())
	}
	// The graph's own slice is untouched.
	g := slPlan(t, a).graphFor().g
	for _, n := range g.Nodes {
		if !slices.Equal(n.Scopes, []string{"a", "b", "c"}) {
			t.Fatalf("scopes of the graph node = %v", n.Scopes)
		}
	}
}

// The teardowns of the dependencies that ran are held on every path that stops the
// request: a dependency that returns an error, one that panics, and a validation
// error of a later dependency (FastAPI unwinds the exit stack of the earlier ones).
func TestSolverHoldsCleanupsOnEveryPath(t *testing.T) {
	t.Parallel()
	type first struct{}
	type second struct{}
	type later struct{}
	build := func(mode string) *routePlan {
		a := New()
		ProvideWithCleanup(a, func(context.Context, slNoIn) (first, di.Cleanup, error) {
			return first{}, func(context.Context, error) error { return nil }, nil
		})
		ProvideWithCleanup(a, func(context.Context, slNoIn) (second, di.Cleanup, error) {
			return second{}, func(context.Context, error) error { return nil }, nil
		})
		Provide(a, func(_ context.Context, in struct {
			X int `query:"x"`
		}) (later, error) {
			switch mode {
			case "error":
				return later{}, errors.New("stop")
			case "panic":
				panic("kaboom")
			}
			return later{}, nil
		})
		Get(a, "/x", func(context.Context, struct {
			F first  `depends:""`
			S second `depends:""`
			L later  `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		return slPlan(t, a)
	}
	for _, tc := range []struct {
		mode, target string
		wantErr      bool
		wantPanic    bool
		wantErrs     int
		wantHeld     int
	}{
		{"error", "/x?x=1", true, false, 0, 2},
		{"panic", "/x?x=1", false, true, 0, 2},
		{"validation", "/x", false, false, 1, 2},
		{"ok", "/x?x=1", false, false, 0, 2},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			iv, res, pv, err := slSolve(build(tc.mode), tc.target)
			if (err != nil) != tc.wantErr || (pv != nil) != tc.wantPanic || len(res.Errs) != tc.wantErrs {
				t.Fatalf("err=%v panic=%v errs=%v", err, pv, res.Errs)
			}
			if len(iv.cleanups) != tc.wantHeld {
				t.Fatalf("held %d cleanups, want %d", len(iv.cleanups), tc.wantHeld)
			}
		})
	}
}

// Overrides are changed while requests run: every request answers with one of the
// two providers, and nothing is torn (run with -race; the graph is compiled again for
// each generation).
func TestSolverOverridesWhileServing(t *testing.T) {
	t.Parallel()
	type user string
	a := New()
	Provide(a, func(context.Context, slNoIn) (user, error) { return "real", nil })
	Get(a, "/x", func(_ context.Context, in struct {
		U user `depends:""`
	}) (string, error) {
		return string(in.U), nil
	}, Name("x"))
	plBuild(t, a)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if i%2 == 0 {
				OverrideValue[user](a, "fake")
			} else {
				ClearOverride[user](a)
			}
		}
	})
	var servers sync.WaitGroup
	for range 4 {
		servers.Go(func() {
			for range 200 {
				rec, _ := slServe(a, "/x")
				if b := rec.Body.String(); rec.Code != 200 || (b != `"real"` && b != `"fake"`) {
					t.Errorf("= %d %q", rec.Code, b)
					return
				}
			}
		})
	}
	servers.Wait()
	close(stop)
	wg.Wait()
}

// A dependency can read the body that the route already read (the request caches it).
func TestSolverDependencyReadsBodyAfterTheRoute(t *testing.T) {
	t.Parallel()
	type raw string
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Req *Request
	}) (raw, error) {
		b, err := in.Req.BodyBytes()
		return raw(b), err
	})
	Post(a, "/x", func(_ context.Context, in struct {
		B   pgBody `body:""`
		Raw raw    `depends:""`
	}) (string, error) {
		return string(in.Raw), nil
	}, Name("x"))
	rec, c := plDo(a, "POST", "/x", `{"n":1,"label":"l"}`, "Content-Type", "application/json")
	if rec.Code != 200 || rec.Body.String() != `"{\"n\":1,\"label\":\"l\"}"` || len(c.errs) != 0 {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, c.errs)
	}
}

// A struct dependency whose Resolve has a value receiver is resolved, for T and *T.
type slValueHook struct {
	Q *string `query:"q"`
}

func (v slValueHook) Resolve(context.Context) error {
	if v.Q != nil && *v.Q == "bad" {
		return exceptions.NewHTTPException(http.StatusTeapot, "bad q")
	}
	return nil
}

func TestSolverValueReceiverResolve(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/v", func(_ context.Context, in struct {
		V slValueHook `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("v"))
	Get(a, "/p", func(_ context.Context, in struct {
		V *slValueHook `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("p"))
	for _, path := range []string{"/v", "/p"} {
		if rec, _ := slServe(a, path+"?q=fine"); rec.Code != 200 {
			t.Fatalf("%s = %d %q", path, rec.Code, rec.Body)
		}
		if rec, _ := slServe(a, path+"?q=bad"); rec.Code != 418 || rec.Body.String() != `{"detail":"bad q"}` {
			t.Fatalf("%s = %d %q", path, rec.Code, rec.Body)
		}
	}
}

// The dependencies of an input are as deep as its types are nested, which is fixed by
// the program, so the solver recurses without a limit: a chain of 5000 struct
// dependencies (built with reflect, since Go needs a type for each) compiles and
// solves.
func TestSolverDeepChain(t *testing.T) {
	t.Parallel()
	const depth = 5000
	next := reflect.TypeFor[struct {
		Q *string `query:"q"`
	}]()
	for range depth {
		next = reflect.StructOf([]reflect.StructField{{
			Name: "Next", Type: reflect.PointerTo(next), Tag: `depends:""`,
		}})
	}
	dep, err := params.DependantOf(next)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	g, probs := depgraph.CompileGraph(&depgraph.Route{
		Label: "GET /deep", InType: next, Dependant: dep, Overrides: &a.overrides,
	})
	if len(probs) != 0 || g == nil {
		t.Fatalf("compile: %v", probs)
	}
	pg := &planGraph{g: g}
	g.Walk(func(n *depgraph.Node) { pg.edges += len(n.Edges) })
	r := httptest.NewRequest("GET", "/deep?q=x", nil)
	res, err := (&routePlan{app: a}).solve(r.Context(), pg, NewRequest(r), &injectValues{})
	if err != nil || len(res.Errs) != 0 || !res.In.IsValid() {
		t.Fatalf("solve: %v %v", res.Errs, err)
	}
	if len(g.Nodes) != depth {
		t.Fatalf("nodes = %d", len(g.Nodes))
	}
}
