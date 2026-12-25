package docsfmt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkRepo writes files (slash paths) under a temporary directory.
func mkRepo(t *testing.T, files map[string]string) *Repo {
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
	return NewRepo(root)
}

const bodyMain = `package main

//docs:start imports
import "fmt"

//docs:end imports

//docs:start item
type Item struct {
	Name string
}

//docs:end item

func main() { fmt.Println() }
`

const scenarioJSON = `{
  "known_openapi_diffs": [{"path": "$.components.schemas.Item.properties.tags.default", "reason": "r"}],
  "requests": [
    {"name": "only-required", "method": "POST", "path": "/items/", "json": {"name":"Foo","price":50.5}},
    {"name": "skipped", "method": "GET", "path": "/x", "skip": "intentional"},
    {"name": "form", "method": "POST", "path": "/f", "headers": {"content-type": "application/x-www-form-urlencoded"}, "text": "a=b&c=d"},
    {"name": "upload", "method": "POST", "path": "/u", "body_parts": [{"text": "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhi\r\n--b\r\nContent-Disposition: form-data; name=\"note\"\r\n\r\nx\r\n--b--\r\n"}]}
  ]
}`

const responsesJSON = `[
  {"name":"only-required","status":200,"headers":{"content-length":["57"],"content-type":["application/json"]},"body":{"type":"json","value":{"name":"Foo","price":50.0,"tax":null}}},
  {"name":"skipped","status":200,"headers":{},"body":{"type":"empty"}},
  {"name":"form","status":422,"headers":{"content-type":["application/json"],"allow":["GET","POST"]},"body":{"type":"text","value":"plain\n"}},
  {"name":"upload","status":200,"headers":{},"body":{"type":"base64","value":"aGVsbG8="}}
]`

const openapiJSON = `{"components":{"schemas":{"Item":{"type":"object","properties":{"tags":{"default":[]},"name":{"type":"string"}}},"Other":{"type":"string"}}}}`

const compatMD = "# compat\n\n## 3. matrix\n\n### 3.1 tutorial (2 pages)\n\n| No | Page | Tasks | Status | Notes |\n|---|---|---|---|---|\n" +
	"| 1 | `tutorial/body.md` | P2-15 | Done | note |\n| 2 | `tutorial/index.md` | — | Not started | |\n\n### 3.2 advanced (1 page)\n\n| No | Page | Tasks | Status | Notes |\n|---|---|---|---|---|\n| 1 | `advanced/odd.md` | — | Mystery | |\n\n## 4. next\n"

func fixtureRepo(t *testing.T) *Repo {
	return mkRepo(t, map[string]string{
		"examples/body/main.go":                          bodyMain,
		"compat/cases/body/001/scenario.json":            scenarioJSON,
		"compat/testdata/golden/body/001/responses.json": responsesJSON,
		"compat/testdata/golden/body/001/openapi.json":   openapiJSON,
		"site/snippets/en/note.md":                       "A note.\n\n{* examples/body/main.go region[item] *}\n",
		"site/snippets/ja/only-ja.md":                    "ja\n",
		"site/snippets/en/nested.md":                     "{* snippets/note.md *}\n",
		"docs/benchmarks.md":                             "# b\n<!--docs:start results-->\n| a | b |\n|---|---|\n<!--docs:end results-->\n",
		"docs/compat.md":                                 compatMD,
	})
}

func expand(t *testing.T, r *Repo, page, line string) (*Expansion, error) {
	t.Helper()
	d, err := ParseDirective(line)
	if err != nil || d == nil {
		t.Fatalf("directive %q: %v", line, err)
	}
	env := &Env{Repo: r, Lang: "en", Page: page, Strings: DefaultStrings()}
	return env.Expand(d)
}

func TestExpandCode(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "tutorial/body.md", `{* examples/body/main.go region[imports,item] hl[2,4] title["main.go"] *}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "```go title=\"main.go\" hl_lines=\"3 5\"\nimport \"fmt\"\n// ...\ntype Item struct {\n\tName string\n}\n```"
	if x.Markdown != want {
		t.Errorf("markdown:\n%s\nwant\n%s", x.Markdown, want)
	}
	if x.ExampleDir != "examples/body" || len(x.Regions) != 2 || x.Lines != 5 {
		t.Errorf("expansion = %+v", x)
	}
}

func TestExpandCodeIndentAndFull(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `    {* examples/body/main.go region[item] full[true] lang[text] *}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(x.Markdown, "    ```text\n    type Item struct {") {
		t.Errorf("indent/lang:\n%s", x.Markdown)
	}
	if !strings.Contains(x.Markdown, "    /// details | Full file\n") || strings.Contains(x.Markdown, "docs:start") {
		t.Errorf("full file block:\n%s", x.Markdown)
	}
}

