package staticfiles_test

// Ports of .ref/starlette/tests/test_staticfiles.py (Starlette a82d635). The
// test names follow the Python ones.

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type result struct {
	*http.Response
	body string
}

func do(t *testing.T, h http.Handler, method, target string, hdr ...string) result {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return serve(t, h, req)
}

func serve(t *testing.T, h http.Handler, req *http.Request) result {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return result{res, string(b)}
}

func (r result) want(t *testing.T, status int, body string) {
	t.Helper()
	if r.StatusCode != status {
		t.Errorf("status = %d, want %d (body %q)", r.StatusCode, status, r.body)
	}
	if body != "\x00" && r.body != body {
		t.Errorf("body = %q, want %q", r.body, body)
	}
}

func newDir(t *testing.T, opts ...staticfiles.Option) (string, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	return dir, staticfiles.New(staticfiles.Dir(dir), opts...)
}

func TestStaticFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	res := do(t, h, "GET", "/example.txt")
	res.want(t, 200, "<file content>")
	if ct := res.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
	if res.Header.Get("Etag") == "" || res.Header.Get("Last-Modified") == "" || res.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("missing FileResponse headers: %v", res.Header)
	}
}

func TestStaticFilesHeadWithMiddleware(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), strings.Repeat("x", 100))
	inner := staticfiles.New(staticfiles.Dir(dir))
	h := http.StripPrefix("/static", inner)
	res := do(t, h, "HEAD", "/static/example.txt")
	res.want(t, 200, "")
	if got := res.Header.Get("Content-Length"); got != "100" {
		t.Errorf("content-length = %q", got)
	}
}

func TestStaticFilesPost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
		res := do(t, h, m, "/example.txt")
		res.want(t, 405, "Method Not Allowed")
		if got := res.Header.Get("Allow"); got != "GET, HEAD" {
			t.Errorf("%s: allow = %q", m, got)
		}
	}
}

func TestStaticFilesWithDirectoryReturns404(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	res := do(t, h, "GET", "/")
	res.want(t, 404, "Not Found")
	if ct := res.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("content-type = %q", ct)
	}
}

func TestStaticFilesWithMissingFileReturns404(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/404.txt").want(t, 404, "Not Found")
	do(t, h, "GET", "/foo/example.txt").want(t, 404, "Not Found")
	do(t, h, "GET", "/example.txt/foo").want(t, 404, "Not Found")
}

func TestStaticFilesInstantiatedWithMissingDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "no_such_directory")
	_, err := staticfiles.Open(staticfiles.Dir(dir))
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("err = %v", err)
	}
	func() {
		defer func() {
			r := recover()
			e, ok := r.(error)
			if !ok || !strings.Contains(e.Error(), "does not exist") {
				t.Errorf("recover() = %v", r)
			}
		}()
		staticfiles.New(staticfiles.Dir(dir))
	}()
}

func TestStaticFilesInstantiatedWithFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "example.txt")
	writeFile(t, p, "x")
	_, err := staticfiles.Open(staticfiles.Dir(p))
	if err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("err = %v", err)
	}
}

// With CheckDir(false) a directory that is missing when a request arrives is a
// loud server error (Starlette: check_config raises RuntimeError).
func TestStaticFilesConfiguredWithMissingDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "no_such_directory")
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.CheckDir(false))
	for range 2 { // the check is repeated until it passes
		func() {
			defer func() {
				e, ok := recover().(error)
				if !ok || !strings.Contains(e.Error(), "does not exist") {
					t.Errorf("recovered %v", e)
				}
			}()
			do(t, h, "GET", "/example.txt")
		}()
	}
	// Once the directory exists, requests work.
	writeFile(t, filepath.Join(dir, "example.txt"), "hi")
	do(t, h, "GET", "/example.txt").want(t, 200, "hi")
}

func TestStaticFilesConfiguredWithFileInsteadOfDirectory(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "example.txt")
	writeFile(t, p, "x")
	h := staticfiles.New(staticfiles.Dir(p), staticfiles.CheckDir(false))
	defer func() {
		e, ok := recover().(error)
		if !ok || !strings.Contains(e.Error(), "is not a directory") {
			t.Errorf("recovered %v", e)
		}
	}()
	do(t, h, "GET", "/example.txt")
}

func TestStaticFilesNeverReadFileForHeadMethod(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	res := do(t, h, "HEAD", "/example.txt")
	res.want(t, 200, "")
	if got := res.Header.Get("Content-Length"); got != "14" {
		t.Errorf("content-length = %q", got)
	}
}

