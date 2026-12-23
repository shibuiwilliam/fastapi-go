package openapi

import (
	"fmt"
	"slices"
	"sync"
	"testing"
)

func keysOf[V any](m *Map[V]) []string { return slices.Collect(m.Keys()) }

func TestMapOrder(t *testing.T) {
	t.Parallel()
	m := NewMap[int](0)
	m.Set("b", 1).Set("a", 2).Set("c", 3)
	m.Set("a", 20) // replace keeps the position
	if got, want := keysOf(m), []string{"b", "a", "c"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	if v, ok := m.Get("a"); !ok || v != 20 {
		t.Errorf("Get(a) = %v, %v", v, ok)
	}
	if _, ok := m.Get("zz"); ok {
		t.Error("Get(zz) found a missing key")
	}
	if !m.Delete("b") || m.Delete("b") {
		t.Error("Delete must report presence once")
	}
	if got, want := keysOf(m), []string{"a", "c"}; !slices.Equal(got, want) {
		t.Errorf("after Delete keys = %v, want %v", got, want)
	}
	m.Set("0", 0)
	m.SortKeys()
	if got, want := keysOf(m), []string{"0", "a", "c"}; !slices.Equal(got, want) {
		t.Errorf("after SortKeys keys = %v, want %v", got, want)
	}
	if v, _ := m.Get("c"); v != 3 {
		t.Errorf("values must follow their keys when sorting, Get(c) = %d", v)
	}
}

func TestMapNil(t *testing.T) {
	t.Parallel()
	var m *Map[string]
	if m.Len() != 0 || m.Delete("a") {
		t.Error("nil map must be empty")
	}
	if _, ok := m.Get("a"); ok {
		t.Error("nil map Get found a key")
	}
	for range m.All() {
		t.Error("nil map iterated")
	}
	m.SortKeys() // must not panic
}

// The index kicks in above 8 members; lookups, replacement, deletion and
// sorting must behave the same on both sides of the threshold.
func TestMapLarge(t *testing.T) {
	t.Parallel()
	m := NewMap[int](0)
	const n = 40
	for i := range n {
		m.Set(fmt.Sprintf("k%02d", n-1-i), i)
	}
	for i := range n {
		if v, ok := m.Get(fmt.Sprintf("k%02d", n-1-i)); !ok || v != i {
			t.Fatalf("Get(k%02d) = %d, %v", n-1-i, v, ok)
		}
	}
	m.Set("k05", -1)
	if m.Len() != n {
		t.Fatalf("Len = %d, want %d", m.Len(), n)
	}
	m.Delete("k10")
	if _, ok := m.Get("k10"); ok || m.Len() != n-1 {
		t.Error("Delete did not remove k10")
	}
	if v, _ := m.Get("k05"); v != -1 {
		t.Errorf("Get(k05) = %d after replace", v)
	}
	m.SortKeys()
	ks := keysOf(m)
	if !slices.IsSorted(ks) {
		t.Errorf("keys not sorted: %v", ks)
	}
	if v, ok := m.Get("k39"); !ok || v != 0 {
		t.Errorf("Get(k39) = %d, %v after sort", v, ok)
	}
}

// A built Map may be read by many goroutines (App.Build output); run with -race.
func TestMapConcurrentRead(t *testing.T) {
	t.Parallel()
	m := NewMap[int](0)
	for i := range 30 {
		m.Set(fmt.Sprint(i), i)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 30 {
				if v, ok := m.Get(fmt.Sprint(i)); !ok || v != i {
					t.Errorf("Get(%d) = %d, %v", i, v, ok)
				}
			}
			for range m.All() {
			}
		})
	}
	wg.Wait()
}

func TestDocumentConcurrentMarshal(t *testing.T) {
	t.Parallel()
	doc := benchDocument()
	want, err := doc.AppendJSON(nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, err := doc.AppendJSON(nil)
			if err != nil || string(got) != string(want) {
				t.Errorf("concurrent marshal differs: %v", err)
			}
		})
	}
	wg.Wait()
}