func TestExpandCodeWholeFile(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `{* examples/body/main.go *}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(x.Markdown, "docs:") || !strings.Contains(x.Markdown, "func main()") {
		t.Errorf("whole file:\n%s", x.Markdown)
	}
}

func TestExpandCodeErrors(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	cases := []struct{ line, want string }{
		{`{* examples/body/main.go region[tutorial9] *}`, `include: region "tutorial9" not defined in examples/body/main.go (defined: imports, item)`},
		{`{* examples/body/main.go region[item] hl[12] *}`, `include: hl[12] is outside the snippet (3 lines)`},
		{`{* examples/body/nope.go *}`, `include: examples/body/nope.go does not exist`},
		{`{* ../secret.txt *}`, `include: path must be under examples/`},
		{`{* /etc/passwd *}`, `include: path must be under examples/`},
		{`{* docs/design/api.md *}`, `include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md`},
		{`{* examples/body/../x.go *}`, `include: path must be under`},
		{`{* examples/body/main.go case[x] *}`, `include: option case[...] is not valid for examples/body/main.go`},
		{`{* examples/body/main.go region[item] full[no] *}`, `include: full[no]: only full[true] is defined`},
		{`{* @bogus *}`, `include: unknown built-in "@bogus"`},
		{`{* examples/body/main.go region[item] lang[go lang] *}`, `include: lang[go lang] is not a language name`},
	}
	for _, c := range cases {
		_, err := expand(t, r, "p.md", c.line)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s\nerr = %v\nwant it to contain %q", c.line, err, c.want)
		}
	}
}

func TestExpandGoldenResponses(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `{* compat/testdata/golden/body/001/responses.json case[only-required] *}`)
	if err != nil {
		t.Fatal(err)
	}
	wantReq := "```http title=\"Request\"\nPOST /items/\ncontent-type: application/json\n\n{\"name\":\"Foo\",\"price\":50.5}\n```"
	wantResp := "```http title=\"Response\"\nHTTP/1.1 200 OK\ncontent-type: application/json\n\n{\n    \"name\": \"Foo\",\n    \"price\": 50.0,\n    \"tax\": null\n}\n```"
	if x.Markdown != wantReq+"\n\n"+wantResp {
		t.Errorf("markdown:\n%s", x.Markdown)
	}
	if !x.Golden || len(x.Files) != 2 || x.Files[1] != "compat/cases/body/001/scenario.json" {
		t.Errorf("files = %v", x.Files)
	}
}

func TestExpandGoldenShowAndHeaders(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `{* compat/testdata/golden/body/001/responses.json case[form] show[response] headers[*] *}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "```http title=\"Response\"\nHTTP/1.1 422 Unprocessable Entity\ncontent-type: application/json\nallow: GET\nallow: POST\n\nplain\n```"
	if x.Markdown != want {
		t.Errorf("markdown:\n%s\nwant\n%s", x.Markdown, want)
	}
	x, err = expand(t, r, "p.md", `{* compat/testdata/golden/body/001/responses.json case[form] show[request] *}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "```http title=\"Request\"\nPOST /f\ncontent-type: application/x-www-form-urlencoded\n\na=b&c=d\n```"; x.Markdown != want {
		t.Errorf("form request:\n%s", x.Markdown)
	}
	x, _ = expand(t, r, "p.md", `{* compat/testdata/golden/body/001/responses.json case[upload] *}`)
	if !strings.Contains(x.Markdown, "file (file: a.txt)\nnote") || !strings.Contains(x.Markdown, "(binary body, 5 bytes)") {
		t.Errorf("upload:\n%s", x.Markdown)
	}
}

func TestExpandGoldenErrors(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	cases := []struct{ line, want string }{
		{`{* compat/testdata/golden/body/001/responses.json case[only-requird] *}`, `golden: case "only-requird" not found in compat/testdata/golden/body/001/responses.json (did you mean "only-required"?)`},
		{`{* compat/testdata/golden/body/001/responses.json case[skipped] *}`, `golden: case "skipped" is skipped in compat/cases/body/001/scenario.json (intentional); its golden is not what FastAPI Go returns`},
		{`{* compat/testdata/golden/body/001/responses.json *}`, `golden: compat/testdata/golden/body/001/responses.json needs case[name]`},
		{`{* compat/testdata/golden/body/001/responses.json case[form] show[both] *}`, `golden: show[both]`},
		{`{* compat/testdata/golden/body/001/openapi.json *}`, `golden: compat/testdata/golden/body/001/openapi.json needs path[`},
		{`{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Nope] *}`, `golden: path $.components.schemas.Nope: `},
		{`{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}`, `golden: $.components.schemas.Item overlaps a known OpenAPI difference ($.components.schemas.Item.properties.tags.default)`},
		{`{* compat/testdata/golden/missing/001/responses.json case[a] *}`, `include: compat/testdata/golden/missing/001/responses.json does not exist`},
		{`{* compat/testdata/golden/body/001/openapi.json path[$.a] hl[1] *}`, `include: option hl[...] is not valid`},
	}
	for _, c := range cases {
		_, err := expand(t, r, "p.md", c.line)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s\nerr = %v\nwant it to contain %q", c.line, err, c.want)
		}
	}
}

