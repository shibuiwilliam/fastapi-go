package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"iter"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// Expected values are taken from Starlette's tests/test_requests.py.

func newTestRequest(method, target, body string) *Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	return NewRequest(r)
}

func TestRequestAbsoluteURL(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/123?a=abc", "")
	if got := r.AbsoluteURL().String(); got != "http://testserver/123?a=abc" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	r = newTestRequest("GET", "https://example.org:123/", "")
	r.TLS = &tls.ConnectionState{}
	if got := r.AbsoluteURL().String(); got != "https://example.org:123/" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	// The path is the decoded one (scope["path"]) with ?, # and \ escaped.
	r = newTestRequest("GET", "http://testserver/a%3Fb%23c%5Cd?x=1", "")
	if got := r.AbsoluteURL().String(); got != "http://testserver/a%3Fb%23c%5Cd?x=1" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	// It is cached.
	first := r.AbsoluteURL()
	if second := r.AbsoluteURL(); first != second {
		t.Error("AbsoluteURL not stable")
	}
}

func TestRequestAbsoluteURLInvalidHostFallsBackToServer(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/admin", "")
	r.Host = "foo/bar"
	ctx := context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8000}))
	r = NewRequest(r.WithContext(ctx))
	if got := r.AbsoluteURL().String(); got != "http://10.0.0.1:8000/admin" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	// IPv6 server, default port omitted.
	ctx = context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.ParseIP("::1"), Port: 80}))
	r = NewRequest(r.WithContext(ctx))
	if got := r.AbsoluteURL().String(); got != "http://[::1]/admin" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	// Unix socket server: relative URL.
	ctx = context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.UnixAddr{Name: "/run/app.sock", Net: "unix"}))
	r = NewRequest(r.WithContext(ctx))
	if got := r.AbsoluteURL().String(); got != "/admin" {
		t.Errorf("AbsoluteURL = %q", got)
	}
}

// *Request is always http/https; only a WebSocket uses ws/wss, and it does not
// guess from the Upgrade header.
func TestRequestSchemeIgnoresUpgrade(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/ws", "")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	if got := r.AbsoluteURL().String(); got != "http://testserver/ws" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	hr := r.Request
	if got := conninfo.AbsoluteURL(hr, nil, true).String(); got != "ws://testserver/ws" {
		t.Errorf("websocket URL = %q", got)
	}
	hr.TLS = &tls.ConnectionState{}
	if got := conninfo.AbsoluteURL(hr, nil, true).String(); got != "wss://testserver/ws" {
		t.Errorf("websocket TLS URL = %q", got)
	}
}

// A router that strips a mount prefix from r.URL.Path must not change the URL:
// conninfo.Info.path holds the original scope["path"].
func TestRequestAbsoluteURLOriginalPath(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/sub/items?a=1", "")
	r.URL.Path = "/items" // stripped by a mount
	r = r.withConn(&conninfo.Info{Path: "/sub/items"})
	if got := r.AbsoluteURL().String(); got != "http://testserver/sub/items?a=1" {
		t.Errorf("AbsoluteURL = %q", got)
	}
}

func TestRequestBaseURL(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/items/1?a=b", "")
	if got := r.BaseURL().String(); got != "http://testserver/" {
		t.Errorf("BaseURL = %q", got)
	}
	// With a root path the base URL ends with it (and "/"), no query.
	r = newTestRequest("GET", "http://testserver/api/v1/items/1?a=b", "")
	r = r.withConn(&conninfo.Info{RootPath: "/api/v1"})
	if got := r.BaseURL().String(); got != "http://testserver/api/v1/" {
		t.Errorf("BaseURL = %q", got)
	}
	// Inside a mount the base URL still uses the top level app root path.
	r = newTestRequest("GET", "http://testserver/root/mnt/items", "")
	r = r.withConn(&conninfo.Info{RootPath: "/root/mnt", AppRootPath: "/root"})
	if got := r.BaseURL().String(); got != "http://testserver/root/" {
		t.Errorf("BaseURL = %q", got)
	}
}

