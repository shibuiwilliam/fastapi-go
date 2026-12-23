package responses

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/shibuiwilliam/fastapi-go/internal/respx"
)

// fileBufSize is Starlette's FileResponse.chunk_size; it is the size of the
// copy buffer used when the ResponseWriter cannot take the file directly.
const fileBufSize = 64 << 10

var fileBufPool = sync.Pool{New: func() any { b := make([]byte, fileBufSize); return &b }}

// errNotRegular marks a path that is not a regular file.
var errNotRegular = errors.New("not a regular file")

// WriteResponse implements Responder (Starlette: FileResponse.__call__).
//
// Headers. Content-Type is MediaType, else the type guessed from Filename (or
// Path) with the extension tables of Python's mimetypes (see guessMediaType;
// the operating system's mime.types is not consulted), else
// application/octet-stream. Accept-Ranges is "bytes". A non-empty Filename adds
// Content-Disposition: `attachment; filename="name"`, or
// a percent-encoded RFC 5987 "filename*" parameter (charset utf-8, empty
// language) when the name has characters urllib.parse.quote would escape; "inline" replaces "attachment"
// with ContentDispositionType. Content-Length, Last-Modified and ETag come from
// the stat of the opened file (or Stat); the ETag is the quoted MD5 of
// "<mtime as a Python float>-<size>", identical to Starlette's for the same
// file. Every one of these yields to a header of the same name in Headers.
//
// Range requests (RFC 9110, as implemented by Starlette; http.ServeContent
// differs and is not used). Only for GET and HEAD and only when StatusCode is
// 200 or 0. "If-Range" must equal the response's ETag or Last-Modified exactly
// and must not be weak ("W/"), otherwise the whole file is sent. "bytes=a-b"
// parts are inclusive; "a-" runs to the end, "-n" is the last n bytes; parts
// that are not numeric are skipped; overlapping and adjacent ranges are merged
// (sorted by start); more than 100 ranges are ignored. One range gives 206 with
// Content-Range; several give 206 with multipart/byteranges and a random
// boundary (26 hex digits). A malformed Range (no "=", a unit other than
// bytes, nothing usable, start >= end) gives 400 with a text/plain message; a
// start beyond the end of the file gives 416 with "Content-Range: bytes */size".
// Both are sent without the file's headers, and Background does not run, as in
// Starlette.
//
// There is no 304 handling here: Starlette's FileResponse has none either
// (StaticFiles does it; see IsNotModified).
//
// Errors. A missing file, a directory or any other non-regular file, and open
// failures such as a permission error are returned before anything is written
// (Starlette raises RuntimeError, a 500). The error for a missing file wraps
// fs.ErrNotExist. For a HEAD request the file is stat'ed, not opened. Because
// the file is opened first and fstat'ed, the headers always describe the file
// that is read. At most the stat's size is sent: a file that grew is cut, and
// one that shrank after the headers were written is an error ("shorter than
// expected"), reported after the first write like any other write failure.
//
// A client that disconnects (a write fails, or the request context is
// cancelled) ends the transfer with an error wrapping ErrClientDisconnect;
// Background still runs, as for StreamingResponse. Background tasks go to the
// afterresp sink when the App installed one (see runBackground).
//
// The file is copied with io.Copy: when w is the net/http response of a TCP
// connection and the file is an *os.File, the kernel sends it directly
// (sendfile); a ResponseWriter wrapper should implement io.ReaderFrom and
// forward it to keep that. Otherwise a pooled 64 KiB buffer is used. The
// receiver is not modified, so a FileResponse can be written repeatedly.
func (r *FileResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	status := r.StatusCode
	if status == 0 {
		status = http.StatusOK
	}
	if status < 100 || status > 999 || (status < 200 && status != http.StatusSwitchingProtocols) {
		return fmt.Errorf("fastapi: invalid final response status %d", status)
	}
	head := asciiEqualFold(req.Method, "head")

	var src *fileSource
	info := r.Stat
	if head {
		if info == nil {
			fi, err := r.stat()
			if err != nil {
				return r.fileError(err)
			}
			info = fi
		}
	} else {
		var err error
		var fi fs.FileInfo
		if src, fi, err = r.open(); err != nil {
			return r.fileError(err)
		}
		defer src.f.Close()
		if info == nil {
			info = fi
		}
	}
	size := info.Size()

	// The headers the file contributes. A header in r.Headers wins.
	etag, ok := firstHeader(r.Headers, "Etag")
	if !ok {
		etag = fileETag(info.ModTime(), size)
	}
	lastModified, ok := firstHeader(r.Headers, "Last-Modified")
	if !ok {
		lastModified = fileLastModified(info.ModTime())
	}

	var ranges []byteRange
	if rangeHdr := req.Header["Range"]; len(rangeHdr) > 0 && status == http.StatusOK && rangeMethod(req.Method) {
		useRange := true
		if ifRange := req.Header["If-Range"]; len(ifRange) > 0 {
			useRange = !strings.HasPrefix(ifRange[0], "W/") && (ifRange[0] == lastModified || ifRange[0] == etag)
		}
		if useRange {
			rs, out := parseRangeHeader(rangeHdr[0], size)
			switch out.kind {
			case rangeMalformed:
				// Starlette returns from inside the block that runs the
				// background task, so it does not run.
				return writeOut(w, req, &Outgoing{Status: http.StatusBadRequest, Text: out.msg, ContentType: "text/plain; charset=utf-8"})
			case rangeNotSatisfiable:
				return writeOut(w, req, &Outgoing{
					Status: http.StatusRequestedRangeNotSatisfiable, ContentType: "text/plain; charset=utf-8",
					Headers: http.Header{"Content-Range": {"bytes */" + strconv.FormatInt(size, 10)}},
				})
			case rangeOK:
				ranges = rs
			}
		}
	}

	h := w.Header()
	for k, vs := range r.Headers {
		ck := http.CanonicalHeaderKey(k)
		h[ck] = append(h[ck], vs...)
	}
	contentType, ok := firstHeader(r.Headers, "Content-Type")
	if !ok {
		mt := r.MediaType
		if mt == "" {
			mt = guessMediaType(cmpString(r.Filename, r.Path))
		}
		if mt == "" {
			mt = "application/octet-stream"
		}
		contentType = mediaTypeHeader(mt)
		h.Set("Content-Type", contentType)
	}
	if _, ok := firstHeader(r.Headers, "Accept-Ranges"); !ok {
		h.Set("Accept-Ranges", "bytes")
	}
	if r.Filename != "" {
		if _, ok := firstHeader(r.Headers, "Content-Disposition"); !ok {
			h.Set("Content-Disposition", r.contentDisposition())
		}
	}
	bodyAllowed := status >= 200 && status != http.StatusNoContent && status != http.StatusResetContent && status != http.StatusNotModified
	if _, ok := firstHeader(r.Headers, "Content-Length"); !ok && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified {
		n := size
		if !bodyAllowed {
			n = 0
		}
		h.Set("Content-Length", strconv.FormatInt(n, 10))
	}
	if _, ok := firstHeader(r.Headers, "Last-Modified"); !ok {
		h.Set("Last-Modified", lastModified)
	}
	if _, ok := firstHeader(r.Headers, "Etag"); !ok {
		h.Set("Etag", etag)
	}

	var boundary string
	switch len(ranges) {
	case 0:
	case 1:
		status = http.StatusPartialContent
		rg := ranges[0]
		h.Set("Content-Range", "bytes "+strconv.FormatInt(rg.start, 10)+"-"+strconv.FormatInt(rg.end-1, 10)+"/"+strconv.FormatInt(size, 10))
		h.Set("Content-Length", strconv.FormatInt(rg.end-rg.start, 10))
	default:
		status = http.StatusPartialContent
		var b [13]byte
		_, _ = rand.Read(b[:])
		boundary = hex.EncodeToString(b[:])
		h.Set("Content-Type", "multipart/byteranges; boundary="+boundary)
		h.Set("Content-Length", strconv.FormatInt(multipartLength(ranges, boundary, contentType, size), 10))
	}

	w.WriteHeader(status)

	var err error
	if bodyAllowed && !head {
		err = r.writeBody(w, req, src, size, ranges, boundary, contentType)
	}
	if err != nil {
		if !errors.Is(err, ErrClientDisconnect) {
			return err
		}
		if berr := runBackgroundNoFlush(req, r.Background); berr != nil {
			return errors.Join(err, berr)
		}
		return err
	}
	return runBackground(w, req, r.Background)
}

