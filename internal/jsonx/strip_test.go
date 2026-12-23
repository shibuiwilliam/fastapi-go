package jsonx

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestStripNulls(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{`null`, `null`},
		{`{}`, `{}`},
		{`[]`, `[]`},
		{`{"a":null}`, `{}`},
		{`{"a":null,"b":1}`, `{"b":1}`},
		{`{"a":1,"b":null,"c":2}`, `{"a":1,"c":2}`},
		{`{"a":1,"b":null}`, `{"a":1}`},
		{`{"a":null,"b":null}`, `{}`},
		{`[null,1,null]`, `[null,1,null]`},
		{`{"b":[null,{"c":null,"d":1}],"e":{},"f":{"g":null}}`, `{"b":[null,{"d":1}],"e":{},"f":{}}`},
		{" { \"a\" : null ,\n \"b\" : [ 1 , 2 ] , \"c\" : \"null\" } ", `{"b":[1,2],"c":"null"}`},
		{`{"s":"a\"b\\u2028\u00e9 é","n":-1.50e+3}`, `{"s":"a\"b\\u2028\u00e9 é","n":-1.50e+3}`},
		// Duplicate keys: Python dict semantics (first position, last value).
		{`{"a":1,"a":null}`, `{}`},
		{`{"a":null,"a":1}`, `{"a":1}`},
		{`{"a":1,"b":2,"a":3}`, `{"a":3,"b":2}`},
		{`{"a":1,"b":null,"a":3,"b":4,"c":null}`, `{"a":3,"b":4}`},
		{`{"a":1,"\u0061":2}`, `{"a":2}`},
		{`{"\u0061":null,"a":null,"b":1}`, `{"b":1}`},
		{`{"x":{"k":1,"k":null,"j":null},"y":[{"q":1,"q":2}],"x":{"z":5,"z":null}}`, `{"x":{},"y":[{"q":2}]}`},
		{`{"default":null,"x":{"default":null,"type":"string"}}`, `{"x":{"type":"string"}}`},
	}
	for _, tt := range tests {
		got, err := StripNulls([]byte(tt.in))
		if err != nil {
			t.Fatalf("StripNulls(%q): %v", tt.in, err)
		}
		if string(got) != tt.want {
			t.Errorf("StripNulls(%q)\n got  %s\n want %s", tt.in, got, tt.want)
		}
	}
}

func TestStripNullsErrors(t *testing.T) {
	t.Parallel()
	for _, in := range []string{``, `{"a":null,}`, `{"a":nul}`, `[1,]`, `{"a":1} x`, "\xff"} {
		if got, err := StripNulls([]byte(in)); err == nil {
			t.Errorf("StripNulls(%q) = %q, want error", in, got)
		}
	}
	_, err := StripNulls([]byte(`{"a":null,"b" 1}`))
	var se *SyntaxError
	if !errors.As(err, &se) || se.Msg != "Expecting ':' delimiter" || se.Pos != 14 {
		t.Errorf("got %v", err)
	}
}

func TestStripNullsDoesNotAliasInput(t *testing.T) {
	t.Parallel()
	in := []byte(`{"a":1}`)
	out, err := StripNulls(in)
	if err != nil {
		t.Fatal(err)
	}
	out[0] = 'X'
	if in[0] != '{' {
		t.Error("output aliases input")
	}
}

func FuzzStripNulls(f *testing.F) {
	for _, s := range []string{`{"a":null}`, `[null,{"b":null,"c":[null]}]`, `{"a":1,"b":null,"c":{"d":null}}`, `"x"`,
		`{"a":1,"a":null}`, `{"a":null,"a":1}`, `{"a":1,"b":2,"a":3}`, `{"\u0061":1,"a":null}`, `{"o":{"k":null,"k":1},"o":{"k":1,"k":null}}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		out, err := StripNulls(data)
		v, perr := ParseOrdered(data)
		if (err == nil) != (perr == nil) {
			t.Fatalf("StripNulls err=%v, Parse err=%v", err, perr)
		}
		if err != nil {
			return
		}
		got, err := ParseOrdered(out)
		if err != nil {
			t.Fatalf("output %q is not valid: %v", out, err)
		}
		if !reflect.DeepEqual(normalize(got), normalize(refStrip(v))) {
			t.Fatalf("mismatch for %q -> %q", data, out)
		}
	})
}

// refStrip is the tree-level reference of FastAPI's jsonable_encoder(exclude_none=True):
// None-valued dict members are dropped, list items are kept.
func refStrip(v any) any {
	switch x := v.(type) {
	case *Object:
		o := NewObject()
		for k, e := range x.All() {
			if e != nil {
				o.Set(k, refStrip(e))
			}
		}
		return o
	case []any:
		r := make([]any, len(x))
		for i, e := range x {
			r[i] = refStrip(e)
		}
		return r
	}
	return v
}

func TestStripNullsDuplicateKeysLarge(t *testing.T) {
	t.Parallel()
	// More members than dupScanLimit exercises the map-based detection.
	var in, want strings.Builder
	in.WriteString("{")
	want.WriteString("{")
	for i := range 50 {
		fmt.Fprintf(&in, `"k%d":%d,`, i, i)
		fmt.Fprintf(&want, `"k%d":%d,`, i, i+1000)
	}
	for i := range 50 {
		fmt.Fprintf(&in, `"k%d":%d,`, i, i+1000)
	}
	in.WriteString(`"z":null}`)
	want.WriteString(`"z":null}`)
	got, err := StripNulls([]byte(in.String()))
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Replace(want.String(), `,"z":null}`, "}", 1)
	if string(got) != w {
		t.Errorf("got  %s\nwant %s", got, w)
	}
}