func TestRequestURLFor(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://testserver/home", "")
	if _, err := r.URLFor("homepage", nil); err == nil || !strings.Contains(err.Error(), "url_for") {
		t.Errorf("URLFor outside an app = %v", err)
	}
	r = r.withConn(&conninfo.Info{
		RootPath: "/root",
		URLPathFor: func(name string, params map[string]string) (datastructures.URLPath, error) {
			if name != "item" {
				return datastructures.URLPath{}, errors.New("no route")
			}
			return datastructures.URLPath{Path: "/items/" + params["id"], Protocol: "http"}, nil
		},
	})
	u, err := r.URLFor("item", map[string]string{"id": "7"})
	if err != nil {
		t.Fatal(err)
	}
	if u.String() != "http://testserver/root/items/7" {
		t.Errorf("URLFor = %q", u)
	}
	if _, err := r.URLFor("nope", nil); err == nil {
		t.Error("unknown route must fail")
	}
}

func TestRequestQueryParams(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/?a=123&b=456&a=789&c", "")
	q := r.QueryParams()
	if v, _ := q.Get("a"); v != "789" {
		t.Errorf("Get(a) = %q, want the last value", v)
	}
	if v, ok := q.Get("c"); !ok || v != "" {
		t.Errorf("Get(c) = %q, %v", v, ok)
	}
	if got := r.QueryParams().URLValues(); !reflect.DeepEqual(got, url.Values{"a": {"123", "789"}, "b": {"456"}, "c": {""}}) {
		t.Errorf("QueryParams = %v", got)
	}
	// Starlette is lenient where net/url is not: ";" and bad escapes.
	r = newTestRequest("GET", "/?a=1;b=2&c=%zz&d=%E9", "")
	q = r.QueryParams()
	if v, _ := q.Get("a"); v != "1;b=2" {
		t.Errorf("a = %q", v)
	}
	if v, _ := q.Get("c"); v != "%zz" {
		t.Errorf("c = %q", v)
	}
	if v, _ := q.Get("d"); v != "�" {
		t.Errorf("d = %q", v)
	}
}

func TestRequestHeaders(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://example.org/", "")
	r.Header.Set("User-Agent", "testclient")
	r.Header.Add("Accept", "*/*")
	h := r.Headers()
	if v, _ := h.Get("host"); v != "example.org" {
		t.Errorf("host = %q (Host is part of the headers as in ASGI)", v)
	}
	if v, _ := h.Get("USER-AGENT"); v != "testclient" {
		t.Errorf("user-agent = %q", v)
	}
	if v, _ := h.Get("accept"); v != "*/*" {
		t.Errorf("accept = %q", v)
	}
	// Chunked bodies: Go moves Transfer-Encoding out of the header map.
	r = newTestRequest("POST", "/", "")
	r.TransferEncoding = []string{"chunked"}
	if v, ok := r.Headers().Get("transfer-encoding"); !ok || v != "chunked" {
		t.Errorf("transfer-encoding = %q, %v", v, ok)
	}
}

func TestRequestClient(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/", "")
	r.RemoteAddr = "client:42"
	if got := r.Client(); got != (datastructures.Address{Host: "client", Port: 42}) {
		t.Errorf("Client = %+v", got)
	}
	r = newTestRequest("GET", "/", "")
	r.RemoteAddr = "[::1]:8080"
	if got := r.Client(); got != (datastructures.Address{Host: "::1", Port: 8080}) {
		t.Errorf("Client = %+v", got)
	}
	r = newTestRequest("GET", "/", "")
	r.RemoteAddr = ""
	if got := r.Client(); got != (datastructures.Address{}) {
		t.Errorf("Client = %+v, want the zero Address", got)
	}
	// A proxy-headers middleware overrides the client (uvicorn: scope["client"]).
	r = newTestRequest("GET", "/", "")
	r = r.withConn(&conninfo.Info{Client: &datastructures.Address{Host: "203.0.113.9", Port: 0}})
	if got := r.Client(); got != (datastructures.Address{Host: "203.0.113.9", Port: 0}) {
		t.Errorf("Client = %+v", got)
	}
}