// rangeMethod reports whether Range applies to a request method: GET and HEAD,
// compared case-insensitively as ASGI's method.upper() does.
func rangeMethod(m string) bool {
	return m == "" || asciiEqualFold(m, "get") || asciiEqualFold(m, "head")
}

func cmpString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// firstHeader returns the first value of the header with the canonical key
// name in h, looking for other spellings of the key as well (Starlette's
// headers are case-insensitive).
func firstHeader(h http.Header, name string) (string, bool) {
	if len(h) == 0 {
		return "", false
	}
	if vs, ok := h[name]; ok {
		if len(vs) == 0 {
			return "", true
		}
		return vs[0], true
	}
	for k, vs := range h {
		if http.CanonicalHeaderKey(k) == name {
			if len(vs) == 0 {
				return "", true
			}
			return vs[0], true
		}
	}
	return "", false
}

// contentDisposition is the Content-Disposition value for Filename.
func (r *FileResponse) contentDisposition() string {
	typ := cmpString(r.ContentDispositionType, "attachment")
	if q := quoteFilename(r.Filename); q != r.Filename {
		return typ + "; filename*=utf-8''" + q
	}
	return typ + `; filename="` + r.Filename + `"`
}

// quoteFilename is urllib.parse.quote(name) (safe="/").
func quoteFilename(name string) string { return respx.Quote(name, "/") }

