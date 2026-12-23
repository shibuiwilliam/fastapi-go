package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The golden file testdata/lax_golden.json is produced by testdata/gen_lax_golden.py
// from real pydantic 2.14.4 / pydantic-core 2.50.5: for every (type, string) pair the
// result of TypeAdapter(T).validate_python(string). These tests replay it.

type laxGolden struct {
	Meta    map[string]any               `json:"meta"`
	Inputs  map[string][]json.RawMessage `json:"inputs"`
	Results map[string][]laxGoldenResult `json:"results"`
	Render  []laxGoldenRender            `json:"render"`
	Custom  []laxGoldenCustom            `json:"custom"`
	StrErrs []laxGoldenStrError          `json:"str_errors"`
}

type laxGoldenResult struct {
	V map[string]any   `json:"v"`
	E []map[string]any `json:"e"`
}

type laxGoldenRender struct {
	Type  string         `json:"type"`
	Ctx   map[string]any `json:"ctx"`
	Error *string        `json:"error"`
	Msg   string         `json:"msg"`
}

type laxGoldenCustom struct {
	Template string         `json:"template"`
	Ctx      map[string]any `json:"ctx"`
	Msg      string         `json:"msg"`
}

type laxGoldenStrError struct {
	Name   string           `json:"name"`
	Input  json.RawMessage  `json:"input"`
	Str    string           `json:"str"`
	Errors []map[string]any `json:"errors"`
}

func goldenBytes(t testing.TB) []byte {
	t.Helper()
	f, err := os.Open("testdata/lax_golden.json.gz")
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
	return data
}

