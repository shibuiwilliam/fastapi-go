package responses

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/http"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/respx"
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
//
// The one exception is *BackgroundError: the response classes run their
// Background tasks after the response has been written and flushed, and
// return a task's failure as a *BackgroundError. The response is already
// delivered, so callers must only log it and must not abort the connection.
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
	//
	// content is what FastAPI's serialize_response returns: the result after the
	// response model (include, exclude and the other options applied) or, without
	// one, after jsonable_encoder. It is built from nil, bool, string, int64 (or
	// *big.Int beyond it), float64, []any and *schema.Object for an object; the
	// members of a *schema.Object are in the order they were written (struct
	// fields in declaration order, map keys sorted), as a Python dict keeps its
	// insertion order. status is the status the response will have (the injected
	// Response's, else the route's, else 0).
	Render func(status int, content any) (Responder, error)
	// StatusCode is the status the class gives a response when the route sets none
	// (FastAPI: the default of the status_code parameter of the class constructor,
	// which OpenAPI documents: 307 for RedirectResponse). 0 means 200.
	StatusCode int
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

// WriteResponse implements Responder. It writes the status (200 when
// StatusCode is 0), Headers, the computed Content-Length and Content-Type
// (see below), and Content, and then runs Background.
//
// As in Starlette's Response.init_headers, Content-Length is the length of
// Content unless Headers has a Content-Length or the status is below 200, 204
// or 304; Content-Type is MediaType, with "; charset=utf-8" appended for
// "text/*" types that name no charset, unless Headers has a Content-Type. The
// body is not sent for 1xx, 204, 205 and 304 (Content-Length is "0" for 205).
// WriteResponse does not modify the receiver, so a Response may be written
// more than once and from several goroutines.
//
// The status must be 100..999 and not an interim 1xx other than 101 (those
// cannot be a final response); otherwise an error is returned before anything
// is written. Starlette accepts any status.
func (r *Response) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	return writeOut(w, req, &Outgoing{
		Status: r.StatusCode, Body: r.Content, ContentType: mediaTypeHeader(r.MediaType),
		Headers: r.Headers, Background: r.Background,
	})
}

// ResponseClass implements ResponseClassType.
func (Response) ResponseClass() ResponseClassInfo { return ResponseClassInfo{} }

// JSONResponse renders Content as compact JSON (Starlette: JSONResponse). NaN and
// infinities are an error, as with Starlette's allow_nan=False.
type JSONResponse struct {
	// StatusCode is the status of the response; 0 means 200 (Starlette: status_code).
	StatusCode int
	// Content is the value rendered as JSON (Starlette: content).
	Content any
	// MediaType overrides the default application/json (Starlette: media_type=). A
	// "text/*" type without a charset gets "; charset=utf-8".
	MediaType string
	// Headers are added to the response (Starlette: headers).
	Headers http.Header
	// Background are the tasks run after the response was sent (Starlette: background).
	Background *BackgroundTasks
}

// NewJSONResponse returns a *JSONResponse.
func NewJSONResponse(status int, content any) *JSONResponse {
	return &JSONResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder. Content is rendered with the framework's
// JSON codec (compact separators, no ASCII escaping, no HTML escaping); an
// error such as NaN or an unsupported type is returned before anything is
// written. Content-Type is MediaType, default "application/json". Header and status rules are those of Response.WriteResponse.
func (r *JSONResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	body, err := jsonx.Marshal(r.Content)
	if err != nil {
		return fmt.Errorf("fastapi: render JSONResponse: %w", err)
	}
	return writeOut(w, req, &Outgoing{
		Status: r.StatusCode, Body: body, ContentType: mediaTypeHeader(cmp.Or(r.MediaType, "application/json")),
		Headers: r.Headers, Background: r.Background,
	})
}

// ResponseClass implements ResponseClassType.
func (JSONResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "application/json"}
}

