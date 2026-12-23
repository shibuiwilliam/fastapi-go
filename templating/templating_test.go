package templating_test

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/templating"
)

// Expectations come from starlette/templating.py and tests/test_templates.py,
// with Jinja2 replaced by html/template.

// fakeConn stands in for a *fastapi.Request that is served by an App: the
// router that resolves url_for is not wired up yet, so the tests install a
// resolver through the "request" context key (Starlette's context.setdefault
// keeps a caller-supplied "request").
type fakeConn struct {
	*fastapi.Request
	routes map[string]func(map[string]string) string
}

func (c fakeConn) URLFor(name string, params map[string]string) (fastapi.URL, error) {
	f, ok := c.routes[name]
	if !ok {
		return fastapi.URL{}, fmt.Errorf("no route named %q", name)
	}
	return fastapi.NewURL("http://testserver" + f(params)), nil
}

func newReq(target string) *fastapi.Request {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Host = "testserver"
	return fastapi.NewRequest(r)
}

func tutorialConn(r *fastapi.Request) fakeConn {
	return fakeConn{Request: r, routes: map[string]func(map[string]string) string{
		"homepage":  func(map[string]string) string { return "/" },
		"static":    func(p map[string]string) string { return "/static" + p["path"] },
		"read_item": func(p map[string]string) string { return "/items/" + p["id"] },
	}}
}

// serve runs h like an endpoint: it renders and writes the response, turning an
// error into a 500 with the message.
func serve(t *testing.T, render func(*fastapi.Request) (fastapi.Responder, error)) *httptest.ResponseRecorder {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := render(fastapi.NewRequest(r))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := resp.WriteResponse(w, r); err != nil {
			t.Errorf("WriteResponse: %v", err)
		}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "testserver"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func writeFile(t testing.TB, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestTemplateResponseBasic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "index.html", "<html>Hello, <a href='{{ url_for $ \"homepage\" }}'>world</a></html>")
	tpl := templating.NewDir(dir)

	var resp *templating.TemplateResponse
	rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
		var err error
		resp, err = tpl.TemplateResponse(r, "index.html", map[string]any{"request": tutorialConn(r)})
		return resp, err
	})
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if got, want := rec.Body.String(), "<html>Hello, <a href='http://testserver/'>world</a></html>"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != fmt.Sprint(rec.Body.Len()) {
		t.Errorf("Content-Length = %q", cl)
	}
	if resp.Name() != "index.html" || resp.Template().Name() != "index.html" {
		t.Errorf("Name = %q, Template = %q", resp.Name(), resp.Template().Name())
	}
	if got := keys(resp.Context()); !reflect.DeepEqual(got, []string{"request"}) {
		t.Errorf("context keys = %v", got)
	}
}

func TestContextGetsRequestAndIsCopied(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "i.html", "{{ .a }}")
	tpl := templating.NewDir(dir, templating.ContextProcessors(func(*fastapi.Request) map[string]any {
		return map[string]any{"b": 2}
	}))
	r := newReq("/")
	in := map[string]any{"a": 1}
	resp, err := tpl.TemplateResponse(r, "i.html", in)
	if err != nil {
		t.Fatal(err)
	}
	if len(in) != 1 {
		t.Errorf("the caller's context was modified: %v", in)
	}
	if got := resp.Context()["request"]; got != any(r) {
		t.Errorf("context[request] = %v, want the request", got)
	}
	if got := keys(resp.Context()); !reflect.DeepEqual(got, []string{"a", "b", "request"}) {
		t.Errorf("keys = %v", got)
	}
	// A nil context is fine.
	if _, err := tpl.TemplateResponse(r, "i.html", nil); err != nil {
		t.Errorf("nil context: %v", err)
	}
}

func TestNilRequest(t *testing.T) {
	t.Parallel()
	tpl := templating.NewDir(t.TempDir())
	if _, err := tpl.TemplateResponse(nil, "x.html", nil); err == nil {
		t.Fatal("a nil request must be an error")
	}
}

func TestContextProcessors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "index.html", "<html>Hello {{ .username }}</html>")
	tpl := templating.NewDir(dir, templating.ContextProcessors(
		func(*fastapi.Request) map[string]any { return map[string]any{"username": "first"} },
		func(*fastapi.Request) map[string]any { return map[string]any{"username": "World"} },
	))
	var resp *templating.TemplateResponse
	rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
		var err error
		resp, err = tpl.TemplateResponse(r, "index.html", nil)
		return resp, err
	})
	if rec.Body.String() != "<html>Hello World</html>" {
		t.Errorf("body = %q", rec.Body)
	}
	if got := keys(resp.Context()); !reflect.DeepEqual(got, []string{"request", "username"}) {
		t.Errorf("keys = %v", got)
	}
	// Processors win over the passed context (context.update).
	tpl2 := templating.NewDir(dir, templating.ContextProcessors(
		func(*fastapi.Request) map[string]any { return map[string]any{"username": "proc"} }))
	resp2, err := tpl2.TemplateResponse(newReq("/"), "index.html", map[string]any{"username": "caller"})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Context()["username"] != "proc" {
		t.Errorf("username = %v", resp2.Context()["username"])
	}
}

