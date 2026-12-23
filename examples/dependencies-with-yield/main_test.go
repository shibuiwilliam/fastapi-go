package main

import (
	"bytes"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of FastAPI's docs_src/dependencies/tutorial007 ... tutorial010b
// (tests/test_tutorial/test_dependencies/test_tutorial008b.py, ...): the values of the
// dependencies reach the handler, the cleanups run in reverse order of resolution
// (function scope before the response is sent, request scope after), and the error of
// the request reaches them. The lifespan dependency of tutorial010b needs P3-05 and the
// network.

// get serves GET target with the tutorial app. A handler error that nobody handles is
// a 500 here instead of a failed test: tutorial008d raises one on purpose.
func get(t *testing.T, name, target string) *fastapitest.Response {
	t.Helper()
	return fastapitest.New(t, tutorials[name](), fastapitest.RaiseServerExceptions(false)).Get(target)
}

func TestTutorial008bDependencyValue(t *testing.T) {
	// portal-gun is owned by Rick, the username that the dependency yields.
	rec := get(t, "008b", "/items/portal-gun")
	if rec.StatusCode != http.StatusOK || rec.Text() != `{"description":"Gun to create portals","owner":"Rick"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
	rec = get(t, "008b", "/items/foo")
	if rec.StatusCode != http.StatusNotFound || rec.Text() != `{"detail":"Item not found"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
}

func TestTutorial008bOwnerErrorBecomesHTTPException(t *testing.T) {
	rec := get(t, "008b", "/items/plumbus")
	if rec.StatusCode != http.StatusBadRequest || rec.Text() != `{"detail":"Owner error: Rick"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
}

func TestTutorial008d(t *testing.T) {
	rec := get(t, "008d", "/items/plumbus")
	if rec.StatusCode != http.StatusOK || rec.Text() != `"plumbus"` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
	rec = get(t, "008d", "/items/foo")
	if rec.StatusCode != http.StatusNotFound || rec.Text() != `{"detail":"Item not found, there's only a plumbus here"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
	// The handler's own error is a server error whatever the cleanup does.
	rec = get(t, "008d", "/items/portal-gun")
	if rec.StatusCode != http.StatusInternalServerError {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
}

// tutorial008d: the cleanup sees the InternalError, and does not swallow it.
func TestTutorial008dCleanupSeesTheInternalError(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	rec := get(t, "008d", "/items/portal-gun")
	if rec.StatusCode != http.StatusInternalServerError || rec.Text() != "Internal Server Error" {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
	if !strings.Contains(out.String(), "We don't swallow the internal error here, we raise again") {
		t.Fatalf("log = %q", out.String())
	}
	out.Reset()
	if rec = get(t, "008d", "/items/plumbus"); rec.StatusCode != 200 || strings.Contains(out.String(), "swallow") {
		t.Fatalf("= %d, log = %q: the cleanup only looks at an InternalError", rec.StatusCode, out.String())
	}
}

// writeMark calls on at the first write of the response.
type writeMark struct {
	http.ResponseWriter
	on   func()
	done bool
}

func (w *writeMark) start() {
	if !w.done {
		w.done = true
		w.on()
	}
}

func (w *writeMark) WriteHeader(code int) { w.start(); w.ResponseWriter.WriteHeader(code) }
func (w *writeMark) Write(p []byte) (int, error) {
	w.start()
	return w.ResponseWriter.Write(p)
}

func TestTutorial008e(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	var events []string
	// scope="function": the cleanup runs after the handler returned and before the
	// response is sent.
	log.SetFlags(0)
	defer log.SetFlags(log.LstdFlags)
	app := tutorials["008e"]()
	rec := fastapitest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.ServeHTTP(&writeMark{ResponseWriter: w, on: func() {
			events = append(events, strings.TrimSpace(out.String()), "response")
		}}, r)
	})).Get("/users/me")
	if rec.StatusCode != http.StatusOK || rec.Text() != `"Rick"` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
	if want := []string{"Cleanup up before response is sent", "response"}; !slices.Equal(events, want) {
		t.Fatalf("events = %q, want %q", events, want)
	}
}

// The chain of dependencies with yield (tutorial008): C depends on B depends on A,
// and a struct dependency with a Cleanup method depends on the session.
func TestChainedDependencies(t *testing.T) {
	rec := get(t, "chained", "/chain")
	if rec.StatusCode != http.StatusOK || rec.Text() != `{"status":"ok"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Text())
	}
}

// The cleanups run in reverse order of resolution: the struct dependency, the session,
// then C, B and A, each while what it depends on is still alive.
func TestChainedCleanupOrder(t *testing.T) {
	var events []string
	trace = func(s string) { events = append(events, s) }
	defer func() { trace = func(string) {} }()
	rec := get(t, "chained", "/chain")
	if rec.StatusCode != 200 {
		t.Fatalf("status = %d", rec.StatusCode)
	}
	want := []string{
		"start A", "start B", "start C", "start db", "handler",
		"exit session", "close db", "exit C", "exit B", "exit A",
	}
	if !slices.Equal(events, want) {
		t.Fatalf("events = %q\nwant     %q", events, want)
	}
}

func TestTutorial010bLifespanDependency(t *testing.T) {
	t.Skip("TODO(P3-05): lifespan-scoped dependencies (and the network for api.github.com)")
}
