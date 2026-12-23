package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	jsfixa "github.com/shibuiwilliam/fastapi-go/schema/internal/jsfix/a"
	jsfixb "github.com/shibuiwilliam/fastapi-go/schema/internal/jsfix/b"
)

func schemaText(t testing.TB, typ *Type, mode Mode, opts ...SchemaOption) string {
	t.Helper()
	o, err := JSONSchema(typ, mode, opts...)
	if err != nil {
		t.Fatalf("JSONSchema(%v): %v", typ.GoType, err)
	}
	return jsonText(t, o)
}

func TestJSONSchemaDefaultRefTemplate(t *testing.T) {
	t.Parallel()
	got := schemaText(t, compileT[JsOuter](t), ModeValidation)
	want := `{"$defs":{"JsInner":{"properties":{"x":{"title":"X","type":"integer"}},"required":["x"],"title":"JsInner","type":"object"}},` +
		`"properties":{"a":{"$ref":"#/$defs/JsInner"},"b":{"$ref":"#/$defs/JsInner"},` +
		`"c":{"anyOf":[{"$ref":"#/$defs/JsInner"},{"type":"null"}],"default":null}},"required":["a","b"],"title":"JsOuter","type":"object"}`
	if got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}

func TestJSONSchemaOfTypeAdapter(t *testing.T) {
	t.Parallel()
	a, err := NewTypeAdapter[JsInner]()
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.JSONSchema(ModeValidation)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"properties":{"x":{"title":"X","type":"integer"}},"required":["x"],"title":"JsInner","type":"object"}`
	if string(b) != want {
		t.Errorf("got %s", b)
	}
}

func TestSchemaGeneratorMisuse(t *testing.T) {
	t.Parallel()
	inner := compileT[JsInner](t)
	t.Run("add after definitions", func(t *testing.T) {
		t.Parallel()
		g := NewSchemaGenerator()
		if _, err := g.Add(inner, ModeValidation); err != nil {
			t.Fatal(err)
		}
		if _, err := g.Definitions(); err != nil {
			t.Fatal(err)
		}
		if _, err := g.Add(inner, ModeValidation); err == nil {
			t.Error("Add after Definitions: want an error")
		}
		if _, err := g.Definitions(); err == nil {
			t.Error("Definitions twice: want an error")
		}
	})
	t.Run("template without placeholder", func(t *testing.T) {
		t.Parallel()
		g := NewSchemaGenerator(WithRefTemplate("#/defs/x"))
		if _, err := g.Add(inner, ModeValidation); err == nil || !strings.Contains(err.Error(), "{model}") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("nil type", func(t *testing.T) {
		t.Parallel()
		if _, err := JSONSchema(nil, ModeValidation); err == nil {
			t.Error("want an error")
		}
	})
}

type jsBadHook struct{}

func (jsBadHook) JSONSchema(Mode) map[string]any { return map[string]any{"x": make(chan int)} }

type jsCyclicHook struct{}

func (jsCyclicHook) JSONSchema(Mode) map[string]any {
	m := map[string]any{"type": "object"}
	m["self"] = m
	return m
}

func TestJSONSchemaErrors(t *testing.T) {
	t.Parallel()
	t.Run("a hook that returns a value JSON cannot hold", func(t *testing.T) {
		t.Parallel()
		_, err := JSONSchema(compileT[jsBadHook](t), ModeValidation)
		if err == nil || !strings.Contains(err.Error(), "JSONSchema of") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a hook that returns a map that contains itself", func(t *testing.T) {
		t.Parallel()
		_, err := JSONSchema(compileT[jsCyclicHook](t), ModeValidation)
		if err == nil || !strings.Contains(err.Error(), "nested deeper") {
			t.Errorf("err = %v", err)
		}
	})
}

// After a failure the generator is in an undefined state (a definition built before
// the failing one is still in it) and refuses everything.
func TestSchemaGeneratorRefusesAfterFailure(t *testing.T) {
	t.Parallel()
	type holder struct {
		Good JsInner   `json:"good"`
		Bad  jsBadHook `json:"bad"`
	}
	g := NewSchemaGenerator()
	if _, err := g.Add(compileT[holder](t), ModeValidation); err == nil {
		t.Fatal("want an error")
	}
	if _, err := g.Add(compileT[JsInner](t), ModeValidation); err == nil {
		t.Error("Add after a failure: want an error")
	}
	if _, err := g.Definitions(); err == nil {
		t.Error("Definitions after a failure: want an error")
	}
}

// A named slice or map that contains itself is a definition referred to by $ref
// (pydantic: a recursive type alias).
func TestJSONSchemaRecursiveNamedContainers(t *testing.T) {
	t.Parallel()
	got := schemaText(t, compileT[JsTree](t), ModeValidation)
	want := `{"$defs":{"JsTree":{"items":{"$ref":"#/$defs/JsTree"},"type":"array"}},"$ref":"#/$defs/JsTree"}`
	if got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
	type viaPtr map[string]*viaPtr
	got = schemaText(t, compileT[viaPtr](t), ModeValidation)
	if !strings.Contains(got, `"$ref":"#/$defs/viaPtr"`) {
		t.Errorf("a recursion through a pointer: %s", got)
	}
}

type jsRangeModel struct {
	A int8    `json:"a"`
	B uint8   `json:"b" ge:"1"`
	C int     `json:"c" le:"5"`
	D uint64  `json:"d"`
	E int16   `json:"e" ge:"-1000000"` // looser than the type: the type's range wins
	F *int32  `json:"f"`
	G float64 `json:"g"`
}

func TestWithIntegerRanges(t *testing.T) {
	t.Parallel()
	typ := compileT[jsRangeModel](t)
	if got := schemaText(t, typ, ModeValidation); strings.Contains(got, "maximum") && !strings.Contains(got, `"maximum":5`) {
		t.Errorf("without the option the type's range must not show: %s", got)
	}
	o, err := JSONSchema(typ, ModeValidation, WithIntegerRanges())
	if err != nil {
		t.Fatal(err)
	}
	props, _ := o.Get("properties")
	for name, want := range map[string]string{
		"a": `{"maximum":127,"minimum":-128,"title":"A","type":"integer"}`,
		"b": `{"maximum":255,"minimum":1,"title":"B","type":"integer"}`,
		"c": `{"maximum":5,"minimum":-9223372036854775808,"title":"C","type":"integer"}`,
		"d": `{"maximum":18446744073709551615,"minimum":0,"title":"D","type":"integer"}`,
		"e": `{"maximum":32767,"minimum":-32768,"title":"E","type":"integer"}`,
		"f": `{"anyOf":[{"maximum":2147483647,"minimum":-2147483648,"type":"integer"},{"type":"null"}],"default":null,"title":"F"}`,
		"g": `{"title":"G","type":"number"}`,
	} {
		v, _ := props.(*Object).Get(name)
		if got := jsonText(t, v); got != want {
			t.Errorf("%s:\n got: %s\nwant: %s", name, got, want)
		}
	}
}

// A type that has both hooks: the replacement is generated first, then the extension is
// merged into it (dict.update: an existing key is replaced).
type jsBoth struct {
	A int `json:"a"`
}

func (jsBoth) JSONSchema(Mode) map[string]any {
	return map[string]any{"type": "object", "title": "Replaced", "description": "d"}
}

func (jsBoth) JSONSchemaExtra(mode Mode) map[string]any {
	return map[string]any{"title": "Extended", "x-mode": modeName(mode)}
}

func TestJSONSchemaHooksCombine(t *testing.T) {
	t.Parallel()
	typ := compileT[jsBoth](t)
	got := schemaText(t, typ, ModeSerialization)
	want := `{"description":"d","title":"Extended","type":"object","x-mode":"serialization"}`
	if got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}

func TestSameNameTypesAreQualified(t *testing.T) {
	t.Parallel()
	// Two types with one name (here declared in two scopes of the same package): the
	// short name is dropped for both, and they are numbered in the order they are met.
	type Dup struct {
		A int `json:"a"`
	}
	first, err := Compile(reflect.TypeFor[Dup]())
	if err != nil {
		t.Fatal(err)
	}
	type Dup2 = Dup // an alias is the same type: one definition, not two
	alias, err := Compile(reflect.TypeFor[Dup2]())
	if err != nil {
		t.Fatal(err)
	}
	func() {
		type Dup struct {
			B string `json:"b"`
		}
		type Holder struct {
			X Dup `json:"x"`
		}
		holder := compileT[Holder](t)
		g := NewSchemaGenerator()
		r1, err := g.Add(holder, ModeValidation)
		if err != nil {
			t.Fatal(err)
		}
		r2, err := g.Add(first, ModeValidation)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Add(alias, ModeValidation); err != nil {
			t.Fatal(err)
		}
		defs, err := g.Definitions()
		if err != nil {
			t.Fatal(err)
		}
		var names, dups []string
		for k := range defs.Keys() {
			names = append(names, k)
			if strings.Contains(k, "Dup") {
				dups = append(dups, k)
			}
		}
		if len(names) != 3 || len(dups) != 2 || !strings.HasSuffix(dups[0], "__Dup__1") || !strings.HasSuffix(dups[1], "__Dup__2") {
			t.Fatalf("definitions %v, want Holder and the two Dup types as ...__Dup__1 and ...__Dup__2", names)
		}
		for _, r := range []*Object{r1, r2} {
			ref, _ := r.Get("$ref")
			if _, ok := defs.Get(strings.TrimPrefix(ref.(string), "#/$defs/")); !ok {
				t.Errorf("the root refers to %v, which is not defined", ref)
			}
		}
	}()
}

// A node shared by a type and the model it contains is not a recursion without a name.
func TestJSONSchemaSharedNodeThroughModel(t *testing.T) {
	t.Parallel()
	got := schemaText(t, compileT[[][]JsNode](t), ModeValidation)
	if !strings.Contains(got, `"$ref":"#/$defs/JsNode"`) || !strings.Contains(got, `"children"`) {
		t.Errorf("got %s", got)
	}
}

func TestDefaultNamer(t *testing.T) {
	t.Parallel()
	var n DefaultNamer
	short := DefaultNamer{Package: func(p string) string { return "pkg" }}
	tests := []struct {
		typ                  *Type
		title, short, qualif string
	}{
		{compileT[JsInner](t), "JsInner", "JsInner", "pkg.JsInner"},
		{compileT[JsPage[int]](t), "JsPage[int]", "JsPage[int]", "pkg.JsPage[int]"},
		{compileT[JsPage[[]JsInner]](t), "JsPage[list[JsInner]]", "JsPage[list[JsInner]]", "pkg.JsPage[list[pkg.JsInner]]"},
		{compileT[JsPage[*int]](t), "JsPage[Union[int, NoneType]]", "JsPage[Union[int, NoneType]]", "pkg.JsPage[Union[int, NoneType]]"},
		{compileT[JsPair[string, JsInner]](t), "JsPair[str, JsInner]", "JsPair[str,JsInner]", "pkg.JsPair[str,pkg.JsInner]"},
		{compileT[JsPage[map[string]float64]](t), "JsPage[dict[str, float]]", "JsPage[dict[str, float]]", "pkg.JsPage[dict[str, float]]"},
		{compileT[JsPage[[2]bool]](t), "JsPage[tuple[bool, bool]]", "JsPage[tuple[bool, bool]]", "pkg.JsPage[tuple[bool, bool]]"},
		{compileT[JsPage[[]byte]](t), "JsPage[bytes]", "JsPage[bytes]", "pkg.JsPage[bytes]"},
		{compileT[JsPage[any]](t), "JsPage[Any]", "JsPage[Any]", "pkg.JsPage[Any]"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			t.Parallel()
			if got := n.Title(tt.typ); got != tt.title {
				t.Errorf("Title = %q, want %q", got, tt.title)
			}
			if got := n.ShortName(tt.typ); got != tt.short {
				t.Errorf("ShortName = %q, want %q", got, tt.short)
			}
			if got := short.QualifiedName(tt.typ); got != tt.qualif {
				t.Errorf("QualifiedName = %q, want %q", got, tt.qualif)
			}
		})
	}
	if got := n.QualifiedName(compileT[JsInner](t)); !strings.HasSuffix(got, "/schema.JsInner") {
		t.Errorf("the default qualified name has the import path: %q", got)
	}
}

func TestNormalizeDefName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Page[Item]":                 "Page_Item_",
		"__main__.Page[Item]":        "__main____Page_Item_",
		"Pair[str,Item]":             "Pair_str_Item_",
		"Page[Union[int, NoneType]]": "Page_Union_int__NoneType__",
		"github.com/x/m.Item":        "github__com_x_m__Item",
		"a-b_c":                      "a-b_c",
		"é":                          "_",
	} {
		if got := normalizeDefName(in); got != want {
			t.Errorf("normalizeDefName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitleFromFieldName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"item_id": "Item Id", "_private": "Private", "trailing_": "Trailing", "x__y": "X  Y",
		"HTTPStatus": "Httpstatus", "ß_straße": "Ss Straße", "": "",
	} {
		if got := titleFromFieldName(in); got != want {
			t.Errorf("titleFromFieldName(%q) = %q, want %q", in, got, want)
		}
	}
}

// pydantic's sort keeps the order of what is under "properties" and "default" (and
// sorts below it); an object that is a list element under "default" is not sorted
// either, because the list passes its parent key down.
func TestSortSchemaQuirks(t *testing.T) {
	t.Parallel()
	parse := func(s string) any {
		v, err := jsonParseOrdered(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tests := []struct{ in, want string }{
		{`{"b":1,"a":{"z":1,"y":2}}`, `{"a":{"y":2,"z":1},"b":1}`},
		{`{"properties":{"z":{"b":1,"a":2},"a":{}},"b":1}`, `{"b":1,"properties":{"z":{"a":2,"b":1},"a":{}}}`},
		{`{"default":{"z":{"b":1,"a":2},"a":1}}`, `{"default":{"z":{"a":2,"b":1},"a":1}}`},
		{`{"default":[{"b":1,"a":2}]}`, `{"default":[{"b":1,"a":2}]}`},
		{`{"examples":[{"b":1,"a":2}]}`, `{"examples":[{"a":2,"b":1}]}`},
		// a property that is itself called properties: its schema is not sorted
		{`{"properties":{"properties":{"b":1,"a":2}}}`, `{"properties":{"properties":{"b":1,"a":2}}}`},
		{`{"anyOf":[{"type":"null","a":1}]}`, `{"anyOf":[{"a":1,"type":"null"}]}`},
	}
	for _, tt := range tests {
		got := jsonText(t, sortSchema(parse(tt.in), ""))
		if got != tt.want {
			t.Errorf("sort(%s)\n got: %s\nwant: %s", tt.in, got, tt.want)
		}
	}
}

func TestAddField(t *testing.T) {
	t.Parallel()
	type holder struct {
		Q  string   `query:"q" min_length:"2" description:"search" default:"abc" deprecated:"true"`
		ID int      `path:"item_id" ge:"1"`
		R  *JsInner `json:"r" description:"inner"`
	}
	rt := reflect.TypeFor[holder]()
	g := NewSchemaGenerator(WithRefTemplate("#/components/schemas/{model}"))
	var roots []*Object
	for i := 0; i < rt.NumField(); i++ {
		f, err := CompileField(rt.Field(i))
		if err != nil {
			t.Fatal(err)
		}
		r, err := g.AddField(f, ModeValidation)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, r)
	}
	defs, err := g.Definitions()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"type":"string","minLength":2,"default":"abc","description":"search","deprecated":true}`,
		`{"type":"integer","minimum":1}`,
		`{"anyOf":[{"$ref":"#/components/schemas/JsInner"},{"type":"null"}],"default":null,"description":"inner"}`,
	}
	for i, r := range roots {
		if got := jsonText(t, r); got != want[i] {
			t.Errorf("field %d\n got: %s\nwant: %s", i, got, want[i])
		}
	}
	if _, ok := defs.Get("JsInner"); !ok || defs.Len() != 1 {
		t.Errorf("definitions = %s", jsonText(t, defs))
	}
}

