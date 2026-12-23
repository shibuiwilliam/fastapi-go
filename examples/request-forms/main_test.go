package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func post(t *testing.T, tutorial, target, contentType, body string) (int, map[string]any) {
	t.Helper()
	rec := fastapitest.New(t, tutorials[tutorial]()).Post(target, fastapitest.Body([]byte(body), contentType))
	var got map[string]any
	rec.JSON(&got)
	return rec.StatusCode, got
}

const form = "application/x-www-form-urlencoded"

// test_tutorial/test_request_forms/test_tutorial001 of FastAPI.
func TestLogin(t *testing.T) {
	code, got := post(t, "001", "/login/", form, "username=Foo&password=secret")
	if code != 200 || got["username"] != "Foo" || len(got) != 1 {
		t.Fatalf("= %d %v", code, got)
	}
	// The same fields in a multipart body.
	mp := "--B\r\nContent-Disposition: form-data; name=\"username\"\r\n\r\nFoo\r\n--B\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\nx\r\n--B--\r\n"
	if code, got := post(t, "001", "/login/", "multipart/form-data; boundary=B", mp); code != 200 || got["username"] != "Foo" {
		t.Fatalf("multipart = %d %v", code, got)
	}
}

func TestLoginMissingFields(t *testing.T) {
	code, got := post(t, "001", "/login/", form, "username=Foo")
	if code != 422 {
		t.Fatalf("= %d %v", code, got)
	}
	e := got["detail"].([]any)[0].(map[string]any)
	if e["type"] != "missing" || e["msg"] != "Field required" || e["input"] != nil ||
		e["loc"].([]any)[0] != "body" || e["loc"].([]any)[1] != "password" {
		t.Fatalf("detail = %v", e)
	}
	// An empty value is a missing field, and so is a body of another type.
	if code, _ := post(t, "001", "/login/", form, "username=&password=x"); code != 422 {
		t.Errorf("an empty username = %d", code)
	}
	if code, _ := post(t, "001", "/login/", "application/json", `{"username":"a","password":"b"}`); code != 422 {
		t.Errorf("a JSON body = %d", code)
	}
}

func TestPreferences(t *testing.T) {
	for body, want := range map[string]bool{"": false, "subscribe=true": true, "subscribe=off": false, "subscribe=1": true, "subscribe=": false} {
		code, got := post(t, "002", "/preferences/", form, body)
		if code != 200 || got["subscribe"] != want {
			t.Errorf("%q = %d %v, want %v", body, code, got, want)
		}
	}
	if code, _ := post(t, "002", "/preferences/", form, "subscribe=maybe"); code != 422 {
		t.Errorf("subscribe=maybe = %d", code)
	}
}

// TestGolden replays compat/cases/request-forms/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "request-forms", tutorials, nil)
}
