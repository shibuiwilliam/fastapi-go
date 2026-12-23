// Package datastructures implements the data structures of package fastapi
// (github.com/shibuiwilliam/fastapi-go), after Starlette's datastructures.py:
// Headers, QueryParams, FormData, URL, URLPath, UploadFile, State and Address.
//
// This is an implementation package. Do not import it: import
// github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
// names (fastapi.Headers is the same type as Headers). The package has no
// compatibility guarantee; identifiers in export.go exist only for the
// framework's own packages and may change at any time.
package datastructures