func TestStaticFiles304WithEtagMatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	first := do(t, h, "GET", "/example.txt")
	first.want(t, 200, "<file content>")
	etag := first.Header.Get("Etag")
	for _, inm := range []string{etag, `W/` + etag + `, "123"`, "\"123\",\tW/" + etag} {
		res := do(t, h, "GET", "/example.txt", "If-None-Match", inm)
		res.want(t, 304, "")
		if res.Header.Get("Etag") != etag {
			t.Errorf("304 without etag: %v", res.Header)
		}
		for _, k := range []string{"Content-Type", "Content-Length", "Last-Modified", "Accept-Ranges"} {
			if v := res.Header.Get(k); v != "" {
				t.Errorf("304 carries %s: %q", k, v)
			}
		}
	}
}

func TestStaticFiles304WithIfNoneMatchWildcard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	for _, m := range []string{"GET", "HEAD"} {
		for _, inm := range []string{"*", " \t* \t"} {
			do(t, h, m, "/example.txt", "If-None-Match", inm).want(t, 304, "")
		}
	}
}

func TestStaticFiles200WithEtagMismatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	for _, inm := range []string{`"123"`, `"*"`, `"foo,*,bar"`} {
		do(t, h, "GET", "/example.txt", "If-None-Match", inm).want(t, 200, "<file content>")
	}
}

func TestStaticFiles200WithEtagMismatchAndTimestampMatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	h := staticfiles.New(staticfiles.Dir(dir))
	first := do(t, h, "GET", "/example.txt")
	lm := first.Header.Get("Last-Modified")
	// If-None-Match present: If-Modified-Since is ignored.
	do(t, h, "GET", "/example.txt", "If-None-Match", `"123"`, "If-Modified-Since", lm).want(t, 200, "<file content>")
}

func TestStaticFiles304WithLastModifiedCompareLastReq(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "example.txt")
	writeFile(t, p, "<file content>")
	mt := time.Date(2013, 10, 10, 23, 40, 0, 0, time.UTC)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/example.txt", "If-Modified-Since", "Fri, 11 Oct 2013 15:30:19 GMT").want(t, 304, "")
	do(t, h, "GET", "/example.txt", "If-Modified-Since", "Mon, 20 Feb 2012 15:30:19 GMT").want(t, 200, "<file content>")
}

func TestStaticFilesRange(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "0123456789")
	h := staticfiles.New(staticfiles.Dir(dir))
	res := do(t, h, "GET", "/example.txt", "Range", "bytes=2-4")
	res.want(t, 206, "234")
	if got := res.Header.Get("Content-Range"); got != "bytes 2-4/10" {
		t.Errorf("content-range = %q", got)
	}
}

func htmlDir(t *testing.T, files map[string]string, opts ...staticfiles.Option) http.Handler {
	t.Helper()
	dir := t.TempDir()
	for name, c := range files {
		writeFile(t, filepath.Join(dir, name), c)
	}
	return staticfiles.New(staticfiles.Dir(dir), append([]staticfiles.Option{staticfiles.HTML(true)}, opts...)...)
}

func TestStaticFilesHTMLNormal(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{
		"404.html":       "<h1>Custom not found page</h1>",
		"dir/index.html": "<h1>Hello</h1>",
	})
	do(t, h, "GET", "/dir/").want(t, 200, "<h1>Hello</h1>")

	res := do(t, h, "GET", "/dir")
	res.want(t, 307, "")
	if loc := res.Header.Get("Location"); loc != "http://example.com/dir/" {
		t.Errorf("location = %q", loc)
	}
	do(t, h, "GET", "/dir/index.html").want(t, 200, "<h1>Hello</h1>")

	res = do(t, h, "GET", "/missing")
	res.want(t, 404, "<h1>Custom not found page</h1>")
	if ct := res.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("404.html content-type = %q", ct)
	}
	// HEAD of the 404 page.
	res = do(t, h, "HEAD", "/missing")
	res.want(t, 404, "")
}

func TestStaticFilesHTMLRedirectKeepsQuery(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{"dir/index.html": "x"})
	res := do(t, h, "GET", "/dir?a=1&b=2")
	res.want(t, 307, "")
	if loc := res.Header.Get("Location"); loc != "http://example.com/dir/?a=1&b=2" {
		t.Errorf("location = %q", loc)
	}
}

// Without an App nothing knows the prefix a mount took off, so the redirect
// is relative to the path the handler sees.
func TestStaticFilesHTMLRedirectStandaloneStrippedPrefix(t *testing.T) {
	t.Parallel()
	inner := htmlDir(t, map[string]string{"dir/index.html": "x"})
	h := http.StripPrefix("/static", inner)
	res := do(t, h, "GET", "/static/dir")
	res.want(t, 307, "")
	if loc := res.Header.Get("Location"); loc != "http://example.com/dir/" {
		t.Errorf("location = %q", loc)
	}
}