func loadLaxGolden(t testing.TB) *laxGolden {
	t.Helper()
	data := goldenBytes(t)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var g laxGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// Go types of the golden specs.
type (
	goldStr   string
	goldInt   int64
	goldFloat float64
)

func (goldStr) EnumValues() []any   { return []any{"red", "green", "it's"} }
func (goldInt) EnumValues() []any   { return []any{goldInt(1), goldInt(2), goldInt(300), goldInt(-1)} }
func (goldFloat) EnumValues() []any { return []any{goldFloat(1.5), goldFloat(2.5), goldFloat(3.0)} }

type goldLiterals struct {
	Str  string `json:"str" enum:"red,green,it's"`
	Str1 string `json:"str1" enum:"a"`
	Int  int    `json:"int" enum:"1,2,300"`
	Bool bool   `json:"bool" enum:"true"`
}

// laxSpec says how a golden type is run: a Go type to convert to, or a function
// for the date / time / decimal parsers that have no Kind.
type laxSpec struct {
	goType reflect.Type
	node   func(t *testing.T) *Type // overrides goType (literals)
	fn     func(s string) (any, *ErrorDetail)
}

func laxSpecs() map[string]laxSpec {
	lit := func(field string) func(t *testing.T) *Type {
		return func(t *testing.T) *Type {
			ct, err := Compile(reflect.TypeFor[goldLiterals]())
			if err != nil {
				t.Fatal(err)
			}
			return fieldOf(t, ct, field).Type
		}
	}
	return map[string]laxSpec{
		"bool": {goType: reflect.TypeFor[bool]()}, "int64": {goType: reflect.TypeFor[int64]()},
		"int32": {goType: reflect.TypeFor[int32]()}, "int16": {goType: reflect.TypeFor[int16]()},
		"int8": {goType: reflect.TypeFor[int8]()}, "uint64": {goType: reflect.TypeFor[uint64]()},
		"uint32": {goType: reflect.TypeFor[uint32]()}, "uint16": {goType: reflect.TypeFor[uint16]()},
		"uint8": {goType: reflect.TypeFor[uint8]()}, "float64": {goType: reflect.TypeFor[float64]()},
		"float32": {goType: reflect.TypeFor[float32]()}, "string": {goType: reflect.TypeFor[string]()},
		"bytes": {goType: reflect.TypeFor[[]byte]()}, "datetime": {goType: reflect.TypeFor[time.Time]()},
		"duration": {goType: reflect.TypeFor[time.Duration]()}, "uuid": {goType: reflect.TypeFor[UUID]()},
		"enum_str": {goType: reflect.TypeFor[goldStr]()}, "enum_int": {goType: reflect.TypeFor[goldInt]()},
		"enum_float": {goType: reflect.TypeFor[goldFloat]()},
		"lit_str":    {node: lit("str")}, "lit_str1": {node: lit("str1")}, "lit_int": {node: lit("int")},
		"lit_bool": {node: lit("bool")}, "opt_int": {goType: reflect.TypeFor[*int64]()},
		"opt_str": {goType: reflect.TypeFor[*string]()}, "ip": {goType: reflect.TypeFor[netip.Addr]()},
		"net": {goType: reflect.TypeFor[netip.Prefix]()}, "url": {goType: reflect.TypeFor[url.URL]()},
		"list_int": {goType: reflect.TypeFor[[]int32]()}, "list_str": {goType: reflect.TypeFor[[]string]()},
		"list_bool": {goType: reflect.TypeFor[[]bool]()}, "tuple3_int": {goType: reflect.TypeFor[[3]int32]()},
		"list_opt_int": {goType: reflect.TypeFor[[]*int32]()},
		"date": {fn: func(s string) (any, *ErrorDetail) {
			d, e := laxDate(s)
			return map[string]any{"date": []any{d.year, d.month, d.day}}, e
		}},
		"time": {fn: func(s string) (any, *ErrorDetail) {
			tm, e := laxTime(s)
			var tz any
			if tm.hasTZ {
				tz = tm.tz
			}
			return map[string]any{"time": []any{tm.hour, tm.minute, tm.second, tm.micro}, "tz": tz}, e
		}},
		"timedelta": {fn: func(s string) (any, *ErrorDetail) {
			d, e := spParseDuration(s)
			if e != spOK {
				return nil, spErrorDetail("time_delta_parsing", s, e)
			}
			us := (new(big2)).set(d)
			return map[string]any{"timedelta_us": json.Number(us)}, nil
		}},
		"decimal": {fn: func(s string) (any, *ErrorDetail) {
			v, e := laxDecimal(s)
			return map[string]any{"decimal": v}, e
		}},
	}
}

// big2 formats a duration in microseconds without overflow (a timedelta can be
// 999999999 days).
type big2 struct{}

func (big2) set(d spDuration) string {
	secs := uint64(d.day)*86400 + uint64(d.second)
	hi, lo := secs/1_000_000_000, secs%1_000_000_000 // secs*1e6 = hi*1e15 + lo*1e6
	total := fmt.Sprintf("%d%015d", hi, lo*1_000_000+uint64(d.microus))
	if hi == 0 {
		total = strconv.FormatUint(lo*1_000_000+uint64(d.microus), 10)
	}
	if !d.positive && total != "0" {
		total = "-" + total
	}
	return total
}

// laxURLKnownDiffs are the URLs the approximate AnyUrl conversion does not
// reproduce (see laxURL), with the reason.
var laxURLKnownDiffs = map[string]string{
	"http://ex%41mple.com": "the host is percent-decoded (and lower-cased) by the WHATWG parser",
}

// decodeInput returns the golden input as a string or a list of strings.
func decodeInput(t testing.TB, raw json.RawMessage) (string, []string, bool) {
	t.Helper()
	if len(raw) > 0 && raw[0] == '[' {
		var l []string
		if err := json.Unmarshal(raw, &l); err != nil {
			t.Fatal(err)
		}
		return "", l, true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s, nil, false
}

func TestLaxGolden(t *testing.T) {
	g := loadLaxGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v, %d types", g.Meta["pydantic"], g.Meta["pydantic_core"], len(g.Results))
	specs := laxSpecs()
	for name := range g.Results {
		if _, ok := specs[name]; !ok {
			t.Errorf("golden type %q has no spec in the test", name)
		}
	}
	for name, spec := range specs {
		results, ok := g.Results[name]
		if !ok {
			t.Errorf("spec %q is not in the golden file", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inputs := g.Inputs[name]
			if len(inputs) != len(results) {
				t.Fatalf("golden has %d inputs but %d results", len(inputs), len(results))
			}
			var node *Type
			switch {
			case spec.node != nil:
				node = spec.node(t)
			case spec.goType != nil:
				var err error
				if node, err = Compile(spec.goType); err != nil {
					t.Fatal(err)
				}
			}
			failures := 0
			for i, raw := range inputs {
				s, list, isList := decodeInput(t, raw)
				if name == "url" && laxURLKnownDiffs[s] != "" {
					continue
				}
				var gotVal any
				var gotErrs []ErrorDetail
				switch {
				case spec.fn != nil:
					v, e := spec.fn(s)
					gotVal = v
					if e != nil {
						gotErrs = []ErrorDetail{*e}
					}
				default:
					dst := reflect.New(node.GoType).Elem()
					if isList {
						gotErrs = node.SetFromStrings(dst, list)
					} else if e := node.SetFromString(dst, s); e != nil {
						gotErrs = []ErrorDetail{*e}
					}
					if gotErrs == nil {
						gotVal = encodeLaxValue(name, dst)
					}
				}
				if msg := compareLaxResult(name, results[i], gotVal, gotErrs); msg != "" {
					failures++
					if failures <= 15 {
						in := s
						if isList {
							in = fmt.Sprint(list)
						}
						if len(in) > 60 {
							in = in[:60] + "..."
						}
						t.Errorf("%s(%q): %s", name, in, msg)
					}
				}
			}
			if failures > 15 {
				t.Errorf("%s: %d more mismatches not shown (%d of %d cases fail)", name, failures-15, failures, len(inputs))
			}
		})
	}
}

// encodeLaxValue turns the converted Go value into the golden's tagged form.
func encodeLaxValue(spec string, v reflect.Value) any {
	switch v.Kind() {
	case reflect.Pointer:
		return encodeLaxValue(spec, v.Elem())
	case reflect.Bool:
		return map[string]any{"bool": v.Bool()}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v.Type() == reflect.TypeFor[time.Duration]() {
			return map[string]any{"timedelta_us": json.Number(strconv.FormatInt(v.Int()/1000, 10))}
		}
		if isGoldEnum(v.Type()) {
			return map[string]any{"enum": map[string]any{"int": strconv.FormatInt(v.Int(), 10)}}
		}
		return map[string]any{"int": strconv.FormatInt(v.Int(), 10)}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"int": strconv.FormatUint(v.Uint(), 10)}
	case reflect.Float32:
		return map[string]any{"float32": float64(float32(v.Float()))}
	case reflect.Float64:
		if isGoldEnum(v.Type()) {
			return map[string]any{"enum": map[string]any{"float": pyFloatRepr(v.Float())}}
		}
		return map[string]any{"float": pyFloatRepr(v.Float())}
	case reflect.String:
		if isGoldEnum(v.Type()) {
			return map[string]any{"enum": map[string]any{"str": v.String()}}
		}
		return map[string]any{"str": v.String()}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return map[string]any{"bytes": base64.StdEncoding.EncodeToString(v.Bytes())}
		}
		fallthrough
	case reflect.Array:
		if v.Type() == reflect.TypeFor[UUID]() {
			return map[string]any{"uuid": v.Interface().(UUID).String()}
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = encodeLaxValue(spec, v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Struct:
		switch x := v.Interface().(type) {
		case time.Time:
			// a naive datetime has no offset: tz is null, as in the golden
			var tz any
			if !IsNaive(x) {
				_, tz = x.Zone()
			}
			return map[string]any{"datetime": []any{x.Year(), int(x.Month()), x.Day(), x.Hour(), x.Minute(), x.Second(), x.Nanosecond() / 1000}, "tz": tz}
		case netip.Addr:
			return map[string]any{"addr": x}
		case netip.Prefix:
			return map[string]any{"prefix": x}
		case url.URL:
			return map[string]any{"url": normalizeURLForGolden(x)}
		}
	}
	return map[string]any{"unsupported": v.Type().String()}
}

func isGoldEnum(t reflect.Type) bool {
	return t == reflect.TypeFor[goldStr]() || t == reflect.TypeFor[goldInt]() || t == reflect.TypeFor[goldFloat]()
}

// compareLaxResult compares one golden result with what Go produced and returns a
// description of the first difference ("" when they agree).
func compareLaxResult(spec string, want laxGoldenResult, gotVal any, gotErrs []ErrorDetail) string {
	if want.V != nil {
		if gotErrs != nil {
			return fmt.Sprintf("want value %v, got error %s", want.V, errString(gotErrs))
		}
		return compareLaxValue(spec, want.V, gotVal)
	}
	if gotErrs == nil {
		return fmt.Sprintf("want error %v, got value %v", want.E, gotVal)
	}
	if len(want.E) != len(gotErrs) {
		return fmt.Sprintf("want %d errors %v, got %d: %s", len(want.E), want.E, len(gotErrs), errString(gotErrs))
	}
	for i, we := range want.E {
		if msg := compareLaxError(spec, we, gotErrs[i]); msg != "" {
			return fmt.Sprintf("error %d: %s", i, msg)
		}
	}
	return ""
}

func errString(es []ErrorDetail) string {
	b, _ := json.Marshal(es)
	return string(b)
}

func compareLaxError(spec string, want map[string]any, got ErrorDetail) string {
	if want["type"] != got.Type {
		return fmt.Sprintf("type: want %v, got %v (%s)", want["type"], got.Type, got.Msg)
	}
	if want["msg"] != got.Msg {
		return fmt.Sprintf("msg: want %q, got %q", want["msg"], got.Msg)
	}
	gb, _ := json.Marshal(map[string]any{"loc": got.Loc, "input": got.Input, "ctx": got.Ctx})
	gd := json.NewDecoder(bytes.NewReader(gb))
	gd.UseNumber()
	var g map[string]any
	if err := gd.Decode(&g); err != nil {
		return err.Error()
	}
	if !jsonEqual(want["loc"], g["loc"]) {
		return fmt.Sprintf("loc: want %v, got %v", want["loc"], g["loc"])
	}
	// pydantic reports the timedelta object, not the string, as input when a
	// timedelta constraint fails; Go keeps the string
	if s, ok := want["input"].(string); !ok || !strings.HasPrefix(s, "datetime.timedelta(") {
		if !jsonEqual(want["input"], g["input"]) {
			return fmt.Sprintf("input: want %v, got %v", want["input"], g["input"])
		}
	}
	wc, hasWant := want["ctx"]
	gc, hasGot := g["ctx"]
	if hasWant != hasGot && (!hasGot || gc != nil) {
		return fmt.Sprintf("ctx: want %v, got %v", wc, gc)
	}
	if hasWant && !jsonEqual(wc, gc) {
		return fmt.Sprintf("ctx: want %v, got %v", wc, gc)
	}
	return ""
}

// jsonEqual compares decoded JSON (numbers as json.Number): integers by their
// text, other numbers by value.
func jsonEqual(a, b any) bool {
	switch x := a.(type) {
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		if x == y {
			return true
		}
		fx, e1 := x.Float64()
		fy, e2 := y.Float64()
		return e1 == nil && e2 == nil && fx == fy && (strings.ContainsAny(string(x), ".eE") || strings.ContainsAny(string(y), ".eE"))
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if !jsonEqual(v, y[k]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func compareLaxValue(spec string, want map[string]any, got any) string {
	gm, ok := got.(map[string]any)
	if !ok {
		return fmt.Sprintf("want %v, got %T %v", want, got, got)
	}
	switch {
	case want["float"] != nil && gm["float"] != nil:
		wf, gf := want["float"].(string), gm["float"].(string)
		if wf == gf {
			return ""
		}
		return fmt.Sprintf("want float %s, got %s", wf, gf)
	case want["float"] != nil && gm["float32"] != nil:
		wf, _ := strconv.ParseFloat(want["float"].(string), 64)
		if float32(wf) == float32(gm["float32"].(float64)) || (math.IsNaN(wf) && math.IsNaN(gm["float32"].(float64))) {
			return ""
		}
		return fmt.Sprintf("want float %v, got %v", wf, gm["float32"])
	case want["datetime"] != nil:
		// naive (tz null) and aware (tz seconds, 0 for UTC) are told apart
		wtz, gotTZ := want["tz"], gm["tz"]
		if (wtz == nil) != (gotTZ == nil) || !jsonEqual(want["datetime"], toJSON(gm["datetime"])) || (wtz != nil && !jsonEqual(wtz, toJSON(gotTZ))) {
			return fmt.Sprintf("want %v tz %v, got %v tz %v", want["datetime"], want["tz"], gm["datetime"], gotTZ)
		}
		return ""
	case want["repr"] != nil:
		r := want["repr"].(string)
		inner := r[strings.Index(r, "'")+1 : strings.LastIndex(r, "'")]
		if unq, err := strconv.Unquote(`"` + inner + `"`); err == nil {
			inner = unq // repr escapes such as \x00 in a zone
		}
		switch {
		case gm["addr"] != nil:
			a, err := netip.ParseAddr(inner)
			if err != nil || a != gm["addr"].(netip.Addr) {
				return fmt.Sprintf("want %s, got %v", r, gm["addr"])
			}
			return ""
		case gm["prefix"] != nil:
			p, err := netip.ParsePrefix(inner)
			if err != nil || p != gm["prefix"].(netip.Prefix) {
				return fmt.Sprintf("want %s, got %v", r, gm["prefix"])
			}
			return ""
		case gm["url"] != nil:
			if got := gm["url"].(string); got != inner {
				return fmt.Sprintf("want %s, got %s", r, got)
			}
			return ""
		}
	case want["list"] != nil:
		wl := want["list"].([]any)
		gl, ok := gm["list"].([]any)
		if !ok || len(wl) != len(gl) {
			return fmt.Sprintf("want %v, got %v", want, got)
		}
		for i := range wl {
			if msg := compareLaxValue(spec, wl[i].(map[string]any), gl[i]); msg != "" {
				return fmt.Sprintf("item %d: %s", i, msg)
			}
		}
		return ""
	}
	if !jsonEqual(want, toJSON(got)) {
		return fmt.Sprintf("want %v, got %v", want, got)
	}
	return ""
}

// toJSON converts a Go value built by the test to decoded JSON (numbers as
// json.Number) so that it can be compared with the golden.
func toJSON(v any) any {
	b, _ := json.Marshal(v)
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var out any
	_ = d.Decode(&out)
	return out
}

// TestLaxGoldenRender replays the messages pydantic-core renders for crafted ctx
// values (PydanticKnownError(type, ctx).message()).
func TestLaxGoldenRender(t *testing.T) {
	g := loadLaxGolden(t)
	if len(g.Render) == 0 {
		t.Fatal("no render cases")
	}
	for _, c := range g.Render {
		ctx := map[string]any{}
		for k, v := range c.Ctx {
			ctx[k] = goCtxValue(v)
		}
		if c.Error != nil {
			ctx["error"] = fmt.Errorf("%s", *c.Error)
		} else if _, ok := c.Ctx["error"]; !ok && (c.Type == "value_error" || c.Type == "assertion_error") {
			ctx["error"] = nil
		}
		got, ok := ErrorMessage(c.Type, ctx)
		if !ok {
			t.Errorf("%s: not in the catalog", c.Type)
			continue
		}
		if got != c.Msg {
			t.Errorf("%s %v: got %q, want %q", c.Type, c.Ctx, got, c.Msg)
		}
	}
}

// goCtxValue converts a decoded JSON ctx value to the Go value a validator would
// put in ctx (integers as int64 or uint64, floats as float64).
func goCtxValue(v any) any {
	n, ok := v.(json.Number)
	if !ok {
		return v
	}
	if i, err := n.Int64(); err == nil && !strings.ContainsAny(string(n), ".eE") {
		return i
	}
	if u, err := strconv.ParseUint(string(n), 10, 64); err == nil {
		return u
	}
	if b, ok := new(big.Int).SetString(string(n), 10); ok {
		return b
	}
	f, _ := n.Float64()
	return f
}

// TestLaxGoldenCustom replays PydanticCustomError(...).message().
func TestLaxGoldenCustom(t *testing.T) {
	g := loadLaxGolden(t)
	for _, c := range g.Custom {
		var ctx map[string]any
		if c.Ctx != nil {
			ctx = map[string]any{}
			for k, v := range c.Ctx {
				switch x := v.(type) {
				case json.Number:
					ctx[k] = goCtxValue(x)
				case []any:
					l := make([]any, len(x))
					for i, e := range x {
						l[i] = goCtxValue(e)
					}
					ctx[k] = l
				default:
					ctx[k] = v
				}
			}
		}
		if got := NewCustomError("t", c.Template, ctx).Error(); got != c.Msg {
			t.Errorf("%q %v: got %q, want %q", c.Template, c.Ctx, got, c.Msg)
		}
	}
}

// TestLaxGoldenStrError compares ValidationError.Error with str(ValidationError);
// the first line differs on purpose (Go has no model title).
func TestLaxGoldenStrError(t *testing.T) {
	g := loadLaxGolden(t)
	if len(g.StrErrs) == 0 {
		t.Fatal("no str_errors cases")
	}
	for _, c := range g.StrErrs {
		details := make([]ErrorDetail, len(c.Errors))
		for i, e := range c.Errors {
			loc := Loc{}
			for _, it := range e["loc"].([]any) {
				if n, ok := it.(json.Number); ok {
					v, _ := n.Int64()
					loc = append(loc, int(v))
				} else {
					loc = append(loc, it)
				}
			}
			input := toGoInput(e["input"])
			d := ErrorDetail{Type: e["type"].(string), Loc: loc, Msg: e["msg"].(string), Input: input}
			details[i] = d
		}
		got := NewValidationError(details...).Error()
		want := c.Str
		// drop " for <title>" of the first line
		first, rest, _ := strings.Cut(want, "\n")
		if i := strings.Index(first, " for "); i >= 0 {
			first = first[:i]
		}
		want = first + "\n" + rest
		if got != want {
			t.Errorf("%s:\n got: %q\nwant: %q", c.Name, got, want)
		}
	}
}

func toGoInput(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return f
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toGoInput(e)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = toGoInput(e)
		}
		return out
	}
	return v
}

// normalizeURLForGolden applies what the WHATWG parser does to a valid URL and
// net/url does not: lower-case scheme and host and an empty path of a URL with a
// host is "/". The conversion itself does not normalize (see laxURL).
func normalizeURLForGolden(u url.URL) string {
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if u.Path == "" && u.Opaque == "" && u.Host != "" {
		u.Path = "/"
	}
	return u.String()
}

// TestLaxGoldenDatetimeDump checks that a datetime read by the lax conversion is
// written as pydantic writes it: dump_json for AppendJSON, isoformat (what
// jsonable_encoder gives) for AppendJSONable. Naive, "Z" and offset datetimes all
// round-trip; a naive one has no offset.
func TestLaxGoldenDatetimeDump(t *testing.T) {
	data := goldenBytes(t)
	var raw struct {
		Cases []struct {
			In   string `json:"in"`
			Dump string `json:"dump"`
			Iso  string `json:"iso"`
			TZ   *int   `json:"tz"`
		} `json:"datetime_dump"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Cases) < 100 {
		t.Fatalf("only %d cases", len(raw.Cases))
	}
	node := laxNode[time.Time](t)
	naive, aware := 0, 0
	for _, c := range raw.Cases {
		var tm time.Time
		if e := node.SetFromString(reflect.ValueOf(&tm).Elem(), c.In); e != nil {
			t.Errorf("%q: %v", c.In, *e)
			continue
		}
		if IsNaive(tm) != (c.TZ == nil) {
			t.Errorf("%q: naive = %v, pydantic tz = %v", c.In, IsNaive(tm), c.TZ)
		}
		if c.TZ == nil {
			naive++
			if strings.HasSuffix(c.Iso, "Z") || strings.ContainsAny(c.Iso[10:], "+-") {
				t.Errorf("%q: naive isoformat %q has an offset", c.In, c.Iso)
			}
		} else {
			aware++
		}
		if got, err := AppendJSON(nil, tm); err != nil || string(got) != c.Dump {
			t.Errorf("AppendJSON(%q) = %s, %v; want %s", c.In, got, err, c.Dump)
		}
		if got, err := AppendJSONable(nil, tm); err != nil || string(got) != `"`+c.Iso+`"` {
			t.Errorf("AppendJSONable(%q) = %s, %v; want %q", c.In, got, err, c.Iso)
		}
	}
	if naive < 20 || aware < 20 {
		t.Errorf("naive %d, aware %d cases: the golden must cover both", naive, aware)
	}
}
