package datastructures

import (
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/routing"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// URLPath is the result of URLPathFor (Starlette: URLPath, a str that may also hold
// a protocol and a host). Path is the path with a backslash written as "%5C" and
// a leading "//" as "/%2F", so that it cannot be parsed as an authority.
type URLPath struct {
	// Path is the path, root path excluded.
	Path string
	// Host is the host (with the port, if the host pattern has one) of a route that
	// is below a Host; empty otherwise.
	Host string
	// Protocol is "http" for an HTTP route, "websocket" for a WebSocket route and
	// "" for a mount or a host that is addressed by its own name. It decides the
	// scheme of MakeAbsoluteURL.
	Protocol string
}

// String returns the path (Starlette: str(url_path)).
func (p URLPath) String() string { return p.Path }

// MakeAbsoluteURL joins p to base (Starlette: URLPath.make_absolute_url). The
// scheme is the one of base, or, for a route with a protocol, http / https and
// ws / wss according to whether base is secure; the host replaces the host of
// base; the path is appended to the path of base, without its trailing slash.
func (p URLPath) MakeAbsoluteURL(base URL) URL {
	scheme := base.Scheme()
	switch p.Protocol {
	case "http":
		scheme = "http"
		if base.IsSecure() {
			scheme = "https"
		}
	case "websocket":
		scheme = "ws"
		if base.IsSecure() {
			scheme = "wss"
		}
	}
	bp := base.parts()
	netloc := p.Host
	if netloc == "" {
		netloc = bp.Netloc
	}
	return URL{s: urlx.Unsplit(urlx.Parts{
		Scheme: scheme,
		Netloc: netloc,
		Path:   strings.TrimRight(bp.Path, "/") + normalizeURLPath(p.Path),
	})}
}

func normalizeURLPath(path string) string { return routing.NormalizeURLPath(path) }

// NoMatchFoundError is the error of URLPathFor and of URLFor for a name that no
// route has with the given parameters (Starlette: NoMatchFound). Name is the name
// that was asked for and Params the sorted names of the parameters that were
// given.
type NoMatchFoundError = routing.NoMatchFound

// PathParamError is the error of URLPathFor for a parameter value that the
// convertor of the path refuses (Starlette: the AssertionError of
// Convertor.to_string), for example a negative number for an int parameter or an
// empty string for a str parameter.
type PathParamError = routing.ParamError
