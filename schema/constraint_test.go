package schema

import (
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// errsOf returns the errors of a *ValidationError, or nil.
func errsOf(t *testing.T, err error) []ErrorDetail {
	t.Helper()
	if err == nil {
		return nil
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want *ValidationError, got %T: %v", err, err)
	}
	return ve.Errors()
}

// summary is "type loc: msg" per error, for compact assertions.
func summary(es []ErrorDetail) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Type + " " + locString(e.Loc) + ": " + e.Msg
	}
	return out
}

func locString(l Loc) string {
	b, _ := json.Marshal(l)
	return string(b)
}

func equalStrings(a, b []string) bool { return reflect.DeepEqual(a, b) }

func TestConstraintMessagesAndCtx(t *testing.T) {
	t.Parallel()
	type M struct {
		Port  int8          `json:"port" ge:"1" le:"100"`
		Big   uint64        `json:"big" ge:"1"`
		Ratio float64       `json:"ratio" gt:"0" lt:"1"`
		When  time.Time     `json:"when" gt:"1577836800"`
		Span  time.Duration `json:"span" le:"90061"`
		Name  string        `json:"name" min_length:"1" max_length:"3" pattern:"^[a-z]+$"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ta.Validate(map[string]any{
		"port": int64(0), "big": "18446744073709551616", "ratio": 1.0,
		"when": "2019-12-31T00:00:00Z", "span": "P2D", "name": "ABCD",
	})
	got := errsOf(t, err)
	want := []string{
		`greater_than_equal ["port"]: Input should be greater than or equal to 1`,
		`less_than_equal ["big"]: Input should be less than or equal to 18446744073709551615`,
		`less_than ["ratio"]: Input should be less than 1`,
		`greater_than ["when"]: Input should be greater than 2020-01-01T00:00:00Z`,
		`less_than_equal ["span"]: Input should be less than or equal to 1 day and 1 hour and 1 minute and 1 second`,
		`string_too_long ["name"]: String should have at most 3 characters`,
	}
	if !equalStrings(summary(got), want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(summary(got), "\n"), strings.Join(want, "\n"))
	}
	// the ctx values have the types pydantic gives them
	ctxType := func(i int, key string) string { return reflect.TypeOf(got[i].Ctx[key]).String() }
	if ctxType(0, "ge") != "int64" || ctxType(1, "le") != "uint64" || ctxType(2, "lt") != "float64" ||
		ctxType(3, "gt") != "string" || ctxType(4, "le") != "string" || ctxType(5, "max_length") != "int" {
		t.Errorf("ctx types: %+v", got)
	}
}

func TestConstraintRangeMerge(t *testing.T) {
	t.Parallel()
	// The range of the Go type is part of the constraint: the tighter bound is the one
	// reported, as for Annotated[int, Field(ge=-128, le=127), Field(ge=1)].
	type M struct {
		A int8  `json:"a" ge:"1"`
		B int8  `json:"b" le:"1000"` // looser than the type: the type's bound applies
		C uint8 `json:"c" ge:"-3"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ta.Validate(map[string]any{"a": int64(-200), "b": int64(500), "c": int64(-1)})
	want := []string{
		`greater_than_equal ["a"]: Input should be greater than or equal to 1`,
		`less_than_equal ["b"]: Input should be less than or equal to 127`,
		`greater_than_equal ["c"]: Input should be greater than or equal to 0`,
	}
	if got := summary(errsOf(t, err)); !equalStrings(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	_, err = ta.Validate(map[string]any{"a": int64(200), "b": int64(1), "c": int64(1)})
	if got := summary(errsOf(t, err)); !equalStrings(got, []string{`less_than_equal ["a"]: Input should be less than or equal to 127`}) {
		t.Fatalf("got %v", got)
	}
}

func TestConstraintListAndMapLengthSemantics(t *testing.T) {
	t.Parallel()
	type M struct {
		L []int8          `json:"l" min_length:"2" max_length:"3"`
		D map[string]int8 `json:"d" min_length:"1" max_length:"2"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	run := func(in map[string]any) []string {
		_, err := ta.Validate(in)
		return summary(errsOf(t, err))
	}
	// max_length wins over the errors of the items (which pydantic discards)
	got := run(map[string]any{"l": []any{int64(300), "x", int64(1), int64(2)}, "d": map[string]any{"a": int64(1)}})
	if !equalStrings(got, []string{`too_long ["l"]: List should have at most 3 items after validation, not 4`}) {
		t.Errorf("list max: %v", got)
	}
	// min_length is only checked when the items are all valid
	got = run(map[string]any{"l": []any{int64(300)}, "d": map[string]any{"a": int64(1)}})
	if !equalStrings(got, []string{`less_than_equal ["l",0]: Input should be less than or equal to 127`}) {
		t.Errorf("list min with item error: %v", got)
	}
	got = run(map[string]any{"l": []any{int64(1)}, "d": map[string]any{"a": int64(1)}})
	if !equalStrings(got, []string{`too_short ["l"]: List should have at least 2 items after validation, not 1`}) {
		t.Errorf("list min: %v", got)
	}
	// a dict counts the entries it stores; the count of the input is not known
	got = run(map[string]any{"l": []any{int64(1), int64(2)}, "d": map[string]any{"a": int64(1), "b": int64(300), "c": int64(2), "e": int64(3)}})
	if !equalStrings(got, []string{`too_long ["d"]: Dictionary should have at most 2 items after validation, not more`}) {
		t.Errorf("dict max: %v", got)
	}
	// the errors of the entries seen before the limit are dropped, those after are not seen
	got = run(map[string]any{"l": []any{int64(1), int64(2)}, "d": map[string]any{"a": int64(300), "b": int64(1), "c": int64(2)}})
	if !equalStrings(got, []string{`less_than_equal ["d","a"]: Input should be less than or equal to 127`}) {
		t.Errorf("dict errors then within limit: %v", got)
	}
	got = run(map[string]any{"l": []any{int64(1), int64(2)}, "d": map[string]any{}})
	if !equalStrings(got, []string{`too_short ["d"]: Dictionary should have at least 1 item after validation, not 0`}) {
		t.Errorf("dict min: %v", got)
	}
	var e ErrorDetail
	_, err = ta.Validate(map[string]any{"l": []any{int64(1), int64(2)}, "d": map[string]any{"a": int64(1), "b": int64(2), "c": int64(3)}})
	e = errsOf(t, err)[0]
	if v, present := e.Ctx["actual_length"]; !present || v != nil {
		t.Errorf("dict too_long ctx = %v, want actual_length null", e.Ctx)
	}
}

func TestConstraintDefinitionErrors(t *testing.T) {
	t.Parallel()
	type badFloatBound struct {
		N int `json:"n" gt:"0.5"`
	}
	type badTimeBound struct {
		T time.Time `json:"t" gt:"1e30"`
	}
	type badDurBound struct {
		D time.Duration `json:"d" le:"1e30"`
	}
	type two struct {
		A int `json:"a" gt:"0.5"`
		B int `json:"b" lt:"1.5"`
	}
	type viaPtr struct {
		P *int `json:"p" ge:"2.5"`
	}
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"float bound on int", reflect.TypeFor[badFloatBound](), "N: tag \"gt\": 0.5 is not an integer"},
		{"time bound out of range", reflect.TypeFor[badTimeBound](), "T: tag \"gt\": 1e30 is not a valid Unix timestamp"},
		{"duration bound out of range", reflect.TypeFor[badDurBound](), "D: tag \"le\": 1e30 seconds is out of the range"},
		{"all mistakes at once", reflect.TypeFor[two](), "B: tag \"lt\": 1.5 is not an integer"},
		{"behind a pointer", reflect.TypeFor[viaPtr](), "P: tag \"ge\": 2.5 is not an integer"},
	}
	for _, tt := range tests {
		node, err := Compile(tt.typ)
		if err != nil {
			t.Errorf("%s: Compile: %v", tt.name, err)
			continue
		}
		_, err = node.Decoder()
		var ce *CompileError
		if err == nil || !errors.As(err, &ce) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Decoder() = %v, want a CompileError containing %q", tt.name, err, tt.want)
		}
		// a check on such a node never panics and skips the broken constraint
		_ = node.Fields[0].Type.ValidateValue(reflect.Zero(node.Fields[0].Type.GoType), nil, nil)
	}
	// both mistakes of one struct are reported
	node, _ := Compile(reflect.TypeFor[two]())
	_, err := node.Decoder()
	if err == nil || !strings.Contains(err.Error(), "A: tag \"gt\"") || !strings.Contains(err.Error(), "B: tag \"lt\"") {
		t.Errorf("want both mistakes, got %v", err)
	}
	// whole floats are fine for an integer
	type whole struct {
		N int `json:"n" ge:"1.0" multiple_of:"2.0"`
	}
	if _, err := NewTypeAdapter[whole](); err != nil {
		t.Errorf("whole float bounds: %v", err)
	}
}

func TestConstraintDefaultsAreNotChecked(t *testing.T) {
	t.Parallel()
	type M struct {
		N int             `json:"n" ge:"10" default:"1"`
		S string          `json:"s" min_length:"3" default:""`
		L []int8          `json:"l" min_length:"2" default:"[]"`
		D map[string]int8 `json:"d" min_length:"1" default:"{}"`
		P *int            `json:"p" ge:"10" default:"5"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	m, err := ta.Validate(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if m.N != 1 || m.S != "" || len(m.L) != 0 || len(m.D) != 0 || m.P == nil || *m.P != 5 {
		t.Errorf("defaults not applied: %+v", m)
	}
	// a value that is given is checked
	_, err = ta.Validate(map[string]any{"n": int64(1), "s": "", "l": []any{}})
	if got := len(errsOf(t, err)); got != 3 {
		t.Errorf("%d errors, want 3: %v", got, err)
	}
}

func TestSetFromStringChecksAndUnchecked(t *testing.T) {
	t.Parallel()
	type M struct {
		N int8     `json:"n" ge:"1"`
		P *int     `json:"p" le:"5"`
		O Opt[int] `json:"o" multiple_of:"3"`
		S string   `json:"s" min_length:"2"`
		B []byte   `json:"b" max_length:"2"`
	}
	node, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	set := func(name, s string) (*ErrorDetail, reflect.Value) {
		f := node.FieldByName(name)
		dst := reflect.New(f.Type.GoType).Elem()
		return f.Type.SetFromString(dst, s), dst
	}
	if e, v := set("n", " 5 "); e != nil || v.Int() != 5 {
		t.Errorf("n=5: %v %v", e, v)
	}
	if e, v := set("n", "0"); e == nil || e.Type != "greater_than_equal" || e.Input != "0" || v.Int() != 0 {
		t.Errorf("n=0: %+v", e)
	}
	if e, v := set("n", "-200"); e == nil || e.Ctx["ge"] != int64(1) || v.Int() != 0 {
		t.Errorf("n=-200: %+v", e)
	}
	if e, _ := set("p", "6"); e == nil || e.Type != "less_than_equal" {
		t.Errorf("p=6: %+v", e)
	}
	if e, v := set("p", "5"); e != nil || v.IsNil() || v.Elem().Int() != 5 {
		t.Errorf("p=5: %v %v", e, v)
	}
	if e, _ := set("o", "4"); e == nil || e.Type != "multiple_of" {
		t.Errorf("o=4: %+v", e)
	}
	if e, v := set("o", "6"); e != nil || !v.Interface().(Opt[int]).IsSet() {
		t.Errorf("o=6: %v %v", e, v)
	}
	if e, _ := set("s", "a"); e == nil || e.Type != "string_too_short" {
		t.Errorf("s=a: %+v", e)
	}
	if e, _ := set("b", "abc"); e == nil || e.Type != "bytes_too_long" {
		t.Errorf("b=abc: %+v", e)
	}
	// the unchecked conversion is only a conversion
	f := node.FieldByName("n")
	dst := reflect.New(f.Type.GoType).Elem()
	if e := f.Type.SetFromStringUnchecked(dst, "0"); e != nil || dst.Int() != 0 {
		t.Errorf("unchecked n=0: %v", e)
	}
	if e := f.Type.SetFromStringUnchecked(dst, "x"); e == nil || e.Type != "int_parsing" {
		t.Errorf("unchecked n=x: %+v", e)
	}
	pf := node.FieldByName("p")
	pdst := reflect.New(pf.Type.GoType).Elem()
	if e := pf.Type.SetFromStringUnchecked(pdst, "99"); e != nil || *pdst.Interface().(*int) != 99 {
		t.Errorf("unchecked p=99: %v", e)
	}
}

func TestSetFromStringsSliceLengths(t *testing.T) {
	t.Parallel()
	type M struct {
		L []int8 `json:"l" min_length:"2" max_length:"3"`
	}
	node, _ := Compile(reflect.TypeFor[M]())
	f := node.FieldByName("l").Type
	check := func(ss []string, want ...string) {
		t.Helper()
		dst := reflect.New(f.GoType).Elem()
		if got := summary(f.SetFromStrings(dst, ss)); !equalStrings(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%v: got %v want %v", ss, got, want)
		}
	}
	check([]string{"1", "2"})
	check([]string{"1"}, "too_short []: List should have at least 2 items after validation, not 1")
	check([]string{"1", "x", "3", "4"}, "too_long []: List should have at most 3 items after validation, not 4")
	check([]string{"1", "x"}, "int_parsing [1]: Input should be a valid integer, unable to parse string as an integer")
}

func TestConstraintPatternUnicodeAndSearch(t *testing.T) {
	t.Parallel()
	type M struct {
		D string `json:"d" pattern:"^\\d+$"`
		S string `json:"s" pattern:"an"`
		W string `json:"w" pattern:"^\\w+$"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ta.Validate(map[string]any{"d": "٣٣", "s": "banana", "w": "日本語_1"}); err != nil {
		t.Errorf("unicode classes and search: %v", err)
	}
	_, err = ta.Validate(map[string]any{"d": "1a", "s": "xyz", "w": "a b"})
	got := errsOf(t, err)
	if len(got) != 3 || got[0].Ctx["pattern"] != "^\\d+$" || got[0].Msg != `String should match pattern '^\d+$'` {
		t.Errorf("got %+v", got)
	}
}

func TestConstraintTextTypeChecksTheText(t *testing.T) {
	t.Parallel()
	type M struct {
		C laxText `json:"c" min_length:"3" pattern:"^[a-z]+$"`
	}
	node, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	f := node.FieldByName("c").Type
	dst := reflect.New(f.GoType).Elem()
	if e := f.SetFromString(dst, "ab"); e == nil || e.Type != "string_too_short" || e.Input != "ab" {
		t.Errorf("short: %+v", e)
	}
	if e := f.SetFromString(dst, "ab1"); e == nil || e.Type != "string_pattern_mismatch" {
		t.Errorf("pattern: %+v", e)
	}
	if e := f.SetFromString(dst, "abc"); e != nil {
		t.Errorf("ok: %v", e)
	}
	// ValidateValue reads the text from input, or from MarshalText
	if errs := f.ValidateValue(dst, "ab", nil); len(errs) != 1 || errs[0].Type != "string_too_short" {
		t.Errorf("ValidateValue: %+v", errs)
	}
}

// jsonLen is a type filled by UnmarshalJSON: the constraints are checked on the value
// it stores.
type jsonLen []string

func (j *jsonLen) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*j = strings.Split(s, ",")
	return nil
}

func TestConstraintOnJSONUnmarshalerType(t *testing.T) {
	t.Parallel()
	type M struct {
		J jsonLen `json:"j" max_length:"2"`
	}
	ta, err := NewTypeAdapter[M]()
	if err != nil {
		t.Fatal(err)
	}
	if m, err := ta.Validate(map[string]any{"j": "a,b"}); err != nil || len(m.J) != 2 {
		t.Fatalf("%v %v", m, err)
	}
	_, err = ta.Validate(map[string]any{"j": "a,b,c"})
	if got := summary(errsOf(t, err)); !equalStrings(got, []string{`too_long ["j"]: List should have at most 2 items after validation, not 3`}) {
		t.Errorf("got %v", got)
	}
}

func TestValidateValue(t *testing.T) {
	t.Parallel()
	type M struct {
		N int            `json:"n" ge:"1"`
		P *int           `json:"p" ge:"1"`
		O Opt[int]       `json:"o" ge:"1"`
		S []string       `json:"s" min_length:"1"`
		D map[string]int `json:"d" max_length:"1"`
		T time.Time      `json:"t" lt:"1577836800"`
		E hkEven         `json:"e" ge:"2"`
		U url.URL        `json:"u" max_length:"20"`
	}
	node, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	of := func(name string) *Type { return node.FieldByName(name).Type }
	one := 1
	zero := 0
	tests := []struct {
		name  string
		field string
		v     any
		input any
		want  []string
	}{
		{"ok", "n", 1, nil, nil},
		{"violation uses the value as input", "n", 0, nil, []string{`greater_than_equal ["x","n"]: Input should be greater than or equal to 1`}},
		{"nil pointer passes", "p", (*int)(nil), nil, nil},
		{"pointer to violation", "p", &zero, nil, []string{`greater_than_equal ["x","n"]: Input should be greater than or equal to 1`}},
		{"pointer ok", "p", &one, nil, nil},
		{"opt unset passes", "o", Opt[int]{}, nil, nil},
		{"opt null passes", "o", Null[int](), nil, nil},
		{"opt violation", "o", Some(0), nil, []string{`greater_than_equal ["x","n"]: Input should be greater than or equal to 1`}},
		{"slice too short", "s", []string{}, nil, []string{`too_short ["x","n"]: List should have at least 1 item after validation, not 0`}},
		{"map too long", "d", map[string]int{"a": 1, "b": 2}, nil, []string{`too_long ["x","n"]: Dictionary should have at most 1 item after validation, not more`}},
		{"time", "t", time.Unix(1577836801, 0).UTC(), nil, []string{`less_than ["x","n"]: Input should be less than 2020-01-01T00:00:00Z`}},
		{"constraint before hook", "e", hkEven(1), nil, []string{`greater_than_equal ["x","n"]: Input should be greater than or equal to 2`}},
		{"hook", "e", hkEven(3), nil, []string{`value_error ["x","n"]: Value error, not even`}},
		{"hook ok", "e", hkEven(4), nil, nil},
		{"url", "u", url.URL{Scheme: "http", Host: "example.com", Path: "/a/very/long/path/indeed"}, nil, []string{`too_long ["x","n"]: Value should have at most 20 items after validation, not 42`}},
	}
	for _, tt := range tests {
		got := of(tt.field).ValidateValue(reflect.ValueOf(tt.v), tt.input, Loc{"x", "n"})
		if !equalStrings(summary(got), tt.want) && (len(got) != 0 || tt.want != nil) {
			t.Errorf("%s: got %v want %v", tt.name, summary(got), tt.want)
		}
	}
	// input: the raw value the caller converted from
	es := of("n").ValidateValue(reflect.ValueOf(0), "0", nil)
	if len(es) != 1 || es[0].Input != "0" || len(es[0].Loc) != 0 {
		t.Errorf("input: %+v", es)
	}
	es = of("n").ValidateValue(reflect.ValueOf(0), nil, nil)
	if len(es) != 1 || es[0].Input != 0 {
		t.Errorf("default input: %+v", es)
	}
	// ValidateHook alone skips the constraints
	if es := of("e").ValidateHook(reflect.ValueOf(hkEven(1)), nil, nil); len(es) != 1 || es[0].Type != "value_error" {
		t.Errorf("ValidateHook: %+v", es)
	}
	if es := of("n").ValidateHook(reflect.ValueOf(0), nil, nil); es != nil {
		t.Errorf("ValidateHook without a hook: %+v", es)
	}
}

func TestURLLengthIsApproximatelyPydantics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want int
	}{
		{"http://example.com", 19}, // "/" is added
		{"http://example.com/", 19},
		{"http://example.com:80/a", 20}, // the default port is dropped
		{"https://example.com:8443/a", 26},
		{"http://a.co/é", 18}, // the path is percent-encoded
		{"mailto:a@b.c", 12},
		{"http://a.co?x=1", 16},
	}
	for _, tt := range tests {
		u, err := url.Parse(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := urlLength(u); got != tt.want {
			t.Errorf("urlLength(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestConstraintPlanIsCached(t *testing.T) {
	t.Parallel()
	type M struct {
		N int `json:"n" ge:"1"`
	}
	node, _ := Compile(reflect.TypeFor[M]())
	n := node.FieldByName("n").Type
	p1, err := planOf(n)
	p2, _ := planOf(n)
	if err != nil || p1 == nil || p1 != p2 {
		t.Fatalf("plans: %p %p %v", p1, p2, err)
	}
	if p, err := planOf(node); p != nil || err != nil { // no constraints
		t.Errorf("node without constraints: %v %v", p, err)
	}
}

func TestConstraintChecksDoNotAllocateOnSuccess(t *testing.T) {
	type M struct {
		I   int8          `json:"i" ge:"1" le:"100" multiple_of:"2"`
		U   uint64        `json:"u" gt:"1"`
		F   float64       `json:"f" ge:"0.5" multiple_of:"0.25"`
		F32 float32       `json:"f32" le:"100"`
		S   string        `json:"s" min_length:"2" max_length:"8" pattern:"^[a-z]+$"`
		B   []byte        `json:"b" max_length:"8"`
		T   time.Time     `json:"t" gt:"1577836800"`
		D   time.Duration `json:"d" le:"3600"`
	}
	node, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{"i": "10", "u": "5", "f": "1.5", "f32": "5.5", "s": "abc", "b": "abc", "t": "2021-01-01T00:00:00Z", "d": "PT5S"}
	for name, in := range cases {
		typ := node.FieldByName(name).Type
		dst := reflect.New(typ.GoType).Elem()
		// warm up (regexp machines, the plan cache)
		if e := typ.SetFromString(dst, in); e != nil {
			t.Fatalf("%s=%q: %v", name, in, e)
		}
		got := testing.AllocsPerRun(100, func() { _ = typ.SetFromString(dst, in) })
		// what the conversion alone costs (a []byte copy, the parsing of a URL ...): the
		// checks add nothing to it
		base := testing.AllocsPerRun(100, func() { _ = typ.SetFromStringUnchecked(dst, in) })
		if got > base {
			t.Errorf("%s: %v allocs with the checks, %v without", name, got, base)
		}
	}
}
