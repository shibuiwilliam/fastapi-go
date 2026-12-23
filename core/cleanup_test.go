package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The cleanup phase of the request pipeline (P3-04). What FastAPI does is pinned by the
// golden test (cleanup_golden_test.go); these tests are for what the golden cannot say:
// the Go-specific error forms (a panic, an error that is a value), what a cleanup
// receives, the contexts, the goroutines, the files of a form, concurrency.

type (
	cuDB  struct{ name string }
	cuTx  struct{ name string }
	cuOne struct{}
)

// cuApp is an app with one request-scoped dependency whose cleanup calls fn.
func cuApp(fn func(ctx context.Context, err error) error, opts ...di.ProvideOption) *App {
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{"db"}, fn, nil
	}, opts...)
	return a
}

type cuIn struct {
	DB *cuDB `depends:""`
}

func cuServe(a *App, c *collector, target string) *httptest.ResponseRecorder {
	return serveWithReporter(a, c, httptest.NewRequest("GET", target, nil))
}

func TestCleanupReceivesTheHandlerErrorItself(t *testing.T) {
	t.Parallel()
	boom := &clBoom{"boom"}
	var got error
	a := cuApp(func(_ context.Context, err error) error { got = err; return nil })
	Get(a, "/x", func(context.Context, cuIn) (any, error) { return nil, boom }, Name("x"))
	rec := cuServe(a, &collector{}, "/x")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	if got != error(boom) {
		t.Fatalf("the cleanup got %v (%T), want the handler's error itself", got, got)
	}
}

func TestCleanupGetsNilOnSuccess(t *testing.T) {
	t.Parallel()
	called, got := false, errors.New("unset")
	a := cuApp(func(_ context.Context, err error) error { called, got = true, err; return nil })
	Get(a, "/x", func(context.Context, cuIn) (any, error) { return "ok", nil }, Name("x"))
	if rec := cuServe(a, &collector{}, "/x"); rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !called || got != nil {
		t.Fatalf("called = %v, err = %v", called, got)
	}
}

// A panic of the handler reaches the cleanup as an error: the panic value itself when it
// is an error, else a PanicError. The panic goes on afterwards, unchanged, to the
// server-error layer.
func TestCleanupSeesAPanic(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		value any
		check func(t *testing.T, got error)
	}{
		{"error value", &clBoom{"boom"}, func(t *testing.T, got error) {
			var b *clBoom
			if !errors.As(got, &b) {
				t.Fatalf("got %v", got)
			}
		}},
		{"other value", "just a string", func(t *testing.T, got error) {
			var pe *srverr.PanicError
			if !errors.As(got, &pe) || pe.Value != "just a string" {
				t.Fatalf("got %v", got)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got error
			a := cuApp(func(_ context.Context, err error) error { got = err; return nil })
			Get(a, "/x", func(context.Context, cuIn) (any, error) { panic(tc.value) }, Name("x"))
			c := &collector{}
			rec := cuServe(a, c, "/x")
			if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
				t.Fatalf("= %d %q", rec.Code, rec.Body)
			}
			tc.check(t, got)
			if len(c.errs) != 1 {
				t.Fatalf("reported %v", c.errs)
			}
			var pe *srverr.PanicError
			if !errors.As(c.errs[0], &pe) || pe.Value != tc.value {
				t.Fatalf("the server-error layer got %v, want the original panic value", c.errs[0])
			}
		})
	}
}

// The error that a cleanup returns replaces the one that is raised: the exception handler
// looks for the handler of the new error only.
func TestCleanupErrorReplacesTheRaisedError(t *testing.T) {
	t.Parallel()
	a := cuApp(func(_ context.Context, err error) error {
		var he *exceptions.HTTPException
		if errors.As(err, &he) {
			return &clBoom{"replaced"}
		}
		return nil
	})
	Get(a, "/x", func(context.Context, cuIn) (any, error) {
		return nil, exceptions.NewHTTPException(http.StatusNotFound, "nope")
	}, Name("x"))
	c := &collector{}
	rec := cuServe(a, c, "/x")
	// A 404 would be the answer if the old error were still there to be handled.
	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500 (%s)", rec.Code, rec.Body)
	}
	if len(c.errs) != 1 {
		t.Fatalf("reported %v", c.errs)
	}
	var b *clBoom
	var he *exceptions.HTTPException
	if !errors.As(c.errs[0], &b) || errors.As(c.errs[0], &he) {
		t.Fatalf("reported %v: the new error replaces the old one", c.errs[0])
	}
	// The log must not lose what was being handled.
	if !strings.Contains(c.errs[0].Error(), "nope") {
		t.Fatalf("reported %q: the replaced error should be in the message", c.errs[0])
	}
}

