package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/internal/fspath"
)

// Frontend: a static frontend build (a single page application) served as
// low-priority routes (FastAPI: app.frontend and router.frontend, _FrontendRoute,
// _FrontendRouteGroup and _FrontendStaticFiles in routing.py).
//
// The routes are low priority in the router (dispatch.go, unmatched): the router tries
// its routes in registration order and answers 405 for a path that matches with
// another method, then tries redirect_slashes, and only then looks at the frontends,
// the most specific path first, before it answers 404. So an API route, a mount and
// the docs always win over the frontend, whatever the order of the registrations.
//
// The dependencies of the app, the router and the include run for the frontend
// like for any route (the entry goes through the pipeline of an API route that
// returns a Responder), and the Response and BackgroundTasks they use are merged into
// the response. One difference from FastAPI: the function-scoped cleanups run before
// the response is written, not after (FastAPI enters both exit stacks around the
// whole response).

// FrontendFallback says what a frontend answers for a path that is not a file of the
// build (FastAPI: the fallback argument).
type FrontendFallback uint8

const (
	// FallbackAuto (the default; FastAPI: "auto") answers with 404.html and status 404
	// when the build has one, else with index.html when the request is a navigation
	// request and the build has an index.html, else with the plain 404.
	FallbackAuto FrontendFallback = iota
	// FallbackIndexHTML (FastAPI: "index.html") answers a navigation request with
	// index.html and status 200, as a single page application needs, and any other
	// request with 404. A navigation request is one whose Accept header includes
	// text/html or application/xhtml+xml with a quality other than 0.
	FallbackIndexHTML
	// Fallback404HTML (FastAPI: "404.html") answers with 404.html and status 404.
	Fallback404HTML
	// FallbackNone (FastAPI: fallback=None) answers a path that is not a file with
	// the plain 404.
	FallbackNone
)

// String returns the name that FastAPI uses.
func (f FrontendFallback) String() string {
	switch f {
	case FallbackAuto:
		return "auto"
	case FallbackIndexHTML:
		return "index.html"
	case Fallback404HTML:
		return "404.html"
	case FallbackNone:
		return "none"
	}
	return "FrontendFallback(" + strconv.Itoa(int(f)) + ")"
}

// FrontendSource is where the files of a frontend build are. Make one with
// FrontendDir or FrontendFS; the zero value is invalid.
type FrontendSource struct {
	dir  string
	fsys fs.FS
}

// FrontendDir serves the build in the operating-system directory dir (FastAPI:
// directory=). The directory is read at every request, so a new build that replaces
// it is served at once. Symbolic links are followed only while they stay inside dir
// (FastAPI: follow_symlink=False); everything in dir is served, dotfiles included.
func FrontendDir(dir string) FrontendSource { return FrontendSource{dir: dir} }

// FrontendFS serves the build in fsys, for example an embed.FS narrowed with fs.Sub
// to the directory of the build. Files without a modification time (an embed.FS)
// get the time the frontend was registered.
//
// SECURITY: unlike FrontendDir, which opens the directory with os.OpenRoot and refuses
// a symbolic link that leads out of it, an fs.FS is trusted as given.
// FrontendFS(os.DirFS(dir)) follows every symbolic link, so a link in dir exposes whatever
// it points to ("link -> /etc"). The same caution as staticfiles.FollowSymlinks applies: do
// not serve a directory that holds content you do not trust through os.DirFS. Prefer
// FrontendDir, or an embed.FS.
func FrontendFS(fsys fs.FS) FrontendSource { return FrontendSource{fsys: fsys} }

func (s FrontendSource) valid() bool { return s.dir != "" || s.fsys != nil }

// FrontendOption configures Frontend.
type FrontendOption interface{ applyFrontend(c *frontendConfig) }

type frontendConfig struct {
	fallback     FrontendFallback
	check, setCk bool
}

type frontendOption func(c *frontendConfig)

func (o frontendOption) applyFrontend(c *frontendConfig) { o(c) }

// WithFrontendFallback sets what the frontend answers for a path that is not a file of the
// build (FastAPI: fallback=; the default is FallbackAuto).
func WithFrontendFallback(f FrontendFallback) FrontendOption {
	return frontendOption(func(c *frontendConfig) { c.fallback = f })
}

// WithFrontendCheckDir sets whether Build checks that the build exists (FastAPI:
// check_dir=): the directory must exist and an explicit fallback (FallbackIndexHTML,
// Fallback404HTML) must be a file of it. Without this option FastAPI's "auto" applies:
// the check is skipped, with a warning when the directory is missing, if the
// environment variable FASTAPI_ENV is "development" (the frontend is built by another
// process while the server runs), and made otherwise. A directory that is not there when a
// request needs it is a server error either way.
func WithFrontendCheckDir(on bool) FrontendOption {
	return frontendOption(func(c *frontendConfig) { c.check, c.setCk = on, true })
}

