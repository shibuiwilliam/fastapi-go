// Package golden compares the observable behaviour of a Go http.Handler with
// golden files recorded from the Python reference implementation (FastAPI
// 0.168.4 on Starlette 1.10 and Pydantic 2.14).
//
// It is development-only test support for the differential tests described in
// CLAUDE.md section 10; nothing outside compat/ imports it.
//
// # Layout
//
// The Python side lives in compat/python (gen.py). For each case it reads
//
//	compat/cases/<case>/app.py         the specification app (module variable "app")
//	compat/cases/<case>/scenario.json  the request sequence
//
// drives the app with Starlette's TestClient and writes
//
//	compat/testdata/golden/<case>/responses.json  status, normalized headers and body per request
//	compat/testdata/golden/<case>/openapi.json    app.openapi(), key order preserved
//
// The Go side loads a Case, replays the same scenario against a handler (Do),
// and reports every difference (Check). The golden files are the oracle; this
// package never writes them.
//
// # Comparison rules
//
//   - Status codes are compared exactly.
//   - Headers are lower-cased and the volatile ones (Date, Server, Connection,
//     Keep-Alive, Transfer-Encoding) are dropped on both sides, see
//     NormalizeHeaders. The remaining header sets must be equal.
//   - JSON bodies are compared semantically: whitespace and object key order
//     are irrelevant, numbers are compared by value (1 equals 1.0), array
//     order matters.
//   - The OpenAPI document is compared like a JSON body and additionally the
//     key order of every object must match (CompareOpenAPI), because FastAPI
//     emits keys in a defined order that this project reproduces.
//   - Text and binary bodies are compared byte for byte.
package golden
