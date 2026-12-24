package jsonx

import (
	"bytes"
	"reflect"
	"testing"
)

// walk reads a document with the Scanner into the plain values that Parse makes
// (objects as map[string]any, integers as int64, floats as float64). A document that
// the scanner cannot read returns ok == false.
func walk(s *Scanner) (v any, ok bool) {
	switch s.Peek() {
	case '{':
		if !s.BeginObject() {
			return nil, false
		}
		m := map[string]any{}
		for first := true; ; first = false {
			key, esc, more, ok := s.ObjectNext(first)
			if !ok {
				return nil, false
			}
			if !more {
				return m, true
			}
			k := string(key)
			if esc {
				if k, ok = s.UnescapeKey(key); !ok {
					return nil, false
				}
			}
			val, ok := walk(s)
			if !ok {
				return nil, false
			}
			m[k] = val
		}
	case '[':
		if !s.BeginArray() {
			return nil, false
		}
		out := []any{}
		for first := true; ; first = false {
			more, ok := s.ArrayNext(first)
			if !ok {
				return nil, false
			}
			if !more {
				return out, true
			}
			val, ok := walk(s)
			if !ok {
				return nil, false
			}
			out = append(out, val)
		}
	case '"':
		return s.String()
	case 't':
		return true, s.Literal("true")
	case 'f':
		return false, s.Literal("false")
	case 'n':
		return nil, s.Literal("null")
	default:
		kind, i, f, ok := s.Number()
		switch {
		case !ok:
			return nil, false
		case kind == NumInt:
			return i, true
		}
		return f, true
	}
}

func scanAll(data []byte) (any, bool) {
	s, ok := NewScanner(data)
	if !ok {
		return nil, false
	}
	v, ok := walk(s)
	if !ok || !s.AtEnd() {
		return nil, false
	}
	return v, true
}

func TestScannerMatchesParse(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{
		`{}`, `[]`, `null`, `true`, `false`, `0`, `-0`, `12`, `-7`, `1.5`, `1e3`, `-2.5E-2`, `""`, `"abc"`,
		`  {"a": 1, "b": [1, 2.5, "x", null, true, false, {"c": {}}], "d": "é☕😀"}  `,
		`{"esc":"a\nb\t\"q\"\\ é 😀 \/"}`, `{"kAy":1}`,
		`[[[[1]]]]`, `{"a":{"b":{"c":[{"d":1}]}}}`, `{"a":1,"a":2}`,
		"\" \"", `1E400`, `123456789012345678`, `-9223372036854775808`,
	} {
		want, err := Parse([]byte(doc))
		if err != nil {
			t.Fatalf("Parse(%q): %v", doc, err)
		}
		got, ok := scanAll([]byte(doc))
		if !ok {
			t.Errorf("%q: the scanner refused a valid document", doc)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %#v, want %#v", doc, got, want)
		}
	}
}

// What Parse rejects, the scanner does not accept (it never panics either).
func TestScannerRefusesInvalid(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{
		``, ` `, `{`, `}`, `[`, `]`, `{"a"}`, `{"a":}`, `{"a":1,}`, `[1,]`, `[,1]`, `{,}`, `{"a":1 "b":2}`, `[1 2]`,
		`"abc`, `"a\x"`, `"\u12"`, "\"a\x01\"", `tru`, `nul`, `-`, `01`, `1.`, `.5`, `+1`, `NaN`, `Infinity`,
		`{"a":1} x`, `[1] [2]`, `{'a':1}`, "\xff", "\"\xff\"", `{"a":"\ud800"}x`, `{"a":1}}`,
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			continue // a document the parser accepts is not this test's business
		}
		if v, ok := scanAll([]byte(doc)); ok {
			t.Errorf("%q: the scanner accepted what Parse rejects: %#v", doc, v)
		}
	}
}

func TestScannerBOMAndBigInt(t *testing.T) {
	t.Parallel()
	// A document with a byte order mark is for the parser, which skips it.
	if _, ok := NewScanner([]byte("\xEF\xBB\xBF{}")); ok {
		t.Error("a BOM is not scanned")
	}
	s, _ := NewScanner([]byte(`18446744073709551616`))
	if _, _, _, ok := s.Number(); ok {
		t.Error("an integer outside int64 is for the parser")
	}
	s, _ = NewScanner([]byte(`1e400`))
	if k, _, f, ok := s.Number(); !ok || k != NumFloat || f <= 1e308 {
		t.Errorf("1e400: %v %v %v", k, f, ok)
	}
}

func TestScannerSkipAndCount(t *testing.T) {
	t.Parallel()
	s, _ := NewScanner([]byte(`[ {"a":[1,2,3]}, "x", [ ], 4 ]`))
	n, ok := s.ArrayLen()
	if !ok || n != 4 {
		t.Fatalf("ArrayLen = %d, %v", n, ok)
	}
	if !s.BeginArray() {
		t.Fatal("BeginArray")
	}
	var seen int
	for first := true; ; first = false {
		more, ok := s.ArrayNext(first)
		if !ok {
			t.Fatal("ArrayNext")
		}
		if !more {
			break
		}
		if !s.Skip() {
			t.Fatal("Skip")
		}
		seen++
	}
	if seen != 4 || !s.AtEnd() {
		t.Errorf("seen %d, at end %v", seen, s.AtEnd())
	}
	bad, _ := NewScanner([]byte(`[1, 2`))
	if _, ok := bad.ArrayLen(); ok {
		t.Error("ArrayLen of an unterminated array")
	}
}

func FuzzScannerMatchesParse(f *testing.F) {
	for _, s := range []string{`{"a":[1,{"b":"c\n"}],"d":1.5e2}`, `[1,2,3]`, `"x"`, `{"a":1,"a":2}`, `{`, `[1,]`, `-0.0`, `123456789012345678901`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		want, err := Parse(data)
		got, ok := scanAll(data)
		if err != nil {
			if ok {
				t.Fatalf("the scanner accepted %q, Parse says %v", data, err)
			}
			return
		}
		if !ok {
			return // the scanner may refuse: a BOM, an integer beyond int64
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %#v, want %#v", data, got, want)
		}
	})
}

// Nesting deeper than MaxDepth is refused, also inside a value that is skipped.
func TestScannerDepth(t *testing.T) {
	t.Parallel()
	deep := func(n int) []byte {
		return append(bytes.Repeat([]byte("["), n), bytes.Repeat([]byte("]"), n)...)
	}
	s, _ := NewScanner(deep(MaxDepth))
	if !s.Skip() {
		t.Error("MaxDepth levels are accepted by Parse, so by Skip")
	}
	s, _ = NewScanner(deep(MaxDepth + 1))
	if s.Skip() {
		t.Error("one level too many")
	}
	// entered by hand and then skipped: the depth already entered counts
	s, _ = NewScanner(append([]byte("["), deep(MaxDepth)...))
	if !s.BeginArray() {
		t.Fatal("BeginArray")
	}
	if more, ok := s.ArrayNext(true); !ok || !more || s.Skip() {
		t.Error("a skipped value below an entered array must count the entered depth")
	}
}
