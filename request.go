package fastapi

import (
	"iter"
	"net/http"
	"net/textproto"
	"net/url"
)

// HTTPConnection is the part shared by *Request and *WebSocket (Starlette:
// HTTPConnection). A field of this type in an input struct receives the current
// request or WebSocket. Security schemes take it so that they work for both.
type HTTPConnection interface {
	// HTTPRequest returns the underlying request (the handshake request for a
	// WebSocket). Path parameters are available through PathValue.
	HTTPRequest() *http.Request
	// App returns the application that is serving the connection.
	App() *App
	// State returns the per-connection state: a shallow copy of the lifespan
	// state, plus values set during the connection (Starlette: request.state).
	State() State
	// Client returns the client address (Starlette: request.client).
	Client() Address
	// URLFor builds an absolute URL for a named route (Starlette: url_for).
	URLFor(name string, params map[string]string) (*url.URL, error)
}

// State is a bag of values (Starlette: State). The lifespan function returns the
// initial state; each request receives a shallow copy.
type State map[string]any

// Address is a network address (Starlette: Address).
type Address struct {
	Host string
	Port int
}

// Request is an HTTP request (Starlette: Request). It embeds *http.Request, so
// Method, URL, Header, Context, Cookie, PathValue and the other net/http
// accessors are available directly.
type Request struct {
	*http.Request
}

var _ HTTPConnection = (*Request)(nil)

// HTTPRequest implements HTTPConnection.
func (r *Request) HTTPRequest() *http.Request { return r.Request }

// App implements HTTPConnection.
func (r *Request) App() *App { panic(notImplemented) }

// State implements HTTPConnection.
func (r *Request) State() State { panic(notImplemented) }

// Client implements HTTPConnection.
func (r *Request) Client() Address { panic(notImplemented) }

// URLFor implements HTTPConnection.
func (r *Request) URLFor(name string, params map[string]string) (*url.URL, error) {
	panic(notImplemented)
}

// BaseURL returns the base URL including the root path (Starlette: base_url).
func (r *Request) BaseURL() *url.URL { panic(notImplemented) }

// QueryParams returns the query parameters (Starlette: query_params).
func (r *Request) QueryParams() url.Values { panic(notImplemented) }

// PathParams returns the matched path parameters (Starlette: path_params).
func (r *Request) PathParams() map[string]string { panic(notImplemented) }

// BodyBytes reads and caches the whole body (Starlette: await request.body()).
// The body is read through the active body-size limit.
func (r *Request) BodyBytes() ([]byte, error) { panic(notImplemented) }

// JSON decodes the body as JSON into v (Starlette: await request.json()).
func (r *Request) JSON(v any) error { panic(notImplemented) }

// Stream iterates the body in chunks without caching it (Starlette:
// request.stream()).
func (r *Request) Stream() iter.Seq2[[]byte, error] { panic(notImplemented) }

// FormData parses a urlencoded or multipart body with the route's form limits
// (Starlette: await request.form()). Uploaded files are closed when the request
// finishes.
func (r *Request) FormData() (*FormData, error) { panic(notImplemented) }

// IsDisconnected reports whether the client has gone away (Starlette:
// await request.is_disconnected()).
func (r *Request) IsDisconnected() bool { panic(notImplemented) }

// FormData is a parsed form (Starlette: FormData).
type FormData struct {
	values url.Values
	files  map[string][]*UploadFile
}

// Value returns the first value of key.
func (f *FormData) Value(key string) (string, bool) { panic(notImplemented) }

// Values returns all values of key.
func (f *FormData) Values(key string) []string { panic(notImplemented) }

// File returns the first file of key.
func (f *FormData) File(key string) (*UploadFile, bool) { panic(notImplemented) }

// Files returns all files of key.
func (f *FormData) Files(key string) []*UploadFile { panic(notImplemented) }

// Close closes every uploaded file.
func (f *FormData) Close() error { panic(notImplemented) }

// UploadFile is an uploaded file (FastAPI: UploadFile). Contents up to 1 MiB are
// kept in memory, larger contents are spooled to a temporary file. It
// implements io.ReadSeekCloser. In an input struct, use it with the file tag:
// `file:"upload"`.
type UploadFile struct {
	// Filename is the client-supplied file name (may be empty).
	Filename string
	// Size is the size in bytes.
	Size int64
	// Header holds the part headers.
	Header textproto.MIMEHeader
}

// ContentType returns the part's Content-Type (FastAPI: content_type).
func (f *UploadFile) ContentType() string { return f.Header.Get("Content-Type") }

// Read implements io.Reader.
func (f *UploadFile) Read(p []byte) (int, error) { panic(notImplemented) }

// Seek implements io.Seeker.
func (f *UploadFile) Seek(offset int64, whence int) (int64, error) { panic(notImplemented) }

// Close implements io.Closer.
func (f *UploadFile) Close() error { panic(notImplemented) }

// ReadAll reads the whole file from the start and restores the position.
func (f *UploadFile) ReadAll() ([]byte, error) { panic(notImplemented) }
