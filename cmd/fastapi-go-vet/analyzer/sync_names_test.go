package analyzer

import (
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// TestSnakeCaseMatchesRuntime keeps snakeCase equal to reflectx.SnakeCase, which
// derives the name of a parameter that has no name in its tag.
func TestSnakeCaseMatchesRuntime(t *testing.T) {
	for _, s := range []string{"", "item", "ItemID", "ItemId", "HTTPServer", "XToken", "ETag", "IDs",
		"TraceIDs", "URLs", "UserID2", "a_b", "Already_Snake", "ABC", "AbcDEFGhi", "ID", "Q", "FilePath", "日本語Name"} {
		if got, want := snakeCase(s), reflectx.SnakeCase(s); got != want {
			t.Errorf("snakeCase(%q) = %q, runtime %q", s, got, want)
		}
	}
}

// TestPlaceholdersMatchRuntime keeps placeholders equal to the parameter names of
// the compiled route pattern.
func TestPlaceholdersMatchRuntime(t *testing.T) {
	for _, path := range []string{"/", "/items", "/items/{item_id}", "/items/{item_id:int}", "/files/{file_path:path}",
		"/a/{x}/b/{y:str}/c/{z:float}", "/u/{id:uuid}", "/{a}/{b}", "/x/{item_id}/y/{item_id2}"} {
		p, err := routing.Compile(path)
		if err != nil {
			t.Fatalf("Compile(%q): %v", path, err)
		}
		if got, want := placeholders(path), p.ParamNames(); !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("placeholders(%q) = %v, runtime %v", path, got, want)
		}
	}
}
