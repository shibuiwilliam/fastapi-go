// Package docsfmt holds the parsers shared by tools/docsmacro (staging and
// expansion of the documentation sources) and tools/docscheck (their machine
// checks): a line-based Markdown scanner, the include directive grammar, the
// region markers of example files, the golden-file renderer, the nav of
// site/mkdocs.yml, the page tables of docs/design/public-docs.md appendix A and
// the compatibility matrix of docs/compat.md section 3.
//
// It is development tooling for the documentation site (standard library only;
// docs/design/public-docs.md sections 4 and 5). It is not a Markdown parser: it
// understands exactly the subset that the site's writing rules allow.
package docsfmt

import (
	"regexp"
	"strings"
)

// LineKind classifies a line of a Markdown file.
type LineKind uint8

// The kinds of line. Front matter lines and the lines of fenced code blocks
// are not prose: checks that look at prose skip everything but LineText.
const (
	LineText       LineKind = iota // prose (outside front matter and fences)
	LineFront                      // front matter, including the two "---" lines
	LineFenceOpen                  // the opening fence line
	LineFenceBody                  // a line inside a fenced block
	LineFenceClose                 // the closing fence line
)

// Line is one line of a Markdown file with the context the checks need.
type Line struct {
	N    int    // 1-based line number
	Text string // without the line terminator
	Kind LineKind
	// Lang is the language word of the fence (the first word of the info
	// string) for LineFenceOpen, LineFenceBody and LineFenceClose lines.
	Lang string
	// H2 is the explicit id of the nearest preceding h2 heading ("" before the
	// first one or when the heading has no id).
	H2 string
	// InFastAPI reports whether the line is inside a "/// fastapi" block.
	InFastAPI bool
}

// Heading is an ATX heading outside code fences.
type Heading struct {
	Level int
	Text  string // without the "{ #id }" suffix
	ID    string // explicit id, "" when none
	Line  int
}

// Doc is a scanned Markdown file.
type Doc struct {
	Front *FrontMatter // nil when the file has no front matter
	Lines []Line
	// UnclosedFence is the line number of a fence that is never closed (0 when
	// every fence is closed).
	UnclosedFence int
	// UnbalancedBlock is the line number of the first "///" that closes no
	// block, or of an opening "/// type" never closed (0 when balanced).
	UnbalancedBlock int
}

