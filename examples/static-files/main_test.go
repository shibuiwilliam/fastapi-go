package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/static-files/001 against the real FastAPI's answers:
// files, ranges, conditional requests, missing files, directories and path tricks.
func TestGolden(t *testing.T) {
	t.Parallel()
	const fixtures = "../../compat/cases/static-files/001/fixtures/static"
	tutorials := map[string]func() *fastapi.App{"001": func() *fastapi.App { return newApp(fixtures) }}
	golden.RunPage(t, "../../compat", "static-files", tutorials, nil)
}

// The name of the mount is the name that URLPathFor takes (Starlette: request.url_for("static",
// path="sample.txt")); the parameter "path" is the rest of the path.
func TestMountNameBuildsURLs(t *testing.T) {
	t.Parallel()
	app := newApp(t.TempDir())
	//docs:start url-path-for
	path, err := app.URLPathFor("static", map[string]string{"path": "sample.txt"})
	//docs:end url-path-for
	if err != nil {
		t.Fatal(err)
	}
	if path.Path != "/static/sample.txt" {
		t.Errorf("URLPathFor(static) = %q, want /static/sample.txt", path.Path)
	}
}
