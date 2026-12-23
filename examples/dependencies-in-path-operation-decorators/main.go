// Command dependencies-in-path-operation-decorators ports the FastAPI tutorial page
// "Dependencies in path operation decorators"
// (docs/en/docs/tutorial/dependencies/dependencies-in-path-operation-decorators.md,
// docs_src/dependencies/tutorial006.py and tutorial006_non_an.py).
//
// verify_token and verify_key run for their side effect (they can raise), and their
// values are not passed to the handler: dependencies=[Depends(...)] becomes the route
// option fastapi.Dependencies(fastapi.Dep[T]()). A dependency used this way is a
// struct whose tagged fields are read from the request and whose Resolve method
// does the check (fastapi.ResolveHook). The route runs them in the order given.
//
//	go run ./examples/dependencies-in-path-operation-decorators
package main

import (
	"context"
	"maps"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// VerifyToken is
//
//	async def verify_token(x_token: Annotated[str, Header()]):
//	    if x_token != "fake-super-secret-token":
//	        raise HTTPException(status_code=400, detail="X-Token header invalid")
//
//docs:start verify-token
type VerifyToken struct {
	XToken string `header:"x-token"`
}

// Resolve implements fastapi.ResolveHook.
func (v *VerifyToken) Resolve(ctx context.Context) error {
	if v.XToken != "fake-super-secret-token" {
		return fastapi.NewHTTPException(http.StatusBadRequest, "X-Token header invalid")
	}
	return nil
}

//docs:end verify-token

// VerifyKey is
//
//	async def verify_key(x_key: Annotated[str, Header()]):
//	    if x_key != "fake-super-secret-key":
//	        raise HTTPException(status_code=400, detail="X-Key header invalid")
//	    return x_key
//
// The returned key is not used: a dependency in dependencies=[...] discards its value.
//
//docs:start verify-key
type VerifyKey struct {
	XKey string `header:"x-key"`
}

// Resolve implements fastapi.ResolveHook.
func (v *VerifyKey) Resolve(ctx context.Context) error {
	if v.XKey != "fake-super-secret-key" {
		return fastapi.NewHTTPException(http.StatusBadRequest, "X-Key header invalid")
	}
	return nil
}

//docs:end verify-key

// newApp is tutorial006 (and tutorial006_non_an).
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]string{{"item": "Foo"}, {"item": "Bar"}}, nil
	}, fastapi.Name("read_items"),
		fastapi.Dependencies(fastapi.Dep[VerifyToken](), fastapi.Dep[VerifyKey]()))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-in-path-operation-decorators
// to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"006": newApp})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(newApp())
}
