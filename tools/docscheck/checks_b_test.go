package main

import (
	"strings"
	"testing"
)

func TestC03Links(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, want string
	}{
		{"ok", "[Body](body.md#run-it) and [home](../index.md) and [site](https://example.com/x)", ""},
		{"target missing", "[x](bodyy.md)", "link: target not found: bodyy.md"},
		{"anchor missing", "[x](body.md#requst-body)", "link: anchor #requst-body not found in tutorial/body.md"},
		{"same page anchor missing", "[x](#nowhere)", "link: anchor #nowhere not found in this page"},
		{"same page anchor", "[x](#run-it)\n\n## Run it { #run-it }", ""},
		{"site path", "[x](/tutorial/body/)", "link: use a relative link to a .md file, not the site path /tutorial/body/"},
		{"directory link", "[x](../tutorial/body/)", "link: use a relative link to a .md file, not the site path ../tutorial/body/"},
		{"html", "[x](body.html)", "link: use a relative link to a .md file, not body.html"},
		{"outside", "[x](../../index.md)", "link: target ../../index.md is outside the docs directory"},
		{"vague", "[here](body.md)", `link: the text "here" does not say where the link goes`},
		{"click here", "[Click here](body.md)", `link: the text "Click here" does not say where the link goes`},
		{"repo ok", "[c](https://github.com/acme/fastapi-go/blob/main/docs/compat.md)", ""},
		{"repo tree ok", "[c](https://github.com/acme/fastapi-go/tree/main/examples/body)", ""},
		{"repo missing", "[c](https://github.com/acme/fastapi-go/blob/main/docs/compat.mdx)", "link: docs/compat.mdx does not exist in the repository"},
		{"mailto", "[m](mailto:a@example.com)", ""},
		{"inline code is not a link", "`[x](nope.md)`", ""},
		{"html anchor", `<a href="nope.md">x</a>`, "link: target not found: nope.md"},
		{"asset missing", "[f](../img/a.png)", "link: target not found: ../img/a.png"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := with(baseFiles(), map[string]string{"site/docs/en/tutorial/index.md": "# Tutorial - User Guide\n\n{* @fastapi *}\n\n" + c.text + "\n"})
			got := check(t, files, false, "C03")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, "site/docs/en/tutorial/index.md:5: error: [C03] "+c.want)
		})
	}
}

func TestC03TranslationFallsBackToEnglish(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"site/docs/ja/tutorial/index.md": "# チュートリアル\n\n{* @fastapi *}\n\n[本文](body.md#run-it) [無い](gone.md)\n",
	})
	expect(t, check(t, files, false, "C03"), "site/docs/ja/tutorial/index.md:5: error: [C03] link: target not found: gone.md")
}

func TestC04Nav(t *testing.T) {
	t.Parallel()
	nav := func(n string) map[string]string {
		return with(baseFiles(), map[string]string{"site/mkdocs.yml": baseMkdocs[:len(baseMkdocs)-len(baseNav)] + n})
	}
	expect(t, check(t, baseFiles(), false, "C04"))
	expect(t, check(t, nav(baseNav+"    - tutorial/foo.md\n"), false, "C04"), "site/mkdocs.yml:17: error: [C04] nav: entry tutorial/foo.md does not exist")
	expect(t, check(t, nav(strings.Replace(baseNav, "    - about/glossary.md\n", "", 1)), false, "C04"), "site/docs/en/about/glossary.md: error: [C04] nav: site/docs/en/about/glossary.md is not in nav")
	expect(t, check(t, nav(baseNav+"    - tutorial/body.md\n"), false, "C04"), "site/mkdocs.yml:17: error: [C04] nav: tutorial/body.md is listed twice (first at line 12)")
	expect(t, check(t, nav(baseNav+"    - Title: other.md\n"), false, "C04"),
		`site/mkdocs.yml:17: error: [C04] nav: unsupported YAML at site/mkdocs.yml:17 (use "- path.md" or "- Section Title:" with a nested list)`)
	expect(t, check(t, with(baseFiles(), map[string]string{"site/mkdocs.yml": "site_name: x\n"}), false, "C04"), "site/mkdocs.yml: error: [C04] nav: site/mkdocs.yml has no nav")
}

const baseNav = `nav:
  - FastAPI Go: index.md
  - Learn:
    - tutorial/index.md
    - tutorial/body.md
  - Reference:
    - reference/fastapi.md
  - About:
    - about/glossary.md
`

