package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/netip"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/decode_golden.json.gz is produced by
// testdata/gen_decode_golden.py from real pydantic 2.14.4 / pydantic-core 2.50.5:
// for every (type, JSON text) pair the result of
// TypeAdapter(T).validate_python(json.loads(text), from_attributes=True), which is
// how FastAPI validates a request body field. These tests replay it through the
// decoder.

type decodeGolden struct {
	Meta        map[string]any               `json:"meta"`
	Inputs      map[string][]string          `json:"inputs"`
	Results     map[string][]laxGoldenResult `json:"results"`
	JSONInvalid []struct {
		Text string `json:"text"`
		OK   bool   `json:"ok"`
		Msg  string `json:"msg"`
		Pos  int    `json:"pos"`
	} `json:"json_invalid"`
}

func loadDecodeGolden(t testing.TB) *decodeGolden {
	t.Helper()
	f, err := os.Open("testdata/decode_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var g decodeGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// The Go models of the golden. Each mirrors a pydantic model of the generator.
type (
	gdFlat struct {
		Name  string  `json:"name"`
		Count int32   `json:"count"`
		Note  *string `json:"note"`
		Ratio float64 `json:"ratio" default:"1.5"`
		Flag  bool    `json:"flag" default:"false"`
	}
	gdNested struct {
		Item  gdFlat           `json:"item"`
		Items []gdFlat         `json:"items"`
		Other *gdFlat          `json:"other"`
		Tags  []string         `json:"tags" default:"[]"`
		M     map[string]int32 `json:"m" default:"{}"`
	}
	gdForbid struct {
		_ struct{} `extra:"forbid"`
		A int32    `json:"a"`
		B *int32   `json:"b"`
	}
	gdPatch struct {
		Name Opt[string]   `json:"name"`
		Age  Opt[int32]    `json:"age"`
		Tags Opt[[]string] `json:"tags"`
	}
	gdNode struct {
		Value    int32    `json:"value"`
		Children []gdNode `json:"children" default:"[]"`
		Next     *gdNode  `json:"next"`
	}
	gdRich struct {
		When  time.Time     `json:"when"`
		Span  time.Duration `json:"span"`
		UID   UUID          `json:"uid"`
		Color goldStr       `json:"color"`
		Num   goldInt       `json:"num"`
		Kind  string        `json:"kind" enum:"red,green,it's"`
		Level int           `json:"level" enum:"1,2,300"`
		Blob  []byte        `json:"blob"`
		Data  any           `json:"data"`
	}
	gdBase struct {
		ID int32 `json:"id"`
	}
	gdChild struct {
		gdBase
		Name string `json:"name"`
	}
	gdPair struct {
		Left  gdFlat           `json:"left"`
		Right [2]int32         `json:"right"`
		ByID  map[int32]gdFlat `json:"byid"`
	}
	gdLiterals struct {
		Str   string  `json:"str" enum:"red,green,it's"`
		Int   int     `json:"int" enum:"1,2,300"`
		Bool  bool    `json:"bool" enum:"true"`
		Float float64 `json:"float" enum:"1.5,2.5"`
		Uint  uint8   `json:"uint" enum:"1,2"`
	}
)

// decodeSpecs maps the golden type names to the Go types (or, for a Literal, to
// the node of a field of gdLiterals).
func decodeSpecs(t *testing.T) map[string]*Type {
	t.Helper()
	of := func(typ reflect.Type) *Type {
		n, err := Compile(typ)
		if err != nil {
			t.Fatalf("compile %v: %v", typ, err)
		}
		return n
	}
	lit := func(field string) *Type {
		return fieldOf(t, of(reflect.TypeFor[gdLiterals]()), field).Type
	}
	return map[string]*Type{
		"bool": of(reflect.TypeFor[bool]()), "int64": of(reflect.TypeFor[int64]()),
		"int32": of(reflect.TypeFor[int32]()), "int8": of(reflect.TypeFor[int8]()),
		"uint64": of(reflect.TypeFor[uint64]()), "uint8": of(reflect.TypeFor[uint8]()),
		"float64": of(reflect.TypeFor[float64]()), "float32": of(reflect.TypeFor[float32]()),
		"string": of(reflect.TypeFor[string]()), "bytes": of(reflect.TypeFor[[]byte]()),
		"datetime": of(reflect.TypeFor[time.Time]()), "duration": of(reflect.TypeFor[time.Duration]()),
		"uuid": of(reflect.TypeFor[UUID]()), "enum_str": of(reflect.TypeFor[goldStr]()),
		"enum_int": of(reflect.TypeFor[goldInt]()), "enum_float": of(reflect.TypeFor[goldFloat]()),
		"lit_str": lit("str"), "lit_int": lit("int"), "lit_bool": lit("bool"), "lit_float": lit("float"),
		"lit_uint": lit("uint"),
		"ip":       of(reflect.TypeFor[netip.Addr]()), "net": of(reflect.TypeFor[netip.Prefix]()),
		"ptr_int": of(reflect.TypeFor[*int32]()), "ptr_str": of(reflect.TypeFor[*string]()),
		"ptr_list": of(reflect.TypeFor[*[]int32]()), "any": of(reflect.TypeFor[any]()),
		"list_int": of(reflect.TypeFor[[]int32]()), "list_str": of(reflect.TypeFor[[]string]()),
		"list_opt_int": of(reflect.TypeFor[[]*int32]()), "list_list_int": of(reflect.TypeFor[[][]int32]()),
		"tuple3_int": of(reflect.TypeFor[[3]int32]()), "tuple2_int": of(reflect.TypeFor[[2]int32]()),
		"dict_str_int": of(reflect.TypeFor[map[string]int32]()), "dict_int_str": of(reflect.TypeFor[map[int32]string]()),
		"dict_str_list": of(reflect.TypeFor[map[string][]int32]()),
		"flat":          of(reflect.TypeFor[gdFlat]()), "nested": of(reflect.TypeFor[gdNested]()),
		"forbid": of(reflect.TypeFor[gdForbid]()), "patch": of(reflect.TypeFor[gdPatch]()),
		"node": of(reflect.TypeFor[gdNode]()), "rich": of(reflect.TypeFor[gdRich]()),
		"child": of(reflect.TypeFor[gdChild]()), "pair": of(reflect.TypeFor[gdPair]()),
		"list_flat": of(reflect.TypeFor[[]gdFlat]()),
	}
}

func TestDecodeGolden(t *testing.T) {
	g := loadDecodeGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v, %d types", g.Meta["pydantic"], g.Meta["pydantic_core"], len(g.Results))
	specs := decodeSpecs(t)
	for name := range g.Results {
		if specs[name] == nil {
			t.Errorf("golden type %q has no spec in the test", name)
		}
	}
	total := 0
	for name, node := range specs {
		results, ok := g.Results[name]
		if !ok {
			t.Errorf("spec %q is not in the golden file", name)
			continue
		}
		inputs := g.Inputs[name]
		total += len(inputs)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(inputs) != len(results) {
				t.Fatalf("golden has %d inputs but %d results", len(inputs), len(results))
			}
			dec, err := node.Decoder()
			if err != nil {
				t.Fatal(err)
			}
			failures := 0
			for i, text := range inputs {
				in, err := jsonx.ParseOrdered([]byte(text))
				if err != nil {
					t.Fatalf("%s: golden input %q does not parse: %v", name, text, err)
				}
				dst := reflect.New(node.GoType).Elem()
				errs := dec.Decode(dst, in, nil)
				var gotVal any
				if errs == nil {
					gotVal = encodeDecoded(dst)
				}
				if msg := compareDecodeResult(name, results[i], gotVal, errs); msg != "" {
					failures++
					if failures <= 12 {
						in := text
						if len(in) > 100 {
							in = in[:100] + "..."
						}
						t.Errorf("%s(%s): %s", name, in, msg)
					}
				}
			}
			if failures > 12 {
				t.Errorf("%s: %d more mismatches not shown (%d of %d cases fail)", name, failures-12, failures, len(inputs))
			}
		})
	}
	if total < 4000 {
		t.Errorf("only %d golden cases", total)
	}
}

