package fastapitest

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// jar is the cookie jar of a Client. It follows Python's http.cookiejar with its
// default policy (which httpx uses) instead of net/http/cookiejar, for two
// reasons:
//
//   - A value is kept exactly as the server wrote it. Starlette's Response.set_cookie
//     writes a value that contains ';', ',', '"', '\' or non-ASCII bytes as a quoted
//     string such as "a\073b"; net/http drops such a cookie (its parser rejects the
//     backslash), http.cookiejar keeps it and sends it back unchanged.
//   - The domain rules are those of http.cookiejar for Netscape cookies: a host
//     without a dot has the effective host name "<host>.local", so Domain=testserver
//     and Domain=testserver.local are both accepted for http://testserver, and
//     Domain=localhost or Domain=example.com are not.
//
// Cookies that the client itself holds (Cookie given to New) have no domain and
// are sent to every host, as httpx's Cookies.set(name, value) does.
type jar struct {
	mu      sync.Mutex
	cookies []*cookie
	now     func() time.Time
}

type cookie struct {
	name, value string
	domain      string // lower case; "" = any host; with a leading dot when specified
	specified   bool   // the Domain attribute was given
	path        string
	secure      bool
	httpOnly    bool
	expires     time.Time // zero: a session cookie
}

func newJar() *jar { return &jar{now: time.Now} }

var ipv4Suffix = regexp.MustCompile(`\.\d+$`)

// effectiveHost is eff_request_host: a host without a dot (and that is not an IP
// address) is treated as "<host>.local".
func effectiveHost(u *url.URL) (host, erhn string) {
	host = strings.ToLower(u.Hostname())
	erhn = host
	if !strings.Contains(host, ".") && !strings.Contains(host, ":") && !ipv4Suffix.MatchString(host) {
		erhn = host + ".local"
	}
	return host, erhn
}

// setDefault stores a cookie of the client: no domain, path "/".
func (j *jar) setDefault(name, value string) {
	j.add(&cookie{name: name, value: value, path: "/"})
}

// extract stores the cookies of the Set-Cookie headers of a response to u.
func (j *jar) extract(u *url.URL, setCookies []string) {
	for _, h := range setCookies {
		if c := parseSetCookie(h, u, j.now()); c != nil {
			j.accept(u, c)
		}
	}
}

// parseSetCookie parses a Set-Cookie header like http.cookiejar.parse_ns_headers.
// It returns nil for a cookie that is malformed.
func parseSetCookie(h string, u *url.URL, now time.Time) *cookie {
	parts := strings.Split(h, ";")
	name, value, ok := strings.Cut(strings.TrimSpace(parts[0]), "=")
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if !ok || name == "" {
		return nil
	}
	c := &cookie{name: name, value: value}
	var maxAge *int
	var expires *time.Time
	pathSet := false
	for _, p := range parts[1:] {
		k, v, hasV := strings.Cut(strings.TrimSpace(p), "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "domain":
			if hasV && v != "" {
				v = strings.ToLower(v)
				if !strings.HasPrefix(v, ".") {
					v = "." + v
				}
				c.domain, c.specified = v, true
			}
		case "path":
			if hasV {
				c.path, pathSet = v, true
			}
		case "secure":
			c.secure = true
		case "httponly":
			c.httpOnly = true
		case "max-age":
			n, err := strconv.Atoi(strings.Trim(v, `"`))
			if err != nil {
				return nil // http.cookiejar drops a cookie with a bad max-age
			}
			maxAge = &n
		case "expires":
			if t, ok := parseCookieTime(strings.Trim(v, `"`)); ok {
				expires = &t
			}
		}
	}
	switch {
	case maxAge != nil:
		c.expires = now.Add(time.Duration(*maxAge) * time.Second)
		if *maxAge <= 0 {
			c.expires = now.Add(-time.Second)
		}
	case expires != nil:
		c.expires = *expires
	}
	if !pathSet || c.path == "" || !strings.HasPrefix(c.path, "/") {
		// The default path: the request path up to the last "/" (the Netscape
		// rule drops that slash; an empty result is "/").
		p := u.EscapedPath()
		i := strings.LastIndex(p, "/")
		if i > 0 {
			c.path = p[:i]
		} else {
			c.path = "/"
		}
	}
	return c
}

var cookieTimeLayouts = []string{
	time.RFC1123, "Mon, 02 Jan 2006 15:04:05 GMT", "Mon, 02-Jan-2006 15:04:05 MST",
	"Mon, 02-Jan-06 15:04:05 MST", time.RFC850, time.ANSIC, "02 Jan 2006 15:04:05 GMT", "Mon, 2 Jan 2006 15:04:05 GMT",
}

