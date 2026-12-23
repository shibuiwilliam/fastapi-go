package core_test

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The golden test of separate_input_output_schemas (P4-06): testdata/openapi_separate_golden.json.gz
// holds the document that real FastAPI 0.168.4 builds for the apps of
// testdata/gen_openapi_separate_golden.py, which are docs_src/separate_openapi_schemas
// (tutorial001 and tutorial002), the app of tests/test_openapi_separate_input_output_schemas.py
// and apps for the names pydantic gives to nested, recursive, generic and form models. The
// same apps are declared below, by case name; App.OpenAPIJSON must equal FastAPI's bytes.
//
// Go has no computed fields and no model_config. What makes pydantic split a model into
// -Input and -Output here is therefore written with the hooks that api.md §4.4 gives: a
// JSONSchemaExtender that, in serialization mode, adds the computed field (pydantic:
// @computed_field) or makes every member required (pydantic:
// model_config = {"json_schema_serialization_defaults_required": True}). Which models are
// split is not decided by a rule of ours: the generator builds both schemas of every model
// and names them like pydantic's remapping does (D-026).

type osCase struct {
	Name    string `json:"name"`
	OpenAPI string `json:"openapi"`
}

func osLoad(t testing.TB) []osCase {
	t.Helper()
	f, err := os.Open("testdata/openapi_separate_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		FastAPI string   `json:"fastapi"`
		Cases   []osCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if d.FastAPI != "0.168.4" {
		t.Fatalf("golden of FastAPI %s", d.FastAPI)
	}
	return d.Cases
}

// defaultsRequired is json_schema_serialization_defaults_required=True: in serialization
// mode every member is required.
func defaultsRequired(m schema.Mode, names ...string) map[string]any {
	if m != schema.ModeSerialization {
		return nil
	}
	req := make([]any, len(names))
	for i, n := range names {
		req[i] = n
	}
	return map[string]any{"required": req}
}

// computedField is @computed_field on a member "computed_field": a read-only string that
// only the serialization schema has.
func computedField(m schema.Mode) map[string]any {
	if m != schema.ModeSerialization {
		return nil
	}
	return map[string]any{
		"properties": schema.NewObject(
			schema.Member{Key: "name", Value: map[string]any{"type": "string", "title": "Name"}},
			schema.Member{Key: "computed_field", Value: map[string]any{"type": "string", "title": "Computed Field", "readOnly": true}},
		),
		"required": []any{"name", "computed_field"},
	}
}

// ---- models -------------------------------------------------------------------------

type SepSubItem struct {
	SubName        string   `json:"subname"`
	SubDescription *string  `json:"sub_description"`
	Tags           []string `json:"tags" default:"[]"`
}

func (SepSubItem) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "subname", "sub_description", "tags")
}

type SepItem struct {
	Name        string      `json:"name"`
	Description *string     `json:"description"`
	Sub         *SepSubItem `json:"sub"`
}

func (SepItem) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "description", "sub")
}

type SepWithComputedField struct {
	Name string `json:"name"`
}

func (SepWithComputedField) JSONSchemaExtra(m schema.Mode) map[string]any { return computedField(m) }

type SepDataclassWithComputedField struct {
	Name string `json:"name"`
}

func (SepDataclassWithComputedField) JSONSchemaExtra(m schema.Mode) map[string]any {
	return computedField(m)
}

type Plain struct {
	Label string `json:"label"`
	Count int    `json:"count" default:"0"`
}

type Child struct {
	Name string  `json:"name"`
	Note *string `json:"note"`
}

func (Child) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "note")
}

type Parent struct {
	Child Child   `json:"child"`
	Kids  []Child `json:"kids" default:"[]"`
	Plain *Plain  `json:"plain"`
}

type Wrapper struct {
	Parent Parent           `json:"parent"`
	ByName map[string]Child `json:"by_name" default:"{}"`
}

type OnlyIn struct {
	Name string  `json:"name"`
	Note *string `json:"note"`
}

func (OnlyIn) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "note")
}

type OnlyOut struct {
	Name string  `json:"name"`
	Note *string `json:"note"`
}

func (OnlyOut) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "note")
}

