package middleware

import (
	"net/http"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// HTTPSRedirect returns the middleware that redirects every http request to https, and
// every ws handshake to wss, with 307 (FastAPI: fastapi.middleware.httpsredirect.
// HTTPSRedirectMiddleware, which is Starlette's). The 307 keeps the method and the body for
// the client to repeat.
//
// The new URL is the request URL (the Host header if it is valid, the address the server was
// reached at if not) with the scheme replaced; the port is kept unless it is 80 or 443, which
// are dropped, as are the userinfo and the case of the host name. The standard ports are not
// translated: "http://example.com:8080/" becomes "https://example.com:8080/". A request with
// no Host and no server address gets 400 "Invalid host header".
//
// What the middleware sees as the scheme is the one of the connection (TLS or not) unless a
// proxy-headers layer outside of it has replaced it, so behind a TLS-terminating proxy put
// that layer first (X-Forwarded-Proto is not read here).
//
// Starlette has the host of an IPv6 address with a port of 80 or 443 lose its brackets
// ("https://::1/"), which is not a URL; here the brackets stay.
func HTTPSRedirect() fastapi.Middleware {
	return func(next http.Handler) http.Handler {
		return &httpsRedirect{next: next}
	}
}

type httpsRedirect struct{ next http.Handler }

func (h *httpsRedirect) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws := isWebSocketUpgrade(r)
	ci := conninfo.Of(r)
	scheme := conninfo.RequestScheme(r, ci, ws)
	if scheme != "http" && scheme != "ws" {
		h.next.ServeHTTP(w, r)
		return
	}
	u := urlx.Split(conninfo.AbsoluteURL(r, ci, ws).String())
	if u.Netloc == "" {
		plainText(w, http.StatusBadRequest, "Invalid host header")
		return
	}
	if scheme == "ws" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "https"
	}
	if port, ok := urlx.Port(u.Netloc); ok && (port == 80 || port == 443) {
		host := urlx.Hostname(u.Netloc)
		if strings.HasPrefix(u.Netloc, "[") {
			host = "[" + host + "]"
		}
		u.Netloc = host
	}
	resp := fastapi.NewRedirectResponse(urlx.Unsplit(u))
	resp.StatusCode = http.StatusTemporaryRedirect
	_ = resp.WriteResponse(w, r)
}
