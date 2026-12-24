package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

func TestC14ReferenceRoot(t *testing.T) {
	t.Parallel()
	ok := with(baseFiles(), map[string]string{"tools/facadegen/api.txt": "[app.go]\ncore App New\n[di.go]\ncore Provide\n# comment\n"})
	// Provide is not documented in reference/fastapi.md
	expect(t, check(t, ok, false, "C14"), "site/docs/en/reference/fastapi.md: error: [C14] reference: fastapi.Provide is not documented under reference/")
	ok["site/docs/en/reference/fastapi-names.md"] = "# Names\n\n`fastapi.Provide`\n"
	expect(t, check(t, ok, false, "C14"))
}

func TestC14StubReferencePageWarnsOnce(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"tools/facadegen/api.txt":           "core A B C D E F G\n",
		"site/docs/en/reference/fastapi.md": "---\nstub: true\n---\n\n# fastapi Package\n",
	})
	expect(t, check(t, files, false, "C14"),
		"site/docs/en/reference/fastapi.md:1: warning: [C14] reference: reference/fastapi.md is still a stub; 7 identifiers of tools/facadegen/api.txt are not documented yet (fastapi.A, fastapi.B, fastapi.C, fastapi.D, fastapi.E, ...)")
}

func TestC14SubPackages(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"schema/schema.go":                 "package schema\n\ntype Opt[T any] struct{}\n\nfunc Union2() {}\n\nfunc (o Opt[T]) Hidden() {}\n\nconst Version = 1\n\nvar unexported int\n\nfunc private() {}\n",
		"schema/schema_test.go":            "package schema\n\nfunc TestOnly() {}\n",
		"site/docs/en/reference/schema.md": "# schema Package\n\n`schema.Opt` and `schema.Union2`.\n",
		"site/docs/en/about/glossary.md":   baseGlossary,
	})
	nav := strings.Replace(baseMkdocs, "    - reference/fastapi.md\n", "    - reference/fastapi.md\n    - reference/schema.md\n", 1)
	files["site/mkdocs.yml"] = nav
	expect(t, check(t, files, false, "C14"), "site/docs/en/reference/schema.md: error: [C14] reference: schema.Version is not documented in reference/schema.md")
	files["site/docs/en/reference/schema.md"] += "`schema.Version`\n"
	expect(t, check(t, files, false, "C14"))
	// no page at all
	delete(files, "site/docs/en/reference/schema.md")
	expect(t, check(t, files, false, "C14"), "site/docs/en/reference/schema.md: error: [C14] reference: reference/schema.md does not exist; the identifiers of package schema are not documented")
}

func TestC14AcceptsTheGeneratedIndex(t *testing.T) {
	t.Parallel()
	index := "# schema Package\n\n<!-- docsref:start -->\n## Types { #types }\n\n| Identifier | Declaration | Description |\n| --- | --- | --- |\n" +
		"| `schema.Opt` | `type Opt[T any] struct` | Opt is optional. |\n| `schema.Opt.Hidden` | `func (o Opt[T]) Hidden()` | |\n" +
		"| `schema.Union2` | `func Union2()` | |\n\n## Constants { #constants }\n\n| Identifier | Declaration | Description |\n| --- | --- | --- |\n| `schema.Version` | `const Version = 1` | |\n\n<!-- docsref:end -->\n"
	files := with(baseFiles(), map[string]string{
		"schema/schema.go":                 "package schema\n\ntype Opt[T any] struct{}\n\nfunc Union2() {}\n\nfunc (o Opt[T]) Hidden() {}\n\nconst Version = 1\n",
		"site/docs/en/reference/schema.md": index,
		"site/docs/en/about/glossary.md":   baseGlossary,
		"site/mkdocs.yml":                  strings.Replace(baseMkdocs, "    - reference/fastapi.md\n", "    - reference/fastapi.md\n    - reference/schema.md\n", 1),
	})
	expect(t, check(t, files, false, "C14"))
}

