package depgraph

import (
	"context"
	"sync"
)

// Semaphore bounds how many executions of a dependency are in flight (FastAPI: the
// anyio.Semaphore of Depends(max_concurrency=N), _DependencyConcurrency.get_semaphore).
// Acquire is context-aware and waiters are served in the order they arrived (the
// FIFO order of a channel's send queue), so a busy dependency does not starve a
// request that has been waiting. The zero value is not usable: use NewSemaphore.
type Semaphore struct {
	ch chan struct{}
}

// NewSemaphore returns a semaphore with n units; n must be at least 1.
func NewSemaphore(n int) *Semaphore {
	if n < 1 {
		panic("depgraph: NewSemaphore: n must be at least 1")
	}
	return &Semaphore{ch: make(chan struct{}, n)}
}

// Cap returns the number of units.
func (s *Semaphore) Cap() int { return cap(s.ch) }

// InUse returns the number of units held right now.
func (s *Semaphore) InUse() int { return len(s.ch) }

// TryAcquire takes a unit if one is free, without waiting.
func (s *Semaphore) TryAcquire() bool {
	select {
	case s.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

// Acquire takes a unit, waiting until one is free or ctx is done (then it returns
// the error of ctx and holds nothing).
func (s *Semaphore) Acquire(ctx context.Context) error {
	if s.TryAcquire() {
		return nil
	}
	select {
	case s.ch <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Release returns a unit. It panics when no unit is held: that is a double release.
func (s *Semaphore) Release() {
	select {
	case <-s.ch:
	default:
		panic("depgraph: Semaphore released more often than acquired")
	}
}

// LimitStore keeps the semaphores of an App for as long as it lives: one per declaration
// with a limit (a FieldKey for the `max_concurrency=N` tag, the token of a
// Dep[T](DepMaxConcurrency(n))) and one per provider with ProvideMaxConcurrency (the
// *Provider). A graph is compiled again whenever the overrides change; the semaphores
// must survive that, or a request that holds a unit would not be counted by the next
// graph. They belong to the App and not to the declaration: a router included in two
// Apps has a semaphore in each, so the Apps (the tests of an app factory) never wait for
// each other.
type LimitStore struct {
	m sync.Map // key -> *Semaphore
}

// For returns the semaphore of the declaration or provider k (a comparable value),
// creating it with n units the first time. n is the same on every call for a given k.
func (s *LimitStore) For(k any, n int) *Semaphore {
	if v, ok := s.m.Load(k); ok {
		return v.(*Semaphore)
	}
	v, _ := s.m.LoadOrStore(k, NewSemaphore(n))
	return v.(*Semaphore)
}
