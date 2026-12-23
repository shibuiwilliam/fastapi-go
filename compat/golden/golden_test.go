package golden_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden files of this package (not the Python goldens)")

func TestCompareJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		want    string
		got     string
		ordered bool
		diffs   []string // substrings, one per expected diff, in order
	}{
		{name: "identical", want: `{"a":1,"b":[1,2]}`, got: `{"a":1,"b":[1,2]}`},
		{name: "whitespace and key order ignored", want: "{\"a\":1,\n \"b\":2}", got: `{"b":2,"a":1}`},
		{name: "int vs float spelling", want: `{"a":1.0,"b":1e2}`, got: `{"a":1,"b":100}`},
		{name: "big integers exact", want: `{"a":9007199254740993}`, got: `{"a":9007199254740992}`, diffs: []string{"$.a"}},
		{name: "missing key", want: `{"a":1,"b":2}`, got: `{"a":1}`, diffs: []string{"$.b: missing in got"}},
		{name: "extra key", want: `{"a":1}`, got: `{"a":1,"c":3}`, diffs: []string{"$.c: unexpected in got"}},
		{name: "value diff nested", want: `{"a":{"b":[1,{"c":"x"}]}}`, got: `{"a":{"b":[1,{"c":"y"}]}}`, diffs: []string{`$.a.b[1].c: want "x", got "y"`}},
		{name: "array length", want: `[1,2,3]`, got: `[1,2]`, diffs: []string{"$: array length: want 3, got 2"}},
		{name: "array order matters", want: `[1,2]`, got: `[2,1]`, diffs: []string{"$[0]", "$[1]"}},
		{name: "type mismatch", want: `{"a":null}`, got: `{"a":0}`, diffs: []string{"$.a: want null, got 0"}},
		{name: "bool vs string", want: `true`, got: `"true"`, diffs: []string{"$: want true"}},
		{name: "null scalar", want: `null`, got: `null`},
		{name: "unicode and escapes", want: `{"a":"é\n"}`, got: "{\"a\":\"é\\n\"}"},
		{name: "ordered ok", want: `{"a":1,"b":{"x":1,"y":2}}`, got: `{"a":1,"b":{"x":1,"y":2}}`, ordered: true},
		{name: "ordered top level", want: `{"a":1,"b":2}`, got: `{"b":2,"a":1}`, ordered: true,
			diffs: []string{"$: key order: want [a b], got [b a]"}},
		{name: "ordered nested", want: `{"p":{"get":{"x":1,"y":2}}}`, got: `{"p":{"get":{"y":2,"x":1}}}`, ordered: true,
			diffs: []string{"$.p.get: key order"}},
		{name: "ordered inside array", want: `[{"a":1,"b":2}]`, got: `[{"b":2,"a":1}]`, ordered: true,
			diffs: []string{"$[0]: key order"}},
		{name: "ordered reports value diff only once", want: `{"a":1,"b":2}`, got: `{"b":3,"a":1}`, ordered: true,
			diffs: []string{"$.b: want 2, got 3", "$: key order"}},
		{name: "invalid want", want: `{`, got: `{}`, diffs: []string{"want: invalid JSON"}},
		{name: "invalid got", want: `{}`, got: `{"a"`, diffs: []string{"got: invalid JSON"}},
		{name: "trailing data", want: `{}`, got: `{} {}`, diffs: []string{"got: invalid JSON"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var diffs []string
			if tt.ordered {
				diffs = golden.CompareOpenAPI([]byte(tt.want), []byte(tt.got))
			} else {
				diffs = golden.CompareJSON([]byte(tt.want), []byte(tt.got))
			}
			if len(diffs) != len(tt.diffs) {
				t.Fatalf("diffs = %q, want %d diff(s) matching %q", diffs, len(tt.diffs), tt.diffs)
			}
			for i, sub := range tt.diffs {
				if !strings.Contains(diffs[i], sub) {
					t.Errorf("diff[%d] = %q, want substring %q", i, diffs[i], sub)
				}
			}
		})
	}
}

