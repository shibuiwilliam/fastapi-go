package middleware_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// FuzzCORS: whatever the Origin and Access-Control-* headers are, the middleware answers
// without a panic, a preflight is 200 or 400 and never reaches the application, and no response
// header holds a control character or an origin that is not allowed.
func FuzzCORS(f *testing.F) {
	for _, s := range [][4]string{
		{"https://example.org", "GET", "X-Example", "true"},
		{"null", "POST", "", ""},
		{"", "", "a,,b", ""},
		{"https://a\r\nSet-Cookie: x", "PUT", "x\x00", "x"},
		{"HTTPS://EXAMPLE.ORG", "get", " x-a , X-B ", "false"},
	} {
		f.Add(s[0], s[1], s[2], s[3], "OPTIONS")
		f.Add(s[0], s[1], s[2], s[3], "GET")
	}
	configs := []func(http.Handler) http.Handler{
		middleware.CORS(),
		middleware.CORS(middleware.CORSAllowOrigins("*"), middleware.CORSAllowCredentials(true), middleware.CORSAllowMethods("*"), middleware.CORSAllowHeaders("*")),
		middleware.CORS(middleware.CORSAllowOrigins("https://example.org", "null"), middleware.CORSAllowHeaders("X-Example", "x-a"), middleware.CORSAllowOriginRegex(`https://.*\.example\.org`)),
		middleware.CORS(middleware.CORSAllowOrigins("*"), middleware.CORSAllowPrivateNetwork(true)),
	}
	f.Fuzz(func(t *testing.T, origin, method, reqHeaders, pn, httpMethod string) {
		if !validMethod(httpMethod) {
			return
		}
		for i, mw := range configs {
			called := false
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				_, _ = w.Write([]byte("ok"))
			}))
			req := httptest.NewRequest("GET", "/", nil)
			req.Method = httpMethod
			req.Header["Origin"] = []string{origin}
			req.Header["Access-Control-Request-Method"] = []string{method}
			req.Header["Access-Control-Request-Headers"] = []string{reqHeaders}
			req.Header["Access-Control-Request-Private-Network"] = []string{pn}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			preflight := httpMethod == "OPTIONS"
			if preflight {
				if called {
					t.Fatalf("config %d: a preflight reached the application", i)
				}
				if rec.Code != 200 && rec.Code != 400 {
					t.Fatalf("config %d: preflight status %d", i, rec.Code)
				}
			} else if !called {
				t.Fatalf("config %d: a simple request did not reach the application", i)
			}
			for k, vs := range rec.Header() {
				for _, v := range vs {
					if strings.ContainsAny(v, "\r\n\x00") {
						t.Fatalf("config %d: header %s has a control character: %q", i, k, v)
					}
				}
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" && got != "*" && got != origin {
				t.Fatalf("config %d: Access-Control-Allow-Origin %q for origin %q", i, got, origin)
			}
			if i == 2 && rec.Header().Get("Access-Control-Allow-Origin") != "" {
				ok := origin == "https://example.org" || origin == "null" || (strings.HasPrefix(origin, "https://") && strings.HasSuffix(origin, ".example.org") && !strings.ContainsAny(origin, "\n"))
				if !ok {
					t.Fatalf("config 2 allowed %q", origin)
				}
			}
			if i == 1 && origin != "*" && rec.Header().Get("Access-Control-Allow-Origin") == "*" && rec.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Fatalf("a wildcard with credentials")
			}
		}
	})
}

