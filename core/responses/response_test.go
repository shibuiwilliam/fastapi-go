package responses

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Expectations come from Starlette's tests/test_responses.py (everything except
// FileResponse and StreamingResponse) and from responses.py itself.

// serve runs r as the handler of a real HTTP server (so net/http enforces
// body and Content-Length rules) and returns the response without following
// redirects.
func serve(t *testing.T, r Responder, method string) (*http.Response, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := r.WriteResponse(w, req); err != nil {
			t.Errorf("WriteResponse: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(method, srv.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

// record writes r into a ResponseRecorder.
func record(t *testing.T, r Responder) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := r.WriteResponse(rec, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
		t.Fatalf("WriteResponse: %v", err)
	}
	return rec
}

// headerCount counts the headers with a value; a nil Content-Type is the
// marker that stops net/http from sniffing one.
func headerCount(h http.Header) (n int) {
	for _, v := range h {
		if v != nil {
			n++
		}
	}
	return n
}

func hasHeader(h http.Header, name string) bool {
	_, ok := h[http.CanonicalHeaderKey(name)]
	return ok
}

func TestResponseBodies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		r          Responder
		status     int
		body       string
		wantType   string // "" means no Content-Type
		wantLength string // "" means no Content-Length (chunked or absent)
	}{
		{"text", NewResponse(0, []byte("hello, world"), "text/plain"), 200, "hello, world", "text/plain; charset=utf-8", "12"},
		{"bytes", NewResponse(0, []byte("xxxxx"), "image/png"), 200, "xxxxx", "image/png", "5"},
		{"empty", &Response{}, 200, "", "", "0"},
		{"non empty without media type", &Response{Content: []byte("hi")}, 200, "hi", "", "2"},
		{"html", NewHTMLResponse(0, "<b>é</b>"), 200, "<b>é</b>", "text/html; charset=utf-8", "9"},
		{"plain", NewPlainTextResponse(201, "hi"), 201, "hi", "text/plain; charset=utf-8", "2"},
		{"json none", NewJSONResponse(0, nil), 200, "null", "application/json", "4"},
		{"json map", NewJSONResponse(200, map[string]any{"a": []int{1, 2}, "b": "é<>&\u2028"}), 200, `{"a":[1,2],"b":"é<>&` + "\u2028" + `"}`, "application/json", "26"},
		{"json status", NewJSONResponse(418, map[string]string{"k": "v"}), 418, `{"k":"v"}`, "application/json", "9"},
		{"explicit charset kept", NewResponse(0, nil, "text/plain; charset=utf-8"), 200, "", "text/plain; charset=utf-8", "0"},
		{"explicit charset kept (case)", NewResponse(0, nil, "text/html; CHARSET=latin-1"), 200, "", "text/html; CHARSET=latin-1", "0"},
		{"no charset for non text", NewResponse(0, []byte("{}"), "application/json"), 200, "{}", "application/json", "2"},
		{"text prefix is case sensitive", NewResponse(0, nil, "Text/plain"), 200, "", "Text/plain", "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, body := serve(t, tc.r, http.MethodGet)
			if res.StatusCode != tc.status {
				t.Errorf("status = %d, want %d", res.StatusCode, tc.status)
			}
			if body != tc.body {
				t.Errorf("body = %q, want %q", body, tc.body)
			}
			if got := res.Header.Get("Content-Type"); got != tc.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantType)
			}
			if got := res.Header.Get("Content-Length"); got != tc.wantLength {
				t.Errorf("Content-Length = %q, want %q", got, tc.wantLength)
			}
		})
	}
}

func TestStatusWithoutContentLength(t *testing.T) {
	t.Parallel()
	// Starlette: no content-length for status < 200, 204 and 304 (the body is
	// not sent either). 205 keeps the header; its body is empty.
	for _, status := range []int{204, 304} {
		res, body := serve(t, NewResponse(status, []byte("ignored"), "text/plain"), http.MethodGet)
		if res.StatusCode != status || body != "" {
			t.Errorf("%d: status %d body %q", status, res.StatusCode, body)
		}
		if hasHeader(res.Header, "Content-Length") {
			t.Errorf("%d: Content-Length = %q, want none", status, res.Header.Get("Content-Length"))
		}
	}
	res, body := serve(t, NewResponse(205, []byte("ignored"), "text/plain"), http.MethodGet)
	if res.StatusCode != 205 || body != "" || res.Header.Get("Content-Length") != "0" {
		t.Errorf("205: status %d body %q length %q", res.StatusCode, body, res.Header.Get("Content-Length"))
	}
}