func TestJSONSchemaUnnamedStructAndWrappers(t *testing.T) {
	t.Parallel()
	type model struct {
		C struct {
			Q int `json:"q"`
		} `json:"c"`
		P **int        `json:"p"`
		O Opt[JsColor] `json:"o"`
		L []*JsInner   `json:"l"`
	}
	got := schemaText(t, compileT[model](t), ModeValidation, WithRefTemplate("#/x/{model}"))
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatal(err)
	}
	props := m["properties"].(map[string]any)
	if c := props["c"].(map[string]any); c["title"] != "C" || c["type"] != "object" || c["$ref"] != nil {
		t.Errorf("an unnamed struct is described in place, titled by its field: %v", c)
	}
	if p := props["p"].(map[string]any); len(p["anyOf"].([]any)) != 2 {
		t.Errorf("**int must be one anyOf with two members: %v", p)
	}
	if o := props["o"].(map[string]any); o["default"] != nil || len(o["anyOf"].([]any)) != 2 {
		t.Errorf("Opt[Enum]: %v", o)
	}
}

func TestLongArrayIsAList(t *testing.T) {
	t.Parallel()
	type model struct {
		A [2000]int `json:"a"`
	}
	got := schemaText(t, compileT[model](t), ModeValidation)
	if !strings.Contains(got, `"a":{"items":{"type":"integer"},"maxItems":2000,"minItems":2000,"title":"A","type":"array"}`) {
		t.Errorf("got %s", got)
	}
}