func TestRequestBodyBytes(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/", "")
	if b, err := r.BodyBytes(); err != nil || len(b) != 0 {
		t.Errorf("empty body = %q, %v", b, err)
	}
	r = newTestRequest("POST", "/", `{"a":"123"}`)
	b, err := r.BodyBytes()
	if err != nil || string(b) != `{"a":"123"}` {
		t.Fatalf("BodyBytes = %q, %v", b, err)
	}
	// Cached: a second call returns the same bytes.
	b2, err := r.BodyBytes()
	if err != nil || !bytes.Equal(b, b2) {
		t.Errorf("second BodyBytes = %q, %v", b2, err)
	}
	// The http.Request body can still be read by net/http style consumers.
	again, err := io.ReadAll(r.Body)
	if err != nil || string(again) != `{"a":"123"}` {
		t.Errorf("r.Body after BodyBytes = %q, %v", again, err)
	}
	// ... even through another wrapper of the same request.
	r2 := NewRequest(r.Request)
	r.Body = io.NopCloser(strings.NewReader("zzz")) // a middleware replaced it
	if b3, _ := r2.BodyBytes(); string(b3) != "zzz" {
		t.Errorf("fresh wrapper must read the current Body, got %q", b3)
	}
}

func TestRequestBodyBytesLarge(t *testing.T) {
	t.Parallel()
	want := strings.Repeat("0123456789abcdef", 1<<14) // 256 KiB, several chunks
	r := newTestRequest("POST", "/", want)
	b, err := r.BodyBytes()
	if err != nil || string(b) != want {
		t.Fatalf("BodyBytes len=%d err=%v", len(b), err)
	}
}

func TestRequestStream(t *testing.T) {
	t.Parallel()
	want := strings.Repeat("0123456789abcdef", 1<<13)
	r := newTestRequest("POST", "/", want)
	var got []byte
	chunks := 0
	for chunk, err := range r.Stream() {
		if err != nil {
			t.Fatal(err)
		}
		if len(chunk) == 0 {
			t.Error("Stream must not yield empty chunks")
		}
		got = append(got, chunk...)
		chunks++
	}
	if string(got) != want {
		t.Errorf("stream = %d bytes, want %d", len(got), len(want))
	}
	if chunks < 2 {
		t.Errorf("a 128 KiB body arrived in %d chunk(s)", chunks)
	}
	// GET without a body yields nothing.
	r = newTestRequest("GET", "/", "")
	for range r.Stream() {
		t.Error("empty body must not yield")
	}
}

func TestRequestBodyThenStream(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "abc")
	body, err := r.BodyBytes()
	if err != nil || string(body) != "abc" {
		t.Fatal(string(body), err)
	}
	var chunks []byte
	for c, err := range r.Stream() {
		if err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, c...)
	}
	if string(chunks) != "abc" {
		t.Errorf("stream after body = %q", chunks)
	}
}

func TestRequestStreamThenBody(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "abc")
	var chunks []byte
	for c, err := range r.Stream() {
		if err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, c...)
	}
	if string(chunks) != "abc" {
		t.Fatalf("stream = %q", chunks)
	}
	if _, err := r.BodyBytes(); !errors.Is(err, ErrStreamConsumed) {
		t.Errorf("BodyBytes after Stream = %v, want ErrStreamConsumed", err)
	}
	var sawErr error
	for _, err := range r.Stream() {
		sawErr = err
	}
	if !errors.Is(sawErr, ErrStreamConsumed) {
		t.Errorf("second Stream = %v, want ErrStreamConsumed", sawErr)
	}
}

