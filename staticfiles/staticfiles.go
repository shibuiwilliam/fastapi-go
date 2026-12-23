package staticfiles

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/fspath"
)

// Option configures a Handler.
type Option func(*Handler)

// HTML turns HTML mode on (Starlette: html=True; default off). A request for a
// directory is answered with its index.html, and a directory URL without a
// trailing "/" is redirected (307) to the same URL with "/" appended, but only
// when the directory has an index.html. A request that matches nothing is
// answered with 404.html (status 404) when the source has one.
//
// As with every mode, all files of a Dir are served, dotfiles included (see Dir).
func HTML(on bool) Option { return func(h *Handler) { h.html = on } }

// CheckDir sets whether New and Open verify at construction that the source
// exists (Starlette: check_dir; default true): a Dir must be an existing
// directory and an FS must have a root directory.
//
// Independently of this option, and as in Starlette's one-off check_config, the
// handler checks the directories of Dir sources when requests arrive until one
// request has found them: a directory that is missing or not a directory is a
// server error (a panic with an error that says so) rather than a 404, so that
// a wrong path is loud. After a request has succeeded, a directory that goes
// missing (for example during "rm -rf static && cp -r new static") gives 404
// until it is back. So CheckDir(false) only matters when the directory is
// created after the handler: requests before that are server errors.
func CheckDir(on bool) Option { return func(h *Handler) { h.checkDir = on } }

// ModTime sets the modification time that files without one get (default: the
// time the Handler was created). It applies to files whose FileInfo has a zero
// ModTime, as those of embed.FS do; files with a real time keep it. It gives
// Last-Modified and the ETag (which is computed from the time and the size) a
// value that is the same in every replica and changes only with a new build:
//
//	staticfiles.New(staticfiles.FS(site), staticfiles.ModTime(buildTime))
//
// where buildTime is injected at build time (for example with
// -ldflags "-X main.buildUnix=...") or taken from the binary's VCS
// information. Without it each replica uses its own start time, so clients that
// revalidate against a different replica, or after a restart, get 200 again.
func ModTime(t time.Time) Option { return func(h *Handler) { h.modTime = t } }

// FollowSymlinks sets whether symlinks of a Dir are followed even when they
// lead out of the directory (Starlette: follow_symlink; default false). See Dir.
// It has no effect on FS sources.
//
// SECURITY: with FollowSymlinks(true) the directory is served through
// os.DirFS, and a symlink in it exposes whatever it points to, anywhere the
// process can read ("link -> /etc", "key.pem -> ~/.ssh/id_rsa"). Do not enable
// it for a directory that holds content you do not trust (uploads, archives
// that were unpacked, user-writable trees). By default links that lead out of
// the directory are refused.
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
// Errors are HTTPExceptions, as in Starlette: 404 "Not Found", 405 "Method
// Not Allowed" with "Allow: GET, HEAD", and 401 "Unauthorized" (the file system
// said permission denied). Mounted in an App, the handler raises them with
// fastapi.RaiseHTTPException, so the exception handlers of the App answer: by
// default {"detail": "Not Found"} as JSON, and a handler registered with
// fastapi.ExceptionHandler or fastapi.StatusExceptionHandler sees them; user
// middleware (CORS, for one) sees the response. Used outside an App, as a bare
// http.Handler, the handler writes Starlette's default response itself:
// text/plain with the phrase. The 404.html page of HTML mode is a response, not
// an exception. A WebSocket upgrade is refused with a plain 403 in both cases.
//
// An unexpected file system error (EIO, EMFILE, a misconfigured directory) is
// not answered by the handler: it panics with the error, and the App's
// server-error layer turns that into the 500 response (so custom 500 handlers
// and debug pages apply). Served by a bare net/http server, outside an App,
// the server recovers the panic, logs it and closes the connection, so the
// client sees a dropped connection instead of a 500. Wrap the handler (or run
// it in an App) if that matters.
//
// Paths. ".." segments, empty segments ("//"), NUL bytes, invalid UTF-8 and
// backslashes (and ":" on Windows) make a path unservable (404, or 404.html in HTML mode);
// "." segments are dropped. Percent-escapes have been decoded by net/http
// before, so "%2e%2e" is ".." too. Whether names are case sensitive is up to
// the file system.
//
// The 307 redirect of HTML mode (a directory URL without "/") has an absolute
// Location built from the request URL. Under (*fastapi.App).Mount it uses the
// whole path as received, including the mount prefix. Under http.StripPrefix or
// another router, which hide the prefix from the handler, the prefix is not in
// the Location and the redirect points to the wrong place; use App.Mount there.
//
// Files without a modification time (the zero time, as embed.FS reports) get
// the time the Handler was created, so that Last-Modified and the ETag are
// stable while the process runs and change after a deployment. Replicas of one
// deployment then disagree about the ETag; give them the same time with
// ModTime.
type Handler struct {
	src      Source
	html     bool
	checkDir bool
	follow   bool
	modTime  time.Time // for files with a zero modification time
	// verified is set when a request has found every directory (Starlette:
	// config_checked); from then on a missing directory is a 404.
	verified atomic.Bool
}

