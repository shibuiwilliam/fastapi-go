//go:build !unix

package uvicorn

// There is no reloader here (see reload_other.go): the helper process is never started.
func reloadHelperMain() {}
