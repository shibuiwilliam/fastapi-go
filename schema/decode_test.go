package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

type dItem struct {
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tax   *float64 `json:"tax"`
	Tags  []string `json:"tags" default:"[]"`
}

type dOrder struct {
	ID    int32   `json:"id"`
	Items []dItem `json:"items"`
}

func mustAdapter[T any](t testing.TB) *TypeAdapter[T] {
	t.Helper()
	a, err := NewTypeAdapter[T]()
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func detailsOf(t testing.TB, err error) []ErrorDetail {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %T %v is not a *ValidationError", err, err)
	}
	return ve.Errors()
}

func TestTypeAdapterValidateJSON(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dOrder](t)
	got, err := a.ValidateJSON([]byte(`{"id": 7, "items": [{"name": "a", "price": 1.5}, {"name": "b", "price": 2, "tax": 0.5, "tags": ["x"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 7 || len(got.Items) != 2 || got.Items[0].Price != 1.5 || got.Items[1].Price != 2 ||
		got.Items[0].Tax != nil || *got.Items[1].Tax != 0.5 || !reflect.DeepEqual(got.Items[1].Tags, []string{"x"}) {
		t.Errorf("got %+v", got)
	}
	if got.Items[0].Tags == nil || len(got.Items[0].Tags) != 0 {
		t.Errorf("default tags = %#v, want an empty slice", got.Items[0].Tags)
	}
}

func TestTypeAdapterErrorsAreAggregated(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dOrder](t)
	_, err := a.ValidateJSON([]byte(`{"id": "x", "items": [{"name": 1, "price": "y"}, {"price": 2}, 5]}`))
	got := detailsOf(t, err)
	type want struct {
		typ string
		loc Loc
	}
	wants := []want{
		{"int_parsing", Loc{"id"}},
		{"string_type", Loc{"items", 0, "name"}},
		{"float_parsing", Loc{"items", 0, "price"}},
		{"missing", Loc{"items", 1, "name"}},
		{"model_attributes_type", Loc{"items", 2}},
	}
	if len(got) != len(wants) {
		t.Fatalf("got %d errors: %v", len(got), err)
	}
	for i, w := range wants {
		if got[i].Type != w.typ || !reflect.DeepEqual(got[i].Loc, w.loc) {
			t.Errorf("error %d = %s %v, want %s %v", i, got[i].Type, got[i].Loc, w.typ, w.loc)
		}
	}
	if got[3].Msg != "Field required" || !reflect.DeepEqual(got[3].Input, mustParseOrdered(t, `{"price":2}`)) {
		t.Errorf("missing error = %+v", got[3])
	}
	if !strings.Contains(err.Error(), "5 validation errors") {
		t.Errorf("Error() = %q", err.Error())
	}
}

func mustParseOrdered(t testing.TB, s string) any {
	t.Helper()
	v, err := jsonx.ParseOrdered([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDecoderLocPrefix(t *testing.T) {
	t.Parallel()
	node, err := Compile(reflect.TypeFor[dItem]())
	if err != nil {
		t.Fatal(err)
	}
	dec, err := node.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	var it dItem
	errs := dec.Decode(reflect.ValueOf(&it).Elem(), mustParseOrdered(t, `{"name": 1}`), Loc{"body", "item"})
	if len(errs) != 2 || !reflect.DeepEqual(errs[0].Loc, Loc{"body", "item", "name"}) ||
		!reflect.DeepEqual(errs[1].Loc, Loc{"body", "item", "price"}) {
		t.Fatalf("errs = %+v", errs)
	}
	// the prefix is copied: reusing it does not corrupt earlier errors
	prefix := make(Loc, 2, 8)
	prefix[0], prefix[1] = "body", "a"
	e1 := dec.Decode(reflect.ValueOf(&it).Elem(), mustParseOrdered(t, `{}`), prefix)
	prefix[1] = "b"
	e2 := dec.Decode(reflect.ValueOf(&it).Elem(), mustParseOrdered(t, `{}`), prefix)
	if e1[0].Loc[1] != "a" || e2[0].Loc[1] != "b" {
		t.Errorf("locs share memory: %v %v", e1[0].Loc, e2[0].Loc)
	}
	// a nil loc and a scalar root
	n2, _ := Compile(reflect.TypeFor[int]())
	d2, _ := n2.Decoder()
	var n int
	if errs := d2.Decode(reflect.ValueOf(&n).Elem(), "x", nil); len(errs) != 1 || len(errs[0].Loc) != 0 {
		t.Errorf("scalar root errs = %+v", errs)
	}
}

type dPatch struct {
	Name Opt[string]  `json:"name"`
	Age  Opt[int]     `json:"age"`
	Tags Opt[[]int]   `json:"tags"`
	Ptr  Opt[*string] `json:"ptr"`
}

func TestOptThreeStates(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dPatch](t)
	p, err := a.ValidateJSON([]byte(`{"name": null, "age": 3, "tags": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Name.IsSet() || !p.Name.IsNull() {
		t.Errorf("name = %+v, want null", p.Name)
	}
	if v, ok := p.Age.Get(); !ok || v != 3 {
		t.Errorf("age = %+v", p.Age)
	}
	if v, ok := p.Tags.Get(); !ok || v == nil || len(v) != 0 {
		t.Errorf("tags = %+v", p.Tags)
	}
	if p.Ptr.IsSet() {
		t.Errorf("ptr = %+v, want unset", p.Ptr)
	}
	_, err = a.ValidateJSON([]byte(`{"age": "x", "tags": [1, "y"]}`))
	got := detailsOf(t, err)
	if len(got) != 2 || got[0].Type != "int_parsing" || !reflect.DeepEqual(got[1].Loc, Loc{"tags", 1}) {
		t.Errorf("errs = %v", got)
	}
	// Opt[*string]: null is the Opt's null, not a nil pointer
	p, err = a.ValidateJSON([]byte(`{"ptr": null}`))
	if err != nil || !p.Ptr.IsNull() {
		t.Errorf("ptr null = %+v, %v", p.Ptr, err)
	}
	p, err = a.ValidateJSON([]byte(`{"ptr": "s"}`))
	if v, ok := p.Ptr.Get(); err != nil || !ok || *v != "s" {
		t.Errorf("ptr value = %+v, %v", p.Ptr, err)
	}
}

type dForbid struct {
	_ struct{} `extra:"forbid"`
	A int      `json:"a"`
}

func TestExtraForbidAndIgnore(t *testing.T) {
	t.Parallel()
	_, err := mustAdapter[dForbid](t).ValidateJSON([]byte(`{"z": 1, "a": 1, "b": [1], "y": null}`))
	got := detailsOf(t, err)
	if len(got) != 3 {
		t.Fatalf("errs = %v", got)
	}
	for i, k := range []string{"z", "b", "y"} {
		if got[i].Type != "extra_forbidden" || !reflect.DeepEqual(got[i].Loc, Loc{k}) || got[i].Msg != "Extra inputs are not permitted" {
			t.Errorf("error %d = %+v", i, got[i])
		}
	}
	if _, err := mustAdapter[dItem](t).ValidateJSON([]byte(`{"name": "a", "price": 1, "zzz": 1}`)); err != nil {
		t.Errorf("an unknown field is ignored by default: %v", err)
	}
}

func TestDefaultsAreFreshPerDecode(t *testing.T) {
	t.Parallel()
	type withDefaults struct {
		Tags []string          `json:"tags" default:"[\"a\"]"`
		M    map[string]int    `json:"m" default:"{\"k\": 1}"`
		P    *int              `json:"p" default:"5"`
		N    int               `json:"n" default:"7"`
		When time.Time         `json:"when" default:"2020-01-02"`
		Any  any               `json:"any" default:"\"x\""`
		O    Opt[int]          `json:"o"`
		Sub  struct{ X int }   `json:"sub" default:"{\"x\": 3}"`
		Arr  [2]int            `json:"arr" default:"[1, 2]"`
		Raw  json.RawMessage   `json:"raw" default:"{\"a\": 1}"`
		Map2 map[string][]int  `json:"map2" default:"{}"`
		_    struct{}          `title:"x"`
		E    map[string]string `json:"e" default:"{}"`
	}
	a := mustAdapter[withDefaults](t)
	v1, err := a.ValidateJSON([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	v2, _ := a.ValidateJSON([]byte(`{}`))
	v1.Tags[0] = "changed"
	v1.M["k"] = 99
	*v1.P = 6
	if v2.Tags[0] != "a" || v2.M["k"] != 1 || *v2.P != 5 {
		t.Errorf("defaults are shared between decodes: %+v", v2)
	}
	if v2.N != 7 || v2.When.Year() != 2020 || v2.Any != "x" || v2.Sub.X != 3 || v2.Arr != [2]int{1, 2} || string(v2.Raw) != `{"a":1}` && string(v2.Raw) != `{"a": 1}` {
		t.Errorf("defaults = %+v", v2)
	}
	if v2.O.IsSet() {
		t.Errorf("Opt without default must stay unset")
	}
	v3, err := a.ValidateJSON([]byte(`{"n": 1, "tags": []}`))
	if err != nil || v3.N != 1 || len(v3.Tags) != 0 {
		t.Errorf("explicit values win: %+v %v", v3, err)
	}
}

func TestInvalidDefaultIsABuildError(t *testing.T) {
	t.Parallel()
	type bad struct {
		N int `json:"n" default:"abc"`
	}
	_, err := NewTypeAdapter[bad]()
	if err == nil || !strings.Contains(err.Error(), "default") {
		t.Fatalf("err = %v, want a default error", err)
	}
	type badList struct {
		L []int `json:"l" default:"[1, \"x\"]"`
	}
	if _, err := NewTypeAdapter[badList](); err == nil {
		t.Error("a default that does not validate must fail")
	}
}

type vModel struct {
	A int `json:"a"`
	B int `json:"b"`
}

func (m *vModel) Validate() error {
	if m.A > m.B {
		return errors.New("a must not exceed b")
	}
	return nil
}

type vCustom struct{ N int }

func (c vCustom) Validate() error {
	return NewCustomError("too_odd", "{n} is odd", map[string]any{"n": c.N})
}

type vInner struct {
	X int `json:"x"`
}

func (v vInner) Validate() error {
	return NewValidationError(ErrorDetail{Type: "value_error", Loc: Loc{"x"}, Msg: "Value error, x", Input: v.X})
}

type vOuter struct {
	In   vInner   `json:"in"`
	List []vModel `json:"list"`
}

func TestValidateHook(t *testing.T) {
	t.Parallel()
	a := mustAdapter[vModel](t)
	if _, err := a.ValidateJSON([]byte(`{"a": 1, "b": 2}`)); err != nil {
		t.Fatal(err)
	}
	_, err := a.ValidateJSON([]byte(`{"a": 3, "b": 2}`))
	got := detailsOf(t, err)
	if len(got) != 1 || got[0].Type != "value_error" || got[0].Msg != "Value error, a must not exceed b" ||
		len(got[0].Loc) != 0 || got[0].Ctx["error"] == nil {
		t.Fatalf("errs = %+v", got)
	}
	if !reflect.DeepEqual(got[0].Input, mustParseOrdered(t, `{"a": 3, "b": 2}`)) {
		t.Errorf("input = %v", got[0].Input)
	}
	// not called while the model has field errors
	_, err = a.ValidateJSON([]byte(`{"a": 3, "b": "x"}`))
	if got := detailsOf(t, err); len(got) != 1 || got[0].Type != "int_parsing" {
		t.Errorf("errs = %+v", got)
	}
	// nested: the loc is the location of the model
	_, err = mustAdapter[vOuter](t).ValidateJSON([]byte(`{"in": {"x": 1}, "list": [{"a": 1, "b": 1}, {"a": 2, "b": 1}]}`))
	got = detailsOf(t, err)
	if len(got) != 2 || !reflect.DeepEqual(got[0].Loc, Loc{"in", "x"}) || !reflect.DeepEqual(got[1].Loc, Loc{"list", 1}) {
		t.Errorf("errs = %+v", got)
	}
}

func TestValidateHookCustomError(t *testing.T) {
	t.Parallel()
	type holder struct {
		C vCustom `json:"c"`
	}
	// vCustom has no JSON fields (N is exported but untagged: snake_case "n")
	_, err := mustAdapter[holder](t).ValidateJSON([]byte(`{"c": {"n": 3}}`))
	got := detailsOf(t, err)
	if len(got) != 1 || got[0].Type != "too_odd" || got[0].Msg != "3 is odd" || !reflect.DeepEqual(got[0].Loc, Loc{"c"}) {
		t.Errorf("errs = %+v", got)
	}
}

type tuText struct{ v string }

func (t *tuText) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("nope")
	}
	t.v = strings.ToUpper(string(b))
	return nil
}

type tuJSON struct{ sum int }

func (t *tuJSON) UnmarshalJSON(b []byte) error {
	var xs []int
	if err := json.Unmarshal(b, &xs); err != nil {
		return err
	}
	for _, x := range xs {
		t.sum += x
	}
	return nil
}

func TestUnmarshalerHooks(t *testing.T) {
	t.Parallel()
	type m struct {
		T tuText `json:"t"`
		J tuJSON `json:"j"`
	}
	a := mustAdapter[m](t)
	v, err := a.ValidateJSON([]byte(`{"t": "abc", "j": [1, 2, 3]}`))
	if err != nil || v.T.v != "ABC" || v.J.sum != 6 {
		t.Fatalf("v = %+v, %v", v, err)
	}
	_, err = a.ValidateJSON([]byte(`{"t": "bad", "j": {"a": 1}}`))
	got := detailsOf(t, err)
	if len(got) != 2 || got[0].Type != "value_error" || got[0].Msg != "Value error, nope" || got[1].Type != "value_error" {
		t.Errorf("errs = %+v", got)
	}
	_, err = a.ValidateJSON([]byte(`{"t": 5, "j": []}`))
	if got := detailsOf(t, err); len(got) != 1 || got[0].Type != "string_type" {
		t.Errorf("errs = %+v", got)
	}
}

func TestParseJSONErrorMapping(t *testing.T) {
	t.Parallel()
	v, err := ParseJSON([]byte(`{"a": [1, 2.5, "x", null, true]}`), "body")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.(*jsonx.Object); !ok {
		t.Errorf("an object is parsed in order: %T", v)
	}
	_, err = ParseJSON([]byte(`{"a": }`), "body")
	got := detailsOf(t, err)
	if len(got) != 1 || got[0].Type != "json_invalid" || !reflect.DeepEqual(got[0].Loc, Loc{"body", 6}) ||
		got[0].Ctx["error"] != "Expecting value" || got[0].Msg != "JSON decode error" {
		t.Errorf("errs = %+v", got)
	}
	// multi-byte characters: the position counts characters
	_, err = ParseJSON([]byte(`["日本", x]`), "body")
	if got := detailsOf(t, err); got[0].Loc[1] != 7 {
		t.Errorf("loc = %v", got[0].Loc)
	}
	for name, data := range map[string][]byte{
		"invalid UTF-8":   []byte("[\"\xff\"]"),
		"too deep":        []byte(strings.Repeat("[", jsonx.MaxDepth+1)),
		"integer too big": []byte("1" + strings.Repeat("0", jsonx.MaxIntDigits+1)),
	} {
		_, err := ParseJSON(data, "body")
		var pe *JSONParseError
		if !errors.As(err, &pe) {
			t.Errorf("%s: err = %T %v, want *JSONParseError", name, err, err)
			continue
		}
		if pe.Unwrap() == nil || pe.Error() == "" {
			t.Errorf("%s: empty error", name)
		}
	}
	// TypeAdapter.ValidateJSON uses the same mapping, without a prefix
	_, err = mustAdapter[int](t).ValidateJSON([]byte(`[`))
	if got := detailsOf(t, err); got[0].Type != "json_invalid" || !reflect.DeepEqual(got[0].Loc, Loc{1}) {
		t.Errorf("errs = %+v", got)
	}
	var pe *JSONParseError
	if _, err := mustAdapter[int](t).ValidateJSON([]byte("\xff")); !errors.As(err, &pe) {
		t.Errorf("invalid UTF-8: err = %v", err)
	}
}

func TestValidateNativeGoInputs(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dOrder](t)
	got, err := a.Validate(map[string]any{
		"id": 5, "items": []any{map[string]any{"name": "n", "price": float32(1.5), "tags": []string{"a", "b"}}},
	})
	if err != nil || got.ID != 5 || got.Items[0].Price != 1.5 || len(got.Items[0].Tags) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := mustAdapter[[]int](t).Validate([]int{1, 2, 3}); err != nil {
		t.Errorf("a typed slice is a list: %v", err)
	}
	if _, err := mustAdapter[map[string]int](t).Validate(map[string]int{"a": 1}); err != nil {
		t.Errorf("a typed map is a dict: %v", err)
	}
	if v, err := mustAdapter[uint64](t).Validate(uint64(1) << 63); err != nil || v != 1<<63 {
		t.Errorf("uint64 input: %v %v", v, err)
	}
	if v, err := mustAdapter[int8](t).Validate(big.NewInt(1000)); err == nil {
		t.Errorf("big input to int8 = %v, want an error", v)
	} else if d := detailsOf(t, err); d[0].Type != "less_than_equal" || d[0].Ctx["le"] != int64(127) {
		t.Errorf("errs = %+v", d)
	}
	// Map errors are reported in sorted key order (deterministic)
	_, err = mustAdapter[map[string]int](t).Validate(map[string]any{"b": "x", "a": "y", "c": 1})
	d := detailsOf(t, err)
	if len(d) != 2 || d[0].Loc[0] != "a" || d[1].Loc[0] != "b" {
		t.Errorf("errs = %+v", d)
	}
}

func TestAnyKeepsPythonNumbers(t *testing.T) {
	t.Parallel()
	v, err := mustAdapter[any](t).ValidateJSON([]byte(`{"i": 1, "f": 1.0, "big": 123456789012345678901234567890, "l": [null, true, "s"], "o": {"k": []}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	if _, ok := m["i"].(int64); !ok {
		t.Errorf("i = %T", m["i"])
	}
	if _, ok := m["f"].(float64); !ok {
		t.Errorf("f = %T", m["f"])
	}
	if b, ok := m["big"].(*big.Int); !ok || b.String() != "123456789012345678901234567890" {
		t.Errorf("big = %T %v", m["big"], m["big"])
	}
	if !reflect.DeepEqual(m["l"], []any{nil, true, "s"}) || !reflect.DeepEqual(m["o"], map[string]any{"k": []any{}}) {
		t.Errorf("m = %v", m)
	}
	// json.RawMessage keeps the JSON text
	type raw struct {
		R json.RawMessage `json:"r"`
	}
	r, err := mustAdapter[raw](t).ValidateJSON([]byte(`{"r": {"a": [1, 2.5, "x"]}}`))
	if err != nil || string(r.R) != `{"a":[1,2.5,"x"]}` {
		t.Errorf("raw = %s, %v", r.R, err)
	}
}

type dEmbedded struct {
	*DEmbBase
	Name string `json:"name"`
}

type DEmbBase struct {
	ID int `json:"id"`
}

func TestEmbeddedStructs(t *testing.T) {
	t.Parallel()
	v, err := mustAdapter[dEmbedded](t).ValidateJSON([]byte(`{"id": 4, "name": "n"}`))
	if err != nil || v.DEmbBase == nil || v.ID != 4 || v.Name != "n" {
		t.Fatalf("v = %+v, %v", v, err)
	}
	_, err = mustAdapter[dEmbedded](t).ValidateJSON([]byte(`{"name": "n"}`))
	if got := detailsOf(t, err); len(got) != 1 || !reflect.DeepEqual(got[0].Loc, Loc{"id"}) {
		t.Errorf("errs = %v", got)
	}
}

type dTree struct {
	V     int     `json:"v"`
	Kids  []dTree `json:"kids" default:"[]"`
	Right *dTree  `json:"right"`
}

func TestRecursiveTypeAndDepth(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dTree](t)
	v, err := a.ValidateJSON([]byte(`{"v": 1, "kids": [{"v": 2, "right": {"v": 3}}], "right": {"v": 4, "kids": [{"v": 5}]}}`))
	if err != nil || v.Kids[0].Right.V != 3 || v.Right.Kids[0].V != 5 {
		t.Fatalf("v = %+v, %v", v, err)
	}
	// The recursion guard follows pydantic-core's: 255 levels of a recursive type are
	// accepted, the 256th is recursion_depth_exceeded, one error whatever the depth.
	chain := func(n int, bottom string) []byte {
		return []byte(strings.Repeat(`{"v":1,"right":`, n-1) + bottom + strings.Repeat("}", n-1))
	}
	if _, err := a.ValidateJSON(chain(255, `{"v":1}`)); err != nil {
		t.Errorf("255 levels: %v", err)
	}
	_, err = a.ValidateJSON(chain(256, `{"v":"x"}`))
	got := detailsOf(t, err)
	if len(got) != 1 || got[0].Type != "recursion_depth_exceeded" || len(got[0].Loc) != 255 ||
		got[0].Msg != "Recursion error - maximum validation depth exceeded" {
		t.Errorf("256 levels: %d errors, first %+v", len(got), got[0].Loc[:1])
	}
	_, err = a.ValidateJSON(chain(5000, `{"v":"x"}`)) // one error, not 5000 errors with 5000-element locs
	if got := detailsOf(t, err); len(got) != 1 || got[0].Type != "recursion_depth_exceeded" {
		t.Errorf("5000 levels: %d errors", len(got))
	}
	// a tree built by the caller that is deeper than the limit is an error, not a crash
	cyc := map[string]any{"v": 1}
	cyc["right"] = cyc
	_, err = a.Validate(cyc)
	if got := detailsOf(t, err); len(got) != 1 || got[0].Type != "recursion_loop" || got[0].Input != nil {
		t.Errorf("cyclic input = %+v", got)
	}
	list := []any{nil}
	list[0] = list
	_, err = mustAdapter[any](t).Validate(list)
	if got := detailsOf(t, err); len(got) != 1 || got[0].Type != "recursion_depth_exceeded" {
		t.Errorf("cyclic list into any = %+v", got)
	}
}

func TestDecoderIsConcurrentSafe(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dOrder](t)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				o, err := a.ValidateJSON([]byte(fmt.Sprintf(`{"id": %d, "items": [{"name": "n", "price": %d.5}]}`, i, i)))
				if err != nil || o.ID != int32(i) || o.Items[0].Price != float64(i)+0.5 {
					t.Errorf("i=%d: %+v %v", i, o, err)
					return
				}
				if _, err := a.ValidateJSON([]byte(`{"id": "x"}`)); err == nil {
					t.Error("want error")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestDuplicateKeysLastWins(t *testing.T) {
	t.Parallel()
	v, err := mustAdapter[vModel](t).ValidateJSON([]byte(`{"a": 1, "b": 5, "a": 2}`))
	if err != nil || v.A != 2 || v.B != 5 {
		t.Errorf("v = %+v, %v", v, err)
	}
}

func TestTypeAdapterDumpJSON(t *testing.T) {
	t.Parallel()
	a := mustAdapter[dOrder](t)
	o, err := a.ValidateJSON([]byte(`{"id": 1, "items": [{"name": "n", "price": 2}]}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.DumpJSON(o)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"id":1,"items":[{"name":"n","price":2.0,"tax":null,"tags":[]}]}` {
		t.Errorf("DumpJSON = %s", b)
	}
	if _, err := NewTypeAdapter[chan int](); err == nil {
		t.Error("an unsupported type must be an error")
	}
}

func TestScalarRootAndPointers(t *testing.T) {
	t.Parallel()
	if v, err := mustAdapter[*int](t).ValidateJSON([]byte(`null`)); err != nil || v != nil {
		t.Errorf("null into *int = %v, %v", v, err)
	}
	if v, err := mustAdapter[*int](t).ValidateJSON([]byte(`5`)); err != nil || *v != 5 {
		t.Errorf("5 into *int = %v, %v", v, err)
	}
	if v, err := mustAdapter[[]*int](t).ValidateJSON([]byte(`[1, null]`)); err != nil || *v[0] != 1 || v[1] != nil {
		t.Errorf("[]*int = %v, %v", v, err)
	}
	if v, err := mustAdapter[[]int](t).ValidateJSON([]byte(`[]`)); err != nil || v == nil {
		t.Errorf("[] into []int = %#v, %v (want an empty, non-nil slice)", v, err)
	}
	if _, err := mustAdapter[int](t).ValidateJSON([]byte(``)); err == nil {
		t.Error("empty input")
	} else if got := detailsOf(t, err); got[0].Type != "json_invalid" || got[0].Ctx["error"] != "Expecting value" {
		t.Errorf("empty = %+v", got)
	}
}

func TestErrorsSerializeLikeFastAPI(t *testing.T) {
	t.Parallel()
	_, err := mustAdapter[dOrder](t).ValidateJSON([]byte(`{"id": "x", "items": [{"name": 1, "price": 1e400}, {"name": "n", "price": 2}], "z": 1}`))
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatal(err)
	}
	body, err := AppendJSONable(nil, map[string]any{"detail": ve.Errors()})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"detail":[{"type":"int_parsing","loc":["id"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"x"},` +
		`{"type":"string_type","loc":["items",0,"name"],"msg":"Input should be a valid string","input":1}]}`
	if string(body) != want {
		t.Errorf("422 body =\n%s\nwant\n%s", body, want)
	}
	// the input of a missing error is the whole object, in input order
	_, err = mustAdapter[dOrder](t).ValidateJSON([]byte(`{"items": [], "zz": [1, 2.5, {"b": 1, "a": null}]}`))
	if !errors.As(err, &ve) {
		t.Fatal(err)
	}
	body, _ = AppendJSONable(nil, ve.Errors())
	if want := `[{"type":"missing","loc":["id"],"msg":"Field required","input":{"items":[],"zz":[1,2.5,{"b":1,"a":null}]}}]`; string(body) != want {
		t.Errorf("body = %s\nwant %s", body, want)
	}
}

type dNamed string

func (n *dNamed) Validate() error {
	if *n == "bad" {
		return errors.New("bad name")
	}
	return nil
}

func TestValidateHookOnNamedScalar(t *testing.T) {
	t.Parallel()
	a := mustAdapter[[]dNamed](t)
	if _, err := a.ValidateJSON([]byte(`["ok", "fine"]`)); err != nil {
		t.Fatal(err)
	}
	_, err := a.ValidateJSON([]byte(`["ok", "bad", 5]`))
	got := detailsOf(t, err)
	if len(got) != 2 || got[0].Type != "value_error" || !reflect.DeepEqual(got[0].Loc, Loc{1}) ||
		got[0].Input != "bad" || got[1].Type != "string_type" {
		t.Errorf("errs = %+v", got)
	}
}

func TestLiteralTagDecoding(t *testing.T) {
	t.Parallel()
	type lit struct {
		S *string  `json:"s" enum:"a,b"`
		N int8     `json:"n" enum:"1,2" default:"1"`
		F float64  `json:"f" enum:"1.5,2.5" default:"1.5"`
		L []string `json:"l" default:"[]"`
	}
	a := mustAdapter[lit](t)
	v, err := a.ValidateJSON([]byte(`{"s": "b", "n": 2.0, "f": 2.5}`))
	if err != nil || *v.S != "b" || v.N != 2 || v.F != 2.5 {
		t.Fatalf("v = %+v, %v", v, err)
	}
	v, err = a.ValidateJSON([]byte(`{"s": null, "n": true}`))
	if err != nil || v.S != nil || v.N != 1 {
		t.Errorf("v = %+v, %v", v, err)
	}
	_, err = a.ValidateJSON([]byte(`{"s": "c", "n": "1", "f": 2}`))
	got := detailsOf(t, err)
	if len(got) != 3 || got[0].Msg != "Input should be 'a' or 'b'" || got[1].Msg != "Input should be 1 or 2" ||
		got[2].Msg != "Input should be 1.5 or 2.5" {
		t.Errorf("errs = %+v", got)
	}
}

func TestDecodeTimeAndDuration(t *testing.T) {
	t.Parallel()
	type tm struct {
		At   time.Time     `json:"at"`
		Span time.Duration `json:"span"`
	}
	a := mustAdapter[tm](t)
	v, err := a.ValidateJSON([]byte(`{"at": 1700000000, "span": 90.5}`))
	if err != nil || !v.At.Equal(time.Unix(1700000000, 0)) || v.At.Location() != time.UTC || v.Span != 90500*time.Millisecond {
		t.Fatalf("v = %+v, %v", v, err)
	}
	v, err = a.ValidateJSON([]byte(`{"at": "2024-02-29T12:30:00+09:00", "span": "PT1H"}`))
	if _, off := v.At.Zone(); err != nil || off != 9*3600 || v.Span != time.Hour {
		t.Fatalf("v = %+v, %v", v, err)
	}
	v, err = a.ValidateJSON([]byte(`{"at": "2024-02-29", "span": "01:02:03"}`))
	if err != nil || !IsNaive(v.At) || v.At.Day() != 29 {
		t.Errorf("v = %+v, %v", v, err)
	}
	_, err = a.ValidateJSON([]byte(`{"at": 1e20, "span": 1e20}`))
	got := detailsOf(t, err)
	if len(got) != 2 || got[0].Type != "datetime_parsing" || got[1].Type != "time_delta_parsing" {
		t.Errorf("errs = %+v", got)
	}
}
