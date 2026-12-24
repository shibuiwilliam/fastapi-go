package schema

import (
	"math"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file is the fused decoder (P13-02): it fills a Go value straight from the
// bytes of a JSON document, with no tree of values in between (see the two-pass design
// at the top of decode.go; the tree costs most of the allocations of a request with a
// body).
//
// It is optimistic. It accepts only a document that every rule of the tree decoder
// accepts without any conversion: a JSON string for a string, an integer for an
// integer, a number for a float, and so on, with the constraint tags satisfied. At
// the first thing that is anything else (a conversion that the lax rules allow, a
// constraint that fails, a member it does not read, malformed JSON) it gives up and
// leaves the destination untouched, and the caller runs the tree path on the same
// document. So the errors, with their locations, inputs and order, are always
// those of the tree path; the fast path can only make a success cheaper, and what it
// stores for a success is what the tree path stores (decode_json_test.go checks the
// equivalence, with a fuzz test).

// fastKind is how a fastNode reads its value.
type fastKind uint8

const (
	fkBool fastKind = iota + 1
	fkInt
	fkUint
	fkFloat
	fkString
	fkPtr
	fkSlice
	fkStruct
)

// maxFastFields is the largest number of members of a struct that the fast path
// reads (the members already seen are a bit set).
const maxFastFields = 64

// fastLinearFields is the largest number of members that are found by comparing
// the key with each name; a struct with more has an index.
const fastLinearFields = 8

// fastNode is the fast reader of one decoder node. A node that the fast path does
// not read is nil in its parent: meeting its value refuses, and its absence does not.
type fastNode struct {
	d    *decoder
	kind fastKind
	elem *fastNode // fkPtr, fkSlice

	fields []fastField      // fkStruct
	index  map[string]int32 // fkStruct with more than fastLinearFields members
}

type fastField struct {
	name string
	df   *decField
	node *fastNode // nil: not read
}

// fast returns the fast reader of the decoder, built on first use; nil when
// the type has nothing the fast path reads.
func (d *decoder) fast() *fastNode {
	d.fastOnce.Do(func() { d.fastRoot = buildFast(d, map[*decoder]bool{}) })
	return d.fastRoot
}

// buildFast builds the reader of d, or returns nil for a node that the fast path does not
// read: anything with a hook, a union, a recursive type, a conversion of its own.
func buildFast(d *decoder, building map[*decoder]bool) *fastNode {
	if d == nil || building[d] || d.recursive.Load() || d.mode != modeKind || d.validate {
		return nil
	}
	n := &fastNode{d: d}
	switch d.kind {
	case KindBool:
		n.kind = fkBool
	case KindInt:
		n.kind = fkInt
	case KindUint:
		n.kind = fkUint
	case KindFloat:
		n.kind = fkFloat
	case KindString:
		n.kind = fkString
	case KindPtr, KindSlice:
		building[d] = true
		defer delete(building, d)
		n.kind = fkPtr
		if d.kind == KindSlice {
			n.kind = fkSlice
		} else if d.cons != nil {
			return nil
		}
		if n.elem = buildFast(d.elem, building); n.elem == nil {
			return nil
		}
	case KindStruct:
		if d.cons != nil || len(d.fields) > maxFastFields {
			return nil
		}
		building[d] = true
		defer delete(building, d)
		n.kind = fkStruct
		n.fields = make([]fastField, len(d.fields))
		for i := range d.fields {
			df := &d.fields[i]
			n.fields[i] = fastField{name: df.name, df: df, node: buildFast(df.d, building)}
		}
		if len(n.fields) > fastLinearFields {
			n.index = make(map[string]int32, len(n.fields))
			for i, f := range n.fields {
				if _, dup := n.index[f.name]; dup {
					return nil
				}
				n.index[f.name] = int32(i)
			}
		}
	default:
		return nil
	}
	return n
}

// DecodeJSON validates the JSON document data and stores it in dst, which must be
// settable, of type Type().GoType and zero (a field of a fresh value; the
// members that the document does not set must stay as they are, which a fast
// path cannot do for a value that is not zero). It reports whether it did.
//
// false is not an error: it means that the fast path did not decode the document, for
// any reason (the document is not valid JSON, a value needs a conversion or
// breaks a constraint, the type has a member the fast path does not read, ...), and
// dst is untouched. The caller then parses the document (ParseJSON) and calls
// Decode, which reports the errors. true means that Decode of the parsed document
// would have succeeded and stored the same value.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (d *Decoder) DecodeJSON(dst reflect.Value, data []byte) bool {
	n := d.d.fast()
	if n == nil || !dst.CanSet() || dst.Type() != d.t.GoType || !dst.IsZero() {
		return false
	}
	s, ok := jsonx.NewScanner(data)
	if !ok {
		return false
	}
	out := reflect.New(d.t.GoType).Elem()
	if !n.read(s, out) || !s.AtEnd() {
		return false
	}
	dst.Set(out)
	return true
}

