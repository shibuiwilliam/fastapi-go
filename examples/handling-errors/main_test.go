package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func call(tutorial, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	tutorials[tutorial]().ServeHTTP(rec, req)
	return rec
}

// test_tutorial/test_handling_errors/test_tutorial001 of FastAPI.
func TestTutorial001(t *testing.T) {
	rec := call("001", "GET", "/items/foo", "")
	if rec.Code != 200 || rec.Body.String() != `{"item":"The Foo Wrestlers"}` {
		t.Errorf("foo = %d %q", rec.Code, rec.Body)
	}
	rec = call("001", "GET", "/items/bar", "")
	if rec.Code != 404 || rec.Body.String() != `{"detail":"Item not found"}` || rec.Header().Get("X-Error") != "" {
		t.Errorf("bar = %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// test_tutorial002: the custom header.
func TestTutorial002(t *testing.T) {
	rec := call("002", "GET", "/items-header/foo", "")
	if rec.Code != 200 || rec.Body.String() != `{"item":"The Foo Wrestlers"}` {
		t.Errorf("foo = %d %q", rec.Code, rec.Body)
	}
	rec = call("002", "GET", "/items-header/bar", "")
	if rec.Code != 404 || rec.Body.String() != `{"detail":"Item not found"}` || rec.Header().Get("X-Error") != "There goes my error" {
		t.Errorf("bar = %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// test_tutorial003: the unicorn handler.
func TestTutorial003(t *testing.T) {
	rec := call("003", "GET", "/unicorns/yolo", "")
	want := `{"message":"Oops! yolo did something. There goes a rainbow..."}`
	if rec.Code != 418 || rec.Body.String() != want {
		t.Errorf("yolo = %d %q", rec.Code, rec.Body)
	}
	if rec := call("003", "GET", "/unicorns/other", ""); rec.Code != 200 || rec.Body.String() != `{"unicorn_name":"other"}` {
		t.Errorf("other = %d %q", rec.Code, rec.Body)
	}
}

// test_tutorial004: plain text errors, also for the 404 of the router.
func TestTutorial004(t *testing.T) {
	rec := call("004", "GET", "/items/foo", "")
	want := "Validation errors:\nField: ('path', 'item_id'), Error: Input should be a valid integer, unable to parse string as an integer"
	if rec.Code != 400 || rec.Body.String() != want {
		t.Errorf("foo = %d %q", rec.Code, rec.Body)
	}
	rec = call("004", "GET", "/items/3", "")
	if rec.Code != 418 || rec.Body.String() != "Nope! I don't like 3." || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("3 = %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	if rec := call("004", "GET", "/items/2", ""); rec.Code != 200 || rec.Body.String() != `{"item_id":2}` {
		t.Errorf("2 = %d %q", rec.Code, rec.Body)
	}
	if rec := call("004", "GET", "/missing", ""); rec.Code != 404 || rec.Body.String() != "Not Found" {
		t.Errorf("missing = %d %q", rec.Code, rec.Body)
	}
}

// test_tutorial005: the body is part of the error.
func TestTutorial005(t *testing.T) {
	rec := call("005", "POST", "/items/", `{"title": "towel", "size": "XL"}`)
	want := `{"detail":[{"type":"int_parsing","loc":["body","size"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"XL"}],"body":{"title":"towel","size":"XL"}}`
	if rec.Code != 422 || rec.Body.String() != want {
		t.Errorf("invalid = %d %q", rec.Code, rec.Body)
	}
	if rec := call("005", "POST", "/items/", `{"title": "towel", "size": 5}`); rec.Code != 200 || rec.Body.String() != `{"title":"towel","size":5}` {
		t.Errorf("valid = %d %q", rec.Code, rec.Body)
	}
}

// test_tutorial006: the default handlers still answer.
func TestTutorial006(t *testing.T) {
	rec := call("006", "GET", "/items/3", "")
	if rec.Code != 418 || rec.Body.String() != `{"detail":"Nope! I don't like 3."}` {
		t.Errorf("3 = %d %q", rec.Code, rec.Body)
	}
	rec = call("006", "GET", "/items/foo", "")
	if rec.Code != 422 || !strings.HasPrefix(rec.Body.String(), `{"detail":[{"type":"int_parsing","loc":["path","item_id"]`) {
		t.Errorf("foo = %d %q", rec.Code, rec.Body)
	}
}

func TestSelectTutorial(t *testing.T) {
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