// New returns a Handler serving src (Starlette: StaticFiles(...)). It panics
// with the error of Open, as regexp.MustCompile does, because a source that
// does not exist is a programming error found when the app is wired. Use Open
// to get the error instead. As for Dir, everything in a directory is served,
// dotfiles included.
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
	h := &Handler{src: src, checkDir: true, modTime: time.Now().Truncate(time.Second)}
	for _, o := range opts {
		o(h)
	}
	if h.modTime.IsZero() {
		h.modTime = time.Now().Truncate(time.Second)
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

// httpError is an HTTPException that the handler raises (Starlette: StaticFiles
// raises HTTPException(404 | 405 | 401)). Inside an App the exception handlers of
// the app answer it; outside, fastapi.RaiseHTTPException writes Starlette's
// default text/plain response.
type httpError struct {
	status int
	detail string
	hdr    map[string]string
}

func (e *httpError) WriteResponse(w http.ResponseWriter, r *http.Request) error {
	fastapi.RaiseHTTPException(w, r, &fastapi.HTTPException{StatusCode: e.status, Detail: e.detail, Headers: e.hdr})
	return nil
}

func errNotFound() *httpError { return &httpError{status: http.StatusNotFound, detail: "Not Found"} }

func errUnauthorized() *httpError {
	return &httpError{status: http.StatusUnauthorized, detail: "Unauthorized"}
}

// ServeHTTP implements http.Handler (Starlette: StaticFiles.__call__).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isUpgrade(r) {
		// Starlette closes the WebSocket without accepting it: no exception.
		h.write(w, r, fastapi.NewPlainTextResponse(http.StatusForbidden, "Forbidden"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.write(w, r, &httpError{status: http.StatusMethodNotAllowed, detail: "Method Not Allowed", hdr: map[string]string{"Allow": "GET, HEAD"}})
		return
	}
	verified := h.verified.Load()
	fsyses, release, err := h.src.acquire(h.follow, verified)
	if err == nil && !verified {
		h.verified.Store(true)
	}
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			h.write(w, r, errUnauthorized())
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
	tw := &trackWriter{ResponseWriter: w}
	err := resp.WriteResponse(tw, r)
	switch {
	case err == nil, errors.Is(err, fastapi.ErrClientDisconnect):
	case errors.Is(err, fs.ErrNotExist) && !tw.wrote:
		_ = errNotFound().WriteResponse(w, r)
	default:
		panic(err)
	}
}

// trackWriter records whether the response has been started, so that an error
// response is only written when nothing was sent yet. It keeps the optional
// interfaces that matter: io.ReaderFrom (sendfile), http.Flusher and, through
// Unwrap, http.ResponseController.
type trackWriter struct {
	http.ResponseWriter
	wrote bool
}

func (t *trackWriter) WriteHeader(code int) {
	if code >= 200 || code == http.StatusSwitchingProtocols {
		t.wrote = true
	}
	t.ResponseWriter.WriteHeader(code)
}

func (t *trackWriter) Write(p []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(p)
}

func (t *trackWriter) ReadFrom(src io.Reader) (int64, error) {
	t.wrote = true
	if rf, ok := t.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(src)
	}
	return io.Copy(struct{ io.Writer }{t.ResponseWriter}, src)
}

func (t *trackWriter) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (t *trackWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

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
			return errUnauthorized(), nil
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
		return errNotFound(), nil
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

// isNotFound reports whether err says the name does not lead to a file (see
// fspath.IsNotFound).
func isNotFound(err error) bool { return fspath.IsNotFound(err) }

// fileResponse is a FileResponse of f with the stat that was already made
// (Starlette: FileResponse(full_path, stat_result=...)).
func (h *Handler) fileResponse(f *found, status int) *fastapi.FileResponse {
	info := f.info
	if info.ModTime().IsZero() {
		info = modTimeInfo{FileInfo: info, mod: h.modTime}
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
