package core

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
)

func TestBuildNoErrors(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
}

func TestBuildIsIdempotent(t *testing.T) {
	t.Parallel()
	a := New()
	var runs int
	a.addBuildCheck(func() error { runs++; return nil })
	for range 3 {
		if err := a.Build(); err != nil {
			t.Fatal(err)
		}
	}
	if runs != 1 {
		t.Fatalf("check ran %d times, want 1", runs)
	}
}

func TestBuildReturnsSameErrorEveryTime(t *testing.T) {
	t.Parallel()
	a := New()
	boom := errors.New("boom")
	var runs int
	a.addBuildCheck(func() error { runs++; return boom })
	e1, e2 := a.Build(), a.Build()
	if !errors.Is(e1, boom) || e1 != e2 {
		t.Fatalf("errors differ: %v / %v", e1, e2)
	}
	if runs != 1 {
		t.Fatalf("check ran %d times, want 1", runs)
	}
}

func TestBuildAggregatesErrors(t *testing.T) {
	t.Parallel()
	a := New(Title(""))
	e1, e2, e3 := errors.New("first"), errors.New("second"), errors.New("third")
	a.addBuildCheck(func() error { return e1 })
	a.addBuildCheck(func() error { return nil })
	a.addBuildCheck(func() error { return errors.Join(e2, e3) })
	err := a.Build()
	if err == nil {
		t.Fatal("Build() = nil")
	}
	for _, e := range []error{e1, e2, e3} {
		if !errors.Is(err, e) {
			t.Errorf("errors.Is(%v) = false; err = %v", e, err)
		}
	}
	var be *exceptions.BuildError
	if !errors.As(err, &be) || len(be.Errs) != 4 {
		t.Fatalf("errors.As(*BuildError) failed or wrong count: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "Build failed with 4 error(s):\n  - ") {
		t.Errorf("message = %q", err.Error())
	}
	msg := err.Error()
	if !strings.Contains(msg, "A title must be provided") {
		t.Errorf("config error missing from %q", msg)
	}
	// The config error comes first, then the checks in registration order.
	pos := []int{strings.Index(msg, "title"), strings.Index(msg, "first"), strings.Index(msg, "second"), strings.Index(msg, "third")}
	if !slices.IsSorted(pos) || pos[0] < 0 {
		t.Errorf("errors out of order: %q", msg)
	}
}

func TestBuildRecoversPanickingCheck(t *testing.T) {
	t.Parallel()
	a := New()
	var after bool
	a.addBuildCheck(func() error { panic("kaboom") })
	a.addBuildCheck(func() error { after = true; return nil })
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("Build() = %v, want an error mentioning the panic", err)
	}
	if !after {
		t.Fatal("checks after a panicking one must still run")
	}
}

func TestBuildConfigValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts []AppOption
		want string // substring of the error, "" for none
	}{
		{"defaults", nil, ""},
		{"empty title with openapi", []AppOption{Title("")}, "A title must be provided for OpenAPI"},
		{"empty version with openapi", []AppOption{Version("")}, "A version must be provided for OpenAPI"},
		{"empty title without openapi", []AppOption{Title(""), Version(""), OpenAPIURL("")}, ""},
		{"openapi url without slash", []AppOption{OpenAPIURL("openapi.json")}, `OpenAPIURL("openapi.json") must start with "/"`},
		{"docs url without slash", []AppOption{DocsURL("docs")}, `DocsURL("docs") must start with "/"`},
		{"redoc url without slash", []AppOption{RedocURL("redoc")}, `RedocURL("redoc") must start with "/"`},
		{"oauth redirect without slash", []AppOption{SwaggerUIOAuth2RedirectURL("cb")}, `SwaggerUIOAuth2RedirectURL("cb") must start with "/"`},
		{"docs url ignored when openapi disabled", []AppOption{OpenAPIURL(""), DocsURL("docs")}, ""},
		{"negative body size", []AppOption{MaxBodySize(-1)}, "MaxBodySize must not be negative"},
		{"zero body size is valid", []AppOption{MaxBodySize(0)}, ""},
		{"negative form fields", []AppOption{MaxFormFields(-1)}, "MaxFormFields must not be negative"},
		{"negative form files", []AppOption{MaxFormFiles(-1)}, "MaxFormFiles must not be negative"},
		{"negative form part size", []AppOption{MaxFormPartSize(-1)}, "MaxFormPartSize must not be negative"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := New(tc.opts...).Build()
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("Build() = %v, want nil", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("Build() = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestBuildNilMiddlewareResult(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(func(http.Handler) http.Handler { return nil })
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "middleware") {
		t.Fatalf("Build() = %v, want a middleware error", err)
	}
}

func TestBuildConcurrent(t *testing.T) {
	t.Parallel()
	a := New()
	var runs atomic.Int32
	boom := errors.New("boom")
	a.addBuildCheck(func() error { runs.Add(1); return boom })
	const n = 64
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = a.Build()
		}()
	}
	close(start)
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("check ran %d times, want 1", runs.Load())
	}
	for i, err := range errs {
		if !errors.Is(err, boom) {
			t.Fatalf("goroutine %d: %v", i, err)
		}
	}
}

func TestServeHTTPBuildsOnFirstRequest(t *testing.T) {
	t.Parallel()
	a := New()
	var runs int
	a.addBuildCheck(func() error { runs++; return nil })
	for range 3 {
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	}
	if runs != 1 {
		t.Fatalf("check ran %d times, want 1", runs)
	}
}

