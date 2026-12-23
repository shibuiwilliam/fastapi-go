package proxyheaders_test

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

// The cases of uvicorn's tests/middleware/test_proxy_headers.py. The app there answers
// "<scheme>://<client host>:<client port>" with an IPv6 host in brackets.

type req struct {
	proto, xff []string
	websocket  bool
}

func answer(tr *proxyheaders.Trusted, host string, port int, r req) string {
	scheme := "http"
	if r.websocket {
		scheme = "ws"
	}
	o := tr.Resolve(host, r.proto, r.xff, r.websocket)
	if o.Scheme != "" {
		scheme = o.Scheme
	}
	if o.HasClient {
		host, port = o.Host, o.Port
	}
	if a, err := netip.ParseAddr(host); err == nil && a.Is6() {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func TestTrustedHostsHTTP(t *testing.T) {
	t.Parallel()
	r := req{xff: []string{"1.2.3.4"}, proto: []string{"https"}}
	tests := []struct {
		name string
		tr   *proxyheaders.Trusted
		want string
	}{
		{"always trust", proxyheaders.Parse("*"), "https://1.2.3.4:0"},
		{"trusted proxy", proxyheaders.Parse("127.0.0.1"), "https://1.2.3.4:0"},
		{"trusted proxy list", proxyheaders.New([]string{"127.0.0.1"}), "https://1.2.3.4:0"},
		{"two proxies", proxyheaders.New([]string{"127.0.0.1", "10.0.0.1"}), "https://1.2.3.4:0"},
		{"two proxies, text", proxyheaders.Parse("127.0.0.1, 10.0.0.1"), "https://1.2.3.4:0"},
		{"network", proxyheaders.Parse("127.0.0.0/24, 10.0.0.1"), "https://1.2.3.4:0"},
		{"untrusted proxy", proxyheaders.Parse("192.168.0.1"), "http://127.0.0.1:123"},
		{"untrusted network", proxyheaders.Parse("192.168.0.0/16"), "http://127.0.0.1:123"},
		{"client on the proxy itself", proxyheaders.New([]string{"127.0.0.1", "1.2.3.4"}), "https://1.2.3.4:0"},
		{"nothing trusted", proxyheaders.New(nil), "http://127.0.0.1:123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := answer(tt.tr, "127.0.0.1", 123, r); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestMalformed(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.Parse("127.0.0.1, 10.0.0.0/8")
	tests := []struct {
		xff, proto string
		noProto    bool
		want       string
	}{
		{"", "", false, "http://127.0.0.1:123"},
		{"", "", true, "http://127.0.0.1:123"},
		{"", "asdf", false, "http://127.0.0.1:123"},
		{" , ", "https", false, "https://127.0.0.1:123"},
		{", , ", "https", false, "https://127.0.0.1:123"},
		{" , 10.0.0.1", "https", false, "https://127.0.0.1:123"},
		{"9.9.9.9 , , , 10.0.0.1", "https", false, "https://127.0.0.1:123"},
		{", , 9.9.9.9", "https", false, "https://9.9.9.9:0"},
		{", , 9.9.9.9, , ", "https", false, "https://127.0.0.1:123"},
	}
	for _, tt := range tests {
		r := req{xff: []string{tt.xff}}
		if !tt.noProto {
			r.proto = []string{tt.proto}
		}
		if got := answer(tr, "127.0.0.1", 123, r); got != tt.want {
			t.Errorf("xff %q proto %q: got %s, want %s", tt.xff, tt.proto, got, tt.want)
		}
	}
}

func TestMultipleProxies(t *testing.T) {
	t.Parallel()
	r := req{xff: []string{"1.2.3.4, 10.0.2.1, 192.168.0.2"}, proto: []string{"https"}}
	tests := []struct {
		tr   *proxyheaders.Trusted
		want string
	}{
		{proxyheaders.Parse("*"), "https://1.2.3.4:0"},
		{proxyheaders.New([]string{"127.0.0.1", "10.0.2.1", "192.168.0.2"}), "https://1.2.3.4:0"},
		{proxyheaders.New([]string{"10.0.2.1", "192.168.0.2", "127.0.0.1"}), "https://1.2.3.4:0"},
		{proxyheaders.New([]string{"192.168.0.2", "127.0.0.1"}), "https://10.0.2.1:0"},
		{proxyheaders.New([]string{"127.0.0.1", "10.0.0.0/8", "192.168.0.2"}), "https://1.2.3.4:0"},
	}
	for i, tt := range tests {
		if got := answer(tt.tr, "127.0.0.1", 123, r); got != tt.want {
			t.Errorf("#%d: got %s, want %s", i, got, tt.want)
		}
	}
}

func TestMultipleProxiesWithPorts(t *testing.T) {
	t.Parallel()
	r := req{xff: []string{"1.2.3.4:1234, [2001:db8::1]:8080, 192.168.0.2:9000"}, proto: []string{"https"}}
	tests := []struct {
		tr   *proxyheaders.Trusted
		want string
	}{
		{proxyheaders.Parse("*"), "https://1.2.3.4:1234"},
		{proxyheaders.New([]string{"127.0.0.1", "2001:db8::1", "192.168.0.2"}), "https://1.2.3.4:1234"},
		{proxyheaders.New([]string{"192.168.0.2", "127.0.0.1"}), "https://[2001:db8::1]:8080"},
		{proxyheaders.New([]string{"127.0.0.1", "2001:db8::/32", "192.168.0.2"}), "https://1.2.3.4:1234"},
	}
	for i, tt := range tests {
		if got := answer(tt.tr, "127.0.0.1", 123, r); got != tt.want {
			t.Errorf("#%d: got %s, want %s", i, got, tt.want)
		}
	}
}

func TestInvalidXForwardedFor(t *testing.T) {
	t.Parallel()
	r := req{xff: []string{"1.2.3.4, \xf0\xfd\xfd\xfd, unix:, ::1"}, proto: []string{"https"}}
	if got := answer(proxyheaders.Parse("*"), "127.0.0.1", 123, r); got != "https://1.2.3.4:0" {
		t.Errorf("got %s", got)
	}
}

func TestXForwardedForPortShapes(t *testing.T) {
	t.Parallel()
	tests := []struct{ xff, want string }{
		{"1.2.3.4", "https://1.2.3.4:0"},
		{"1.2.3.4:1234", "https://1.2.3.4:1234"},
		{"[2001:db8::1]:443", "https://[2001:db8::1]:443"},
		{"[2001:db8::1]", "https://[2001:db8::1]:0"},
		{"2001:db8::1", "https://[2001:db8::1]:0"},
		{"1.2.3.4:notaport", "https://1.2.3.4:notaport:0"},
		{"[2001:db8::1]:notaport", "https://[2001:db8::1]:0"},
		{"[2001:db8::1]extra", "https://[2001:db8::1]extra:0"},
		{"[2001:db8::1", "https://[2001:db8::1:0"},
	}
	for _, tt := range tests {
		r := req{xff: []string{tt.xff}, proto: []string{"https"}}
		if got := answer(proxyheaders.Parse("*"), "127.0.0.1", 123, r); got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.xff, got, tt.want)
		}
	}
}

func TestWebSocketProto(t *testing.T) {
	t.Parallel()
	tests := []struct{ proto, want string }{
		{"http", "ws://1.2.3.4:0"},
		{"https", "wss://1.2.3.4:0"},
		{"ws", "ws://1.2.3.4:0"},
		{"wss", "wss://1.2.3.4:0"},
	}
	for _, tt := range tests {
		r := req{xff: []string{"1.2.3.4"}, proto: []string{tt.proto}, websocket: true}
		if got := answer(proxyheaders.Parse("*"), "127.0.0.1", 123, r); got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.proto, got, tt.want)
		}
	}
}