// HTMLResponse renders an HTML string (Starlette: HTMLResponse).
type HTMLResponse struct {
	// StatusCode is the status of the response; 0 means 200 (Starlette: status_code).
	StatusCode int
	// Content is the body (Starlette: content).
	Content string
	// MediaType overrides the default text/html (Starlette: media_type=). A
	// "text/*" type without a charset gets "; charset=utf-8".
	MediaType string
	// Headers are added to the response (Starlette: headers).
	Headers http.Header
	// Background are the tasks run after the response was sent (Starlette: background).
	Background *BackgroundTasks
}

// NewHTMLResponse returns an *HTMLResponse.
func NewHTMLResponse(status int, content string) *HTMLResponse {
	return &HTMLResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder; Content-Type is MediaType, default
// "text/html; charset=utf-8". See Response.WriteResponse for the rules.
func (r *HTMLResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	return writeOut(w, req, &Outgoing{
		Status: r.StatusCode, Text: r.Content, ContentType: mediaTypeHeader(cmp.Or(r.MediaType, "text/html")),
		Headers: r.Headers, Background: r.Background,
	})
}

// ResponseClass implements ResponseClassType.
func (HTMLResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "text/html"}
}

// PlainTextResponse renders a text string (Starlette: PlainTextResponse).
type PlainTextResponse struct {
	// StatusCode is the status of the response; 0 means 200 (Starlette: status_code).
	StatusCode int
	// Content is the body (Starlette: content).
	Content string
	// MediaType overrides the default text/plain (Starlette: media_type=). A
	// "text/*" type without a charset gets "; charset=utf-8".
	MediaType string
	// Headers are added to the response (Starlette: headers).
	Headers http.Header
	// Background are the tasks run after the response was sent (Starlette: background).
	Background *BackgroundTasks
}

// NewPlainTextResponse returns a *PlainTextResponse.
func NewPlainTextResponse(status int, content string) *PlainTextResponse {
	return &PlainTextResponse{StatusCode: status, Content: content}
}

// WriteResponse implements Responder; Content-Type is MediaType, default
// "text/plain; charset=utf-8". See Response.WriteResponse for the rules.
func (r *PlainTextResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	return writeOut(w, req, &Outgoing{
		Status: r.StatusCode, Text: r.Content, ContentType: mediaTypeHeader(cmp.Or(r.MediaType, "text/plain")),
		Headers: r.Headers, Background: r.Background,
	})
}

// ResponseClass implements ResponseClassType.
func (PlainTextResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{MediaType: "text/plain"}
}

// RedirectResponse redirects to URL (Starlette: RedirectResponse). A zero
// StatusCode means 307.
type RedirectResponse struct {
	// URL is the target, sent as the Location header (Starlette: url).
	URL string
	// StatusCode is the status of the response; 0 means 307 (Starlette: status_code).
	StatusCode int
	// Headers are added to the response (Starlette: headers).
	Headers http.Header
	// Background are the tasks run after the response was sent (Starlette: background).
	Background *BackgroundTasks
}

// NewRedirectResponse returns a *RedirectResponse with status 307.
func NewRedirectResponse(url string) *RedirectResponse {
	return &RedirectResponse{URL: url}
}

// WriteResponse implements Responder. The Location header is URL
// percent-encoded as urllib.parse.quote(url, safe=":/%#?=@[]!$&'()*+,;") does,
// so already-encoded input is not double-encoded; it replaces any Location in
// Headers; an empty URL gives an empty Location header, as in Starlette. The
// body is empty (Content-Length: 0) and there is no Content-Type.
func (r *RedirectResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	status := r.StatusCode
	if status == 0 {
		status = http.StatusTemporaryRedirect
	}
	return writeOut(w, req, &Outgoing{
		Status: status, Redirect: true, Location: respx.QuoteLocation(r.URL),
		Headers: r.Headers, Background: r.Background,
	})
}

// ResponseClass implements ResponseClassType. As a response class, RedirectResponse
// redirects to the string that the handler returns (FastAPI: response_class=
// RedirectResponse); the default status is 307 and OpenAPI documents no content.
func (RedirectResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{
		StatusCode: http.StatusTemporaryRedirect,
		Render: func(status int, content any) (Responder, error) {
			url, ok := content.(string)
			if !ok {
				return nil, fmt.Errorf("RedirectResponse as a response class needs a string URL, got %T", content)
			}
			return &RedirectResponse{URL: url, StatusCode: status}, nil
		},
	}
}

