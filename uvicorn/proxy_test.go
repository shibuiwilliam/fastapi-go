package uvicorn

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// What a handler inside the server sees of the connection: the scope that uvicorn's
// ProxyHeadersMiddleware and --root-path build (P8-09).
type scopeSeen struct {
	hasInfo  bool
	client   fastapi.Address
	scheme   string
	rootPath string
	path     string
	urlPath  string
	ws       bool
}

type scopeRecorder struct {
	mu   sync.Mutex
	seen []scopeSeen
}

func (s *scopeRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ci := conninfo.Of(r)
	ws := headerHasToken(r.Header["Upgrade"], "websocket")
	v := scopeSeen{
		hasInfo: ci != nil,
		client:  conninfo.RequestClient(r, ci),
		scheme:  conninfo.RequestScheme(r, ci, ws),
		urlPath: r.URL.Path,
		ws:      ws,
	}
	if ci != nil {
		v.rootPath, v.path = ci.RootPath, ci.Path
	}
	s.mu.Lock()
	s.seen = append(s.seen, v)
	s.mu.Unlock()
	fmt.Fprint(w, "ok")
}

func (s *scopeRecorder) last(t *testing.T) scopeSeen {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.seen) == 0 {
		t.Fatal("the handler was not called")
	}
	return s.seen[len(s.seen)-1]
}