// Frontend serves a static frontend build as low-priority routes (FastAPI:
// router.frontend). Use it for the tools that build static files into a directory
// ("dist"): the path operations of the router and everything registered on the app
// are tried first, and the build only answers what no route matched. See Frontend on
// the App, whose documentation holds the details. The path is joined with the prefix
// of the router and of the includes above it (the path "/" is the prefix itself).
func (r *APIRouter) Frontend(path string, src FrontendSource, opts ...FrontendOption) {
	r.add(newFrontendEntry(r, path, src, opts))
}

// Frontend serves a static frontend build as low-priority routes (FastAPI:
// app.frontend):
//
//	app.Frontend("/", fastapi.FrontendDir("dist"))
//
// The build answers GET and HEAD requests below path, the whole site for "/". A path
// that is a file of the build is served as StaticFiles serves it (Content-Type,
// ETag, Last-Modified, Range, 304); a directory is served as its index.html, with a
// 307 to the URL with a trailing "/" when the request had none. What is not a file
// is answered as the fallback says (WithFrontendFallback; the default FallbackAuto): the
// 404.html of the build with status 404, or index.html with status 200 for a
// navigation request (an Accept with text/html or application/xhtml+xml, quality
// not 0), or the 404 of the app ({"detail":"Not Found"}). Any other method is 405
// for a file of the build and 404 for the rest, both answered by the HTTPException
// handlers of the app (the 405 has no Allow header, as in FastAPI).
//
// The frontend is low priority: the router first tries its own routes (and the
// mounts) in registration order, then answers 405 for a path that matches with another
// method, then tries redirect_slashes; only a request that nothing matched gets to the
// frontends. When several frontends match, the one with the longest path wins (the one
// registered first when they are equal). The dependencies of the app, of the router and of the include (Dependencies) run
// before the file is served, for GET and HEAD. A WebSocket handshake never reaches a
// frontend, and the frontend is not in the OpenAPI document.
//
// Misuse that is visible locally panics: a path that is empty or does not start with
// "/", a source made by neither FrontendDir nor FrontendFS, an invalid fallback.
// The rest (a path with a parameter, a directory that is missing, unless the check
// is off, see WithFrontendCheckDir) is reported by Build.
func (a *App) Frontend(path string, src FrontendSource, opts ...FrontendOption) {
	a.router.Frontend(path, src, opts...)
}

// frontendIn is the input of the frontend entry: the request it serves.
type frontendIn struct {
	Req *Request
	// Resp is the response that the dependencies share (FastAPI: sub_response); its
	// headers are added to the response of the build.
	Resp *responses.Response
}

// frontendPathKey is the key under which the dispatcher puts the path below the frontend
// (without the leading "/") in the request (as a path value). It cannot be the name of
// a path parameter, which has no ".".
const frontendPathKey = dispatch.FrontendPathKey

// frontendRoute is the payload of a routeFrontend entry.
type frontendRoute struct {
	fsys     fs.FS
	display  string // the directory, for messages
	fallback FrontendFallback
	// modTime is the modification time of the files that have none.
	modTime time.Time
}

