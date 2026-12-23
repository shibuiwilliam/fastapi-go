package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// build builds the app before a synctest bubble starts, so that nothing the
// framework starts at Build time is part of the bubble.
func build(t *testing.T, parallel bool) (http.Handler, *service) {
	t.Helper()
	app, svc := newApp(parallel)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	return app, svc
}

// get serves one request in the current goroutine and returns the recorder.
func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// Without Concurrent the two dependencies run one after the other: 2 x ioDelay.
// synctest gives the test a fake clock, so the time is exact and the test is fast.
func TestDashboardDependenciesRunOneAfterTheOtherByDefault(t *testing.T) {
	h, _ := build(t, false)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		rec := get(h, "/dashboard")
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"name":"Ada","remaining":42}` {
			t.Fatalf("= %d %s", rec.Code, rec.Body)
		}
		if got := time.Since(start); got != 2*ioDelay {
			t.Errorf("took %v, want %v", got, 2*ioDelay)
		}
	})
}

// With Concurrent(true) they run at the same time: 1 x ioDelay.
func TestDashboardDependenciesCanRunAtTheSameTime(t *testing.T) {
	h, _ := build(t, true)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		rec := get(h, "/dashboard")
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"name":"Ada","remaining":42}` {
			t.Fatalf("= %d %s", rec.Code, rec.Body)
		}
		if got := time.Since(start); got != ioDelay {
			t.Errorf("took %v, want %v", got, ioDelay)
		}
	})
}

// sleep stops when the context is done: no work for a client that has gone.
func TestSleepStopsWhenTheContextIsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(10*time.Millisecond, cancel)
		start := time.Now()
		err := sleep(ctx, time.Hour)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if got := time.Since(start); got != 10*time.Millisecond {
			t.Errorf("returned after %v, want 10ms", got)
		}
		if err := sleep(context.Background(), time.Second); err != nil {
			t.Errorf("uncancelled sleep: %v", err)
		}
	})
}

// The handler passes the request's context on: a request whose context is
// cancelled does not wait for the full time.
func TestSlowHandlerStopsWithTheRequest(t *testing.T) {
	h, _ := build(t, false)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(20*time.Millisecond, cancel)
		req := httptest.NewRequest(http.MethodGet, "/slow?ms=60000", nil).WithContext(ctx)
		start := time.Now()
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got := time.Since(start); got != 20*time.Millisecond {
			t.Errorf("the handler ran for %v, want it to stop at 20ms", got)
		}
	})
}

func TestSlow(t *testing.T) {
	t.Parallel()
	app, _ := newApp(false)
	c := fastapitest.New(t, app)
	c.Get("/slow?ms=1").AssertStatus(200).AssertJSON(`{"waited_ms": 1}`)
	c.Get("/slow?ms=-1").AssertStatus(422)
	c.Get("/slow?ms=60001").AssertStatus(422)
}

// The task runs after the response, and the test client waits for it as
// Starlette's does.
func TestOrderIsRecordedAfterTheResponse(t *testing.T) {
	t.Parallel()
	app, svc := newApp(false)
	c := fastapitest.New(t, app)
	c.Post("/orders", fastapitest.JSON(map[string]any{"item": "keyboard"})).AssertStatus(200).AssertJSON(`{"status": "accepted"}`)
	c.Post("/orders", fastapitest.JSON(map[string]any{"item": "mouse"})).AssertStatus(200)
	if got, want := svc.lines(), []string{"ordered keyboard", "ordered mouse"}; !reflect.DeepEqual(got, want) {
		t.Errorf("audit = %v, want %v", got, want)
	}
	c.Post("/orders", fastapitest.JSON(map[string]any{"nope": 1})).AssertStatus(422)
	if n := len(svc.lines()); n != 2 {
		t.Errorf("a rejected order must not be recorded, audit has %d lines", n)
	}
}
