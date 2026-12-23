// Package urlx implements the URL, query string, Host header and Cookie header
// helpers that Starlette gets from urllib.parse, http.cookies and its own
// datastructures module. They follow Python's behaviour (lenient percent
// decoding with errors="replace", parse_qsl with keep_blank_values, urlsplit /
// urlunsplit) rather than net/url, whose parsers reject input that Starlette
// accepts.
//
// All strings are "Python-like": a header or query byte >= 0x80 is first mapped
// to the rune of the same value ([Latin1]) by callers that need Starlette's
// latin-1 decoding.
package urlx

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Latin1 decodes s as latin-1: every byte >= 0x80 becomes the rune with the
// same value, so the result is valid UTF-8. ASCII-only input is returned as is.
func Latin1(s string) string {
	i := 0
	for i < len(s) && s[i] < utf8.RuneSelf {
		i++
	}
	if i == len(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + (len(s) - i))
	b.WriteString(s[:i])
	for ; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return b.String()
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// Unquote percent-decodes s like urllib.parse.unquote (encoding="utf-8",
// errors="replace"). With plus, "+" is first turned into a space
// (unquote_plus). Each maximal run of ASCII characters is decoded on its own;
// non-ASCII characters are kept as they are. Invalid "%XX" sequences stay
// literal and invalid UTF-8 becomes U+FFFD per maximal subpart.
func Unquote(s string, plus bool) string {
	hasPercent := strings.IndexByte(s, '%') >= 0
	if plus && strings.IndexByte(s, '+') >= 0 {
		s = strings.ReplaceAll(s, "+", " ")
	}
	if !hasPercent {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] >= utf8.RuneSelf {
			j := i
			for j < len(s) && s[j] >= utf8.RuneSelf {
				j++
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		j := i
		for j < len(s) && s[j] < utf8.RuneSelf {
			j++
		}
		run := s[i:j]
		i = j
		if strings.IndexByte(run, '%') < 0 {
			out.WriteString(run)
			continue
		}
		buf := make([]byte, 0, len(run))
		for k := 0; k < len(run); k++ {
			if run[k] == '%' && k+2 < len(run) {
				h, ok1 := unhex(run[k+1])
				l, ok2 := unhex(run[k+2])
				if ok1 && ok2 {
					buf = append(buf, h<<4|l)
					k += 2
					continue
				}
			}
			buf = append(buf, run[k])
		}
		out.WriteString(decodeReplace(buf))
	}
	return out.String()
}

// decodeReplace decodes b as UTF-8, replacing each maximal invalid subpart with
// U+FFFD like CPython's errors="replace".
func decodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 8)
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r != utf8.RuneError || size > 1 {
			sb.Write(b[:size])
			b = b[size:]
			continue
		}
		sb.WriteRune(utf8.RuneError)
		b = b[invalidPrefixLen(b):]
	}
	return sb.String()
}

// invalidPrefixLen returns the length of the maximal subpart of an ill-formed
// sequence at the start of b (Unicode 3.9, Table 3-7).
func invalidPrefixLen(b []byte) int {
	lo, hi := byte(0x80), byte(0xBF)
	need := 0
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
		need = 2
	case c == 0xED:
		need, hi = 2, 0x9F
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(b) {
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xBF
		n++
	}
	return n
}

// ParseQSL calls fn for every name/value pair of the query string s like
// urllib.parse.parse_qsl(s, keep_blank_values=keepBlank): pairs are separated
// by "&" only, empty segments are skipped, "+" means space and percent escapes
// are decoded leniently ([Unquote]).
func ParseQSL(s string, keepBlank bool, fn func(name, value string)) {
	for s != "" {
		var seg string
		if i := strings.IndexByte(s, '&'); i >= 0 {
			seg, s = s[:i], s[i+1:]
		} else {
			seg, s = s, ""
		}
		if seg == "" {
			continue
		}
		name, value, found := strings.Cut(seg, "=")
		if !found && !keepBlank {
			continue
		}
		if value == "" && !keepBlank {
			continue
		}
		fn(Unquote(name, true), Unquote(value, true))
	}
}

// Parts are the five components of urllib.parse.SplitResult.
type Parts struct {
	Scheme, Netloc, Path, Query, Fragment string
}

func isSchemeChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'
}

// Split splits raw like urllib.parse.urlsplit (the scheme is lower-cased).
func Split(raw string) Parts {
	var p Parts
	raw = strings.TrimLeft(raw, "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f ")
	if strings.ContainsAny(raw, "\t\r\n") {
		raw = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(raw)
	}
	if i := strings.IndexByte(raw, ':'); i > 0 {
		c := raw[0]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			ok := true
			for j := 0; j < i; j++ {
				if !isSchemeChar(raw[j]) {
					ok = false
					break
				}
			}
			if ok {
				p.Scheme = strings.ToLower(raw[:i])
				raw = raw[i+1:]
			}
		}
	}
	if strings.HasPrefix(raw, "//") {
		rest := raw[2:]
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		p.Netloc = rest[:end]
		raw = rest[end:]
	}
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw, p.Fragment = raw[:i], raw[i+1:]
	}
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		raw, p.Query = raw[:i], raw[i+1:]
	}
	p.Path = raw
	return p
}

