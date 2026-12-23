package fastapi

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// URL is an immutable URL string with the accessors and "replace" helpers of
// Starlette's URL class. It is a comparable value; two URLs are equal if their
// strings are (Starlette: __eq__ compares str(url)).
//
// Unlike [net/url.URL] it never rejects its input: it follows Python's
// urlsplit, so the URL that a request builds from its path (which may contain
// "%3F" or "%2F" escapes) is kept verbatim. Use [URL.Std] to get a *url.URL.
type URL struct {
	s string
}

// NewURL wraps raw (Starlette: URL(url)).
func NewURL(raw string) URL { return URL{s: raw} }

// String returns the URL as given (Starlette: str(url)).
func (u URL) String() string { return u.s }

// Redacted returns the URL with the password replaced by "********"
// (Starlette: repr(url) hides it).
func (u URL) Redacted() string {
	if pw, ok := u.Password(); ok && pw != "" {
		return u.WithPassword("********").String()
	}
	return u.s
}

// Std parses the URL with net/url.
func (u URL) Std() (*url.URL, error) { return url.Parse(u.s) }

func (u URL) parts() urlx.Parts { return urlx.Split(u.s) }

// Scheme returns the lower-cased scheme, or "".
func (u URL) Scheme() string { return u.parts().Scheme }

// Netloc returns the authority part ("user:pass@host:port").
func (u URL) Netloc() string { return u.parts().Netloc }

// Path returns the path as written (not decoded).
func (u URL) Path() string { return u.parts().Path }

// Query returns the raw query string without "?".
func (u URL) Query() string { return u.parts().Query }

// Fragment returns the fragment without "#".
func (u URL) Fragment() string { return u.parts().Fragment }

// Username returns the user name, if the URL has user info.
func (u URL) Username() (string, bool) {
	name, ok, _, _ := urlx.Userinfo(u.parts().Netloc)
	return name, ok
}

// Password returns the password, if the URL has one.
func (u URL) Password() (string, bool) {
	_, _, pw, ok := urlx.Userinfo(u.parts().Netloc)
	return pw, ok
}

// Hostname returns the lower-cased host without brackets, or "".
func (u URL) Hostname() string { return urlx.Hostname(u.parts().Netloc) }

// Port returns the port; ok is false if there is none or it is invalid.
func (u URL) Port() (int, bool) { return urlx.Port(u.parts().Netloc) }

// IsSecure reports whether the scheme is https or wss.
func (u URL) IsSecure() bool {
	s := u.Scheme()
	return s == "https" || s == "wss"
}

// URLReplace selects the components that [URL.Replace] changes (Starlette:
// url.replace(**kwargs)). Nil fields are kept. Hostname, Port, NoPort, Username and
// Password rebuild the netloc together, like Starlette does.
type URLReplace struct {
	Scheme, Netloc, Path, Query, Fragment *string
	// Hostname replaces the host. A bare IPv6 address is put in brackets.
	Hostname *string
	// Port replaces the port; NoPort removes it (Starlette: port=None).
	Port   *int
	NoPort bool
	// Username and Password replace the user info.
	Username, Password *string
}

// Replace returns a copy with the selected components replaced (Starlette:
// url.replace).
func (u URL) Replace(r URLReplace) URL {
	p := u.parts()
	if r.Hostname != nil || r.Port != nil || r.NoPort || r.Username != nil || r.Password != nil {
		p.Netloc = replaceAuthority(p.Netloc, r)
	}
	if r.Scheme != nil {
		p.Scheme = *r.Scheme
	}
	if r.Netloc != nil {
		p.Netloc = *r.Netloc
	}
	if r.Path != nil {
		p.Path = *r.Path
	}
	if r.Query != nil {
		p.Query = *r.Query
	}
	if r.Fragment != nil {
		p.Fragment = *r.Fragment
	}
	return URL{s: urlx.Unsplit(p)}
}

func replaceAuthority(netloc string, r URLReplace) string {
	port, hasPort := urlx.Port(netloc)
	switch {
	case r.NoPort:
		hasPort = false
	case r.Port != nil:
		port, hasPort = *r.Port, true
	}
	user, hasUser, pass, hasPass := urlx.Userinfo(netloc)
	if r.Username != nil {
		user, hasUser = *r.Username, true
	}
	if r.Password != nil {
		pass, hasPass = *r.Password, true
	}

	var host string
	if r.Hostname == nil {
		host = netloc
		if i := strings.LastIndexByte(host, '@'); i >= 0 {
			host = host[i+1:]
		}
		if host != "" && host[len(host)-1] != ']' {
			if i := strings.LastIndexByte(host, ':'); i >= 0 {
				host = host[:i]
			}
		}
	} else {
		host = *r.Hostname
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			if a, err := netip.ParseAddr(host); err == nil && a.Is6() {
				host = "[" + host + "]"
			}
		}
	}

	out := host
	if hasPort {
		out += ":" + strconv.Itoa(port)
	}
	if hasUser {
		userpass := user
		if hasPass {
			userpass += ":" + pass
		}
		out = userpass + "@" + out
	}
	return out
}