// newFrontendEntry builds the entry of Frontend.
func newFrontendEntry(r *APIRouter, path string, src FrontendSource, opts []FrontendOption) *routeEntry {
	if path == "" {
		panic("fastapi: Frontend: a frontend path cannot be empty")
	}
	if !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("fastapi: Frontend(%s): a frontend path must start with '/'", path))
	}
	if !src.valid() || (src.dir != "" && src.fsys != nil) {
		panic(fmt.Sprintf("fastapi: Frontend(%s): the source must be made with FrontendDir or FrontendFS", path))
	}
	var cfg frontendConfig
	for _, o := range opts {
		if o != nil {
			o.applyFrontend(&cfg)
		}
	}
	if cfg.fallback > FallbackNone {
		panic(fmt.Sprintf("fastapi: Frontend(%s): invalid fallback %v", path, cfg.fallback))
	}
	if path != "/" {
		path = strings.TrimRight(path, "/")
	}
	fe := &frontendRoute{fallback: cfg.fallback, modTime: time.Now().Truncate(time.Second)}
	if src.dir != "" {
		fe.fsys, fe.display = dirRootFS{src.dir}, src.dir
	} else {
		fe.fsys, fe.display = src.fsys, "(file system)"
	}
	e := &routeEntry{
		kind:     routeFrontend,
		path:     joinFrontendPaths(r.cfg.group.prefix, path),
		router:   r,
		name:     "frontend",
		inType:   reflect.TypeFor[frontendIn](),
		out:      outInfo{kind: outResponder, typ: reflect.TypeFor[responses.Responder]()},
		newIn:    func() any { return new(frontendIn) },
		frontend: fe,
	}
	e.common = combineCommon(r.cfg.common, commonConfig{})
	e.call = func(_ context.Context, in any) (any, error) {
		fin := in.(*frontendIn)
		resp, err := fe.get(fin.Req)
		if err != nil {
			return nil, err
		}
		if fin.Resp != nil {
			// FastAPI: response.headers.raw.extend(solved_result.response.headers.raw).
			addHeaders(resp, fin.Resp.Headers)
		}
		return resp, nil
	}
	fail := func(format string, args ...any) {
		e.errs = append(e.errs, fmt.Errorf("fastapi: %s: %s", e.label(), fmt.Sprintf(format, args...)))
	}
	if strings.ContainsAny(path, "{}") {
		fail("a frontend path cannot have path parameters (it is a literal prefix)")
		return e
	}
	check := cfg.check
	if !cfg.setCk {
		check = resolveCheckDir(src)
	}
	if check {
		if err := fe.checkSource(src, cfg.fallback); err != nil {
			fail("%v", err)
		}
	}
	return e
}

// resolveCheckDir is check_dir="auto" (FastAPI: _resolve_frontend_check_dir): the check
// is made unless FASTAPI_ENV is "development", in which case a missing directory is
// only warned about.
func resolveCheckDir(src FrontendSource) bool {
	if os.Getenv("FASTAPI_ENV") != "development" {
		return true
	}
	if src.dir != "" {
		if fi, err := os.Stat(src.dir); err != nil || !fi.IsDir() {
			slog.Warn(fmt.Sprintf("fastapi: Frontend directory %q does not exist. Resolved absolute path: %q", src.dir, absPath(src.dir)))
		}
	}
	return false
}

func absPath(p string) string {
	if abs, err := filepath.EvalSymlinks(p); err == nil {
		if abs, err = filepath.Abs(abs); err == nil {
			return abs
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// checkSource is the check of check_dir: the directory exists and an explicit
// fallback file is in it.
func (fe *frontendRoute) checkSource(src FrontendSource, fallback FrontendFallback) error {
	if src.dir != "" {
		if fi, err := os.Stat(src.dir); err != nil || !fi.IsDir() {
			return fmt.Errorf("Frontend directory %q does not exist. Resolved absolute path: %q", src.dir, absPath(src.dir)) //nolint:staticcheck // mirrors FastAPI's message
		}
	} else if fi, err := fs.Stat(src.fsys, "."); err != nil || !fi.IsDir() {
		return errors.New("the file system of the frontend has no root directory")
	}
	var name string
	switch fallback {
	case FallbackIndexHTML:
		name = "index.html"
	case Fallback404HTML:
		name = "404.html"
	default:
		return nil
	}
	if fi, err := fs.Stat(fe.fsys, name); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("Frontend fallback file %q does not exist in directory %q. Resolved absolute directory: %q", //nolint:staticcheck // mirrors FastAPI's message
			name, fe.display, absPath(fe.display))
	}
	return nil
}

// joinFrontendPaths is _join_frontend_paths: the path "/" is the prefix itself.
func joinFrontendPaths(prefix, path string) string {
	switch {
	case prefix == "":
		return path
	case path == "/":
		return prefix
	}
	return prefix + path
}

// frontendSpecificity is _frontend_path_specificity: the longer the path, the more
// specific.
func frontendSpecificity(path string) int {
	if path == "/" {
		return 0
	}
	return len(path)
}

// frontendRest is _get_frontend_path: what of routePath is below the frontend path,
// without the leading "/" ("" for the path itself); ok is false when routePath is not
// below it.
func frontendRest(path, routePath string) (rest string, ok bool) {
	if path == "/" {
		return strings.TrimLeft(routePath, "/"), true
	}
	if routePath == path {
		return "", true
	}
	if rest, ok = strings.CutPrefix(routePath, path+"/"); ok {
		return rest, true
	}
	return "", false
}

// dirRootFS is the fs.FS of FrontendDir: it opens the directory at every call, as an
// os.Root, so that a symbolic link cannot lead out of it and a build that is replaced is
// seen at once. The file that Open returns stays valid after the root is closed.
type dirRootFS struct{ dir string }

// frontendDirError is a directory that cannot be served: not a "not found" for a file
// (a server error, so that a wrong path is loud).
type frontendDirError struct {
	dir string
	err error
}

func (e *frontendDirError) Error() string {
	return fmt.Sprintf("Frontend directory %q cannot be opened: %v. Resolved absolute path: %q", e.dir, e.err, absPath(e.dir))
}

func (d dirRootFS) root() (*os.Root, error) {
	root, err := os.OpenRoot(d.dir)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, err
		}
		return nil, &frontendDirError{d.dir, errors.Unwrap(err)}
	}
	return root, nil
}