var usesNetloc = map[string]bool{
	"ftp": true, "http": true, "gopher": true, "nntp": true, "telnet": true, "imap": true,
	"wais": true, "file": true, "mms": true, "https": true, "shttp": true, "snews": true,
	"prospero": true, "rtsp": true, "rtspu": true, "rsync": true, "svn": true, "svn+ssh": true,
	"sftp": true, "nfs": true, "git": true, "git+ssh": true, "ws": true, "wss": true,
}

// Unsplit joins the components like urllib.parse.urlunsplit.
func Unsplit(p Parts) string {
	url := p.Path
	switch {
	case p.Netloc != "":
		if url != "" && url[0] != '/' {
			url = "/" + url
		}
		url = "//" + p.Netloc + url
	case strings.HasPrefix(url, "//"):
		url = "//" + url
	case p.Scheme != "" && usesNetloc[p.Scheme] && (url == "" || url[0] == '/'):
		url = "//" + url
	}
	if p.Scheme != "" {
		url = p.Scheme + ":" + url
	}
	if p.Query != "" {
		url += "?" + p.Query
	}
	if p.Fragment != "" {
		url += "#" + p.Fragment
	}
	return url
}

// Userinfo returns the user name and password of netloc (SplitResult.username
// and .password). The has flags are false for a missing part.
func Userinfo(netloc string) (user string, hasUser bool, pass string, hasPass bool) {
	i := strings.LastIndexByte(netloc, '@')
	if i < 0 {
		return "", false, "", false
	}
	user, pass, hasPass = strings.Cut(netloc[:i], ":")
	return user, true, pass, hasPass
}

// hostinfo is SplitResult._hostinfo: everything before "[" is ignored when the
// host is bracketed (so "a[b]" has the hostname "b"), and an unmatched "[" takes
// the rest of the string.
func hostinfo(netloc string) (hostname, port string) {
	if i := strings.LastIndexByte(netloc, '@'); i >= 0 {
		netloc = netloc[i+1:]
	}
	if _, bracketed, ok := strings.Cut(netloc, "["); ok {
		hostname, rest, _ := strings.Cut(bracketed, "]")
		_, port, _ = strings.Cut(rest, ":")
		return hostname, port
	}
	hostname, port, _ = strings.Cut(netloc, ":")
	return hostname, port
}

// Hostname returns the lower-cased host of netloc without brackets
// (SplitResult.hostname); "" if there is none.
func Hostname(netloc string) string {
	h, _ := hostinfo(netloc)
	return strings.ToLower(h)
}

// Port returns the port of netloc (SplitResult.port). ok is false if there is no
// port, or if it is not a number in 0..65535 (where Python raises ValueError).
func Port(netloc string) (port int, ok bool) {
	_, p := hostinfo(netloc)
	if p == "" {
		return 0, false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return 0, false
		}
	}
	if !validPort(p) {
		return 0, false
	}
	n, _ := strconv.Atoi(strings.TrimLeft(p, "0"))
	return n, true
}

// hostRE mirrors starlette._utils._HOST_RE.
var hostRE = regexp.MustCompile(`(?i)^(?P<host>[a-z0-9._~%!$&'()*+,;=-]+|\[(?:(?P<ipv6>[a-f0-9]*:[a-f0-9.:]+)|(?-i:v)[a-f0-9]+\.[a-z0-9._~!$&'()*+,;=:-]+)\])(?::(?P<port>[0-9]+))?$`)

var (
	hostREIPv6 = hostRE.SubexpIndex("ipv6")
	hostREPort = hostRE.SubexpIndex("port")
)

// ParseHostHeader validates a Host header like starlette._utils.parse_host_header
// and returns the authority (host[:port], brackets kept). ok is false for an
// invalid header or a port above 65535; callers then fall back to the server
// address.
func ParseHostHeader(h string) (authority string, ok bool) {
	if h == "" {
		return "", false
	}
	// ASGI reads headers as Latin-1, and no character of the host syntax is outside ASCII.
	// The expression below is case-insensitive over Unicode, so on UTF-8 bytes it would take
	// U+212A (Kelvin sign) and U+017F (long s) for "k" and "s".
	for i := 0; i < len(h); i++ {
		if h[i] >= 0x80 {
			return "", false
		}
	}
	if simpleHost(h) {
		return h, true
	}
	m := hostRE.FindStringSubmatch(h)
	if m == nil {
		return "", false
	}
	if v6 := m[hostREIPv6]; v6 != "" {
		a, err := netip.ParseAddr(v6)
		if err != nil || !a.Is6() || a.Zone() != "" {
			return "", false
		}
	}
	if p := m[hostREPort]; p != "" && !validPort(p) {
		return "", false
	}
	return h, true
}

