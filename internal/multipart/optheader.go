package multipart

import "strings"

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

const spaceTab = " \t"

// splitParams splits s on ';' outside quoted strings, where a backslash
// escapes the next character inside quotes (python-multipart _parseparam).
func splitParams(s string) []string {
	var segments []string
	start := 0
	quoted, escaped := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case c == ';' && !quoted:
			segments = append(segments, s[start:i])
			start = i + 1
		}
	}
	segments = append(segments, s[start:])
	for i, seg := range segments {
		if k, v, ok := strings.Cut(seg, "="); ok {
			seg = asciiLower(strings.TrimRight(k, spaceTab)) + "=" + strings.TrimLeft(v, spaceTab)
		}
		segments[i] = strings.Trim(seg, spaceTab)
	}
	return segments
}

// ParseOptionsHeader splits a header such as Content-Type or
// Content-Disposition into its lower-cased main value and its parameters
// (python-multipart parse_options_header, which Starlette uses for both).
//
// The input is treated as a byte string where every byte is one character
// (latin-1), and the returned strings are in the same form. Parameter names
// are lower-cased; quoted values are unquoted (only \\ and \" are unescaped);
// RFC 5987/2231 extended parameters (name containing '*') are ignored; a later
// parameter replaces an earlier one with the same name; and, as a workaround
// for IE6, a filename that looks like a Windows path is reduced to its last
// component.
func ParseOptionsHeader(value string) (string, map[string]string) {
	params := map[string]string{}
	if value == "" {
		return "", params
	}
	if !strings.Contains(value, ";") {
		return asciiLower(strings.Trim(value, spaceTab)), params
	}
	segs := splitParams(value)
	for _, seg := range segs[1:] {
		key, val, _ := strings.Cut(seg, "=")
		if strings.Contains(key, "*") {
			continue
		}
		if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
			val = val[1 : len(val)-1]
			val = strings.ReplaceAll(val, `\\`, `\`)
			val = strings.ReplaceAll(val, `\"`, `"`)
		}
		if key == "filename" && (substr(val, 1, 3) == `:\` || substr(val, 0, 2) == `\\`) {
			val = val[strings.LastIndexByte(val, '\\')+1:]
		}
		params[key] = val
	}
	return asciiLower(segs[0]), params
}

// substr is Python's s[from:to] for non-negative indexes.
func substr(s string, from, to int) string {
	if from > len(s) {
		return ""
	}
	if to > len(s) {
		to = len(s)
	}
	return s[from:to]
}