func TestC05Pages(t *testing.T) {
	t.Parallel()
	appendix := func(old, repl string) map[string]string {
		return with(baseFiles(), map[string]string{"docs/design/public-docs.md": strings.Replace(baseAppendix, old, repl, 1)})
	}
	expect(t, check(t, baseFiles(), false, "C05"))
	expect(t, check(t, appendix("ST-01 | index.md", "ST-1 | index.md"), false, "C05"),
		`docs/design/public-docs.md:6: error: [C05] pages: ID "ST-1" has a wrong format (T01-T51, A01-A36, H01-H12 or <XX>-<NN> for ST, LN, GQ, GR, CL, DP, RF, MG, CP, AB, CT)`)
	expect(t, check(t, appendix("| T02 | tutorial/index.md | T02", "| T01 | tutorial/index.md | T02"), false, "C05"),
		"docs/design/public-docs.md:8: error: [C05] pages: duplicate ID T01 (first at line 7)",
		`docs/design/public-docs.md:8: error: [C05] pages: row T01 has FastAPI "T02"; a matrix page repeats its ID there`)
	expect(t, check(t, appendix("tutorial/index.md | T02", "tutorial/bod.md | T02"), false, "C05"),
		"docs/design/public-docs.md:8: error: [C05] pages: row T02 (tutorial/bod.md) is not in nav",
		"site/mkdocs.yml:11: error: [C05] pages: tutorial/index.md is in nav but has no row in docs/design/public-docs.md appendix A")
	expect(t, check(t, appendix("| P14-17 |", "| P13-01 |"), false, "C05"),
		`docs/design/public-docs.md:9: error: [C05] pages: row RF-02 has Task "P13-01"; it must be a P14- task`)
	expect(t, check(t, appendix("| T01 | tutorial/body.md | T01 |", "| T01 | tutorial/body.md | T07 |"), false, "C05"),
		`docs/design/public-docs.md:7: error: [C05] pages: row T01 has FastAPI "T07"; a matrix page repeats its ID there`)
	expect(t, check(t, appendix("| ST-01 | index.md | — |", "| ST-01 | index.md | T01 |"), false, "C05"),
		`docs/design/public-docs.md:6: error: [C05] pages: row ST-01 has FastAPI "T01", a matrix ID of another row`)
	expect(t, check(t, appendix("| Differences | Depends | Task |", "| Diffs | Depends | Task |"), false, "C05"),
		`docs/design/public-docs.md:4: error: [C05] pages: column 6 is "Diffs", want "Differences"`)
	expect(t, check(t, with(baseFiles(), map[string]string{"docs/design/public-docs.md": "# no tables\n"}), false, "C05"),
		"docs/design/public-docs.md: error: [C05] pages: no page tables between <!-- docscheck:pages:begin --> and <!-- docscheck:pages:end -->")
}

func TestC06Compat(t *testing.T) {
	t.Parallel()
	expect(t, check(t, baseFiles(), false, "C06"))

	// a matrix row without a page
	files := with(baseFiles(), map[string]string{"docs/compat.md": strings.Replace(baseCompat, "## 4. next", "| 3 | `tutorial/extra.md` | — | Done | |\n\n## 4. next", 1)})
	// (the table already ended with a blank line; the row is appended after it)
	files["docs/compat.md"] = strings.Replace(baseCompat, "| 2 | `tutorial/index.md` | — | Done | Contents |\n", "| 2 | `tutorial/index.md` | — | Done | Contents |\n| 3 | `tutorial/extra.md` | — | Done | |\n", 1)
	expect(t, check(t, files, false, "C06"),
		"docs/compat.md:11: error: [C06] compat: T03 tutorial/extra.md has no page at site/docs/en/tutorial/extra.md")

	// an unknown state
	files = with(baseFiles(), map[string]string{"docs/compat.md": strings.Replace(baseCompat, "| 1 | `tutorial/body.md` | P2-15 | Done", "| 1 | `tutorial/body.md` | P2-15 | Mystery", 1)})
	expect(t, check(t, files, false, "C06"),
		`docs/compat.md:9: error: [C06] compat: unknown state "Mystery" for T01 in docs/compat.md; add it to the status table (public-docs.md section 4.5)`,
		`site/docs/en/tutorial/body.md:15: error: [C06] compat: unknown state "Mystery" for T01 in docs/compat.md; add it to the status table (public-docs.md section 4.5)`)

	// not verified is an error only with -release
	files = with(baseFiles(), map[string]string{"docs/compat.md": strings.Replace(baseCompat, "| 2 | `tutorial/index.md` | — | Done", "| 2 | `tutorial/index.md` | — | Not started", 1)})
	expect(t, check(t, files, false, "C06"))
	expectContains(t, check(t, files, true, "C06"), `docs/compat.md:10: error: [C06] compat: T02 tutorial/index.md is still "Not started" (not verified against FastAPI)`)

	// a matrix ID of the appendix that compat.md does not have
	files = with(baseFiles(), map[string]string{"docs/design/public-docs.md": strings.Replace(baseAppendix, "| ST-01 | index.md | — |", "| T09 | index.md | T09 |", 1)})
	got := check(t, files, false, "C06")
	expectContains(t, got, "[C06] compat: row T09 (index.md) is a matrix ID but docs/compat.md section 3 has no such row")
}

