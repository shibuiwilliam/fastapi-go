package schema

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// DecodeJSON is an optimistic fast path: whatever it accepts, Decode of the parsed
// tree must accept with the same result, and whatever the tree path rejects it must
// refuse (so that the tree path reports the errors, unchanged). These tests check
// that equivalence on a corpus, with a fuzz test below, and that the fast path is
// really taken for the common shapes.

type fjAddress struct {
	Street string `json:"street" min_length:"1" max_length:"10"`
	City   string `json:"city"`
	Zip    string `json:"zip" pattern:"^\\d{5}$"`
}

type fjLine struct {
	SKU   string  `json:"sku" min_length:"1"`
	Qty   int     `json:"quantity" ge:"1" le:"1000"`
	Price float64 `json:"price" gt:"0"`
}

type fjOrder struct {
	Name    string    `json:"name" min_length:"1" max_length:"20"`
	Address fjAddress `json:"address"`
	Tags    []string  `json:"tags" default:"[]"`
	Lines   []fjLine  `json:"items" min_length:"1" max_length:"3"`
	Note    *string   `json:"note" default:"null"`
	Flag    bool      `json:"flag" default:"true"`
	Small   int8      `json:"small" default:"5"`
	Big     uint16    `json:"big" default:"0"`
	F32     float32   `json:"f32" default:"1.5"`
	Ptr     *fjLine   `json:"ptr"`
	Any     any       `json:"any" default:"null"`
}

type fjDefaults struct {
	A int `json:"a"`
	B int `json:"b" default:"2"`
}

type fjStrict struct {
	_ struct{} `extra:"forbid"`
	A int      `json:"a"`
}

type fjWhen struct {
	When time.Time `json:"when"`
	N    int       `json:"n"`
}

func fjDecoder[T any](t *testing.T) *Decoder {
	t.Helper()
	node, err := Compile(reflect.TypeFor[T]())
	if err != nil {
		t.Fatal(err)
	}
	dec, err := node.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	return dec
}

// fjCompare runs both paths on data and fails when they disagree. It reports
// whether the fast path accepted.
func fjCompare[T any](t *testing.T, dec *Decoder, data string) bool {
	t.Helper()
	var fast T
	took := dec.DecodeJSON(reflect.ValueOf(&fast).Elem(), []byte(data))
	tree, err := jsonx.ParseOrdered([]byte(data))
	if err != nil {
		if took {
			t.Errorf("%q: the fast path accepted a document the parser rejects (%v)", data, err)
		}
		return false
	}
	var slow T
	errs := dec.Decode(reflect.ValueOf(&slow).Elem(), tree, nil)
	if took {
		if len(errs) > 0 {
			t.Errorf("%q: the fast path accepted what the tree path rejects: %v", data, errs)
		} else if !reflect.DeepEqual(fast, slow) {
			t.Errorf("%q:\n fast %#v\n slow %#v", data, fast, slow)
		}
	} else {
		var zero T
		if !reflect.DeepEqual(fast, zero) {
			t.Errorf("%q: a refusal must leave the destination untouched, got %#v", data, fast)
		}
	}
	return took
}

const fjGood = `{"name":"Alice","address":{"street":"1 Main","city":"Springfield","zip":"12345"},"tags":["a","b"],` +
	`"items":[{"sku":"A-1","quantity":2,"price":19.99},{"sku":"B","quantity":1,"price":5}],"note":"hi","flag":false,"small":-3,"big":65535,"f32":2.5}`

func TestDecodeJSONTakenForCommonShapes(t *testing.T) {
	t.Parallel()
	dec := fjDecoder[fjOrder](t)
	for name, doc := range map[string]string{
		"full":              fjGood,
		"defaults":          `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1.5}]}`,
		"unknown keys":      `{"zzz":[1,{"a":null}],"name":"A","address":{"street":"s","city":"c","zip":"12345","extra":1},"items":[{"sku":"x","quantity":1,"price":1.5}]}`,
		"whitespace":        " {\n \"name\" : \"A\" ,\t\"address\":{\"street\":\"s\",\"city\":\"c\",\"zip\":\"12345\"},\"items\":[ {\"sku\":\"x\",\"quantity\":1,\"price\":1.5} ] }\n",
		"null pointer":      `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1}],"ptr":null,"note":null}`,
		"set pointer":       `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1}],"ptr":{"sku":"p","quantity":3,"price":2e1}}`,
		"escaped strings":   `{"name":"A\u00e9\n","address":{"street":"s","city":"c\"d","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1}]}`,
		"escaped key":       `{"na\u006de":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1}]}`,
		"int for float":     `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":7}]}`,
		"empty tags":        `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":7}],"tags":[]}`,
		"any member absent": `{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":7}]}`,
	} {
		if !fjCompare[fjOrder](t, dec, doc) {
			t.Errorf("%s: the fast path was not taken", name)
		}
	}
}

