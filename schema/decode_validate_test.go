package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The golden file covers the common shapes of model_validator(mode="after")
// (constraint_golden_test.go: hkPlain, hkCustom, hkNested, hkWrap ...). These tests
// cover what has no Python equivalent or needs a hand-written expectation.

// hookModel counts how many times Validate runs and fails on demand.
type hookModel struct {
	A    int    `json:"a"`
	Fail string `json:"fail"`
}

var hookModelCalls int

func (m *hookModel) Validate() error {
	hookModelCalls++
	switch m.Fail {
	case "plain":
		return errors.New("plain failure")
	case "wrapped":
		return fmt.Errorf("while checking: %w", NewCustomError("wrapped_custom", "custom {x}", map[string]any{"x": 1}))
	case "join":
		return errors.Join(errors.New("first"), NewCustomError("second_type", "second", nil),
			NewValidationError(NewErrorDetailAt("greater_than", Loc{"a"}, 1, map[string]any{"gt": 3})))
	case "joinwrap":
		return fmt.Errorf("two problems: %w and %w", errors.New("one"), errors.New("two"))
	case "emptyve":
		return NewValidationError()
	case "panic":
		panic("boom in Validate")
	}
	return nil
}

func decodeHookModel(t *testing.T, fail string) ([]ErrorDetail, int) {
	t.Helper()
	ta, err := NewTypeAdapter[hookModel]()
	if err != nil {
		t.Fatal(err)
	}
	hookModelCalls = 0
	_, err = ta.Validate(map[string]any{"a": int64(1), "fail": fail})
	return errsOf(t, err), hookModelCalls
}

// The tests below share hookModelCalls, so they must not run in parallel.

func TestValidateHookErrorMapping(t *testing.T) {
	// a plain error: value_error, the error itself in ctx, the input of the model
	errs, calls := decodeHookModel(t, "plain")
	if calls != 1 || len(errs) != 1 {
		t.Fatalf("calls %d errors %+v", calls, errs)
	}
	e := errs[0]
	if e.Type != "value_error" || e.Msg != "Value error, plain failure" || len(e.Loc) != 0 {
		t.Errorf("plain: %+v", e)
	}
	if err, ok := e.Ctx["error"].(error); !ok || err.Error() != "plain failure" {
		t.Errorf("ctx.error = %#v", e.Ctx["error"])
	}
	if in, ok := e.Input.(map[string]any); !ok || in["fail"] != "plain" {
		t.Errorf("input = %#v", e.Input)
	}
	// the JSON of the ctx is what FastAPI sends: {} for an exception
	if b, _ := json.Marshal(e); !strings.Contains(string(b), `"ctx":{"error":{}}`) {
		t.Errorf("json = %s", b)
	}

	// an error wrapping a custom error is read as the custom error
	errs, _ = decodeHookModel(t, "wrapped")
	if len(errs) != 1 || errs[0].Type != "wrapped_custom" || errs[0].Msg != "custom 1" || errs[0].Ctx["x"] != 1 {
		t.Errorf("wrapped: %+v", errs)
	}

	// joined errors are several errors, in order; a nested ValidationError keeps its own
	errs, _ = decodeHookModel(t, "join")
	got := summary(errs)
	want := []string{
		`value_error []: Value error, first`,
		`second_type []: second`,
		`greater_than ["a"]: Input should be greater than 3`,
	}
	if !equalStrings(got, want) {
		t.Errorf("join: got %v want %v", got, want)
	}
	if errs[1].Ctx != nil {
		t.Errorf("a custom error without ctx has no ctx: %+v", errs[1])
	}

	// fmt.Errorf with several %w is joined too
	errs, _ = decodeHookModel(t, "joinwrap")
	if got := summary(errs); !equalStrings(got, []string{"value_error []: Value error, one", "value_error []: Value error, two"}) {
		t.Errorf("joinwrap: %v", got)
	}

	// a ValidationError without errors is still an error
	errs, _ = decodeHookModel(t, "emptyve")
	if len(errs) != 1 || errs[0].Type != "value_error" {
		t.Errorf("emptyve: %+v", errs)
	}
}

func TestValidateHookPanicPropagates(t *testing.T) {
	defer func() {
		if r := recover(); r != "boom in Validate" {
			t.Errorf("recover() = %v, want the panic of Validate", r)
		}
	}()
	decodeHookModel(t, "panic")
	t.Fatal("no panic")
}