func TestNormalizeHeaders(t *testing.T) {
	t.Parallel()
	in := http.Header{
		"Content-Type":   {"application/json"},
		"Content-Length": {"25"},
		"Date":           {"Tue, 01 Jan 2030 00:00:00 GMT"},
		"Server":         {"uvicorn"},
		"Set-Cookie":     {"a=1", "b=2"},
		"X-Custom":       {"v"},
	}
	got := golden.NormalizeHeaders(in, "x-custom")
	want := map[string][]string{
		"content-type":   {"application/json"},
		"content-length": {"25"},
		"set-cookie":     {"a=1", "b=2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NormalizeHeaders = %v, want %v", got, want)
	}
}

func jsonEntry(status int, headers map[string][]string, body string) golden.Entry {
	return golden.Entry{Name: "x", Status: status, Headers: headers,
		Body: golden.Body{Type: golden.BodyJSON, Value: json.RawMessage(body)}}
}

func TestCompareEntry(t *testing.T) {
	t.Parallel()
	ct := map[string][]string{"content-type": {"application/json"}}
	ctText := map[string][]string{"content-type": {"text/plain; charset=utf-8"}}
	tests := []struct {
		name  string
		want  golden.Entry
		got   golden.Entry
		diffs []string
	}{
		{name: "equal", want: jsonEntry(200, ct, `{"a":1}`), got: jsonEntry(200, ct, `{ "a": 1.0 }`)},
		{name: "status", want: jsonEntry(200, ct, `{}`), got: jsonEntry(404, ct, `{}`), diffs: []string{"status: want 200, got 404"}},
		{name: "header value", want: jsonEntry(200, ct, `{}`),
			got:   jsonEntry(200, map[string][]string{"content-type": {"text/html"}}, `{}`),
			diffs: []string{`header "content-type"`}},
		{name: "missing header", want: jsonEntry(200, ct, `{}`), got: jsonEntry(200, nil, `{}`),
			diffs: []string{`header "content-type": want`}},
		{name: "extra header", want: jsonEntry(200, nil, `{}`), got: jsonEntry(200, ct, `{}`),
			diffs: []string{`header "content-type": unexpected`}},
		{name: "json body path", want: jsonEntry(422, ct, `{"detail":[{"type":"missing"}]}`),
			got:   jsonEntry(422, ct, `{"detail":[{"type":"x"}]}`),
			diffs: []string{"body.detail[0].type"}},
		{name: "text equal",
			want: golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"hi"`)}},
			got:  golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"hi"`)}}},
		{name: "text equal with different JSON escaping",
			want: golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"<b>&"`)}},
			got:  golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"\u003cb\u003e\u0026"`)}}},
		{name: "text differs",
			want:  golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"hi"`)}},
			got:   golden.Entry{Status: 200, Headers: ctText, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"ho"`)}},
			diffs: []string{"body: text differs"}},
		{name: "body type differs",
			want:  jsonEntry(200, nil, `{}`),
			got:   golden.Entry{Status: 200, Body: golden.Body{Type: golden.BodyEmpty}},
			diffs: []string{`body: want type "json", got "empty"`}},
		{name: "json body key order", want: jsonEntry(200, ct, `{"a":1,"b":2}`), got: jsonEntry(200, ct, `{"b":2,"a":1}`),
			diffs: []string{"body: key order: want [a b], got [b a]"}},
		{name: "multiple diffs aggregate", want: jsonEntry(200, ct, `{"a":1}`), got: jsonEntry(500, ct, `{"a":2}`),
			diffs: []string{"status", "body.a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			diffs := golden.CompareEntry(tt.want, tt.got)
			if len(diffs) != len(tt.diffs) {
				t.Fatalf("diffs = %q, want %d matching %q", diffs, len(tt.diffs), tt.diffs)
			}
			for i, sub := range tt.diffs {
				if !strings.Contains(diffs[i], sub) {
					t.Errorf("diff[%d] = %q, want substring %q", i, diffs[i], sub)
				}
			}
		})
	}
}

