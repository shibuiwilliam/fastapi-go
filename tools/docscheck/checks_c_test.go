package main

import (
	"strings"
	"testing"
)

// page returns the base files with tutorial/index.md replaced by a page whose
// body is text (the first body line is line 3 after the H1 and a blank line).
func page(text string) map[string]string {
	return with(baseFiles(), map[string]string{"site/docs/en/tutorial/index.md": "# Tutorial - User Guide\n\n{* @fastapi *}\n\n" + text})
}

const idxPath = "site/docs/en/tutorial/index.md"

func TestC08Headings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
	}{
		{"ok", "# T\n\n## A { #a }\n\n### B { #b }\n\n#### C { #c }\n", ""},
		{"two h1", "# T\n\n# U\n", idxPath + ":1: error: [C08] heading: expected exactly one \"# \" heading at the top, found 2"},
		{"no h1", "text\n\n## A { #a }\n", idxPath + ":1: error: [C08] heading: expected exactly one \"# \" heading at the top, found 0"},
		{"h1 not first", "intro\n\n# T\n", idxPath + ":1: error: [C08] heading: expected exactly one \"# \" heading at the top, found 1"},
		{"no id", "# T\n\n## Run it\n", idxPath + ":3: error: [C08] heading: \"## Run it\" has no explicit id; add \"{ #run-it }\""},
		{"jump", "# T\n\n## A { #a }\n\n#### C { #c }\n", idxPath + ":5: error: [C08] heading: level jumps from h2 to h4"},
		{"h5", "# T\n\n## A { #a }\n\n### B { #b }\n\n#### C { #c }\n\n##### D\n", idxPath + ":9: error: [C08] heading: h5 is not allowed (use h4 at most)"},
		{"bad id", "# T\n\n## A { #Run_It }\n", idxPath + ":3: error: [C08] heading: id \"Run_It\" must use lowercase letters, digits and hyphens"},
		{"duplicate id", "# T\n\n## A { #a }\n\n## B { #a }\n", idxPath + ":5: error: [C08] heading: id \"a\" is used twice (first at line 3)"},
		{"headings in code are ignored", "# T\n\n```markdown\n## not a heading\n```\n", ""},
		{"front matter is skipped", "---\nstub: true\n---\n\n# T\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := with(baseFiles(), map[string]string{"site/docs/en/tutorial/index.md": c.src})
			got := check(t, files, false, "C08")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC09Code(t *testing.T) {
	t.Parallel()
	py16 := "```python\n" + strings.Repeat("x = 1\n", 16) + "```\n"
	cases := []struct {
		name, text, want string
	}{
		{"ok sh", "```sh\ngo run ./examples/body\n```\n", ""},
		{"no language", "```\nplain\n```\n", idxPath + ":5: error: [C09] code: fenced block has no language"},
		{"golang", "```golang\nx\n```\n", idxPath + ":5: error: [C09] code: language \"golang\" is not allowed (use go)"},
		{"unknown", "```rust\nx\n```\n", idxPath + ":5: error: [C09] code: language \"rust\" is not allowed (allowed: go, sh, text, json, http, yaml, toml, proto, graphql, dockerfile, html, diff, mermaid, python)"},
		{"hand-written go", "```go\nx := 1\n```\n", idxPath + ":5: error: [C09] code: hand-written Go block; include it from examples/ ({* examples/... *})"},
		{"python outside", "```python\nx = 1\n```\n", idxPath + ":5: error: [C09] code: Python block outside a FastAPI comparison (use the Differences section, a /// fastapi block, migration/ or learn/python-to-go.md)"},
		{"python in fastapi block", "/// fastapi\n\n```python\nx = 1\n```\n\n///\n", ""},
		{"python in differences", "## Differences from FastAPI { #differences-from-fastapi }\n\n```python\nx = 1\n```\n", ""},
		{"python too long", "## Differences from FastAPI { #differences-from-fastapi }\n\n" + py16, idxPath + ":7: warning: [C09] code: Python block of 16 lines; keep comparisons to 15 lines"},
		{"unclosed", "```sh\nx\n", idxPath + ":5: error: [C09] code: the fenced block opened here is never closed"},
		{"tilde fence and longer fence", "~~~text\nx\n~~~\n\n````text\n```\n````\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, page(c.text), false, "C09")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC09GoAllowList(t *testing.T) {
	t.Parallel()
	files := page("## Show { #show }\n\n```go\nx := 1\n```\n")
	expect(t, check(t, files, false, "C09"), idxPath+":7: error: [C09] code: hand-written Go block; include it from examples/ ({* examples/... *})")
	files["site/docscheck/allow-go-blocks.txt"] = "tutorial/index.md:show\t# the point of the page is to show the syntax error\n"
	expect(t, check(t, files, false, "C09"))
}

func TestC09PythonAllowedInMigration(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{"site/docs/en/migration/index.md": "# Coming from FastAPI\n\n```python\nx = 1\n```\n"})
	expect(t, check(t, files, false, "C09"))
}

func TestC10Glossary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, want string
	}{
		{"ok", "Use `golang` in code and a [link](https://example.com/golang).", ""},
		{"golang", "We love golang here.", idxPath + ":5: error: [C10] glossary: avoid \"golang\"; use \"Go\""},
		{"GoLang", "The GoLang runtime.", idxPath + ":5: error: [C10] glossary: avoid \"golang\"; use \"Go\""},
		{"decorator outside comparisons", "Add a decorator to the function.", idxPath + ":5: error: [C10] glossary: avoid \"decorator\" outside FastAPI comparisons; use \"registration function\""},
		{"decorator in the differences section", "## Differences from FastAPI { #differences-from-fastapi }\n\nFastAPI uses a decorator.\n", ""},
		{"decorator in a fastapi block", "/// fastapi\nA decorator.\n///\n", ""},
		{"golang stays banned in comparisons", "## Differences from FastAPI { #differences-from-fastapi }\n\nWrite golang.\n", idxPath + ":7: error: [C10] glossary: avoid \"golang\"; use \"Go\""},
		{"word boundary", "A decorators page and decoratorX.", ""},
		{"generated index is not checked", "<!-- docsref:start -->\nAdd a decorator, golang.\n<!-- docsref:end -->\n", ""},
		{"text after the generated index is checked", "<!-- docsref:start -->\nx\n<!-- docsref:end -->\nWe love golang.\n", idxPath + ":8: error: [C10] glossary: avoid \"golang\"; use \"Go\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, page(c.text), false, "C10")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC10NoGlossaryNoChecks(t *testing.T) {
	t.Parallel()
	files := with(page("golang\n"), map[string]string{"site/docs/en/about/glossary.md": "---\nstub: true\n---\n\n# Glossary\n"})
	expect(t, check(t, files, false, "C10"))
}

func TestC11Style(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text, want string
	}{
		{"ok", "Run the command.", ""},
		{"simply", "Simply run it.", idxPath + ":5: warning: [C11] style: avoid \"simply\" (state the step)"},
		{"in order to", "Do this in order to win.", idxPath + ":5: warning: [C11] style: avoid \"in order to\" (use to)"},
		{"inside code is fine", "Run `simply` here.", ""},
		{"whole words only", "A simplyfied word.", ""},
		{"old admonition", "!!! note\n    text\n", idxPath + ":5: error: [C11] style: use \"/// note\" blocks, not \"!!! note\""},
		{"emoji", "Great \U0001F680 job.", idxPath + ":5: error: [C11] style: do not use emoji (U+1F680)"},
		{"code fence is not prose", "```text\nsimply\n```\n", ""},
		{"generated index keeps the phrases of godoc", "<!-- docsref:start -->\nSimply e.g. this.\n<!-- docsref:end -->\n", ""},
		{"generated index still has no emoji", "<!-- docsref:start -->\nGreat \U0001F680.\n<!-- docsref:end -->\n", idxPath + ":6: error: [C11] style: do not use emoji (U+1F680)"},
		{"text after the generated index is checked", "<!-- docsref:start -->\nx\n<!-- docsref:end -->\nSimply run.\n", idxPath + ":8: warning: [C11] style: avoid \"simply\" (state the step)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, page(c.text), false, "C11")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC12Images(t *testing.T) {
	t.Parallel()
	png := "\x89PNG"
	files := func(text string, extra map[string]string) map[string]string {
		f := page(text)
		f["site/docs/en/img/ok.png"] = png
		for k, v := range extra {
			f[k] = v
		}
		return f
	}
	expect(t, check(t, files("![A screenshot](../img/ok.png)\n", nil), false, "C12"))
	expect(t, check(t, files("![](../img/ok.png)\n", nil), false, "C12"), idxPath+":5: error: [C12] image: missing alt text")
	expect(t, check(t, files("![x](../img/none.png)\n", nil), false, "C12"), idxPath+":5: error: [C12] image: ../img/none.png does not exist (site/docs/en/img/none.png)")
	expect(t, check(t, files("![x](../img/a.jpg)\n", map[string]string{"site/docs/en/img/a.jpg": "x"}), false, "C12"), idxPath+":5: error: [C12] image: format \".jpg\" is not allowed (png, svg or webp)")
	expect(t, check(t, files("![x](https://example.com/a.png)\n", nil), false, "C12"), idxPath+":5: error: [C12] image: the path \"https://example.com/a.png\" must be relative to the page (images live under site/docs/en/img/)")
	expect(t, check(t, files("![x](/img/ok.png)\n", nil), false, "C12"), idxPath+":5: error: [C12] image: the path \"/img/ok.png\" must be relative to the page (images live under site/docs/en/img/)")
	big := strings.Repeat("x", 512<<10)
	expect(t, check(t, files("![x](../img/big.png)\n", map[string]string{"site/docs/en/img/big.png": big}), false, "C12"),
		idxPath+":5: error: [C12] image: site/docs/en/img/big.png is 512 KB (limit 300 KB)")
	mid := strings.Repeat("x", 250<<10)
	expect(t, check(t, files("![x](../img/mid.webp)\n", map[string]string{"site/docs/en/img/mid.webp": mid}), false, "C12"),
		idxPath+":5: warning: [C12] image: site/docs/en/img/mid.webp is 250 KB (aim for 200 KB or less)")
	expect(t, check(t, files(`<img src="../img/ok.png">`+"\n", nil), false, "C12"), idxPath+":5: error: [C12] image: missing alt text")
	expect(t, check(t, files(`<img src="../img/ok.png" alt="x">`+"\n", nil), false, "C12"))
}

func TestC13FrontMatter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
	}{
		{"ok", "---\nstub: true\ndescription: A page\n---\n\n# T\n", ""},
		{"duplicate", "---\nstub: true\nstub: true\n---\n\n# T\n", idxPath + ":3: error: [C13] front matter: duplicate key \"stub\""},
		{"unknown", "---\nfoo: 1\n---\n\n# T\n", idxPath + ":2: error: [C13] front matter: unknown key \"foo\" (allowed: stub, source_hash, description, search, hide)"},
		{"source hash in English", "---\nsource_hash: abc\n---\n\n# T\n", idxPath + ":2: error: [C13] front matter: source_hash belongs to translations only"},
		{"stub value", "---\nstub: yes\n---\n\n# T\n", idxPath + ":2: error: [C13] front matter: stub must be true or false, got \"yes\""},
		{"unterminated", "---\nstub: true\n\n# T\n", idxPath + ":1: error: [C13] front matter: front matter is not closed with \"---\""},
		{"malformed line", "---\nnot a pair\n---\n\n# T\n", idxPath + ":2: error: [C13] front matter: cannot parse \"not a pair\" (use flat \"key: value\" lines)"},
		{"second block", "---\nstub: true\n---\n\n---\nhide: x\n---\n\n# T\n", idxPath + ":4: error: [C13] front matter: a second front matter block follows the first; there can be only one, at the top"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := with(baseFiles(), map[string]string{"site/docs/en/tutorial/index.md": c.src})
			got := check(t, files, false, "C13")
			if c.want == "" {
				expect(t, got)
				return
			}
			expect(t, got, c.want)
		})
	}
}

func TestC16Stub(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{"site/docs/en/index.md": "---\nstub: true\n---\n\n# FastAPI Go\n"})
	expect(t, check(t, files, false, "C16"), "site/docs/en/index.md:1: info: [C16] stub: index.md is still a stub")
	expect(t, check(t, files, true, "C16"), "site/docs/en/index.md:1: error: [C16] stub: index.md is still a stub")
	expect(t, check(t, baseFiles(), true, "C16"))
}

