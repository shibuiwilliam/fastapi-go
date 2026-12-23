package staticfiles_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

// The secrets are made of bytes 0xb0..0xcf: no public file or response text of
// the handler contains a byte >= 0x80, so any such byte in a body, whole or a
// 206 slice of it, is a leak, and the byte says which position leaked.
var (
	secretA = marker(32, 0xb0)
	secretB = marker(33, 0xb0)
	// Both secrets get the same mtime, which no public file has.
	secretTime = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
)

func marker(n int, first byte) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = first + byte(i%32)
	}
	return string(b)
}

type fuzzEnv struct {
	// links is a layout with symlinks that point out of the served directory
	// (and a FIFO); handlers over it must refuse them.
	links string
	// plain has no symlinks at all: lexical escapes are the only way out, and
	// FollowSymlinks(true), os.DirFS and fs.Sub must still not allow them.
	plain string
	// parent of plain: holds outside files next to plain.
	plainRoot string
	// leaked: headers of the secret files that must not appear.
	etags []string
	lms   []string
}

func writeAll(t testing.TB, files map[string]string) {
	t.Helper()
	for p, c := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func link(t testing.TB, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func publicFiles(pub string) map[string]string {
	return map[string]string{
		filepath.Join(pub, "a.txt"):                  "public a",
		filepath.Join(pub, "sub", "b.txt"):           "public b",
		filepath.Join(pub, "sub", "index.html"):      "public index",
		filepath.Join(pub, "404.html"):               "public 404",
		filepath.Join(pub, "..hidden"):               "public dots",
		filepath.Join(pub, "we ird", "na%me.txt"):    "public odd",
		filepath.Join(pub, "日本語", "ファイル.txt"):        "public ja",
		filepath.Join(pub, strings.Repeat("l", 200)): "public long",
	}
}

func secretFiles(root string) map[string]string {
	return map[string]string{
		filepath.Join(root, "outside.txt"):        secretA,
		filepath.Join(root, "pub2", "index.html"): secretB,
		filepath.Join(root, "pub2", "x.txt"):      secretB,
	}
}

func newFuzzEnv(t testing.TB) *fuzzEnv {
	e := &fuzzEnv{}
	// links layout
	root := t.TempDir()
	e.links = filepath.Join(root, "pub")
	writeAll(t, publicFiles(e.links))
	writeAll(t, secretFiles(root))
	link(t, "../outside.txt", filepath.Join(e.links, "link_out.txt"))
	link(t, filepath.Join(root, "outside.txt"), filepath.Join(e.links, "abs_out.txt"))
	link(t, "../pub2", filepath.Join(e.links, "dir_out"))
	link(t, "..", filepath.Join(e.links, "up"))
	link(t, "a.txt", filepath.Join(e.links, "link_in.txt"))
	link(t, "sub", filepath.Join(e.links, "sub_link"))
	if err := makeFIFO(filepath.Join(e.links, "pipe")); err == nil {
		_ = os.Symlink("pipe", filepath.Join(e.links, "pipe_link"))
	}
	// plain layout
	e.plainRoot = t.TempDir()
	e.plain = filepath.Join(e.plainRoot, "pub")
	writeAll(t, publicFiles(e.plain))
	writeAll(t, secretFiles(e.plainRoot))
	for _, r := range []string{root, e.plainRoot} {
		for _, n := range []string{"outside.txt", "pub2/index.html", "pub2/x.txt"} {
			p := filepath.Join(r, n)
			if err := os.Chtimes(p, secretTime, secretTime); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			e.etags = append(e.etags, fastapi.FileETag(fi))
			e.lms = append(e.lms, fastapi.FileLastModified(fi))
		}
	}
	return e
}

func (e *fuzzEnv) handlers(t testing.TB) map[string]http.Handler {
	sub, err := fs.Sub(os.DirFS(e.plainRoot), "pub")
	if err != nil {
		t.Fatal(err)
	}
	mapfs := fstest.MapFS{
		"outside.txt":      {Data: []byte(secretA), ModTime: secretTime},
		"pub/a.txt":        {Data: []byte("public a")},
		"pub/404.html":     {Data: []byte("public 404")},
		"pub/x/index.html": {Data: []byte("public i")},
	}
	msub, err := fs.Sub(mapfs, "pub")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]http.Handler{
		"dir":          staticfiles.New(staticfiles.Dir(e.links)),
		"dir+html":     staticfiles.New(staticfiles.Dir(e.links), staticfiles.HTML(true)),
		"union":        staticfiles.New(staticfiles.Union(staticfiles.Dir(e.links), staticfiles.Dir(e.plain))),
		"plain+follow": staticfiles.New(staticfiles.Dir(e.plain), staticfiles.FollowSymlinks(true), staticfiles.HTML(true)),
		"plain+dirfs":  staticfiles.New(staticfiles.FS(os.DirFS(e.plain)), staticfiles.HTML(true)),
		"plain+sub":    staticfiles.New(staticfiles.FS(sub), staticfiles.HTML(true)),
		"mapfs+sub":    staticfiles.New(staticfiles.FS(msub), staticfiles.HTML(true)),
	}
}

// checkNoLeak applies the invariants to one response.
func (e *fuzzEnv) checkNoLeak(t *testing.T, name, method, target string, u *url.URL, hasRange bool, res result) {
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s %s %q: "+format, append([]any{name, method, target}, args...)...)
	}
	for i := 0; i < len(res.body); i++ {
		if res.body[i] >= 0x80 && res.body[i] < 0xd0 {
			fail("body has secret byte %#x at %d (status %d): %q", res.body[i], i, res.StatusCode, res.body)
		}
	}
	for _, v := range res.Header.Values("Etag") {
		for _, s := range e.etags {
			if v == s {
				fail("ETag of a secret file: %s", v)
			}
		}
	}
	for _, v := range res.Header.Values("Last-Modified") {
		for _, s := range e.lms {
			if v == s {
				fail("Last-Modified of a secret file: %s", v)
			}
		}
	}
	if !hasRange && res.StatusCode == 200 {
		if cl := res.Header.Get("Content-Length"); cl == "32" || cl == "33" {
			fail("Content-Length %s of a secret file", cl)
		}
	}
	if res.StatusCode == http.StatusTemporaryRedirect {
		loc := res.Header.Get("Location")
		lu, err := url.Parse(loc)
		if err != nil {
			fail("bad Location %q: %v", loc, err)
		}
		if lu.Host != "example.com" || lu.Scheme != "http" {
			fail("Location %q leaves the host", loc)
		}
		if rest := strings.TrimPrefix(loc, "http://example.com"); strings.HasPrefix(rest, "//") || !strings.HasPrefix(rest, "/") {
			fail("Location %q: path after the host starts with //", loc)
		}
		if lu.Path != u.Path+"/" {
			fail("Location path %q, want %q", lu.Path, u.Path+"/")
		}
		// The URL builder may percent-encode characters of the query that the
		// request had raw (a space); compare the decoded forms.
		got, err1 := url.PathUnescape(lu.RawQuery)
		want, err2 := url.PathUnescape(u.RawQuery)
		if err1 == nil && err2 == nil && got != want {
			fail("Location query %q, want %q", lu.RawQuery, u.RawQuery)
		}
	}
}

