package proxyheaders

import "math"

// pySpace reports whether the byte, read as a Latin-1 character, is removed by
// Python's str.strip() (and by int()): header values are decoded as Latin-1.
func pySpace(c byte) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, ' ', 0x85, 0xa0:
		return true
	}
	return false
}

// pyStrip is s.strip() of Python for a Latin-1 string.
func pyStrip(s string) string {
	for s != "" && pySpace(s[0]) {
		s = s[1:]
	}
	for s != "" && pySpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// pyInt is int(s) of Python for a Latin-1 string: white space around it, an
// optional sign, and ASCII digits with single underscores between two digits. A
// value that does not fit in an int is reported as not a number (Python has no limit
// but one of 4300 digits; a port is never that big).
func pyInt(s string) (int, bool) {
	s = pyStrip(s)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "" {
		return 0, false
	}
	var n uint64
	prevDigit := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case '0' <= c && c <= '9':
			d := uint64(c - '0')
			if n > (math.MaxInt64-d)/10 {
				return 0, false
			}
			n = n*10 + d
			prevDigit = true
		case c == '_' && prevDigit && i+1 < len(s) && '0' <= s[i+1] && s[i+1] <= '9':
			prevDigit = false
		default:
			return 0, false
		}
	}
	if neg {
		return -int(n), true
	}
	return int(n), true
}