func (d dirRootFS) Open(name string) (fs.File, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(name)
}

func (d dirRootFS) Stat(name string) (fs.FileInfo, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Stat(name)
}

// stat is _lookup_path: the FileInfo of name, nil when there is no such file. A
// permission error is a 401, any other failure a server error.
func (fe *frontendRoute) stat(name string) (fs.FileInfo, error) {
	info, err := fs.Stat(fe.fsys, name)
	switch {
	case err == nil:
		return info, nil
	case fspath.IsNotFound(err):
		return nil, nil
	case errors.Is(err, fs.ErrPermission):
		return nil, exceptions.NewHTTPException(http.StatusUnauthorized, nil)
	}
	return nil, err
}

// resource is _lookup_static_resource: a regular file, or the index.html of a
// directory (isIndex).
func (fe *frontendRoute) resource(name string) (file string, info fs.FileInfo, isIndex bool, err error) {
	info, err = fe.stat(name)
	if err != nil || info == nil {
		return "", nil, false, err
	}
	if info.Mode().IsRegular() {
		return name, info, false, nil
	}
	if info.IsDir() {
		idx := joinName(name, "index.html")
		ii, err := fe.stat(idx)
		if err != nil {
			return "", nil, false, err
		}
		if ii != nil && ii.Mode().IsRegular() {
			return idx, ii, true, nil
		}
	}
	return "", nil, false, nil
}

func joinName(dir, file string) string {
	if dir == "." {
		return file
	}
	return dir + "/" + file
}

// get is _FrontendStaticFiles.get_response: the response for req, or the error that
// the exception handlers of the app answer (HTTPException 404, 405 and 401).
func (fe *frontendRoute) get(req *Request) (responses.Responder, error) {
	name, ok := fspath.Clean(req.PathValue(frontendPathKey))
	if !ok {
		// A path that cannot be a name is a path that is not there: the fallback answers.
		name = ""
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		if ok {
			file, _, _, err := fe.resource(name)
			if err != nil {
				return nil, err
			}
			if file != "" {
				return nil, exceptions.NewHTTPException(http.StatusMethodNotAllowed, nil)
			}
		}
		return nil, exceptions.NewHTTPException(http.StatusNotFound, nil)
	}
	if ok {
		file, info, isIndex, err := fe.resource(name)
		if err != nil {
			return nil, err
		}
		if file != "" {
			if isIndex && !strings.HasSuffix(scopePathOf(req), "/") {
				u := req.AbsoluteURL()
				return responses.NewRedirectResponse(u.WithPath(u.Path() + "/").String()), nil
			}
			return fe.file(req, file, info, 0), nil
		}
	}
	// Not a file of the build.
	switch fe.fallback {
	case Fallback404HTML:
		return fe.fallbackResponse(req, "404.html", http.StatusNotFound)
	case FallbackAuto:
		has, err := fe.fileExists("404.html")
		if err != nil {
			return nil, err
		}
		if has {
			return fe.fallbackResponse(req, "404.html", http.StatusNotFound)
		}
	}
	if (fe.fallback == FallbackIndexHTML || fe.fallback == FallbackAuto) && isNavigationRequest(req.Header.Get("Accept")) {
		has := fe.fallback == FallbackIndexHTML
		if !has {
			var err error
			if has, err = fe.fileExists("index.html"); err != nil {
				return nil, err
			}
		}
		if has {
			return fe.fallbackResponse(req, "index.html", http.StatusOK)
		}
	}
	return nil, exceptions.NewHTTPException(http.StatusNotFound, nil)
}

// scopePathOf is scope["path"]: the path of the request including the root path.
func scopePathOf(req *Request) string {
	if ci := req.info(); ci != nil && ci.Path != "" {
		return ci.Path
	}
	if req.URL == nil {
		return ""
	}
	return req.URL.Path
}

// fileExists is _fallback_file_exists.
func (fe *frontendRoute) fileExists(name string) (bool, error) {
	info, err := fe.stat(name)
	return err == nil && info != nil && info.Mode().IsRegular(), err
}

