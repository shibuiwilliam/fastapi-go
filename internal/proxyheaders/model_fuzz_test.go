package proxyheaders_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

// This file is a direct transliteration of uvicorn/middleware/proxy_headers.py
// (.ref/uvicorn, commit 2a9369d) for a trusted list of canonical IPv4 literals,
// where "host in trusted" is plain string membership (a canonical IPv4 address
// has exactly one spelling, and every other string is looked up as a literal).

func modelStrip(s string) string {
	return strings.Trim(s, " \t\n\v\f\r\x1c\x1d\x1e\x1f")
}

func modelParseRawHosts(v string) []string {
	parts := strings.Split(v, ",")
	for i := range parts {
		parts[i] = modelStrip(parts[i])
	}
	return parts
}

// modelUncertain is set when the model met a port text that Python's int() might
// accept in a spelling the model does not implement (signs, underscores, white
// space); the comparison is skipped for such inputs. Fuzz functions run one at a
// time per process, so a package variable is safe here.
var modelUncertain bool

// modelInt is int(s) for the spellings the comparison allows: ASCII digits only.
func modelInt(s string) (int, bool) {
	if s == "" || len(s) > 18 {
		if len(s) > 18 || strings.Trim(s, " \t\n\v\f\r\x1c\x1d\x1e\x1f") == "" && s != "" {
			modelUncertain = true
		}
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			if strings.Trim(s, "0123456789_+- \t\n\v\f\r\x1c\x1d\x1e\x1f") == "" {
				modelUncertain = true
			}
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func modelParseHostPort(value string) (string, int) {
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		if end == -1 {
			return value, 0
		}
		host, rem := value[1:end], value[end+1:]
		if rem == "" {
			return host, 0
		}
		if !strings.HasPrefix(rem, ":") {
			return value, 0
		}
		if n, ok := modelInt(rem[1:]); ok {
			return host, n
		}
		return host, 0
	}
	if strings.Count(value, ":") == 1 {
		i := strings.LastIndex(value, ":")
		if n, ok := modelInt(value[i+1:]); ok {
			return value[:i], n
		}
		return value, 0
	}
	return value, 0
}

func modelTrusts(set map[string]bool, host string) bool { return host != "" && set[host] }

func modelClientAddress(set map[string]bool, always bool, xff string) (string, int) {
	hosts := modelParseRawHosts(xff)
	if always {
		return modelParseHostPort(hosts[0])
	}
	for i := len(hosts) - 1; i >= 0; i-- {
		h, p := modelParseHostPort(hosts[i])
		if !modelTrusts(set, h) {
			return h, p
		}
	}
	return modelParseHostPort(hosts[0])
}

func isASCIIOnly(ss ...string) bool {
	for _, s := range ss {
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				return false
			}
		}
	}
	return true
}

// FuzzResolveModel compares Trusted.Resolve with the transliterated Python
// middleware for arbitrary peers and X-Forwarded-* values.
func FuzzResolveModel(f *testing.F) {
	f.Add(uint8(1), "10.0.0.1", "https", "", "1.2.3.4, 10.0.0.1", "", false)
	f.Add(uint8(3), "10.0.0.2", " wss\t", "http", "[::1]:99,10.0.0.1", "8.8.8.8:80", true)
	f.Add(uint8(0), "", "http", "", "a:b:c", "", false)
	f.Add(uint8(7), "10.0.0.3", "HTTP", "ws", ",,,", ",", true)
	f.Add(uint8(2), "10.0.0.2", "", "https", "10.0.0.1:1,10.0.0.2:2", "10.0.0.2", false)
	f.Add(uint8(8), "1.1.1.1", "https", "", "9.9.9.9", "", false)
	f.Add(uint8(1), "10.0.0.1", "", "", "[::1", "x:1_0, y:+5", false)
	ips := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "127.0.0.1"}
	f.Fuzz(func(t *testing.T, cfg uint8, peer, proto1, proto2, xff1, xff2 string, ws bool) {
		if !isASCIIOnly(peer, proto1, proto2, xff1, xff2) || len(xff1)+len(xff2) > 500 {
			return
		}
		set := map[string]bool{}
		var list []string
		for i, ip := range ips {
			if cfg>>uint(i)&1 == 1 {
				set[ip] = true
				list = append(list, ip)
			}
		}
		always := cfg&0x10 != 0
		var tr *proxyheaders.Trusted
		if always {
			tr = proxyheaders.Parse("*")
		} else {
			tr = proxyheaders.New(list)
		}
		var proto, xff []string
		if proto1 != "" {
			proto = append(proto, proto1)
		}
		if proto2 != "" {
			proto = append(proto, proto2)
		}
		if xff1 != "" {
			xff = append(xff, xff1)
		}
		if xff2 != "" {
			xff = append(xff, xff2)
		}
		got := tr.Resolve(peer, proto, xff, ws)

		// The model.
		modelUncertain = false
		var want proxyheaders.Override
		if always || modelTrusts(set, peer) {
			if len(proto) > 0 {
				p := modelStrip(proto[len(proto)-1])
				switch p {
				case "http", "https", "ws", "wss":
					want.Scheme = p
					if ws {
						want.Scheme = strings.ReplaceAll(p, "http", "ws")
					}
				}
			}
			if len(xff) > 0 {
				host, port := modelClientAddress(set, always, strings.Join(xff, ", "))
				if host != "" {
					want.HasClient, want.Host, want.Port = true, host, port
				}
			}
		}
		if modelUncertain {
			return
		}
		if got != want {
			t.Fatalf("trusted=%v always=%v peer=%q proto=%q xff=%q ws=%v\n got  %+v\n want %+v", list, always, peer, proto, xff, ws, got, want)
		}
	})
}
