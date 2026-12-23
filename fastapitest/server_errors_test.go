package fastapitest_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func panicking(v any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(v) })
}

// appThatPanics is a fastapi.App whose route panics; the app's server-error
// layer answers 500 and reports the error.
func appThatPanics(v any) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/boom", func(ctx context.Context, _ struct{}) (any, error) { panic(v) }, fastapi.Name("boom"))
	fastapi.Get(app, "/err", func(ctx context.Context, _ struct{}) (any, error) { return nil, errors.New("handler failed") }, fastapi.Name("err"))
	fastapi.Get(app, "/ok", func(ctx context.Context, _ struct{}) (any, error) { return "fine", nil }, fastapi.Name("ok"))
	return app
}

func TestRaiseServerExceptionsByDefault(t *testing.T) {
	t.Parallel()
	t.Run("panic in a fastapi app", func(t *testing.T) {
		t.Parallel()
		mustFail(t, "kaboom", func(ft *fakeTB) { fastapitest.New(ft, appThatPanics("kaboom")).Get("/boom") })
	})
	t.Run("error that no handler handles", func(t *testing.T) {
		t.Parallel()
		mustFail(t, "handler failed", func(ft *fakeTB) { fastapitest.New(ft, appThatPanics("x")).Get("/err") })
	})
	t.Run("panic in a plain http.Handler", func(t *testing.T) {
		t.Parallel()
		mustFail(t, "plain boom", func(ft *fakeTB) { fastapitest.New(ft, panicking("plain boom")).Get("/") })
	})
	t.Run("the failure shows the stack of the panic", func(t *testing.T) {
		t.Parallel()
		ft := expect(t, func(ft *fakeTB) { fastapitest.New(ft, panicking("trace me")).Get("/") })
		if !strings.Contains(ft.messages(), "server_errors_test.go") {
			t.Fatalf("message lacks the stack: %s", ft.messages())
		}
	})
	t.Run("a healthy route does not fail", func(t *testing.T) {
		t.Parallel()
		fastapitest.New(t, appThatPanics("x")).Get("/ok").AssertStatus(200)
	})
}

func TestRaiseServerExceptionsFalse(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, appThatPanics("kaboom"), fastapitest.RaiseServerExceptions(false))
	r := c.Get("/boom").AssertStatus(500)
	if r.Text() != "Internal Server Error" {
		t.Errorf("body = %q", r.Text())
	}
	if len(r.ServerErrors) != 1 || !strings.Contains(r.ServerErrors[0].Error(), "kaboom") {
		t.Errorf("ServerErrors = %v", r.ServerErrors)
	}
	r = c.Get("/err").AssertStatus(500)
	if len(r.ServerErrors) != 1 || !strings.Contains(r.ServerErrors[0].Error(), "handler failed") {
		t.Errorf("ServerErrors = %v", r.ServerErrors)
	}
	if r := c.Get("/ok").AssertStatus(200); len(r.ServerErrors) != 0 {
		t.Errorf("ServerErrors = %v", r.ServerErrors)
	}
	// A plain handler that panics is answered with 500 as well.
	c = fastapitest.New(t, panicking(errors.New("plain")), fastapitest.RaiseServerExceptions(false))
	r = c.Get("/").AssertStatus(500)
	if len(r.ServerErrors) != 1 || !strings.Contains(r.ServerErrors[0].Error(), "plain") {
		t.Errorf("ServerErrors = %v", r.ServerErrors)
	}
}

func TestPanicWithAnErrorKeepsTheCause(t *testing.T) {
	t.Parallel()
	cause := errors.New("the cause")
	c := fastapitest.New(t, panicking(cause), fastapitest.RaiseServerExceptions(false))
	r := c.Get("/")
	if len(r.ServerErrors) != 1 || !errors.Is(r.ServerErrors[0], cause) {
		t.Fatalf("ServerErrors = %v, want an error wrapping the panic value", r.ServerErrors)
	}
}

