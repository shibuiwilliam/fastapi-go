package main

import "testing"

const bodyPath = "site/docs/en/tutorial/body.md"

// body returns the base files with the page tutorial/body.md replaced.
func body(page string) map[string]string {
	return with(baseFiles(), map[string]string{bodyPath: page})
}

const bodyHead = "# Request Body\n\nSend JSON.\n\n## Run it { #run-it }\n\n"
const bodyTail = "\n## Differences from FastAPI { #differences-from-fastapi }\n\n{* @fastapi *}\n\n* **Tags.** x\n"

func TestC01Include(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		line string
		want string
	}{
		{"region missing", "{* examples/body/main.go region[tutorial9] *}", `include: region "tutorial9" not defined in examples/body/main.go (defined: item, main)`},
		{"hl outside", "{* examples/body/main.go region[item] hl[12] *}", "include: hl[12] is outside the snippet (3 lines)"},
		{"root not allowed", "{* docs/design/api.md *}", "include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md (got \"docs/design/api.md\")"},
		{"dotdot", "{* examples/../go.mod *}", "include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md (got \"examples/../go.mod\")"},
		{"file missing", "{* examples/body/nope.go *}", "include: examples/body/nope.go does not exist"},
		{"unknown option", "{* examples/body/main.go regon[item] *}", "include: unknown option \"regon\" (known: region, hl, title, lang, full, case, show, headers, path)"},
		{"option for the wrong target", "{* examples/body/main.go case[ok] *}", "include: option case[...] is not valid for examples/body/main.go (allowed: region, hl, title, lang, full)"},
		{"bad hl", "{* examples/body/main.go region[item] hl[0] *}", "include: hl item \"0\" is not a line number (1-based) or a range a:b"},
		{"unknown builtin", "{* @matrx *}", "include: unknown built-in \"@matrx\" (use @fastapi or @matrix)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, body(bodyHead+c.line+"\n"+bodyTail), false, "C01")
			expect(t, got, bodyPath+":7: error: [C01] "+c.want)
		})
	}
}

func TestC01UnterminatedDirectiveAndFences(t *testing.T) {
	t.Parallel()
	got := check(t, body(bodyHead+"{* examples/body/main.go region[item]\n\n```markdown\n{* examples/body/nope.go *}\n```\n"+bodyTail), false, "C01")
	expect(t, got, bodyPath+":7: error: [C01] include: a directive must be on one line and end with *}: {* examples/body/main.go region[item]")
}

func TestC01BrokenMarkersInExamples(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{"examples/body/main.go": "package main\n\n//docs:start item\nx\n//docs:start item\ny\n//docs:end item\n"})
	got := check(t, files, false, "C01")
	expect(t, got,
		`examples/body/main.go:5: error: [C01] include: region "item" is defined twice`,
		bodyPath+`:7: error: [C01] include: examples/body/main.go:5: region "item" is defined twice`,
	)
}

func TestC01Snippets(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"site/snippets/en/ok.md":  "Text.\n\n{* examples/body/main.go region[item] *}\n",
		"site/snippets/en/bad.md": "{* examples/body/main.go region[nope] *}\n",
		"site/snippets/ja/ja.md":  "{* @fastapi *}\n",
	})
	got := check(t, files, false, "C01")
	expect(t, got,
		`site/snippets/en/bad.md:1: error: [C01] include: region "nope" not defined in examples/body/main.go (defined: item, main)`,
		"site/snippets/ja/ja.md:1: error: [C01] include: @fastapi is only valid in a page of the site, not in a snippet",
	)
}

func TestC01SnippetIncludedFromPage(t *testing.T) {
	t.Parallel()
	files := with(baseFiles(), map[string]string{
		"site/snippets/en/run.md": "Run it.\n",
		bodyPath:                  bodyHead + "{* snippets/run.md *}\n\n{* snippets/missing.md *}\n" + bodyTail,
	})
	expect(t, check(t, files, false, "C01"), bodyPath+":9: error: [C01] include: snippet snippets/missing.md does not exist (looked in site/snippets/en/ and site/snippets/en/)")
}

func TestC02Golden(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, line, want string
	}{
		{"case typo", "{* compat/testdata/golden/body/001/responses.json case[okk] *}", `golden: case "okk" not found in compat/testdata/golden/body/001/responses.json (did you mean "ok"?)`},
		{"skipped", "{* compat/testdata/golden/body/001/responses.json case[skipped] *}", `golden: case "skipped" is skipped in compat/cases/body/001/scenario.json (intentional difference); its golden is not what FastAPI Go returns`},
		{"needs case", "{* compat/testdata/golden/body/001/responses.json *}", "golden: compat/testdata/golden/body/001/responses.json needs case[name]"},
		{"overlap", "{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}", "golden: $.components.schemas.Item overlaps a known OpenAPI difference ($.components.schemas.Item.properties.tags.default)"},
		{"path missing", "{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Nope] *}", "golden: path $.components.schemas.Nope: $.components.schemas has no key \"Nope\" (keys: Item, Other) (path $.components.schemas.Nope)"},
		{"needs path", "{* compat/testdata/golden/body/001/openapi.json *}", "golden: compat/testdata/golden/body/001/openapi.json needs path[$.json.path]"},
		{"no scenario", "{* compat/testdata/golden/other/001/responses.json case[a] *}", "include: compat/testdata/golden/other/001/responses.json does not exist"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, body(bodyHead+c.line+"\n"+bodyTail), false, "C02")
			if c.name == "no scenario" {
				// a missing golden file is an include error (C01)
				got = check(t, body(bodyHead+c.line+"\n"+bodyTail), false, "C01")
				expect(t, got, bodyPath+":7: error: [C01] "+c.want)
				return
			}
			expect(t, got, bodyPath+":7: error: [C02] "+c.want)
		})
	}
}

func TestC02LongOutputIsAWarning(t *testing.T) {
	t.Parallel()
	var big string
	for i := 0; i < 70; i++ {
		big += `"k` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `":1,`
	}
	big += `"z":1`
	files := with(baseFiles(), map[string]string{
		"compat/testdata/golden/body/001/openapi.json": `{"big":{` + big + `},"components":{"schemas":{"Other":{"type":"string"}}}}`,
		bodyPath: bodyHead + "{* compat/testdata/golden/body/001/openapi.json path[$.big] *}\n" + bodyTail,
	})
	expect(t, check(t, files, false, "C02"), bodyPath+":7: warning: [C02] golden: the output is 73 lines (limit 60); select less with case[...] or path[...]")
}