// encodeDecoded turns a decoded Go value into the golden's tagged form.
func encodeDecoded(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return map[string]any{"none": true}
		}
		return encodeDecoded(v.Elem())
	case reflect.Pointer:
		if v.IsNil() {
			return map[string]any{"none": true}
		}
		if b, ok := v.Interface().(*big.Int); ok {
			return map[string]any{"int": b.String()}
		}
		return encodeDecoded(v.Elem())
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return encodeLaxValue("", v)
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = encodeDecoded(v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Array:
		if v.Type() == reflect.TypeFor[UUID]() {
			return encodeLaxValue("", v)
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = encodeDecoded(v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Map:
		pairs := make([]any, 0, v.Len())
		it := v.MapRange()
		for it.Next() {
			pairs = append(pairs, []any{encodeDecoded(it.Key()), encodeDecoded(it.Value())})
		}
		return map[string]any{"dict": pairs}
	case reflect.Struct:
		switch v.Interface().(type) {
		case time.Time, netip.Addr, netip.Prefix:
			return encodeLaxValue("", v)
		}
		if acc, ok := optAccess(addressableCopy(v)); ok {
			switch acc.optStateOf() {
			case optUnset:
				return map[string]any{"unset": true}
			case optNull:
				return map[string]any{"none": true}
			}
			return encodeDecoded(reflect.ValueOf(acc.optValuePtr()).Elem())
		}
		fields := map[string]any{}
		node, err := Compile(v.Type())
		if err != nil {
			return map[string]any{"unsupported": err.Error()}
		}
		for _, f := range node.Fields {
			fv, _ := f.Value(v, false)
			fields[f.Name] = encodeDecoded(fv)
		}
		return map[string]any{"model": fields}
	}
	return encodeLaxValue("", v)
}

func addressableCopy(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return v
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

func compareDecodeResult(spec string, want laxGoldenResult, gotVal any, gotErrs []ErrorDetail) string {
	if want.V != nil {
		if gotErrs != nil {
			return fmt.Sprintf("want value %v, got error %s", want.V, errString(normalizeErrs(gotErrs)))
		}
		return compareDecoded(spec, want.V, gotVal)
	}
	if gotErrs == nil {
		return fmt.Sprintf("want error %v, got value %v", want.E, gotVal)
	}
	gotErrs = normalizeErrs(gotErrs)
	if len(want.E) != len(gotErrs) {
		return fmt.Sprintf("want %d errors %v, got %d: %s", len(want.E), want.E, len(gotErrs), errString(gotErrs))
	}
	for i, we := range want.E {
		if msg := compareLaxError(spec, we, gotErrs[i]); msg != "" {
			return fmt.Sprintf("error %d: %s (got %s)", i, msg, errString(gotErrs))
		}
	}
	return ""
}

// normalizeErrs replaces non-finite floats in the input with the text the
// generator uses ("<float:inf>"), which JSON cannot hold.
func normalizeErrs(errs []ErrorDetail) []ErrorDetail {
	out := make([]ErrorDetail, len(errs))
	for i, e := range errs {
		e.Input = normalizeInput(e.Input)
		out[i] = e
	}
	return out
}

func normalizeInput(v any) any {
	switch x := v.(type) {
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return fmt.Sprintf("<float:%s>", pyFloatRepr(x))
		}
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = normalizeInput(x[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalizeInput(e)
		}
		return out
	case *jsonx.Object:
		out := make(map[string]any, x.Len())
		for k, e := range x.All() {
			out[k] = normalizeInput(e)
		}
		return out
	case *big.Int:
		return json.Number(x.String())
	}
	return v
}

func compareDecoded(spec string, want map[string]any, got any) string {
	gm, ok := got.(map[string]any)
	if !ok {
		return fmt.Sprintf("want %v, got %T %v", want, got, got)
	}
	switch {
	case want["model"] != nil:
		wm := want["model"].(map[string]any)
		gf, ok := gm["model"].(map[string]any)
		if !ok || len(wm) != len(gf) {
			return fmt.Sprintf("model: want %v, got %v", want, got)
		}
		for k, w := range wm {
			g, ok := gf[k]
			if !ok {
				return fmt.Sprintf("model: missing field %q in %v", k, got)
			}
			if msg := compareDecoded(spec, w.(map[string]any), g); msg != "" {
				return fmt.Sprintf("field %s: %s", k, msg)
			}
		}
		return ""
	case want["list"] != nil:
		wl := want["list"].([]any)
		gl, ok := gm["list"].([]any)
		if !ok || len(wl) != len(gl) {
			return fmt.Sprintf("want %v, got %v", want, got)
		}
		for i := range wl {
			if msg := compareDecoded(spec, wl[i].(map[string]any), gl[i]); msg != "" {
				return fmt.Sprintf("item %d: %s", i, msg)
			}
		}
		return ""
	case want["dict"] != nil:
		wp := sortedPairs(want["dict"].([]any))
		gp, ok := gm["dict"].([]any)
		if !ok || len(wp) != len(gp) {
			return fmt.Sprintf("want %v, got %v", want, got)
		}
		gp = sortedPairs(gp)
		for i := range wp {
			w, g := wp[i].([]any), gp[i].([]any)
			if msg := compareDecoded(spec, w[0].(map[string]any), g[0]); msg != "" {
				return fmt.Sprintf("dict key %d: %s", i, msg)
			}
			if msg := compareDecoded(spec, w[1].(map[string]any), g[1]); msg != "" {
				return fmt.Sprintf("dict value %d: %s", i, msg)
			}
		}
		return ""
	}
	return compareLaxValue(spec, want, got)
}

// sortedPairs orders [key, value] pairs by the JSON of the key so that maps (which
// have no order in Go) can be compared.
func sortedPairs(pairs []any) []any {
	out := append([]any(nil), pairs...)
	key := func(p any) string {
		b, _ := json.Marshal(p.([]any)[0])
		return string(b)
	}
	sort.Slice(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
	return out
}

// TestDecodeGoldenJSONInvalid checks that malformed JSON gives pydantic's /
// FastAPI's json_invalid error with CPython's message and character position.
func TestDecodeGoldenJSONInvalid(t *testing.T) {
	g := loadDecodeGolden(t)
	if len(g.JSONInvalid) < 100 {
		t.Fatalf("only %d json cases", len(g.JSONInvalid))
	}
	bad, good := 0, 0
	for _, c := range g.JSONInvalid {
		v, err := ParseJSON([]byte(c.Text), "body")
		if c.OK {
			good++
			if err != nil {
				t.Errorf("%q: json.loads accepts it, ParseJSON fails: %v", c.Text, err)
			}
			_ = v
			continue
		}
		bad++
		var ve *ValidationError
		if !asValidationError(err, &ve) {
			t.Errorf("%q: want *ValidationError (json_invalid), got %T %v", c.Text, err, err)
			continue
		}
		errs := ve.Errors()
		if len(errs) != 1 {
			t.Errorf("%q: %d errors", c.Text, len(errs))
			continue
		}
		e := errs[0]
		wantLoc := Loc{"body", c.Pos}
		if e.Type != "json_invalid" || e.Msg != "JSON decode error" || !reflect.DeepEqual(e.Loc, wantLoc) ||
			e.Ctx["error"] != c.Msg || !reflect.DeepEqual(e.Input, map[string]any{}) {
			t.Errorf("%q: got %+v, want loc %v ctx.error %q", c.Text, e, wantLoc, c.Msg)
		}
	}
	if bad < 100 || good == 0 {
		t.Errorf("golden has %d malformed and %d valid texts", bad, good)
	}
}

func asValidationError(err error, target **ValidationError) bool {
	ve, ok := err.(*ValidationError)
	if ok {
		*target = ve
	}
	return ok
}
