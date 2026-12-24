package uvicorn

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// helpText renders --help the way click does for uvicorn: "Usage:", then the
// option table with the help text of each option wrapped to the width of an
// 80 column terminal. The text of every option is uvicorn's own, except where it
// describes the Python implementation (option.goHelp).
func helpText(prog string) string { return renderHelp(prog, false) }

// renderHelp is helpText; uvicornText selects uvicorn's own wording for the options whose
// text names the Python implementation (the test compares it with uvicorn's real --help).
func renderHelp(prog string, uvicornText bool) string {
	const (
		indent     = 2
		colMax     = 30
		colSpacing = 2
		width      = 78 // click: min(terminal columns, 80) - 2
	)
	type row struct{ first, second string }
	rows := make([]row, 0, len(optionTable))
	firstWidth := 0
	for _, o := range optionTable {
		r := row{first: o.helpLabel(), second: o.helpBody(uvicornText)}
		rows = append(rows, r)
		if n := utf8.RuneCountInString(r.first); n > firstWidth {
			firstWidth = n
		}
	}
	firstCol := min(firstWidth, colMax) + colSpacing
	textWidth := max(width-firstCol-2, 10)

	var b strings.Builder
	fmt.Fprintf(&b, "Usage: %s [OPTIONS]\n\nOptions:\n", prog)
	for _, r := range rows {
		b.WriteString(strings.Repeat(" ", indent))
		b.WriteString(r.first)
		lines := pyWrap(r.second, textWidth)
		if len(lines) == 0 {
			b.WriteByte('\n')
			continue
		}
		if n := utf8.RuneCountInString(r.first); n <= firstCol-colSpacing {
			b.WriteString(strings.Repeat(" ", firstCol-n))
		} else {
			b.WriteByte('\n')
			b.WriteString(strings.Repeat(" ", firstCol+indent))
		}
		b.WriteString(lines[0])
		b.WriteByte('\n')
		for _, l := range lines[1:] {
			b.WriteString(strings.Repeat(" ", firstCol+indent))
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// helpLabel is the left column: the names and the metavar.
func (o *option) helpLabel() string {
	switch o.kind {
	case kToggle:
		return o.flag + " / " + o.neg
	case kFlag, kHelp, kVersion:
		return o.flag
	}
	mv := o.metavar
	switch {
	case mv != "":
	case o.kind == kChoice:
		mv = "[" + strings.Join(o.choices, "|") + "]"
	case o.kind == kInt:
		mv = "INTEGER"
	case o.kind == kRange:
		mv = "INTEGER RANGE"
	case o.kind == kFloat:
		mv = "FLOAT"
	case o.kind == kBool:
		mv = "BOOLEAN"
	case o.kind == kPath:
		mv = "PATH"
	default:
		mv = "TEXT"
	}
	return o.flag + " " + mv
}

// helpBody is the right column: the help text and click's "[default: ...; x>=0]".
func (o *option) helpBody(uvicornText bool) string {
	help := o.help
	if o.goHelp != "" && !uvicornText {
		help = o.goHelp
	}
	var extra []string
	if o.def != "" {
		extra = append(extra, "default: "+o.def)
	}
	if o.kind == kRange {
		extra = append(extra, "x>=0")
	}
	if len(extra) == 0 {
		return help
	}
	return help + "  [" + strings.Join(extra, "; ") + "]"
}

// pyWrap is Python's textwrap.wrap(text, width, replace_whitespace=False) as
// click calls it: it breaks at white space and after the hyphen of a
// hyphenated word, keeps runs of blanks inside a line, drops them at the ends
// of lines, and splits words longer than the width.
func pyWrap(text string, width int) []string {
	chunks := wrapChunks(text)
	var lines []string
	for i := 0; i < len(chunks); {
		var cur []string
		curLen := 0
		if len(lines) > 0 && isSpaceChunk(chunks[i]) {
			i++ // leading white space of a continuation line
		}
		for i < len(chunks) {
			l := utf8.RuneCountInString(chunks[i])
			if curLen+l > width {
				break
			}
			cur = append(cur, chunks[i])
			curLen += l
			i++
		}
		if i < len(chunks) && utf8.RuneCountInString(chunks[i]) > width {
			// A word longer than a line: fill the rest of this line with it.
			room := width - curLen
			if room < 1 && len(cur) == 0 {
				room = 1
			}
			if room >= 1 {
				r := []rune(chunks[i])
				cur = append(cur, string(r[:room]))
				chunks[i] = string(r[room:])
			}
		}
		if len(cur) > 0 && isSpaceChunk(cur[len(cur)-1]) {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			lines = append(lines, strings.Join(cur, ""))
		}
	}
	return lines
}

func isSpaceChunk(s string) bool {
	return s != "" && strings.TrimFunc(s, unicode.IsSpace) == ""
}

// wrapChunks splits text the way textwrap does: runs of white space are chunks,
// and a word breaks after a hyphen that has two letters (or letter, hyphen,
// letter) before it and a letter, an optional hyphen and a letter after it.
func wrapChunks(text string) []string {
	var chunks []string
	r := []rune(text)
	letter := func(i int) bool {
		return i >= 0 && i < len(r) && (unicode.IsLetter(r[i]) || r[i] == '_')
	}
	for i := 0; i < len(r); {
		start := i
		if unicode.IsSpace(r[i]) {
			for i < len(r) && unicode.IsSpace(r[i]) {
				i++
			}
			chunks = append(chunks, string(r[start:i]))
			continue
		}
		for i < len(r) && !unicode.IsSpace(r[i]) {
			if r[i] == '-' && i > start {
				before := (letter(i-1) && letter(i-2)) ||
					(letter(i-1) && i-2 >= 0 && r[i-2] == '-' && letter(i-3))
				after := letter(i+1) && (letter(i+2) || (i+2 < len(r) && r[i+2] == '-' && letter(i+3)))
				if before && after {
					i++
					chunks = append(chunks, string(r[start:i]))
					start = i
					continue
				}
			}
			i++
		}
		if start < i {
			chunks = append(chunks, string(r[start:i]))
		}
	}
	return chunks
}
