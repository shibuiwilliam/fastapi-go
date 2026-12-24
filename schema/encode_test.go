package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustDump(t testing.TB, v any, opts ...DumpOption) string {
	t.Helper()
	b, err := DumpJSON(v, opts...)
	if err != nil {
		t.Fatalf("DumpJSON(%#v): %v", v, err)
	}
	return string(b)
}

func mustDumpJSONable(t testing.TB, v any, opts ...DumpOption) string {
	t.Helper()
	b, err := DumpJSONable(v, opts...)
	if err != nil {
		t.Fatalf("DumpJSONable(%#v): %v", v, err)
	}
	return string(b)
}

// zeroPointTwo keeps 0.1 + 0.2 from being folded into the exact constant 0.3.
var zeroPointTwo = 0.2

func TestEncodeFloatFormat(t *testing.T) {
	t.Parallel()
	// pydantic-core writes 1e-6 and 1e-7 in exponent form without padding and keeps
	// 0.00001 positional; Python repr (json.dumps) pads the exponent and switches at
	// 1e-4. Both write 1.0 for an integral float and 1e+16 from 1e16 on.
	tests := []struct {
		f      float64
		model  string
		python string
	}{
		{1, "1.0", "1.0"},
		{0, "0.0", "0.0"},
		{math.Copysign(0, -1), "-0.0", "-0.0"},
		{0.5, "0.5", "0.5"},
		{100, "100.0", "100.0"},
		{1e15, "1000000000000000.0", "1000000000000000.0"},
		{1e16, "1e+16", "1e+16"},
		{1.5e16, "1.5e+16", "1.5e+16"},
		{1e100, "1e+100", "1e+100"},
		{0.0001, "0.0001", "0.0001"},
		{0.00001, "0.00001", "1e-05"},
		{1.5e-5, "0.000015", "1.5e-05"},
		{9.5e-5, "0.000095", "9.5e-05"},
		{1e-6, "1e-6", "1e-06"},
		{1.2345e-6, "1.2345e-6", "1.2345e-06"},
		{1e-10, "1e-10", "1e-10"},
		{5e-324, "5e-324", "5e-324"},
		{-1.5, "-1.5", "-1.5"},
		{-1e-6, "-1e-6", "-1e-06"},
		{float64(0.1) + zeroPointTwo, "0.30000000000000004", "0.30000000000000004"},
		{math.MaxFloat64, "1.7976931348623157e+308", "1.7976931348623157e+308"},
	}
	for _, tt := range tests {
		if got := mustDump(t, tt.f); got != tt.model {
			t.Errorf("DumpJSON(%v) = %s, want %s", tt.f, got, tt.model)
		}
		if got := mustDump(t, tt.f, PythonFloats()); got != tt.python {
			t.Errorf("DumpJSON(%v, PythonFloats) = %s, want %s", tt.f, got, tt.python)
		}
		if got := mustDumpJSONable(t, tt.f); got != tt.python {
			t.Errorf("DumpJSONable(%v) = %s, want %s", tt.f, got, tt.python)
		}
	}
	// float32 uses the shortest representation that round-trips as a float32.
	if got := mustDump(t, float32(0.1)); got != "0.1" {
		t.Errorf("float32(0.1) = %s", got)
	}
	if got := mustDump(t, float32(1e-7)); got != "1e-7" {
		t.Errorf("float32(1e-7) = %s", got)
	}
	if got := mustDump(t, []float32{3.4028235e38, 16777216}); got != "[3.4028235e+38,16777216.0]" {
		t.Errorf("float32 slice = %s", got)
	}
}

func TestEncodeNonFinite(t *testing.T) {
	t.Parallel()
	// dump_json (ser_json_inf_nan="null") writes null; a response class rendering
	// with json.dumps(allow_nan=False) fails.
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := mustDump(t, []float64{f}); got != "[null]" {
			t.Errorf("DumpJSON(%v) = %s", f, got)
		}
		if _, err := DumpJSON([]float64{f}, PythonFloats()); err == nil {
			t.Errorf("DumpJSON(%v, PythonFloats) succeeded", f)
		}
		if _, err := DumpJSONable([]float64{f}); err == nil {
			t.Errorf("DumpJSONable(%v) succeeded", f)
		}
	}
}

type kStr struct {
	M map[string]int `json:"m"`
}

type tText string

func (t tText) MarshalText() ([]byte, error) { return []byte("T:" + string(t)), nil }

func TestEncodeMapKeyOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"strings are sorted bytewise", map[string]int{"b": 1, "B": 2, "a": 3, "é": 4, "": 5}, `{"":5,"B":2,"a":3,"b":1,"é":4}`},
		{"ints are sorted numerically", map[int]string{10: "j", 2: "b", -5: "n", 1: "a"}, `{"-5":"n","1":"a","2":"b","10":"j"}`},
		{"uints", map[uint8]int{200: 1, 3: 2, 17: 3}, `{"3":2,"17":3,"200":1}`},
		{"floats", map[float64]int{1.5: 1, 1: 2, 1e16: 3, -2: 4}, `{"-2.0":4,"1.0":2,"1.5":1,"1e+16":3}`},
		{"bools", map[bool]int{true: 1, false: 2}, `{"false":2,"true":1}`},
		{"text marshaler keys by rendered text", map[tText]int{"b": 1, "a": 2}, `{"T:a":2,"T:b":1}`},
		{"nested", kStr{M: map[string]int{"z": 1, "y": 2}}, `{"m":{"y":2,"z":1}}`},
		{"any map", map[string]any{"b": []any{map[string]any{"d": 1, "c": 2}}, "a": nil}, `{"a":null,"b":[{"c":2,"d":1}]}`},
		{"nil map", map[string]int(nil), `{}`},
		{"empty map", map[string]int{}, `{}`},
	}
	for _, tt := range tests {
		if got := mustDump(t, tt.v); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
	// A larger map exercises the reorder path and the output is stable.
	big := map[string]int{}
	for i := range 200 {
		big[fmt.Sprintf("k%03d", (i*37)%200)] = i
	}
	a, b := mustDump(t, big), mustDump(t, big)
	if a != b {
		t.Error("the output of a map is not deterministic")
	}
	order := jsonKeyOrder(t, a)
	if len(order) != 200 {
		t.Fatalf("got %d keys", len(order))
	}
	for i := 1; i < len(order); i++ {
		if order[i-1] >= order[i] {
			t.Fatalf("keys not sorted at %d: %s >= %s", i, order[i-1], order[i])
		}
	}
}

