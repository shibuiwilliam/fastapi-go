package fastapitest_test

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// ---- Host header (Starlette test_routing.py: headers={"host": ...}) ----------

func hostText(s string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(s)) })
}

func mixedHostsApp() *fastapi.App {
	app := fastapi.New()
	www := fastapi.New()
	www.AddRoute("/", nil, hostText("home"))
	www.AddRoute("/users", nil, hostText("All users"))
	api := fastapi.New()
	api.AddRoute("/users", nil, hostText("api users"))
	port := fastapi.New()
	port.AddRoute("/", nil, hostText("port home"))
	app.Host("www.example.org", www, fastapi.Name("www"))
	app.Host("api.example.org", api, fastapi.Name("api"))
	app.Host("port.example.org:3600", port, fastapi.Name("port"))
	return app
}

func TestExplicitHostHeaderIsTheHostOfTheHandler(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	e := get(t, c, "/", fastapitest.Header("host", "a.b.c.example.org"))
	if e.Host != "a.b.c.example.org" {
		t.Fatalf("Host = %q", e.Host)
	}
	if _, ok := e.Headers["host"]; ok {
		t.Errorf("Host must not be a header too: %v", e.Headers)
	}
	// As a client default; a request header replaces it.
	c = fastapitest.New(t, echo(), fastapitest.Header("Host", "default.example.org"))
	if e := get(t, c, "/"); e.Host != "default.example.org" {
		t.Errorf("default Host = %q", e.Host)
	}
	if e := get(t, c, "/", fastapitest.Header("Host", "req.example.org")); e.Host != "req.example.org" {
		t.Errorf("request Host = %q", e.Host)
	}
}

func TestHostRoutingWithHostHeader(t *testing.T) {
	t.Parallel()
	app := mixedHostsApp()
	c := fastapitest.New(t, app, fastapitest.BaseURL("https://api.example.org/"))
	c.Get("/users").AssertStatus(200).AssertText("api users")
	c.Get("/").AssertStatus(404)
	// An explicit Host header wins over the base URL.
	c.Get("/users", fastapitest.Header("host", "www.example.org")).AssertText("All users")

	// test_host_routing_ignores_port
	for host, code := range map[string]int{"api.example.org:000080": 200, "api.example.org:65536": 404, "api.example.org:100000": 404} {
		c.Get("/users", fastapitest.Header("host", host)).AssertStatus(code)
	}
	// test_host_routing_rejects_invalid_hosts
	for _, host := range []string{"api.example.org:evil", "[:::]"} {
		c.Get("/users", fastapitest.Header("host", host)).AssertStatus(404)
	}
	// A port in the Host pattern is matched, and a port in the request is irrelevant otherwise.
	fastapitest.New(t, app, fastapitest.BaseURL("https://port.example.org:3600/")).Get("/").AssertText("port home")
	fastapitest.New(t, app, fastapitest.BaseURL("https://port.example.org/")).Get("/").AssertStatus(200)
	fastapitest.New(t, app, fastapitest.BaseURL("https://www.example.org/")).Get("/users").AssertText("All users")
}

func TestHostRoutingCaseAndIPLiterals(t *testing.T) {
	t.Parallel()
	// test_host_routing_is_case_insensitive
	app := fastapi.New()
	sub := fastapi.New()
	sub.AddRoute("/", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(fastapi.NewRequest(r).PathParams()["subdomain"]))
	}))
	app.Host("{subdomain}.Example.org", sub)
	fastapitest.New(t, app).Get("/", fastapitest.Header("host", "Sub.example.ORG")).AssertStatus(200).AssertText("sub")

	// test_host_routing_ip_literals
	ips := fastapi.New()
	ips.Host("[::1]", hostText("loopback"))
	ips.Host("[2001:db8::1]", hostText("documentation"))
	ips.Host("[v1.foo]", hostText("future"))
	fastapitest.New(t, ips, fastapitest.BaseURL("https://[::1]/")).Get("/").AssertText("loopback")
	fastapitest.New(t, ips, fastapitest.BaseURL("https://[2001:db8::1]/")).Get("/").AssertText("documentation")
	fastapitest.New(t, ips).Get("/", fastapitest.Header("host", "[v1.foo]")).AssertText("future")

	// test_routing: Host("{sub}.{dom}.example.org") with headers={"host": ...}
	multi := fastapi.New()
	multiSub := fastapi.New()
	multiSub.AddRoute("/host", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := fastapi.NewRequest(r).PathParams()
		_, _ = w.Write([]byte(p["sub"] + "|" + p["dom"]))
	}))
	multi.Host("{sub}.{dom}.example.org", multiSub)
	fastapitest.New(t, multi).Get("/host", fastapitest.Header("host", "a.b.c.example.org")).AssertText("a.b|c")
}

