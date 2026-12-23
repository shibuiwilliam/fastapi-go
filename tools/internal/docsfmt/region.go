package docsfmt

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// CommentStyle is how a source file writes the region markers
// (docs/design/public-docs.md section 4.2).
type CommentStyle int

// The marker styles.
const (
	StyleSlash CommentStyle = iota // //docs:start name (Go, proto)
	StyleHash                      // #docs:start name (YAML, shell, Dockerfile, TOML, GraphQL)
	StyleHTML                      // <!--docs:start name--> (HTML templates, Markdown)
	StyleAny                       // unknown file type: any of the three
)

// StyleFor returns the marker style for a file path.
func StyleFor(p string) CommentStyle {
	base := path.Base(p)
	switch strings.ToLower(path.Ext(p)) {
	case ".go", ".proto", ".js", ".ts", ".css", ".java", ".c", ".h", ".rs":
		return StyleSlash
	case ".py", ".sh", ".yaml", ".yml", ".toml", ".graphql", ".gql", ".mk", ".env":
		return StyleHash
	case ".html", ".htm", ".md", ".xml", ".svg", ".tmpl", ".gohtml":
		return StyleHTML
	}
	if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || base == "Makefile" {
		return StyleHash
	}
	return StyleAny
}

var (
	slashMarker = regexp.MustCompile(`^//docs:(start|end) ([a-z0-9][a-z0-9-]*)$`)
	hashMarker  = regexp.MustCompile(`^#docs:(start|end) ([a-z0-9][a-z0-9-]*)$`)
	htmlMarker  = regexp.MustCompile(`^<!--\s*docs:(start|end)\s+([a-z0-9][a-z0-9-]*)\s*-->$`)
	// looseMarker finds a line that looks like a marker but is malformed, so
	// that a typo is an error and not silently ignored.
	looseMarker = regexp.MustCompile(`^(//|#|<!--\s*)docs:(start|end)\b`)
)

// markerOf parses a line as a marker: kind is "start" or "end".
func markerOf(style CommentStyle, line string) (kind, name string, ok bool) {
	t := strings.TrimSpace(line)
	var res []*regexp.Regexp
	switch style {
	case StyleSlash:
		res = []*regexp.Regexp{slashMarker}
	case StyleHash:
		res = []*regexp.Regexp{hashMarker}
	case StyleHTML:
		res = []*regexp.Regexp{htmlMarker}
	default:
		res = []*regexp.Regexp{slashMarker, hashMarker, htmlMarker}
	}
	for _, re := range res {
		if m := re.FindStringSubmatch(t); m != nil {
			return m[1], m[2], true
		}
	}
	return "", "", false
}

// Region is a named section of a source file between "docs:start name" and
// "docs:end name". Start and End are the 1-based numbers of the marker lines.
type Region struct {
	Name       string
	Start, End int
}

// Source is an example (or other included) file with its regions.
type Source struct {
	Path    string
	Style   CommentStyle
	Lines   []string
	Regions map[string]*Region
	// marker[i] is true when line i (0-based) is a marker line.
	marker []bool
}

