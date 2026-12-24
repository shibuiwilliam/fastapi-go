package jsonx

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// orderedKeys lists the keys of every object in v, depth first, so two parses
// can be compared for key order too (normalize drops it).
func orderedKeys(v any, out *[]string) {
	switch x := v.(type) {
	case *Object:
		for k, e := range x.All() {
			*out = append(*out, k)
			orderedKeys(e, out)
		}
		*out = append(*out, "}")
	case []any:
		for _, e := range x {
			orderedKeys(e, out)
		}
		*out = append(*out, "]")
	}
}

// FuzzAppendPyFloat checks the repr(float) rules of Python's json.dumps: the
// text parses back to the same float, always carries a "." or an exponent,
// switches to exponent form exactly when the decimal exponent is < -4 or >= 16,
// and uses at least two exponent digits.
func FuzzAppendPyFloat(f *testing.F) {
	for _, v := range []float64{0, math.Copysign(0, -1), 1, -1, 0.1, 1.5, 100, 1e15, 1e16, 9999999999999998, 123456789012345680,
		0.0001, 0.00001, 1e-5, 1.5e-7, 1e22, 1e100, 1.7976931348623157e308, 5e-324, math.NaN(), math.Inf(1), math.Inf(-1)} {
		f.Add(math.Float64bits(v))
	}
	f.Fuzz(func(t *testing.T, bits uint64) {
		v := math.Float64frombits(bits)
		prefix := []byte("x")
		out, err := AppendPyFloat(prefix, v)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			if err == nil || string(out) != "x" {
				t.Fatalf("%v: want an error and dst unchanged, got %q %v", v, out, err)
			}
			return
		}
		if err != nil || out[0] != 'x' {
			t.Fatalf("%v: %q %v", v, out, err)
		}
		s := string(out[1:])
		back, perr := strconv.ParseFloat(s, 64)
		if perr != nil || math.Float64bits(back) != bits {
			t.Fatalf("%016x: %q does not round trip (%v, %v)", bits, s, back, perr)
		}
		if !json.Valid([]byte(s)) {
			t.Fatalf("%q is not valid JSON", s)
		}
		mant, exp, hasExp := strings.Cut(s, "e")
		if !hasExp && !strings.Contains(s, ".") {
			t.Fatalf("%q has neither a fraction nor an exponent", s)
		}
		// Decimal exponent of the shortest representation.
		e10 := 0
		if v != 0 {
			sci := strconv.FormatFloat(v, 'e', -1, 64)
			_, x, _ := strings.Cut(sci, "e")
			e10, _ = strconv.Atoi(x)
		}
		wantExp := v != 0 && (e10 < -4 || e10 >= 16)
		if hasExp != wantExp {
			t.Fatalf("%q: exponent form = %v, decimal exponent %d", s, hasExp, e10)
		}
		if hasExp {
			if exp[0] != '+' && exp[0] != '-' || len(exp) < 3 {
				t.Fatalf("%q: exponent %q must be signed with two digits", s, exp)
			}
			if strings.HasSuffix(mant, ".0") {
				t.Fatalf("%q: mantissa %q keeps a useless .0", s, mant)
			}
		}
		if (bits>>63 == 1) != strings.HasPrefix(s, "-") {
			t.Fatalf("%q: sign mismatch for %016x", s, bits)
		}
	})
}

