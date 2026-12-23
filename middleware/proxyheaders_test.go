package middleware_test

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// whoAmI is the app of uvicorn's tests: it answers "<scheme>://<client host>:<port>" (a
// bracketed IPv6 host), built from what the request reports.
func whoAmI(app *fastapi.App) {
	fastapi.Get(app, "/", func(_ context.Context, in struct{ Req *fastapi.Request }) (string, error) {
		c := in.Req.Client()
		host := c.Host
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") && strings.Count(host, ":") > 1 {
			host = "[" + host + "]"
		}
		return fmt.Sprintf("%s://%s:%d", in.Req.AbsoluteURL().Scheme(), host, c.Port), nil
	}, fastapi.Name("who"))
}

func proxyApp(opts ...middleware.ProxyHeadersOption) *fastapi.App {
	app := fastapi.New()
	whoAmI(app)
	app.AddMiddleware(middleware.ProxyHeaders(opts...))
	return app
}

func getWho(t *testing.T, app *fastapi.App, client string, port int, h map[string]string) string {
	t.Helper()
	c := fastapitest.New(t, app, fastapitest.ClientAddr(client, port))
	var opts []fastapitest.RequestOption
	for k, v := range h {
		opts = append(opts, fastapitest.Header(k, v))
	}
	r := c.Get("/", opts...).AssertStatus(200)
	var s string
	r.JSON(&s)
	return s
}

