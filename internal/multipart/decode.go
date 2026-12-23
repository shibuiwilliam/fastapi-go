package multipart

import (
	"unicode/utf8"
)

// latin1String converts bytes to a string by mapping each byte to the code
// point of the same value (Python's bytes.decode("latin-1")).
func latin1String(b []byte) string {
	ascii := true
	for _, c := range b {
		if c >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	out := make([]byte, 0, len(b)+len(b)/2)
	for _, c := range b {
		out = utf8.AppendRune(out, rune(c))
	}
	return string(out)
}

// userSafeDecode is Starlette's _user_safe_decode: strict UTF-8, falling back
// to latin-1.
func userSafeDecode(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return latin1String(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// unquotePlus reproduces urllib.parse.unquote_plus(b.decode("latin-1")), as
// Starlette's FormParser applies it to url-encoded names and values:
//
//   - '+' becomes a space;
//   - the string is split into ASCII runs and non-ASCII runs (urllib's
//     _asciire); only ASCII runs are percent-decoded, and the decoded bytes
//     together with the run's literal ASCII are decoded as UTF-8 with the
//     "replace" error handler;
//   - raw non-ASCII bytes are therefore latin-1 characters (not UTF-8), which
//     is why "é" sent as raw UTF-8 arrives as "Ã©".
func unquotePlus(b []byte) string {
	simple := true
	for _, c := range b {
		if c == '+' || c == '%' || c >= utf8.RuneSelf {
			simple = false
			break
		}
	}
	if simple {
		return string(b)
	}
	out := make([]byte, 0, len(b)+8)
	run := make([]byte, 0, 64)
	for i := 0; i < len(b); {
		if b[i] >= utf8.RuneSelf {
			out = utf8.AppendRune(out, rune(b[i]))
			i++
			continue
		}
		run = run[:0]
		for ; i < len(b) && b[i] < utf8.RuneSelf; i++ {
			c := b[i]
			switch {
			case c == '+':
				run = append(run, ' ')
			case c == '%' && i+2 < len(b) && isHex(b[i+1]) && isHex(b[i+2]):
				run = append(run, unhex(b[i+1])<<4|unhex(b[i+2]))
				i += 2
			default:
				run = append(run, c)
			}
		}
		out = appendUTF8Replace(out, run)
	}
	return string(out)
}

// appendUTF8Replace appends src decoded as UTF-8 to dst, replacing each
// maximal invalid subpart with U+FFFD (what Python's errors="replace" does).
func appendUTF8Replace(dst, src []byte) []byte {
	for i := 0; i < len(src); {
		c := src[i]
		if c < utf8.RuneSelf {
			dst = append(dst, c)
			i++
			continue
		}
		if r, size := utf8.DecodeRune(src[i:]); r != utf8.RuneError || size > 1 {
			dst = append(dst, src[i:i+size]...)
			i += size
			continue
		}
		// Invalid: consume the lead byte and any continuation bytes that are
		// still valid for it.
		lo, hi := byte(0x80), byte(0xBF)
		total := 0
		switch {
		case c >= 0xC2 && c <= 0xDF:
			total = 2
		case c == 0xE0:
			total, lo = 3, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			total = 3
		case c == 0xED:
			total, hi = 3, 0x9F
		case c == 0xF0:
			total, lo = 4, 0x90
		case c >= 0xF1 && c <= 0xF3:
			total = 4
		case c == 0xF4:
			total, hi = 4, 0x8F
		}
		i++
		for k := 1; k < total && i < len(src) && src[i] >= lo && src[i] <= hi; k++ {
			i++
			lo, hi = 0x80, 0xBF
		}
		dst = append(dst, "�"...)
	}
	return dst
}
