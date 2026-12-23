package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// ErrStreamConsumed is returned when the body is read again after Stream already
// delivered it and it was not cached by BodyBytes (Starlette: RuntimeError("Stream
// consumed")).
var ErrStreamConsumed = errors.New("fastapi: request stream consumed")

// ErrMultipartNotImplemented is returned by [Request.FormData] for
// multipart/form-data bodies until the multipart parser is connected (P5).
var ErrMultipartNotImplemented = errors.New("fastapi: multipart/form-data parsing is not implemented yet")

// HTTPConnection is the part shared by *Request and *WebSocket (Starlette:
// HTTPConnection). A field of this type in an input struct receives the current
// request or WebSocket. Security schemes take it so that they work for both.
type HTTPConnection interface {
	// HTTPRequest returns the underlying request (the handshake request for a
	// WebSocket).
	HTTPRequest() *http.Request
	// App returns the application that is serving the connection.
	App() *App
	// State returns the per-connection state: a shallow copy of the lifespan
	// state, plus values set during the connection (Starlette: request.state).
	State() datastructures.State
	// Client returns the client address (Starlette: request.client); the zero
	// Address means unknown.
	Client() datastructures.Address
	// Headers returns the headers (Starlette: connection.headers).
	Headers() datastructures.Headers
	// QueryParams returns the query parameters (Starlette: connection.query_params).
	// Get returns the last value of a key.
	QueryParams() datastructures.QueryParams
	// CookieMap returns the cookies (Starlette: connection.cookies). It is not
	// named Cookies because http.Request.Cookies returns []*http.Cookie.
	CookieMap() map[string]string
	// AbsoluteURL returns the full URL (Starlette: connection.url). It is not named
	// URL because http.Request has a URL field.
	AbsoluteURL() datastructures.URL
	// BaseURL returns the base URL with the top level app's root path
	// (Starlette: base_url).
	BaseURL() datastructures.URL
	// PathParams returns the matched path parameters (Starlette: path_params).
	// The map must not be modified.
	PathParams() map[string]string
	// URLFor builds an absolute URL for a named route (Starlette: url_for).
	URLFor(name string, params map[string]string) (datastructures.URL, error)
}

// Request is an HTTP request (Starlette: Request). It embeds *http.Request, so
// Method, URL, Header, Context, Cookie, PathValue and the other net/http
// accessors are available directly. The additional methods follow Starlette; the
// ones whose names collide with net/http or Go are named AbsoluteURL (url),
// CookieMap (cookies), BodyBytes (body), JSON (json), FormData (form) and Stream
// (stream).
//
// The derived values (headers, query parameters, cookies, URL, body, form) are
// computed on first use and cached. A Request is meant for one goroutine at a
// time, except for Context and IsDisconnected.
type Request struct {
	*http.Request

	conn     *conninfo.Info
	connDone bool

	headers     datastructures.Headers
	headersDone bool
	query       datastructures.QueryParams
	queryDone   bool
	cookies     map[string]string
	absURL      datastructures.URL
	absDone     bool
	baseURL     datastructures.URL
	baseDone    bool
	state       datastructures.State
	emptyParams map[string]string

	body           []byte
	bodyDone       bool
	streamConsumed bool
	disconnected   atomic.Bool
	form           *datastructures.FormData
}

var _ HTTPConnection = (*Request)(nil)

// NewRequest wraps r (Starlette: Request(scope, receive)). The server wraps every
// incoming request itself; NewRequest is for middleware and tests.
func NewRequest(r *http.Request) *Request { return &Request{Request: r} }

// withConn returns a new Request over a copy of the http.Request whose context
// carries ci. Used by the server and by tests.
func (r *Request) withConn(ci *conninfo.Info) *Request {
	return NewRequest(conninfo.With(r.Request, ci))
}

func (r *Request) info() *conninfo.Info {
	if !r.connDone {
		r.conn, r.connDone = conninfo.Of(r.Request), true
	}
	return r.conn
}

// HTTPRequest implements HTTPConnection.
func (r *Request) HTTPRequest() *http.Request { return r.Request }

// App implements HTTPConnection. It is nil for a request that is not served by
// an App.
func (r *Request) App() *App {
	if ci := r.info(); ci != nil {
		app, _ := ci.App.(*App)
		return app
	}
	return nil
}

// State implements HTTPConnection (Starlette: request.state). The returned map is
// the request's own; changes are visible to everything that handles the request.
func (r *Request) State() datastructures.State {
	if ci := r.info(); ci != nil {
		if ci.State == nil {
			ci.State = datastructures.State{}
		}
		return ci.State
	}
	if r.state == nil {
		r.state = datastructures.State{}
	}
	return r.state
}