// test_proxy_headers_trusted_hosts
func TestProxyHeadersTrustedHosts(t *testing.T) {
	t.Parallel()
	h := map[string]string{"X-Forwarded-For": "1.2.3.4", "X-Forwarded-Proto": "https"}
	tests := []struct {
		name string
		opts []middleware.ProxyHeadersOption
		want string
	}{
		{"default is 127.0.0.1", nil, "https://1.2.3.4:0"},
		{"always trust", []middleware.ProxyHeadersOption{middleware.ProxyHeadersTrustedHosts("*")}, "https://1.2.3.4:0"},
		{"list", []middleware.ProxyHeadersOption{middleware.ProxyHeadersTrustedHosts("127.0.0.1", "10.0.0.1")}, "https://1.2.3.4:0"},
		{"text", []middleware.ProxyHeadersOption{middleware.ProxyHeadersForwardedAllowIPs("127.0.0.1, 10.0.0.1")}, "https://1.2.3.4:0"},
		{"network", []middleware.ProxyHeadersOption{middleware.ProxyHeadersForwardedAllowIPs("127.0.0.0/24, 10.0.0.1")}, "https://1.2.3.4:0"},
		{"untrusted proxy", []middleware.ProxyHeadersOption{middleware.ProxyHeadersTrustedHosts("192.168.0.1")}, "http://127.0.0.1:123"},
		{"untrusted network", []middleware.ProxyHeadersOption{middleware.ProxyHeadersForwardedAllowIPs("192.168.0.0/16")}, "http://127.0.0.1:123"},
		{"nothing trusted", []middleware.ProxyHeadersOption{middleware.ProxyHeadersTrustedHosts()}, "http://127.0.0.1:123"},
		{"client on the proxy itself", []middleware.ProxyHeadersOption{middleware.ProxyHeadersTrustedHosts("127.0.0.1", "1.2.3.4")}, "https://1.2.3.4:0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := getWho(t, proxyApp(tt.opts...), "127.0.0.1", 123, h); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// A client that is not a trusted proxy cannot spoof its address or scheme.
func TestProxyHeadersSpoofing(t *testing.T) {
	t.Parallel()
	h := map[string]string{"X-Forwarded-For": "1.2.3.4", "X-Forwarded-Proto": "https"}
	app := proxyApp(middleware.ProxyHeadersTrustedHosts("10.0.0.0/8"))
	for _, peer := range []string{"203.0.113.7", "127.0.0.1", "9.255.255.255", "11.0.0.1"} {
		if got := getWho(t, app, peer, 99, h); got != "http://"+peer+":99" {
			t.Errorf("peer %s: %s", peer, got)
		}
	}
	if got := getWho(t, app, "10.200.0.1", 99, h); got != "https://1.2.3.4:0" {
		t.Errorf("trusted peer: %s", got)
	}
}

// What the client sent in X-Forwarded-For is trusted only from the right: a client behind
// the proxy cannot put its own entry in front.
func TestProxyHeadersForgedChain(t *testing.T) {
	t.Parallel()
	app := proxyApp(middleware.ProxyHeadersTrustedHosts("127.0.0.1", "10.0.0.1"))
	// The real client 198.51.100.23 sent "X-Forwarded-For: 6.6.6.6"; the proxy 10.0.0.1 appended what it saw.
	h := map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.23, 10.0.0.1"}
	if got := getWho(t, app, "127.0.0.1", 1, h); got != "http://198.51.100.23:0" {
		t.Errorf("got %s", got)
	}
}

func TestProxyHeadersIPv6(t *testing.T) {
	t.Parallel()
	app := proxyApp(middleware.ProxyHeadersTrustedHosts("::1"))
	h := map[string]string{"X-Forwarded-For": "[2001:db8::1]:8080", "X-Forwarded-Proto": "https"}
	if got := getWho(t, app, "::1", 5, h); got != "https://[2001:db8::1]:8080" {
		t.Errorf("got %s", got)
	}
}

func TestProxyHeadersMalformed(t *testing.T) {
	t.Parallel()
	app := proxyApp(middleware.ProxyHeadersForwardedAllowIPs("127.0.0.1, 10.0.0.0/8"))
	tests := []struct {
		xff   string
		proto *string
		want  string
	}{
		{"", ptr(""), "http://127.0.0.1:123"},
		{"", nil, "http://127.0.0.1:123"},
		{"", ptr("asdf"), "http://127.0.0.1:123"},
		{" , ", ptr("https"), "https://127.0.0.1:123"},
		{", , ", ptr("https"), "https://127.0.0.1:123"},
		{" , 10.0.0.1", ptr("https"), "https://127.0.0.1:123"},
		{"9.9.9.9 , , , 10.0.0.1", ptr("https"), "https://127.0.0.1:123"},
		{", , 9.9.9.9", ptr("https"), "https://9.9.9.9:0"},
		{", , 9.9.9.9, , ", ptr("https"), "https://127.0.0.1:123"},
	}
	for _, tt := range tests {
		h := map[string]string{"X-Forwarded-For": tt.xff}
		if tt.proto != nil {
			h["X-Forwarded-Proto"] = *tt.proto
		}
		if got := getWho(t, app, "127.0.0.1", 123, h); got != tt.want {
			t.Errorf("xff %q proto %v: got %s, want %s", tt.xff, tt.proto, got, tt.want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// Repeated headers arrive as separate values: X-Forwarded-For is one list, the last X-Forwarded-Proto wins.
func TestProxyHeadersRepeatedHeaders(t *testing.T) {
	t.Parallel()
	app := proxyApp(middleware.ProxyHeadersTrustedHosts("127.0.0.1", "10.0.0.1"))
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Add("X-Forwarded-For", "1.2.3.4")
	r.Header.Add("X-Forwarded-For", "10.0.0.1")
	r.Header.Add("X-Forwarded-Proto", "http")
	r.Header.Add("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if got := strings.TrimSpace(w.Body.String()); got != `"https://1.2.3.4:0"` {
		t.Errorf("got %s", got)
	}
}

func TestProxyHeadersWebSocketScheme(t *testing.T) {
	t.Parallel()
	tr := []string{"*"}
	for proto, want := range map[string]string{"http": "ws", "https": "wss", "ws": "ws", "wss": "wss"} {
		var scheme string
		h := middleware.ProxyHeaders(middleware.ProxyHeadersTrustedHosts(tr...))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme = conninfo.RequestScheme(r, conninfo.Of(r), true)
		}))
		r := httptest.NewRequest("GET", "/ws", nil)
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("X-Forwarded-Proto", proto)
		h.ServeHTTP(httptest.NewRecorder(), r)
		if scheme != want {
			t.Errorf("X-Forwarded-Proto %q: scheme %q, want %q", proto, scheme, want)
		}
	}
}

// ProxyHeaders is outside TrustedHost and HTTPSRedirect (the last one added is the outermost):
// they see the scheme the proxy reported.
func TestProxyHeadersWithHTTPSRedirectAndTrustedHost(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	whoAmI(app)
	app.AddMiddleware(middleware.HTTPSRedirect())
	app.AddMiddleware(middleware.TrustedHost([]string{"example.com"}))
	app.AddMiddleware(middleware.ProxyHeaders())

	// Behind a TLS-terminating proxy: no redirect.
	c := fastapitest.New(t, app, fastapitest.BaseURL("http://example.com"), fastapitest.ClientAddr("127.0.0.1", 1), fastapitest.FollowRedirects(false))
	c.Get("/", fastapitest.Header("X-Forwarded-Proto", "https")).AssertStatus(200)
	// The proxy says http: the redirect.
	c.Get("/", fastapitest.Header("X-Forwarded-Proto", "http")).AssertStatus(307).AssertHeader("Location", "https://example.com/")
	// Not from a trusted peer: the header means nothing.
	c2 := fastapitest.New(t, app, fastapitest.BaseURL("http://example.com"), fastapitest.ClientAddr("203.0.113.4", 1), fastapitest.FollowRedirects(false))
	c2.Get("/", fastapitest.Header("X-Forwarded-Proto", "https")).AssertStatus(307)
	// A wss/ws value on an http request is the scheme that uvicorn sets too.
	c.Get("/", fastapitest.Header("X-Forwarded-Proto", "wss")).AssertStatus(200)
}

// Used outside an App, around a plain handler, on a request that carries no conninfo.
func TestProxyHeadersPlainHandler(t *testing.T) {
	t.Parallel()
	var gotScheme string
	var gotClient string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ci := conninfo.Of(r)
		gotScheme = conninfo.RequestScheme(r, ci, false)
		c := conninfo.RequestClient(r, ci)
		gotClient = c.Host + ":" + strconv.Itoa(c.Port)
	})
	h := middleware.ProxyHeaders()(next)

	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:4444"
	r.Header.Set("X-Forwarded-For", "9.9.9.9:77")
	r.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if gotScheme != "https" || gotClient != "9.9.9.9:77" {
		t.Errorf("got %s %s", gotScheme, gotClient)
	}
	if r.RemoteAddr != "127.0.0.1:4444" || r.URL.Scheme != "" {
		t.Errorf("the request that the caller holds changed: %s %q", r.RemoteAddr, r.URL.Scheme)
	}

	// With a conninfo of an outer layer: the override replaces its client and scheme, and keeps the rest.
	r = httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:4444"
	r.Header.Set("X-Forwarded-For", "9.9.9.9")
	outer := &conninfo.Info{RootPath: "/api"}
	h.ServeHTTP(httptest.NewRecorder(), conninfo.With(r, outer))
	if gotClient != "9.9.9.9:0" || outer.RootPath != "/api" {
		t.Errorf("got %s", gotClient)
	}

	// Nothing to do: the request is passed as it is, with no conninfo made.
	r = httptest.NewRequest("GET", "/", nil)
	var seen *http.Request
	middleware.ProxyHeaders()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = r })).ServeHTTP(httptest.NewRecorder(), r)
	if seen != r {
		t.Error("a request without proxy headers was copied")
	}
}

