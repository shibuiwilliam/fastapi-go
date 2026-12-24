// Package admin is the admin router of the bigger-applications example
// (docs_src/bigger_applications/app/internal/admin.py). Go's internal directory
// mirrors the "internal" module of the Python layout: only this example can
// import it.
package admin

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Router returns the admin router. Its prefix, tags, dependencies and responses
// are supplied by the include_router call in main.
//
//docs:start router
func Router() *fastapi.APIRouter {
	r := fastapi.NewRouter()
	fastapi.Post(r, "/", updateAdmin)
	return r
}

//docs:end router

func updateAdmin(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Admin getting schwifty"}, nil
}