func TestC06DifferencesSection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, page, want string
	}{
		{"missing section", bodyHead + "text\n", "site/docs/en/tutorial/body.md: error: [C06] compat: tutorial/body.md lacks the \"Differences from FastAPI\" section (## Differences from FastAPI { #differences-from-fastapi })"},
		{"wrong title", bodyHead + "\n## Differences { #differences-from-fastapi }\n\n{* @fastapi *}\n", "site/docs/en/tutorial/body.md:8: error: [C06] compat: the heading must read \"Differences from FastAPI\", not \"Differences\""},
		{"no @fastapi first", bodyHead + "\n## Differences from FastAPI { #differences-from-fastapi }\n\nText first.\n\n{* @fastapi *}\n", "site/docs/en/tutorial/body.md:10: error: [C06] compat: the section must start with {* @fastapi *}"},
		{"empty section", bodyHead + "\n## Differences from FastAPI { #differences-from-fastapi }\n", "site/docs/en/tutorial/body.md:8: error: [C06] compat: the section must start with {* @fastapi *}"},
		{"stub is exempt", "---\nstub: true\n---\n\n# Request Body\n", ""},
		{"ok", bodyHead + bodyTail, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, body(c.page), false, "C06")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC06MatrixIndexNeedsFastAPILine(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{"site/docs/en/tutorial/index.md": "# Tutorial - User Guide\n\nIntro.\n"})
	expect(t, check(t, files, false, "C06"), "site/docs/en/tutorial/index.md: error: [C06] compat: tutorial/index.md lacks {* @fastapi *}")
}

func TestC06NonMatrixPageWithDifferences(t *testing.T) {
	t.Parallel()
	// install.md is not a matrix page; its appendix row lists differences, so it needs the section (without @fastapi)
	appendix := strings.Replace(baseAppendix, "| ST-01 | index.md | — | — | x | — |", "| ST-01 | index.md | — | — | x | no venv |", 1)
	files := with(baseFiles(), map[string]string{"docs/design/public-docs.md": appendix})
	expect(t, check(t, files, false, "C06"), "site/docs/en/index.md: error: [C06] compat: index.md lacks the \"Differences from FastAPI\" section (## Differences from FastAPI { #differences-from-fastapi })")
	files["site/docs/en/index.md"] = "# FastAPI Go\n\n## Differences from FastAPI { #differences-from-fastapi }\n\n* **venv.** None.\n"
	expect(t, check(t, files, false, "C06"))
}

func TestC07Examples(t *testing.T) {
	t.Parallel()
	// (a) an example that no page includes and that appendix A does not list
	files := with(baseFiles(), map[string]string{"examples/loose/main.go": "package main\n"})
	got := check(t, files, false, "C07")
	expect(t, got,
		`examples/body/main.go:10: warning: [C07] examples: region "main" in examples/body/main.go is never included`,
		"examples/loose: error: [C07] examples: examples/loose is not included by any page (list it in site/docscheck/unreferenced-examples.txt with a reason if intended)")
	// ... unless the allow list has it, with a reason
	files["site/docscheck/unreferenced-examples.txt"] = "examples/loose\t# benchmark only\n"
	expect(t, check(t, files, false, "C07"), `examples/body/main.go:10: warning: [C07] examples: region "main" in examples/body/main.go is never included`)
	files["site/docscheck/unreferenced-examples.txt"] = "examples/loose\n"
	expectContains(t, check(t, files, false, "C07"),
		`region "main"`, "site/docscheck/unreferenced-examples.txt:1: error: [C07] examples: examples/loose has no reason")
	// directories that start with _ are not examples
	files = with(baseFiles(), map[string]string{"examples/_compat/x.go": "package x\n"})
	expectContains(t, check(t, files, false, "C07"), `region "main"`)
}

func TestC07StubPagesGroupTheExamplesTheyWillInclude(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"examples/later/main.go":     "package main\n",
		"examples/later-two/main.go": "package main\n",
		bodyPath:                     "---\nstub: true\n---\n\n# Request Body\n",
		"docs/design/public-docs.md": strings.Replace(baseAppendix, "| examples/body |", "| examples/body, examples/later, examples/later-two |", 1),
	})
	expectContains(t, check(t, files, false, "C07"),
		"examples: warning: [C07] examples: 3 example directories are not included yet because the pages that list them are stubs (examples/body, examples/later, examples/later-two)",
		`region "item"`, `region "main"`)
}

func TestC07RowListsExampleThatPageDoesNotInclude(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"examples/more/main.go":      "package main\n",
		"docs/design/public-docs.md": strings.Replace(baseAppendix, "| examples/body |", "| examples/body, examples/more |", 1),
	})
	got := check(t, files, false, "C07")
	expectContains(t, got,
		"docs/design/public-docs.md:7: error: [C07] pages: row T01 lists examples/more but tutorial/body.md does not include it",
		`region "main"`)
}

func TestC07UnlistedExampleIsAWarningWhileStubsRemain(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"examples/loose/main.go": "package main\n",
		"site/docs/en/index.md":  "---\nstub: true\n---\n\n# FastAPI Go\n",
	})
	got := check(t, files, false, "C07")
	expectContains(t, got,
		`region "main"`,
		"examples/loose: warning: [C07] examples: examples/loose is not included by any page")
}
