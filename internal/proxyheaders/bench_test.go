package proxyheaders_test

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

func BenchmarkResolve(b *testing.B) {
	tr := proxyheaders.Parse("127.0.0.1, 10.0.0.0/8")
	proto := []string{"https"}
	for name, c := range map[string]struct {
		peer string
		xff  []string
	}{
		"untrusted-peer": {"203.0.113.9", []string{"1.2.3.4"}},
		"one-hop":        {"127.0.0.1", []string{"1.2.3.4"}},
		"chain":          {"127.0.0.1", []string{"1.2.3.4, 10.0.0.2, 10.0.0.3"}},
		"ipv6-port":      {"127.0.0.1", []string{"[2001:db8::1]:8080, 10.0.0.1"}},
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = tr.Resolve(c.peer, proto, c.xff, false)
			}
		})
	}
}

func BenchmarkContains(b *testing.B) {
	tr := proxyheaders.Parse("127.0.0.1, 10.0.0.0/8, 2001:db8::/32")
	b.ReportAllocs()
	for b.Loop() {
		_ = tr.Contains("10.1.2.3")
	}
}
