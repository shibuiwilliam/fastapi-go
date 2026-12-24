// Command authentication-error-status-code ports the FastAPI how-to "Use Old 403 Authentication
// Error Status Codes" (docs/en/docs/how-to/authentication-error-status-code.md,
// docs_src/authentication_error_status_code/tutorial001.py).
//
//	go run ./examples/authentication-error-status-code --port 8000
//
// A request without credentials is answered 401 Not authenticated with WWW-Authenticate by the
// security schemes. Older FastAPI versions answered 403; the tutorial subclasses HTTPBearer and
// overrides make_not_authenticated_error to get that back. Here the scheme's
// NotAuthenticatedError field plays the role of the override.
package main

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// BearerCredentials are the credentials of the HTTPBearer403 scheme. A struct type of its own
// (it embeds security.HTTPCredentials) because dependencies are keyed by type.
//
//docs:start credentials
type BearerCredentials struct{ security.HTTPCredentials }

//docs:end credentials

// readMe is
//
//	@app.get("/me")
//	def read_me(credentials: CredentialsDep):
//	    return {"message": "You are authenticated", "token": credentials.credentials}
//
//docs:start handler
func readMe(ctx context.Context, in struct {
	Credentials *BearerCredentials `security:""`
}) (any, error) {
	return struct {
		Message string `json:"message"`
		Token   string `json:"token"`
	}{"You are authenticated", in.Credentials.Credentials}, nil
}

//docs:end handler

func newApp() *fastapi.App {
	app := fastapi.New()
	// class HTTPBearer403(HTTPBearer):
	//     def make_not_authenticated_error(self) -> HTTPException:
	//         return HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Not authenticated")
	//
	// The scheme is documented under the name of its class, HTTPBearer403.
	//docs:start scheme
	fastapi.ProvideSecurity(app, security.HTTPBearer[BearerCredentials]{
		SchemeName: "HTTPBearer403",
		NotAuthenticatedError: func() *fastapi.HTTPException {
			return fastapi.NewHTTPException(http.StatusForbidden, "Not authenticated")
		},
	})
	//docs:end scheme
	fastapi.Get(app, "/me", readMe, fastapi.Name("read_me"))
	return app
}

// tutorials maps the case name under compat/cases/authentication-error-status-code to its app.
var tutorials = map[string]func() *fastapi.App{"001": newApp}

func main() {
	uvicorn.Main(newApp())
}
