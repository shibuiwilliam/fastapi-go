package docsfmt

import "testing"

// The parsers read files that people edit; none may panic, loop or return
// garbage positions for any input (CLAUDE.md section 12: parsers have fuzz tests).

func FuzzParseDirective(f *testing.F) {
	for _, s := range []string{
		"{* examples/body/main.go region[item] hl[2,5:7] title[\"x.go\"] *}", "{* @fastapi *}", "{*", "{**}", "  {* a hl[ *}",
		`{* a title["]"] *}`, "{* a case[x] show[request,response] headers[*] path[$.a.b[0]] *}",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseDirective(s)
		if d != nil && err == nil && d.Target == "" {
			t.Fatalf("empty target without an error for %q", s)
		}
		if d != nil && err == nil {
			for _, o := range d.Options {
				if o.Name == OptHl {
					_, _ = ParseHl(o.Value)
				}
			}
		}
	})
}

func FuzzParseMarkdown(f *testing.F) {
	for _, s := range []string{
		"---\nstub: true\n---\n# T\n\n```go\nx\n```\n", "```\nunclosed", "/// note\n///\n///\n", "## H { #id }\n[a](b) ![c](d)\n", "`a` ``b`c`` `",
		"---\n", "~~~~\n```\n~~~~\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d := Parse(s)
		_ = d.Headings()
		_ = d.Links()
		_ = SourceHash(s)
		if got := MaskInlineCode(s); len(got) != len(s) {
			t.Fatalf("MaskInlineCode changed the length: %d != %d", len(got), len(s))
		}
		_ = SetFrontMatterKey(s, "source_hash", "x")
	})
}

func FuzzParseSource(f *testing.F) {
	for _, s := range []string{"//docs:start a\nx\n//docs:end a\n", "//docs:start a\n//docs:start b\n//docs:end a\n", "#docs:end x", "<!--docs:start x-->"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, p := range []string{"a.go", "a.yaml", "a.html", "a.weird"} {
			src, err := ParseSource(p, []byte(s))
			if err != nil || src == nil {
				continue
			}
			for _, n := range src.RegionNames() {
				if sn, err := src.Snippet([]string{n}); err == nil && sn.CodeLines() == 0 {
					t.Fatalf("an accepted snippet has no code lines")
				}
			}
			if _, err := src.Snippet(nil); err != nil {
				t.Fatalf("whole file: %v", err)
			}
		}
	})
}

func FuzzParseNavAndTables(f *testing.F) {
	for _, s := range []string{"nav:\n  - a.md\n  - S:\n    - b.md\n", "nav:\n - a.md", "<!-- docscheck:pages:begin -->\n| a |\n<!-- docscheck:pages:end -->", "### 3.1 tutorial\n| 1 | `a.md` | x | Done |"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		es, _, _ := ParseNav(s)
		again, problems, _ := ParseNav(RenderNav(es, nil))
		if len(problems) != 0 || len(again) != len(es) {
			t.Fatalf("a parsed nav does not survive rendering: %v (%d != %d)", problems, len(again), len(es))
		}
		_, _ = ParsePageTables(s)
		_ = ParseCompat(s)
		_ = ParseTSV(s)
	})
}

func FuzzJSON(f *testing.F) {
	for _, s := range []string{`{"a":[1,2.0,{"b":null}]}`, `[`, `"x"`, `{"a":1}{`, `1e400`} {
		f.Add(s, "$.a[0]")
	}
	f.Fuzz(func(t *testing.T, data, path string) {
		v, err := ParseJSON([]byte(data))
		if err != nil {
			return
		}
		out := FormatJSON(v)
		again, err := ParseJSON([]byte(out))
		if err != nil {
			t.Fatalf("formatted JSON does not parse: %v\n%s", err, out)
		}
		if CompactJSON(again) != CompactJSON(v) {
			t.Fatalf("formatting changed the document")
		}
		_, _ = SelectJSON(v, path)
	})
}
