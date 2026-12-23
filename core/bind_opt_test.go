package core

import (
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Opt in a request body: a missing key is unset, null is null and a value is a
// value (P2-16, pydantic model_fields_set). The Opt state must survive the binder,
// for a single body, an embedded one, nested models and lists.

type btPatchItem struct {
	Name  Opt[string]   `json:"name"`
	Price Opt[float64]  `json:"price"`
	Tax   Opt[float64]  `json:"tax" default:"10.5"`
	Tags  Opt[[]string] `json:"tags" default:"[]"`
}

type btPatchIn struct {
	Item btPatchItem `body:""`
}

type btPatchEmbedIn struct {
	Item  btPatchItem         `body:""`
	Other Opt[btPatchItem]    `body:""`
	Note  Opt[string]         `body:"note"`
	List  Opt[[]btPatchItem]  `body:"list"`
	Many  []btPatchItem       `body:"many" default:"[]"`
	Map   map[string]Opt[int] `body:"map" default:"{}"`
}

func btJSON(body string) *Request {
	return btReq("PATCH", "/items/1", body, "Content-Type", "application/json")
}

func btSet[T any](v T) []string { return schema.FieldsSet(v) }

func TestBindOptBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, body string
		set        []string
		tax        float64
	}{
		{"empty", `{}`, nil, 10.5},
		{"null", `{"name":null,"price":null}`, []string{"name", "price"}, 10.5},
		{"values", `{"name":"x","tax":3,"tags":[]}`, []string{"name", "tax", "tags"}, 3},
		{"mixed", `{"price":1.5,"name":null}`, []string{"name", "price"}, 10.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := btMust[btPatchIn](t, btJSON(tt.body))
			if got := btSet(in.Item); !slices.Equal(got, tt.set) {
				t.Errorf("fields set = %v, want %v", got, tt.set)
			}
			if v, ok := in.Item.Tax.Get(); !ok || v != tt.tax {
				t.Errorf("tax = %v, %v; want %v", v, ok, tt.tax)
			}
			if v, ok := in.Item.Tags.Get(); !ok || (tt.name != "values" && len(v) != 0) {
				t.Errorf("tags = %v, %v", v, ok)
			}
		})
	}
}

func TestBindOptEmbeddedBodies(t *testing.T) {
	t.Parallel()
	in := btMust[btPatchEmbedIn](t, btJSON(`{"item":{"name":null},"other":{"price":2},"note":null,"list":[{},{"tax":1}],"many":[{"name":"m"}],"map":{"a":null,"b":2}}`))
	if got := btSet(in.Item); !slices.Equal(got, []string{"name"}) || !in.Item.Name.IsNull() {
		t.Errorf("item: %v", got)
	}
	other, ok := in.Other.Get()
	if !ok || !other.Price.IsSet() || other.Name.IsSet() {
		t.Errorf("other = %+v", other)
	}
	if !in.Note.IsNull() {
		t.Errorf("note = %+v, want null", in.Note)
	}
	list, _ := in.List.Get()
	if len(list) != 2 || len(btSet(list[0])) != 0 || !slices.Equal(btSet(list[1]), []string{"tax"}) {
		t.Errorf("list = %+v", list)
	}
	if len(in.Many) != 1 || !in.Many[0].Name.IsSet() || in.Many[0].Price.IsSet() {
		t.Errorf("many = %+v", in.Many)
	}
	if !in.Map["a"].IsNull() || !in.Map["b"].IsSet() {
		t.Errorf("map = %+v", in.Map)
	}

	// the keys that are missing from an embedded body are unset, not null
	in = btMust[btPatchEmbedIn](t, btJSON(`{"item":{}}`))
	if in.Other.IsSet() || in.Note.IsSet() || in.List.IsSet() || len(in.Many) != 0 {
		t.Errorf("missing keys: other %+v note %+v list %+v many %+v", in.Other, in.Note, in.List, in.Many)
	}
}

// A body parameter that is an Opt is unset without a body, null for the JSON null.
func TestBindOptWholeBody(t *testing.T) {
	t.Parallel()
	type in struct {
		Item Opt[btPatchItem] `body:""`
	}
	got := btMust[in](t, btReq("PATCH", "/x", ""))
	if got.Item.IsSet() {
		t.Errorf("no body: %+v", got.Item)
	}
	got = btMust[in](t, btJSON(`null`))
	if !got.Item.IsNull() {
		t.Errorf("null body: %+v", got.Item)
	}
	got = btMust[in](t, btJSON(`{"name":"a"}`))
	if v, ok := got.Item.Get(); !ok || !v.Name.IsSet() || v.Price.IsSet() {
		t.Errorf("object body: %+v", got.Item)
	}
}

func TestBindOptBodyErrors(t *testing.T) {
	t.Parallel()
	_, errs, err := btBind[btPatchIn](t, btJSON(`{"name":5,"price":"x","tax":null,"tags":[1]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"string_type [body name]", "float_parsing [body price]", "float_type [body tax]", "string_type [body tags 0]",
	}
	if got := btLocs(errs); !slices.Equal(got, want) {
		t.Errorf("errors = %v, want %v", got, want)
	}
}
