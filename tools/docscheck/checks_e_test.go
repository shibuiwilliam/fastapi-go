package main

import (
	"strings"
	"testing"
)

const (
	c18Begin = "<!-- docsmacro:begin {* examples/body/main.go region[item] *} -->"
	c18End   = "<!-- docsmacro:end -->"
	c18Block = "```go\ntype Item struct {\n\tName string\n}\n```"
)

func TestC18Readme(t *testing.T) {
	t.Parallel()
	good := "# FastAPI Go\n\nText.\n\n" + c18Begin + "\n" + c18Block + "\n" + c18End + "\n"
	cases := []struct {
		name   string
		readme string // "" means no README
		want   []string
	}{
		{"no README", "", nil},
		{"no markers", "# FastAPI Go\n\n```go\nhand written\n```\n", nil},
		{"current", good, nil},
		{"markers in a fence are not markers", "# T\n\n```text\n" + c18Begin + "\n```\n", nil},
		{"stale", strings.Replace(good, "Name string", "Title string", 1),
			[]string{`README.md:5: error: [C18] readme: the block differs from {* examples/body/main.go region[item] *}; run "go run ./tools/docsmacro readme"`}},
		{"empty block", "# T\n\n" + c18Begin + "\n" + c18End + "\n",
			[]string{`README.md:3: error: [C18] readme: the block differs from {* examples/body/main.go region[item] *}; run "go run ./tools/docsmacro readme"`}},
		{"missing end", "# T\n\n" + c18Begin + "\n" + c18Block + "\n",
			[]string{"README.md:3: error: [C18] readme: docsmacro:begin is never closed with docsmacro:end"}},
		{"end without begin", "# T\n\n" + c18End + "\n",
			[]string{"README.md:3: error: [C18] readme: docsmacro:end without a docsmacro:begin"}},
		{"nested", "# T\n\n" + c18Begin + "\n" + c18Begin + "\n" + c18End + "\n",
			[]string{"README.md:4: error: [C18] readme: docsmacro:begin inside the block that begins at line 3; blocks cannot be nested"}},
		{"unknown region", "# T\n\n<!-- docsmacro:begin {* examples/body/main.go region[nope] *} -->\n" + c18End + "\n",
			[]string{`README.md:3: error: [C18] readme: include: region "nope" not defined in examples/body/main.go (defined: item, main)`}},
		{"target outside the roots", "# T\n\n<!-- docsmacro:begin {* cmd/main.go *} -->\n" + c18End + "\n",
			[]string{`README.md:3: error: [C18] readme: include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md (got "cmd/main.go")`}},
	}
	for _, tc := range cases {
		files := baseFiles()
		if tc.readme != "" {
			files["README.md"] = tc.readme
		}
		got := check(t, files, false, "C18")
		expect(t, got, tc.want...)
	}
}

func TestC19InternalIDs(t *testing.T) {
	t.Parallel()
	page := func(body string) map[string]string {
		return with(baseFiles(), map[string]string{"site/docs/en/tutorial/body.md": "# Request Body\n\n" + body + "\n"})
	}
	ng := []struct{ name, body, id string }{
		{"decision", "See D-109 for details.", "D-109"},
		{"task", "Done in P13-10.", "P13-10"},
		{"short task", "Done in P9-01.", "P9-01"},
		{"harness task", "The PH-12 task.", "PH-12"},
		{"question", "Open question Q-17.", "Q-17"},
		{"risk", "Risk R-12 applies.", "R-12"},
		{"design symbol L", "Rule L-5 says so.", "L-5"},
		{"design symbol G", "(G-4)", "G-4"},
		{"design symbol U", "U-1", "U-1"},
		{"design symbol AR", "AR-1 and more", "AR-1"},
		{"design symbol RPC", "RPC-3", "RPC-3"},
		{"design symbol C", "C-1", "C-1"},
		{"in a link text", "[D-084](x.md)", "D-084"},
		{"in a table", "| a | D-001 |", "D-001"},
		{"in a heading", "## About D-110 { #about }", "D-110"},
		{"next to Japanese text", "D-109を参照", "D-109"},
		{"after a code span", "`x` D-109", "D-109"},
	}
	for _, tc := range ng {
		got := check(t, page(tc.body), false, "C19")
		want := `site/docs/en/tutorial/body.md:` + lineOf(page(tc.body)["site/docs/en/tutorial/body.md"], tc.id) +
			`: error: [C19] internal-ids: internal ID "` + tc.id + `" in a public page; describe the decision instead (contributing-docs.md section 2.3)`
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: got %q\nwant %q", tc.name, got, want)
		}
	}

	words := []struct{ body, word string }{{"A T1 check.", "T1"}, {"Risk R2 changes.", "R2"}, {"The harness-report block.", "harness-report"}}
	for _, tc := range words {
		got := check(t, page(tc.body), false, "C19")
		if len(got) != 1 || !strings.Contains(got[0], ": warning: [C19] internal-ids: ") || !strings.Contains(got[0], `"`+tc.word+`"`) {
			t.Errorf("%q: %q", tc.word, got)
		}
	}
}

