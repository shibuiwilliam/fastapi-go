package schema

import (
	"cmp"
	"fmt"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Email is an email address that was validated and normalized the way pydantic's
// EmailStr does (pydantic validate_email, which calls the email-validator package
// without the DNS checks). It compiles to KindEmail and is documented as
// {"type": "string", "format": "email"}. A "Name <addr>" form is accepted and the name
// dropped; the domain is lower-cased, a quoted local part that needs no quotes is
// unquoted, and the local part of the role names of RFC 2142 (postmaster, info ...) is
// lower-cased. A value that is not an address is the error value_error with the message
// "value is not a valid email address: <reason>", the reason being email-validator's.
//
// The check is a port of email-validator 2.4 (syntax.py, validate_email.py) written
// with the standard library only. It follows the package for every address made of
// ASCII, and for the local part and the domain in Unicode as far as the categories of
// the unicode package go. Not reproduced: Unicode NFC normalization, the IDNA 2008
// tables (idna.alabel / idna.decode), and the exact Unicode character names in the
// messages (a table of the usual ones is built in); see docs/compat.md.
type Email string

// String returns the address.
func (e Email) String() string { return string(e) }

// ParseEmail validates and normalizes an address as EmailStr does. The error is the
// pydantic message.
func ParseEmail(s string) (Email, error) {
	out, reason := validateEmail(s)
	if reason != "" {
		return "", fmt.Errorf("value is not a valid email address: %s", reason)
	}
	return Email(out), nil
}

// MarshalText implements encoding.TextMarshaler.
func (e Email) MarshalText() ([]byte, error) { return []byte(e), nil }

// UnmarshalText implements encoding.TextUnmarshaler with ParseEmail.
func (e *Email) UnmarshalText(text []byte) error {
	v, err := ParseEmail(string(text))
	if err != nil {
		return err
	}
	*e = v
	return nil
}

var typeEmail = reflect.TypeFor[Email]()

// emailError is the error pydantic raises for an address that is not valid
// (PydanticCustomError("value_error", "value is not a valid email address: {reason}")).
func emailError(input any, reason string) *ErrorDetail {
	return &ErrorDetail{
		Type: "value_error", Loc: Loc{}, Msg: "value is not a valid email address: " + reason, Input: input,
		Ctx: map[string]any{"reason": reason},
	}
}

const maxEmailLength = 2048 // pydantic.networks.MAX_EMAIL_LENGTH

// prettyEmail is pydantic's pretty_email_regex: an optional name, and the address in
// angle brackets. The groups are the unquoted name, the quoted name and the address.
var prettyEmail = regexp.MustCompile(`^[\s\p{Z}]*(?:((?:[\p{L}\p{N}_.!#$%&'*+\-/=?^` + "`" + `{|}~]+[\s\p{Z}]+)*[\p{L}\p{N}_.!#$%&'*+\-/=?^` + "`" + `{|}~]+)|"((?:[^"]|\\")+)")?[\s\p{Z}]*<(.+)>[\s\p{Z}]*$`)

// validateEmail is pydantic's validate_email: the normalized address, or the reason
// it is not an address.
func validateEmail(value string) (string, string) {
	if utf8.RuneCountInString(value) > maxEmailLength {
		return "", fmt.Sprintf("Length must not exceed %d characters", maxEmailLength)
	}
	if strings.ContainsAny(value, "\r\n") {
		return "", "Carriage return and line feed characters are not allowed"
	}
	if m := prettyEmail.FindStringSubmatch(value); m != nil {
		value = m[3]
	}
	email := strings.TrimSpace(value)
	return emailValidator(email)
}

// emailSyntaxError carries the message of email-validator's EmailSyntaxError.
type emailSyntaxError string

func esyn(format string, a ...any) { panic(emailSyntaxError(fmt.Sprintf(format, a...))) }

// emailValidator is email_validator.validate_email with its defaults (smtputf8 allowed,
// no quoted local part, no domain literal, no display name, deliverability not checked,
// globally deliverable domains only).
func emailValidator(email string) (out, reason string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(emailSyntaxError)
			if !ok {
				panic(r)
			}
			out, reason = "", string(e)
		}
	}()
	display, local, unescaped, quoted, domainPart := splitEmail(email)
	original := local + "@" + domainPart
	localPart, asciiLocal, hasASCII := validateEmailLocal(unescaped, quoted)
	if quoted {
		esyn("Quoting the part before the @-sign is not allowed here.")
	}
	if hasASCII && slices.Contains(caseInsensitiveMailboxes, strings.ToLower(asciiLocal)) {
		localPart = strings.ToLower(localPart)
		asciiLocal = strings.ToLower(asciiLocal)
	}
	if domainPart == "" {
		esyn("There must be something after the @-sign.")
	}
	var domain, asciiDomain string
	if strings.HasPrefix(domainPart, "[") && strings.HasSuffix(domainPart, "]") {
		validateEmailDomainLiteral(domainPart[1 : len(domainPart)-1])
		esyn("A bracketed IP address after the @-sign is not allowed here.")
	} else {
		domain, asciiDomain = validateEmailDomain(domainPart)
	}
	normalized := localPart + "@" + domain
	validateEmailLength(original, normalized, localPart, asciiLocal, hasASCII, asciiDomain)
	if display != nil {
		esyn("A display name and angle brackets around the email address are not permitted here.")
	}
	return normalized, ""
}

