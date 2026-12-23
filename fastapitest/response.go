package fastapitest

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"iter"
	"math/big"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Response is a complete response: the body was read to the end, the handler has
// returned and the background tasks have run (httpx: Response).
type Response struct {
	// StatusCode and Header are those of the response. A body with
	// Content-Encoding gzip or deflate is decoded and the header is left as sent.
	StatusCode int
	Header     http.Header
	// Body is the decoded body. For a HEAD request it is empty.
	Body []byte
	// Trailer holds the trailers the handler set (declared with a Trailer header
	// or with http.TrailerPrefix).
	Trailer http.Header
	// URL is the URL of the request that was answered (the last one after
	// redirects) and Request is that request as the client sent it.
	URL     *url.URL
	Request *http.Request
	// History holds the redirect responses that were followed, oldest first.
	History []*Response
	// ServerErrors are the unhandled errors of the request: panics, errors no
	// exception handler handled and failures of background tasks. They are only
	// seen here when RaiseServerExceptions(false) is set; otherwise the test has
	// already failed. A panic is an error whose Error() is "panic: <value>"; it
	// wraps the value when that is an error, so errors.Is and errors.As work.
	ServerErrors []error
	// Truncated is set when the handler aborted the response with
	// http.ErrAbortHandler (the connection is cut): Body is what was sent.
	Truncated bool
	// TemplateName, Template and Context are what a templating.TemplateResponse
	// was rendered with (Starlette: response.template and response.context, from
	// the "http.response.debug" extension). They are zero for other responses.
	TemplateName string
	Template     *template.Template
	Context      map[string]any

	t testing.TB
}

// Text returns the body as a string (httpx: response.text).
func (r *Response) Text() string { return string(r.Body) }

// IsRedirect reports whether the response is a redirect with a Location header
// (httpx: response.is_redirect).
func (r *Response) IsRedirect() bool {
	return isRedirect(r.StatusCode) && r.Header.Get("Location") != ""
}

// Cookies returns the cookies of the Set-Cookie headers of the response, with
// the values as the server wrote them (a quoted value keeps its quotes). The
// cookies the client accepted are in Client.Cookies.
func (r *Response) Cookies() []*http.Cookie {
	var out []*http.Cookie
	for _, h := range r.Header.Values("Set-Cookie") {
		if c := parseSetCookie(h, r.URL, time.Now()); c != nil {
			out = append(out, &http.Cookie{Name: c.name, Value: c.value, Path: c.path,
				Domain: strings.TrimPrefix(c.domain, "."), Secure: c.secure, HttpOnly: c.httpOnly, Expires: c.expires})
		}
	}
	return out
}

// JSON decodes the body into v (httpx: response.json()) and fails the test on
// error.
func (r *Response) JSON(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("fastapitest: cannot decode the response body as JSON: %v\nbody: %s", err, snippet(r.Body))
	}
}

// AssertStatus fails the test unless the status is code. It returns r so that
// assertions chain.
func (r *Response) AssertStatus(code int) *Response {
	r.t.Helper()
	if r.StatusCode != code {
		r.t.Fatalf("fastapitest: status = %d, want %d\nbody: %s", r.StatusCode, code, snippet(r.Body))
	}
	return r
}

// AssertHeader fails the test unless header key has value (key is matched
// case-insensitively; with several values the first is compared).
func (r *Response) AssertHeader(key, value string) *Response {
	r.t.Helper()
	if got, ok := r.Header[http.CanonicalHeaderKey(key)]; !ok {
		r.t.Fatalf("fastapitest: header %q is absent, want %q (headers: %v)", key, value, r.Header)
	} else if len(got) == 0 || got[0] != value {
		first := ""
		if len(got) > 0 {
			first = got[0]
		}
		r.t.Fatalf("fastapitest: header %q = %q, want %q", key, first, value)
	}
	return r
}

// AssertText fails the test unless the body is exactly want.
func (r *Response) AssertText(want string) *Response {
	r.t.Helper()
	if string(r.Body) != want {
		r.t.Fatalf("fastapitest: body = %q, want %q", snippet(r.Body), want)
	}
	return r
}

