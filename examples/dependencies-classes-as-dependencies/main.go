// Command dependencies-classes-as-dependencies ports the FastAPI tutorial page "Classes
// as Dependencies" (docs/en/docs/tutorial/dependencies/classes-as-dependencies.md,
// docs_src/dependencies/tutorial002.py, tutorial003.py, tutorial004.py and their
// "_non_an" twins).
//
// A Python class used as a dependency is a callable whose __init__ parameters are the
// dependency's parameters. A Go struct with tagged fields is the same thing: it is a
// dependency itself (no registration), its fields are read from the request, and a
// field tagged `depends:""` of that type receives the filled struct. The three Python
// spellings (Depends(CommonQueryParams), Annotated[Any, Depends(CommonQueryParams)] and
// the shortcut Depends()) only differ in how the type is stated, which a Go field
// does once, so the three tutorials are one app.
//
//	go run ./examples/dependencies-classes-as-dependencies
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// fakeItemsDB is
//
//	fake_items_db = [{"item_name": "Foo"}, {"item_name": "Bar"}, {"item_name": "Baz"}]
//
//docs:start data
var fakeItemsDB = []map[string]string{{"item_name": "Foo"}, {"item_name": "Bar"}, {"item_name": "Baz"}}

//docs:end data

// CommonQueryParams is
//
//	class CommonQueryParams:
//	    def __init__(self, q: str | None = None, skip: int = 0, limit: int = 100):
//
//docs:start class
type CommonQueryParams struct {
	Q     *string `query:"q"`
	Skip  int     `query:"skip" default:"0"`
	Limit int     `query:"limit" default:"100"`
}

//docs:end class

// response is the dict of read_items: "q" only when it is truthy, then "items".
// A struct keeps that order in the JSON.
//
//docs:start response
type response struct {
	Q     string              `json:"q,omitempty"`
	Items []map[string]string `json:"items"`
}

//docs:end response

// pySlice is Python's s[start:stop]: a negative index counts from the end, and an index
// past either end is clamped, so a slice is never an error.
func pySlice[T any](s []T, start, stop int) []T {
	clamp := func(i int) int {
		if i < 0 {
			i = max(i+len(s), 0)
		}
		return min(i, len(s))
	}
	a, b := clamp(start), clamp(stop)
	if a >= b {
		return []T{}
	}
	return s[a:b]
}

// newApp is tutorial002, 003 and 004.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Commons CommonQueryParams `depends:""`
	}) (any, error) {
		commons := in.Commons
		var resp response
		if commons.Q != nil {
			resp.Q = *commons.Q // an empty string is falsy: omitted
		}
		resp.Items = pySlice(fakeItemsDB, commons.Skip, commons.Skip+commons.Limit)
		return resp, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-classes-as-dependencies
// to its app: the three tutorials and their twins without Annotated.
var tutorials = map[string]func() *fastapi.App{
	"002": newApp, "002-non-an": newApp,
	"003": newApp, "003-non-an": newApp,
	"004": newApp, "004-non-an": newApp,
}

func main() {
	uvicorn.Main(newApp())
}
