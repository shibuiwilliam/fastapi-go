// Package respx holds the byte-level helpers behind the response classes of
// the fastapi package: URL percent-quoting (urllib.parse.quote) and Set-Cookie
// formatting (http.cookies.SimpleCookie), as used by Starlette's
// RedirectResponse and Response.set_cookie.
//
// The package has no dependency on the rest of the framework.
package respx

import (
	"fmt"
	"strconv"
	"unicode/utf8"
)

// LocationSafe is the safe set Starlette's RedirectResponse passes to
// urllib.parse.quote for the Location header.
const LocationSafe = ":/%#?=@[]!$&'()*+,;"

const hexUpper = "0123456789ABCDEF"

// alwaysSafe marks the characters urllib.parse.quote never escapes
// (_ALWAYS_SAFE: ASCII letters, digits and "_.-~").
var alwaysSafe = func() (t [256]bool) {
	for c := 'a'; c <= 'z'; c++ {
		t[c], t[c-'a'+'A'] = true, true
	}
	for c := '0'; c <= '9'; c++ {
		t[c] = true
	}
	for _, c := range "_.-~" {
		t[c] = true
	}
	return t
}()

var locationSafe = safeTable(LocationSafe)

// safeTable returns the table of unescaped bytes for safe. Non-ASCII bytes of
// safe are ignored, as urllib.parse.quote encodes safe to ASCII with errors
// ignored.
func safeTable(safe string) [256]bool {
	t := alwaysSafe
	for i := 0; i < len(safe); i++ {
		if safe[i] < 0x80 {
			t[safe[i]] = true
		}
	}
	return t
}

// Quote percent-encodes the UTF-8 bytes of s except ASCII letters, digits,
// "_.-~" and the ASCII characters of safe, with uppercase hex digits (Python:
// urllib.parse.quote(s, safe=safe)). Invalid UTF-8 bytes are encoded as is.
func Quote(s, safe string) string {
	t := safeTable(safe)
	return quote(s, &t)
}

// QuoteLocation is Quote(s, LocationSafe) without building the table on each
// call; it is the encoding of RedirectResponse's Location header.
func QuoteLocation(s string) string { return quote(s, &locationSafe) }

func quote(s string, t *[256]bool) string {
	n := 0
	for i := 0; i < len(s); i++ {
		if !t[s[i]] {
			n++
		}
	}
	if n == 0 {
		return s
	}
	b := make([]byte, 0, len(s)+2*n)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if t[c] {
			b = append(b, c)
		} else {
			b = append(b, '%', hexUpper[c>>4], hexUpper[c&15])
		}
	}
	return string(b)
}

// Cookie describes a Set-Cookie header the way Starlette's Response.set_cookie
// builds it. Zero-valued string fields and false flags are omitted, which is
// what SimpleCookie does for empty attribute values.
type Cookie struct {
	// Key is the cookie name. It must consist of token characters and must
	// not be an attribute name such as "path" (http.cookies.CookieError).
	Key   string
	Value string
	// MaxAge is written when HasMaxAge is set, including 0 and negative
	// values.
	MaxAge    int
	HasMaxAge bool
	// Expires is written verbatim (an HTTP-date).
	Expires  string
	Path     string
	Domain   string
	SameSite string
	Secure   bool
	HTTPOnly bool
	// Partitioned adds the Partitioned flag (Python 3.14's SimpleCookie).
	Partitioned bool
}

