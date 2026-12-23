package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_tutorial/test_security/test_tutorial006 and test_tutorial007 of FastAPI.

func basicAuth(user, pass string) fastapitest.SharedOption { return fastapitest.BasicAuth(user, pass) }

var apps = map[string]func() *fastapi.App{"006": newSimpleApp, "007": newApp}

// The cases both versions answer the same way.
func TestNoCredentials(t *testing.T) {
	for _, mk := range apps {
		fastapitest.New(t, mk()).Get("/users/me").
			AssertStatus(http.StatusUnauthorized).
			AssertHeader("WWW-Authenticate", "Basic").
			AssertJSON(`{"detail":"Not authenticated"}`)
	}
}

func TestInvalidCredentials(t *testing.T) {
	for _, auth := range []string{
		"Basic notabase64token",
		"Basic " + base64.StdEncoding.EncodeToString([]byte("johnsecret")), // no colon
	} {
		for _, mk := range apps {
			fastapitest.New(t, mk()).Get("/users/me", fastapitest.Header("Authorization", auth)).
				AssertStatus(http.StatusUnauthorized).
				AssertHeader("WWW-Authenticate", "Basic").
				AssertJSON(`{"detail":"Not authenticated"}`)
		}
	}
}

func TestSimpleEchoesTheCredentials(t *testing.T) {
	fastapitest.New(t, newSimpleApp()).Get("/users/me", basicAuth("john", "secret")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"username":"john","password":"secret"}`)
}

func TestSecureVersion(t *testing.T) {
	c := fastapitest.New(t, newApp())
	c.Get("/users/me", basicAuth("stanleyjobson", "swordfish")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"username":"stanleyjobson"}`)
	for _, creds := range [][2]string{{"alice", "swordfish"}, {"stanleyjobson", "wrongpassword"}, {"", ""}, {"stanleyjobson", ""}} {
		c.Get("/users/me", basicAuth(creds[0], creds[1])).
			AssertStatus(http.StatusUnauthorized).
			AssertHeader("WWW-Authenticate", "Basic").
			AssertJSON(`{"detail":"Incorrect username or password"}`)
	}
}

func TestOpenAPISchema(t *testing.T) {
	for name, mk := range apps {
		want, err := os.ReadFile("testdata/openapi-" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		body := fastapitest.New(t, mk()).Get("/openapi.json").AssertStatus(http.StatusOK).Body
		if err := json.Compact(&got, body); err != nil {
			t.Fatal(err)
		}
		if got.String() != string(bytes.TrimSpace(want)) {
			t.Errorf("tutorial%s openapi.json:\n got  %s\n want %s", name, got.String(), want)
		}
	}
}

// TestGolden replays compat/cases/security-http-basic-auth/* (the requests of FastAPI's
// tests/test_tutorial/test_security plus the Authorization header shapes, the redirects, 404, 405
// and the docs pages) and compares status, headers, body and /openapi.json with what the real
// FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-http-basic-auth", tutorials, nil)
}
