package fastapitest_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// echo answers with a JSON description of the request as the handler saw it.
func echo() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := map[string][]string{}
		for k, v := range r.Header {
			hdr[strings.ToLower(k)] = v
		}
		out := map[string]any{
			"method":      r.Method,
			"host":        r.Host,
			"path":        r.URL.Path,
			"rawPath":     r.URL.EscapedPath(),
			"query":       r.URL.RawQuery,
			"requestURI":  r.RequestURI,
			"remoteAddr":  r.RemoteAddr,
			"tls":         r.TLS != nil,
			"headers":     hdr,
			"contentLen":  r.ContentLength,
			"proto":       r.Proto,
			"cookieCount": len(r.Cookies()),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}

type echoed struct {
	Method      string              `json:"method"`
	Host        string              `json:"host"`
	Path        string              `json:"path"`
	RawPath     string              `json:"rawPath"`
	Query       string              `json:"query"`
	RequestURI  string              `json:"requestURI"`
	RemoteAddr  string              `json:"remoteAddr"`
	TLS         bool                `json:"tls"`
	Headers     map[string][]string `json:"headers"`
	ContentLen  int64               `json:"contentLen"`
	Proto       string              `json:"proto"`
	CookieCount int                 `json:"cookieCount"`
}

func get(t *testing.T, c *fastapitest.Client, path string, opts ...fastapitest.RequestOption) echoed {
	t.Helper()
	var e echoed
	c.Get(path, opts...).AssertStatus(200).JSON(&e)
	return e
}

func TestDefaultsLikeStarletteTestClient(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	e := get(t, c, "/hello")
	if e.Host != "testserver" {
		t.Errorf("Host = %q, want testserver (base_url http://testserver)", e.Host)
	}
	if e.RemoteAddr != "testclient:50000" {
		t.Errorf("RemoteAddr = %q, want testclient:50000", e.RemoteAddr)
	}
	if e.Proto != "HTTP/1.1" || e.TLS {
		t.Errorf("Proto = %q TLS = %v", e.Proto, e.TLS)
	}
	if e.Path != "/hello" || e.RequestURI != "/hello" || e.Method != "GET" {
		t.Errorf("request = %+v", e)
	}
	want := map[string]string{
		"user-agent":      "testclient",
		"accept":          "*/*",
		"accept-encoding": "gzip, deflate",
		"connection":      "keep-alive",
	}
	for k, v := range want {
		if got := e.Headers[k]; len(got) != 1 || got[0] != v {
			t.Errorf("header %s = %v, want [%s]", k, got, v)
		}
	}
	if _, ok := e.Headers["host"]; ok {
		t.Errorf("Host must be r.Host only, as on a net/http server: %v", e.Headers)
	}
	if _, ok := e.Headers["content-length"]; ok {
		t.Errorf("a GET without a body has no Content-Length: %v", e.Headers)
	}
}

func TestBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, base, path string
		wantHost         string
		wantPath         string
		wantTLS          bool
	}{
		{"default port is omitted", "http://testserver:80", "/", "testserver", "/", false},
		{"explicit port", "http://testserver:8000", "/x", "testserver:8000", "/x", false},
		{"ipv6", "http://[::1]", "/", "[::1]", "/", false},
		{"ipv6 with port", "http://[::1]:8000", "/", "[::1]:8000", "/", false},
		{"ipv6 port 0", "http://[::1]:0", "/", "[::1]:0", "/", false},
		{"https", "https://secure.example", "/", "secure.example", "/", true},
		{"https default port", "https://secure.example:443", "/", "secure.example", "/", true},
		{"base path is merged (test_merge_url)", "http://testserver/api/v1/", "/bar", "testserver", "/api/v1/bar", false},
		{"base path without slash", "http://testserver/api/v1", "bar", "testserver", "/api/v1/bar", false},
		{"absolute url ignores the base", "http://testserver/api", "http://other.example/z", "other.example", "/z", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := fastapitest.New(t, echo(), fastapitest.BaseURL(tc.base))
			e := get(t, c, tc.path)
			if e.Host != tc.wantHost || e.Path != tc.wantPath || e.TLS != tc.wantTLS {
				t.Fatalf("host=%q path=%q tls=%v, want %q %q %v", e.Host, e.Path, e.TLS, tc.wantHost, tc.wantPath, tc.wantTLS)
			}
		})
	}
}