// AssertJSON fails the test unless the body is JSON equal to want. want is a
// string or []byte holding JSON, or any other value, which is marshaled first.
// Object key order and number formatting do not matter (1 equals 1.0), as when
// comparing the Python values the way tests of FastAPI do.
func (r *Response) AssertJSON(want any) *Response {
	r.t.Helper()
	var wantRaw []byte
	switch w := want.(type) {
	case string:
		wantRaw = []byte(w)
	case []byte:
		wantRaw = w
	case json.RawMessage:
		wantRaw = w
	default:
		b, err := marshalJSON(want)
		if err != nil {
			r.t.Fatalf("fastapitest: AssertJSON: cannot marshal want as JSON: %v", err)
		}
		wantRaw = b
	}
	wantV, err := decodeJSON(wantRaw)
	if err != nil {
		r.t.Fatalf("fastapitest: AssertJSON: want is not valid JSON: %v\nwant: %s", err, snippet(wantRaw))
	}
	gotV, err := decodeJSON(r.Body)
	if err != nil {
		r.t.Fatalf("fastapitest: the response body is not valid JSON: %v\nbody: %s", err, snippet(r.Body))
	}
	if !jsonEqual(gotV, wantV) {
		r.t.Fatalf("fastapitest: JSON body differs\n got: %s\nwant: %s", snippet(r.Body), snippet(wantRaw))
	}
	return r
}

func decodeJSON(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return v, nil
}