func TestAutoescape(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "index.html", "Hello, {{ .name }}")
	tpl := templating.NewDir(dir)
	resp, err := tpl.TemplateResponse(newReq("/"), "index.html",
		map[string]any{"name": "<script>alert('XSS')</script>"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := resp.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.Body.String(), "Hello, &lt;script&gt;alert(&#39;XSS&#39;)&lt;/script&gt;"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestAutoescapeAttributeAndURLContexts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "a.html", `<a href="{{ .u }}" title="{{ .t }}">x</a>`)
	tpl := templating.NewDir(dir)
	resp, err := tpl.TemplateResponse(newReq("/"), "a.html",
		map[string]any{"u": "javascript:alert(1)", "t": `"><script>`})
	if err != nil {
		t.Fatal(err)
	}
	body := resp.Content
	if strings.Contains(body, "javascript:") || strings.Contains(body, "<script>") {
		t.Errorf("unsafe output: %s", body)
	}
}

func TestDirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeFile(t, a, "template_a.html", "<html>a</html>")
	writeFile(t, b, "template_b.html", "<html>b</html>")
	writeFile(t, b, "template_a.html", "<html>shadowed</html>")
	tpl := templating.New(templating.Dirs(a, b))
	for name, want := range map[string]string{"template_a.html": "<html>a</html>", "template_b.html": "<html>b</html>"} {
		resp, err := tpl.TemplateResponse(newReq("/"), name, nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp.Content != want || resp.Name() != name {
			t.Errorf("%s: %q (name %q)", name, resp.Content, resp.Name())
		}
	}
}

func TestNewFS(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"))
	resp, err := tpl.TemplateResponse(newReq("/"), "hello.html", map[string]any{"name": "fs"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "<p>Hello, fs</p>\n" {
		t.Errorf("content = %q", resp.Content)
	}
}

func TestNewNilFSPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("New(nil) must panic")
		}
	}()
	templating.New(nil)
}

func TestResponseOptions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "i.html", "hi")
	tpl := templating.NewDir(dir)
	ran := false
	bg := fastapi.NewBackgroundTasks()
	bg.AddTask(func(context.Context) error { ran = true; return nil })
	rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
		return tpl.TemplateResponse(r, "i.html", nil,
			templating.WithStatus(http.StatusTeapot),
			templating.WithHeaders(http.Header{"X-Custom": {"1"}}),
			templating.WithMediaType("text/plain"),
			templating.WithBackground(bg))
	})
	if rec.Code != http.StatusTeapot {
		t.Errorf("status = %d", rec.Code)
	}
	if rec.Header().Get("X-Custom") != "1" {
		t.Errorf("headers = %v", rec.Header())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if !ran {
		t.Error("background task did not run")
	}
	if rec.Body.String() != "hi" {
		t.Errorf("body = %q", rec.Body)
	}
}

func TestTemplateNotFound(t *testing.T) {
	t.Parallel()
	tpl := templating.NewDir(t.TempDir())
	rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
		return tpl.TemplateResponse(r, "nope.html", nil)
	})
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `template "nope.html" not found`) {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
	_, err := tpl.TemplateResponse(newReq("/"), "nope.html", nil)
	var nf *templating.TemplateNotFoundError
	if !errors.As(err, &nf) || nf.Name != "nope.html" || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}

func TestPathTraversal(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "templates")
	writeFile(t, dir, "ok.html", "ok")
	writeFile(t, root, "secret.txt", "top secret")
	tpl := templating.NewDir(dir)
	for _, name := range []string{
		"../secret.txt", "a/../../secret.txt", "..", "/etc/passwd", "/" + filepath.ToSlash(filepath.Join(root, "secret.txt")),
		`..\secret.txt`, `sub\..\..\secret.txt`, "./ok.html", "ok.html/", "", ".", "ok.html\x00",
	} {
		_, err := tpl.TemplateResponse(newReq("/"), name, nil)
		var nf *templating.TemplateNotFoundError
		if !errors.As(err, &nf) {
			t.Errorf("name %q: err = %v, want TemplateNotFoundError", name, err)
		}
	}
	if _, err := tpl.TemplateResponse(newReq("/"), "ok.html", nil); err != nil {
		t.Errorf("ok.html: %v", err)
	}
}

func TestPathTraversalAcrossDirs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a"), "x.html", "x")
	writeFile(t, filepath.Join(root, "b"), "secret.html", "secret")
	tpl := templating.New(templating.Dirs(filepath.Join(root, "a")))
	if _, err := tpl.TemplateResponse(newReq("/"), "../b/secret.html", nil); err == nil {
		t.Error("traversal across directories must fail")
	}
}

func TestExecutionErrorIsNotPartialOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "bad.html", "before {{ .fail.Boom }} after")
	tpl := templating.NewDir(dir, templating.Funcs(template.FuncMap{}))
	rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
		return tpl.TemplateResponse(r, "bad.html", map[string]any{"fail": failing{}})
	})
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "before") {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "bad.html") || !strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("error should name the template and the cause: %q", rec.Body)
	}
}

type failing struct{}

func (failing) Boom() (string, error) { return "", errors.New("boom") }

func TestSyntaxError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "syn.html", "{{ if }}")
	tpl := templating.NewDir(dir)
	_, err := tpl.TemplateResponse(newReq("/"), "syn.html", nil)
	if err == nil || !strings.Contains(err.Error(), "syn.html") {
		t.Errorf("err = %v", err)
	}
	var nf *templating.TemplateNotFoundError
	if errors.As(err, &nf) {
		t.Error("a syntax error is not NotFound")
	}
}

func TestURLForErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "u.html", `{{ url_for $ "missing" }}`)
	writeFile(t, dir, "odd.html", `{{ url_for $ "static" "path" }}`)
	writeFile(t, dir, "key.html", `{{ url_for $ "static" 1 "x" }}`)
	writeFile(t, dir, "real.html", `{{ url_for .request "homepage" }}`)
	writeFile(t, dir, "nocontext.html", `{{ url_for .nothing "homepage" }}`)
	tpl := templating.NewDir(dir)
	r := newReq("/")
	conn := map[string]any{"request": tutorialConn(r)}
	for name, wantSub := range map[string]string{
		"u.html":   `no route named "missing"`,
		"odd.html": "odd",
		"key.html": "string",
	} {
		_, err := tpl.TemplateResponse(r, name, conn)
		if err == nil || !strings.Contains(err.Error(), wantSub) {
			t.Errorf("%s: err = %v, want substring %q", name, err, wantSub)
		}
	}
	// A plain *Request outside an App cannot build URLs (Starlette asserts).
	_, err := tpl.TemplateResponse(r, "real.html", nil)
	if err == nil || !strings.Contains(err.Error(), "url_for") {
		t.Errorf("real.html: err = %v", err)
	}
	if _, err := tpl.TemplateResponse(r, "nocontext.html", nil); err == nil {
		t.Error("url_for without a request must fail")
	}
}

