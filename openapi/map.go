package openapi

import (
	"iter"
	"slices"
	"sort"
)

// indexThreshold is the member count above which Map keeps a key index.
const indexThreshold = 8

// Map is an insertion-ordered string-keyed map, the equivalent of the Python
// dict that FastAPI uses for "paths", "properties", "responses" and every other
// map of an OpenAPI document. Setting an existing key replaces the value and
// keeps the position. A nil *Map is empty for reads; a nil *Map field of a
// model is absent from the JSON, while an empty non-nil Map is written as {}
// (Python keeps {} and drops only None).
//
// A Map encodes with [encoding/json] as an object in insertion order (a nil Map
// is {}); it has no UnmarshalJSON, decode a whole document with
// [Document.UnmarshalJSON] or [DocumentFromMap].
//
// Concurrency: the read methods never write, so a Map that is shared after it
// has been built may be read by many goroutines; mutation is not safe
// concurrently with anything.
type Map[V any] struct {
	keys  []string
	vals  []V
	index map[string]int // non-nil only while len(keys) > indexThreshold; written by mutators only
}

// NewMap returns an empty Map with room for n members.
func NewMap[V any](n int) *Map[V] {
	n = max(n, 0)
	return &Map[V]{keys: make([]string, 0, n), vals: make([]V, 0, n)}
}

// Len returns the number of members.
func (m *Map[V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

func (m *Map[V]) find(key string) int {
	if m.index != nil {
		if i, ok := m.index[key]; ok {
			return i
		}
		return -1
	}
	for i, k := range m.keys {
		if k == key {
			return i
		}
	}
	return -1
}

func (m *Map[V]) reindex() {
	if len(m.keys) <= indexThreshold {
		m.index = nil
		return
	}
	idx := make(map[string]int, len(m.keys))
	for i, k := range m.keys {
		idx[k] = i
	}
	m.index = idx
}

// Get returns the value stored under key.
func (m *Map[V]) Get(key string) (V, bool) {
	if m != nil {
		if i := m.find(key); i >= 0 {
			return m.vals[i], true
		}
	}
	var zero V
	return zero, false
}

// Set stores v under key and returns m. An existing key keeps its position.
// Like a write to a nil map, Set on a nil *Map panics; start from [NewMap].
func (m *Map[V]) Set(key string, v V) *Map[V] {
	if i := m.find(key); i >= 0 {
		m.vals[i] = v
		return m
	}
	m.keys = append(m.keys, key)
	m.vals = append(m.vals, v)
	switch {
	case m.index != nil:
		m.index[key] = len(m.keys) - 1
	case len(m.keys) > indexThreshold:
		m.reindex()
	}
	return m
}

// Delete removes key and reports whether it was present.
func (m *Map[V]) Delete(key string) bool {
	if m == nil {
		return false
	}
	i := m.find(key)
	if i < 0 {
		return false
	}
	m.keys = slices.Delete(m.keys, i, i+1)
	m.vals = slices.Delete(m.vals, i, i+1)
	m.reindex()
	return true
}

// All iterates over the members in order. Mutating m while iterating is not
// supported.
func (m *Map[V]) All() iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		if m == nil {
			return
		}
		for i, k := range m.keys {
			if !yield(k, m.vals[i]) {
				return
			}
		}
	}
}

// Keys iterates over the keys in order.
func (m *Map[V]) Keys() iter.Seq[string] {
	return func(yield func(string) bool) {
		if m == nil {
			return
		}
		for _, k := range m.keys {
			if !yield(k) {
				return
			}
		}
	}
}

// SortKeys reorders the members by key (byte-wise). FastAPI sorts
// components.schemas this way.
func (m *Map[V]) SortKeys() {
	if m == nil || len(m.keys) < 2 {
		return
	}
	sort.Sort(byKey[V]{m})
	m.reindex()
}

type byKey[V any] struct{ m *Map[V] }

func (b byKey[V]) Len() int           { return len(b.m.keys) }
func (b byKey[V]) Less(i, j int) bool { return b.m.keys[i] < b.m.keys[j] }
func (b byKey[V]) Swap(i, j int) {
	b.m.keys[i], b.m.keys[j] = b.m.keys[j], b.m.keys[i]
	b.m.vals[i], b.m.vals[j] = b.m.vals[j], b.m.vals[i]
}

// Ptr returns a pointer to v. It is a convenience for the optional (pointer)
// fields of the models, e.g. Required: openapi.Ptr(true).
func Ptr[T any](v T) *T { return &v }

// MarshalJSON implements [encoding/json.Marshaler]: the members as a JSON
// object in insertion order, with nulls dropped and values written the way the
// document writes them (Python float repr, models in FastAPI order). A nil Map
// is {}.
func (m *Map[V]) MarshalJSON() ([]byte, error) { return appendMap(nil, m, 0) }
