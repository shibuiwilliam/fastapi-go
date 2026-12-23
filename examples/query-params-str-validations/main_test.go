package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/query-params-str-validations/* against the
// real FastAPI's answers (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "query-params-str-validations", tutorials, nil)
}

func get(t *testing.T, tutorial, target string) (int, map[string]any) {
	t.Helper()
	rec := fastapitest.New(t, tutorials[tutorial]()).Get(target)
	var got map[string]any
	rec.JSON(&got)
	return rec.StatusCode, got
}

// test_tutorial/test_query_params_str_validations of FastAPI.
func TestOptionalQuery(t *testing.T) {
	t.Parallel()
	if code, got := get(t, "001", "/items/"); code != 200 || got["q"] != nil || len(got["items"].([]any)) != 2 {
		t.Fatalf("= %d %v", code, got)
	}
	if code, got := get(t, "001", "/items/?q=foo"); code != 200 || got["q"] != "foo" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestPatternAndLengthValidation(t *testing.T) {
	t.Parallel()
	if code, got := get(t, "004", "/items/?q=fixedquery"); code != 200 || got["q"] != "fixedquery" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got := get(t, "004", "/items/?q=nope")
	errs, _ := got["detail"].([]any)
	if code != 422 || len(errs) != 1 || errs[0].(map[string]any)["type"] != "string_pattern_mismatch" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestRequiredQuery(t *testing.T) {
	t.Parallel()
	code, got := get(t, "006", "/items/")
	errs, _ := got["detail"].([]any)
	if code != 422 || len(errs) != 1 || errs[0].(map[string]any)["type"] != "missing" {
		t.Fatalf("= %d %v", code, got)
	}
}
