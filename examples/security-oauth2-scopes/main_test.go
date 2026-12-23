package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// frozenNow is the time of the tutorial's clock in compat/cases/security-oauth2-scopes (gen.py
// freezes datetime.now() of the tutorial at 2100-01-01; keep in sync).
var frozenNow = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

func init() {
	now = func() time.Time { return frozenNow }
}

// TestGolden replays compat/cases/security-oauth2-scopes/* (the requests of FastAPI's
// tests/test_tutorial/test_security/test_tutorial005.py, every combination of the token's scopes
// and the three paths, and the claims that fail) and compares status, headers (WWW-Authenticate:
// Bearer scope="...") body and /openapi.json (the scopes of the flow and of each operation) with
// what the real FastAPI answered. The password hash of the tutorial (Argon2) is stood in for by
// hash.go; the scenario uses only the passwords that the tutorial's hashes accept or refuse.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-oauth2-scopes", tutorials, nil)
}

// test_tutorial005.py: log in with the scopes, then ask for the paths.
func TestScopesFlow(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	login := func(scope string) string {
		var tok Token
		c.Post("/token", fastapitest.Form("username", "johndoe"), fastapitest.Form("password", "secret"), fastapitest.Form("scope", scope)).
			AssertStatus(http.StatusOK).JSON(&tok)
		return "Bearer " + tok.AccessToken
	}
	me := fastapitest.Header("Authorization", login("me"))
	both := fastapitest.Header("Authorization", login("me items"))

	c.Get("/users/me/", me).AssertStatus(http.StatusOK)
	c.Get("/users/me/items/", me).AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", `Bearer scope="items me"`).
		AssertJSON(`{"detail":"Not enough permissions"}`)
	c.Get("/users/me/items/", both).AssertStatus(http.StatusOK).
		AssertJSON(`[{"item_id":"Foo","owner":"johndoe"}]`)
	c.Get("/status/", me).AssertStatus(http.StatusOK).AssertJSON(`{"status":"ok"}`)
}

func TestInactiveUser(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	var tok Token
	c.Post("/token", fastapitest.Form("username", "alice"), fastapitest.Form("password", "secretalice"), fastapitest.Form("scope", "me")).
		AssertStatus(http.StatusOK).JSON(&tok)
	c.Get("/users/me/", fastapitest.Header("Authorization", "Bearer "+tok.AccessToken)).
		AssertStatus(http.StatusBadRequest).AssertJSON(`{"detail":"Inactive user"}`)
}
