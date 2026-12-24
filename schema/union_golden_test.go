package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The union golden files testdata/union_golden.json.gz,
// testdata/union_golden_jsonschema.json.gz and testdata/union_golden_encode.json.gz
// are produced by testdata/gen_union_golden.py from real pydantic 2.14.4 /
// pydantic-core 2.50.5 and FastAPI 0.168.4 (task P1-18). Regenerate them with
// (needs uv; the output is byte for byte reproducible):
//
//	cd schema/testdata && uv run --python 3.13 --no-project \
//	    --with pydantic==2.14.4 --with fastapi==0.168.4 python -I gen_union_golden.py
//
// What they record, and which task makes the Go side pass it:
//
//   - decoding (P1-19): 132 specs, each a union type with a list of JSON inputs and
//     the result of TypeAdapter(T).validate_python(json.loads(text), from_attributes=True)
//     (how FastAPI validates a body): the value with the index of the member that was
//     chosen, or the errors (type, loc, msg, input, ctx). Smart mode (exactness, the
//     fields-set count), left_to_right, tagged unions, null, the member labels in
//     the loc. A subset is also recorded for validate_json (the strict JSON mode;
//     FastAPI does not use it): tag "P1-19:json-mode".
//   - JSON Schema (P1-21) and the openapi.json of small FastAPI applications (P4).
//   - serialization (P1-20): dump_json, jsonable_encoder and
//     dump_python(mode="json") of values held by unions.
//
// Every Python model has a Go twin of the same name (the ug... types below). The
// cases that the Go design does not support (docs/design/union.md 9: callable
// discriminators, constrained members, Literal members, nested unions) are in the
// golden file as "unsupported" for reference and have no twin.
//
// PENDING CASES. A case whose implementation has not landed carries the tag of
// the task that lands it ("P1-19", "P1-19:json-mode", "P1-20", "P1-21", "P4").
// ugPendingTags lists the tags that are not checked yet: delete a tag from it (or
// give a table entry another tag) and every case with that tag runs. To try the
// cases of a task while it is being implemented without editing this file:
//
//	UNION_GOLDEN_RUN=P1-19 go test ./schema -run TestUnionGolden -v
//
// (a comma-separated list of tags, or "all"). The tests log how many cases each
// pending tag holds. What is already implemented (the type model, the compile
// errors, the discriminator tag order) is checked without tags.

var ugPendingTags = map[string]bool{
	// ugP19JSON stays pending on purpose: the decoder follows pydantic's Python mode,
	// which is how FastAPI validates a body (decision D-025); validate_json (strict
	// JSON mode) differs in 96 of 826 cases and is not implemented.
	ugP19JSON: true,
}

const (
	ugP19     = "P1-19"
	ugP19JSON = "P1-19:json-mode"
	ugP20     = "P1-20"
	ugP21     = "P1-21"
	ugP4      = "P4"
)

// ugActive reports whether the cases tagged with tag are run.
func ugActive(tag string) bool {
	if tag == "" || !ugPendingTags[tag] {
		return true
	}
	run := os.Getenv("UNION_GOLDEN_RUN")
	if run == "all" {
		return true
	}
	for _, r := range strings.Split(run, ",") {
		if strings.TrimSpace(r) == tag {
			return true
		}
	}
	return false
}

// ugTally counts the pending cases by tag, for the log.
type ugTally map[string]int

func (c ugTally) add(tag string, n int) { c[tag] += n }

func (c ugTally) log(t *testing.T) {
	t.Helper()
	tags := make([]string, 0, len(c))
	for k := range c {
		tags = append(tags, k)
	}
	sort.Strings(tags)
	for _, k := range tags {
		t.Logf("pending %s: %d cases not run (UNION_GOLDEN_RUN=%s runs them)", k, c[k], k)
	}
}

// ---------------------------------------------------------------------------
// the Go twins of the Python models

type (
	ugA struct {
		X int `json:"x"`
	}
	ugB struct {
		X string `json:"x"`
	}
	ugItem struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	ugCat struct {
		PetType string `json:"pet_type" enum:"cat"`
		Meows   int    `json:"meows"`
	}
	ugDog struct {
		PetType string  `json:"pet_type" enum:"dog"`
		Barks   float64 `json:"barks"`
	}
	ugBird struct {
		PetType string `json:"pet_type" enum:"bird,parrot"`
		Wings   int    `json:"wings"`
	}
	// the members with the type-level discriminator mark (union.md 3.3): their
	// Python twins are the unmarked classes ugCat, ugDog and ugBird, so the JSON
	// Schema namer renames them.
	ugMCat struct {
		PetType string `json:"pet_type" enum:"cat" discriminator:""`
		Meows   int    `json:"meows"`
	}
	ugMDog struct {
		PetType string  `json:"pet_type" enum:"dog" discriminator:""`
		Barks   float64 `json:"barks"`
	}
	ugMBird struct {
		PetType string `json:"pet_type" enum:"bird,parrot" discriminator:""`
		Wings   int    `json:"wings"`
	}
	ugV1 struct {
		Version int    `json:"version" enum:"1"`
		A       string `json:"a"`
	}
	ugV2 struct {
		Version int    `json:"version" enum:"2,3"`
		B       string `json:"b"`
	}
	ugMV1 struct {
		Version int    `json:"version" enum:"1" discriminator:""`
		A       string `json:"a"`
	}
	ugMV2 struct {
		Version int    `json:"version" enum:"2,3" discriminator:""`
		B       string `json:"b"`
	}
	ugPos struct {
		X int `json:"x" gt:"0"`
	}
	ugNeg struct {
		X int `json:"x" lt:"0"`
	}
	ugEx struct {
		_ struct{} `extra:"forbid"`
		X int      `json:"x"`
	}
	ugValM struct {
		X int `json:"x"`
	}
	ugF1 struct {
		A int `json:"a" default:"0"`
	}
	ugF2 struct {
		A int `json:"a" default:"0"`
		B int `json:"b" default:"0"`
	}
	ugIn struct {
		A int `json:"a" default:"0"`
		B int `json:"b" default:"0"`
	}
	ugD struct {
		Inner map[string]int `json:"inner"`
		Z     int            `json:"z" default:"0"`
	}
	ugC struct {
		Inner ugIn `json:"inner"`
	}
	ugInA struct {
		A int `json:"a"`
	}
	ugLM struct {
		Items []ugInA `json:"items"`
	}
	ugLD struct {
		Items []map[string]int `json:"items"`
	}
	ugN1 struct {
		U Union2[ugF1, ugF2] `json:"u"`
	}
	ugN2 struct {
		U map[string]int `json:"u"`
	}

	// a named string with a Validate hook: the label reads function-after[Validate(), str]
	ugShort string

	ugColor string
	ugPrio  int
	ugRatio float64
)

// Validate is the model_validator(mode="after") / AfterValidator of the Python twins.
func (m *ugValM) Validate() error { return nil }

// Validate is the AfterValidator of the named string.
func (s *ugShort) Validate() error { return nil }

func (ugColor) EnumValues() []any { return []any{ugColor("red"), ugColor("green")} }
func (ugPrio) EnumValues() []any  { return []any{ugPrio(1), ugPrio(2), ugPrio(300)} }
func (ugRatio) EnumValues() []any { return []any{ugRatio(1.5), ugRatio(2.5)} }

