package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/types_golden.json.gz is produced by
// testdata/gen_types_golden.py from real pydantic 2.14.4 / pydantic-core 2.50.5 (P1-22):
// for every member of TgFields, the result of TypeAdapter(set[int], date, time, EmailStr,
// HttpUrl ...).validate_python(json.loads(text), from_attributes=True) for a corpus of JSON
// texts, what model_dump_json() writes for models of these types, and the JSON Schema of
// the model. A value is compared as the generator's enc writes it: a date and a time as
// their isoformat(), a set as its sorted members.

type typesGolden struct {
	Meta    map[string]any               `json:"meta"`
	Inputs  map[string][]string          `json:"inputs"`
	Results map[string][]laxGoldenResult `json:"results"`
	Dumps   []string                     `json:"dumps"`
	Schema  string                       `json:"schema"`
}

func loadTypesGolden(t testing.TB) *typesGolden {
	t.Helper()
	f, err := os.Open("testdata/types_golden.json.gz")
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
	var g typesGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// TgFields has one member per spec of the generator; the json tag is the name of the
// spec. Its name is the title of the model of the JSON Schema case.
type TgFields struct {
	SStr  Set[string]     `json:"s_str"`
	SInt  Set[int]        `json:"s_int"`
	SLen  Set[string]     `json:"s_len" min_length:"1" max_length:"2"`
	SGe   Set[int]        `json:"s_ge" items_ge:"1"`
	SLit  Set[string]     `json:"s_lit" items_enum:"a,b"`
	SPtr  *Set[string]    `json:"s_ptr"`
	SList []Set[int]      `json:"s_list"`
	D     Date            `json:"d"`
	DPtr  *Date           `json:"d_ptr"`
	DList []Date          `json:"d_list"`
	DMap  map[string]Date `json:"d_map"`
	T     TimeOfDay       `json:"t"`
	TPtr  *TimeOfDay      `json:"t_ptr"`
	E     Email           `json:"e"`
	EPtr  *Email          `json:"e_ptr"`
	EList []Email         `json:"e_list"`
	UHTTP HTTPURL         `json:"u_http"`
	UAny  AnyURL          `json:"u_any"`
	UPtr  *HTTPURL        `json:"u_ptr"`
	UList []HTTPURL       `json:"u_list"`
}

// encodeTG is encodeDecoded for the types of the golden: the generator's enc writes a
// date or a time as {"iso": text} and a set as {"set": [members sorted by their JSON]}.
func encodeTG(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return map[string]any{"none": true}
		}
		return encodeTG(v.Elem())
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return encodeDecoded(v)
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = encodeTG(v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Map:
		if isSetType(v.Type()) {
			items := make([]any, 0, v.Len())
			for _, k := range v.MapKeys() {
				items = append(items, encodeTG(k))
			}
			slices.SortFunc(items, func(a, b any) int {
				ab, _ := json.Marshal(a)
				bb, _ := json.Marshal(b)
				return bytes.Compare(ab, bb)
			})
			return map[string]any{"set": items}
		}
		pairs := make([]any, 0, v.Len())
		it := v.MapRange()
		for it.Next() {
			pairs = append(pairs, []any{encodeTG(it.Key()), encodeTG(it.Value())})
		}
		return map[string]any{"dict": pairs}
	case reflect.String:
		switch v.Type() {
		case typeHTTPURL, typeAnyURL:
			return map[string]any{"url": v.String()}
		}
	case reflect.Struct:
		switch x := v.Interface().(type) {
		case Date:
			return map[string]any{"iso": x.String()}
		case TimeOfDay:
			return map[string]any{"iso": pyIsoformat(x)}
		}
	}
	return encodeDecoded(v)
}

// pyIsoformat is Python's time.isoformat(), which writes a zone of 0 as "+00:00" where
// pydantic's JSON has "Z".
func pyIsoformat(t TimeOfDay) string {
	s := t.String()
	if t.HasOffset && t.Offset == 0 {
		s = s[:len(s)-1] + "+00:00"
	}
	return s
}

