package jsonx

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

type item struct {
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tax   *float64 `json:"tax,omitempty"`
	Tags  []string `json:"tags"`
	Meta  *Object  `json:"meta,omitempty"`
}

func TestMarshal(t *testing.T) {
	t.Parallel()
	tax := 0.5
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"null", nil, `null`},
		{"compact map", map[string]any{"b": 1, "a": []int{1, 2}}, `{"a":[1,2],"b":1}`},
		{"no html escape", map[string]string{"k": "<a href=\"x\">&</a>"}, `{"k":"<a href=\"x\">&</a>"}`},
		{"non-ascii raw", "é日本😀", `"é日本😀"`},
		{"u2028 raw", "a\u2028b\u2029c", "\"a\u2028b\u2029c\""},
		{"escaped backslash u2028 stays", `a\u2028`, `"a\\u2028"`},
		{"escaped backslash then real 2028", "\\\u2028", "\"\\\\\u2028\""},
		{"short escapes", "\b\f\n\r\t\"\\", `"\b\f\n\r\t\"\\"`},
		{"control", "\x01\x1f", `"\u0001\u001f"`},
		{"del raw", "\x7f", "\"\x7f\""},
		{"struct", item{Name: "Foo", Price: 1.5, Tax: &tax, Tags: []string{}}, `{"name":"Foo","price":1.5,"tax":0.5,"tags":[]}`},
		// Typed Go values use encoding/json number formatting, not Python's: price 0 is
		// written "0" where Python's float would be "0.0" (see the Codec godoc).
		{"struct nil slice, go-style float", item{Name: "x"}, `{"name":"x","price":0,"tags":null}`},
		{"struct with Object", item{Meta: NewObject(Member{"z", 1}, Member{"a", 2.0})},
			`{"name":"","price":0,"tags":null,"meta":{"z":1,"a":2.0}}`},
		{"big int", int64(math.MaxInt64), `9223372036854775807`},
		{"float whole is go style (not Python 1.0)", 1.0, `1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Marshal(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestMarshalNonFinite(t *testing.T) {
	t.Parallel()
	for _, v := range []any{math.NaN(), math.Inf(1), math.Inf(-1), []float64{1, math.NaN()}, map[string]any{"a": math.Inf(1)}} {
		if b, err := Marshal(v); err == nil {
			t.Errorf("Marshal(%v) = %q, want error", v, b)
		}
	}
}

type failer struct{}

func (failer) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

func TestMarshalErrorDoesNotPoisonPool(t *testing.T) {
	t.Parallel()
	for range 5 {
		if _, err := Marshal(failer{}); err == nil {
			t.Fatal("want error")
		}
		got, err := Marshal(1)
		if err != nil || string(got) != "1" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
}

func TestAppendMarshal(t *testing.T) {
	t.Parallel()
	got, err := AppendMarshal([]byte("pre:"), map[string]int{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `pre:{"a":1}` {
		t.Errorf("got %q", got)
	}
	got, err = AppendMarshal([]byte("pre:"), math.NaN())
	if err == nil || string(got) != "pre:" {
		t.Errorf("got %q, %v; want dst unchanged and error", got, err)
	}
}

func TestMarshalResultIsOwned(t *testing.T) {
	t.Parallel()
	a, _ := Marshal("aaaa")
	b, _ := Marshal("bbbb")
	if string(a) != `"aaaa"` || string(b) != `"bbbb"` {
		t.Errorf("results alias pooled buffer: %q %q", a, b)
	}
}

func TestUnmarshal(t *testing.T) {
	t.Parallel()
	var it item
	if err := Unmarshal([]byte(`{"name":"a","price":2}`), &it); err != nil {
		t.Fatal(err)
	}
	if it.Name != "a" || it.Price != 2 {
		t.Errorf("got %+v", it)
	}
	if err := Unmarshal([]byte(`{`), &it); err == nil {
		t.Error("want error")
	}
}

func TestDefaultCodec(t *testing.T) {
	t.Parallel()
	c := Default()
	b, err := c.Marshal([]int{1})
	if err != nil || string(b) != "[1]" {
		t.Fatalf("got %q, %v", b, err)
	}
	b, err = c.AppendMarshal(nil, "<")
	if err != nil || string(b) != `"<"` {
		t.Fatalf("got %q, %v", b, err)
	}
	var n int
	if err := c.Unmarshal([]byte("5"), &n); err != nil || n != 5 {
		t.Fatalf("got %d, %v", n, err)
	}
}

func TestMarshalOmitNull(t *testing.T) {
	t.Parallel()
	type inner struct {
		A *int    `json:"a"`
		B *string `json:"b"`
	}
	type outer struct {
		X     *int           `json:"x"`
		In    inner          `json:"in"`
		List  []any          `json:"list"`
		Empty *inner         `json:"empty"`
		M     map[string]any `json:"m"`
	}
	one := 1
	got, err := MarshalOmitNull(outer{In: inner{A: &one}, List: []any{nil, 1, map[string]any{"k": nil}}, M: map[string]any{"n": nil, "v": "s"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"in":{"a":1},"list":[null,1,{}],"m":{"v":"s"}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := MarshalOmitNull(math.NaN()); err == nil {
		t.Error("want error for NaN")
	}
}

func TestStdMarshalerIsValidJSON(t *testing.T) {
	t.Parallel()
	b, err := Marshal(strings.Repeat("\u2028", 3))
	if err != nil || !json.Valid(b) {
		t.Fatalf("%q %v", b, err)
	}
}

func FuzzAppendString(f *testing.F) {
	for _, s := range []string{"", "a", "<&>", "\x00\x1f\"\\", "é  ", "\xff\xfe", "😀"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := AppendString(nil, s)
		var back string
		if err := json.Unmarshal(out, &back); err != nil {
			t.Fatalf("AppendString(%q) = %q is not valid JSON: %v", s, out, err)
		}
		if want := replaceInvalid(s); back != want {
			t.Fatalf("round trip: got %q want %q", back, want)
		}
		if got, err := Marshal(s); err != nil || (utf8Valid(s) && string(got) != string(out)) {
			t.Fatalf("Marshal(%q) = %q, %v; AppendString = %q", s, got, err, out)
		}
	})
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "") == s }

// replaceInvalid replaces every invalid byte with U+FFFD (range yields one per byte).
func replaceInvalid(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
	}
	return b.String()
}
