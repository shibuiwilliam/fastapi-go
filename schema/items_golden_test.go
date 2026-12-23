package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/items_golden.json.gz is produced by
// testdata/gen_items_golden.py from real pydantic 2.14.4 / pydantic-core 2.50.5
// (P1-15): for every field of IgFields, the result of
// TypeAdapter(list[Annotated[int, Field(ge=1)]] ...).validate_python(json.loads(text),
// from_attributes=True) for a corpus of JSON texts, and the JSON Schema of the model.
// The tests replay every case through the decoder (and a list of strings through
// SetFromStrings, as a repeated query parameter), and compare the schema text.

type itemsGolden struct {
	Meta    map[string]any               `json:"meta"`
	Inputs  map[string][]string          `json:"inputs"`
	Results map[string][]laxGoldenResult `json:"results"`
	Schema  string                       `json:"schema"`
}

func loadItemsGolden(t testing.TB) *itemsGolden {
	t.Helper()
	f, err := os.Open("testdata/items_golden.json.gz")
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
	var g itemsGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// IgFields has one member per spec of the generator; the json tag is the name of the
// spec. Its name is the title of the model of the JSON Schema case.
type IgFields struct {
	LGe     []int             `json:"l_ge" items_ge:"1"`
	LGt8    []int8            `json:"l_gt8" items_gt:"0"`
	LLit    []string          `json:"l_lit" items_enum:"a,b"`
	LLitInt []int             `json:"l_litint" items_enum:"1,2"`
	LMinlen []string          `json:"l_minlen" items_min_length:"3"`
	LPat    []string          `json:"l_pat" items_pattern:"^[a-z]+$"`
	LStrlen []string          `json:"l_strlen" items_min_length:"2" items_max_length:"4" items_pattern:"^[a-z0-9]+$"`
	LBoth   []int             `json:"l_both" min_length:"1" max_length:"3" items_ge:"1"`
	LPtr    []*int            `json:"l_ptr" items_gt:"0"`
	LFloat  []float64         `json:"l_float" items_gt:"0" items_multiple_of:"0.5"`
	LMult   []int             `json:"l_mult" items_multiple_of:"5" items_le:"100"`
	LU16    []uint16          `json:"l_u16" items_le:"200"`
	LTime   []time.Time       `json:"l_time" items_gt:"1577836800"`
	LBytes  [][]byte          `json:"l_bytes" items_min_length:"2"`
	LLLen   [][]int           `json:"ll_len" items_min_length:"1"`
	LMLen   []map[string]int  `json:"lm_len" items_max_length:"1"`
	PList   *[]int            `json:"p_list" items_ge:"1"`
	MGt     map[string]int    `json:"m_gt" items_gt:"0"`
	MStr    map[string]string `json:"m_str" items_min_length:"2" items_max_length:"4"`
	MLit    map[string]string `json:"m_lit" items_enum:"x,y"`
	MLen    map[string]int    `json:"m_len" min_length:"1" max_length:"2" items_ge:"1"`
	AGe     [3]int            `json:"a_ge" items_ge:"1"`
}

func TestItemsGolden(t *testing.T) {
	g := loadItemsGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v, %d types", g.Meta["pydantic"], g.Meta["pydantic_core"], len(g.Results))
	model, err := Compile(reflect.TypeFor[IgFields]())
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
				in, err := jsonx.ParseOrdered([]byte(text))
				if err != nil {
					t.Fatalf("%s: golden input %q does not parse: %v", name, text, err)
				}
				dst := reflect.New(node.GoType).Elem()
				errs := dec.Decode(dst, in, nil)
				var gotVal any
				if errs == nil {
					gotVal = encodeConstraintValue(dst)
				}
				if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
					report("decode", text, msg)
				}
				// a list of strings is a repeated query parameter
				if list, ok := in.([]any); ok && (node.Kind == KindSlice || node.Kind == KindArray) && allStrings(list) {
					ss := make([]string, len(list))
					for i, v := range list {
						ss[i] = v.(string)
					}
					dst := reflect.New(node.GoType).Elem()
					errs := node.SetFromStrings(dst, ss)
					var gotVal any
					if errs == nil {
						gotVal = encodeConstraintValue(dst)
					}
					if msg := compareItemsStrings(name, results[i], gotVal, errs); msg != "" {
						report("strings", text, msg)
					}
				}
			}
			if failures > 12 {
				t.Errorf("%s: %d more mismatches not shown (%d of %d cases fail)", name, failures-12, failures, len(inputs))
			}
		})
	}
	if total < 2500 {
		t.Errorf("only %d golden cases", total)
	}
}

// compareItemsStrings is compareConstraintResult for a repeated parameter. A fixed
// tuple reports a length error with the list as input, as the decoder does, and the
// golden has no case that differs from that.
func compareItemsStrings(spec string, want laxGoldenResult, gotVal any, gotErrs []ErrorDetail) string {
	return compareConstraintResult(spec, want, gotVal, gotErrs)
}

func TestItemsGoldenJSONSchema(t *testing.T) {
	t.Parallel()
	g := loadItemsGolden(t)
	typ, err := Compile(reflect.TypeFor[IgFields]())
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
