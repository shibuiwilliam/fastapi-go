package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRoot is test_tutorial/test_first_steps of FastAPI: GET / answers 200 with
// {"message": "Hello World"}. fastapitest (P2-13) is not available yet, so the app
// is driven through httptest. TODO(P2-13): use fastapitest.New and its assertions
// (the stub test that was here) once it exists.
func TestRoot(t *testing.T) {
	rec := httptest.NewRecorder()
	newApp().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"message":"Hello World"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	rec := httptest.NewRecorder()
	newApp().ServeHTTP(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("= %d %v", rec.Code, rec.Header())
	}
}