// Two concurrent streams share the underlying reader (test_request_stream_called_twice).
func TestRequestStreamCalledTwice(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "123")
	r.Body = io.NopCloser(&chunkReader{chunks: []string{"1", "2", "3"}})
	next1, stop1 := iter.Pull2(r.Stream())
	defer stop1()
	next2, stop2 := iter.Pull2(r.Stream())
	defer stop2()
	if c, _, ok := next1(); !ok || string(c) != "1" {
		t.Errorf("s1 = %q", c)
	}
	if c, _, ok := next2(); !ok || string(c) != "2" {
		t.Errorf("s2 = %q", c)
	}
	if c, _, ok := next1(); !ok || string(c) != "3" {
		t.Errorf("s1 = %q", c)
	}
	// The body is consumed: both streams finish without waiting for more.
	if _, _, ok := next1(); ok {
		t.Error("s1 must be exhausted")
	}
	if _, _, ok := next2(); ok {
		t.Error("s2 must be exhausted")
	}
}

type chunkReader struct {
	chunks []string
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(c.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[0])
	c.chunks = c.chunks[1:]
	return n, nil
}

func TestRequestJSON(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", `{"a":"123","n":[1,2.5,null]}`)
	var v any
	if err := r.JSON(&v); err != nil {
		t.Fatal(err)
	}
	m, ok := v.(map[string]any)
	if !ok || m["a"] != "123" {
		t.Errorf("JSON = %#v", v)
	}
	var typed struct {
		A string `json:"a"`
	}
	if err := r.JSON(&typed); err != nil || typed.A != "123" {
		t.Errorf("typed JSON = %+v, %v", typed, err)
	}
	// Python json.loads semantics through jsonx.Parse: integers are int64 and
	// NaN is rejected (decision D-027 D3).
	r = newTestRequest("POST", "/", `{"x": 1}`)
	if err := r.JSON(&v); err != nil || v.(map[string]any)["x"] != int64(1) {
		t.Errorf("int: %#v, %v", v, err)
	}
	r = newTestRequest("POST", "/", `{"x": NaN}`)
	if err := r.JSON(&v); err == nil {
		t.Error("NaN must be rejected")
	}
	r = newTestRequest("POST", "/", ``)
	if err := r.JSON(&v); err == nil {
		t.Error("an empty body is not JSON")
	}
	r = newTestRequest("POST", "/", `{"a":`)
	if err := r.JSON(&v); err == nil {
		t.Error("truncated JSON must fail")
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestRequestClientDisconnect(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "")
	r.Body = io.NopCloser(errReader{io.ErrUnexpectedEOF})
	if _, err := r.BodyBytes(); !errors.Is(err, responses.ErrClientDisconnect) {
		t.Errorf("BodyBytes = %v, want ErrClientDisconnect", err)
	}
	if !r.IsDisconnected() {
		t.Error("IsDisconnected must be true after a disconnect while reading")
	}

	ctx, cancel := context.WithCancel(context.Background())
	r = newTestRequest("POST", "/", "")
	r = NewRequest(r.WithContext(ctx))
	r.Body = io.NopCloser(errReader{context.Canceled})
	cancel()
	var got error
	for _, err := range r.Stream() {
		got = err
	}
	if !errors.Is(got, responses.ErrClientDisconnect) {
		t.Errorf("Stream = %v, want ErrClientDisconnect", got)
	}

	// Other read errors (for example the body limit) are passed through.
	r = newTestRequest("POST", "/", "")
	limit := &http.MaxBytesError{Limit: 3}
	r.Body = io.NopCloser(errReader{limit})
	_, err := r.BodyBytes()
	var mbe *http.MaxBytesError
	if !errors.As(err, &mbe) || errors.Is(err, responses.ErrClientDisconnect) {
		t.Errorf("BodyBytes = %v, want the *http.MaxBytesError", err)
	}
}

func TestRequestIsDisconnected(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := newTestRequest("POST", "/", "foo")
	r = NewRequest(r.WithContext(ctx))
	if r.IsDisconnected() {
		t.Error("connected request reported as disconnected")
	}
	cancel()
	if !r.IsDisconnected() {
		t.Error("cancelled context must report a disconnect")
	}
}

func TestRequestState(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/", "")
	st := r.State()
	if st == nil {
		t.Fatal("State must not be nil")
	}
	st["x"] = 1
	if r.State()["x"] != 1 {
		t.Error("State must be stable within a request")
	}
	// A server-provided state is a shallow copy of the lifespan state.
	r = newTestRequest("GET", "/", "")
	life := datastructures.State{"db": "pool"}
	r = r.withConn(&conninfo.Info{State: life.Clone()})
	r.State()["new"] = "v"
	if _, ok := life["new"]; ok {
		t.Error("request state leaked into the lifespan state")
	}
	if r.State()["db"] != "pool" {
		t.Error("lifespan state not visible")
	}
	// Different wrappers of the same http.Request share the state.
	if NewRequest(r.Request).State()["new"] != "v" {
		t.Error("state not shared between wrappers")
	}
}

func TestRequestPathParamsAndApp(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/items/5", "")
	if pp := r.PathParams(); pp == nil || len(pp) != 0 {
		t.Errorf("PathParams = %v, want an empty map", pp)
	}
	if r.App() != nil {
		t.Error("App without a server must be nil")
	}
	app := &App{}
	r = r.withConn(&conninfo.Info{App: app, PathParams: map[string]string{"id": "5"}})
	if r.PathParams()["id"] != "5" || r.App() != app {
		t.Errorf("PathParams = %v, App = %v", r.PathParams(), r.App())
	}
}

func TestRequestCookieMap(t *testing.T) {
	t.Parallel()
	tough := "provider-oauth-nonce=validAsciiblabla; " +
		`okta-oauth-redirect-params={"responseType":"code","state":"somestate",` +
		`"nonce":"somenonce","scopes":["openid","profile","email","phone"],` +
		`"urls":{"issuer":"https://subdomain.okta.com/oauth2/authServer",` +
		`"authorizeUrl":"https://subdomain.okta.com/oauth2/authServer/v1/authorize",` +
		`"userinfoUrl":"https://subdomain.okta.com/oauth2/authServer/v1/userinfo"}}; ` +
		"importantCookie=importantValue; sessionCookie=importantSessionValue"
	r := newTestRequest("GET", "/", "")
	r.Header.Set("Cookie", tough)
	c := r.CookieMap()
	if len(c) != 4 {
		t.Errorf("got %d cookies: %v", len(c), c)
	}
	for _, k := range []string{"importantCookie", "okta-oauth-redirect-params", "provider-oauth-nonce", "sessionCookie"} {
		if _, ok := c[k]; !ok {
			t.Errorf("missing %q", k)
		}
	}
}

func TestRequestCookieMapEdgeCases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, header string
		want         map[string]string
	}{
		{"simple", "chips=ahoy; vienna=finger", map[string]string{"chips": "ahoy", "vienna": "finger"}},
		{"semicolons inside quotes are delimiters", `keebler="E=mc2; L=\"Loves\"; fudge=\012;"`,
			map[string]string{"keebler": `"E=mc2`, "L": `\"Loves\"`, "fudge": `\012`, "": `"`}},
		{"equals in value", "keebler=E=mc2", map[string]string{"keebler": "E=mc2"}},
		{"colon in name", "key:term=value:term", map[string]string{"key:term": "value:term"}},
		{"brackets", "a=b; c=[; d=r; f=h", map[string]string{"a": "b", "c": "[", "d": "r", "f": "h"}},
		{"attribute-like", "a=b; Domain=example.com", map[string]string{"a": "b", "Domain": "example.com"}},
		{"last wins", "a=b; h=i; a=c", map[string]string{"a": "c", "h": "i"}},
		{"unnamed", "abc=def; unnamed; django_language=en", map[string]string{"": "unnamed", "abc": "def", "django_language": "en"}},
		{"quote is an unnamed value", `a=b; "; c=d`, map[string]string{"a": "b", "": `"`, "c": "d"}},
		{"spaces", "a b c=d e = f; gh=i", map[string]string{"a b c": "d e = f", "gh": "i"}},
		{"forbidden characters", `a   b,c<>@:/[]?{}=d  "  =e,f g`, map[string]string{"a   b,c<>@:/[]?{}": `d  "  =e,f g`}},
		{"whitespace", "  =  b  ;  ;  =  ;   c  =  ;  ", map[string]string{"": "b", "c": ""}},
		{"quoted", `a="hello world"`, map[string]string{"a": "hello world"}},
		{"octal escape", `a="\101\102"`, map[string]string{"a": "AB"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newTestRequest("GET", "/", "")
			r.Header.Set("Cookie", tt.header)
			if got := r.CookieMap(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("CookieMap(%q) = %q, want %q", tt.header, got, tt.want)
			}
		})
	}
}