func TestC14PackageThatDoesNotExistIsSkipped(t *testing.T) {
	t.Parallel()
	expect(t, check(t, baseFiles(), false, "C14"))
}

// i18nFiles adds a Japanese tree to the base repository.
func i18nFiles(changes map[string]string) map[string]string {
	hash := docsfmt.SourceHash(baseFiles()["site/docs/en/tutorial/body.md"])
	f := with(baseFiles(), map[string]string{
		"site/docs/ja/tutorial/body.md":        "---\nsource_hash: " + hash + "\n---\n\n# リクエストボディ\n\nJSON を送ります。\n\n## 実行 { #run-it }\n\n{* examples/body/main.go region[item] hl[1] *}\n\n{* compat/testdata/golden/body/001/responses.json case[ok] *}\n\n{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Other] *}\n\n## FastAPI との違い { #differences-from-fastapi }\n\n{* @fastapi *}\n\n* **タグ。** ポインタです。\n",
		"site/i18n/languages.tsv":              "ja\t日本語\ttrue\tja,en\n",
		"site/i18n/ja/nav.tsv":                 "Learn\t学ぶ\nReference\tリファレンス\nAbout\tこのプロジェクトについて\n",
		"site/i18n/ja/missing-translation.md":  "x\n",
		"site/i18n/ja/outdated-translation.md": "x\n",
		"site/i18n/ja/translation-note.md":     "x\n",
	})
	return with(f, changes)
}

func TestC15TranslationIsClean(t *testing.T) {
	t.Parallel()
	got := check(t, i18nFiles(nil), false, "C15")
	expectContains(t, got, "site/docs/ja: info: [C15] i18n: ja: 3 of 4 pages are not translated yet (about/glossary.md, index.md, tutorial/index.md)")
}

func TestC15Orphans(t *testing.T) {
	t.Parallel()
	files := i18nFiles(map[string]string{
		"site/docs/ja/ghost.md":             "# G\n",
		"site/docs/ja/reference/fastapi.md": "# R\n",
	})
	got := check(t, files, false, "C15")
	expectContains(t, got,
		"site/docs/ja: info:",
		"site/docs/ja/ghost.md: error: [C15] i18n: ja/ghost.md has no English source",
		"site/docs/ja/reference/fastapi.md: error: [C15] i18n: ja/reference/fastapi.md must not exist: reference/fastapi.md is not translated (the site shows the English page)")
}

func TestC15Structure(t *testing.T) {
	t.Parallel()
	ja := i18nFiles(nil)["site/docs/ja/tutorial/body.md"]
	cases := []struct {
		name, old, repl, want string
	}{
		{"different include", "region[item] hl[1]", "region[item] hl[2]", "site/docs/ja/tutorial/body.md:11: error: [C15] i18n: ja/tutorial/body.md: includes differ from the English page at line 11 (expected {* examples/body/main.go region[item] hl[1] *})"},
		{"missing include", "{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Other] *}\n\n", "", "site/docs/ja/tutorial/body.md:17: error: [C15] i18n: ja/tutorial/body.md: includes differ from the English page at line 17 (expected {* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Other] *})"},
		{"heading id changed", "{ #run-it }", "{ #jikko }", "site/docs/ja/tutorial/body.md: error: [C15] i18n: ja/tutorial/body.md: heading ids differ from the English page (English: run-it, differences-from-fastapi; here: jikko, differences-from-fastapi)"},
		{"link added", "ポインタです。", "ポインタです。[x](https://example.com)", "site/docs/ja/tutorial/body.md: error: [C15] i18n: ja/tutorial/body.md: links differ from the English page (missing: none; extra: https://example.com)"},
		{"code block added", "ポインタです。", "ポインタです。\n\n```sh\nls\n```", "site/docs/ja/tutorial/body.md: error: [C15] i18n: ja/tutorial/body.md: code blocks differ from the English page (English has 0: none; here 1: sh)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := i18nFiles(map[string]string{"site/docs/ja/tutorial/body.md": strings.Replace(ja, c.old, c.repl, 1)})
			got := check(t, files, false, "C15")
			var errs []string
			for _, g := range got {
				if strings.Contains(g, ": error:") {
					errs = append(errs, g)
				}
			}
			expect(t, errs, c.want)
		})
	}
}

