package uvicorn

import (
	"net/netip"
	"strings"
)

// splitForwardedAllowIPs splits the text of --forwarded-allow-ips into entries:
// a comma separated list with the blanks around each entry trimmed (uvicorn:
// proxy_headers._parse_raw_hosts). The empty text is one empty entry, which
// matches nothing.
func splitForwardedAllowIPs(s string) []string {
	parts := strings.Split(s, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// trustedHosts is the set of proxies that may set X-Forwarded-* headers
// (uvicorn: proxy_headers._TrustedHosts). Entries that parse as an IP address
// are compared as addresses, so every spelling of an IPv6 address matches;
// entries containing "/" that parse as a network (with no host bits set, like
// ipaddress.ip_network) match every address in it; anything else is a literal
// compared as text, which is how a UNIX socket path or "unix:" is trusted.
type trustedHosts struct {
	always   bool
	literals map[string]struct{}
	hosts    map[netip.Addr]struct{}
	networks []netip.Prefix
}

// newTrustedHosts builds the trust set. "*" as the only element trusts every
// host; "*" among other entries is a literal.
func newTrustedHosts(entries []string) *trustedHosts {
	t := &trustedHosts{
		literals: map[string]struct{}{},
		hosts:    map[netip.Addr]struct{}{},
	}
	if len(entries) == 1 && entries[0] == "*" {
		t.always = true
		return t
	}
	for _, e := range entries {
		if strings.Contains(e, "/") {
			if p, err := netip.ParsePrefix(e); err == nil && p.Masked() == p {
				t.networks = append(t.networks, p)
				continue
			}
			t.literals[e] = struct{}{}
			continue
		}
		if a, err := netip.ParseAddr(e); err == nil {
			t.hosts[a] = struct{}{}
			continue
		}
		t.literals[e] = struct{}{}
	}
	return t
}

// contains reports whether host (the client address of a connection, an IP
// address or a literal) is trusted. An empty host is never trusted unless
// everything is.
func (t *trustedHosts) contains(host string) bool {
	if t.always {
		return true
	}
	if host == "" {
		return false
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if _, ok := t.hosts[a]; ok {
			return true
		}
		for _, n := range t.networks {
			if n.Contains(a) {
				return true
			}
		}
		return false
	}
	_, ok := t.literals[host]
	return ok
}
