package staticfiles

import "github.com/shibuiwilliam/fastapi-go/internal/fspath"

// cleanPath turns the URL path that reaches the handler into a name for fs.FS
// ("." for the root), or reports that the path cannot be served (the caller
// answers as for a missing file). The rules, which are stricter than
// StaticFiles.get_path followed by lookup_path, are documented on fspath.Clean;
// the frontend of package core uses the same ones.
func cleanPath(p string) (name string, ok bool) { return fspath.Clean(p) }
