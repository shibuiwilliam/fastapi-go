// Package golden compares the observable behaviour of a Go http.Handler with
// golden files recorded from the Python reference implementation (FastAPI
// 0.168.4 on Starlette 1.10 and Pydantic 2.14).
//
// It is development-only test support for the differential tests described in
// CLAUDE.md section 10; only compat/ and the tests of examples/ import it.
//
// # Layout
//
// The Python side lives in compat/python (gen.py). For each case it reads
//
//	compat/cases/<case>/app.py         the specification app (module variable "app"), or
//	                                   "source" in scenario.json naming a FastAPI tutorial
//	                                   file (.ref/fastapi/docs_src/<source>.py)
//	compat/cases/<case>/scenario.json  the request sequence
//
// drives the app with Starlette's TestClient and writes
//
//	compat/testdata/golden/<case>/responses.json  status, normalized headers and body per request
//	compat/testdata/golden/<case>/openapi.json    app.openapi(), key order preserved
//
// Cases may be nested: a tutorial page with several variants is
// compat/cases/<page>/<NNN> (and "<NNN>-non-an" for the same tutorial written
// without Annotated), named "<page>/<NNN>"; RunPage replays all variants of a
// page against the Go ports registered in a map, from the test of
// examples/<page>.
//
// The Go side loads a Case, replays the same scenario against a handler (Do),
// and reports every difference (Check). The golden files are the oracle; this
// package never writes them.
//
// # Scenario files
//
// A request has a name, method, path, optional headers (a string, or a list of
// strings to repeat the header), and a json or text body. Do sends the headers
// of Starlette's TestClient (user-agent: testclient, accept: */*, accept-encoding,
// connection) and Host testserver, as the golden side did. Three optional marks
// document an understood difference from FastAPI; use them sparingly and always
// with the reason in the scenario:
//
//   - "skip": "<reason>" on a request: the request is recorded but not compared;
//   - "unordered": true on a request: the body is compared without object key order;
//   - "known_openapi_diffs": [{"path": "$.components...", "reason": ...}] on the
//     scenario: differences of the OpenAPI document under that path are ignored;
//   - "openapi_path": the URL of the document if it is not /openapi.json.
//
// A scenario of a tutorial whose output depends on the clock (a JWT with an exp claim) may set
// "freeze_time": gen.py then makes datetime.now() of the tutorial module answer that fixed time,
// and the Go port freezes its own clock at the same time (the real clock stays in use where
// PyJWT's would be, in the check of a token).
//
// # Comparison rules
//
//   - Status codes are compared exactly.
//   - Headers are lower-cased and the volatile ones (Date, Server, Connection,
//     Keep-Alive, Transfer-Encoding) are dropped on both sides, see
//     NormalizeHeaders. The remaining header sets must be equal.
//   - JSON bodies are compared semantically: whitespace is irrelevant,
//     numbers are compared by value (1 equals 1.0), array order matters, and
//     the key order of every object must match (a FastAPI response lists the
//     keys in the order the model or dict declares them).
//   - The OpenAPI document is compared like a JSON body and additionally the
//     key order of every object must match (CompareOpenAPI), because FastAPI
//     emits keys in a defined order that this project reproduces.
//   - Text and binary bodies are compared byte for byte.
//
// # Event logs
//
// A case whose app is a Python file (app.py) can record events (the code after a
// yield, a handler, a background task, a streamed chunk) in a list that GET /log
// answers and clears, and wrap the ASGI send to record "send" when the response
// starts. The scenario then reads the order of the events after each request. The Go
// port records the same events and is wrapped by WithSendLog, which records "send" and
// waits for the work that runs after the response (request-scope cleanups and
// background tasks), as Starlette's TestClient does.
package golden
