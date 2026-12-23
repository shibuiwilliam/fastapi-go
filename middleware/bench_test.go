package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// discard is a ResponseWriter that does nothing, so that the benchmarks measure the middleware.
type discard struct{ h http.Header }

func (d *discard) Header() http.Header         { return d.h }
func (d *discard) Write(p []byte) (int, error) { return len(p), nil }
func (d *discard) WriteHeader(int)             {}
func (d *discard) Flush()                      {}

func benchHandler(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h["Content-Type"] = []string{"application/json"}
		h["Content-Length"] = []string{"100"}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(body))
	})
}

func runBench(b *testing.B, h http.Handler, req *http.Request) {
	b.ReportAllocs()
	w := &discard{h: http.Header{}}
	for b.Loop() {
		clear(w.h)
		h.ServeHTTP(w, req)
	}
}

// The cost of one layer: the handler alone, then with each middleware. The allocations a
// middleware adds should be none for the ones that only edit headers.
func BenchmarkLayer(b *testing.B) {
	small := strings.Repeat("x", 100)
	mk := func(origin, accept string, host string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if accept != "" {
			r.Header.Set("Accept-Encoding", accept)
		}
		if host != "" {
			r.Host = host
		}
		return r
	}
	b.Run("baseline", func(b *testing.B) { runBench(b, benchHandler(small), mk("", "", "")) })
	b.Run("cors/no-origin", func(b *testing.B) {
		runBench(b, middleware.CORS(middleware.CORSAllowOrigins("https://example.org"))(benchHandler(small)), mk("", "", ""))
	})
	b.Run("cors/allowed", func(b *testing.B) {
		runBench(b, middleware.CORS(middleware.CORSAllowOrigins("https://example.org"), middleware.CORSExposeHeaders("X"))(benchHandler(small)),
			mk("https://example.org", "", ""))
	})
	b.Run("cors/wildcard-credentials", func(b *testing.B) {
		runBench(b, middleware.CORS(middleware.CORSAllowOrigins("*"), middleware.CORSAllowCredentials(true))(benchHandler(small)),
			mk("https://example.org", "", ""))
	})
	b.Run("cors/preflight", func(b *testing.B) {
		h := middleware.CORS(middleware.CORSAllowOrigins("https://example.org"), middleware.CORSAllowHeaders("X-Example"))(benchHandler(small))
		r := mk("https://example.org", "", "")
		r.Method = "OPTIONS"
		r.Header.Set("Access-Control-Request-Method", "GET")
		r.Header.Set("Access-Control-Request-Headers", "X-Example, Content-Type")
		runBench(b, h, r)
	})
	b.Run("trustedhost", func(b *testing.B) {
		runBench(b, middleware.TrustedHost([]string{"example.com", "*.example.com"})(benchHandler(small)), mk("", "", "api.example.com:8000"))
	})
	b.Run("httpsredirect/https", func(b *testing.B) {
		r := httptest.NewRequest("GET", "https://example.com/", nil)
		runBench(b, middleware.HTTPSRedirect()(benchHandler(small)), r)
	})
	b.Run("proxyheaders/none", func(b *testing.B) {
		r := mk("", "", "")
		r.RemoteAddr = "127.0.0.1:1234"
		runBench(b, middleware.ProxyHeaders()(benchHandler(small)), r)
	})
	b.Run("proxyheaders/untrusted-peer", func(b *testing.B) {
		r := mk("", "", "")
		r.RemoteAddr = "203.0.113.9:1234"
		r.Header.Set("X-Forwarded-For", "1.2.3.4")
		r.Header.Set("X-Forwarded-Proto", "https")
		runBench(b, middleware.ProxyHeaders()(benchHandler(small)), r)
	})
	b.Run("proxyheaders/trusted", func(b *testing.B) {
		r := mk("", "", "")
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", "1.2.3.4, 10.0.0.2")
		r.Header.Set("X-Forwarded-Proto", "https")
		// The Info of the request is the one that the middleware changes: start from a clean one each time.
		ci := &conninfo.Info{}
		inner := middleware.ProxyHeaders(middleware.ProxyHeadersForwardedAllowIPs("127.0.0.1, 10.0.0.0/8"))(benchHandler(small))
		runBench(b, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ci.Client, ci.Scheme = nil, ""
			inner.ServeHTTP(w, r)
		}), conninfo.With(r, ci))
	})
	b.Run("gzip/small-identity", func(b *testing.B) {
		runBench(b, middleware.GZip()(benchHandler(small)), mk("", "gzip", ""))
	})
	b.Run("gzip/excluded", func(b *testing.B) {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte(small))
		})
		runBench(b, middleware.GZip()(h), mk("", "gzip", ""))
	})
	b.Run("gzip/4KiB", func(b *testing.B) {
		runBench(b, middleware.GZip()(benchHandler(strings.Repeat("hello, world ", 330))), mk("", "gzip", ""))
	})
	b.Run("gzip/4KiB-level1", func(b *testing.B) {
		runBench(b, middleware.GZip(middleware.GZipCompressLevel(1))(benchHandler(strings.Repeat("hello, world ", 330))), mk("", "gzip", ""))
	})
	b.Run("gzip/64KiB", func(b *testing.B) {
		runBench(b, middleware.GZip()(benchHandler(strings.Repeat("hello, world ", 5000))), mk("", "gzip", ""))
	})
	b.Run("gzip/stream-10x400", func(b *testing.B) {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			chunk := []byte(strings.Repeat("x", 400))
			for range 10 {
				_, _ = w.Write(chunk)
				_ = http.NewResponseController(w).Flush()
			}
		})
		runBench(b, middleware.GZip()(h), mk("", "gzip", ""))
	})
}

// All of them in a stack, as an app would have them.
func BenchmarkStack(b *testing.B) {
	h := middleware.GZip()(middleware.CORS(middleware.CORSAllowOrigins("https://example.org"))(middleware.TrustedHost([]string{"example.com"})(benchHandler("{}"))))
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "example.com"
	r.Header.Set("Origin", "https://example.org")
	r.Header.Set("Accept-Encoding", "gzip")
	runBench(b, h, r)
}

// The sessions: the signer alone, a request that does not use the session, one that reads it and one
// that writes it.
func BenchmarkSessions(b *testing.B) {
	mw := middleware.SessionMiddleware("a-secret-that-is-long-enough-0123456789")
	var cookie string
	setH := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		_ = s.Set("user_id", 42)
		_ = s.Set("name", "alice")
	}))
	rec := httptest.NewRecorder()
	setH.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	cookie = strings.SplitN(strings.SplitN(rec.Header().Get("Set-Cookie"), ";", 2)[0], "=", 2)[1]

	req := func() *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", "theme=dark; session="+cookie)
		return r
	}
	b.Run("unused", func(b *testing.B) {
		runBench(b, mw(benchHandler("{}")), req())
	})
	b.Run("read", func(b *testing.B) {
		h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = middleware.SessionOf(r).Get("user_id")
			w.Header()["Content-Length"] = []string{"2"}
			w.WriteHeader(200)
			_, _ = w.Write([]byte("{}"))
		}))
		runBench(b, h, req())
	})
	b.Run("write", func(b *testing.B) {
		h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = middleware.SessionOf(r).Set("seen", true)
			w.Header()["Content-Length"] = []string{"2"}
			w.WriteHeader(200)
			_, _ = w.Write([]byte("{}"))
		}))
		runBench(b, h, req())
	})
}
