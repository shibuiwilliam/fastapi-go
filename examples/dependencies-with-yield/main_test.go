package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The tests of FastAPI's docs_src/dependencies/tutorial007 ... tutorial010b
// (tests/test_tutorial/test_dependencies/test_tutorial008b.py, ...). What needs the
// teardown of a dependency to run (the conversion of the error into an HTTPException,
// the order of the cleanups) waits for P3-04, which adds the cleanup phase to the
// pipeline; the lifespan dependency of tutorial010b needs P3-05 and the network. The
// rest is the solver's: the values of the dependencies reach the handler.

func get(name, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	tutorials[name]().ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	return rec
}

func TestTutorial008bDependencyValue(t *testing.T) {
	// portal-gun is owned by Rick, the username that the dependency yields.
	rec := get("008b", "/items/portal-gun")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"description":"Gun to create portals","owner":"Rick"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	rec = get("008b", "/items/foo")
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"Item not found"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

func TestTutorial008bOwnerErrorBecomesHTTPException(t *testing.T) {
	t.Skip("P3-04: the cleanup of the dependency turns the OwnerError into HTTPException(400)")
	rec := get("008b", "/items/plumbus")
	if rec.Code != http.StatusBadRequest || rec.Body.String() != `{"detail":"Owner error: Rick"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

func TestTutorial008d(t *testing.T) {
	rec := get("008d", "/items/plumbus")
	if rec.Code != http.StatusOK || rec.Body.String() != `"plumbus"` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	rec = get("008d", "/items/foo")
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"Item not found, there's only a plumbus here"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	// The handler's own error is a server error whatever the cleanup does.
	rec = get("008d", "/items/portal-gun")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

func TestTutorial008e(t *testing.T) {
	rec := get("008e", "/users/me")
	if rec.Code != http.StatusOK || rec.Body.String() != `"Rick"` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

// The chain of dependencies with yield (tutorial008): C depends on B depends on A,
// and a struct dependency with a Cleanup method depends on the session.
func TestChainedDependencies(t *testing.T) {
	rec := get("chained", "/chain")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
}

func TestChainedCleanupOrder(t *testing.T) {
	t.Skip("P3-04: the cleanups run in reverse order of resolution (C, B, A)")
}

func TestTutorial010bLifespanDependency(t *testing.T) {
	t.Skip("P3-05: lifespan-scoped dependencies (and the network for api.github.com)")
}