func TestInvalidStatus(t *testing.T) {
	t.Parallel()
	// Starlette accepts any status; here interim 1xx (except 101) and codes
	// outside 100..999 cannot be final responses, and nothing may be written
	// before the error is returned.
	for _, status := range []int{-1, 99, 100, 102, 123, 199, 1000} {
		for _, r := range []Responder{NewResponse(status, []byte("x"), "text/plain"), NewJSONResponse(status, 1), NewHTMLResponse(status, "x"),
			NewPlainTextResponse(status, "x"), &RedirectResponse{URL: "/", StatusCode: status}} {
			rec := httptest.NewRecorder()
			if err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err == nil {
				t.Errorf("%T status %d: want error", r, status)
			}
			if headerCount(rec.Header()) != 0 || rec.Body.Len() != 0 || rec.Flushed || rec.Code != 200 {
				t.Errorf("%T status %d: wrote before failing: %v", r, status, rec.Header())
			}
		}
	}
	// 101 is a final response with no body and no Content-Length.
	rec := record(t, NewResponse(101, []byte("x"), ""))
	if rec.Code != 101 || hasHeader(rec.Header(), "Content-Length") || rec.Body.Len() != 0 {
		t.Errorf("101: code %d headers %v", rec.Code, rec.Header())
	}
}

func TestHeadRequest(t *testing.T) {
	t.Parallel()
	res, body := serve(t, NewResponse(0, []byte("hello, world"), "text/plain"), http.MethodHead)
	if body != "" || res.Header.Get("Content-Length") != "12" {
		t.Errorf("body %q length %q", body, res.Header.Get("Content-Length"))
	}
}

func TestCustomHeaders(t *testing.T) {
	t.Parallel()
	t.Run("added", func(t *testing.T) {
		t.Parallel()
		r := &Response{Content: []byte("hi"), MediaType: "text/html", Headers: http.Header{"X-Custom": {"a", "b"}, "x-lower": {"c"}}}
		rec := record(t, r)
		if got := rec.Header().Values("X-Custom"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Errorf("X-Custom = %v", got)
		}
		if got := rec.Header()["X-Lower"]; len(got) != 1 || got[0] != "c" { // keys are canonicalised
			t.Errorf("x-lower = %v", rec.Header())
		}
		if rec.Header().Get("Content-Length") != "2" || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("headers = %v", rec.Header())
		}
	})
	t.Run("content-type and content-length are not overridden", func(t *testing.T) {
		t.Parallel()
		// Starlette init_headers: a "content-type" or "content-length" key,
		// in any case, disables the computed header.
		for _, key := range []string{"Content-Type", "content-type", "CONTENT-TYPE"} {
			rec := record(t, &Response{Content: []byte("hi"), MediaType: "text/html", Headers: http.Header{key: {"application/x-custom"}}})
			if got := rec.Header()[http.CanonicalHeaderKey(key)]; len(got) != 1 || got[0] != "application/x-custom" {
				t.Errorf("%s: headers = %v", key, rec.Header())
			}
			if n := headerCount(rec.Header()); n != 2 { // the custom type and the length
				t.Errorf("%s: headers = %v", key, rec.Header())
			}
		}
		for _, key := range []string{"Content-Length", "content-length"} {
			rec := record(t, &Response{Content: []byte("hi"), Headers: http.Header{key: {"7"}}})
			if got := rec.Header()[http.CanonicalHeaderKey(key)]; len(got) != 1 || got[0] != "7" {
				t.Errorf("%s: headers = %v", key, rec.Header())
			}
			if headerCount(rec.Header()) != 1 {
				t.Errorf("%s: headers = %v", key, rec.Header())
			}
		}
	})
	t.Run("WriteResponse does not mutate the response", func(t *testing.T) {
		t.Parallel()
		r := &Response{Content: []byte("hi"), MediaType: "text/plain", Headers: http.Header{"X-A": {"1"}}}
		r.SetCookie(&http.Cookie{Name: "a", Value: "b"})
		first := record(t, r).Header().Clone()
		second := record(t, r).Header()
		if len(r.Headers) != 2 || len(r.Headers["Set-Cookie"]) != 1 {
			t.Errorf("Headers mutated: %v", r.Headers)
		}
		if strings.Join(first.Values("Set-Cookie"), "|") != strings.Join(second.Values("Set-Cookie"), "|") ||
			len(second.Values("Content-Length")) != 1 {
			t.Errorf("first %v second %v", first, second)
		}
	})
	t.Run("concurrent writes", func(t *testing.T) {
		t.Parallel()
		r := NewJSONResponse(200, map[string]int{"a": 1})
		r.Headers = http.Header{"X-A": {"1"}}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { record(t, r) })
		}
		wg.Wait()
	})
	t.Run("existing writer headers are kept", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		rec.Header().Add("Vary", "Origin")
		r := &Response{Content: []byte("x"), Headers: http.Header{"Vary": {"Cookie"}}}
		if err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
			t.Fatal(err)
		}
		if got := rec.Header().Values("Vary"); len(got) != 2 {
			t.Errorf("Vary = %v", got)
		}
	})
}

