package templating_test

import (
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/templating"
)

func isNotFoundErr(err error) bool {
	var nf *templating.TemplateNotFoundError
	return errors.As(err, &nf)
}

func TestSymlinksConfinedToRoot(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "templates")
	outside := filepath.Join(root, "outside")
	writeFile(t, dir, "ok.html", "ok")
	writeFile(t, dir, "real/inner.html", "inner")
	writeFile(t, outside, "x.html", "OUTSIDE")
	for link, target := range map[string]string{
		"evil":          outside,                          // directory link out of the root
		"evilfile.html": filepath.Join(outside, "x.html"), // file link out of the root
		"rel":           "../outside",                     // relative link out of the root
		"inlink":        "real",                           // directory link inside the root
		"infile.html":   "ok.html",                        // file link inside the root
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skipf("symlink: %v", err)
		}
	}
	for name, tpl := range map[string]*templating.Templates{
		"NewDir": templating.NewDir(dir),
		"Dirs":   templating.New(templating.Dirs(dir)),
	} {
		for _, bad := range []string{"evil/x.html", "evilfile.html", "rel/x.html"} {
			_, err := tpl.TemplateResponse(newReq("/"), bad, nil)
			if !isNotFoundErr(err) {
				t.Errorf("%s: %s: err = %v, want TemplateNotFoundError", name, bad, err)
			}
		}
		for bad, want := range map[string]string{"inlink/inner.html": "inner", "infile.html": "ok"} {
			resp, err := tpl.TemplateResponse(newReq("/"), bad, nil)
			if err != nil || resp.Content != want {
				t.Errorf("%s: %s: %v, %v", name, bad, resp, err)
			}
		}
	}
	// A link out of the first directory does not stop the search path.
	other := t.TempDir()
	writeFile(t, other, "evil/x.html", "fallback")
	resp, err := templating.New(templating.Dirs(dir, other)).TemplateResponse(newReq("/"), "evil/x.html", nil)
	if err != nil || resp.Content != "fallback" {
		t.Errorf("fallback: %v, %v", resp, err)
	}
}

func TestMissingDirectory(t *testing.T) {
	t.Parallel()
	tpl := templating.NewDir(filepath.Join(t.TempDir(), "absent"))
	if _, err := tpl.TemplateResponse(newReq("/"), "x.html", nil); !isNotFoundErr(err) {
		t.Errorf("err = %v", err)
	}
}

func TestNotADirectoryIsNotFound(t *testing.T) {
	t.Parallel()
	dir, other := t.TempDir(), t.TempDir()
	writeFile(t, dir, "ok.html", "ok")
	writeFile(t, other, "ok.html/x", "second dir has ok.html as a directory")
	for name, tpl := range map[string]*templating.Templates{
		"NewDir": templating.NewDir(dir),
		"Dirs":   templating.New(templating.Dirs(dir)),
		"union":  templating.New(templating.Dirs(dir, other)),
	} {
		_, err := tpl.TemplateResponse(newReq("/"), "ok.html/x", nil)
		if name == "union" {
			continue // "other" really has ok.html/x
		}
		if !isNotFoundErr(err) || !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// In a search path, "not a directory" in the first entry falls through.
	resp, err := templating.New(templating.Dirs(dir, other)).TemplateResponse(newReq("/"), "ok.html/x", nil)
	if err != nil || !strings.Contains(resp.Content, "second dir") {
		t.Errorf("union: %v, %v", resp, err)
	}
}

// blockingFS blocks the first open of "slow.html" until released.
type blockingFS struct {
	fs.FS
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingFS) Open(name string) (fs.File, error) {
	if name == "slow.html" {
		b.once.Do(func() { close(b.started) })
		<-b.release
	}
	return b.FS.Open(name)
}

func TestSlowTemplateDoesNotBlockOthers(t *testing.T) {
	t.Parallel()
	for _, autoReload := range []bool{true, false} {
		mem := fstest.MapFS{
			"slow.html": {Data: []byte("slow")},
			"fast.html": {Data: []byte("fast")},
		}
		b := &blockingFS{FS: mem, started: make(chan struct{}), release: make(chan struct{})}
		tpl := templating.New(b, templating.AutoReload(autoReload))
		done := make(chan error, 1)
		go func() {
			_, err := tpl.TemplateResponse(newReq("/"), "slow.html", nil)
			done <- err
		}()
		<-b.started
		fast := make(chan error, 1)
		go func() {
			_, err := tpl.TemplateResponse(newReq("/"), "fast.html", nil)
			fast <- err
		}()
		select {
		case err := <-fast:
			if err != nil {
				t.Errorf("autoReload=%v: %v", autoReload, err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("autoReload=%v: fast.html blocked behind slow.html", autoReload)
		}
		close(b.release)
		if err := <-done; err != nil {
			t.Errorf("autoReload=%v: slow: %v", autoReload, err)
		}
	}
}

func TestAutoReloadConcurrent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := range 4 {
		writeFile(t, dir, "t"+string(rune('0'+i))+".html", "n{{ .v }}")
	}
	writeFile(t, dir, "layouts/l.html", `{{ define "l" }}L{{ end }}`)
	writeFile(t, dir, "p.html", `{{ template "l" }}{{ .v }}`)
	tpl := templating.NewDir(dir, templating.AutoReload(true), templating.Layouts("layouts/*.html"))
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			name := "t" + string(rune('0'+i%4)) + ".html"
			want := "n"
			if i%5 == 0 {
				name, want = "p.html", "L"
			}
			resp, err := tpl.TemplateResponse(newReq("/"), name, map[string]any{"v": i})
			if err != nil || !strings.HasPrefix(resp.Content, want) {
				t.Errorf("%s: %v, %v", name, resp, err)
			}
		})
	}
	wg.Wait()
}