type (
	BothTree struct {
		Name     string     `json:"name"`
		Children []BothTree `json:"children" default:"[]"`
	}
	InTree struct {
		Name     string   `json:"name"`
		Children []InTree `json:"children" default:"[]"`
	}
	OutTree struct {
		Name     string    `json:"name"`
		Children []OutTree `json:"children" default:"[]"`
	}
)

type GItem struct {
	Name string  `json:"name"`
	Note *string `json:"note"`
}

func (GItem) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "note")
}

type GPage[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total" default:"0"`
}

type GBox[T any] struct {
	Value T `json:"value"`
}

// OptModel has members that may be absent: an Opt, a pointer with omitzero, a slice and a
// scalar with a default, and a pointer. None of them makes the schemas differ.
type OptModel struct {
	Name  string             `json:"name"`
	Nick  core.Opt[string]   `json:"nick"`
	Tags  core.Opt[[]string] `json:"tags" default:"[]"`
	Level int                `json:"level" default:"1"`
	Other *string            `json:"other,omitzero"`
}

type OptDefaultsRequired struct {
	Name string             `json:"name"`
	Nick core.Opt[string]   `json:"nick"`
	Tags core.Opt[[]string] `json:"tags" default:"[]"`
}

func (OptDefaultsRequired) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "name", "nick", "tags")
}

type Login struct {
	User     string `json:"user"`
	Remember bool   `json:"remember" default:"false"`
}

func (Login) JSONSchemaExtra(m schema.Mode) map[string]any {
	return defaultsRequired(m, "user", "remember")
}

// Body_upload_upload__post is a model of the application that has the name of the model
// FastAPI makes for the form of the route "upload".
type Body_upload_upload__post struct { //nolint:revive,staticcheck,stylecheck // the name is the point
	Reason string `json:"reason"`
}

// ---- the apps -------------------------------------------------------------------------

func osTutorial(separate bool) *core.App {
	// docs_src/separate_openapi_schemas: a model without a default that differs.
	type Item struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Item Item `body:""`
	}, any](a, "POST", "/items/", "create_item")
	add[none, []Item](a, "GET", "/items/", "read_items")
	return a
}

func osRef(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Item SepItem `body:""`
	}, SepItem](a, "POST", "/items/", "create_item", resp(map[string]core.ResponseSpec{"402": {Model: reflect.TypeFor[SepItem]()}}))
	add[struct {
		Item []SepItem `body:""`
	}, any](a, "POST", "/items-list/", "create_item_list")
	add[none, []SepItem](a, "GET", "/items/", "read_items")
	if !separate {
		// FastAPI still splits the models that have computed fields here; Go has none.
		return a
	}
	add[struct {
		WithComputedField SepWithComputedField `body:"with_computed_field"`
	}, SepWithComputedField](a, "POST", "/with-computed-field/", "create_with_computed_field")
	add[none, []SepWithComputedField](a, "GET", "/list-with-computed-field/", "read_list_with_computed_field")
	add[struct {
		DataclassWithComputedField SepDataclassWithComputedField `body:"dataclass_with_computed_field"`
	}, SepDataclassWithComputedField](a, "POST", "/dataclass-with-computed-field/", "create_dataclass_with_computed_field")
	return a
}

func osNested(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Wrapper Wrapper `body:""`
	}, Wrapper](a, "POST", "/wrap/", "wrap")
	add[struct {
		Item Plain `body:""`
	}, Plain](a, "POST", "/plain/", "plain")
	add[struct {
		Item OnlyIn `body:""`
	}, any](a, "POST", "/only-in/", "only_in")
	add[none, OnlyOut](a, "GET", "/only-out/", "only_out")
	return a
}

func osRecursive(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Tree BothTree `body:""`
	}, BothTree](a, "POST", "/both/", "both")
	add[struct {
		Tree InTree `body:""`
	}, any](a, "POST", "/in/", "only_in")
	add[none, OutTree](a, "GET", "/out/", "only_out")
	return a
}

func osGeneric(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Page GPage[GItem] `body:""`
	}, GPage[GItem]](a, "POST", "/page/", "page")
	add[struct {
		Box GBox[int] `body:""`
	}, GBox[int]](a, "POST", "/box/", "box")
	return a
}

