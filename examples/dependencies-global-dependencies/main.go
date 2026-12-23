// Command dependencies-global-dependencies ports the FastAPI tutorial page "Global
// Dependencies" (docs/en/docs/tutorial/dependencies/global-dependencies.md,
// docs_src/dependencies/tutorial012.py and tutorial012_non_an.py).
//
// FastAPI(dependencies=[Depends(verify_token), Depends(verify_key)]) becomes
// fastapi.New(fastapi.Dependencies(fastapi.Dep[VerifyToken](), fastapi.Dep[VerifyKey]())):
// the dependencies run for every path operation of the app (not for the docs pages, which
// are not path operations of the app's routes).
//
//	go run ./examples/dependencies-global-dependencies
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

// VerifyKey is
//
//	async def verify_key(x_key: Annotated[str, Header()]):
//	    if x_key != "fake-super-secret-key":
//	        raise HTTPException(status_code=400, detail="X-Key header invalid")
//	    return x_key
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

// newApp is tutorial012 (and tutorial012_non_an).
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New(fastapi.Dependencies(fastapi.Dep[VerifyToken](), fastapi.Dep[VerifyKey]()))
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]string{{"item": "Portal Gun"}, {"item": "Plumbus"}}, nil
	}, fastapi.Name("read_items"))
	fastapi.Get(app, "/users/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]string{{"username": "Rick"}, {"username": "Morty"}}, nil
	}, fastapi.Name("read_users"))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-global-dependencies to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"012": newApp})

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
