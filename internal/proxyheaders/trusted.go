package proxyheaders

import (
	"net/netip"
	"strings"
)

// Trusted is the set of peers that may set X-Forwarded-For and X-Forwarded-Proto
// (uvicorn: proxy_headers._TrustedHosts). It is immutable and safe for concurrent
// use.
//
// An entry that parses as an IP address is compared as an address, so every
// spelling of an IPv6 address matches; an entry with a "/" that parses as a network
// (like Python's ipaddress.ip_network in strict mode: no host bits set; the prefix
// length or, for IPv4, a netmask or hostmask) matches every address in it;
// anything else is a literal compared as text (a UNIX socket path, "unix:"). The list
// ["*"] (or the text "*") trusts every peer, even one with no address.
type Trusted struct {
	always   bool
	literals map[string]struct{}
	hosts    map[netip.Addr]struct{}
	networks []netip.Prefix
}

// New builds the trust set of a list of entries (uvicorn: the list form of
// forwarded_allow_ips). Each entry is taken as it is, with no splitting at commas and
// no trimming. The list ["*"] trusts every peer; "*" among other entries is a
// literal that no address equals. A nil or empty list trusts nothing.
func New(entries []string) *Trusted {
	return newTrusted(entries, len(entries) == 1 && entries[0] == "*")
}

// Parse builds the trust set of a comma separated text (uvicorn: the string form of
// forwarded_allow_ips, which is what --forwarded-allow-ips and FORWARDED_ALLOW_IPS
// give). The text "*" trusts every peer; otherwise [ParseList] splits it, and a "*"
// that is left (" * ") is an ordinary literal.
func Parse(s string) *Trusted {
	return newTrusted(ParseList(s), s == "*")
}

func newTrusted(entries []string, always bool) *Trusted {
	t := &Trusted{
		always:   always,
		literals: map[string]struct{}{},
		hosts:    map[netip.Addr]struct{}{},
	}
	if always {
		return t
	}
	for _, e := range entries {
		if strings.Contains(e, "/") {
			if p, ok := parseNetwork(e); ok {
				t.networks = append(t.networks, p)
			} else {
				t.literals[e] = struct{}{}
			}
			continue
		}
		if a, ok := parseAddr(e); ok {
			t.hosts[a] = struct{}{}
		} else {
			t.literals[e] = struct{}{}
		}
	}
	return t
}

// ParseList splits a comma separated list of entries and trims the white space
// around each one (uvicorn: proxy_headers._parse_raw_hosts). The empty text is one
// empty entry, which matches no peer.
func ParseList(s string) []string {
	parts := strings.Split(s, ",")
	for i, p := range parts {
		parts[i] = strings.TrimFunc(p, isSpaceRune)
	}
	return parts
}

// isSpaceRune is str.isspace of Python (the characters str.strip removes).
func isSpaceRune(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, ' ', 0x85, 0xa0, 0x1680,
		0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return 0x2000 <= r && r <= 0x200a
}

// Always reports whether every peer is trusted ("*").
func (t *Trusted) Always() bool { return t.always }

// Contains reports whether host, the address of a peer (an IP address or a
// literal), is trusted (uvicorn: host in _TrustedHosts). The empty host, which is
// what a peer without an address (a UNIX socket) has, is trusted only when everything
// is.
func (t *Trusted) Contains(host string) bool {
	if t.always {
		return true
	}
	if host == "" {
		return false
	}
	if a, ok := parseAddr(host); ok {
		if _, ok := t.hosts[a]; ok {
			return true
		}
		// Membership in a network ignores the scope id, as Python's does.
		plain := a.WithZone("")
		for _, n := range t.networks {
			if n.Contains(plain) {
				return true
			}
		}
		return false
	}
	_, ok := t.literals[host]
	return ok
}

// parseAddr is ipaddress.ip_address for a string: netip.ParseAddr, except that
// the scope id of an IPv6 address may not contain a "%".
func parseAddr(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	if z := a.Zone(); z != "" && strings.Contains(z, "%") {
		return netip.Addr{}, false
	}
	return a, true
}

// parseNetwork is ipaddress.ip_network(s) (strict): an address, "/", and a prefix
// length of ASCII digits or, for IPv4, a netmask or a hostmask in dotted form. The
// address may not have host bits set.
func parseNetwork(s string) (netip.Prefix, bool) {
	addr, mask, ok := strings.Cut(s, "/")
	if !ok || strings.Contains(mask, "/") {
		return netip.Prefix{}, false
	}
	a, ok := parseAddr(addr)
	if !ok {
		return netip.Prefix{}, false
	}
	bits, ok := networkBits(a, mask)
	if !ok {
		return netip.Prefix{}, false
	}
	// PrefixFrom drops the scope id: the network does not have one in the match.
	p := netip.PrefixFrom(a, bits)
	if p.Masked() != p {
		return netip.Prefix{}, false
	}
	return p, true
}

// networkBits is the prefix length that the text after the "/" stands for.
func networkBits(a netip.Addr, mask string) (int, bool) {
	maxBits := a.BitLen()
	if n, ok := asciiDigits(mask); ok {
		if n > maxBits {
			return 0, false
		}
		return n, true
	}
	if !a.Is4() {
		return 0, false
	}
	m, err := netip.ParseAddr(mask)
	if err != nil || !m.Is4() {
		return 0, false
	}
	v := m.As4()
	ip := uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3])
	if n, ok := prefixOfMask(ip); ok { // /1*0*/: a netmask
		return n, true
	}
	return prefixOfMask(^ip) // /0*1*/: a hostmask
}

// prefixOfMask is ipaddress._prefix_from_ip_int for 32 bits: the number of leading
// ones if the mask is of the form 1*0*.
func prefixOfMask(ip uint32) (int, bool) {
	trailing := 0
	for trailing < 32 && ip&(1<<trailing) == 0 {
		trailing++
	}
	prefix := 32 - trailing
	if prefix == 0 {
		return 0, true
	}
	if ip>>trailing != (1<<prefix)-1 {
		return 0, false
	}
	return prefix, true
}

// asciiDigits parses a non-empty string of ASCII digits (a value above 1<<16 is
// reported as too big for any prefix length by returning 1<<16).
func asciiDigits(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		if n < 1<<16 {
			n = n*10 + int(c-'0')
		}
	}
	return min(n, 1<<16), true
}