// FuzzObjectRoundTrip: ParseOrdered -> *Object -> JSON -> ParseOrdered keeps
// values and key order; MarshalJSON, AppendJSON, Clone and encoding/json's
// Unmarshaler path agree.
func FuzzObjectRoundTrip(f *testing.F) {
	for _, s := range []string{`{}`, `{"b":1,"a":{"z":null,"y":[1,2.5,{"k":"v"}]}}`, `{"a":1,"b":2,"a":3}`, `[{"x":1},{"x":2}]`,
		`{"é":" ","n":-0.0,"big":123456789012345678901234567890}`, `{"a":1e400}`, `"s"`, `null`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := ParseOrdered(data)
		if err != nil {
			return
		}
		enc, err := Marshal(v)
		if err != nil {
			return // Infinity cannot be encoded
		}
		v2, err := ParseOrdered(enc)
		if err != nil {
			t.Fatalf("re-parse of %q: %v", enc, err)
		}
		if !reflect.DeepEqual(normalize(v), normalize(v2)) {
			t.Fatalf("value changed through %q", enc)
		}
		var k1, k2 []string
		orderedKeys(v, &k1)
		orderedKeys(v2, &k2)
		if !slices.Equal(k1, k2) {
			t.Fatalf("key order changed: %v -> %v (%q)", k1, k2, enc)
		}
		o, ok := v.(*Object)
		if !ok {
			return
		}
		a, err1 := o.AppendJSON([]byte("p"))
		m, err2 := o.MarshalJSON()
		if err1 != nil || err2 != nil || string(a) != "p"+string(m) || string(m) != string(enc) {
			t.Fatalf("AppendJSON %q (%v), MarshalJSON %q (%v), Marshal %q", a, err1, m, err2, enc)
		}
		c, err := o.Clone().MarshalJSON()
		if err != nil || string(c) != string(m) {
			t.Fatalf("Clone changed the output: %q vs %q (%v)", c, m, err)
		}
		var u Object
		if err := json.Unmarshal(m, &u); err != nil {
			t.Fatalf("encoding/json rejected %q: %v", m, err)
		}
		um, err := u.MarshalJSON()
		if err != nil || string(um) != string(m) {
			t.Fatalf("UnmarshalJSON round trip: %q vs %q (%v)", um, m, err)
		}
	})
}

// FuzzObjectOps drives Object with random Set/Delete/SortKeys calls and
// compares it with a plain ordered-slice model of a Python dict.
func FuzzObjectOps(f *testing.F) {
	f.Add([]byte{0, 1, 0, 2, 0, 1, 1, 1, 2, 0, 3, 0})
	f.Add([]byte{0, 5, 0, 4, 0, 3, 2, 0, 1, 4, 2, 0})
	f.Fuzz(func(t *testing.T, ops []byte) {
		type kv struct {
			k string
			v int
		}
		var model []kv
		o := NewObject()
		keyOf := func(b byte) string { return string(rune('a' + b%7)) }
		for i := 0; i+1 < len(ops); i += 2 {
			op, k := ops[i]%3, keyOf(ops[i+1])
			switch op {
			case 0:
				o.Set(k, i)
				if j := slices.IndexFunc(model, func(e kv) bool { return e.k == k }); j >= 0 {
					model[j].v = i
				} else {
					model = append(model, kv{k, i})
				}
			case 1:
				got := o.Delete(k)
				j := slices.IndexFunc(model, func(e kv) bool { return e.k == k })
				if got != (j >= 0) {
					t.Fatalf("Delete(%q) = %v", k, got)
				}
				if j >= 0 {
					model = slices.Delete(model, j, j+1)
				}
			case 2:
				o.SortKeys()
				slices.SortFunc(model, func(a, b kv) int { return strings.Compare(a.k, b.k) })
			}
			if o.Len() != len(model) {
				t.Fatalf("Len %d, model %d", o.Len(), len(model))
			}
		}
		j := 0
		for k, v := range o.All() {
			if k != model[j].k || v != model[j].v {
				t.Fatalf("member %d = %q:%v, model %q:%d", j, k, v, model[j].k, model[j].v)
			}
			j++
		}
	})
}

// FuzzOmitNullMatchesStripNulls: removing null members from the typed tree and
// from the bytes must give the same document.
func FuzzOmitNullMatchesStripNulls(f *testing.F) {
	for _, s := range []string{`{"a":null,"b":[null,{"c":null,"d":1}]}`, `{"a":{"b":{"c":null}}}`, `[null]`, `{"a":1,"a":null}`, `1`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := Parse(data)
		if err != nil {
			return
		}
		a, err1 := MarshalOmitNull(v)
		if err1 != nil {
			return
		}
		b, err2 := StripNulls(data)
		if err2 != nil {
			t.Fatalf("StripNulls failed on valid input %q: %v", data, err2)
		}
		va, ea := Parse(a)
		vb, eb := Parse(b)
		if ea != nil || eb != nil {
			t.Fatalf("outputs not valid: %q (%v) / %q (%v)", a, ea, b, eb)
		}
		if !reflect.DeepEqual(normalize(va), normalize(vb)) {
			t.Fatalf("MarshalOmitNull %q != StripNulls %q for %q", a, b, data)
		}
	})
}
