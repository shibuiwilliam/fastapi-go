package core_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The bridge for extension packages (core/export_ext.go; docs/design/graphql.md §8.5.2,
// docs/design/grpc.md §9.2.3, P10-11). These tests are written the way graphql/ and
// grpcx/ use it, from outside package core: an ExtInputs with entries, attached to a
// route; a session per operation that solves the entries with the dependencies, the
// Override, the cache, the lifespan and the cleanups of the REST engine.

type (
	exDB   struct{ id int }
	exUser string
	exConf struct{ v string }

	// exEntryA and exEntryB are the input structs of two "resolvers" of one operation.
	exEntryA struct {
		DB   *exDB  `depends:""`
		User exUser `depends:""`
		Tag  string `header:"x-tag"`
		// N is an argument: the caller binds it.
		N int `query:"n"`
	}
	exEntryB struct {
		User exUser `depends:""`
	}
)

// exLog is a goroutine-safe event log.
type exLog struct {
	mu sync.Mutex
	l  []string
}

func (l *exLog) add(s string) {
	l.mu.Lock()
	l.l = append(l.l, s)
	l.mu.Unlock()
}

func (l *exLog) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.l, ",")
}

// exWorld is an app with a database that is opened once per operation and closed by a
// cleanup, and a user that depends on it and on a header.
type exWorld struct {
	app    *core.App
	log    *exLog
	opened atomic.Int32
	users  atomic.Int32
}

func newExWorld(scope di.Scope) *exWorld {
	w := &exWorld{app: core.New(), log: &exLog{}}
	core.ProvideWithCleanup(w.app, func(context.Context, struct{}) (*exDB, di.Cleanup, error) {
		id := int(w.opened.Add(1))
		w.log.add(fmt.Sprintf("open%d", id))
		return &exDB{id}, func(_ context.Context, err error) error {
			w.log.add(fmt.Sprintf("close%d(%v)", id, err))
			return nil
		}, nil
	}, di.ProvideScope(scope))
	core.Provide(w.app, func(_ context.Context, in struct {
		DB   *exDB  `depends:""`
		Name string `header:"x-user"`
	}) (exUser, error) {
		w.users.Add(1)
		return exUser(fmt.Sprintf("%s#%d", in.Name, in.DB.id)), nil
	})
	return w
}

func exEntries() ([]core.ExtEntry, error) {
	return []core.ExtEntry{
		{Label: "test field Query.a", In: reflect.TypeFor[exEntryA]()},
		{Label: "test field Query.b", In: reflect.TypeFor[exEntryB]()},
	}, nil
}

func exInputs(rootArgs bool) *core.ExtInputs {
	return core.NewExtInputs(core.ExtSpec{Prepare: exEntries, RootArgs: rootArgs})
}

type exReqIn struct {
	Req *core.Request
}

// orderWriter records "write" in the log at the first byte of the response.
type orderWriter struct {
	http.ResponseWriter
	log  *exLog
	once sync.Once
}

func (o *orderWriter) WriteHeader(code int) {
	o.once.Do(func() { o.log.add("write") })
	o.ResponseWriter.WriteHeader(code)
}

func (o *orderWriter) Write(b []byte) (int, error) {
	o.once.Do(func() { o.log.add("write") })
	return o.ResponseWriter.Write(b)
}

func exServe(t testing.TB, w *exWorld, method, target string, hdr http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	w.app.ServeHTTP(&orderWriter{ResponseWriter: rec, log: w.log}, req)
	if err := w.app.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	return rec
}

// A session solves the entries with the dependencies of the app: a dependency that two
// entries need runs once for the operation (the cache is shared), the header parameters
// are read from the request, the argument is left to the caller.
func TestExtSessionSolvesEntriesLikeREST(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		var gotN int
		a, errs, err := s.Solve(ctx, 0, func(in reflect.Value) []schema.ErrorDetail {
			gotN = in.Interface().(exEntryA).N
			in.FieldByName("N").SetInt(42)
			return nil
		})
		if err != nil || len(errs) != 0 {
			return "", fmt.Errorf("a: %v %v", errs, err)
		}
		b, errs, err := s.Solve(ctx, 1, nil)
		if err != nil || len(errs) != 0 {
			return "", fmt.Errorf("b: %v %v", errs, err)
		}
		if err := s.Finish(nil); err != nil {
			return "", err
		}
		ea, eb := a.Interface().(exEntryA), b.Interface().(exEntryB)
		return fmt.Sprintf("%d|%s|%s|%d|%s|bound before=%d", ea.DB.id, ea.User, ea.Tag, ea.N, eb.User, gotN), nil
	}, core.Name("ext"), core.WithExtInputs(x))

	rec := exServe(t, w, "GET", "/ext?n=7", http.Header{"X-User": {"ann"}, "X-Tag": {"t1"}})
	if rec.Code != 200 || rec.Body.String() != `"1|ann#1|t1|42|ann#1|bound before=0"` {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if w.opened.Load() != 1 || w.users.Load() != 1 {
		t.Errorf("db opened %d times, user built %d times; the operation shares them (want 1 and 1)", w.opened.Load(), w.users.Load())
	}
	// The function scoped cleanup ran before the response was written.
	if got := w.log.all(); got != "open1,close1(<nil>),write" {
		t.Errorf("log = %s", got)
	}

	// Another operation has its own cache.
	exServe(t, w, "GET", "/ext", http.Header{"X-User": {"bob"}, "X-Tag": {"t"}})
	if w.opened.Load() != 2 {
		t.Errorf("a second operation must open its own db, opened %d", w.opened.Load())
	}
}

// A request-scoped cleanup runs after the response was written, as for the dependencies of
// a route; with own == false the session hands its cleanups to the request.
func TestExtSessionRequestScopeCleanupRunsAfterTheResponse(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeRequest)
	x := exInputs(false)
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 1, nil); err != nil {
			return "", err
		}
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := exServe(t, w, "GET", "/ext", http.Header{"X-User": {"ann"}})
	if rec.Code != 200 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if got := w.log.all(); got != "open1,write,close1(<nil>)" {
		t.Errorf("log = %s, want the request scope to close after the response", got)
	}
}

