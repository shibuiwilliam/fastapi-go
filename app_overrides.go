package fastapi

import (
	"reflect"
	"sync"
	"sync/atomic"
)

// overrideStore holds the dependency overrides of an App (FastAPI:
// app.dependency_overrides). The key is the dependency type T of
// Override[T]; the value is whatever the DI layer registers (a compiled
// provider). Overrides are meant to be set up before a test runs, but the store
// is safe for concurrent use because tests may change them while requests are
// served.
type overrideStore struct {
	mu sync.RWMutex
	m  map[reflect.Type]any
	// gen counts the changes. The request path caches what it derives from the
	// overrides (the plan of a route) per generation, so a change made after
	// Build takes effect for the next request without invalidating the build.
	// It is used by the solver (P3-03), which must read generation() before it
	// reads the overrides with get(): a change in between then leaves the cache
	// entry stamped with an older generation, so it is rebuilt, never trusted.
	gen atomic.Uint64
}

// generation returns the number of changes made so far.
func (s *overrideStore) generation() uint64 { return s.gen.Load() }

func (s *overrideStore) set(t reflect.Type, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[reflect.Type]any{}
	}
	s.m[t] = v
	s.gen.Add(1)
}

func (s *overrideStore) get(t reflect.Type) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.m[t]
	return v, ok
}

func (s *overrideStore) delete(t reflect.Type) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, t)
	s.gen.Add(1)
}

func (s *overrideStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.m)
	s.gen.Add(1)
}

func (s *overrideStore) len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.m)
}
