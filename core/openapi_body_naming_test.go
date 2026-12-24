package core_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core"
)

// Two routes with the same unique id embed different bodies, so FastAPI creates two
// Body_x models whose schemas differ. create_model gives them the module
// fastapi._compat.v2, which is what the pydantic naming falls back on to tell them
// apart: fastapi___compat__v2__Body_x__1 and __2 (docs/design/schema-naming.md F4,
// appendix A.1 measured with pydantic 2.14.4).
func TestOpenAPIBodyModelsOfSameUniqueIDAreQualified(t *testing.T) {
	t.Parallel()
	a := core.New(core.GenerateUniqueID(func(core.RouteContext) string { return "x" }))
	add[struct {
		First  Item `body:""`
		Second User `body:""`
	}, none](a, "POST", "/a/", "a")
	add[struct {
		Third  Item `body:""`
		Fourth User `body:""`
	}, none](a, "POST", "/b/", "b")
	data, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range doc.Components.Schemas {
		if strings.Contains(k, "Body_") {
			got = append(got, k)
		}
	}
	slices.Sort(got)
	want := []string{"fastapi___compat__v2__Body_x__1", "fastapi___compat__v2__Body_x__2"}
	if !slices.Equal(got, want) {
		t.Fatalf("Body_ models = %v, want %v", got, want)
	}
}
