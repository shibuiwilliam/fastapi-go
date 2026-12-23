package schema

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/jsonschema_golden.json.gz is produced by
// testdata/gen_jsonschema_golden.py from real pydantic 2.14.4: for each case the
// JSON Schema of TypeAdapter(T).json_schema(mode=..., ref_template=...), and the
// definitions and roots of GenerateJsonSchema.generate_definitions, which is how
// FastAPI collects the schemas of a whole application. The Go output must be the
// same JSON text, key order included.

type jsonSchemaGolden struct {
	Meta         map[string]any                  `json:"meta"`
	Cases        map[string]map[string]string    `json:"cases"`
	FastAPIBytes map[string]map[string]string    `json:"fastapi_bytes"`
	Defs         map[string]jsonSchemaGoldenDefs `json:"defs"`
}

type jsonSchemaGoldenDefs struct {
	Roots map[string]string `json:"roots"`
	Defs  string            `json:"defs"`
}

func loadJSONSchemaGolden(t testing.TB) *jsonSchemaGolden {
	t.Helper()
	f, err := os.Open("testdata/jsonschema_golden.json.gz")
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
	var g jsonSchemaGolden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return &g
}

const goldenRefTemplate = "#/components/schemas/{model}"

// goldenNamer names the Go fixtures the way the Python classes are named: the test
// package is __main__, the Dup types live in the modules moda and modb, and the Twin
// types are two classes of the same module with the same name.
type goldenNamer struct{ DefaultNamer }

func newGoldenNamer() goldenNamer {
	return goldenNamer{DefaultNamer{Package: func(string) string { return "__main__" }}}
}

func (n goldenNamer) override(t *Type) (title, short, qual string, ok bool) {
	switch t.GoType {
	case reflect.TypeFor[JsDupA]():
		return "JsDup", "JsDup", "moda.JsDup", true
	case reflect.TypeFor[JsDupB]():
		return "JsDup", "JsDup", "modb.JsDup", true
	case reflect.TypeFor[JsTwinA](), reflect.TypeFor[JsTwinB]():
		return "JsTwin", "JsTwin", "__main__.JsTwin", true
	}
	return "", "", "", false
}

func (n goldenNamer) Title(t *Type) string {
	if title, _, _, ok := n.override(t); ok {
		return title
	}
	return n.DefaultNamer.Title(t)
}

func (n goldenNamer) ShortName(t *Type) string {
	if _, short, _, ok := n.override(t); ok {
		return short
	}
	return n.DefaultNamer.ShortName(t)
}

func (n goldenNamer) QualifiedName(t *Type) string {
	if _, _, qual, ok := n.override(t); ok {
		return qual
	}
	return n.DefaultNamer.QualifiedName(t)
}

func compileT[T any](t testing.TB) *Type {
	t.Helper()
	typ, err := Compile(reflect.TypeFor[T]())
	if err != nil {
		t.Fatalf("Compile(%v): %v", reflect.TypeFor[T](), err)
	}
	return typ
}

// goldenTypes maps the case names of the generator to the Go types.
func goldenTypes(t testing.TB) map[string]*Type {
	return map[string]*Type{
		"scalars":        compileT[JsScalars](t),
		"defaults":       compileT[JsDefaults](t),
		"constrained":    compileT[JsConstrained](t),
		"meta":           compileT[JsMeta](t),
		"doc":            compileT[JsDoc](t),
		"allow":          compileT[JsAllow](t),
		"ignore":         compileT[JsIgnore](t),
		"empty":          compileT[JsEmpty](t),
		"containers":     compileT[JsContainers](t),
		"outer":          compileT[JsOuter](t),
		"node":           compileT[JsNode](t),
		"mutual":         compileT[JsMutA](t),
		"enums":          compileT[JsEnums](t),
		"literals":       compileT[JsLiterals](t),
		"page_int":       compileT[JsPage[int]](t),
		"page_inner":     compileT[JsPage[JsInner]](t),
		"page_list":      compileT[JsPage[[]JsInner]](t),
		"page_opt":       compileT[JsPage[*int]](t),
		"page_page":      compileT[JsPage[JsPage[int]]](t),
		"pair":           compileT[JsPair[string, JsInner]](t),
		"pair_nested":    compileT[JsPair[int, JsPair[string, int]]](t),
		"generic_user":   compileT[JsGenericUser](t),
		"hooks":          compileT[JsHooks](t),
		"modal":          compileT[JsModalModel](t),
		"extended":       compileT[JsExtended](t),
		"replaced_model": compileT[JsReplacedHolder](t),
		"titles":         compileT[JsTitles](t),
		"float_default":  compileT[JsFloatDefault](t),
		"color":          compileT[JsColor](t),
		"priority":       compileT[JsPriority](t),
		"list_inner":     compileT[[]JsInner](t),
		"dict_int":       compileT[map[string]int](t),
		"opt_inner":      compileT[*JsInner](t),
		"list_opt_int":   compileT[[]*int](t),
		"int":            compileT[int](t),
		"str":            compileT[string](t),
		"bytes":          compileT[[]byte](t),
		"datetime":       compileT[time.Time](t),
		"any":            compileT[any](t),
		"tuple3":         compileT[[3]int](t),
		"dict_any":       compileT[map[string]any](t),
		"opt_int":        compileT[*int](t),
		"uuid":           compileT[UUID](t),
		"url":            compileT[url.URL](t),
		"opt_model":      compileT[JsOptModel](t),
		"anon":           compileT[JsAnon](t),
		"embedded":       compileT[JsEmbedded](t),
		"int_bounds":     compileT[JsIntBounds](t),
		"tree":           compileT[JsTree](t),
		"dict_tree":      compileT[JsDict](t),
		"tree_holder":    compileT[JsTreeHolder](t),
		"dup_user":       compileT[JsDupUser](t),
		"twin_user":      compileT[JsTwinUser](t),
	}
}