// Everything that is not exactly the declared type, or breaks a constraint, is left to
// the tree path, which says why.
func TestDecodeJSONRefuses(t *testing.T) {
	t.Parallel()
	dec := fjDecoder[fjOrder](t)
	good := func(repl ...string) string { return strings.NewReplacer(repl...).Replace(fjGood) }
	for name, doc := range map[string]string{
		"not json":              `{"name":`,
		"trailing garbage":      fjGood + ` x`,
		"not an object":         `[1,2]`,
		"null body":             `null`,
		"missing required":      `{"name":"A"}`,
		"missing nested":        `{"name":"A","address":{"street":"s"},"items":[{"sku":"x","quantity":1,"price":1}]}`,
		"string too short":      good(`"name":"Alice"`, `"name":""`),
		"string too long":       good(`"name":"Alice"`, `"name":"012345678901234567890"`),
		"pattern":               good(`"12345"`, `"1234"`),
		"int as string":         good(`"quantity":2`, `"quantity":"2"`),
		"float as int":          good(`"quantity":2`, `"quantity":2.0`),
		"float with fraction":   good(`"quantity":2`, `"quantity":2.5`),
		"bool as int":           good(`"quantity":2`, `"quantity":true`),
		"int below ge":          good(`"quantity":2`, `"quantity":0`),
		"int above le":          good(`"quantity":2`, `"quantity":1001`),
		"gt zero":               good(`"price":19.99`, `"price":0`),
		"int8 overflow":         good(`"small":-3`, `"small":128`),
		"uint negative":         good(`"big":65535`, `"big":-1`),
		"uint16 overflow":       good(`"big":65535`, `"big":65536`),
		"huge int":              good(`"big":65535`, `"big":18446744073709551616`),
		"string as float":       good(`"price":19.99`, `"price":"19.99"`),
		"bool as string":        good(`"city":"Springfield"`, `"city":true`),
		"null for a string":     good(`"city":"Springfield"`, `"city":null`),
		"null for a slice":      good(`"tags":["a","b"]`, `"tags":null`),
		"string for a bool":     good(`"flag":false`, `"flag":"false"`),
		"int for a bool":        good(`"flag":false`, `"flag":0`),
		"too many items":        good(`"items":[`, `"items":[{"sku":"z","quantity":1,"price":1},{"sku":"y","quantity":1,"price":1},`),
		"no items":              good(`"items":[{"sku":"A-1","quantity":2,"price":19.99},{"sku":"B","quantity":1,"price":5}]`, `"items":[]`),
		"duplicate key":         good(`"flag":false`, `"flag":false,"flag":true`),
		"duplicate nested key":  good(`"city":"Springfield"`, `"city":"a","city":"b"`),
		"float32 out of range":  good(`"f32":2.5`, `"f32":1e39`),
		"a value for any":       good(`"f32":2.5`, `"f32":2.5,"any":{"x":[1,2]}`),
		"object for a string":   good(`"city":"Springfield"`, `"city":{}`),
		"array for the address": good(`"address":{`, `"address":[{`),
	} {
		if fjCompare[fjOrder](t, dec, doc) {
			t.Errorf("%s: the fast path accepted %q", name, doc)
		}
	}
}

func TestDecodeJSONExtraForbidAndDefaults(t *testing.T) {
	t.Parallel()
	d := fjDecoder[fjStrict](t)
	if !fjCompare[fjStrict](t, d, `{"a":1}`) {
		t.Error("forbid: the fast path was not taken for a clean document")
	}
	if fjCompare[fjStrict](t, d, `{"a":1,"b":2}`) {
		t.Error("forbid: an unknown member must go to the tree path (extra_forbidden)")
	}
	d2 := fjDecoder[fjDefaults](t)
	for _, doc := range []string{`{"a":1}`, `{"a":1,"b":3}`, `{"b":3}`, `{}`} {
		fjCompare[fjDefaults](t, d2, doc)
	}
}

// A type with a member the fast path does not read still decodes correctly: the
// member's presence refuses, its absence does not.
func TestDecodeJSONUnsupportedMember(t *testing.T) {
	t.Parallel()
	d := fjDecoder[fjWhen](t)
	if fjCompare[fjWhen](t, d, `{"when":"2024-01-02T03:04:05Z","n":1}`) {
		t.Error("a time.Time member is not read by the fast path")
	}
	fjCompare[fjWhen](t, d, `{"n":1}`)
}

