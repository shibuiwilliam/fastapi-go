package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseScenarios(t *testing.T) {
	t.Parallel()
	in := "# comment\n\nhello\tbench\tGET\t/\t-\t200\nnested\tbench\tPOST\t/orders\t{\"a\":1}\t201\n"
	got, err := parseScenarios(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Body != "" || got[1].Body != `{"a":1}` || got[1].Status != 201 || got[1].Method != "POST" {
		t.Errorf("got %+v", got)
	}
	for _, bad := range []string{"a\tb\tc\n", "a\tb\tGET\t/\t-\tx\n"} {
		if _, err := parseScenarios(strings.NewReader(bad)); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

// TestRepositoryScenarios keeps bench/scenarios.tsv parseable: scripts/bench-compare
// and this tool read the same file.
func TestRepositoryScenarios(t *testing.T) {
	t.Parallel()
	f, err := os.Open("../../../bench/scenarios.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scs, err := parseScenarios(f)
	if err != nil {
		t.Fatal(err)
	}
	bench := map[string]bool{}
	for _, sc := range scs {
		if sc.Kind == "bench" {
			bench[sc.Name] = true
		} else if sc.Kind != "check" {
			t.Errorf("%s: kind %q", sc.Name, sc.Kind)
		}
	}
	for _, want := range []string{"hello", "validate", "nested", "di", "jsonl", "static"} {
		if !bench[want] {
			t.Errorf("scenario %q is missing", want)
		}
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	sc := scenario{Name: "x", Status: 200}
	js := func(body string) response {
		return response{Status: 200, ContentType: "application/json", Body: []byte(body)}
	}
	jl := func(body string) response {
		return response{Status: 200, ContentType: "application/jsonl", Body: []byte(body)}
	}
	tests := []struct {
		name         string
		a, b         response
		wantProblems int
		wantNotes    int
	}{
		{"identical", js(`{"a":1}`), js(`{"a":1}`), 0, 0},
		{"key order and spacing", js(`{"a":1,"b":2}`), js(`{ "b": 2, "a": 1 }`), 0, 1},
		{"1 versus 1.0", js(`{"a":1}`), js(`{"a":1.0}`), 0, 1},
		{"value differs", js(`{"a":1}`), js(`{"a":2}`), 1, 0},
		{"extra key", js(`{"a":1}`), js(`{"a":1,"b":null}`), 1, 0},
		{"array order", js(`[1,2]`), js(`[2,1]`), 1, 0},
		{"invalid json", js(`{`), js(`{`), 0, 0}, // identical bytes are equal whatever they are
		{"invalid json differs", js(`{`), js(`{}`), 1, 0},
		{"status differs", response{Status: 500, ContentType: "application/json", Body: []byte(`{}`)}, js(`{}`), 1, 0},
		{"content type differs", js(`{}`), response{Status: 200, ContentType: "text/plain", Body: []byte(`{}`)}, 1, 0},
		{"jsonl same", jl("{\"a\":1}\n{\"a\":2}\n"), jl("{\"a\": 1}\n{\"a\": 2}\n"), 0, 1},
		{"jsonl line differs", jl("{\"a\":1}\n{\"a\":2}\n"), jl("{\"a\":1}\n{\"a\":3}\n"), 1, 0},
		{"jsonl count differs", jl("{\"a\":1}\n"), jl("{\"a\":1}\n{\"a\":1}\n"), 1, 0},
		{"bytes same", response{Status: 200, ContentType: "text/plain", Body: []byte("abc")}, response{Status: 200, ContentType: "text/plain", Body: []byte("abc")}, 0, 0},
		{"bytes differ", response{Status: 200, ContentType: "text/plain", Body: []byte("abc")}, response{Status: 200, ContentType: "text/plain", Body: []byte("abd")}, 1, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := compare(sc, tc.a, tc.b)
			if len(o.Problems) != tc.wantProblems || len(o.Notes) != tc.wantNotes {
				t.Errorf("problems=%v notes=%v, want %d and %d", o.Problems, o.Notes, tc.wantProblems, tc.wantNotes)
			}
		})
	}
}

func TestFetch(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		w.WriteHeader(201)
		_, _ = w.Write([]byte(r.Method + " " + r.URL.RequestURI()))
	}))
	defer srv.Close()
	c := &http.Client{Timeout: 5 * time.Second}
	got, err := fetch(c, srv.URL+"/", scenario{Method: "POST", Path: "/x?y=1", Body: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != 201 || got.ContentType != "text/plain" || got.Charset != "utf-8" || string(got.Body) != "POST /x?y=1" {
		t.Errorf("got %+v", got)
	}
}
