package fastapitest

import (
	"context"
	"encoding/base64"
	"time"
)

// Option configures a Client.
type Option interface{ apply(c *config) }

// RequestOption configures one request.
type RequestOption interface{ applyRequest(r *requestConfig) }

// SharedOption is both: given to New it sets a default for every request of the
// client, given to a request method it applies to that request only and replaces
// the default of the same kind. Header, Cookie, BasicAuth and FollowRedirects
// return it.
type SharedOption interface {
	Option
	RequestOption
}

type config struct {
	lifespan        bool
	baseURL         string
	raise           bool
	rootPath        string
	clientHost      string
	clientPort      int
	followRedirects bool
	wsTimeout       time.Duration
	req             requestConfig // defaults of the shared options
}

func defaultConfig() config {
	return config{
		lifespan:        true,
		baseURL:         "http://testserver",
		raise:           true,
		clientHost:      "testclient",
		clientPort:      50000,
		followRedirects: true,
		wsTimeout:       defaultWebSocketTimeout,
	}
}

type option func(c *config)

func (o option) apply(c *config) { o(c) }

// sharedOption applies the same change to the client defaults and to a request.
type sharedOption func(r *requestConfig)

func (o sharedOption) apply(c *config)               { o(&c.req) }
func (o sharedOption) applyRequest(r *requestConfig) { o(r) }

// WithLifespan runs the handler's Startup in New and Shutdown in t.Cleanup
// (Starlette: using TestClient as a context manager). It is the default, so
// passing it only documents the intent; see NoLifespan.
func WithLifespan() Option { return option(func(c *config) { c.lifespan = true }) }

// NoLifespan does not run Startup and Shutdown (Starlette: a TestClient that is
// not used as a context manager). Use it for an app whose lifespan you do not
// want, or to drive the lifespan yourself.
func NoLifespan() Option { return option(func(c *config) { c.lifespan = false }) }

// BaseURL sets the base URL of requests (Starlette: base_url, default
// "http://testserver"). A path in it is a prefix of every request path
// ("http://testserver/api/v1/" and "/bar" give "/api/v1/bar"). Only http and
// https are accepted. A port that is the default of the scheme is omitted from
// the Host header, as httpx does.
func BaseURL(u string) Option { return option(func(c *config) { c.baseURL = u }) }

// RaiseServerExceptions controls whether an unhandled handler error (a panic or
// an error that no exception handler handles, also one that a background task
// returns) fails the test (true, the default, as Starlette's
// raise_server_exceptions=True) or is returned as a 500 response with the errors
// in Response.ServerErrors.
func RaiseServerExceptions(raise bool) Option {
	return option(func(c *config) { c.raise = raise })
}

// RootPath sets the root path the app is served under (Starlette: root_path;
// uvicorn: --root-path). Request.RootPath returns it.
func RootPath(p string) Option { return option(func(c *config) { c.rootPath = p }) }

// ClientAddr sets the address of the client that the app sees as
// Request.Client and http.Request.RemoteAddr (Starlette: client, default
// ("testclient", 50000)).
func ClientAddr(host string, port int) Option {
	return option(func(c *config) { c.clientHost, c.clientPort = host, port })
}

// WebSocketTimeout sets how long a WebSocketSession waits for one operation (a
// receive, a send, the close handshake and the return of the handler) before it fails
// the test; the default is 30 seconds. Starlette's session waits for ever.
func WebSocketTimeout(d time.Duration) Option {
	return option(func(c *config) { c.wsTimeout = d })
}

// FollowRedirects sets whether redirects are followed (httpx: follow_redirects;
// the TestClient default is true). Given to New it is the default of the client;
// given to a request it applies to that request. At most 20 redirects are
// followed. As in httpx, 303 and 302 turn the method into GET unless it is
// HEAD, 301 turns POST into GET, and 307 and 308 keep the method and the body;
// Authorization is dropped when the origin changes, and cookies given with the
// request are not sent again.
func FollowRedirects(follow bool) SharedOption {
	return &followOption{follow}
}

type followOption struct{ follow bool }

func (f *followOption) apply(c *config)               { c.followRedirects = f.follow }
func (f *followOption) applyRequest(r *requestConfig) { v := f.follow; r.follow = &v }

// Query sets a query parameter (httpx: params=). The parameters keep their order
// and are encoded with url.QueryEscape. As in httpx they replace the query string
// of the path: Get("/p?a=1", Query("a", "2")) sends a=2, and Query("b", "1") alone
// drops a=1. To add to the query of the path, write it into the path.
func Query(key, value string) RequestOption {
	return requestOption(func(r *requestConfig) { r.query = append(r.query, pair{key, value}) })
}

// Header adds a request header (httpx: headers=). Repeating a key sends several
// values. Given to New it is a default header of the client; a header of the
// same name given to a request replaces the default for that request.
func Header(key, value string) SharedOption {
	return sharedOption(func(r *requestConfig) { r.headers = append(r.headers, pair{key, value}) })
}

// Cookie adds a request cookie (httpx: cookies=). Given to New it is a cookie of
// the client (sent while the jar keeps it, like a cookie the server set); given
// to a request it is sent with that request only and replaces a cookie of the
// same name.
func Cookie(name, value string) SharedOption {
	return sharedOption(func(r *requestConfig) { r.cookies = append(r.cookies, pair{name, value}) })
}

// JSON sends v as a JSON body (httpx: json=): compact, UTF-8 and without HTML
// escaping, with Content-Type: application/json.
func JSON(v any) RequestOption {
	return requestOption(func(r *requestConfig) { r.jsonBody = append(r.jsonBody, v) })
}

// Form sends a urlencoded form field; repeat it for several fields (httpx:
// data=). Combined with File it sends multipart/form-data.
func Form(key, value string) RequestOption {
	return requestOption(func(r *requestConfig) { r.form = append(r.form, pair{key, value}) })
}

// File adds a multipart file part (httpx: files=). An empty contentType is
// guessed from the file name (application/octet-stream if unknown).
func File(field, filename string, content []byte, contentType string) RequestOption {
	return requestOption(func(r *requestConfig) {
		r.files = append(r.files, filePart{field, filename, content, contentType})
	})
}

// Body sends raw content with the given Content-Type (httpx: content=). An
// empty contentType sends no Content-Type header.
func Body(content []byte, contentType string) RequestOption {
	return requestOption(func(r *requestConfig) {
		r.raw = append(r.raw, rawBody{content, contentType})
	})
}

// BasicAuth sets HTTP Basic credentials (httpx: auth=BasicAuth(...)). Given to
// New it is the default of the client. As in httpx the credentials replace an
// Authorization header of the same request.
func BasicAuth(username, password string) SharedOption {
	return sharedOption(func(r *requestConfig) {
		r.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
	})
}

// Context sets the context of the request, which the handler sees as
// http.Request.Context (together with the client's own values). Cancelling it
// cancels the request. The default is t.Context().
func Context(ctx context.Context) RequestOption {
	return requestOption(func(r *requestConfig) { r.ctx = ctx })
}

type requestOption func(r *requestConfig)

func (o requestOption) applyRequest(r *requestConfig) { o(r) }

var (
	_ SharedOption = sharedOption(nil)
	_ SharedOption = (*followOption)(nil)
)