func validMethod(m string) bool {
	if m == "" {
		return false
	}
	for i := 0; i < len(m); i++ {
		c := m[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("()<>@,;:\\\"/[]?={}", c) >= 0 {
			return false
		}
	}
	return true
}

// FuzzTrustedHost: whatever the Host is, no panic; a request that gets through has a host
// that is allowed, and an invalid one never does.
func FuzzTrustedHost(f *testing.F) {
	for _, s := range []string{"example.com", "EXAMPLE.com:80", "[::1]", "a.example.com", "[::1]:65536", "ex\xe2\x84\xaa", "", "a b", "www.example.com", "example.com\n"} {
		f.Add(s)
	}
	h := middleware.TrustedHost([]string{"example.com", "*.example.org", "[::1]", "www.example.net"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	f.Fuzz(func(t *testing.T, host string) {
		req := httptest.NewRequest("GET", "/x?y=1", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		switch rec.Code {
		case 204:
			bare := host
			if i := strings.LastIndexByte(bare, ':'); i >= 0 && !strings.HasSuffix(bare, "]") {
				bare = bare[:i]
			}
			bare = strings.ToLower(bare)
			if bare != "example.com" && !strings.HasSuffix(bare, ".example.org") && bare != "[::1]" {
				t.Fatalf("Host %q got through", host)
			}
			if strings.ContainsAny(host, "/?#@\\ \t\r\n") {
				t.Fatalf("Host %q is not a valid host", host)
			}
		case 307:
			loc := rec.Header().Get("Location")
			if !strings.Contains(loc, "://www.") || strings.ContainsAny(loc, "\r\n") {
				t.Fatalf("Host %q redirects to %q", host, loc)
			}
		case 400:
		default:
			t.Fatalf("Host %q: status %d", host, rec.Code)
		}
	})
}

// FuzzHTTPSRedirect: no panic, the status is 307, 400 or the application's, and the Location
// of a redirect is https or wss.
func FuzzHTTPSRedirect(f *testing.F) {
	for _, s := range []string{"example.com", "example.com:80", "[::1]:443", "[::1]", "a b", "", "x:65536", "A.B:0443"} {
		f.Add(s, "/a?b=c", false)
		f.Add(s, "//x", true)
	}
	h := middleware.HTTPSRedirect()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	f.Fuzz(func(t *testing.T, host, target string, ws bool) {
		if !strings.HasPrefix(target, "/") || strings.ContainsAny(target, " \r\n\x00") {
			return
		}
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path, req.URL.RawQuery, _ = strings.Cut(target, "?")
		req.Host = host
		if ws {
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Connection", "Upgrade")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		switch rec.Code {
		case 307:
			loc := rec.Header().Get("Location")
			if (!strings.HasPrefix(loc, "https://") || ws) && (!strings.HasPrefix(loc, "wss://") || !ws) || strings.ContainsAny(loc, "\r\n ") {
				t.Fatalf("Host %q target %q ws=%v: Location %q", host, target, ws, loc)
			}
		case 400, 200:
		default:
			t.Fatalf("status %d", rec.Code)
		}
	})
}

// FuzzGZip: whatever the Accept-Encoding header and the pieces are, the body the client
// decodes is the one the handler wrote.
func FuzzGZip(f *testing.F) {
	f.Add("gzip", []byte("hello"), []byte(strings.Repeat("x", 600)), uint8(0))
	f.Add("identity", []byte{}, []byte("a"), uint8(1))
	f.Add("", []byte(strings.Repeat("ab", 300)), []byte{}, uint8(2))
	f.Add("x-gzip;q=0, gzip", []byte("<html>"), []byte("</html>"), uint8(3))
	configs := []func(http.Handler) http.Handler{
		middleware.GZip(),
		middleware.GZip(middleware.GZipMinimumSize(0), middleware.GZipCompressLevel(1)),
		middleware.GZip(middleware.GZipMinimumSize(10), middleware.GZipExcludeContentTypes()),
	}
	f.Fuzz(func(t *testing.T, accept string, a, b []byte, mode uint8) {
		if strings.ContainsAny(accept, "\r\n\x00") {
			return
		}
		for i, mw := range configs {
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode % 4 {
				case 0: // one piece
					_, _ = w.Write(append(append([]byte{}, a...), b...))
				case 1: // two pieces
					_, _ = w.Write(a)
					_, _ = w.Write(b)
				case 2: // flushed
					_, _ = w.Write(a)
					_ = http.NewResponseController(w).Flush()
					_, _ = w.Write(b)
				case 3: // a status and a flush first
					w.WriteHeader(200)
					_ = http.NewResponseController(w).Flush()
					_, _ = w.Write(a)
					_, _ = w.Write(b)
				}
			}))
			rec := newRecorder()
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Accept-Encoding", accept)
			h.ServeHTTP(rec, req)
			want := append(append([]byte{}, a...), b...)
			got := rec.body.Bytes()
			if rec.snap.Get("Content-Encoding") == "gzip" {
				zr, err := gzip.NewReader(bytes.NewReader(got))
				if err != nil {
					t.Fatalf("config %d: %v", i, err)
				}
				got, err = io.ReadAll(zr)
				if err != nil {
					t.Fatalf("config %d: %v", i, err)
				}
				if !strings.Contains(accept, "gzip") {
					t.Fatalf("config %d: compressed for Accept-Encoding %q", i, accept)
				}
				if cl := rec.snap.Get("Content-Length"); cl != "" && cl != fmtInt(rec.body.Len()) {
					t.Fatalf("config %d: Content-Length %s for %d bytes", i, cl, rec.body.Len())
				}
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("config %d: body differs (%d bytes, want %d)", i, len(got), len(want))
			}
		}
	})
}

// FuzzProxyHeaders: whatever the forwarded headers and the trusted list say, nothing
// panics, a peer that is not trusted changes nothing, and the scheme is one of the four.
func FuzzProxyHeaders(f *testing.F) {
	f.Add("127.0.0.1:1", "127.0.0.1", "https", "1.2.3.4, 10.0.0.1", false)
	f.Add("[::1]:1", "::1,10.0.0.0/8", "WSS", "[2001:db8::1]:80", true)
	f.Add("", "*", " http ", ",,,", false)
	f.Add("203.0.113.1:9", "127.0.0.1", "https", "1.2.3.4", false)
	f.Fuzz(func(t *testing.T, remote, trusted, proto, xff string, ws bool) {
		var scheme string
		var client string
		h := middleware.ProxyHeaders(middleware.ProxyHeadersForwardedAllowIPs(trusted))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ci := conninfo.Of(r)
			scheme = conninfo.RequestScheme(r, ci, ws)
			c := conninfo.RequestClient(r, ci)
			client = c.Host
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header["X-Forwarded-Proto"] = []string{proto}
		r.Header["X-Forwarded-For"] = []string{xff}
		if ws {
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Connection", "Upgrade")
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		switch scheme {
		case "http", "https", "ws", "wss":
		default:
			t.Fatalf("scheme %q", scheme)
		}
		if ws && (scheme == "http" || scheme == "https") {
			t.Fatalf("websocket scheme %q", scheme)
		}
		peer := conninfo.RequestClient(r, nil)
		if !proxyheaders.Parse(trusted).Contains(peer.Host) && (client != peer.Host || scheme != map[bool]string{false: "http", true: "ws"}[ws]) {
			t.Fatalf("an untrusted peer %q changed the request: %q %q", peer.Host, client, scheme)
		}
	})
}
