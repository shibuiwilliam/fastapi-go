package core

import (
	"context"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The body-updates endpoints of gen_response_golden.py (docs_src/body_updates and
// response_model_exclude_unset on models that hold models). A model tracks which
// members were set with Opt; a member with a default is not set when the input
// leaves it out.

// pgBuItem is
//
//	class BuItem(BaseModel):
//	    name: str | None = None
//	    description: str | None = None
//	    price: float | None = None
//	    tax: float = 10.5
//	    tags: list[str] = []
type pgBuItem struct {
	Name        Opt[string]   `json:"name"`
	Description Opt[string]   `json:"description"`
	Price       Opt[float64]  `json:"price"`
	Tax         Opt[float64]  `json:"tax" default:"10.5"`
	Tags        Opt[[]string] `json:"tags" default:"[]"`
}

// pgBuBasket is
//
//	class BuBasket(BaseModel):
//	    owner: BuItem | None = None
//	    items: list[BuItem] = []
//	    label: str | None = None
type pgBuBasket struct {
	Owner Opt[pgBuItem]   `json:"owner"`
	Items Opt[[]pgBuItem] `json:"items" default:"[]"`
	Label Opt[string]     `json:"label"`
}

// pgBuWide is class BuWide(BuItem): extra: str = "e"; a wider result that response_model=BuItem filters.
type pgBuWide struct {
	pgBuItem
	Extra string `json:"extra" default:"e"`
}

// pgBuChecked has a constraint, so a result of this type is validated (respValidate).
type pgBuChecked struct {
	Name  Opt[string]   `json:"name"`
	Price Opt[float64]  `json:"price" gt:"0"`
	Tax   Opt[float64]  `json:"tax" default:"10.5"`
	Tags  Opt[[]string] `json:"tags" default:"[]"`
}

type pgBuStore struct {
	mu    sync.Mutex
	items map[string]pgBuItem
}

// pgBuNormalize is jsonable_encoder(item) followed by BuItem(**dict): every member
// is in the dict, so every member is set.
func pgBuNormalize(item pgBuItem) (pgBuItem, error) {
	b, err := schema.DumpJSON(item)
	if err != nil {
		return pgBuItem{}, err
	}
	a, err := schema.NewTypeAdapter[pgBuItem]()
	if err != nil {
		return pgBuItem{}, err
	}
	return a.ValidateJSON(b)
}

func pgBuInitial(t testing.TB) map[string]pgBuItem {
	t.Helper()
	a, err := schema.NewTypeAdapter[pgBuItem]()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]pgBuItem{}
	for id, doc := range map[string]string{
		"foo": `{"name": "Foo", "price": 50.2}`,
		"bar": `{"name": "Bar", "description": "The bartenders", "price": 62, "tax": 20.2}`,
		"baz": `{"name": "Baz", "description": null, "price": 50.2, "tax": 10.5, "tags": []}`,
	} {
		if out[id], err = a.ValidateJSON([]byte(doc)); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

type pgBuID struct {
	ID string `path:"item_id"`
}

type pgBuBody struct {
	ID   string   `path:"item_id"`
	Item pgBuItem `body:""`
}

func pgRegisterBodyUpdates(t testing.TB, a *App) {
	s := &pgBuStore{items: pgBuInitial(t)}
	get := func(id string) pgBuItem {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.items[id]
	}
	Get(a, "/bu/items/{item_id}", func(_ context.Context, in pgBuID) (pgBuItem, error) { return get(in.ID), nil }, Name("bu_read"))
	Get(a, "/bu/unset/{item_id}", func(_ context.Context, in pgBuID) (pgBuItem, error) { return get(in.ID), nil },
		Name("bu_read_unset"), ResponseModelExcludeUnset(true))
	Put(a, "/bu/items/{item_id}", func(_ context.Context, in pgBuBody) (pgBuItem, error) {
		item, err := pgBuNormalize(in.Item)
		if err != nil {
			return pgBuItem{}, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.items[in.ID] = item
		return item, nil
	}, Name("bu_put"))
	patch := func(_ context.Context, in pgBuBody) (pgBuItem, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		stored := s.items[in.ID]
		ApplyPatch(&stored, in.Item)
		norm, err := pgBuNormalize(stored)
		if err != nil {
			return pgBuItem{}, err
		}
		s.items[in.ID] = norm
		return stored, nil
	}
	Patch(a, "/bu/items/{item_id}", patch, Name("bu_patch"))
	Patch(a, "/bu/patch_unset/{item_id}", patch, Name("bu_patch_unset"), ResponseModelExcludeUnset(true))

	type itemBody struct {
		Item pgBuItem `body:""`
	}
	echo := func(name string, opts ...RouteOption) {
		Post(a, "/bu/"+name, func(_ context.Context, in itemBody) (pgBuItem, error) { return in.Item, nil },
			append([]RouteOption{Name("bu_" + name)}, opts...)...)
	}
	echo("echo")
	echo("echo_unset", ResponseModelExcludeUnset(true))
	echo("echo_unset_none", ResponseModelExcludeUnset(true), ResponseModelExcludeNone(true))
	echo("echo_unset_defaults", ResponseModelExcludeUnset(true), ResponseModelExcludeDefaults(true))
	echo("echo_defaults", ResponseModelExcludeDefaults(true))
	echo("echo_none", ResponseModelExcludeNone(true))

	type basketBody struct {
		Basket pgBuBasket `body:""`
	}
	basket := func(name string, opts ...RouteOption) {
		Post(a, "/bu/"+name, func(_ context.Context, in basketBody) (pgBuBasket, error) { return in.Basket, nil },
			append([]RouteOption{Name("bu_" + name)}, opts...)...)
	}
	basket("basket")
	basket("basket_unset", ResponseModelExcludeUnset(true))
	basket("basket_unset_none", ResponseModelExcludeUnset(true), ResponseModelExcludeNone(true))
	basket("basket_defaults", ResponseModelExcludeDefaults(true))
	Post(a, "/bu/items_unset", func(_ context.Context, in struct {
		Items []pgBuItem `body:""`
	}) ([]pgBuItem, error) {
		return in.Items, nil
	}, Name("bu_items_unset"), ResponseModelExcludeUnset(true))

	// values built by hand: respDirect (the result is the model), respConvert (a wider type) and
	// respValidate (a model with a constraint)
	built := pgBuItem{Name: Some("x")}
	pgGet(a, "/bu/built", pgOK(built))
	pgGet(a, "/bu/built_unset", pgOK(built), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/built_defaults", pgOK(built), ResponseModelExcludeDefaults(true))
	pgGet(a, "/bu/built_none", pgOK(built), ResponseModelExcludeNone(true))
	pgGet(a, "/bu/built_unset_none", pgOK(pgBuItem{Name: Some("x"), Description: Null[string]()}),
		ResponseModelExcludeUnset(true), ResponseModelExcludeNone(true))
	pgGet(a, "/bu/built_set_default", pgOK(pgBuItem{Name: Some("x"), Tax: Some(10.5)}), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/built_set_default_defaults", pgOK(pgBuItem{Name: Some("x"), Tax: Some(10.5), Tags: Some([]string{"t"})}),
		ResponseModelExcludeDefaults(true))
	pgGet(a, "/bu/built_empty", pgOK(pgBuItem{}))
	pgGet(a, "/bu/built_empty_unset", pgOK(pgBuItem{}), ResponseModelExcludeUnset(true))
	wide := pgBuWide{pgBuItem: built, Extra: "e"}
	pgGet(a, "/bu/built_wide", pgOK(wide), ResponseModel[pgBuItem]())
	pgGet(a, "/bu/built_wide_unset", pgOK(wide), ResponseModel[pgBuItem](), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/built_checked", pgOK(pgBuChecked{Name: Some("x")}))
	pgGet(a, "/bu/built_checked_unset", pgOK(pgBuChecked{Name: Some("x"), Price: Some(2.0)}), ResponseModelExcludeUnset(true))
	builtBasket := pgBuBasket{Owner: Some(pgBuItem{Name: Some("n")}), Items: Some([]pgBuItem{{}, {Price: Some(1.0)}})}
	pgGet(a, "/bu/built_basket", pgOK(builtBasket))
	pgGet(a, "/bu/built_basket_unset", pgOK(builtBasket), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/built_basket_defaults", pgOK(builtBasket), ResponseModelExcludeDefaults(true))

	pgGet(a, "/bu/dict_unset", pgOK[any](map[string]any{"name": "x", "tax": 3}), ResponseModel[pgBuItem](), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/dict_all", pgOK[any](map[string]any{"name": "x"}), ResponseModel[pgBuItem]())
	pgGet(a, "/bu/dict_unset_null", pgOK[any](map[string]any{"name": nil, "description": "d"}), ResponseModel[pgBuItem](), ResponseModelExcludeUnset(true))
	pgGet(a, "/bu/dict_list_unset", pgOK[any]([]any{map[string]any{"name": "a"}, map[string]any{}, map[string]any{"tags": []any{}, "price": 1}}),
		ResponseModel[[]pgBuItem](), ResponseModelExcludeUnset(true))
}
