// Package compat holds the differential tests that compare FastAPI Go with
// Python FastAPI. The tests live in compat_test.go; the comparison helpers are
// in package golden, the golden generator in compat/python.
//
// Run `make compat` to regenerate the golden files (needs uv and network access
// on first use) and run the tests. Plain `go test ./compat/...` compares against
// the committed golden files without Python.
package compat