func getWith(t *testing.T, url string, hdr map[string][]string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := noKeepAlive.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func stopRun(t *testing.T, r *running) {
	t.Helper()
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// uvicorn: tests/middleware/test_proxy_headers.py. A trusted peer (the default is
// 127.0.0.1 and ::1) sets the client and the scheme; the access log and the TRACE scope
// show the client that the headers gave, because ProxyHeadersMiddleware is outside the
// message logger and the access log reads scope["client"].
func TestProxyHeadersTrustedPeerSetsClientAndScheme(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{LogLevel: "trace"})
	getWith(t, r.url+"/x", map[string][]string{
		"X-Forwarded-For":   {"203.0.113.7:4000"},
		"X-Forwarded-Proto": {" https "},
	})
	access.waitFor(t, `INFO:     203.0.113.7:4000 - "GET /x HTTP/1.1" 200 OK`)
	r.logs.waitFor(t, "203.0.113.7:4000 - ASGI [1] Started scope=")
	r.logs.waitFor(t, "'client': ('203.0.113.7', 4000), 'scheme': 'https'")
	got := rec.last(t)
	if got.client != (fastapi.Address{Host: "203.0.113.7", Port: 4000}) || got.scheme != "https" {
		t.Errorf("handler saw %+v", got)
	}
	if got.rootPath != "" || got.path != "" {
		t.Errorf("no root path was given, but the handler saw %q and %q", got.rootPath, got.path)
	}
	stop(t, r)
}

func TestProxyHeadersWithoutAPortGivesPortZero(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{ForwardedAllowIPs: []string{"127.0.0.1", "10.0.0.0/8"}})
	// Read from the right: 10.1.2.3 is a trusted proxy, 198.51.100.1 is the client.
	getWith(t, r.url+"/", map[string][]string{"X-Forwarded-For": {"198.51.100.1, 10.1.2.3"}})
	access.waitFor(t, `INFO:     198.51.100.1:0 - "GET / HTTP/1.1" 200 OK`)
	if got := rec.last(t); got.client != (fastapi.Address{Host: "198.51.100.1"}) || got.scheme != "http" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

func TestProxyHeadersFromAnUntrustedPeerAreIgnored(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{ForwardedAllowIPs: []string{"10.9.9.9"}})
	getWith(t, r.url+"/", map[string][]string{
		"X-Forwarded-For": {"203.0.113.7"}, "X-Forwarded-Proto": {"https"},
	})
	access.waitFor(t, `INFO:     127.0.0.1:`)
	if strings.Contains(access.String(), "203.0.113.7") {
		t.Errorf("an untrusted peer chose its address: %s", access.String())
	}
	got := rec.last(t)
	if got.client.Host != "127.0.0.1" || got.scheme != "http" || got.hasInfo {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

func TestProxyHeadersOffIgnoresTheHeadersEvenForEveryone(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{NoProxyHeaders: true, ForwardedAllowIPs: []string{"*"}})
	getWith(t, r.url+"/", map[string][]string{
		"X-Forwarded-For": {"203.0.113.7"}, "X-Forwarded-Proto": {"https"},
	})
	access.waitFor(t, `INFO:     127.0.0.1:`)
	if got := rec.last(t); got.client.Host != "127.0.0.1" || got.scheme != "http" || got.hasInfo {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

func TestProxyHeadersStarTrustsEveryPeer(t *testing.T) {
	rec := &scopeRecorder{}
	r, _ := runWithAccessLog(t, rec, Config{ForwardedAllowIPs: []string{"*"}})
	getWith(t, r.url+"/", map[string][]string{"X-Forwarded-For": {"203.0.113.7, 10.0.0.1"}})
	// Everything is trusted: the first entry is the client.
	if got := rec.last(t); got.client.Host != "203.0.113.7" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

// A WebSocket handshake takes the ws form of http and https (ProxyHeadersMiddleware:
// scope["scheme"] = x_forwarded_proto.replace("http", "ws")).
func TestProxyHeadersGiveAWebSocketHandshakeTheWSScheme(t *testing.T) {
	rec := &scopeRecorder{}
	r, _ := runWithAccessLog(t, rec, Config{})
	getWith(t, r.url+"/ws", map[string][]string{
		"Upgrade": {"websocket"}, "Connection": {"Upgrade"}, "X-Forwarded-Proto": {"https"},
	})
	if got := rec.last(t); !got.ws || got.scheme != "wss" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

// --root-path: uvicorn puts root_path in front of the path (scope["path"] =
// root_path + path, scope["raw_path"] likewise), which Starlette strips again to route.
// The access log shows the raw path with the root path.
func TestRootPathIsPutInFrontOfThePath(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{RootPath: "/api/v1", LogLevel: "trace"})
	getWith(t, r.url+"/app%20x?q=1", nil)
	access.waitFor(t, `INFO:     127.0.0.1:`)
	access.waitFor(t, `"GET /api/v1/app%20x?q=1 HTTP/1.1" 200 OK`)
	r.logs.waitFor(t, "'root_path': '/api/v1', 'path': '/api/v1/app x', 'raw_path': b'/api/v1/app%20x'")
	got := rec.last(t)
	if got.rootPath != "/api/v1" || got.path != "/api/v1/app x" || got.urlPath != "/app x" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

func TestRootPathAndProxyHeadersTogether(t *testing.T) {
	rec := &scopeRecorder{}
	r, access := runWithAccessLog(t, rec, Config{RootPath: "/api/v1"})
	getWith(t, r.url+"/app", map[string][]string{"X-Forwarded-For": {"203.0.113.7:99"}, "X-Forwarded-Proto": {"https"}})
	access.waitFor(t, `INFO:     203.0.113.7:99 - "GET /api/v1/app HTTP/1.1" 200 OK`)
	got := rec.last(t)
	if got.rootPath != "/api/v1" || got.client.Host != "203.0.113.7" || got.scheme != "https" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

// With nothing to override, a request is not copied and carries no scope info: the
// fast path costs nothing.
func TestNoScopeInfoWhenThereIsNothingToOverride(t *testing.T) {
	rec := &scopeRecorder{}
	r, _ := runWithAccessLog(t, rec, Config{})
	getWith(t, r.url+"/", nil)
	getWith(t, r.url+"/", map[string][]string{"X-Forwarded-For": {""}}) // empty: no client
	if got := rec.last(t); got.hasInfo || got.client.Host != "127.0.0.1" {
		t.Errorf("handler saw %+v", got)
	}
	stop(t, r)
}

// The text of --forwarded-allow-ips is split at commas and trimmed; only the exact
// text "*" trusts everyone (uvicorn: forwarded_allow_ips in ("*", ["*"])), so " * "
// trusts nobody rather than everybody: the trimmed list ["*"] must not be mistaken for it.
func TestTrustedPeersFollowTheTextOfTheOption(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		cfg  Config
		peer string
		want bool
	}{
		{"default", nil, Config{}, "127.0.0.1", true},
		{"default v6", nil, Config{}, "::1", true},
		{"default other", nil, Config{}, "10.0.0.1", false},
		{"env star", map[string]string{"FORWARDED_ALLOW_IPS": "*"}, Config{}, "10.0.0.1", true},
		{"env padded star is a literal", map[string]string{"FORWARDED_ALLOW_IPS": " * "}, Config{}, "10.0.0.1", false},
		{"env list", map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.0/8, 192.168.0.1"}, Config{}, "10.1.1.1", true},
		{"env list literal star", map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.1,*"}, Config{}, "10.9.9.9", false},
		{"list star", nil, Config{ForwardedAllowIPs: []string{"*"}}, "10.0.0.1", true},
		{"list entries are not split", nil, Config{ForwardedAllowIPs: []string{"10.0.0.1,10.0.0.2"}}, "10.0.0.1", false},
		{"empty text trusts nothing", map[string]string{"FORWARDED_ALLOW_IPS": ""}, Config{}, "127.0.0.1", false},
		{"scope id", map[string]string{"FORWARDED_ALLOW_IPS": "fe80::/10"}, Config{}, "fe80::1%eth0", true},
		{"no peer", nil, Config{}, "", false},
		{"no peer, everyone", nil, Config{ForwardedAllowIPs: []string{"*"}}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _, _, err := tt.cfg.prepare(mapEnv(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.trustedPeers().Contains(tt.peer); got != tt.want {
				t.Errorf("Contains(%q) = %v, want %v (ips %q)", tt.peer, got, tt.want, c.ForwardedAllowIPs)
			}
		})
	}
}

func TestPeerHost(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"127.0.0.1:5000":      "127.0.0.1",
		"[::1]:5000":          "::1",
		"[fe80::1%eth0]:5000": "fe80::1%eth0",
		"":                    "", // a UNIX socket has no address
		"@":                   "",
		"/run/app.sock":       "",
	}
	for in, want := range tests {
		if got := peerHost(in); got != want {
			t.Errorf("peerHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// With --ws none the upgrade is declined, so the request is HTTP and its scheme is the one
// X-Forwarded-Proto says, not the ws form.
func TestProxyHeadersWithWSNoneKeepTheHTTPScheme(t *testing.T) {
	rec := &scopeRecorder{}
	r, _ := runWithAccessLog(t, rec, Config{WS: "none"})
	getWith(t, r.url+"/ws", map[string][]string{
		"Upgrade": {"websocket"}, "Connection": {"Upgrade"}, "X-Forwarded-Proto": {"https"},
	})
	if got := rec.last(t); got.ws || got.scheme != "https" {
		t.Errorf("handler saw %+v, want an HTTP request with scheme https", got)
	}
	stopRun(t, r)
}