func TestRedirectResponse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		r        *RedirectResponse
		status   int
		location string
	}{
		{"default 307", NewRedirectResponse("/"), 307, "/"},
		{"quoting", NewRedirectResponse("/I ♥ Starlette/"), 307, "/I%20%E2%99%A5%20Starlette/"},
		{"safe characters kept", NewRedirectResponse("https://a.b/c%20d?x=1&y=[2]#f;g,h@i:j'(k)*+!$"), 307, "https://a.b/c%20d?x=1&y=[2]#f;g,h@i:j'(k)*+!$"},
		{"custom status", &RedirectResponse{URL: "/x y", StatusCode: 301}, 301, "/x%20y"},
		{"percent kept, quote and brace escaped", NewRedirectResponse(`/a"b{c}`), 307, "/a%22b%7Bc%7D"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, body := serve(t, tc.r, http.MethodGet)
			if res.StatusCode != tc.status || res.Header.Get("Location") != tc.location {
				t.Errorf("status %d location %q, want %d %q", res.StatusCode, res.Header.Get("Location"), tc.status, tc.location)
			}
			// test_redirect_response_content_length_header
			if body != "" || res.Header.Get("Content-Length") != "0" {
				t.Errorf("body %q length %q", body, res.Header.Get("Content-Length"))
			}
			if hasHeader(res.Header, "Content-Type") {
				t.Errorf("Content-Type = %q, want none", res.Header.Get("Content-Type"))
			}
		})
	}
	t.Run("followed by a client", func(t *testing.T) {
		t.Parallel()
		// test_redirect_response / test_quoting_redirect_response
		mux := http.NewServeMux()
		mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
			_ = NewRedirectResponse("/I ♥ Starlette/").WriteResponse(w, r)
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			_ = NewPlainTextResponse(200, "hello, world").WriteResponse(w, r)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()
		res, err := http.Get(srv.URL + "/redirect")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if string(b) != "hello, world" || res.Request.URL.EscapedPath() != "/I%20%E2%99%A5%20Starlette/" {
			t.Errorf("body %q url %v", b, res.Request.URL)
		}
	})
	t.Run("headers override and custom headers", func(t *testing.T) {
		t.Parallel()
		// The Location header always wins over a Location in Headers
		// (self.headers["location"] = ... runs after init_headers).
		r := &RedirectResponse{URL: "/a", Headers: http.Header{"Location": {"/b"}, "X-A": {"1"}}}
		rec := record(t, r)
		if got := rec.Header().Values("Location"); len(got) != 1 || got[0] != "/a" || rec.Header().Get("X-A") != "1" {
			t.Errorf("headers = %v", rec.Header())
		}
		if len(r.Headers["Location"]) != 1 || r.Headers.Get("Location") != "/b" {
			t.Errorf("Headers mutated: %v", r.Headers)
		}
	})
}

