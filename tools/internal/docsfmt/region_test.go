package docsfmt

import (
	"reflect"
	"strings"
	"testing"
)

const goSample = `package main

// Item is the request body.
//
//docs:start item
type Item struct {
	Name string
}

//docs:end item

func main() {
	//docs:start body
	if true {
		x := 1
		_ = x
	}
	//docs:end body
}

//docs:start outer
func a() {
	//docs:start inner
	b()
	//docs:end inner
}

//docs:end outer
`

func TestParseSourceRegions(t *testing.T) {
	t.Parallel()
	s, err := ParseSource("examples/x/main.go", []byte(goSample))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.RegionNames(), []string{"body", "inner", "item", "outer"}; !reflect.DeepEqual(got, want) {
		t.Errorf("regions = %v, want %v", got, want)
	}
	if r := s.Regions["item"]; r.Start != 5 || r.End != 10 {
		t.Errorf("item = %+v", r)
	}
}

func TestSnippetDedentAndTrim(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("a.go", []byte(goSample))
	sn, err := s.Snippet([]string{"body"})
	if err != nil {
		t.Fatal(err)
	}
	want := "if true {\n\tx := 1\n\t_ = x\n}"
	if sn.Text() != want {
		t.Errorf("body = %q, want %q", sn.Text(), want)
	}
	sn, _ = s.Snippet([]string{"item"})
	if sn.Text() != "type Item struct {\n\tName string\n}" {
		t.Errorf("item = %q", sn.Text())
	}
}

func TestSnippetNestedDropsInnerMarkers(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("a.go", []byte(goSample))
	sn, err := s.Snippet([]string{"outer"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sn.Text(), "docs:") {
		t.Errorf("marker lines must not appear: %q", sn.Text())
	}
	if want := "func a() {\n\tb()\n}"; sn.Text() != want {
		t.Errorf("outer = %q, want %q", sn.Text(), want)
	}
}

func TestSnippetMultipleRegionsAndHl(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("a.go", []byte(goSample))
	sn, err := s.Snippet([]string{"item", "body"})
	if err != nil {
		t.Fatal(err)
	}
	if got := sn.Lines[3]; !got.Ellipsis || got.Text != "// ..." {
		t.Errorf("line 4 = %+v, want the ellipsis line", got)
	}
	if sn.CodeLines() != 7 {
		t.Errorf("CodeLines = %d, want 7", sn.CodeLines())
	}
	// hl numbers skip the ellipsis line: code line 4 is the first line of "body"
	// which is output line 5.
	if got := sn.OutputLine(4); got != 5 {
		t.Errorf("OutputLine(4) = %d, want 5", got)
	}
	if sn.OutputLine(8) != 0 {
		t.Errorf("OutputLine(8) must be 0")
	}
}

func TestSnippetWholeFileHasNoMarkers(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("a.go", []byte(goSample))
	sn, err := s.Snippet(nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sn.Text(), "docs:") || !strings.HasPrefix(sn.Text(), "package main") {
		t.Errorf("whole file:\n%s", sn.Text())
	}
}

func TestSnippetRegionNotFound(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("examples/body/main.go", []byte(goSample))
	_, err := s.Snippet([]string{"tutorial9"})
	want := `region "tutorial9" not defined in examples/body/main.go (defined: body, inner, item, outer)`
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestParseSourceErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"duplicate":    {"//docs:start a\n//docs:end a\n//docs:start a\n//docs:end a\n", "defined twice"},
		"unclosed":     {"//docs:start a\nx\n", "never closed"},
		"unopened":     {"x\n//docs:end a\n", "no matching"},
		"overlap":      {"//docs:start a\n//docs:start b\n//docs:end a\n//docs:end b\n", "overlaps"},
		"bad name":     {"//docs:start Bad_Name\n", "malformed"},
		"no name":      {"//docs:start\n", "malformed"},
		"wrong closer": {"//docs:start a\n//docs:end b\n", "no matching"},
	}
	for name, c := range cases {
		_, err := ParseSource("a.go", []byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.want)
		}
	}
}

func TestMarkerStyles(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a.yaml":     "#docs:start x\nkey: 1\n#docs:end x\n",
		"Dockerfile": "#docs:start x\nFROM scratch\n#docs:end x\n",
		"a.html":     "<!--docs:start x-->\n<p>1</p>\n<!--docs:end x-->\n",
		"a.md":       "<!-- docs:start x -->\ntext\n<!-- docs:end x -->\n",
		"a.proto":    "//docs:start x\nmessage A {}\n//docs:end x\n",
		"a.graphql":  "#docs:start x\ntype A\n#docs:end x\n",
		"a.unknown":  "//docs:start x\nbody\n//docs:end x\n",
	}
	for name, src := range cases {
		s, err := ParseSource(name, []byte(src))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, ok := s.Regions["x"]; !ok {
			t.Errorf("%s: region x not found", name)
		}
	}
	// A hash marker in a Go file is not a marker; it is reported as malformed
	// only when it looks like one with a bad name.
	s, err := ParseSource("a.go", []byte("// not a marker\nx := \"#docs:start y\"\n"))
	if err != nil || len(s.Regions) != 0 {
		t.Errorf("a code line that contains a marker string is not a marker: %v %v", s, err)
	}
}

func TestEmptyRegion(t *testing.T) {
	t.Parallel()
	s, _ := ParseSource("a.go", []byte("//docs:start a\n\n//docs:end a\n"))
	if _, err := s.Snippet([]string{"a"}); err == nil {
		t.Errorf("an empty region must be an error")
	}
}

func TestLangOf(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a.go": "go", "a.json": "json", "a.yaml": "yaml", "a.yml": "yaml", "a.toml": "toml", "a.proto": "proto",
		"a.graphql": "graphql", "a.html": "html", "a.sh": "sh", "Dockerfile": "dockerfile", "x/Dockerfile": "dockerfile", "a.txt": "text", "a.weird": "text",
	}
	for in, want := range cases {
		if got := langOf(in); got != want {
			t.Errorf("langOf(%q) = %q, want %q", in, got, want)
		}
	}
}
