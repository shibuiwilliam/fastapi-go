package main

import (
	"fmt"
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

// test_tutorial/test_request_form_models/test_tutorial001 of FastAPI.
func TestFormModel(t *testing.T) {
	code, got := post(t, "001", "/login/", form, "username=Foo&password=secret")
	if code != 200 || got["username"] != "Foo" || got["password"] != "secret" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = post(t, "001", "/login/", form, "username=Foo")
	e := got["detail"].([]any)[0].(map[string]any)
	if code != 422 || e["type"] != "missing" || fmt.Sprint(e["loc"]) != "[body password]" {
		t.Fatalf("= %d %v", code, got)
	}
	// The input of a missing member is the model's input (the fields that were sent).
	if fmt.Sprint(e["input"]) != "map[username:Foo]" {
		t.Errorf("input = %v", e["input"])
	}
}

// test_tutorial002: extra="forbid".
func TestForbidExtraFields(t *testing.T) {
	code, got := post(t, "002", "/login/", form, "username=Foo&password=secret&extra=1")
	if code != 422 {
		t.Fatalf("= %d %v", code, got)
	}
	e := got["detail"].([]any)[0].(map[string]any)
	if e["type"] != "extra_forbidden" || fmt.Sprint(e["loc"]) != "[body extra]" || e["msg"] != "Extra inputs are not permitted" || e["input"] != "1" {
		t.Fatalf("detail = %v", e)
	}
	if code, _ := post(t, "002", "/login/", form, "username=Foo&password=secret"); code != 200 {
		t.Errorf("without the extra field = %d", code)
	}
}

func TestSeveralModelsOneForm(t *testing.T) {
	code, got := post(t, "003", "/profiles/", form, "name=n&tags=a&tags=b&token=t")
	if code != 200 || fmt.Sprint(got["profile"]) != "map[name:n]" || fmt.Sprint(got["preferences"]) != "map[tags:[a b]]" || got["token"] != "t" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = post(t, "003", "/profiles/", form, "name=n&token=t")
	if code != 200 || fmt.Sprint(got["preferences"]) != "map[tags:[]]" {
		t.Fatalf("defaults = %d %v", code, got)
	}
}

func TestFormModelWithFile(t *testing.T) {
	body := "--B\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nn\r\n" +
		"--B\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"me.png\"\r\nContent-Type: image/png\r\n\r\npng\r\n--B--\r\n"
	code, got := post(t, "004", "/profiles/", "multipart/form-data; boundary=B", body)
	if code != 200 || got["filename"] != "me.png" || fmt.Sprint(got["profile"]) != "map[name:n]" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestOptionalFormModel(t *testing.T) {
	code, got := post(t, "005", "/profiles/", form, "token=t")
	if code != 200 || got["profile"] != nil {
		t.Fatalf("absent = %d %v", code, got)
	}
	code, got = post(t, "005", "/profiles/", form, "token=t&name=n&age=3")
	if code != 200 || fmt.Sprint(got["profile"]) != "map[age:3 name:n]" {
		t.Fatalf("present = %d %v", code, got)
	}
	// Some of the fields: the model is built and the rest is missing.
	code, got = post(t, "005", "/profiles/", form, "token=t&name=n")
	e := got["detail"].([]any)[0].(map[string]any)
	if code != 422 || fmt.Sprint(e["loc"]) != "[body age]" {
		t.Fatalf("partial = %d %v", code, got)
	}
}

// TestGolden replays compat/cases/request-form-models/* against the real
// FastAPI's answers (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "request-form-models", tutorials, blocked)
}
