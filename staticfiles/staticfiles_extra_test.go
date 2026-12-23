package staticfiles_test

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

// Starlette runs check_config on the first request only; after that a missing
// directory is a 404, not an error. This covers the gap of
// "rm -rf static && cp -r new static".
func TestDirectoryVanishingAfterFirstRequestIs404(t *testing.T) {
	t.Parallel()
	for _, check := range []bool{true, false} {
		root := t.TempDir()
		dir := filepath.Join(root, "static")
		writeFile(t, filepath.Join(dir, "a.txt"), "old")
		h := staticfiles.New(staticfiles.Dir(dir), staticfiles.CheckDir(check), staticfiles.HTML(true))
		do(t, h, "GET", "/a.txt").want(t, 200, "old")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			do(t, h, "GET", "/a.txt").want(t, 404, "Not Found")
			do(t, h, "GET", "/").want(t, 404, "Not Found")
		}
		// A regular file in place of the directory is the same gap.
		writeFile(t, dir, "oops")
		do(t, h, "GET", "/a.txt").want(t, 404, "Not Found")
		os.Remove(dir)
		writeFile(t, filepath.Join(dir, "a.txt"), "new")
		do(t, h, "GET", "/a.txt").want(t, 200, "new")
	}
}

func TestDirectoryVanishingWithFollowSymlinks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "static")
	writeFile(t, filepath.Join(dir, "a.txt"), "old")
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.FollowSymlinks(true))
	do(t, h, "GET", "/a.txt").want(t, 200, "old")
	os.RemoveAll(dir)
	do(t, h, "GET", "/a.txt").want(t, 404, "Not Found")
}

// Before any request has found the directory, a missing one is a server error.
func TestDirectoryMissingAtFirstRequestIsAnError(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nope")
	h := staticfiles.New(staticfiles.Dir(dir), staticfiles.CheckDir(false))
	for range 2 {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("want panic")
				}
			}()
			do(t, h, "GET", "/a.txt")
		}()
	}
}

func TestUnionWithVanishedDirectory(t *testing.T) {
	t.Parallel()
	d1, d2 := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(d1, "a.txt"), "one")
	writeFile(t, filepath.Join(d2, "b.txt"), "two")
	h := staticfiles.New(staticfiles.Union(staticfiles.Dir(d1), staticfiles.Dir(d2)))
	do(t, h, "GET", "/a.txt").want(t, 200, "one")
	os.RemoveAll(d1)
	do(t, h, "GET", "/a.txt").want(t, 404, "Not Found")
	do(t, h, "GET", "/b.txt").want(t, 200, "two")
}

// Invalid UTF-8 and overlong encodings never reach the file system (macOS
// answers EILSEQ for such names).
func TestInvalidUTF8Paths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "A")
	handlers := map[string]http.Handler{
		"dir":    staticfiles.New(staticfiles.Dir(dir)),
		"follow": staticfiles.New(staticfiles.Dir(dir), staticfiles.FollowSymlinks(true)),
		"html":   staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true)),
		"fs":     staticfiles.New(staticfiles.FS(os.DirFS(dir))),
	}
	for name, h := range handlers {
		for _, p := range []string{"/%ff", "/%c0%ae%c0%ae/", "/%c0%ae%c0%ae/a.txt", "/a%ff.txt", "/%e2%82", "/%ed%a0%80"} {
			res := do(t, h, "GET", p)
			if res.StatusCode != 404 {
				t.Errorf("%s %s: status = %d, body %q", name, p, res.StatusCode, res.body)
			}
		}
	}
}

// Unicode and very long names are plain names.
func TestUnicodeAndLongNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "日本語.txt"), "ja")
	long := strings.Repeat("x", 200)
	writeFile(t, filepath.Join(dir, long), "long")
	h := staticfiles.New(staticfiles.Dir(dir))
	do(t, h, "GET", "/%E6%97%A5%E6%9C%AC%E8%AA%9E.txt").want(t, 200, "ja")
	do(t, h, "GET", "/"+long).want(t, 200, "long")
	do(t, h, "GET", "/"+long+"y").want(t, 404, "Not Found")
	do(t, h, "GET", "/"+strings.Repeat("y", 300)).want(t, 404, "Not Found")
}

// The godoc says os.Root refuses a link with an absolute target even when the
// target is inside the directory.
func TestAbsoluteSymlinkInsideRootIs404ByDefault(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "real/a.txt"), "A")
	symlink(t, filepath.Join(dir, "real", "a.txt"), filepath.Join(dir, "abs.txt"))
	do(t, staticfiles.New(staticfiles.Dir(dir)), "GET", "/abs.txt").want(t, 404, "Not Found")
	do(t, staticfiles.New(staticfiles.Dir(dir), staticfiles.FollowSymlinks(true)), "GET", "/abs.txt").want(t, 200, "A")
}