// The error of the handler reaches the cleanups the session handed to the request.
func TestExtSessionCleanupsSeeTheError(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	boom := errors.New("boom")
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 1, nil); err != nil {
			return "", err
		}
		_ = s.Finish(nil)
		return "", boom
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := exServe(t, w, "GET", "/ext", http.Header{"X-User": {"ann"}})
	if rec.Code != 500 {
		t.Fatalf("= %d", rec.Code)
	}
	if got := w.log.all(); !strings.HasPrefix(got, "open1,close1(") {
		t.Errorf("log = %s", got)
	}
}

// Override replaces a dependency of the session, also after the first operation (the
// graphs of the session are compiled again for a new generation of the overrides).
func TestExtSessionHonoursOverrides(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		b, errs, err := s.Solve(ctx, 1, nil)
		if err != nil || len(errs) != 0 {
			return "", fmt.Errorf("%v %v", errs, err)
		}
		return string(b.Interface().(exEntryB).User), s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	hdr := http.Header{"X-User": {"ann"}}
	if rec := exServe(t, w, "GET", "/ext", hdr); rec.Body.String() != `"ann#1"` {
		t.Fatalf("before = %s", rec.Body)
	}
	core.OverrideValue[exUser](w.app, "fake")
	if rec := exServe(t, w, "GET", "/ext", hdr); rec.Body.String() != `"fake"` {
		t.Fatalf("overridden = %s", rec.Body)
	}
	core.ClearOverride[exUser](w.app)
	if rec := exServe(t, w, "GET", "/ext", hdr); rec.Body.String() != `"ann#2"` {
		t.Fatalf("cleared = %s", rec.Body)
	}
}

// The errors of Solve are the validation errors in REST's order: the dependencies first
// (the deepest first), then the header and cookie parameters of the entry, then what the
// caller's binder reports. The entry's input is returned even with errors.
func TestExtSessionValidationErrorsOrder(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	var got []schema.ErrorDetail
	var inValid bool
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		a, errs, err := s.Solve(ctx, 0, func(reflect.Value) []schema.ErrorDetail {
			return []schema.ErrorDetail{schema.NewErrorDetail("missing", nil, nil)}
		})
		got, inValid = errs, a.IsValid()
		_ = s.Finish(err)
		return "done", err
	}, core.Name("ext"), core.WithExtInputs(x))
	exServe(t, w, "GET", "/ext", nil)
	var locs []string
	for _, e := range got {
		parts := make([]string, len(e.Loc))
		for i, p := range e.Loc {
			parts[i] = fmt.Sprint(p)
		}
		locs = append(locs, strings.Join(parts, "."))
	}
	// x-user belongs to the provider of the user (a sub-dependency), x-tag to the entry.
	if want := "header.x-user,header.x-tag,"; strings.Join(locs, ",") != want {
		t.Errorf("error locations = %q, want %q", strings.Join(locs, ","), want)
	}
	if !inValid {
		t.Error("the input must be returned together with validation errors")
	}
	// The dependency that failed validation did not run; the database it needs did.
	if w.users.Load() != 0 {
		t.Errorf("the user provider ran %d times with a validation error below it", w.users.Load())
	}
}

// The argument parameters of an entry are the caller's only with RootArgs. Without it the
// binder reports them like a route does.
func TestExtSessionRootArgsFlag(t *testing.T) {
	t.Parallel()
	for _, rootArgs := range []bool{false, true} {
		t.Run(fmt.Sprintf("RootArgs=%v", rootArgs), func(t *testing.T) {
			t.Parallel()
			w := newExWorld(di.ScopeFunction)
			x := exInputs(rootArgs)
			var errs []schema.ErrorDetail
			core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
				s, err := core.NewExtSession(ctx, in.Req, x, false)
				if err != nil {
					return "", err
				}
				_, errs, err = s.Solve(ctx, 0, nil)
				_ = s.Finish(err)
				return "x", err
			}, core.Name("ext"), core.WithExtInputs(x))
			exServe(t, w, "GET", "/ext", http.Header{"X-User": {"u"}, "X-Tag": {"t"}})
			// The query parameter n is required by the struct (no default, not a pointer).
			if rootArgs && len(errs) != 0 {
				t.Errorf("RootArgs: errors = %+v", errs)
			}
			if !rootArgs && (len(errs) != 1 || errs[0].Type != "missing") {
				t.Errorf("without RootArgs the missing query parameter is reported: %+v", errs)
			}
		})
	}
}

// An error of a provider is returned as err (the caller fails that operation field), not
// as a validation error.
func TestExtSessionProviderError(t *testing.T) {
	t.Parallel()
	w := core.New()
	boom := errors.New("boom")
	core.Provide(w, func(context.Context, struct{}) (exUser, error) { return "", boom })
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "b", In: reflect.TypeFor[exEntryB]()}}, nil
	}})
	var solveErr error
	core.Get(w, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		_, _, solveErr = s.Solve(ctx, 0, nil)
		return "x", s.Finish(solveErr)
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := httptest.NewRecorder()
	w.ServeHTTP(rec, httptest.NewRequest("GET", "/ext", nil))
	if !errors.Is(solveErr, boom) {
		t.Fatalf("Solve error = %v (response %d %s)", solveErr, rec.Code, rec.Body)
	}
}

// NewExtSession needs the route that serves the connection to have the ExtInputs attached.
func TestNewExtSessionWithoutTheRoute(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x, other := exInputs(true), exInputs(true)
	var e1, e2 error
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		_, e1 = core.NewExtSession(ctx, in.Req, other, false)
		_, e2 = core.NewExtSession(ctx, nil, x, false)
		return "x", nil
	}, core.Name("ext"), core.WithExtInputs(x))
	exServe(t, w, "GET", "/ext", nil)
	if e1 == nil || !strings.Contains(e1.Error(), "not attached") {
		t.Errorf("a session for ExtInputs that the route does not have: %v", e1)
	}
	if e2 == nil {
		t.Error("a nil connection must be an error")
	}
}