// fallbackResponse is _fallback_response: the file name, with the status.
func (fe *frontendRoute) fallbackResponse(req *Request, name string, status int) (responses.Responder, error) {
	info, err := fe.stat(name)
	if err != nil {
		return nil, err
	}
	if info == nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("Frontend fallback file %q does not exist in directory %q. Resolved absolute directory: %q", //nolint:staticcheck // mirrors FastAPI's message
			name, fe.display, absPath(fe.display))
	}
	return fe.file(req, name, info, status), nil
}

// file is StaticFiles.file_response: the file, or a 304 when the request's validators
// match (also for a fallback file, as in FastAPI).
func (fe *frontendRoute) file(req *Request, name string, info fs.FileInfo, status int) responses.Responder {
	if info.ModTime().IsZero() {
		info = modTimeInfo{FileInfo: info, mod: fe.modTime}
	}
	resp := &responses.FileResponse{FS: fe.fsys, Path: name, StatusCode: status, Stat: info}
	hdr := http.Header{
		"Etag":          {responses.FileETag(info)},
		"Last-Modified": {responses.FileLastModified(info)},
	}
	if responses.IsNotModified(hdr, req.Header) {
		return responses.NewNotModifiedResponse(hdr)
	}
	return resp
}

// addHeaders appends h to the headers of resp, a response of get.
func addHeaders(resp responses.Responder, h http.Header) {
	var dst *http.Header
	switch x := resp.(type) {
	case *responses.FileResponse:
		dst = &x.Headers
	case *responses.RedirectResponse:
		dst = &x.Headers
	case *responses.Response:
		dst = &x.Headers
	}
	if dst == nil || len(h) == 0 {
		return
	}
	if *dst == nil {
		*dst = make(http.Header, len(h))
	}
	for k, vs := range h {
		for _, v := range vs {
			dst.Add(k, v)
		}
	}
}

// modTimeInfo gives a file a modification time.
type modTimeInfo struct {
	fs.FileInfo
	mod time.Time
}

func (m modTimeInfo) ModTime() time.Time { return m.mod }

// isNavigationRequest is _is_frontend_navigation_request: the Accept header names
// text/html or application/xhtml+xml with a quality other than 0.
func isNavigationRequest(accept string) bool {
	for raw := range strings.SplitSeq(accept, ",") {
		media, q := parseAcceptItem(raw)
		if (media == "text/html" || media == "application/xhtml+xml") && q != 0 {
			return true
		}
	}
	return false
}

// parseAcceptItem is _iter_accept_media_types for one item: the media type as
// email.message.Message.get_content_type gives it (lower case; "text/plain" when what
// precedes the first ";" has not exactly one "/"), and the q parameter as float()
// reads it (1 when it is missing or not a number).
func parseAcceptItem(raw string) (media string, q float64) {
	raw = strings.TrimSpace(raw)
	head, params, _ := strings.Cut(raw, ";")
	media = strings.ToLower(strings.TrimSpace(head))
	if strings.Count(media, "/") != 1 {
		media = "text/plain"
	}
	q = 1
	for p := range strings.SplitSeq(params, ";") {
		k, v, _ := strings.Cut(p, "=")
		if !strings.EqualFold(strings.TrimSpace(k), "q") {
			continue
		}
		// The first q decides, valid or not (Message.get_param).
		v = strings.TrimSpace(v)
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		if f, ok := pyFloat(v); ok {
			q = f
		}
		break
	}
	return media, q
}

// pyFloat is Python's float(s) for the forms that ParseFloat reads differently: no
// hexadecimal, and underscores between digits.
func pyFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "xXpP") {
		return 0, false
	}
	if strings.Contains(s, "_") {
		for i := 0; i < len(s); i++ {
			if s[i] != '_' {
				continue
			}
			if i == 0 || i == len(s)-1 || !isDigit(s[i-1]) || !isDigit(s[i+1]) {
				return 0, false
			}
		}
		s = strings.ReplaceAll(s, "_", "")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && errors.Is(ne.Err, strconv.ErrRange) {
			return f, true // float("1e999") is inf
		}
		return 0, false
	}
	return f, true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// frontendHandler serves a frontend: GET and HEAD go through the pipeline of an API
// route (the dependencies run, the file is the response), any other method is answered
// without the dependencies (FastAPI: only a full match runs them) with the 405 or 404
// that get raises.
type frontendHandler struct {
	plan http.Handler
	fe   *frontendRoute
}

func (h frontendHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		h.plan.ServeHTTP(w, r)
		return
	}
	_, err := h.fe.get(NewRequest(r))
	if err == nil {
		err = exceptions.NewHTTPException(http.StatusNotFound, nil)
	}
	panic(err)
}
