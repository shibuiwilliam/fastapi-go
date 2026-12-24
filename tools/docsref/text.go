package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// abbreviations end in a period that does not end a sentence. "etc." is
// handled separately because it can end one.
var abbreviations = map[string]bool{"e.g.": true, "i.e.": true, "vs.": true, "cf.": true, "eg.": true, "ie.": true, "approx.": true}

// firstSentence returns the first sentence of the first paragraph of a doc
// comment text, on one line. A sentence ends at ".", "?" or "!" followed by
// white space or the end of the text; the period of an abbreviation ("e.g.",
// "i.e.", "vs.", "cf.", and "etc." before a lower-case word), of a number
// ("2.14") or inside a code span does not end it. go/doc's Synopsis is not
// used because it would cut "e.g." after "e.g".
func firstSentence(text string) string {
	s := cutSentence(text)
	if strings.HasSuffix(s, ":") { // the sentence introduces a list or a code block
		return s[:len(s)-1] + "."
	}
	return s
}

func cutSentence(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	para, _, _ := strings.Cut(strings.TrimSpace(text), "\n\n")
	s := strings.Join(strings.Fields(para), " ")
	inCode := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '`' {
			inCode = !inCode
			continue
		}
		if inCode || (c != '.' && c != '?' && c != '!') {
			continue
		}
		end := i + 1
		for end < len(s) && strings.IndexByte(`)"'`, s[end]) >= 0 {
			end++
		}
		if end < len(s) && s[end] != ' ' {
			continue
		}
		if c == '.' && (i > 0 && s[i-1] == '.' || !sentenceEnds(s, i, end)) { // "..." is an ellipsis
			continue
		}
		return s[:end]
	}
	return s
}

// sentenceEnds decides whether the period at s[i] ends the sentence; end is
// the index after the period and any closing quotes.
func sentenceEnds(s string, i, end int) bool {
	start := strings.LastIndexByte(s[:i], ' ') + 1
	word := strings.ToLower(strings.TrimLeft(s[start:i+1], "(\"'"))
	if abbreviations[word] {
		return false
	}
	if word == "etc." {
		next := strings.TrimLeft(s[end:], " ")
		if next == "" {
			return true
		}
		r, _ := utf8.DecodeRuneInString(next)
		return !unicode.IsLower(r)
	}
	return true
}

var docLinkRE = regexp.MustCompile(`^\*?[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// mdText turns godoc text into Markdown for a table cell: [Name] doc links
// become code spans, text in code spans is kept as it is, and the characters
// that Markdown would interpret are escaped everywhere else.
func mdText(s string) string {
	var b strings.Builder
	for s != "" {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			b.WriteString(escapeProse(s))
			break
		}
		run := 1
		for i+run < len(s) && s[i+run] == '`' {
			run++
		}
		fence := s[i : i+run]
		rest := s[i+run:]
		b.WriteString(escapeProse(s[:i]))
		j := strings.Index(rest, fence)
		if j < 0 { // an unbalanced backtick is text
			b.WriteString(strings.Repeat("\\`", run))
			s = rest
			continue
		}
		b.WriteString(fence + rest[:j] + fence)
		s = rest[j+run:]
	}
	return b.String()
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// escapeProse escapes one stretch of text that has no code span.
func escapeProse(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '[':
			if j := strings.IndexByte(s[i:], ']'); j > 0 && (i == 0 || !isWordByte(s[i-1])) {
				inner := s[i+1 : i+j]
				after := i + j + 1
				if docLinkRE.MatchString(inner) && (after >= len(s) || (s[after] != '(' && s[after] != '[')) {
					b.WriteString("`" + strings.TrimPrefix(inner, "*") + "`")
					i += j
					continue
				}
			}
			b.WriteString(`\[`)
		case ']', '*', '{', '}', '|', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '_':
			prevWord := i > 0 && isAlnum(s[i-1])
			nextWord := i+1 < len(s) && isAlnum(s[i+1])
			if prevWord && nextWord {
				b.WriteByte('_')
			} else {
				b.WriteString(`\_`)
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isAlnum(c byte) bool { return isWordByte(c) && c != '_' }
