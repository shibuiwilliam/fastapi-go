package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/constraint_golden.json.gz is produced by
// testdata/gen_constraint_golden.py from real pydantic 2.14.4 / pydantic-core
// 2.50.5: for every (type, JSON text) pair the result of
// TypeAdapter(Annotated[T, Field(...)]).validate_python(json.loads(text),
// from_attributes=True), which is how FastAPI validates a request body field,
// and the same for models with a model_validator(mode="after"). The tests replay
// every case through the decoder, and a string input through SetFromString too.

type constraintGolden struct {
	Meta    map[string]any               `json:"meta"`
	Inputs  map[string][]string          `json:"inputs"`
	Results map[string][]laxGoldenResult `json:"results"`
}

func loadConstraintGolden(t testing.TB) *constraintGolden {
	t.Helper()
	f, err := os.Open("testdata/constraint_golden.json.gz")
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
	var g constraintGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// cgFields has one member per constrained type of the golden; the json tag is the
// name of the spec in the generator.
type cgFields struct {
	IGe         int             `json:"i_ge" ge:"1"`
	IGt         int32           `json:"i_gt" gt:"0"`
	ILele       int64           `json:"i_lele" lt:"100" le:"50"`
	IMult       int             `json:"i_mult" multiple_of:"5"`
	IOrder      int64           `json:"i_order" multiple_of:"4" le:"100" lt:"96" ge:"-40" gt:"-44"`
	I8Ge        int8            `json:"i8_ge" ge:"1"`
	I8Le        int8            `json:"i8_le" le:"100" multiple_of:"2"`
	U8Gt        uint8           `json:"u8_gt" gt:"5"`
	U8Neg       uint8           `json:"u8_neg" ge:"-3"`
	U64Le       uint64          `json:"u64_le" le:"1000"`
	U64Mult     uint64          `json:"u64_mult" multiple_of:"7"`
	U64Max      uint64          `json:"u64_max" le:"18446744073709551615"`
	U64Hi       uint64          `json:"u64_hi" ge:"9223372036854775808"`
	IHuge       int64           `json:"i_huge" le:"100000000000000000000" ge:"-100000000000000000000"`
	U64HugeMult uint64          `json:"u64_hugemult" multiple_of:"18446744073709551616"`
	IWhole      int             `json:"i_whole" ge:"1.0" le:"10.0"`
	IBig        int64           `json:"i_big" multiple_of:"3" ge:"-9"`
	PGe         *int32          `json:"p_ge" ge:"1"`
	OLe         Opt[int32]      `json:"o_le" le:"5"`
	FGt         float64         `json:"f_gt" gt:"0"`
	FGeLt       float64         `json:"f_ge_lt" ge:"0.5" lt:"100"`
	FMult       float64         `json:"f_mult" multiple_of:"0.1"`
	FMult5      float64         `json:"f_mult5" multiple_of:"5"`
	FLeI        float64         `json:"f_le_i" le:"10"`
	FAll        float64         `json:"f_all" multiple_of:"0.25" le:"100.5" lt:"100.5" ge:"-1" gt:"-1"`
	F32Le       float32         `json:"f32_le" le:"100"`
	F32Gt       float32         `json:"f32_gt" gt:"-5.5"`
	SLen        string          `json:"s_len" min_length:"2" max_length:"4"`
	SMin1       string          `json:"s_min1" min_length:"1"`
	SPat        string          `json:"s_pat" pattern:"^[a-z]+$"`
	SPatw       string          `json:"s_patw" pattern:"^\\w+$"`
	SPatd       string          `json:"s_patd" pattern:"^\\d{2,3}$"`
	SSearch     string          `json:"s_search" pattern:"b.n"`
	SAll        string          `json:"s_all" min_length:"2" max_length:"5" pattern:"^[a-z0-9]+$"`
	SPtr        *string         `json:"s_ptr" max_length:"3"`
	BLen        []byte          `json:"b_len" min_length:"2" max_length:"3"`
	TGt         time.Time       `json:"t_gt" gt:"1577836800"`
	TRange      time.Time       `json:"t_range" ge:"1500000000" lt:"1600000000.5"`
	TMs         time.Time       `json:"t_ms" le:"1577836800000"`
	DGt         time.Duration   `json:"d_gt" gt:"5"`
	DMult       time.Duration   `json:"d_mult" multiple_of:"5"`
	DRange      time.Duration   `json:"d_range" ge:"1.5" le:"3600"`
	DOrder      time.Duration   `json:"d_order" multiple_of:"5" le:"20" lt:"15" ge:"-20" gt:"-15"`
	TLele       time.Time       `json:"t_lele" le:"1600000000" lt:"1590000000"`
	TGege       time.Time       `json:"t_gege" ge:"1500000000" gt:"1510000000"`
	TOrder      time.Time       `json:"t_order" le:"1600000000" lt:"1590000000" ge:"1500000000" gt:"1510000000"`
	UMax        url.URL         `json:"u_max" max_length:"30"`
	LLen        []int8          `json:"l_len" min_length:"2" max_length:"3"`
	LMin        []int8          `json:"l_min" min_length:"2"`
	LMax1       []string        `json:"l_max1" max_length:"1"`
	LElems      []cgElem        `json:"l_elems" max_length:"2"`
	MLen        map[string]int8 `json:"m_len" min_length:"1" max_length:"2"`
	MInt        map[int32]int8  `json:"m_int" max_length:"2"`
}

type cgElem struct {
	N int8 `json:"n"`
}

// cgModel has several constrained members, and defaults that violate their own
// constraints (pydantic does not validate a default).
type cgModel struct {
	A int32           `json:"a" ge:"1" le:"10"`
	B string          `json:"b" min_length:"2" max_length:"5"`
	C []int8          `json:"c" max_length:"2" default:"[]"`
	D *float64        `json:"d" gt:"0"`
	E map[string]int8 `json:"e" min_length:"1" default:"{}"`
	F string          `json:"f" min_length:"1" default:""`
	G []cgElem        `json:"g" min_length:"1" max_length:"2" default:"[{\"n\":1}]"`
}

// The Validate hooks of the golden.

type hkPlain struct {
	A int32 `json:"a"`
	B int32 `json:"b"`
}

// Validate has a value receiver: the pointer's method set holds it too.
func (h hkPlain) Validate() error {
	if h.A == h.B {
		return errors.New("a must differ from b")
	}
	return nil
}

type hkCustom struct {
	A int32 `json:"a"`
	B int32 `json:"b"`
}

// Validate has a pointer receiver.
func (h *hkCustom) Validate() error {
	if h.A == h.B {
		return NewCustomError("not_different", "{a} equals {b} ({what})", map[string]any{"a": h.A, "b": h.B, "what": "x"})
	}
	if h.A > h.B {
		return NewCustomError("boom", "it blew up", nil)
	}
	return nil
}

type hkNested struct {
	A int32 `json:"a"`
	B int32 `json:"b"`
}

func (h *hkNested) Validate() error {
	if h.A == h.B {
		return NewValidationError(
			NewErrorDetailAt("greater_than", Loc{"a"}, h.A, map[string]any{"gt": 3}),
			NewErrorDetailAt("missing", Loc{"z", "y"}, map[string]any{"q": 1}, nil),
		)
	}
	return nil
}

type hkWrap struct {
	X     int32              `json:"x"`
	Items []hkPlain          `json:"items"`
	One   *hkPlain           `json:"one"`
	By    map[string]hkPlain `json:"by" default:"{}"`
}

type hkMixed struct {
	A int32 `json:"a" ge:"1"`
	B int32 `json:"b"`
}

func (h *hkMixed) Validate() error {
	if h.A > h.B {
		return errors.New("a must not exceed b")
	}
	return nil
}

type hkEven int32

func (e hkEven) Validate() error {
	if e%2 != 0 {
		return errors.New("not even")
	}
	return nil
}

type hkScalars struct {
	Even  hkEven   `json:"even" ge:"2"`
	Evens []hkEven `json:"evens" default:"[]"`
}

// NewErrorDetailAt is a test helper: the catalog error type at a location.
func NewErrorDetailAt(typ string, loc Loc, input any, ctx map[string]any) ErrorDetail {
	d := NewErrorDetail(typ, input, ctx)
	d.Loc = loc
	return d
}

// constraintSpecs maps the golden names to type nodes.
func constraintSpecs(t *testing.T) map[string]*Type {
	t.Helper()
	of := func(typ reflect.Type) *Type {
		n, err := Compile(typ)
		if err != nil {
			t.Fatalf("compile %v: %v", typ, err)
		}
		return n
	}
	out := map[string]*Type{}
	fields := of(reflect.TypeFor[cgFields]())
	for _, f := range fields.Fields {
		out[f.Name] = f.Type
	}
	out["model"] = of(reflect.TypeFor[cgModel]())
	out["hk_plain"] = of(reflect.TypeFor[hkPlain]())
	out["hk_custom"] = of(reflect.TypeFor[hkCustom]())
	out["hk_nested"] = of(reflect.TypeFor[hkNested]())
	out["hk_wrap"] = of(reflect.TypeFor[hkWrap]())
	out["hk_mixed"] = of(reflect.TypeFor[hkMixed]())
	out["hk_scalars"] = of(reflect.TypeFor[hkScalars]())
	return out
}

func TestConstraintGolden(t *testing.T) {
	g := loadConstraintGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v, %d types", g.Meta["pydantic"], g.Meta["pydantic_core"], len(g.Results))
	specs := constraintSpecs(t)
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
				// a string is converted by SetFromString (path, query, header ... parameters)
				if s, ok := in.(string); ok && stringConvertible(node) {
					dst := reflect.New(node.GoType).Elem()
					var errs []ErrorDetail
					if e := node.SetFromString(dst, s); e != nil {
						errs = []ErrorDetail{*e}
					}
					var gotVal any
					if errs == nil {
						gotVal = encodeConstraintValue(dst)
					}
					if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
						report("string", text, msg)
					}
				}
				// a list of strings is a repeated query parameter
				if list, ok := in.([]any); ok && node.Kind == KindSlice && allStrings(list) {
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
	if total < 7000 {
		t.Errorf("only %d golden cases", total)
	}
}

func allStrings(list []any) bool {
	for _, v := range list {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

// stringConvertible reports the nodes SetFromString handles as a scalar.
func stringConvertible(t *Type) bool {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	switch t.Kind {
	case KindStruct, KindSlice, KindMap, KindArray, KindSet:
		return false
	}
	return true
}

// compareConstraintResult is compareDecodeResult for the golden of this file, plus
// two things it does not look at: the ctx values keep their Python type (an int
// bound is an int, a float bound a float: jsonEqual reads 5 and 5.0 as equal), and a
// duration's input is its seconds, not the repr the generic comparison skips. The
// ctx.error of a value_error is the exception object, which the generator records
// with repr (ValueError('...')); FastAPI's JSON of it is {}, and so is Go's.
func compareConstraintResult(spec string, want laxGoldenResult, gotVal any, gotErrs []ErrorDetail) string {
	for _, e := range want.E {
		if s, ok := e["input"].(string); ok && strings.HasPrefix(s, "datetime.timedelta(") {
			return "the golden has a timedelta repr as an input: regenerate it"
		}
		if ctx, ok := e["ctx"].(map[string]any); ok {
			if s, ok := ctx["error"].(string); ok && strings.HasPrefix(s, "ValueError(") {
				ctx["error"] = map[string]any{}
			}
		}
	}
	if msg := compareDecodeResult(spec, want, gotVal, gotErrs); msg != "" {
		return msg
	}
	if want.V == nil && len(want.E) == len(gotErrs) {
		for i, we := range want.E {
			ctx, _ := we["ctx"].(map[string]any)
			for k, wv := range ctx {
				n, ok := wv.(json.Number)
				if !ok {
					continue
				}
				wantInt := !strings.ContainsAny(string(n), ".eE")
				var gotInt bool
				switch gotErrs[i].Ctx[k].(type) {
				case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, *big.Int:
					gotInt = true
				case float32, float64:
				default:
					return fmt.Sprintf("error %d: ctx %s is %T, want a number", i, k, gotErrs[i].Ctx[k])
				}
				if wantInt != gotInt {
					return fmt.Sprintf("error %d: ctx %s is %v (%T), want %s", i, k, gotErrs[i].Ctx[k], gotErrs[i].Ctx[k], n)
				}
			}
		}
	}
	return ""
}

// encodeConstraintValue is encodeDecoded, with a URL written as the lax golden does.
func encodeConstraintValue(v reflect.Value) any {
	if v.Type() == urlType {
		return encodeLaxValue("", v)
	}
	return encodeDecoded(v)
}