func TestModTime(t *testing.T) {
	t.Parallel()
	mt := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	fsys := fstest.MapFS{
		"a.txt": {Data: []byte("A")},
		"b.txt": {Data: []byte("B"), ModTime: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)},
	}
	h1 := staticfiles.New(staticfiles.FS(fsys), staticfiles.ModTime(mt))
	time.Sleep(1100 * time.Millisecond) // a second "replica" started later
	h2 := staticfiles.New(staticfiles.FS(fsys), staticfiles.ModTime(mt))
	a1, a2 := do(t, h1, "GET", "/a.txt"), do(t, h2, "GET", "/a.txt")
	if a1.Header.Get("Etag") != a2.Header.Get("Etag") || a1.Header.Get("Etag") == "" {
		t.Errorf("etags differ: %q %q", a1.Header.Get("Etag"), a2.Header.Get("Etag"))
	}
	if got := a1.Header.Get("Last-Modified"); got != "Mon, 06 May 2024 07:08:09 GMT" {
		t.Errorf("last-modified = %q", got)
	}
	// A file with a real time keeps it.
	if got := do(t, h1, "GET", "/b.txt").Header.Get("Last-Modified"); got != "Thu, 02 Jan 2020 03:04:05 GMT" {
		t.Errorf("b last-modified = %q", got)
	}
	// Without the option the two handlers differ (their creation times do).
	h3 := staticfiles.New(staticfiles.FS(fsys))
	if lm := do(t, h3, "GET", "/a.txt").Header.Get("Last-Modified"); lm == a1.Header.Get("Last-Modified") {
		t.Errorf("default mtime = ModTime option: %q", lm)
	}
	// ModTime(zero) keeps the default.
	h4 := staticfiles.New(staticfiles.FS(fsys), staticfiles.ModTime(time.Time{}))
	if lm := do(t, h4, "GET", "/a.txt").Header.Get("Last-Modified"); strings.Contains(lm, "0001") || lm == "" {
		t.Errorf("zero ModTime: %q", lm)
	}
}

// vanishFS stats a file that it can not open: the file vanished in between.
type vanishFS struct{ fstest.MapFS }

func (v vanishFS) Open(name string) (fs.File, error) {
	if name == "gone.txt" {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return v.MapFS.Open(name)
}

func TestFileVanishedBeforeOpenIs404(t *testing.T) {
	t.Parallel()
	fsys := vanishFS{fstest.MapFS{"gone.txt": {Data: []byte("x")}}}
	// vanishFS.Stat goes through Open, so make Stat succeed explicitly.
	h := staticfiles.New(staticfiles.FS(statOK{fsys}))
	res := do(t, h, "GET", "/gone.txt")
	res.want(t, 404, "Not Found")
	if got := res.Header["Content-Length"]; len(got) != 1 || got[0] != "9" {
		t.Errorf("content-length = %v", got)
	}
}

type statOK struct{ vanishFS }

func (s statOK) Stat(name string) (fs.FileInfo, error) { return s.MapFS.Stat(name) }

func TestIsNotFoundErrors(t *testing.T) {
	t.Parallel()
	for _, err := range []error{syscall.EILSEQ, syscall.ENOTDIR, syscall.ENAMETOOLONG, syscall.ELOOP,
		&fs.PathError{Op: "statat", Path: "x", Err: syscall.EILSEQ}} {
		if !staticfiles.IsNotFoundForTest(err) {
			t.Errorf("%v: want not found", err)
		}
	}
	for _, err := range []error{syscall.EIO, syscall.EMFILE, errors.New("boom")} {
		if staticfiles.IsNotFoundForTest(err) {
			t.Errorf("%v: want other error", err)
		}
	}
}

func BenchmarkServeFile(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("x", 1024)), 0o644); err != nil {
		b.Fatal(err)
	}
	for name, h := range map[string]http.Handler{
		"root":   staticfiles.New(staticfiles.Dir(dir)),
		"follow": staticfiles.New(staticfiles.Dir(dir), staticfiles.FollowSymlinks(true)),
		"fs":     staticfiles.New(staticfiles.FS(os.DirFS(dir))),
	} {
		b.Run(name, func(b *testing.B) {
			req := httptest.NewRequest("GET", "/a.txt", nil)
			b.ReportAllocs()
			for b.Loop() {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != 200 {
					b.Fatal(rec.Code)
				}
			}
		})
	}
}