func TestCookies(t *testing.T) {
	t.Parallel()
	expires := time.Date(2037, 1, 22, 12, 0, 10, 0, time.UTC)
	tests := []struct {
		name string
		c    http.Cookie
		want string
	}{
		// test_set_cookie (expires as a datetime, partitioned as on Python 3.14)
		{"all attributes", http.Cookie{Name: "mycookie", Value: "myvalue", MaxAge: 10, Expires: expires, Path: "/", Domain: "localhost",
			Secure: true, HttpOnly: true, SameSite: http.SameSiteNoneMode, Partitioned: true},
			"mycookie=myvalue; Domain=localhost; expires=Thu, 22 Jan 2037 12:00:10 GMT; HttpOnly; Max-Age=10; Partitioned; Path=/; SameSite=none; Secure"},
		// defaults: Path="/" and SameSite=lax
		{"defaults", http.Cookie{Name: "mycookie", Value: "myvalue"}, "mycookie=myvalue; Path=/; SameSite=lax"},
		{"empty value is quoted", http.Cookie{Name: "mycookie"}, `mycookie=""; Path=/; SameSite=lax`},
		// test_set_cookie_samesite_none: samesite=None omits the attribute
		{"no samesite", http.Cookie{Name: "mycookie", Value: "myvalue", SameSite: http.SameSiteDefaultMode}, "mycookie=myvalue; Path=/"},
		{"strict", http.Cookie{Name: "a", Value: "b", SameSite: http.SameSiteStrictMode}, "a=b; Path=/; SameSite=strict"},
		{"lax explicit", http.Cookie{Name: "a", Value: "b", SameSite: http.SameSiteLaxMode}, "a=b; Path=/; SameSite=lax"},
		{"custom path", http.Cookie{Name: "a", Value: "b", Path: "/p"}, "a=b; Path=/p; SameSite=lax"},
		// Go convention: a negative MaxAge means "Max-Age: 0"
		{"negative max age", http.Cookie{Name: "a", Value: "b", MaxAge: -1}, "a=b; Max-Age=0; Path=/; SameSite=lax"},
		{"value with space is quoted", http.Cookie{Name: "s", Value: "a b", MaxAge: -1, Domain: "x.com", Secure: true, HttpOnly: true},
			`s="a b"; Domain=x.com; HttpOnly; Max-Age=0; Path=/; SameSite=lax; Secure`},
		{"special characters", http.Cookie{Name: "s", Value: "a;b,\"c\\\n"}, `s="a\073b\054\"c\\\012"; Path=/; SameSite=lax`},
		{"non UTC expires is converted", http.Cookie{Name: "a", Value: "b", Expires: expires.In(time.FixedZone("x", 9*3600))},
			"a=b; expires=Thu, 22 Jan 2037 12:00:10 GMT; Path=/; SameSite=lax"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := tc.c
			for _, r := range responseTypes() {
				r.SetCookie(&c)
				got := cookieHeaders(r).Values("Set-Cookie")
				if len(got) != 1 || got[0] != tc.want {
					t.Errorf("%T: Set-Cookie = %q, want %q", r, got, tc.want)
				}
			}
		})
	}
}

// cookieResponse is implemented by all response classes that can carry cookies.
type cookieResponse interface {
	Responder
	SetCookie(*http.Cookie)
	DeleteCookie(name, path, domain string, opts ...CookieOption)
}

func cookieHeaders(r cookieResponse) http.Header {
	switch r := r.(type) {
	case *Response:
		return r.Headers
	case *JSONResponse:
		return r.Headers
	case *HTMLResponse:
		return r.Headers
	case *PlainTextResponse:
		return r.Headers
	case *RedirectResponse:
		return r.Headers
	}
	panic("unknown response type")
}

func responseTypes() []cookieResponse {
	return []cookieResponse{&Response{}, &JSONResponse{}, &HTMLResponse{}, &PlainTextResponse{}, &RedirectResponse{URL: "/"}}
}

func TestDeleteCookie(t *testing.T) {
	t.Parallel()
	re := regexp.MustCompile(`^mycookie=""; expires=[A-Z][a-z]{2}, \d\d [A-Z][a-z]{2} \d{4} \d\d:\d\d:\d\d GMT; Max-Age=0; Path=/; SameSite=lax$`)
	for _, r := range responseTypes() {
		before := time.Now().Add(-2 * time.Second)
		r.DeleteCookie("mycookie", "", "")
		got := cookieHeaders(r).Values("Set-Cookie")
		if len(got) != 1 || !re.MatchString(got[0]) {
			t.Fatalf("%T: Set-Cookie = %q", r, got)
		}
		// expires is "now" (SimpleCookie: expires=0 -> _getdate(0)).
		at, err := time.Parse(http.TimeFormat, got[0][strings.Index(got[0], "expires=")+8:strings.Index(got[0], "; Max-Age")])
		if err != nil || at.Before(before) || at.After(time.Now().Add(2*time.Second)) {
			t.Errorf("%T: expires %v (%v)", r, at, err)
		}
	}
	r := &Response{}
	r.DeleteCookie("c", "/p", "x.com")
	if got := r.Headers.Get("Set-Cookie"); !strings.HasSuffix(got, "; Max-Age=0; Path=/p; SameSite=lax") || !strings.HasPrefix(got, `c=""; Domain=x.com; expires=`) {
		t.Errorf("got %q", got)
	}
}