func TestInvalidBaseURLFailsTheTest(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"", "testserver", "ftp://testserver", "http://", "://x"} {
		mustFail(t, "base URL", func(ft *fakeTB) { fastapitest.New(ft, echo(), fastapitest.BaseURL(base)) })
	}
}

func TestClientAddr(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo(), fastapitest.ClientAddr("192.168.0.1", 3000))
	if e := get(t, c, "/"); e.RemoteAddr != "192.168.0.1:3000" {
		t.Fatalf("RemoteAddr = %q", e.RemoteAddr)
	}
}

func TestHeaders(t *testing.T) {
	t.Parallel()
	t.Run("client defaults keep the user agent", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, echo(), fastapitest.Header("Authentication", "Bearer 123"))
		e := get(t, c, "/")
		if e.Headers["user-agent"][0] != "testclient" || e.Headers["authentication"][0] != "Bearer 123" {
			t.Fatalf("headers = %v", e.Headers)
		}
	})
	t.Run("client default can replace the user agent", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, echo(), fastapitest.Header("User-Agent", "non-default-agent"))
		if got := get(t, c, "/").Headers["user-agent"]; len(got) != 1 || got[0] != "non-default-agent" {
			t.Fatalf("user-agent = %v", got)
		}
	})
	t.Run("a request header replaces the default of the same name", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, echo(), fastapitest.Header("X-Token", "default"))
		got := get(t, c, "/", fastapitest.Header("x-token", "request")).Headers["x-token"]
		if len(got) != 1 || got[0] != "request" {
			t.Fatalf("x-token = %v", got)
		}
	})
	t.Run("duplicate headers (test_with_duplicate_headers)", func(t *testing.T) {
		t.Parallel()
		c := fastapitest.New(t, echo())
		got := get(t, c, "/", fastapitest.Header("x-token", "foo"), fastapitest.Header("x-token", "bar")).Headers["x-token"]
		if fmt.Sprint(got) != "[foo bar]" {
			t.Fatalf("x-token = %v", got)
		}
	})
}

func TestQueryParams(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Query().Get("param")))
	}))
	for _, p := range []string{"2020-07-14T00:00:00+00:00", "España", "voilà", "a b&c=d", ""} {
		if got := c.Get("/", fastapitest.Query("param", p)).Text(); got != p {
			t.Errorf("param %q came back as %q", p, got)
		}
	}
	// The order of the parameters is kept. They replace the query of the path, as
	// httpx's params= does.
	c2 := fastapitest.New(t, echo())
	e := get(t, c2, "/p?z=1", fastapitest.Query("b", "2"), fastapitest.Query("a", "3"), fastapitest.Query("b", "4"))
	if e.Query != "b=2&a=3&b=4" {
		t.Fatalf("query = %q", e.Query)
	}
	if e := get(t, c2, "/p?a=1", fastapitest.Query("a", "2")); e.Query != "a=2" {
		t.Fatalf("query = %q, want a=2", e.Query)
	}
	if e := get(t, c2, "/p?a=1&b=2"); e.Query != "a=1&b=2" {
		t.Fatalf("query = %q, want the one of the path", e.Query)
	}
}

func TestPathEscaping(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	e := get(t, c, "/a%2Fb/c d/España")
	if e.Path != "/a/b/c d/España" {
		t.Errorf("path = %q", e.Path)
	}
	if e.RawPath != "/a%2Fb/c%20d/Espa%C3%B1a" {
		t.Errorf("raw path = %q", e.RawPath)
	}
}