func parseCookieTime(s string) (time.Time, bool) {
	for _, l := range cookieTimeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// accept applies the policy for setting a cookie that came from a response to u.
func (j *jar) accept(u *url.URL, c *cookie) {
	_, erhn := effectiveHost(u)
	if c.specified {
		domain := c.domain
		undotted := strings.TrimPrefix(domain, ".")
		if !strings.Contains(undotted, ".") && !strings.HasSuffix(erhn, ".local") {
			return // a domain without an embedded dot is only for local hosts
		}
		// Version 0 (Netscape) rule of DefaultCookiePolicy.set_ok_domain.
		endsOK := strings.HasSuffix(erhn, domain) || strings.HasSuffix(erhn, undotted+".local")
		if !endsOK && !strings.HasPrefix(erhn, ".") && !strings.HasSuffix("."+erhn, domain) {
			return
		}
	} else {
		c.domain = erhn
	}
	j.add(c)
}

// add stores c, replacing a cookie with the same domain, path and name. An
// expired cookie removes the old one and is not stored.
func (j *jar) add(c *cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = slices.DeleteFunc(j.cookies, func(o *cookie) bool {
		return o.domain == c.domain && o.path == c.path && o.name == c.name
	})
	if !c.expires.IsZero() && !c.expires.After(j.now()) {
		return
	}
	j.cookies = append(j.cookies, c)
}

// matching returns the cookies to send to u, longest path first.
func (j *jar) matching(u *url.URL) []*cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	_, erhn := effectiveHost(u)
	now := j.now()
	reqPath := u.EscapedPath()
	if reqPath == "" {
		reqPath = "/"
	}
	https := u.Scheme == "https"
	var out []*cookie
	for _, c := range j.cookies {
		if !c.expires.IsZero() && !c.expires.After(now) {
			continue
		}
		if c.secure && !https {
			continue
		}
		if !pathMatch(reqPath, c.path) || !domainReturnOK(c, erhn) {
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b *cookie) int { return len(b.path) - len(a.path) })
	return out
}

func pathMatch(reqPath, path string) bool {
	if reqPath == path {
		return true
	}
	return strings.HasPrefix(reqPath, path) && (strings.HasSuffix(path, "/") || reqPath[len(path):len(path)+1] == "/")
}

// domainReturnOK is DefaultCookiePolicy.return_ok_domain for a version 0 cookie.
// A cookie without a Domain attribute belongs to the host that set it.
func domainReturnOK(c *cookie, erhn string) bool {
	switch {
	case c.domain == "":
		return true
	case !c.specified:
		return erhn == c.domain
	}
	return strings.HasSuffix("."+erhn, c.domain)
}

// all returns every cookie the jar holds, whether or not it would be sent to a
// URL (iterating httpx's client.cookies).
func (j *jar) all() []*http.Cookie {
	j.mu.Lock()
	cs := slices.Clone(j.cookies)
	j.mu.Unlock()
	return toHTTP(cs)
}

func toHTTP(cs []*cookie) []*http.Cookie {
	out := make([]*http.Cookie, len(cs))
	for i, c := range cs {
		out[i] = &http.Cookie{Name: c.name, Value: c.value, Path: c.path, Domain: strings.TrimPrefix(c.domain, "."), Secure: c.secure, HttpOnly: c.httpOnly, Expires: c.expires}
	}
	return out
}

// Cookies implements http.CookieJar for the net/http client of HTTPClient.
func (j *jar) Cookies(u *url.URL) []*http.Cookie {
	return toHTTP(j.matching(u))
}

// SetCookies implements http.CookieJar. The cookies are those net/http parsed, so
// a cookie net/http rejected never gets here.
func (j *jar) SetCookies(u *url.URL, cs []*http.Cookie) {
	for _, hc := range cs {
		c := &cookie{name: hc.Name, value: hc.Value, secure: hc.Secure, httpOnly: hc.HttpOnly, path: hc.Path}
		if d := strings.ToLower(hc.Domain); d != "" {
			if !strings.HasPrefix(d, ".") {
				d = "." + d
			}
			c.domain, c.specified = d, true
		}
		switch {
		case hc.MaxAge > 0:
			c.expires = j.now().Add(time.Duration(hc.MaxAge) * time.Second)
		case hc.MaxAge < 0:
			c.expires = j.now().Add(-time.Second)
		case !hc.Expires.IsZero():
			c.expires = hc.Expires
		}
		if c.path == "" || !strings.HasPrefix(c.path, "/") {
			p := u.EscapedPath()
			if i := strings.LastIndex(p, "/"); i > 0 {
				c.path = p[:i]
			} else {
				c.path = "/"
			}
		}
		j.accept(u, c)
	}
}