// TestDeleteCookieOptions ports test_delete_cookie_partitioned and the
// delete_cookie parameters.
func TestDeleteCookieOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts []CookieOption
		want string // everything after the Max-Age attribute, plus the flags before it
	}{
		{"defaults", nil, `mycookie=""; expires=@; Max-Age=0; Path=/; SameSite=lax`},
		{"secure none", []CookieOption{CookieSecure(true), CookieSameSite(http.SameSiteNoneMode)}, `mycookie=""; expires=@; Max-Age=0; Path=/; SameSite=none; Secure`},
		{"partitioned", []CookieOption{CookieSecure(true), CookieSameSite(http.SameSiteNoneMode), CookiePartitioned(true)},
			`mycookie=""; expires=@; Max-Age=0; Partitioned; Path=/; SameSite=none; Secure`},
		{"httponly strict", []CookieOption{CookieHTTPOnly(true), CookieSameSite(http.SameSiteStrictMode)}, `mycookie=""; expires=@; HttpOnly; Max-Age=0; Path=/; SameSite=strict`},
		{"false keeps the defaults", []CookieOption{CookieSecure(false), CookieHTTPOnly(false), CookiePartitioned(false)}, `mycookie=""; expires=@; Max-Age=0; Path=/; SameSite=lax`},
		{"the later option wins", []CookieOption{CookieSecure(true), CookieHTTPOnly(true), CookiePartitioned(true), CookieSecure(false), CookieHTTPOnly(false), CookiePartitioned(false)},
			`mycookie=""; expires=@; Max-Age=0; Path=/; SameSite=lax`},
		{"false then true", []CookieOption{CookieHTTPOnly(false), CookieHTTPOnly(true)}, `mycookie=""; expires=@; HttpOnly; Max-Age=0; Path=/; SameSite=lax`},
		{"no samesite", []CookieOption{CookieSameSite(http.SameSiteDefaultMode)}, `mycookie=""; expires=@; Max-Age=0; Path=/`},
	}
	re := regexp.MustCompile(`expires=[A-Z][a-z]{2}, \d\d [A-Z][a-z]{2} \d{4} \d\d:\d\d:\d\d GMT`)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, r := range responseTypes() {
				r.DeleteCookie("mycookie", "", "", tc.opts...)
				got := cookieHeaders(r).Get("Set-Cookie")
				if re.FindString(got) == "" || re.ReplaceAllString(got, "expires=@") != tc.want {
					t.Errorf("%T: got %q, want %q", r, got, tc.want)
				}
			}
		})
	}
	// Partitioned appears in the header iff requested.
	for _, partitioned := range []bool{false, true} {
		r := &Response{}
		var opts []CookieOption
		if partitioned {
			opts = append(opts, CookiePartitioned(true))
		}
		r.DeleteCookie("mycookie", "", "", append(opts, CookieSecure(true), CookieSameSite(http.SameSiteNoneMode))...)
		h := r.Headers.Get("Set-Cookie")
		if strings.Contains(h, "Partitioned") != partitioned || !strings.Contains(h, "Max-Age=0") || !strings.Contains(h, "; Secure") {
			t.Errorf("partitioned=%v: %q", partitioned, h)
		}
	}
}