// Two layers: the outer one (the CDN) sets the client that the inner one (the load
// balancer) judges, as with chained uvicorn middleware.
func TestProxyHeadersNested(t *testing.T) {
	t.Parallel()
	var got string
	inner := middleware.ProxyHeaders(middleware.ProxyHeadersTrustedHosts("10.0.0.1"))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := conninfo.RequestClient(r, conninfo.Of(r))
		got = c.Host
	}))
	h := middleware.ProxyHeaders(middleware.ProxyHeadersTrustedHosts("127.0.0.1"))(inner)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
}

// The expectations of the golden file are what uvicorn's ProxyHeadersMiddleware did with the
// same scope (middleware/testdata/gen_proxyheaders_golden.py).
func TestProxyHeadersGolden(t *testing.T) {
	t.Parallel()
	f, err := os.Open("testdata/proxyheaders_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Scope []struct {
			Init       json.RawMessage `json:"init"`
			Type       string          `json:"type"`
			Client     *[2]any         `json:"client"`
			Headers    [][2]string     `json:"headers"`
			WantScheme string          `json:"want_scheme"`
			WantClient *[2]any         `json:"want_client"`
		} `json:"scope"`
	}
	if err := json.NewDecoder(zr).Decode(&g); err != nil {
		t.Fatal(err)
	}
	if len(g.Scope) < 10000 {
		t.Fatalf("only %d cases", len(g.Scope))
	}
	latin1 := func(s string) string {
		b := make([]byte, 0, len(s))
		for _, r := range s {
			b = append(b, byte(r))
		}
		return string(b)
	}
	built := map[string]fastapi.Middleware{}
	for i, c := range g.Scope {
		mw, ok := built[string(c.Init)]
		if !ok {
			var opt middleware.ProxyHeadersOption
			var list []string
			var text string
			if json.Unmarshal(c.Init, &list) == nil {
				opt = middleware.ProxyHeadersTrustedHosts(list...)
			} else if json.Unmarshal(c.Init, &text) == nil {
				opt = middleware.ProxyHeadersForwardedAllowIPs(text)
			} else {
				t.Fatalf("init %s", c.Init)
			}
			mw = middleware.ProxyHeaders(opt)
			built[string(c.Init)] = mw
		}
		ws := c.Type == "websocket"
		var scheme string
		var client [2]any
		h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ci := conninfo.Of(r)
			scheme = conninfo.RequestScheme(r, ci, ws)
			a := conninfo.RequestClient(r, ci)
			client = [2]any{a.Host, float64(a.Port)}
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = ""
		if c.Client != nil {
			r.RemoteAddr = fmt.Sprintf("%s:%d", c.Client[0], int(c.Client[1].(float64)))
			if strings.Contains(c.Client[0].(string), ":") {
				r.RemoteAddr = fmt.Sprintf("[%s]:%d", c.Client[0], int(c.Client[1].(float64)))
			}
		}
		if ws {
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Connection", "Upgrade")
		}
		for _, hv := range c.Headers {
			key := http.CanonicalHeaderKey(hv[0])
			r.Header[key] = append(r.Header[key], latin1(hv[1]))
		}
		h.ServeHTTP(httptest.NewRecorder(), r)

		wantHost, wantPort := "", float64(0)
		if c.WantClient != nil {
			wantHost, wantPort = latin1(c.WantClient[0].(string)), c.WantClient[1].(float64)
		}
		if scheme != c.WantScheme || client[0] != wantHost || client[1] != wantPort {
			t.Fatalf("case %d (%s, trusted %s, client %v, headers %q): got %s %v; uvicorn %s %q:%v",
				i, c.Type, c.Init, c.Client, c.Headers, scheme, client, c.WantScheme, wantHost, wantPort)
		}
	}
}

