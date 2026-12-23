package datastructures

import (
	"fmt"
	"maps"
	"sync"
	"testing"
)

func TestRequestStateBasics(t *testing.T) {
	t.Parallel()
	s := NewRequestState(State{"db": "pool", "n": 1})
	if v, ok := s.Get("db"); !ok || v != "pool" {
		t.Errorf("Get(db) = %v, %v", v, ok)
	}
	if v, ok := s.Get("nope"); ok || v != nil {
		t.Errorf("Get(nope) = %v, %v", v, ok)
	}
	s.Set("user", "ann")
	s.Set("n", 2)
	if got := s.Len(); got != 3 {
		t.Errorf("Len = %d", got)
	}
	s.Delete("db")
	s.Delete("absent") // not an error
	if _, ok := s.Get("db"); ok {
		t.Error("db is still there")
	}
	if got, want := s.Map(), (State{"user": "ann", "n": 2}); !maps.Equal(got, want) {
		t.Errorf("Map = %v, want %v", got, want)
	}
	// Map is a copy: changing it does not change the state.
	m := s.Map()
	m["x"] = 1
	if _, ok := s.Get("x"); ok {
		t.Error("Map returned the live map")
	}
}

func TestRequestStateStartsAsACopy(t *testing.T) {
	t.Parallel()
	init := State{"a": 1}
	s := NewRequestState(init)
	s.Set("b", 2)
	if _, ok := init["b"]; ok {
		t.Error("the initial State was written to")
	}
	init["a"] = 9
	if v, _ := s.Get("a"); v != 1 {
		t.Errorf("a = %v: the state shares the map", v)
	}
	nilInit := NewRequestState(nil)
	nilInit.Set("k", 1) // usable
}

func TestRequestStateRange(t *testing.T) {
	t.Parallel()
	s := NewRequestState(State{"a": 1, "b": 2, "c": 3})
	seen := State{}
	s.Range(func(k string, v any) bool {
		seen[k] = v
		// The lock is not held while f runs: it may use the state.
		s.Set("d", 4)
		return true
	})
	if !maps.Equal(seen, State{"a": 1, "b": 2, "c": 3}) {
		t.Errorf("seen = %v", seen)
	}
	n := 0
	s.Range(func(string, any) bool { n++; return false })
	if n != 1 {
		t.Errorf("Range did not stop: %d calls", n)
	}
	var nilState *RequestState
	nilState.Range(func(string, any) bool { t.Error("called on nil"); return true })
	if _, ok := nilState.Get("a"); ok || nilState.Len() != 0 || len(nilState.Map()) != 0 {
		t.Error("a nil *RequestState is not empty")
	}
}

func TestRequestStateAll(t *testing.T) {
	t.Parallel()
	s := NewRequestState(State{"a": 1, "b": 2})
	got := State{}
	for k, v := range s.All() {
		got[k] = v
	}
	if !maps.Equal(got, State{"a": 1, "b": 2}) {
		t.Errorf("All = %v", got)
	}
}

// Several goroutines write and read at once (the siblings of a parallel
// dependency run): no "concurrent map writes" fatal error, no data race.
func TestRequestStateConcurrent(t *testing.T) {
	t.Parallel()
	s := NewRequestState(State{"base": 0})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 200 {
				k := fmt.Sprintf("k%d", j%10)
				s.Set(k, i)
				_, _ = s.Get(k)
				s.Range(func(string, any) bool { return true })
				if j%7 == 0 {
					s.Delete(k)
				}
				_ = s.Map()
			}
		})
	}
	wg.Wait()
	if v, _ := s.Get("base"); v != 0 {
		t.Errorf("base = %v", v)
	}
}

func TestRequestStateJSON(t *testing.T) {
	t.Parallel()
	s := NewRequestState(State{"b": 1, "a": "x"})
	b, err := s.MarshalJSON()
	if err != nil || string(b) != `{"a":"x","b":1}` {
		t.Errorf("MarshalJSON = %s, %v", b, err)
	}
}
