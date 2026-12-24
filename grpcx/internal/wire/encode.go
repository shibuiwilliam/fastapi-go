package wire

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Append writes the message v (a struct value of m.GoType(), or a non-nil
// pointer to one) to dst in the protobuf wire format and returns the extended
// slice. Fields are written in the order of their numbers; a map is written in the
// order of its keys, so the same value always gives the same bytes (what
// proto.MarshalOptions{Deterministic: true} does). The rules of presence are those
// of docs/design/grpc.md section 9.5.3: a scalar without presence is not written
// when it is zero, an optional one (a pointer, an Opt or a field with a default)
// when it is absent, a struct always. Lists are packed when the elements are
// numbers, bools or enums.
//
// It does not validate v (see Check). A value that cannot be written is an
// *EncodeError: a nil element of a list, a string that is not UTF-8, a time
// outside the range of Timestamp, nesting deeper than MaxDepth.
func (m *Message) Append(dst []byte, v reflect.Value) ([]byte, error) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return dst, encodeErrorf("the message %s is nil", m.name)
		}
		v = v.Elem()
	}
	root, ok := m.root(v, false)
	if !ok {
		return dst, nil
	}
	return encMessage(dst, m, root, 0)
}

// Marshal is Append to a new slice.
func (m *Message) Marshal(v reflect.Value) ([]byte, error) { return m.Append(nil, v) }

// beginLen reserves one byte for the length of a length-delimited value; endLen
// fills it in once the value is written, moving the value if the length needs more
// bytes (a value of 128 bytes or more).
func beginLen(b []byte) ([]byte, int) { return append(b, 0), len(b) }

func endLen(b []byte, pos int) []byte {
	n := len(b) - pos - 1
	if n < 0x80 {
		b[pos] = byte(n)
		return b
	}
	l := protowire.SizeVarint(uint64(n))
	for i := 1; i < l; i++ {
		b = append(b, 0)
	}
	copy(b[pos+l:], b[pos+1:pos+1+n])
	protowire.AppendVarint(b[:pos], uint64(n))
	return b
}

func encMessage(b []byte, m *Message, v reflect.Value, depth int) ([]byte, error) {
	if depth > MaxDepth {
		return b, encodeErrorf("messages are nested deeper than %d (a cycle?)", MaxDepth)
	}
	for _, f := range m.enc {
		fv, ok := fieldValue(v, f.index, false)
		if !ok {
			continue
		}
		var err error
		if b, err = encField(b, f, fv, depth); err != nil {
			return b, err
		}
	}
	return b, nil
}

// unwrap returns the value inside a pointer or an Opt; ok is false when there is
// none (nil, unset, null). An Opt that holds only its default has a value, and it is
// written, as the REST serializer writes the default of an unset member.
func unwrap(n *node, v reflect.Value) (reflect.Value, bool) {
	switch n.shape {
	case shPtr:
		if v.IsNil() {
			return v, false
		}
		return v.Elem(), true
	case shOpt:
		if st, _ := schema.OptStateOf(v); st != schema.OptStateValue && st != schema.OptStateDefault {
			return v, false
		}
		in, ok := schema.OptInner(v)
		return in, ok
	}
	return v, true
}

func encField(b []byte, f *field, fv reflect.Value, depth int) ([]byte, error) {
	n := f.n
	switch n.k {
	case kList:
		return encList(b, f, n, fv, depth)
	case kMap:
		return encMap(b, f, n, fv, depth)
	case kUnion:
		return encUnion(b, n, fv, depth)
	}
	v, ok := unwrap(n, fv)
	if !ok {
		return b, nil
	}
	if n.shape == shPlain {
		switch {
		case f.skipZero && n.k != kText && isZero(n, v):
			return b, nil
		case absentPlain(n, v):
			return b, nil
		}
	}
	if n.k == kText && f.skipZero {
		if v.IsZero() { // the zero value (an unset field) is not written; absent reads back as it
			return b, nil
		}
		s, err := textOf(v)
		if err != nil || s == "" {
			return b, err
		}
		b = append(b, f.tag...)
		return protowire.AppendString(b, s), nil
	}
	b = append(b, f.tag...)
	return encValue(b, n, v, depth)
}