// jsonEqual compares decoded JSON values; numbers are compared by value.
func jsonEqual(a, b any) bool {
	switch av := a.(type) {
	case json.Number:
		bv, ok := b.(json.Number)
		return ok && numberEqual(av, bv)
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, x := range av {
			y, ok := bv[k]
			if !ok || !jsonEqual(x, y) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

// numberEqual compares two JSON numbers: integers exactly, the rest as float64
// (the integer 1 equals 1.0 and 1e0).
func numberEqual(a, b json.Number) bool {
	if a == b {
		return true
	}
	ai, aok := new(big.Int).SetString(string(a), 10)
	bi, bok := new(big.Int).SetString(string(b), 10)
	if aok && bok {
		return ai.Cmp(bi) == 0
	}
	af, aerr := a.Float64()
	bf, berr := b.Float64()
	return aerr == nil && berr == nil && af == bf
}

// snippet shortens a body for a failure message.
func snippet(b []byte) string {
	const limit = 2048
	if len(b) > limit {
		return string(b[:limit]) + fmt.Sprintf("... (%d more bytes)", len(b)-limit)
	}
	return string(b)
}

// StreamResponse is a response whose body is read as it arrives (httpx:
// client.stream). Body, Chunks, Lines and ReadAll read it; Close ends the
// request. The fields other than Body are as in Response; ServerErrors is set by
// Close.
type StreamResponse struct {
	StatusCode int
	Header     http.Header
	// Trailer is filled in when the body has been read to the end.
	Trailer http.Header
	URL     *url.URL
	Request *http.Request
	History []*Response
	// Body is the decoded body (gzip and deflate are decoded). Reading it blocks
	// until the handler writes, and a slow reader holds the handler back.
	Body io.ReadCloser
	// ServerErrors, Truncated and the template fields are set by Close.
	ServerErrors []error
	Truncated    bool
	TemplateName string
	Template     *template.Template
	Context      map[string]any

	s         *sent
	closeOnce sync.Once
	br        *bufio.Reader
}

func (s *sent) stream() *StreamResponse {
	sr := &StreamResponse{
		StatusCode: s.resp.StatusCode,
		Header:     s.resp.Header,
		Trailer:    s.resp.Trailer,
		URL:        s.url,
		Request:    s.req,
		History:    s.history,
		s:          s,
	}
	sr.Body = &streamBody{sr: sr, r: newDecoder(s.resp.Header, s.resp.Body)}
	return sr
}

type streamBody struct {
	sr *StreamResponse
	r  io.Reader
}

func (b *streamBody) Read(p []byte) (int, error) { return b.r.Read(p) }
func (b *streamBody) Close() error               { return b.sr.Close() }

// Close ends the request: when the body was not read to the end the handler's
// context is cancelled; then it waits for the handler and the background tasks
// and, unless RaiseServerExceptions(false), fails the test on a server error
// (Starlette: leaving the "with client.stream()" block). It is safe to call more
// than once.
func (sr *StreamResponse) Close() error {
	sr.s.c.t.Helper()
	sr.closeOnce.Do(func() {
		s := sr.s
		_ = s.resp.Body.Close()
		errs := s.ex.finish()
		r := s.response(errs, s.ex.wasTruncated())
		sr.ServerErrors, sr.Truncated = errs, r.Truncated
		sr.TemplateName, sr.Template, sr.Context = r.TemplateName, r.Template, r.Context
		s.c.raise(s.req, errs)
	})
	return nil
}

// aborted reports whether err is the end of a response that the handler cut with
// http.ErrAbortHandler (see Truncated); any other error is a failure.
func (sr *StreamResponse) aborted(err error) bool {
	return errors.Is(err, io.ErrUnexpectedEOF) && sr.s.ex.wasTruncated()
}

// ReadAll reads the rest of the body. A body cut by http.ErrAbortHandler is not
// an error here (see Truncated); any other read error fails the test.
func (sr *StreamResponse) ReadAll() []byte {
	t := sr.s.c.t
	t.Helper()
	b, err := io.ReadAll(sr.Body)
	if err != nil && !sr.aborted(err) {
		t.Fatalf("fastapitest: reading the response body: %v", err)
	}
	return b
}

// Chunks iterates the body in the pieces it arrives in: each Write of the
// handler is one chunk, unless it is larger than 32 KiB (httpx: iter_bytes).
// Every chunk is a fresh slice. A read error other than the end of the body or
// an abort fails the test.
func (sr *StreamResponse) Chunks() iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		t := sr.s.c.t
		t.Helper()
		buf := make([]byte, 32<<10)
		for {
			n, err := sr.Body.Read(buf)
			if n > 0 && !yield(bytes.Clone(buf[:n])) {
				return
			}
			if err == io.EOF || sr.aborted(err) {
				return
			}
			if err != nil {
				t.Fatalf("fastapitest: reading the response body: %v", err)
			}
		}
	}
}

// Lines iterates the body line by line without the line terminator (httpx:
// iter_lines). A line ends with "\n", "\r\n" or "\r"; a last line without a
// terminator is yielded too. This is what to use for Server-Sent Events and JSON
// Lines.
func (sr *StreamResponse) Lines() iter.Seq[string] {
	return func(yield func(string) bool) {
		t := sr.s.c.t
		t.Helper()
		if sr.br == nil {
			sr.br = bufio.NewReader(sr.Body)
		}
		sc := bufio.NewScanner(sr.br)
		sc.Buffer(make([]byte, 0, 64<<10), 64<<20)
		sc.Split(scanLines)
		for sc.Scan() {
			if !yield(sc.Text()) {
				return
			}
		}
		if err := sc.Err(); err != nil && !sr.aborted(err) {
			t.Fatalf("fastapitest: reading the response body: %v", err)
		}
	}
}

// scanLines is bufio.ScanLines that also splits at a lone "\r".
func scanLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		if data[i] == '\n' {
			return i + 1, data[:i], nil
		}
		// A "\r": it may be the first half of "\r\n".
		if i+1 < len(data) {
			if data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
		if !atEOF {
			return 0, nil, nil // ask for more: the next byte decides
		}
		return i + 1, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// newDecoder returns r wrapped in a decoder for the Content-Encoding of the
// response (gzip and deflate; httpx decodes what it asks for). The decoder is
// created by the first Read, so that a response can be available before its
// first byte arrives.
func newDecoder(h http.Header, r io.Reader) io.Reader {
	var encs []string
	for _, v := range h.Values("Content-Encoding") {
		for _, e := range strings.Split(v, ",") {
			if e = strings.ToLower(strings.TrimSpace(e)); e != "" && e != "identity" {
				encs = append(encs, e)
			}
		}
	}
	supported := len(encs) > 0
	for _, e := range encs {
		if e != "gzip" && e != "x-gzip" && e != "deflate" {
			supported = false
		}
	}
	if !supported {
		return r
	}
	return &lazyDecoder{src: r, encs: encs}
}

type lazyDecoder struct {
	src  io.Reader
	encs []string // in the order they were applied
	r    io.Reader
	err  error
}

func (d *lazyDecoder) Read(p []byte) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	if d.r == nil {
		r := d.src
		for i := len(d.encs) - 1; i >= 0; i-- {
			var err error
			if r, err = decode(d.encs[i], r); err != nil {
				d.err = err
				return 0, err
			}
		}
		d.r = r
	}
	n, err := d.r.Read(p)
	if err == io.EOF {
		// zlib and flate stop at the end of their stream without reading the end
		// of the source. Read it, so that the body counts as read to the end and
		// closing it does not cancel the handler that is still finishing.
		if _, derr := io.Copy(io.Discard, d.src); derr != nil {
			err = derr
		}
	}
	if err != nil && err != io.EOF {
		d.err = err
	}
	if err == io.EOF {
		d.err = io.EOF
	}
	return n, err
}

func decode(enc string, r io.Reader) (io.Reader, error) {
	switch enc {
	case "gzip", "x-gzip":
		return gzip.NewReader(r)
	case "deflate":
		br := bufio.NewReader(r)
		head, err := br.Peek(2)
		if err != nil && len(head) < 2 {
			return br, nil // too short to be anything: pass it on
		}
		// A zlib stream (RFC 1950) starts with CM=8 and a header check; httpx also
		// accepts a raw deflate stream (RFC 1951), which servers have sent.
		if head[0]&0x0f == 8 && (uint16(head[0])<<8|uint16(head[1]))%31 == 0 {
			return zlib.NewReader(br)
		}
		return flate.NewReader(br), nil
	}
	return r, nil
}