// fileError turns an open or stat failure into the error returned before the
// first write (Starlette: RuntimeError).
func (r *FileResponse) fileError(err error) error {
	switch {
	case errors.Is(err, errNotRegular):
		return fmt.Errorf("fastapi: file at path %s is not a file", r.Path)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("fastapi: file at path %s does not exist: %w", r.Path, err)
	}
	return fmt.Errorf("fastapi: FileResponse: %w", err)
}

// stat returns the stat of the file without opening it, for a HEAD request.
func (r *FileResponse) stat() (fs.FileInfo, error) {
	var fi fs.FileInfo
	var err error
	if r.FS != nil {
		fi, err = fs.Stat(r.FS, r.Path)
	} else {
		fi, err = os.Stat(r.Path)
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return fi, nil
}

// fileSource is the opened file and its read position.
type fileSource struct {
	f      fs.File
	seeker io.Seeker
	pos    int64
}

// open opens the file and checks the stat of the opened file (not of the path),
// so the size and the content cannot disagree because the path was replaced.
func (r *FileResponse) open() (*fileSource, fs.FileInfo, error) {
	var f fs.File
	var err error
	if r.FS != nil {
		f, err = r.FS.Open(r.Path)
	} else {
		var of *os.File
		of, err = openOSFile(r.Path)
		if err == nil {
			f = of
		}
	}
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = errNotRegular
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	s := &fileSource{f: f}
	s.seeker, _ = f.(io.Seeker)
	return s, fi, nil
}

// fileReadError marks a failure on the source side of a transfer (reading or
// seeking the file), as opposed to a failed write to the client.
type fileReadError struct{ err error }

func (e *fileReadError) Error() string { return e.err.Error() }
func (e *fileReadError) Unwrap() error { return e.err }

// seek moves the read position to off. A file that cannot seek is read
// through, which only works forwards; the ranges are sorted, so that is how
// they come.
func (s *fileSource) seek(off int64) error {
	if off == s.pos {
		return nil
	}
	if s.seeker != nil {
		if _, err := s.seeker.Seek(off, io.SeekStart); err != nil {
			return &fileReadError{err}
		}
		s.pos = off
		return nil
	}
	if off < s.pos {
		return &fileReadError{errors.New("file does not support seeking backwards")}
	}
	n, err := io.CopyN(io.Discard, s.f, off-s.pos)
	s.pos += n
	if err != nil {
		return &fileReadError{err}
	}
	return nil
}

// readTrack records the error of a source Read, so that a failed read can be
// told from a failed write when io.Copy reports one error for both.
type readTrack struct {
	r   io.Reader
	err error
}

func (t *readTrack) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		t.err = err
	}
	return n, err
}

// writeTrack records the error of a destination Write.
type writeTrack struct {
	w   io.Writer
	err error
}

func (t *writeTrack) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err != nil {
		t.err = err
	}
	return n, err
}

// isSourceError reports whether an error from copying an *os.File into a
// ReaderFrom writer (the sendfile path, where neither side can be wrapped
// without losing sendfile) is a read-side failure: the os package's read
// errors, which are *fs.PathError, and EIO. Anything else (EPIPE, ECONNRESET,
// net.ErrClosed, a closed connection) is the client going away.
func isSourceError(err error) bool {
	var pe *fs.PathError
	return (errors.As(err, &pe) && (pe.Op == "read" || pe.Op == "seek")) || errors.Is(err, syscall.EIO)
}

