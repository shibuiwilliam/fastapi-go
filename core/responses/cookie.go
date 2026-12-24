package responses

import (
	"fmt"
	"net/http"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/respx"
)

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie). The
// header is formatted like Python's http.cookies.SimpleCookie: attributes are
// sorted by name (Domain, expires, HttpOnly, Max-Age, Partitioned, Path,
// SameSite, Secure) and a value with characters outside the cookie token set is
// double-quoted with backslash and octal escapes.
//
// Mapping from c: an empty Path becomes "/" and the zero SameSite becomes Lax,
// as in Starlette; http.SameSiteDefaultMode omits the attribute (Starlette:
// samesite=None). MaxAge > 0 sets Max-Age, MaxAge < 0 sets "Max-Age=0" (as in
// net/http) and 0 omits it. A non-zero Expires is written as an HTTP-date in
// GMT. Quoted, Raw, RawExpires and Unparsed are ignored.
//
// An invalid cookie name (empty, outside the token characters, or an attribute
// name such as "path") panics, as Starlette raises http.cookies.CookieError;
// ValidCookieName tells beforehand. Path and Domain containing ';', a control
// character or a non-ASCII byte (Domain: or a space) are dropped, as net/http
// does, so a value cannot inject attributes or headers. A Path of "" cannot
// mean "no Path attribute" (Starlette: path=None): it becomes "/".
func (r *Response) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie): it sets
// Max-Age=0 and an Expires of now. An empty path means "/". The attributes
// default to those of delete_cookie (SameSite=lax, no Secure, HttpOnly or
// Partitioned) and can be changed with CookieSecure, CookieHTTPOnly,
// CookieSameSite and CookiePartitioned; a browser only deletes a cookie whose
// Path, Domain, Secure and Partitioned attributes match the one it stored.
// Path and Domain are validated as in SetCookie. An invalid name panics.
func (r *Response) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie, which
// JSONResponse inherits). See Response.SetCookie.
func (r *JSONResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie). See
// Response.DeleteCookie.
func (r *JSONResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie). See
// Response.SetCookie.
func (r *HTMLResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie). See
// Response.DeleteCookie.
func (r *HTMLResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie). See
// Response.SetCookie.
func (r *PlainTextResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie). See
// Response.DeleteCookie.
func (r *PlainTextResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie). See
// Response.SetCookie.
func (r *RedirectResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie). See
// Response.DeleteCookie.
func (r *RedirectResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// SetCookie adds a Set-Cookie header (Starlette: Response.set_cookie). See
// Response.SetCookie.
func (r *FileResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie (Starlette: Response.delete_cookie). See
// Response.DeleteCookie.
func (r *FileResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}

// addCookie appends a Set-Cookie value to *h, allocating the map if needed.
func addCookie(h *http.Header, c *http.Cookie) {
	rc := respx.Cookie{
		Key: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain,
		Secure: c.Secure, HTTPOnly: c.HttpOnly, Partitioned: c.Partitioned,
	}
	if rc.Path == "" {
		rc.Path = "/"
	}
	if !validCookieAttr(rc.Path, false) {
		rc.Path = ""
	}
	if !validCookieAttr(rc.Domain, true) {
		rc.Domain = ""
	}
	switch {
	case c.MaxAge > 0:
		rc.MaxAge, rc.HasMaxAge = c.MaxAge, true
	case c.MaxAge < 0:
		rc.HasMaxAge = true
	}
	if !c.Expires.IsZero() {
		rc.Expires = c.Expires.UTC().Format(http.TimeFormat)
	}
	switch c.SameSite {
	case 0, http.SameSiteLaxMode:
		rc.SameSite = "lax"
	case http.SameSiteStrictMode:
		rc.SameSite = "strict"
	case http.SameSiteNoneMode:
		rc.SameSite = "none"
	}
	appendCookie(h, &rc)
}

// CookieOption changes an attribute of the cookie written by DeleteCookie
// (Starlette: the secure, httponly, samesite and partitioned parameters of
// delete_cookie). SetCookie takes the same attributes from *http.Cookie.
type CookieOption func(*http.Cookie)

// CookieSecure sets whether the cookie carries the Secure attribute (Starlette:
// delete_cookie(secure=)). false is the default (no Secure); when an option is given more
// than once, the last one wins.
func CookieSecure(on bool) CookieOption { return func(c *http.Cookie) { c.Secure = on } }

// CookieHTTPOnly sets whether the cookie carries the HttpOnly attribute (Starlette:
// delete_cookie(httponly=)). false is the default (no HttpOnly); when an option is given
// more than once, the last one wins.
func CookieHTTPOnly(on bool) CookieOption { return func(c *http.Cookie) { c.HttpOnly = on } }

// CookieSameSite sets the SameSite attribute. http.SameSiteDefaultMode omits it
// (Starlette: samesite=None); the default is http.SameSiteLaxMode.
func CookieSameSite(s http.SameSite) CookieOption { return func(c *http.Cookie) { c.SameSite = s } }

// CookiePartitioned sets whether the cookie carries the Partitioned attribute (CHIPS;
// Starlette: delete_cookie(partitioned=)). false is the default (no Partitioned); when an
// option is given more than once, the last one wins.
func CookiePartitioned(on bool) CookieOption { return func(c *http.Cookie) { c.Partitioned = on } }

// ValidCookieName reports whether SetCookie and DeleteCookie accept name: a
// non-empty run of cookie token characters that is not the name of a cookie
// attribute (Path, Max-Age, ...), case-insensitively.
func ValidCookieName(name string) bool { return respx.ValidKey(name) }

func deleteCookie(h *http.Header, name, path, domain string, opts []CookieOption) {
	c := http.Cookie{
		Name: name, Path: path, Domain: domain, SameSite: http.SameSiteLaxMode,
		MaxAge: -1, Expires: time.Now(),
	}
	for _, o := range opts {
		o(&c)
	}
	addCookie(h, &c)
}

// validCookieAttr reports whether v is usable as a Path (or, with noSpace, a
// Domain) attribute value: printable ASCII without ';' (net/http's
// sanitizeCookiePath rule).
func validCookieAttr(v string, noSpace bool) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; c < 0x20 || c >= 0x7f || c == ';' || (noSpace && c == ' ') {
			return false
		}
	}
	return true
}

func appendCookie(h *http.Header, rc *respx.Cookie) {
	var buf [128]byte
	v, err := rc.AppendHeader(buf[:0])
	if err != nil {
		panic(fmt.Errorf("fastapi: SetCookie: %w", err))
	}
	if *h == nil {
		*h = make(http.Header, 2)
	}
	(*h)["Set-Cookie"] = append((*h)["Set-Cookie"], string(v))
}

// SetCookie adds a Set-Cookie header to Headers; see (*Response).SetCookie for
// the format and the rules.
func (r *StreamingResponse) SetCookie(c *http.Cookie) { addCookie(&r.Headers, c) }

// DeleteCookie expires a cookie; see (*Response).DeleteCookie.
func (r *StreamingResponse) DeleteCookie(name, path, domain string, opts ...CookieOption) {
	deleteCookie(&r.Headers, name, path, domain, opts)
}