// StreamingResponse streams chunks (Starlette: StreamingResponse). Each chunk
// is written as soon as Content yields it, and flushed when enough has piled up
// or Content has nothing ready (see WriteResponse). The stream stops, and
// Content's iteration is ended (its yield returns false), when the client
// disconnects. See WriteResponse for the full contract and StreamChunks,
// StreamChunksErr and StreamReader for adapters from iter.Seq and io.Reader.
type StreamingResponse struct {
	// StatusCode is the status; 0 means 200.
	StatusCode int
	// Content yields the body chunks. A non-nil error ends the stream. The
	// iteration runs in its own goroutine and must stop when its yield
	// returns false or when the request context is cancelled.
	Content iter.Seq2[[]byte, error]
	// MediaType is the Content-Type media type; "" sends none (Starlette: the
	// base class has no media_type). A "text/*" type without a charset gets
	// "; charset=utf-8".
	MediaType string
	// Headers are additional headers.
	Headers http.Header
	// Background runs after the last chunk was sent.
	Background *BackgroundTasks
}

// NewStreamingResponse returns a *StreamingResponse with status 200.
func NewStreamingResponse(content iter.Seq2[[]byte, error], mediaType string) *StreamingResponse {
	return &StreamingResponse{Content: content, MediaType: mediaType}
}

// ResponseClass implements ResponseClassType. With this class an iter.Seq result
// of []byte or string chunks is streamed untouched (FastAPI: a generator with a
// non-default response_class).
func (StreamingResponse) ResponseClass() ResponseClassInfo { return ResponseClassInfo{} }

// FileResponse sends a file with Range, ETag and Last-Modified support
// (Starlette: FileResponse). See WriteResponse for the exact behaviour.
//
// FileResponse opens Path exactly as given. It does no path sanitising: a Path
// built from request data must be checked by the caller (StaticFiles does that
// for the files it serves; Starlette's FileResponse has the same contract). Use
// NewFileResponseFS to serve a file of an fs.FS such as an embed.FS; names in
// an fs.FS cannot leave it.
type FileResponse struct {
	// Path is the file to send: an operating-system path, or the
	// slash-separated name inside FS when FS is set (Starlette: path).
	Path string
	// FS, when non-nil, is the file system Path is opened in. Files that
	// implement io.Seeker (os.File, embed.FS files) support Range requests
	// without reading the skipped bytes; other files are read through.
	FS fs.FS
	// Filename is the download name for Content-Disposition and the first
	// choice for guessing the media type (Starlette: filename). Empty sends no
	// Content-Disposition.
	Filename string
	// MediaType overrides the Content-Type guessed from Filename or Path, with
	// "application/octet-stream" as the fallback (Starlette: media_type). A
	// "text/*" type without a charset gets "; charset=utf-8".
	MediaType string
	// StatusCode is the status; 0 means 200. Range requests are only honoured
	// for 200.
	StatusCode int
	// Headers are additional headers. Content-Type, Content-Disposition,
	// Accept-Ranges, Content-Length, Last-Modified and ETag given here win over
	// the computed ones (Starlette: setdefault).
	Headers http.Header
	// Background runs after the response was sent. It does not run when a
	// Range header is rejected with 400 or 416, as in Starlette.
	Background *BackgroundTasks
	// ContentDispositionType is "attachment" (the default for 0 / "") or
	// "inline" (Starlette: content_disposition_type).
	ContentDispositionType string
	// Stat, when non-nil, is used for Content-Length, Last-Modified and ETag
	// instead of stat'ing the file (Starlette: stat_result; StaticFiles passes
	// the stat it already has). For a GET the body is still read from the
	// opened file, at most Stat.Size() bytes.
	Stat fs.FileInfo
}

// NewFileResponse returns a *FileResponse for the operating-system file path.
func NewFileResponse(path string) *FileResponse {
	return &FileResponse{Path: path}
}