func TestMethods(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	calls := map[string]func(string, ...fastapitest.RequestOption) *fastapitest.Response{
		"GET": c.Get, "POST": c.Post, "PUT": c.Put, "PATCH": c.Patch, "DELETE": c.Delete, "OPTIONS": c.Options,
	}
	for m, call := range calls {
		var e echoed
		call("/m").AssertStatus(200).JSON(&e)
		if e.Method != m {
			t.Errorf("%s sent %s", m, e.Method)
		}
		// httpx sends Content-Length: 0 on methods that may carry a body.
		_, has := e.Headers["content-length"]
		if want := m == "POST" || m == "PUT" || m == "PATCH"; has != want {
			t.Errorf("%s: Content-Length present = %v, want %v", m, has, want)
		}
	}
	if r := c.Head("/m"); r.StatusCode != 200 || len(r.Body) != 0 {
		t.Errorf("HEAD = %d with %d body bytes", r.StatusCode, len(r.Body))
	}
	if e := get(t, fastapitest.New(t, echo()), "/"); e.Method != "GET" {
		t.Errorf("method = %s", e.Method)
	}
	var e echoed
	c.Request("PROPFIND", "/x").JSON(&e)
	if e.Method != "PROPFIND" {
		t.Errorf("Request(PROPFIND) sent %s", e.Method)
	}
}

func TestRootPathAndServerAddress(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	app.AddRoute("/who", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := fastapi.NewRequest(r)
		cl := req.Client()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"root":   req.RootPath(),
			"client": []any{cl.Host, cl.Port},
			"url":    req.AbsoluteURL().String(),
			"base":   req.BaseURL().String(),
		})
	}))
	c := fastapitest.New(t, app,
		fastapitest.RootPath("/api"),
		fastapitest.ClientAddr("192.168.0.1", 3000),
		fastapitest.BaseURL("http://[::1]:8000"))
	var got struct {
		Root   string
		Client []any
		URL    string
		Base   string
	}
	c.Get("/who", fastapitest.Query("a", "b")).AssertStatus(200).JSON(&got)
	if got.Root != "/api" {
		t.Errorf("root_path = %q", got.Root)
	}
	if fmt.Sprint(got.Client) != "[192.168.0.1 3000]" {
		t.Errorf("client = %v", got.Client)
	}
	if got.URL != "http://[::1]:8000/who?a=b" {
		t.Errorf("url = %q", got.URL)
	}
	if got.Base != "http://[::1]:8000/api/" {
		t.Errorf("base_url = %q", got.Base)
	}
}

func TestClientInsideAnEndpoint(t *testing.T) {
	t.Parallel()
	// test_use_testclient_in_endpoint: a TestClient can be used inside an app,
	// for example to mock another service.
	mock := fastapi.New()
	mock.AddRoute("/", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mock":"example"}`))
	}))
	outer := fastapi.New()
	outer.AddRoute("/", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner := fastapitest.New(t, mock)
		var v map[string]string
		inner.Get("/").AssertStatus(200).JSON(&v)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}))
	fastapitest.New(t, outer).Get("/").AssertStatus(200).AssertJSON(`{"mock":"example"}`)
}

func TestHTTPClientAndTransport(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	// The RoundTripper can serve any code that takes an *http.Client.
	hc := &http.Client{Transport: c.Transport()}
	resp, err := hc.Get("http://testserver/via-roundtripper?x=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e echoed
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if e.Path != "/via-roundtripper" || e.Query != "x=1" || e.Host != "testserver" {
		t.Fatalf("echo = %+v", e)
	}
	if hc := c.HTTPClient(); hc.Jar == nil || hc.Transport == nil {
		t.Fatalf("HTTPClient() = %+v, want a client with the jar and the transport", hc)
	}
}

func TestParallelRequests(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, echo())
	done := make(chan error, 20)
	for i := range 20 {
		go func() {
			r := c.Get(fmt.Sprintf("/p/%d", i))
			if r.StatusCode != 200 || !strings.Contains(r.Text(), fmt.Sprintf(`"/p/%d"`, i)) {
				done <- fmt.Errorf("request %d: %d %s", i, r.StatusCode, r.Text())
				return
			}
			done <- nil
		}()
	}
	for range 20 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