func TestHostHeaderAndRedirects(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/echo", http.StatusTemporaryRedirect)
		case "/other":
			http.Redirect(w, r, "http://elsewhere.example/echo", http.StatusTemporaryRedirect)
		default:
			_, _ = w.Write([]byte(r.Host))
		}
	})
	c := fastapitest.New(t, h)
	// Same origin: the explicit Host stays. Another origin: it is the new URL's.
	c.Get("/same", fastapitest.Header("host", "custom.example.org")).AssertText("custom.example.org")
	c.Get("/other", fastapitest.Header("host", "custom.example.org")).AssertText("elsewhere.example")
}

// ---- WithT --------------------------------------------------------------------

func TestWithTReportsToTheViewsTest(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	ft := expect(t, func(ft *fakeTB) {
		c.WithT(ft).Get("/").AssertStatus(500)
	})
	if !ft.Failed() || !strings.Contains(ft.messages(), "status = 200, want 500") {
		t.Fatalf("the view's test did not fail: %q", ft.messages())
	}
	if t.Failed() {
		t.Fatal("the parent test failed")
	}
	// A transport failure and a server exception go to the view's test as well.
	ft = expect(t, func(ft *fakeTB) {
		fastapitest.New(t, panicking("boom")).WithT(ft).Get("/")
	})
	if !ft.Failed() || !strings.Contains(ft.messages(), "boom") || t.Failed() {
		t.Fatalf("messages = %q, parent failed = %v", ft.messages(), t.Failed())
	}
	// Responses made through the view keep reporting to it, also for their assertions.
	vt := &fakeTB{TB: t}
	r := c.WithT(vt).Get("/")
	func() {
		defer func() { _ = recover() }() // the fake's Fatalf panics
		r.AssertStatus(500)
	}()
	if !vt.Failed() || t.Failed() {
		t.Fatalf("view failed = %v, parent failed = %v", vt.Failed(), t.Failed())
	}
}

func TestWithTSharesTheJarAndTheLifespan(t *testing.T) {
	t.Parallel()
	ev := &events{}
	c := fastapitest.New(t, lifespanApp(ev, nil))
	cc := c.WithT(t)
	cc.Get("/state").AssertText("pool")
	if got := ev.get(); !equal(got, []string{"startup", "request"}) {
		t.Fatalf("events = %v", got)
	}
	cj := fastapitest.New(t, cookieApp())
	cj.WithT(t).Get("/set")
	cj.Get("/show").AssertText("session=abc")
}

// Subtests, parallel ones included, each use their own view; a failing assertion
// in one fails that subtest and not the parent.
func TestWithTInParallelSubtests(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	t.Run("group", func(t *testing.T) {
		for i := range 8 {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				c := c.WithT(t)
				c.Get(fmt.Sprintf("/n/%d", i)).AssertStatus(200).AssertHeader("Content-Type", "application/json")
			})
		}
	})
}

func TestWithTNilFailsTheTest(t *testing.T) {
	t.Parallel()
	mustFail(t, "nil", func(ft *fakeTB) { fastapitest.New(ft, echo()).WithT(nil) })
}

// ---- redirects: Content-Type and Authorization ------------------------------------

func TestHTTPSUpgradeKeepsAuthorization(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.TLS == nil && r.URL.Path == "/up":
			http.Redirect(w, r, "https://testserver/echo", http.StatusTemporaryRedirect)
		case r.TLS == nil && r.URL.Path == "/other-scheme-host":
			http.Redirect(w, r, "https://elsewhere.example/echo", http.StatusTemporaryRedirect)
		case r.TLS == nil && r.URL.Path == "/port":
			http.Redirect(w, r, "https://testserver:8443/echo", http.StatusTemporaryRedirect)
		default:
			_, _ = fmt.Fprintf(w, "%s|tls=%v", r.Header.Get("Authorization"), r.TLS != nil)
		}
	})
	c := fastapitest.New(t, h, fastapitest.BasicAuth("u", "p"))
	c.Get("/up").AssertText("Basic dTpw|tls=true")
	c.Get("/other-scheme-host").AssertText("|tls=true")
	c.Get("/port").AssertText("|tls=true")
}