// jsonKeyOrder returns the keys of the top-level object in document order.
func jsonKeyOrder(t testing.TB, s string) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %v %v", tok, err)
	}
	var order []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		order = append(order, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return order
}

type omits struct {
	A string          `json:"a,omitempty"`
	B int             `json:"b,omitempty"`
	C *int            `json:"c,omitempty"`
	D []int           `json:"d,omitempty"`
	E map[string]int  `json:"e,omitempty"`
	F bool            `json:"f,omitempty"`
	G float64         `json:"g,omitempty"`
	H any             `json:"h,omitempty"`
	I time.Time       `json:"i,omitzero"`
	J Opt[int]        `json:"j,omitzero"`
	K struct{ X int } `json:"k,omitzero"`
	L int             `json:"l,omitzero"`
	M string          `json:"-"`
	n int
	O int `json:"o"`
}

func TestEncodeOmitOptions(t *testing.T) {
	t.Parallel()
	if got := mustDump(t, omits{M: "hidden", n: 1}); got != `{"o":0}` {
		t.Errorf("all omitted: %s", got)
	}
	zero := 0
	full := omits{A: "x", B: 1, C: &zero, D: []int{0}, E: map[string]int{"k": 0}, F: true, G: 0.5, H: 0,
		I: time.Unix(1, 0).UTC(), J: Some(0), K: struct{ X int }{1}, L: 2}
	want := `{"a":"x","b":1,"c":0,"d":[0],"e":{"k":0},"f":true,"g":0.5,"h":0,` +
		`"i":"1970-01-01T00:00:01Z","j":0,"k":{"x":1},"l":2,"o":0}`
	if got := mustDump(t, full); got != want {
		t.Errorf("full:\n got %s\nwant %s", got, want)
	}
	// omitempty keeps an empty-but-present pointer target and zero-length arrays are empty.
	type arr struct {
		A [0]int `json:"a,omitempty"`
		B [1]int `json:"b,omitempty"`
	}
	if got := mustDump(t, arr{}); got != `{"b":[0]}` {
		t.Errorf("arrays: %s", got)
	}
}

type quoted struct {
	I int     `json:"i,string"`
	U uint8   `json:"u,string"`
	F float64 `json:"f,string"`
	B bool    `json:"b,string"`
	S string  `json:"s,string"`
	P []int   `json:"p,string"` //nolint:staticcheck // the option is ignored for a slice, as in encoding/json
}

