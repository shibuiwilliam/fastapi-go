package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// readmeFile is the file that C18 compares with its directives.
const readmeFile = "README.md"

// publicRootFiles are the files at the repository root that readers see
// (docs/design/contributing-docs.md section 2.3). A file that does not exist is
// skipped.
var publicRootFiles = []string{"README.md", "CONTRIBUTING.md", "SECURITY.md", "CODE_OF_CONDUCT.md", "CHANGELOG.md", "NOTICE"}

// rootDoc is a public file of the repository root.
type rootDoc struct {
	Path string
	Doc  *docsfmt.Doc
}

// loadRootDocs reads the public root files that exist.
func (c *checker) loadRootDocs(names ...string) []rootDoc {
	var out []rootDoc
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(c.opts.Root, name))
		if err != nil {
			continue
		}
		out = append(out, rootDoc{Path: name, Doc: docsfmt.Parse(string(b))})
	}
	return out
}

// checkReadme is C18: the blocks of README.md between "docsmacro:begin" and
// "docsmacro:end" are what their directives expand to. A README without such
// markers (or none) is not checked.
func (c *checker) checkReadme() {
	b, err := os.ReadFile(filepath.Join(c.opts.Root, readmeFile))
	if err != nil {
		return
	}
	strs, err := docsfmt.LoadStrings(filepath.Join(c.opts.Root, "site", "i18n", "en", "strings.tsv"))
	if err != nil {
		strs = docsfmt.DefaultStrings()
	}
	env := &docsfmt.Env{Repo: c.repo, Lang: "en", Page: readmeFile, Strings: strs}
	res := docsfmt.ExpandReadme(env, string(bytesToValidUTF8(b)))
	for _, p := range res.Problems {
		c.add(readmeFile, p.Line, SevError, "C18", "readme: %s", p.Msg)
	}
	for _, blk := range res.Blocks {
		if blk.Changed {
			c.add(readmeFile, blk.Line, SevError, "C18", "readme: the block differs from %s; run \"go run ./tools/docsmacro readme\"", blk.Directive)
		}
	}
}

func bytesToValidUTF8(b []byte) []byte { return []byte(strings.ToValidUTF8(string(b), "�")) }

var (
	// internalIDRE matches the IDs of decisions, tasks, questions and risks;
	// designSymbolRE the judgement symbols of the design documents. Both are
	// errors. \b is an ASCII word boundary, so "ATR-1", "UTF-8" and "D-1234" do
	// not match and "D-109" followed directly by Japanese text does.
	internalIDRE   = regexp.MustCompile(`\b(?:D-\d{3}|P\d{1,2}-\d{2}|PH-\d{2}|[QR]-\d{1,2})\b`)
	designSymbolRE = regexp.MustCompile(`\b(?:L|G|U|AR|RPC|C)-\d{1,2}\b`)
	// internalWordRE matches the names of the harness tiers and risk classes,
	// which are words and may be something else (warnings).
	internalWordRE = regexp.MustCompile(`\b(?:T[123]|R[012]|harness-report)\b`)
)

// stripComments removes HTML comments from a line; in tracks a comment that
// continues over several lines.
func stripComments(line string, in *bool) string {
	var b strings.Builder
	for {
		if *in {
			i := strings.Index(line, "-->")
			if i < 0 {
				return b.String()
			}
			line = line[i+3:]
			*in = false
			continue
		}
		i := strings.Index(line, "<!--")
		if i < 0 {
			b.WriteString(line)
			return b.String()
		}
		b.WriteString(line[:i])
		b.WriteByte(' ')
		line = line[i+4:]
		*in = true
	}
}

// proseLines returns the lines of a document that a reader reads as text:
// outside front matter, fenced code, HTML comments, inline code and include
// directives. skip lists line numbers to leave out. The result maps the line
// number to its text.
func proseLines(d *docsfmt.Doc, skip func(n int) bool) map[int]string {
	out := map[int]string{}
	inComment := false
	for _, l := range d.Lines {
		if l.Kind != docsfmt.LineText {
			continue
		}
		t := stripComments(l.Text, &inComment)
		if skip != nil && skip(l.N) {
			continue
		}
		if docsfmt.IsDirectiveLine(t) {
			continue
		}
		t = docsfmt.MaskInlineCode(t)
		if strings.TrimSpace(t) != "" {
			out[l.N] = t
		}
	}
	return out
}

func sortedLineNumbers(m map[int]string) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

var releasesMarkerRE = regexp.MustCompile(`^<!--\s*docs:(start|end)\s+releases\s*-->$`)

// releasesRegion returns the line numbers of the markers of the "releases"
// region of CHANGELOG.md, or 0, 0 when it has none.
func releasesRegion(d *docsfmt.Doc) (start, end int) {
	for _, l := range d.Lines {
		m := releasesMarkerRE.FindStringSubmatch(strings.TrimSpace(l.Text))
		switch {
		case m == nil:
		case m[1] == "start" && start == 0:
			start = l.N
		case m[1] == "end" && start != 0 && end == 0:
			end = l.N
		}
	}
	if start == 0 || end == 0 {
		return 0, 0
	}
	return start, end
}