func lineOf(src, needle string) string {
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, needle) {
			return itoa(i + 1)
		}
	}
	return "0"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestC19AllowsWhatLooksSimilarOrIsExempt(t *testing.T) {
	t.Parallel()
	body := strings.Join([]string{
		"Words: UTF-8, HTTP/2, RFC-7230, T-shirt, ATR-1, SHA-256, P2P-12, D-1234, gRPC-1, TLS-1.3, HTTP-2.",
		"Code: `D-109` and ``P13-10`` and `T1`.",
		"A comment: <!-- D-109 is the reason --> and text.",
		"<!-- a multi-line",
		"comment about PH-12 and Q-17",
		"-->",
		"```text",
		"D-109 in a code block, T2, R1",
		"```",
		"```go",
		"// P13-10",
		"```",
		"Lowercase ids like d-109 and anchors #r-1 are not IDs.",
		"{* examples/body/main.go region[item] title[\"D-109.go\"] *}",
	}, "\n")
	files := with(baseFiles(), map[string]string{
		"site/docs/en/tutorial/body.md": "---\ndescription: D-109 in front matter\n---\n\n# Request Body\n\n" + body + "\n",
	})
	expect(t, check(t, files, false, "C19"))
}

func TestC19SkipsTheGeneratedReferenceIndexButNotTheRest(t *testing.T) {
	t.Parallel()
	page := "# fastapi Package\n\nHand-written R-1 text.\n\n<!-- docsref:start -->\n| `fastapi.App` | `type App` | Documented in D-109. |\n<!-- docsref:end -->\n\nAfter P13-10.\n"
	files := with(baseFiles(), map[string]string{"site/docs/en/reference/fastapi.md": page})
	got := check(t, files, false, "C19")
	expectContains(t, got, "reference/fastapi.md:3: error: [C19] internal-ids: internal ID \"R-1\"", "reference/fastapi.md:9: error: [C19] internal-ids: internal ID \"P13-10\"")
}

func TestC19RootFiles(t *testing.T) {
	t.Parallel()
	files := baseFiles()
	for _, f := range []string{"README.md", "CONTRIBUTING.md", "SECURITY.md", "CODE_OF_CONDUCT.md", "NOTICE"} {
		files[f] = "# T\n\nSee Q-17.\n\n```text\nD-109\n```\n"
	}
	got := check(t, files, false, "C19")
	want := []string{
		"CODE_OF_CONDUCT.md:3: error: [C19] internal-ids: internal ID \"Q-17\"",
		"CONTRIBUTING.md:3: error: [C19] internal-ids: internal ID \"Q-17\"",
		"NOTICE:3: error: [C19] internal-ids: internal ID \"Q-17\"",
		"README.md:3: error: [C19] internal-ids: internal ID \"Q-17\"",
		"SECURITY.md:3: error: [C19] internal-ids: internal ID \"Q-17\"",
	}
	expectContains(t, got, want...)
}

