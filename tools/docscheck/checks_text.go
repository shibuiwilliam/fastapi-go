package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

var (
	idRE        = regexp.MustCompile(`^[a-z0-9-]+$`)
	slugStripRE = regexp.MustCompile(`[^a-z0-9]+`)
)

// slug suggests an id for a heading text.
func slug(text string) string {
	s := strings.Trim(slugStripRE.ReplaceAllString(strings.ToLower(text), "-"), "-")
	if s == "" {
		return "section"
	}
	return s
}

// checkHeadings is C08.
func (c *checker) checkHeadings() {
	for _, p := range c.allPages() {
		hs := p.Doc.Headings()
		h1s := 0
		for _, h := range hs {
			if h.Level == 1 {
				h1s++
			}
		}
		first := firstBodyLine(p.Doc)
		firstIsH1 := false
		if len(hs) > 0 && hs[0].Level == 1 && hs[0].Line == first {
			firstIsH1 = true
		}
		if h1s != 1 || !firstIsH1 {
			c.add(p.Path, max(first, 1), SevError, "C08", "heading: expected exactly one \"# \" heading at the top, found %d", h1s)
		}
		prev := 0
		seen := map[string]int{}
		for _, h := range hs {
			if h.Level >= 5 {
				c.add(p.Path, h.Line, SevError, "C08", "heading: h%d is not allowed (use h4 at most)", h.Level)
				continue
			}
			if prev > 0 && h.Level > prev+1 {
				c.add(p.Path, h.Line, SevError, "C08", "heading: level jumps from h%d to h%d", prev, h.Level)
			}
			prev = h.Level
			if h.Level < 2 {
				continue
			}
			switch {
			case h.ID == "":
				c.add(p.Path, h.Line, SevError, "C08", "heading: \"%s %s\" has no explicit id; add \"{ #%s }\"", strings.Repeat("#", h.Level), h.Text, slug(h.Text))
			case !idRE.MatchString(h.ID):
				c.add(p.Path, h.Line, SevError, "C08", "heading: id %q must use lowercase letters, digits and hyphens", h.ID)
			default:
				if first, dup := seen[h.ID]; dup {
					c.add(p.Path, h.Line, SevError, "C08", "heading: id %q is used twice (first at line %d)", h.ID, first)
				}
				seen[h.ID] = h.Line
			}
		}
	}
}

// firstBodyLine is the number of the first non-blank line after the front matter.
func firstBodyLine(d *docsfmt.Doc) int {
	for _, l := range d.Lines {
		if l.Kind == docsfmt.LineFront {
			continue
		}
		if strings.TrimSpace(l.Text) != "" {
			return l.N
		}
	}
	return 0
}

var codeLanguages = map[string]bool{
	"go": true, "sh": true, "text": true, "json": true, "http": true, "yaml": true, "toml": true, "proto": true,
	"graphql": true, "dockerfile": true, "html": true, "diff": true, "mermaid": true, "python": true,
}

var languageHints = map[string]string{
	"golang": "go", "bash": "sh", "shell": "sh", "console": "sh", "zsh": "sh", "py": "python", "python3": "python",
	"yml": "yaml", "js": "text", "javascript": "text", "txt": "text", "plain": "text", "md": "text", "markdown": "text",
}

// checkCode is C09.
func (c *checker) checkCode() {
	allow := c.loadGoAllowlist()
	for _, p := range c.allPages() {
		if p.Doc.UnclosedFence > 0 {
			c.add(p.Path, p.Doc.UnclosedFence, SevError, "C09", "code: the fenced block opened here is never closed")
		}
		hs := p.Doc.Headings()
		lines := p.Doc.Lines
		for i := 0; i < len(lines); i++ {
			l := lines[i]
			if l.Kind != docsfmt.LineFenceOpen {
				continue
			}
			end := i + 1
			for end < len(lines) && lines[end].Kind == docsfmt.LineFenceBody {
				end++
			}
			body := end - i - 1
			lang := l.Lang
			switch {
			case lang == "":
				c.add(p.Path, l.N, SevError, "C09", "code: fenced block has no language")
			case !codeLanguages[lang]:
				hint := ""
				if h, ok := languageHints[strings.ToLower(lang)]; ok {
					hint = fmt.Sprintf(" (use %s)", h)
				} else {
					hint = " (allowed: go, sh, text, json, http, yaml, toml, proto, graphql, dockerfile, html, diff, mermaid, python)"
				}
				c.add(p.Path, l.N, SevError, "C09", "code: language %q is not allowed%s", lang, hint)
			case lang == "go":
				if !allow[p.Rel+":"+nearestID(hs, l.N)] {
					c.add(p.Path, l.N, SevError, "C09", "code: hand-written Go block; include it from examples/ ({* examples/... *})")
				}
			case lang == "python":
				if !pythonAllowed(p, l) {
					c.add(p.Path, l.N, SevError, "C09", "code: Python block outside a FastAPI comparison (use the Differences section, a /// fastapi block, migration/ or learn/python-to-go.md)")
				} else if body > 15 {
					c.add(p.Path, l.N, SevWarning, "C09", "code: Python block of %d lines; keep comparisons to 15 lines", body)
				}
			}
			i = end
		}
	}
}