// The advanced/templates tutorial (docs_src/templates/tutorial001.py): a
// handler that renders item.html with the url_for static file URL.
func TestTutorialTemplates(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"))
	for _, name := range []string{"item.html", "item_path.html"} {
		rec := serve(t, func(r *fastapi.Request) (fastapi.Responder, error) {
			return tpl.TemplateResponse(r, name, map[string]any{"request": tutorialConn(r), "id": "foo"})
		})
		if rec.Code != 200 {
			t.Fatalf("%s: status %d: %s", name, rec.Code, rec.Body)
		}
		body := rec.Body.String()
		wantCSS, wantItem := "http://testserver/static/styles.css", "http://testserver/items/foo"
		if name == "item_path.html" {
			wantCSS, wantItem = "/static/styles.css", "/items/foo"
		}
		for _, want := range []string{
			`<title>Item Details</title>`,
			`<link href="` + wantCSS + `" rel="stylesheet">`,
			`<h1><a href="` + wantItem + `">Item ID: foo</a></h1>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: body lacks %q:\n%s", name, want, body)
			}
		}
	}
}

func TestTutorialEscapesID(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"))
	resp, err := tpl.TemplateResponse(newReq("/"), "item.html",
		map[string]any{"request": tutorialConn(newReq("/")), "id": "<b>x</b>"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(resp.Content, "<b>") {
		t.Errorf("unescaped id: %s", resp.Content)
	}
}

func TestLayouts(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"), templating.Layouts("layouts/*.html"))
	a, err := tpl.TemplateResponse(newReq("/"), "pages/a.html", map[string]any{"v": 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := tpl.TemplateResponse(newReq("/"), "pages/b.html", map[string]any{"v": 2})
	if err != nil {
		t.Fatal(err)
	}
	if want := "<html><title>A</title><body>page a: 1</body></html>\n"; a.Content != want {
		t.Errorf("a = %q, want %q", a.Content, want)
	}
	if want := "<html><title>Default</title><body>page b: 2</body></html>\n"; b.Content != want {
		t.Errorf("b = %q, want %q", b.Content, want)
	}
	// Rendering a again after b: blocks must not leak between pages.
	a2, err := tpl.TemplateResponse(newReq("/"), "pages/a.html", map[string]any{"v": 3})
	if err != nil || a2.Content != "<html><title>A</title><body>page a: 3</body></html>\n" {
		t.Errorf("a2 = %q, %v", a2.Content, err)
	}
}

func TestLayoutsBadPattern(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"), templating.Layouts("["))
	if _, err := tpl.TemplateResponse(newReq("/"), "hello.html", nil); err == nil {
		t.Error("a malformed layout pattern must be reported")
	}
	if err := tpl.Preload("hello.html"); err == nil {
		t.Error("Preload must report it too")
	}
}

func TestFuncsAndDelims(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "f.html", "[[ upper .s ]] {{ .s }}")
	tpl := templating.NewDir(dir,
		templating.Funcs(template.FuncMap{"upper": strings.ToUpper}),
		templating.Delims("[[", "]]"))
	resp, err := tpl.TemplateResponse(newReq("/"), "f.html", map[string]any{"s": "ab"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "AB {{ .s }}" {
		t.Errorf("content = %q", resp.Content)
	}
}

func TestCacheAndAutoReload(t *testing.T) {
	t.Parallel()
	render := func(tpl *templating.Templates) string {
		resp, err := tpl.TemplateResponse(newReq("/"), "c.html", nil)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Content
	}
	dir := t.TempDir()
	writeFile(t, dir, "c.html", "v1")
	cached := templating.NewDir(dir)
	reload := templating.NewDir(dir, templating.AutoReload(true))
	if render(cached) != "v1" || render(reload) != "v1" {
		t.Fatal("first render")
	}
	writeFile(t, dir, "c.html", "v2")
	if got := render(cached); got != "v1" {
		t.Errorf("cached templates re-read the file: %q", got)
	}
	if got := render(reload); got != "v2" {
		t.Errorf("AutoReload did not re-read the file: %q", got)
	}
}

func TestGetAndPreload(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"))
	tm, err := tpl.Get("hello.html")
	if err != nil || tm.Name() != "hello.html" {
		t.Fatalf("Get = %v, %v", tm, err)
	}
	if err := tpl.Preload("hello.html", "item.html"); err != nil {
		t.Errorf("Preload: %v", err)
	}
	err = tpl.Preload("hello.html", "missing.html")
	if err == nil || !strings.Contains(err.Error(), "missing.html") {
		t.Errorf("Preload = %v", err)
	}
	if _, err := tpl.Get("../x"); err == nil {
		t.Error("Get must validate the name")
	}
}

func TestConcurrentRender(t *testing.T) {
	t.Parallel()
	tpl := templating.New(os.DirFS("testdata/templates"), templating.Layouts("layouts/*.html"))
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			name := "pages/a.html"
			if i%2 == 1 {
				name = "pages/b.html"
			}
			resp, err := tpl.TemplateResponse(newReq("/"), name, map[string]any{"v": i})
			if err != nil {
				t.Error(err)
				return
			}
			if want := fmt.Sprintf("page %s: %d", string(name[6]), i); !strings.Contains(resp.Content, want) {
				t.Errorf("%s: %q", name, resp.Content)
			}
		})
	}
	wg.Wait()
}

type debugRecorder struct {
	http.ResponseWriter
	name string
	ctx  map[string]any
	tmpl *template.Template
}

func (d *debugRecorder) TemplateRendered(name string, tm *template.Template, ctx map[string]any) {
	d.name, d.tmpl, d.ctx = name, tm, ctx
}

// wrapper hides the recorder behind Unwrap, like a middleware's writer.
type wrapper struct{ http.ResponseWriter }

func (w wrapper) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func TestDebugReceiver(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "d.html", "x")
	tpl := templating.NewDir(dir)
	resp, err := tpl.TemplateResponse(newReq("/"), "d.html", map[string]any{"k": "v"})
	if err != nil {
		t.Fatal(err)
	}
	for _, wrap := range []bool{false, true} {
		rec := &debugRecorder{ResponseWriter: httptest.NewRecorder()}
		var w http.ResponseWriter = rec
		if wrap {
			w = wrapper{wrapper{rec}}
		}
		if err := resp.WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err != nil {
			t.Fatal(err)
		}
		if rec.name != "d.html" || rec.tmpl == nil || rec.ctx["k"] != "v" {
			t.Errorf("wrap=%v: name=%q tmpl=%v ctx=%v", wrap, rec.name, rec.tmpl, rec.ctx)
		}
	}
	// A plain writer is fine.
	if err := resp.WriteResponse(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
}

func TestResponseClass(t *testing.T) {
	t.Parallel()
	var _ fastapi.ResponseClassType = templating.TemplateResponse{}
	var _ fastapi.Responder = (*templating.TemplateResponse)(nil)
	if mt := (templating.TemplateResponse{}).ResponseClass().MediaType; mt != "text/html" {
		t.Errorf("media type = %q", mt)
	}
}
