package docsfmt

import (
	"fmt"
	"regexp"
	"strings"
)

// NavEntry is an entry of the nav in site/mkdocs.yml: a page ("- path.md") or a
// section ("- Section Title:"). Entries are in file order; Depth is the nesting
// level (0 for the top level).
type NavEntry struct {
	Line    int
	Depth   int
	Section bool
	Title   string // section title, or the explicit title of the one allowed titled page
	Path    string // page path relative to docs/en, for pages
}

// NavProblem is a line of the nav that is not in the supported subset.
type NavProblem struct {
	Line int
	Msg  string
}

// homeTitle is the one page entry that may carry an explicit title (the top
// page is titled "FastAPI Go", as FastAPI titles its own).
const (
	homeTitle = "FastAPI Go"
	homePath  = "index.md"
)

var navLineRE = regexp.MustCompile(`^( *)- (.+)$`)

// ParseNav reads the nav of site/mkdocs.yml. Only this subset is supported
// (docs/design/public-docs.md section 1.3): "- path.md", "- Section Title:"
// and nested lists indented by two spaces; "- FastAPI Go: index.md" is the
// only titled page.
func ParseNav(src string) ([]NavEntry, []NavProblem, bool) {
	var (
		entries  []NavEntry
		problems []NavProblem
		in       bool
		found    bool
		prev     = -1 // depth of the previous entry
		prevSec  bool
	)
	for i, l := range SplitLines(src) {
		n := i + 1
		if !in {
			if strings.HasPrefix(l, "nav:") {
				in, found = true, true
				if rest := strings.TrimSpace(strings.TrimPrefix(l, "nav:")); rest != "" && !strings.HasPrefix(rest, "#") {
					problems = append(problems, NavProblem{n, `unsupported YAML at site/mkdocs.yml:` + fmt.Sprint(n) + ` (nav: must be followed by a list on the next lines)`})
				}
			}
			continue
		}
		if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		if l[0] != ' ' && l[0] != '-' { // next top-level key
			break
		}
		m := navLineRE.FindStringSubmatch(l)
		unsupported := func() {
			problems = append(problems, NavProblem{n, fmt.Sprintf(`unsupported YAML at site/mkdocs.yml:%d (use "- path.md" or "- Section Title:" with a nested list)`, n)})
		}
		if m == nil {
			unsupported()
			continue
		}
		indent := len(m[1])
		if indent < 2 || indent%2 != 0 {
			unsupported()
			continue
		}
		depth := (indent - 2) / 2
		if depth > prev+1 || (depth == prev+1 && prev >= 0 && !prevSec) {
			unsupported()
			continue
		}
		item := strings.TrimSpace(m[2])
		e := NavEntry{Line: n, Depth: depth}
		switch {
		case strings.HasPrefix(item, `"`) && strings.HasSuffix(item, `":`) && len(item) > 3:
			// a quoted section title, as RenderNav writes one that YAML would misread
			title, ok := unquoteTitle(item[:len(item)-1])
			if !ok {
				unsupported()
				continue
			}
			e.Section, e.Title = true, title
		case strings.HasSuffix(item, ":") && !strings.Contains(strings.TrimSuffix(item, ":"), ": "):
			e.Section = true
			e.Title = strings.TrimSuffix(item, ":")
			if e.Title == "" || strings.ContainsAny(e.Title, `"'#{}[]`) {
				unsupported()
				continue
			}
		case strings.HasSuffix(item, ".md") && !strings.ContainsAny(item, `: "'`):
			e.Path = item
		case item == homeTitle+": "+homePath && depth == 0:
			e.Title, e.Path = homeTitle, homePath
		default:
			unsupported()
			continue
		}
		entries = append(entries, e)
		prev, prevSec = depth, e.Section
	}
	return entries, problems, found
}

// NavPages returns the page paths of the nav in order.
func NavPages(es []NavEntry) []string {
	var out []string
	for _, e := range es {
		if !e.Section {
			out = append(out, e.Path)
		}
	}
	return out
}

// NavSections returns the section titles in order of appearance.
func NavSections(es []NavEntry) []string {
	var out []string
	for _, e := range es {
		if e.Section {
			out = append(out, e.Title)
		}
	}
	return out
}

// RenderNav writes the nav as YAML (the "nav:" line included), replacing the
// section titles that the translation map has.
func RenderNav(es []NavEntry, translate map[string]string) string {
	var b strings.Builder
	b.WriteString("nav:\n")
	for _, e := range es {
		b.WriteString(strings.Repeat("  ", e.Depth+1))
		b.WriteString("- ")
		switch {
		case e.Section:
			title := e.Title
			if t, ok := translate[title]; ok && t != "" {
				title = t
			}
			b.WriteString(yamlTitle(title))
			b.WriteString(":")
		case e.Title != "":
			title := e.Title
			if t, ok := translate[title]; ok && t != "" {
				title = t
			}
			b.WriteString(yamlTitle(title) + ": " + e.Path)
		default:
			b.WriteString(e.Path)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// yamlTitle quotes a title when YAML would read it as something else.
func yamlTitle(t string) string {
	if t == "" || strings.ContainsAny(t, `:#{}[],&*!|>'"%@`+"`") || strings.HasPrefix(t, "- ") || strings.TrimSpace(t) != t {
		return `"` + strings.ReplaceAll(strings.ReplaceAll(t, `\`, `\\`), `"`, `\"`) + `"`
	}
	return t
}

// unquoteTitle reads a double-quoted YAML scalar written by yamlTitle (only the
// escapes \\ and \" are understood).
func unquoteTitle(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	var b strings.Builder
	in := s[1 : len(s)-1]
	for i := 0; i < len(in); i++ {
		c := in[i]
		if c == '"' {
			return "", false
		}
		if c == '\\' {
			i++
			if i >= len(in) || (in[i] != '\\' && in[i] != '"') {
				return "", false
			}
			c = in[i]
		}
		b.WriteByte(c)
	}
	return b.String(), b.Len() > 0
}