func TestJSONSchemaIsRaceFree(t *testing.T) {
	t.Parallel()
	typ := compileT[JsGenericUser](t)
	var wg sync.WaitGroup
	results := make([]string, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mode := Mode(i % 2)
			o, err := JSONSchema(typ, mode)
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = jsonText(t, o)
		}()
	}
	wg.Wait()
	for i := 2; i < len(results); i++ {
		if results[i] != results[i%2] {
			t.Errorf("run %d differs from run %d", i, i%2)
		}
	}
}

func TestSchemaOfRefOverrideAndExamples(t *testing.T) {
	t.Parallel()
	// the redundant sibling of a $ref is dropped; a different one stays
	type model struct {
		A JsInner `json:"a" title:"JsInner"`
		B JsInner `json:"b" title:"Other"`
	}
	got := schemaText(t, compileT[model](t), ModeValidation)
	if !strings.Contains(got, `"a":{"$ref":"#/$defs/JsInner"}`) || !strings.Contains(got, `"b":{"$ref":"#/$defs/JsInner","title":"Other"}`) {
		t.Errorf("got %s", got)
	}
}

func jsonParseOrdered(s string) (any, error) { return jsonxParseOrdered([]byte(s)) }

type jsPanicHook struct{}

func (jsPanicHook) JSONSchemaExtra(Mode) map[string]any { panic("boom") }

