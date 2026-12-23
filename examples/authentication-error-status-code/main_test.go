package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/authentication-error-status-code/* (the requests of FastAPI's
// tests/test_tutorial/test_authentication_error_status_code plus the Authorization header
// shapes, the redirects, 404, 405 and the docs pages) and compares status, headers, body and
// /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "authentication-error-status-code", tutorials, nil)
}

// test_tutorial/test_authentication_error_status_code of FastAPI.
func TestGetMe(t *testing.T) {
	t.Parallel()
	fastapitest.New(t, newApp()).Get("/me", fastapitest.Header("Authorization", "Bearer secrettoken")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"message":"You are authenticated","token":"secrettoken"}`)
}

// The 403 has no WWW-Authenticate header: the tutorial's error is a bare HTTPException.
func TestGetMeNoCredentials(t *testing.T) {
	t.Parallel()
	r := fastapitest.New(t, newApp()).Get("/me").
		AssertStatus(http.StatusForbidden).
		AssertJSON(`{"detail":"Not authenticated"}`)
	if v := r.Header.Get("WWW-Authenticate"); v != "" {
		t.Errorf("WWW-Authenticate = %q, want none", v)
	}
}