// Solve is safe for concurrent use and the cache is one cell per key: a dependency that many
// concurrent solves need runs once (singleflight).
func TestExtSessionConcurrentSolvesShareTheCache(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	const n = 32
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		var wg sync.WaitGroup
		errc := make(chan error, n)
		for range n {
			wg.Go(func() {
				_, errs, err := s.Solve(ctx, 1, nil)
				if err == nil && len(errs) > 0 {
					err = fmt.Errorf("%v", errs)
				}
				errc <- err
			})
		}
		wg.Wait()
		close(errc)
		for err := range errc {
			if err != nil {
				_ = s.Finish(err)
				return "", err
			}
		}
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := exServe(t, w, "GET", "/ext", http.Header{"X-User": {"u"}})
	if rec.Code != 200 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if w.opened.Load() != 1 || w.users.Load() != 1 {
		t.Errorf("opened %d, users %d: want 1 and 1", w.opened.Load(), w.users.Load())
	}
	if got := w.log.all(); got != "open1,close1(<nil>),write" {
		t.Errorf("log = %s", got)
	}
}

// own == true: the caller ends the session. EndFunction runs the function scoped cleanups,
// End the request scoped ones on a goroutine the App tracks, Finish both and returns the
// replacing error; a second call is ignored.
func TestExtSessionOwnedEnds(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	a := core.New()
	cl := func(name string, replace error) func(context.Context, error) error {
		return func(_ context.Context, err error) error {
			log.add(fmt.Sprintf("%s(%v)", name, err))
			return replace
		}
	}
	type (
		fnDep  struct{}
		reqDep struct{}
	)
	core.ProvideWithCleanup(a, func(context.Context, struct{}) (fnDep, di.Cleanup, error) {
		return fnDep{}, cl("fn", nil), nil
	}, di.ProvideScope(di.ScopeFunction))
	failing := errors.New("cleanup failed")
	core.ProvideWithCleanup(a, func(context.Context, struct{}) (reqDep, di.Cleanup, error) {
		return reqDep{}, cl("req", failing), nil
	}, di.ProvideScope(di.ScopeRequest))
	type both struct {
		F fnDep  `depends:""`
		R reqDep `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "both", In: reflect.TypeFor[both]()}}, nil
	}})
	var finish1, finish2 error
	core.Get(a, "/own", func(ctx context.Context, in exReqIn) (string, error) {
		// EndFunction, then End.
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		if err := s.EndFunction(nil); err != nil {
			return "", err
		}
		log.add("function-ended")
		s.EndFunction(nil) // ignored
		s.End(nil)
		s.End(nil) // ignored
		log.add("end-returned")

		// Finish runs both and returns what replaced the error.
		s2, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		if _, _, err := s2.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		finish1 = s2.Finish(nil)
		finish2 = s2.Finish(nil)
		return "ok", nil
	}, core.Name("own"), core.WithExtInputs(x))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/own", nil))
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	got := log.all()
	// End starts a goroutine: its cleanup may run before or after "end-returned", but after
	// "function-ended". The second session's Finish is synchronous and ran in the handler.
	if !strings.HasPrefix(got, "fn(<nil>),function-ended,") {
		t.Errorf("log = %s", got)
	}
	if !errors.Is(finish1, failing) {
		t.Errorf("Finish must return the error that a cleanup left: %v", finish1)
	}
	if finish2 != nil {
		t.Errorf("a second Finish is ignored: %v", finish2)
	}
	if n := strings.Count(got, "req("); n != 2 {
		t.Errorf("request scoped cleanups ran %d times, want 2 (one per session): %s", n, got)
	}
	if n := strings.Count(got, "fn("); n != 2 {
		t.Errorf("function scoped cleanups ran %d times, want 2: %s", n, got)
	}
}

// Without EndFunction an owned session's End still runs the function scoped cleanups.
func TestExtSessionEndRunsLeftoverFunctionCleanups(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 1, nil); err != nil {
			return "", err
		}
		s.End(nil)
		return "ok", nil
	}, core.Name("ext"), core.WithExtInputs(x))
	exServe(t, w, "GET", "/ext", http.Header{"X-User": {"u"}})
	if got := w.log.all(); !strings.Contains(got, "close1(") {
		t.Errorf("the cleanup was left: %s", got)
	}
}

// A lifespan scoped dependency that only an entry uses is started by Startup and shared by
// every operation.
func TestExtEntriesStartLifespanDependencies(t *testing.T) {
	t.Parallel()
	a := core.New()
	var started atomic.Int32
	var stopped atomic.Int32
	core.ProvideWithCleanup(a, func(context.Context, struct{}) (*exConf, di.Cleanup, error) {
		started.Add(1)
		return &exConf{"cfg"}, func(context.Context, error) error { stopped.Add(1); return nil }, nil
	}, di.ProvideScope(di.ScopeLifespan))
	type conf struct {
		C *exConf `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "conf", In: reflect.TypeFor[conf]()}}, nil
	}})
	var seen []*exConf
	var mu sync.Mutex
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		c, _, err := s.Solve(ctx, 0, nil)
		if err != nil {
			return "", err
		}
		mu.Lock()
		seen = append(seen, c.Interface().(conf).C)
		mu.Unlock()
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/ext", nil))
		if rec.Code != 200 {
			t.Fatalf("= %d %s", rec.Code, rec.Body)
		}
	}
	if started.Load() != 1 || len(seen) != 2 || seen[0] != seen[1] {
		t.Errorf("started %d, values shared %v", started.Load(), len(seen) == 2 && seen[0] == seen[1])
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stopped.Load() != 1 {
		t.Errorf("stopped %d", stopped.Load())
	}
}

