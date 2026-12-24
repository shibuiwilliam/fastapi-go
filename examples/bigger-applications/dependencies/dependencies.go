// Package dependencies holds the shared dependencies of the bigger-applications
// example (docs_src/bigger_applications/app/dependencies.py).
//
// The Python functions are used only for their side effects
// (dependencies=[Depends(get_token_header)]). In Go they are struct
// dependencies: the tagged fields are read from the request and Resolve runs the
// check. They are referenced by type with fastapi.Dep[T]().
package dependencies

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// TokenHeader is
//
//	async def get_token_header(x_token: Annotated[str, Header()]):
//	    if x_token != "fake-super-secret-token":
//	        raise HTTPException(status_code=400, detail="X-Token header invalid")
//
//docs:start token-header
type TokenHeader struct {
	XToken string `header:"x-token"`
}

// Resolve implements fastapi.ResolveHook.
func (t *TokenHeader) Resolve(ctx context.Context) error {
	if t.XToken != "fake-super-secret-token" {
		return fastapi.NewHTTPException(http.StatusBadRequest, "X-Token header invalid")
	}
	return nil
}

//docs:end token-header

// QueryToken is
//
//	async def get_query_token(token: str):
//	    if token != "jessica":
//	        raise HTTPException(status_code=400, detail="No Jessica token provided")
//
//docs:start query-token
type QueryToken struct {
	Token string `query:"token"`
}

// Resolve implements fastapi.ResolveHook.
func (q *QueryToken) Resolve(ctx context.Context) error {
	if q.Token != "jessica" {
		return fastapi.NewHTTPException(http.StatusBadRequest, "No Jessica token provided")
	}
	return nil
}

//docs:end query-token
