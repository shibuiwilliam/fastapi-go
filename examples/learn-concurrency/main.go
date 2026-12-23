// Command learn-concurrency is the example of the page "Concurrency and
// Goroutines" (docs/design/public-docs.md appendix A, row LN-02), the Go
// counterpart of FastAPI's "Concurrency and async / await". Go has no async/def
// distinction: the server runs every request in its own goroutine, so a handler
// is a plain function. The page shows the three things that remain to learn:
// the context.Context that carries cancellation, the work that runs after the
// response (BackgroundTasks), and the dependencies that resolve one after the
// other unless you opt in to doing them at the same time.
//
//	go run ./examples/learn-concurrency
package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start context

// sleep waits for d, or returns early when ctx is done. Pass the context to
// everything that waits (a database call, an HTTP request): when the client
// disconnects or the server shuts down, the context is cancelled and the work
// stops instead of running for nobody.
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

// Waited is the response of /slow.
type Waited struct {
	Milliseconds int `json:"waited_ms"`
}

// slow takes the request's context as its first argument, like every handler.
func slow(ctx context.Context, in struct {
	Milliseconds int `query:"ms" default:"10" ge:"0" le:"60000"`
}) (Waited, error) {
	if err := sleep(ctx, time.Duration(in.Milliseconds)*time.Millisecond); err != nil {
		return Waited{}, err
	}
	return Waited{Milliseconds: in.Milliseconds}, nil
}

//docs:end context

//docs:start background

// Order is the body of POST /orders.
type Order struct {
	Item string `json:"item"`
}

// Receipt is the response of POST /orders.
type Receipt struct {
	Status string `json:"status"`
}

// service holds the state that the handlers share. Handlers run at the same
// time, so the state has a lock.
type service struct {
	mu    sync.Mutex
	audit []string
}

func (s *service) record(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, line)
}

func (s *service) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.audit...)
}

// placeOrder answers at once and writes the audit line after the response has
// been sent. The tasks of a request run one after the other, in the order they
// were added, with a context that the end of the request does not cancel.
func (s *service) placeOrder(ctx context.Context, in struct {
	Order           Order `body:""`
	BackgroundTasks *fastapi.BackgroundTasks
}) (Receipt, error) {
	in.BackgroundTasks.AddTask(func(ctx context.Context) error {
		s.record("ordered " + in.Order.Item)
		return nil
	})
	return Receipt{Status: "accepted"}, nil
}

//docs:end background

//docs:start parallel

// ioDelay stands for the time that a call to a database or another service takes.
const ioDelay = 50 * time.Millisecond

// Profile and Quota are two dependencies. A dependency is identified by its type.
type Profile struct {
	Name string `json:"name"`
}

// Quota is the second dependency.
type Quota struct {
	Remaining int `json:"remaining"`
}

func loadProfile(ctx context.Context, _ struct{}) (Profile, error) {
	if err := sleep(ctx, ioDelay); err != nil {
		return Profile{}, err
	}
	return Profile{Name: "Ada"}, nil
}

func loadQuota(ctx context.Context, _ struct{}) (Quota, error) {
	if err := sleep(ctx, ioDelay); err != nil {
		return Quota{}, err
	}
	return Quota{Remaining: 42}, nil
}

// Dashboard is the response of /dashboard.
type Dashboard struct {
	Name      string `json:"name"`
	Remaining int    `json:"remaining"`
}

func dashboard(ctx context.Context, in struct {
	Profile Profile `depends:""`
	Quota   Quota   `depends:""`
}) (Dashboard, error) {
	return Dashboard{Name: in.Profile.Name, Remaining: in.Quota.Remaining}, nil
}

// registerDashboard registers the route. By default the two dependencies are
// resolved one after the other, as FastAPI does: the request takes 2 x ioDelay.
// Concurrent(true) lets the two run at the same time: it takes 1 x ioDelay. It
// is an opt-in because the two functions then run in different goroutines, so
// they must not share state without a lock.
func registerDashboard(app *fastapi.App, parallel bool) {
	fastapi.Provide(app, loadProfile, fastapi.Concurrent(parallel))
	fastapi.Provide(app, loadQuota, fastapi.Concurrent(parallel))
	fastapi.Get(app, "/dashboard", dashboard)
}

//docs:end parallel

// newApp builds the application of the page. parallel selects whether the
// dashboard dependencies run at the same time.
func newApp(parallel bool) (*fastapi.App, *service) {
	app := fastapi.New()
	svc := &service{}
	fastapi.Get(app, "/slow", slow)
	fastapi.Post(app, "/orders", svc.placeOrder, fastapi.Name("place_order"))
	registerDashboard(app, parallel)
	return app, svc
}

func main() {
	app, _ := newApp(true)
	fmt.Println("serving; /dashboard resolves its dependencies at the same time")
	uvicorn.Main(app)
}
