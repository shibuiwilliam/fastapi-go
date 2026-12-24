package model

import (
	"fmt"
	"strings"
)

// printDescription prints a description the way graphql-js printSchema does
// (printDescription in utilities/printSchema.js): a block string when it can be
// printed as one, a quoted string otherwise, indented, with a blank line before
// it unless it is first in its block.
func printDescription(desc, indent string, firstInBlock bool) string {
	if desc == "" {
		return ""
	}
	var s string
	if isPrintableAsBlockString(desc) {
		s = printBlockString(desc)
	} else {
		s = printString(desc)
	}
	prefix := indent
	if indent != "" && !firstInBlock {
		prefix = "\n" + indent
	}
	return prefix + strings.ReplaceAll(s, "\n", "\n"+indent) + "\n"
}

// isPrintableAsBlockString is graphql-js isPrintableAsBlockString.
func isPrintableAsBlockString(v string) bool {
	if v == "" {
		return true
	}
	isEmptyLine, hasIndent, hasCommonIndent, seenNonEmptyLine := true, false, true, false
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '\n':
			if isEmptyLine && !seenNonEmptyLine {
				return false // leading new line
			}
			seenNonEmptyLine, isEmptyLine, hasIndent = true, true, false
		case c == '\t' || c == ' ':
			hasIndent = hasIndent || isEmptyLine
		case c <= 0x08 || c == 0x0b || c == 0x0c || (c >= 0x0d && c <= 0x1f) || c == 0x7f:
			return false // non-printable, or \r
		default:
			hasCommonIndent = hasCommonIndent && hasIndent
			isEmptyLine = false
		}
	}
	if isEmptyLine {
		return false // trailing empty line
	}
	if hasCommonIndent && seenNonEmptyLine {
		return false // internal indent
	}
	return true
}

// printBlockString is graphql-js printBlockString (language/blockString.js).
func printBlockString(v string) string {
	escaped := strings.ReplaceAll(v, `"""`, `\"""`)
	lines := splitLines(escaped)
	isSingleLine := len(lines) == 1
	forceLeadingNewLine := len(lines) > 1
	if forceLeadingNewLine {
		for _, l := range lines[1:] {
			if l != "" && l[0] != ' ' && l[0] != '\t' {
				forceLeadingNewLine = false
				break
			}
		}
	}
	hasTrailingTripleQuotes := strings.HasSuffix(escaped, `\"""`)
	hasTrailingQuote := strings.HasSuffix(v, `"`) && !hasTrailingTripleQuotes
	hasTrailingSlash := strings.HasSuffix(v, `\`)
	forceTrailingNewline := hasTrailingQuote || hasTrailingSlash
	multi := !isSingleLine || len(v) > 70 || forceTrailingNewline || forceLeadingNewLine || hasTrailingTripleQuotes
	skipLeadingNewLine := isSingleLine && v != "" && (v[0] == ' ' || v[0] == '\t')
	var b strings.Builder
	b.WriteString(`"""`)
	if (multi && !skipLeadingNewLine) || forceLeadingNewLine {
		b.WriteByte('\n')
	}
	b.WriteString(escaped)
	if multi || forceTrailingNewline {
		b.WriteByte('\n')
	}
	b.WriteString(`"""`)
	return b.String()
}

// splitLines splits at \r\n, \n and \r.
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			out = append(out, s[start:i])
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		case '\n':
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// printString prints a GraphQL string literal (graphql-js printString): the
// quote, the backslash, control characters and U+007F..U+009F are escaped.
func printString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || (r >= 0x7f && r <= 0x9f):
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
