package main

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/handling-errors/* against the real FastAPI's
// answers (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "handling-errors", tutorials, nil)
}

func call(t *testing.T, tutorial, method, target, body string) *fastapitest.Response {
	t.Helper()
	var opts []fastapitest.RequestOption
	if body != "" {
		opts = append(opts, fastapitest.Body([]byte(body), "application/json"))
	}
	return fastapitest.New(t, tutorials[tutorial]()).Request(method, target, opts...)
}

// test_tutorial/test_handling_errors/test_tutorial001 of FastAPI.
func TestTutorial001(t *testing.T) {
	t.Parallel()
	rec := call(t, "001", "GET", "/items/foo", "")
	if rec.StatusCode != 200 || rec.Text() != `{"item":"The Foo Wrestlers"}` {
		t.Errorf("foo = %d %q", rec.StatusCode, rec.Body)
	}
	rec = call(t, "001", "GET", "/items/bar", "")
	if rec.StatusCode != 404 || rec.Text() != `{"detail":"Item not found"}` || rec.Header.Get("X-Error") != "" {
		t.Errorf("bar = %d %q %v", rec.StatusCode, rec.Body, rec.Header)
	}
}

// test_tutorial002: the custom header.
func TestTutorial002(t *testing.T) {
	t.Parallel()
	rec := call(t, "002", "GET", "/items-header/foo", "")
	if rec.StatusCode != 200 || rec.Text() != `{"item":"The Foo Wrestlers"}` {
		t.Errorf("foo = %d %q", rec.StatusCode, rec.Body)
	}
	rec = call(t, "002", "GET", "/items-header/bar", "")
	if rec.StatusCode != 404 || rec.Text() != `{"detail":"Item not found"}` || rec.Header.Get("X-Error") != "There goes my error" {
		t.Errorf("bar = %d %q %v", rec.StatusCode, rec.Body, rec.Header)
	}
}

// test_tutorial003: the unicorn handler.
func TestTutorial003(t *testing.T) {
	t.Parallel()
	rec := call(t, "003", "GET", "/unicorns/yolo", "")
	want := `{"message":"Oops! yolo did something. There goes a rainbow..."}`
	if rec.StatusCode != 418 || rec.Text() != want {
		t.Errorf("yolo = %d %q", rec.StatusCode, rec.Body)
	}
	if rec := call(t, "003", "GET", "/unicorns/other", ""); rec.StatusCode != 200 || rec.Text() != `{"unicorn_name":"other"}` {
		t.Errorf("other = %d %q", rec.StatusCode, rec.Body)
	}
}

// test_tutorial004: plain text errors, also for the 404 of the router.
func TestTutorial004(t *testing.T) {
	t.Parallel()
	rec := call(t, "004", "GET", "/items/foo", "")
	want := "Validation errors:\nField: ('path', 'item_id'), Error: Input should be a valid integer, unable to parse string as an integer"
	if rec.StatusCode != 400 || rec.Text() != want {
		t.Errorf("foo = %d %q", rec.StatusCode, rec.Body)
	}
	rec = call(t, "004", "GET", "/items/3", "")
	if rec.StatusCode != 418 || rec.Text() != "Nope! I don't like 3." || rec.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("3 = %d %q %v", rec.StatusCode, rec.Body, rec.Header)
	}
	if rec := call(t, "004", "GET", "/items/2", ""); rec.StatusCode != 200 || rec.Text() != `{"item_id":2}` {
		t.Errorf("2 = %d %q", rec.StatusCode, rec.Body)
	}
	if rec := call(t, "004", "GET", "/missing", ""); rec.StatusCode != 404 || rec.Text() != "Not Found" {
		t.Errorf("missing = %d %q", rec.StatusCode, rec.Body)
	}
}

// test_tutorial005: the body is part of the error.
func TestTutorial005(t *testing.T) {
	t.Parallel()
	rec := call(t, "005", "POST", "/items/", `{"title": "towel", "size": "XL"}`)
	want := `{"detail":[{"type":"int_parsing","loc":["body","size"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"XL"}],"body":{"title":"towel","size":"XL"}}`
	if rec.StatusCode != 422 || rec.Text() != want {
		t.Errorf("invalid = %d %q", rec.StatusCode, rec.Body)
	}
	if rec := call(t, "005", "POST", "/items/", `{"title": "towel", "size": 5}`); rec.StatusCode != 200 || rec.Text() != `{"title":"towel","size":5}` {
		t.Errorf("valid = %d %q", rec.StatusCode, rec.Body)
	}
}

// test_tutorial006: the default handlers still answer.
func TestTutorial006(t *testing.T) {
	t.Parallel()
	rec := call(t, "006", "GET", "/items/3", "")
	if rec.StatusCode != 418 || rec.Text() != `{"detail":"Nope! I don't like 3."}` {
		t.Errorf("3 = %d %q", rec.StatusCode, rec.Body)
	}
	rec = call(t, "006", "GET", "/items/foo", "")
	if rec.StatusCode != 422 || !strings.HasPrefix(rec.Text(), `{"detail":[{"type":"int_parsing","loc":["path","item_id"]`) {
		t.Errorf("foo = %d %q", rec.StatusCode, rec.Body)
	}
}

func TestSelectTutorial(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		name string
		rest []string
	}{
		{nil, "003", nil},
		{[]string{"--port", "8000"}, "003", []string{"--port", "8000"}},
		{[]string{"--tutorial", "004", "--port", "8000"}, "004", []string{"--port", "8000"}},
		{[]string{"--port=1", "--tutorial=006"}, "006", []string{"--port=1"}},
	} {
		name, rest := selectTutorial(tc.args)
		if name != tc.name || strings.Join(rest, " ") != strings.Join(tc.rest, " ") {
			t.Errorf("selectTutorial(%v) = %q %v, want %q %v", tc.args, name, rest, tc.name, tc.rest)
		}
	}
}