// A cleanup that returns the error it was given, or nil, changes nothing: the answer is
// that of the original error.
func TestCleanupCannotSwallowTheError(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]func(context.Context, error) error{
		"nil":      func(context.Context, error) error { return nil },
		"same err": func(_ context.Context, err error) error { return err },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := cuApp(fn)
			Get(a, "/x", func(context.Context, cuIn) (any, error) {
				return nil, exceptions.NewHTTPException(http.StatusNotFound, "nope")
			}, Name("x"))
			rec := cuServe(a, &collector{}, "/x")
			if rec.Code != 404 || rec.Body.String() != `{"detail":"nope"}` {
				t.Fatalf("= %d %q", rec.Code, rec.Body)
			}
		})
	}
}

// After the response is sent a failing cleanup cannot change the answer. It is reported,
// and the connection is not aborted (the client has the whole response).
func TestRequestCleanupFailureAfterSendIsReported(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]func(context.Context, error) error{
		"error": func(context.Context, error) error { return &clBoom{"late"} },
		"panic": func(context.Context, error) error { panic("late panic") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := cuApp(fn)
			Get(a, "/x", func(context.Context, cuIn) (clOut, error) { return clOut{"ok": true}, nil }, Name("x"))
			c := &collector{}
			rec := cuServe(a, c, "/x") // would panic with ErrAbortHandler if it aborted
			if rec.Code != 200 || rec.Body.String() != `{"ok":true}` {
				t.Fatalf("= %d %q", rec.Code, rec.Body)
			}
			if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "late") {
				t.Fatalf("reported %v", c.errs)
			}
		})
	}
}