// FuzzNeverServesOutsideRoot: whatever the path, Range and If-Range are, no
// response shows anything of a file outside the served directory: not its body
// (also not a 206 slice of it), not its ETag, Last-Modified or size. A 307
// goes to the request path plus "/" on the same host.
func FuzzNeverServesOutsideRoot(f *testing.F) {
	e := newFuzzEnv(f)
	handlers := e.handlers(f)
	paths := []string{
		"/a.txt", "/sub/", "/sub", "/..%2foutside.txt", "/../outside.txt", "/%2e%2e/outside.txt",
		"/sub/../../outside.txt", "/link_out.txt", "/abs_out.txt", "/dir_out/index.html", "/dir_out/x.txt",
		"/up/outside.txt", "/up/up/outside.txt", "//outside.txt", "/\\..\\outside.txt",
		"/..%5coutside.txt", "/%00", "/a.txt%00../outside.txt", "/./../outside.txt",
		"/sub/%2e%2e/%2e%2e/outside.txt", "/..;/outside.txt", "/....//outside.txt",
		"/..hidden", "/we%20ird/na%25me.txt", "/%ff", "/%c0%ae%c0%ae/", "/.%2e/", "/a.txt/..",
		"/sub//", "/sub/.", "/sub/./", "/%E6%97%A5%E6%9C%AC%E8%AA%9E/%E3%83%95%E3%82%A1%E3%82%A4%E3%83%AB.txt",
		"/" + strings.Repeat("l", 200), "/" + strings.Repeat("l", 5000), "/pipe", "/pipe_link",
		"/sub_link", "/sub_link/b.txt", "/sub_link/../outside.txt", "/pub2/index.html", "/../pub2/x.txt",
		"/dir_out", "/x", "/up", "/up/pub/a.txt", "/sub?x=1", "/%23/..", "//evil.example/sub", "/.",
	}
	ranges := []struct{ rng, ifRange string }{
		{"", ""}, {"bytes=0-", ""}, {"bytes=-5", ""}, {"bytes=0-0,5-9", ""}, {"bytes=3-3", ""},
		{"bytes=0-", "*"}, {"bytes=0-31", `"abc"`}, {"bytes=2-", "Sat, 03 Feb 2001 04:05:06 GMT"},
	}
	for _, p := range paths {
		for _, r := range ranges {
			f.Add(p, r.rng, r.ifRange)
		}
	}
	f.Fuzz(func(t *testing.T, target, rng, ifRange string) {
		u, err := url.ParseRequestURI(target)
		if err != nil || !strings.HasPrefix(target, "/") {
			t.Skip()
		}
		for name, h := range handlers {
			for _, m := range []string{"GET", "HEAD"} {
				req := httptest.NewRequest(m, "/", nil)
				req.URL = u
				if rng != "" {
					req.Header.Set("Range", rng)
				}
				if ifRange != "" {
					req.Header.Set("If-Range", ifRange)
				}
				e.checkNoLeak(t, name, m, target, u, rng != "", serve(t, h, req))
			}
		}
	})
}