// max_concurrency applies per unit held until the session's cleanup: a second session waits
// for the first to end (and does not deadlock on itself within one session).
func TestExtSessionMaxConcurrencyHeldUntilCleanup(t *testing.T) {
	t.Parallel()
	a := core.New()
	core.ProvideWithCleanup(a, func(context.Context, struct{}) (*exDB, di.Cleanup, error) {
		return &exDB{}, func(context.Context, error) error { return nil }, nil
	}, di.ProvideMaxConcurrency(1), di.ProvideScope(di.ScopeFunction))
	type one struct {
		DB *exDB `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "one", In: reflect.TypeFor[one]()}}, nil
	}})
	var firstDone, secondTimedOut atomic.Bool
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s1, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		if _, _, err := s1.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		// The unit is held until s1 ends: a second session cannot get it.
		s2, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		_, _, err = s2.Solve(short, 0, nil)
		cancel()
		secondTimedOut.Store(err != nil)
		_ = s2.Finish(err)
		if err := s1.Finish(nil); err != nil {
			return "", err
		}
		firstDone.Store(true)
		// Now it is free again.
		s3, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		_, _, err = s3.Solve(ctx, 0, nil)
		_ = s3.Finish(err)
		return "ok", err
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/ext", nil))
	if rec.Code != 200 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if !secondTimedOut.Load() || !firstDone.Load() {
		t.Errorf("secondTimedOut=%v firstDone=%v", secondTimedOut.Load(), firstDone.Load())
	}
}

// Build reports the definition errors of the entries with the others, in one *BuildError:
// a type nothing provides, the extension's own Check, an input that is not a struct, and
// the error of Prepare. The same problem on several routes is one error.
func TestExtBuildErrors(t *testing.T) {
	t.Parallel()
	type missing struct{ X *exConf }
	type needsX struct {
		C *exConf `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{
		Prepare: func() ([]core.ExtEntry, error) {
			return []core.ExtEntry{
				{Label: "test field Query.m", In: reflect.TypeFor[needsX]()},
				{Label: "test field Query.checked", In: reflect.TypeFor[exEntryB]()},
				{Label: "test field Query.nostruct", In: reflect.TypeFor[int]()},
			}, nil
		},
		Check: func(e core.ExtEntry, g *depgraph.Graph) []error {
			if e.Label == "test field Query.checked" {
				return []error{errors.New("this extension forbids that")}
			}
			return nil
		},
	})
	_ = missing{}
	a := core.New()
	core.Provide(a, func(context.Context, struct{}) (exUser, error) { return "u", nil })
	h := func(context.Context, struct{}) (string, error) { return "", nil }
	core.Get(a, "/g", h, core.Name("g"), core.WithExtInputs(x))
	core.Post(a, "/p", h, core.Name("p"), core.WithExtInputs(x))
	err := a.Build()
	if err == nil {
		t.Fatal("Build must fail")
	}
	var be interface{ Unwrap() []error }
	if !errors.As(err, &be) {
		t.Fatalf("not a joined error: %T", err)
	}
	msg := err.Error()
	for _, want := range []string{
		"no provider for type *core_test.exConf",
		"test field Query.m (GET /g)",
		"test field Query.m (POST /p)",
		"test field Query.checked",
		"this extension forbids that",
		"test field Query.nostruct",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the Build error lacks %q:\n%s", want, msg)
		}
	}
	// The missing provider is one error that names both routes.
	if n := strings.Count(msg, "no provider for type *core_test.exConf"); n != 1 {
		t.Errorf("the missing provider is reported %d times, want once:\n%s", n, msg)
	}
	// The Check error is one error as well, naming both routes.
	if n := strings.Count(msg, "this extension forbids that"); n != 1 {
		t.Errorf("the Check error is reported %d times, want once:\n%s", n, msg)
	}
}

func TestExtPrepareError(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		calls.Add(1)
		return nil, errors.New("schema is invalid")
	}})
	a := core.New()
	h := func(context.Context, struct{}) (string, error) { return "", nil }
	core.Get(a, "/g", h, core.Name("g"), core.WithExtInputs(x))
	core.Post(a, "/p", h, core.Name("p"), core.WithExtInputs(x))
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "schema is invalid") {
		t.Fatalf("Build = %v", err)
	}
	if strings.Count(err.Error(), "schema is invalid") != 1 {
		t.Errorf("the Prepare error must be reported once: %v", err)
	}
	_ = a.Build()
	if calls.Load() != 1 {
		t.Errorf("Prepare ran %d times, want once per ExtInputs", calls.Load())
	}
}

// A route with ExtInputs and no entries builds.
func TestExtWithoutProblemsBuilds(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	core.Get(w.app, "/ext", func(context.Context, struct{}) (string, error) { return "", nil },
		core.Name("ext"), core.WithExtInputs(exInputs(true)))
	if err := w.app.Build(); err != nil {
		t.Fatal(err)
	}
}

// A WebSocket route accepts the option (it is not on the list of rejected ones) and a raw
// route does not.
func TestExtInputsRouteKinds(t *testing.T) {
	t.Parallel()
	x := exInputs(true)
	a := core.New()
	core.WebSocketRoute(a, "/ws", func(context.Context, *core.WebSocket, struct{}) error { return nil },
		core.Name("ws"), core.WithExtInputs(x))
	func() {
		defer func() {
			if v := recover(); v == nil || !strings.Contains(fmt.Sprint(v), "WithExtInputs") {
				t.Errorf("AddRoute must reject WithExtInputs, got %v", v)
			}
		}()
		a.AddRoute("/raw", nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), core.WithExtInputs(x))
	}()
	func() {
		defer func() {
			if v := recover(); v == nil {
				t.Error("a nil ExtInputs must panic")
			}
		}()
		core.WithExtInputs(nil)
	}()
}