// A function-scoped cleanup runs before anything is written; one that fails is the
// answer.
func TestFunctionCleanupRunsBeforeTheResponseAndItsFailureIsTheAnswer(t *testing.T) {
	t.Parallel()
	var written atomic.Bool
	var sawWritten atomic.Bool
	a := cuApp(func(context.Context, error) error {
		sawWritten.Store(written.Load())
		return exceptions.NewHTTPException(http.StatusTeapot, "from the cleanup")
	})
	Get(a, "/x", func(context.Context, struct {
		DB *cuDB `depends:"scope=function"`
	}) (clOut, error) {
		return clOut{"ok": true}, nil
	}, Name("x"))
	rec := httptest.NewRecorder()
	a.ServeHTTP(&cuWatch{ResponseWriter: rec, on: func() { written.Store(true) }}, httptest.NewRequest("GET", "/x", nil))
	if sawWritten.Load() {
		t.Fatal("a function-scoped cleanup ran after the response was written")
	}
	if rec.Code != http.StatusTeapot || rec.Body.String() != `{"detail":"from the cleanup"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

// cuWatch calls on at the first write.
type cuWatch struct {
	http.ResponseWriter
	on   func()
	once sync.Once
}

func (w *cuWatch) WriteHeader(code int) { w.once.Do(w.on); w.ResponseWriter.WriteHeader(code) }
func (w *cuWatch) Write(p []byte) (int, error) {
	w.once.Do(w.on)
	return w.ResponseWriter.Write(p)
}
func (w *cuWatch) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Cleanups run with a context that outlives the request (the client is gone, the
// deadline passed) and keeps its values.
func TestCleanupContextIsNotCancelled(t *testing.T) {
	t.Parallel()
	type key struct{}
	for _, scope := range []string{"function", "request"} {
		t.Run(scope, func(t *testing.T) {
			t.Parallel()
			var cerr error
			var val any
			a := cuApp(func(ctx context.Context, _ error) error { cerr, val = ctx.Err(), ctx.Value(key{}); return nil })
			cancel := func() {}
			Get(a, "/x", func(context.Context, struct {
				DB *cuDB `depends:"scope=function"`
			}) (any, error) {
				cancel()
				return "ok", nil
			}, Name("fn"))
			Get(a, "/y", func(context.Context, cuIn) (any, error) {
				cancel()
				return "ok", nil
			}, Name("req"))
			ctx, cancelFn := context.WithCancel(context.WithValue(context.Background(), key{}, "v"))
			cancel = cancelFn
			target := "/y"
			if scope == "function" {
				target = "/x"
			}
			a.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", target, nil).WithContext(ctx))
			if cerr != nil || val != "v" {
				t.Fatalf("ctx.Err() = %v, value = %v", cerr, val)
			}
		})
	}
}

// The client goes away while a dependency runs (it reports ErrClientDisconnect): nothing is
// answered, and the dependencies that ran are cleaned up with that error.
func TestCleanupAfterClientDisconnect(t *testing.T) {
	t.Parallel()
	var got error
	called := false
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(_ context.Context, err error) error { called, got = true, err; return nil }, nil
	})
	Provide(a, func(context.Context, struct{}) (*cuTx, error) { return nil, responses.ErrClientDisconnect })
	Get(a, "/x", func(context.Context, struct {
		DB *cuDB `depends:""`
		Tx *cuTx `depends:""`
	}) (any, error) {
		return nil, nil
	}, Name("x"))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Fatalf("a disconnected client got %q %v", rec.Body, rec.Header())
	}
	if !called || !errors.Is(got, responses.ErrClientDisconnect) {
		t.Fatalf("called = %v, err = %v", called, got)
	}
}

// With background tasks the request-scoped cleanups run in the goroutine of the tasks,
// after the last one, and Shutdown (waitBackground) waits for them.
func TestRequestCleanupWaitsForBackgroundTasksAndIsTracked(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	release := make(chan struct{})
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(context.Context, error) error {
			<-release
			log.add("cleanup")
			return nil
		}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		DB *cuDB `depends:""`
		BG *responses.BackgroundTasks
	}) (any, error) {
		in.BG.AddTask(func(context.Context) error { log.add("task"); return nil })
		return "ok", nil
	}, Name("x"))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil)) // returns while the cleanup is blocked
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := a.waitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waitBackground = %v, want it to wait for the blocked cleanup", err)
	}
	close(release)
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log.all(), ","); got != "task,cleanup" {
		t.Fatalf("log = %s", got)
	}
}

// Without background tasks the request-scoped cleanups run before ServeHTTP returns, after
// the response was written and flushed: the client does not wait for them.
func TestRequestCleanupRunsAfterTheFlush(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	var flushed, bodyThere bool
	a := cuApp(func(context.Context, error) error {
		flushed, bodyThere = rec.Flushed, rec.Body.Len() > 0
		return nil
	})
	Get(a, "/x", func(context.Context, cuIn) (clOut, error) { return clOut{"ok": true}, nil }, Name("x"))
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if !flushed || !bodyThere {
		t.Fatalf("at the cleanup: flushed = %v, body written = %v", flushed, bodyThere)
	}
}

// OverrideWithCleanup, the struct dependency with a Cleanup method and a lifespan
// dependency (resolved per request until P3-05) are cleaned up too.
func TestOtherKindsOfCleanup(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(context.Context, error) error { log.add("original"); return nil }, nil
	})
	OverrideWithCleanup[*cuDB](a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(context.Context, error) error { log.add("override"); return nil }, nil
	})
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuTx, di.Cleanup, error) {
		return &cuTx{}, func(context.Context, error) error { log.add("lifespan"); return nil }, nil
	}, di.ProvideScope(di.ScopeLifespan))
	Get(a, "/x", func(context.Context, struct {
		DB   *cuDB  `depends:""`
		Tx   *cuTx  `depends:""`
		Hook cuHook `depends:""`
	}) (any, error) {
		return "ok", nil
	}, Name("x"))
	cuHookLog = log
	rec := cuServe(a, &collector{}, "/x")
	if rec.Code != 200 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	if got := strings.Join(log.all(), ","); got != "hook,lifespan,override" {
		t.Fatalf("log = %s", got)
	}
}

var cuHookLog *diLog

type cuHook struct{}

func (*cuHook) Cleanup(context.Context, error) error { cuHookLog.add("hook"); return nil }

// The cleanups of a shared provider run once per request however many requests run at the
// same time (-race).
func TestCleanupConcurrentRequests(t *testing.T) {
	t.Parallel()
	var started, cleaned atomic.Int64
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		started.Add(1)
		return &cuDB{}, func(context.Context, error) error { cleaned.Add(1); return nil }, nil
	})
	Get(a, "/x", func(context.Context, cuIn) (any, error) { return "ok", nil }, Name("x"))
	Get(a, "/fail", func(context.Context, cuIn) (any, error) { return nil, errors.New("fail") }, Name("fail"))
	Get(a, "/bg", func(_ context.Context, in struct {
		DB *cuDB `depends:""`
		BG *responses.BackgroundTasks
	}) (any, error) {
		in.BG.AddTask(func(context.Context) error { return nil })
		return "ok", nil
	}, Name("bg"))
	var wg sync.WaitGroup
	for i := range 90 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cuServe(a, &collector{}, []string{"/x", "/fail", "/bg"}[i%3])
		}()
	}
	wg.Wait()
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if started.Load() != 90 || cleaned.Load() != 90 {
		t.Fatalf("started %d, cleaned %d", started.Load(), cleaned.Load())
	}
}

// Nothing is left running when the requests are done.
func TestCleanupLeavesNoGoroutines(t *testing.T) {
	// Not parallel: it counts the goroutines of the process.
	a := cuApp(func(context.Context, error) error { return nil })
	Get(a, "/bg", func(_ context.Context, in struct {
		DB *cuDB `depends:""`
		BG *responses.BackgroundTasks
	}) (any, error) {
		in.BG.AddTask(func(context.Context) error { return nil })
		return "ok", nil
	}, Name("bg"))
	cuServe(a, &collector{}, "/bg") // builds the app
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	for range 50 {
		cuServe(a, &collector{}, "/bg")
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("goroutines: %d before, %d after", before, n)
	}
}

// The uploaded files are closed after the cleanups of the dependencies (a cleanup may
// still read them) and, on a failure, after the exception handler has answered.
func TestFormFilesCloseAfterCleanupsAndTheExceptionHandler(t *testing.T) {
	t.Parallel()
	type in struct {
		F  *upl  `file:"f"`
		DB *cuDB `depends:""`
		BG *responses.BackgroundTasks
	}
	for _, tc := range []struct {
		name string
		path string
	}{{"success", "/ok"}, {"error", "/err"}, {"panic", "/panic"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var f *upl
			var closedAtCleanup, closedAtHandler, handlerRan atomic.Bool
			closedAtCleanup.Store(true)
			closedAtHandler.Store(true)
			a := New()
			ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
				return &cuDB{}, func(context.Context, error) error { closedAtCleanup.Store(fpClosed(f)); return nil }, nil
			})
			handler := func(_ context.Context, i in) (any, error) {
				f = i.F
				switch tc.path {
				case "/err":
					return nil, &clBoom{"boom"}
				case "/panic":
					panic(&clBoom{"boom"})
				}
				return "ok", nil
			}
			Post(a, tc.path, handler, Name("h"))
			ExceptionHandler(a, func(_ context.Context, _ *Request, err *clBoom) (responses.Responder, error) {
				handlerRan.Store(true)
				closedAtHandler.Store(fpClosed(f))
				return responses.NewResponse(http.StatusTeapot, []byte("handled"), "text/plain"), nil
			})
			fgDoMultipart(a, tc.path, rfBody(rfFile("f", "a.bin", strings.Repeat("x", 2<<20), "")))
			if closedAtCleanup.Load() {
				t.Error("the file was closed before the cleanup of the dependency ran")
			}
			if tc.path != "/ok" && (!handlerRan.Load() || closedAtHandler.Load()) {
				t.Errorf("handler ran = %v, file closed when it ran = %v", handlerRan.Load(), closedAtHandler.Load())
			}
			if !fpClosed(f) {
				t.Error("the file is still open after the request")
			}
		})
	}
}

// A provider that fails, a validation error: the cleanups of what ran are run and the
// ones of what did not are not.
func TestCleanupOnlyForWhatRan(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(context.Context, error) error { log.add("db"); return nil }, nil
	})
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuTx, di.Cleanup, error) {
		return nil, func(context.Context, error) error { log.add("tx"); return nil }, errors.New("tx failed")
	})
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuOne, di.Cleanup, error) {
		return &cuOne{}, func(context.Context, error) error { log.add("one"); return nil }, nil
	})
	Get(a, "/x", func(context.Context, struct {
		DB  *cuDB  `depends:""`
		Tx  *cuTx  `depends:""`
		One *cuOne `depends:""`
	}) (any, error) {
		return "ok", nil
	}, Name("x"))
	rec := cuServe(a, &collector{}, "/x")
	if rec.Code != 500 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := strings.Join(log.all(), ","); got != "db" {
		t.Fatalf("cleaned up %q, want only the dependency that ran and succeeded", got)
	}
}

// Two cleanups of one request both replace the error: what is handled is the newest, the one
// of the cleanup that ran last (the outermost dependency), as in Python where each exit
// raises over the exception of the one inside it.
func TestCleanupTheNewestReplacementIsHandled(t *testing.T) {
	t.Parallel()
	type (
		outer struct{}
		inner struct{}
	)
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*outer, di.Cleanup, error) {
		return &outer{}, func(_ context.Context, err error) error {
			return exceptions.NewHTTPException(http.StatusTeapot, "outer")
		}, nil
	})
	ProvideWithCleanup(a, func(context.Context, struct{}) (*inner, di.Cleanup, error) {
		return &inner{}, func(_ context.Context, err error) error { return &clBoom{"inner"} }, nil
	})
	Get(a, "/x", func(context.Context, struct {
		O *outer `depends:""`
		I *inner `depends:""`
	}) (any, error) {
		return nil, exceptions.NewHTTPException(http.StatusNotFound, "handler")
	}, Name("x"))
	rec := cuServe(a, &collector{}, "/x")
	if rec.Code != http.StatusTeapot || rec.Body.String() != `{"detail":"outer"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}
