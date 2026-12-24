package core

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// isPyWord is Python's \w (str patterns): alphanumerics and the underscore.
func isPyWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// FuzzOpenAPIPath registers a route under an arbitrary path. Registering or
// building may refuse the path (panic or error), but when both succeed the
// OpenAPI document must list the route under its path format (the path with
// the convertors removed), and its operationId must be FastAPI's
// generate_unique_id: re.sub(r"\W", "_", name + path_format) + "_get".
func FuzzOpenAPIPath(f *testing.F) {
	for _, s := range []string{"/", "/items", "/items/{item_id}", "/files/{file_path:path}", "/a/{x:int}/b/{y:float}", "/u/{id:uuid}",
		"/é/{ü}", "/a b/c", "/{a}/{a}", "/x{y}z", "", "items", "/{", "/}{", "/a//b", "/a/{b:nope}", "/☃/{n}", "/a-b.c~d", "/%20/{p}", "/a?b", "/a#b"} {
		f.Add(s, "n")
	}
	f.Add("/items/{item_id}", "read_item")
	f.Add("/x", "A-b c")
	f.Fuzz(func(t *testing.T, path, name string) {
		if len(path) > 200 || len(name) > 50 || !utf8.ValidString(path) || !utf8.ValidString(name) {
			return
		}
		a := New()
		registered := func() (ok bool) {
			defer func() {
				if recover() != nil {
					ok = false
				}
			}()
			oatGet[struct{}, any](a, path, name)
			return true
		}()
		if !registered {
			return
		}
		raw, err := a.OpenAPIJSON()
		if err != nil {
			return
		}
		if !json.Valid(raw) {
			t.Fatalf("invalid JSON for %q: %s", path, raw)
		}
		var doc struct {
			Paths map[string]map[string]struct {
				OperationID string `json:"operationId"`
			} `json:"paths"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		p, err := routing.Compile(path)
		if err != nil || p.IsHost() {
			t.Fatalf("route %q was accepted but routing.Compile says %v", path, err)
		}
		format := p.Format()
		item, ok := doc.Paths[format]
		if !ok {
			t.Fatalf("path %q (format %q) missing from paths: %v", path, format, doc.Paths)
		}
		op, ok := item["get"]
		if !ok {
			t.Fatalf("no get operation for %q", path)
		}
		want := strings.Map(func(r rune) rune {
			if isPyWord(r) {
				return r
			}
			return '_'
		}, name+format) + "_get"
		// A name the route resolver derives itself (empty name) is not the input here.
		if name != "" && op.OperationID != want {
			t.Fatalf("operationId for name %q path %q = %q, want %q", name, path, op.OperationID, want)
		}
		for _, r := range op.OperationID {
			if !isPyWord(r) {
				t.Fatalf("operationId %q has a non-word character", op.OperationID)
			}
		}
	})
}
