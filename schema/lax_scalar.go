package schema

import (
	"errors"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

// This file converts strings to scalars with pydantic-core's lax rules
// (docs/reference/pydantic.md 3.1-3.5, 3.11): bool, int, float and UUID. The
// functions return plain values and a failure flag or error text; lax.go turns
// failures into ErrorDetail values and stores the values with reflection.

// trimSpace is Rust's str::trim: it removes Unicode White_Space.
func trimSpace(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }

// asciiEqualFold reports whether s equals the lower-case ASCII word lower,
// ignoring ASCII case (Rust's eq_ignore_ascii_case; unlike strings.EqualFold it
// does not fold non-ASCII characters such as U+017F).
func asciiEqualFold(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// laxParseBool is str_as_bool: 0, f, n, no, off, false and 1, t, y, yes, on, true
// (letters in any ASCII case), with no surrounding space allowed.
func laxParseBool(s string) (v, ok bool) {
	switch len(s) {
	case 0:
		return false, false
	case 1:
		switch s[0] {
		case '0', 'f', 'F', 'n', 'N':
			return false, true
		case '1', 't', 'T', 'y', 'Y':
			return true, true
		}
		return false, false
	}
	switch {
	case asciiEqualFold(s, "no"), asciiEqualFold(s, "off"), asciiEqualFold(s, "false"):
		return false, true
	case asciiEqualFold(s, "on"), asciiEqualFold(s, "yes"), asciiEqualFold(s, "true"):
		return true, true
	}
	return false, false
}

// stripUnderscores is shared.rs strip_underscores: it removes the underscores of
// a string that has some, none at either end and no two in a row ("1_000" is
// "1000"); otherwise ok is false.
func stripUnderscores(s string) (string, bool) {
	if s == "" || s[0] == '_' || s[len(s)-1] == '_' || strings.IndexByte(s, '_') < 0 || strings.Contains(s, "__") {
		return "", false
	}
	return strings.ReplaceAll(s, "_", ""), true
}

// ---------------------------------------------------------------------------
// int

// maxIntDigits is the longest run of digits jiter reads as an integer (Python's
// int-from-str limit, 4300).
const maxIntDigits = 4300

// laxInt is a parsed integer: the sign and the magnitude; big means the
// magnitude does not fit a uint64 and mag is meaningless.
type laxInt struct {
	neg bool
	mag uint64
	big bool
}

type intStatus uint8

const (
	intOK intStatus = iota
	intInvalid
	intTooLong // int_parsing_size
)

// jiterInt is jiter's NumberInt::try_from: an optional '-' and decimal digits
// without leading zeros, nothing else. A run of more than 4300 digits is
// intTooLong whatever follows it.
func jiterInt(s string) (laxInt, intStatus) {
	var v laxInt
	i := 0
	if i < len(s) && s[i] == '-' {
		v.neg = true
		i++
	}
	if i >= len(s) || !isDig(s[i]) {
		return v, intInvalid
	}
	if s[i] == '0' {
		if i+1 == len(s) {
			return v, intOK
		}
		return v, intInvalid // a leading zero (or a stray character after the zero)
	}
	start := i
	for i < len(s) && isDig(s[i]) {
		d := uint64(s[i] - '0')
		if !v.big {
			if v.mag > (math.MaxUint64-d)/10 {
				v.big = true
			} else {
				v.mag = v.mag*10 + d
			}
		}
		i++
	}
	if i-start > maxIntDigits {
		return v, intTooLong
	}
	if i != len(s) {
		return v, intInvalid
	}
	return v, intOK
}

// stripLeadingZeros is shared.rs strip_leading_zeros: it drops leading zeros and
// the underscores among them, keeping one zero for "000" and "00.0".
func stripLeadingZeros(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	switch c := s[0]; {
	case c == '0':
	case c >= '1' && c <= '9', c == '-':
		return s, true
	default:
		return "", false
	}
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == '0' || c == '_':
		case c >= '1' && c <= '9', c == '-':
			return s[i:], true
		case c == '.':
			return s[i-1:], true
		default:
			return "", false
		}
	}
	return s[len(s)-1:], true
}