// Cleanups run in the reverse order of resolution, so a dependency is cleaned up after the
// ones that needed it, in whatever order the Solve calls of the session finished.
func TestExtSessionCleanupOrderFollowsResolution(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	// The user holds a cleanup of its own; it needs the db.
	core.ProvideWithCleanup(w.app, func(_ context.Context, in struct {
		DB *exDB `depends:""`
	}) (*exConf, di.Cleanup, error) {
		return &exConf{"c"}, func(context.Context, error) error { w.log.add("closeConf"); return nil }, nil
	}, di.ProvideScope(di.ScopeFunction))
	type needsConf struct {
		C *exConf `depends:""`
	}
	type needsDB struct {
		DB *exDB `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{RootArgs: true, Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{
			{Label: "conf", In: reflect.TypeFor[needsConf]()},
			{Label: "db", In: reflect.TypeFor[needsDB]()},
		}, nil
	}})
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		// The second entry's Solve comes last but only uses the db the first one opened.
		for _, i := range []int{0, 1} {
			if _, _, err := s.Solve(ctx, i, nil); err != nil {
				return "", err
			}
		}
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	exServe(t, w, "GET", "/ext", nil)
	if got := w.log.all(); got != "open1,closeConf,close1(<nil>),write" {
		t.Errorf("log = %s, want the conf (which needs the db) closed before the db", got)
	}
}

// A provider that panics in a Solve leaves the cleanups of what ran before it with the
// session; the caller's deferred Finish runs them and the panic reaches the server-error
// layer as for a route.
func TestExtSessionPanicKeepsTheCleanups(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	core.Provide(w.app, func(context.Context, struct {
		DB *exDB `depends:""`
	}) (*exConf, error) {
		panic("kaboom")
	})
	type needsConf struct {
		C *exConf `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{RootArgs: true, Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "conf", In: reflect.TypeFor[needsConf]()}}, nil
	}})
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		defer func() { _ = s.Finish(nil) }()
		_, _, err = s.Solve(ctx, 0, nil)
		return "ok", err
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := exServe(t, w, "GET", "/ext", nil)
	if rec.Code != 500 {
		t.Fatalf("= %d", rec.Code)
	}
	if got := w.log.all(); !strings.Contains(got, "open1") || !strings.Contains(got, "close1(") {
		t.Errorf("log = %s: the db that ran before the panic must be cleaned up", got)
	}
}

// ---- the end of a session (P10-11 review) -------------------------------------------------

type (
	// exOneDB uses the database through the cache; exNoCacheDB runs the provider every time.
	exOneDB struct {
		DB *exDB `depends:""`
	}
	exNoCacheDB struct {
		DB *exDB `depends:"nocache"`
	}
)

// exDBApp is an app whose *exDB provider logs "openN" and "closeN(err)", keeps at most
// limit (> 0) open databases at a time, and calls before (if not nil) first: an error of it
// is the error of the provider. cleanup false leaves the provider without a teardown.
func exDBApp(log *exLog, scope di.Scope, limit int, cleanup bool, before func(context.Context) error) (*core.App, *atomic.Int32) {
	a := core.New()
	var opened atomic.Int32
	var opts []di.ProvideOption
	opts = append(opts, di.ProvideScope(scope))
	if limit > 0 {
		opts = append(opts, di.ProvideMaxConcurrency(limit))
	}
	core.ProvideWithCleanup(a, func(ctx context.Context, _ struct{}) (*exDB, di.Cleanup, error) {
		if before != nil {
			if err := before(ctx); err != nil {
				return nil, nil, err
			}
		}
		id := int(opened.Add(1))
		log.add(fmt.Sprintf("open%d", id))
		if !cleanup {
			return &exDB{id}, nil, nil
		}
		return &exDB{id}, func(_ context.Context, err error) error {
			log.add(fmt.Sprintf("close%d(%v)", id, err))
			return nil
		}, nil
	}, opts...)
	return a, &opened
}

func exDBInputs() *core.ExtInputs {
	return core.NewExtInputs(core.ExtSpec{RootArgs: true, Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{
			{Label: "one", In: reflect.TypeFor[exOneDB]()},
			{Label: "nocache", In: reflect.TypeFor[exNoCacheDB]()},
		}, nil
	}})
}

// within fails the test if fn does not return in a few seconds (a deadlock).
func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still running after 10s (deadlock?)", what)
	}
}

// A session without own that the handler does not end (it panics, returns, forgets Finish)
// is ended by the request, in REST's order, and its units of max_concurrency come back.
func TestExtSessionNotEndedByTheHandlerIsCleanedUpWithTheRequest(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		// run is the handler after the session solved entry 0.
		run func(s *core.ExtSession) (string, error)
		// order is the log of a successful scope (the panic and error cases only count).
		fn, req string
		sees    string
	}{
		{"forgotten Finish", 200, func(*core.ExtSession) (string, error) { return "ok", nil },
			"open1,close1(<nil>),write", "open1,write,close1(<nil>)", ""},
		{"handler error", 500, func(*core.ExtSession) (string, error) { return "", errors.New("handler failed") }, "", "", "handler failed"},
		{"handler panic", 500, func(*core.ExtSession) (string, error) { panic("kaboom") }, "", "", "kaboom"},
	}
	for _, tc := range cases {
		for _, scope := range []di.Scope{di.ScopeFunction, di.ScopeRequest} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, scope), func(t *testing.T) {
				t.Parallel()
				log := &exLog{}
				a, opened := exDBApp(log, scope, 1, true, nil)
				x := exDBInputs()
				core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
					s, err := core.NewExtSession(ctx, in.Req, x, false)
					if err != nil {
						return "", err
					}
					if _, _, err := s.Solve(ctx, 0, nil); err != nil {
						return "", err
					}
					return tc.run(s)
				}, core.Name("ext"), core.WithExtInputs(x))
				w := &exWorld{app: a, log: log}
				rec := exServe(t, w, "GET", "/ext", nil)
				if rec.Code != tc.status {
					t.Fatalf("= %d %s", rec.Code, rec.Body)
				}
				got := log.all()
				if n := strings.Count(got, "close1("); n != 1 {
					t.Fatalf("the database was closed %d times, want 1: %s", n, got)
				}
				if tc.sees != "" && !strings.Contains(got, tc.sees) {
					t.Errorf("the cleanup must see the error %q: %s", tc.sees, got)
				}
				if want := map[di.Scope]string{di.ScopeFunction: tc.fn, di.ScopeRequest: tc.req}[scope]; want != "" && got != want {
					t.Errorf("log = %s, want %s", got, want)
				}
				// The unit of max_concurrency (1) is free again: another request gets it.
				within(t, "second request", func() { exServe(t, w, "GET", "/ext", nil) })
				if opened.Load() != 2 {
					t.Errorf("the second request opened %d databases in all, want 2", opened.Load())
				}
			})
		}
	}
}

