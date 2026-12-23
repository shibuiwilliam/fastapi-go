package fastapitest_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func cookieApp() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "other", Value: "1", Path: "/only"})
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) {
		var parts []string
		for _, c := range r.Cookies() {
			parts = append(parts, c.Name+"="+c.Value)
		}
		_, _ = w.Write([]byte(strings.Join(parts, ";")))
	})
	mux.HandleFunc("/delete", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
	})
	return mux
}

func TestCookiesAreKept(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, cookieApp())
	c.Get("/show").AssertText("")
	c.Get("/set")
	c.Get("/show").AssertText("session=abc")
	c.Get("/delete")
	c.Get("/show").AssertText("")
}

func TestRequestCookies(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, cookieApp(), fastapitest.Cookie("fromclient", "1"))
	c.Get("/show").AssertText("fromclient=1")
	// A request cookie is sent for that request only; one of the same name replaces the client's.
	c.Get("/show", fastapitest.Cookie("extra", "2")).AssertText("fromclient=1;extra=2")
	c.Get("/show").AssertText("fromclient=1")
	c.Get("/show", fastapitest.Cookie("fromclient", "9")).AssertText("fromclient=9")
	// A cookie from the server replaces the client's cookie of the same name.
	c.Get("/set")
	c.Get("/show").AssertText("fromclient=1;session=abc")
}

func TestClientCookies(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, cookieApp())
	c.Get("/set")
	got := c.Cookies()
	names := map[string]string{}
	for _, ck := range got {
		names[ck.Name] = ck.Value
	}
	if names["session"] != "abc" {
		t.Fatalf("Cookies() = %v", got)
	}
	if names["other"] != "1" {
		t.Fatalf("Cookies() lists every cookie the client holds: %v", got)
	}
	r := c.Get("/set")
	if cs := r.Cookies(); len(cs) != 2 {
		t.Fatalf("Response.Cookies() = %v, want the two Set-Cookie headers", cs)
	}
}

// test_domain_restricted_cookies: a cookie whose Domain does not match the base
// URL host is discarded.
func TestDomainRestrictedCookies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		domain string
		ok     bool
	}{
		{"testserver", true},
		{"localhost", false},
		{"example.com", false},
		// Python's http.cookiejar accepts "testserver.local" (RFC 2965 adds .local
		// to a dotless host), and so does the jar of the client.
		{"testserver.local", true},
	}
	for _, tc := range tests {
		t.Run(tc.domain, func(t *testing.T) {
			t.Parallel()
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.SetCookie(w, &http.Cookie{Name: "mycookie", Value: "myvalue", Path: "/", Domain: tc.domain})
				_, _ = w.Write([]byte("Hello, world!"))
			})
			c := fastapitest.New(t, h)
			c.Get("/")
			if got := len(c.Cookies()) == 1; got != tc.ok {
				t.Fatalf("cookie kept = %v, want %v (%v)", got, tc.ok, c.Cookies())
			}
		})
	}
}

func redirectApp() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		fmt.Fprintf(w, "%s %s body=%q ct=%q host=%s", r.Method, r.URL.RequestURI(), b[:n], r.Header.Get("Content-Type"), r.Host)
	})
	for _, code := range []int{301, 302, 303, 307, 308} {
		mux.HandleFunc(fmt.Sprintf("/r%d", code), func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/ok?from="+fmt.Sprint(code), code)
		})
	}
	mux.HandleFunc("/abs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.example/ok", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/chain", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/r302", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/set-then-redirect", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "hop", Value: "1", Path: "/"})
		http.Redirect(w, r, "/cookie", http.StatusFound)
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("Cookie")))
	})
	mux.HandleFunc("/nolocation", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(307)
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.example/echo-auth", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/echo-auth", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("Authorization") + "|" + r.Host))
	})
	return mux
}