func TestC15Outdated(t *testing.T) {
	t.Parallel()
	files := i18nFiles(nil)
	files["site/docs/en/tutorial/body.md"] += "\nMore text.\n"
	got := check(t, files, false, "C15")
	var warn []string
	for _, g := range got {
		if strings.Contains(g, "warning") {
			warn = append(warn, g)
		}
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "site/docs/ja/tutorial/body.md:1: warning: [C15] i18n: ja/tutorial/body.md is outdated (source_hash ") || !strings.Contains(warn[0], `run "go run ./tools/docsmacro stamp site/docs/ja/tutorial/body.md"`) {
		t.Errorf("warnings = %v", warn)
	}
	// no hash at all
	files = i18nFiles(map[string]string{"site/docs/ja/tutorial/body.md": strings.Replace(i18nFiles(nil)["site/docs/ja/tutorial/body.md"], "source_hash:", "description:", 1)})
	got = check(t, files, false, "C15")
	found := false
	for _, g := range got {
		if strings.Contains(g, "(source_hash none != ") {
			found = true
		}
	}
	if !found {
		t.Errorf("a translation without source_hash is outdated: %v", got)
	}
}

func TestC15EnabledLanguageNeedsItsFiles(t *testing.T) {
	t.Parallel()
	files := i18nFiles(map[string]string{
		"site/i18n/ja/nav.tsv":                 "Learn\t学ぶ\nBogus\tx\n",
		"site/i18n/ja/translation-note.md":     "",
		"site/i18n/ja/outdated-translation.md": "",
	})
	got := check(t, files, false, "C15")
	expectContains(t, got,
		"site/docs/ja: info:",
		`site/i18n/ja/nav.tsv: error: [C15] i18n: site/i18n/ja/nav.tsv has no translation for the nav section "Reference"`,
		`site/i18n/ja/nav.tsv: error: [C15] i18n: site/i18n/ja/nav.tsv has no translation for the nav section "About"`,
		`site/i18n/ja/nav.tsv:2: warning: [C15] i18n: site/i18n/ja/nav.tsv translates "Bogus", which is not a section of the nav`,
		"site/i18n/ja/outdated-translation.md: error: [C15] i18n: site/i18n/ja/outdated-translation.md is missing; language ja is enabled",
		"site/i18n/ja/translation-note.md: error: [C15] i18n: site/i18n/ja/translation-note.md is missing; language ja is enabled",
	)
}

func TestC15DisabledLanguageSkipsNavCheck(t *testing.T) {
	t.Parallel()
	files := i18nFiles(map[string]string{"site/i18n/languages.tsv": "ja\t日本語\tfalse\tja,en\n", "site/i18n/ja/nav.tsv": ""})
	got := check(t, files, false, "C15")
	for _, g := range got {
		if strings.Contains(g, "nav.tsv") {
			t.Errorf("a disabled language needs no nav.tsv: %s", g)
		}
	}
}