// absentPlain reports a google.protobuf.Value, Struct or ListValue that is not
// behind a pointer and is nil: it is not written.
func absentPlain(n *node, v reflect.Value) bool {
	switch n.k {
	case kValue:
		if n.raw {
			return v.Len() == 0
		}
		return v.IsNil()
	case kStruct, kListValue:
		return v.IsNil()
	}
	return false
}

func isZero(n *node, v reflect.Value) bool {
	switch n.k {
	case kBool:
		return !v.Bool()
	case kInt32, kSint32, kSfixed32, kInt64, kSint64, kSfixed64:
		return v.Int() == 0
	case kEnum:
		if n.unsigned {
			return v.Uint() == 0
		}
		return v.Int() == 0
	case kUint32, kFixed32, kUint64, kFixed64:
		return v.Uint() == 0
	case kFloat, kDouble:
		return math.Float64bits(v.Float()) == 0
	case kString, kBytes:
		return v.Len() == 0
	}
	return false
}

func textOf(v reflect.Value) (string, error) {
	x, err := schema.JSONable(v.Interface())
	if err != nil && v.IsZero() {
		return "", nil // the zero value has no text form (netip.Addr{}, a zero Date): it is the empty string
	}
	if err != nil {
		return "", encodeErrorf("cannot write the text value %v: %v", v.Type(), err)
	}
	s, ok := x.(string)
	if !ok {
		return "", encodeErrorf("the text value %v is %T in JSON, not a string", v.Type(), x)
	}
	return s, nil
}

// encValue writes the payload of a value (no tag).
func encValue(b []byte, n *node, v reflect.Value, depth int) ([]byte, error) {
	switch n.k {
	case kBool:
		return protowire.AppendVarint(b, protowire.EncodeBool(v.Bool())), nil
	case kInt32, kInt64:
		return protowire.AppendVarint(b, uint64(v.Int())), nil
	case kSint32, kSint64:
		return protowire.AppendVarint(b, protowire.EncodeZigZag(v.Int())), nil
	case kSfixed32:
		return protowire.AppendFixed32(b, uint32(v.Int())), nil
	case kSfixed64:
		return protowire.AppendFixed64(b, uint64(v.Int())), nil
	case kUint32, kUint64:
		return protowire.AppendVarint(b, v.Uint()), nil
	case kFixed32:
		return protowire.AppendFixed32(b, uint32(v.Uint())), nil
	case kFixed64:
		return protowire.AppendFixed64(b, v.Uint()), nil
	case kFloat:
		return protowire.AppendFixed32(b, math.Float32bits(float32(v.Float()))), nil
	case kDouble:
		return protowire.AppendFixed64(b, math.Float64bits(v.Float())), nil
	case kEnum:
		if n.unsigned {
			return protowire.AppendVarint(b, v.Uint()), nil
		}
		return protowire.AppendVarint(b, uint64(v.Int())), nil
	case kString:
		s := v.String()
		if !utf8.ValidString(s) {
			return b, encodeErrorf("a string field holds invalid UTF-8")
		}
		return protowire.AppendString(b, s), nil
	case kBytes:
		return protowire.AppendBytes(b, v.Bytes()), nil
	case kText:
		s, err := textOf(v)
		if err != nil {
			return b, err
		}
		return protowire.AppendString(b, s), nil
	case kMsg:
		b, pos := beginLen(b)
		b, err := encMessage(b, n.msg, v, depth+1)
		return endLen(b, pos), err
	case kTimestamp:
		b, pos := beginLen(b)
		b, err := appendTimestamp(b, v)
		return endLen(b, pos), err
	case kDuration:
		b, pos := beginLen(b)
		b = appendDuration(b, v)
		return endLen(b, pos), nil
	case kValue:
		x, err := valueOf(n, v)
		if err != nil {
			return b, err
		}
		b, pos := beginLen(b)
		b, err = appendValueBody(b, x, depth+1)
		return endLen(b, pos), err
	case kStruct:
		m, _ := v.Convert(mapAnyType).Interface().(map[string]any)
		b, pos := beginLen(b)
		b, err := appendStructBody(b, m, depth+1)
		return endLen(b, pos), err
	case kListValue:
		l, _ := v.Convert(listType).Interface().([]any)
		b, pos := beginLen(b)
		b, err := appendListBody(b, l, depth+1)
		return endLen(b, pos), err
	case kWrapper:
		b, pos := beginLen(b)
		var err error
		if !isZero(n.elem, v) {
			b = protowire.AppendTag(b, 1, n.elem.wt)
			b, err = encValue(b, n.elem, v, depth)
		}
		return endLen(b, pos), err
	}
	return b, encodeErrorf("internal error: cannot write a value of kind %d", n.k)
}