func TestEncodeStringOption(t *testing.T) {
	t.Parallel()
	got := mustDump(t, quoted{I: -3, U: 7, F: 1.5, B: true, S: "x", P: []int{1}})
	want := `{"i":"-3","u":"7","f":"1.5","b":"true","s":"\"x\"","p":[1]}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// EncBase is exported: an embedded pointer needs an exported type name.
type EncBase struct {
	ID      int    `json:"id"`
	Created string `json:"created"`
}

type encEmbedPtr struct {
	*EncBase
	Own int `json:"own"`
}

type shadow struct {
	gBase
	ID string `json:"id"`
}

func TestEncodeEmbedded(t *testing.T) {
	t.Parallel()
	if got := mustDump(t, encEmbedPtr{Own: 1}); got != `{"own":1}` {
		t.Errorf("nil embedded pointer: %s", got)
	}
	if got := mustDump(t, encEmbedPtr{EncBase: &EncBase{ID: 2, Created: "c"}, Own: 1}); got != `{"id":2,"created":"c","own":1}` {
		t.Errorf("embedded pointer: %s", got)
	}
	if got := mustDump(t, shadow{gBase{1, "c"}, "outer"}); got != `{"created":"c","id":"outer"}` {
		t.Errorf("shadowed field: %s", got)
	}
}

type nilKinds struct {
	S  []string       `json:"s"`
	M  map[string]int `json:"m"`
	P  *int           `json:"p"`
	B  []byte         `json:"b"`
	A  any            `json:"a"`
	PS *[]string      `json:"ps"`
}

func TestEncodeNilContainers(t *testing.T) {
	t.Parallel()
	// A nil slice or map is an empty list or object, not null: the Go type is
	// list[T] / dict[K, V], which pydantic cannot hold as None. Pointers and any
	// are the nullable types.
	if got := mustDump(t, nilKinds{}); got != `{"s":[],"m":{},"p":null,"b":"","a":null,"ps":null}` {
		t.Errorf("got %s", got)
	}
	if got := mustDump(t, []string(nil)); got != `[]` {
		t.Errorf("nil slice top level: %s", got)
	}
	var np *nilKinds
	if got := mustDump(t, np); got != `null` {
		t.Errorf("nil pointer top level: %s", got)
	}
	if got := mustDump(t, nil); got != `null` {
		t.Errorf("nil: %s", got)
	}
}

type jm struct{ N int }

func (j jm) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf("{ \"n\" : %d }", j.N)), nil }

type jmPtr struct{ N int }

func (j *jmPtr) MarshalJSON() ([]byte, error) { return []byte(fmt.Sprintf(`["p",%d]`, j.N)), nil }

type bothMarshal string

func (b bothMarshal) MarshalJSON() ([]byte, error) { return []byte(`"json"`), nil }
func (b bothMarshal) MarshalText() ([]byte, error) { return []byte("text"), nil }

type failMarshal struct{}

func (failMarshal) MarshalJSON() ([]byte, error) { return nil, errors.New("boom") }

type badMarshal struct{}

func (badMarshal) MarshalJSON() ([]byte, error) { return []byte(`{"a":`), nil }

type levelText int

func (l levelText) MarshalText() ([]byte, error) { return []byte(fmt.Sprintf("level-%d", int(l))), nil }

type withMarshalers struct {
	J  jm              `json:"j"`
	P  jmPtr           `json:"p"`
	PP *jmPtr          `json:"pp"`
	B  bothMarshal     `json:"b"`
	L  levelText       `json:"l"`
	R  json.RawMessage `json:"r"`
	N  json.Number     `json:"n"`
	E  json.RawMessage `json:"e"`
}

func TestEncodeMarshalers(t *testing.T) {
	t.Parallel()
	v := withMarshalers{J: jm{1}, P: jmPtr{2}, PP: &jmPtr{3}, B: "x", L: 4,
		R: json.RawMessage(` {"a" : [1, 2.50]} `), N: "12.50"}
	// json.Marshaler output is compacted; a pointer-receiver method is used even
	// for a value inside an addressable struct; MarshalJSON wins over MarshalText;
	// a nil RawMessage is null.
	want := `{"j":{"n":1},"p":["p",2],"pp":["p",3],"b":"json","l":"level-4","r":{"a":[1,2.50]},"n":12.50,"e":null}`
	if got := mustDump(t, v); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if got := mustDump(t, &v); got != want {
		t.Errorf("pointer:\n got %s\nwant %s", got, want)
	}
	if got := mustDumpJSONable(t, v); got != want {
		t.Errorf("jsonable:\n got %s\nwant %s", got, want)
	}
	if got := mustDump(t, []any{jm{5}, &jmPtr{6}, jmPtr{7}}); got != `[{"n":5},["p",6],["p",7]]` {
		t.Errorf("in any: %s", got)
	}

	_, err := DumpJSON(struct {
		F failMarshal `json:"f"`
	}{})
	var se *SerializationError
	if !errors.As(err, &se) || !reflect.DeepEqual(se.Loc, Loc{"f"}) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("failing marshaler: %v (%#v)", err, se)
	}
	if _, err := DumpJSON(badMarshal{}); err == nil {
		t.Error("a marshaler returning invalid JSON must be an error")
	}
	if _, err := DumpJSON(struct{ N json.Number }{"1e"}); err == nil {
		t.Error("an invalid json.Number must be an error")
	}
}

func TestEncodeOptJSON(t *testing.T) {
	t.Parallel()
	// Opt.MarshalJSON: unset and null are null, a value is its JSON.
	for _, tt := range []struct {
		v    any
		want string
	}{
		{Opt[int]{}, `null`},
		{Null[int](), `null`},
		{Some(0), `0`},
		{Some("x"), `"x"`},
		{Some([]int{1, 2}), `[1,2]`},
		{struct {
			A Opt[int] `json:"a"`
		}{Some(3)}, `{"a":3}`},
		{struct {
			A Opt[int] `json:"a,omitzero"`
		}{}, `{}`},
	} {
		b, err := json.Marshal(tt.v)
		if err != nil || string(b) != tt.want {
			t.Errorf("json.Marshal(%#v) = %s, %v; want %s", tt.v, b, err, tt.want)
		}
	}
}

type optModel struct {
	A Opt[int]      `json:"a"`
	B Opt[string]   `json:"b"`
	C Opt[gItem]    `json:"c"`
	D Opt[*int]     `json:"d"`
	E Opt[[]int]    `json:"e"`
	F Opt[Opt[int]] `json:"f"`
}

func TestEncodeOptStates(t *testing.T) {
	t.Parallel()
	m := optModel{A: Some(1), B: Null[string](), C: Some(gItem{"n", 1, nil})}
	if got := mustDump(t, m); got != `{"a":1,"b":null,"c":{"name":"n","price":1.0,"tags":[]},"d":null,"e":null,"f":null}` {
		t.Errorf("states: %s", got)
	}
	if got := mustDump(t, m, ExcludeUnset(true)); got != `{"a":1,"b":null,"c":{"name":"n","price":1.0,"tags":[]}}` {
		t.Errorf("exclude_unset: %s", got)
	}
	if got := mustDump(t, m, ExcludeNone(true)); got != `{"a":1,"c":{"name":"n","price":1.0,"tags":[]}}` {
		t.Errorf("exclude_none: %s", got)
	}
	if got := mustDump(t, m, ExcludeDefaults(true)); got != `{"a":1,"c":{"name":"n","price":1.0}}` {
		t.Errorf("exclude_defaults: %s", got)
	}
	// An Opt at the top level or in a list is null when unset.
	if got := mustDump(t, []Opt[int]{{}, Some(2), Null[int]()}); got != `[null,2,null]` {
		t.Errorf("list: %s", got)
	}
	d := 4
	if got := mustDump(t, optModel{D: Some(&d), E: Some([]int(nil))}, ExcludeUnset(true)); got != `{"d":4,"e":[]}` {
		t.Errorf("nested: %s", got)
	}
}

func TestEncodeByAlias(t *testing.T) {
	t.Parallel()
	a := gAlias{"bob", 3, "t"}
	if got := mustDump(t, a); got != `{"userName":"bob","age":3,"no_tag":"t"}` {
		t.Errorf("by alias: %s", got)
	}
	if got := mustDump(t, a, ByAlias(false)); got != `{"user_name":"bob","age":3,"no_tag":"t"}` {
		t.Errorf("by name: %s", got)
	}
	// include / exclude paths use the output names.
	if got := mustDump(t, a, ByAlias(false), Exclude("user_name")); got != `{"age":3,"no_tag":"t"}` {
		t.Errorf("exclude by name: %s", got)
	}
	if got := mustDump(t, a, Exclude("userName")); got != `{"age":3,"no_tag":"t"}` {
		t.Errorf("exclude by alias: %s", got)
	}
}

func TestEncodeIncludeExcludePaths(t *testing.T) {
	t.Parallel()
	o := gOrder{
		ID:    1,
		Items: []gItem{{"a", 1, []string{"x"}}, {"b", 2, nil}},
		Main:  gItem{"m", 3, nil},
		Meta:  map[string]gItem{"k": {"k", 4, nil}},
	}
	tests := []struct {
		name string
		opts []DumpOption
		want string
	}{
		{"no paths is a no-op", []DumpOption{Include(), Exclude()}, mustDump(t, o)},
		{"__all__ is the element wildcard", []DumpOption{Include("items.__all__.name")}, `{"items":[{"name":"a"},{"name":"b"}]}`},
		{"index and wildcard merge", []DumpOption{Include("items.0.name", "items.*.price")},
			`{"items":[{"name":"a","price":1.0},{"price":2.0}]}`},
		{"whole value and nested path", []DumpOption{Include("main", "main.name")}, `{"main":{"name":"m","price":3.0,"tags":[]}}`},
		{"exclude a leaf wins over nested", []DumpOption{Exclude("main", "main.name"), Include("id", "main")}, `{"id":1}`},
		{"exclude by index", []DumpOption{Include("items"), Exclude("items.0")}, `{"items":[{"name":"b","price":2.0,"tags":[]}]}`},
		{"map key", []DumpOption{Include("meta.k.name")}, `{"meta":{"k":{"name":"k"}}}`},
		{"unknown path matches nothing", []DumpOption{Exclude("nope.deeper")}, mustDump(t, o)},
		{"repeated options accumulate", []DumpOption{Include("id"), Include("note")}, `{"id":1,"note":null}`},
	}
	for _, tt := range tests {
		if got := mustDump(t, o, tt.opts...); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}
	// jsonable_encoder applies include / exclude to the first level of a dict and
	// to each item of a list; only a model gets the nested paths.
	m := map[string]any{"a": map[string]any{"b": 1, "c": 2}, "d": 3}
	if got := mustDumpJSONable(t, m, Include("a.b")); got != `{"a":{"b":1,"c":2}}` {
		t.Errorf("jsonable dict include: %s", got)
	}
	if got := mustDumpJSONable(t, m, Exclude("a.b")); got != `{"d":3}` {
		t.Errorf("jsonable dict exclude: %s", got)
	}
	if got := mustDumpJSONable(t, []map[string]int{{"a": 1, "b": 2}}, Exclude("a")); got != `[{"b":2}]` {
		t.Errorf("jsonable list of dict: %s", got)
	}
}

func TestEncodeSQLAlchemySafe(t *testing.T) {
	t.Parallel()
	// jsonable_encoder drops dict keys that start with "_sa"; dump_json does not.
	m := map[string]int{"_sa_x": 1, "ok": 2}
	if got := mustDumpJSONable(t, m); got != `{"ok":2}` {
		t.Errorf("jsonable: %s", got)
	}
	if got := mustDump(t, m); got != `{"_sa_x":1,"ok":2}` {
		t.Errorf("dump: %s", got)
	}
}

type cyc struct {
	Next *cyc `json:"next"`
	V    int  `json:"v"`
}

func TestEncodeCircularReference(t *testing.T) {
	t.Parallel()
	a := &cyc{V: 1}
	a.Next = a
	_, err := DumpJSON(a)
	var se *SerializationError
	if !errors.As(err, &se) || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("want a circular reference SerializationError, got %v", err)
	}
	// The location is kept short: the outermost and innermost few elements.
	if len(se.Loc) != 7 || se.Loc[3] != "..." || se.Loc[0] != "next" {
		t.Errorf("want a bounded location, got %v", se.Loc)
	}
	if len(err.Error()) > 200 {
		t.Errorf("the message grows with the depth: %d bytes", len(err.Error()))
	}
	// A slice of any holding itself.
	l := []any{nil}
	l[0] = l
	if _, err := DumpJSON(l); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Errorf("self-referencing slice: %v", err)
	}
	// A deep but finite chain is fine.
	var head *cyc
	for i := range 200 {
		head = &cyc{Next: head, V: i}
	}
	if _, err := DumpJSON(head); err != nil {
		t.Errorf("deep chain: %v", err)
	}
	// The error must not leave the encoder state broken for the next call.
	if got := mustDump(t, cyc{V: 3}); got != `{"next":null,"v":3}` {
		t.Errorf("after error: %s", got)
	}
}

func TestEncodeErrorLocation(t *testing.T) {
	t.Parallel()
	v := struct {
		Items []gBytes `json:"items"`
	}{[]gBytes{{[]byte("ok")}, {[]byte{0xff}}}}
	_, err := DumpJSON(v)
	var se *SerializationError
	if !errors.As(err, &se) {
		t.Fatalf("want *SerializationError, got %T %v", err, err)
	}
	if want := (Loc{"items", 1, "b"}); !reflect.DeepEqual(se.Loc, want) {
		t.Errorf("loc = %v, want %v", se.Loc, want)
	}
	if !strings.Contains(err.Error(), "invalid utf-8") {
		t.Errorf("message: %v", err)
	}
	// A map value reports the key.
	_, err = DumpJSON(map[string][]float64{"k": {1, math.NaN()}}, PythonFloats())
	if !errors.As(err, &se) || !reflect.DeepEqual(se.Loc, Loc{"k", 1}) {
		t.Errorf("map loc: %v / %v", err, se)
	}
	// On error nothing is appended.
	dst := []byte("prefix")
	out, err := AppendJSON(dst, v)
	if err == nil || string(out) != "prefix" {
		t.Errorf("AppendJSON on error returned %q, %v", out, err)
	}
}

func TestEncodeTimeEdges(t *testing.T) {
	t.Parallel()
	// Nanoseconds are cut to the microseconds Python's datetime holds.
	ts := time.Date(2020, 1, 2, 3, 4, 5, 123456789, time.UTC)
	if got := mustDump(t, ts); got != `"2020-01-02T03:04:05.123456Z"` {
		t.Errorf("truncation: %s", got)
	}
	// An offset with seconds: pydantic cuts them, isoformat() keeps them.
	odd := time.Date(2020, 1, 2, 3, 4, 5, 0, time.FixedZone("", 5*3600+30*60+15))
	if got := mustDump(t, odd); got != `"2020-01-02T03:04:05+05:30"` {
		t.Errorf("model: %s", got)
	}
	if got := mustDumpJSONable(t, []time.Time{odd}); got != `["2020-01-02T03:04:05+05:30:15"]` {
		t.Errorf("jsonable: %s", got)
	}
	// A negative offset.
	neg := time.Date(2020, 1, 2, 3, 4, 5, 0, time.FixedZone("", -(8*3600+45*60)))
	if got := mustDump(t, neg); got != `"2020-01-02T03:04:05-08:45"` {
		t.Errorf("negative offset: %s", got)
	}
	// Years Python's datetime cannot hold are errors.
	for _, y := range []int{0, 10000, -5} {
		if _, err := DumpJSON(time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
			t.Errorf("year %d should not be serializable", y)
		}
	}
	// The zero time.Time is year 1.
	if got := mustDump(t, time.Time{}); got != `"0001-01-01T00:00:00Z"` {
		t.Errorf("zero time: %s", got)
	}
}

func TestEncodeDurationEdges(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		d     time.Duration
		iso   string
		float string
	}{
		{math.MinInt64, "-P292Y", ""},
		{math.MaxInt64, "P292Y", ""},
		{999 * time.Nanosecond, "PT0S", "0.0"},
		{-999 * time.Nanosecond, "PT0S", "0.0"},
		{1001 * time.Nanosecond, "PT0.000001S", "1e-06"},
	} {
		got := mustDump(t, tt.d)
		if tt.iso != "" && !strings.HasPrefix(got, `"`+tt.iso[:len(tt.iso)-1]) {
			t.Errorf("DumpJSON(%d) = %s, want prefix %s", tt.d, got, tt.iso)
		}
		if tt.float != "" {
			if got := mustDumpJSONable(t, tt.d); got != tt.float {
				t.Errorf("DumpJSONable(%d) = %s, want %s", tt.d, got, tt.float)
			}
		}
	}
	if got := mustDump(t, 999*time.Nanosecond); got != `"PT0S"` {
		t.Errorf("sub-microsecond: %s", got)
	}
}

