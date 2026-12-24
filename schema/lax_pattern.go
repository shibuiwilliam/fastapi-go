package schema

import (
	"errors"
	"strings"
)

// Rust's regex crate, which pydantic-core uses for `pattern`, reads \d, \w and \s
// as Unicode classes; Go's regexp (RE2) reads them as ASCII classes, so
// "^\d+$" matches "٣" in pydantic but not in Go (decision D-027 D4).
// unicodeClasses rewrites a pattern so that Go matches what Rust matches.
const (
	// uniDigit is \d: the Unicode decimal digits.
	uniDigit = `\p{Nd}`
	// uniWord is \w: Alphabetic (letters, letter numbers, the combining marks, and the
	// circled and squared letters that are Other_Alphabetic symbols), decimal digits,
	// connector punctuation and the join controls.
	uniWord = `\p{L}\p{Nl}\p{M}\p{Nd}\p{Pc}\x{200C}\x{200D}` +
		`\x{24B6}-\x{24E9}\x{1F130}-\x{1F149}\x{1F150}-\x{1F169}\x{1F170}-\x{1F189}`
	// uniSpace is \s: the Unicode White_Space characters.
	uniSpace = `\t-\r \x{85}\x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}`
)

// unicodeClasses returns pattern with \d, \D, \w, \W, \s and \S replaced by their
// Unicode meaning, for the syntax Go and Rust share. Escapes of other characters
// (including "\\d", a backslash followed by d) are left alone. Inside a bracket
// expression \d, \D, \w and \s are replaced; \W and \S cannot be written inside
// one in RE2 and stay ASCII classes, and so does the word boundary \b (RE2 has no
// Unicode one). The matching is a search, not anchored, as pydantic's is.
func unicodeClasses(pattern string) string {
	if !strings.Contains(pattern, `\`) {
		return pattern
	}
	var b strings.Builder
	b.Grow(len(pattern) + 16)
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '\\' && i+1 < len(pattern):
			i++
			b.WriteString(classEscape(pattern[i], inClass))
		case !inClass && c == '[':
			inClass = true
			b.WriteByte(c)
			if i+1 < len(pattern) && pattern[i+1] == '^' {
				b.WriteByte('^')
				i++
			}
			if i+1 < len(pattern) && pattern[i+1] == ']' { // a leading ] is a literal
				b.WriteByte(']')
				i++
			}
		case inClass && c == '[' && i+1 < len(pattern) && pattern[i+1] == ':':
			// a POSIX class such as [:alpha:] inside the bracket expression
			end := strings.Index(pattern[i:], ":]")
			if end < 0 {
				b.WriteByte(c)
				continue
			}
			b.WriteString(pattern[i : i+end+2])
			i += end + 1
		case inClass && c == ']':
			inClass = false
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// classEscape is the text for the escape \x.
func classEscape(x byte, inClass bool) string {
	switch x {
	case 'd':
		return uniDigit
	case 'D':
		return `\P{Nd}`
	case 'w':
		if inClass {
			return uniWord
		}
		return "[" + uniWord + "]"
	case 's':
		if inClass {
			return uniSpace
		}
		return "[" + uniSpace + "]"
	case 'W':
		if !inClass {
			return "[^" + uniWord + "]"
		}
	case 'S':
		if !inClass {
			return "[^" + uniSpace + "]"
		}
	}
	// Copy the byte as it is: string(x) would turn a byte >= 0x80 (the first byte of
	// an escaped multi-byte character, possible inside \Q...\E) into a different rune.
	return `\` + string([]byte{x})
}

// rejectQuoting reports the \Q...\E quoting that RE2 has and Rust's regex does not:
// pydantic-core fails the schema build with "unrecognized escape sequence". Rejecting it
// at Build keeps the two the same, and keeps unicodeClasses, which reads the escapes of
// a pattern, away from text that RE2 would read as literal.
func rejectQuoting(pattern string) error {
	for i := 0; i+1 < len(pattern); i++ {
		if pattern[i] != '\\' {
			continue
		}
		i++ // the escaped character: "\\Q" is a backslash followed by Q
		if pattern[i] == 'Q' {
			return errors.New(`error parsing regexp: invalid escape sequence: \Q (unrecognized escape sequence)`)
		}
	}
	return nil
}