// AppendHeader appends the header value, the output of
// SimpleCookie.output(header="").strip(): "key=value" followed by the set
// attributes sorted by their lowercase name, joined with "; ". Values with
// characters outside the token set are quoted. On error dst is returned
// unchanged.
func (c *Cookie) AppendHeader(dst []byte) ([]byte, error) {
	if !legalKey(c.Key) {
		return dst, fmt.Errorf("respx: illegal cookie key %q", c.Key)
	}
	dst = append(dst, c.Key...)
	dst = append(dst, '=')
	dst = appendQuoted(dst, c.Value)
	// Attributes in sorted order of their lowercase names: domain, expires,
	// httponly, max-age, partitioned, path, samesite, secure.
	if c.Domain != "" {
		dst = append(append(dst, "; Domain="...), c.Domain...)
	}
	if c.Expires != "" {
		dst = append(append(dst, "; expires="...), c.Expires...)
	}
	if c.HTTPOnly {
		dst = append(dst, "; HttpOnly"...)
	}
	if c.HasMaxAge {
		dst = strconv.AppendInt(append(dst, "; Max-Age="...), int64(c.MaxAge), 10)
	}
	if c.Partitioned {
		dst = append(dst, "; Partitioned"...)
	}
	if c.Path != "" {
		dst = append(append(dst, "; Path="...), c.Path...)
	}
	if c.SameSite != "" {
		dst = append(append(dst, "; SameSite="...), c.SameSite...)
	}
	if c.Secure {
		dst = append(dst, "; Secure"...)
	}
	return dst, nil
}

// legalChars marks http.cookies._LegalChars; unescaped additionally marks
// ' ()/<=>?@[]{}' (_UnescapedChars).
var legalChars, unescaped = func() (l, u [256]bool) {
	for _, r := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!#$%&'*+-.^_`|~:" {
		l[r], u[r] = true, true
	}
	for _, r := range " ()/<=>?@[]{}" {
		u[r] = true
	}
	return l, u
}()

// reservedKeys are the attribute names SimpleCookie refuses as cookie names.
var reservedKeys = [...]string{"expires", "path", "comment", "domain", "max-age", "secure", "httponly", "version", "samesite", "partitioned"}

// ValidKey reports whether k is a cookie name AppendHeader accepts.
func ValidKey(k string) bool { return legalKey(k) }

func legalKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		if !legalChars[k[i]] {
			return false
		}
	}
	for _, r := range reservedKeys {
		if equalFoldASCII(k, r) {
			return false
		}
	}
	return true
}

func equalFoldASCII(a, lower string) bool {
	if len(a) != len(lower) {
		return false
	}
	for i := 0; i < len(a); i++ {
		c := a[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// appendQuoted appends http.cookies._quote(s): s itself if it is a non-empty
// run of legal characters, else a double-quoted string in which '"' and '\'
// are backslash-escaped, characters below U+0100 outside _UnescapedChars become
// \ooo octal escapes, and the rest (U+0100 and above, which Starlette cannot
// encode as latin-1 and rejects) is passed through as UTF-8.
func appendQuoted(dst []byte, s string) []byte {
	plain := s != ""
	for i := 0; plain && i < len(s); i++ {
		plain = legalChars[s[i]]
	}
	if plain {
		return append(dst, s...)
	}
	dst = append(dst, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			switch {
			case c == '"' || c == '\\':
				dst = append(dst, '\\', c)
			case unescaped[c]:
				dst = append(dst, c)
			default:
				dst = appendOctal(dst, c)
			}
			i++
			continue
		}
		r, size := decodeRune(s[i:])
		switch {
		case r < 0x100 && size > 0: // U+0080..U+00FF: a latin-1 character
			dst = appendOctal(dst, byte(r))
		case size > 0:
			dst = append(dst, s[i:i+size]...)
		default: // invalid UTF-8 byte
			dst = appendOctal(dst, c)
			size = 1
		}
		i += size
	}
	return append(dst, '"')
}

func appendOctal(dst []byte, c byte) []byte {
	return append(dst, '\\', '0'+c>>6, '0'+(c>>3)&7, '0'+c&7)
}

// decodeRune decodes the first rune of s; size is 0 for invalid UTF-8.
func decodeRune(s string) (r rune, size int) {
	r, size = utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size <= 1 {
		return r, 0
	}
	return r, size
}