func TestZeroTemplateResponse(t *testing.T) {
	t.Parallel()
	var nilResp *templating.TemplateResponse
	for _, r := range []*templating.TemplateResponse{{}, nilResp} {
		rec := httptest.NewRecorder()
		if err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err == nil {
			t.Errorf("%v: want an error", r)
		}
		if rec.Body.Len() != 0 {
			t.Error("nothing may be written")
		}
	}
}

func TestWithHeadersIsCopied(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "i.html", "hi")
	h := http.Header{"X-A": {"1"}}
	resp, err := templating.NewDir(dir).TemplateResponse(newReq("/"), "i.html", nil, templating.WithHeaders(h))
	if err != nil {
		t.Fatal(err)
	}
	h.Set("X-A", "changed")
	h.Set("X-B", "late")
	if resp.Headers.Get("X-A") != "1" || resp.Headers.Get("X-B") != "" {
		t.Errorf("headers = %v", resp.Headers)
	}
}

func TestNilContextProcessorPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("a nil context processor must panic")
		}
	}()
	templating.ContextProcessors(nil)
}

func TestSafeTypesAreNotEscaped(t *testing.T) {
	t.Parallel()
	// Documented: template.HTML bypasses escaping; plain strings do not.
	dir := t.TempDir()
	writeFile(t, dir, "s.html", "{{ .safe }}|{{ .plain }}")
	resp, err := templating.NewDir(dir).TemplateResponse(newReq("/"), "s.html",
		map[string]any{"safe": template.HTML("<b>"), "plain": "<b>"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "<b>|&lt;b&gt;" {
		t.Errorf("content = %q", resp.Content)
	}
}

// url_for inside a template called with other data: "$" is that data.
func TestURLForInPartials(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "partials/link.html", `{{ define "link" }}{{ url_for .request "static" "path" .path }}{{ end }}`+
		`{{ define "rowbad" }}{{ url_for $ "static" "path" "/x" }}{{ end }}`)
	writeFile(t, dir, "page.html", `{{ template "link" .link }} {{ range .items }}{{ url_for $.request "read_item" "id" .ID }};{{ end }}`)
	writeFile(t, dir, "bad.html", `{{ template "rowbad" .link }}`)
	tpl := templating.NewDir(dir, templating.Layouts("partials/*.html"))
	r := newReq("/")
	conn := tutorialConn(r)
	// Documented patterns: data that carries the request, and $.request in range.
	resp, err := tpl.TemplateResponse(r, "page.html", map[string]any{
		"request": conn,
		"link":    map[string]any{"request": conn, "path": "/a.css"},
		"items":   []map[string]any{{"ID": 1}, {"ID": 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "http://testserver/static/a.css http://testserver/items/1;http://testserver/items/2;" {
		t.Errorf("content = %q", resp.Content)
	}
	// The documented limitation: "$" in a partial called with other data has no
	// request unless the data carries one.
	_, err = tpl.TemplateResponse(r, "bad.html", map[string]any{
		"request": conn, "link": map[string]any{"name": "x"}})
	if err == nil || !strings.Contains(err.Error(), "no request") {
		t.Errorf("err = %v", err)
	}
}
