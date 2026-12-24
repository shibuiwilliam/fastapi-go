package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

const orderBody = `{"customer":{"name":"Alice Example","email":"alice@example.com","address":{"street":"1 Main Street","city":"Springfield","zip":"12345"},"tags":["vip","newsletter"]},"items":[{"sku":"A-100","quantity":2,"price":19.99},{"sku":"B-200","quantity":1,"price":5.5},{"sku":"C-300","quantity":10,"price":0.75},{"sku":"D-400","quantity":3,"price":120.0},{"sku":"E-500","quantity":1,"price":42.42}],"note":"leave at the door"}`

// cases are the six scenarios of bench/scenarios.tsv with the response each
// must produce (the Python app answers the same; scripts/bench-compare verify
// checks that against the real FastAPI).
var cases = []struct {
	name, method, target, body string
	status                     int
	wantContains               string
}{
	{"hello", "GET", "/", "", 200, `{"message":"hello"}`},
	{"validate", "GET", "/items/42?q=foobar&limit=20", "", 200, `{"item_id":42,"q":"foobar","limit":20}`},
	{"nested", "POST", "/orders", orderBody, 201, `"item_count":17`},
	{"di", "GET", "/di?tenant=acme", "", 200, `{"tenant":"acme","repo":"repo-acme","service":"svc-repo-acme"}`},
	{"jsonl", "GET", "/jsonl", "", 200, `{"id":999,"name":"row 999","price":999.25,"tags":["a","b"]}`},
	{"static", "GET", "/static/blob.txt", "", 200, "bench static"},
}

func newTestApp(tb testing.TB) *fastapi.App {
	tb.Helper()
	dir := tb.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "blob.txt"), bytes.Repeat([]byte("bench static 0123456789\n"), 4000), 0o600); err != nil {
		tb.Fatal(err)
	}
	app := newApp(dir)
	if err := app.Build(); err != nil {
		tb.Fatal(err)
	}
	return app
}

func TestScenarios(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.wantContains) {
				t.Errorf("status %d, body %.200q; want %d containing %q", rec.Code, rec.Body.String(), tc.status, tc.wantContains)
			}
		})
	}
}

// TestInvalidRequests checks that the constraints of the validation scenarios
// are enforced (a benchmark of a handler that accepts anything would be unfair).
func TestInvalidRequests(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	for _, tc := range []struct{ name, method, target, body, wantLoc string }{
		{"item_id below ge", "GET", "/items/0?q=abc", "", `["path","item_id"]`},
		{"q too short", "GET", "/items/1?q=ab", "", `["query","q"]`},
		{"limit above le", "GET", "/items/1?q=abc&limit=101", "", `["query","limit"]`},
		{"q missing", "GET", "/items/1", "", `["query","q"]`},
		{"zip pattern", "POST", "/orders", strings.Replace(orderBody, `"12345"`, `"1234"`, 1), `["body","customer","address","zip"]`},
		{"quantity ge", "POST", "/orders", strings.Replace(orderBody, `"quantity":2`, `"quantity":0`, 1), `["body","items",0,"quantity"]`},
		{"price gt", "POST", "/orders", strings.Replace(orderBody, `"price":5.5`, `"price":0`, 1), `["body","items",1,"price"]`},
		{"no items", "POST", "/orders", `{"customer":{"name":"a","email":"a@b","address":{"street":"s","city":"c","zip":"12345"}},"items":[]}`, `["body","items"]`},
		{"tenant too long", "GET", "/di?tenant=0123456789012345678901", "", `["query","tenant"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.wantLoc) {
				t.Errorf("status %d, body %.300q; want 422 with loc %s", rec.Code, rec.Body.String(), tc.wantLoc)
			}
		})
	}
}

// discardWriter is a ResponseWriter that keeps nothing, so the benchmark
// measures the framework and not httptest.ResponseRecorder.
type discardWriter struct {
	h    http.Header
	code int
}

func (w *discardWriter) Header() http.Header         { return w.h }
func (w *discardWriter) WriteHeader(code int)        { w.code = code }
func (w *discardWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *discardWriter) Flush()                      {}

// BenchmarkScenarios drives each scenario through App.ServeHTTP in-process
// (no network, no net/http server), the allocs/op of the load comparison's
// requests. Q-05 asks for at most 10 allocs/op on hello.
//
//	go test ./bench/go -run '^$' -bench Scenarios -benchmem
func BenchmarkScenarios(b *testing.B) {
	app := newTestApp(b)
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			bodyBytes := []byte(tc.body)
			rd := bytes.NewReader(bodyBytes)
			body := io.NopCloser(rd)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
				req.ContentLength = int64(len(tc.body))
			}
			w := &discardWriter{h: http.Header{}}
			b.ReportAllocs()
			for b.Loop() {
				if tc.body != "" { // a request body can be read once: rewind it without allocating
					rd.Reset(bodyBytes)
					req.Body = body
				}
				clear(w.h)
				app.ServeHTTP(w, req)
				if w.code != 0 && w.code != tc.status {
					b.Fatalf("status %d, want %d", w.code, tc.status)
				}
			}
		})
	}
}
