package schema

import (
	"bytes"
	"cmp"
	"reflect"
	"slices"
	"strings"
)

// Set is an unordered collection of distinct values (pydantic: set[T]). It is a Go
// map so that membership is a lookup, and it compiles to KindSet: a JSON array whose
// items are validated one by one, with the duplicates dropped (a repeated item is not
// an error), documented as {"type": "array", "items": ..., "uniqueItems": true}.
// Writing a set sorts its items (numbers by value, strings by their bytes, anything
// else by its JSON text), where Python's order of a set is undefined.
//
// The error of a value that is not a list is set_type; min_length and max_length count
// the distinct items, as pydantic does (field_type "Set"), and the items_ tags
// constrain each item. T is the item type, which must be comparable.
//
// Declare it as the type itself, schema.Set[string] (or fastapi.Set), not as a defined
// type of your own: a defined type has none of the identity the compiler looks for.
type Set[T comparable] map[T]struct{}

// NewSet returns a set of the items.
func NewSet[T comparable](items ...T) Set[T] {
	s := make(Set[T], len(items))
	for _, it := range items {
		s[it] = struct{}{}
	}
	return s
}

// Add puts v in the set. The set must not be nil.
func (s Set[T]) Add(v T) { s[v] = struct{}{} }

// Has reports whether v is in the set.
func (s Set[T]) Has(v T) bool {
	_, ok := s[v]
	return ok
}

// isSetMarker is implemented by every Set[T], so that the compiler can tell a Set
// from a map[T]struct{} without parsing the type's name.
func (Set[T]) isSetMarker() {}

type setMarker interface{ isSetMarker() }

var typeSetMarker = reflect.TypeFor[setMarker]()

// isSetType reports whether t is a schema.Set[T].
func isSetType(t reflect.Type) bool {
	return t.Kind() == reflect.Map && t.PkgPath() == schemaPkgPath && strings.HasPrefix(t.Name(), "Set[") &&
		t.Elem().Kind() == reflect.Struct && t.Elem().NumField() == 0 && t.Implements(typeSetMarker)
}

// decodeSet validates a JSON array as a set (pydantic: set_schema). The items are
// validated in order, an invalid one is an error at its index, and a valid one that
// is already there is dropped. max_length is checked as each distinct item is stored
// and ends the validation at the first one beyond it, dropping the errors found so
// far; min_length is checked after the items, when all are valid.
func (d *decoder) decodeSet(st *decState, dst reflect.Value, in any) {
	list, ok := in.([]any)
	if !ok {
		st.add("set_type", in)
		return
	}
	p := d.cons
	if st.noChecks {
		p = nil
	}
	out := reflect.MakeMapWithSize(d.t.GoType, len(list))
	et := d.t.GoType.Key()
	present := reflect.Zero(d.t.GoType.Elem())
	before := len(st.errs)
	for i, v := range list {
		ev := reflect.New(et).Elem()
		errsBefore := len(st.errs)
		st.pushIdx(i)
		d.elem.decode(st, ev, v)
		st.pop()
		if len(st.errs) != errsBefore {
			continue
		}
		out.SetMapIndex(ev, present)
		if p != nil && p.maxLen >= 0 && out.Len() > p.maxLen {
			st.errs = st.errs[:before]
			e := p.tooLong("Set", -1)
			e.setInput(in)
			st.addDetail(e)
			return
		}
	}
	if p != nil && p.minLen >= 0 && out.Len() < p.minLen && len(st.errs) == before {
		e := p.tooShort("Set", out.Len())
		e.setInput(in)
		st.addDetail(e)
		return
	}
	dst.Set(out)
}

// appendSet writes a set as a JSON array in a fixed order.
func (e *encoder) appendSet(st *encState, dst []byte, v reflect.Value) ([]byte, error) {
	st.depth++
	if st.depth > maxEncodeDepth {
		return dst, errCircular
	}
	keys := v.MapKeys()
	type item struct {
		k       reflect.Value
		written []byte
	}
	var order func(a, b reflect.Value) int
	switch v.Type().Key().Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		order = func(a, b reflect.Value) int { return cmp.Compare(a.Int(), b.Int()) }
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		order = func(a, b reflect.Value) int { return cmp.Compare(a.Uint(), b.Uint()) }
	case reflect.Float32, reflect.Float64:
		order = func(a, b reflect.Value) int { return cmp.Compare(a.Float(), b.Float()) }
	case reflect.String:
		order = func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) }
	}
	if order != nil {
		slices.SortFunc(keys, order)
		dst = append(dst, '[')
		for i, k := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = e.elem.append(st, dst, k, nil, nil); err != nil {
				return dst, at(err, i)
			}
		}
		st.depth--
		return append(dst, ']'), nil
	}
	// any other item type: by the text it is written as
	items := make([]item, len(keys))
	for i, k := range keys {
		w, err := e.elem.append(st, nil, k, nil, nil)
		if err != nil {
			return dst, at(err, i)
		}
		items[i] = item{k, w}
	}
	slices.SortFunc(items, func(a, b item) int { return bytes.Compare(a.written, b.written) })
	dst = append(dst, '[')
	for i, it := range items {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, it.written...)
	}
	st.depth--
	return append(dst, ']'), nil
}

// setStringSet is SetFromStrings for a set: the values of a repeated parameter,
// converted one by one (an error is at its index) with the duplicates dropped, and
// max_length / min_length counted on the distinct items as decodeSet does.
func (t *Type) setStringSet(dst reflect.Value, ss []string) []ErrorDetail {
	p := t.consPlan()
	out := reflect.MakeMapWithSize(t.GoType, len(ss))
	present := reflect.Zero(t.GoType.Elem())
	var errs []ErrorDetail
	for i, s := range ss {
		ev := reflect.New(t.GoType.Key()).Elem()
		if e := t.Elem.setString(ev, s); e != nil {
			e.Loc = append(Loc{i}, e.Loc...)
			errs = append(errs, *e)
			continue
		}
		out.SetMapIndex(ev, present)
		if p != nil && p.maxLen >= 0 && out.Len() > p.maxLen {
			e := p.tooLong("Set", -1)
			e.setInput(ss)
			return []ErrorDetail{*e}
		}
	}
	if errs != nil {
		return errs
	}
	if p != nil && p.minLen >= 0 && out.Len() < p.minLen {
		e := p.tooShort("Set", out.Len())
		e.setInput(ss)
		return []ErrorDetail{*e}
	}
	dst.Set(out)
	return nil
}