// Client implements HTTPConnection (Starlette: request.client). The zero Address
// means unknown (for example a unix socket peer). A proxy-headers layer may
// override the address of the TCP peer.
func (r *Request) Client() datastructures.Address { return conninfo.RequestClient(r.Request, r.info()) }

// URLFor implements HTTPConnection (Starlette: request.url_for): the path of the
// named route joined to BaseURL. It fails outside an App unless a router was
// installed, and returns the route lookup's error for an unknown name or missing
// parameters (see App.URLPathFor; names are looked up in the app the request
// entered first, so a route of a mounted app is "mount:name").
//
// The scheme, host and port of the result come from BaseURL, which is built from
// the Host header of the request as received (Starlette does the same), so a
// client chooses the host of the URL. Do not put such a URL into a response
// that others will follow (a redirect, a link in an email) unless the Host
// header is checked: use the TrustedHost middleware.
func (r *Request) URLFor(name string, params map[string]string) (datastructures.URL, error) {
	return urlFor(r.info(), r.BaseURL(), name, params)
}

// RootPath returns the root path of the application that is serving the request
// (Starlette: scope["root_path"]): the root path the server was given
// (uvicorn's --root-path) followed by the prefixes of the mounts the request went
// through. Inside a mount it is the path of the mount, and the path of the request
// without the root path is what the mounted handler routes by.
func (r *Request) RootPath() string {
	if ci := r.info(); ci != nil {
		return ci.RootPath
	}
	return ""
}

// AbsoluteURL implements HTTPConnection (Starlette: request.url). It is built with
// Starlette's rules: the scheme (http, or https for TLS), the Host header if it is
// a valid host[:port] and else the server address (default port omitted, IPv6 in
// brackets), the decoded path with "?", "#" and "\" escaped, and the query string.
// Without any host it is a relative URL. The embedded http.Request's URL field
// keeps its net/http meaning.
//
// The Host header is client controlled, as in Starlette. Applications that put
// this URL into responses (redirects, links) should use the TrustedHost
// middleware.
func (r *Request) AbsoluteURL() datastructures.URL {
	if !r.absDone {
		r.absURL, r.absDone = conninfo.AbsoluteURL(r.Request, r.info(), false), true
	}
	return r.absURL
}

// BaseURL implements HTTPConnection (Starlette: base_url): the top level app's
// root path plus a trailing slash, without a query. Used by URLFor.
func (r *Request) BaseURL() datastructures.URL {
	if !r.baseDone {
		r.baseURL, r.baseDone = conninfo.BaseURL(r.Request, r.info(), false), true
	}
	return r.baseURL
}

// Headers implements HTTPConnection (Starlette: request.headers). Host is included
// as in ASGI; see [datastructures.Headers] for the decoding rules.
func (r *Request) Headers() datastructures.Headers {
	if !r.headersDone {
		r.headers, r.headersDone = conninfo.Headers(r.Request), true
	}
	return r.headers
}

// QueryParams implements HTTPConnection (Starlette: request.query_params). It is
// parsed like Starlette (lenient, see [ParseQueryParams]); Get returns the last
// value of a key and GetList all of them. Use URLValues for a url.Values.
func (r *Request) QueryParams() datastructures.QueryParams {
	if !r.queryDone {
		r.query, r.queryDone = conninfo.Query(r.Request), true
	}
	return r.query
}

// PathParams implements HTTPConnection (Starlette: path_params). The map must not
// be modified.
func (r *Request) PathParams() map[string]string {
	if ci := r.info(); ci != nil {
		if m := ci.PathParamMap(); m != nil {
			return m
		}
	}
	if r.emptyParams == nil {
		r.emptyParams = map[string]string{}
	}
	return r.emptyParams
}

// CookieMap implements HTTPConnection (Starlette: request.cookies). All Cookie
// headers are merged and a later cookie replaces an earlier one with the same
// name. Parsing is lenient like browsers and unlike net/http's Cookies: a chunk
// without "=" is a cookie with an empty name, quotes are removed and "\ooo"
// escapes are decoded. The map must not be modified.
func (r *Request) CookieMap() map[string]string {
	if r.cookies == nil {
		r.cookies = conninfo.Cookies(r.Headers())
	}
	return r.cookies
}

const (
	streamChunkSize = 32 * 1024
	// maxBodyPrealloc bounds the buffer sized from Content-Length, which is
	// client controlled.
	maxBodyPrealloc = 1 << 20
	// maxIdleReads is the number of consecutive (0, nil) reads after which a body
	// reader is considered stuck (io.ErrNoProgress).
	maxIdleReads = 100
)