func modeName(m Mode) string {
	if m == ModeSerialization {
		return "serialization"
	}
	return "validation"
}

func jsonText(t testing.TB, v any) string {
	t.Helper()
	var b []byte
	var err error
	switch x := v.(type) {
	case *Object:
		b, err = x.AppendJSON(nil)
	default:
		b, err = jsonx.Marshal(v)
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestJSONSchemaGolden(t *testing.T) {
	t.Parallel()
	g := loadJSONSchemaGolden(t)
	types := goldenTypes(t)
	names := make([]string, 0, len(g.Cases))
	for name := range g.Cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		typ, ok := types[name]
		if !ok {
			t.Errorf("case %q has no Go type", name)
			continue
		}
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			t.Run(name+"/"+modeName(mode), func(t *testing.T) {
				t.Parallel()
				got, err := JSONSchema(typ, mode, WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()))
				if err != nil {
					t.Fatal(err)
				}
				if want, have := g.Cases[name][modeName(mode)], jsonText(t, got); want != have {
					t.Errorf("JSON Schema differs from pydantic\n want: %s\n  got: %s", want, have)
				}
			})
		}
	}
	for name := range types {
		if _, ok := g.Cases[name]; !ok {
			t.Errorf("Go type %q has no golden case", name)
		}
	}
}

func TestJSONSchemaGoldenFastAPIBytes(t *testing.T) {
	t.Parallel()
	g := loadJSONSchemaGolden(t)
	types := map[string]*Type{
		"bytes_model": compileT[JsBytes](t),
		"bytes_top":   compileT[[]byte](t),
	}
	for name, typ := range types {
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			t.Run(name+"/"+modeName(mode), func(t *testing.T) {
				t.Parallel()
				got, err := JSONSchema(typ, mode, WithRefTemplate(goldenRefTemplate), WithFastAPIBytes(),
					WithNamer(newGoldenNamer()))
				if err != nil {
					t.Fatal(err)
				}
				if want, have := g.FastAPIBytes[name][modeName(mode)], jsonText(t, got); want != have {
					t.Errorf("JSON Schema differs from pydantic\n want: %s\n  got: %s", want, have)
				}
			})
		}
	}
}

type defsInput struct {
	key  string
	mode Mode
	typ  *Type
}

func goldenDefsInputs(t testing.TB) map[string][]defsInput {
	return map[string][]defsInput{
		"shared": {{"a", ModeValidation, compileT[JsOuter](t)}, {"b", ModeSerialization, compileT[JsOuter](t)}},
		"modal_split": {{"in", ModeValidation, compileT[JsModalModel](t)},
			{"out", ModeSerialization, compileT[JsModalModel](t)}},
		"modal_nested": {{"in", ModeValidation, compileT[JsHolder](t)},
			{"out", ModeSerialization, compileT[JsHolder](t)}, {"inner", ModeValidation, compileT[JsInner](t)}},
		"modal_one_side": {{"in", ModeValidation, compileT[JsModalModel](t)},
			{"inner", ModeSerialization, compileT[JsInner](t)}},
		"generics_many": {{"a", ModeValidation, compileT[JsGenericUser](t)},
			{"b", ModeSerialization, compileT[JsPage[int]](t)}},
		"collision":       {{"a", ModeValidation, compileT[JsDupUser](t)}},
		"collision_modes": {{"a", ModeValidation, compileT[JsDupUser](t)}, {"b", ModeSerialization, compileT[JsDupUser](t)}},
		"twins":           {{"a", ModeValidation, compileT[JsTwinUser](t)}},
		"recursion": {{"a", ModeValidation, compileT[JsNode](t)}, {"b", ModeSerialization, compileT[JsNode](t)},
			{"c", ModeValidation, compileT[JsMutA](t)}},
		"recursive_alias": {{"a", ModeValidation, compileT[JsTreeHolder](t)}, {"b", ModeSerialization, compileT[JsTreeHolder](t)}},
		"fields": {{"list", ModeValidation, compileT[[]JsInner](t)}, {"opt", ModeSerialization, compileT[*JsInner](t)},
			{"dict", ModeValidation, compileT[map[string]JsColor](t)}, {"int", ModeValidation, compileT[int](t)}},
	}
}