// Not parallel: testing.AllocsPerRun panics in a parallel test.
func TestProxyHeadersAllocs(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := middleware.ProxyHeaders()(next)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	if n := testing.AllocsPerRun(100, func() { h.ServeHTTP(w, r) }); n != 0 {
		t.Errorf("a request without proxy headers allocates %v times", n)
	}
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	r.Header.Set("X-Forwarded-Proto", "https")
	r = conninfo.With(r, &conninfo.Info{})
	if n := testing.AllocsPerRun(100, func() { h.ServeHTTP(w, r) }); n > 1 {
		t.Errorf("a request with proxy headers allocates %v times", n)
	}
	r2 := httptest.NewRequest("GET", "/", nil)
	r2.RemoteAddr = "203.0.113.4:1"
	r2.Header.Set("X-Forwarded-For", "1.2.3.4")
	if n := testing.AllocsPerRun(100, func() { h.ServeHTTP(w, r2) }); n != 0 {
		t.Errorf("a request from an untrusted peer allocates %v times", n)
	}
}

func TestProxyHeadersOptions(t *testing.T) {
	t.Parallel()
	// An empty text is one entry that matches no peer, like uvicorn's.
	app := proxyApp(middleware.ProxyHeadersForwardedAllowIPs(""))
	if got := getWho(t, app, "127.0.0.1", 1, map[string]string{"X-Forwarded-For": "1.2.3.4"}); got != "http://127.0.0.1:1" {
		t.Errorf("got %s", got)
	}
	// The last option wins.
	app = proxyApp(middleware.ProxyHeadersTrustedHosts("*"), middleware.ProxyHeadersTrustedHosts("10.0.0.1"))
	if got := getWho(t, app, "127.0.0.1", 1, map[string]string{"X-Forwarded-For": "1.2.3.4"}); got != "http://127.0.0.1:1" {
		t.Errorf("got %s", got)
	}
}
