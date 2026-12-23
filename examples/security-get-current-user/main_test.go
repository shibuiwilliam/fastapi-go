package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_tutorial/test_security/test_tutorial002 of FastAPI.

func TestNoToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me").
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

func TestToken(t *testing.T) {
	r := fastapitest.New(t, newApp()).Get("/users/me", fastapitest.Header("Authorization", "Bearer testtoken")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"username":"testtokenfakedecoded","email":"john@example.com","full_name":"John Doe","disabled":null}`)
	if r.Text() != `{"username":"testtokenfakedecoded","email":"john@example.com","full_name":"John Doe","disabled":null}` {
		t.Errorf("body = %q", r.Text())
	}
}

func TestOpenAPISchema(t *testing.T) {
	want, err := os.ReadFile("testdata/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	body := fastapitest.New(t, newApp()).Get("/openapi.json").AssertStatus(http.StatusOK).Body
	if err := json.Compact(&got, body); err != nil {
		t.Fatal(err)
	}
	if got.String() != string(bytes.TrimSpace(want)) {
		t.Errorf("openapi.json:\n got  %s\n want %s", got.String(), want)
	}
}

// TestGolden replays compat/cases/security-get-current-user/* (the requests of FastAPI's
// tests/test_tutorial/test_security plus the Authorization header shapes, the redirects, 404, 405
// and the docs pages) and compares status, headers, body and /openapi.json with what the real
// FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-get-current-user", tutorials, nil)
}