func TestEncodeDynamicTypes(t *testing.T) {
	t.Parallel()
	for i := range 3 { // the second and third calls hit the cache
		_, err := DumpJSON(map[string]any{"c": make(chan int)})
		var se *SerializationError
		if err == nil || !errors.As(err, &se) || !strings.Contains(err.Error(), "chan") {
			t.Fatalf("round %d: want an error naming the chan type, got %v", i, err)
		}
	}
	// A struct, a pointer to a struct and a nested any all give the same output.
	it := gItem{"a", 1, []string{"x"}}
	want := `{"name":"a","price":1.0,"tags":["x"]}`
	for _, v := range []any{it, &it, any(it), []any{it}[0], map[string]any{"v": &it}["v"]} {
		if got := mustDump(t, v); got != want {
			t.Errorf("%T: %s", v, got)
		}
	}
	var nilIt *gItem
	if got := mustDump(t, []any{nilIt, nil}); got != `[null,null]` {
		t.Errorf("typed nil in any: %s", got)
	}
}

func TestEncodeInModelVersusOutside(t *testing.T) {
	t.Parallel()
	// jsonable_encoder: a bare duration or time is encoded by ENCODERS_BY_TYPE
	// (seconds, isoformat), the same value inside a model by pydantic (ISO 8601
	// duration, "Z").
	d := 90 * time.Second
	if got := mustDumpJSONable(t, d); got != `90.0` {
		t.Errorf("bare duration: %s", got)
	}
	if got := mustDumpJSONable(t, gTemporal{gT1, d}); got != `{"at":"2020-01-02T03:04:05Z","dur":"PT1M30S"}` {
		t.Errorf("in a model: %s", got)
	}
	if got := mustDumpJSONable(t, map[string]any{"m": gTemporal{gT1, d}, "t": gT1}); got != `{"m":{"at":"2020-01-02T03:04:05Z","dur":"PT1M30S"},"t":"2020-01-02T03:04:05+00:00"}` {
		t.Errorf("model in a dict: %s", got)
	}
	// An any field of a model is pydantic territory too.
	type holder struct {
		V any `json:"v"`
	}
	if got := mustDumpJSONable(t, holder{d}); got != `{"v":"PT1M30S"}` {
		t.Errorf("any field: %s", got)
	}
	// dump_json is pydantic everywhere.
	if got := mustDump(t, d); got != `"PT1M30S"` {
		t.Errorf("dump_json bare: %s", got)
	}
}

