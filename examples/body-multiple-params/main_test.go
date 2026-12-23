package main

import (
	"maps"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/body-multiple-params/* against the real
// FastAPI's answers (status, headers, body and /openapi.json). "typed" is not a
// Python tutorial, so it is not a golden case.
func TestGolden(t *testing.T) {
	t.Parallel()
	apps := maps.Clone(tutorials)
	delete(apps, "typed")
	golden.RunPage(t, "../../compat", "body-multiple-params", apps, nil)
}

func put(t *testing.T, tutorial, target, body string) (int, map[string]any) {
	t.Helper()
	r := fastapitest.New(t, tutorials[tutorial]()).Put(target,
		fastapitest.Body([]byte(body), "application/json"))
	var got map[string]any
	r.JSON(&got)
	return r.StatusCode, got
}

// test_tutorial/test_body_multiple_params of FastAPI.
func TestMultipleBodyParams(t *testing.T) {
	t.Parallel()
	code, got := put(t, "002", "/items/5", `{"item":{"name":"Foo","price":50.5},"user":{"username":"dave","full_name":"Dave Grohl"}}`)
	if code != 200 || got["item_id"] != float64(5) || got["user"].(map[string]any)["username"] != "dave" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = put(t, "002", "/items/5", `{"item":{"name":"Foo","price":50.5}}`)
	if code != 422 {
		t.Fatalf("a missing user is a 422: %d %v", code, got)
	}
	errs := got["detail"].([]any)
	first := errs[0].(map[string]any)
	if first["type"] != "missing" || first["loc"].([]any)[1] != "user" {
		t.Fatalf("detail = %v", errs)
	}
}

func TestEmbeddedSingleBody(t *testing.T) {
	t.Parallel()
	code, got := put(t, "005", "/items/1", `{"item":{"name":"Foo","price":1}}`)
	if code != 200 || got["item"].(map[string]any)["name"] != "Foo" {
		t.Fatalf("= %d %v", code, got)
	}
	if code, _ := put(t, "005", "/items/1", `{"name":"Foo","price":1}`); code != 422 {
		t.Fatalf("an item that is not embedded is a 422: %d", code)
	}
}

func TestTypedResponseModel(t *testing.T) {
	t.Parallel()
	code, got := put(t, "typed", "/items/1?q=x", `{"item":{"name":"Foo","price":1},"user":{"username":"u"},"importance":3}`)
	if code != 200 || got["q"] != "x" || got["importance"] != float64(3) {
		t.Fatalf("= %d %v", code, got)
	}
	code, _ = put(t, "typed", "/items/1", `{"item":{"name":"Foo","price":1},"user":{"username":"u"},"importance":0}`)
	if code != 422 {
		t.Fatalf("importance must be > 0: %d", code)
	}
}