// cleanIntStr is shared.rs clean_int_str: it removes surrounding space, a sign,
// leading zeros, a ".0" suffix and underscores, so that the jiter grammar can
// read what Python's int() would read.
func cleanIntStr(s string) (string, bool) {
	s = trimSpace(s)
	if rest, ok := strings.CutPrefix(s, "+"); ok {
		if strings.HasPrefix(rest, "-") {
			return "", false
		}
		s = rest
	}
	neg := false
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		if strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "+") {
			return "", false
		}
		neg, s = true, rest
	}
	s, ok := stripLeadingZeros(s)
	if !ok {
		return "", false
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		if frac := s[i+1:]; frac != "" && strings.Trim(frac, "0") == "" {
			s = s[:i]
		}
	}
	if t, ok := stripUnderscores(s); ok {
		s = t
	}
	if neg {
		s = "-" + s
	}
	return s, true
}

// laxParseInt is str_as_int: it reads s as a Python int would be read by
// pydantic. It returns intTooLong for a run of more than 4300 digits and
// intInvalid for anything that is not an integer (int_parsing).
func laxParseInt(s string) (laxInt, intStatus) {
	v, st := jiterInt(s)
	if st != intInvalid {
		return v, st
	}
	c, ok := cleanIntStr(s)
	if !ok {
		return laxInt{}, intInvalid
	}
	v, st = jiterInt(c)
	if st != intOK {
		return laxInt{}, intInvalid // also a too-long cleaned string: int_parsing
	}
	return v, intOK
}

// int64 returns the value as int64 if it fits.
func (v laxInt) int64() (int64, bool) {
	if v.big {
		return 0, false
	}
	if v.neg {
		if v.mag > 1<<63 {
			return 0, false
		}
		return int64(-v.mag), true //nolint:gosec // two's complement negation of mag <= 2^63
	}
	if v.mag > math.MaxInt64 {
		return 0, false
	}
	return int64(v.mag), true
}

// ---------------------------------------------------------------------------
// float

// parseFloatPlain parses a string that already has the decimal syntax of
// spFloatSyntax (an out-of-range value is ±Inf or 0, like Rust).
func parseFloatPlain(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return f, true
}

// rustParseFloat is Rust's f64::from_str: an optional sign and either a decimal
// number (digits with an optional fraction, or a fraction alone, and an optional
// exponent; "1.", ".5" and "1E3" are numbers, "." and "e5" are not) or inf,
// infinity or nan in any ASCII case. A value out of range is ±Inf or 0.
func rustParseFloat(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	body, neg := s, false
	switch s[0] {
	case '+':
		body = s[1:]
	case '-':
		body, neg = s[1:], true
	}
	if body == "" {
		return 0, false
	}
	if c := body[0]; c == 'i' || c == 'I' || c == 'n' || c == 'N' {
		switch {
		case asciiEqualFold(body, "inf"), asciiEqualFold(body, "infinity"):
			if neg {
				return math.Inf(-1), true
			}
			return math.Inf(1), true
		case asciiEqualFold(body, "nan"):
			return math.NaN(), true
		}
		return 0, false
	}
	if !spFloatSyntax(s) {
		return 0, false
	}
	return parseFloatPlain(s)
}