// WithScheme returns a copy with the scheme replaced.
func (u URL) WithScheme(s string) URL { return u.Replace(URLReplace{Scheme: &s}) }

// WithPath returns a copy with the path replaced.
func (u URL) WithPath(p string) URL { return u.Replace(URLReplace{Path: &p}) }

// WithQuery returns a copy with the raw query string replaced.
func (u URL) WithQuery(q string) URL { return u.Replace(URLReplace{Query: &q}) }

// WithFragment returns a copy with the fragment replaced.
func (u URL) WithFragment(f string) URL { return u.Replace(URLReplace{Fragment: &f}) }

// WithHostname returns a copy with the host replaced (the port is kept).
func (u URL) WithHostname(h string) URL { return u.Replace(URLReplace{Hostname: &h}) }

// WithPort returns a copy with the port replaced.
func (u URL) WithPort(p int) URL { return u.Replace(URLReplace{Port: &p}) }

// WithoutPort returns a copy without a port.
func (u URL) WithoutPort() URL { return u.Replace(URLReplace{NoPort: true}) }

// WithUsername returns a copy with the user name replaced.
func (u URL) WithUsername(n string) URL { return u.Replace(URLReplace{Username: &n}) }

// WithPassword returns a copy with the password replaced.
func (u URL) WithPassword(p string) URL { return u.Replace(URLReplace{Password: &p}) }

// AppendQueryParams appends pairs to the existing query string, which is kept
// as it is (Starlette: append_query_params).
func (u URL) AppendQueryParams(pairs ...KeyValue) URL {
	appended := encodeQuery(pairs)
	if appended == "" {
		return u
	}
	q := u.Query()
	sep := ""
	if q != "" && !strings.HasSuffix(q, "&") {
		sep = "&"
	}
	return u.WithQuery(q + sep + appended)
}

// IncludeQueryParams sets the given keys, replacing their existing values and
// keeping the other parameters (Starlette: include_query_params).
func (u URL) IncludeQueryParams(pairs ...KeyValue) URL {
	existing := ParseQueryParams(u.Query()).items
	replaced := make(map[string]struct{}, len(pairs))
	for _, p := range pairs {
		replaced[p.Key] = struct{}{}
	}
	merged := make([]KeyValue, 0, len(existing)+len(pairs))
	for _, it := range existing {
		if _, drop := replaced[it.Key]; !drop {
			merged = append(merged, it)
		}
	}
	merged = append(merged, pairs...)
	return u.WithQuery(encodeQuery(merged))
}

// ReplaceQueryParams replaces the whole query string with pairs (Starlette:
// replace_query_params).
func (u URL) ReplaceQueryParams(pairs ...KeyValue) URL {
	return u.WithQuery(encodeQuery(pairs))
}

// RemoveQueryParams removes the given keys (Starlette: remove_query_params).
func (u URL) RemoveQueryParams(keys ...string) URL {
	existing := ParseQueryParams(u.Query()).items
	kept := make([]KeyValue, 0, len(existing))
next:
	for _, it := range existing {
		for _, k := range keys {
			if it.Key == k {
				continue next
			}
		}
		kept = append(kept, it)
	}
	return u.WithQuery(encodeQuery(kept))
}

// makeAbsoluteURL joins a route path to base the way URLPath.make_absolute_url
// does: scheme and netloc of base, path = base path without trailing "/" + path.
// Backslashes in path are escaped and a leading "//" is neutralised like URLPath.
func makeAbsoluteURL(base URL, path string) URL {
	path = strings.ReplaceAll(path, "\\", "%5C")
	if strings.HasPrefix(path, "//") {
		path = "/%2F" + path[2:]
	}
	bp := base.parts()
	return URL{s: urlx.Unsplit(urlx.Parts{
		Scheme: bp.Scheme,
		Netloc: bp.Netloc,
		Path:   strings.TrimRight(bp.Path, "/") + path,
	})}
}
