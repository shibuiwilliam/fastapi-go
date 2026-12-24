package schema

import (
	"bytes"
	"encoding/json"
	"math"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

// The Go twins of the pydantic models in testdata/gen_encode_golden.py. A case
// is looked up by name; a golden case without a twin fails the test.

type gItem struct {
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tags  []string `json:"tags" default:"[]"`
}

type gOrder struct {
	ID    int              `json:"id"`
	Items []gItem          `json:"items"`
	Main  gItem            `json:"main"`
	Meta  map[string]gItem `json:"meta" default:"{}"`
	Note  Opt[string]      `json:"note"`
}

type gAlias struct {
	UserName string `json:"userName"`
	Age      int    `json:"age"`
	NoTag    string
}

type gScalars struct {
	B   bool    `json:"b"`
	I   int     `json:"i"`
	I8  int8    `json:"i8"`
	U8  uint8   `json:"u8"`
	U64 uint64  `json:"u64"`
	I64 int64   `json:"i64"`
	F   float64 `json:"f"`
	S   string  `json:"s"`
}

type gTemporal struct {
	At  time.Time     `json:"at"`
	Dur time.Duration `json:"dur"`
}

type gPointers struct {
	Item *gItem    `json:"item"`
	N    *int      `json:"n"`
	Tags *[]string `json:"tags"`
}

type gNones struct {
	D map[string]*int `json:"d"`
	L []*int          `json:"l"`
	P *int            `json:"p"`
	O Opt[int]        `json:"o"`
}

type gColor string

func (gColor) EnumValues() []any { return []any{"red", "green"} }

type gPrio int

func (gPrio) EnumValues() []any { return []any{1, 10} }

type gEnums struct {
	C  gColor   `json:"c"`
	P  gPrio    `json:"p"`
	Cs []gColor `json:"cs"`
}

type gIds struct {
	ID  UUID         `json:"id"`
	IP  netip.Addr   `json:"ip"`
	Net netip.Prefix `json:"net"`
}

type gBytes struct {
	B []byte `json:"b"`
}

type gAnys struct {
	A any            `json:"a"`
	M map[string]any `json:"m"`
	L []any          `json:"l"`
}

type gBase struct {
	ID      int    `json:"id"`
	Created string `json:"created"`
}

type gEmb struct {
	gBase
	Extra string `json:"extra"`
}

type gDefaults struct {
	N    int      `json:"n" default:"5"`
	S    string   `json:"s" default:"x"`
	F    float64  `json:"f" default:"1.5"`
	B    bool     `json:"b" default:"false"`
	Tags []string `json:"tags" default:"[\"a\"]"`
	Opt  *string  `json:"opt"`
	Req  int      `json:"req"`
}

type gTree struct {
	Name string  `json:"name"`
	Kids []gTree `json:"kids" default:"[]"`
}

func ip[T any](v T) *T { return &v }

func tzOff(hours, minutes int) *time.Location {
	return time.FixedZone("", hours*3600+minutes*60)
}

func utc(y int, mo time.Month, d, h, mi, s, us int) time.Time {
	return time.Date(y, mo, d, h, mi, s, us*1000, time.UTC)
}

var (
	gT1 = utc(2020, 1, 2, 3, 4, 5, 0)
	gT2 = utc(2020, 1, 2, 3, 4, 5, 123456)
	gT3 = time.Date(2020, 1, 2, 3, 4, 5, 0, tzOff(9, 0))
	gT4 = time.Date(2020, 1, 2, 3, 4, 5, 500000000, tzOff(-5, -30))
	gT5 = utc(1, 1, 1, 0, 0, 0, 0)
	gT6 = utc(9999, 12, 31, 23, 59, 59, 999999)
)

var gDurs = map[string]time.Duration{
	"90s": 90 * time.Second, "1d": 24 * time.Hour, "400d": 400 * 24 * time.Hour,
	"neg1s": -time.Second, "zero": 0, "1500us": 1500 * time.Microsecond,
	"1h1us": time.Hour + time.Microsecond, "neg23h": -23 * time.Hour,
	"mixed":  24*time.Hour + 2*time.Hour + 3*time.Minute + 4*time.Second + 5*time.Microsecond,
	"neg1ms": -time.Millisecond, "1h": time.Hour, "1m": time.Minute,
	"365d": 365 * 24 * time.Hour, "730d": 730 * 24 * time.Hour, "1d12h": 36 * time.Hour,
	"59s": 59 * time.Second, "1d1s": 24*time.Hour + time.Second, "0.5s": 500 * time.Millisecond,
	"1.5s": 1500 * time.Millisecond, "neg1d12h": -36 * time.Hour,
}

func gOrderValue(note Opt[string], items ...gItem) gOrder {
	return gOrder{ID: 1, Items: items, Main: gItem{Name: "m", Price: 3, Tags: []string{}}, Meta: map[string]gItem{}, Note: note}
}

// goldenValues maps a case name to the Go value that is the twin of the Python
// one. The golden record is passed for the cases that take their input from it.
func goldenValues() map[string]func(rec *goldenCase) any {
	order := func() any {
		return gOrder{
			ID: 1,
			Items: []gItem{
				{Name: "a", Price: 1.5, Tags: []string{"x"}},
				{Name: "b", Price: 2, Tags: []string{}},
			},
			Main: gItem{Name: "m", Price: 3, Tags: []string{}},
			Meta: map[string]gItem{"k": {Name: "k", Price: 4, Tags: []string{}}},
		}
	}
	vals := map[string]func(rec *goldenCase) any{
		"floats":        func(rec *goldenCase) any { var f []float64; mustUnmarshal(rec.Input, &f); return f },
		"float_nan":     func(*goldenCase) any { return []float64{math.NaN()} },
		"float_inf":     func(*goldenCase) any { return []float64{1, math.Inf(1)} },
		"float_neg_inf": func(*goldenCase) any { return []float64{math.Inf(-1)} },
		"ints":          func(*goldenCase) any { return []int64{0, -1, math.MaxInt64, math.MinInt64, 42} },
		"uints":         func(*goldenCase) any { return []uint64{0, math.MaxUint64, 1 << 63} },
		"bools":         func(*goldenCase) any { return []bool{true, false} },
		"item":          func(*goldenCase) any { return gItem{"a", 1.5, []string{"x", "y"}} },
		"item_default_tags": func(*goldenCase) any {
			return gItem{"a", 1.5, []string{}}
		},
		"items_list": func(*goldenCase) any {
			return []gItem{{"a", 1.5, []string{}}, {"b", 2.5, []string{"t"}}}
		},
		"order":           func(*goldenCase) any { return order() },
		"order_note_none": func(*goldenCase) any { return gOrderValue(Null[string]()) },
		"order_note_set":  func(*goldenCase) any { return gOrderValue(Some("hi")) },
		"order_note_unset": func(*goldenCase) any {
			o := gOrderValue(Opt[string]{}, gItem{"only", 1, []string{}})
			o.ID = 2
			return o
		},
		"alias":        func(*goldenCase) any { return gAlias{"bob", 3, "t"} },
		"scalars":      func(*goldenCase) any { return gScalars{true, -7, -128, 255, math.MaxUint64, math.MinInt64, 2, "s"} },
		"scalars_zero": func(*goldenCase) any { return gScalars{} },
		"defaults_set": func(*goldenCase) any {
			return gDefaults{N: 5, S: "x", F: 1.5, B: false, Tags: []string{"a"}, Req: 1}
		},
		"defaults_changed": func(*goldenCase) any {
			return gDefaults{N: 6, S: "y", F: 2.5, B: true, Tags: []string{}, Opt: ip("o"), Req: 2}
		},
		"embedded": func(*goldenCase) any { return gEmb{gBase{1, "c"}, "e"} },
		"tree": func(*goldenCase) any {
			return gTree{"root", []gTree{{"a", []gTree{{"a1", nil}}}, {"b", nil}}}
		},
		"any_times": func(*goldenCase) any {
			return map[string]any{"at": gT1, "at9": gT3, "micro": gT2, "dur": 90 * time.Second,
				"neg": -1500 * time.Millisecond, "n": nil}
		},
		"list_times": func(*goldenCase) any { return []time.Time{gT1, gT3, gT4} },
		"list_durs": func(*goldenCase) any {
			return []time.Duration{gDurs["90s"], gDurs["1d"], gDurs["1500us"], gDurs["neg23h"]}
		},
		"map_time_key": func(*goldenCase) any { return map[time.Time]int{gT1: 1, gT3: 2} },
		"map_dur_key":  func(*goldenCase) any { return map[time.Duration]int{gDurs["90s"]: 1} },
		"map_str_int": func(*goldenCase) any {
			return map[string]int{"b": 2, "a": 1, "c": 3, "": 0, "é": 9, "B": 5}
		},
		"map_int_key":   func(*goldenCase) any { return map[int]string{2: "b", 10: "j", 1: "a", -5: "n"} },
		"map_bool_key":  func(*goldenCase) any { return map[bool]int{true: 1, false: 2} },
		"map_float_key": func(*goldenCase) any { return map[float64]int{1: 1, 1.5: 2, 1e16: 3, 1e-5: 4, 1e-6: 5} },
		"map_enum_key":  func(*goldenCase) any { return map[gColor]int{"red": 1, "green": 2} },
		"map_uuid_key":  func(*goldenCase) any { return map[UUID]int{{15: 1}: 1} },
		"map_ip_key":    func(*goldenCase) any { return map[netip.Addr]int{netip.MustParseAddr("1.2.3.4"): 1} },
		"map_empty":     func(*goldenCase) any { return map[string]int{} },
		"map_nested": func(*goldenCase) any {
			return map[string]map[string][]int{"x": {"b": {1}, "a": {}}, "w": {}}
		},
		"map_sa": func(*goldenCase) any { return map[string]int{"_sa_instance": 1, "ok": 2, "_s": 3} },
		"nones": func(*goldenCase) any {
			return gNones{D: map[string]*int{"a": ip(1), "b": nil}, L: []*int{ip(1), nil}}
		},
		"nones_set": func(*goldenCase) any {
			return gNones{D: map[string]*int{"a": nil}, L: []*int{nil}, P: ip(3), O: Some(4)}
		},
		"nones_o_null": func(*goldenCase) any {
			return gNones{D: map[string]*int{}, L: []*int{}, O: Null[int]()}
		},
		"nones_nested_dict": func(*goldenCase) any {
			return map[string]any{"a": nil, "b": map[string]any{"c": nil, "d": 1},
				"e": []any{map[string]any{"f": nil}, nil}}
		},
		"pointers_nil": func(*goldenCase) any { return gPointers{} },
		"pointers_set": func(*goldenCase) any {
			return gPointers{Item: &gItem{"a", 1, []string{}}, N: ip(0), Tags: &[]string{}}
		},
		"enums":    func(*goldenCase) any { return gEnums{"red", 10, []gColor{"green", "red"}} },
		"enum_top": func(*goldenCase) any { return gColor("green") },
		"ids": func(*goldenCase) any {
			id, _ := ParseUUID("12345678-1234-5678-1234-567812345678")
			return gIds{id, netip.MustParseAddr("1.2.3.4"), netip.MustParsePrefix("10.0.0.0/8")}
		},
		"ids_v6": func(*goldenCase) any {
			return gIds{UUID{}, netip.MustParseAddr("2001:db8::1"), netip.MustParsePrefix("2001:db8::/32")}
		},
		"bytes_ok":    func(*goldenCase) any { return gBytes{[]byte("hi é")} },
		"bytes_empty": func(*goldenCase) any { return gBytes{[]byte{}} },
		"bytes_ctrl":  func(*goldenCase) any { return gBytes{[]byte("a\x00b\"c\n")} },
		"bytes_bad":   func(*goldenCase) any { return gBytes{[]byte{0xff, 0xfe}} },
		"bytes_any":   func(*goldenCase) any { return map[string]any{"b": []byte("raw")} },
		"anys": func(*goldenCase) any {
			return gAnys{
				A: []any{1, 2.5, "x", nil, true},
				M: map[string]any{"z": 1, "a": map[string]any{"k": []any{1.0, 2}}},
				L: []any{map[string]any{"x": nil}, []any{}, map[string]any{}},
			}
		},
		"any_big": func(*goldenCase) any {
			return []any{int64(math.MaxInt64), int64(math.MinInt64), uint64(math.MaxUint64), 1.0, 1e16, 1e-6}
		},
		"any_scalars": func(*goldenCase) any {
			return []any{nil, true, false, 0, -1, 1.5, "s", []any{}, map[string]any{}}
		},
		"any_top_none":  func(*goldenCase) any { return nil },
		"any_top_str":   func(*goldenCase) any { return "s" },
		"any_top_float": func(*goldenCase) any { return 3.0 },
		"dict_inc_nested": func(*goldenCase) any {
			return map[string]any{"a": map[string]any{"b": 1, "c": 2}, "d": 3}
		},
		"list_of_dicts_exc": func(*goldenCase) any {
			return []map[string]int{{"a": 1, "b": 2}, {"a": 3, "b": 4}}
		},
		"list_of_models_exc": func(*goldenCase) any {
			return []gItem{{"a", 1, []string{}}, {"b", 2, []string{}}}
		},
		"strings": func(*goldenCase) any {
			return []string{"", "plain", "a\x00b\x01c\x1fd\x7fe", "tab\there\nnewline\rcr\bbs\fff",
				`"quoted" \ back`, "</script> & <b>", "é日本語😀", "  ", "�"}
		},
	}
	for key, t := range map[string]time.Time{"utc": gT1, "utc_micro": gT2, "plus9": gT3,
		"minus530_half": gT4, "year1": gT5, "year9999": gT6} {
		vals["temporal_"+key] = func(*goldenCase) any { return gTemporal{t, 90 * time.Second} }
	}
	for key, d := range gDurs {
		vals["dur_"+key] = func(*goldenCase) any { return gTemporal{gT1, d} }
	}
	return vals
}

// mapOrderCases hold a Go map with several keys. Python keeps insertion order, Go
// output is sorted by key (the serializer's documented rule), so these cases are
// compared as JSON values that keep number text (key order is checked by
// TestEncodeMapKeyOrder).
var mapOrderCases = map[string]bool{
	"map_str_int": true, "map_int_key": true, "map_bool_key": true, "map_float_key": true,
	"map_enum_key": true, "map_time_key": true, "map_nested": true, "map_sa": true,
	"any_times": true, "anys": true,
}

type goldenOpts struct {
	Include         []string `json:"include"`
	Exclude         []string `json:"exclude"`
	ExcludeNone     *bool    `json:"exclude_none"`
	ExcludeUnset    *bool    `json:"exclude_unset"`
	ExcludeDefaults *bool    `json:"exclude_defaults"`
	ByAlias         *bool    `json:"by_alias"`
}

func (o goldenOpts) options() []DumpOption {
	var opts []DumpOption
	if len(o.Include) > 0 {
		opts = append(opts, Include(o.Include...))
	}
	if len(o.Exclude) > 0 {
		opts = append(opts, Exclude(o.Exclude...))
	}
	if o.ExcludeNone != nil && *o.ExcludeNone {
		opts = append(opts, ExcludeNone(true))
	}
	if o.ExcludeUnset != nil && *o.ExcludeUnset {
		opts = append(opts, ExcludeUnset(true))
	}
	if o.ExcludeDefaults != nil && *o.ExcludeDefaults {
		opts = append(opts, ExcludeDefaults(true))
	}
	if o.ByAlias != nil {
		opts = append(opts, ByAlias(*o.ByAlias))
	}
	return opts
}

type goldenCase struct {
	Name     string          `json:"name"`
	Opts     goldenOpts      `json:"opts"`
	Input    json.RawMessage `json:"input"`
	DumpJSON json.RawMessage `json:"dump_json"`
	Jsonable json.RawMessage `json:"jsonable"`
	PyJSON   json.RawMessage `json:"py_json"`
}

// expected returns the expected JSON text, or ok == false when the reference
// raised an error.
func (c *goldenCase) expected(raw json.RawMessage) (text string, ok bool) {
	if len(raw) > 0 && raw[0] == '"' {
		mustUnmarshal(raw, &text)
		return text, true
	}
	return "", false
}

func mustUnmarshal(data []byte, v any) {
	if err := json.Unmarshal(data, v); err != nil {
		panic(err)
	}
}

func loadEncodeGolden(t testing.TB) []goldenCase {
	t.Helper()
	data, err := os.ReadFile("testdata/encode_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Meta  map[string]string `json:"meta"`
		Cases []goldenCase      `json:"cases"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	if g.Meta["pydantic"] == "" || g.Meta["fastapi_commit"] == "" || len(g.Cases) == 0 {
		t.Fatalf("golden metadata or cases missing: %v", g.Meta)
	}
	return g.Cases
}

// canonicalJSON re-encodes JSON text with sorted object keys and the number text
// kept as written, so two texts that differ only in key order compare equal.
func canonicalJSON(t testing.TB, s string) string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("not JSON: %q: %v", s, err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func optsLabel(o goldenOpts) string {
	b, _ := json.Marshal(o)
	return string(b)
}

func TestEncodeGolden(t *testing.T) {
	t.Parallel()
	cases := loadEncodeGolden(t)
	values := goldenValues()
	seen := map[string]bool{}
	for i := range cases {
		c := &cases[i]
		seen[c.Name] = true
		build, ok := values[c.Name]
		if !ok {
			t.Errorf("golden case %q has no Go twin in goldenValues", c.Name)
			continue
		}
		t.Run(c.Name+optsLabel(c.Opts), func(t *testing.T) {
			t.Parallel()
			check := func(mode string, raw json.RawMessage, got []byte, err error) {
				want, ok := c.expected(raw)
				if !ok {
					if err == nil {
						t.Errorf("%s: want an error, got %s", mode, got)
					}
					return
				}
				if err != nil {
					t.Errorf("%s: unexpected error %v\nwant %s", mode, err, want)
					return
				}
				if string(got) == want {
					return
				}
				if mapOrderCases[c.Name] && canonicalJSON(t, string(got)) == canonicalJSON(t, want) {
					return
				}
				t.Errorf("%s mismatch\n got: %s\nwant: %s", mode, got, want)
			}
			got, err := AppendJSON(nil, build(c), c.Opts.options()...)
			check("dump_json", c.DumpJSON, got, err)
			got, err = AppendJSONable(nil, build(c), c.Opts.options()...)
			check("jsonable", c.Jsonable, got, err)
			// An explicit response class: dump_python(mode="json") rendered by json.dumps.
			got, err = AppendJSON(nil, build(c), append(c.Opts.options(), PythonFloats())...)
			check("py_json", c.PyJSON, got, err)
		})
	}
	for name := range values {
		if !seen[name] {
			t.Errorf("Go twin %q has no golden case: regenerate encode_golden.json", name)
		}
	}
}