func TestCookieAttributeSanitizing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		c    http.Cookie
		want string
	}{
		{"path with semicolon dropped", http.Cookie{Name: "a", Value: "b", Path: "/x; Secure"}, "a=b; SameSite=lax"},
		{"path with CRLF dropped", http.Cookie{Name: "a", Value: "b", Path: "/x\r\nSet-Cookie: c=d"}, "a=b; SameSite=lax"},
		{"path with control dropped", http.Cookie{Name: "a", Value: "b", Path: "/\x00"}, "a=b; SameSite=lax"},
		{"path with non-ASCII dropped", http.Cookie{Name: "a", Value: "b", Path: "/é"}, "a=b; SameSite=lax"},
		{"path with space kept", http.Cookie{Name: "a", Value: "b", Path: "/a b"}, "a=b; Path=/a b; SameSite=lax"},
		{"domain with semicolon dropped", http.Cookie{Name: "a", Value: "b", Domain: "x.com; Secure"}, "a=b; Path=/; SameSite=lax"},
		{"domain with CRLF dropped", http.Cookie{Name: "a", Value: "b", Domain: "x.com\r\n"}, "a=b; Path=/; SameSite=lax"},
		{"domain with space dropped", http.Cookie{Name: "a", Value: "b", Domain: "x .com"}, "a=b; Path=/; SameSite=lax"},
		{"plain domain kept", http.Cookie{Name: "a", Value: "b", Domain: ".x.com"}, "a=b; Domain=.x.com; Path=/; SameSite=lax"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := &Response{}
			r.SetCookie(&tc.c)
			if got := r.Headers.Get("Set-Cookie"); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	r := &Response{}
	r.DeleteCookie("a", "/x;y", "d;e")
	if got := r.Headers.Get("Set-Cookie"); strings.Contains(got, "Path=") || strings.Contains(got, "Domain=") {
		t.Errorf("DeleteCookie: %q", got)
	}
}

func TestValidCookieName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"a": true, "session-id_1": true, "": false, "a b": false, "a;b": false, "Path": false, "max-age": false, "é": false, "ok!": true} {
		if got := ValidCookieName(name); got != want {
			t.Errorf("ValidCookieName(%q) = %v", name, got)
		}
	}
}

func TestMediaTypeOverride(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		r    Responder
		want string
	}{
		{"json default", NewJSONResponse(200, 1), "application/json"},
		{"json override", &JSONResponse{Content: 1, MediaType: "application/vnd.api+json"}, "application/vnd.api+json"},
		{"json text override gets charset", &JSONResponse{Content: 1, MediaType: "text/json"}, "text/json; charset=utf-8"},
		{"plain override gets charset", &PlainTextResponse{Content: "x", MediaType: "text/x-custom"}, "text/x-custom; charset=utf-8"},
		{"plain override charset kept", &PlainTextResponse{Content: "x", MediaType: "text/x-custom; charset=latin-1"}, "text/x-custom; charset=latin-1"},
		{"plain non-text override", &PlainTextResponse{Content: "x", MediaType: "application/x-thing"}, "application/x-thing"},
		{"html override", &HTMLResponse{Content: "x", MediaType: "application/xhtml+xml"}, "application/xhtml+xml"},
		{"html default", NewHTMLResponse(200, "x"), "text/html; charset=utf-8"},
	}
	for _, tc := range tests {
		rec := record(t, tc.r)
		if got := rec.Header().Get("Content-Type"); got != tc.want {
			t.Errorf("%s: Content-Type = %q, want %q", tc.name, got, tc.want)
		}
	}
	// An explicit Content-Type header still wins.
	rec := record(t, &JSONResponse{Content: 1, MediaType: "text/x", Headers: http.Header{"Content-Type": {"a/b"}}})
	if got := rec.Header().Values("Content-Type"); len(got) != 1 || got[0] != "a/b" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestRedirectEmptyURL(t *testing.T) {
	t.Parallel()
	// Starlette: RedirectResponse("") sends an empty location header.
	rec := record(t, NewRedirectResponse(""))
	if got, ok := rec.Header()["Location"]; !ok || len(got) != 1 || got[0] != "" || rec.Code != 307 {
		t.Errorf("code %d headers %v", rec.Code, rec.Header())
	}
}

func TestSetCookieMultipleAndWire(t *testing.T) {
	t.Parallel()
	r := NewPlainTextResponse(200, "Hello, world!")
	r.SetCookie(&http.Cookie{Name: "a", Value: "1"})
	r.SetCookie(&http.Cookie{Name: "b", Value: "2", HttpOnly: true})
	res, body := serve(t, r, http.MethodGet)
	if body != "Hello, world!" {
		t.Errorf("body %q", body)
	}
	got := res.Header.Values("Set-Cookie")
	if len(got) != 2 || got[0] != "a=1; Path=/; SameSite=lax" || got[1] != "b=2; HttpOnly; Path=/; SameSite=lax" {
		t.Errorf("Set-Cookie = %q", got)
	}
	cs := res.Cookies()
	if len(cs) != 2 || cs[0].Name != "a" || cs[0].Value != "1" || !cs[1].HttpOnly || cs[1].SameSite != http.SameSiteLaxMode {
		t.Errorf("parsed cookies = %+v", cs)
	}
}

