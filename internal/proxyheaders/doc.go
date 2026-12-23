// Package proxyheaders is the logic of uvicorn's ProxyHeadersMiddleware
// (uvicorn/middleware/proxy_headers.py), with no dependency on a server or on
// net/http handlers: which peers are trusted to set X-Forwarded-For and
// X-Forwarded-Proto ([Trusted]), and what those headers say about the client and
// the scheme ([Trusted.Resolve]).
//
// It is used by middleware.ProxyHeaders (the middleware for an http.Handler) and is to be
// used by the uvicorn package for its --proxy-headers / --forwarded-allow-ips support
// (P8-09; uvicorn/forwarded.go has its own copy until then), so that the two cannot drift
// apart.
//
// Strings that come from request headers are treated as Latin-1 text, one character
// per byte, as ASGI servers hand them to uvicorn: a byte above 0x7f is a character of
// its own, and 0x85 and 0xa0 are white space that Python's str.strip removes. Nothing
// here validates that a client address is an IP address: like uvicorn, a value the
// parser does not understand is passed on as it is (the trust of a peer, on the other
// hand, is decided only by an exact match of an IP address, a network or a literal).
package proxyheaders