// ---- cookies ------------------------------------------------------------------

func rawCookieApp() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		for _, v := range r.URL.Query()["c"] {
			w.Header().Add("Set-Cookie", v)
		}
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("Cookie")))
	})
	return mux
}

// Starlette's set_cookie writes a value that has ';' ',' '"' '\' or non-ASCII
// characters as a quoted string with octal escapes. net/http drops such a cookie;
// http.cookiejar keeps the raw value and sends it back.
func TestQuotedCookieValuesRoundTrip(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`k="a\073b"`, `k="a\054b\"c\\d"`, `k="\303\251"`, `k=plain`, `k=""`} {
		c := fastapitest.New(t, rawCookieApp())
		c.Get("/set", fastapitest.Query("c", raw+"; Path=/"))
		c.Get("/show").AssertText(raw)
		if cs := c.Cookies(); len(cs) != 1 || cs[0].Name+"="+cs[0].Value != raw {
			t.Errorf("Cookies() for %s = %v", raw, cs)
		}
	}
	// Through a real Starlette-like handler: the cookie value arrives unquoted.
	app := fastapi.New()
	app.AddRoute("/set", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", `k="a\073b"; Path=/`)
	}))
	app.AddRoute("/show", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(fastapi.NewRequest(r).CookieMap()["k"]))
	}))
	c := fastapitest.New(t, app)
	c.Get("/set")
	c.Get("/show").AssertText("a;b")
	if cs := c.Get("/set").Cookies(); len(cs) != 1 || cs[0].Value != `"a\073b"` {
		t.Errorf("Response.Cookies() = %v", cs)
	}
}

func TestCookieAttributes(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, rawCookieApp())
	set := func(cookies ...string) {
		var opts []fastapitest.RequestOption
		for _, ck := range cookies {
			opts = append(opts, fastapitest.Query("c", ck))
		}
		c.Get("/set", opts...)
	}
	set("a=1; Path=/", "b=2; Path=/sub", "s=3; Path=/; Secure", "gone=4; Path=/; Max-Age=0", "old=5; Path=/; Expires=Wed, 21 Oct 2015 07:28:00 GMT")
	c.Get("/show").AssertText("a=1") // not /sub, not Secure over http, not expired
	// Max-Age replaces an earlier cookie of the same name, and deletes it at 0.
	set("a=2; Path=/", "dead=1; Path=/; Max-Age=100")
	c.Get("/show").AssertText("a=2; dead=1")
	set("dead=1; Path=/; Max-Age=0")
	c.Get("/show").AssertText("a=2")
	// A Secure cookie is sent over https only.
	cs := fastapitest.New(t, rawCookieApp(), fastapitest.BaseURL("https://testserver"))
	cs.Get("/set", fastapitest.Query("c", "s=3; Path=/; Secure"))
	cs.Get("/show").AssertText("s=3")
	// A bad Max-Age drops the cookie.
	set("bad=1; Path=/; Max-Age=soon")
	c.Get("/show").AssertText("a=2")
}

func TestCookieDefaultPathAndOrder(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/dir/set", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "deep=1") // default path: /dir
		w.Header().Add("Set-Cookie", "top=1; Path=/")
	})
	mux.HandleFunc("/dir/show", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Header.Get("Cookie"))) })
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Header.Get("Cookie"))) })
	c := fastapitest.New(t, mux)
	c.Get("/dir/set")
	c.Get("/dir/show").AssertText("deep=1; top=1") // longest path first
	c.Get("/show").AssertText("top=1")
}

// A cookie given to New has no domain: it goes to every host (httpx).
func TestClientCookiesGoToEveryHost(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, "http://elsewhere.example/show", http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write([]byte(r.Header.Get("Cookie")))
	})
	c := fastapitest.New(t, h, fastapitest.Cookie("k", "v"))
	c.Get("/hop").AssertText("k=v")
	// A cookie of the server is for its own host only.
	c2 := fastapitest.New(t, rawCookieApp())
	c2.Get("/set", fastapitest.Query("c", "own=1; Path=/"))
	c2.Get("http://elsewhere.example/show").AssertText("")
	c2.Get("/show").AssertText("own=1")
}

