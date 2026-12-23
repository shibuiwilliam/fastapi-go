package staticfiles

import (
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"syscall"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Option configures a Handler.
type Option func(*Handler)

// HTML turns HTML mode on (Starlette: html=True; default off). A request for a
// directory is answered with its index.html, and a directory URL without a
// trailing "/" is redirected (307) to the same URL with "/" appended, but only
// when the directory has an index.html. A request that matches nothing is
// answered with 404.html (status 404) when the source has one.
func HTML(on bool) Option { return func(h *Handler) { h.html = on } }

// CheckDir sets whether New and Open verify at construction that the source
// exists (Starlette: check_dir; default true): a Dir must be an existing
// directory and an FS must have a root directory. With CheckDir(false) a
// directory that is missing later still makes each request a server error (a
// panic with an error that says so), not a 404, as with Starlette's one-off
// check_config on the first request.
func CheckDir(on bool) Option { return func(h *Handler) { h.checkDir = on } }

// FollowSymlinks sets whether symlinks of a Dir are followed even when they
// lead out of the directory (Starlette: follow_symlink; default false). See Dir.
// It has no effect on FS sources.
func FollowSymlinks(on bool) Option { return func(h *Handler) { h.follow = on } }

// Handler serves static files (Starlette: StaticFiles; FastAPI re-exports it as
// fastapi.staticfiles.StaticFiles). It is an http.Handler for
// (*fastapi.App).Mount; the request path it sees is the part below the mount
// prefix. A Handler is safe for concurrent use.
//
// Requests. Only GET and HEAD are served; any other method gets 405 with
// "Allow: GET, HEAD". A WebSocket upgrade request is refused with 403
// (Starlette closes the socket before accepting it). Responses come from
// fastapi.FileResponse, so Content-Type, Content-Length, ETag, Last-Modified,
// Accept-Ranges and Range requests are the same as Starlette's. A request with
// a matching If-None-Match or an If-Modified-Since that is not older than the
// file is answered with 304 and only the Cache-Control, Content-Location, Date,
// ETag, Expires and Vary headers (fastapi.IsNotModified).
//
// Errors are plain text: 404 "Not Found", 405 "Method Not Allowed", 401
// "Unauthorized" (the file system said permission denied, as in Starlette). An
// unexpected file system error panics, so that the App's server-error layer
// (or net/http) reports it; the handler does not write a 500 itself. These
// responses are written by the handler, so the App's HTTPException handlers do
// not see them.
//
// Paths. ".." segments, empty segments ("//"), NUL bytes and backslashes (and
// ":" on Windows) make a path unservable (404, or 404.html in HTML mode);
// "." segments are dropped. Percent-escapes have been decoded by net/http
// before, so "%2e%2e" is ".." too. Whether names are case sensitive is up to
// the file system.
//
// Files without a modification time (the zero time, as embed.FS reports) get
// the time the Handler was created, so that Last-Modified and the ETag are
// stable while the process runs and change after a deployment.
type Handler struct {
	src      Source
	html     bool
	checkDir bool
	follow   bool
	created  time.Time
}

// New returns a Handler serving src (Starlette: StaticFiles(...)). It panics
// with the error of Open, as regexp.MustCompile does, because a source that
// does not exist is a programming error found when the app is wired. Use Open
// to get the error instead.
func New(src Source, opts ...Option) *Handler {
	h, err := Open(src, opts...)
	if err != nil {
		panic(err)
	}
	return h
}

// Open is New returning the error: it fails when the source is empty or, unless
// CheckDir(false) was given, when it does not exist (Starlette: RuntimeError
// "Directory '...' does not exist").
func Open(src Source, opts ...Option) (*Handler, error) {
	h := &Handler{src: src, checkDir: true, created: time.Now().Truncate(time.Second)}
	for _, o := range opts {
		o(h)
	}
	if len(src.parts) == 0 {
		return nil, src.check() // the "no source" error
	}
	if h.checkDir {
		if err := src.check(); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// text is what Starlette's HTTPException handler writes: the status phrase as
// text/plain.
func text(status int, msg string, hdr http.Header) *fastapi.PlainTextResponse {
	return &fastapi.PlainTextResponse{StatusCode: status, Content: msg, Headers: hdr}
}

// ServeHTTP implements http.Handler (Starlette: StaticFiles.__call__).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isUpgrade(r) {
		h.write(w, r, text(http.StatusForbidden, "Forbidden", nil))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.write(w, r, text(http.StatusMethodNotAllowed, "Method Not Allowed", http.Header{"Allow": {"GET, HEAD"}}))
		return
	}
	fsyses, release, err := h.src.acquire(h.follow)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			h.write(w, r, text(http.StatusUnauthorized, "Unauthorized", nil))
			return
		}
		panic(err)
	}
	defer release()

	resp, err := h.response(r, fsyses)
	if err != nil {
		panic(err)
	}
	h.write(w, r, resp)
}

