package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func get(t *testing.T, tutorial, target string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	tutorials[tutorial]().ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s: %v (%q)", target, err, rec.Body)
	}
	return rec.Code, got
}

// test_tutorial/test_query_params_str_validations of FastAPI.
func TestOptionalQuery(t *testing.T) {
	if code, got := get(t, "001", "/items/"); code != 200 || got["q"] != nil || len(got["items"].([]any)) != 2 {
		t.Fatalf("= %d %v", code, got)
	}
	if code, got := get(t, "001", "/items/?q=foo"); code != 200 || got["q"] != "foo" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestPatternAndLengthValidation(t *testing.T) {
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
	code, got := get(t, "006", "/items/")
	errs, _ := got["detail"].([]any)
	if code != 422 || len(errs) != 1 || errs[0].(map[string]any)["type"] != "missing" {
		t.Fatalf("= %d %v", code, got)
	}
}