// pseudoApp is a stand-in for a Go application: it answers like FastAPI's
// first-steps app and serves its OpenAPI document.
func pseudoApp(openapi string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Server", "go")
		_, _ = w.Write([]byte(`{"message":"Hello World"}`))
	})
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openapi))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"Not Found"}`))
	})
	return mux
}

const pseudoOpenAPI = `{"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},"paths":{}}`

func writeCase(t *testing.T, openapi string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "cases", "pseudo")
	gdir := filepath.Join(root, "testdata", "golden", "pseudo")
	for _, d := range []string{dir, gdir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(dir, "scenario.json"): `{"description":"d","requests":[
			{"name":"root","method":"GET","path":"/"},
			{"name":"missing","method":"GET","path":"/nope","headers":{"X-Test":"1"}}]}`,
		filepath.Join(gdir, "responses.json"): `[
			{"name":"root","status":200,"headers":{"content-length":["25"],"content-type":["application/json"]},
			 "body":{"type":"json","value":{"message":"Hello World"}}},
			{"name":"missing","status":404,"headers":{"content-length":["22"],"content-type":["application/json"]},
			 "body":{"type":"json","value":{"detail":"Not Found"}}}]`,
		filepath.Join(gdir, "openapi.json"): openapi,
	}
	for p, c := range files {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadCaseAndCases(t *testing.T) {
	t.Parallel()
	root := writeCase(t, pseudoOpenAPI)
	names, err := golden.Cases(root)
	if err != nil || !reflect.DeepEqual(names, []string{"pseudo"}) {
		t.Fatalf("Cases = %v, %v", names, err)
	}
	c, err := golden.LoadCase(root, "pseudo")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Scenario.Requests) != 2 || len(c.Entries) != 2 || c.Entries[1].Status != 404 {
		t.Errorf("unexpected case: %+v", c)
	}
	if h := c.Scenario.Requests[1].Headers["X-Test"]; len(h) != 1 || h[0] != "1" {
		t.Errorf("request headers not loaded: %+v", c.Scenario.Requests[1])
	}
}

func TestLoadCaseErrors(t *testing.T) {
	t.Parallel()
	root := writeCase(t, pseudoOpenAPI)
	if _, err := golden.LoadCase(root, "absent"); err == nil {
		t.Error("LoadCase(absent) = nil error")
	}
	// Golden out of sync with the scenario (a request was added but golden not regenerated).
	p := filepath.Join(root, "cases", "pseudo", "scenario.json")
	if err := os.WriteFile(p, []byte(`{"requests":[{"name":"root","method":"GET","path":"/"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := golden.LoadCase(root, "pseudo"); err == nil || !strings.Contains(err.Error(), "regenerate") {
		t.Errorf("LoadCase with stale golden: err = %v, want mention of regenerate", err)
	}
}

func TestDoAndCheck(t *testing.T) {
	t.Parallel()
	root := writeCase(t, pseudoOpenAPI)
	c, err := golden.LoadCase(root, "pseudo")
	if err != nil {
		t.Fatal(err)
	}
	// Server header is volatile and dropped; content-length is computed by the recorder.
	if diffs := golden.Check(c, pseudoApp(pseudoOpenAPI)); len(diffs) != 0 {
		t.Errorf("Check on matching app: %q", diffs)
	}

	reordered := `{"info":{"title":"FastAPI","version":"0.1.0"},"openapi":"3.1.0","paths":{}}`
	diffs := golden.Check(c, pseudoApp(reordered))
	if len(diffs) != 1 || !strings.Contains(diffs[0], "openapi.json") || !strings.Contains(diffs[0], "key order") {
		t.Errorf("Check on reordered OpenAPI: %q", diffs)
	}

	diffs = golden.Check(c, http.NotFoundHandler())
	if len(diffs) == 0 {
		t.Error("Check on wrong app reported no diffs")
	}
	for _, d := range diffs {
		if !strings.HasPrefix(d, "root:") && !strings.HasPrefix(d, "missing:") && !strings.HasPrefix(d, "openapi.json:") {
			t.Errorf("diff %q is not prefixed by request name", d)
		}
	}
}

func TestDoCapturesBodyKinds(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/text":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("héllo"))
		case "/bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte{0xff, 0xfe})
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/echo":
			b := make([]byte, 64)
			n, _ := r.Body.Read(b)
			w.Header().Set("Content-Type", "application/vnd.api+json")
			w.Header().Set("X-Seen-Ct", r.Header.Get("Content-Type"))
			_, _ = w.Write(b[:n])
		}
	})
	tests := []struct {
		req  golden.Request
		kind string
	}{
		{golden.Request{Method: "GET", Path: "/text"}, golden.BodyText},
		{golden.Request{Method: "GET", Path: "/bin"}, golden.BodyBase64},
		{golden.Request{Method: "DELETE", Path: "/empty"}, golden.BodyEmpty},
		{golden.Request{Method: "POST", Path: "/echo?x=1", JSON: json.RawMessage(`{"a":1}`)}, golden.BodyJSON},
	}
	for _, tt := range tests {
		e, err := golden.Do(h, tt.req)
		if err != nil {
			t.Fatal(err)
		}
		if e.Body.Type != tt.kind {
			t.Errorf("%s %s: body type = %q, want %q", tt.req.Method, tt.req.Path, e.Body.Type, tt.kind)
		}
		if tt.kind == golden.BodyJSON {
			if string(e.Body.Value) != `{"a":1}` {
				t.Errorf("echo body = %s", e.Body.Value)
			}
			if got := e.Headers["x-seen-ct"]; !reflect.DeepEqual(got, []string{"application/json"}) {
				t.Errorf("JSON request Content-Type = %v", got)
			}
		}
	}
}

func TestDiffMessagesGolden(t *testing.T) {
	// Pins the human-readable diff format; run with -update to rewrite.
	diffs := golden.CompareOpenAPI(
		[]byte(`{"openapi":"3.1.0","info":{"title":"A","version":"1"},"paths":{"/":{"get":{"summary":"Root","operationId":"root__get"}}},"components":{}}`),
		[]byte(`{"info":{"title":"B","version":"1"},"openapi":"3.1.0","paths":{"/":{"get":{"operationId":"root__get","summary":"Root","tags":["x"]}}},"components":{}}`),
	)
	got := strings.Join(diffs, "\n") + "\n"
	path := filepath.Join("testdata", "diff_messages.golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if string(want) != got {
		t.Errorf("diff messages changed:\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHeaderValueJSON(t *testing.T) {
	t.Parallel()
	var req golden.Request
	if err := json.Unmarshal([]byte(`{"name":"n","method":"GET","path":"/","headers":{"A":"1","X-Tag":["a","b"]}}`), &req); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(req.Headers["A"], golden.HeaderValue{"1"}) || !reflect.DeepEqual(req.Headers["X-Tag"], golden.HeaderValue{"a", "b"}) {
		t.Errorf("headers = %v", req.Headers)
	}
	b, err := json.Marshal(req.Headers)
	if err != nil || string(b) != `{"A":"1","X-Tag":["a","b"]}` {
		t.Errorf("Marshal = %s, %v", b, err)
	}
	if err := json.Unmarshal([]byte(`{"headers":{"A":1}}`), &req); err == nil {
		t.Error("a number is not a header value")
	}
}

func TestDoSendsTestClientHeadersAndRepeatedHeaders(t *testing.T) {
	t.Parallel()
	var got http.Header
	var host, remote string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, host, remote = r.Header.Clone(), r.Host, r.RemoteAddr
	})
	_, err := golden.Do(h, golden.Request{Method: "GET", Path: "/", Headers: map[string]golden.HeaderValue{
		"X-Tag": {"a", "b"}, "User-Agent": {"mine"}, "Host": {"example.org"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["X-Tag"], []string{"a", "b"}) || got.Get("User-Agent") != "mine" ||
		got.Get("Accept") != "*/*" || got.Get("Accept-Encoding") != "gzip, deflate" || got.Get("Connection") != "keep-alive" {
		t.Errorf("headers = %v", got)
	}
	if host != "example.org" || remote != "testclient:50000" {
		t.Errorf("host = %q, remote = %q", host, remote)
	}
}

func TestCheckSkipUnorderedKnownDiffs(t *testing.T) {
	t.Parallel()
	root := writeCase(t, `{"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},"paths":{"/":{"get":{"summary":"A"}}}}`)
	c, err := golden.LoadCase(root, "pseudo")
	if err != nil {
		t.Fatal(err)
	}
	app := pseudoApp(`{"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},"paths":{"/":{"get":{"summary":"B"}}}}`)
	if diffs := golden.Check(c, app); len(diffs) != 1 || !strings.Contains(diffs[0], "$.paths./.get.summary") {
		t.Fatalf("diffs = %q", diffs)
	}
	// A known difference is the exact path of the leaf, not a prefix.
	c.Scenario.KnownOpenAPIDiffs = []golden.KnownDiff{{Path: "$.paths./.get", Reason: "a prefix is not a match"}}
	if diffs := golden.Check(c, app); len(diffs) != 2 {
		t.Errorf("a prefix of the path must not match: %q", diffs)
	}
	c.Scenario.KnownOpenAPIDiffs = []golden.KnownDiff{{Path: "$.paths./.get.summary", Reason: "test"}}
	if diffs := golden.Check(c, app); len(diffs) != 0 {
		t.Errorf("a known difference is still reported: %q", diffs)
	}
	// A known difference that does not occur any more is an error.
	if diffs := golden.Check(c, pseudoApp(`{"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},"paths":{"/":{"get":{"summary":"A"}}}}`)); len(diffs) != 1 || !strings.Contains(diffs[0], "no longer occurs") {
		t.Errorf("a stale known difference: %q", diffs)
	}

	// A request marked skip is not replayed; one marked unordered ignores key order.
	root = writeCase(t, pseudoOpenAPI)
	c, _ = golden.LoadCase(root, "pseudo")
	c.Entries[0].Body.Value = json.RawMessage(`{"a":1,"b":2}`)
	c.Entries[0].Headers["content-length"] = []string{"13"}
	reordered := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"b":2,"a":1}`))
			return
		}
		pseudoApp(pseudoOpenAPI).ServeHTTP(w, r)
	})
	if diffs := golden.Check(c, reordered); len(diffs) != 1 || !strings.Contains(diffs[0], "key order") {
		t.Fatalf("diffs = %q", diffs)
	}
	c.Scenario.Requests[0].Unordered = true
	if diffs := golden.Check(c, reordered); len(diffs) != 0 {
		t.Errorf("unordered: %q", diffs)
	}
	c.Scenario.Requests[0].Unordered = false
	c.Scenario.Requests[0].UnorderedPaths = []string{"$"}
	if diffs := golden.Check(c, reordered); len(diffs) != 0 {
		t.Errorf("unordered_paths $: %q", diffs)
	}
	c.Scenario.Requests[0].UnorderedPaths = []string{"$.a"}
	if diffs := golden.Check(c, reordered); len(diffs) != 1 {
		t.Errorf("unordered_paths elsewhere must not hide the order: %q", diffs)
	}
	c.Scenario.Requests[0].UnorderedPaths = nil
	c.Scenario.Requests[0].Unordered = false
	c.Scenario.Requests[0].Skip = "known"
	if diffs := golden.Check(c, http.NotFoundHandler()); len(diffs) == 0 || strings.HasPrefix(diffs[0], "root:") {
		t.Errorf("a skipped request was compared: %q", diffs)
	}
}

func TestNestedCases(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, d := range []string{"cases/page/001", "cases/page/002", "cases/plain"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, d, "scenario.json"), []byte(`{"requests":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names, err := golden.Cases(root)
	if err != nil || !reflect.DeepEqual(names, []string{"page/001", "page/002", "plain"}) {
		t.Errorf("Cases = %v, %v", names, err)
	}
}

func TestRunPage(t *testing.T) {
	t.Parallel()
	root := writeCase(t, pseudoOpenAPI)
	for _, d := range []string{"cases", filepath.Join("testdata", "golden")} {
		if err := os.MkdirAll(filepath.Join(root, d, "page"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, v := range []string{"001", "002"} {
			// 001 is replayed, 002 is blocked; both need a case.
			if err := copyDir(filepath.Join(root, d, "pseudo"), filepath.Join(root, d, "page", v)); err != nil {
				t.Fatal(err)
			}
		}
	}
	apps := map[string]func() http.Handler{"001": func() http.Handler { return pseudoApp(pseudoOpenAPI) }}
	golden.RunPage(t, root, "page", apps, map[string]string{"002": "not ported"})
}

func copyDir(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	ents, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func TestCompareOrderedExcept(t *testing.T) {
	t.Parallel()
	want := `{"detail":[{"type":"missing","input":{"a":1,"b":2}},{"type":"x","input":{"c":1,"d":2}}]}`
	tests := []struct {
		name  string
		got   string
		paths []string
		diffs int
	}{
		{name: "same", got: want, diffs: 0},
		{name: "input reordered, not excused", got: `{"detail":[{"type":"missing","input":{"b":2,"a":1}},{"type":"x","input":{"c":1,"d":2}}]}`, diffs: 1},
		{name: "input reordered, excused", got: `{"detail":[{"type":"missing","input":{"b":2,"a":1}},{"type":"x","input":{"d":2,"c":1}}]}`, paths: []string{"$.detail[*].input"}, diffs: 0},
		{name: "error object order is still compared", got: `{"detail":[{"input":{"a":1,"b":2},"type":"missing"},{"type":"x","input":{"c":1,"d":2}}]}`, paths: []string{"$.detail[*].input"}, diffs: 1},
		{name: "below the path", got: `{"detail":[{"type":"missing","input":{"a":1,"b":2}},{"type":"x","input":{"c":1,"d":2}}]}`, paths: []string{"$.detail"}, diffs: 0},
		{name: "values are compared", got: `{"detail":[{"type":"missing","input":{"b":3,"a":1}},{"type":"x","input":{"c":1,"d":2}}]}`, paths: []string{"$.detail[*].input"}, diffs: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diffs := golden.CompareOrderedExcept([]byte(want), []byte(tt.got), tt.paths); len(diffs) != tt.diffs {
				t.Errorf("diffs = %q, want %d", diffs, tt.diffs)
			}
		})
	}
}

func TestBodyParts(t *testing.T) {
	t.Parallel()
	var req golden.Request
	doc := `{"name":"n","method":"POST","path":"/","body_parts":[{"text":"a\r\n"},{"base64":"/wA="},{"repeat":{"text":"xy","count":3}}]}`
	if err := json.Unmarshal([]byte(doc), &req); err != nil {
		t.Fatal(err)
	}
	b, err := golden.BodyBytes(req.BodyParts)
	if err != nil || string(b) != "a\r\n\xff\x00xyxyxy" {
		t.Errorf("BodyBytes = %q, %v", b, err)
	}
	for _, bad := range []string{`[{}]`, `[{"text":"a","base64":"AA=="}]`, `[{"base64":"!!"}]`} {
		var parts []golden.BodyPart
		if err := json.Unmarshal([]byte(bad), &parts); err != nil {
			t.Fatal(err)
		}
		if _, err := golden.BodyBytes(parts); err == nil {
			t.Errorf("BodyBytes(%s) = nil error", bad)
		}
	}
	var got []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = io.ReadAll(r.Body) })
	if _, err := golden.Do(h, req); err != nil {
		t.Fatal(err)
	}
	if string(got) != "a\r\n\xff\x00xyxyxy" {
		t.Errorf("the request body = %q", got)
	}
}

func TestCheckComparesOpenAPIBytes(t *testing.T) {
	t.Parallel()
	root := writeCase(t, pseudoOpenAPI)
	sum := sha256.Sum256([]byte(pseudoOpenAPI))
	sha := filepath.Join(root, "testdata", "golden", "pseudo", "openapi.sha256")
	if err := os.WriteFile(sha, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := golden.LoadCase(root, "pseudo")
	if err != nil {
		t.Fatal(err)
	}
	if c.OpenAPIWireSHA256 == "" {
		t.Fatal("openapi.sha256 not loaded")
	}
	if diffs := golden.Check(c, pseudoApp(pseudoOpenAPI)); len(diffs) != 0 {
		t.Errorf("identical bytes: %q", diffs)
	}
	// The same document as JSON, written with spaces: equal for the JSON
	// comparison, different bytes.
	spaced := `{"openapi": "3.1.0", "info": {"title": "FastAPI", "version": "0.1.0"}, "paths": {}}`
	diffs := golden.Check(c, pseudoApp(spaced))
	if len(diffs) != 1 || !strings.Contains(diffs[0], "the bytes differ") {
		t.Errorf("spaced: %q", diffs)
	}
}

func TestHTTPXTargetRemovesDotSegments(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/a/b":                      "/a/b",
		"/a/./b":                    "/a/b",
		"/a/../b":                   "/b",
		"/static/../static/x.txt":   "/static/x.txt",
		"/a/%2e%2e/b":               "/b",
		"/a/%2E/b":                  "/a/b",
		"/../a":                     "/a",
		"/a/b/..":                   "/a/",
		"/a//b":                     "/a//b",
		"/a/../b?x=../y":            "/b?x=../y",
		"/a/b/":                     "/a/b/",
		"https://example.com/a/../": "https://example.com/a/../",
	} {
		if got := golden.HTTPXTarget(in); got != want {
			t.Errorf("HTTPXTarget(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckVolatileHeadersAndGzip(t *testing.T) {
	t.Parallel()
	body := "hello hello hello"
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(body))
	_ = zw.Close()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Process-Time", "0.123")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz.Bytes())
	})
	got, err := golden.Do(h, golden.Request{Method: "GET", Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	// the gzip body is recorded decompressed, as httpx hands it over
	if got.Body.Type != golden.BodyText || string(got.Body.Value) != `"hello hello hello"` {
		t.Errorf("body = %s %s", got.Body.Type, got.Body.Value)
	}

	c := &golden.Case{
		Scenario: golden.Scenario{VolatileHeaders: []string{"X-Process-Time"}, Requests: []golden.Request{{Name: "r", Method: "GET", Path: "/"}}},
		Entries: []golden.Entry{{Name: "r", Status: 200, Headers: map[string][]string{
			"x-process-time":   {"<volatile>"},
			"content-type":     {"text/plain; charset=utf-8"},
			"content-encoding": {"gzip"},
			"content-length":   {strconv.Itoa(len(gz.Bytes()))},
		}, Body: golden.Body{Type: golden.BodyText, Value: json.RawMessage(`"hello hello hello"`)}}},
		OpenAPI: []byte(pseudoOpenAPI),
	}
	diffs := golden.Check(c, h)
	for _, d := range diffs {
		if !strings.HasPrefix(d, "openapi.json") {
			t.Errorf("unexpected diff %q", d)
		}
	}
	// without the header the volatile value is a difference only if the header is missing
	c.Scenario.VolatileHeaders = nil
	found := false
	for _, d := range golden.Check(c, h) {
		found = found || strings.Contains(d, "x-process-time")
	}
	if !found {
		t.Error("the volatile header would be compared by value without the scenario's list")
	}
}
