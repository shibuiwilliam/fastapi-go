package middleware

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// defaultGZipExcluded is DEFAULT_EXCLUDED_CONTENT_TYPES of Starlette's gzip.py: the
// content types that are already compressed, or must not be buffered ("text/event-stream").
var defaultGZipExcluded = []string{
	"application/grpc",
	"application/gzip",
	"application/x-gzip",
	"application/zip",
	"audio/*",
	"font/woff",
	"font/woff2",
	"image/avif",
	"image/gif",
	"image/jpeg",
	"image/png",
	"image/webp",
	"text/event-stream",
	"video/*",
}

// DefaultGZipExcludedContentTypes returns the content types that [GZip] does not
// compress unless [GZipExcludeContentTypes] says otherwise (Starlette:
// DEFAULT_EXCLUDED_CONTENT_TYPES): audio, video, fonts, the compressed image and archive
// formats, gRPC and "text/event-stream". An entry ending in "/*" covers a whole type.
func DefaultGZipExcludedContentTypes() []string { return append([]string(nil), defaultGZipExcluded...) }

type gzipConfig struct {
	minSize     int
	level       int
	exclude     []string
	excludeSet  bool
	excludeKeys map[string]struct{}
	pool        sync.Pool
}

// GZipOption configures [GZip].
type GZipOption func(*gzipConfig)

// GZipMinimumSize sets the size, in bytes, under which a response is not compressed
// (Starlette: minimum_size; the default is 500). It applies to a response that is sent in
// one piece; a streamed response is compressed whatever its size.
func GZipMinimumSize(n int) GZipOption { return func(c *gzipConfig) { c.minSize = n } }

// GZipCompressLevel sets the compression level, 0 (store) to 9 (best), or -1 for the default
// of compress/gzip (Starlette: compresslevel, default 9; Python takes -1 to 9 too). [GZip] panics
// for another value, -2 (Huffman only) included.
func GZipCompressLevel(level int) GZipOption { return func(c *gzipConfig) { c.level = level } }

// GZipExcludeContentTypes sets the content types that are not compressed, replacing
// [DefaultGZipExcludedContentTypes] (Starlette: exclude_content_types; call it with no
// argument to compress everything). The media type of the response is compared without its
// parameters and without regard to case; "image/*" covers every image type, and an
// "application/grpc+proto" response is also taken for "application/grpc".
func GZipExcludeContentTypes(types ...string) GZipOption {
	return func(c *gzipConfig) { c.exclude, c.excludeSet = append([]string(nil), types...), true }
}

