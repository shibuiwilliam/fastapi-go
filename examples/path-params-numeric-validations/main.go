// Command path-params-numeric-validations ports the FastAPI tutorial page
// "Path Parameters and Numeric Validations"
// (docs/en/docs/tutorial/path-params-numeric-validations.md,
// docs_src/path_params_numeric_validations/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin, the same tutorial written without
// Annotated) to it. The golden files compare each app with the real FastAPI
// (compat/cases/path-params-numeric-validations/NNN, see main_test.go).
//
// In Python the order of the parameters matters (a parameter without a default
// cannot follow one with a default, hence tutorial 002's q-first signature and
// tutorial 006's "*"). A Go input struct has no such rule, so tutorials 002,
// 003 and 006 differ only in the OpenAPI parameter order, which follows the
// field order.
//
//	go run ./examples/path-params-numeric-validations
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// results is {"item_id": item_id} plus "q" when it is not empty and "size"
// when it is not zero, in that order.
func results(itemID int, q string, size *float64) *schema.Object {
	r := schema.NewObject(schema.Member{Key: "item_id", Value: itemID})
	if q != "" {
		r.Set("q", q)
	}
	if size != nil && *size != 0 {
		r.Set("size", *size)
	}
	return r
}

// tutorial001: item_id: Annotated[int, Path(title="The ID of the item to get")],
// q: Annotated[str | None, Query(alias="item-query")] = None.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int     `path:"item_id" title:"The ID of the item to get"`
		Q      *string `query:"item-query"`
	}) (any, error) {
		q := ""
		if in.Q != nil {
			q = *in.Q
		}
		return results(in.ItemID, q, nil), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial001

// tutorial002: q: str, item_id: Annotated[int, Path(title=...)] (q first).
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		Q      string `query:"q"`
		ItemID int    `path:"item_id" title:"The ID of the item to get"`
	}) (any, error) {
		return results(in.ItemID, in.Q, nil), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial002

// tutorial003: the same with item_id first.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int    `path:"item_id" title:"The ID of the item to get"`
		Q      string `query:"q"`
	}) (any, error) {
		return results(in.ItemID, in.Q, nil), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial003

// tutorial004: Path(title=..., ge=1).
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int    `path:"item_id" title:"The ID of the item to get" ge:"1"`
		Q      string `query:"q"`
	}) (any, error) {
		return results(in.ItemID, in.Q, nil), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial004

// tutorial005: Path(title=..., gt=0, le=1000).
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int    `path:"item_id" title:"The ID of the item to get" gt:"0" le:"1000"`
		Q      string `query:"q"`
	}) (any, error) {
		return results(in.ItemID, in.Q, nil), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial005

// tutorial006: Path(ge=0, le=1000) and size: Annotated[float, Query(gt=0, lt=10.5)].
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int     `path:"item_id" title:"The ID of the item to get" ge:"0" le:"1000"`
		Q      string  `query:"q"`
		Size   float64 `query:"size" gt:"0" lt:"10.5"`
	}) (any, error) {
		return results(in.ItemID, in.Q, &in.Size), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial006

var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003,
	"004": tutorial004, "005": tutorial005, "006": tutorial006,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(tutorials["006"]())
}
