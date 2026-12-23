package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/templates/* against the real FastAPI's answers: the
// rendered page (absolute URLs in 001, paths in 002), escaping, and the static file.
func TestGolden(t *testing.T) {
	t.Parallel()
	tutorials := map[string]func() *fastapi.App{
		"001": func() *fastapi.App { return newApp("static", "templates", "item.html") },
		"002": func() *fastapi.App { return newApp("static", "templates", "item_path.html") },
	}
	golden.RunPage(t, "../../compat", "templates", tutorials, nil)
}