// read reads the value at the scanner into dst.
func (n *fastNode) read(s *jsonx.Scanner, dst reflect.Value) bool {
	d := n.d
	switch n.kind {
	case fkString:
		if s.Peek() != '"' {
			return false
		}
		str, ok := s.String()
		if !ok || (d.cons != nil && d.cons.checkString(str) != nil) {
			return false
		}
		dst.SetString(str)
		return true
	case fkInt:
		kind, i, _, ok := s.Number()
		if !ok || kind != jsonx.NumInt {
			return false
		}
		if d.cons != nil {
			// the plan holds the range of the type among its bounds
			if d.cons.checkInt(pyIntOfInt64(i)) != nil {
				return false
			}
		} else if bits := d.t.Bits; i < minInt64(bits) || i > maxInt64(bits) {
			return false
		}
		dst.SetInt(i)
		return true
	case fkUint:
		kind, i, _, ok := s.Number()
		if !ok || kind != jsonx.NumInt || i < 0 {
			return false
		}
		if d.cons != nil {
			if d.cons.checkInt(pyIntOfInt64(i)) != nil {
				return false
			}
		} else if uint64(i) > maxUint64(d.t.Bits) {
			return false
		}
		dst.SetUint(uint64(i))
		return true
	case fkFloat:
		kind, i, f, ok := s.Number()
		if !ok {
			return false
		}
		if kind == jsonx.NumInt {
			f = float64(i)
		}
		if d.cons != nil {
			if d.cons.checkFloat(f) != nil {
				return false
			}
		} else if d.t.Bits == 32 && !math.IsNaN(f) && !math.IsInf(f, 0) && (f > math.MaxFloat32 || f < -math.MaxFloat32) {
			return false
		}
		dst.SetFloat(f)
		return true
	case fkBool:
		switch s.Peek() {
		case 't':
			if !s.Literal("true") {
				return false
			}
			dst.SetBool(true)
		case 'f':
			if !s.Literal("false") {
				return false
			}
			dst.SetBool(false)
		default:
			return false
		}
		return true
	case fkPtr:
		if s.Peek() == 'n' {
			if !s.Literal("null") {
				return false
			}
			dst.SetZero()
			return true
		}
		p := reflect.New(d.t.Elem.GoType)
		if !n.elem.read(s, p.Elem()) {
			return false
		}
		dst.Set(p)
		return true
	case fkSlice:
		return n.readSlice(s, dst)
	case fkStruct:
		return n.readStruct(s, dst)
	}
	return false
}

func (n *fastNode) readSlice(s *jsonx.Scanner, dst reflect.Value) bool {
	if s.Peek() != '[' {
		return false
	}
	length, ok := s.ArrayLen()
	if !ok {
		return false
	}
	if p := n.d.cons; p != nil && (p.maxLen >= 0 && length > p.maxLen || p.minLen >= 0 && length < p.minLen) {
		return false
	}
	out := reflect.MakeSlice(n.d.t.GoType, length, length)
	if !s.BeginArray() {
		return false
	}
	i := 0
	for first := true; ; first = false {
		more, ok := s.ArrayNext(first)
		if !ok {
			return false
		}
		if !more {
			break
		}
		if i >= length || !n.elem.read(s, out.Index(i)) {
			return false
		}
		i++
	}
	if i != length {
		return false
	}
	dst.Set(out)
	return true
}

func (n *fastNode) readStruct(s *jsonx.Scanner, dst reflect.Value) bool {
	if s.Peek() != '{' || !s.BeginObject() {
		return false
	}
	var seen uint64
	for first := true; ; first = false {
		key, escaped, more, ok := s.ObjectNext(first)
		if !ok {
			return false
		}
		if !more {
			break
		}
		idx := -1
		if escaped {
			name, ok := s.UnescapeKey(key)
			if !ok {
				return false
			}
			idx = n.find(name)
		} else {
			idx = n.findBytes(key)
		}
		if idx < 0 {
			if n.d.forbid || !s.Skip() { // extra_forbidden is for the tree path
				return false
			}
			continue
		}
		bit := uint64(1) << uint(idx)
		if seen&bit != 0 {
			return false // a repeated key: the tree path keeps the last value, in the first position
		}
		seen |= bit
		f := &n.fields[idx]
		fv, ok := f.df.f.Value(dst, true)
		if !ok {
			if !s.Skip() {
				return false
			}
			continue
		}
		if f.node == nil || !f.node.read(s, fv) {
			return false
		}
	}
	for i := range n.fields {
		if seen&(uint64(1)<<uint(i)) != 0 {
			continue
		}
		df := n.fields[i].df
		switch {
		case df.def != noDefault:
			if fv, ok := df.f.Value(dst, true); ok {
				var st decState
				df.applyDefault(&st, fv)
				if len(st.errs) > 0 {
					return false
				}
			}
		case df.required:
			return false
		}
	}
	return true
}

// find returns the index of the member called name, or -1.
func (n *fastNode) find(name string) int {
	if n.index != nil {
		if i, ok := n.index[name]; ok {
			return int(i)
		}
		return -1
	}
	for i := range n.fields {
		if n.fields[i].name == name {
			return i
		}
	}
	return -1
}

// findBytes is find for a key that is a slice of the document (no allocation).
func (n *fastNode) findBytes(key []byte) int {
	if n.index != nil {
		if i, ok := n.index[string(key)]; ok {
			return int(i)
		}
		return -1
	}
	for i := range n.fields {
		if n.fields[i].name == string(key) {
			return i
		}
	}
	return -1
}