func TestStaticFilesHTMLWithoutIndex(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{"404.html": "<h1>Custom not found page</h1>", "dir/other.txt": "o"})
	for _, p := range []string{"/dir/", "/dir", "/missing"} {
		do(t, h, "GET", p).want(t, 404, "<h1>Custom not found page</h1>")
	}
}

func TestStaticFilesHTMLWithout404(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{"dir/index.html": "<h1>Hello</h1>"})
	do(t, h, "GET", "/dir/").want(t, 200, "<h1>Hello</h1>")
	do(t, h, "GET", "/dir").want(t, 307, "")
	do(t, h, "GET", "/missing").want(t, 404, "Not Found")
}

func TestStaticFilesHTMLOnlyFiles(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{"hello.html": "<h1>Hello</h1>"})
	do(t, h, "GET", "/").want(t, 404, "Not Found")
	do(t, h, "GET", "/hello.html").want(t, 200, "<h1>Hello</h1>")
}

func TestStaticFilesHTMLRoot(t *testing.T) {
	t.Parallel()
	h := htmlDir(t, map[string]string{"index.html": "<h1>Root</h1>"})
	do(t, h, "GET", "/").want(t, 200, "<h1>Root</h1>")
	// A mount hands the rest of the path as "".
	req := httptest.NewRequest("GET", "http://example.com/static/", nil)
	req.URL.Path = ""
	serve(t, h, req).want(t, 307, "")
}

func TestStaticFilesNonHTMLIgnoresIndex(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "dir/index.html"), "x")
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/dir/").want(t, 404, "Not Found")
	do(t, h, "GET", "/dir").want(t, 404, "Not Found")
}

func TestStaticFilesCacheInvalidationForDeletedFileHTMLMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p404 := filepath.Join(dir, "404.html")
	pSome := filepath.Join(dir, "some.html")
	writeFile(t, p404, "<p>404 file</p>")
	writeFile(t, pSome, "<p>some file</p>")
	mt := time.Date(2013, 10, 10, 23, 40, 0, 0, time.UTC)
	for _, p := range []string{p404, pSome} {
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true))
	exists := do(t, h, "GET", "/some.html")
	exists.want(t, 200, "<p>some file</p>")
	lm := exists.Header.Get("Last-Modified")
	do(t, h, "GET", "/some.html", "If-Modified-Since", lm).want(t, 304, "")
	if err := os.Remove(pSome); err != nil {
		t.Fatal(err)
	}
	do(t, h, "GET", "/some.html", "If-Modified-Since", lm).want(t, 404, "<p>404 file</p>")
}

func TestStaticFilesWithInvalidDirPermissionsReturns401(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	if err := os.Chmod(dir, 0o007); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.CheckDir(false))
	do(t, h, "GET", "/example.txt").want(t, 401, "Unauthorized")
}

func TestStaticFilesNullByteInPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := staticfiles.New(staticfiles.Dir(dir))
	req := httptest.NewRequest("GET", "/example%00.txt", nil)
	if !strings.Contains(req.URL.Path, "\x00") {
		t.Fatalf("path = %q", req.URL.Path)
	}
	serve(t, h, req).want(t, 404, "Not Found")
}

func TestStaticFilesFilenameTooLong(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/"+strings.Repeat("a", 8192)+".txt").want(t, 404, "Not Found")
	do(t, h, "GET", "/"+strings.Repeat("a/", 3000)+"x.txt").want(t, 404, "Not Found")
}

func TestStaticFilesWebSocketUpgradeIsRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "x")
	h := staticfiles.New(staticfiles.Dir(dir))
	res := do(t, h, "GET", "/example.txt", "Connection", "Upgrade", "Upgrade", "websocket")
	if res.StatusCode != 403 {
		t.Errorf("status = %d", res.StatusCode)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestStaticFilesFollowsSymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	statics := filepath.Join(root, "statics")
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "page.html"), "<h1>Hello</h1>")
	if err := os.MkdirAll(statics, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(src, "page.html"), filepath.Join(statics, "index.html"))

	h := staticfiles.New(staticfiles.Dir(statics), staticfiles.FollowSymlinks(true))
	do(t, h, "GET", "/index.html").want(t, 200, "<h1>Hello</h1>")

	// Default: a link that leaves the directory is not followed.
	h = staticfiles.New(staticfiles.Dir(statics))
	do(t, h, "GET", "/index.html").want(t, 404, "Not Found")
}

func TestStaticFilesFollowsSymlinkDirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	statics := filepath.Join(root, "statics")
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "page.html"), "<h1>Hello</h1>")
	if err := os.MkdirAll(statics, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, src, filepath.Join(statics, "html"))

	h := staticfiles.New(staticfiles.Dir(statics), staticfiles.FollowSymlinks(true))
	do(t, h, "GET", "/html/page.html").want(t, 200, "<h1>Hello</h1>")
	h = staticfiles.New(staticfiles.Dir(statics))
	do(t, h, "GET", "/html/page.html").want(t, 404, "Not Found")
}

// Symlinks that stay inside the directory are followed by default
// (os.path.realpath stays inside).
func TestStaticFilesDefaultFollowsInsideLinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "real/a.txt"), "A")
	symlink(t, "real", filepath.Join(dir, "alias"))
	symlink(t, "real/a.txt", filepath.Join(dir, "rel.txt"))
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/alias/a.txt").want(t, 200, "A")
	do(t, h, "GET", "/rel.txt").want(t, 200, "A")
}

func TestStaticFilesDisallowsPathTraversalWithSymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	statics := filepath.Join(root, "statics")
	writeFile(t, filepath.Join(root, "index.html"), "<h1>Hello</h1>")
	// statics -> root/sub, with index.html next to sub.
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, sub, statics)
	for _, follow := range []bool{false, true} {
		h := staticfiles.New(staticfiles.Dir(statics), staticfiles.FollowSymlinks(follow))
		do(t, h, "GET", "/../index.html").want(t, 404, "Not Found")
	}
}

func TestStaticFilesAvoidsPathTraversal(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "static/index.html"), "<h1>Hello</h1>")
	writeFile(t, filepath.Join(root, "static_disallow/index.html"), "<h1>Private</h1>")
	writeFile(t, filepath.Join(root, "static1.txt"), "Private")
	h := staticfiles.New(staticfiles.Dir(filepath.Join(root, "static")))
	do(t, h, "GET", "/../static1.txt").want(t, 404, "Not Found")
	do(t, h, "GET", "/../static_disallow/index.html").want(t, 404, "Not Found")
}

func TestStaticFilesRejectsAbsoluteAndOddPaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "secret.txt"), "secret")
	writeFile(t, filepath.Join(root, "static/ok.txt"), "ok")
	h := staticfiles.New(staticfiles.Dir(filepath.Join(root, "static")))
	for _, p := range []string{
		"/" + filepath.Join(root, "secret.txt"), // absolute path inside the URL path
		"//" + filepath.Join(root, "secret.txt"),
		"/..%2fsecret.txt",
		"/%2e%2e/secret.txt",
		"/%2e%2e%2fsecret.txt",
		"/..%5csecret.txt",
		"/\\\\server\\share",
		"/ok.txt/../../secret.txt",
		"/./../secret.txt",
		"//ok.txt",
		"/a//b",
	} {
		res := do(t, h, "GET", p)
		if res.StatusCode != 404 {
			t.Errorf("%q: status = %d, body %q", p, res.StatusCode, res.body)
		}
		if strings.Contains(res.body, "secret") {
			t.Errorf("%q leaked the file", p)
		}
	}
	do(t, h, "GET", "/ok.txt").want(t, 200, "ok")
	do(t, h, "GET", "/./ok.txt").want(t, 200, "ok") // "." segments are dropped, as os.path.normpath does
}

func TestStaticFilesSelfSymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	statics := filepath.Join(root, "statics")
	writeFile(t, filepath.Join(statics, "index.html"), "<h1>Hello</h1>")
	link := filepath.Join(root, "statics_symlink")
	symlink(t, statics, link)
	for _, follow := range []bool{false, true} {
		h := staticfiles.New(staticfiles.Dir(link), staticfiles.FollowSymlinks(follow))
		do(t, h, "GET", "/index.html").want(t, 200, "<h1>Hello</h1>")
	}
}

func TestStaticFilesRelativeDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, filepath.Join(dir, "statics/example.txt"), "123\n")
	h := staticfiles.New(staticfiles.Dir("statics"))
	do(t, h, "GET", "/example.txt").want(t, 200, "123\n")
}

func TestStaticFilesDirectoryReplacedBetweenRequests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	statics := filepath.Join(dir, "s")
	writeFile(t, filepath.Join(statics, "a.txt"), "old")
	h := staticfiles.New(staticfiles.Dir(statics))
	do(t, h, "GET", "/a.txt").want(t, 200, "old")
	if err := os.RemoveAll(statics); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(statics, "a.txt"), "new")
	do(t, h, "GET", "/a.txt").want(t, 200, "new")
}

