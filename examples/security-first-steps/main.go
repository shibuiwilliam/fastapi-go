// Command security-first-steps ports the FastAPI tutorial page "Security - First Steps"
// (docs/en/docs/tutorial/security/first-steps.md, docs_src/security/tutorial001.py).
//
//	go run ./examples/security-first-steps --port 8000
//
// The route needs a bearer token: without one it answers 401 with
// WWW-Authenticate: Bearer, and /docs gets an "Authorize" button for the password flow.
// Nothing checks the token here (the next pages do).
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Token is the credential provided by the OAuth2PasswordBearer scheme (oauth2_scheme in
// Python). A named type lets the type-keyed dependency injection tell it from other
// strings.
//
//docs:start token
type Token string

//docs:end token

// readItems is
//
//	@app.get("/items/")
//	async def read_items(token: Annotated[str, Depends(oauth2_scheme)]):
//	    return {"token": token}
//
//docs:start handler
func readItems(ctx context.Context, in struct {
	Token Token `depends:""`
}) (any, error) {
	return map[string]string{"token": string(in.Token)}, nil
}

//docs:end handler

func newApp() *fastapi.App {
	app := fastapi.New()
	// oauth2_scheme = OAuth2PasswordBearer(tokenUrl="token")
	//docs:start register
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.Get(app, "/items/", readItems)
	//docs:end register
	return app
}

// tutorials maps the case name under compat/cases/security-first-steps to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"001": newApp})

// withNonAnnotated adds the "-non-an" twin of every tutorial: the tutorial files without
// Annotated behave the same.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(newApp())
}