func TestExpandOpenAPIPath(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Other] *}`)
	if err != nil {
		t.Fatal(err)
	}
	if x.Markdown != "```json\n{\n    \"type\": \"string\"\n}\n```" {
		t.Errorf("markdown:\n%s", x.Markdown)
	}
}

func TestExpandGoldenScenarioFallbackNextToFile(t *testing.T) {
	t.Parallel()
	r := mkRepo(t, map[string]string{
		"examples/x/testdata/golden/001/responses.json": `[{"name":"a","status":200,"headers":{},"body":{"type":"text","value":"hi"}}]`,
		"examples/x/testdata/golden/001/scenario.json":  `{"requests":[{"name":"a","method":"GET","path":"/"}]}`,
	})
	x, err := expand(t, r, "p.md", `{* examples/x/testdata/golden/001/responses.json case[a] show[response] *}`)
	if err != nil || !strings.Contains(x.Markdown, "hi") {
		t.Errorf("fallback: %v %v", x, err)
	}
}

func TestExpandRawMarkdownAndSnippets(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "p.md", `{* docs/benchmarks.md region[results] *}`)
	if err != nil || x.Markdown != "| a | b |\n|---|---|" {
		t.Errorf("benchmarks: %+v %v", x, err)
	}
	x, err = expand(t, r, "p.md", `{* snippets/note.md *}`)
	if err != nil || !strings.HasPrefix(x.Markdown, "A note.\n\n```go\ntype Item struct {") {
		t.Errorf("snippet: %v %v", x, err)
	}
	if len(x.Files) < 2 || x.ExampleDir != "" || len(x.Regions) != 1 {
		t.Errorf("snippet files/regions: %+v", x)
	}
	if _, err := expand(t, r, "p.md", `{* snippets/nested.md *}`); err == nil || !strings.Contains(err.Error(), "cannot include another snippet") {
		t.Errorf("nested snippet: %v", err)
	}
	if _, err := expand(t, r, "p.md", `{* snippets/missing.md *}`); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing snippet: %v", err)
	}
	// A snippet is looked up per language, then in English.
	d, _ := ParseDirective(`{* snippets/note.md *}`)
	env := &Env{Repo: r, Lang: "ja", Page: "p.md", Strings: DefaultStrings()}
	if x, err := env.Expand(d); err != nil || !strings.HasPrefix(x.Markdown, "A note.") {
		t.Errorf("ja falls back to en: %v %v", x, err)
	}
	d, _ = ParseDirective(`{* snippets/only-ja.md *}`)
	if x, err := env.Expand(d); err != nil || x.Markdown != "ja" {
		t.Errorf("ja snippet: %v %v", x, err)
	}
}