// simpleHost is the fast path for the overwhelmingly common "name", "name:port"
// and "a.b.c:port" Host headers: letters, digits, ".", "-" and an optional
// ":digits" suffix.
func simpleHost(h string) bool {
	host := h
	port := ""
	if i := strings.LastIndexByte(h, ':'); i >= 0 {
		host, port = h[:i], h[i+1:]
		if port == "" || !validPort(port) {
			return false
		}
		for j := 0; j < len(port); j++ {
			if port[j] < '0' || port[j] > '9' {
				return false
			}
		}
	}
	if host == "" {
		return false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func validPort(p string) bool {
	p = strings.TrimLeft(p, "0")
	if len(p) > 5 {
		return false
	}
	if p == "" {
		return true
	}
	n, err := strconv.Atoi(p)
	return err == nil && n <= 65535
}

// Server is the (host, port) pair of an ASGI scope "server" entry.
type Server struct {
	Host string
	// Port 0 means "no port" (a unix socket).
	Port int
	// Has reports whether the server address is known.
	Has bool
}

// ScopeURL carries the parts of an ASGI scope that URL(scope=...) uses.
type ScopeURL struct {
	// Scheme defaults to "http".
	Scheme string
	Server Server
	// Path is the decoded path (scope["path"]) and Query the raw query string.
	Path, Query string
	// Host is the Host header; HasHost reports whether it is present.
	Host    string
	HasHost bool
}

func defaultPort(scheme string) int {
	switch scheme {
	case "http", "ws":
		return 80
	case "https", "wss":
		return 443
	}
	return -1
}

// FromScope builds the request URL the way starlette.datastructures.URL does for
// URL(scope=...): the Host header if valid, else the server address (default
// port omitted, IPv6 bracketed), else a relative URL.
func FromScope(s ScopeURL) string {
	scheme := s.Scheme
	if scheme == "" {
		scheme = "http"
	}
	path := s.Path
	if strings.ContainsAny(path, "?#\\") {
		path = strings.NewReplacer("?", "%3F", "#", "%23", "\\", "%5C").Replace(path)
	}
	var netloc string
	hasNetloc := false
	if s.HasHost {
		if a, ok := ParseHostHeader(s.Host); ok {
			netloc, hasNetloc = a, true
		}
	}
	if !hasNetloc && s.Server.Has && s.Server.Port != 0 {
		host := s.Server.Host
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			host = "[" + host + "]"
		}
		if s.Server.Port == defaultPort(scheme) {
			netloc = host
		} else {
			netloc = host + ":" + strconv.Itoa(s.Server.Port)
		}
		hasNetloc = true
	}
	if hasNetloc {
		return Unsplit(Parts{Scheme: scheme, Netloc: netloc, Path: path, Query: s.Query})
	}
	if strings.HasPrefix(path, "//") {
		path = "/%2F" + path[2:]
	}
	if s.Query != "" {
		return path + "?" + s.Query
	}
	return path
}

func isPySpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	}
	return r > 0xff && strings.ContainsRune("                　", r)
}

// CookieParse calls fn for every cookie of a Cookie header value in order,
// using starlette.requests.cookie_parser (adapted from Django): it splits on
// ";" and the first "=", a chunk without "=" has the empty name, names and
// values are stripped, and values are unquoted like http.cookies._unquote. A
// later cookie with the same name must replace an earlier one in the caller.
func CookieParse(s string, fn func(name, value string)) {
	for s != "" {
		var chunk string
		if i := strings.IndexByte(s, ';'); i >= 0 {
			chunk, s = s[:i], s[i+1:]
		} else {
			chunk, s = s, ""
		}
		key, val, found := strings.Cut(chunk, "=")
		if !found {
			key, val = "", chunk
		}
		key, val = strings.TrimFunc(key, isPySpace), strings.TrimFunc(val, isPySpace)
		if key != "" || val != "" {
			fn(key, cookieUnquote(val))
		}
	}
}

// cookieUnquote is http.cookies._unquote: strip one pair of double quotes and
// decode "\ooo" octal escapes (first digit 0-3) and "\c" quoted characters.
func cookieUnquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	s = s[1 : len(s)-1]
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			j := strings.IndexByte(s[i:], '\\')
			if j < 0 {
				b.WriteString(s[i:])
				break
			}
			b.WriteString(s[i : i+j])
			i += j
			continue
		}
		if i+3 < len(s) && s[i+1] >= '0' && s[i+1] <= '3' && s[i+2] >= '0' && s[i+2] <= '7' && s[i+3] >= '0' && s[i+3] <= '7' {
			b.WriteRune(rune(s[i+1]-'0')<<6 | rune(s[i+2]-'0')<<3 | rune(s[i+3]-'0'))
			i += 4
			continue
		}
		if i+1 < len(s) && s[i+1] != '\n' {
			r, size := utf8.DecodeRuneInString(s[i+1:])
			b.WriteRune(r)
			i += 1 + size
			continue
		}
		b.WriteByte('\\')
		i++
	}
	return b.String()
}