// write sends resp. A client that went away is not an error; a file that
// vanished between the lookup and the open is a 404; anything else panics.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, resp fastapi.Responder) {
	err := resp.WriteResponse(w, r)
	switch {
	case err == nil, errors.Is(err, fastapi.ErrClientDisconnect):
	case errors.Is(err, fs.ErrNotExist):
		_ = text(http.StatusNotFound, "Not Found", nil).WriteResponse(w, r)
	default:
		panic(err)
	}
}

func isUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

// found is a file or directory located in one of the file systems.
type found struct {
	fsys fs.FS
	name string
	info fs.FileInfo
}

// response is StaticFiles.get_response.
func (h *Handler) response(r *http.Request, fsyses []fs.FS) (fastapi.Responder, error) {
	unauthorized := func(err error) (fastapi.Responder, error) {
		if errors.Is(err, fs.ErrPermission) {
			return text(http.StatusUnauthorized, "Unauthorized", nil), nil
		}
		return nil, err
	}
	notFound := func() (fastapi.Responder, error) {
		if h.html {
			// 404.html in HTML mode. No 304 here, as in Starlette.
			f, err := lookup(fsyses, "404.html")
			if err != nil {
				return unauthorized(err)
			}
			if f != nil && f.info.Mode().IsRegular() {
				return h.fileResponse(f, http.StatusNotFound), nil
			}
		}
		return text(http.StatusNotFound, "Not Found", nil), nil
	}

	name, ok := cleanPath(r.URL.Path)
	if !ok {
		return notFound()
	}
	f, err := lookup(fsyses, name)
	if err != nil {
		return unauthorized(err)
	}
	switch {
	case f == nil:
	case f.info.Mode().IsRegular():
		return h.fileOrNotModified(r, f), nil
	case f.info.IsDir() && h.html:
		idx, err := lookup(fsyses, joinName(name, "index.html"))
		if err != nil {
			return unauthorized(err)
		}
		if idx != nil && idx.info.Mode().IsRegular() {
			if !strings.HasSuffix(r.URL.Path, "/") {
				// Directory URLs always end in "/". The whole URL, including the
				// part of the path that a mount took off, comes from the request.
				u := fastapi.NewRequest(r).AbsoluteURL()
				return &fastapi.RedirectResponse{URL: u.WithPath(u.Path() + "/").String()}, nil
			}
			return h.fileOrNotModified(r, idx), nil
		}
	}
	return notFound()
}

func joinName(dir, file string) string {
	if dir == "." {
		return file
	}
	return dir + "/" + file
}

// lookup is StaticFiles.lookup_path: the first file system that has name. A
// nil result with a nil error means not found. A permission error is returned
// as is (Starlette: PermissionError, answered with 401); every other error that
// does not mean "no such file" is returned too and ends as a server error.
func lookup(fsyses []fs.FS, name string) (*found, error) {
	for _, fsys := range fsyses {
		info, err := fs.Stat(fsys, name)
		if err == nil {
			return &found{fsys: fsys, name: name, info: info}, nil
		}
		if !isNotFound(err) {
			return nil, err
		}
	}
	return nil, nil
}

// isNotFound reports whether err says the name does not lead to a file: it
// does not exist, a component is not a directory, the name or a link chain is
// too long, or (os.Root) a symlink points out of the directory.
func isNotFound(err error) bool {
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrInvalid),
		errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ENAMETOOLONG), errors.Is(err, syscall.ELOOP):
		return true
	}
	// os has no exported values for these errors of os.Root (the second one is
	// what platforms without openat report for a file in the middle of a path).
	msg := err.Error()
	return strings.Contains(msg, "path escapes from parent") || strings.HasSuffix(msg, "not a directory")
}

// fileResponse is a FileResponse of f with the stat that was already made
// (Starlette: FileResponse(full_path, stat_result=...)).
func (h *Handler) fileResponse(f *found, status int) *fastapi.FileResponse {
	info := f.info
	if info.ModTime().IsZero() {
		info = modTimeInfo{FileInfo: info, mod: h.created}
	}
	return &fastapi.FileResponse{FS: f.fsys, Path: f.name, StatusCode: status, Stat: info}
}

// fileOrNotModified is StaticFiles.file_response.
func (h *Handler) fileOrNotModified(r *http.Request, f *found) fastapi.Responder {
	resp := h.fileResponse(f, 0)
	hdr := http.Header{
		"Etag":          {fastapi.FileETag(resp.Stat)},
		"Last-Modified": {fastapi.FileLastModified(resp.Stat)},
	}
	if fastapi.IsNotModified(hdr, r.Header) {
		return fastapi.NewNotModifiedResponse(hdr)
	}
	return resp
}

// modTimeInfo gives a file a modification time.
type modTimeInfo struct {
	fs.FileInfo
	mod time.Time
}

func (m modTimeInfo) ModTime() time.Time { return m.mod }
