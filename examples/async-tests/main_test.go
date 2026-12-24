package main

//docs:start imports
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// There is no async test in Go: the handler is a plain function, and the client
// waits for it. The test below is the port of test_root of the Python page, with the
// async, the await and the AsyncClient removed.
//
//docs:start plain
func TestIncrement(t *testing.T) {
	t.Parallel()
	app, _ := newApp()
	c := fastapitest.New(t, app)

	c.Post("/counters/visits/increment").AssertStatus(http.StatusOK).
		AssertJSON(`{"name":"visits","value":1}`)
	c.Post("/counters/visits/increment").
		AssertJSON(`{"name":"visits","value":2}`)
	c.Get("/counters/missing").AssertStatus(http.StatusNotFound).
		AssertJSON(`{"detail":"Counter not found"}`)
}

//docs:end plain

// Many requests at the same time against one app: the mutex of the store keeps the
// count exact, and -race fails the test if it did not.
//
//docs:start parallel
func TestConcurrentIncrements(t *testing.T) {
	t.Parallel()
	app, _ := newApp()
	c := fastapitest.New(t, app) // a client is safe for concurrent use

	const workers, perWorker = 8, 25
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range perWorker {
				// A fastapitest call fails the test with t.Fatalf, which only the
				// goroutine of the test may call, so these goroutines use the
				// net/http client of the test client and report with t.Error.
				resp, err := c.HTTPClient().Post("http://testserver/counters/visits/increment", "", nil)
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
			}
		})
	}
	wg.Wait()

	var got Counter
	c.Get("/counters/visits").AssertStatus(http.StatusOK).JSON(&got)
	if got.Value != workers*perWorker {
		t.Fatalf("value = %d, want %d", got.Value, workers*perWorker)
	}
}

//docs:end parallel

// Each test makes its own app, so these table cases may all run at the same time.
// A client that is made in the parent test is used in the subtests with WithT, so
// that a failure is reported to the subtest that owns it.
//
//docs:start with-t
func TestSubtestsShareAClient(t *testing.T) {
	t.Parallel()
	app, _ := newApp()
	c := fastapitest.New(t, app)

	for _, name := range []string{"a", "b", "c"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := c.WithT(t) // a failure now fails this subtest only
			for want := 1; want <= 3; want++ {
				c.Post("/counters/" + name + "/increment").AssertStatus(http.StatusOK).
					AssertJSON(fmt.Sprintf(`{"name":%q,"value":%d}`, name, want))
			}
		})
	}
}

//docs:end with-t

// The stream is read as it arrives. Closing the response before the end cancels the
// request, and the handler returns: the test waits for that on a channel, with no
// sleep.
//
//docs:start stream
func TestStreamStopsWhenTheClientCloses(t *testing.T) {
	t.Parallel()
	app, svc := newApp()
	c := fastapitest.New(t, app)

	stream := c.Stream(http.MethodGet, "/ticks")
	n := 0
	for line := range stream.Lines() {
		if want := fmt.Sprintf("tick %d", n); line != want {
			t.Fatalf("line %d = %q, want %q", n, line, want)
		}
		if n++; n == 3 {
			break
		}
	}
	stream.Close()

	select {
	case <-svc.streamStopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream handler did not stop after the client closed")
	}
}

//docs:end stream

// A route that waits is tested with a fake clock: inside the bubble the ten seconds
// of slowDelay pass at once, and the test does not depend on the speed of the
// machine. The app is built before the bubble, and the request is served with
// httptest, because a network does not count as a blocked goroutine.
//
//docs:start synctest
func TestSlowRouteWithAFakeClock(t *testing.T) {
	app, _ := newApp()
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/slow", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if got := time.Since(start); got != slowDelay {
			t.Fatalf("took %v, want %v", got, slowDelay)
		}
	})
}

//docs:end synctest

// startServer runs the app on a real server, on a port that the system chooses, and
// returns its base URL. The server stops when the test ends.
//
//docs:start real-server
func startServer(t *testing.T) (baseURL string, svc *service) {
	t.Helper()
	app, svc := newApp()
	s := uvicorn.NewServer(app, uvicorn.Config{
		Port:          0,
		EphemeralPort: true,
		NoAccessLog:   true,
		LogWriter:     discard{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	// Always give the goroutine an end: cancel the context, and wait for Serve.
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})

	if err := s.WaitStarted(ctx); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String(), svc
}

func TestRealServer(t *testing.T) {
	t.Parallel()
	baseURL, _ := startServer(t)

	resp, err := http.Post(baseURL+"/counters/visits/increment", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Server"); got != "fastapi-go" {
		t.Errorf("Server header = %q, want the one that the real server adds", got)
	}
	var got Counter
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got != (Counter{Name: "visits", Value: 1}) {
		t.Fatalf("body = %+v", got)
	}
}

//docs:end real-server

// Cancelling the context stops the server, and Serve returns nil: the graceful
// shutdown. After it, nothing listens on the address.
//
//docs:start shutdown
func TestRealServerStopsWhenTheContextIsCancelled(t *testing.T) {
	t.Parallel()
	app, _ := newApp()
	s := uvicorn.NewServer(app, uvicorn.Config{Port: 0, EphemeralPort: true, NoAccessLog: true, LogWriter: discard{}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	if err := s.WaitStarted(ctx); err != nil {
		t.Fatal(err)
	}
	addr := s.Addr().String()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve = %v, want nil after a graceful shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after the context was cancelled")
	}
	if resp, err := http.Get("http://" + addr + "/counters/visits"); err == nil {
		resp.Body.Close()
		t.Fatal("the server still answers after it stopped")
	}
}

//docs:end shutdown

// discard drops the log of the server, so that a passing test prints nothing.
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