func TestC17Config(t *testing.T) {
	t.Parallel()
	mk := func(old, repl string) map[string]string {
		return with(baseFiles(), map[string]string{"site/mkdocs.yml": strings.Replace(baseMkdocs, old, repl, 1)})
	}
	expect(t, check(t, baseFiles(), false, "C17"))
	expect(t, check(t, mk("https://acme.github.io/fastapi-go/", "https://example.org/"), false, "C17"),
		"site/mkdocs.yml:2: error: [C17] config: site_url must be https://acme.github.io/fastapi-go/ (go.mod: github.com/acme/fastapi-go)")
	expect(t, check(t, mk("repo_url: https://github.com/acme/fastapi-go", "repo_url: https://github.com/other/fastapi-go"), false, "C17"),
		"site/mkdocs.yml:3: error: [C17] config: repo_url must be https://github.com/acme/fastapi-go (go.mod: github.com/acme/fastapi-go)")
	expect(t, check(t, mk("  - search\n", "  - search\n  - macros:\n      x: 1\n"), false, "C17"),
		`site/mkdocs.yml:8: error: [C17] config: plugin "macros" is not allowed (only search; public-docs.md section 3.8)`)
	expect(t, check(t, mk("plugins:\n  - search\n", ""), false, "C17"), "site/mkdocs.yml: error: [C17] config: plugins must list search")
	expect(t, check(t, mk("theme:\n", "INHERIT: x.yml\ndocs_dir: docs\nsite_dir: out\ntheme:\n  custom_dir: o\n"), false, "C17"),
		"site/mkdocs.yml:4: error: [C17] config: the base configuration must not set INHERIT (docsmacro stage writes it into each language's mkdocs.yml)",
		"site/mkdocs.yml:5: error: [C17] config: the base configuration must not set docs_dir (docsmacro stage writes it into each language's mkdocs.yml)",
		"site/mkdocs.yml:6: error: [C17] config: the base configuration must not set site_dir (docsmacro stage writes it into each language's mkdocs.yml)",
		"site/mkdocs.yml:8: error: [C17] config: the base configuration must not set theme.custom_dir (docsmacro stage writes it)")
	expect(t, check(t, with(baseFiles(), map[string]string{"go.mod": "module example.com/x\n"}), false, "C17"),
		"go.mod: error: [C17] config: go.mod has no module github.com/<owner>/<repo> line; cannot check site_url and repo_url")
}