// typesGoldenKnownDiffs are the inputs on which the port differs from pydantic, with
// the reason (docs/compat.md): email-validator normalizes to Unicode NFC and checks the
// IDNA 2008 tables, which the standard library does not have.
var typesGoldenKnownDiffs = map[string]string{
	"e/\"a@xn--ab.com\"":        "an invalid Punycode label: the message is the idna package's",
	"e/\"a\u0301@example.com\"": "NFC normalization of a decomposed local part",
}

func TestTypesGolden(t *testing.T) {
	g := loadTypesGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v, %d types", g.Meta["pydantic"], g.Meta["pydantic_core"], len(g.Results))
	model, err := Compile(reflect.TypeFor[TgFields]())
	if err != nil {
		t.Fatal(err)
	}
	specs := map[string]*Type{}
	for _, f := range model.Fields {
		specs[f.Name] = f.Type
	}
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
			report := func(path, text, msg string) {
				failures++
				if failures <= 12 {
					if len(text) > 100 {
						text = text[:100] + "..."
					}
					t.Errorf("%s %s(%s): %s", path, name, text, msg)
				}
			}
			for i, text := range inputs {
				if _, known := typesGoldenKnownDiffs[name+"/"+text]; known {
					continue
				}
				in, err := jsonx.ParseOrdered([]byte(text))
				if err != nil {
					t.Fatalf("%s: golden input %q does not parse: %v", name, text, err)
				}
				dst := reflect.New(node.GoType).Elem()
				errs := dec.Decode(dst, in, nil)
				var gotVal any
				if errs == nil {
					gotVal = encodeTG(dst)
				}
				if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
					report("decode", text, msg)
				}
				// a string is converted by SetFromString (path, query, header ... parameters)
				if s, ok := in.(string); ok && stringConvertible(node) {
					dst := reflect.New(node.GoType).Elem()
					var errs []ErrorDetail
					if e := node.SetFromString(dst, s); e != nil {
						errs = []ErrorDetail{*e}
					}
					var gotVal any
					if errs == nil {
						gotVal = encodeTG(dst)
					}
					if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
						report("string", text, msg)
					}
				}
				// a list of strings is a repeated query parameter
				if list, ok := in.([]any); ok && (node.Kind == KindSlice || node.Kind == KindSet) && allStrings(list) {
					ss := make([]string, len(list))
					for i, v := range list {
						ss[i] = v.(string)
					}
					dst := reflect.New(node.GoType).Elem()
					errs := node.SetFromStrings(dst, ss)
					var gotVal any
					if errs == nil {
						gotVal = encodeTG(dst)
					}
					if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
						report("strings", text, msg)
					}
				}
			}
			if failures > 12 {
				t.Errorf("%s: %d more mismatches not shown (%d of %d cases fail)", name, failures-12, failures, len(inputs))
			}
		})
	}
	if total < 1000 {
		t.Errorf("only %d golden cases", total)
	}
}

func tgDumps() []TgFields {
	vals := tgDumpsBase()
	for i := range vals {
		vals[i].E = "x@example.com"
		if i%2 == 0 {
			e := Email("y@example.org")
			vals[i].EPtr = &e
		}
		vals[i].EList = make([]Email, i%3)
		for j := range vals[i].EList {
			vals[i].EList[j] = "a@b.co"
		}
		vals[i].UHTTP, vals[i].UAny = "http://example.com/a%20b", "redis://h:6379/0"
		if i%2 == 0 {
			u := HTTPURL("https://x.org/")
			vals[i].UPtr = &u
		}
		vals[i].UList = make([]HTTPURL, i%3)
		for j := range vals[i].UList {
			vals[i].UList[j] = "http://a.co/"
		}
	}
	return vals
}

