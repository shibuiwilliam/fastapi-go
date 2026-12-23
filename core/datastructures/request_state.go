package datastructures

import (
	"encoding/json"
	"iter"
	"sync"
)

// RequestState is the state of one request or WebSocket connection (Starlette:
// request.state), safe for concurrent use. It starts as a shallow copy of the
// lifespan [State], and what a request sets in it is seen by everything that
// handles the request.
//
// Starlette's request.state is a plain attribute bag; here a mutex guards it,
// because the providers that FastAPI Go may run in parallel (ParallelDependencies)
// write to it from several goroutines, and a Go map written by two goroutines is
// a fatal error that nothing can recover. Python's `request.state.user = u` is
// state.Set("user", u), and `request.state.user` is state.Get("user").
//
// The values themselves are not synchronised: a value that two goroutines
// mutate needs its own guard. The zero value and a nil *RequestState are empty
// and usable for reading; use [NewRequestState] to write.
type RequestState struct {
	mu sync.RWMutex
	m  State
}

// NewRequestState returns a state holding a shallow copy of initial (nil is
// empty).
func NewRequestState(initial State) *RequestState {
	return &RequestState{m: initial.Clone()}
}

// Get returns the value stored under key (Starlette: request.state.key).
func (s *RequestState) Get(key string) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	v, ok := s.m[key]
	s.mu.RUnlock()
	return v, ok
}

// Set stores v under key (Starlette: request.state.key = v).
func (s *RequestState) Set(key string, v any) {
	s.mu.Lock()
	if s.m == nil {
		s.m = State{}
	}
	s.m[key] = v
	s.mu.Unlock()
}

// Delete removes key (Starlette: del request.state.key). A missing key is not
// an error.
func (s *RequestState) Delete(key string) {
	s.mu.Lock()
	delete(s.m, key)
	s.mu.Unlock()
}

// Len returns the number of values.
func (s *RequestState) Len() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.m)
}

// Map returns a shallow copy of the values, in a plain [State]. Changing the
// copy does not change s.
func (s *RequestState) Map() State {
	if s == nil {
		return State{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Clone()
}

// Range calls f for each value, in no particular order, until f returns false.
// It iterates over a snapshot taken first, so f may use s (Set, Delete) without
// deadlock, and what f changes is not seen by the iteration.
func (s *RequestState) Range(f func(key string, v any) bool) {
	for k, v := range s.Map() {
		if !f(k, v) {
			return
		}
	}
}

// All returns an iterator over a snapshot of the values (see [RequestState.Range]).
func (s *RequestState) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) { s.Range(yield) }
}

// MarshalJSON writes the values as a JSON object with sorted keys, so that a
// handler may return the state as it is.
func (s *RequestState) MarshalJSON() ([]byte, error) { return json.Marshal(map[string]any(s.Map())) }
