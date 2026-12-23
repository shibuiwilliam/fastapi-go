// Command dependencies-index ports the FastAPI tutorial page "Dependencies"
// (docs/en/docs/tutorial/dependencies/index.md, docs_src/dependencies/tutorial001.py,
// tutorial001_02.py and tutorial001_non_an.py).
//
// common_parameters is a dependency: a function whose parameters (q, skip, limit)
// are read from the query string and whose result the path operations receive.
// A Go dependency is a provider registered with fastapi.Provide and keyed by the
// type it returns; a field tagged `depends:""` receives it. Annotated[dict,
// Depends(common_parameters)] and the CommonsDep alias of tutorial001_02 both become
// the field type CommonParameters, so the "-02" and "-non-an" twins are the same app.
//
//	go run ./examples/dependencies-index
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// CommonParameters is the dict that common_parameters returns:
//
//	{"q": q, "skip": skip, "limit": limit}
//
// A struct keeps the key order of the dict in the JSON, and a named type is what
// identifies the dependency (the Python function identifies it).
//
//docs:start commons-type
type CommonParameters struct {
	Q     *string `json:"q"`
	Skip  int     `json:"skip"`
	Limit int     `json:"limit"`
}

//docs:end commons-type

// commonParameters is
//
//	async def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100)
//
//docs:start provider
func commonParameters(ctx context.Context, in struct {
	Q     *string `query:"q"`
	Skip  int     `query:"skip" default:"0"`
	Limit int     `query:"limit" default:"100"`
}) (CommonParameters, error) {
	return CommonParameters(in), nil
}

//docs:end provider

// CommonsDep is tutorial001_02's
//
//	CommonsDep = Annotated[dict, Depends(common_parameters)]
//
// a name for the dependency's type that the path operations share.
//
//docs:start alias
type CommonsDep = CommonParameters

type commonsIn struct {
	Commons CommonsDep `depends:""`
}

//docs:end alias

// newApp is tutorial001: the same dependency in two path operations. The handlers
// return any: the Python functions have no return annotation, so the response
// schema is empty.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, commonParameters)
	fastapi.Get(app, "/items/", func(ctx context.Context, in commonsIn) (any, error) {
		return in.Commons, nil
	}, fastapi.Name("read_items"))
	fastapi.Get(app, "/users/", func(ctx context.Context, in commonsIn) (any, error) {
		return in.Commons, nil
	}, fastapi.Name("read_users"))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-index to its app.
//
// tutorial001_02 has no twin without Annotated.
var tutorials = map[string]func() *fastapi.App{"001": newApp, "001-02": newApp, "001-non-an": newApp}

func main() {
	uvicorn.Main(newApp())
}
