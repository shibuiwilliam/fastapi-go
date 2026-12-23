// Command sessions shows SessionMiddleware (Starlette:
// starlette.middleware.sessions.SessionMiddleware, docs/middleware.md "SessionMiddleware"),
// which FastAPI apps use as it is: a dictionary per browser, kept in a signed cookie.
//
// The cookie is signed with itsdangerous's TimestampSigner and carries the JSON of the
// session in base64, so a Starlette app with the same secret reads the cookies of this
// one and the other way round. It is signed, not encrypted: the browser can read it.
//
//	SESSION_SECRET=$(openssl rand -hex 32) go run ./examples/sessions --port 8000
//	curl -c jar -b jar localhost:8000/visit   # {"visits":1}
//	curl -c jar -b jar localhost:8000/visit   # {"visits":2}
//	curl -c jar -b jar -X POST localhost:8000/logout
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/middleware"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type none struct{}

type withRequest struct{ Req *fastapi.Request }

// App returns the example app. secret is the key that signs the cookies; use a long random
// value that is the same on every instance of the app (and kept out of the source).
func App(secret string, opts ...middleware.SessionOption) *fastapi.App {
	app := fastapi.New()

	// request.session is middleware.SessionOf(request): reading it, writing it, or only asking for it
	// counts as using the session, and the response then carries "Vary: Cookie".
	fastapi.Get(app, "/visit", func(_ context.Context, in withRequest) (map[string]int64, error) {
		s := middleware.SessionOf(in.Req.HTTPRequest())
		visits, _ := s.Get("visits") // an int64: numbers come back from the cookie as they went in
		n, _ := visits.(int64)
		if err := s.Set("visits", n+1); err != nil {
			return nil, err
		}
		return map[string]int64{"visits": n + 1}, nil
	}, fastapi.Name("visit"))

	// A session that is only read is not sent again: no Set-Cookie.
	fastapi.Get(app, "/me", func(_ context.Context, in withRequest) (map[string]any, error) {
		return middleware.SessionOf(in.Req.HTTPRequest()).Map(), nil
	}, fastapi.Name("me"))

	// Clearing a session that the browser had sends a Set-Cookie that deletes the cookie.
	fastapi.Post(app, "/logout", func(_ context.Context, in withRequest) (map[string]string, error) {
		middleware.SessionOf(in.Req.HTTPRequest()).Clear()
		return map[string]string{"status": "logged out"}, nil
	}, fastapi.Name("logout"))

	// Behind https, turn on Secure, as the cookie is otherwise sent over plain http as well.
	app.AddMiddleware(middleware.SessionMiddleware(secret, opts...))
	return app
}

func main() {
	secret := os.Getenv("SESSION_SECRET")
	if secret == "" {
		// A throwaway key: every restart logs everybody out. Real apps read one from the environment.
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		secret = hex.EncodeToString(b)
	}
	uvicorn.Main(App(secret))
}
