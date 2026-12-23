package middleware

import (
	"net/http"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

const enforceDomainWildcard = "Domain wildcard patterns must be like '*.example.com'."

type trustedHostConfig struct {
	wwwRedirect bool
}

// TrustedHostOption configures [TrustedHost].
type TrustedHostOption func(*trustedHostConfig)

// TrustedHostWWWRedirect sets whether a request for "example.com" is redirected to
// "www.example.com" when only the latter is allowed (Starlette: www_redirect; the default
// is true).
func TrustedHostWWWRedirect(redirect bool) TrustedHostOption {
	return func(c *trustedHostConfig) { c.wwwRedirect = redirect }
}

// TrustedHost returns the middleware that refuses a request whose Host header is not one
// of allowedHosts, with 400 "Invalid host header" (FastAPI:
// fastapi.middleware.trustedhost.TrustedHostMiddleware, which is Starlette's), a guard
// against HTTP Host header attacks.
//
// A pattern is a host name, compared without regard to case and without the port
// ("example.com", "[::1]"), "*.example.com" for any subdomain of it (not example.com itself),
// or "*" for any host. To allow any host pass []string{"*"} explicitly: a nil or empty
// allowedHosts panics, so that a list read from the environment or a file that turns out empty
// cannot silently allow everything (Starlette's None allows any host and its [] none, neither of
// which is a configuration anyone wants by accident). When a request for "example.com" is refused and
// "www.example.com" is allowed, the answer is a 307 redirect to the same URL on the www host
// (see [TrustedHostWWWRedirect]).
//
// The Host header must be a host name, an IPv4 address or a bracketed IPv6 address (or an
// IPvFuture literal), with an optional port of at most 65535; anything else, such as a path, a
// query, "@", spaces, a bad IPv6 address, a missing Host header, or a byte above 0x7f,
// is invalid. The header that is checked is the one the server passed, not
// X-Forwarded-Host: put a proxy-headers layer before this one if the Host comes from a proxy.
//
// It applies to WebSocket handshakes too. A pattern in which "*" is anywhere but at the start
// (as "*.") makes TrustedHost panic, as Starlette's assert does.
//
// If allowedHosts contains "*" the middleware lets everything through without looking at the
// Host header at all (Starlette's allow_any).
func TrustedHost(allowedHosts []string, opts ...TrustedHostOption) fastapi.Middleware {
	cfg := trustedHostConfig{wwwRedirect: true}
	for _, o := range opts {
		o(&cfg)
	}
	if len(allowedHosts) == 0 {
		panic(`middleware.TrustedHost: allowedHosts is empty; pass []string{"*"} to allow any host`)
	}
	t := &trustedHost{wwwRedirect: cfg.wwwRedirect, patterns: make([]string, len(allowedHosts))}
	for i, p := range allowedHosts {
		if strings.Contains(p[min(1, len(p)):], "*") {
			panic("middleware.TrustedHost: " + enforceDomainWildcard)
		}
		if strings.HasPrefix(p, "*") && p != "*" && !strings.HasPrefix(p, "*.") {
			panic("middleware.TrustedHost: " + enforceDomainWildcard)
		}
		t.patterns[i] = asciiLower(p)
		if p == "*" {
			t.allowAny = true
		}
	}
	return func(next http.Handler) http.Handler {
		if t.allowAny {
			return next
		}
		return &trustedHostHandler{t: t, next: next}
	}
}

type trustedHost struct {
	patterns    []string
	allowAny    bool
	wwwRedirect bool
}

type trustedHostHandler struct {
	t    *trustedHost
	next http.Handler
}

func (h *trustedHostHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t := h.t
	host, ok := parseHost(r.Host)
	if !ok {
		plainText(w, http.StatusBadRequest, "Invalid host header")
		return
	}
	host = asciiLower(host)
	foundWWW := false
	for _, pattern := range t.patterns {
		if host == pattern || (strings.HasPrefix(pattern, "*") && strings.HasSuffix(host, pattern[1:])) {
			h.next.ServeHTTP(w, r)
			return
		}
		if "www."+host == pattern {
			foundWWW = true
		}
	}
	if !foundWWW || !t.wwwRedirect {
		plainText(w, http.StatusBadRequest, "Invalid host header")
		return
	}
	ws := isWebSocketUpgrade(r)
	u := urlx.Split(conninfo.AbsoluteURL(r, conninfo.Of(r), ws).String())
	u.Netloc = "www." + u.Netloc
	_ = fastapi.NewRedirectResponse(urlx.Unsplit(u)).WriteResponse(w, r)
}

// parseHost is starlette._utils.parse_host_header for the Host header h: the host, with
// the brackets of an IP literal, and false if h is not a valid header or its port is above
// 65535 (urlx.ParseHostHeader, which also refuses every byte above 0x7f).
func parseHost(h string) (host string, ok bool) {
	authority, ok := urlx.ParseHostHeader(h)
	if !ok {
		return "", false
	}
	if strings.HasPrefix(authority, "[") {
		return authority[:strings.IndexByte(authority, ']')+1], true
	}
	if i := strings.LastIndexByte(authority, ':'); i >= 0 {
		return authority[:i], true
	}
	return authority, true
}