// Top-level shapes other than a struct.
func TestDecodeJSONTopLevel(t *testing.T) {
	t.Parallel()
	ds := fjDecoder[[]fjLine](t)
	if !fjCompare[[]fjLine](t, ds, `[{"sku":"a","quantity":1,"price":1},{"sku":"b","quantity":2,"price":2.5}]`) {
		t.Error("slice of structs: not taken")
	}
	fjCompare[[]fjLine](t, ds, `[]`)
	fjCompare[[]fjLine](t, ds, `[{"sku":"a"}]`)
	dp := fjDecoder[*fjLine](t)
	fjCompare[*fjLine](t, dp, `null`)
	if !fjCompare[*fjLine](t, dp, `{"sku":"a","quantity":1,"price":1}`) {
		t.Error("pointer to struct: not taken")
	}
	di := fjDecoder[int](t)
	if !fjCompare[int](t, di, ` 42 `) {
		t.Error("int: not taken")
	}
	fjCompare[int](t, di, `"42"`)
	dstr := fjDecoder[string](t)
	if !fjCompare[string](t, dstr, `"x"`) {
		t.Error("string: not taken")
	}
}

// A refusal leaves the destination as it was. A destination that is not zero is
// refused: the tree path leaves the members that the document does not set as they
// were, which the fast path does not do.
func TestDecodeJSONUntouchedOnRefusal(t *testing.T) {
	t.Parallel()
	dec := fjDecoder[fjOrder](t)
	dst := fjOrder{Name: "keep", Tags: []string{"x"}}
	before := dst
	for _, doc := range []string{`{"name":"A","address":{"street":"s","city":"c","zip":"nope"}}`, fjGood} {
		if dec.DecodeJSON(reflect.ValueOf(&dst).Elem(), []byte(doc)) {
			t.Fatalf("accepted %q", doc)
		}
		if !reflect.DeepEqual(dst, before) {
			t.Errorf("dst changed: %#v", dst)
		}
	}
	var zero fjOrder
	if !dec.DecodeJSON(reflect.ValueOf(&zero).Elem(), []byte(fjGood)) {
		t.Error("a zero destination is decoded")
	}
}

func FuzzDecodeJSONMatchesDecode(f *testing.F) {
	f.Add([]byte(fjGood))
	f.Add([]byte(`{"name":"A","address":{"street":"s","city":"c","zip":"12345"},"items":[{"sku":"x","quantity":1,"price":1.5}]}`))
	f.Add([]byte(`{"name":"A","name":"B"}`))
	f.Add([]byte(`{"items":[{}]}`))
	f.Add([]byte(`[1]`))
	node, err := Compile(reflect.TypeFor[fjOrder]())
	if err != nil {
		f.Fatal(err)
	}
	dec, err := node.Decoder()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var fast fjOrder
		took := dec.DecodeJSON(reflect.ValueOf(&fast).Elem(), data)
		tree, err := jsonx.ParseOrdered(data)
		if err != nil {
			if took {
				t.Fatalf("accepted %q which the parser rejects: %v", data, err)
			}
			return
		}
		if !took {
			return
		}
		var slow fjOrder
		if errs := dec.Decode(reflect.ValueOf(&slow).Elem(), tree, nil); len(errs) > 0 {
			t.Fatalf("accepted %q which the tree path rejects: %v", data, errs)
		}
		if !reflect.DeepEqual(fast, slow) {
			t.Fatalf("%q:\n fast %#v\n slow %#v", data, fast, slow)
		}
	})
}

// TypeAdapter.ValidateJSON uses the fast path and returns what the tree path returns.
func TestValidateJSONUsesTheFastPath(t *testing.T) {
	t.Parallel()
	a, err := NewTypeAdapter[fjOrder]()
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.ValidateJSON([]byte(fjGood))
	if err != nil {
		t.Fatal(err)
	}
	tree, _ := jsonx.ParseOrdered([]byte(fjGood))
	want, err := a.Validate(tree)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ValidateJSON = %#v, %v; Validate of the tree = %#v", got, err, want)
	}
	// An error is the tree path's.
	if _, err := a.ValidateJSON([]byte(strings.Replace(fjGood, `"12345"`, `"1"`, 1))); err == nil || !strings.Contains(err.Error(), "string_pattern_mismatch") {
		t.Errorf("err = %v", err)
	}
	if _, err := a.ValidateJSON([]byte(`{`)); err == nil || !strings.Contains(err.Error(), "json_invalid") {
		t.Errorf("err = %v", err)
	}
}