func nearestID(hs []docsfmt.Heading, line int) string {
	id := ""
	for _, h := range hs {
		if h.Line > line {
			break
		}
		if h.ID != "" {
			id = h.ID
		}
	}
	return id
}

// pythonAllowed reports whether a Python block may appear at the fence line.
func pythonAllowed(p *pageFile, fence docsfmt.Line) bool {
	return fence.H2 == differencesID || fence.InFastAPI || strings.HasPrefix(p.Rel, "migration/") || p.Rel == "learn/python-to-go.md"
}

// loadGoAllowlist reads site/docscheck/allow-go-blocks.txt.
func (c *checker) loadGoAllowlist() map[string]bool {
	set := map[string]bool{}
	rows, err := docsfmt.ReadTSV(filepath.Join(c.opts.Root, "site", "docscheck", "allow-go-blocks.txt"))
	if err != nil {
		return set
	}
	for _, r := range rows {
		set[strings.TrimSpace(r.Fields[0])] = true
	}
	return set
}

// glossaryTerm is a row of the glossary that has avoided words.
type glossaryTerm struct {
	use    string
	avoid  string
	python bool // the avoided word is a FastAPI/Python term, allowed in comparisons
}

// glossaryTerms reads the table of about/glossary.md between
// <!-- docscheck:glossary:begin --> and <!-- docscheck:glossary:end -->.
func (c *checker) glossaryTerms() []glossaryTerm {
	p := c.pages["en"]["about/glossary.md"]
	if p == nil {
		return nil
	}
	var (
		terms           []glossaryTerm
		in              bool
		termCol, avoidC = -1, -1
		pyCol           = -1
	)
	for _, l := range p.Doc.Lines {
		t := strings.TrimSpace(l.Text)
		switch {
		case t == "<!-- docscheck:glossary:begin -->":
			in = true
			continue
		case t == "<!-- docscheck:glossary:end -->":
			in = false
			continue
		case !in || !strings.HasPrefix(t, "|"):
			continue
		}
		cells := strings.Split(strings.Trim(t, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if cells[0] == "Term" {
			for i, h := range cells {
				switch h {
				case "Term":
					termCol = i
				case "Avoid":
					avoidC = i
				case "FastAPI / Python":
					pyCol = i
				}
			}
			continue
		}
		if termCol < 0 || avoidC < 0 || avoidC >= len(cells) || strings.Trim(cells[0], "-: ") == "" {
			continue
		}
		for _, a := range strings.Split(cells[avoidC], ",") {
			a = strings.TrimSpace(stripParens(a))
			if a == "" {
				continue
			}
			py := pyCol >= 0 && pyCol < len(cells) && strings.Contains(strings.ToLower(cells[pyCol]), strings.ToLower(a))
			terms = append(terms, glossaryTerm{use: strings.Trim(cells[termCol], "` "), avoid: a, python: py})
		}
	}
	return terms
}

var parenRE = regexp.MustCompile(`[（(][^）)]*[）)]`)

func stripParens(s string) string { return parenRE.ReplaceAllString(s, "") }

var (
	urlRE       = regexp.MustCompile(`https?://[^\s)>\]]+`)
	linkDestRE  = regexp.MustCompile(`\]\([^)]*\)`)
	htmlTagRE   = regexp.MustCompile(`<[^>]*>`)
	directiveRE = regexp.MustCompile(`\{\*.*\*\}`)
	attrIDRE    = regexp.MustCompile(`\{[^}]*#[^}]*\}`)
)

// prose returns the text of a line that a reader reads as words: inline code,
// link destinations, URLs, HTML tags, directives and attribute lists removed.
func prose(line string) string {
	s := docsfmtMask(line)
	s = directiveRE.ReplaceAllString(s, " ")
	s = linkDestRE.ReplaceAllString(s, "] ")
	s = urlRE.ReplaceAllString(s, " ")
	s = htmlTagRE.ReplaceAllString(s, " ")
	s = attrIDRE.ReplaceAllString(s, " ")
	return s
}

func docsfmtMask(s string) string { return docsfmt.MaskInlineCode(s) }

// wordIndex finds phrase in s as a whole word (or words) and returns its index.
func wordIndex(s, phrase string, fold bool) int {
	hay, needle := s, phrase
	if fold {
		hay, needle = strings.ToLower(s), strings.ToLower(phrase)
	}
	start := 0
	for {
		i := strings.Index(hay[start:], needle)
		if i < 0 {
			return -1
		}
		i += start
		j := i + len(needle)
		okBefore := i == 0 || !isWordRune(lastRune(hay[:i])) || !isWordRune(firstRune(needle))
		okAfter := j == len(hay) || !isWordRune(firstRune(hay[j:])) || !isWordRune(lastRune(needle))
		if okBefore && okAfter {
			return i
		}
		start = i + 1
		if start >= len(hay) {
			return -1
		}
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	var last rune
	for _, r := range s {
		last = r
	}
	return last
}

// comparisonText reports whether a line may use Python terms: the Differences
// section, a /// fastapi block, migration/ and learn/python-to-go.md.
func comparisonText(p *pageFile, l docsfmt.Line) bool {
	return l.H2 == differencesID || l.InFastAPI || strings.HasPrefix(p.Rel, "migration/") || p.Rel == "learn/python-to-go.md"
}

// generatedLines returns the line numbers inside the generated region of a
// reference page (the API index that tools/docsref writes from godoc). The
// wording of godoc is not subject to the glossary and phrase checks of the
// prose; the page's own text outside the region is.
func generatedLines(p *pageFile) map[int]bool {
	lines := make([]string, len(p.Doc.Lines))
	for i, l := range p.Doc.Lines {
		lines[i] = l.Text
	}
	start, end, err := docsfmt.FindRefRegion(lines)
	if err != nil || start < 0 {
		return nil
	}
	gen := make(map[int]bool, end-start)
	for i := start; i <= end; i++ {
		gen[i+1] = true
	}
	return gen
}

// checkGlossary is C10.
func (c *checker) checkGlossary() {
	terms := c.glossaryTerms()
	if len(terms) == 0 {
		return
	}
	for _, rel := range c.enRels {
		if rel == "about/glossary.md" {
			continue // the table itself lists the avoided words
		}
		p := c.pages["en"][rel]
		gen := generatedLines(p)
		for _, l := range p.Doc.Lines {
			if l.Kind != docsfmt.LineText || gen[l.N] {
				continue
			}
			comparison := comparisonText(p, l)
			text := prose(l.Text)
			reported := map[string]bool{} // one finding per word and line, however its spelling is listed
			for _, t := range terms {
				if t.python && comparison || reported[strings.ToLower(t.avoid)] {
					continue
				}
				fold := t.avoid == strings.ToLower(t.avoid)
				if wordIndex(text, t.avoid, fold) < 0 {
					continue
				}
				reported[strings.ToLower(t.avoid)] = true
				if t.python {
					c.add(p.Path, l.N, SevError, "C10", "glossary: avoid %q outside FastAPI comparisons; use %q", t.avoid, t.use)
				} else {
					c.add(p.Path, l.N, SevError, "C10", "glossary: avoid %q; use %q", t.avoid, t.use)
				}
			}
		}
	}
}

type stylePhrase struct {
	phrase, hint string
	sev          Severity
}

func (c *checker) loadStyle() []stylePhrase {
	rows, err := docsfmt.ReadTSV(filepath.Join(c.opts.Root, "site", "docscheck", "style.tsv"))
	if err != nil {
		return nil
	}
	var out []stylePhrase
	for _, r := range rows {
		if len(r.Fields) < 3 {
			continue
		}
		sev := SevWarning
		if strings.TrimSpace(r.Fields[2]) == "error" {
			sev = SevError
		}
		out = append(out, stylePhrase{r.Fields[0], r.Fields[1], sev})
	}
	return out
}

var bangAdmonitionRE = regexp.MustCompile(`^\s*!!!\s+\w+`)

func isEmoji(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF, r >= 0x2600 && r <= 0x27BF, r >= 0x1F000 && r <= 0x1F2FF, r == 0x2B50, r == 0x2B55, r == 0xFE0F, r == 0x200D, r >= 0x2300 && r <= 0x23FF:
		return true
	}
	return false
}

// checkStyle is C11.
func (c *checker) checkStyle() {
	phrases := c.loadStyle()
	for _, p := range c.allPages() {
		gen := generatedLines(p)
		for _, l := range p.Doc.Lines {
			if l.Kind != docsfmt.LineText {
				continue
			}
			if bangAdmonitionRE.MatchString(l.Text) {
				c.add(p.Path, l.N, SevError, "C11", "style: use \"/// note\" blocks, not \"!!! note\"")
			}
			for _, r := range l.Text {
				if isEmoji(r) {
					c.add(p.Path, l.N, SevError, "C11", "style: do not use emoji (U+%04X)", r)
					break
				}
			}
			if p.Lang != "en" || gen[l.N] {
				continue
			}
			text := prose(l.Text)
			for _, ph := range phrases {
				if wordIndex(text, ph.phrase, true) >= 0 {
					c.add(p.Path, l.N, ph.sev, "C11", "style: avoid %q (%s)", ph.phrase, ph.hint)
				}
			}
		}
	}
}

const (
	imageLimit     = 300 << 10
	imageWarnLimit = 200 << 10
)

// checkImages is C12.
func (c *checker) checkImages() {
	for _, p := range c.allPages() {
		for _, lk := range p.Doc.Links() {
			if !lk.Image {
				continue
			}
			if strings.TrimSpace(lk.Text) == "" {
				c.add(p.Path, lk.Line, SevError, "C12", "image: missing alt text")
			}
			dest, _, _ := strings.Cut(lk.Dest, "#")
			dest, _, _ = strings.Cut(dest, "?")
			if strings.Contains(dest, "://") || strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "data:") {
				c.add(p.Path, lk.Line, SevError, "C12", "image: the path %q must be relative to the page (images live under site/docs/en/img/)", lk.Dest)
				continue
			}
			ext := strings.ToLower(path.Ext(dest))
			if ext != ".png" && ext != ".svg" && ext != ".webp" {
				c.add(p.Path, lk.Line, SevError, "C12", "image: format %q is not allowed (png, svg or webp)", ext)
			}
			rel := path.Join(path.Dir(p.Rel), dest)
			file := filepath.Join(c.opts.Root, "site", "docs", "en", filepath.FromSlash(rel))
			info, err := os.Stat(file)
			if err != nil {
				c.add(p.Path, lk.Line, SevError, "C12", "image: %s does not exist (site/docs/en/%s)", lk.Dest, rel)
				continue
			}
			switch size := info.Size(); {
			case size > imageLimit:
				c.add(p.Path, lk.Line, SevError, "C12", "image: site/docs/en/%s is %d KB (limit %d KB)", rel, size>>10, imageLimit>>10)
			case size > imageWarnLimit:
				c.add(p.Path, lk.Line, SevWarning, "C12", "image: site/docs/en/%s is %d KB (aim for %d KB or less)", rel, size>>10, imageWarnLimit>>10)
			}
		}
	}
}

var allowedFrontKeys = map[string]bool{"stub": true, "source_hash": true, "description": true, "search": true, "hide": true}

// checkFrontMatter is C13.
func (c *checker) checkFrontMatter() {
	for _, p := range c.allPages() {
		fm := p.Doc.Front
		if fm == nil {
			continue
		}
		for _, pr := range fm.Problems {
			c.add(p.Path, pr.Line, SevError, "C13", "front matter: %s", pr.Msg)
		}
		if fm.Second {
			c.add(p.Path, fm.EndLine+1, SevError, "C13", "front matter: a second front matter block follows the first; there can be only one, at the top")
		}
		seen := map[string]bool{}
		for _, e := range fm.Entries {
			if seen[e.Key] {
				c.add(p.Path, e.Line, SevError, "C13", "front matter: duplicate key %q", e.Key)
			}
			seen[e.Key] = true
			if !allowedFrontKeys[e.Key] {
				c.add(p.Path, e.Line, SevError, "C13", "front matter: unknown key %q (allowed: stub, source_hash, description, search, hide)", e.Key)
			}
			if e.Key == "source_hash" && p.Lang == "en" {
				c.add(p.Path, e.Line, SevError, "C13", "front matter: source_hash belongs to translations only")
			}
			if e.Key == "stub" && e.Value != "true" && e.Value != "false" {
				c.add(p.Path, e.Line, SevError, "C13", "front matter: stub must be true or false, got %q", e.Value)
			}
		}
	}
}
