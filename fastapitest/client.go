package fastapitest

import (
	"context"
	"net/http"
	"testing"
)

// notImplemented is the panic value used by the P0-05 API stubs.
const notImplemented = "fastapitest: not implemented (P0-05 API stub)"

// Lifespan is implemented by handlers with startup and shutdown hooks, such as
// *fastapi.App. It matches uvicorn.Lifespan.
type Lifespan interface {
	Startup(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// Client is an in-process test client (Starlette: TestClient). Requests are
// served by calling the handler directly, without a network listener. Failed
// assertions and transport errors fail the test through t.
type Client struct {
	t testing.TB
	h http.Handler
}

// Option configures a Client.
type Option interface{ apply(c *config) }

type config struct {
	lifespan              bool
	baseURL               string
	raiseServerExceptions bool
}

type option func(c *config)

func (o option) apply(c *config) { o(c) }

// WithLifespan runs the handler's Startup before the first request and Shutdown
// in t.Cleanup (Starlette: using TestClient as a context manager).
func WithLifespan() Option { return option(func(c *config) { c.lifespan = true }) }

// BaseURL sets the base URL of requests (Starlette: base_url, default
// "http://testserver").
func BaseURL(u string) Option { return option(func(c *config) { c.baseURL = u }) }

// RaiseServerExceptions controls whether an unhandled handler error fails the
// test (true, the default, as in Starlette) or is returned as a 500 response.
func RaiseServerExceptions(raise bool) Option {
	return option(func(c *config) { c.raiseServerExceptions = raise })
}

// New returns a Client for h. If h has a Build() error method (as *fastapi.App
// does), New calls it and fails the test on error.
func New(t testing.TB, h http.Handler, opts ...Option) *Client {
	panic(notImplemented)
}

// Get sends a GET request.
func (c *Client) Get(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodGet, path, opts...)
}

// Post sends a POST request.
func (c *Client) Post(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodPost, path, opts...)
}

// Put sends a PUT request.
func (c *Client) Put(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodPut, path, opts...)
}

// Patch sends a PATCH request.
func (c *Client) Patch(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodPatch, path, opts...)
}

// Delete sends a DELETE request.
func (c *Client) Delete(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodDelete, path, opts...)
}

// Head sends a HEAD request.
func (c *Client) Head(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodHead, path, opts...)
}

// Options sends an OPTIONS request.
func (c *Client) Options(path string, opts ...RequestOption) *Response {
	return c.Request(http.MethodOptions, path, opts...)
}

// Request sends a request with any method.
func (c *Client) Request(method, path string, opts ...RequestOption) *Response {
	panic(notImplemented)
}

// WebSocketConnect opens a WebSocket session (Starlette:
// TestClient.websocket_connect). The session is closed in t.Cleanup.
func (c *Client) WebSocketConnect(path string, opts ...RequestOption) *WebSocketSession {
	panic(notImplemented)
}

// RequestOption configures one request.
type RequestOption interface{ applyRequest(r *requestConfig) }

type requestConfig struct {
	req *http.Request
}

type requestOption func(r *requestConfig)

func (o requestOption) applyRequest(r *requestConfig) { o(r) }

// Query adds a query parameter (httpx: params=).
func Query(key, value string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// Header adds a request header (httpx: headers=).
func Header(key, value string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// Cookie adds a request cookie (httpx: cookies=).
func Cookie(name, value string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// JSON sends v as a JSON body (httpx: json=).
func JSON(v any) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// Form sends a urlencoded form field; repeat it for several fields (httpx:
// data=). Combined with File it sends multipart/form-data.
func Form(key, value string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// File adds a multipart file part (httpx: files=).
func File(field, filename string, content []byte, contentType string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// Body sends raw content with the given Content-Type (httpx: content=). An
// empty contentType sends no Content-Type header.
func Body(content []byte, contentType string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// BasicAuth sets HTTP Basic credentials (httpx: auth=).
func BasicAuth(username, password string) RequestOption {
	return requestOption(func(r *requestConfig) { panic(notImplemented) })
}

// Response is a recorded response.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
	t          testing.TB
}

// Text returns the body as a string.
func (r *Response) Text() string { return string(r.Body) }

// JSON decodes the body into v and fails the test on error.
func (r *Response) JSON(v any) { panic(notImplemented) }

// AssertStatus fails the test unless the status is code.
func (r *Response) AssertStatus(code int) *Response { panic(notImplemented) }

// AssertJSON fails the test unless the body is JSON equal to want. want is a
// JSON string or a value that is marshaled first; object key order is ignored.
func (r *Response) AssertJSON(want any) *Response { panic(notImplemented) }

// AssertHeader fails the test unless header key has value.
func (r *Response) AssertHeader(key, value string) *Response { panic(notImplemented) }

// WebSocketSession is a client-side WebSocket session.
type WebSocketSession struct {
	t testing.TB
}

// SendText sends a text message.
func (s *WebSocketSession) SendText(text string) { panic(notImplemented) }

// SendBytes sends a binary message.
func (s *WebSocketSession) SendBytes(b []byte) { panic(notImplemented) }

// SendJSON sends v as JSON.
func (s *WebSocketSession) SendJSON(v any) { panic(notImplemented) }

// ReceiveText receives a text message.
func (s *WebSocketSession) ReceiveText() string { panic(notImplemented) }

// ReceiveBytes receives a binary message.
func (s *WebSocketSession) ReceiveBytes() []byte { panic(notImplemented) }

// ReceiveJSON receives a message and decodes it into v.
func (s *WebSocketSession) ReceiveJSON(v any) { panic(notImplemented) }

// Close closes the session with code.
func (s *WebSocketSession) Close(code int) { panic(notImplemented) }