// NewFileResponseFS returns a *FileResponse for the file name inside fsys, for
// example an embed.FS.
func NewFileResponseFS(fsys fs.FS, name string) *FileResponse {
	return &FileResponse{FS: fsys, Path: name}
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
// fastapi.sse.ServerSentEvent). Yield it from a handler whose response class is
// EventSourceResponse.
//
// Data is always JSON-encoded (a string is quoted: "hello" is sent as data: "hello"): a
// struct as a model is, compactly, anything else the way json.dumps writes it. Data is
// not set when it is nil, a nil pointer, a nil map or a nil slice (Python's None; an
// empty, non-nil slice is data: []). RawData is sent as the data field as it is. Data and
// RawData are mutually exclusive.
//
// Event and ID must be single lines, and ID must not contain a NUL: a line break in them
// would let a value inject fields into the stream, so Validate rejects it (the other
// line separators that Python's splitlines knows, VT, FF, U+0085, U+2028 and U+2029, are
// allowed, as in FastAPI and in the specification, which only ends a line at CR, LF and
// CRLF; a client that splits lines with a different rule may see them as breaks). Retry,
// the reconnection time in milliseconds, must not be negative. Comment may have several
// lines and is sent as comment lines, which clients ignore.
//
// A string field that is empty is not sent. FastAPI does send an empty string, and two of
// them mean something: id "" ("id: ") resets the last event ID of the client, and
// raw_data "" ("data: ") dispatches an empty message. ResetID and EmptyData say that
// (Go extensions: a string's zero value cannot). ResetID with an ID, and EmptyData with
// Data or RawData, are errors. An empty Event is not sent (a client reads "event: " as no
// name, which is what an event without the field is).
//
// Validate reports a violation; the framework calls it before it writes the event, and a
// violation ends the stream like any error of the iterator.
type ServerSentEvent struct {
	// Data is the data field, JSON-encoded (FastAPI: data).
	Data any
	// RawData is the data field as it is, without encoding (FastAPI: raw_data).
	RawData string
	// Event is the event name, the "event" field (FastAPI: event).
	Event string
	// ID is the event ID, the "id" field (FastAPI: id).
	ID string
	// Retry is the reconnection time in milliseconds; nil omits the field.
	Retry *int
	// Comment is sent as comment lines (FastAPI: comment).
	Comment string
	// ResetID sends "id: " with an empty ID, which resets the last event ID of the client
	// (FastAPI: id="").
	ResetID bool
	// EmptyData sends "data: " with an empty data, which dispatches an empty message
	// (FastAPI: raw_data="").
	EmptyData bool
}

// HasData reports whether Data is set: it is not nil, a nil pointer, a nil map or a nil
// slice (a nil interface inside another counts as nil too).
func (e *ServerSentEvent) HasData() bool {
	if e.Data == nil {
		return false
	}
	rv := reflect.ValueOf(e.Data)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		return !rv.IsNil()
	}
	return true
}

// Validate checks the event as FastAPI's ServerSentEvent model does when it is
// created: Event and ID single-line, ID without NUL, Retry not negative, and not both
// Data and RawData; and the Go fields: not ResetID with an ID, not EmptyData with Data or
// RawData.
func (e *ServerSentEvent) Validate() error {
	if strings.ContainsAny(e.Event, "\r\n") {
		return errors.New("SSE 'event' must be a single line")
	}
	if strings.Contains(e.ID, "\x00") {
		return errors.New("SSE 'id' must not contain null characters")
	}
	if strings.ContainsAny(e.ID, "\r\n") {
		return errors.New("SSE 'id' must be a single line")
	}
	if e.Retry != nil && *e.Retry < 0 {
		return errors.New("SSE 'retry' must be greater than or equal to 0")
	}
	if e.HasData() && e.RawData != "" {
		return errors.New("cannot set both 'data' and 'raw_data' on the same ServerSentEvent: " +
			"use 'data' for JSON-serialized payloads or 'raw_data' for pre-formatted strings")
	}
	if e.ResetID && e.ID != "" {
		return errors.New("cannot set both 'ID' and 'ResetID' on the same ServerSentEvent")
	}
	if e.EmptyData && (e.HasData() || e.RawData != "") {
		return errors.New("cannot set 'EmptyData' together with 'data' or 'raw_data' on the same ServerSentEvent")
	}
	return nil
}