// copyN sends n bytes from off to w. A failure of the source is returned as
// *fileReadError; any other error is from w.
func (s *fileSource) copyN(w io.Writer, off, n int64) (int64, error) {
	if err := s.seek(off); err != nil {
		return 0, err
	}
	_, isOS := s.f.(*os.File)
	var rt *readTrack
	var src io.Reader = s.f
	if !isOS {
		// Not an *os.File, so there is no sendfile to keep: record read errors.
		rt = &readTrack{r: s.f}
		src = rt
	}
	lr := &io.LimitedReader{R: src, N: n}
	var got int64
	var err error
	if _, ok := w.(io.ReaderFrom); ok {
		got, err = io.Copy(w, lr)
		if err != nil && ((rt != nil && rt.err != nil) || (isOS && isSourceError(err))) {
			err = &fileReadError{err}
		}
	} else {
		wt := &writeTrack{w: w}
		bp := fileBufPool.Get().(*[]byte)
		got, err = io.CopyBuffer(wt, lr, *bp)
		fileBufPool.Put(bp)
		if err != nil && wt.err == nil {
			err = &fileReadError{err}
		}
	}
	s.pos += got
	return got, err
}

var errShortFile = errors.New("file is shorter than expected")

// writeBody sends the body after the headers: the whole file, one range, or a
// multipart/byteranges document.
func (r *FileResponse) writeBody(w http.ResponseWriter, req *http.Request, src *fileSource, size int64, ranges []byteRange, boundary, contentType string) error {
	ctx := req.Context()
	if err := ctx.Err(); err != nil {
		return contextStopped(err)
	}
	if len(ranges) == 0 {
		return r.copyPart(ctx, w, src, 0, size)
	}
	if len(ranges) == 1 {
		return r.copyPart(ctx, w, src, ranges[0].start, ranges[0].end-ranges[0].start)
	}
	var hdr []byte
	for _, rg := range ranges {
		if err := ctx.Err(); err != nil {
			return contextStopped(err)
		}
		hdr = append(hdr[:0], "--"...)
		hdr = append(hdr, boundary...)
		hdr = append(hdr, "\r\nContent-Type: "...)
		hdr = append(hdr, contentType...)
		hdr = append(hdr, "\r\nContent-Range: bytes "...)
		hdr = strconv.AppendInt(hdr, rg.start, 10)
		hdr = append(hdr, '-')
		hdr = strconv.AppendInt(hdr, rg.end-1, 10)
		hdr = append(hdr, '/')
		hdr = strconv.AppendInt(hdr, size, 10)
		hdr = append(hdr, "\r\n\r\n"...)
		if _, err := w.Write(hdr); err != nil {
			return r.writeFailed(ctx, err)
		}
		if err := r.copyPart(ctx, w, src, rg.start, rg.end-rg.start); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\r\n"); err != nil {
			return r.writeFailed(ctx, err)
		}
	}
	if _, err := io.WriteString(w, "--"+boundary+"--"); err != nil {
		return r.writeFailed(ctx, err)
	}
	return nil
}

// copyPart sends n bytes of the file from off.
func (r *FileResponse) copyPart(ctx context.Context, w http.ResponseWriter, src *fileSource, off, n int64) error {
	got, err := src.copyN(w, off, n)
	if err != nil {
		return r.writeFailed(ctx, err)
	}
	if got != n {
		return fmt.Errorf("fastapi: file at path %s is shorter than expected: %w", r.Path, errShortFile)
	}
	return nil
}

// writeFailed classifies an error of the copy: a cancelled request context or a
// failed write is the client going away; a failed read or seek of the file is
// not.
func (r *FileResponse) writeFailed(ctx context.Context, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		return contextStopped(cerr)
	}
	if errors.Is(err, http.ErrContentLength) {
		return fmt.Errorf("fastapi: file response: %w", err)
	}
	var fre *fileReadError
	if errors.As(err, &fre) {
		return fmt.Errorf("fastapi: reading file at path %s: %w", r.Path, fre.err)
	}
	return disconnected(err)
}

// multipartLength is FileResponse.generate_multipart's content length: for each
// range the part header, the content and a CRLF, then the closing delimiter.
func multipartLength(ranges []byteRange, boundary, contentType string, size int64) int64 {
	static := int64(49 + len(boundary) + len(contentType) + len(strconv.FormatInt(size, 10)))
	total := int64(4 + len(boundary))
	for _, rg := range ranges {
		total += int64(len(strconv.FormatInt(rg.start, 10))+len(strconv.FormatInt(rg.end-1, 10))) + static + (rg.end - rg.start)
	}
	return total
}

// ResponseClass implements ResponseClassType. As a response class, FileResponse sends
// the file whose path the handler returns (FastAPI: response_class=FileResponse). The
// class has no media type of its own (Starlette sets it on the instance), so OpenAPI
// documents no content.
func (FileResponse) ResponseClass() ResponseClassInfo {
	return ResponseClassInfo{
		Render: func(status int, content any) (Responder, error) {
			path, ok := content.(string)
			if !ok {
				return nil, fmt.Errorf("FileResponse as a response class needs a string path, got %T", content)
			}
			return &FileResponse{Path: path, StatusCode: status}, nil
		},
	}
}
