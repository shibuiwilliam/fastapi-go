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

// test_tutorial/test_security/test_tutorial003 of FastAPI.

func TestLogin(t *testing.T) {
	fastapitest.New(t, newApp()).Post("/token", fastapitest.Form("username", "johndoe"), fastapitest.Form("password", "secret")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"access_token":"johndoe","token_type":"bearer"}`)
}

func TestLoginIncorrect(t *testing.T) {
	for _, creds := range [][2]string{{"johndoe", "incorrect"}, {"foo", "secret"}} {
		fastapitest.New(t, newApp()).Post("/token", fastapitest.Form("username", creds[0]), fastapitest.Form("password", creds[1])).
			AssertStatus(http.StatusBadRequest).
			AssertJSON(`{"detail":"Incorrect username or password"}`)
	}
}

// A form without the required fields is a 422 with FastAPI's detail.
func TestLoginMissingFields(t *testing.T) {
	fastapitest.New(t, newApp()).Post("/token", fastapitest.Form("grant_type", "incorrect")).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSON(`{"detail":[` +
			`{"type":"string_pattern_mismatch","loc":["body","grant_type"],"msg":"String should match pattern '^password$'","input":"incorrect","ctx":{"pattern":"^password$"}},` +
			`{"type":"missing","loc":["body","username"],"msg":"Field required","input":null},` +
			`{"type":"missing","loc":["body","password"],"msg":"Field required","input":null}]}`)
}

func TestNoToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me").
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

func TestToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me", fastapitest.Header("Authorization", "Bearer johndoe")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"username":"johndoe","email":"johndoe@example.com","full_name":"John Doe","disabled":false,"hashed_password":"fakehashedsecret"}`)
}

func TestIncorrectToken(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me", fastapitest.Header("Authorization", "Bearer nonexistent")).
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

func TestIncorrectTokenType(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me", fastapitest.Header("Authorization", "Notexistent testtoken")).
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", "Bearer").
		AssertJSON(`{"detail":"Not authenticated"}`)
}

func TestInactiveUser(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/users/me", fastapitest.Header("Authorization", "Bearer alice")).
		AssertStatus(http.StatusBadRequest).
		AssertJSON(`{"detail":"Inactive user"}`)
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

// TestGolden replays compat/cases/security-simple-oauth2/* (the requests of FastAPI's
// tests/test_tutorial/test_security plus the Authorization header shapes, the redirects, 404, 405
// and the docs pages) and compares status, headers, body and /openapi.json with what the real
// FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-simple-oauth2", tutorials, nil)
}