func TestJSONable(t *testing.T) {
	t.Parallel()
	v, err := JSONable(gOrder{ID: 1, Items: []gItem{{"a", 1.5, []string{"x"}}}, Main: gItem{"m", 3, nil}, Note: Some("n")})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("got %T", v)
	}
	if m["id"] != int64(1) || m["note"] != "n" {
		t.Errorf("scalars: %#v", m)
	}
	items := m["items"].([]any)
	if items[0].(map[string]any)["price"] != 1.5 {
		t.Errorf("items: %#v", items)
	}
	for _, tt := range []struct {
		in   any
		want any
	}{
		{nil, nil},
		{"s", "s"},
		{true, true},
		{gColor("red"), "red"},
		{time.Second, 1.0},
		{gT1, "2020-01-02T03:04:05+00:00"},
		{[]byte("hi"), "hi"},
		{[]int{1, 2}, []any{int64(1), int64(2)}},
	} {
		got, err := JSONable(tt.in)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("JSONable(%#v) = %#v, %v; want %#v", tt.in, got, err, tt.want)
		}
	}
	if _, err := JSONable(math.NaN()); err == nil {
		t.Error("NaN must fail: it cannot be rendered by a JSONResponse")
	}
	if _, err := JSONable(map[string]any{"x": func() {}}); err == nil {
		t.Error("an unsupported type must fail")
	}
}