// ParseSource finds the region markers of a file. It returns an error for a
// duplicate name, an unclosed or unopened region and overlapping regions (a
// region nested in another is fine).
func ParseSource(p string, content []byte) (*Source, error) {
	s := &Source{Path: p, Style: StyleFor(p), Lines: SplitLines(string(content)), Regions: map[string]*Region{}}
	s.marker = make([]bool, len(s.Lines))
	var stack []*Region
	for i, l := range s.Lines {
		kind, name, ok := markerOf(s.Style, l)
		if !ok {
			if looseMarker.MatchString(strings.TrimSpace(l)) {
				return s, fmt.Errorf("%s:%d: malformed region marker %q (use //docs:start name with a name of lowercase letters, digits and hyphens)", p, i+1, strings.TrimSpace(l))
			}
			continue
		}
		s.marker[i] = true
		switch kind {
		case "start":
			if _, dup := s.Regions[name]; dup {
				return s, fmt.Errorf("%s:%d: region %q is defined twice", p, i+1, name)
			}
			r := &Region{Name: name, Start: i + 1}
			s.Regions[name] = r
			stack = append(stack, r)
		case "end":
			if len(stack) == 0 || stack[len(stack)-1].Name != name {
				if r, ok := s.Regions[name]; ok && r.End == 0 {
					return s, fmt.Errorf("%s:%d: region %q overlaps region %q (regions may be nested, not interleaved)", p, i+1, name, stack[len(stack)-1].Name)
				}
				return s, fmt.Errorf("%s:%d: docs:end %s has no matching docs:start", p, i+1, name)
			}
			stack[len(stack)-1].End = i + 1
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) > 0 {
		r := stack[len(stack)-1]
		return s, fmt.Errorf("%s:%d: region %q is never closed with docs:end", p, r.Start, r.Name)
	}
	return s, nil
}

// RegionNames lists the defined region names, sorted.
func (s *Source) RegionNames() []string {
	names := make([]string, 0, len(s.Regions))
	for n := range s.Regions {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// SnippetLine is a line of a snippet; Ellipsis marks the line that stands for
// the omitted code between two regions.
type SnippetLine struct {
	Text     string
	Ellipsis bool
}

// Snippet is the part of a file that a directive shows.
type Snippet struct {
	Lines []SnippetLine
}

// CodeLines is the number of lines that hl[...] counts (ellipsis lines are not
// counted).
func (sn *Snippet) CodeLines() int {
	n := 0
	for _, l := range sn.Lines {
		if !l.Ellipsis {
			n++
		}
	}
	return n
}

// OutputLine converts an hl number (1-based among the code lines) to the
// 1-based line number in the rendered block, which also counts ellipsis lines.
// It returns 0 when n is out of range.
func (sn *Snippet) OutputLine(n int) int {
	count := 0
	for i, l := range sn.Lines {
		if l.Ellipsis {
			continue
		}
		count++
		if count == n {
			return i + 1
		}
	}
	return 0
}

// Text joins the lines with "\n".
func (sn *Snippet) Text() string {
	parts := make([]string, len(sn.Lines))
	for i, l := range sn.Lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n")
}

func (s *Source) ellipsis() string {
	switch s.Style {
	case StyleSlash:
		return "// ..."
	case StyleHash:
		return "# ..."
	case StyleHTML:
		return "<!-- ... -->"
	}
	return "..."
}

// Snippet selects the named regions in order and joins them with an ellipsis
// line. Without names it returns the whole file. Marker lines never appear in
// the result. Each region is dedented by its common leading whitespace and
// stripped of leading and trailing blank lines.
func (s *Source) Snippet(names []string) (*Snippet, error) {
	if len(names) == 0 {
		return &Snippet{Lines: toSnippetLines(trimBlank(s.withoutMarkers(1, len(s.Lines))))}, nil
	}
	sn := &Snippet{}
	for i, name := range names {
		r, ok := s.Regions[name]
		if !ok {
			return nil, &RegionNotFoundError{Path: s.Path, Name: name, Defined: s.RegionNames()}
		}
		body := trimBlank(dedent(s.withoutMarkers(r.Start+1, r.End-1)))
		if len(body) == 0 {
			return nil, fmt.Errorf("region %q in %s is empty", name, s.Path)
		}
		if i > 0 {
			sn.Lines = append(sn.Lines, SnippetLine{Text: s.ellipsis(), Ellipsis: true})
		}
		sn.Lines = append(sn.Lines, toSnippetLines(body)...)
	}
	return sn, nil
}

// RegionNotFoundError is returned for a region name that the file does not define.
type RegionNotFoundError struct {
	Path, Name string
	Defined    []string
}

func (e *RegionNotFoundError) Error() string {
	def := "none"
	if len(e.Defined) > 0 {
		def = strings.Join(e.Defined, ", ")
	}
	return fmt.Sprintf("region %q not defined in %s (defined: %s)", e.Name, e.Path, def)
}

// withoutMarkers returns the lines from..to (1-based, inclusive) except marker lines.
func (s *Source) withoutMarkers(from, to int) []string {
	var out []string
	for i := from; i <= to && i <= len(s.Lines); i++ {
		if s.marker[i-1] {
			continue
		}
		out = append(out, s.Lines[i-1])
	}
	return out
}

func toSnippetLines(ss []string) []SnippetLine {
	out := make([]SnippetLine, len(ss))
	for i, t := range ss {
		out[i] = SnippetLine{Text: t}
	}
	return out
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// dedent removes the whitespace prefix common to every non-blank line.
func dedent(lines []string) []string {
	prefix := ""
	first := true
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ws := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if first {
			prefix, first = ws, false
			continue
		}
		n := 0
		for n < len(prefix) && n < len(ws) && prefix[n] == ws[n] {
			n++
		}
		prefix = prefix[:n]
	}
	if prefix == "" {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			out[i] = ""
			continue
		}
		out[i] = strings.TrimPrefix(l, prefix)
	}
	return out
}