func TestSetCookieInvalidName(t *testing.T) {
	t.Parallel()
	// Starlette raises http.cookies.CookieError (a 500 in the app).
	for _, name := range []string{"", "a b", "a;b", "path", "Max-Age", "é"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("name %q: want panic", name)
				}
			}()
			(&Response{}).SetCookie(&http.Cookie{Name: name, Value: "v"})
		}()
	}
}

func TestJSONResponseErrors(t *testing.T) {
	t.Parallel()
	// allow_nan=False: NaN and Infinity are errors, returned before anything
	// is written so that the caller can still produce a 500.
	for _, v := range []any{math.NaN(), math.Inf(1), map[string]float64{"x": math.Inf(-1)}, make(chan int)} {
		rec := httptest.NewRecorder()
		err := NewJSONResponse(200, v).WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
		if err == nil {
			t.Errorf("%v: want error", v)
		}
		if rec.Body.Len() != 0 || headerCount(rec.Header()) != 0 || rec.Flushed {
			t.Errorf("%v: wrote before failing: %v %q", v, rec.Header(), rec.Body)
		}
	}
}

func TestBackground(t *testing.T) {
	t.Parallel()
	t.Run("runs after the body in order", func(t *testing.T) {
		t.Parallel()
		var steps []string
		bg := NewBackgroundTasks()
		w := &stepWriter{ResponseRecorder: httptest.NewRecorder(), steps: &steps}
		bg.AddTask(func(ctx context.Context) error { steps = append(steps, "task1"); return nil })
		bg.AddTask(func(ctx context.Context) error { steps = append(steps, "task2"); return nil })
		r := NewJSONResponse(200, map[string]int{"a": 1})
		r.Background = bg
		if err := r.WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(steps, ","); got != "body,flush,task1,task2" {
			t.Errorf("steps = %s", got)
		}
	})
	t.Run("error stops the remaining tasks and is returned", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		var ran []string
		bg := NewBackgroundTasks()
		bg.AddTask(func(context.Context) error { ran = append(ran, "1"); return boom })
		bg.AddTask(func(context.Context) error { ran = append(ran, "2"); return nil })
		r := &RedirectResponse{URL: "/", Background: bg}
		rec := httptest.NewRecorder()
		err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
		var be *BackgroundError
		if !errors.Is(err, boom) || !errors.As(err, &be) || be.Err != boom || be.Panic != nil || strings.Join(ran, "") != "1" {
			t.Errorf("err %v ran %v", err, ran)
		}
		if rec.Code != 307 {
			t.Errorf("code %d: the response must be complete before the tasks run", rec.Code)
		}
	})
	t.Run("panic becomes a BackgroundError", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		for _, v := range []any{"text", boom} {
			var ran []string
			bg := NewBackgroundTasks()
			bg.AddTask(func(context.Context) error { panic(v) })
			bg.AddTask(func(context.Context) error { ran = append(ran, "2"); return nil })
			rec := httptest.NewRecorder()
			err := (&Response{Content: []byte("ok"), Background: bg}).WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
			var be *BackgroundError
			if !errors.As(err, &be) || be.Panic != v || len(be.Stack) == 0 || len(ran) != 0 {
				t.Fatalf("panic %v: err %v", v, err)
			}
			if verr, ok := v.(error); ok && !errors.Is(err, verr) {
				t.Errorf("panic error not wrapped: %v", err)
			}
			if !strings.Contains(err.Error(), "panic") || rec.Body.String() != "ok" {
				t.Errorf("err %q body %q", err, rec.Body)
			}
		}
	})
	t.Run("only task failures are BackgroundErrors", func(t *testing.T) {
		t.Parallel()
		// A failed body write is not one: the response was not delivered.
		bg := NewBackgroundTasks()
		bg.AddTask(func(context.Context) error { return nil })
		w := &failWriter{ResponseWriter: httptest.NewRecorder()}
		err := (&Response{Content: []byte("x"), Background: bg}).WriteResponse(w, httptest.NewRequest("GET", "/", nil))
		var be *BackgroundError
		if err == nil || errors.As(err, &be) {
			t.Errorf("err %v", err)
		}
	})
	t.Run("context outlives the request", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var got error
		bg := NewBackgroundTasks()
		bg.AddTask(func(ctx context.Context) error { got = ctx.Err(); return nil })
		r := &Response{Background: bg}
		if err := r.WriteResponse(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil).WithContext(ctx)); err != nil || got != nil {
			t.Errorf("err %v ctx.Err %v", err, got)
		}
	})
	t.Run("nil and empty", func(t *testing.T) {
		t.Parallel()
		for _, bg := range []*BackgroundTasks{nil, NewBackgroundTasks()} {
			if err := (&Response{Background: bg}).WriteResponse(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)); err != nil {
				t.Error(err)
			}
		}
	})
}

