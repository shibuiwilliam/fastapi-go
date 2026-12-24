package main

import (
	"context"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// Without debug mode a panic is a plain 500; with it the client gets the traceback.

//docs:start test-plain-500
func TestPanicWithoutDebugIsAPlain500(t *testing.T) {
	t.Parallel()
	app := fastapi.New(fastapi.Debug(false))
	fastapi.Get(app, "/boom", func(ctx context.Context, _ struct{}) (any, error) {
		panic("something went wrong")
	}, fastapi.Name("boom"))
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
	c.Get("/boom").AssertStatus(500).AssertText("Internal Server Error")
}

//docs:end test-plain-500

//docs:start test-traceback
func TestPanicInDebugModeShowsTheTraceback(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, debugApp(), fastapitest.RaiseServerExceptions(false))

	// A client that does not ask for HTML gets plain text: the panic, then the stack,
	// innermost frame first.
	resp := c.Get("/boom").AssertStatus(500)
	if !strings.Contains(resp.Text(), "index out of range") || !strings.Contains(resp.Text(), "main.go") {
		t.Fatalf("body = %q", resp.Text())
	}

	// A browser gets an HTML page.
	resp = c.Get("/boom", fastapitest.Header("Accept", "text/html")).AssertStatus(500)
	if !strings.Contains(resp.Text(), "<title>FastAPI Go Debugger</title>") {
		t.Fatalf("body = %q", resp.Text())
	}
}

//docs:end test-traceback

// The page shows no request data: not the values of headers such as Authorization, and
// not the query string.
//
//docs:start test-no-request-data
func TestTracebackHasNoRequestData(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, debugApp(), fastapitest.RaiseServerExceptions(false))
	resp := c.Get("/boom?password=hunter2", fastapitest.Header("Authorization", "Bearer s3cret-token"))
	resp.AssertStatus(500)
	for _, secret := range []string{"hunter2", "s3cret-token"} {
		if strings.Contains(resp.Text(), secret) {
			t.Fatalf("the traceback shows %q", secret)
		}
	}
}

//docs:end test-no-request-data

// FASTAPI_GO_DEBUG only sets the default of the option; the option wins. t.Setenv cannot
// be used in a parallel test, so these tests run one after the other.
//
//docs:start test-env
func TestDebugDefaultComesFromTheEnvironment(t *testing.T) {
	t.Setenv("FASTAPI_GO_DEBUG", "1")
	if !fastapi.New().Debug() {
		t.Fatal("FASTAPI_GO_DEBUG=1 did not turn debug mode on")
	}
	if fastapi.New(fastapi.Debug(false)).Debug() {
		t.Fatal("Debug(false) did not win over the environment")
	}
}

//docs:end test-env
