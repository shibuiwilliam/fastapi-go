package schema

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestErrorCatalog(t *testing.T) {
	t.Parallel()
	types := errorTypes()
	// 112 types of pydantic-core 2.50.5 + the 9 ip_* types of pydantic's Python layer
	if len(types) != 121 {
		t.Errorf("%d error types, want 121", len(types))
	}
	seen := map[string]bool{}
	for _, typ := range types {
		if seen[typ] {
			t.Errorf("duplicate type %q", typ)
		}
		seen[typ] = true
		tmpl, ok := errorTemplate(typ)
		if !ok || tmpl == "" {
			t.Errorf("%s: template %q, %v", typ, tmpl, ok)
		}
		// every {placeholder} of a template is a ctx key or {expected_plural}
		keys := ErrorCtxKeys(typ)
		for rest := tmpl; ; {
			i := strings.IndexByte(rest, '{')
			if i < 0 {
				break
			}
			j := strings.IndexByte(rest[i:], '}')
			name := rest[i+1 : i+j]
			rest = rest[i+j:]
			found := name == "expected_plural"
			for _, k := range keys {
				found = found || k == name
			}
			if !found {
				t.Errorf("%s: placeholder {%s} is not a ctx key %v", typ, name, keys)
			}
		}
	}
	// the ones FastAPI reports every day
	for _, typ := range []string{"missing", "extra_forbidden", "model_attributes_type", "int_parsing", "int_from_float",
		"float_parsing", "bool_parsing", "uuid_parsing", "datetime_from_date_parsing", "time_delta_parsing", "list_type",
		"dict_type", "string_type", "literal_error", "enum", "too_short", "too_long", "string_too_short", "string_pattern_mismatch",
		"greater_than", "multiple_of", "value_error", "json_invalid", "finite_number", "ip_any_address"} {
		if !seen[typ] {
			t.Errorf("type %q is not in the catalog", typ)
		}
	}
}

func TestErrorCtxKeysOrder(t *testing.T) {
	t.Parallel()
	for typ, want := range map[string][]string{
		"too_short":              {"field_type", "min_length", "actual_length"},
		"too_long":               {"field_type", "max_length", "actual_length"},
		"union_tag_invalid":      {"discriminator", "tag", "expected_tags"},
		"timezone_offset":        {"tz_expected", "tz_actual"},
		"bytes_invalid_encoding": {"encoding", "encoding_error"},
		"missing":                nil,
		"nonexistent":            nil,
	} {
		if got := ErrorCtxKeys(typ); !reflect.DeepEqual(got, want) {
			t.Errorf("ErrorCtxKeys(%q) = %v, want %v", typ, got, want)
		}
	}
	// the result is a copy
	k := ErrorCtxKeys("too_short")
	k[0] = "changed"
	if ErrorCtxKeys("too_short")[0] != "field_type" {
		t.Error("ErrorCtxKeys returns the table itself")
	}
}

func TestNewErrorDetail(t *testing.T) {
	t.Parallel()
	d := NewErrorDetail("missing", nil, nil)
	if d.Type != "missing" || d.Msg != "Field required" || d.Loc == nil || len(d.Loc) != 0 || d.Ctx != nil || d.Input != nil {
		t.Errorf("%+v", d)
	}
	// ctx given for a type without ctx is dropped
	if d := NewErrorDetail("missing", nil, map[string]any{"x": 1}); d.Ctx != nil {
		t.Errorf("ctx %v", d.Ctx)
	}
	d = NewErrorDetail("too_short", []any{}, map[string]any{"field_type": "List", "min_length": 2, "actual_length": 1})
	if d.Msg != "List should have at least 2 items after validation, not 1" || d.Ctx["min_length"] != 2 {
		t.Errorf("%+v", d)
	}
	// a nil actual_length is "more"
	d = NewErrorDetail("too_long", nil, map[string]any{"field_type": "Set", "max_length": 1, "actual_length": nil})
	if d.Msg != "Set should have at most 1 item after validation, not more" {
		t.Errorf("%q", d.Msg)
	}
	// value_error renders the error text, nil as None
	d = NewErrorDetail("value_error", "x", map[string]any{"error": errors.New("boom")})
	if d.Msg != "Value error, boom" {
		t.Errorf("%q", d.Msg)
	}
	if d := NewErrorDetail("value_error", "x", map[string]any{"error": nil}); d.Msg != "Value error, None" {
		t.Errorf("%q", d.Msg)
	}
	defer func() {
		if recover() == nil {
			t.Error("an unknown type must panic")
		}
	}()
	NewErrorDetail("no_such_type", nil, nil)
}