// encShaped writes an element that may be behind a pointer; a nil one is an error.
func encShaped(b []byte, n *node, v reflect.Value, depth int) ([]byte, error) {
	x, ok := unwrap(n, v)
	if !ok {
		return b, encodeErrorf("a list or map holds a nil element")
	}
	return encValue(b, n, x, depth)
}

func encList(b []byte, f *field, n *node, fv reflect.Value, depth int) ([]byte, error) {
	iv, ok := unwrap(n, fv)
	if !ok {
		return b, nil
	}
	l := iv.Len()
	if l == 0 {
		return b, nil
	}
	e := n.elem
	var keys []reflect.Value
	if n.listKind == schema.KindSet {
		keys = sortedKeys(iv)
	}
	at := func(i int) reflect.Value {
		if keys != nil {
			return keys[i]
		}
		return iv.Index(i)
	}
	var err error
	if n.packed {
		b = append(b, f.ptag...)
		var pos int
		b, pos = beginLen(b)
		for i := 0; i < l; i++ {
			if b, err = encValue(b, e, at(i), depth); err != nil {
				return b, err
			}
		}
		return endLen(b, pos), nil
	}
	for i := 0; i < l; i++ {
		b = append(b, f.tag...)
		if b, err = encShaped(b, e, at(i), depth); err != nil {
			return b, err
		}
	}
	return b, nil
}

func encMap(b []byte, f *field, n *node, fv reflect.Value, depth int) ([]byte, error) {
	iv, ok := unwrap(n, fv)
	if !ok || iv.Len() == 0 {
		return b, nil
	}
	for _, k := range sortedKeys(iv) {
		b = append(b, f.tag...)
		var pos int
		b, pos = beginLen(b)
		var err error
		b = protowire.AppendTag(b, 1, n.key.wt)
		if b, err = encValue(b, n.key, k, depth); err != nil {
			return b, err
		}
		b = protowire.AppendTag(b, 2, n.elem.wt)
		if b, err = encShaped(b, n.elem, iv.MapIndex(k), depth); err != nil {
			return b, err
		}
		b = endLen(b, pos)
	}
	return b, nil
}

func encUnion(b []byte, n *node, fv reflect.Value, depth int) ([]byte, error) {
	iv, ok := unwrap(n, fv)
	if !ok {
		return b, nil
	}
	i, mv, ok := schema.UnionHeld(iv)
	if !ok || i < 0 {
		return b, nil
	}
	mem := &n.members[i]
	b = append(b, mem.tag...)
	return encValue(b, mem.n, mv, depth)
}

// sortedKeys returns the keys of a map (or the elements of a schema.Set) in
// ascending order.
func sortedKeys(m reflect.Value) []reflect.Value {
	keys := m.MapKeys()
	switch m.Type().Key().Kind() {
	case reflect.String:
		slices.SortFunc(keys, func(a, b reflect.Value) int { return cmp.Compare(a.String(), b.String()) })
	case reflect.Bool:
		slices.SortFunc(keys, func(a, b reflect.Value) int {
			switch {
			case a.Bool() == b.Bool():
				return 0
			case !a.Bool():
				return -1
			}
			return 1
		})
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		slices.SortFunc(keys, func(a, b reflect.Value) int { return cmp.Compare(a.Int(), b.Int()) })
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		slices.SortFunc(keys, func(a, b reflect.Value) int { return cmp.Compare(a.Uint(), b.Uint()) })
	}
	return keys
}