func osOpt(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Item OptModel `body:""`
	}, OptModel](a, "POST", "/opt/", "opt")
	add[struct {
		Item OptDefaultsRequired `body:""`
	}, OptDefaultsRequired](a, "POST", "/opt-required/", "opt_required")
	return a
}

func osForm(separate bool) *core.App {
	a := core.New(core.SeparateInputOutputSchemas(separate))
	add[struct {
		Data Login `form:""`
	}, Login](a, "POST", "/login/", "login")
	add[struct {
		Token string `form:"token"`
		Note  string `form:"note" default:""`
	}, Body_upload_upload__post](a, "POST", "/upload/", "upload")
	return a
}

var osApps = map[string]func(separate bool) *core.App{
	"tutorial": osTutorial, "ref": osRef, "nested": osNested, "recursive": osRecursive,
	"generic": osGeneric, "opt": osOpt, "form": osForm,
}

// osApp resolves a case name ("ref_true", "tutorial001") to its app.
func osApp(name string) (*core.App, bool) {
	switch name {
	case "tutorial001":
		return osTutorial(true), true
	case "tutorial002":
		return osTutorial(false), true
	}
	base, flag, ok := strings.Cut(name, "_")
	mk, found := osApps[base]
	if !ok || !found || (flag != "true" && flag != "false") {
		return nil, false
	}
	return mk(flag == "true"), true
}

func TestOpenAPISeparateGolden(t *testing.T) {
	t.Parallel()
	for _, c := range osLoad(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			a, ok := osApp(c.Name)
			if !ok {
				t.Fatalf("no Go app for the golden case %q", c.Name)
			}
			got, err := a.OpenAPIJSON()
			if err != nil {
				t.Fatalf("OpenAPIJSON: %v", err)
			}
			if string(got) != c.OpenAPI {
				t.Fatalf("OpenAPI differs from FastAPI's\n%s", firstDiff(c.OpenAPI, string(got)))
			}
		})
	}
}

// TestOpenAPISeparateGoldenCases keeps the Go apps and the golden in step: every Go app
// has both of its flags in the golden, except the form app (see the Python generator).
func TestOpenAPISeparateGoldenCases(t *testing.T) {
	t.Parallel()
	var names []string
	for _, c := range osLoad(t) {
		names = append(names, c.Name)
	}
	for _, want := range []string{"tutorial001", "tutorial002"} {
		if !slices.Contains(names, want) {
			t.Errorf("golden case %q is missing", want)
		}
	}
	for base := range osApps {
		if base == "tutorial" {
			continue
		}
		if !slices.Contains(names, base+"_true") {
			t.Errorf("the Go app %q has no golden case %q", base, base+"_true")
		}
		if base != "form" && !slices.Contains(names, base+"_false") {
			t.Errorf("the Go app %q has no golden case %q", base, base+"_false")
		}
	}
}

// TestOpenAPISeparateOptionMatters: the option is what splits the names. With it off no
// definition has a -Input or -Output suffix (FastAPI documents every model by its
// validation schema), with it on the models whose two schemas differ have both.
func TestOpenAPISeparateOptionMatters(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"ref", "nested", "recursive", "generic", "opt"} {
		on, err := osApps[base](true).OpenAPIJSON()
		if err != nil {
			t.Fatal(err)
		}
		off, err := osApps[base](false).OpenAPIJSON()
		if err != nil {
			t.Fatal(err)
		}
		if base == "opt" {
			// OptModel has no difference: its name is the same in both; the model with
			// defaults required is split only when the option is on.
			if !strings.Contains(string(on), `"OptDefaultsRequired-Input"`) || !strings.Contains(string(on), `"OptModel":`) {
				t.Errorf("%s with the option: Input/Output missing or OptModel split", base)
			}
		} else if !strings.Contains(string(on), "-Input\"") || !strings.Contains(string(on), "-Output\"") {
			t.Errorf("%s with the option: no -Input / -Output names", base)
		}
		if strings.Contains(string(off), "-Input\"") || strings.Contains(string(off), "-Output\"") {
			t.Errorf("%s without the option still has -Input / -Output names", base)
		}
	}
}
