package proxyheaders_test

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

func FuzzParseHostPort(f *testing.F) {
	for _, s := range []string{"", "1.2.3.4", "1.2.3.4:80", "[::1]:80", "[::1", "[]", "a:b:c", "::1", "[::1]:+_1", "x:99999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		host, port := proxyheaders.ParseHostPort(s)
		// The host is part of the value (or all of it), never something new.
		if !strings.Contains(s, host) {
			t.Fatalf("host %q is not in %q", host, s)
		}
		if port != 0 && !strings.Contains(s, ":") {
			t.Fatalf("port %d from %q, which has no colon", port, s)
		}
	})
}

func FuzzParseTrusted(f *testing.F) {
	for _, s := range []string{"*", "127.0.0.1", "10.0.0.0/8", "::1/128", "a,b", ",", "10.0.0.0/255.0.0.0", "fe80::1%x/64", "1.2.3.4/", "/", "unix:"} {
		f.Add(s, "127.0.0.1")
	}
	f.Fuzz(func(t *testing.T, list, host string) {
		for _, tr := range []*proxyheaders.Trusted{proxyheaders.Parse(list), proxyheaders.New(strings.Split(list, ","))} {
			got := tr.Contains(host)
			if got != tr.Contains(host) {
				t.Fatal("Contains is not deterministic")
			}
			if tr.Always() && !got {
				t.Fatal("everything is trusted but the host is not")
			}
		}
	})
}

// The trusted host list is the reason for the proxy-headers layer: whatever the headers say, a
// peer that the list does not trust changes nothing, and nothing panics.
func FuzzResolve(f *testing.F) {
	f.Add("127.0.0.1", "10.0.0.0/8,127.0.0.1", "https", "1.2.3.4, 10.0.0.1", false)
	f.Add("", "*", "wss", "[::1]:99", true)
	f.Add("1.1.1.1", "127.0.0.1", "http", ",,,", false)
	f.Add("127.0.0.1", "127.0.0.1", "\xa0https\x85", "\xf0, \xa0", true)
	f.Fuzz(func(t *testing.T, peer, trusted, proto, xff string, ws bool) {
		tr := proxyheaders.Parse(trusted)
		o := tr.Resolve(peer, []string{proto}, []string{xff, proto}, ws)
		if !tr.Contains(peer) && o != (proxyheaders.Override{}) {
			t.Fatalf("untrusted peer %q changed the request: %+v", peer, o)
		}
		switch o.Scheme {
		case "", "http", "https", "ws", "wss":
		default:
			t.Fatalf("scheme %q", o.Scheme)
		}
		if ws && (o.Scheme == "http" || o.Scheme == "https") {
			t.Fatalf("websocket got %q", o.Scheme)
		}
		if o.HasClient && o.Host == "" {
			t.Fatal("empty client host")
		}
		if !o.HasClient && (o.Host != "" || o.Port != 0) {
			t.Fatalf("client set without HasClient: %+v", o)
		}
	})
}