// laxParseFloat is str_as_float: the trimmed text read as a Rust f64, else the
// text without underscores (not trimmed: " 1_0" fails).
func laxParseFloat(s string) (float64, bool) {
	if f, ok := rustParseFloat(trimSpace(s)); ok {
		return f, true
	}
	if t, ok := stripUnderscores(s); ok {
		return rustParseFloat(t)
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// uuid

// uuidParseError is the text of the uuid crate's error (version 1.23.4, the one
// pydantic-core 2.50.5 is built with) for a string Uuid::parse_str rejected.
func uuidParseError(s string) string {
	// parse_str: 32 -> simple; 36 -> hyphenated; 38 with braces and 45 with the urn
	// prefix -> hyphenated on the inner text. The failing InvalidUuid carries the
	// inner text and Hyphenated, or the whole text and Any.
	inner, req := s, uuidAny
	switch {
	case len(s) == 36:
		req = uuidHyphenated
	case len(s) == 38 && s[0] == '{' && s[37] == '}':
		inner, req = s[1:37], uuidHyphenated
	case len(s) == 45 && s[:9] == "urn:uuid:":
		inner, req = s[9:], uuidHyphenated
	}
	return uuidIntoErr(inner, req)
}

type uuidRequested uint8

const (
	uuidAny uuidRequested = iota
	uuidHyphenated
	uuidBraced
	uuidURN
)

// uuidIntoErr is InvalidUuid::into_err.
func uuidIntoErr(in string, req uuidRequested) string {
	if in == "" || len(in) > 45 {
		return "invalid length: found " + strconv.Itoa(len(in))
	}
	// the range the characters are checked in, and the format found
	start, end := 0, len(in)
	format := req
	switch {
	case (req == uuidAny || req == uuidBraced) && len(in) >= 2 && in[0] == '{' && in[len(in)-1] == '}':
		start, end, format = 1, len(in)-1, uuidBraced
	case req == uuidAny && strings.HasPrefix(in, "urn:uuid:"):
		start, format = len("urn:uuid:"), uuidURN
	}
	hyphens := 0
	var bounds [4]int
	body := in[start:end]
	for i, r := range body {
		b := byte(r) // the crate truncates the character to its low byte
		lower := b
		if lower >= 'A' && lower <= 'Z' {
			lower += 'a' - 'A'
		}
		switch {
		case (lower >= '0' && lower <= '9') || (lower >= 'a' && lower <= 'f'):
		case lower == '-':
			if format == uuidAny {
				format = uuidHyphenated
			}
			if hyphens < 4 {
				bounds[hyphens] = i
			}
			hyphens++
		default:
			return "invalid character: found `" + string(r) + "` at " + strconv.Itoa(i+start)
		}
	}
	if format == uuidAny {
		return "invalid length: found " + strconv.Itoa(len(in))
	}
	if hyphens != 4 {
		return "invalid group count: expected 5, found " + strconv.Itoa(hyphens+1)
	}
	blockStarts := [5]int{0, 9, 14, 19, 24}
	want := [5]int{8, 4, 4, 4, 12}
	for i := 0; i < 4; i++ {
		if bounds[i] != blockStarts[i+1]-1 {
			return "invalid group length in group " + strconv.Itoa(i) + ": expected " +
				strconv.Itoa(want[i]) + ", found " + strconv.Itoa(bounds[i]-blockStarts[i])
		}
	}
	return "invalid group length in group 4: expected 12, found " + strconv.Itoa(len(in)-blockStarts[4])
}

// ---------------------------------------------------------------------------
// IP addresses (Python's ipaddress module, which pydantic's IPvAnyAddress and
// IPvAnyNetwork call)

// pyIPv4 parses like ipaddress.IPv4Address(str): four decimal octets of 1-3 ASCII
// digits without a leading zero, each at most 255, and nothing else.
func pyIPv4(s string) (netip.Addr, bool) {
	var b [4]byte
	n := 0
	for {
		i := strings.IndexByte(s, '.')
		part := s
		if i >= 0 {
			part = s[:i]
		}
		if n == 4 || part == "" || len(part) > 3 || (part[0] == '0' && len(part) > 1) {
			return netip.Addr{}, false
		}
		v := 0
		for j := 0; j < len(part); j++ {
			if !isDig(part[j]) {
				return netip.Addr{}, false
			}
			v = v*10 + int(part[j]-'0')
		}
		if v > 255 {
			return netip.Addr{}, false
		}
		b[n] = byte(v)
		n++
		if i < 0 {
			break
		}
		s = s[i+1:]
	}
	if n != 4 {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4(b), true
}

func hexVal(c byte) (int, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0'), true
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10, true
	}
	return 0, false
}

// pyIPv6 parses like ipaddress.IPv6Address(str) of Python 3.13: hextets of up to
// four hex digits, one "::" at most, an optional dotted IPv4 tail and an
// optional "%scope" (not empty, no second "%").
func pyIPv6(s string) (netip.Addr, bool) {
	scope := ""
	if i := strings.IndexByte(s, '%'); i >= 0 {
		scope = s[i+1:]
		s = s[:i]
		if scope == "" || strings.IndexByte(scope, '%') >= 0 {
			return netip.Addr{}, false
		}
	}
	if s == "" {
		return netip.Addr{}, false
	}
	parts := strings.Split(s, ":")
	if len(parts) < 3 {
		return netip.Addr{}, false
	}
	if last := parts[len(parts)-1]; strings.IndexByte(last, '.') >= 0 {
		v4, ok := pyIPv4(last)
		if !ok {
			return netip.Addr{}, false
		}
		b := v4.As4()
		parts = append(parts[:len(parts)-1:len(parts)-1],
			strconv.FormatUint(uint64(b[0])<<8|uint64(b[1]), 16),
			strconv.FormatUint(uint64(b[2])<<8|uint64(b[3]), 16))
	}
	if len(parts) > 9 {
		return netip.Addr{}, false
	}
	skip := -1
	for i := 1; i < len(parts)-1; i++ {
		if parts[i] == "" {
			if skip >= 0 {
				return netip.Addr{}, false
			}
			skip = i
		}
	}
	var hi, lo int
	if skip >= 0 {
		hi = skip
		lo = len(parts) - skip - 1
		if parts[0] == "" {
			hi--
			if hi != 0 {
				return netip.Addr{}, false
			}
		}
		if parts[len(parts)-1] == "" {
			lo--
			if lo != 0 {
				return netip.Addr{}, false
			}
		}
		if 8-(hi+lo) < 1 {
			return netip.Addr{}, false
		}
	} else {
		if len(parts) != 8 || parts[0] == "" || parts[len(parts)-1] == "" {
			return netip.Addr{}, false
		}
		hi = len(parts)
	}
	var hextets [8]uint16
	parse := func(h string) (uint16, bool) {
		if h == "" || len(h) > 4 {
			return 0, false
		}
		v := 0
		for i := 0; i < len(h); i++ {
			d, ok := hexVal(h[i])
			if !ok {
				return 0, false
			}
			v = v<<4 | d
		}
		return uint16(v), true
	}
	for i := 0; i < hi; i++ {
		v, ok := parse(parts[i])
		if !ok {
			return netip.Addr{}, false
		}
		hextets[i] = v
	}
	for i := 0; i < lo; i++ {
		v, ok := parse(parts[len(parts)-lo+i])
		if !ok {
			return netip.Addr{}, false
		}
		hextets[8-lo+i] = v
	}
	var b [16]byte
	for i, h := range hextets {
		b[2*i], b[2*i+1] = byte(h>>8), byte(h)
	}
	a := netip.AddrFrom16(b)
	if scope != "" {
		a = a.WithZone(scope)
	}
	return a, true
}

// pyIPAddress is IPvAnyAddress: IPv4Address(s), else IPv6Address(s).
func pyIPAddress(s string) (netip.Addr, bool) {
	if a, ok := pyIPv4(s); ok {
		return a, true
	}
	return pyIPv6(s)
}

// pyPrefixLen reads a prefix length like ipaddress._prefix_from_prefix_string:
// ASCII digits only, at most limit.
func pyPrefixLen(s string, limit int) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if !isDig(s[i]) {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
		if n > limit {
			return 0, false
		}
	}
	return n, true
}

// pyIPv4Netmask reads a dotted netmask ("255.255.0.0") or hostmask ("0.0.255.255")
// as a prefix length (ipaddress._prefix_from_ip_string).
func pyIPv4Netmask(s string) (int, bool) {
	a, ok := pyIPv4(s)
	if !ok {
		return 0, false
	}
	b := a.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	ones := func(m uint32) (int, bool) { // a netmask: leading ones then zeros
		n := 0
		for m&0x80000000 != 0 {
			n++
			m <<= 1
		}
		return n, m == 0
	}
	if n, ok := ones(v); ok {
		return n, true
	}
	if n, ok := ones(^v); ok { // a hostmask
		return n, true
	}
	return 0, false
}

// pyIPNetwork is IPvAnyNetwork: ip_network(s) in strict mode (no host bits set).
// An address without "/" is a network of one address.
func pyIPNetwork(s string) (netip.Prefix, bool) {
	addrStr, maskStr, hasMask := strings.Cut(s, "/")
	if strings.IndexByte(maskStr, '/') >= 0 {
		return netip.Prefix{}, false
	}
	if a, ok := pyIPv4(addrStr); ok {
		bits := 32
		if hasMask {
			var ok bool
			if bits, ok = pyPrefixLen(maskStr, 32); !ok {
				if bits, ok = pyIPv4Netmask(maskStr); !ok {
					return netip.Prefix{}, false
				}
			}
		}
		p := netip.PrefixFrom(a, bits)
		return p, p.Masked() == p
	}
	a, ok := pyIPv6(addrStr)
	if !ok || a.Zone() != "" {
		return netip.Prefix{}, false
	}
	bits := 128
	if hasMask {
		if bits, ok = pyPrefixLen(maskStr, 128); !ok {
			return netip.Prefix{}, false
		}
	}
	p := netip.PrefixFrom(a, bits)
	return p, p.Masked() == p
}
