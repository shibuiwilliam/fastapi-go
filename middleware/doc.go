// Package middleware provides the standard middleware of Starlette and FastAPI as
// plain net/http middleware, func(http.Handler) http.Handler (the type
// [fastapi.Middleware]): CORS, GZip, trusted host and HTTPS redirect.
//
//	app.AddMiddleware(middleware.CORS(middleware.CORSAllowOrigins("https://example.org")))
//
// A middleware added later is outside the ones added before it (App.AddMiddleware),
// and every one of them is outside the exception handlers of the App, so the CORS
// headers and the compression are also applied to the responses of errors, 404 and
// 422 included.
//
// Starlette's middleware are ASGI middleware that ignore everything but "http"
// connections (and, for the host and HTTPS checks, "websocket" ones). The same here: a
// WebSocket handshake passes CORS and GZip untouched, and is checked by TrustedHost and
// redirected by HTTPSRedirect, as in Starlette.
//
// The ResponseWriter that a middleware here passes down is taken from a pool and goes back
// to it when the handler returns: nothing may write to it after the handler has returned (a
// goroutine that outlives the request, for instance), which would use a writer that is no longer
// there (a nil pointer panic) or, worse, another request's.
//
// The expected behavior of each middleware was recorded from Starlette (reference commit a82d635; see
// testdata/gen_golden.py) and the tests compare against it. The deliberate differences
// are listed in docs/compat.md.
package middleware