func TestJSONSchemaHookPanicIsAnError(t *testing.T) {
	t.Parallel()
	_, err := JSONSchema(compileT[jsPanicHook](t), ModeValidation)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

// The qualified name includes the import path of the type arguments, so the numbering
// of generic types that differ only in an argument's package does not depend on the
// order they are met (pydantic numbers them in that order).
func TestQualifiedNameQualifiesTypeArguments(t *testing.T) {
	t.Parallel()
	a := compileT[JsPage[jsfixa.Item]](t)
	b := compileT[JsPage[jsfixb.Item]](t)
	var n DefaultNamer
	if n.QualifiedName(a) == n.QualifiedName(b) {
		t.Fatalf("both are %q", n.QualifiedName(a))
	}
	if n.ShortName(a) != n.ShortName(b) || n.Title(a) != n.Title(b) {
		t.Errorf("the short name and the title keep the plain look: %q %q", n.ShortName(a), n.Title(a))
	}
	names := func(first, second *Type) map[*Type]string {
		g := NewSchemaGenerator()
		r1, err := g.Add(first, ModeValidation)
		if err != nil {
			t.Fatal(err)
		}
		r2, err := g.Add(second, ModeValidation)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Definitions(); err != nil {
			t.Fatal(err)
		}
		ref := func(o *Object) string { v, _ := o.Get("$ref"); return v.(string) }
		return map[*Type]string{first: ref(r1), second: ref(r2)}
	}
	ab, ba := names(a, b), names(b, a)
	if ab[a] != ba[a] || ab[b] != ba[b] || ab[a] == ab[b] {
		t.Errorf("the names depend on the order: %v %v", ab, ba)
	}
	if strings.Contains(ab[a], "__1") || strings.Contains(ab[b], "__2") {
		t.Errorf("the names are numbered: %v", ab)
	}
}

func TestJSONSchemaUsesTypesWithoutInstantiatingThem(t *testing.T) {
	t.Parallel()
	// reflect.New of this would try to allocate 8 GB; a type without a hook is never built.
	type huge [1 << 30]int64
	type model struct {
		H *huge `json:"h"`
	}
	got := schemaText(t, compileT[model](t), ModeValidation)
	if !strings.Contains(got, `"maxItems":1073741824`) || strings.Contains(got, "prefixItems") {
		t.Errorf("got %.200s", got)
	}
}

func TestJSONSchemaNestedArraysBudget(t *testing.T) {
	t.Parallel()
	type model struct {
		Small [3][3]int   `json:"small"`
		Big   [64][64]int `json:"big"`
	}
	got := schemaText(t, compileT[model](t), ModeValidation)
	if !strings.Contains(got, `"small":{"maxItems":3,"minItems":3,"prefixItems":[{"maxItems":3,"minItems":3,"prefixItems":[{"type":"integer"}`) {
		t.Errorf("a small nested array is described item by item: %.300s", got)
	}
	if !strings.Contains(got, `"big":{"items":{"maxItems":64,"minItems":64,"prefixItems"`) {
		t.Errorf("a large nested array is a list of lists: %.400s", got)
	}
}
