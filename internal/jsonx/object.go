package jsonx

import (
	"errors"
	"iter"
	"slices"
	"sort"
)

// indexThreshold is the member count above which Object builds a key index.
const indexThreshold = 8

// Member is one key/value pair of an [Object].
type Member struct {
	Key   string
	Value any
}

// Object is a JSON object that keeps insertion order, the equivalent of a
// Python dict. OpenAPI documents need it because their key order is part of
// the observable output (FastAPI emits "openapi, info, ..., paths, ..." in
// that order). Setting an existing key replaces the value and keeps the
// original position, exactly like a dict.
//
// Values may be nil, bool, string, any integer or float type, *big.Int,
// json.Number, json.RawMessage, *Object, []any, map[string]any (keys sorted)
// or anything encoding/json can encode. A float64 value is written in Python's
// repr form ("1.0", see [AppendPyFloat]), so Go's float64(1) becomes 1.0.
//
// The zero Object is empty and ready to use. A nil *Object behaves as an empty
// object for reads and encodes as null.
//
// Concurrency: the read methods (Get, Len, All, Keys, AppendJSON, MarshalJSON)
// never write to the object, so an Object that is shared after it has been
// built (for example the OpenAPI document after App.Build) may be read by any
// number of goroutines at once, as long as nobody mutates it (Set, Delete,
// SortKeys, UnmarshalJSON). Mutation is not safe concurrently with anything.
type Object struct {
	keys  []string
	vals  []any
	index map[string]int // non-nil only while len(keys) > indexThreshold; written by mutators only
}

// NewObject returns an object holding members in the given order. A repeated
// key keeps its first position and the last value.
func NewObject(members ...Member) *Object {
	o := &Object{keys: make([]string, 0, len(members)), vals: make([]any, 0, len(members))}
	for _, m := range members {
		o.Set(m.Key, m.Value)
	}
	return o
}

// Len returns the number of members.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// find looks key up without writing to o, so concurrent readers are safe.
// The index exists exactly when the object has more than indexThreshold
// members; it is built and kept current by the mutating methods only.
func (o *Object) find(key string) int {
	if o.index != nil {
		if i, ok := o.index[key]; ok {
			return i
		}
		return -1
	}
	for i, k := range o.keys {
		if k == key {
			return i
		}
	}
	return -1
}

// reindex rebuilds the key index. Mutating methods call it whenever positions
// change; it is the only place the index is created.
func (o *Object) reindex() {
	if len(o.keys) <= indexThreshold {
		o.index = nil
		return
	}
	idx := make(map[string]int, len(o.keys))
	for i, k := range o.keys {
		idx[k] = i
	}
	o.index = idx
}

// Get returns the value stored under key. It never modifies o.
func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	if i := o.find(key); i >= 0 {
		return o.vals[i], true
	}
	return nil, false
}

// Set stores value under key and returns o so calls can be chained. An existing
// key keeps its position; a new key is appended.
func (o *Object) Set(key string, value any) *Object {
	if i := o.find(key); i >= 0 {
		o.vals[i] = value
		return o
	}
	o.keys = append(o.keys, key)
	o.vals = append(o.vals, value)
	switch {
	case o.index != nil:
		o.index[key] = len(o.keys) - 1
	case len(o.keys) > indexThreshold:
		o.reindex()
	}
	return o
}

// Delete removes key and reports whether it was present (dict.pop).
func (o *Object) Delete(key string) bool {
	if o == nil {
		return false
	}
	i := o.find(key)
	if i < 0 {
		return false
	}
	o.keys = slices.Delete(o.keys, i, i+1) // also zeroes the vacated tail slot
	o.vals = slices.Delete(o.vals, i, i+1)
	o.reindex()
	return true
}

// All iterates over the members in order (dict.items). Mutating the object
// while iterating is not supported.
func (o *Object) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		if o == nil {
			return
		}
		for i, k := range o.keys {
			if !yield(k, o.vals[i]) {
				return
			}
		}
	}
}

// Keys iterates over the keys in order (dict.keys).
func (o *Object) Keys() iter.Seq[string] {
	return func(yield func(string) bool) {
		if o == nil {
			return
		}
		for _, k := range o.keys {
			if !yield(k) {
				return
			}
		}
	}
}

// Clone returns a deep copy: every nested *Object and []any is copied, so the
// result can be modified (or have its "$ref" values rewritten) without touching
// o. Other values (strings, numbers, json.RawMessage ...) are immutable or opaque
// and are shared. A nil *Object clones to nil. Concurrent Clone calls on an
// object nobody mutates are safe (it only reads).
func (o *Object) Clone() *Object {
	if o == nil {
		return nil
	}
	c := &Object{keys: make([]string, len(o.keys)), vals: make([]any, len(o.vals))}
	copy(c.keys, o.keys)
	for i, v := range o.vals {
		c.vals[i] = cloneValue(v)
	}
	c.reindex()
	return c
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case *Object:
		return x.Clone()
	case []any:
		if x == nil {
			return v
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	}
	return v
}

// SortKeys reorders the members by key (byte-wise). FastAPI sorts
// components.schemas and similar maps this way.
func (o *Object) SortKeys() {
	if o == nil || len(o.keys) < 2 {
		return
	}
	sort.Sort(byKey{o})
	o.reindex()
}

type byKey struct{ o *Object }

func (b byKey) Len() int           { return len(b.o.keys) }
func (b byKey) Less(i, j int) bool { return b.o.keys[i] < b.o.keys[j] }
func (b byKey) Swap(i, j int) {
	b.o.keys[i], b.o.keys[j] = b.o.keys[j], b.o.keys[i]
	b.o.vals[i], b.o.vals[j] = b.o.vals[j], b.o.vals[i]
}

// AppendJSON appends the compact JSON encoding of o to dst. On error dst is
// returned unchanged.
func (o *Object) AppendJSON(dst []byte) ([]byte, error) {
	out, err := appendObject(dst, o)
	if err != nil {
		return dst, err
	}
	return out, nil
}

// MarshalJSON implements [encoding/json.Marshaler]. Member order is preserved.
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	return appendObject(make([]byte, 0, 64), o)
}

// UnmarshalJSON implements [encoding/json.Unmarshaler]. Nested objects become
// *Object, so key order survives the round trip. Numbers follow [ParseOrdered].
//
// A JSON null leaves o unchanged, following the encoding/json convention.
func (o *Object) UnmarshalJSON(data []byte) error {
	v, err := ParseOrdered(data)
	if err != nil {
		return err
	}
	if v == nil {
		return nil
	}
	parsed, ok := v.(*Object)
	if !ok {
		return errors.New("jsonx: cannot unmarshal a non-object JSON value into Object")
	}
	o.keys, o.vals = parsed.keys, parsed.vals
	o.reindex() // never share the parsed object's index map
	return nil
}