func TestErrorMessageNumbers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		typ  string
		ctx  map[string]any
		want string
	}{
		{"greater_than", map[string]any{"gt": 0.0}, "Input should be greater than 0"},
		{"greater_than", map[string]any{"gt": 0.5}, "Input should be greater than 0.5"},
		{"less_than", map[string]any{"lt": 1e20}, "Input should be less than 100000000000000000000"},
		{"less_than", map[string]any{"lt": 1e-7}, "Input should be less than 0.0000001"},
		{"less_than", map[string]any{"lt": math.Copysign(0, -1)}, "Input should be less than -0"},
		{"less_than", map[string]any{"lt": math.Inf(1)}, "Input should be less than inf"},
		{"less_than", map[string]any{"lt": math.NaN()}, "Input should be less than NaN"},
		{"less_than_equal", map[string]any{"le": uint64(math.MaxUint64)}, "Input should be less than or equal to 18446744073709551615"},
		{"less_than_equal", map[string]any{"le": int8(-3)}, "Input should be less than or equal to -3"},
		{"less_than_equal", map[string]any{"le": float32(0.5)}, "Input should be less than or equal to 0.5"},
		{"less_than_equal", map[string]any{"le": "2020-01-01"}, "Input should be less than or equal to 2020-01-01"},
		{"string_too_short", map[string]any{"min_length": 1}, "String should have at least 1 character"},
		{"string_too_short", map[string]any{"min_length": uint64(1)}, "String should have at least 1 character"},
		{"string_too_short", map[string]any{"min_length": 0}, "String should have at least 0 characters"},
	} {
		got, ok := ErrorMessage(c.typ, c.ctx)
		if !ok || got != c.want {
			t.Errorf("%s %v: %q, want %q", c.typ, c.ctx, got, c.want)
		}
	}
	if _, ok := ErrorMessage("no_such_type", nil); ok {
		t.Error("unknown type reported as known")
	}
}

func TestPyRepr(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    any
		want string
	}{
		{nil, "None"}, {true, "True"}, {false, "False"}, {5, "5"}, {int8(-3), "-3"}, {uint64(math.MaxUint64), "18446744073709551615"},
		{1.0, "1.0"}, {0.1, "0.1"}, {1e16, "1e+16"}, {1e-5, "1e-05"}, {123456789012345.0, "123456789012345.0"},
		{math.Inf(1), "inf"}, {math.Inf(-1), "-inf"}, {math.NaN(), "nan"}, {float32(1.5), "1.5"},
		{"abc", "'abc'"}, {"it's", `"it's"`}, {`say "hi"`, `'say "hi"'`}, {`it's "x"`, `'it\'s "x"'`},
		{`a\b`, `'a\\b'`}, {"a\nb\tc\r", `'a\nb\tc\r'`}, {"\x00\x7f", `'\x00\x7f'`}, {"é日本", "'é日本'"},
		{"\u200b", `'\u200b'`}, {"\u00a0", `'\xa0'`}, {"\U0001F600", "'\U0001F600'"}, {"\U000E0001", `'\U000e0001'`},
		{[]string{"a", "b"}, "['a', 'b']"}, {[]any{1, "x", nil}, "[1, 'x', None]"}, {[]any{}, "[]"},
		{map[string]any{"b": 1, "a": []any{}}, "{'a': [], 'b': 1}"}, {[]byte("hi"), "b'hi'"},
	} {
		if got := pyRepr(c.v); got != c.want {
			t.Errorf("pyRepr(%#v) = %s, want %s", c.v, got, c.want)
		}
	}
	if got := pyStr("it's"); got != "it's" {
		t.Errorf("pyStr = %q", got)
	}
	if got := pyStr(errors.New("e")); got != "e" {
		t.Errorf("pyStr(error) = %q", got)
	}
	for _, c := range []struct {
		v    any
		want string
	}{
		{nil, "NoneType"}, {"s", "str"}, {1, "int"}, {uint8(1), "int"}, {1.5, "float"}, {true, "bool"},
		{[]any{}, "list"}, {[]string{}, "list"}, {map[string]any{}, "dict"}, {[]byte{}, "bytes"},
	} {
		if got := pyTypeName(c.v); got != c.want {
			t.Errorf("pyTypeName(%#v) = %s, want %s", c.v, got, c.want)
		}
	}
}

func TestExpectedRepr(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		vs   []any
		want string
	}{
		{[]any{"x"}, "'x'"},
		{[]any{"red", "green"}, "'red' or 'green'"},
		{[]any{1, 2, 3}, "1, 2 or 3"},
		{[]any{1, "b"}, "1 or 'b'"},
		{[]any{"it's", `say "hi"`, `a\b`, nil, true}, `"it's", 'say "hi"', 'a\\b', None or True`},
		{[]any{int64(1), uint64(2), 1.5, 3.0}, "1, 2, 1.5 or 3.0"},
		{nil, ""},
	} {
		if got := expectedRepr(c.vs); got != c.want {
			t.Errorf("expectedRepr(%v) = %q, want %q", c.vs, got, c.want)
		}
	}
}

