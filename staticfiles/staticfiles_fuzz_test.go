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

	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

const secret = "TOP-SECRET-OUTSIDE-THE-ROOT"

// layout: <root>/outside.txt (secret) and <root>/pub/ (served), with links in
// pub that point out of it and into it.
func fuzzLayout(t testing.TB) (pub string) {
	root := t.TempDir()
	pub = filepath.Join(root, "pub")
	for p, c := range map[string]string{
		filepath.Join(root, "outside.txt"):        secret,
		filepath.Join(root, "pub2", "index.html"): secret,
		filepath.Join(pub, "a.txt"):               "public a",
		filepath.Join(pub, "sub", "b.txt"):        "public b",
		filepath.Join(pub, "sub", "index.html"):   "public index",
		filepath.Join(pub, "404.html"):            "public 404",
		filepath.Join(pub, "..hidden"):            "public dots",
		filepath.Join(pub, "we ird", "na%me.txt"): "public odd",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Links out of the directory (relative and absolute) and a link back in.
	_ = os.Symlink("../outside.txt", filepath.Join(pub, "link_out.txt"))
	_ = os.Symlink(filepath.Join(root, "outside.txt"), filepath.Join(pub, "abs_out.txt"))
	_ = os.Symlink("../pub2", filepath.Join(pub, "dir_out"))
	_ = os.Symlink("..", filepath.Join(pub, "up"))
	_ = os.Symlink("a.txt", filepath.Join(pub, "link_in.txt"))
	return pub
}

// FuzzNeverServesOutsideRoot: whatever the path is, the answer is never the
// content of a file outside the served directory. Seeds are the classic
// traversal spellings, raw and percent-encoded.
func FuzzNeverServesOutsideRoot(f *testing.F) {
	pub := fuzzLayout(f)
	handlers := []http.Handler{
		staticfiles.New(staticfiles.Dir(pub)),
		staticfiles.New(staticfiles.Dir(pub), staticfiles.HTML(true)),
	}
	for _, s := range []string{
		"/a.txt", "/sub/", "/sub", "/..%2foutside.txt", "/../outside.txt", "/%2e%2e/outside.txt",
		"/sub/../../outside.txt", "/link_out.txt", "/abs_out.txt", "/dir_out/index.html",
		"/up/outside.txt", "/up/up/outside.txt", "//outside.txt", "/\\..\\outside.txt",
		"/..%5coutside.txt", "/%00", "/a.txt%00../outside.txt", "/./../outside.txt",
		"/sub/%2e%2e/%2e%2e/outside.txt", "/..;/outside.txt", "/....//outside.txt",
		"/..hidden", "/we%20ird/na%25me.txt",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, target string) {
		u, err := url.ParseRequestURI(target)
		if err != nil || !strings.HasPrefix(target, "/") {
			t.Skip()
		}
		for _, h := range handlers {
			for _, m := range []string{"GET", "HEAD"} {
				req := httptest.NewRequest(m, "/", nil)
				req.URL = u
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if strings.Contains(rec.Body.String(), secret) {
					t.Fatalf("%s %q served a file outside the root: %q", m, target, rec.Body.String())
				}
			}
		}
	})
}

// FuzzMapFS: the same for an in-memory fs.FS, where the outside is a
// different part of the tree.
func FuzzMapFS(f *testing.F) {
	root := fstest.MapFS{
		"outside.txt":      {Data: []byte(secret)},
		"pub/a.txt":        {Data: []byte("a")},
		"pub/404.html":     {Data: []byte("404")},
		"pub/x/index.html": {Data: []byte("i")},
	}
	sub, err := fs.Sub(root, "pub")
	if err != nil {
		f.Fatal(err)
	}
	h := staticfiles.New(staticfiles.FS(sub), staticfiles.HTML(true))
	for _, s := range []string{"/a.txt", "/../outside.txt", "/%2e%2e/outside.txt", "/x", "//outside.txt", "/x/../../outside.txt"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, target string) {
		u, err := url.ParseRequestURI(target)
		if err != nil || !strings.HasPrefix(target, "/") {
			t.Skip()
		}
		req := httptest.NewRequest("GET", "/", nil)
		req.URL = u
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("%q served a file outside the root", target)
		}
	})
}
