package uvicorn

import (
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

// splitForwardedAllowIPs splits the text of --forwarded-allow-ips into entries:
// a comma separated list with the blanks around each entry trimmed (uvicorn:
// proxy_headers._parse_raw_hosts). The empty text is one empty entry, which
// matches nothing.
func splitForwardedAllowIPs(s string) []string { return proxyheaders.ParseList(s) }

// trustedPeers is the set of peers that may set X-Forwarded-For and
// X-Forwarded-Proto, built from the prepared Config (uvicorn: ProxyHeadersMiddleware(
// trusted_hosts=forwarded_allow_ips)). The logic is the one of middleware.ProxyHeaders
// (internal/proxyheaders), so that the server and the middleware cannot drift apart.
//
// When the list is still what the text of the option splits to, the text is what
// counts: only the text "*" trusts everyone, and " * " (which splits to the same
// list) is a literal that no peer has, as in uvicorn. A list that the caller set
// (Config.ForwardedAllowIPs) is used as it is: ["*"] trusts everyone.
func (c Config) trustedPeers() *proxyheaders.Trusted {
	if c.forwardedText != "" && slices.Equal(proxyheaders.ParseList(c.forwardedText), c.ForwardedAllowIPs) {
		return proxyheaders.Parse(c.forwardedText)
	}
	return proxyheaders.New(c.ForwardedAllowIPs)
}

// peerHost is the host of the peer of a connection, the host that is checked
// against the trusted peers: "" for a peer with no IP address (a UNIX socket), which
// only "*" trusts (uvicorn: scope["client"] is None there). An IPv6 address keeps its
// scope id ("fe80::1%eth0"), as Python's peername does.
func peerHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return ""
	}
	return host
}

// scopeInfo is what the server tells the application about a request beyond what
// net/http reports, and what the TRACE message of the scope and the access log show:
// the root path (--root-path) and what ProxyHeadersMiddleware overrides.
type scopeInfo struct {
	rootPath  string
	scheme    string // "" when X-Forwarded-Proto did not set one
	client    string // "host:port" of the client X-Forwarded-For gave
	host      string
	port      int
	hasClient bool
}

// scope applies --root-path and --proxy-headers to r, as uvicorn does when it builds
// the scope of a request (ProxyHeadersMiddleware is the outermost layer of the app, so
// the layers inside, and the logs, see the result). It returns the request that
// handlers get: with nothing to apply (no root path, and no forwarded headers from a
// trusted peer) it is r itself and costs nothing; otherwise it is a copy whose
// context carries a conninfo.Info with the root path, the full path (scope["path"] =
// root_path + path), the scheme and the client.
func (g *httpGuard) scope(r *http.Request) (*http.Request, scopeInfo) {
	sc := scopeInfo{rootPath: g.rootPath}
	if g.proxy != nil {
		proto, xff := r.Header["X-Forwarded-Proto"], r.Header["X-Forwarded-For"]
		if len(proto) > 0 || len(xff) > 0 {
			// With --ws none the upgrade is declined: the request is HTTP, so its scheme is not a ws one.
			o := g.proxy.Resolve(peerHost(r.RemoteAddr), proto, xff, !g.wsOff && isWebSocketUpgrade(r))
			sc.scheme = o.Scheme
			if o.HasClient {
				sc.hasClient, sc.host, sc.port = true, o.Host, o.Port
				sc.client = o.Host + ":" + strconv.Itoa(o.Port) // uvicorn: "%s:%d"
			}
		}
	}
	if sc.rootPath == "" && sc.scheme == "" && !sc.hasClient {
		return r, sc
	}
	ci := &conninfo.Info{RootPath: sc.rootPath, Scheme: sc.scheme}
	if sc.rootPath != "" && r.URL != nil {
		ci.Path = sc.rootPath + r.URL.Path
	}
	if sc.hasClient {
		ci.SetClient(sc.host, sc.port)
	}
	return conninfo.With(r, ci), sc
}

// isWebSocketUpgrade reports whether r is a WebSocket handshake (uvicorn:
// _should_upgrade).
func isWebSocketUpgrade(r *http.Request) bool {
	return headerHasToken(r.Header["Upgrade"], "websocket") && headerHasToken(r.Header["Connection"], "upgrade")
}

// headerHasToken reports whether one of the comma separated lists vals holds token,
// compared case-insensitively.
func headerHasToken(vals []string, token string) bool {
	for _, v := range vals {
		for v != "" {
			var part string
			if i := strings.IndexByte(v, ','); i >= 0 {
				part, v = v[:i], v[i+1:]
			} else {
				part, v = v, ""
			}
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}
