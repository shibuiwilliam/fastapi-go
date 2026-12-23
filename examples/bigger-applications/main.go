// Command bigger-applications ports the FastAPI tutorial page "Bigger
// Applications - Multiple Files" (docs/en/docs/tutorial/bigger-applications.md,
// docs_src/bigger_applications/app/main.py).
//
// Layout (Python -> Go):
//
//	app/main.py             -> main.go
//	app/dependencies.py     -> dependencies/
//	app/routers/items.py    -> routers/items/
//	app/routers/users.py    -> routers/users/
//	app/internal/admin.py   -> internal/admin/
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/dependencies"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/internal/admin"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/routers/items"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/routers/users"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

func root(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello Bigger Applications!"}, nil
}

func newApp() *fastapi.App {
	// app = FastAPI(dependencies=[Depends(get_query_token)])
	app := fastapi.New(fastapi.Dependencies(fastapi.Dep[dependencies.QueryToken]()))

	app.IncludeRouter(users.Router())
	app.IncludeRouter(items.Router())
	app.IncludeRouter(admin.Router(),
		fastapi.Prefix("/admin"),
		fastapi.Tags("admin"),
		fastapi.Dependencies(fastapi.Dep[dependencies.TokenHeader]()),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"418": {Description: "I'm a teapot"}}),
	)

	fastapi.Get(app, "/", root)
	return app
}

// tutorials maps the case name under compat/cases/bigger-applications to its app.
var tutorials = map[string]func() *fastapi.App{"001": newApp}

func main() {
	uvicorn.Main(newApp())
}
