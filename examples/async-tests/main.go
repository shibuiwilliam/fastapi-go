// Command async-tests is the example of the page "Async Tests"
// (docs/en/advanced/async-tests.md; FastAPI's advanced/async-tests.md,
// docs_src/async_tests/app_a_py310). A Python test that awaits needs an event loop,
// an AsyncClient and an anyio marker. A Go test is a plain function, so this
// example shows what replaces them: tests that run at the same time (main_test.go),
// each with an app of its own, a client that is shared with WithT, and a test
// against a real uvicorn.Server on a port the system chooses.
//
// The app is small on purpose, and made to be called from many requests at once: a
// store of counters guarded by a mutex, a route that waits on its context, and a
// stream that stops when the client goes away.
//
//	go run ./examples/async-tests
package main

import (
	"context"
	"fmt"
	"iter"
	"sync"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start app

// Counter is the response of the counter routes.
type Counter struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

// service is the state of one app. It is owned by the app, not by the package, so
// that every test can make its own, and a mutex makes it safe to call from the
// goroutine that serves each request.
type service struct {
	mu       sync.Mutex
	counters map[string]int

	// streamStopped receives a value each time a stream handler returns, so that a
	// test can wait for it without sleeping.
	streamStopped chan struct{}
}

func (s *service) increment(ctx context.Context, in struct {
	Name string `path:"name"`
}) (Counter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counters[in.Name]++
	return Counter{Name: in.Name, Value: s.counters[in.Name]}, nil
}

func (s *service) read(ctx context.Context, in struct {
	Name string `path:"name"`
}) (Counter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.counters[in.Name]
	if !ok {
		return Counter{}, fastapi.NewHTTPException(404, "Counter not found")
	}
	return Counter{Name: in.Name, Value: value}, nil
}

// sleep waits for d, or returns early when ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// slowDelay is how long GET /slow waits, like a call to a slow database.
const slowDelay = 10 * time.Second

func (s *service) slow(ctx context.Context, _ struct{}) (Counter, error) {
	if err := sleep(ctx, slowDelay); err != nil {
		return Counter{}, err
	}
	return Counter{Name: "slow", Value: 1}, nil
}

// ticks streams "tick 0", "tick 1", ... one per line (each chunk ends with a line break), until the client closes the
// response. ctx is the context of the request: it is cancelled then, and the loop
// ends.
func (s *service) ticks(ctx context.Context, _ struct{}) (iter.Seq[string], error) {
	return func(yield func(string) bool) {
		defer func() { s.streamStopped <- struct{}{} }()
		for i := 0; ; i++ {
			if err := sleep(ctx, time.Millisecond); err != nil {
				return
			}
			if !yield(fmt.Sprintf("tick %d\n", i)) {
				return
			}
		}
	}, nil
}

// newApp makes an app with a state of its own. Every test calls it, so no test
// shares data with another.
func newApp() (*fastapi.App, *service) {
	s := &service{counters: map[string]int{}, streamStopped: make(chan struct{}, 16)}
	app := fastapi.New()
	fastapi.Post(app, "/counters/{name}/increment", s.increment, fastapi.Name("increment"))
	fastapi.Get(app, "/counters/{name}", s.read, fastapi.Name("read_counter"))
	fastapi.Get(app, "/slow", s.slow, fastapi.Name("slow"))
	fastapi.Get(app, "/ticks", s.ticks, fastapi.Name("ticks"),
		fastapi.ResponseClass[fastapi.StreamingResponse]())
	return app, s
}

//docs:end app

func main() {
	app, _ := newApp()
	uvicorn.Main(app)
}