func TestRequestMultipleCookieHeaders(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "/", "")
	r.Header["Cookie"] = []string{"a=abc", "b=def", "c=ghi"}
	want := map[string]string{"a": "abc", "b": "def", "c": "ghi"}
	if got := r.CookieMap(); !reflect.DeepEqual(got, want) {
		t.Errorf("CookieMap = %v", got)
	}
}

func TestRequestFormURLEncoded(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "abc=123+%40&abc=x&flag&e=%E2%82%AC")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form, err := r.FormData()
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := form.Value("abc"); v != "x" {
		t.Errorf("abc = %q (last)", v)
	}
	if got := form.Values("abc"); !reflect.DeepEqual(got, []string{"123 @", "x"}) {
		t.Errorf("abc values = %q", got)
	}
	if v, ok := form.Value("flag"); !ok || v != "" {
		t.Errorf("flag = %q, %v", v, ok)
	}
	if v, _ := form.Value("e"); v != "€" {
		t.Errorf("e = %q", v)
	}
	// Cached: the same *FormData comes back.
	form2, _ := r.FormData()
	if form2 != form {
		t.Error("FormData must be cached")
	}
	if err := r.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestRequestFormOtherContentType(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", `{"a":1}`)
	r.Header.Set("Content-Type", "application/json")
	form, err := r.FormData()
	if err != nil || form.Len() != 0 {
		t.Errorf("FormData = %v, %v; want an empty form", form, err)
	}
	r = newTestRequest("GET", "/", "")
	form, err = r.FormData()
	if err != nil || form.Len() != 0 {
		t.Errorf("FormData = %v, %v; want an empty form", form, err)
	}
	// Content-Type parameters are ignored.
	r = newTestRequest("POST", "/", "a=1")
	r.Header.Set("Content-Type", "Application/X-WWW-Form-Urlencoded; charset=utf-8")
	if form, err := r.FormData(); err != nil || form.Len() != 1 {
		t.Errorf("FormData = %v, %v", form, err)
	}
}

