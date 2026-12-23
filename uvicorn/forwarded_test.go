package uvicorn

import (
	"reflect"
	"testing"
)

func TestSplitForwardedAllowIPs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []string
	}{
		{"127.0.0.1,::1", []string{"127.0.0.1", "::1"}},
		{" 10.0.0.1 , 10.0.0.0/8 ,unix:", []string{"10.0.0.1", "10.0.0.0/8", "unix:"}},
		{"*", []string{"*"}},
		{"", []string{""}}, // uvicorn: "".split(",") is [""], a literal that matches nothing
		{"a,,b", []string{"a", "", "b"}},
	}
	for _, tt := range tests {
		if got := splitForwardedAllowIPs(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("split(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// The expectations are those of uvicorn's tests/middleware/test_proxy_headers.py
// (test_forwarded_hosts), which pin how --forwarded-allow-ips is interpreted:
// "*" trusts everything, entries with "/" are networks, parsable entries are
// addresses (compared as addresses, so IPv6 spellings do not matter) and
// anything else is a literal (a UNIX socket path, for instance).
func TestTrustedHosts(t *testing.T) {
	t.Parallel()
	const (
		everything = "*"
		ipv4Addrs  = "127.0.0.1,10.0.0.1"
		ipv6Addrs  = "2001:db8::,::b16:212c,2001:db8:3333:4444:5555:6666:102:304"
		ipv4Nets   = "127.0.0.0/8,10.0.0.0/8"
		ipv6Nets   = "2001:db8:abcd:0012::0/64"
		literals   = "some-literal,unix:///foo/bar,/foo/bar"
	)
	tests := []struct {
		trusted string
		host    string
		want    bool
	}{
		{everything, "127.0.0.1", true},
		{everything, "some-literal", true},
		{everything, "*", true},
		{everything, "", true},

		{ipv4Addrs, "127.0.0.1", true},
		{ipv4Addrs, "10.0.0.1", true},
		{ipv4Addrs, "127.0.0.0", false},
		{ipv4Addrs, "127.1.1.1", false},
		{ipv4Addrs, "::1", false},
		{ipv4Addrs, "*", false},
		{ipv4Addrs, "", false},
		{ipv4Addrs, "some-literal", false},

		{ipv6Addrs, "2001:db8::", true},
		{ipv6Addrs, "2001:DB8:0:0:0:0:0:0", true}, // another spelling of the same address
		{ipv6Addrs, "::b16:212c", true},
		{ipv6Addrs, "2001:db8:3333:4444:5555:6666:102:304", true},
		{ipv6Addrs, "2001:db8:3333:4444:5555:6666:1.2.3.4", true}, // same address, dotted tail
		{ipv6Addrs, "::1", false},
		{ipv6Addrs, "127.0.0.1", false},

		{ipv4Nets, "127.0.0.0", true},
		{ipv4Nets, "127.255.255.255", true},
		{ipv4Nets, "10.1.1.1", true},
		{ipv4Nets, "192.168.0.1", false},
		{ipv4Nets, "::1", false},
		{ipv4Nets, "some-literal", false},

		{ipv6Nets, "2001:db8:abcd:0012::0", true},
		{ipv6Nets, "2001:db8:abcd:0012::1:1", true},
		{ipv6Nets, "2001:db8::", false},
		{ipv6Nets, "127.0.0.1", false},

		{literals, "some-literal", true},
		{literals, "unix:///foo/bar", true},
		{literals, "/foo/bar", true},
		{literals, "another-literal", false},
		{literals, "*", false},
		{literals, "", false},
		{literals, "127.0.0.1", false},

		// An address with host bits set is not a network (ipaddress.ip_network
		// is strict), so uvicorn keeps it as a literal.
		{"10.0.0.1/8", "10.0.0.1", false},
		{"10.0.0.1/8", "10.0.0.1/8", true},
		{"10.0.0.0/8", "10.0.0.1", true},
		// Trust list entries are used as given when they come as a list: no
		// splitting or trimming.
		{"127.0.0.1", "127.0.0.1", true},
	}
	for _, tt := range tests {
		th := newTrustedHosts(splitForwardedAllowIPs(tt.trusted))
		if got := th.contains(tt.host); got != tt.want {
			t.Errorf("trusted %q: contains(%q) = %v, want %v", tt.trusted, tt.host, got, tt.want)
		}
	}
	// "*" must be the whole value (or the only list element).
	if !newTrustedHosts([]string{"*"}).contains("anything") {
		t.Error(`["*"] trusts everything`)
	}
	if newTrustedHosts([]string{"127.0.0.1", "*"}).contains("8.8.8.8") {
		t.Error(`"*" among other entries is a literal`)
	}
	if newTrustedHosts(nil).contains("127.0.0.1") {
		t.Error("an empty list trusts nothing")
	}
}

func FuzzTrustedHosts(f *testing.F) {
	for _, s := range []string{"*", "127.0.0.1,::1", "10.0.0.0/8, unix:", "::/0", "1.2.3.4/33", "[::1]:80", "%zone", "fe80::1%eth0"} {
		f.Add(s, "127.0.0.1")
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, list, host string) {
		th := newTrustedHosts(splitForwardedAllowIPs(list))
		got := th.contains(host)
		// Lookups are deterministic.
		if th.contains(host) != got {
			t.Fatal("contains is not deterministic")
		}
		// "*" as the whole list trusts every host.
		if list == "*" && !got {
			t.Fatal(`"*" must trust everything`)
		}
	})
}