// An HTTP request whose X-Forwarded-Proto says ws or wss gets that scheme (uvicorn does not
// translate it to http).
func TestHTTPRequestTakesWSScheme(t *testing.T) {
	t.Parallel()
	o := proxyheaders.Parse("*").Resolve("1.1.1.1", []string{"wss"}, nil, false)
	if o.Scheme != "wss" {
		t.Errorf("got %q", o.Scheme)
	}
}

func TestEmptyXForwardedFor(t *testing.T) {
	t.Parallel()
	r := req{xff: []string{""}, proto: []string{"https"}}
	if got := answer(proxyheaders.Parse("*"), "127.0.0.1", 123, r); got != "https://127.0.0.1:123" {
		t.Errorf("got %s", got)
	}
}

func TestDuplicateXForwardedForIsCombined(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.Parse("127.0.0.1")
	o := tr.Resolve("127.0.0.1", nil, []string{"203.0.113.66, 198.51.100.23", "127.0.0.1"}, false)
	if !o.HasClient || o.Host != "198.51.100.23" || o.Port != 0 {
		t.Errorf("got %+v", o)
	}
}

func TestDuplicateXForwardedProtoUsesLast(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.Parse("127.0.0.1")
	for _, tt := range []struct {
		protos []string
		want   string
	}{
		{[]string{"https", "http"}, "http"},
		{[]string{"http", "https"}, "https"},
		{[]string{"https", "bogus"}, ""},
	} {
		if o := tr.Resolve("127.0.0.1", tt.protos, nil, false); o.Scheme != tt.want {
			t.Errorf("%q: got %q, want %q", tt.protos, o.Scheme, tt.want)
		}
	}
}

func TestHAProxyBehindALB(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.New([]string{"127.0.0.1", "10.0.0.1"})
	o := tr.Resolve("127.0.0.1", []string{"https", "https"}, []string{"1.2.3.4", "10.0.0.1"}, false)
	if o.Scheme != "https" || !o.HasClient || o.Host != "1.2.3.4" || o.Port != 0 {
		t.Errorf("got %+v", o)
	}
}

