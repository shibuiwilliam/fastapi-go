package core

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// *App is a uvicorn.Lifespan: uvicorn.Server runs Startup before it accepts a
// connection and Shutdown after the requests in flight are done, and a failing
// startup is exit code 3.

var _ uvicorn.Lifespan = (*App)(nil)

func TestUvicornRunsTheLifespan(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	app := New(Lifespan(func(ctx context.Context, a *App) (datastructures.State, ShutdownFunc, error) {
		rec.add("startup")
		return datastructures.State{"k": "v"}, func(context.Context) error { rec.add("shutdown"); return nil }, nil
	}))
	app.IncludeRouter(NewRouter(Lifespan(chainLS(rec, "router", nil))))
	app.AddRoute("/s", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add("request")
		_, _ = io.WriteString(w, NewRequest(r).State()["k"].(string))
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- uvicorn.NewServer(app, uvicorn.Config{Listener: ln, LogWriter: io.Discard}).Serve(ctx)
	}()
	var body string
	for range 100 {
		resp, err := http.Get("http://" + ln.Addr().String() + "/s")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			body = string(b)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve() = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop")
	}
	if body != "v" {
		t.Fatalf("body = %q: the request did not see the lifespan state", body)
	}
	if got := rec.got(); got != "startup,router+,request,router-,shutdown" {
		t.Fatalf("events = %s", got)
	}
}

func TestUvicornStartupFailureIsExitCode3(t *testing.T) {
	t.Parallel()
	boom := errors.New("cannot connect")
	rec := &chainRec{}
	app := New(Lifespan(chainLS(rec, "app", nil)))
	app.IncludeRouter(NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, nil, boom
	})))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	err = uvicorn.NewServer(app, uvicorn.Config{Listener: ln, LogWriter: io.Discard}).Serve(context.Background())
	var ee *uvicorn.ExitError
	if !errors.As(err, &ee) || ee.Code != 3 || !errors.Is(err, boom) {
		t.Fatalf("Serve() = %v, want an ExitError with code 3 wrapping the startup error", err)
	}
	if got := rec.got(); got != "app+,app-" {
		t.Fatalf("events = %s: the lifespans that started must be shut down", got)
	}
}

func TestUvicornLifespanOffSkipsTheLifespan(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	app := New(Lifespan(chainLS(rec, "app", nil)))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- uvicorn.NewServer(app, uvicorn.Config{Listener: ln, LogWriter: io.Discard, Lifespan: "off"}).Serve(ctx)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := rec.got(); got != "" {
		t.Fatalf("events = %s: Lifespan \"off\" must not run it", got)
	}
}
