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

// test_tutorial/test_security/test_tutorial001 of FastAPI. The Python tests ask for
// /items and follow the redirect to /items/; here the path is /items/.

func TestNoToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/items/").
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

func TestToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/items/", fastapitest.Header("Authorization", "Bearer testtoken")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"token":"testtoken"}`)
}

func TestIncorrectToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/items/", fastapitest.Header("Authorization", "Notexistent testtoken")).
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

// The document is the one FastAPI generates (testdata/openapi.json is its openapi.json,
// written by security/testdata/gen_security_examples_golden.py), member order included.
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

// TestGolden replays compat/cases/security-first-steps/* (the requests of FastAPI's
// tests/test_tutorial/test_security plus the Authorization header shapes, the redirects, 404, 405
// and the docs pages) and compares status, headers, body and /openapi.json with what the real
// FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-first-steps", tutorials, nil)
}
