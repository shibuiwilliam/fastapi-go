// Command security-http-basic-auth ports the FastAPI tutorial page "HTTP Basic Auth"
// (docs/en/docs/advanced/security/http-basic-auth.md, docs_src/security/tutorial006.py
// and tutorial007.py).
//
//	go run ./examples/security-http-basic-auth --port 8000
//
// newSimpleApp is the first version of the page: it reads the credentials and echoes
// them. newApp is the secure version: it compares them with the expected user name and
// password in constant time. Send Basic credentials over TLS only.
package main

import (
	"context"
	"crypto/subtle"
	"maps"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// readCurrentUserSimple is tutorial006's
//
//	@app.get("/users/me")
//	def read_current_user(credentials: Annotated[HTTPBasicCredentials, Depends(security)]):
//	    return {"username": credentials.username, "password": credentials.password}
//
//docs:start simple-route
func readCurrentUserSimple(ctx context.Context, in struct {
	Credentials *security.HTTPBasicCredentials `depends:""`
}) (any, error) {
	// A struct, not a map: the keys keep the order of the dict in the tutorial (a Go map is sorted).
	return struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{in.Credentials.Username, in.Credentials.Password}, nil
}

//docs:end simple-route

//docs:start simple-app
func newSimpleApp() *fastapi.App {
	app := fastapi.New()
	// The scheme of the tutorial: HTTPBasic().
	fastapi.ProvideSecurity(app, security.HTTPBasic{})
	fastapi.Get(app, "/users/me", readCurrentUserSimple, fastapi.Name("read_current_user"))
	return app
}

//docs:end simple-app

// Username is what getCurrentUsername provides: the authenticated user name.
//
//docs:start username-type
type Username string

//docs:end username-type

// getCurrentUsername is tutorial007's get_current_username. It compares the user name and
// the password with crypto/subtle.ConstantTimeCompare (Python: secrets.compare_digest), so
// the time of the check does not tell how many leading bytes of a guess were right, and it
// evaluates both comparisons before deciding, so that it does not tell which of the two
// was wrong. (ConstantTimeCompare returns at once when the lengths differ, which reveals
// the length of the expected value; the tutorial's secrets.compare_digest does the same.)
//
//docs:start check
func getCurrentUsername(ctx context.Context, in struct {
	Credentials *security.HTTPBasicCredentials `depends:""`
}) (Username, error) {
	// An empty user name or password is never right; refuse it before comparing (and never
	// let an unset expected value, which would compare equal to an empty one, in).
	if in.Credentials.Username == "" || in.Credentials.Password == "" {
		return "", incorrectCredentials()
	}
	isCorrectUsername := subtle.ConstantTimeCompare([]byte(in.Credentials.Username), []byte("stanleyjobson"))
	isCorrectPassword := subtle.ConstantTimeCompare([]byte(in.Credentials.Password), []byte("swordfish"))
	if isCorrectUsername&isCorrectPassword != 1 {
		return "", incorrectCredentials()
	}
	return Username(in.Credentials.Username), nil
}

//docs:end check

//docs:start incorrect
func incorrectCredentials() *fastapi.HTTPException {
	return &fastapi.HTTPException{
		StatusCode: http.StatusUnauthorized,
		Detail:     "Incorrect username or password",
		Headers:    map[string]string{"WWW-Authenticate": "Basic"},
	}
}

//docs:end incorrect

// readCurrentUser is tutorial007's
//
//	@app.get("/users/me")
//	def read_current_user(username: Annotated[str, Depends(get_current_username)]):
//	    return {"username": username}
//
//docs:start route
func readCurrentUser(ctx context.Context, in struct {
	Username Username `depends:""`
}) (any, error) {
	return map[string]string{"username": string(in.Username)}, nil
}

//docs:end route

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.HTTPBasic{})
	fastapi.Provide(app, getCurrentUsername)
	fastapi.Get(app, "/users/me", readCurrentUser)
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/security-http-basic-auth to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"006": newSimpleApp, "007": newApp})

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