// readErr maps a body read error to ErrClientDisconnect when the client went
// away: the read failed with io.ErrUnexpectedEOF or context.Canceled, or it failed
// for another reason while the request context was cancelled (net/http cancels it
// when the connection closes). Server-side timeouts (context.DeadlineExceeded,
// os.ErrDeadlineExceeded, a net.Error timeout) and body limit errors
// (*http.MaxBytesError) are not disconnects and are returned unchanged.
func (r *Request) readErr(err error) error {
	if isServerSide(err) {
		return err
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled) ||
		errors.Is(r.Context().Err(), context.Canceled) {
		r.disconnected.Store(true)
		return fmt.Errorf("%w: %w", responses.ErrClientDisconnect, err)
	}
	return err
}

func isServerSide(err error) bool {
	var mbe *http.MaxBytesError
	var ne net.Error
	return errors.As(err, &mbe) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) ||
		(errors.As(err, &ne) && ne.Timeout())
}

// cachedBody replays the body bytes for code that reads http.Request.Body after
// BodyBytes, and closes the original body.
type cachedBody struct {
	*bytes.Reader
	orig io.Closer
}

func (c cachedBody) Close() error { return c.orig.Close() }

func (r *Request) hasBody() bool {
	return r.Body != nil && r.Body != http.NoBody
}

// BodyBytes reads and caches the whole body (Starlette: await request.body()).
// The body is read through the active body-size limit, so exceeding it returns
// the reader's *http.MaxBytesError. After BodyBytes, http.Request.Body is
// replaced with a reader over the same bytes, and Stream yields the cached body.
// After Stream has delivered the body without caching it, BodyBytes returns
// ErrStreamConsumed. A client disconnect returns ErrClientDisconnect.
func (r *Request) BodyBytes() ([]byte, error) {
	if r.bodyDone {
		return r.body, nil
	}
	if r.streamConsumed {
		return nil, ErrStreamConsumed
	}
	var buf []byte
	if orig := r.Body; r.hasBody() {
		size := 512
		if cl := r.ContentLength; cl > 0 && cl <= maxBodyPrealloc {
			size = int(cl) + 1 // room for the final Read that reports EOF
		}
		buf = make([]byte, 0, size)
		idle := 0
		for {
			if len(buf) == cap(buf) {
				buf = slices.Grow(buf, max(len(buf), 4096))
			}
			n, err := orig.Read(buf[len(buf):cap(buf)])
			buf = buf[:len(buf)+n]
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, r.readErr(err)
			}
			if n > 0 {
				idle = 0
				continue
			}
			idle++
			if idle > maxIdleReads {
				return nil, io.ErrNoProgress
			}
		}
		r.Body = cachedBody{Reader: bytes.NewReader(buf), orig: orig}
	}
	r.body, r.bodyDone, r.streamConsumed = buf, true, true
	return buf, nil
}

// JSON decodes the body as JSON into v (Starlette: await request.json()). There
// is no Content-Type check. If v is a *any the body is parsed with Python's
// json.loads semantics through jsonx.Parse (objects become map[string]any,
// integers int64, errors carry CPython's message and position; NaN is
// rejected, see decision D-027); otherwise it is decoded into v as typed JSON.
func (r *Request) JSON(v any) error {
	body, err := r.BodyBytes()
	if err != nil {
		return err
	}
	if p, ok := v.(*any); ok {
		parsed, err := jsonx.Parse(body)
		if err != nil {
			return err
		}
		*p = parsed
		return nil
	}
	return jsonx.Unmarshal(body, v)
}

// Stream iterates the body in chunks without caching it (Starlette:
// request.stream()). It yields only non-empty chunks. The slice is valid until the
// next iteration. If the body was cached by BodyBytes it is yielded as one chunk.
// A second Stream after the body was delivered yields ErrStreamConsumed, unless
// the first one is still running (two live iterators share the body, as in
// Starlette). A client disconnect yields ErrClientDisconnect.
func (r *Request) Stream() iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		if r.bodyDone {
			if len(r.body) > 0 {
				yield(r.body, nil)
			}
			return
		}
		if r.streamConsumed {
			yield(nil, ErrStreamConsumed)
			return
		}
		if !r.hasBody() {
			r.streamConsumed = true
			return
		}
		body := r.Body
		size := streamChunkSize
		if cl := r.ContentLength; cl > 0 && cl < int64(size) {
			size = int(cl) + 1
		}
		buf := make([]byte, size)
		idle := 0
		for !r.streamConsumed {
			n, err := body.Read(buf)
			if err == io.EOF {
				r.streamConsumed = true
			} else if err != nil {
				yield(nil, r.readErr(err))
				return
			}
			if n == 0 {
				idle++
				if idle > maxIdleReads && !r.streamConsumed {
					yield(nil, io.ErrNoProgress)
					return
				}
				continue
			}
			idle = 0
			if !yield(buf[:n], nil) {
				return
			}
		}
	}
}