// the wrappers: the union with its tag is a field "v" of a model
type (
	ugL2RIntStr struct {
		V Union2[int, string] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RStrInt struct {
		V Union2[string, int] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RFloatInt struct {
		V Union2[float64, int] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RBoolInt struct {
		V Union2[bool, int] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RIntList struct {
		V Union2[int, []int] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RAB struct {
		V Union2[ugA, ugB] `json:"v" union_mode:"left_to_right"`
	}
	ugL2RBA struct {
		V Union2[ugB, ugA] `json:"v" union_mode:"left_to_right"`
	}
	ugL2ROpt struct {
		V *Union2[int, string] `json:"v" union_mode:"left_to_right"`
	}
	ugSmart struct {
		V Union2[int, string] `json:"v" union_mode:"smart"`
	}
	ugSitePet struct {
		V Union2[ugCat, ugDog] `json:"v" discriminator:"pet_type"`
	}
	ugSiteOpt struct {
		V *Union2[ugCat, ugDog] `json:"v" discriminator:"pet_type"`
	}
	ugOwner struct {
		Pet Union2[ugCat, ugDog] `json:"pet" discriminator:"pet_type"`
		N   int                  `json:"n" default:"0"`
	}
	ugHolder struct {
		Owner ugOwner `json:"owner"`
	}
	ugDefU struct {
		V Union2[int, string]  `json:"v" default:"1"`
		W *Union2[int, string] `json:"w"`
	}
)

// ---------------------------------------------------------------------------
// the specs: golden name -> Go type, and the tag of the task that makes it pass

type ugSpec struct {
	typ         reflect.Type
	pending     string // tag of the task for the validate_python results ("" when implemented)
	jsonPending string // tag for the validate_json results
}

func ugDec[T any]() ugSpec {
	return ugSpec{typ: reflect.TypeFor[T](), pending: ugP19, jsonPending: ugP19JSON}
}

func ugDecodeSpecs() map[string]ugSpec {
	return map[string]ugSpec{
		// scalars in smart mode (union.md A.1)
		"int_str": ugDec[Union2[int, string]](), "str_int": ugDec[Union2[string, int]](),
		"int_float": ugDec[Union2[int, float64]](), "float_int": ugDec[Union2[float64, int]](),
		"bool_int": ugDec[Union2[bool, int]](), "int_bool": ugDec[Union2[int, bool]](),
		"bool_str": ugDec[Union2[bool, string]](), "float_str": ugDec[Union2[float64, string]](),
		"str_float": ugDec[Union2[string, float64]](), "bytes_str": ugDec[Union2[[]byte, string]](),
		"str_bytes": ugDec[Union2[string, []byte]](), "int_float_str": ugDec[Union3[int, float64, string]](),
		"bool_int_str": ugDec[Union3[bool, int, string]](), "float_bool": ugDec[Union2[float64, bool]](),
		"datetime_str": ugDec[Union2[time.Time, string]](), "str_datetime": ugDec[Union2[string, time.Time]](),
		"uuid_str": ugDec[Union2[UUID, string]](), "str_uuid": ugDec[Union2[string, UUID]](),
		"uuid_int": ugDec[Union2[UUID, int]](),
		"enum_str": ugDec[Union2[ugColor, string]](), "str_enum": ugDec[Union2[string, ugColor]](),
		"prio_int": ugDec[Union2[ugPrio, int]](), "int_prio": ugDec[Union2[int, ugPrio]](),
		"prio_str": ugDec[Union2[ugPrio, string]](), "ratio_float": ugDec[Union2[ugRatio, float64]](),
		"float_ratio": ugDec[Union2[float64, ugRatio]](),
		"ip_str":      ugDec[Union2[netip.Addr, string]](), "str_ip": ugDec[Union2[string, netip.Addr]](),
		"ip_int": ugDec[Union2[netip.Addr, int]](), "net_str": ugDec[Union2[netip.Prefix, string]](),
		"net_ip":  ugDec[Union2[netip.Prefix, netip.Addr]](),
		"url_str": ugDec[Union2[url.URL, string]](), "str_url": ugDec[Union2[string, url.URL]](),
		"dur_float": ugDec[Union2[time.Duration, float64]](), "float_dur": ugDec[Union2[float64, time.Duration]](),
		"dur_str": ugDec[Union2[time.Duration, string]](),

		// containers
		"list_int_list_str": ugDec[Union2[[]int, []string]](), "list_str_list_int": ugDec[Union2[[]string, []int]](),
		"tuple2_list": ugDec[Union2[[2]int, []int]](), "list_tuple2": ugDec[Union2[[]int, [2]int]](),
		"dict_list": ugDec[Union2[map[string]int, []int]](), "dict_int_dict_str": ugDec[Union2[map[string]int, map[string]string]](),
		"list_list_opt": ugDec[Union2[[]*int, []string]](), "list_or_scalar": ugDec[Union2[[]int, int]](),

		// null in a union: the nullable wrapper
		"opt_int_str": ugDec[*Union2[int, string]](), "none_str_int": ugDec[*Union2[string, int]](),
		"int_none_str": ugDec[*Union2[int, string]](), "opt_int_list": ugDec[*Union2[int, []int]](),
		"opt_ab": ugDec[*Union2[ugA, ugB]](),

		// nested unions are flattened
		"flat3": ugDec[Union3[int, string, []byte]](), "flat3_right": ugDec[Union3[int, string, []byte]](),
		"flat4_opt": ugDec[*Union3[int, string, []byte]](),

		// unions inside containers
		"list_of_union": ugDec[[]Union2[int, string]](), "dict_of_union": ugDec[map[string]Union2[int, string]](),
		"list_union_or_dict": ugDec[Union2[[]Union2[int, string], map[string]int]](),
		"tuple_of_union":     ugDec[[2]Union2[int, string]](),

		// models
		"ab": ugDec[Union2[ugA, ugB]](), "ba": ugDec[Union2[ugB, ugA]](),
		"a_list_a": ugDec[Union2[ugA, []ugA]](), "item_list_item": ugDec[Union2[ugItem, []ugItem]](),
		"a_dict": ugDec[Union2[ugA, map[string]int]](), "dict_a": ugDec[Union2[map[string]int, ugA]](),
		"a_dictany": ugDec[Union2[ugA, map[string]any]](), "dictany_a": ugDec[Union2[map[string]any, ugA]](),
		"a_str": ugDec[Union2[ugA, string]](), "int_a": ugDec[Union2[int, ugA]](),
		"cat_dog_smart": ugDec[Union2[ugCat, ugDog]](), "pos_neg": ugDec[Union2[ugPos, ugNeg]](),
		"a_ex": ugDec[Union2[ugA, ugEx]](), "ex_a": ugDec[Union2[ugEx, ugA]](), "valm_a": ugDec[Union2[ugValM, ugA]](),
		"fs_d_c": ugDec[Union2[ugD, ugC]](), "fs_c_d": ugDec[Union2[ugC, ugD]](),
		"fs_f1_f2": ugDec[Union2[ugF1, ugF2]](), "fs_f2_f1": ugDec[Union2[ugF2, ugF1]](),
		"fs_lm_ld": ugDec[Union2[ugLM, ugLD]](), "fs_ld_lm": ugDec[Union2[ugLD, ugLM]](),
		"nested_union_in_model": ugDec[Union2[ugN1, ugN2]](), "nested_union_in_model_rev": ugDec[Union2[ugN2, ugN1]](),

		// left_to_right and the explicit smart
		"l2r_int_str": ugDec[ugL2RIntStr](), "l2r_str_int": ugDec[ugL2RStrInt](),
		"l2r_float_int": ugDec[ugL2RFloatInt](), "l2r_bool_int": ugDec[ugL2RBoolInt](),
		"l2r_int_list": ugDec[ugL2RIntList](), "l2r_ab": ugDec[ugL2RAB](), "l2r_ba": ugDec[ugL2RBA](),
		"l2r_opt": ugDec[ugL2ROpt](), "smart_explicit": ugDec[ugSmart](),

		// tagged unions: the members' marks (root, list, map, pointer) and the field tag
		"disc_pet": ugDec[Union2[ugMCat, ugMDog]](), "disc_pet_rev": ugDec[Union2[ugMDog, ugMCat]](),
		"disc_pet_opt": ugDec[*Union2[ugMCat, ugMDog]](), "disc_pet_list": ugDec[[]Union2[ugMCat, ugMDog]](),
		"disc_pet_dict": ugDec[map[string]Union2[ugMCat, ugMDog]](), "disc_three": ugDec[Union3[ugMCat, ugMDog, ugMBird]](),
		"disc_site": ugDec[ugSitePet](), "disc_site_opt": ugDec[ugSiteOpt](), "disc_nested_model": ugDec[ugHolder](),
		"disc_int": ugDec[Union2[ugMV1, ugMV2]](), "disc_int_rev": ugDec[Union2[ugMV2, ugMV1]](),

		"defaults": ugDec[ugDefU](),

		// the labels of every kind of member (union.md 5.5)
		"label_bool": ugDec[Union2[bool, string]](), "label_int": ugDec[Union2[int, string]](),
		"label_float": ugDec[Union2[float64, string]](), "label_str": ugDec[Union2[string, bool]](),
		"label_bytes": ugDec[Union2[[]byte, string]](), "label_datetime": ugDec[Union2[time.Time, string]](),
		"label_timedelta": ugDec[Union2[time.Duration, string]](), "label_uuid": ugDec[Union2[UUID, string]](),
		"label_url": ugDec[Union2[url.URL, string]](), "label_ip": ugDec[Union2[netip.Addr, string]](),
		"label_net": ugDec[Union2[netip.Prefix, string]](), "label_enum_str": ugDec[Union2[ugColor, string]](),
		"label_enum_int": ugDec[Union2[ugPrio, string]](), "label_enum_float": ugDec[Union2[ugRatio, string]](),
		"label_list_int": ugDec[Union2[[]int, string]](), "label_list_opt_int": ugDec[Union2[[]*int, string]](),
		"label_list_str": ugDec[Union2[[]string, int]](), "label_tuple_str2": ugDec[Union2[[2]string, int]](),
		"label_tuple_int3": ugDec[Union2[[3]int, string]](), "label_dict_str_int": ugDec[Union2[map[string]int, string]](),
		"label_dict_int_list_str": ugDec[Union2[map[int][]string, string]](),
		"label_list_list_int":     ugDec[Union2[[][]int, string]](), "label_list_dict": ugDec[Union2[[]map[string]int, string]](),
		"label_model": ugDec[Union2[ugA, string]](), "label_model_ex": ugDec[Union2[ugEx, string]](),
		"label_model_validate": ugDec[Union2[ugValM, string]](), "label_list_model": ugDec[Union2[[]ugA, string]](),
		"label_dict_model": ugDec[Union2[map[string]ugA, string]](), "label_str_validate": ugDec[Union2[ugShort, int]](),
		"label_pos_model":           ugDec[Union2[ugPos, string]](),
		"label_list_union":          ugDec[Union2[[]Union2[int, string], bool]](),
		"label_list_nullable_union": ugDec[Union2[[]*Union2[int, string], bool]](),
	}
}

// ---------------------------------------------------------------------------
// golden loading

type ugSpecGolden struct {
	Inputs       []string          `json:"inputs"`
	Results      []laxGoldenResult `json:"results"`
	JSONResults  []laxGoldenResult `json:"json_results"`
	Members      *int              `json:"members"`
	Mode         string            `json:"mode"`
	ExpectedTags *string           `json:"expected_tags"`
	Unsupported  *string           `json:"unsupported"`
}

type ugCompileErrGolden struct {
	Name      string `json:"name"`
	Exception string `json:"exception"`
	Msg       string `json:"msg"`
	Phrase    string `json:"phrase"`
}

type ugDecodeGolden struct {
	Meta          map[string]any          `json:"meta"`
	Specs         map[string]ugSpecGolden `json:"specs"`
	CompileErrors []ugCompileErrGolden    `json:"compile_errors"`
}

type ugSchemaGolden struct {
	Meta    map[string]any                  `json:"meta"`
	Cases   map[string]map[string]string    `json:"cases"`
	Defs    map[string]jsonSchemaGoldenDefs `json:"defs"`
	OpenAPI map[string]string               `json:"openapi"`
}

type ugEncodeCaseGolden struct {
	Name     string          `json:"name"`
	Opts     map[string]any  `json:"opts"`
	DumpJSON json.RawMessage `json:"dump_json"`
	Jsonable json.RawMessage `json:"jsonable"`
	PyJSON   json.RawMessage `json:"py_json"`
}

type ugEncodeGolden struct {
	Meta  map[string]any       `json:"meta"`
	Cases []ugEncodeCaseGolden `json:"cases"`
}

func ugLoad(t testing.TB, name string, v any) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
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
	if err := dec.Decode(v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func ugLoadDecode(t testing.TB) *ugDecodeGolden {
	t.Helper()
	var g ugDecodeGolden
	ugLoad(t, "union_golden.json.gz", &g)
	if g.Meta["pydantic"] != "2.14.4" || len(g.Specs) == 0 {
		t.Fatalf("golden metadata or specs missing: %v", g.Meta)
	}
	return &g
}

// ---------------------------------------------------------------------------
// the tagged form of a decoded Go value (the golden's enc())

type ugEnumer interface{ EnumValues() []any }

func ugIsEnum(t reflect.Type) bool { return t.Implements(reflect.TypeFor[ugEnumer]()) }

// ugEncode turns a decoded Go value into the golden's tagged form. A union is
// {"member": i, "v": ...} with i the 0-based index of the held member.
func ugEncode(v reflect.Value) any {
	if !v.IsValid() {
		return map[string]any{"none": true}
	}
	wrap := func(x any) any {
		if ugIsEnum(v.Type()) {
			return map[string]any{"enum": x}
		}
		return x
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return map[string]any{"none": true}
		}
		return ugEncode(v.Elem())
	case reflect.Bool:
		return map[string]any{"bool": v.Bool()}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v.Type() == reflect.TypeFor[time.Duration]() {
			return encodeLaxValue("", v)
		}
		return wrap(map[string]any{"int": strconv.FormatInt(v.Int(), 10)})
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"int": strconv.FormatUint(v.Uint(), 10)}
	case reflect.Float32, reflect.Float64:
		return wrap(map[string]any{"float": pyFloatRepr(v.Float())})
	case reflect.String:
		return wrap(map[string]any{"str": v.String()})
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return encodeLaxValue("", v)
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = ugEncode(v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Array:
		if v.Type() == reflect.TypeFor[UUID]() {
			return encodeLaxValue("", v)
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = ugEncode(v.Index(i))
		}
		return map[string]any{"list": items}
	case reflect.Map:
		pairs := make([]any, 0, v.Len())
		it := v.MapRange()
		for it.Next() {
			pairs = append(pairs, []any{ugEncode(it.Key()), ugEncode(it.Value())})
		}
		return map[string]any{"dict": pairs}
	case reflect.Struct:
		if isUnionType(v.Type()) {
			i, held := v.Interface().(unionValue).unionGet()
			if i == 0 {
				return map[string]any{"member": -1}
			}
			return map[string]any{"member": i - 1, "v": ugEncode(reflect.ValueOf(held))}
		}
		switch v.Interface().(type) {
		case time.Time, netip.Addr, netip.Prefix, url.URL:
			return encodeLaxValue("", v)
		}
		node, err := Compile(v.Type())
		if err != nil {
			return map[string]any{"unsupported": err.Error()}
		}
		fields := map[string]any{}
		for _, f := range node.Fields {
			fv, _ := f.Value(v, false)
			fields[f.Name] = ugEncode(fv)
		}
		return map[string]any{"model": fields}
	}
	return map[string]any{"unsupported": v.Type().String()}
}

// ugCompareValue compares the golden's value with the tagged form of what Go
// decoded, and returns a description of the first difference ("" when they agree).
func ugCompareValue(want map[string]any, got any) string {
	gm, ok := got.(map[string]any)
	if !ok {
		return fmt.Sprintf("want %v, got %T %v", want, got, got)
	}
	switch {
	case want["member"] != nil:
		wi, _ := want["member"].(json.Number).Int64()
		gi, ok := gm["member"].(int)
		if !ok {
			return fmt.Sprintf("want member %d of a union, got %v", wi, got)
		}
		if int64(gi) != wi {
			return fmt.Sprintf("member: want %d, got %d (value %v)", wi, gi, gm["v"])
		}
		return ugCompareValue(want["v"].(map[string]any), gm["v"])
	case want["enum"] != nil:
		if gm["enum"] == nil {
			return fmt.Sprintf("want an enum %v, got %v", want, got)
		}
		return ugCompareValue(want["enum"].(map[string]any), gm["enum"])
	case want["model"] != nil:
		wm := want["model"].(map[string]any)
		gf, ok := gm["model"].(map[string]any)
		if !ok || len(wm) != len(gf) {
			return fmt.Sprintf("model: want %v, got %v", want, got)
		}
		keys := make([]string, 0, len(wm))
		for k := range wm {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			g, ok := gf[k]
			if !ok {
				return fmt.Sprintf("model: missing field %q in %v", k, got)
			}
			if msg := ugCompareValue(wm[k].(map[string]any), g); msg != "" {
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
			if msg := ugCompareValue(wl[i].(map[string]any), gl[i]); msg != "" {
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
			for j := 0; j < 2; j++ {
				if msg := ugCompareValue(w[j].(map[string]any), g[j]); msg != "" {
					return fmt.Sprintf("dict entry %d: %s", i, msg)
				}
			}
		}
		return ""
	}
	return compareLaxValue("", want, got)
}

// ugCompareResult compares one golden result with what the decoder produced.
func ugCompareResult(want laxGoldenResult, dst reflect.Value, errs []ErrorDetail) string {
	if want.V != nil {
		if errs != nil {
			return fmt.Sprintf("want value %v, got errors %s", want.V, errString(normalizeErrs(errs)))
		}
		return ugCompareValue(want.V, ugEncode(dst))
	}
	if errs == nil {
		return fmt.Sprintf("want errors %v, got value %v", want.E, ugEncode(dst))
	}
	errs = normalizeErrs(errs)
	if len(want.E) != len(errs) {
		return fmt.Sprintf("want %d errors %v, got %d: %s", len(want.E), want.E, len(errs), errString(errs))
	}
	for i, we := range want.E {
		if msg := compareLaxError("", we, errs[i]); msg != "" {
			return fmt.Sprintf("error %d: %s (got %s)", i, msg, errString(errs))
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// type model: checked now (P1-17)

// ugFirstUnion returns the first KindUnion node met going through the node's
// pointers, elements and fields in declaration order.
func ugFirstUnion(t *Type, seen map[*Type]bool) *Type {
	if t == nil || seen[t] {
		return nil
	}
	seen[t] = true
	switch t.Kind {
	case KindUnion:
		return t
	case KindPtr, KindOpt, KindSlice, KindArray, KindMap:
		return ugFirstUnion(t.Elem, seen)
	case KindStruct:
		for _, f := range t.Fields {
			if u := ugFirstUnion(f.Type, seen); u != nil {
				return u
			}
		}
	}
	return nil
}

// ugTagsRepr writes the tag values of a discriminator the way pydantic's
// expected_tags is written: the repr of each value, joined by ", ".
func ugTagsRepr(d *Discriminator) string {
	parts := make([]string, len(d.Choices))
	for i, c := range d.Choices {
		switch v := c.Value.(type) {
		case string:
			parts[i] = "'" + v + "'"
		case int64:
			parts[i] = strconv.FormatInt(v, 10)
		default:
			parts[i] = fmt.Sprint(v)
		}
	}
	return strings.Join(parts, ", ")
}

// TestUnionGoldenSpecsMatch checks that every golden spec has a Go twin (or is
// recorded as unsupported) and the other way round.
func TestUnionGoldenSpecsMatch(t *testing.T) {
	t.Parallel()
	g := ugLoadDecode(t)
	specs := ugDecodeSpecs()
	unsupported, cases := 0, 0
	for name, sg := range g.Specs {
		if sg.Unsupported != nil {
			unsupported++
			if _, ok := specs[name]; ok {
				t.Errorf("spec %q is unsupported by the design (%s) but has a Go twin", name, *sg.Unsupported)
			}
			continue
		}
		cases += len(sg.Inputs)
		if _, ok := specs[name]; !ok {
			t.Errorf("golden spec %q has no Go twin in ugDecodeSpecs", name)
		}
		if len(sg.Inputs) != len(sg.Results) {
			t.Errorf("spec %q: %d inputs, %d results", name, len(sg.Inputs), len(sg.Results))
		}
		if sg.JSONResults != nil && len(sg.JSONResults) != len(sg.Inputs) {
			t.Errorf("spec %q: %d inputs, %d json-mode results", name, len(sg.Inputs), len(sg.JSONResults))
		}
	}
	for name := range specs {
		if _, ok := g.Specs[name]; !ok {
			t.Errorf("Go twin %q is not in the golden file: regenerate it", name)
		}
	}
	t.Logf("golden: pydantic %v / pydantic-core %v / fastapi %v: %d specs with a twin (%d cases), %d unsupported by the design",
		g.Meta["pydantic"], g.Meta["pydantic_core"], g.Meta["fastapi"], len(specs), cases, unsupported)
	if len(specs) < 130 || cases < 1500 {
		t.Errorf("only %d specs / %d cases", len(specs), cases)
	}
}

// TestUnionGoldenCompile compiles every Go twin and checks what the golden says
// about the union node: the member count, the matching mode and, for a tagged
// union, the tag values in pydantic's expected_tags order.
func TestUnionGoldenCompile(t *testing.T) {
	t.Parallel()
	g := ugLoadDecode(t)
	for name, sp := range ugDecodeSpecs() {
		sg, ok := g.Specs[name]
		if !ok {
			continue // TestUnionGoldenSpecsMatch reports it
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ct, err := Compile(sp.typ)
			if err != nil {
				t.Fatalf("Compile(%v): %v", sp.typ, err)
			}
			u := ugFirstUnion(ct, map[*Type]bool{})
			if u == nil {
				t.Fatalf("%v: no union node in %v", sp.typ, ct.Kind)
			}
			if sg.Members != nil && len(u.Members) != *sg.Members {
				t.Errorf("%d members, golden says %d", len(u.Members), *sg.Members)
			}
			switch sg.Mode {
			case "tagged":
				if u.Discriminator == nil {
					t.Fatalf("pydantic makes this a tagged union (expected_tags %v), Compile gives a %v union", sg.ExpectedTags, u.UnionMode)
				}
				if sg.ExpectedTags != nil {
					if got := ugTagsRepr(u.Discriminator); got != *sg.ExpectedTags {
						t.Errorf("tags %s, pydantic's expected_tags %s", got, *sg.ExpectedTags)
					}
				}
			case "left_to_right":
				if u.Discriminator != nil || u.UnionMode != UnionLeftToRight {
					t.Errorf("want a left_to_right union, got discriminator %v mode %v", u.Discriminator, u.UnionMode)
				}
			default:
				if u.Discriminator != nil || u.UnionMode != UnionSmart {
					t.Errorf("want a smart union, got discriminator %v mode %v", u.Discriminator, u.UnionMode)
				}
			}
		})
	}
}

// The models pydantic refuses to build and what Go says about their twins.
type (
	ugNoLit struct {
		PetType string `json:"pet_type"`
		Z       int    `json:"z"`
	}
	ugNoField struct {
		Z int `json:"z"`
	}
	ugDupA struct {
		PetType string `json:"pet_type" enum:"cat"`
		Z       int    `json:"z"`
	}
	ugDupB struct {
		PetType string `json:"pet_type" enum:"cat,dog"`
		Z       int    `json:"z"`
	}
	ugBadNotLiteral struct {
		V Union2[ugCat, ugNoLit] `json:"v" discriminator:"pet_type"`
	}
	ugBadMissingField struct {
		V Union2[ugCat, ugNoField] `json:"v" discriminator:"pet_type"`
	}
	ugBadDuplicateTag struct {
		V Union2[ugDupA, ugDupB] `json:"v" discriminator:"pet_type"`
	}
	ugBadNotModel struct {
		V Union2[int, ugCat] `json:"v" discriminator:"pet_type"`
	}
)

// TestUnionGoldenCompileErrors checks that Compile refuses the unions pydantic
// refuses (docs/design/union.md 4.3 checks 8 to 10). The Go message says the same
// thing as pydantic's; for the phrases that are pydantic's own words the test
// requires the golden message to contain the Go phrase.
func TestUnionGoldenCompileErrors(t *testing.T) {
	t.Parallel()
	g := ugLoadDecode(t)
	cases := map[string]struct {
		typ      reflect.Type
		phrase   string // what the Go error must contain
		verbatim bool   // the phrase is pydantic's wording: the golden message contains it too
	}{
		"disc_not_literal":   {reflect.TypeFor[ugBadNotLiteral](), "needs field 'pet_type' to be of type Literal", false},
		"disc_missing_field": {reflect.TypeFor[ugBadMissingField](), "needs field 'pet_type'", false},
		"disc_duplicate_tag": {reflect.TypeFor[ugBadDuplicateTag](), "Value 'cat' for discriminator 'pet_type' mapped to multiple choices", true},
		"disc_not_a_model":   {reflect.TypeFor[ugBadNotModel](), "is not a valid discriminated union variant", true},
	}
	seen := map[string]bool{}
	for _, c := range g.CompileErrors {
		seen[c.Name] = true
		want, ok := cases[c.Name]
		if !ok {
			t.Errorf("golden compile error %q has no Go twin", c.Name)
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			if want.verbatim && !strings.Contains(c.Msg, want.phrase) {
				t.Errorf("golden message %q does not contain %q", c.Msg, want.phrase)
			}
			_, err := Compile(want.typ)
			if err == nil {
				t.Fatalf("Compile(%v) succeeded; pydantic raises %s: %s", want.typ, c.Exception, c.Msg)
			}
			if !strings.Contains(err.Error(), want.phrase) {
				t.Errorf("Compile error %q does not contain %q (pydantic %s: %s)", err, want.phrase, c.Exception, c.Msg)
			}
		})
	}
	for name := range cases {
		if !seen[name] {
			t.Errorf("Go twin %q is not in the golden file", name)
		}
	}
}

// ugEchoErrors turns the golden's errors back into ErrorDetails (a loc item that is
// a JSON number becomes an int, as the decoder's Loc has it).
func ugEchoErrors(want []map[string]any) []ErrorDetail {
	out := make([]ErrorDetail, len(want))
	for i, e := range want {
		loc := Loc{}
		for _, item := range e["loc"].([]any) {
			if n, ok := item.(json.Number); ok {
				k, _ := n.Int64()
				loc = append(loc, int(k))
			} else {
				loc = append(loc, item)
			}
		}
		d := ErrorDetail{Type: e["type"].(string), Loc: loc, Msg: e["msg"].(string), Input: e["input"]}
		if c, ok := e["ctx"].(map[string]any); ok {
			d.Ctx = c
		}
		out[i] = d
	}
	return out
}

// TestUnionGoldenHarness tests the comparison itself, which has to be right
// before the decoder of unions (P1-19) is judged by it: the errors of the golden
// compare equal to themselves in the form the decoder produces them, and a few
// values built by hand (what a correct decoder stores) compare equal to the golden
// values while the wrong member or a wrong value does not.
func TestUnionGoldenHarness(t *testing.T) {
	t.Parallel()
	g := ugLoadDecode(t)
	errors := 0
	for name, sg := range g.Specs {
		for i, r := range sg.Results {
			if r.E == nil {
				continue
			}
			errors++
			if msg := ugCompareResult(r, reflect.Value{}, ugEchoErrors(r.E)); msg != "" {
				t.Errorf("%s(%s): the golden's errors do not compare equal to themselves: %s", name, sg.Inputs[i], msg)
			}
			if len(r.E) > 0 {
				bad := ugEchoErrors(r.E)
				bad[0].Msg += "!"
				if msg := ugCompareResult(r, reflect.Value{}, bad); msg == "" {
					t.Errorf("%s(%s): a changed message compares equal", name, sg.Inputs[i])
				}
			}
		}
	}
	if errors < 800 {
		t.Errorf("only %d error cases", errors)
	}

	one := func(v Union2[int, string]) *Union2[int, string] { return &v }
	hand := []struct {
		spec, input string
		value       any
	}{
		{"int_str", `1`, ugA1[int, string](1)},
		{"int_str", `"1"`, ugA2[int, string]("1")},
		{"int_str", `true`, ugA1[int, string](1)},
		{"float_int", `"1"`, ugA1[float64, int](1)},
		{"float_int", `1`, ugA2[float64, int](1)},
		{"bool_int", `"1"`, ugA1[bool, int](true)},
		{"bool_int", `1`, ugA2[bool, int](1)},
		{"ab", `{"x": "1"}`, ugA2[ugA, ugB](ugB{X: "1"})},
		{"ab", `{"x": 1}`, ugA1[ugA, ugB](ugA{X: 1})},
		{"opt_int_str", `null`, (*Union2[int, string])(nil)},
		{"opt_int_str", `"abc"`, one(ugA2[int, string]("abc"))},
		{"list_int_list_str", `["1"]`, ugA2[[]int, []string]([]string{"1"})},
		{"list_int_list_str", `[]`, ugA1[[]int, []string]([]int{})},
		{"disc_pet", `{"pet_type": "dog", "barks": 1}`, ugA2[ugMCat, ugMDog](ugMDog{PetType: "dog", Barks: 1})},
		{"disc_site", `{"v": {"pet_type": "cat", "meows": 1}}`, ugSitePet{V: ugA1[ugCat, ugDog](ugCat{PetType: "cat", Meows: 1})}},
		{"uuid_str", `"12345678-1234-5678-1234-567812345678"`, ugA2[UUID, string]("12345678-1234-5678-1234-567812345678")},
		{"defaults", `{}`, ugDefU{V: ugA1[int, string](1)}},
	}
	for _, h := range hand {
		sg := g.Specs[h.spec]
		idx := -1
		for i, in := range sg.Inputs {
			if in == h.input {
				idx = i
			}
		}
		if idx < 0 {
			t.Errorf("%s: input %s is not in the golden file", h.spec, h.input)
			continue
		}
		v := reflect.ValueOf(h.value)
		if msg := ugCompareResult(sg.Results[idx], v, nil); msg != "" {
			t.Errorf("%s(%s): %s", h.spec, h.input, msg)
		}
	}
	// the wrong member must not compare equal
	sg := g.Specs["int_str"]
	for i, in := range sg.Inputs {
		if in == `"1"` {
			if msg := ugCompareResult(sg.Results[i], reflect.ValueOf(ugA1[int, string](1)), nil); msg == "" {
				t.Error("the wrong member compares equal")
			}
		}
	}
}

// ---------------------------------------------------------------------------
// decoding (P1-19)

// ugRunDecode decodes one JSON text and returns the destination value and errors.
func ugRunDecode(dec *Decoder, typ *Type, text string) (reflect.Value, []ErrorDetail, error) {
	in, err := jsonx.ParseOrdered([]byte(text))
	if err != nil {
		return reflect.Value{}, nil, fmt.Errorf("golden input %q does not parse: %w", text, err)
	}
	dst := reflect.New(typ.GoType).Elem()
	return dst, dec.Decode(dst, in, nil), nil
}

// ugRunSpecs runs the cases of every spec whose tag is active; jsonMode selects the
// validate_json results.
func ugRunSpecs(t *testing.T, jsonMode bool) {
	g := ugLoadDecode(t)
	tally := ugTally{}
	total := 0
	for name, sp := range ugDecodeSpecs() {
		sg, ok := g.Specs[name]
		if !ok {
			continue
		}
		results, tag := sg.Results, sp.pending
		if jsonMode {
			results, tag = sg.JSONResults, sp.jsonPending
		}
		if len(results) == 0 {
			continue
		}
		if !ugActive(tag) {
			tally.add(tag, len(results))
			continue
		}
		total += len(results)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ct, err := Compile(sp.typ)
			if err != nil {
				t.Fatal(err)
			}
			dec, err := ct.Decoder()
			if err != nil {
				t.Fatal(err)
			}
			for i, text := range sg.Inputs {
				dst, errs, perr := ugRunDecode(dec, ct, text)
				if perr != nil {
					t.Fatal(perr)
				}
				if msg := ugCompareResult(results[i], dst, errs); msg != "" {
					t.Errorf("%s(%s): %s", name, text, msg)
				}
			}
		})
	}
	tally.log(t)
	if total > 0 {
		t.Logf("%d decoding cases run", total)
	}
}

// TestUnionGoldenDecode replays TypeAdapter(T).validate_python(json.loads(text),
// from_attributes=True) for every union spec: the chosen member and value, or the
// errors with their labelled locs.
func TestUnionGoldenDecode(t *testing.T) { ugRunSpecs(t, false) }

// TestUnionGoldenDecodeJSONMode replays validate_json (strict JSON mode) for the
// specs that have it. FastAPI validates a body in Python mode, so this is the
// reference for the TypeAdapter.ValidateJSON path only; the cases where the result
// differs from Python mode (a str that is a UUID or a datetime in a Union[UUID,
// str] prefers the UUID in JSON mode) are the ones to look at before deciding
// whether the Go decoder models them at all. It does not (the Go decoder is the
// Python mode: FastAPI validates json.loads(body), decision D-025), so the cases
// stay pending under their own tag; UNION_GOLDEN_RUN=P1-19:json-mode lists the 96
// that differ.
func TestUnionGoldenDecodeJSONMode(t *testing.T) { ugRunSpecs(t, true) }

// ---------------------------------------------------------------------------
// JSON Schema (P1-21) and OpenAPI (P4)

type (
	ugJsItem struct {
		Name string `json:"name"`
	}
	ugPage[T any] struct {
		Items []T `json:"items"`
	}
	ugJsFields struct {
		A Union2[int, string]           `json:"a"`
		B Union2[int, string]           `json:"b" default:"1"`
		C *Union2[int, string]          `json:"c"`
		D Union2[ugJsItem, []ugJsItem]  `json:"d"`
		E Union2[ugCat, ugDog]          `json:"e" discriminator:"pet_type"`
		F *Union2[ugCat, ugDog]         `json:"f" discriminator:"pet_type"`
		H Union2[ugCat, ugDog]          `json:"h"`
		J *Union2[int, string]          `json:"j" required:"true"`
		L *Union2[ugJsItem, ugCat]      `json:"l" required:"true"`
		M Union2[[]int, []string]       `json:"m"`
		N Union3[int, float64, string]  `json:"n"`
		O Union2[time.Time, UUID]       `json:"o"`
		P Union2[ugColor, int]          `json:"p"`
		Q Union2[map[string]int, []int] `json:"q"`
		R Union2[ugV1, ugV2]            `json:"r" discriminator:"version"`
		S Union3[ugCat, ugDog, ugBird]  `json:"s" discriminator:"pet_type"`
		U Union2[bool, int]             `json:"u"`
		V Union2[int, string]           `json:"v" default:"\"x\""`
		W Union2[[]byte, string]        `json:"w"`
		X Union2[int, string]           `json:"x" title:"X title" description:"d" examples:"[1,\"a\"]"`
		Y Union2[int, string]           `json:"y" default:"1" deprecated:"true"`
		Z Union2[int, string]           `json:"z" union_mode:"left_to_right"`
	}
	ugJsLists struct {
		G []Union2[ugMCat, ugMDog]          `json:"g"`
		T map[string]Union2[ugMCat, ugMDog] `json:"t"`
		K *[]Union2[ugMCat, ugMDog]         `json:"k"`
	}
	ugJsOwner struct {
		Pet   Union2[ugMCat, ugMDog]  `json:"pet"`
		Spare *Union2[ugMCat, ugMDog] `json:"spare"`
	}
	ugJsNested struct {
		Pets  []Union2[ugMCat, ugMDog] `json:"pets"`
		Owner ugJsOwner                `json:"owner"`
	}
	ugJsDefaultModel struct {
		Pet Union2[ugCat, ugDog]   `json:"pet" default:"{\"pet_type\":\"cat\",\"meows\":1}"`
		N   *Union2[ugJsItem, int] `json:"n"`
	}
)

// ugJSNamer names the Go twins like the Python classes: the test package is
// __main__, and the marked members ugMCat ... are the Python classes ugCat ...
type ugJSNamer struct{ DefaultNamer }

func ugNewNamer() ugJSNamer {
	return ugJSNamer{DefaultNamer{Package: func(string) string { return "__main__" }}}
}

func ugRename(t *Type) (string, bool) {
	switch t.GoType {
	case reflect.TypeFor[ugMCat]():
		return "ugCat", true
	case reflect.TypeFor[ugMDog]():
		return "ugDog", true
	case reflect.TypeFor[ugMBird]():
		return "ugBird", true
	case reflect.TypeFor[ugMV1]():
		return "ugV1", true
	case reflect.TypeFor[ugMV2]():
		return "ugV2", true
	}
	return "", false
}

func (n ugJSNamer) Title(t *Type) string {
	if s, ok := ugRename(t); ok {
		return s
	}
	return n.DefaultNamer.Title(t)
}

func (n ugJSNamer) ShortName(t *Type) string {
	if s, ok := ugRename(t); ok {
		return s
	}
	return n.DefaultNamer.ShortName(t)
}

func (n ugJSNamer) QualifiedName(t *Type) string {
	if s, ok := ugRename(t); ok {
		return "__main__." + s
	}
	return n.DefaultNamer.QualifiedName(t)
}

type ugSchemaSpec struct {
	typ     reflect.Type
	pending string
}

func ugSch[T any]() ugSchemaSpec { return ugSchemaSpec{reflect.TypeFor[T](), ugP21} }

// ugSchemaSpecs maps the golden case names of TypeAdapter(T).json_schema(...) to the
// Go twins.
func ugSchemaSpecs() map[string]ugSchemaSpec {
	return map[string]ugSchemaSpec{
		"int_str": ugSch[Union2[int, string]](), "str_int": ugSch[Union2[string, int]](),
		"opt_int_str": ugSch[*Union2[int, string]](), "item_list_item": ugSch[Union2[ugJsItem, []ugJsItem]](),
		"list_int_str": ugSch[[]Union2[int, string]](), "int_float_str": ugSch[Union3[int, float64, string]](),
		"bool_int_str": ugSch[Union3[bool, int, string]](), "list_int_list_str": ugSch[Union2[[]int, []string]](),
		"nested_flat": ugSch[Union3[int, string, []byte]](), "nested_flat_null": ugSch[*Union3[int, string, []byte]](),
		"union_dup": ugSch[Union2[int, string]](),
		"disc_pet":  ugSch[Union2[ugMCat, ugMDog]](), "disc_int": ugSch[Union2[ugMV1, ugMV2]](),
		"disc_three": ugSch[Union3[ugMCat, ugMDog, ugMBird]](), "disc_opt": ugSch[*Union2[ugMCat, ugMDog]](),
		"disc_list": ugSch[[]Union2[ugMCat, ugMDog]](), "disc_dict": ugSch[map[string]Union2[ugMCat, ugMDog]](),
		"smart_cat_dog": ugSch[Union2[ugCat, ugDog]](), "model_models": ugSch[Union2[ugA, ugB]](),
		"datetime_uuid": ugSch[Union2[time.Time, UUID]](), "enum_int": ugSch[Union2[ugColor, int]](),
		"dict_list": ugSch[Union2[map[string]int, []int]](), "url_str": ugSch[Union2[url.URL, string]](),
		// P1-14 names a generic by display_as_type: a union argument is Union[int, str]
		"page_union": ugSch[ugPage[Union2[int, string]]](), "page_opt_union": ugSch[ugPage[*Union2[int, string]]](),
		"page_page_union": ugSch[ugPage[ugPage[Union2[int, string]]]](),
		"fields":          ugSch[ugJsFields](), "lists": ugSch[ugJsLists](), "owner": ugSch[ugJsOwner](),
		"nested": ugSch[ugJsNested](), "default_model": ugSch[ugJsDefaultModel](),
		"tuple_union": ugSch[[2]Union2[int, string]](), "opt_disc_list": ugSch[*[]Union2[ugMCat, ugMDog]](),
	}
}

type ugDefsInput struct {
	key  string
	mode Mode
	typ  reflect.Type
}

func ugDefsInputs() map[string][]ugDefsInput {
	return map[string][]ugDefsInput{
		"owner_modes": {{"in", ModeValidation, reflect.TypeFor[ugJsOwner]()}, {"out", ModeSerialization, reflect.TypeFor[ugJsOwner]()}},
		"disc_shared": {{"a", ModeValidation, reflect.TypeFor[Union2[ugMCat, ugMDog]]()},
			{"b", ModeValidation, reflect.TypeFor[[]Union2[ugMCat, ugMDog]]()},
			{"c", ModeSerialization, reflect.TypeFor[ugJsNested]()}},
		"union_generic": {{"a", ModeValidation, reflect.TypeFor[ugPage[Union2[int, string]]]()},
			{"b", ModeSerialization, reflect.TypeFor[ugPage[*Union2[int, string]]]()}},
	}
}

// TestUnionGoldenTwinsCompile compiles the twins of the JSON Schema and the
// serialization cases (the decoding twins are compiled by TestUnionGoldenCompile).
func TestUnionGoldenTwinsCompile(t *testing.T) {
	t.Parallel()
	var types []reflect.Type
	for _, s := range ugSchemaSpecs() {
		types = append(types, s.typ)
	}
	for _, ins := range ugDefsInputs() {
		for _, in := range ins {
			types = append(types, in.typ)
		}
	}
	for _, c := range ugEncodeCases() {
		types = append(types, reflect.TypeOf(c.build()))
	}
	for _, typ := range types {
		if _, err := Compile(typ); err != nil {
			t.Errorf("Compile(%v): %v", typ, err)
		}
	}
}

// TestUnionGoldenJSONSchema compares the JSON Schema of every twin, in both modes,
// with TypeAdapter(T).json_schema (the text, key order included), and the
// definitions of the FastAPI path (GenerateJsonSchema.generate_definitions).
// Pending until the JSON Schema of unions (P1-21).
func TestUnionGoldenJSONSchema(t *testing.T) {
	var g ugSchemaGolden
	ugLoad(t, "union_golden_jsonschema.json.gz", &g)
	specs := ugSchemaSpecs()
	tally := ugTally{}
	run := 0
	names := make([]string, 0, len(g.Cases))
	for name := range g.Cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		sp, ok := specs[name]
		if !ok {
			t.Errorf("golden JSON Schema case %q has no Go twin", name)
			continue
		}
		if !ugActive(sp.pending) {
			tally.add(sp.pending, 2)
			continue
		}
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			run++
			t.Run(name+"/"+modeName(mode), func(t *testing.T) {
				t.Parallel()
				ct, err := Compile(sp.typ)
				if err != nil {
					t.Fatal(err)
				}
				got, err := JSONSchema(ct, mode, WithRefTemplate(goldenRefTemplate), WithNamer(ugNewNamer()))
				if err != nil {
					t.Fatal(err)
				}
				if want, have := g.Cases[name][modeName(mode)], jsonText(t, got); want != have {
					t.Errorf("JSON Schema differs from pydantic\n want: %s\n  got: %s", want, have)
				}
			})
		}
	}
	for name := range specs {
		if _, ok := g.Cases[name]; !ok {
			t.Errorf("Go twin %q has no golden JSON Schema case", name)
		}
	}
	inputs := ugDefsInputs()
	for name, want := range g.Defs {
		ins, ok := inputs[name]
		if !ok {
			t.Errorf("golden definitions case %q has no Go inputs", name)
			continue
		}
		if !ugActive(ugP21) {
			tally.add(ugP21, len(want.Roots)+1)
			continue
		}
		run += len(want.Roots) + 1
		t.Run("defs/"+name, func(t *testing.T) {
			t.Parallel()
			gen := NewSchemaGenerator(WithRefTemplate(goldenRefTemplate), WithNamer(ugNewNamer()))
			roots := map[string]*Object{}
			for _, in := range ins {
				ct, err := Compile(in.typ)
				if err != nil {
					t.Fatal(err)
				}
				root, err := gen.Add(ct, in.mode)
				if err != nil {
					t.Fatal(err)
				}
				roots[in.key+"/"+modeName(in.mode)] = root
			}
			defs, err := gen.Definitions()
			if err != nil {
				t.Fatal(err)
			}
			if have := jsonText(t, defs); have != want.Defs {
				t.Errorf("definitions differ from pydantic\n want: %s\n  got: %s", want.Defs, have)
			}
			for key, root := range roots {
				if have := jsonText(t, sortSchema(root, "").(*Object)); have != want.Roots[key] {
					t.Errorf("root %s differs from pydantic\n want: %s\n  got: %s", key, want.Roots[key], have)
				}
			}
		})
	}
	for name := range inputs {
		if _, ok := g.Defs[name]; !ok {
			t.Errorf("Go inputs %q have no golden definitions case", name)
		}
	}
	tally.log(t)
	if run > 0 {
		t.Logf("%d JSON Schema cases run", run)
	}
	if len(g.Cases) < 30 {
		t.Errorf("only %d JSON Schema cases", len(g.Cases))
	}
}

// TestUnionGoldenOpenAPI holds the openapi.json that FastAPI 0.168.4 produces for
// small applications with unions: a smart and a discriminated body, a union query
// parameter (scalar, list and optional), a response_model union (the
// "Response ... Get" title), a discriminated response_model, a list of unions and
// the Item | list[Item] body. The openapi package compares the document with the
// one of the same application written in Go (openapi/union_openapi_test.go); this
// test checks the golden file itself, so that a regeneration that lost a route
// fails.
func TestUnionGoldenOpenAPI(t *testing.T) {
	var g ugSchemaGolden
	ugLoad(t, "union_golden_jsonschema.json.gz", &g)
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(g.OpenAPI["app"]), &doc); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/u", "/d", "/q", "/ql", "/qopt", "/r", "/rd", "/rl", "/items/{item_id}", "/lst"} {
		if _, ok := doc.Paths[p]; !ok {
			t.Errorf("the golden openapi.json has no path %s", p)
		}
	}
	for _, s := range []string{"ugA", "ugB", "ugCat", "ugDog", "ugItem", "HTTPValidationError"} {
		if _, ok := doc.Components.Schemas[s]; !ok {
			t.Errorf("the golden openapi.json has no component %s", s)
		}
	}
	if !strings.Contains(g.OpenAPI["app"], `"discriminator":{"propertyName":"pet_type","mapping":{"cat":"#/components/schemas/ugCat","dog":"#/components/schemas/ugDog"}}`) {
		t.Error("the golden openapi.json has no discriminator with a mapping")
	}
	// The document itself is compared with the one the Go application builds in
	// openapi/union_openapi_test.go (package schema cannot import the root package).
	t.Logf("openapi.json: %d paths, %d components; compared in package openapi", len(doc.Paths), len(doc.Components.Schemas))
}

// ---------------------------------------------------------------------------
// serialization (P1-20)

type (
	ugNoneM struct {
		A *int `json:"a"`
		B int  `json:"b"`
	}
	ugEncDef struct {
		U Union2[int, string] `json:"u" default:"1"`
		N int                 `json:"n" default:"0"`
	}
	ugEncOpt struct {
		U *Union2[int, string] `json:"u"`
		V int                  `json:"v"`
	}
	ugEncAll struct {
		U Union2[int, string]      `json:"u"`
		M Union2[ugItem, []ugItem] `json:"m"`
		O *Union2[int, string]     `json:"o"`
	}
	ugEncNest struct {
		Items []Union2[ugA, ugB]     `json:"items"`
		Pet   Union2[ugMCat, ugMDog] `json:"pet"`
	}
	ugEncTime struct {
		T Union2[time.Time, string] `json:"t"`
		I Union2[UUID, int]         `json:"i"`
	}
)

func ugA1[A, B any](v A) Union2[A, B] {
	var u Union2[A, B]
	u.Set1(v)
	return u
}

func ugA2[A, B any](v B) Union2[A, B] {
	var u Union2[A, B]
	u.Set2(v)
	return u
}

type ugEncCase struct {
	build   func() any
	pending string
}

func ugEnc(build func() any) ugEncCase { return ugEncCase{build, ugP20} }

func ugEncodeCases() map[string]ugEncCase {
	two := 2
	uid, _ := ParseUUID("12345678-1234-5678-1234-567812345678")
	optIS := func(v Union2[int, string]) *Union2[int, string] { return &v }
	return map[string]ugEncCase{
		"int_int":        ugEnc(func() any { return ugA1[int, string](5) }),
		"int_str":        ugEnc(func() any { return ugA2[int, string]("x") }),
		"int_str_digits": ugEnc(func() any { return ugA2[int, string]("5") }),
		"float_float":    ugEnc(func() any { return ugA1[float64, int](1.0) }),
		"float_int":      ugEnc(func() any { return ugA2[float64, int](1) }),
		"float_half":     ugEnc(func() any { return ugA1[float64, int](1.5) }),
		"bool_bool":      ugEnc(func() any { return ugA1[bool, int](true) }),
		"bool_int":       ugEnc(func() any { return ugA2[bool, int](1) }),
		"model_a":        ugEnc(func() any { return ugA1[ugA, ugB](ugA{X: 1}) }),
		"model_b":        ugEnc(func() any { return ugA2[ugA, ugB](ugB{X: "1"}) }),
		"opt_none":       ugEnc(func() any { return (*Union2[int, string])(nil) }),
		"opt_value":      ugEnc(func() any { return optIS(ugA2[int, string]("x")) }),
		"list_of_unions": ugEnc(func() any {
			return []Union2[int, string]{ugA1[int, string](1), ugA2[int, string]("a"), ugA1[int, string](2)}
		}),
		"dict_of_unions": ugEnc(func() any {
			return map[string]Union2[int, string]{"a": ugA1[int, string](1), "b": ugA2[int, string]("x")}
		}),
		"item_list": ugEnc(func() any {
			return ugA2[ugItem, []ugItem]([]ugItem{{Name: "a", Price: 1.5}, {Name: "b", Price: 2}})
		}),
		"item_one":               ugEnc(func() any { return ugA1[ugItem, []ugItem](ugItem{Name: "a", Price: 1.5}) }),
		"list_int_dict":          ugEnc(func() any { return ugA2[[]int, map[string]int](map[string]int{"a": 1}) }),
		"list_int_list":          ugEnc(func() any { return ugA1[[]int, map[string]int]([]int{1, 2}) }),
		"none_member_model":      ugEnc(func() any { return ugA1[ugNoneM, int](ugNoneM{B: 1}) }),
		"none_member_model_none": ugEnc(func() any { return ugA1[ugNoneM, int](ugNoneM{B: 1}) }),
		"none_member_model_set":  ugEnc(func() any { return ugA1[ugNoneM, int](ugNoneM{A: &two, B: 1}) }),
		"none_in_list": ugEnc(func() any {
			return []Union2[ugNoneM, int]{ugA1[ugNoneM, int](ugNoneM{B: 1}), ugA2[ugNoneM, int](3)}
		}),
		"disc_cat": ugEnc(func() any { return ugA1[ugMCat, ugMDog](ugMCat{PetType: "cat", Meows: 3}) }),
		"disc_dog": ugEnc(func() any { return ugA2[ugMCat, ugMDog](ugMDog{PetType: "dog", Barks: 1.5}) }),
		"disc_list": ugEnc(func() any {
			return []Union2[ugMCat, ugMDog]{ugA1[ugMCat, ugMDog](ugMCat{PetType: "cat", Meows: 3}),
				ugA2[ugMCat, ugMDog](ugMDog{PetType: "dog", Barks: 2})}
		}),
		"disc_opt": ugEnc(func() any { return (*Union2[ugMCat, ugMDog])(nil) }),
		"disc_dict": ugEnc(func() any {
			return map[string]Union2[ugMCat, ugMDog]{"a": ugA2[ugMCat, ugMDog](ugMDog{PetType: "dog", Barks: 2})}
		}),
		"model_with_union": ugEnc(func() any {
			o := ugA1[int, string](3)
			return ugEncAll{U: ugA2[int, string]("x"), M: ugA2[ugItem, []ugItem]([]ugItem{{Name: "a", Price: 1}}), O: &o}
		}),
		"model_with_union_none": ugEnc(func() any {
			return ugEncAll{U: ugA1[int, string](1), M: ugA1[ugItem, []ugItem](ugItem{Name: "a", Price: 1})}
		}),
		"model_with_union_exclude_none": ugEnc(func() any {
			return ugEncAll{U: ugA1[int, string](1), M: ugA1[ugItem, []ugItem](ugItem{Name: "a", Price: 1})}
		}),
		"model_opt_exclude_none":     ugEnc(func() any { return ugEncOpt{V: 1} }),
		"model_opt_set_exclude_none": ugEnc(func() any { return ugEncOpt{U: optIS(ugA2[int, string]("a")), V: 1} }),
		"model_default_int":          ugEnc(func() any { return ugEncDef{U: ugA1[int, string](1)} }),
		"model_default_str":          ugEnc(func() any { return ugEncDef{U: ugA2[int, string]("1")} }),
		"model_default_changed":      ugEnc(func() any { return ugEncDef{U: ugA1[int, string](2), N: 1} }),
		"model_default_keep":         ugEnc(func() any { return ugEncDef{U: ugA1[int, string](1)} }),
		"nested_list_pet": ugEnc(func() any {
			return ugEncNest{Items: []Union2[ugA, ugB]{ugA1[ugA, ugB](ugA{X: 1}), ugA2[ugA, ugB](ugB{X: "1"})},
				Pet: ugA2[ugMCat, ugMDog](ugMDog{PetType: "dog", Barks: 1.5})}
		}),
		"time_dt": ugEnc(func() any {
			return ugEncTime{T: ugA1[time.Time, string](time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)), I: ugA1[UUID, int](uid)}
		}),
		"time_str":      ugEnc(func() any { return ugEncTime{T: ugA2[time.Time, string]("x"), I: ugA2[UUID, int](7)} }),
		"bytes_member":  ugEnc(func() any { return ugA1[[]byte, int]([]byte("abc")) }),
		"enum_member":   ugEnc(func() any { return ugA1[ugColor, int]("red") }),
		"enum_prio":     ugEnc(func() any { return ugA1[ugPrio, string](300) }),
		"exclude_price": ugEnc(func() any { return ugA1[ugItem, int](ugItem{Name: "a", Price: 1.5}) }),
		"tuple2_member": ugEnc(func() any { return ugA1[[2]int, string]([2]int{1, 2}) }),
		"ip_member":     ugEnc(func() any { return ugA1[netip.Addr, int](netip.MustParseAddr("1.2.3.4")) }),
		"float_big_exp": ugEnc(func() any { return ugA1[float64, string](1e20) }),
		"float_exp":     ugEnc(func() any { return ugA1[float64, string](1.5e-7) }),
	}
}

// ugDumpOptions turns the golden's options into the Go ones.
func ugDumpOptions(opts map[string]any) []DumpOption {
	var out []DumpOption
	if on, _ := opts["exclude_none"].(bool); on {
		out = append(out, ExcludeNone(true))
	}
	if on, _ := opts["exclude_defaults"].(bool); on {
		out = append(out, ExcludeDefaults(true))
	}
	if ex, ok := opts["exclude"].([]any); ok {
		paths := make([]string, len(ex))
		for i, p := range ex {
			paths[i] = p.(string)
		}
		out = append(out, Exclude(paths...))
	}
	return out
}

// TestUnionGoldenEncode compares the serialization of a value held by a union with
// dump_json (AppendJSON), jsonable_encoder (AppendJSONable) and
// dump_python(mode="json") rendered by json.dumps (AppendJSON with PythonFloats):
// the held member is written by its own rules, a discriminated union adds nothing.
func TestUnionGoldenEncode(t *testing.T) {
	var g ugEncodeGolden
	ugLoad(t, "union_golden_encode.json.gz", &g)
	cases := ugEncodeCases()
	tally := ugTally{}
	seen := map[string]bool{}
	run := 0
	for _, c := range g.Cases {
		seen[c.Name] = true
		ec, ok := cases[c.Name]
		if !ok {
			t.Errorf("golden serialization case %q has no Go twin", c.Name)
			continue
		}
		if !ugActive(ec.pending) {
			tally.add(ec.pending, 3)
			continue
		}
		run += 3
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			opts := ugDumpOptions(c.Opts)
			check := func(mode string, raw json.RawMessage, got []byte, err error) {
				var want string
				if len(raw) > 0 && raw[0] == '"' {
					if e := json.Unmarshal(raw, &want); e != nil {
						t.Fatal(e)
					}
				} else { // {"error": ...}: the reference raised
					if err == nil {
						t.Errorf("%s: pydantic raises %s, Go gave %s", mode, raw, got)
					}
					return
				}
				if err != nil {
					t.Errorf("%s: %v\nwant %s", mode, err, want)
					return
				}
				if string(got) != want {
					t.Errorf("%s mismatch\n got: %s\nwant: %s", mode, got, want)
				}
			}
			got, err := AppendJSON(nil, ec.build(), opts...)
			check("dump_json", c.DumpJSON, got, err)
			got, err = AppendJSONable(nil, ec.build(), opts...)
			check("jsonable", c.Jsonable, got, err)
			got, err = AppendJSON(nil, ec.build(), append(append([]DumpOption(nil), opts...), PythonFloats())...)
			check("py_json", c.PyJSON, got, err)
		})
	}
	for name := range cases {
		if !seen[name] {
			t.Errorf("Go twin %q has no golden serialization case: regenerate the golden files", name)
		}
	}
	tally.log(t)
	if run > 0 {
		t.Logf("%d serialization cases run", run)
	}
	if len(g.Cases) < 45 {
		t.Errorf("only %d serialization cases", len(g.Cases))
	}
}