// TestJSONSchemaGoldenDefinitions checks the FastAPI path: one generator for many
// (type, mode) inputs. The definitions are compared byte for byte; the roots, which
// pydantic returns unsorted, after sorting both sides.
func TestJSONSchemaGoldenDefinitions(t *testing.T) {
	t.Parallel()
	g := loadJSONSchemaGolden(t)
	inputs := goldenDefsInputs(t)
	for name, want := range g.Defs {
		ins, ok := inputs[name]
		if !ok {
			t.Errorf("defs case %q has no Go inputs", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gen := NewSchemaGenerator(WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()))
			roots := map[string]*Object{}
			for _, in := range ins {
				root, err := gen.Add(in.typ, in.mode)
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
				have := jsonText(t, sortSchema(root, "").(*Object))
				if have != want.Roots[key] {
					t.Errorf("root %s differs from pydantic\n want: %s\n  got: %s", key, want.Roots[key], have)
				}
			}
			if len(roots) != len(want.Roots) {
				t.Errorf("%d roots, want %d", len(roots), len(want.Roots))
			}
		})
	}
	for name := range inputs {
		if _, ok := g.Defs[name]; !ok {
			t.Errorf("Go inputs %q have no golden case", name)
		}
	}
}

// goldenCoverage lists the features the golden file must exercise, with the least
// number of cases that contain each one. A golden that stops covering one of them
// no longer protects it.
var goldenCoverage = []struct {
	marker string
	min    int
}{
	{`"anyOf"`, 20},
	{`"required"`, 40},
	{`-Input"`, 4},
	{`-Output"`, 4},
	{`__1"`, 2},
	{`__2"`, 2},
	{`"exclusiveMinimum"`, 3},
	{`"exclusiveMaximum"`, 3},
	{`"multipleOf"`, 3},
	{`"$ref"`, 30},
	{`"prefixItems"`, 3},
	{`"propertyNames"`, 1},
	{`"patternProperties"`, 0},
	{`"const"`, 1},
	{`"enum"`, 8},
	{`"default":null`, 5},
	{`"examples"`, 3},
	{`"deprecated"`, 1},
	{`"additionalProperties":false`, 1},
	{`"format":"date-time"`, 3},
	{`"format":"binary"`, 2},
	{`"writeOnly"`, 2},
}

func TestJSONSchemaGoldenCoverage(t *testing.T) {
	t.Parallel()
	g := loadJSONSchemaGolden(t)
	var all strings.Builder
	counts := map[string]int{}
	add := func(text string) {
		all.WriteString(text)
		for _, c := range goldenCoverage {
			if strings.Contains(text, c.marker) {
				counts[c.marker]++
			}
		}
	}
	for _, c := range g.Cases {
		for _, text := range c {
			add(text)
		}
	}
	for _, d := range g.Defs {
		add(d.Defs)
	}
	for _, c := range goldenCoverage {
		if counts[c.marker] < c.min {
			t.Errorf("only %d golden texts contain %s, want at least %d", counts[c.marker], c.marker, c.min)
		}
	}
}

// TestJSONSchemaGoldenCatchesBrokenGenerator breaks the generator itself, one detail at
// a time, and requires the golden comparison to notice: a golden that cannot tell
// would be decoration. The mutations are test-only switches of the generator
// (schemaMutation); each is set on one generator, so the other tests are not affected.
func TestJSONSchemaGoldenCatchesBrokenGenerator(t *testing.T) {
	t.Parallel()
	g := loadJSONSchemaGolden(t)
	types := goldenTypes(t)
	defs := goldenDefsInputs(t)
	mutations := map[string]schemaMutation{
		"no key sort":      {noSort: true},
		"anyOf reversed":   {reverseAnyOf: true},
		"required dropped": {noRequired: true},
		"simplified names": {simpleNames: true},
	}
	for name, mut := range mutations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			failures := 0
			for cname, typ := range types {
				for _, mode := range []Mode{ModeValidation, ModeSerialization} {
					o, err := JSONSchema(typ, mode, WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()), withMutation(mut))
					if err != nil {
						failures++
						continue
					}
					if jsonText(t, o) != g.Cases[cname][modeName(mode)] {
						failures++
					}
				}
			}
			for dname, ins := range defs {
				gen := NewSchemaGenerator(WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()), withMutation(mut))
				for _, in := range ins {
					if _, err := gen.Add(in.typ, in.mode); err != nil {
						t.Fatal(err)
					}
				}
				d, err := gen.Definitions()
				if err != nil || jsonText(t, d) != g.Defs[dname].Defs {
					failures++
				}
			}
			// Each detail is used by many cases; a golden that lets a broken generator
			// through for more than a few has lost its grip.
			if failures < 5 {
				t.Errorf("the golden comparison noticed %q in only %d cases", name, failures)
			}
		})
	}
}