// GZip returns the middleware that compresses responses with gzip for the clients that
// accept it (FastAPI: fastapi.middleware.gzip.GZipMiddleware, which is Starlette's).
//
// It follows Starlette to the letter. A client accepts gzip when its Accept-Encoding header
// contains the text "gzip" (the first header only, q-values are not read). A response is
// compressed unless it is small (see [GZipMinimumSize]), has a Content-Encoding header already,
// is a 206 (a range, whose offsets would be wrong), has an excluded content type (see
// [GZipExcludeContentTypes]) or has no body (204, 205, 304). A compressed response gets
// "Content-Encoding: gzip" and "Vary: Accept-Encoding", and its Content-Length is that of the
// compressed body. "Vary: Accept-Encoding" is also added when the client does not accept gzip
// and the response is not small, so that caches keep the two apart; nothing is added to a
// small response, or to one that passes through.
//
// A response that is written in one piece (one Write, then the handler returns) is compressed
// at once. A response that is flushed, or written in more than one piece (a stream), is
// compressed from its first byte on, whatever its size, without Content-Length, and every
// piece is sync-flushed so that the client can decode what it has received so far. The
// middleware holds back only what it needs to know that: the first piece of a response, until
// the handler writes again, flushes, or returns. A handler that streams must therefore call
// Flush after each piece, as it would anyway.
//
// The compressor and its buffer are taken from a pool; nothing but the compressed bytes of
// the first piece is kept, and only for a response that is written in one piece.
//
// A response that declares Trailer passes through uncompressed. A WebSocket handshake is not
// touched.
//
// Compressing a response that mixes a secret with text the client chooses (a token in a page that
// reflects a parameter) can give the secret away through its length (the BREACH attack); the
// middleware does not defend against it, as Starlette's does not. Do not compress such responses,
// or add a random padding.
//
// GZip panics if the compression level is not valid.
func GZip(opts ...GZipOption) fastapi.Middleware {
	c := &gzipConfig{minSize: 500, level: 9}
	for _, o := range opts {
		o(c)
	}
	if c.level < gzip.DefaultCompression || c.level > gzip.BestCompression {
		panic(fmt.Sprintf("middleware.GZip: invalid compression level %d (want -1, or 0 to 9)", c.level))
	}
	if !c.excludeSet {
		c.exclude = defaultGZipExcluded
	}
	c.excludeKeys = make(map[string]struct{}, len(c.exclude))
	for _, t := range c.exclude {
		c.excludeKeys[normalizeContentType(t)] = struct{}{}
	}
	c.pool.New = func() any {
		z, _ := gzip.NewWriterLevel(io.Discard, c.level)
		return &gzipState{gz: z}
	}
	return func(next http.Handler) http.Handler { return &gzipHandler{c: c, next: next} }
}

// normalizeContentType is _normalize_content_types: parameters off, stripped, lower-cased.
func normalizeContentType(s string) string {
	if i := strings.IndexByte(s, ';'); i >= 0 {
		s = s[:i]
	}
	return asciiLower(pyStrip(s))
}

// excluded reports whether a Content-Type value is in the excluded set.
func (c *gzipConfig) excluded(contentType string) bool {
	if len(c.excludeKeys) == 0 {
		return false
	}
	media := normalizeContentType(contentType)
	if _, ok := c.excludeKeys[media]; ok {
		return true
	}
	kind, _, _ := strings.Cut(media, "/")
	if _, ok := c.excludeKeys[kind+"/*"]; ok {
		return true
	}
	if strings.HasPrefix(media, "application/grpc+") {
		_, ok := c.excludeKeys["application/grpc"]
		return ok
	}
	return false
}

type gzipHandler struct {
	c    *gzipConfig
	next http.Handler
}

// gzipState is what a response that is compressed needs, pooled with its writer.
type gzipState struct {
	gz  *gzip.Writer
	buf bytes.Buffer
	// first holds a first piece that is smaller than the minimum size, until it is known
	// whether it is the whole response.
	first []byte
}

const maxPooledBuffer = 1 << 20

func (h *gzipHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isWebSocketUpgrade(r) {
		h.next.ServeHTTP(w, r)
		return
	}
	gw := gzipWriterPool.Get().(*gzipWriter)
	gw.ResponseWriter, gw.c = w, h.c
	gw.accepts = strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	defer gw.release()
	h.next.ServeHTTP(gw, r)
	gw.finish()
}

type gzPhase uint8

const (
	// gzIdle: nothing has been written.
	gzIdle gzPhase = iota
	// gzHeld: the status is known; the headers have not been sent. first may hold a small
	// first piece.
	gzHeld
	// gzSingle: the first piece was large enough, and its compressed bytes are in st.buf,
	// waiting to know whether it is the whole response.
	gzSingle
	// gzPass: the headers are sent; the body passes through.
	gzPass
	// gzGzip: the headers are sent with Content-Encoding gzip; every Write is compressed and
	// sync-flushed.
	gzGzip
)

type gzipWriter struct {
	http.ResponseWriter
	c        *gzipConfig
	st       *gzipState
	status   int
	phase    gzPhase
	accepts  bool
	hasFirst bool
}

var gzipWriterPool = sync.Pool{New: func() any { return new(gzipWriter) }}