func TestTruncateRepr(t *testing.T) {
	t.Parallel()
	if got := truncateRepr("short", 50); got != "short" {
		t.Errorf("%q", got)
	}
	s50 := strings.Repeat("x", 50)
	if got := truncateRepr(s50, 50); got != s50 {
		t.Errorf("50 bytes must stay: %q", got)
	}
	got := truncateRepr(strings.Repeat("a", 30)+strings.Repeat("b", 30), 50)
	if got != strings.Repeat("a", 25)+"..."+strings.Repeat("b", 24) {
		t.Errorf("%q", got)
	}
	// cuts on character boundaries (é is two bytes)
	got = truncateRepr(strings.Repeat("é", 40), 50)
	if !strings.HasPrefix(got, strings.Repeat("é", 12)+"...") || !strings.HasSuffix(got, strings.Repeat("é", 12)) {
		t.Errorf("%q", got)
	}
}

func TestValidationErrorString(t *testing.T) {
	t.Parallel()
	e := NewValidationError(
		ErrorDetail{Type: "int_parsing", Loc: Loc{"query", "limit"}, Msg: "Input should be a valid integer, unable to parse string as an integer", Input: "x"},
		ErrorDetail{Type: "missing", Loc: Loc{"body", 0, "a.b"}, Msg: "Field required", Input: nil},
		ErrorDetail{Type: "my_custom", Loc: Loc{}, Msg: "bad 5", Input: []any{1, 2}},
		ErrorDetail{Type: "default_factory_not_called", Loc: Loc{"x"}, Msg: "The default factory uses validated data, but at least one validation error occurred"},
	)
	want := strings.Join([]string{
		"4 validation errors",
		"query.limit",
		"  Input should be a valid integer, unable to parse string as an integer [type=int_parsing, input_value='x', input_type=str]",
		"    For further information visit https://errors.pydantic.dev/2.14/v/int_parsing",
		"body.0.`a.b`",
		"  Field required [type=missing, input_value=None, input_type=NoneType]",
		"    For further information visit https://errors.pydantic.dev/2.14/v/missing",
		"  bad 5 [type=my_custom, input_value=[1, 2], input_type=list]",
		"x",
		"  The default factory uses validated data, but at least one validation error occurred [type=default_factory_not_called]",
		"    For further information visit https://errors.pydantic.dev/2.14/v/default_factory_not_called",
	}, "\n")
	if got := e.Error(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	one := NewValidationError(ErrorDetail{Type: "missing", Loc: Loc{"a"}, Msg: "Field required"})
	if !strings.HasPrefix(one.Error(), "1 validation error\n") {
		t.Errorf("%q", one.Error())
	}
	if got := NewValidationError().Error(); got != "0 validation errors" {
		t.Errorf("%q", got)
	}
	var _ error = e
	if !reflect.DeepEqual(e.Errors(), e.Errors()) || len(e.Errors()) != 4 {
		t.Error("Errors")
	}
}

func TestCustomErrorString(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		e    *CustomError
		want string
	}{
		{NewCustomError("my_err", "bad {x}", map[string]any{"x": 5}), "bad 5"},
		{NewCustomError("my_err", "{a} {b} {c}", map[string]any{"a": "s", "b": 1.0, "c": nil}), "s 1.0 None"},
		{NewCustomError("my_err", "no ctx", nil), "no ctx"},
		{NewCustomError("my_err", "{x}", map[string]any{"x": true}), "1"},
		{NewCustomError("my_err", "{missing}", map[string]any{"x": 1}), "{missing}"},
	} {
		if got := c.e.Error(); got != c.want {
			t.Errorf("%q: %q, want %q", c.e.Message, got, c.want)
		}
	}
}

func TestValidationErrorURLOnlyForCoreTypes(t *testing.T) {
	t.Parallel()
	// the ip_* errors are PydanticCustomError in pydantic: no documentation line
	for _, typ := range []string{"ip_any_address", "ip_v4_address", "ip_any_network", "ip_v6_interface"} {
		out := NewValidationError(ErrorDetail{Type: typ, Loc: Loc{}, Msg: "m", Input: "x"}).Error()
		if strings.Contains(out, "For further information") {
			t.Errorf("%s: %s", typ, out)
		}
	}
	for _, typ := range errorTypes() {
		spec := lookupError(typ)
		if spec.Core == strings.HasPrefix(typ, "ip_") {
			t.Errorf("%s: Core = %v", typ, spec.Core)
		}
	}
	out := NewValidationError(ErrorDetail{Type: "int_parsing", Loc: Loc{}, Msg: "m", Input: "x"}).Error()
	if !strings.Contains(out, "visit https://errors.pydantic.dev/2.14/v/int_parsing") {
		t.Error(out)
	}
}