func TestExpandBuiltins(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	x, err := expand(t, r, "tutorial/body.md", `{* @fastapi *}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "Corresponding FastAPI page: [tutorial/body](https://fastapi.tiangolo.com/tutorial/body/) · Status: [**Compatible**](../compatibility/index.md#status)"
	if x.Markdown != want {
		t.Errorf("@fastapi:\n%s\nwant\n%s", x.Markdown, want)
	}
	x, _ = expand(t, r, "tutorial/index.md", `{* @fastapi *}`)
	if !strings.Contains(x.Markdown, "[tutorial](https://fastapi.tiangolo.com/tutorial/)") || !strings.Contains(x.Markdown, "Not verified yet") {
		t.Errorf("index: %s", x.Markdown)
	}
	if _, err := expand(t, r, "learn/go-types.md", `{* @fastapi *}`); err == nil || !strings.Contains(err.Error(), "not in the compatibility matrix") {
		t.Errorf("non-matrix page: %v", err)
	}
	if _, err := expand(t, r, "advanced/odd.md", `{* @fastapi *}`); err == nil || !strings.Contains(err.Error(), `unknown state "Mystery" for A01`) {
		t.Errorf("unknown state: %v", err)
	}
	if _, err := expand(t, r, "tutorial/body.md", `{* @fastapi hl[1] *}`); err == nil {
		t.Errorf("options on @fastapi must be rejected")
	}
}

func TestExpandMatrix(t *testing.T) {
	t.Parallel()
	r := mkRepo(t, map[string]string{"docs/compat.md": strings.ReplaceAll(compatMD, "Mystery", "Alternative")})
	x, err := expand(t, r, "compatibility/matrix.md", `{* @matrix *}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "| FastAPI page | FastAPI Go page | Status |\n|---|---|---|\n" +
		"| [tutorial/body](https://fastapi.tiangolo.com/tutorial/body/) | [tutorial/body](../tutorial/body.md) | Compatible |\n" +
		"| [tutorial](https://fastapi.tiangolo.com/tutorial/) | [tutorial](../tutorial/index.md) | Not verified yet |\n" +
		"| [advanced/odd](https://fastapi.tiangolo.com/advanced/odd/) | [advanced/odd](../advanced/odd.md) | Alternative |"
	if x.Markdown != want {
		t.Errorf("matrix:\n%s\nwant\n%s", x.Markdown, want)
	}
}

func TestExpandTextSkipsFencesAndReportsLine(t *testing.T) {
	t.Parallel()
	r := fixtureRepo(t)
	env := &Env{Repo: r, Lang: "en", Page: "p.md", Strings: DefaultStrings()}
	src := "# T\n\n```markdown\n{* examples/body/main.go region[nope] *}\n```\n\n* item\n\n    {* examples/body/main.go region[item] *}\n"
	out, exs, err := env.ExpandText(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(exs) != 1 || !strings.Contains(out, "{* examples/body/main.go region[nope] *}") || !strings.Contains(out, "    ```go\n    type Item struct {") {
		t.Errorf("out:\n%s", out)
	}
	_, _, err = env.ExpandText("# T\n\n{* examples/body/main.go region[nope] *}\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 3: include: region") {
		t.Errorf("err = %v", err)
	}
	_, _, err = env.ExpandText("# T\n\n{* examples/body/main.go bogus *}\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 3: include:") {
		t.Errorf("malformed directive: %v", err)
	}
}

func TestFenceLongerThanContent(t *testing.T) {
	t.Parallel()
	if got := fence("md", "", nil, "```go\nx\n```"); !strings.HasPrefix(got, "````md\n") || !strings.HasSuffix(got, "\n````") {
		t.Errorf("fence = %q", got)
	}
}

func TestCheckTargetAcceptsRoots(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"examples/a/b.go", "examples/_compat/testdata/golden/x/001/responses.json", "compat/testdata/golden/a/001/openapi.json", "snippets/a.md", "docs/benchmarks.md", "CHANGELOG.md"} {
		if err := CheckTarget(p); err != nil {
			t.Errorf("CheckTarget(%q) = %v", p, err)
		}
	}
	for _, p := range []string{"", "examples", "examples/", "./examples/a.go", "examples//a.go", `examples\a.go`, "compat/cases/a/scenario.json", "README.md", "site/docs/en/index.md"} {
		if err := CheckTarget(p); err == nil {
			t.Errorf("CheckTarget(%q) must fail", p)
		}
	}
}

func TestOverlapsKnownDiffAndSuggest(t *testing.T) {
	t.Parallel()
	diffs := []KnownDiff{{Path: "$.components.schemas.Item.properties.tags.default"}, {Path: "$.paths./a.get.x[0]"}}
	for p, want := range map[string]bool{
		"$.components.schemas.Item": true,
		"$.components":              true,
		"$.components.schemas.Item.properties.tags.default": true,
		"$.components.schemas.Item2":                        false,
		"$.components.schemas.Item.properties.name":         false,
		"$.paths./a.get.x":                                  true,
	} {
		if _, got := OverlapsKnownDiff(p, diffs); got != want {
			t.Errorf("OverlapsKnownDiff(%q) = %v, want %v", p, got, want)
		}
	}
	if Suggest("only-requird", []string{"all-fields", "only-required"}) != "only-required" || Suggest("zzzzzz", []string{"all-fields"}) != "" {
		t.Errorf("Suggest")
	}
}

func TestScenarioPathFor(t *testing.T) {
	t.Parallel()
	p, f, ok := ScenarioPathFor("compat/testdata/golden/body/001/responses.json")
	if !ok || p != "compat/cases/body/001/scenario.json" || f != "compat/testdata/golden/body/001/scenario.json" {
		t.Errorf("compat: %q %q %v", p, f, ok)
	}
	p, _, _ = ScenarioPathFor("examples/_compat/testdata/golden/x/001/openapi.json")
	if p != "examples/_compat/cases/x/001/scenario.json" {
		t.Errorf("examples/_compat: %q", p)
	}
	if _, _, ok := ScenarioPathFor("examples/x/main.go"); ok {
		t.Errorf("not a golden path")
	}
}