func TestRequestFormLimits(t *testing.T) {
	t.Parallel()
	mk := func(body string, li conninfo.FormLimits) (*datastructures.FormData, error) {
		r := newTestRequest("POST", "/", body)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r = r.withConn(&conninfo.Info{FormLimits: li})
		return r.FormData()
	}
	_, err := mk("a=1&b=2&c=3", conninfo.FormLimits{MaxFields: 2, MaxFiles: 1000, MaxPartSize: 1 << 20})
	var he *exceptions.HTTPException
	if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != "Too many fields. Maximum number of fields is 2." {
		t.Errorf("max_fields: %#v", err)
	}
	_, err = mk("a=1&b=2", conninfo.FormLimits{MaxFields: 2, MaxFiles: 1000, MaxPartSize: 1 << 20})
	if err != nil {
		t.Errorf("exactly max_fields must pass: %v", err)
	}
	_, err = mk("a="+strings.Repeat("x", 2048), conninfo.FormLimits{MaxFields: 1000, MaxFiles: 1000, MaxPartSize: 1024})
	if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != "Field exceeded maximum size of 1KB." {
		t.Errorf("max_part_size: %#v", err)
	}
	// The limit applies to name + value together, and also to a name alone.
	_, err = mk(strings.Repeat("n", 2048)+"=1", conninfo.FormLimits{MaxFields: 1000, MaxFiles: 1000, MaxPartSize: 1024})
	if !errors.As(err, &he) || he.Detail != "Field exceeded maximum size of 1KB." {
		t.Errorf("long name: %#v", err)
	}
}