// stepWriter records the order of body writes and flushes.
type stepWriter struct {
	*httptest.ResponseRecorder
	steps *[]string
}

func (s *stepWriter) Write(b []byte) (int, error) {
	*s.steps = append(*s.steps, "body")
	return s.ResponseRecorder.Write(b)
}

func (s *stepWriter) Flush() {
	*s.steps = append(*s.steps, "flush")
	s.ResponseRecorder.Flush()
}

func TestResponderFuncAndClasses(t *testing.T) {
	t.Parallel()
	var _ Responder = ResponderFunc(nil)
	for _, r := range []Responder{&Response{}, &JSONResponse{}, &HTMLResponse{}, &PlainTextResponse{}, &RedirectResponse{}} {
		_ = r
	}
	if (JSONResponse{}).ResponseClass().MediaType != "application/json" ||
		(HTMLResponse{}).ResponseClass().MediaType != "text/html" ||
		(PlainTextResponse{}).ResponseClass().MediaType != "text/plain" {
		t.Error("ResponseClass media types")
	}
}

// failWriter fails on Write and counts how often it was called.
type failWriter struct {
	http.ResponseWriter
	n int
}

func (f *failWriter) Write([]byte) (int, error) { f.n++; return 0, errors.New("broken pipe") }

func TestWriteErrorIsReturned(t *testing.T) {
	t.Parallel()
	w := &failWriter{ResponseWriter: httptest.NewRecorder()}
	bg := NewBackgroundTasks()
	ran := false
	bg.AddTask(func(context.Context) error { ran = true; return nil })
	err := (&Response{Content: []byte("x"), Background: bg}).WriteResponse(w, httptest.NewRequest("GET", "/", nil))
	if err == nil || w.n != 1 {
		t.Errorf("err %v writes %d", err, w.n)
	}
	// Starlette: send() raising skips the background task.
	if ran {
		t.Error("background task ran after a failed write")
	}
}

// discard is a ResponseWriter that keeps nothing, for allocation benchmarks.
type discard struct{ h http.Header }

func (d *discard) Header() http.Header         { return d.h }
func (d *discard) Write(b []byte) (int, error) { return len(b), nil }
func (d *discard) WriteHeader(int)             {}

func BenchmarkResponseWrite(b *testing.B) {
	r := NewResponse(200, []byte("hello, world"), "text/plain")
	req := httptest.NewRequest("GET", "/", nil)
	w := &discard{h: make(http.Header, 4)}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		_ = r.WriteResponse(w, req)
	}
}

func BenchmarkJSONResponseWrite(b *testing.B) {
	type item struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
		Tags  []int   `json:"tags"`
	}
	r := NewJSONResponse(200, item{"Foo", 1.5, []int{1, 2, 3}})
	req := httptest.NewRequest("GET", "/", nil)
	w := &discard{h: make(http.Header, 4)}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		_ = r.WriteResponse(w, req)
	}
}

func BenchmarkRedirectResponseWrite(b *testing.B) {
	r := NewRedirectResponse("/items/42?q=a b")
	req := httptest.NewRequest("GET", "/", nil)
	w := &discard{h: make(http.Header, 4)}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		_ = r.WriteResponse(w, req)
	}
}

func BenchmarkSetCookie(b *testing.B) {
	c := &http.Cookie{Name: "session", Value: "abc def", MaxAge: 3600, HttpOnly: true}
	b.ReportAllocs()
	for b.Loop() {
		r := &Response{}
		r.SetCookie(c)
	}
}