func TestEncodeAppendKeepsPrefix(t *testing.T) {
	t.Parallel()
	out, err := AppendJSON([]byte("x="), gItem{"a", 1, nil})
	if err != nil || string(out) != `x={"name":"a","price":1.0,"tags":[]}` {
		t.Errorf("%s %v", out, err)
	}
	out, err = AppendJSONable([]byte("x="), []int{1})
	if err != nil || string(out) != `x=[1]` {
		t.Errorf("%s %v", out, err)
	}
}

func TestEncoderGeneric(t *testing.T) {
	t.Parallel()
	enc, err := NewEncoder[gItem]()
	if err != nil {
		t.Fatal(err)
	}
	it := gItem{"a", 1.5, []string{"x"}}
	got, err := enc.Dump(it)
	if err != nil || string(got) != mustDump(t, it) {
		t.Errorf("Dump = %s, %v", got, err)
	}
	got, err = enc.Append([]byte("["), it, ExcludeDefaults(true), Exclude("price"))
	if err != nil || string(got) != `[{"name":"a","tags":["x"]}` {
		t.Errorf("Append = %s, %v", got, err)
	}
	if _, err := NewEncoder[chan int](); err == nil {
		t.Error("NewEncoder of an unsupported type must fail")
	}
	encPtr, err := NewEncoder[*gItem]()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := encPtr.Dump(nil); string(got) != "null" {
		t.Errorf("nil pointer: %s", got)
	}
	encAny, err := NewEncoder[any]()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := encAny.Dump(map[string]any{"a": 1}); err != nil || string(got) != `{"a":1}` {
		t.Errorf("any: %s %v", got, err)
	}
}

func TestEncoderAllocations(t *testing.T) {
	// Not parallel: AllocsPerRun is perturbed by concurrent tests.
	enc, err := NewEncoder[gItem]()
	if err != nil {
		t.Fatal(err)
	}
	it := gItem{"widget", 9.99, []string{"a", "b"}}
	buf := make([]byte, 0, 256)
	if _, err := enc.Append(buf, it); err != nil { // warm up
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := enc.Append(buf[:0], it); err != nil {
			t.Fatal(err)
		}
	})
	// The value is boxed once to be addressable; nothing else may allocate.
	if allocs > 1 {
		t.Errorf("Encoder.Append allocates %v times per call, want at most 1", allocs)
	}
}

