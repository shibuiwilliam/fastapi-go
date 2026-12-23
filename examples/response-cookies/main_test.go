package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/response-cookies/* (the requests of
// FastAPI's tests/test_tutorial/test_response_cookies plus edge cases) and compares
// status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "response-cookies", tutorials, nil)
}

// The attributes of set_cookie (max_age, expires, path, domain, secure, httponly,
// samesite) and what Starlette writes for them, from Starlette's set_cookie.
func TestCookieAttributes(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{ Response *fastapi.Response }) (message, error) {
		in.Response.SetCookie(&http.Cookie{
			Name: "id", Value: "a b", Path: "/api", Domain: "example.com", MaxAge: 3600,
			Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		})
		in.Response.DeleteCookie("old", "/", "")
		return message{"ok"}, nil
	}, fastapi.Name("cookies"))
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	got := rec.Header().Values("Set-Cookie")
	if len(got) != 2 || got[0] != `id="a b"; Domain=example.com; HttpOnly; Max-Age=3600; Path=/api; SameSite=strict; Secure` ||
		!strings.HasPrefix(got[1], `old=""; expires=`) || !strings.HasSuffix(got[1], `; Max-Age=0; Path=/; SameSite=lax`) {
		t.Fatalf("Set-Cookie = %q", got)
	}
}
