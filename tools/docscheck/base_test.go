package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const baseMkdocs = `site_name: FastAPI Go
site_url: https://acme.github.io/fastapi-go/
repo_url: https://github.com/acme/fastapi-go
theme:
  name: material
plugins:
  - search
nav:
  - FastAPI Go: index.md
  - Learn:
    - tutorial/index.md
    - tutorial/body.md
  - Reference:
    - reference/fastapi.md
  - About:
    - about/glossary.md
`

const baseCompat = "# compat\n\n## 3. matrix\n\n### 3.1 tutorial (2 pages)\n\n| No | Page | Tasks | Status | Notes |\n|---|---|---|---|---|\n" +
	"| 1 | `tutorial/body.md` | P2-15 | Done | Matches |\n| 2 | `tutorial/index.md` | — | Done | Contents |\n\n## 4. next\n"

const baseAppendix = "# design\n\n<!-- docscheck:pages:begin -->\n" +
	"| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |\n|---|---|---|---|---|---|---|---|\n" +
	"| ST-01 | index.md | — | — | x | — | — | P14-04 |\n" +
	"| T01 | tutorial/body.md | T01 | examples/body | api.md | tags | P2-15 | P14-06 |\n" +
	"| T02 | tutorial/index.md | T02 | — | x | — | — | P14-06 |\n" +
	"| RF-02 | reference/fastapi.md | — | — | api.txt | — | — | P14-17 |\n" +
	"| AB-07 | about/glossary.md | — | — | x | — | — | P14-03 |\n" +
	"<!-- docscheck:pages:end -->\n"

const bodyGo = `package main

//docs:start item
type Item struct {
	Name string
}

//docs:end item

//docs:start main
func main() {}

//docs:end main
`

const baseScenario = `{
  "known_openapi_diffs": [{"path": "$.components.schemas.Item.properties.tags.default", "reason": "r"}],
  "requests": [
    {"name": "ok", "method": "POST", "path": "/items/", "json": {"name":"Foo"}},
    {"name": "skipped", "method": "GET", "path": "/x", "skip": "intentional difference"}
  ]
}`

const baseResponses = `[
  {"name":"ok","status":200,"headers":{"content-type":["application/json"]},"body":{"type":"json","value":{"name":"Foo"}}},
  {"name":"skipped","status":200,"headers":{},"body":{"type":"empty"}}
]`

const baseOpenAPI = `{"components":{"schemas":{"Item":{"type":"object","properties":{"tags":{"default":[]},"name":{"type":"string"}}},"Other":{"type":"string"}}}}`

const baseGlossary = `# Glossary

Words.

<!-- docscheck:glossary:begin -->
| Term | Meaning | FastAPI / Python | Avoid | Japanese |
|---|---|---|---|---|
| registration function | registers a route | decorator | decorator | 登録関数 |
| Go | the language | | golang, GoLang | Go |
<!-- docscheck:glossary:end -->
`

// baseFiles is a small repository on which every check is silent.
func baseFiles() map[string]string {
	return map[string]string{
		"go.mod":                                         "module github.com/acme/fastapi-go\n\ngo 1.25\n",
		"site/mkdocs.yml":                                baseMkdocs,
		"docs/compat.md":                                 baseCompat,
		"docs/design/public-docs.md":                     baseAppendix,
		"site/docs/en/index.md":                          "# FastAPI Go\n\nBuild typed APIs.\n",
		"site/docs/en/tutorial/index.md":                 "# Tutorial - User Guide\n\n{* @fastapi *}\n\nStart with [Request Body](body.md#run-it).\n",
		"site/docs/en/tutorial/body.md":                  "# Request Body\n\nSend JSON.\n\n## Run it { #run-it }\n\n{* examples/body/main.go region[item] hl[1] *}\n\n{* compat/testdata/golden/body/001/responses.json case[ok] *}\n\n{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Other] *}\n\n## Differences from FastAPI { #differences-from-fastapi }\n\n{* @fastapi *}\n\n* **Tags.** A field is a pointer.\n",
		"site/docs/en/reference/fastapi.md":              "# fastapi Package\n\n`fastapi.App` and `fastapi.New`.\n",
		"site/docs/en/about/glossary.md":                 baseGlossary,
		"examples/body/main.go":                          bodyGo,
		"compat/cases/body/001/scenario.json":            baseScenario,
		"compat/testdata/golden/body/001/responses.json": baseResponses,
		"compat/testdata/golden/body/001/openapi.json":   baseOpenAPI,
		"tools/facadegen/api.txt":                        "# api\n[app.go]\ncore App New\n",
		"site/docscheck/style.tsv":                       "simply\tstate the step\twarning\nin order to\tuse to\twarning\n",
	}
}

// with returns files with the changes applied; an empty content deletes the file.
func with(files map[string]string, changes map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range files {
		out[k] = v
	}
	for k, v := range changes {
		if v == "" {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range files {
		abs := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// check runs the given checks on the files and returns the findings as lines.
func check(t *testing.T, files map[string]string, release bool, only ...string) []string {
	t.Helper()
	root := writeRepo(t, files)
	fs, err := Run(Options{Root: root, Release: release, Only: only})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, f := range fs {
		lines = append(lines, f.String())
	}
	return lines
}

// expect asserts the exact findings (sorted as docscheck prints them).
func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %d findings, want %d:\n%s\nwant:\n%s", len(got), len(want), strings.Join(got, "\n"), strings.Join(want, "\n"))
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("finding %d:\n got  %s\n want %s", i, got[i], want[i])
		}
	}
}

// expectContains asserts that the findings are exactly len(want) and each
// contains the corresponding text.
func expectContains(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %d findings, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
		return
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("finding %d:\n got  %s\n want it to contain %s", i, got[i], want[i])
		}
	}
}

func TestBaseRepositoryIsClean(t *testing.T) {
	t.Parallel()
	got := check(t, baseFiles(), false)
	// The only findings of the clean repository are the examples-main region that
	// no page includes (a warning) and nothing else.
	expect(t, got, `examples/body/main.go:10: warning: [C07] examples: region "main" in examples/body/main.go is never included`)
}
