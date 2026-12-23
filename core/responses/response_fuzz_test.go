package responses

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func FuzzRedirectLocation(f *testing.F) {
	for _, s := range []string{"/", "/I ♥ Starlette/", "http://a/b c?d=e&f#g", "%zz", "\x00\xff", "a\r\nX-Evil: 1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, url string) {
		rec := httptest.NewRecorder()
		if err := NewRedirectResponse(url).WriteResponse(rec, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
			t.Fatal(err)
		}
		loc := rec.Header().Get("Location")
		if strings.ContainsAny(loc, "\r\n\x00 \"<>\\^`{|}") || strings.IndexFunc(loc, func(r rune) bool { return r >= 0x7f }) >= 0 {
			t.Fatalf("unsafe Location %q for %q", loc, url)
		}
		if rec.Header().Get("Content-Length") != "0" || len(rec.Header()) < 2 {
			t.Fatalf("headers %v", rec.Header())
		}
	})
}

func FuzzSetCookie(f *testing.F) {
	for _, s := range [][4]string{{"a", "b", "/", ""}, {"a", "b c", "/x", "x.com"}, {"a", "\"\\;,\n", "/;", "a;b"}, {"path", "x", "", ""},
		{"x y", "z", "", ""}, {"k", "日本", "/é", "é"}, {"k", "v", "/\r\nX: y", "d\r\n"}} {
		f.Add(s[0], s[1], s[2], s[3])
	}
	f.Fuzz(func(t *testing.T, name, value, path, domain string) {
		r := &Response{}
		panicked := func() (p bool) {
			defer func() { p = recover() != nil }()
			r.SetCookie(&http.Cookie{Name: name, Value: value, Path: path, Domain: domain})
			return false
		}()
		if valid := ValidCookieName(name); panicked == valid {
			t.Fatalf("name %q: valid=%v panicked=%v", name, valid, panicked)
		}
		if panicked {
			return
		}
		got := r.Headers.Get("Set-Cookie")
		if strings.ContainsAny(got, "\r\n") || strings.Count(got, "; Path=") > 1 || strings.Count(got, "; Domain=") > 1 ||
			strings.Count(got, "; SameSite=") != 1 || strings.Contains(got, "; Secure") {
			t.Fatalf("attribute or header injection: %q", got)
		}
	})
}