func TestDumpSettings(t *testing.T) {
	t.Parallel()
	s := NewDumpSettings(Exclude("price"), ExcludeDefaults(true), ByAlias(false))
	it := gItem{"a", 1.5, []string{}}
	want := mustDump(t, it, Exclude("price"), ExcludeDefaults(true), ByAlias(false))
	if want != `{"name":"a"}` {
		t.Fatalf("reference output: %s", want)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				if got := mustDump(t, it, s); got != want {
					t.Errorf("settings: %s", got)
					return
				}
				// Settings combine with further options; the later option wins.
				if got := mustDump(t, it, s, ByAlias(true), Include("name", "price")); got != `{"name":"a"}` {
					t.Errorf("combined: %s", got)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestDumpSettingsAllocations(t *testing.T) {
	// Not parallel: AllocsPerRun is perturbed by concurrent tests.
	s := NewDumpSettings(Exclude("price"), ExcludeDefaults(true))
	if allocs := testing.AllocsPerRun(50, func() { _, _ = DumpJSON(7, s) }); allocs > 3 {
		t.Errorf("a precompiled DumpSettings allocates %v times per call", allocs)
	}
}

func TestEncodeConcurrent(t *testing.T) {
	t.Parallel()
	o := gOrder{
		ID:    1,
		Items: []gItem{{"a", 1.5, []string{"x"}}, {"b", 2, nil}},
		Main:  gItem{"m", 3, nil},
		Meta:  map[string]gItem{"k": {"k", 4, nil}, "j": {"j", 5, []string{"q"}}},
		Note:  Some("n"),
	}
	want := mustDump(t, o)
	wantJ := mustDumpJSONable(t, o, ExcludeNone(true), Exclude("items"))
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for range 200 {
				if got, err := DumpJSON(o); err != nil || string(got) != want {
					t.Errorf("goroutine %d: %s %v", g, got, err)
					return
				}
				if got, err := DumpJSONable(o, ExcludeNone(true), Exclude("items")); err != nil || string(got) != wantJ {
					t.Errorf("goroutine %d jsonable: %s %v", g, got, err)
					return
				}
				if _, err := DumpJSON(map[string]any{fmt.Sprint(g): []any{o, 1, "x"}}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}

type defaultTypes struct {
	I   int            `json:"i" default:"7"`
	U   uint16         `json:"u" default:"9"`
	F   float32        `json:"f" default:"0.25"`
	B   bool           `json:"b" default:"true"`
	S   string         `json:"s" default:""`
	C   gColor         `json:"c" default:"green"`
	P   gPrio          `json:"p" default:"10"`
	T   time.Time      `json:"t" default:"2020-01-02T03:04:05Z"`
	M   map[string]int `json:"m" default:"{\"a\":1}"`
	Ptr *int           `json:"ptr" default:"3"`
	Bad int            `json:"bad" default:"not-a-number"`
	Slc []int          `json:"slc" default:"[1,2]"`
}

func TestEncodeExcludeDefaultsValues(t *testing.T) {
	t.Parallel()
	three := 3
	at := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	atDefault := defaultTypes{I: 7, U: 9, F: 0.25, B: true, C: "green", P: 10, T: at,
		M: map[string]int{"a": 1}, Ptr: &three, Bad: 0, Slc: []int{1, 2}}
	// Every field equals its default except Bad, whose default cannot be read: it
	// is never omitted.
	if got := mustDump(t, atDefault, ExcludeDefaults(true)); got != `{"bad":0}` {
		t.Errorf("all defaults: %s", got)
	}
	changed := defaultTypes{I: 8, U: 1, F: 0.5, B: false, S: "s", C: "red", P: 1, T: at.Add(time.Second),
		M: map[string]int{"a": 2}, Slc: []int{1}}
	got := mustDump(t, changed, ExcludeDefaults(true))
	for _, key := range []string{`"i":8`, `"u":1`, `"f":0.5`, `"b":false`, `"s":"s"`, `"c":"red"`, `"p":1`,
		`"t":"2020-01-02T03:04:06Z"`, `"m":{"a":2}`, `"ptr":null`, `"bad":0`, `"slc":[1]`} {
		if !strings.Contains(got, key) {
			t.Errorf("%s is missing from %s", key, got)
		}
	}
}

type needsAddr struct {
	T time.Time `json:"t"`
	J jmPtr     `json:"j"`
}

func TestEncodeNonAddressableRoot(t *testing.T) {
	t.Parallel()
	// A struct passed by value is not addressable; pointer-receiver methods and
	// the time.Time conversion still work.
	got := mustDump(t, needsAddr{gT1, jmPtr{1}})
	if got != `{"t":"2020-01-02T03:04:05Z","j":["p",1]}` {
		t.Errorf("%s", got)
	}
	m := map[string]needsAddr{"a": {gT1, jmPtr{2}}}
	if got := mustDump(t, m); got != `{"a":{"t":"2020-01-02T03:04:05Z","j":["p",2]}}` {
		t.Errorf("map value: %s", got)
	}
	arr := [2]needsAddr{{gT1, jmPtr{3}}}
	if got := mustDump(t, arr); !strings.HasPrefix(got, `[{"t":"2020-01-02T03:04:05Z","j":["p",3]}`) {
		t.Errorf("array: %s", got)
	}
}

func TestEncodeKindsOfNamedTypes(t *testing.T) {
	t.Parallel()
	type (
		name  string
		count int
		ratio float32
	)
	if got := mustDump(t, []any{name("n"), count(3), ratio(0.5), uint8(200), int8(-3)}); got != `["n",3,0.5,200,-3]` {
		t.Errorf("%s", got)
	}
	if got := mustDump(t, [3]byte{1, 2, 3}); got != `[1,2,3]` {
		t.Errorf("byte array is a list: %s", got)
	}
	if got := mustDump(t, "a\xffb"); got != "\"a\ufffdb\"" {
		t.Errorf("invalid utf-8 in a string: %s", got)
	}
}

type embeddedTimes struct {
	At time.Time      `json:"at"`
	P  jmPtr          `json:"p"`
	O  Opt[time.Time] `json:"o"`
}

type withUnexportedEmbed struct {
	embeddedTimes
	Own time.Time `json:"own"`
}

func TestEncodeUnexportedEmbeddedStruct(t *testing.T) {
	t.Parallel()
	// The members of an unexported embedded struct are exported members of the
	// outer one; reading them must not trip over reflect's read-only flag.
	v := withUnexportedEmbed{embeddedTimes{gT1, jmPtr{1}, Some(gT3)}, gT2}
	want := `{"at":"2020-01-02T03:04:05Z","p":["p",1],"o":"2020-01-02T03:04:05+09:00","own":"2020-01-02T03:04:05.123456Z"}`
	if got := mustDump(t, v); got != want {
		t.Errorf("got %s", got)
	}
	if got := mustDump(t, []withUnexportedEmbed{v}); got != "["+want+"]" {
		t.Errorf("in a slice: %s", got)
	}
}

func TestEncodeExcludeDefaultsWithFilters(t *testing.T) {
	t.Parallel()
	// The default is dumped with the same include / exclude as the value, so a
	// member that equals its default is still omitted.
	d := gDefaults{N: 5, S: "x", F: 1.5, Tags: []string{"a"}, Req: 1}
	if got := mustDump(t, d, ExcludeDefaults(true), Exclude("req")); got != `{}` {
		t.Errorf("got %s", got)
	}
	o := gOrder{ID: 1, Main: gItem{"m", 1, []string{}}, Meta: map[string]gItem{}}
	if got := mustDump(t, o, ExcludeDefaults(true), Exclude("main.name")); got != `{"id":1,"items":[],"main":{"price":1.0}}` {
		t.Errorf("got %s", got)
	}
}

type badTime struct {
	T time.Time `json:"t"`
}

type holderBadDefault struct {
	D badTime `json:"d" default:"{\"t\":\"0000-01-01T00:00:00Z\"}"` // a default that cannot be written
	N int     `json:"n"`
}

func TestEncodeFailedDefaultRestoresState(t *testing.T) {
	t.Parallel()
	// The default of D fails in the middle of a nested struct. The failure is not an
	// error of the dump (the field is just not omitted) and must not leave the
	// nesting counters raised: the duration after the struct is outside every model.
	v := []any{holderBadDefault{D: badTime{gT1}}, time.Second, holderBadDefault{D: badTime{gT1}, N: 1}, 2 * time.Second}
	got := mustDumpJSONable(t, v, ExcludeDefaults(true))
	want := `[{"d":{"t":"2020-01-02T03:04:05Z"},"n":0},1.0,{"d":{"t":"2020-01-02T03:04:05Z"},"n":1},2.0]`
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	// The same through a list and a map inside the struct whose default fails.
	type deep struct {
		M map[string][]badTime `json:"m" default:"{\"k\":[{\"t\":\"0000-01-01T00:00:00Z\"}]}"`
	}
	got = mustDumpJSONable(t, []any{deep{M: map[string][]badTime{"k": {{gT1}}}}, time.Second}, ExcludeDefaults(true))
	if got != `[{"m":{"k":[{"t":"2020-01-02T03:04:05Z"}]}},1.0]` {
		t.Errorf("list/map: %s", got)
	}
}

// kJSON and kBoth are map key types with MarshalJSON. encoding/json ignores it
// for keys and uses MarshalText only.
type kJSON string

func (kJSON) MarshalJSON() ([]byte, error) { return []byte(`{"a":[1]}`), nil }

type kBoth string

func (k kBoth) MarshalJSON() ([]byte, error) { return []byte("null"), nil }
func (k kBoth) MarshalText() ([]byte, error) { return []byte("t:" + string(k)), nil }

type kInt int

func (kInt) MarshalJSON() ([]byte, error) { return []byte("true"), nil }

func TestEncodeMapKeysIgnoreMarshalJSON(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		v    any
		want string
	}{
		{map[kJSON]int{"b": 1, "a": 2}, `{"a":2,"b":1}`},
		{map[kBoth]int{"b": 1, "a": 2}, `{"t:a":2,"t:b":1}`},
		{map[kInt]int{3: 1, 1: 2}, `{"1":2,"3":1}`},
		{[]any{map[kJSON]int{"x": 1}}, `[{"x":1}]`},
	} {
		for _, mode := range []string{"model", "jsonable"} {
			var got []byte
			var err error
			if mode == "model" {
				got, err = DumpJSON(tt.v)
			} else {
				got, err = DumpJSONable(tt.v)
			}
			if err != nil || string(got) != tt.want {
				t.Errorf("%s %T: %s, %v; want %s", mode, tt.v, got, err, tt.want)
			}
		}
	}
	// The value of such a type still uses MarshalJSON.
	if got := mustDump(t, []kJSON{"v"}); got != `[{"a":[1]}]` {
		t.Errorf("as a value: %s", got)
	}
}

func TestDumpSettingsNil(t *testing.T) {
	t.Parallel()
	var s *DumpSettings // a typed nil is no settings
	if got := mustDump(t, gItem{"a", 1, nil}, s); got != `{"name":"a","price":1.0,"tags":[]}` {
		t.Errorf("alone: %s", got)
	}
	if got := mustDump(t, gItem{"a", 1, nil}, s, Exclude("tags"), s); got != `{"name":"a","price":1.0}` {
		t.Errorf("combined: %s", got)
	}
	if got := mustDump(t, gItem{"a", 1, nil}, NewDumpSettings(Exclude("price")), s); got != `{"name":"a","tags":[]}` {
		t.Errorf("after settings: %s", got)
	}
}