func TestValidateHookIsCalledOnlyOnSuccess(t *testing.T) {
	ta, err := NewTypeAdapter[struct {
		Items []hookModel `json:"items"`
		One   *hookModel  `json:"one"`
		X     int8        `json:"x" ge:"1"`
	}]()
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]any{"a": int64(1), "fail": ""}
	bad := map[string]any{"a": "x", "fail": ""}
	hookModelCalls = 0
	_, err = ta.Validate(map[string]any{"items": []any{ok, bad, ok}, "one": ok, "x": int64(1)})
	if got := summary(errsOf(t, err)); !equalStrings(got, []string{`int_parsing ["items",1,"a"]: Input should be a valid integer, unable to parse string as an integer`}) {
		t.Errorf("got %v", got)
	}
	// the two valid items and the pointer are validated; the item with an error is not
	if hookModelCalls != 3 {
		t.Errorf("Validate ran %d times, want 3", hookModelCalls)
	}
	// the errors of a value are located at its own path
	hookModelCalls = 0
	_, err = ta.Validate(map[string]any{
		"items": []any{map[string]any{"a": int64(1), "fail": "plain"}},
		"one":   map[string]any{"a": int64(1), "fail": "plain"}, "x": int64(0)})
	got := summary(errsOf(t, err))
	want := []string{
		`value_error ["items",0]: Value error, plain failure`,
		`value_error ["one"]: Value error, plain failure`,
		`greater_than_equal ["x"]: Input should be greater than or equal to 1`,
	}
	if !equalStrings(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestValidateHookIsNotCalledOnDefaults(t *testing.T) {
	type M struct {
		V hookModel `json:"v" default:"{\"a\":1,\"fail\":\"plain\"}"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatalf("a default is not validated, so it cannot be a definition error: %v", err)
	}
	hookModelCalls = 0
	m, err := ta.Validate(map[string]any{})
	if err != nil || m.V.Fail != "plain" || hookModelCalls != 0 {
		t.Errorf("default: %+v %v (calls %d)", m, err, hookModelCalls)
	}
	// a value that is given is validated
	_, err = ta.Validate(map[string]any{"v": map[string]any{"a": int64(1), "fail": "plain"}})
	if len(errsOf(t, err)) != 1 {
		t.Errorf("given value: %v", err)
	}
}

// vValueRecv has Validate on the value receiver, vPtrRecv on the pointer receiver.
type vValueRecv struct {
	N int `json:"n"`
}

func (v vValueRecv) Validate() error {
	if v.N < 0 {
		return errors.New("negative")
	}
	return nil
}

type vPtrRecv struct {
	N int `json:"n"`
}

func (v *vPtrRecv) Validate() error {
	if v.N < 0 {
		return errors.New("negative")
	}
	return nil
}

// vNamed is a named scalar with a hook (pydantic: an AfterValidator on the type).
type vNamed string

func (n vNamed) Validate() error {
	if !strings.HasPrefix(string(n), "ok") {
		return NewCustomError("bad_prefix", "must start with {prefix}", map[string]any{"prefix": "ok"})
	}
	return nil
}

func TestValidateHookReceiversAndKinds(t *testing.T) {
	t.Parallel()
	type M struct {
		A vValueRecv          `json:"a"`
		B vPtrRecv            `json:"b"`
		C *vPtrRecv           `json:"c"`
		D Opt[vValueRecv]     `json:"d"`
		E map[string]vPtrRecv `json:"e"`
		F vNamed              `json:"f"`
		G []vNamed            `json:"g"`
	}
	node, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range node.Fields {
		inner := f.Type
		for inner.Kind == KindPtr || inner.Kind == KindOpt || inner.Kind == KindSlice || inner.Kind == KindMap {
			inner = inner.Elem
		}
		if !inner.Hooks.Validate {
			t.Errorf("%s: Hooks.Validate is false", f.Name)
		}
	}
	ta, _ := NewTypeAdapter[M]()
	neg := map[string]any{"n": int64(-1)}
	_, err = ta.Validate(map[string]any{
		"a": neg, "b": neg, "c": neg, "d": neg, "e": map[string]any{"k": neg}, "f": "nope", "g": []any{"ok1", "bad"},
	})
	got := summary(errsOf(t, err))
	want := []string{
		`value_error ["a"]: Value error, negative`,
		`value_error ["b"]: Value error, negative`,
		`value_error ["c"]: Value error, negative`,
		`value_error ["d"]: Value error, negative`,
		`value_error ["e","k"]: Value error, negative`,
		`bad_prefix ["f"]: must start with ok`,
		`bad_prefix ["g",1]: must start with ok`,
	}
	if !equalStrings(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// everything valid
	ok := map[string]any{"n": int64(1)}
	if _, err := ta.Validate(map[string]any{"a": ok, "b": ok, "c": nil, "d": nil, "e": map[string]any{}, "f": "ok", "g": []any{}}); err != nil {
		t.Errorf("valid: %v", err)
	}
}

// vJSON is filled by UnmarshalJSON and then validated.
type vJSON struct{ N int }

func (v *vJSON) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	v.N = n
	return nil
}

func (v *vJSON) Validate() error {
	if v.N > 10 {
		return errors.New("too big")
	}
	return nil
}

// vText is read by UnmarshalText and then validated.
type vText struct{ s string }

func (v *vText) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		return errors.New("empty")
	}
	v.s = string(b)
	return nil
}

func (v *vText) Validate() error {
	if v.s == "bad" {
		return errors.New("bad text")
	}
	return nil
}

func TestValidateHookAfterUnmarshalers(t *testing.T) {
	t.Parallel()
	type M struct {
		J vJSON `json:"j"`
		T vText `json:"t"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	m, err := ta.Validate(map[string]any{"j": int64(5), "t": "fine"})
	if err != nil || m.J.N != 5 || m.T.s != "fine" {
		t.Fatalf("%+v %v", m, err)
	}
	_, err = ta.Validate(map[string]any{"j": int64(50), "t": "bad"})
	got := summary(errsOf(t, err))
	want := []string{`value_error ["j"]: Value error, too big`, `value_error ["t"]: Value error, bad text`}
	if !equalStrings(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	// an error of the unmarshaler is the error, and Validate does not run on top of it
	_, err = ta.Validate(map[string]any{"j": "x", "t": ""})
	got = summary(errsOf(t, err))
	want = []string{`value_error ["j"]: Value error, json: cannot unmarshal string into Go value of type int`, `value_error ["t"]: Value error, empty`}
	if !equalStrings(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

// JSON Schema hooks (P1-05/06; the generator that calls them is P1-07).

type schemaReplace struct{ A int }

func (schemaReplace) JSONSchema(mode Mode) map[string]any {
	return map[string]any{"type": "object", "title": fmt.Sprint("mode", int(mode))}
}

type schemaExtendPtr struct{ s string }

func (*schemaExtendPtr) JSONSchemaExtra(Mode) map[string]any {
	return map[string]any{"format": "password", "writeOnly": true}
}

type schemaBoth struct{ s string }

func (*schemaBoth) JSONSchema(Mode) map[string]any     { return map[string]any{"type": "string"} }
func (schemaBoth) JSONSchemaExtra(Mode) map[string]any { return map[string]any{"x-extra": 1} }

func (schemaBoth) UnmarshalText([]byte) error { return nil }

func TestJSONSchemaHooksAreDetected(t *testing.T) {
	t.Parallel()
	node := func(typ reflect.Type) *Type {
		n, err := Compile(typ)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	r, e := jsonSchemaHooks(node(reflect.TypeFor[schemaReplace]()))
	if r == nil || e != nil {
		t.Fatalf("replace: %v %v", r, e)
	}
	if got := r.JSONSchema(ModeSerialization); got["title"] != "mode1" {
		t.Errorf("JSONSchema(mode) = %v", got)
	}
	r, e = jsonSchemaHooks(node(reflect.TypeFor[schemaExtendPtr]()))
	if r != nil || e == nil || e.JSONSchemaExtra(ModeValidation)["format"] != "password" {
		t.Fatalf("extend (pointer receiver): %v %v", r, e)
	}
	r, e = jsonSchemaHooks(node(reflect.TypeFor[schemaBoth]()))
	if r == nil || e == nil {
		t.Fatalf("both: %v %v", r, e)
	}
	r, e = jsonSchemaHooks(node(reflect.TypeFor[int]()))
	if r != nil || e != nil {
		t.Fatalf("none: %v %v", r, e)
	}
}