// Ending a session after the handler returned cannot run its cleanups (the request has
// them): the call says so, and the cleanups still run exactly once, with the request.
func TestExtSessionEndedAfterTheHandlerReturned(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	a, _ := exDBApp(log, di.ScopeFunction, 0, true, nil)
	x := exDBInputs()
	var sess *core.ExtSession
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		sess = s
		return "ok", nil
	}, core.Name("ext"), core.WithExtInputs(x))
	exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil)
	if got := log.all(); got != "open1,close1(<nil>),write" {
		t.Fatalf("log = %s", got)
	}
	for name, err := range map[string]error{
		"Finish":      sess.Finish(nil),
		"EndFunction": sess.EndFunction(nil),
	} {
		if err == nil || !strings.Contains(err.Error(), "handler") {
			t.Errorf("%s after the handler returned: %v, want an error that says so", name, err)
		}
	}
	sess.End(nil) // logs; must not panic or run anything
	if _, _, err := sess.Solve(context.Background(), 0, nil); err == nil {
		t.Error("Solve after the session was ended must fail")
	}
	if got := log.all(); got != "open1,close1(<nil>),write" {
		t.Errorf("late calls changed the log: %s", got)
	}
}

// A Solve that finishes after the session ended has nothing to hand its cleanup to: the
// cleanup runs at once (and gives its unit back), and Solve says that it was too late.
func TestExtSessionLateSolveCleansUpAtOnce(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{true, false} {
		t.Run(fmt.Sprintf("own=%v", own), func(t *testing.T) {
			t.Parallel()
			log := &exLog{}
			started, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			var calls atomic.Int32
			a, _ := exDBApp(log, di.ScopeFunction, 1, true, func(context.Context) error {
				if calls.Add(1) == 1 {
					once.Do(func() { close(started) })
					<-release
				}
				return nil
			})
			x := exDBInputs()
			solved := make(chan error, 1)
			core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
				s, err := core.NewExtSession(ctx, in.Req, x, own)
				if err != nil {
					return "", err
				}
				go func() {
					_, _, err := s.Solve(ctx, 0, nil)
					solved <- err
				}()
				<-started
				// The operation ends while a Solve is still running.
				if own {
					if err := s.Finish(nil); err != nil {
						return "", err
					}
				}
				return "ok", nil
			}, core.Name("ext"), core.WithExtInputs(x))
			exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil)
			if got := log.all(); got != "write" {
				t.Fatalf("log before the late Solve ends = %s", got)
			}
			close(release)
			var err error
			select {
			case err = <-solved:
			case <-time.After(10 * time.Second):
				t.Fatal("the late Solve did not return")
			}
			if err == nil || !strings.Contains(err.Error(), "ended") {
				t.Errorf("late Solve = %v, want an error that says the session had ended", err)
			}
			if got := log.all(); got != "write,open1,close1(<nil>)" {
				t.Errorf("log = %s: the late cleanup must run at once, once", got)
			}
			// Its unit is free: a new request gets it (max_concurrency is 1).
			within(t, "next request", func() { exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil) })
		})
	}
}

// Two Solves of one session that run the same limited dependency (different cache cells:
// nocache) at the same time: when the first one is done and keeps the only unit until its
// cleanup, the other waits for itself, which is reported and not waited for for ever. A
// dependency without teardown only makes the second wait its turn.
func TestExtSessionConcurrentSolvesSelfWait(t *testing.T) {
	t.Parallel()
	for _, cleanup := range []bool{true, false} {
		t.Run(fmt.Sprintf("cleanup=%v", cleanup), func(t *testing.T) {
			t.Parallel()
			log := &exLog{}
			release := make(chan struct{})
			var calls atomic.Int32
			a, opened := exDBApp(log, di.ScopeFunction, 1, cleanup, func(context.Context) error {
				if calls.Add(1) == 1 {
					<-release // the first provider holds the unit while the other one waits
				}
				return nil
			})
			x := exDBInputs()
			var errs [2]error
			core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
				ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				s, err := core.NewExtSession(ctx, in.Req, x, true)
				if err != nil {
					return "", err
				}
				var wg sync.WaitGroup
				for i := range errs {
					wg.Go(func() { _, _, errs[i] = s.Solve(ctx, 1, nil) })
				}
				time.Sleep(50 * time.Millisecond)
				close(release)
				wg.Wait()
				return "ok", s.Finish(nil)
			}, core.Name("ext"), core.WithExtInputs(x))
			start := time.Now()
			within(t, "the request", func() { exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil) })
			if time.Since(start) > 5*time.Second {
				t.Errorf("took %v: the session waited for itself until the deadline", time.Since(start))
			}
			failed := 0
			for _, err := range errs {
				if err != nil {
					failed++
					if !strings.Contains(err.Error(), "wait for itself") {
						t.Errorf("error = %v, want the report that the session waits for itself", err)
					}
				}
			}
			if cleanup && (failed != 1 || opened.Load() != 1) {
				t.Errorf("failed %d (want 1), opened %d (want 1): %v", failed, opened.Load(), errs)
			}
			if !cleanup && (failed != 0 || opened.Load() != 2) {
				t.Errorf("failed %d (want 0), opened %d (want 2): %v", failed, opened.Load(), errs)
			}
		})
	}
}

