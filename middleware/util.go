package middleware

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// isWebSocketUpgrade reports whether r is a WebSocket handshake: Starlette
// middleware see these as the scope type "websocket" and most of them let them pass.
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

// informational reports whether a WriteHeader code sends an interim response (1xx
// but 101): ASGI's "http.response.early_hint" is a message of its own that the
// middleware pass on.
func informational(code int) bool {
	return code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols
}

// The one-element slices that responses share (capacity 1, so that Header.Add reallocates;
// nothing may assign to an element).
var (
	sharedVaryOrigin         = []string{"Origin"}[:1:1]
	sharedVaryAcceptEncoding = []string{"Accept-Encoding"}[:1:1]
	sharedGzip               = []string{"gzip"}[:1:1]
)

// addVary is MutableHeaders.add_vary_header: all the Vary values of the response
// become one, with value appended. shared is []string{value}, used when there was no Vary.
func addVary(h http.Header, value string, shared []string) {
	switch vals := h["Vary"]; len(vals) {
	case 0:
		h["Vary"] = shared
	case 1:
		h["Vary"] = []string{vals[0] + ", " + value}
	default:
		h["Vary"] = []string{strings.Join(vals, ", ") + ", " + value}
	}
}

// first returns the first value of a header, like Headers.get.
func first(vals []string) (string, bool) {
	if len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

// hasCTL reports whether s holds a byte that cannot be in a header value (a
// control character other than a tab, or DEL). The net/http server never delivers
// such a request header; the check keeps a value that did not come from it (a
// handler called directly, a test) from being copied into a response header.
func hasCTL(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 && c != '\t' || c == 0x7f {
			return true
		}
	}
	return false
}

// pySpace reports whether the byte, read as a Latin-1 code point, is removed by
// Python's str.strip(): headers are decoded as Latin-1 in ASGI.
func pySpace(c byte) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, ' ', 0x85, 0xa0:
		return true
	}
	return false
}

// pyStrip is s.strip() of Python for a Latin-1 string.
func pyStrip(s string) string {
	for s != "" && pySpace(s[0]) {
		s = s[1:]
	}
	for s != "" && pySpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// asciiLower lower-cases the ASCII letters of s; it does not allocate when there
// is nothing to change.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; 'A' <= c && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if 'A' <= b[j] && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// plainText writes a PlainTextResponse: the status, Content-Type
// "text/plain; charset=utf-8", Content-Length and the body (on top of the headers
// already in w.Header()).
func plainText(w http.ResponseWriter, status int, body string) {
	h := w.Header()
	h["Content-Type"] = []string{"text/plain; charset=utf-8"}
	h["Content-Length"] = []string{strconv.Itoa(len(body))}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// flush flushes w, going through the wrappers that have Unwrap (what
// http.ResponseController does, without allocating).
func flush(w http.ResponseWriter) error {
	for {
		switch f := w.(type) {
		case interface{ FlushError() error }:
			return f.FlushError()
		case http.Flusher:
			f.Flush()
			return nil
		case interface{ Unwrap() http.ResponseWriter }:
			w = f.Unwrap()
		default:
			return http.ErrNotSupported
		}
	}
}

// writerOnly hides the other methods of a ResponseWriter, so that io.Copy does
// not call ReadFrom again.
type writerOnly struct{ io.Writer }

// readFrom is io.ReaderFrom for a wrapper around w: it keeps sendfile when w has
// ReadFrom.
func readFrom(w http.ResponseWriter, r io.Reader) (int64, error) {
	if rf, ok := w.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(writerOnly{w}, r)
}

var errNoHijack = errors.New("middleware: the response writer cannot be hijacked")
