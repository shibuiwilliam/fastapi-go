package docsfmt

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFencesAndKinds(t *testing.T) {
	t.Parallel()
	src := "---\nstub: true\n---\n\n# Title\n\ntext\n\n```go hl_lines=\"1\"\nx := 1\n```\n\n````text\n```\nnested\n```\n````\n\n~~~sh\nls\n~~~\nafter\n"
	d := Parse(src)
	want := map[int]LineKind{
		1: LineFront, 3: LineFront, 5: LineText, 9: LineFenceOpen, 10: LineFenceBody, 11: LineFenceClose,
		13: LineFenceOpen, 14: LineFenceBody, 16: LineFenceBody, 17: LineFenceClose, 19: LineFenceOpen, 21: LineFenceClose, 22: LineText,
	}
	for n, k := range want {
		if got := d.Lines[n-1].Kind; got != k {
			t.Errorf("line %d kind = %d, want %d (%q)", n, got, k, d.Lines[n-1].Text)
		}
	}
	if d.Lines[8].Lang != "go" || d.Lines[12].Lang != "text" || d.Lines[18].Lang != "sh" {
		t.Errorf("languages: %q %q %q", d.Lines[8].Lang, d.Lines[12].Lang, d.Lines[18].Lang)
	}
	if d.UnclosedFence != 0 {
		t.Errorf("UnclosedFence = %d", d.UnclosedFence)
	}
}

func TestParseUnclosedFenceAndBlocks(t *testing.T) {
	t.Parallel()
	d := Parse("# T\n\n```go\ncode\n")
	if d.UnclosedFence != 3 {
		t.Errorf("UnclosedFence = %d, want 3", d.UnclosedFence)
	}
	d = Parse("# T\n\n/// note\ntext\n")
	if d.UnbalancedBlock == 0 {
		t.Errorf("an unclosed /// block must be reported")
	}
	d = Parse("# T\n\n///\n")
	if d.UnbalancedBlock != 3 {
		t.Errorf("UnbalancedBlock = %d, want 3", d.UnbalancedBlock)
	}
	d = Parse("# T\n\n/// note\ntext\n///\n")
	if d.UnbalancedBlock != 0 {
		t.Errorf("a balanced block is reported: %d", d.UnbalancedBlock)
	}
}

func TestParseInlineBacktickFenceIsNotAFence(t *testing.T) {
	t.Parallel()
	d := Parse("```code``` in a line\nnext\n")
	if d.Lines[0].Kind != LineText || d.UnclosedFence != 0 {
		t.Errorf("``` followed by code and ``` is inline code, got kind %d, unclosed %d", d.Lines[0].Kind, d.UnclosedFence)
	}
}

func TestHeadings(t *testing.T) {
	t.Parallel()
	d := Parse("# Title\n\n## Run it { #run-it }\n\n```md\n## not a heading\n```\n\n### Sub { #sub .x }\n####### no\n")
	got := d.Headings()
	want := []Heading{{1, "Title", "", 1}, {2, "Run it", "run-it", 3}, {3, "Sub", "sub", 9}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("headings = %+v, want %+v", got, want)
	}
}

func TestSectionAndFastAPIBlock(t *testing.T) {
	t.Parallel()
	d := Parse("# T\n\n## Differences from FastAPI { #differences-from-fastapi }\n\ntext\n\n/// fastapi | FastAPI\nPython\n///\nafter\n")
	if d.Lines[4].H2 != "differences-from-fastapi" {
		t.Errorf("H2 = %q", d.Lines[4].H2)
	}
	if !d.Lines[7].InFastAPI {
		t.Errorf("line 8 is inside /// fastapi")
	}
	if d.Lines[9].InFastAPI {
		t.Errorf("line 10 is after the block")
	}
}

func TestLinksAndImages(t *testing.T) {
	t.Parallel()
	d := Parse("See [body](../tutorial/body.md#run-it) and `[no](x.md)` and ![alt text](img/a.png \"t\").\n<a href=\"x.md\">h</a> <img src=\"i.png\">\n```\n[skip](skip.md)\n```\n")
	var got []string
	for _, l := range d.Links() {
		got = append(got, l.Dest)
	}
	want := []string{"../tutorial/body.md#run-it", "img/a.png", "x.md", "i.png"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dests = %v, want %v", got, want)
	}
	links := d.Links()
	if !links[1].Image || links[1].Text != "alt text" {
		t.Errorf("image: %+v", links[1])
	}
	if links[3].HasAlt {
		t.Errorf("img without alt: %+v", links[3])
	}
}

func TestMaskInlineCode(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a `b` c":      "a     c",
		"``a`b`` c":    strings.Repeat(" ", 7) + " c",
		"unclosed `x":  "unclosed `x",
		"no code":      "no code",
		"`a` and `b`":  "    and    ",
		"`` ` `` x":    strings.Repeat(" ", 7) + " x",
		"``` `` ``` y": strings.Repeat(" ", 10) + " y",
	}
	for in, want := range cases {
		if got := MaskInlineCode(in); got != want || len(got) != len(in) {
			t.Errorf("MaskInlineCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFrontMatter(t *testing.T) {
	t.Parallel()
	d := Parse("---\nstub: true\nsource_hash: \"abc123\"\n# comment\n---\n\n# T\n")
	if d.Front == nil || d.Front.EndLine != 5 || len(d.Front.Entries) != 2 {
		t.Fatalf("front = %+v", d.Front)
	}
	if v, _ := d.Front.Get("source_hash"); v != "abc123" {
		t.Errorf("source_hash = %q", v)
	}
	if got := Parse("---\nkey\n---\n").Front.Problems; len(got) != 1 {
		t.Errorf("a line without a colon must be a problem, got %v", got)
	}
	if got := Parse("---\na: 1\n").Front.Problems; len(got) != 1 || !strings.Contains(got[0].Msg, "not closed") {
		t.Errorf("unterminated front matter: %v", got)
	}
	if !Parse("---\na: 1\n---\n\n---\nb: 2\n---\n").Front.Second {
		t.Errorf("a second block must be detected")
	}
	if Parse("# no front matter\n").Front != nil {
		t.Errorf("no front matter expected")
	}
}

func TestSourceHash(t *testing.T) {
	t.Parallel()
	a := SourceHash("---\nstub: true\n---\n\n# T\n\nbody  \n")
	b := SourceHash("# T\r\n\r\nbody\r\n\r\n")
	if a != b {
		t.Errorf("the hash must ignore front matter, CRLF, trailing spaces and blank edges: %s != %s", a, b)
	}
	if len(a) != 12 {
		t.Errorf("hash length = %d", len(a))
	}
	if a == SourceHash("# T\n\nbody2\n") {
		t.Errorf("different content must change the hash")
	}
}

func TestSetFrontMatterKey(t *testing.T) {
	t.Parallel()
	got := SetFrontMatterKey("---\nstub: true\nsource_hash: old\n---\n\n# T\n", "source_hash", "new")
	if want := "---\nstub: true\nsource_hash: new\n---\n\n# T\n"; got != want {
		t.Errorf("replace:\n%q\nwant\n%q", got, want)
	}
	got = SetFrontMatterKey("---\nstub: true\n---\n# T\n", "source_hash", "x")
	if want := "---\nstub: true\nsource_hash: x\n---\n# T\n"; got != want {
		t.Errorf("add:\n%q\nwant\n%q", got, want)
	}
	got = SetFrontMatterKey("# T\n", "source_hash", "x")
	if want := "---\nsource_hash: x\n---\n\n# T\n"; got != want {
		t.Errorf("new block:\n%q\nwant\n%q", got, want)
	}
}