// A Solve that waits for a dependency that another Solve is running stops waiting when its
// own context is cancelled, and the one that runs it is not affected.
func TestExtSessionCancelWhileWaitingForARunningCell(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	a, opened := exDBApp(log, di.ScopeFunction, 0, true, func(context.Context) error {
		once.Do(func() { close(started) })
		<-release
		return nil
	})
	x := exDBInputs()
	var firstErr, waiterErr error
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		var wg sync.WaitGroup
		wg.Go(func() { _, _, firstErr = s.Solve(ctx, 0, nil) })
		<-started
		wctx, cancel := context.WithCancel(ctx)
		waiting := make(chan struct{})
		wg.Go(func() {
			close(waiting)
			_, _, waiterErr = s.Solve(wctx, 0, nil)
		})
		<-waiting
		time.Sleep(20 * time.Millisecond)
		cancel()
		time.Sleep(20 * time.Millisecond)
		close(release)
		wg.Wait()
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	within(t, "the request", func() { exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil) })
	if !errors.Is(waiterErr, context.Canceled) {
		t.Errorf("the waiting Solve = %v, want context.Canceled", waiterErr)
	}
	if firstErr != nil {
		t.Errorf("the Solve that ran the dependency failed: %v", firstErr)
	}
	if opened.Load() != 1 || log.all() != "open1,close1(<nil>),write" {
		t.Errorf("opened %d, log %s", opened.Load(), log.all())
	}
}

// A provider that fails is run once for the operation whoever asks: concurrent Solves of
// the key and later ones get its error (the cell remembers the failure).
func TestExtSessionConcurrentSolvesShareAFailure(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	boom := errors.New("boom")
	var calls atomic.Int32
	gate := make(chan struct{})
	a, _ := exDBApp(log, di.ScopeFunction, 0, true, func(context.Context) error {
		calls.Add(1)
		<-gate
		return boom
	})
	x := exDBInputs()
	const n = 6
	var errs [n + 1]error
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { _, _, errs[i] = s.Solve(ctx, 0, nil) })
		}
		time.Sleep(30 * time.Millisecond)
		close(gate)
		wg.Wait()
		_, _, errs[n] = s.Solve(ctx, 0, nil)
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	within(t, "the request", func() { exServe(t, &exWorld{app: a, log: log}, "GET", "/ext", nil) })
	for i, err := range errs {
		if !errors.Is(err, boom) {
			t.Errorf("Solve %d = %v, want boom", i, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("the provider ran %d times, want 1", calls.Load())
	}
}

// A dependency below which a parameter is invalid does not run, and every Solve that uses
// it reports the errors (the cell stays empty), however many ask at once.
func TestExtSessionConcurrentSolvesShareAValidationError(t *testing.T) {
	t.Parallel()
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	const n = 8
	var counts [n]int
	var solveErrs [n]error
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				var errs []schema.ErrorDetail
				_, errs, solveErrs[i] = s.Solve(ctx, 1, nil)
				counts[i] = len(errs)
			})
		}
		wg.Wait()
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	within(t, "the request", func() { exServe(t, w, "GET", "/ext", nil) }) // no X-User header
	for i := range n {
		if solveErrs[i] != nil || counts[i] != 1 {
			t.Errorf("Solve %d: %d errors, err %v: want one validation error each", i, counts[i], solveErrs[i])
		}
	}
	if w.users.Load() != 0 {
		t.Errorf("the user provider ran %d times below an invalid header", w.users.Load())
	}
}

// The errors of a session reach the client the same way on a GET, a POST and a WebSocket
// route: an HTTPException of a provider is its status, any other error is a 500, and the
// dependencies that ran before are cleaned up.
func TestExtSessionErrorsOnEveryRouteKind(t *testing.T) {
	t.Parallel()
	type teapotUser struct{}
	for _, failure := range []struct {
		name   string
		err    error
		status int
	}{
		{"HTTPException", exceptions.NewHTTPException(http.StatusTeapot, "short and stout"), http.StatusTeapot},
		{"plain error", errors.New("db is down"), http.StatusInternalServerError},
	} {
		t.Run(failure.name, func(t *testing.T) {
			t.Parallel()
			log := &exLog{}
			a, _ := exDBApp(log, di.ScopeFunction, 0, true, nil)
			core.Provide(a, func(context.Context, struct {
				DB *exDB `depends:""`
			}) (teapotUser, error) {
				return teapotUser{}, failure.err
			})
			type needsUser struct {
				U teapotUser `depends:""`
			}
			x := core.NewExtInputs(core.ExtSpec{RootArgs: true, Prepare: func() ([]core.ExtEntry, error) {
				return []core.ExtEntry{{Label: "user", In: reflect.TypeFor[needsUser]()}}, nil
			}})
			solve := func(ctx context.Context, conn core.HTTPConnection, own bool) error {
				s, err := core.NewExtSession(ctx, conn, x, own)
				if err != nil {
					return err
				}
				_, _, err = s.Solve(ctx, 0, nil)
				if ferr := s.Finish(err); err == nil {
					err = ferr
				}
				return err
			}
			core.Get(a, "/get", func(ctx context.Context, in exReqIn) (string, error) {
				return "ok", solve(ctx, in.Req, false)
			}, core.Name("get"), core.WithExtInputs(x))
			core.Post(a, "/post", func(ctx context.Context, in struct {
				Req  *core.Request
				Body struct {
					N int `json:"n"`
				} `body:""`
			}) (string, error) {
				return "ok", solve(ctx, in.Req, false)
			}, core.Name("post"), core.WithExtInputs(x))
			core.WebSocketRoute(a, "/ws", func(ctx context.Context, ws *core.WebSocket, _ struct{}) error {
				return solve(ctx, ws, true)
			}, core.Name("ws"), core.WithExtInputs(x))
			srv := httptest.NewServer(a)
			t.Cleanup(srv.Close)

			check := func(name string, resp *http.Response, err error) {
				t.Helper()
				if err != nil {
					t.Errorf("%s: %v", name, err)
					return
				}
				defer resp.Body.Close()
				if resp.StatusCode != failure.status {
					t.Errorf("%s: status %d, want %d", name, resp.StatusCode, failure.status)
				}
			}
			resp, err := srv.Client().Get(srv.URL + "/get")
			check("GET", resp, err)
			resp, err = srv.Client().Post(srv.URL+"/post", "application/json", strings.NewReader(`{"n":1}`))
			check("POST", resp, err)
			req, _ := http.NewRequest("GET", srv.URL+"/ws", nil)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			resp, err = srv.Client().Do(req)
			if err == nil && failure.status == http.StatusTeapot {
				// A WebSocket handshake is refused with 403 for an exception of the handler.
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusSwitchingProtocols {
					t.Errorf("WebSocket: the handshake was accepted")
				}
			} else {
				check("WebSocket", resp, err)
			}
			if err := a.WaitBackground(context.Background()); err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(log.all(), "close"); n != 3 || strings.Count(log.all(), "open") != 3 {
				t.Errorf("every route must clean up its database: %s", log.all())
			}
		})
	}
}