func TestC19ChangelogOnlyInTheReleasesRegion(t *testing.T) {
	t.Parallel()
	// no region: the file is not a public text yet
	files := with(baseFiles(), map[string]string{"CHANGELOG.md": "# Changelog\n\nD-109\n"})
	expect(t, check(t, files, false, "C19"))
	files["CHANGELOG.md"] = "# Changelog\n\nIntro D-109.\n\n<!--docs:start releases-->\n## 0.1.0 - 2026-01-01\n\n- Fixed P13-10.\n\n<!--docs:end releases-->\n\nFooter Q-17.\n"
	expectContains(t, check(t, files, false, "C19"), `CHANGELOG.md:8: error: [C19] internal-ids: internal ID "P13-10"`)
}

func TestC19OtherLanguageTrees(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{"site/docs/ja/tutorial/body.md": "# リクエストボディ\n\nD-109を参照。\n"})
	expectContains(t, check(t, files, false, "C19"), `site/docs/ja/tutorial/body.md:3: error: [C19] internal-ids: internal ID "D-109"`)
}

const baseMakefile = `.PHONY: test docs-check

DOCS_LANG ?= en
VERSION := 1

test: ## run
	go test ./...

docs-check docs-ref: ## docs
	go run ./tools/docscheck

verify: test docs-check
	@echo ok

%.o: %.c
	cc $<
`

func TestC20MakeTargets(t *testing.T) {
	t.Parallel()
	page := func(body string) map[string]string {
		return with(baseFiles(), map[string]string{
			"Makefile":                      baseMakefile,
			"site/docs/en/tutorial/body.md": "# Request Body\n\n" + body + "\n",
		})
	}
	ok := []string{
		"Run `make test` and `make docs-check docs-ref`.",
		"```sh\nmake verify\nmake test\nmake -j4 test\nmake -C . test\nmake test VAR=value\nmake VAR=value test\nmake test && make verify\nmake docs-ref # regenerate\n```",
		"The word make alone, `make`, and `make` the verb. Also `makefile` and `go run ./tools/make test`.",
		"```text\nmake nonsense\n```",
		"```sh\ncd x && make nonsense\ngo build\n```", // only a line that starts with make is checked
		"A comment: <!-- `make nonsense` -->",
	}
	for _, body := range ok {
		if got := check(t, page(body), false, "C20"); len(got) != 0 {
			t.Errorf("%q: %q", body, got)
		}
	}
	ng := []struct{ body, want string }{
		{"Run `make docs-build`.", `site/docs/en/tutorial/body.md:3: error: [C20] make: "make docs-build" is not a Makefile target`},
		{"```sh\nmake test\nmake nothing-like-it\n```", `site/docs/en/tutorial/body.md:5: error: [C20] make: "make nothing-like-it" is not a Makefile target`},
		{"```sh\nmake test bogus\n```", `site/docs/en/tutorial/body.md:4: error: [C20] make: "make bogus" is not a Makefile target`},
		{"`make -j4 docs-chek`", `site/docs/en/tutorial/body.md:3: error: [C20] make: "make docs-chek" is not a Makefile target (did you mean "docs-check"?)`},
		{"```sh\nmake -C . vrify\n```", `[C20] make: "make vrify" is not a Makefile target (did you mean "verify"?)`},
	}
	for _, tc := range ng {
		got := check(t, page(tc.body), false, "C20")
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%q: got %q\nwant %q", tc.body, got, tc.want)
		}
	}
}

func TestC20RootFilesAndMissingMakefile(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"Makefile":        baseMakefile,
		"README.md":       "# T\n\nRun `make nope`.\n",
		"CONTRIBUTING.md": "# C\n\n```sh\nmake nope2\n```\n",
		"SECURITY.md":     "# S\n\n`make nope3`\n", // not a checked file
	})
	expectContains(t, check(t, files, false, "C20"),
		`CONTRIBUTING.md:4: error: [C20] make: "make nope2"`,
		`README.md:3: error: [C20] make: "make nope"`)
	// without a Makefile there is nothing to compare with
	delete(files, "Makefile")
	expect(t, check(t, files, false, "C20"))
}