// test_streaming_response_late_server_exception: the error comes after the
// response has been sent.
func TestLateServerException(t *testing.T) {
	t.Parallel()
	late := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("body"))
		panic("late failure")
	})
	mustFail(t, "late failure", func(ft *fakeTB) { fastapitest.New(ft, late).Get("/") })
	c := fastapitest.New(t, late, fastapitest.RaiseServerExceptions(false))
	r := c.Get("/")
	if r.StatusCode != 200 || r.Text() != "body" || len(r.ServerErrors) != 1 {
		t.Fatalf("= %d %q %v", r.StatusCode, r.Text(), r.ServerErrors)
	}
}

func TestAbortHandlerIsNotAServerException(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		panic(http.ErrAbortHandler)
	})
	r := fastapitest.New(t, h).Get("/")
	if r.Text() != "partial" || !r.Truncated || len(r.ServerErrors) != 0 {
		t.Fatalf("= %q truncated=%v errors=%v", r.Text(), r.Truncated, r.ServerErrors)
	}
	// Before the header nothing was sent; net/http would close the connection.
	// The test client answers 500 and does not call it a server exception.
	h2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) })
	r = fastapitest.New(t, h2).Get("/")
	if r.StatusCode != 500 || len(r.ServerErrors) != 0 {
		t.Fatalf("= %d %v", r.StatusCode, r.ServerErrors)
	}
}

func TestNoResponseIsAnEmpty200(t *testing.T) {
	t.Parallel()
	// net/http answers 200 with an empty body when the handler writes nothing.
	r := fastapitest.New(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).Get("/")
	if r.StatusCode != 200 || len(r.Body) != 0 {
		t.Fatalf("= %d %q", r.StatusCode, r.Body)
	}
}

// Build errors of the app fail the test in New.
func TestBuildErrorFailsNew(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	app.AddMiddleware(func(next http.Handler) http.Handler { return nil })
	mustFail(t, "middleware", func(ft *fakeTB) { fastapitest.New(ft, app) })
}

func newBackgroundApp(task func(ctx context.Context) error) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/bg", func(ctx context.Context, in struct{ BG *fastapi.BackgroundTasks }) (any, error) {
		in.BG.AddTask(task)
		return map[string]string{"message": "scheduled"}, nil
	}, fastapi.Name("bg"))
	return app
}

// The client call returns only after the background tasks have run (Starlette's
// TestClient waits for the application task, test_closing_completed_response_waits_for_background_task).
func TestWaitsForBackgroundTasks(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	ran := false
	app := newBackgroundApp(func(ctx context.Context) error {
		time.Sleep(50 * time.Millisecond)
		ran = true
		close(done)
		return nil
	})
	c := fastapitest.New(t, app)
	c.Get("/bg").AssertStatus(200).AssertJSON(`{"message":"scheduled"}`)
	if !ran { // plain read: the wait gives the happens-before edge
		t.Fatal("the client returned before the background task finished")
	}
	<-done
}

func TestBackgroundFailureRaises(t *testing.T) {
	t.Parallel()
	failing := func(ctx context.Context) error { return errors.New("background failure") }
	mustFail(t, "background failure", func(ft *fakeTB) { fastapitest.New(ft, newBackgroundApp(failing)).Get("/bg") })
	c := fastapitest.New(t, newBackgroundApp(failing), fastapitest.RaiseServerExceptions(false))
	r := c.Get("/bg").AssertStatus(200)
	if len(r.ServerErrors) != 1 || !strings.Contains(r.ServerErrors[0].Error(), "background failure") {
		t.Fatalf("ServerErrors = %v", r.ServerErrors)
	}
}

func TestBackgroundPanicRaises(t *testing.T) {
	t.Parallel()
	mustFail(t, "bg panic", func(ft *fakeTB) {
		fastapitest.New(ft, newBackgroundApp(func(ctx context.Context) error { panic("bg panic") })).Get("/bg")
	})
}
