package fastapi

import (
	"reflect"
	"sync"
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
}

func (s *overrideStore) set(t reflect.Type, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[reflect.Type]any{}
	}
	s.m[t] = v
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
}

func (s *overrideStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.m)
}

func (s *overrideStore) len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.m)
}