func TestRequestFormMultipartNotYet(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "--b--\r\n")
	r.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	if _, err := r.FormData(); !errors.Is(err, ErrMultipartNotImplemented) {
		t.Errorf("FormData = %v, want ErrMultipartNotImplemented", err)
	}
}

func TestRequestChunkedOverHTTP(t *testing.T) {
	t.Parallel()
	type seen struct {
		body, url string
		client    datastructures.Address
	}
	done := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		r := NewRequest(hr)
		b, err := r.BodyBytes()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		done <- seen{string(b), r.AbsoluteURL().String(), r.Client()}
	}))
	defer srv.Close()
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte("1234"))
		pw.Write([]byte("5678"))
		pw.Close()
	}()
	req, _ := http.NewRequest("POST", srv.URL+"/chunked?x=1", pr)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	got := <-done
	if got.body != "12345678" {
		t.Errorf("body = %q", got.body)
	}
	if got.client.Host != "127.0.0.1" || got.client.Port == 0 {
		t.Errorf("client = %+v", got.client)
	}
	if want := srv.URL + "/chunked?x=1"; got.url != want {
		t.Errorf("AbsoluteURL = %q, want %q", got.url, want)
	}
}

// *Request satisfies the whole HTTPConnection interface, so security schemes
// and other code taking a connection need no helper functions.
func TestHTTPConnectionAccessors(t *testing.T) {
	t.Parallel()
	r := newTestRequest("GET", "http://example.org/p?a=1&a=2", "")
	r.Header.Set("Cookie", "k=v")
	var c HTTPConnection = r
	if v, _ := c.Headers().Get("host"); v != "example.org" {
		t.Errorf("Headers host = %q", v)
	}
	if c.CookieMap()["k"] != "v" {
		t.Errorf("CookieMap = %v", c.CookieMap())
	}
	if v, _ := c.QueryParams().Get("a"); v != "2" {
		t.Errorf("QueryParams a = %q, want the last value", v)
	}
	if got := c.AbsoluteURL().String(); got != "http://example.org/p?a=1&a=2" {
		t.Errorf("AbsoluteURL = %q", got)
	}
	if got := c.BaseURL().String(); got != "http://example.org/" {
		t.Errorf("BaseURL = %q", got)
	}
	if len(c.PathParams()) != 0 || c.HTTPRequest() != r.Request {
		t.Error("PathParams / HTTPRequest")
	}
}

