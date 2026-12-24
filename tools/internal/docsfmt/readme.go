package docsfmt

import (
	"fmt"
	"regexp"
	"strings"
)

// The README embeds code from examples/ between two comment lines that
// Markdown does not show (docs/design/contributing-docs.md section 9.2):
//
//	<!-- docsmacro:begin {* examples/quickstart/main.go region[app] *} -->
//	```go
//	...
//	```
//	<!-- docsmacro:end -->
//
// The directive has the grammar and the roots of an include directive in a
// page (docs/design/public-docs.md section 4.1). docsmacro readme rewrites
// what is between the markers; docscheck C18 reports a block that differs.
var (
	readmeBeginRE = regexp.MustCompile(`^\s*<!--\s*docsmacro:begin\s+(\{\*.*\*\})\s*-->\s*$`)
	readmeEndRE   = regexp.MustCompile(`^\s*<!--\s*docsmacro:end\s*-->\s*$`)
	// readmeLooseRE finds a line that looks like a marker but is malformed, so
	// that a typo is an error and not silently ignored.
	readmeLooseRE = regexp.MustCompile(`^\s*<!--\s*docsmacro:`)
)

// ReadmeBlock is one begin/end pair of a README.
type ReadmeBlock struct {
	Line      int    // the line of the begin marker
	Directive string // the directive of the begin marker, "{* ... *}"
	// Changed reports that the text between the markers is not the expansion
	// of the directive.
	Changed bool
}

// ReadmeProblem is a defect of the markers or of a directive.
type ReadmeProblem struct {
	Line int
	Msg  string
}

// ReadmeResult is the result of ExpandReadme.
type ReadmeResult struct {
	// Out is the text with every block replaced by its expansion. It is src
	// itself, byte for byte, when there are problems or no markers.
	Out      string
	Blocks   []ReadmeBlock
	Problems []ReadmeProblem
}

// ExpandReadme replaces the text between the docsmacro:begin and docsmacro:end
// markers of src by the expansion of the directive in the begin marker. The
// text outside the blocks is not changed, not even its line terminators.
// Markers inside fenced code blocks outside a block are not markers.
// Blocks cannot nest. A README without markers is returned as it is.
//
// The env is the context of the README (Lang "en", Page "README.md"). The
// built-ins @fastapi and @matrix need a page of the site and are errors here.
func ExpandReadme(env *Env, src string) *ReadmeResult {
	res := &ReadmeResult{Out: src}
	doc := Parse(src)
	raw := strings.Split(src, "\n")
	var (
		out       []string
		inBlock   bool
		beginLine int
		directive string
		body      []string // original lines between the markers
		beginText string
	)
	fail := func(line int, format string, args ...any) {
		res.Problems = append(res.Problems, ReadmeProblem{Line: line, Msg: fmt.Sprintf(format, args...)})
	}
	textLine := func(i int) bool { return i < len(doc.Lines) && doc.Lines[i].Kind == LineText }

	for i, line := range raw {
		trimmed := strings.TrimSuffix(line, "\r")
		if inBlock {
			switch {
			case readmeEndRE.MatchString(trimmed):
				exp := expandReadmeBlock(env, directive, beginLine, fail)
				inBlock = false
				if exp == "" {
					out = append(append(out, beginText), body...)
					out = append(out, line)
					continue
				}
				newBody := strings.Split(exp, "\n")
				changed := !equalLines(trimCR(body), newBody)
				res.Blocks = append(res.Blocks, ReadmeBlock{Line: beginLine, Directive: directive, Changed: changed})
				out = append(out, beginText)
				out = append(out, newBody...)
				out = append(out, line)
			case readmeBeginRE.MatchString(trimmed) || readmeLooseRE.MatchString(trimmed) && strings.Contains(trimmed, "docsmacro:begin"):
				fail(i+1, "docsmacro:begin inside the block that begins at line %d; blocks cannot be nested", beginLine)
				body = append(body, line)
			default:
				body = append(body, line)
			}
			continue
		}
		if !textLine(i) && i < len(doc.Lines) {
			out = append(out, line)
			continue
		}
		switch {
		case readmeBeginRE.MatchString(trimmed):
			m := readmeBeginRE.FindStringSubmatch(trimmed)
			inBlock, beginLine, directive, beginText, body = true, i+1, m[1], line, nil
		case readmeEndRE.MatchString(trimmed):
			fail(i+1, "docsmacro:end without a docsmacro:begin")
			out = append(out, line)
		case readmeLooseRE.MatchString(trimmed):
			fail(i+1, "malformed marker %q (write <!-- docsmacro:begin {* path region[name] *} --> and <!-- docsmacro:end -->)", strings.TrimSpace(trimmed))
			out = append(out, line)
		default:
			out = append(out, line)
		}
	}
	if inBlock {
		fail(beginLine, "docsmacro:begin is never closed with docsmacro:end")
	}
	if len(res.Problems) == 0 {
		res.Out = strings.Join(out, "\n")
	} else {
		res.Blocks = nil
	}
	return res
}

// expandReadmeBlock expands the directive of a block; it returns "" and reports
// a problem when it cannot.
func expandReadmeBlock(env *Env, directive string, line int, fail func(int, string, ...any)) string {
	d, err := ParseDirective(directive)
	if err != nil {
		fail(line, "%v", err)
		return ""
	}
	if d == nil {
		fail(line, "%s is not a directive", directive)
		return ""
	}
	if d.IsBuiltin() {
		fail(line, "%s is only valid in a page of the site, not in the README", d.Target)
		return ""
	}
	d.Line = line
	x, err := env.Expand(d)
	if err != nil {
		fail(line, "%v", err)
		return ""
	}
	return x.Markdown
}

func trimCR(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSuffix(l, "\r")
	}
	return out
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
