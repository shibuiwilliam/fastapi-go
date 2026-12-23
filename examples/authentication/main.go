// Command authentication ports the Starlette page "Authentication"
// (docs/authentication.md), which FastAPI apps use as it is: AuthenticationMiddleware with a
// backend that reads the Authorization header, request.user, request.auth and the
// requires decorator.
//
// The backend here is the page's BasicAuthBackend, with a check of the password added (the
// page leaves it as a TODO): the comparison takes the same time whatever the guess is. Basic auth
// sends the password with every request, so it belongs behind https.
//
//	go run ./examples/authentication --port 8000
//	curl -u alice:wonderland localhost:8000/dashboard
package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/middleware"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// users is the table of the example: user name to password. A real app keeps password hashes.
var users = map[string]string{"alice": "wonderland", "bob": "builder"}

// BasicAuthBackend is the BasicAuthBackend of the page: a request with no Authorization header is
// anonymous, one with credentials that are not Basic is left to other schemes (anonymous), a
// malformed one is an AuthenticationError, and a good one gets the scope "authenticated".
type BasicAuthBackend struct{}

// Authenticate implements middleware.AuthenticationBackend.
func (BasicAuthBackend) Authenticate(_ context.Context, conn *fastapi.Request) (*middleware.Authentication, error) {
	auth := conn.HTTPRequest().Header.Get("Authorization")
	if auth == "" {
		return nil, nil
	}
	parts := strings.Fields(auth)
	if len(parts) != 2 {
		return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
	}
	if !strings.EqualFold(parts[0], "basic") {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
	}
	username, password, _ := strings.Cut(string(raw), ":")
	// The page's TODO: verify the password. The same time for a wrong user and a wrong password.
	want, known := users[username]
	if !checkPassword(password, want) || !known {
		return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
	}
	return &middleware.Authentication{
		Credentials: middleware.NewAuthCredentials("authenticated"),
		User:        middleware.SimpleUser{Username: username},
	}, nil
}

// checkPassword compares in constant time (of hashes, so that the length does not leak either).
func checkPassword(given, want string) bool {
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

type withRequest struct{ Req *fastapi.Request }

// App returns the example app.
func App() *fastapi.App {
	app := fastapi.New()

	// homepage: anyone; request.user is the UnauthenticatedUser if nobody logged in.
	fastapi.Get(app, "/", func(_ context.Context, in withRequest) (*fastapi.PlainTextResponse, error) {
		user := middleware.UserOf(in.Req.HTTPRequest())
		if user.IsAuthenticated() {
			return fastapi.NewPlainTextResponse(http.StatusOK, "Hello, "+user.DisplayName()), nil
		}
		return fastapi.NewPlainTextResponse(http.StatusOK, "Hello, you"), nil
	}, fastapi.Name("homepage"))

	// @requires('authenticated'): 403 without the scope. It wraps the handler, here a sub-app mounted on the path.
	dashboard := fastapi.New()
	fastapi.Get(dashboard, "/", func(_ context.Context, in withRequest) (map[string]any, error) {
		return map[string]any{
			"user":   middleware.UserOf(in.Req.HTTPRequest()).DisplayName(),
			"scopes": middleware.AuthOf(in.Req.HTTPRequest()).Scopes,
		}, nil
	}, fastapi.Name("dashboard"))
	app.Mount("/dashboard", middleware.Requires([]string{"authenticated"})(dashboard))

	// @requires('authenticated', redirect='homepage'): 303 to the homepage, with ?next= the address asked for.
	admin := fastapi.New()
	fastapi.Get(admin, "/", func(context.Context, struct{}) (string, error) { return "admin", nil }, fastapi.Name("admin"))
	app.Mount("/admin", middleware.Requires([]string{"authenticated"}, middleware.RequiresRedirect("homepage"))(admin))

	// Last added, outermost: the user is known to everything inside.
	app.AddMiddleware(middleware.AuthenticationMiddleware(BasicAuthBackend{}))
	return app
}

func main() { uvicorn.Main(App()) }
