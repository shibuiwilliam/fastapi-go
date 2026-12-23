package schema

import (
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

// HTTPURL is a web address that was parsed and normalized as pydantic's HttpUrl does:
// the scheme is http or https, the host is required, and the text is at most 2083
// characters. The value is the normalized text (the host in lower case or Punycode, a
// default port and the dots of the path removed, an empty path "/", what needs it
// percent-encoded; the rules of the WHATWG URL standard that pydantic-core's url crate
// follows). It compiles to KindWebURL and is documented as
// {"type": "string", "format": "uri", "minLength": 1, "maxLength": 2083}.
//
// The validation is about syntax, not safety: it is no defence against server-side request
// forgery. Loopback, link-local and private addresses, "localhost", and the abbreviated IPv4
// notations that normalize to them ("http://0x7f.1/" is "http://127.0.0.1/") are all accepted;
// check the host before the server fetches the address.
//
// The errors are pydantic's: url_too_long (the input has more than 2083 bytes),
// url_parsing (with the message of the url crate in ctx.error), url_scheme and, for a
// value that is not a string, url_type.
type HTTPURL string

// AnyURL is a URL of any scheme, parsed and normalized as pydantic's AnyUrl does. It
// is HTTPURL without the scheme and length limits, and the host may be missing
// ("mailto:a@b.c"). KindWebURL; {"type": "string", "format": "uri", "minLength": 1}. There
// is no limit on the length, as in pydantic, so a program that must bound its input checks
// the length of the request first. Like HTTPURL it is not a defence against server-side
// request forgery.
type AnyURL string

// String returns the normalized address.
func (u HTTPURL) String() string { return string(u) }

// String returns the normalized address.
func (u AnyURL) String() string { return string(u) }

// URL returns the address parsed by net/url, or nil when it is empty or does not parse
// (a value that was validated always parses).
func (u HTTPURL) URL() *url.URL { return parseNetURL(string(u)) }

// URL returns the address parsed by net/url, or nil when it is empty or does not parse.
func (u AnyURL) URL() *url.URL { return parseNetURL(string(u)) }

func parseNetURL(s string) *url.URL {
	p, err := url.Parse(s)
	if err != nil {
		return nil
	}
	return p
}

// ParseHTTPURL validates and normalizes an address as HttpUrl does. The error is the
// pydantic message.
func ParseHTTPURL(s string) (HTTPURL, error) {
	out, e := validateWebURL(s, true)
	if e != nil {
		return "", fmt.Errorf("%s", e.Msg)
	}
	return HTTPURL(out), nil
}

// ParseAnyURL validates and normalizes an address as AnyUrl does.
func ParseAnyURL(s string) (AnyURL, error) {
	out, e := validateWebURL(s, false)
	if e != nil {
		return "", fmt.Errorf("%s", e.Msg)
	}
	return AnyURL(out), nil
}

// MarshalText implements encoding.TextMarshaler.
func (u HTTPURL) MarshalText() ([]byte, error) { return []byte(u), nil }

// MarshalText implements encoding.TextMarshaler.
func (u AnyURL) MarshalText() ([]byte, error) { return []byte(u), nil }

// UnmarshalText implements encoding.TextUnmarshaler with ParseHTTPURL.
func (u *HTTPURL) UnmarshalText(text []byte) error {
	v, err := ParseHTTPURL(string(text))
	if err != nil {
		return err
	}
	*u = v
	return nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseAnyURL.
func (u *AnyURL) UnmarshalText(text []byte) error {
	v, err := ParseAnyURL(string(text))
	if err != nil {
		return err
	}
	*u = v
	return nil
}

var (
	typeHTTPURL = reflect.TypeFor[HTTPURL]()
	typeAnyURL  = reflect.TypeFor[AnyURL]()
)

const httpURLMaxLength = 2083 // HttpUrl: UrlConstraints(max_length=2083)

// validateWebURL is the url validator of pydantic-core for HttpUrl (httpOnly) and
// AnyUrl: the length of the input, the parse, then the scheme.
func validateWebURL(s string, httpOnly bool) (string, *ErrorDetail) {
	if httpOnly && len(s) > httpURLMaxLength {
		return "", errDetail("url_too_long", s, "max_length", httpURLMaxLength)
	}
	if s == "" {
		return "", errDetail("url_parsing", s, "error", "input is empty")
	}
	out, scheme, msg := whatwgParse(s)
	if msg != "" {
		return "", errDetail("url_parsing", s, "error", msg)
	}
	if httpOnly && scheme != "http" && scheme != "https" {
		return "", errDetail("url_scheme", s, "expected_schemes", "'http' or 'https'")
	}
	return out, nil
}

// ---- the WHATWG URL parser (without a base URL) -----------------------------

func specialScheme(s string) (defaultPort int, ok bool) {
	switch s {
	case "http", "ws":
		return 80, true
	case "https", "wss":
		return 443, true
	case "ftp":
		return 21, true
	case "file":
		return -1, true
	}
	return 0, false
}

type encodeSet uint8

const (
	setC0 encodeSet = iota
	setFragment
	setQuery
	setSpecialQuery
	setPath
	setUserinfo
)

func inEncodeSet(c byte, set encodeSet) bool {
	if c < 0x20 || c > 0x7e {
		return true
	}
	switch set {
	case setC0:
		return false
	case setFragment:
		return strings.IndexByte(` "<>`+"`", c) >= 0
	case setQuery:
		return strings.IndexByte(` "#<>`, c) >= 0
	case setSpecialQuery:
		return strings.IndexByte(` "#<>'`, c) >= 0
	case setPath:
		return strings.IndexByte(` "#<>?`+"`{}", c) >= 0
	}
	return strings.IndexByte(` "#<>?`+"`{}/:;=@[\\]^|", c) >= 0
}

const upperHex = "0123456789ABCDEF"

func pctEncode(s string, set encodeSet) string {
	clean := true
	for i := 0; i < len(s); i++ {
		if inEncodeSet(s[i], set) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		if c := s[i]; inEncodeSet(c, set) {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&15])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// urlStripper removes the ASCII tab and newlines that the URL parser ignores.
var urlStripper = strings.NewReplacer("\t", "", "\n", "", "\r", "")

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// whatwgParse parses an absolute URL. It returns the serialization and the scheme, or
// the message of the url crate's ParseError.
func whatwgParse(input string) (out, scheme, errMsg string) {
	const relative = "relative URL without a base"
	s := strings.TrimFunc(input, func(r rune) bool { return r <= 0x20 })
	s = urlStripper.Replace(s)
	if s == "" || !isAlpha(s[0]) {
		return "", "", relative
	}
	i := 1
	for i < len(s) && (isAlpha(s[i]) || s[i] >= '0' && s[i] <= '9' || s[i] == '+' || s[i] == '-' || s[i] == '.') {
		i++
	}
	if i >= len(s) || s[i] != ':' {
		return "", "", relative
	}
	scheme = strings.ToLower(s[:i])
	rest := s[i+1:]
	defPort, special := specialScheme(scheme)
	if !special {
		defPort = -1 // no default port: ":0" is a port like any other
	}

	// the fragment and the query come off the end
	var frag, query *string
	if k := strings.IndexByte(rest, '#'); k >= 0 {
		f := pctEncode(rest[k+1:], setFragment)
		frag, rest = &f, rest[:k]
	}
	if k := strings.IndexByte(rest, '?'); k >= 0 {
		qs := setQuery
		if special {
			qs = setSpecialQuery
		}
		q := pctEncode(rest[k+1:], qs)
		query, rest = &q, rest[:k]
	}

	var b strings.Builder
	b.WriteString(scheme)
	b.WriteByte(':')
	hasAuthority := false
	switch {
	case scheme == "file":
		// a file URL has an empty host, or "localhost" (which is empty too)
		rest = strings.TrimPrefix(rest, "//")
		k := strings.IndexAny(rest, `/\`)
		host := rest
		if k >= 0 {
			host, rest = rest[:k], rest[k:]
		} else {
			rest = ""
		}
		if host != "" && !strings.EqualFold(host, "localhost") {
			h, msg := parseSpecialHost(host)
			if msg != "" {
				return "", "", msg
			}
			b.WriteString("//" + h)
		} else {
			b.WriteString("//")
		}
		b.WriteString(normalizePath(rest, true))
		if query != nil {
			b.WriteString("?" + *query)
		}
		if frag != nil {
			b.WriteString("#" + *frag)
		}
		return b.String(), scheme, ""
	case special:
		rest = strings.TrimLeft(rest, `/\`)
		hasAuthority = true
	case strings.HasPrefix(rest, "//"):
		rest, hasAuthority = rest[2:], true
	}
	if hasAuthority {
		end := len(rest)
		for k := 0; k < len(rest); k++ {
			if c := rest[k]; c == '/' || special && c == '\\' {
				end = k
				break
			}
		}
		authority := rest[:end]
		rest = rest[end:]
		host, port, creds, msg := parseAuthority(authority, special, defPort, rest == "" && query == nil && frag == nil)
		if msg != "" {
			return "", "", msg
		}
		b.WriteString("//")
		b.WriteString(creds)
		b.WriteString(host)
		if port >= 0 {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(port))
		}
	}
	switch {
	case special || hasAuthority || strings.HasPrefix(rest, "/"):
		b.WriteString(normalizePath(rest, special))
	default:
		b.WriteString(pctEncode(rest, setC0)) // a path that cannot be a base ("mailto:a@b.c")
	}
	if query != nil {
		b.WriteByte('?')
		b.WriteString(*query)
	}
	if frag != nil {
		b.WriteByte('#')
		b.WriteString(*frag)
	}
	return b.String(), scheme, ""
}

// parseAuthority splits userinfo, host and port. creds is the serialized
// "user:pass@" (or "").
func parseAuthority(a string, special bool, defPort int, atEnd bool) (host string, port int, creds, errMsg string) {
	port = -1
	sawAt := false
	if k := strings.LastIndexByte(a, '@'); k >= 0 {
		sawAt = true
		user, pass, hasPass := strings.Cut(a[:k], ":")
		if user != "" || pass != "" {
			creds = pctEncode(user, setUserinfo)
			if hasPass && pass != "" {
				creds += ":" + pctEncode(pass, setUserinfo)
			}
			creds += "@"
		}
		a = a[k+1:]
	}
	hostText, portText := a, ""
	hasPort := false
	if strings.HasPrefix(a, "[") {
		k := strings.IndexByte(a, ']')
		if k < 0 {
			return "", -1, "", "invalid IPv6 address"
		}
		hostText = a[:k+1]
		if rest := a[k+1:]; rest != "" {
			if rest[0] != ':' {
				return "", -1, "", "invalid IPv6 address"
			}
			portText, hasPort = rest[1:], true
		}
	} else if k := strings.IndexByte(a, ':'); k >= 0 {
		hostText, portText, hasPort = a[:k], a[k+1:], true
	}
	if hostText == "" {
		// the url crate accepts "x://@" at the end of the input
		if special || creds != "" || sawAt && (!atEnd || a != "") || hasPort && portText != "" {
			return "", -1, "", "empty host"
		}
	}
	var msg string
	switch {
	case strings.HasPrefix(hostText, "["):
		host, msg = parseIPv6Host(hostText)
	case special:
		host, msg = parseSpecialHost(hostText)
	default:
		host, msg = parseOpaqueHost(hostText)
	}
	if msg != "" {
		return "", -1, "", msg
	}
	if hasPort && portText != "" {
		for i := 0; i < len(portText); i++ {
			if portText[i] < '0' || portText[i] > '9' {
				return "", -1, "", "invalid port number"
			}
		}
		digits := strings.TrimLeft(portText, "0")
		n := 0
		if digits != "" {
			var err error
			if n, err = strconv.Atoi(digits); err != nil || len(digits) > 5 || n > 65535 {
				return "", -1, "", "invalid port number"
			}
		}
		if n != defPort {
			port = n
		}
	}
	return host, port, creds, ""
}

func parseIPv6Host(h string) (string, string) {
	if !strings.HasSuffix(h, "]") {
		return "", "invalid IPv6 address"
	}
	a, err := netip.ParseAddr(h[1 : len(h)-1])
	if err != nil || !a.Is6() && !a.Is4In6() || a.Zone() != "" || strings.ContainsAny(h, "%") {
		return "", "invalid IPv6 address"
	}
	b := a.As16()
	var pieces [8]uint16
	for i := range pieces {
		pieces[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	// the first longest run of two or more zero pieces becomes "::"
	bestAt, bestLen := -1, 1
	for i := 0; i < 8; {
		if pieces[i] != 0 {
			i++
			continue
		}
		j := i
		for j < 8 && pieces[j] == 0 {
			j++
		}
		if j-i > bestLen {
			bestAt, bestLen = i, j-i
		}
		i = j
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i := 0; i < 8; i++ {
		if i == bestAt {
			sb.WriteString("::")
			i += bestLen - 1
			continue
		}
		if i > 0 && (bestAt < 0 || i != bestAt+bestLen) {
			sb.WriteByte(':')
		}
		sb.WriteString(strconv.FormatUint(uint64(pieces[i]), 16))
	}
	sb.WriteByte(']')
	return sb.String(), ""
}

// forbiddenDomain: the forbidden domain code points of the WHATWG standard.
func forbiddenDomain(c rune) bool {
	return c <= 0x20 || c == 0x7f || strings.ContainsRune("#/:<>?@[\\]^|%", c)
}

func parseSpecialHost(h string) (string, string) {
	dec := pctDecode(h)
	if !utf8.ValidString(dec) {
		dec = strings.ToValidUTF8(dec, "�")
	}
	dec = uts46Map(dec)
	if dec == "" {
		return "", "empty host"
	}
	for _, c := range dec {
		if forbiddenDomain(c) {
			return "", "invalid international domain name"
		}
	}
	if !isASCII(dec) {
		labels := strings.Split(dec, ".")
		for i, l := range labels {
			if !isASCII(l) {
				p, ok := punycodeEncode(l)
				if !ok {
					return "", "invalid international domain name"
				}
				labels[i] = "xn--" + p
			}
		}
		dec = strings.Join(labels, ".")
	}
	if endsInNumber(dec) {
		return parseIPv4Host(dec)
	}
	return dec, ""
}

func parseOpaqueHost(h string) (string, string) {
	for _, c := range h {
		if c == 0 || c == '\t' || c == '\n' || c == '\r' || c == ' ' || strings.ContainsRune("#/:<>?@[\\]^|", c) {
			return "", "invalid domain character"
		}
	}
	return pctEncode(h, setC0), ""
}

func pctDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if hi, ok1 := hexVal(s[i+1]); ok1 {
				if lo, ok2 := hexVal(s[i+2]); ok2 {
					b = append(b, byte(hi<<4|lo))
					i += 2
					continue
				}
			}
		}
		b = append(b, s[i])
	}
	return string(b)
}

// endsInNumber is the "ends in a number" checker: the last label is decimal digits or a
// hexadecimal number with 0x.
func endsInNumber(h string) bool {
	parts := strings.Split(h, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last == "" {
		return false
	}
	if strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

func parseIPv4Number(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, base = s[2:], 16
	case len(s) >= 2 && s[0] == '0':
		s, base = s[1:], 8
	}
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseIPv4Host(h string) (string, string) {
	const bad = "invalid IPv4 address"
	parts := strings.Split(h, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return "", bad
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, ok := parseIPv4Number(p)
		if !ok {
			return "", bad
		}
		nums[i] = n
	}
	for _, n := range nums[:len(nums)-1] {
		if n > 255 {
			return "", bad
		}
	}
	limit := uint64(1) << (8 * (5 - len(nums)))
	last := nums[len(nums)-1]
	if last >= limit {
		return "", bad
	}
	ip := last
	for i, n := range nums[:len(nums)-1] {
		ip += n << (8 * (3 - i))
	}
	return fmt.Sprintf("%d.%d.%d.%d", ip>>24&255, ip>>16&255, ip>>8&255, ip&255), ""
}

// normalizePath is the path state: segments, with "." and ".." resolved, each
// percent-encoded. For a special URL the separators are "/" and "\\" and an empty path
// is "/".
func normalizePath(p string, special bool) string {
	if p == "" {
		if special {
			return "/"
		}
		return ""
	}
	if special {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	if p[0] == '/' {
		p = p[1:]
	}
	var segs []string
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		last := i == len(parts)-1
		switch lower := strings.ToLower(seg); lower {
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
			if last {
				segs = append(segs, "")
			}
		case ".", "%2e":
			if last {
				segs = append(segs, "")
			}
		default:
			segs = append(segs, pctEncode(seg, setPath))
		}
	}
	return "/" + strings.Join(segs, "/")
}