// ---- bodies, decoding, trailers -------------------------------------------------

// The decoders of zlib and flate stop at the end of their stream without reading
// the end of the source; the body must still count as read, or closing it cancels
// a handler that is still finishing.
func TestDeflateBodyDoesNotCancelTheHandler(t *testing.T) {
	t.Parallel()
	for _, enc := range []string{"deflate", "gzip"} {
		ctxErr := make(chan error, 1)
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", enc)
			var zw io.WriteCloser
			if enc == "gzip" {
				zw = gzip.NewWriter(w)
			} else {
				zw = zlib.NewWriter(w)
			}
			_, _ = zw.Write([]byte("hello"))
			_ = zw.Close()
			w.(http.Flusher).Flush()
			time.Sleep(30 * time.Millisecond) // work after the last byte
			ctxErr <- r.Context().Err()
		})
		c := fastapitest.New(t, h)
		c.Get("/").AssertText("hello")
		if err := <-ctxErr; err != nil {
			t.Errorf("%s: the handler's context was cancelled while it finished: %v", enc, err)
		}
		s := fastapitest.New(t, h).Stream("GET", "/")
		if got := string(s.ReadAll()); got != "hello" {
			t.Errorf("%s: stream = %q", enc, got)
		}
		s.Close()
		if err := <-ctxErr; err != nil {
			t.Errorf("%s: stream: the handler's context was cancelled: %v", enc, err)
		}
	}
}

func TestBrokenGzipFailsTheTest(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write([]byte("this is not gzip"))
	})
	mustFail(t, "reading the response", func(ft *fakeTB) { fastapitest.New(ft, h).Get("/") })
	// A gzip stream that ends early is not a truncation by http.ErrAbortHandler either.
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(bytes.Repeat([]byte("x"), 1000))
	_ = zw.Close()
	h2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes()[:buf.Len()/2])
	})
	mustFail(t, "reading the response", func(ft *fakeTB) { fastapitest.New(ft, h2).Get("/") })
}

func TestStreamTrailerWithPrefix(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("body"))
		w.Header().Set(http.TrailerPrefix+"X-Late", "two")
	})
	s := fastapitest.New(t, h).Stream("GET", "/")
	defer s.Close()
	if got := string(s.ReadAll()); got != "body" {
		t.Fatalf("body = %q", got)
	}
	if s.Trailer.Get("X-Late") != "two" {
		t.Fatalf("Trailer = %v", s.Trailer)
	}
}

func TestBasicAuthOverridesAuthorizationHeader(t *testing.T) {
	t.Parallel()
	var s bodySeen
	fastapitest.New(t, bodyEcho()).Post("/", fastapitest.Header("Authorization", "Bearer x"), fastapitest.BasicAuth("u", "p")).JSON(&s)
	if s.Auth != "Basic dTpw" {
		t.Fatalf("Authorization = %q", s.Auth)
	}
	fastapitest.New(t, bodyEcho()).Post("/", fastapitest.Header("Authorization", "Bearer x")).JSON(&s)
	if s.Auth != "Bearer x" {
		t.Fatalf("Authorization = %q", s.Auth)
	}
}

func TestStartupFailureHintsAtNoLifespan(t *testing.T) {
	t.Parallel()
	mustFail(t, "NoLifespan", func(ft *fakeTB) { fastapitest.New(ft, lifespanApp(&events{}, fmt.Errorf("x"))) })
}

// ---- a closed client ------------------------------------------------------------

func TestRequestAfterCloseFails(t *testing.T) {
	t.Parallel()
	ft := expect(t, func(ft *fakeTB) {
		c := fastapitest.New(ft, echo())
		c.Get("/").AssertStatus(200)
		c.Close()
		c.Get("/")
	})
	if !ft.Failed() || !strings.Contains(ft.messages(), "closed") {
		t.Fatalf("messages = %q", ft.messages())
	}
	// The transport refuses too, and leaves no exchange behind.
	c := fastapitest.New(t, echo())
	rt := c.Transport()
	c.Close()
	req, _ := http.NewRequestWithContext(context.Background(), "GET", "http://testserver/", nil)
	if resp, err := rt.RoundTrip(req); err == nil {
		resp.Body.Close()
		t.Fatal("RoundTrip after Close succeeded")
	}
}
