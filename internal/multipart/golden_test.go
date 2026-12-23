package multipart

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"testing"
)

type goldenCase struct {
	Name        string         `json:"name"`
	ContentType string         `json:"content_type"`
	BodyB64     string         `json:"body_b64"`
	Limits      map[string]int `json:"limits"`
	Want        struct {
		Items      []any  `json:"items"`
		Error      string `json:"error"`
		ErrorOther string `json:"error_other"`
	} `json:"want"`
}

type goldenFile struct {
	Meta struct {
		PythonMultipart string `json:"python_multipart"`
		StarletteCommit string `json:"starlette_commit"`
	} `json:"meta"`
	Cases []goldenCase `json:"cases"`
}

func loadGolden(tb testing.TB) goldenFile {
	tb.Helper()
	path := "testdata/golden.json"
	if p := os.Getenv("MULTIPART_GOLDEN"); p != "" {
		path = p // e.g. a larger corpus from `gen_golden.py 20000`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(raw, &g); err != nil {
		tb.Fatal(err)
	}
	return g
}

// TestGoldenVersionsMatchPins keeps the recorded reference versions in step
// with the pinned environments: python-multipart with compat/python/uv.lock and
// the Starlette commit with the Makefile's STARLETTE_SHA (used by `make ref`).
func TestGoldenVersionsMatchPins(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if lock, err := os.ReadFile("../../compat/python/uv.lock"); err == nil {
		m := regexp.MustCompile(`(?m)^name = "python-multipart"\nversion = "([^"]+)"`).FindSubmatch(lock)
		if m == nil || string(m[1]) != g.Meta.PythonMultipart {
			t.Errorf("golden.json recorded python-multipart %s, uv.lock pins %s: regenerate with gen_golden.py", g.Meta.PythonMultipart, m)
		}
	} else {
		t.Logf("no uv.lock: %v", err)
	}
	if mk, err := os.ReadFile("../../Makefile"); err == nil {
		m := regexp.MustCompile(`(?m)^STARLETTE_SHA\s*:=\s*(\w+)`).FindSubmatch(mk)
		if m == nil || string(m[1]) != g.Meta.StarletteCommit {
			t.Errorf("golden.json recorded starlette %s, Makefile pins %s: regenerate with gen_golden.py", g.Meta.StarletteCommit, m)
		}
	} else {
		t.Logf("no Makefile: %v", err)
	}
}

// TestGolden replays the cases recorded from Starlette's formparsers running
// on python-multipart (see testdata/gen_golden.py). Every case is replayed
// with several chunk sizes: results must not depend on how the body is split.
func TestGolden(t *testing.T) {
	t.Parallel()
	cases := loadGolden(t).Cases
	if len(cases) < 600 {
		t.Fatalf("golden corpus too small: %d", len(cases))
	}
	for _, c := range cases {
		body, err := base64.StdEncoding.DecodeString(c.BodyB64)
		if err != nil {
			t.Fatal(err)
		}
		opts := []Option{WithTempDir(t.TempDir())}
		if v, ok := c.Limits["max_fields"]; ok {
			opts = append(opts, WithMaxFields(v))
		}
		if v, ok := c.Limits["max_files"]; ok {
			opts = append(opts, WithMaxFiles(v))
		}
		if v, ok := c.Limits["max_part_size"]; ok {
			opts = append(opts, WithMaxPartSize(v))
		}
		for _, chunk := range []int{0, 1, 2, 5, 31, 4096} {
			if chunk > 0 && chunk < 8 && len(body) > 8192 {
				continue // keep the run time down for the big limit cases
			}
			f, err := parseAll(t, c.ContentType, body, chunk, opts...)
			if c.Want.Error != "" {
				if err == nil {
					t.Errorf("%s (chunk %d): want error %q, got form %s", c.Name, chunk, c.Want.Error, mustJSON(t, render(t, f)))
					f.Close()
					continue
				}
				var e *Error
				if !errors.As(err, &e) || e.Message != c.Want.Error {
					t.Errorf("%s (chunk %d): error = %v, want %q", c.Name, chunk, err, c.Want.Error)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s (chunk %d): unexpected error %v", c.Name, chunk, err)
				continue
			}
			got, want := mustJSON(t, render(t, f)), mustJSON(t, c.Want.Items)
			f.Close()
			if got != want {
				t.Errorf("%s (chunk %d):\n got %s\nwant %s", c.Name, chunk, trunc(got), trunc(want))
			}
		}
	}
}

func trunc(s string) string {
	if len(s) > 600 {
		return s[:600] + "..."
	}
	return s
}
