package jsonx

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

// Expected msg / pos values come from CPython 3.13 json.loads
// (docs/reference/pydantic.md appendix A and the C scanner _json.c).
func TestParseSyntaxErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		msg  string
		pos  int
		line int
		col  int
	}{
		{"", "Expecting value", 0, 1, 1},
		{"   ", "Expecting value", 3, 1, 4},
		{"{", "Expecting property name enclosed in double quotes", 1, 1, 2},
		{`{"a":`, "Expecting value", 5, 1, 6},
		{`{"a" 1}`, "Expecting ':' delimiter", 5, 1, 6},
		{`{"a":1 "b":2}`, "Expecting ',' delimiter", 7, 1, 8},
		{`[1,]`, "Illegal trailing comma before end of array", 2, 1, 3},
		{`{"a":1,}`, "Illegal trailing comma before end of object", 6, 1, 7},
		{`"abc`, "Unterminated string starting at", 0, 1, 1},
		{"\"a\x01\"", "Invalid control character at", 2, 1, 3},
		{`"\q"`, "Invalid \\escape", 1, 1, 2},
		{`"\u12"`, "Invalid \\uXXXX escape", 2, 1, 3},
		{`"\u12zz"`, "Invalid \\uXXXX escape", 2, 1, 3},
		{`"\u1234`, "Invalid \\uXXXX escape", 2, 1, 3}, // CPython quirk: end >= len
		{`"abc\`, "Unterminated string starting at", 0, 1, 1},
		{`1 2`, "Extra data", 2, 1, 3},
		{`tru`, "Expecting value", 0, 1, 1},
		{`{1:2}`, "Expecting property name enclosed in double quotes", 1, 1, 2},
		{`[1 2]`, "Expecting ',' delimiter", 3, 1, 4},
		{`[`, "Expecting value", 1, 1, 2},
		{`[1`, "Expecting ',' delimiter", 2, 1, 3},
		{`{"a":1`, "Expecting ',' delimiter", 6, 1, 7},
		{`{"a"`, "Expecting ':' delimiter", 4, 1, 5},
		{`-`, "Expecting value", 0, 1, 1},
		{`.5`, "Expecting value", 0, 1, 1},
		{`+1`, "Expecting value", 0, 1, 1},
		{`01`, "Extra data", 1, 1, 2},
		{`1.`, "Extra data", 1, 1, 2},
		{`1e`, "Extra data", 1, 1, 2},
		{`1e+`, "Extra data", 1, 1, 2},
		{`nullx`, "Extra data", 4, 1, 5},
		{`'a'`, "Expecting value", 0, 1, 1},
		{"{\n  \"a\": ,\n}", "Expecting value", 9, 2, 8},
		{"[\n\n  x]", "Expecting value", 5, 3, 3},
		// D3 (decision D-027): NaN / Infinity are not accepted.
		{`NaN`, "Expecting value", 0, 1, 1},
		{`Infinity`, "Expecting value", 0, 1, 1},
		{`-Infinity`, "Expecting value", 0, 1, 1},
		{`[1, NaN]`, "Expecting value", 4, 1, 5},
		// Positions are in characters, not bytes.
		{`["é",]`, "Illegal trailing comma before end of array", 4, 1, 5},
		{`"日本` + "\x01" + `"`, "Invalid control character at", 3, 1, 4},
		{"\ufeff", "Expecting value", 0, 1, 1}, // BOM is stripped like utf-8-sig
		{`{"a":1}x`, "Extra data", 7, 1, 8},
		{"[1,\x00]", "Expecting value", 3, 1, 4},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			v, err := Parse([]byte(tt.in))
			if err == nil {
				t.Fatalf("Parse(%q) = %#v, want error", tt.in, v)
			}
			var se *SyntaxError
			if !errors.As(err, &se) {
				t.Fatalf("error type %T, want *SyntaxError: %v", err, err)
			}
			if se.Msg != tt.msg || se.Pos != tt.pos || se.Line != tt.line || se.Col != tt.col {
				t.Errorf("got {%q pos=%d line=%d col=%d}, want {%q pos=%d line=%d col=%d}",
					se.Msg, se.Pos, se.Line, se.Col, tt.msg, tt.pos, tt.line, tt.col)
			}
		})
	}
}

func TestSyntaxErrorString(t *testing.T) {
	t.Parallel()
	_, err := Parse([]byte("{\n  \"a\": ,\n}"))
	want := "Expecting value: line 2 column 8 (char 9)"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

func TestParseValues(t *testing.T) {
	t.Parallel()
	huge := "123456789012345678901234567890"
	hugeBig, _ := new(big.Int).SetString(huge, 10)
	minBig, _ := new(big.Int).SetString("-9223372036854775809", 10)
	tests := []struct {
		in   string
		want any
	}{
		{`null`, nil},
		{`true`, true},
		{`false`, false},
		{` 0 `, int64(0)},
		{`-0`, int64(0)},
		{`-0.0`, math.Copysign(0, -1)},
		{`42`, int64(42)},
		{`-42`, int64(-42)},
		{`9223372036854775807`, int64(math.MaxInt64)},
		{`-9223372036854775808`, int64(math.MinInt64)},
		{huge, hugeBig},
		{`-9223372036854775809`, minBig},
		{`1.5`, 1.5},
		{`1E2`, 100.0},
		{`1e-2`, 0.01},
		{`1.0`, 1.0},
		{`1e400`, math.Inf(1)},
		{`-1e400`, math.Inf(-1)},
		{`1e-400`, 0.0},
		{`""`, ""},
		{`"abc"`, "abc"},
		{`"a\"b\\c\/d\b\f\n\r\t"`, "a\"b\\c/d\b\f\n\r\t"},
		{`"\u00e9\u65e5"`, "é日"},
		{`"\ud83d\ude00"`, "😀"},
		{`"\ud83d"`, "\ufffd"},
		{`"\ude00x"`, "\ufffdx"},
		{`"\ud83dx"`, "\ufffdx"},
		{`"\ud83d\u0041"`, "\ufffdA"},
		{`"日本"`, "日本"},
		{"\ufeff[1]", []any{int64(1)}},
		{`[]`, []any{}},
		{` [ 1 , [ ] , { } ] `, []any{int64(1), []any{}, map[string]any{}}},
		{`{}`, map[string]any{}},
		{`{"a":1,"b":[true,null],"a":2}`, map[string]any{"a": int64(2), "b": []any{true, nil}}},
		{"\t\r\n{\"k\" \n:\t\"v\"\r}", map[string]any{"k": "v"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(tt.in))
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.in, err)
			}
			if g, ok := got.(*big.Int); ok {
				w, ok := tt.want.(*big.Int)
				if !ok || g.Cmp(w) != 0 {
					t.Errorf("got %v, want %v", g, tt.want)
				}
				return
			}
			if f, ok := got.(float64); ok {
				w, ok := tt.want.(float64)
				if !ok || f != w || math.Signbit(f) != math.Signbit(w) {
					t.Errorf("got %v, want %v", got, tt.want)
				}
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestParseOrdered(t *testing.T) {
	t.Parallel()
	got, err := ParseOrdered([]byte(`{"z":1,"a":{"y":[{"q":1,"b":2}],"x":null},"z":3}`))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := got.(*Object)
	if !ok {
		t.Fatalf("got %T", got)
	}
	out, err := o.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	// Duplicate keys: last value wins, first position is kept (Python dict).
	if want := `{"z":3,"a":{"y":[{"q":1,"b":2}],"x":null}}`; string(out) != want {
		t.Errorf("got %s want %s", out, want)
	}
}

func TestParseInvalidUTF8(t *testing.T) {
	t.Parallel()
	_, err := Parse([]byte("[\"a\xffb\"]"))
	var ue *UnicodeError
	if !errors.As(err, &ue) {
		t.Fatalf("got %T %v, want *UnicodeError", err, err)
	}
	if ue.Offset != 3 {
		t.Errorf("Offset = %d", ue.Offset)
	}
	var se *SyntaxError
	if errors.As(err, &se) {
		t.Error("UnicodeError must not be a SyntaxError")
	}
}

func TestParseMaxDepth(t *testing.T) {
	t.Parallel()
	ok := strings.Repeat("[", MaxDepth) + strings.Repeat("]", MaxDepth)
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("depth %d: %v", MaxDepth, err)
	}
	bad := strings.Repeat("[", MaxDepth+1) + strings.Repeat("]", MaxDepth+1)
	if _, err := Parse([]byte(bad)); !errors.Is(err, ErrMaxDepth) {
		t.Fatalf("got %v, want ErrMaxDepth", err)
	}
	// Unterminated deep input must not overflow the stack either.
	if _, err := Parse([]byte(strings.Repeat(`{"a":`, 100000))); !errors.Is(err, ErrMaxDepth) {
		t.Fatalf("got %v, want ErrMaxDepth", err)
	}
}

func TestValid(t *testing.T) {
	t.Parallel()
	if err := Valid([]byte(` {"a":[1,2,{"b":"\u00e9"}]} `)); err != nil {
		t.Errorf("Valid: %v", err)
	}
	err := Valid([]byte(`{"a":[1,2,}`))
	var se *SyntaxError
	if !errors.As(err, &se) || se.Msg != "Expecting value" || se.Pos != 10 {
		t.Errorf("got %v", err)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		``, `null`, `{}`, `[]`, `{"a":[1,2.5,"x",null,true]}`, `"\ud83d\ude00"`, `1e400`, `[1,]`,
		`{"a":1,"a":2}`, "\ufeff1", `"\u12`, `-0`, `0.1e-5`, `{"a" 1}`, "\"\x01\"", `NaN`,
		strings.Repeat("[", 50),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := Parse(data)
		vo, erro := ParseOrdered(data)
		if (err == nil) != (erro == nil) {
			t.Fatalf("Parse and ParseOrdered disagree: %v / %v", err, erro)
		}
		if verr := Valid(data); (verr == nil) != (err == nil) {
			t.Fatalf("Valid and Parse disagree: %v / %v", verr, err)
		}
		if err != nil {
			var se *SyntaxError
			var ue *UnicodeError
			if !errors.As(err, &se) && !errors.As(err, &ue) && !errors.Is(err, ErrMaxDepth) && !errors.Is(err, ErrIntTooLarge) {
				t.Fatalf("unexpected error type %T", err)
			}
			if se != nil && (se.Pos < 0 || se.Line < 1 || se.Col < 1) {
				t.Fatalf("bad position %+v", se)
			}
			return
		}
		if !jsonValidStd(data) {
			t.Fatalf("Parse accepted what encoding/json rejects: %q", data)
		}
		// Round trip through the encoder (floats overflow to Inf cannot be re-encoded).
		out, merr := Marshal(v)
		if merr != nil {
			return
		}
		v2, err2 := Parse(out)
		if err2 != nil {
			t.Fatalf("re-parse of %q failed: %v", out, err2)
		}
		if !reflect.DeepEqual(normalize(v), normalize(v2)) {
			t.Fatalf("round trip mismatch: %#v vs %#v", v, v2)
		}
		oo, merr := Marshal(vo)
		if merr != nil {
			return
		}
		if string(oo) == "" {
			t.Fatal("empty output")
		}
		if _, err := Parse(oo); err != nil {
			t.Fatalf("ordered output %q not parseable: %v", oo, err)
		}
	})
}

func TestParseIntDigitLimit(t *testing.T) {
	t.Parallel()
	ok := strings.Repeat("9", MaxIntDigits)
	bad := strings.Repeat("9", MaxIntDigits+1)
	for _, sign := range []string{"", "-"} {
		v, err := Parse([]byte(sign + ok))
		if err != nil {
			t.Fatalf("%s%d digits: %v", sign, MaxIntDigits, err)
		}
		if _, isBig := v.(*big.Int); !isBig {
			t.Fatalf("got %T", v)
		}
		for _, parse := range []func([]byte) (any, error){Parse, ParseOrdered} {
			if _, err := parse([]byte(sign + bad)); !errors.Is(err, ErrIntTooLarge) {
				t.Fatalf("%s%d digits: got %v, want ErrIntTooLarge", sign, MaxIntDigits+1, err)
			}
		}
		if err := Valid([]byte(sign + bad)); !errors.Is(err, ErrIntTooLarge) {
			t.Fatalf("Valid: got %v", err)
		}
		if _, err := StripNulls([]byte("[" + sign + bad + "]")); !errors.Is(err, ErrIntTooLarge) {
			t.Fatalf("StripNulls: got %v", err)
		}
	}
	var se *SyntaxError
	if _, err := Parse([]byte(bad)); errors.As(err, &se) {
		t.Error("ErrIntTooLarge must not be a SyntaxError")
	}
	// Nested inside containers, and only integer literals are limited.
	if _, err := Parse([]byte(`{"a":[` + bad + `]}`)); !errors.Is(err, ErrIntTooLarge) {
		t.Errorf("nested: got %v", err)
	}
	if _, err := Parse([]byte(bad + ".5")); err != nil {
		t.Errorf("float with long integer part: %v", err)
	}
	if v, err := Parse([]byte(bad + "e0")); err != nil || v != math.Inf(1) {
		t.Errorf("float with exponent: %v %v", v, err)
	}
	if v, err := Parse([]byte("1e400")); err != nil || v != math.Inf(1) {
		t.Errorf("1e400: %v %v", v, err)
	}
}

func TestParseHugeIntRejectedWithoutBigInt(t *testing.T) { // not parallel: AllocsPerRun
	huge := []byte(strings.Repeat("7", 10<<20))
	allocs := testing.AllocsPerRun(1, func() {
		if _, err := Parse(huge); !errors.Is(err, ErrIntTooLarge) {
			t.Fatalf("got %v", err)
		}
	})
	// big.Int conversion of 10 MB would allocate megabytes in many steps; rejection allocates nothing.
	if allocs > 4 {
		t.Errorf("allocs = %v, the digits must be counted before any conversion", allocs)
	}
}

func BenchmarkParseHugeInt(b *testing.B) {
	huge := []byte(strings.Repeat("7", 10<<20))
	b.SetBytes(int64(len(huge)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(huge); !errors.Is(err, ErrIntTooLarge) {
			b.Fatal(err)
		}
	}
}