var caseInsensitiveMailboxes = []string{"info", "marketing", "sales", "support", "abuse", "noc", "security", "postmaster",
	"hostmaster", "usenet", "news", "webmaster", "www", "uucp", "ftp"}

// splitEmail is split_email: the display name (nil when there is none), the local part
// as written, the local part unquoted, whether it was quoted, and the domain part.
func splitEmail(email string) (display *string, local, unescaped string, quoted bool, domain string) {
	left, right := splitAtUnquoted(email, "@<")
	if strings.HasPrefix(right, "<") {
		left = strings.TrimRight(left, " ")
		name, nameQuoted := unquoteQuoted(left)
		if !nameQuoted {
			bad := map[string]bool{}
			for _, c := range name {
				if (!emailATextDot(c) && c != ' ') || c == '.' {
					bad[safeCharDisplay(c)] = true
				}
			}
			if len(bad) > 0 {
				esyn("The display name contains invalid characters when not quoted: %s.", joinSorted(bad))
			}
		}
		checkUnsafeChars(name, true)
		if !strings.Contains(right, ">") {
			esyn("An open angle bracket at the start of the email address has to be followed by a close angle bracket at the end.")
		}
		right = strings.TrimRight(right, " ")
		if right[len(right)-1] != '>' {
			esyn("There can't be anything after the email address.")
		}
		display = &name
		local, domain = splitAtUnquoted(right[1:len(right)-1], "@")
	} else {
		local, domain = left, right
	}
	domain = strings.TrimPrefix(domain, "@")
	unescaped, quoted = unquoteQuoted(local)
	return display, local, unescaped, quoted, domain
}

// splitAtUnquoted splits text at the first character of specials that is not inside
// quotes. (email-validator also skips one that a combining character follows, which
// needs the Unicode normalization tables.)
func splitAtUnquoted(text, specials string) (string, string) {
	inside, escaped := false, false
	for i, c := range text {
		switch {
		case inside:
			switch {
			case c == '\\' && !escaped:
				escaped = true
			case c == '"' && !escaped:
				inside, escaped = false, false
			default:
				escaped = false
			}
		case c == '"':
			inside = true
		case strings.ContainsRune(specials, c):
			return text[:i], text[i:]
		}
	}
	if strings.Contains(text, "＠") {
		esyn(`The email address has the "full-width" at-sign (@) character instead of a regular at-sign.`)
	}
	if strings.Contains(text, "﹫") {
		esyn(`The email address has the "small commercial at" character instead of a regular at-sign.`)
	}
	esyn("An email address must have an @-sign.")
	return "", ""
}

// unquoteQuoted is unquote_quoted_string.
func unquoteQuoted(text string) (string, bool) {
	quoted, escaped := false, false
	var b strings.Builder
	rs := []rune(text)
	for i, c := range rs {
		switch {
		case quoted && escaped:
			b.WriteRune(c)
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case quoted && c == '"':
			if i != len(rs)-1 {
				var chars []string
				for _, x := range rs[i+1:] {
					chars = append(chars, safeCharDisplay(x))
				}
				esyn("Extra character(s) found after close quote: %s", strings.Join(chars, ", "))
			}
			return b.String(), quoted
		case quoted:
			b.WriteRune(c)
		case i == 0 && c == '"':
			quoted = true
		default:
			b.WriteRune(c)
		}
	}
	return b.String(), quoted
}