func TestRunLangFilter(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, i18nFiles(map[string]string{"site/docs/ja/ghost.md": "# G\n"}))
	fs, err := Run(Options{Root: root, Only: []string{"C15"}, Langs: []string{"fr"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 0 {
		t.Errorf("-lang fr must not check ja: %v", fs)
	}
}

func cli(t *testing.T, files map[string]string, args ...string) (code int, out string, errOut string) {
	t.Helper()
	root := writeRepo(t, files)
	var o, e bytes.Buffer
	code = run(append([]string{"-root", root}, args...), &o, &e)
	return code, o.String(), e.String()
}

func TestCLIExitCodesAndSummary(t *testing.T) {
	t.Parallel()
	code, out, _ := cli(t, baseFiles())
	if code != 0 || !strings.Contains(out, "docscheck: 0 errors, 1 warnings, 0 info") || !strings.Contains(out, "[C07]") {
		t.Errorf("clean repo: %d\n%s", code, out)
	}
	if code, _, _ := cli(t, baseFiles(), "-strict"); code != 1 {
		t.Errorf("-strict must fail on a warning, got %d", code)
	}
	bad := with(baseFiles(), map[string]string{"site/docs/en/index.md": "# A\n\n# B\n"})
	if code, out, _ := cli(t, bad); code != 1 || !strings.Contains(out, "1 errors") {
		t.Errorf("errors: %d\n%s", code, out)
	}
	if code, out, _ := cli(t, baseFiles(), "-v", "-release"); code != 0 || strings.Contains(out, "[C16]") {
		t.Errorf("a repository without stubs passes -release: %d\n%s", code, out)
	}
	if code, _, errOut := cli(t, baseFiles(), "-nope"); code != 2 || errOut == "" {
		t.Errorf("unknown flag: %d %q", code, errOut)
	}
	var o, e bytes.Buffer
	if code := run([]string{"-root", t.TempDir()}, &o, &e); code != 2 || !strings.Contains(e.String(), "does not look like the repository root") {
		t.Errorf("not a repository: %d %q", code, e.String())
	}
}

func TestCLIVerboseJSONAndPages(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"site/docs/en/index.md":          "---\nstub: true\n---\n\n# FastAPI Go\n",
		"site/docs/en/tutorial/index.md": "# Tutorial - User Guide\n\n{* @fastapi *}\n\nWe simply run it.\n",
	})
	_, out, _ := cli(t, files)
	if strings.Contains(out, "[C16]") {
		t.Errorf("info findings are hidden without -v:\n%s", out)
	}
	_, out, _ = cli(t, files, "-v")
	if !strings.Contains(out, "index.md:1: info: [C16] stub: index.md is still a stub") {
		t.Errorf("-v prints info findings:\n%s", out)
	}
	_, out, _ = cli(t, files, "tutorial/index.md")
	if !strings.Contains(out, "tutorial/index.md:5: warning: [C11]") || strings.Contains(out, "[C07]") || strings.Contains(out, "C16") {
		t.Errorf("page filter:\n%s", out)
	}
	_, out, _ = cli(t, files, "-json", "-v", "site/docs/en/index.md")
	var got []Finding
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].Check != "C16" || got[0].Severity != SevInfo || got[0].Path != "site/docs/en/index.md" {
		t.Errorf("json findings = %+v", got)
	}
	_, out, _ = cli(t, baseFiles(), "-json", "index.md")
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("an empty result is an empty JSON array, got %q", out)
	}
}

func TestC15IncludeCountDiffers(t *testing.T) {
	t.Parallel()
	ja := i18nFiles(nil)["site/docs/ja/tutorial/body.md"]
	// the last directive removed together with its section
	short := ja[:strings.Index(ja, "## FastAPI との違い")]
	got := check(t, i18nFiles(map[string]string{"site/docs/ja/tutorial/body.md": short}), false, "C15")
	found := false
	for _, g := range got {
		if strings.Contains(g, "includes differ from the English page: missing {* @fastapi *}") {
			found = true
		}
	}
	if !found {
		t.Errorf("a missing trailing include must be reported:\n%s", strings.Join(got, "\n"))
	}
	long := ja + "\n{* examples/body/main.go region[main] *}\n"
	got = check(t, i18nFiles(map[string]string{"site/docs/ja/tutorial/body.md": long}), false, "C15")
	found = false
	for _, g := range got {
		if strings.Contains(g, "(unexpected {* examples/body/main.go region[main] *})") {
			found = true
		}
	}
	if !found {
		t.Errorf("an extra include must be reported:\n%s", strings.Join(got, "\n"))
	}
}