func (w *gzipWriter) release() {
	if st := w.st; st != nil {
		st.first = st.first[:0]
		st.buf.Reset()
		if st.buf.Cap() > maxPooledBuffer || cap(st.first) > maxPooledBuffer {
			st = &gzipState{gz: st.gz}
		}
		st.gz.Reset(io.Discard)
		w.c.pool.Put(st)
	}
	*w = gzipWriter{}
	gzipWriterPool.Put(w)
}

// pooled returns the pooled compressor, taken on first use.
func (w *gzipWriter) pooled() *gzipState {
	if w.st == nil {
		w.st = w.c.pool.Get().(*gzipState)
	}
	return w.st
}

// WriteHeader implements http.ResponseWriter. It decides at once whether the response
// passes through (it is then sent right away) or may be compressed (it is then held until the
// first piece of the body, or the end, tells more).
func (w *gzipWriter) WriteHeader(code int) {
	if informational(code) {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.phase != gzIdle {
		if w.phase == gzPass || w.phase == gzGzip {
			w.ResponseWriter.WriteHeader(code) // net/http logs the superfluous call
		}
		return
	}
	w.status = code
	h := w.Header()
	_, hasEncoding := h["Content-Encoding"]
	ct, _ := first(h["Content-Type"])
	switch {
	case hasEncoding, code == http.StatusPartialContent, code == http.StatusSwitchingProtocols,
		code == http.StatusNoContent, code == http.StatusResetContent, code == http.StatusNotModified,
		len(h["Trailer"]) > 0, w.c.excluded(ct):
		w.phase = gzPass
		w.ResponseWriter.WriteHeader(code)
	default:
		w.phase = gzHeld
	}
}

// Write implements http.ResponseWriter.
func (w *gzipWriter) Write(p []byte) (int, error) {
	if w.phase == gzIdle {
		w.WriteHeader(http.StatusOK)
	}
	switch w.phase {
	case gzPass:
		return w.ResponseWriter.Write(p)
	case gzGzip:
		return len(p), w.writeChunk(p)
	}
	if len(p) == 0 {
		return 0, nil
	}
	if w.phase == gzSingle || w.hasFirst {
		// A second piece: the response is a stream.
		if err := w.startStream(); err != nil {
			return 0, err
		}
		if w.phase == gzPass {
			return w.ResponseWriter.Write(p)
		}
		return len(p), w.writeChunk(p)
	}
	// The first piece of a held response.
	if len(p) < w.c.minSize {
		st := w.pooled()
		st.first = append(st.first[:0], p...)
		w.hasFirst = true
		return len(p), nil
	}
	if !w.accepts {
		// The client does not take gzip, but the response is not small: Vary is added and
		// the body passes through (a stream and a single piece are the same here).
		w.commitIdentity()
		return w.ResponseWriter.Write(p)
	}
	// Compress it now; the headers wait until it is known that this is the only piece.
	st := w.pooled()
	w.sniff(p)
	st.gz.Reset(&st.buf)
	if _, err := st.gz.Write(p); err != nil {
		return 0, err
	}
	w.phase = gzSingle
	return len(p), nil
}

// sniff sets the Content-Type that net/http would have sniffed from the plain body, if the
// response has none (net/http does not sniff a response that has a Content-Encoding).
func (w *gzipWriter) sniff(p []byte) {
	h := w.Header()
	if _, ok := h["Content-Type"]; !ok {
		h["Content-Type"] = []string{http.DetectContentType(p)}
	}
}

// commitIdentity sends the headers of a response that is not compressed but is not
// small: they get Vary.
func (w *gzipWriter) commitIdentity() {
	addVary(w.Header(), "Accept-Encoding", sharedVaryAcceptEncoding)
	w.phase = gzPass
	w.ResponseWriter.WriteHeader(w.status)
}

// startStream turns a held response into a stream. For a client that accepts gzip the
// headers go out with Content-Encoding gzip and without Content-Length, and what has been
// written so far (the small first piece, or the compressed first piece) goes out as the first
// chunk, sync-flushed; for another client the headers go out with Vary and the first piece as
// it is.
func (w *gzipWriter) startStream() error {
	st := w.pooled()
	if !w.accepts {
		w.commitIdentity()
		if w.hasFirst {
			w.hasFirst = false
			_, err := w.ResponseWriter.Write(st.first)
			st.first = st.first[:0]
			return err
		}
		return nil
	}
	hadData := w.phase == gzSingle
	if w.phase == gzHeld {
		st.gz.Reset(&st.buf)
		if w.hasFirst {
			hadData = true
			w.hasFirst = false
			w.sniff(st.first)
			_, err := st.gz.Write(st.first)
			st.first = st.first[:0]
			if err != nil {
				return err
			}
		}
	}
	h := w.Header()
	addVary(h, "Accept-Encoding", sharedVaryAcceptEncoding)
	h["Content-Encoding"] = sharedGzip
	delete(h, "Content-Length")
	w.phase = gzGzip
	w.ResponseWriter.WriteHeader(w.status)
	if hadData {
		return w.flushChunk()
	}
	return nil
}

// flushChunk sync-flushes the compressor and sends what it produced as one Write.
func (w *gzipWriter) flushChunk() error {
	st := w.st
	if err := st.gz.Flush(); err != nil {
		return err
	}
	return w.sendBuf()
}

func (w *gzipWriter) sendBuf() error {
	st := w.st
	if st.buf.Len() == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(st.buf.Bytes())
	st.buf.Reset()
	return err
}

// writeChunk compresses p, sync-flushes, and sends it as one Write.
func (w *gzipWriter) writeChunk(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	if _, err := w.st.gz.Write(p); err != nil {
		return err
	}
	return w.flushChunk()
}

// Flush implements http.Flusher. A flush before the end of the body means that more
// follows: the response is a stream.
func (w *gzipWriter) Flush() { _ = w.FlushError() }

// FlushError is used by http.ResponseController.
func (w *gzipWriter) FlushError() error {
	if w.phase == gzIdle {
		w.WriteHeader(http.StatusOK)
	}
	switch w.phase {
	case gzHeld, gzSingle:
		if err := w.startStream(); err != nil {
			return err
		}
	}
	return flush(w.ResponseWriter)
}

// finish is called when the handler returned: a held response is sent as it is, or as
// the single compressed piece, and a stream gets its end.
func (w *gzipWriter) finish() {
	switch w.phase {
	case gzIdle, gzPass:
	case gzHeld:
		// Nothing, or one piece that is smaller than the minimum size: not compressed, no
		// Vary.
		w.phase = gzPass
		w.ResponseWriter.WriteHeader(w.status)
		if w.hasFirst {
			_, _ = w.ResponseWriter.Write(w.st.first)
		}
	case gzSingle:
		st := w.st
		if err := st.gz.Close(); err != nil {
			return
		}
		h := w.Header()
		addVary(h, "Accept-Encoding", sharedVaryAcceptEncoding)
		h["Content-Encoding"] = sharedGzip
		h["Content-Length"] = []string{strconv.Itoa(st.buf.Len())}
		w.phase = gzPass
		w.ResponseWriter.WriteHeader(w.status)
		_ = w.sendBuf()
	case gzGzip:
		st := w.st
		if err := st.gz.Close(); err != nil {
			return
		}
		_ = w.sendBuf()
	}
}

// ReadFrom implements io.ReaderFrom for a response that passes through (it keeps
// sendfile); otherwise the data goes through Write.
func (w *gzipWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.phase == gzPass {
		return readFrom(w.ResponseWriter, r)
	}
	return io.Copy(writerOnly{w}, r)
}

// Hijack implements http.Hijacker.
func (w *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// Unwrap returns the writer below, for http.ResponseController.
func (w *gzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