func tgDumpsBase() []TgFields {
	d := func(y int, m time.Month, day int) Date { return Date{y, m, day} }
	sp := NewSet("z", "y")
	empty := NewSet[string]()
	dp1, dp2 := d(1, 1, 1), d(2020, 1, 1)
	_ = dp2
	t1 := TimeOfDay{10, 20, 30, 500000, false, 0}
	t2 := TimeOfDay{23, 59, 59, 999999, false, 0}
	t3 := TimeOfDay{0, 0, 0, 0, true, 14 * 3600}
	t4 := TimeOfDay{10, 20, 30, 123456, true, 3600}
	return []TgFields{
		{SStr: NewSet("b", "a", "c"), SInt: NewSet(3, 1, 2, -5, 10, 100), SLen: NewSet("x"), SGe: NewSet(2, 1), SLit: NewSet("b", "a"),
			SPtr: &sp, SList: []Set[int]{NewSet(2, 1), NewSet[int]()}, D: d(2020, 1, 2), DPtr: &dp1, DList: []Date{d(9999, 12, 31)},
			DMap: map[string]Date{"k": d(1970, 1, 1)}, T: TimeOfDay{10, 20, 30, 0, false, 0}, TPtr: &t1},
		{SStr: NewSet[string](), SInt: NewSet[int](), SLen: NewSet("é", "a"), SGe: NewSet(1), SLit: NewSet[string](), SList: []Set[int]{},
			D: d(2000, 2, 29), DList: []Date{}, DMap: map[string]Date{}, T: TimeOfDay{0, 0, 0, 1, false, 0}, TPtr: &t2},
		{SStr: NewSet("B", "a", "A", "b", "10", "9", ""), SInt: NewSet(1<<40, -(1 << 40), 0), SLen: NewSet("a"), SGe: NewSet(7),
			SLit: NewSet("a"), SPtr: &empty, SList: []Set[int]{NewSet(1)}, D: d(2020, 12, 31), DList: []Date{d(1, 2, 3), d(4, 5, 6)},
			DMap: map[string]Date{"a": d(2021, 1, 1), "b": d(2020, 1, 1)}, T: TimeOfDay{10, 20, 30, 0, true, 0}, TPtr: &t4},
		{SStr: NewSet("a"), SInt: NewSet(1), SLen: NewSet("a"), SGe: NewSet(1), SLit: NewSet("a"), SPtr: &sp1, SList: []Set[int]{}, D: d(2020, 1, 1),
			DList: []Date{}, DMap: map[string]Date{}, T: TimeOfDay{1, 2, 3, 0, true, -(5*3600 + 30*60)}, TPtr: &t3},
	}
}

var sp1 = NewSet("a")

func TestTypesGoldenDumps(t *testing.T) {
	t.Parallel()
	g := loadTypesGolden(t)
	vals := tgDumps()
	if len(vals) != len(g.Dumps) {
		t.Fatalf("%d values, %d golden dumps", len(vals), len(g.Dumps))
	}
	for i, v := range vals {
		got, err := AppendJSON(nil, v)
		if err != nil || string(got) != g.Dumps[i] {
			t.Errorf("dump %d\n got  %s, %v\n want %s", i, got, err, g.Dumps[i])
		}
		// a response without a response_model is written by jsonable_encoder: the same text
		gj, err := AppendJSONable(nil, v)
		if err != nil || string(gj) != g.Dumps[i] {
			t.Errorf("jsonable %d\n got  %s, %v\n want %s", i, gj, err, g.Dumps[i])
		}
	}
}

func TestTypesGoldenJSONSchema(t *testing.T) {
	t.Parallel()
	g := loadTypesGolden(t)
	typ, err := Compile(reflect.TypeFor[TgFields]())
	if err != nil {
		t.Fatal(err)
	}
	got, err := JSONSchema(typ, ModeValidation, WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()))
	if err != nil {
		t.Fatal(err)
	}
	if have := jsonText(t, got); have != g.Schema {
		t.Errorf("JSON Schema differs from pydantic\n want: %s\n  got: %s", g.Schema, have)
	}
}