func TestStaticFilesUnreadableFileIsNot500ForMissingDir(t *testing.T) {
	t.Parallel()
	// A path below a regular file (ENOTDIR) is a plain 404.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "f"), "x")
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/f/g/h").want(t, 404, "Not Found")
}

// --- fs.FS sources ---

func TestStaticFilesFS(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"example.txt":    {Data: []byte("<file content>")},
		"dir/index.html": {Data: []byte("<h1>Hello</h1>")},
		"404.html":       {Data: []byte("nope")},
	}
	h := staticfiles.New(staticfiles.FS(fsys), staticfiles.HTML(true))
	do(t, h, "GET", "/example.txt").want(t, 200, "<file content>")
	do(t, h, "GET", "/dir/").want(t, 200, "<h1>Hello</h1>")
	do(t, h, "GET", "/dir").want(t, 307, "")
	do(t, h, "GET", "/zzz").want(t, 404, "nope")
	do(t, h, "GET", "/../example.txt").want(t, 404, "nope")
	do(t, h, "POST", "/example.txt").want(t, 405, "Method Not Allowed")
}

func TestStaticFilesFSSub(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"static/a.txt": {Data: []byte("A")}, "secret.txt": {Data: []byte("S")}}
	sub, err := fs.Sub(fsys, "static")
	if err != nil {
		t.Fatal(err)
	}
	h := staticfiles.New(staticfiles.FS(sub))
	do(t, h, "GET", "/a.txt").want(t, 200, "A")
	do(t, h, "GET", "/../secret.txt").want(t, 404, "Not Found")
}

func TestStaticFilesFSCheckDir(t *testing.T) {
	t.Parallel()
	sub, _ := fs.Sub(fstest.MapFS{"a.txt": {Data: []byte("A")}}, "missing")
	if _, err := staticfiles.Open(staticfiles.FS(sub)); err == nil {
		t.Error("missing sub directory: want error")
	}
	if _, err := staticfiles.Open(staticfiles.FS(sub), staticfiles.CheckDir(false)); err != nil {
		t.Errorf("CheckDir(false): %v", err)
	}
	if _, err := staticfiles.Open(staticfiles.FS(nil)); err == nil {
		t.Error("nil FS: want error")
	}
}

// Files without a modification time (embed.FS, MapFS) still get stable
// validators that change when the handler is created anew.
func TestStaticFilesFSWithoutModTime(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"a.txt": {Data: []byte("A")}}
	h := staticfiles.New(staticfiles.FS(fsys))
	res := do(t, h, "GET", "/a.txt")
	res.want(t, 200, "A")
	etag, lm := res.Header.Get("Etag"), res.Header.Get("Last-Modified")
	if strings.Contains(lm, "0001") || lm == "" {
		t.Errorf("last-modified = %q", lm)
	}
	do(t, h, "GET", "/a.txt", "If-None-Match", etag).want(t, 304, "")
	do(t, h, "GET", "/a.txt", "If-Modified-Since", lm).want(t, 304, "")
}

func TestStaticFilesUnion(t *testing.T) {
	t.Parallel()
	d1, d2 := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(d1, "a.txt"), "one")
	writeFile(t, filepath.Join(d2, "a.txt"), "two")
	writeFile(t, filepath.Join(d2, "b.txt"), "b")
	h := staticfiles.New(staticfiles.Union(staticfiles.Dir(d1), staticfiles.Dir(d2)))
	do(t, h, "GET", "/a.txt").want(t, 200, "one")
	do(t, h, "GET", "/b.txt").want(t, 200, "b")
	do(t, h, "GET", "/c.txt").want(t, 404, "Not Found")
}

func TestStaticFilesNilSource(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("want panic")
		}
	}()
	staticfiles.New(staticfiles.Source{})
}

func TestOptionsAreUsableTwice(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "A")
	src := staticfiles.Dir(dir)
	h1 := staticfiles.New(src)
	h2 := staticfiles.New(src, staticfiles.HTML(true))
	do(t, h1, "GET", "/a.txt").want(t, 200, "A")
	do(t, h2, "GET", "/a.txt").want(t, 200, "A")
}

func TestConcurrentRequests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "A")
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true))
	t.Run("group", func(t *testing.T) {
		for range 8 {
			t.Run("", func(t *testing.T) {
				t.Parallel()
				for range 50 {
					do(t, h, "GET", "/a.txt").want(t, 200, "A")
					do(t, h, "GET", "/nope").want(t, 404, "Not Found")
				}
			})
		}
	})
}
