package schema

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"reflect"
	"slices"
	"sort"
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
	g := loadJSONSchemaGolden(t)
	types := map[string]*Type{
		"bytes_model": compileT[JsBytes](t),
		"bytes_top":   compileT[[]byte](t),
	}
	for name, typ := range types {
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			t.Run(name+"/"+modeName(mode), func(t *testing.T) {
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
		"fields": {{"list", ModeValidation, compileT[[]JsInner](t)}, {"opt", ModeSerialization, compileT[*JsInner](t)},
			{"dict", ModeValidation, compileT[map[string]JsColor](t)}, {"int", ModeValidation, compileT[int](t)}},
	}
}

// TestJSONSchemaGoldenDefinitions checks the FastAPI path: one generator for many
// (type, mode) inputs. The definitions are compared byte for byte; the roots, which
// pydantic returns unsorted, after sorting both sides.
func TestJSONSchemaGoldenDefinitions(t *testing.T) {
	g := loadJSONSchemaGolden(t)
	inputs := goldenDefsInputs(t)
	for name, want := range g.Defs {
		ins, ok := inputs[name]
		if !ok {
			t.Errorf("defs case %q has no Go inputs", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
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

// The golden comparison is a byte comparison, so a generator that gets one of these
// details wrong must fail it. Each mutation takes a correct output and breaks it the
// way a bug would; the golden text must then differ.
func TestJSONSchemaGoldenSensitivity(t *testing.T) {
	g := loadJSONSchemaGolden(t)
	types := goldenTypes(t)
	mutations := map[string]func(o *Object) bool{
		"key order": func(o *Object) bool { // the properties and the object keys unsorted
			if o.Len() < 2 {
				return false
			}
			keys := slices.Collect(o.Keys())
			slices.Reverse(keys)
			rev := &Object{}
			for _, k := range keys {
				v, _ := o.Get(k)
				rev.Set(k, v)
			}
			*o = *rev
			return true
		},
		"required dropped": func(o *Object) bool { return o.Delete("required") },
		"anyOf reversed": func(o *Object) bool {
			found := false
			var walk func(v any)
			walk = func(v any) {
				switch x := v.(type) {
				case *Object:
					if a, ok := x.Get("anyOf"); ok {
						if l, ok := a.([]any); ok && len(l) > 1 {
							slices.Reverse(l)
							found = true
						}
					}
					for _, v := range x.All() {
						walk(v)
					}
				case []any:
					for _, e := range x {
						walk(e)
					}
				}
			}
			walk(o)
			return found
		},
		"title dropped": func(o *Object) bool { return o.Delete("title") },
	}
	for mname, mutate := range mutations {
		hits := 0
		for name, typ := range types {
			got, err := JSONSchema(typ, ModeValidation, WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer()))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			want := g.Cases[name]["validation"]
			if jsonText(t, got) != want {
				t.Fatalf("%s: the unmutated output must match the golden first", name)
			}
			if !mutate(got) {
				continue
			}
			hits++
			if jsonText(t, got) == want {
				t.Errorf("mutation %q of %s is not detected by the golden comparison", mname, name)
			}
		}
		if hits < 5 {
			t.Errorf("mutation %q applied to only %d cases", mname, hits)
		}
	}
}