// Spoofing: a peer that is not trusted cannot set the client or the scheme, however
// well-formed the headers.
func TestUntrustedPeerIsIgnored(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.Parse("127.0.0.1")
	for _, peer := range []string{"203.0.113.9", "", "::1", "127.0.0.2", "127.0.0.1 ", "unix:"} {
		o := tr.Resolve(peer, []string{"https"}, []string{"1.2.3.4"}, false)
		if o != (proxyheaders.Override{}) {
			t.Errorf("peer %q: got %+v", peer, o)
		}
	}
	// ... except when everything is trusted, which includes a peer with no address.
	if o := proxyheaders.Parse("*").Resolve("", []string{"https"}, []string{"1.2.3.4"}, false); o.Scheme != "https" || o.Host != "1.2.3.4" {
		t.Errorf("always: %+v", o)
	}
}

func TestNetworks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		entry, host string
		want        bool
	}{
		{"10.0.0.0/8", "10.255.0.1", true},
		{"10.0.0.0/8", "11.0.0.1", false},
		{"10.0.0.0/255.0.0.0", "10.1.1.1", true},     // a netmask
		{"10.0.0.0/0.255.255.255", "10.1.1.1", true}, // a hostmask
		{"10.0.0.0/08", "10.1.1.1", true},
		{"10.0.0.1/8", "10.0.0.1", false}, // host bits: a literal, which no address equals
		{"10.0.0.0/33", "10.0.0.0", false},
		{"fe80::/10", "fe80::1%eth0", true}, // the scope id does not matter to a network
		{"::ffff:10.0.0.0/104", "::ffff:10.0.0.9", true},
		{"::1/128", "::1", true},
		{"0.0.0.0/0", "8.8.8.8", true},
		{"0.0.0.0/0", "::1", false}, // a version of its own
	}
	for _, tt := range tests {
		if got := proxyheaders.New([]string{tt.entry}).Contains(tt.host); got != tt.want {
			t.Errorf("%q contains %q = %v, want %v", tt.entry, tt.host, got, tt.want)
		}
	}
}

func TestParseList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []string
	}{
		{"127.0.0.1", []string{"127.0.0.1"}},
		{" a , b,\tc\u00a0", []string{"a", "b", "c"}},
		{"", []string{""}},
		{"a,,b", []string{"a", "", "b"}},
	}
	for _, tt := range tests {
		if got := proxyheaders.ParseList(tt.in); strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(tt.want) {
			t.Errorf("ParseList(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// " * " and "*," are not the "*" that trusts everything.
func TestStarIsOnlyAlwaysAlone(t *testing.T) {
	t.Parallel()
	for in, always := range map[string]bool{"*": true, " * ": false, "*,": false, "": false} {
		if got := proxyheaders.Parse(in).Always(); got != always {
			t.Errorf("Parse(%q).Always() = %v", in, got)
		}
	}
	if !proxyheaders.New([]string{"*"}).Always() || proxyheaders.New([]string{"*", "1.2.3.4"}).Always() || proxyheaders.New(nil).Always() {
		t.Error("New: wrong Always")
	}
	if proxyheaders.New([]string{"*", "1.2.3.4"}).Contains("1.2.3.5") {
		t.Error("a * among others trusted a peer")
	}
}

// A very long list is read in time linear in its size and nothing grows with it
// except what the caller holds.
func TestHugeXForwardedFor(t *testing.T) {
	t.Parallel()
	tr := proxyheaders.Parse("10.0.0.0/8")
	huge := strings.Repeat("10.1.1.1,", 100_000) + "10.2.2.2"
	host, _ := tr.ClientAddress([]string{huge})
	if host != "10.1.1.1" {
		t.Errorf("got %q", host)
	}
	huge = "8.8.8.8," + strings.Repeat("10.1.1.1,", 100_000) + "10.2.2.2"
	if host, _ = tr.ClientAddress([]string{huge}); host != "8.8.8.8" {
		t.Errorf("got %q", host)
	}
}

func TestParseHostPortNumbers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		host string
		port int
	}{
		{"1.2.3.4:+80", "1.2.3.4", 80},
		{"1.2.3.4:-5", "1.2.3.4", -5},
		{"1.2.3.4: 80", "1.2.3.4", 80},
		{"1.2.3.4:1_0", "1.2.3.4", 10},
		{"1.2.3.4:1__0", "1.2.3.4:1__0", 0},
		{"1.2.3.4:_1", "1.2.3.4:_1", 0},
		{"1.2.3.4:", "1.2.3.4:", 0},
		{"1.2.3.4:99999999999999999999999", "1.2.3.4:99999999999999999999999", 0}, // Python: a huge port
		{"[::1]:99999999999999999999999", "::1", 0},
	}
	for _, tt := range tests {
		if h, p := proxyheaders.ParseHostPort(tt.in); h != tt.host || p != tt.port {
			t.Errorf("ParseHostPort(%q) = %q, %d; want %q, %d", tt.in, h, p, tt.host, tt.port)
		}
	}
}
