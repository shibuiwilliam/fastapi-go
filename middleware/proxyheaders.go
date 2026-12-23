package middleware

import (
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

type proxyHeadersConfig struct {
	trusted *proxyheaders.Trusted
}

// ProxyHeadersOption configures [ProxyHeaders].
type ProxyHeadersOption func(*proxyHeadersConfig)

// ProxyHeadersTrustedHosts sets the peers that may set the forwarded headers, as a list
// (uvicorn: ProxyHeadersMiddleware(trusted_hosts=[...])). Each entry is an IP address
// ("127.0.0.1", "::1"; every spelling of an IPv6 address matches), a network ("10.0.0.0/8";
// an address with host bits set is not one), a literal compared as text (a UNIX socket path,
// "unix:") or the single entry "*". The entries are used as they are: a comma in one is not
// a separator (see [ProxyHeadersForwardedAllowIPs] for the comma separated text). No entries
// at all trust no peer, which makes the middleware do nothing. The default is "127.0.0.1".
//
// "*" trusts every peer, including one with no address, and so lets any client set its own
// address and scheme with a header it makes up. Use it only when the app can be reached
// through the proxy and in no other way (a UNIX socket or a firewalled port), as uvicorn's
// documentation says of --forwarded-allow-ips "*". A "*" among other entries is only a
// literal, which no peer matches.
func ProxyHeadersTrustedHosts(entries ...string) ProxyHeadersOption {
	entries = append([]string(nil), entries...)
	return func(c *proxyHeadersConfig) { c.trusted = proxyheaders.New(entries) }
}

// ProxyHeadersForwardedAllowIPs is [ProxyHeadersTrustedHosts] for the comma separated text
// of uvicorn's --forwarded-allow-ips and FORWARDED_ALLOW_IPS ("127.0.0.1, 10.0.0.0/8"): the
// entries are split at commas and trimmed. Only the whole text "*" trusts every peer. The
// empty text is one empty entry, which trusts no peer.
func ProxyHeadersForwardedAllowIPs(s string) ProxyHeadersOption {
	return func(c *proxyHeadersConfig) { c.trusted = proxyheaders.Parse(s) }
}

// ProxyHeaders returns the middleware that takes the address of the client and the scheme
// of the request from the X-Forwarded-For and X-Forwarded-Proto headers of a trusted proxy
// (uvicorn: uvicorn.middleware.proxy_headers.ProxyHeadersMiddleware, the
// implementation of --proxy-headers and --forwarded-allow-ips). The logic lives in
// internal/proxyheaders, which the uvicorn package is to use as well (P8-09), so that the two
// behave the same.
//
// When the peer of the connection (Request.Client, the RemoteAddr of the server) is
// trusted (see [ProxyHeadersTrustedHosts]; the default is 127.0.0.1 only):
//
//   - X-Forwarded-Proto, if it is http, https, ws or wss once its white space is removed
//     (the last one if there are several), replaces the scheme that Request.AbsoluteURL and
//     the other layers see. A WebSocket handshake takes the ws form of it (https gives wss).
//     Like uvicorn, an http request takes ws or wss as they are.
//   - X-Forwarded-For (all the headers are one list) gives the client: the first entry that is
//     not trusted, reading from the right, because each proxy appends the address it saw.
//     An entry may be "host", "host:port" or "[v6]:port"; the port is 0 if there is none. If
//     every entry is trusted, the first one is the client. A list that is empty, or whose chosen
//     entry is empty, leaves the client as it is. Request.Client then returns that address.
//
// The headers of a peer that is not trusted are ignored, so an ordinary client cannot choose
// its own address by sending them. The client is nothing but a string taken from a header
// of a proxy that is trusted: like uvicorn's, it is not checked to be an IP address
// (X-Forwarded-For: "unknown" gives the client host "unknown"), so do not use it to build a
// path or a query without checking, and use the address of a connection (not this one) for
// anything that must hold for a client that did not go through a proxy. A header that
// holds a very long list costs time proportional to its length, and only a trusted
// peer can have it read.
//
// Put it outside the others: it must be the last one added to the App (AddMiddleware), or wrap
// the App from outside, so that TrustedHost, HTTPSRedirect, logging and everything inside
// see the corrected scheme and client. It changes the scheme and client in the connection
// information that the framework keeps for the request (the http.Request is not changed:
// its RemoteAddr and URL stay what the server saw); the access log of the uvicorn package
// uses the corrected client when the server's own proxy support is on.
//
// It does not read X-Forwarded-Host and does not change the Host header, as uvicorn's does not.
func ProxyHeaders(opts ...ProxyHeadersOption) fastapi.Middleware {
	cfg := proxyHeadersConfig{trusted: proxyheaders.New([]string{"127.0.0.1"})}
	for _, o := range opts {
		o(&cfg)
	}
	t := cfg.trusted
	return func(next http.Handler) http.Handler {
		return &proxyHeaders{t: t, next: next}
	}
}

type proxyHeaders struct {
	t    *proxyheaders.Trusted
	next http.Handler
}

func (h *proxyHeaders) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	proto, xff := r.Header["X-Forwarded-Proto"], r.Header["X-Forwarded-For"]
	if len(proto) == 0 && len(xff) == 0 {
		h.next.ServeHTTP(w, r)
		return
	}
	ci := conninfo.Of(r)
	o := h.t.Resolve(conninfo.RequestClient(r, ci).Host, proto, xff, isWebSocketUpgrade(r))
	if o.Scheme == "" && !o.HasClient {
		h.next.ServeHTTP(w, r)
		return
	}
	if ci == nil {
		ci = &conninfo.Info{}
		r = conninfo.With(r, ci)
	}
	// The Info belongs to this request (an App makes one per request, and a layer that
	// hands the request on makes a copy first), so it is changed in place.
	if o.Scheme != "" {
		ci.Scheme = o.Scheme
	}
	if o.HasClient {
		ci.SetClient(o.Host, o.Port)
	}
	h.next.ServeHTTP(w, r)
}