// FormData parses a urlencoded or multipart body with the route's form limits
// (Starlette: await request.form()). Uploaded files are closed when the request
// finishes ([Request.Close]). The result is cached, so the first call's limits
// win. A Content-Type other than the two form types gives an empty form. Limit
// violations are *HTTPException with status 400, as in Starlette inside an app.
// multipart/form-data returns ErrMultipartNotImplemented until the multipart parser
// is connected.
func (r *Request) FormData() (*datastructures.FormData, error) {
	if r.form != nil {
		return r.form, nil
	}
	ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "multipart/form-data":
		return nil, ErrMultipartNotImplemented
	case "application/x-www-form-urlencoded":
		var limits conninfo.FormLimits
		if ci := r.info(); ci != nil {
			limits = ci.FormLimits
		}
		p := urlencodedParser{limits: limits.WithDefaults()}
		for chunk, err := range r.Stream() {
			if err != nil {
				return nil, err
			}
			if err := p.write(chunk); err != nil {
				return nil, err
			}
		}
		if err := p.finish(); err != nil {
			return nil, err
		}
		r.form = datastructures.NewFormData(p.items...)
	default:
		r.form = datastructures.NewFormData()
	}
	return r.form, nil
}

// Close closes the uploaded files of the parsed form (Starlette: await
// request.close()). It is safe to call without a form and more than once.
func (r *Request) Close() error {
	if r.form == nil {
		return nil
	}
	return r.form.Close()
}

// IsDisconnected reports whether the client has gone away (Starlette:
// await request.is_disconnected()). It is true once the request context has been
// cancelled, which net/http does when the connection closes (a context that
// merely expired is not a disconnect), or after a body read failed because of a
// disconnect. It may be called from other goroutines.
func (r *Request) IsDisconnected() bool {
	return r.disconnected.Load() || errors.Is(r.Context().Err(), context.Canceled)
}

// urlencodedParser is the incremental application/x-www-form-urlencoded parser of
// Starlette's FormParser (python-multipart QuerystringParser): pairs split on "&",
// the first "=" splits name and value, empty segments are skipped, names and
// values are latin-1 decoded and then unquote_plus-ed.
type urlencodedParser struct {
	limits conninfo.FormLimits

	state  uint8 // 0: before a field, 1: in the name, 2: in the value
	name   []byte
	value  []byte
	size   int
	fields int
	items  []datastructures.FormItem
}

func (p *urlencodedParser) tooLarge() error {
	return exceptions.NewHTTPException(http.StatusBadRequest,
		fmt.Sprintf("Field exceeded maximum size of %dKB.", p.limits.MaxPartSize/1024))
}

func (p *urlencodedParser) add(dst *[]byte, seg []byte) error {
	p.size += len(seg)
	if p.size > p.limits.MaxPartSize {
		return p.tooLarge()
	}
	*dst = append(*dst, seg...)
	return nil
}

func (p *urlencodedParser) endField() error {
	p.fields++
	if p.fields > p.limits.MaxFields {
		return exceptions.NewHTTPException(http.StatusBadRequest,
			fmt.Sprintf("Too many fields. Maximum number of fields is %d.", p.limits.MaxFields))
	}
	p.items = append(p.items, datastructures.FormItem{
		Key:   urlx.Unquote(urlx.Latin1(string(p.name)), true),
		Value: urlx.Unquote(urlx.Latin1(string(p.value)), true),
	})
	p.name, p.value, p.size, p.state = p.name[:0], p.value[:0], 0, 0
	return nil
}

func (p *urlencodedParser) write(chunk []byte) error {
	for len(chunk) > 0 {
		switch p.state {
		case 0:
			i := 0
			for i < len(chunk) && chunk[i] == '&' {
				i++
			}
			if chunk = chunk[i:]; len(chunk) > 0 {
				p.state = 1
			}
		case 1:
			i := bytes.IndexAny(chunk, "=&")
			seg := chunk
			if i >= 0 {
				seg = chunk[:i]
			}
			if err := p.add(&p.name, seg); err != nil {
				return err
			}
			if i < 0 {
				return nil
			}
			sep := chunk[i]
			chunk = chunk[i+1:]
			if sep == '=' {
				p.state = 2
			} else if err := p.endField(); err != nil {
				return err
			}
		default:
			i := bytes.IndexByte(chunk, '&')
			seg := chunk
			if i >= 0 {
				seg = chunk[:i]
			}
			if err := p.add(&p.value, seg); err != nil {
				return err
			}
			if i < 0 {
				return nil
			}
			chunk = chunk[i+1:]
			if err := p.endField(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *urlencodedParser) finish() error {
	if p.state != 0 {
		return p.endField()
	}
	return nil
}