const emailAText = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_!#$%&'*+-/=?^`{|}~"

func emailAT(c rune) bool { return c < 0x80 && strings.ContainsRune(emailAText, c) }

// emailATextDot is ATEXT_RE: the atext characters and the dot.
func emailATextDot(c rune) bool { return c == '.' || emailAT(c) }

// dotAtom reports whether s is atext characters separated by single dots; intl also
// permits every character from U+0080 (DOT_ATOM_TEXT / DOT_ATOM_TEXT_INTL).
func dotAtom(s string, intl bool) bool {
	if s == "" {
		return false
	}
	prevDot := true
	for _, c := range s {
		switch {
		case c == '.':
			if prevDot {
				return false
			}
			prevDot = true
		case emailAT(c) || (intl && c >= 0x80):
			prevDot = false
		default:
			return false
		}
	}
	return !prevDot
}

// validateEmailLocal is validate_email_local_part with quoting off and SMTPUTF8 on.
func validateEmailLocal(local string, quoted bool) (out, ascii string, hasASCII bool) {
	if local == "" {
		esyn("There must be something before the @-sign.")
	}
	if dotAtom(local, false) {
		return local, local, true
	}
	valid, smtputf8 := "", false
	switch {
	case dotAtom(local, true):
		valid, smtputf8 = "dot-atom", true
	case quoted:
		bad := map[string]bool{}
		for _, c := range local {
			if (c < 0x20 || c > 0x7e) && c < 0x80 {
				bad[safeCharDisplay(c)] = true
			}
		}
		if len(bad) > 0 {
			esyn("The email address contains invalid characters in quotes before the @-sign: %s.", joinSorted(bad))
		}
		for _, c := range local {
			if c < 0x20 || c > 0x7e {
				smtputf8 = true
			}
		}
		valid = "quoted"
	}
	if valid != "" {
		checkUnsafeChars(local, valid == "quoted")
		if valid == "quoted" {
			local = `"` + strings.NewReplacer(`"`, `\"`, `\`, `\\`).Replace(local) + `"`
		}
		return local, local, !smtputf8
	}
	bad := map[string]bool{}
	for _, c := range local {
		if c != '.' && !emailAT(c) && c < 0x80 {
			bad[safeCharDisplay(c)] = true
		}
	}
	if len(bad) > 0 {
		esyn("The email address contains invalid characters before the @-sign: %s.", joinSorted(bad))
	}
	checkDotAtom(local, "An email address cannot start with a %s.", "An email address cannot have a %s immediately before the @-sign.", false)
	esyn("The email address contains invalid characters before the @-sign.")
	return "", "", false
}

// checkUnsafeChars rejects the characters that make a string unsafe or senseless.
func checkUnsafeChars(s string, allowSpace bool) {
	bad := map[rune]bool{}
	i := 0
	for _, c := range s {
		switch {
		case unicode.In(c, unicode.L, unicode.N, unicode.P, unicode.S):
		case unicode.Is(unicode.M, c):
			if i == 0 {
				bad[c] = true
			}
		case unicode.Is(unicode.Zs, c):
			if !allowSpace {
				bad[c] = true
			}
		default:
			bad[c] = true
		}
		i++
	}
	if len(bad) > 0 {
		cs := make([]rune, 0, len(bad))
		for c := range bad {
			cs = append(cs, c)
		}
		slices.Sort(cs)
		var parts []string
		for _, c := range cs {
			parts = append(parts, safeCharDisplay(c))
		}
		esyn("The email address contains unsafe characters: %s.", strings.Join(parts, ", "))
	}
}

// checkDotAtom is check_dot_atom.
func checkDotAtom(label, startDescr, endDescr string, hostname bool) {
	if strings.HasSuffix(label, ".") {
		esyn(endDescr, "period")
	}
	if strings.HasPrefix(label, ".") {
		esyn(startDescr, "period")
	}
	if strings.Contains(label, "..") {
		esyn("An email address cannot have two periods in a row.")
	}
	if hostname {
		if strings.HasSuffix(label, "-") {
			esyn(endDescr, "hyphen")
		}
		if strings.HasPrefix(label, "-") {
			esyn(startDescr, "hyphen")
		}
		if strings.Contains(label, ".-") || strings.Contains(label, "-.") {
			esyn("An email address cannot have a period and a hyphen next to each other.")
		}
	}
}

// charNames are the Unicode names unicodedata.name returns for the characters that
// show up in these messages; the others are written as U+XXXX (as for a character
// without a name).
var charNames = map[rune]string{
	' ': "SPACE", 0xa0: "NO-BREAK SPACE", 0xad: "SOFT HYPHEN", 0x301: "COMBINING ACUTE ACCENT", 0x300: "COMBINING GRAVE ACCENT",
	0x2028: "LINE SEPARATOR", 0x2029: "PARAGRAPH SEPARATOR", 0x200b: "ZERO WIDTH SPACE", 0x200c: "ZERO WIDTH NON-JOINER",
	0x200d: "ZERO WIDTH JOINER", 0xfeff: "ZERO WIDTH NO-BREAK SPACE", 0x3000: "IDEOGRAPHIC SPACE", 0x2003: "EM SPACE",
	0x2002: "EN SPACE", 0x2009: "THIN SPACE", 0x202f: "NARROW NO-BREAK SPACE", 0x200e: "LEFT-TO-RIGHT MARK",
	0x200f: "RIGHT-TO-LEFT MARK", 0x2060: "WORD JOINER", 0x180e: "MONGOLIAN VOWEL SEPARATOR",
}

// safeCharDisplay is safe_character_display: a letter, number, punctuation mark or
// symbol as its Python repr, anything else by name.
func safeCharDisplay(c rune) string {
	if c == '\\' {
		return `"\"`
	}
	if unicode.In(c, unicode.L, unicode.N, unicode.P, unicode.S) {
		return pyStrRepr(string(c))
	}
	if n, ok := charNames[c]; ok {
		return n
	}
	if c < 0xffff {
		return fmt.Sprintf("U+%04X", c)
	}
	return fmt.Sprintf("U+%08X", c)
}

func joinSorted(set map[string]bool) string {
	s := make([]string, 0, len(set))
	for k := range set {
		s = append(s, k)
	}
	slices.Sort(s)
	return strings.Join(s, ", ")
}

func lengthReason(diff int) string {
	suffix := ""
	if diff > 1 {
		suffix = "s"
	}
	return fmt.Sprintf("(%d character%s too many)", diff, suffix)
}

// hostnameChar is ATEXT_HOSTNAME_INTL: letters, digits, hyphen, dot and everything
// from U+0080.
func hostnameChar(c rune) bool {
	return c == '-' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

// uts46Valid is uts46_valid_char (without the check of the characters whose
// decomposition has a full stop, which needs the Unicode data).
func uts46Valid(c rune) bool {
	switch {
	case c >= 0x80 && c <= 0x9f:
		return false
	case (c >= 0x2010 && c <= 0x2060 && (c < 0x2024 || c > 0x2026) && (c < 0x2028 || c > 0x202e)) ||
		c == 0xad || c == 0x2064 || c == 0xff0e || (c >= 0x200b && c <= 0x200d) || (c >= 0x1bca0 && c <= 0x1bca3):
		return true
	}
	// assigned letters, marks, numbers, punctuation and symbols (the categories Cf, Co,
	// Cs, Cn, Zs, Zl and Zp are what email-validator rejects)
	return unicode.In(c, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S)
}

var (
	hostnameLabel = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?)(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?)*$`)
)

// hasTwoDashes is re.match(r"(?!xn)..--", label, re.I): two characters and two dashes
// at the start, unless the label starts with "xn".
func hasTwoDashes(label string) bool {
	rs := []rune(label)
	if len(rs) < 4 || rs[2] != '-' || rs[3] != '-' {
		return false
	}
	return !strings.EqualFold(string(rs[:2]), "xn")
}

var specialUseDomains = []string{"arpa", "invalid", "local", "localhost", "onion", "test"}

// validateEmailDomain is validate_email_domain_name. It returns the domain and its
// ASCII form.
func validateEmailDomain(domain string) (string, string) {
	if n := utf8.RuneCountInString(domain); n > 253 {
		esyn("The email address is too long after the @-sign %s.", lengthReason(n-253))
	}
	badChars := func(f func(rune) bool, msg string) {
		bad := map[string]bool{}
		for _, c := range domain {
			if !f(c) {
				bad[safeCharDisplay(c)] = true
			}
		}
		if len(bad) > 0 {
			esyn(msg, joinSorted(bad))
		}
	}
	badChars(hostnameChar, "The part after the @-sign contains invalid characters: %s.")
	checkUnsafeChars(domain, false)
	badChars(uts46Valid, "The part after the @-sign contains invalid characters: %s.")
	original := domain
	domain = uts46Map(domain) // idna.uts46_remap, for the mappings that matter most
	badChars(hostnameChar, "The part after the @-sign contains invalid characters after Unicode normalization: %s.")
	checkDotAtom(domain, "An email address cannot have a %s immediately after the @-sign.", "An email address cannot end with a %s.", true)
	for _, label := range strings.Split(domain, ".") {
		if hasTwoDashes(label) {
			esyn("An email address cannot have two letters followed by two dashes immediately after the @-sign or after a period, except Punycode.")
		}
	}
	ascii := domain
	if !hostnameLabel.MatchString(domain) {
		labels := strings.Split(domain, ".")
		for i, l := range labels {
			if !isASCII(l) {
				checkIDNALabel(l, "The part after the @-sign is invalid (%s).")
				p, ok := punycodeEncode(l)
				if !ok {
					esyn("The part after the @-sign is invalid (Label is too long).")
				}
				labels[i] = "xn--" + p
			}
		}
		ascii = strings.Join(labels, ".")
		if !hostnameLabel.MatchString(ascii) {
			esyn("The email address contains invalid characters after the @-sign after IDNA encoding.")
		}
	}
	if len(ascii) > 253 {
		if ascii == original {
			esyn("The email address is too long after the @-sign %s.", lengthReason(len(ascii)-253))
		}
		diff := len(ascii) - 253
		s := "s"
		if diff == 1 {
			s = ""
		}
		esyn("The email address is too long after the @-sign (%d byte%s too many after IDNA encoding).", diff, s)
	}
	for _, label := range strings.Split(ascii, ".") {
		if len(label) > 63 {
			esyn("After the @-sign, periods cannot be separated by so many characters %s.", lengthReason(len(label)-63))
		}
	}
	if !strings.Contains(ascii, ".") {
		esyn("The part after the @-sign is not valid. It should have a period.")
	}
	if last := ascii[len(ascii)-1]; (last < 'a' || last > 'z') && (last < 'A' || last > 'Z') {
		esyn("The part after the @-sign is not valid. It is not within a valid top-level domain.")
	}
	for _, d := range specialUseDomains {
		if ascii == d || strings.HasSuffix(ascii, "."+d) {
			esyn("The part after the @-sign is a special-use or reserved name that cannot be used with email.")
		}
	}
	if !strings.Contains(ascii, "xn--") {
		return ascii, ascii
	}
	// the domain in Unicode: a label in Punycode is decoded
	labels := strings.Split(ascii, ".")
	for i, l := range labels {
		if strings.HasPrefix(l, "xn--") {
			d, ok := punycodeDecode(l[4:])
			if !ok {
				esyn("The part after the @-sign is not valid IDNA (Invalid Punycode label).")
			}
			labels[i] = d
			checkIDNALabel(d, "The part after the @-sign became invalid after normalizing to international characters (%s).")
		}
	}
	i18n := strings.Join(labels, ".")
	checkUnsafeChars(i18n, false)
	return i18n, ascii
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// validateEmailDomainLiteral checks the text in the brackets of a domain literal.
func validateEmailDomainLiteral(lit string) {
	if lit != "" && strings.Trim(lit, "0123456789.") == "" {
		if a, err := netip.ParseAddr(lit); err != nil || !a.Is4() {
			esyn("The address in brackets after the @-sign is not valid: It is not an IPv4 address (%s) or is missing an address literal tag.", ipv4Reason(lit))
		}
		return
	}
	if len(lit) >= 5 && strings.EqualFold(lit[:5], "ipv6:") {
		a, err := netip.ParseAddr(lit[5:])
		if err != nil || !a.Is6() {
			esyn("The IPv6 address in brackets after the @-sign is not valid (%s).", err)
		}
		return
	}
	if !strings.Contains(lit, ":") {
		esyn("The part after the @-sign in brackets is not an IPv4 address and has no address literal tag.")
	}
	esyn("The part after the @-sign contains an invalid address literal tag in brackets.")
}

// ipv4Reason is the message of Python's ipaddress.AddressValueError for the text.
func ipv4Reason(s string) string {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return fmt.Sprintf("Expected 4 octets in %s", pyStrRepr(s))
	}
	for _, p := range parts {
		if p == "" {
			return "Empty octet not permitted in " + pyStrRepr(s)
		}
		if n, err := strconv.Atoi(p); err != nil || n > 255 {
			return fmt.Sprintf("Octet %s (> 255) not permitted in %s", p, pyStrRepr(s))
		} else if len(p) > 1 && p[0] == '0' {
			return fmt.Sprintf("Leading zeros are not permitted in %s", pyStrRepr(p))
		}
	}
	return "invalid"
}

// validateEmailLength is validate_email_length: the address as given, normalized, and
// with the domain in ASCII, each at most 254 bytes.
func validateEmailLength(original, normalized, local, asciiLocal string, hasASCII bool, asciiDomain string) {
	l := local
	if hasASCII {
		l = asciiLocal
	}
	for _, c := range []struct{ addr, reason string }{
		{original, ""}, {normalized, "after normalization"}, {l + "@" + asciiDomain, "when the part after the @-sign is converted to IDNA ASCII"},
	} {
		n, nb := utf8.RuneCountInString(c.addr), len(c.addr)
		diff := nb - 254
		if diff <= 0 {
			continue
		}
		reason := c.reason
		suffix := ""
		if diff > 1 {
			suffix = "s"
		}
		switch {
		case reason == "" && n == nb:
			reason = lengthReason(diff)
		case reason == "":
			mbpc := 1
			for _, r := range c.addr {
				mbpc = max(mbpc, utf8.RuneLen(r))
			}
			mchars := max(1, diff/mbpc)
			if mchars == diff {
				reason = fmt.Sprintf("(%d character%s too many)", diff, suffix)
			} else {
				reason = fmt.Sprintf("(%d-%d character%s too many)", mchars, diff, suffix)
			}
		default:
			reason += fmt.Sprintf(" (%d byte%s too many)", diff, suffix)
		}
		esyn("The email address is too long %s.", reason)
	}
}

// ---- Punycode (RFC 3492), for the domain of an address --------------------------

const (
	pcBase, pcTMin, pcTMax, pcSkew, pcDamp, pcInitialBias, pcInitialN = 36, 1, 26, 38, 700, 72, 128
)

func pcAdapt(delta, n int, first bool) int {
	if first {
		delta /= pcDamp
	} else {
		delta /= 2
	}
	delta += delta / n
	k := 0
	for delta > ((pcBase-pcTMin)*pcTMax)/2 {
		delta /= pcBase - pcTMin
		k += pcBase
	}
	return k + (pcBase-pcTMin+1)*delta/(delta+pcSkew)
}

func pcDigit(d int) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + d - 26)
}

// punycodeEncode encodes a label (without the "xn--" prefix). RFC 3492 inserts the
// code points in ascending order, and the delta of an occurrence counts the smaller
// code points before it: a Fenwick tree over the positions holds the smaller ones, so
// the work is O(N log N) for a label of N characters (a label of 300,000 distinct
// characters must not take a core for minutes).
func punycodeEncode(label string) (string, bool) {
	rs := []rune(label)
	n := len(rs)
	var out []byte
	tree := make([]int32, n+1) // tree[i] covers the positions below i
	add := func(pos int) {
		for i := pos + 1; i <= n; i += i & -i {
			tree[i]++
		}
	}
	prefix := func(pos int) int { // smaller code points at positions [0, pos)
		c := 0
		for i := pos; i > 0; i -= i & -i {
			c += int(tree[i])
		}
		return c
	}
	// the non-ASCII characters as (code point, position) pairs, sorted by code
	// point and then by position: one allocation, and no map of small slices
	type occurrence struct{ r, pos int32 }
	var occs []occurrence
	for i, r := range rs {
		if r < 0x80 {
			out = append(out, byte(r))
			add(i)
		} else {
			occs = append(occs, occurrence{int32(r), int32(i)})
		}
	}
	slices.SortFunc(occs, func(x, y occurrence) int {
		if x.r != y.r {
			return cmp.Compare(x.r, y.r)
		}
		return cmp.Compare(x.pos, y.pos)
	})
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	cp, delta, bias := pcInitialN, 0, pcInitialBias
	for lo := 0; lo < len(occs); {
		hi := lo
		for hi < len(occs) && occs[hi].r == occs[lo].r {
			hi++
		}
		m := int(occs[lo].r)
		delta += (m - cp) * (h + 1)
		cp = m
		prev := -1
		for _, o := range occs[lo:hi] {
			p := int(o.pos)
			delta += prefix(p) - prefix(prev+1)
			q := delta
			for k := pcBase; ; k += pcBase {
				t := min(max(k-bias, pcTMin), pcTMax)
				if q < t {
					break
				}
				out = append(out, pcDigit(t+(q-t)%(pcBase-t)))
				q = (q - t) / (pcBase - t)
			}
			out = append(out, pcDigit(q))
			bias = pcAdapt(delta, h+1, h == b)
			delta = 0
			h++
			prev = p
		}
		delta += prefix(n) - prefix(prev+1)
		for _, o := range occs[lo:hi] {
			add(int(o.pos))
		}
		delta++
		cp++
		lo = hi
	}
	return string(out), true
}

// punycodeDecode decodes a label (without the "xn--" prefix).
func punycodeDecode(s string) (string, bool) {
	var out []rune
	b := strings.LastIndexByte(s, '-')
	if b > 0 {
		for _, c := range s[:b] {
			if c >= 0x80 {
				return "", false
			}
			out = append(out, c)
		}
		s = s[b+1:]
	} else if b == 0 {
		s = s[1:]
	}
	n, i, bias := pcInitialN, 0, pcInitialBias
	for p := 0; p < len(s); {
		oldi, w := i, 1
		for k := pcBase; ; k += pcBase {
			if p >= len(s) {
				return "", false
			}
			c := s[p]
			p++
			var d int
			switch {
			case c >= '0' && c <= '9':
				d = int(c-'0') + 26
			case c >= 'a' && c <= 'z':
				d = int(c - 'a')
			case c >= 'A' && c <= 'Z':
				d = int(c - 'A')
			default:
				return "", false
			}
			i += d * w
			t := min(max(k-bias, pcTMin), pcTMax)
			if d < t {
				break
			}
			w *= pcBase - t
			if w > 1<<30 || i > 1<<30 {
				return "", false
			}
		}
		bias = pcAdapt(i-oldi, len(out)+1, oldi == 0)
		n += i / (len(out) + 1)
		i %= len(out) + 1
		if n > unicode.MaxRune {
			return "", false
		}
		out = slices.Insert(out, i, rune(n))
		i++
	}
	return string(out), true
}

// uts46Map is the part of the UTS 46 mapping that the standard library can do: the
// full-width ASCII characters (U+FF01 to U+FF5E) become ASCII, the ideographic full
// stop and its relatives (U+3002, U+FF0E, U+FF61) become ".", the characters that map
// to nothing (U+00AD, U+200B, U+2060, U+FEFF) go, and the rest is lower-cased. The
// other mappings (ligatures, circled and enclosed letters, compatibility
// decompositions, NFC) need the Unicode tables and are not done.
func uts46Map(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0xff01 && r <= 0xff5e:
			r -= 0xfee0
		case r == 0x3002 || r == 0xff61:
			return '.'
		case r == 0xad || r == 0x200b || r == 0x2060 || r == 0xfeff:
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// checkIDNALabel rejects a label that has a code point IDNA 2008 does not allow, in the
// words of the idna package. The allowed ones are approximated as letters, marks and
// digits (the tables of the idna package are not built in), and uppercase and
// titlecase letters are not allowed (IDNA 2008 has no PVALID uppercase letter), which
// is what rejects a Punycode label that decodes to one ("xn--00a0a" is "Ше").
func checkIDNALabel(label, format string) {
	for pos, c := range []rune(label) {
		if c >= 0x80 && (!unicode.IsLetter(c) && !unicode.Is(unicode.M, c) && !unicode.IsDigit(c) || unicode.IsUpper(c) || unicode.IsTitle(c)) {
			esyn(format, fmt.Sprintf("Codepoint U+%04X at position %d of %s not allowed", c, pos+1, pyStrRepr(label)))
		}
	}
}
