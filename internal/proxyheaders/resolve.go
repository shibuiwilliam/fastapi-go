package proxyheaders

import "strings"

// Override is what the proxy headers of a request say about the connection.
type Override struct {
	// Scheme is the new scheme of the request ("http", "https", "ws" or "wss"),
	// or "" if X-Forwarded-Proto did not set one.
	Scheme string
	// HasClient says that Host and Port are the new address of the client
	// (scope["client"]); when it is false they are zero and the client is
	// unchanged.
	HasClient bool
	Host      string
	Port      int
}

// Resolve is the body of ProxyHeadersMiddleware.__call__ for one request.
//
// client is the host of the connection's peer ("" if it has none); proto and xff are
// the values of the X-Forwarded-Proto and X-Forwarded-For headers in the order they
// were received (nil or empty if absent); websocket says that the request is a
// WebSocket handshake. If the peer is not trusted, nothing is overridden, whatever
// the headers say: that is what stops an arbitrary client from spoofing them.
//
// X-Forwarded-Proto: the last one counts, with the white space around it removed; it
// is used only if it is one of http, https, ws, wss (case-sensitively), and a
// WebSocket handshake takes the ws form of it (http becomes ws, https wss).
// X-Forwarded-For: all the headers are one list; the client is the first entry that is not
// trusted when the list is read from the right (each proxy appends the address it saw,
// so the right end is the nearest), or the first entry of the list if all of them
// are trusted, or the first one at once if everything is trusted. An entry that is
// empty after trimming gives no client: the connection's client stays. The entry
// can be "host", "host:port" or "[v6]:port" (see [ParseHostPort]).
func (t *Trusted) Resolve(client string, proto, xff []string, websocket bool) Override {
	var o Override
	if !t.Contains(client) {
		return o
	}
	if n := len(proto); n > 0 {
		o.Scheme = Scheme(proto[n-1], websocket)
	}
	if len(xff) > 0 {
		if host, port := t.ClientAddress(xff); host != "" {
			o.HasClient, o.Host, o.Port = true, host, port
		}
	}
	return o
}

// Scheme is the scheme that an X-Forwarded-Proto value stands for, "" if it is not
// one of http, https, ws, wss after stripping.
func Scheme(value string, websocket bool) string {
	switch pyStrip(value) {
	case "http":
		if websocket {
			return "ws"
		}
		return "http"
	case "https":
		if websocket {
			return "wss"
		}
		return "https"
	case "ws":
		return "ws"
	case "wss":
		return "wss"
	}
	return ""
}

// ClientAddress is _TrustedHosts.get_trusted_client_address for the values of the
// X-Forwarded-For headers (at least one): the first untrusted entry from the right,
// else the first entry. The host can be "" (see [Trusted.Resolve]).
func (t *Trusted) ClientAddress(xff []string) (host string, port int) {
	if len(xff) == 0 {
		return "", 0
	}
	if !t.always {
		// The headers are one list, "a, b" + ", " + "c": the entries of each value in
		// turn, so there is nothing to join. Read from the right.
		for i := len(xff) - 1; i >= 0; i-- {
			rest := xff[i]
			for done := false; !done; {
				entry := rest
				if j := strings.LastIndexByte(rest, ','); j >= 0 {
					entry, rest = rest[j+1:], rest[:j]
				} else {
					done = true
				}
				h, p := ParseHostPort(pyStrip(entry))
				if !t.Contains(h) {
					return h, p
				}
			}
		}
	}
	first, _, _ := strings.Cut(xff[0], ",")
	return ParseHostPort(pyStrip(first))
}

// ParseHostPort is proxy_headers._parse_host_port: a bare host, "host:port" with one
// colon, or "[host]" and "[host]:port". A value it does not understand is returned
// whole, as the host, with port 0 (so that trust checks do not normalise arbitrary
// input); an unreadable port after a bracketed host is dropped.
func ParseHostPort(value string) (host string, port int) {
	if strings.HasPrefix(value, "[") {
		end := strings.IndexByte(value, ']')
		if end == -1 {
			return value, 0
		}
		host, rest := value[1:end], value[end+1:]
		if rest == "" {
			return host, 0
		}
		if rest[0] != ':' {
			return value, 0
		}
		if p, ok := pyInt(rest[1:]); ok {
			return host, p
		}
		return host, 0
	}
	if i := strings.IndexByte(value, ':'); i >= 0 && strings.IndexByte(value[i+1:], ':') < 0 {
		if p, ok := pyInt(value[i+1:]); ok {
			return value[:i], p
		}
	}
	return value, 0
}