var (
	fenceRE     = regexp.MustCompile("^(\\s*)(`{3,}|~{3,})\\s*(.*)$")
	headingRE   = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(.+?)[ \t]*$`)
	headingIDRE = regexp.MustCompile(`\s*\{\s*#([A-Za-z0-9_-]+)[^}]*\}\s*$`)
	blockOpenRE = regexp.MustCompile(`^\s*///\s+([A-Za-z][A-Za-z0-9-]*)(\s*\|.*)?$`)
	blockEndRE  = regexp.MustCompile(`^\s*///\s*$`)
)

// SplitLines splits src at "\n" and drops a trailing "\r" of each line. A
// final newline does not produce an empty last line.
func SplitLines(src string) []string {
	if src == "" {
		return nil
	}
	lines := strings.Split(src, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// Parse scans a Markdown file: front matter, fenced code blocks (``` and ~~~,
// any length of at least three), the h2 section each line belongs to and the
// "/// fastapi" admonition blocks.
func Parse(src string) *Doc {
	raw := SplitLines(src)
	d := &Doc{Lines: make([]Line, len(raw))}
	for i, t := range raw {
		d.Lines[i] = Line{N: i + 1, Text: t}
	}
	start := 0
	if fm := parseFront(raw); fm != nil {
		d.Front = fm
		end := fm.EndLine
		if end == 0 { // unterminated: everything is front matter
			end = len(raw)
		}
		for i := 0; i < end && i < len(raw); i++ {
			d.Lines[i].Kind = LineFront
		}
		start = end
	}

	var (
		inFence     bool
		fenceChar   byte
		fenceLen    int
		fenceLang   string
		fenceOpenAt int
		h2          string
		blocks      []string // admonition type stack
	)
	for i := start; i < len(d.Lines); i++ {
		l := &d.Lines[i]
		if inFence {
			l.Lang = fenceLang
			if m := fenceRE.FindStringSubmatch(l.Text); len(m) == 4 && m[2][0] == fenceChar && len(m[2]) >= fenceLen && strings.TrimSpace(m[3]) == "" {
				l.Kind = LineFenceClose
				inFence = false
			} else {
				l.Kind = LineFenceBody
			}
			l.H2 = h2
			l.InFastAPI = inFastAPI(blocks)
			continue
		}
		if m := fenceRE.FindStringSubmatch(l.Text); len(m) == 4 && (m[2][0] != '`' || !strings.Contains(m[3], "`")) {
			inFence = true
			fenceChar = m[2][0]
			fenceLen = len(m[2])
			fenceOpenAt = l.N
			fenceLang = firstWord(m[3])
			l.Kind = LineFenceOpen
			l.Lang = fenceLang
			l.H2 = h2
			l.InFastAPI = inFastAPI(blocks)
			continue
		}
		l.Kind = LineText
		if m := headingRE.FindStringSubmatch(l.Text); len(m) == 3 && len(m[1]) == 2 {
			h2 = ""
			if idm := headingIDRE.FindStringSubmatch(m[2]); idm != nil {
				h2 = idm[1]
			}
		}
		switch {
		case blockEndRE.MatchString(l.Text):
			if len(blocks) == 0 {
				if d.UnbalancedBlock == 0 {
					d.UnbalancedBlock = l.N
				}
			} else {
				l.InFastAPI = inFastAPI(blocks) // the closing line still belongs to the block
				blocks = blocks[:len(blocks)-1]
				l.H2 = h2
				continue
			}
		case blockOpenRE.MatchString(l.Text):
			m := blockOpenRE.FindStringSubmatch(l.Text)
			blocks = append(blocks, strings.ToLower(m[1]))
		}
		l.H2 = h2
		l.InFastAPI = inFastAPI(blocks)
	}
	if inFence {
		d.UnclosedFence = fenceOpenAt
	}
	if len(blocks) > 0 && d.UnbalancedBlock == 0 {
		d.UnbalancedBlock = len(d.Lines)
	}
	return d
}

func inFastAPI(blocks []string) bool {
	for _, b := range blocks {
		if b == "fastapi" {
			return true
		}
	}
	return false
}

func firstWord(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t{"); i >= 0 {
		s = s[:i]
	}
	return s
}

// Headings returns the ATX headings of d outside front matter and fences.
func (d *Doc) Headings() []Heading {
	var hs []Heading
	for _, l := range d.Lines {
		if l.Kind != LineText {
			continue
		}
		m := headingRE.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		h := Heading{Level: len(m[1]), Text: m[2], Line: l.N}
		if idm := headingIDRE.FindStringSubmatch(m[2]); idm != nil {
			h.ID = idm[1]
			h.Text = strings.TrimSpace(headingIDRE.ReplaceAllString(m[2], ""))
		}
		hs = append(hs, h)
	}
	return hs
}

// BodyText returns the text of the lines after the front matter, joined with
// "\n" (every line, fenced code included).
func (d *Doc) BodyText() string {
	var b strings.Builder
	first := true
	for _, l := range d.Lines {
		if l.Kind == LineFront {
			continue
		}
		if !first {
			b.WriteByte('\n')
		}
		first = false
		b.WriteString(l.Text)
	}
	return b.String()
}

// Link is a Markdown link or image, or an HTML a/img element.
type Link struct {
	Line  int
	Text  string // link text, or the alt text of an image
	Dest  string
	Image bool
	HTML  bool // written as an HTML element
	// HasAlt is false only for an HTML img without an alt attribute.
	HasAlt bool
}

var (
	mdLinkRE  = regexp.MustCompile(`(!?)\[([^\]]*)\]\(\s*<?([^)\s>]+)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	htmlAttrE = regexp.MustCompile(`(?i)<(a|img)\b([^>]*)>`)
	attrRE    = regexp.MustCompile(`(?i)\b(href|src|alt)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// MaskInlineCode replaces the characters of inline code spans (including the
// backticks) with spaces, so that a scan for links or words skips them. The
// length of the line does not change.
func MaskInlineCode(s string) string {
	if !strings.Contains(s, "`") {
		return s
	}
	b := []byte(s)
	i := 0
	for i < len(b) {
		if b[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(b) && b[j] == '`' {
			j++
		}
		n := j - i
		// find the closing run of exactly n backticks
		k := j
		closed := -1
		for k < len(b) {
			if b[k] != '`' {
				k++
				continue
			}
			e := k
			for e < len(b) && b[e] == '`' {
				e++
			}
			if e-k == n {
				closed = e
				break
			}
			k = e
		}
		if closed < 0 {
			i = j
			continue
		}
		for x := i; x < closed; x++ {
			b[x] = ' '
		}
		i = closed
	}
	return string(b)
}

// Links returns the links and images in the prose lines of d (inline code,
// front matter and fenced code are skipped).
func (d *Doc) Links() []Link {
	var out []Link
	for _, l := range d.Lines {
		if l.Kind != LineText {
			continue
		}
		out = append(out, LineLinks(l.N, l.Text)...)
	}
	return out
}

// LineLinks returns the links in one prose line.
func LineLinks(n int, text string) []Link {
	masked := MaskInlineCode(text)
	var out []Link
	for _, m := range mdLinkRE.FindAllStringSubmatch(masked, -1) {
		out = append(out, Link{Line: n, Text: m[2], Dest: m[3], Image: m[1] == "!", HasAlt: true})
	}
	for _, m := range htmlAttrE.FindAllStringSubmatch(masked, -1) {
		lk := Link{Line: n, HTML: true, Image: strings.EqualFold(m[1], "img")}
		for _, a := range attrRE.FindAllStringSubmatch(m[2], -1) {
			v := a[2]
			if v == "" {
				v = a[3]
			}
			switch strings.ToLower(a[1]) {
			case "href", "src":
				lk.Dest = v
			case "alt":
				lk.Text = v
				lk.HasAlt = true
			}
		}
		if lk.Dest != "" {
			out = append(out, lk)
		}
	}
	return out
}
