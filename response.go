package fastapi

import (
	"iter"
	"net/http"
)

// Responder is a response that writes itself (Starlette: Response.__call__). A
// handler whose result is a Responder bypasses the response model; headers and
// status set on an injected *Response are not merged into it (FastAPI
// behaviour).
//
// WriteResponse must not write anything before it knows it can succeed: an
// error returned before the first write is handled like a handler error (500
// unless an exception handler matches); an error after the first write is
// logged and the connection is aborted.
type Responder interface {
	WriteResponse(w http.ResponseWriter, r *http.Request) error
}

// ResponderFunc adapts a function to Responder. Wrap any http.Handler with
// ResponderFunc(func(w, r) error { h.ServeHTTP(w, r); return nil }).
type ResponderFunc func(w http.ResponseWriter, r *http.Request) error

// WriteResponse implements Responder.
func (f ResponderFunc) WriteResponse(w http.ResponseWriter, r *http.Request) error { return f(w, r) }

// ResponseClassType is the constraint of ResponseClass. It is implemented with a
// value receiver by JSONResponse, HTMLResponse, PlainTextResponse, Response,
// StreamingResponse and EventSourceResponse, and can be implemented by
// user-defined response types (FastAPI: custom response classes).
type ResponseClassType interface {
	ResponseClass() ResponseClassInfo
}

// ResponseClassInfo describes a response class.
type ResponseClassInfo struct {
	// MediaType is set on rendered responses and documented in OpenAPI.
	MediaType string
	// Render converts a non-Responder handler result into a response of this
	// class. The built-in classes leave it nil and use the framework's
	// rendering (response-model JSON for JSONResponse, strings for
	// HTMLResponse and PlainTextResponse, streams for the streaming classes).
	Render func(status int, content any) (Responder, error)
}

// Response is a response with a raw body (Starlette: Response). A field of type
// *Response in an input struct receives a temporary response whose status,
// headers and cookies are applied to the final response (FastAPI: a Response
// parameter).
type Response struct {
	// StatusCode is the status; 0 means "not set".
	StatusCode int
	// Content is the body.
	Content []byte
	// MediaType is the Content-Type media type.
	MediaType string
	// Headers are additional headers.
	Headers http.Header
	// Background runs after the response is sent.
	Background *BackgroundTasks
}

// NewResponse returns a *Response with the given status, body and media type.
func NewResponse(status int, content []byte, mediaType string) *Response {
	return &Response{StatusCode: status, Content: content, MediaType: mediaType}
}

// SetCookie adds a Set-Cookie header (Starlette: set_cookie). An empty Path
// becomes "/" and an unset SameSite becomes Lax, as in Starlette.
func (r *Response) SetCookie(c *http.Cookie) { panic(notImplemented) }

// DeleteCookie expires a cookie (Starlette: delete_cookie).
func (r *Response) DeleteCookie(name, path, domain string) { panic(notImplemented) }

// WriteResponse implements Responder.
func (r *Response) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// ResponseClass implements ResponseClassType.
func (Response) ResponseClass() ResponseClassInfo { return ResponseClassInfo{} }

// JSONResponse renders Content as compact JSON (Starlette: JSONResponse). NaN and
// infinities are an error, as with Starlette's allow_nan=False.
type JSONResponse struct {
	StatusCode int
	Content    any
	Headers    http.Header
	Background *BackgroundTasks
}

// NewJSONResponse returns a *JSONResponse.
func NewJSONResponse(status int, content any) *JSONResponse {
	return &JSONResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder.
func (r *JSONResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// ResponseClass implements ResponseClassType.
func (JSONResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "application/json"}
}

// HTMLResponse renders an HTML string (Starlette: HTMLResponse).
type HTMLResponse struct {
	StatusCode int
	Content    string
	Headers    http.Header
	Background *BackgroundTasks
}

// NewHTMLResponse returns an *HTMLResponse.
func NewHTMLResponse(status int, content string) *HTMLResponse {
	return &HTMLResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder.
func (r *HTMLResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// ResponseClass implements ResponseClassType.
func (HTMLResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "text/html"}
}

// PlainTextResponse renders a text string (Starlette: PlainTextResponse).
type PlainTextResponse struct {
	StatusCode int
	Content    string
	Headers    http.Header
	Background *BackgroundTasks
}

// NewPlainTextResponse returns a *PlainTextResponse.
func NewPlainTextResponse(status int, content string) *PlainTextResponse {
	return &PlainTextResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder.
func (r *PlainTextResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// ResponseClass implements ResponseClassType.
func (PlainTextResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "text/plain"}
}

// RedirectResponse redirects to URL (Starlette: RedirectResponse). A zero
// StatusCode means 307.
type RedirectResponse struct {
	URL        string
	StatusCode int
	Headers    http.Header
	Background *BackgroundTasks
}

// NewRedirectResponse returns a *RedirectResponse with status 307.
func NewRedirectResponse(url string) *RedirectResponse {
	return &RedirectResponse{URL: url}
}

// WriteResponse implements Responder.
func (r *RedirectResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// StreamingResponse streams chunks (Starlette: StreamingResponse). The stream
// stops, and the producer's context is cancelled, when the client disconnects.
type StreamingResponse struct {
	StatusCode int
	Content    iter.Seq2[[]byte, error]
	MediaType  string
	Headers    http.Header
	Background *BackgroundTasks
}

// NewStreamingResponse returns a *StreamingResponse.
func NewStreamingResponse(content iter.Seq2[[]byte, error], mediaType string) *StreamingResponse {
	return &StreamingResponse{Content: content, MediaType: mediaType}
}

// WriteResponse implements Responder.
func (r *StreamingResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// ResponseClass implements ResponseClassType. With this class an iter.Seq result
// of []byte or string chunks is streamed untouched (FastAPI: a generator with a
// non-default response_class).
func (StreamingResponse) ResponseClass() ResponseClassInfo { return ResponseClassInfo{} }

// FileResponse sends a file with Range, ETag and Last-Modified support
// (Starlette: FileResponse).
type FileResponse struct {
	Path       string
	Filename   string
	MediaType  string
	StatusCode int
	Headers    http.Header
	Background *BackgroundTasks
}

// NewFileResponse returns a *FileResponse for path.
func NewFileResponse(path string) *FileResponse {
	return &FileResponse{Path: path}
}

// WriteResponse implements Responder.
func (r *FileResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	panic(notImplemented)
}

// EventSourceResponse is the Server-Sent Events response class (FastAPI:
// fastapi.sse.EventSourceResponse). Use it as ResponseClass[EventSourceResponse]()
// with a handler that returns iter.Seq[T] or iter.Seq2[T, error]: each item is
// sent as one event, a ": ping" comment is sent after 15 s of silence, and
// Cache-Control: no-cache and X-Accel-Buffering: no are set. Items of type
// ServerSentEvent control the event fields.
type EventSourceResponse struct{}

// ResponseClass implements ResponseClassType.
func (EventSourceResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "text/event-stream"}
}

// ServerSentEvent is one SSE event with explicit fields (FastAPI:
// fastapi.sse.ServerSentEvent). Data is JSON-encoded; RawData is sent as is;
// they are mutually exclusive.
type ServerSentEvent struct {
	Data    any
	RawData string
	Event   string
	ID      string
	// Retry is the reconnection time in milliseconds; nil omits the field.
	Retry   *int
	Comment string
}
