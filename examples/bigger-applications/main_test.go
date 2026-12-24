package main

import (
	"encoding/json"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/bigger-applications/001 (the requests of the
// FastAPI test plus the redirects, 404s and the docs pages) against the real
// FastAPI's answers: status, headers, body and /openapi.json.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "bigger-applications", tutorials, nil)
}

// The tests of FastAPI's docs_src/bigger_applications
// (tests/test_tutorial/test_bigger_applications/test_main.py), without the OpenAPI
// snapshot (P4). They exercise dependencies at every level: the app's
// (get_query_token), the include's and router's (get_token_header), their order, and
// the rule that an exception of a dependency wins over the validation errors that
// were collected before it.

// do sends the request through the app. The client follows a redirect, as the
// TestClient of FastAPI does by default ("/users?token=..." is redirected to
// "/users/?token=...").
func do(t *testing.T, method, target string, hdr ...string) *fastapitest.Response {
	t.Helper()
	var opts []fastapitest.RequestOption
	for i := 0; i+1 < len(hdr); i += 2 {
		opts = append(opts, fastapitest.Header(hdr[i], hdr[i+1]))
	}
	return fastapitest.New(t, newApp()).Request(method, target, opts...)
}

const (
	missingToken = `{"detail":[{"type":"missing","loc":["query","token"],"msg":"Field required","input":null}]}`
	missingXTok  = `{"detail":[{"type":"missing","loc":["header","x-token"],"msg":"Field required","input":null}]}`
	goodXToken   = "fake-super-secret-token"
)

func TestBiggerApplications(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		method string
		target string
		hdr    []string
		status int
		body   string
	}{
		{"users token jessica", "GET", "/users?token=jessica", nil, 200, `[{"username":"Rick"},{"username":"Morty"}]`},
		{"users with no token", "GET", "/users", nil, 422, missingToken},
		{"users foo", "GET", "/users/foo?token=jessica", nil, 200, `{"username":"foo"}`},
		{"users foo with no token", "GET", "/users/foo", nil, 422, missingToken},
		{"users me", "GET", "/users/me?token=jessica", nil, 200, `{"username":"fakecurrentuser"}`},
		{"users me with no token", "GET", "/users/me", nil, 422, missingToken},
		{"users token monica", "GET", "/users?token=monica", nil, 400, `{"detail":"No Jessica token provided"}`},
		{"items", "GET", "/items?token=jessica", []string{"X-Token", goodXToken}, 200, `{"gun":{"name":"Portal Gun"},"plumbus":{"name":"Plumbus"}}`},
		{"items with no token", "GET", "/items", []string{"X-Token", goodXToken}, 422, missingToken},
		{"items plumbus", "GET", "/items/plumbus?token=jessica", []string{"X-Token", goodXToken}, 200, `{"name":"Plumbus","item_id":"plumbus"}`},
		{"items bar", "GET", "/items/bar?token=jessica", []string{"X-Token", goodXToken}, 404, `{"detail":"Item not found"}`},
		{"items plumbus with no token", "GET", "/items/plumbus", []string{"X-Token", goodXToken}, 422, missingToken},
		{"items with invalid x-token", "GET", "/items?token=jessica", []string{"X-Token", "invalid"}, 400, `{"detail":"X-Token header invalid"}`},
		{"items bar with invalid x-token", "GET", "/items/bar?token=jessica", []string{"X-Token", "invalid"}, 400, `{"detail":"X-Token header invalid"}`},
		{"items with missing x-token", "GET", "/items?token=jessica", nil, 422, missingXTok},
		{"items plumbus with missing x-token", "GET", "/items/plumbus?token=jessica", nil, 422, missingXTok},
		{"root", "GET", "/?token=jessica", nil, 200, `{"message":"Hello Bigger Applications!"}`},
		{"root with no token", "GET", "/", nil, 422, missingToken},
		// The query token of the app and the header of the router: both are reported, the
		// app's first.
		{"put without anything", "PUT", "/items/foo", nil, 422,
			`{"detail":[{"type":"missing","loc":["query","token"],"msg":"Field required","input":null},{"type":"missing","loc":["header","x-token"],"msg":"Field required","input":null}]}`},
		// The exception of get_token_header wins over the validation error of the token
		// that was collected before it.
		{"put with invalid x-token", "PUT", "/items/foo", []string{"X-Token", "invalid"}, 400, `{"detail":"X-Token header invalid"}`},
		{"put", "PUT", "/items/plumbus?token=jessica", []string{"X-Token", goodXToken}, 200, `{"item_id":"plumbus","name":"The great Plumbus"}`},
		{"put forbidden", "PUT", "/items/bar?token=jessica", []string{"X-Token", goodXToken}, 403, `{"detail":"You can only update the item: plumbus"}`},
		{"admin", "POST", "/admin/?token=jessica", []string{"X-Token", goodXToken}, 200, `{"message":"Admin getting schwifty"}`},
		{"admin with invalid x-token", "POST", "/admin/", []string{"X-Token", "invalid"}, 400, `{"detail":"X-Token header invalid"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, tc.method, tc.target, tc.hdr...)
			// The Python tests compare the parsed JSON: a Go map has no insertion order.
			if rec.StatusCode != tc.status || !sameJSON(rec.Body, tc.body) {
				t.Fatalf("= %d %q, want %d %q", rec.StatusCode, rec.Body, tc.status, tc.body)
			}
		})
	}
}

// TestPortedRoutes is the check that the porting guide runs after the last
// step: the requests that a Python test client sends to the Python app, now
// sent to the Go app in the test process.
//
//docs:start test-ported
func TestPortedRoutes(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	token := fastapitest.Header("X-Token", goodXToken)

	c.Get("/items/plumbus?token=jessica", token).
		AssertStatus(200).
		AssertJSON(`{"name":"Plumbus","item_id":"plumbus"}`)
	c.Get("/items/bar?token=jessica", token).
		AssertStatus(404).
		AssertJSON(`{"detail":"Item not found"}`)
	c.Get("/items/plumbus?token=jessica").AssertStatus(422)
	c.Get("/items/plumbus?token=jessica", fastapitest.Header("X-Token", "invalid")).
		AssertStatus(400).
		AssertJSON(`{"detail":"X-Token header invalid"}`)
}

//docs:end test-ported

func sameJSON(got []byte, want string) bool {
	var g, w any
	if json.Unmarshal(got, &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return false
	}
	a, _ := json.Marshal(g)
	b, _ := json.Marshal(w)
	return string(a) == string(b)
}
