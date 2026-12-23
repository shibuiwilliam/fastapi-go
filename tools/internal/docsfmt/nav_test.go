package docsfmt

import (
	"reflect"
	"strings"
	"testing"
)

const navSample = `site_name: X
nav:
  - FastAPI Go: index.md
  - features.md
  - Learn:
    - learn/index.md
    - Tutorial - User Guide:
      - tutorial/index.md
      - Dependencies:
        - tutorial/dependencies/index.md
    - quickstart.md
  # a comment
  - release-notes.md

extra_css:
  - css/custom.css
`

func TestParseNav(t *testing.T) {
	t.Parallel()
	es, problems, found := ParseNav(navSample)
	if !found || len(problems) != 0 {
		t.Fatalf("found = %v, problems = %v", found, problems)
	}
	wantPages := []string{"index.md", "features.md", "learn/index.md", "tutorial/index.md", "tutorial/dependencies/index.md", "quickstart.md", "release-notes.md"}
	if got := NavPages(es); !reflect.DeepEqual(got, wantPages) {
		t.Errorf("pages = %v", got)
	}
	if got := NavSections(es); !reflect.DeepEqual(got, []string{"Learn", "Tutorial - User Guide", "Dependencies"}) {
		t.Errorf("sections = %v", got)
	}
	if es[0].Title != "FastAPI Go" || es[0].Path != "index.md" {
		t.Errorf("home entry = %+v", es[0])
	}
	if es[7].Depth != 3 || es[7].Path != "tutorial/dependencies/index.md" {
		t.Errorf("entry = %+v", es[7])
	}
}

func TestParseNavProblems(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"titled page":      "nav:\n  - Title: page.md\n",
		"url":              "nav:\n  - https://example.com\n",
		"odd indent":       "nav:\n   - a.md\n",
		"jump":             "nav:\n  - a.md\n      - b.md\n",
		"child of a page":  "nav:\n  - a.md\n    - b.md\n",
		"not a list":       "nav:\n  a: b.md\n",
		"inline":           "nav: [a.md]\n",
		"quoted":           "nav:\n  - \"a.md\"\n",
		"section no colon": "nav:\n  - Section\n",
	}
	for name, src := range cases {
		_, problems, _ := ParseNav(src)
		if len(problems) == 0 {
			t.Errorf("%s: want a problem", name)
			continue
		}
		if !strings.Contains(problems[0].Msg, "unsupported YAML at site/mkdocs.yml:") {
			t.Errorf("%s: msg = %q", name, problems[0].Msg)
		}
	}
	if _, _, found := ParseNav("site_name: x\n"); found {
		t.Errorf("no nav: must report not found")
	}
}

func TestRenderNavTranslatesSections(t *testing.T) {
	t.Parallel()
	es, _, _ := ParseNav(navSample)
	got := RenderNav(es, map[string]string{"Learn": "学ぶ", "Dependencies": "依存: 性", "Tutorial - User Guide": ""})
	for _, want := range []string{"nav:\n  - FastAPI Go: index.md\n", "  - 学ぶ:\n", "    - Tutorial - User Guide:\n", `      - "依存: 性":` + "\n", "        - tutorial/dependencies/index.md\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("nav lacks %q:\n%s", want, got)
		}
	}
	// the rendered nav parses back to the same structure
	again, problems, _ := ParseNav(RenderNav(es, nil))
	if len(problems) != 0 || !reflect.DeepEqual(NavPages(again), NavPages(es)) {
		t.Errorf("round trip: %v %v", problems, NavPages(again))
	}
}