// checkInternalIDs is C19: the public pages and root files contain no IDs of
// decisions, tasks, questions or risks, no symbols of the design documents and
// no names of the harness tiers.
func (c *checker) checkInternalIDs() {
	for _, p := range c.allPages() {
		gen := generatedLines(p)
		c.scanInternal(p.Path, proseLines(p.Doc, func(n int) bool { return gen[n] }))
	}
	for _, rd := range c.loadRootDocs(publicRootFiles...) {
		var skip func(int) bool
		if rd.Path == "CHANGELOG.md" {
			start, end := releasesRegion(rd.Doc)
			if start == 0 {
				continue // the file is not shown on the site yet
			}
			skip = func(n int) bool { return n <= start || n >= end }
		}
		c.scanInternal(rd.Path, proseLines(rd.Doc, skip))
	}
}

func (c *checker) scanInternal(file string, lines map[int]string) {
	for _, n := range sortedLineNumbers(lines) {
		text := lines[n]
		for _, re := range []*regexp.Regexp{internalIDRE, designSymbolRE} {
			for _, id := range re.FindAllString(text, -1) {
				c.add(file, n, SevError, "C19", "internal-ids: internal ID %q in a public page; describe the decision instead (contributing-docs.md section 2.3)", id)
			}
		}
		for _, w := range internalWordRE.FindAllString(text, -1) {
			c.add(file, n, SevWarning, "C19", "internal-ids: %q is a name from the internal workflow; describe what it means instead (contributing-docs.md section 2.3)", w)
		}
	}
}

var (
	makeTargetRE = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_.-]*(?:[ \t]+[A-Za-z0-9][A-Za-z0-9_.-]*)*)[ \t]*:(?:[^=]|$)`)
	makeNameRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	codeSpanRE   = regexp.MustCompile("(`+)([^`]|[^`].*?[^`])(`+)")
)

// makeTargets returns the targets of the Makefile at the repository root, or
// nil when there is none.
func (c *checker) makeTargets() map[string]bool {
	b, err := os.ReadFile(filepath.Join(c.opts.Root, "Makefile"))
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if m := makeTargetRE.FindStringSubmatch(line); m != nil {
			for _, t := range strings.Fields(m[1]) {
				set[t] = true
			}
		}
	}
	return set
}

// makeInvocation returns the targets that a command line "make ..." names.
// Options (and the argument of -C, -f and the like) and VAR=value words are
// skipped; the list ends at a shell operator or a comment.
func makeInvocation(cmd string) (targets []string, ok bool) {
	fields := strings.Fields(cmd)
	if len(fields) == 0 || fields[0] != "make" {
		return nil, false
	}
	for i := 1; i < len(fields); i++ {
		f := fields[i]
		switch {
		case f == "&&" || f == "||" || f == ";" || f == "|" || strings.HasPrefix(f, "#") || strings.HasPrefix(f, ">") || strings.HasPrefix(f, "2>"):
			return targets, true
		case f == "-C" || f == "-f" || f == "-I" || f == "-o" || f == "-W" || f == "--directory" || f == "--file" || f == "--include-dir":
			i++
		case strings.HasPrefix(f, "-"), strings.Contains(f, "="):
		case strings.HasSuffix(f, ";") && makeNameRE.MatchString(strings.TrimSuffix(f, ";")):
			return append(targets, strings.TrimSuffix(f, ";")), true
		case makeNameRE.MatchString(f):
			targets = append(targets, f)
		default: // a placeholder such as <target>
		}
	}
	return targets, true
}

// checkMakeTargets is C20: "make <target>" in an sh block (at the start of a
// line) or in inline code names a target of the Makefile.
func (c *checker) checkMakeTargets() {
	targets := c.makeTargets()
	if targets == nil {
		return
	}
	var names []string
	for t := range targets {
		names = append(names, t)
	}
	sort.Strings(names)
	scan := func(file string, d *docsfmt.Doc) {
		report := func(line int, cmd string) {
			ts, ok := makeInvocation(cmd)
			if !ok {
				return
			}
			for _, t := range ts {
				if targets[t] {
					continue
				}
				hint := ""
				if s := docsfmt.Suggest(t, names); s != "" {
					hint = " (did you mean \"" + s + "\"?)"
				}
				c.add(file, line, SevError, "C20", "make: \"make %s\" is not a Makefile target%s", t, hint)
			}
		}
		inComment := false
		for _, l := range d.Lines {
			switch l.Kind {
			case docsfmt.LineFenceBody:
				if l.Lang == "sh" {
					report(l.N, strings.TrimSpace(l.Text))
				}
			case docsfmt.LineText:
				text := stripComments(l.Text, &inComment)
				for _, m := range codeSpanRE.FindAllStringSubmatch(text, -1) {
					report(l.N, strings.TrimSpace(m[2]))
				}
			}
		}
	}
	for _, p := range c.allPages() {
		scan(p.Path, p.Doc)
	}
	for _, rd := range c.loadRootDocs("README.md", "CONTRIBUTING.md") {
		scan(rd.Path, rd.Doc)
	}
}