func TestFollowRedirectsByDefault(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, redirectApp())
	r := c.Get("/r307").AssertStatus(200)
	if r.Text() != "GET /ok?from=307 body=\"\" ct=\"\" host=testserver" {
		t.Errorf("body = %q", r.Text())
	}
	if r.URL.Path != "/ok" || r.URL.Host != "testserver" {
		t.Errorf("URL = %v", r.URL)
	}
	if len(r.History) != 1 || r.History[0].StatusCode != 307 || r.History[0].Header.Get("Location") != "/ok?from=307" {
		t.Errorf("History = %+v", r.History)
	}
	// test_forward_nofollow_redirects
	c2 := fastapitest.New(t, redirectApp(), fastapitest.FollowRedirects(false))
	r = c2.Get("/r307")
	if r.StatusCode != 307 || r.Header.Get("Location") != "/ok?from=307" || len(r.History) != 0 || !r.IsRedirect() {
		t.Errorf("no follow: %d %v %v", r.StatusCode, r.Header, r.History)
	}
	// A request can override the client's setting in both directions.
	c2.Get("/r307", fastapitest.FollowRedirects(true)).AssertStatus(200)
	c.Get("/r307", fastapitest.FollowRedirects(false)).AssertStatus(307)
}

func TestRedirectMethodAndBody(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, redirectApp())
	tests := []struct {
		method string
		path   string
		want   string
	}{
		// httpx: 303 and 302 turn non-HEAD requests into GET; 301 only POST.
		// A method change drops the body and its length, but not Content-Type (httpx).
		{"POST", "/r301", `GET /ok?from=301 body="" ct="text/plain" host=testserver`},
		{"PUT", "/r301", `PUT /ok?from=301 body="data" ct="text/plain" host=testserver`},
		{"POST", "/r302", `GET /ok?from=302 body="" ct="text/plain" host=testserver`},
		{"PUT", "/r302", `GET /ok?from=302 body="" ct="text/plain" host=testserver`},
		{"POST", "/r303", `GET /ok?from=303 body="" ct="text/plain" host=testserver`},
		{"POST", "/r307", `POST /ok?from=307 body="data" ct="text/plain" host=testserver`},
		{"POST", "/r308", `POST /ok?from=308 body="data" ct="text/plain" host=testserver`},
		{"HEAD", "/r303", ``},
	}
	for _, tc := range tests {
		r := c.Request(tc.method, tc.path, fastapitest.Body([]byte("data"), "text/plain"))
		if r.StatusCode != 200 || r.Text() != tc.want {
			t.Errorf("%s %s = %d %q, want %q", tc.method, tc.path, r.StatusCode, r.Text(), tc.want)
		}
	}
}

func TestRedirectToAnotherHost(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, redirectApp())
	// Starlette's client hands every URL to the app; the Host header follows the URL.
	c.Get("/abs").AssertStatus(200).AssertText(`GET /ok body="" ct="" host=other.example`)
	// Authorization is not sent to another origin (httpx).
	c.Get("/auth", fastapitest.BasicAuth("u", "p")).AssertText("|other.example")
}

func TestTooManyRedirects(t *testing.T) {
	t.Parallel()
	mustFail(t, "redirects", func(ft *fakeTB) { fastapitest.New(ft, redirectApp()).Get("/loop") })
}

func TestRedirectChainAndCookies(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, redirectApp())
	r := c.Get("/chain").AssertStatus(200)
	if len(r.History) != 2 {
		t.Errorf("history = %d, want 2", len(r.History))
	}
	// A cookie set by a redirect response is sent on the next hop.
	c.Get("/set-then-redirect").AssertText("hop=1")
	// Cookies given for one request are not carried across a redirect (httpx).
	c2 := fastapitest.New(t, redirectApp())
	c2.Get("/set-then-redirect", fastapitest.Cookie("once", "1")).AssertText("hop=1")
}

func TestRedirectWithoutLocationIsReturned(t *testing.T) {
	t.Parallel()
	fastapitest.New(t, redirectApp()).Get("/nolocation").AssertStatus(307)
}
