package uvicorn

import (
	"crypto/tls"
	"net/http"
	"time"
)

// HTTP2Requirer is implemented by handlers that only work over HTTP/2, such as a
// gRPC service mounted next to the REST routes. When RequiresHTTP2 returns true
// (it is asked after Build, so it may depend on what Build registered) the
// server enables HTTP/2 as if Config.HTTP2 were set: h2 in the ALPN of a TLS
// listener, and prior-knowledge h2c on a cleartext one. uvicorn has no
// counterpart: its --http2 is a flag and an application cannot ask for it.
//
// The server looks for the marker on the handler it is given and, through
// "Unwrap() http.Handler" methods (at most maxUnwrapDepth levels), on the
// handlers it wraps, so a middleware that wraps the application and exposes
// Unwrap does not hide it. A wrapper without Unwrap does: pass Config.HTTP2
// explicitly then. The marker only turns HTTP/2 on: Config.HTTP2 is on whatever
// the handler says, and RequiresHTTP2 returning false does not turn it off.
//
// If the TLS configuration cannot serve HTTP/2 (--ssl-ciphers without an ECDHE
// AES-128-GCM suite, or --ssl-version below TLS 1.2) the server does not start,
// where Config.HTTP2 alone only logs a warning and serves HTTP/1.1.
type HTTP2Requirer interface {
	RequiresHTTP2() bool
}

// HTTP/2 settings (net/http: http.HTTP2Config). The server has no option for
// them: uvicorn's HTTP/2 implementation uses its library's defaults, and so
// does net/http except where a value is spelled out here to pin it.
const (
	// http2MaxConcurrentStreams is net/http's default (the RFC 9113 advice is
	// "no smaller than 100").
	http2MaxConcurrentStreams = 250
	// http2MaxReadFrameSize is the largest frame the server accepts, net/http's
	// default (the protocol minimum, 16 KiB, makes uploads slow).
	http2MaxReadFrameSize = 1 << 20
	// http2SendPingTimeout is how long a connection may be silent before the
	// server pings it, and http2PingTimeout how long it then waits for the
	// answer before it closes the connection. net/http does not ping by default,
	// so a client that vanished without a FIN would hold its streams for ever.
	http2SendPingTimeout = 30 * time.Second
	http2PingTimeout     = 15 * time.Second
)

// http2Config is the HTTP/2 configuration of the server.
func http2Config() *http.HTTP2Config {
	return &http.HTTP2Config{
		MaxConcurrentStreams: http2MaxConcurrentStreams,
		MaxReadFrameSize:     http2MaxReadFrameSize,
		SendPingTimeout:      http2SendPingTimeout,
		PingTimeout:          http2PingTimeout,
	}
}

// setProtocols chooses the protocols of srv explicitly, because net/http's
// default offers h2 on every TLS listener. Like uvicorn, HTTP/1.1 is all there
// is unless HTTP/2 is on (Config.HTTP2 or an HTTP2Requirer); then a TLS
// listener offers h2 and http/1.1 by ALPN, and a cleartext one serves h2c with
// prior knowledge next to HTTP/1.1 ("Upgrade: h2c" is not supported, as in
// uvicorn: such a request is served as HTTP/1.1).
func setProtocols(srv *http.Server, tlsOn, http2 bool) {
	var p http.Protocols
	p.SetHTTP1(true)
	p.SetHTTP2(http2) // only a TLS listener looks at it
	p.SetUnencryptedHTTP2(http2 && !tlsOn)
	srv.Protocols = &p
}

// maxUnwrapDepth bounds the walk along Unwrap, so that a handler whose Unwrap
// returns itself cannot loop for ever.
const maxUnwrapDepth = 32

// requiresHTTP2 reports whether h, or a handler it wraps (see HTTP2Requirer),
// requires HTTP/2.
func requiresHTTP2(h http.Handler) bool {
	for range maxUnwrapDepth {
		if r, ok := h.(HTTP2Requirer); ok && r.RequiresHTTP2() {
			return true
		}
		u, ok := h.(interface{ Unwrap() http.Handler })
		if !ok {
			return false
		}
		if h = u.Unwrap(); h == nil {
			return false
		}
	}
	return false
}

// planHTTP2 decides whether the server speaks HTTP/2: Config.HTTP2, or a handler
// that requires it. tlsCfg is the TLS configuration, nil for a cleartext
// listener. A TLS configuration that cannot do HTTP/2 turns it off with a warning,
// or is an error when the handler requires it.
func (c Config) planHTTP2(h http.Handler, tlsCfg *tls.Config, lg *logger) (bool, error) {
	required := requiresHTTP2(h)
	if !c.HTTP2 && !required {
		return false, nil
	}
	if tlsCfg != nil {
		if problem := http2TLSProblem(tlsCfg); problem != "" {
			if required {
				return false, &ConfigError{Msg: "the application requires HTTP/2, but " + problem}
			}
			lg.warnf("HTTP/2 over TLS is disabled: %s; serving HTTP/1.1", problem)
			return false, nil
		}
	}
	if required && !c.HTTP2 {
		lg.infof("HTTP/2 enabled: the application requires it")
	}
	return true, nil
}