func TestRequestDisconnectClassification(t *testing.T) {
	t.Parallel()
	read := func(err error, ctx context.Context) error {
		r := newTestRequest("POST", "/", "")
		r = NewRequest(r.WithContext(ctx))
		r.Body = io.NopCloser(errReader{err})
		_, e := r.BodyBytes()
		return e
	}
	bg := context.Background()
	if err := read(context.DeadlineExceeded, bg); errors.Is(err, responses.ErrClientDisconnect) {
		t.Error("a server deadline is not a client disconnect")
	}
	if err := read(os.ErrDeadlineExceeded, bg); errors.Is(err, responses.ErrClientDisconnect) {
		t.Error("a read deadline is not a client disconnect")
	}
	if err := read(&net.OpError{Op: "read", Err: timeoutErr{}}, bg); errors.Is(err, responses.ErrClientDisconnect) {
		t.Error("a network timeout is not a client disconnect")
	}
	// A cancelled context with a generic read error is a disconnect ...
	cctx, cancel := context.WithCancel(bg)
	cancel()
	if err := read(errors.New("connection reset"), cctx); !errors.Is(err, responses.ErrClientDisconnect) {
		t.Errorf("cancelled context + read error = %v", err)
	}
	// ... but an expired deadline context is not.
	dctx, dcancel := context.WithTimeout(bg, 0)
	defer dcancel()
	if err := read(errors.New("boom"), dctx); errors.Is(err, responses.ErrClientDisconnect) {
		t.Error("an expired deadline context is not a client disconnect")
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// IsDisconnected may be called from another goroutine while the handler's body
// read fails (run with -race).
func TestRequestIsDisconnectedConcurrent(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "")
	r.Body = io.NopCloser(errReader{io.ErrUnexpectedEOF})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = r.IsDisconnected()
			}
		}
	}()
	for _, err := range r.Stream() {
		if !errors.Is(err, responses.ErrClientDisconnect) {
			t.Errorf("Stream = %v", err)
		}
	}
	close(stop)
	<-done
	if !r.IsDisconnected() {
		t.Error("IsDisconnected must be true after the failed read")
	}
}

// A reader that keeps returning (0, nil) must not hang BodyBytes or Stream.
type zeroReader struct{}

func (zeroReader) Read([]byte) (int, error) { return 0, nil }

func TestRequestNoProgressReader(t *testing.T) {
	t.Parallel()
	r := newTestRequest("POST", "/", "")
	r.Body = io.NopCloser(zeroReader{})
	if _, err := r.BodyBytes(); !errors.Is(err, io.ErrNoProgress) {
		t.Errorf("BodyBytes = %v, want io.ErrNoProgress", err)
	}
	r = newTestRequest("POST", "/", "")
	r.Body = io.NopCloser(zeroReader{})
	var got error
	for _, err := range r.Stream() {
		got = err
	}
	if !errors.Is(got, io.ErrNoProgress) {
		t.Errorf("Stream = %v, want io.ErrNoProgress", got)
	}
}

func TestRequestClientUnixSocket(t *testing.T) {
	t.Parallel()
	for _, ra := range []string{"@", "", "/run/app.sock"} {
		r := newTestRequest("GET", "/", "")
		r.RemoteAddr = ra
		if got := r.Client(); got != (datastructures.Address{}) {
			t.Errorf("Client(%q) = %+v, want unknown", ra, got)
		}
	}
}

func BenchmarkRequestAbsoluteURL(b *testing.B) {
	hr := httptest.NewRequest("GET", "http://example.com:8000/items/42?q=1&r=2", nil)
	b.ReportAllocs()
	for b.Loop() {
		r := &Request{Request: hr}
		_ = r.AbsoluteURL()
	}
}

func BenchmarkRequestHeadersLookup(b *testing.B) {
	hr := httptest.NewRequest("GET", "http://example.com/", nil)
	for _, k := range []string{"Accept", "Accept-Encoding", "Accept-Language", "Cache-Control", "Connection", "User-Agent", "X-Request-Id", "X-Token"} {
		hr.Header.Set(k, "value")
	}
	b.ReportAllocs()
	for b.Loop() {
		r := &Request{Request: hr}
		if _, ok := r.Headers().Get("x-token"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkRequestBodyBytes(b *testing.B) {
	payload := strings.Repeat("x", 2048)
	b.ReportAllocs()
	for b.Loop() {
		hr := httptest.NewRequest("POST", "/", strings.NewReader(payload))
		r := &Request{Request: hr}
		if _, err := r.BodyBytes(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRequestCookieMap(b *testing.B) {
	hr := httptest.NewRequest("GET", "/", nil)
	hr.Header.Set("Cookie", "a=1; b=2; session=abcdef0123456789")
	b.ReportAllocs()
	for b.Loop() {
		r := &Request{Request: hr}
		_ = r.CookieMap()
	}
}