// The injected *Response and *BackgroundTasks of a session's input are nil, as ExtSession
// documents: the operation has neither a sub-response nor tasks of the route.
func TestExtSessionInjectsNoResponseOrBackgroundTasks(t *testing.T) {
	t.Parallel()
	a := core.New()
	type probe struct {
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}
	x := core.NewExtInputs(core.ExtSpec{RootArgs: true, Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "probe", In: reflect.TypeFor[probe]()}}, nil
	}})
	var got probe
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		v, _, err := s.Solve(ctx, 0, nil)
		if err != nil {
			return "", err
		}
		got = v.Interface().(probe)
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/ext", nil))
	if rec.Code != 200 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if got.Resp != nil || got.BG != nil {
		t.Errorf("Resp = %v, BG = %v, want both nil", got.Resp, got.BG)
	}
}

// End runs the request scoped cleanups on a goroutine that the App tracks: Shutdown waits
// for a cleanup that is still running and returns when it is done.
func TestExtSessionEndIsTrackedByShutdown(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	a := core.New()
	gate := make(chan struct{})
	core.ProvideWithCleanup(a, func(context.Context, struct{}) (*exDB, di.Cleanup, error) {
		return &exDB{1}, func(context.Context, error) error {
			<-gate
			log.add("closed")
			return nil
		}, nil
	}, di.ProvideScope(di.ScopeRequest))
	x := exDBInputs()
	core.Get(a, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, true)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		s.End(nil)
		return "ok", nil
	}, core.Name("ext"), core.WithExtInputs(x))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/ext", nil))
	if rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	err := a.Shutdown(short)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown with a cleanup still running = %v, want the deadline", err)
	}
	if log.all() != "" {
		t.Fatalf("the cleanup ran before its gate opened: %s", log.all())
	}
	close(gate)
	within(t, "Shutdown", func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown = %v", err)
		}
	})
	// D-108: the first Shutdown gave the stuck cleanup up, so the second one does not
	// wait for it. The cleanup still finishes on its own once the gate is open.
	deadline := time.Now().Add(5 * time.Second)
	for log.all() != "closed" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if log.all() != "closed" {
		t.Errorf("log = %s", log.all())
	}
}

// BenchmarkExtSession is one operation through the bridge: a session, two entries that
// share a database and a user (3 dependencies, one with a cleanup), and Finish. Compare
// with BenchmarkDI3Levels, the same dependencies solved by a route.
func BenchmarkExtSession(b *testing.B) {
	w := newExWorld(di.ScopeFunction)
	x := exInputs(true)
	core.Get(w.app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 0, nil); err != nil {
			return "", err
		}
		if _, _, err := s.Solve(ctx, 1, nil); err != nil {
			return "", err
		}
		return "ok", s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	if err := w.app.Build(); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/ext?n=1", nil)
	req.Header.Set("X-User", "ann")
	req.Header.Set("X-Tag", "t")
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		rec.Body.Reset()
		w.app.ServeHTTP(rec, req)
		if rec.Code != 200 {
			b.Fatal(rec.Code)
		}
	}
}

type (
	exParA struct{}
	exParB struct{}
)

// ExtEntry.Parallel resolves the independent dependencies of the entry concurrently, as the
// ParallelDependencies option does for a route; without it they run in order (P11-06).
func TestExtEntryParallel(t *testing.T) {
	t.Parallel()
	for _, parallel := range []bool{false, true} {
		t.Run(fmt.Sprint("parallel=", parallel), func(t *testing.T) {
			t.Parallel()
			var running, peak atomic.Int32
			work := func() {
				n := running.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(40 * time.Millisecond)
				running.Add(-1)
			}
			app := core.New()
			core.Provide(app, func(context.Context, struct{}) (exParA, error) { work(); return exParA{}, nil })
			core.Provide(app, func(context.Context, struct{}) (exParB, error) { work(); return exParB{}, nil })
			type in struct {
				A exParA `depends:""`
				B exParB `depends:""`
			}
			x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
				return []core.ExtEntry{{Label: "par", In: reflect.TypeFor[in](), Parallel: parallel}}, nil
			}})
			core.Get(app, "/p", func(ctx context.Context, r exReqIn) (string, error) {
				s, err := core.NewExtSession(ctx, r.Req, x, false)
				if err != nil {
					return "", err
				}
				_, errs, err := s.Solve(ctx, 0, nil)
				if err != nil || len(errs) != 0 {
					return "", fmt.Errorf("%v %v", errs, err)
				}
				return "ok", s.Finish(nil)
			}, core.Name("p"), core.WithExtInputs(x))
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest("GET", "/p", nil))
			if rec.Code != 200 {
				t.Fatalf("= %d %s", rec.Code, rec.Body)
			}
			want := int32(1)
			if parallel {
				want = 2
			}
			if peak.Load() != want {
				t.Errorf("peak = %d, want %d", peak.Load(), want)
			}
		})
	}
}