func TestServeHTTPConcurrentFirstRequests(t *testing.T) {
	t.Parallel()
	a := New()
	var runs atomic.Int32
	a.addBuildCheck(func() error { runs.Add(1); return nil })
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
			if rec.Code != 404 {
				t.Errorf("status = %d", rec.Code)
			}
		}()
	}
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("check ran %d times, want 1", runs.Load())
	}
}

func TestServeHTTPBuildFailureIs500(t *testing.T) {
	t.Parallel()
	a := New()
	a.addBuildCheck(func() error { return errors.New("broken definition") })
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestAddMiddlewareAfterBuildPanics(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		v := recover()
		s, _ := v.(string)
		if !strings.Contains(s, "after") {
			t.Fatalf("recovered %v, want a message about adding after build", v)
		}
	}()
	a.AddMiddleware(func(h http.Handler) http.Handler { return h })
	t.Fatal("AddMiddleware after Build must panic (Starlette: Cannot add middleware after an application has started)")
}

func TestAddMiddlewareNilPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("AddMiddleware(nil) must panic")
		}
	}()
	New().AddMiddleware(nil)
}

func TestCheckRegisteredAfterBuildRebuilds(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("late")
	a.addBuildCheck(func() error { return boom })
	if err := a.Build(); !errors.Is(err, boom) {
		t.Fatalf("Build() = %v, want the late error", err)
	}
}

func TestBuildErrorMessage(t *testing.T) {
	t.Parallel()
	be := &exceptions.BuildError{Errs: []error{errors.New("one"), errors.New("two\nline2")}}
	want := "Build failed with 2 error(s):\n  - one\n  - two\n    line2"
	if be.Error() != want {
		t.Fatalf("Error() = %q, want %q", be.Error(), want)
	}
	if (&exceptions.BuildError{}).Error() != "Build failed with 0 error(s):" {
		t.Fatalf("empty = %q", (&exceptions.BuildError{}).Error())
	}
}

func TestJoinBuildErrorsFlattens(t *testing.T) {
	t.Parallel()
	a, b, c := errors.New("a"), errors.New("b"), errors.New("c")
	nested := &exceptions.BuildError{Errs: []error{a, errors.Join(b, nil)}}
	err := joinBuildErrors([]error{nested, nil, c, errors.Join(a)})
	var be *exceptions.BuildError
	if !errors.As(err, &be) {
		t.Fatalf("%T is not a *BuildError", err)
	}
	if len(be.Errs) != 4 || be.Errs[0] != a || be.Errs[1] != b || be.Errs[2] != c || be.Errs[3] != a {
		t.Fatalf("Errs = %v", be.Errs)
	}
	if joinBuildErrors(nil) != nil || joinBuildErrors([]error{nil}) != nil {
		t.Fatal("no errors must give nil")
	}
}

func TestBuildErrorIsTheTypeOfBuild(t *testing.T) {
	t.Parallel()
	a := New()
	a.addBuildCheck(func() error { return errors.New("x") })
	if _, ok := a.Build().(*exceptions.BuildError); !ok {
		t.Fatalf("Build() returned %T", a.Build())
	}
}

func TestChecksRunWithoutHoldingTheLock(t *testing.T) {
	t.Parallel()
	a := New()
	var late bool
	a.addBuildCheck(func() error {
		// All of these would deadlock if the app lock were held.
		a.addBuildCheck(func() error { late = true; return nil })
		func() {
			defer func() { _ = recover() }()
			a.AddMiddleware(func(h http.Handler) http.Handler { return h })
		}()
		return nil
	})
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	// The check registered while building was not part of that build, so the
	// next Build compiles again and runs it.
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	if !late {
		t.Fatal("the check registered during the build never ran")
	}
}

func TestMiddlewareFactoryMayCallAddMiddleware(t *testing.T) {
	t.Parallel()
	a := New()
	var recovered any
	a.AddMiddleware(func(next http.Handler) http.Handler {
		func() {
			defer func() { recovered = recover() }()
			a.AddMiddleware(func(h http.Handler) http.Handler { return h })
		}()
		return next
	})
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	if recovered == nil {
		t.Fatal("AddMiddleware during the build must panic, the app being frozen")
	}
}

func TestReentrantBuildIsAnError(t *testing.T) {
	t.Parallel()
	a := New()
	var inner error
	a.addBuildCheck(func() error { inner = a.Build(); return nil })
	if err := a.Build(); err != nil {
		t.Fatalf("outer Build() = %v", err)
	}
	if inner == nil || !strings.Contains(inner.Error(), "while the app is being built") {
		t.Fatalf("inner Build() = %v", inner)
	}
	var be *exceptions.BuildError
	if !errors.As(inner, &be) {
		t.Fatalf("inner error is %T", inner)
	}
}

func TestReentrantServeHTTPFromFactory(t *testing.T) {
	t.Parallel()
	a := New()
	var code int
	a.AddMiddleware(func(next http.Handler) http.Handler {
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		code = rec.Code
		return next
	})
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	if code != 500 {
		t.Fatalf("re-entrant ServeHTTP = %d, want 500", code)
	}
}

func TestInvalidateKeepsAddMiddlewareClosed(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	a.invalidate()
	defer func() {
		if recover() == nil {
			t.Fatal("AddMiddleware after invalidate must still panic")
		}
	}()
	a.AddMiddleware(func(h http.Handler) http.Handler { return h })
}

func TestBuildFailureIsReportedToTheReporter(t *testing.T) {
	t.Parallel()
	a := New()
	boom := errors.New("broken")
	a.addBuildCheck(func() error { return boom })
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || len(c.errs) != 1 || !errors.Is(c.errs[0], boom) {
		t.Fatalf("got %d, reported %v", rec.Code, c.errs)
	}
}
