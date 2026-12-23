package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Frontend (P7-08; FastAPI: app.frontend, _FrontendRouteGroup and _FrontendStaticFiles in
// routing.py; docs/en/docs/tutorial/frontend.md). The goldens that compare the
// tutorial pages with FastAPI itself are in examples/frontend (compat/cases/frontend);
// these tests are for what they do not say: the Go-specific forms, the Build errors,
// the dispatcher.

type feFiles map[string]string

// feDir writes files below a new directory and returns it.
func feDir(t testing.TB, files feFiles) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var feSite = feFiles{
	"index.html":      "<h1>index</h1>",
	"assets/app.js":   "console.log('app')",
	"sub/index.html":  "<h1>sub</h1>",
	"nodex/readme.md": "# readme",
}

func feGet(a *App, path string, hdr ...string) *httptest.ResponseRecorder {
	return feDo(a, "GET", path, hdr...)
}

func feDo(a *App, method, path string, hdr ...string) *httptest.ResponseRecorder {
	rec, _ := plDo(a, method, path, "", hdr...)
	return rec
}

func feWant(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status || (body != "" && rec.Body.String() != body) {
		t.Fatalf("got %d %q, want %d %q", rec.Code, rec.Body.String(), status, body)
	}
}

const (
	feNotFound   = `{"detail":"Not Found"}`
	feNotAllowed = `{"detail":"Method Not Allowed"}`
)

func TestFrontendServesFilesAndDirectories(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	feWant(t, feGet(a, "/"), 200, "<h1>index</h1>")
	rec := feGet(a, "/assets/app.js")
	feWant(t, rec, 200, "console.log('app')")
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") && !strings.HasPrefix(ct, "application/javascript") {
		t.Fatalf("Content-Type = %q", ct)
	}
	for _, h := range []string{"Etag", "Last-Modified", "Content-Length"} {
		if rec.Header().Get(h) == "" {
			t.Fatalf("no %s header", h)
		}
	}
	// index.html of a directory: 307 to the URL with a "/", then the file.
	rec = feGet(a, "/sub")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/sub/" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = feGet(a, "/sub?x=1")
	if rec.Header().Get("Location") != "http://example.com/sub/?x=1" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	feWant(t, feGet(a, "/sub/"), 200, "<h1>sub</h1>")
	// A directory without an index.html is not a file of the build.
	feWant(t, feGet(a, "/nodex"), 404, feNotFound)
	feWant(t, feGet(a, "/assets"), 404, feNotFound)
	// A file with a trailing "/" is the file (os.path.normpath).
	feWant(t, feGet(a, "/assets/app.js/"), 200, "console.log('app')")
}

func TestFrontendHeadAndConditionalAndRange(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	rec := feDo(a, "HEAD", "/assets/app.js")
	if rec.Code != 200 || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "18" {
		t.Fatalf("HEAD: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Length"))
	}
	etag := feGet(a, "/assets/app.js").Header().Get("Etag")
	rec = feGet(a, "/assets/app.js", "If-None-Match", etag)
	if rec.Code != 304 || rec.Body.Len() != 0 {
		t.Fatalf("conditional: %d %q", rec.Code, rec.Body.String())
	}
	rec = feGet(a, "/assets/app.js", "Range", "bytes=0-6")
	feWant(t, rec, 206, "console")
}

func TestFrontendFallbacks(t *testing.T) {
	t.Parallel()
	html := []string{"Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8"}
	withIndex := feFiles{"index.html": "INDEX", "app.js": "js"}
	with404 := feFiles{"index.html": "INDEX", "404.html": "PAGE404"}
	for _, tc := range []struct {
		name     string
		files    feFiles
		fallback FrontendFallback
		// the answers to a navigation request, a request without Accept and an asset
		nav, plain [2]string // status, body
	}{
		{"auto, index only", withIndex, FallbackAuto, [2]string{"200", "INDEX"}, [2]string{"404", feNotFound}},
		{"auto, with 404.html", with404, FallbackAuto, [2]string{"404", "PAGE404"}, [2]string{"404", "PAGE404"}},
		{"auto, neither", feFiles{"x.txt": "x"}, FallbackAuto, [2]string{"404", feNotFound}, [2]string{"404", feNotFound}},
		{"index.html, with 404.html", with404, FallbackIndexHTML, [2]string{"200", "INDEX"}, [2]string{"404", feNotFound}},
		{"404.html, with index", with404, Fallback404HTML, [2]string{"404", "PAGE404"}, [2]string{"404", "PAGE404"}},
		{"none", with404, FallbackNone, [2]string{"404", feNotFound}, [2]string{"404", feNotFound}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			a.Frontend("/", FrontendDir(feDir(t, tc.files)), WithFrontendFallback(tc.fallback), WithFrontendCheckDir(false))
			for _, c := range []struct {
				name string
				hdr  []string
				want [2]string
			}{{"navigation", html, tc.nav}, {"no Accept", nil, tc.plain}, {"wildcard", []string{"Accept", "*/*"}, tc.plain}} {
				rec := feGet(a, "/dashboard/settings", c.hdr...)
				if got := [2]string{strconvItoa(rec.Code), rec.Body.String()}; got != c.want {
					t.Fatalf("%s: got %v, want %v", c.name, got, c.want)
				}
			}
		})
	}
}

func strconvItoa(n int) string { return itoa(n) }

func TestFrontendIndexFallbackNeedsAnAcceptableNavigation(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feFiles{"index.html": "INDEX"})), WithFrontendFallback(FallbackIndexHTML))
	for accept, want := range map[string]int{
		"text/html":                            200,
		"application/xhtml+xml":                200,
		"TEXT/HTML":                            200,
		"text/html;q=0":                        404,
		"text/html; q=0.0":                     404,
		"text/html;q=abc":                      200, // not a number: 1
		"text/html;q=\"0\"":                    404,
		"text/html;Q=0":                        404,
		"text/plain, text/html;q=0.1":          200,
		"text/html;q=0, application/xhtml+xml": 200,
		"text/*":                               404,
		"*/*":                                  404,
		"application/json":                     404,
		"texthtml":                             404,
		"":                                     404,
	} {
		if rec := feGet(a, "/missing", "Accept", accept); rec.Code != want {
			t.Errorf("Accept %q: %d, want %d", accept, rec.Code, want)
		}
	}
}

func TestParseAcceptItem(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in    string
		media string
		q     float64
	}{
		{"text/html", "text/html", 1},
		{" Text/HTML ; q=0.5 ", "text/html", 0.5},
		{"text/html;level=1;q=0.3", "text/html", 0.3},
		{"text/html;q=0.3;q=0.9", "text/html", 0.3},
		{"text/html;q=x;q=0.9", "text/html", 1},
		{"text/html;q", "text/html", 1},
		{"text/html;q=1_0", "text/html", 10},
		{"text/html;q=_1", "text/html", 1},
		{"text/html;q=0x1", "text/html", 1},
		{"text/html;q=1e-1", "text/html", 0.1},
		{"bogus", "text/plain", 1},
		{"a/b/c", "text/plain", 1},
		{"", "text/plain", 1},
	} {
		media, q := parseAcceptItem(tc.in)
		if media != tc.media || q != tc.q {
			t.Errorf("parseAcceptItem(%q) = %q, %v; want %q, %v", tc.in, media, q, tc.media, tc.q)
		}
	}
}

func TestFrontendOtherMethods(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
		rec := feDo(a, m, "/assets/app.js")
		feWant(t, rec, 405, feNotAllowed)
		if rec.Header().Get("Allow") != "" {
			t.Fatalf("%s: Allow = %q (FastAPI sends none)", m, rec.Header().Get("Allow"))
		}
		feWant(t, feDo(a, m, "/missing", "Accept", "text/html"), 404, feNotFound)
	}
	// The index of a directory is a file of the build.
	feWant(t, feDo(a, "POST", "/sub"), 405, feNotAllowed)
	feWant(t, feDo(a, "POST", "/"), 405, feNotAllowed)
}

// An API route wins over the frontend whatever the order of the registrations; a path that
// matches a route with another method is 405, not the frontend; the frontend comes after
// redirect_slashes.
func TestFrontendIsLowPriority(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feFiles{"index.html": "INDEX", "api/items": "a file", "slash/index.html": "S"})), WithFrontendFallback(FallbackIndexHTML))
	Get(a, "/api/items", func(context.Context, struct{}) (map[string]string, error) {
		return map[string]string{"from": "api"}, nil
	}, Name("items"))
	Get(a, "/with-slash/", func(context.Context, struct{}) (map[string]string, error) {
		return map[string]string{"from": "api"}, nil
	}, Name("slash"))
	feWant(t, feGet(a, "/api/items"), 200, `{"from":"api"}`)
	rec := feDo(a, "POST", "/api/items")
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("POST: %d, Allow %q: the 405 of the route comes before the frontend", rec.Code, rec.Header().Get("Allow"))
	}
	if rec := feGet(a, "/with-slash"); rec.Code != 307 || !strings.HasSuffix(rec.Header().Get("Location"), "/with-slash/") {
		t.Fatalf("redirect_slashes: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	feWant(t, feGet(a, "/other", "Accept", "text/html"), 200, "INDEX")
	feWant(t, feGet(a, "/openapi.json"), 200, "")
	if strings.Contains(feGet(a, "/openapi.json").Body.String(), "frontend") {
		t.Fatal("the frontend is in the OpenAPI document")
	}
	// A mount wins too.
	m := New()
	Get(m, "/x", func(context.Context, struct{}) (string, error) { return "mounted", nil }, Name("x"))
	a.Mount("/m", m)
	feWant(t, feGet(a, "/m/x"), 200, `"mounted"`)
}

func TestFrontendUnderAPath(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/app/", FrontendDir(feDir(t, feSite))) // trailing "/" is removed
	rec := feGet(a, "/app")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/app/" {
		t.Fatalf("/app: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	feWant(t, feGet(a, "/app/"), 200, "<h1>index</h1>")
	feWant(t, feGet(a, "/app/assets/app.js"), 200, "console.log('app')")
	feWant(t, feGet(a, "/app/sub"), 307, "")
	// Not below /app.
	feWant(t, feGet(a, "/application"), 404, feNotFound)
	feWant(t, feGet(a, "/assets/app.js"), 404, feNotFound)
	feWant(t, feGet(a, "/"), 404, feNotFound)
}

func TestFrontendMostSpecificWins(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/docs-site", FrontendDir(feDir(t, feFiles{"index.html": "DOCS", "a.txt": "docs a"})))
	a.Frontend("/", FrontendDir(feDir(t, feFiles{"index.html": "ROOT", "a.txt": "root a", "b.txt": "root b"})))
	a.Frontend("/docs-site/v2", FrontendDir(feDir(t, feFiles{"index.html": "V2"})))
	feWant(t, feGet(a, "/a.txt"), 200, "root a")
	feWant(t, feGet(a, "/docs-site/a.txt"), 200, "docs a")
	feWant(t, feGet(a, "/docs-site/v2/"), 200, "V2")
	// The most specific frontend answers also what it does not have.
	feWant(t, feGet(a, "/docs-site/b.txt"), 404, feNotFound)
	feWant(t, feGet(a, "/docs-site/v2/a.txt"), 404, feNotFound)
	feWant(t, feGet(a, "/b.txt"), 200, "root b")
	feWant(t, feGet(a, "/docs-sitex/a.txt"), 404, feNotFound)
}

func TestFrontendOfARouterAndIncludes(t *testing.T) {
	t.Parallel()
	a := New()
	r := NewRouter(Prefix("/ui"))
	r.Frontend("/", FrontendDir(feDir(t, feSite)), WithFrontendFallback(FallbackIndexHTML))
	r.Frontend("/legacy", FrontendDir(feDir(t, feFiles{"index.html": "LEGACY"})))
	a.IncludeRouter(r, Prefix("/v1"))
	feWant(t, feGet(a, "/v1/ui/"), 200, "<h1>index</h1>")
	feWant(t, feGet(a, "/v1/ui/assets/app.js"), 200, "console.log('app')")
	feWant(t, feGet(a, "/v1/ui/legacy/"), 200, "LEGACY")
	feWant(t, feGet(a, "/v1/ui/some/route", "Accept", "text/html"), 200, "<h1>index</h1>")
	feWant(t, feGet(a, "/ui/"), 404, feNotFound)
	feWant(t, feGet(a, "/"), 404, feNotFound)
	// Included twice: both prefixes serve it.
	a.IncludeRouter(r, Prefix("/v2"))
	feWant(t, feGet(a, "/v2/ui/assets/app.js"), 200, "console.log('app')")
	feWant(t, feGet(a, "/v1/ui/assets/app.js"), 200, "console.log('app')")
}

func TestFrontendNeverServesOutsideTheDirectory(t *testing.T) {
	t.Parallel()
	parent := feDir(t, feFiles{"secret.txt": "SECRET", "dist/index.html": "INDEX"})
	if err := os.Symlink(filepath.Join(parent, "secret.txt"), filepath.Join(parent, "dist", "link.txt")); err != nil {
		t.Skip("symlinks: ", err)
	}
	if err := os.Symlink("..", filepath.Join(parent, "dist", "up")); err != nil {
		t.Skip("symlinks: ", err)
	}
	a := New()
	a.Frontend("/", FrontendDir(filepath.Join(parent, "dist")))
	for _, p := range []string{
		"/../secret.txt", "/%2e%2e/secret.txt", "/a/../../secret.txt", "//secret.txt", "/link.txt", "/up/secret.txt",
		"/..%5csecret.txt", "/\x00", "/dist/../../secret.txt",
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = p
		rec, _ := plDoRequest(a, req)
		if rec.Code == 200 && strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("%q served the secret", p)
		}
		if rec.Code != 404 {
			t.Errorf("%q: %d, want 404", p, rec.Code)
		}
	}
}

func plDoRequest(a *App, req *http.Request) (*httptest.ResponseRecorder, *collector) {
	c := &collector{}
	return serveWithReporter(a, c, req), c
}

// The dependencies of the app, the router and the include run for GET and HEAD; their
// failures answer instead of the file, a *Response they use is merged and a
// BackgroundTasks they use runs after the response.
func TestFrontendDependencies(t *testing.T) {
	t.Parallel()
	type (
		guard struct{}
		stamp struct{}
	)
	var ran []string
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Token string `query:"token"`
	}) (guard, error) {
		ran = append(ran, "guard")
		if in.Token != "ok" {
			return guard{}, exceptions.NewHTTPException(http.StatusUnauthorized, "no token")
		}
		return guard{}, nil
	})
	Provide(a, func(_ context.Context, in struct {
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (stamp, error) {
		in.Resp.Headers.Set("X-Stamp", "yes")
		in.BG.AddTask(func(context.Context) error { ran = append(ran, "task"); return nil })
		return stamp{}, nil
	})
	r := NewRouter(Dependencies(di.Dep[guard]()))
	r.Frontend("/", FrontendDir(feDir(t, feSite)))
	a.IncludeRouter(r, Dependencies(di.Dep[stamp]()))

	// A missing parameter of a dependency is the 422 of any route.
	if rec := feGet(a, "/assets/app.js"); rec.Code != 422 || !strings.Contains(rec.Body.String(), `"loc":["query","token"]`) {
		t.Fatalf("missing token: %d %s", rec.Code, rec.Body.String())
	}
	ran = nil
	feWant(t, feGet(a, "/assets/app.js?token=bad"), 401, `{"detail":"no token"}`)
	rec := feGet(a, "/assets/app.js?token=ok")
	feWant(t, rec, 200, "console.log('app')")
	if rec.Header().Get("X-Stamp") != "yes" {
		t.Fatalf("the header of the dependency is not merged: %v", rec.Header())
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ran, ","); got != "guard,guard,task" {
		t.Fatalf("ran = %s", got)
	}
	// Other methods do not run the dependencies (FastAPI: only a full match does).
	ran = nil
	feWant(t, feDo(a, "POST", "/assets/app.js"), 405, feNotAllowed)
	if len(ran) != 0 {
		t.Fatalf("dependencies ran for POST: %v", ran)
	}
}

func TestFrontendDependencyCleanupRuns(t *testing.T) {
	t.Parallel()
	type res struct{}
	closed := make(chan struct{}, 1)
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (res, di.Cleanup, error) {
		return res{}, func(context.Context, error) error { closed <- struct{}{}; return nil }, nil
	})
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	r := NewRouter(Dependencies(di.Dep[res]()))
	r.Frontend("/x", FrontendDir(feDir(t, feSite)))
	a.IncludeRouter(r)
	feWant(t, feGet(a, "/x/assets/app.js"), 200, "console.log('app')")
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the cleanup of the dependency did not run")
	}
}

func TestFrontendMissingDependencyIsABuildError(t *testing.T) {
	t.Parallel()
	type missing struct{}
	a := New()
	r := NewRouter(Dependencies(di.Dep[missing]()))
	r.Frontend("/", FrontendDir(feDir(t, feSite)))
	a.IncludeRouter(r)
	if err := a.Build(); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("Build() = %v", err)
	}
}

func TestFrontendFS(t *testing.T) {
	t.Parallel()
	site := fstest.MapFS{
		"index.html": {Data: []byte("INDEX")},
		"404.html":   {Data: []byte("PAGE404")},
		"app.js":     {Data: []byte("js")},
	}
	a := New()
	a.Frontend("/", FrontendFS(site))
	feWant(t, feGet(a, "/"), 200, "INDEX")
	rec := feGet(a, "/app.js")
	feWant(t, rec, 200, "js")
	etag, lm := rec.Header().Get("Etag"), rec.Header().Get("Last-Modified")
	if etag == "" || lm == "" {
		t.Fatalf("no validators: %v", rec.Header())
	}
	if rec := feGet(a, "/app.js", "If-None-Match", etag); rec.Code != 304 {
		t.Fatalf("conditional: %d", rec.Code)
	}
	// The 404 page, like any file, answers a matching validator with 304 (FastAPI's
	// file_response does that for the fallback too).
	rec = feGet(a, "/nope")
	feWant(t, rec, 404, "PAGE404")
	if rec := feGet(a, "/nope", "If-None-Match", rec.Header().Get("Etag")); rec.Code != 304 {
		t.Fatalf("conditional on the 404 page: %d", rec.Code)
	}
	feWant(t, feGet(a, "/../app.js"), 404, "PAGE404")
}

func TestFrontendRegistrationErrors(t *testing.T) {
	t.Parallel()
	good := FrontendDir(feDir(t, feSite))
	for _, tc := range []struct {
		name string
		do   func()
		want string
	}{
		{"empty path", func() { New().Frontend("", good) }, "cannot be empty"},
		{"relative path", func() { New().Frontend("app", good) }, "must start with '/'"},
		{"no source", func() { New().Frontend("/", FrontendSource{}) }, "FrontendDir or FrontendFS"},
		{"two sources", func() { New().Frontend("/", FrontendSource{dir: "x", fsys: fstest.MapFS{}}) }, "FrontendDir or FrontendFS"},
		{"bad fallback", func() { New().Frontend("/", good, WithFrontendFallback(99)) }, "invalid fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				v := recover()
				if s, _ := v.(string); !strings.Contains(s, tc.want) {
					t.Fatalf("panic = %v, want %q", v, tc.want)
				}
			}()
			tc.do()
		})
	}
}

func TestFrontendBuildErrors(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "dist")
	for _, tc := range []struct {
		name string
		do   func(a *App)
		want string
	}{
		{"missing directory", func(a *App) { a.Frontend("/", FrontendDir(missing)) }, "Frontend directory"},
		{"a file", func(a *App) { a.Frontend("/", FrontendDir(filepath.Join(feDir(t, feSite), "index.html"))) }, "Frontend directory"},
		{"missing index.html", func(a *App) {
			a.Frontend("/", FrontendDir(feDir(t, feFiles{"a.txt": "a"})), WithFrontendFallback(FallbackIndexHTML))
		}, `Frontend fallback file "index.html" does not exist`},
		{"missing 404.html", func(a *App) {
			a.Frontend("/", FrontendDir(feDir(t, feFiles{"index.html": "a"})), WithFrontendFallback(Fallback404HTML))
		}, `Frontend fallback file "404.html" does not exist`},
		{"explicit check", func(a *App) { a.Frontend("/", FrontendDir(missing), WithFrontendCheckDir(true)) }, "Frontend directory"},
		{"path parameter", func(a *App) { a.Frontend("/{x}", FrontendDir(feDir(t, feSite))) }, "cannot have path parameters"},
		{"fs without root", func(a *App) { a.Frontend("/", FrontendFS(fstest.MapFS{})) }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.do(a)
			err := a.Build()
			if tc.want == "" {
				// An empty MapFS has a synthetic root: fine.
				if err != nil {
					t.Fatalf("Build() = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() = %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// check_dir=False, and "auto" in development (FASTAPI_ENV): no error at Build; a directory
// that is not there when a request needs it is a server error.
func TestFrontendCheckDirOffAndDevelopment(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "dist")
	for _, tc := range []struct {
		name string
		env  string
		opts []FrontendOption
		ok   bool
	}{
		{"off", "", []FrontendOption{WithFrontendCheckDir(false)}, true},
		{"auto, production", "", nil, false},
		{"auto, development", "development", nil, true},
		{"explicit on, development", "development", []FrontendOption{WithFrontendCheckDir(true)}, false},
		{"auto, other env", "staging", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FASTAPI_ENV", tc.env)
			a := New()
			a.Frontend("/", FrontendDir(missing), tc.opts...)
			err := a.Build()
			if (err == nil) != tc.ok {
				t.Fatalf("Build() = %v, want ok=%v", err, tc.ok)
			}
			if !tc.ok {
				return
			}
			rec, c := plDo(a, "GET", "/index.html", "")
			if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "Frontend directory") {
				t.Fatalf("request: %d %v", rec.Code, c.errs)
			}
			// The build appears later: served from then on.
			if err := os.MkdirAll(missing, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(missing, "index.html"), []byte("LATE"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(missing) })
			feWant(t, feGet(a, "/index.html"), 200, "LATE")
		})
	}
}

// A directory that is replaced (a new build) is served as it is now.
func TestFrontendSeesANewBuild(t *testing.T) {
	t.Parallel()
	dir := feDir(t, feFiles{"index.html": "ONE"})
	a := New()
	a.Frontend("/", FrontendDir(dir))
	feWant(t, feGet(a, "/"), 200, "ONE")
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("TWO!"), 0o644); err != nil {
		t.Fatal(err)
	}
	feWant(t, feGet(a, "/"), 200, "TWO!")
}

func TestFrontendNotForWebSockets(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	req := httptest.NewRequest("GET", "/assets/app.js", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec, _ := plDoRequest(a, req)
	if rec.Code != 403 {
		t.Fatalf("a handshake got %d, want 403 (closed before accept)", rec.Code)
	}
}

// A frontend in a mounted app sees the rest of the path, and the redirect keeps the mount.
func TestFrontendInAMountedApp(t *testing.T) {
	t.Parallel()
	sub := New()
	sub.Frontend("/", FrontendDir(feDir(t, feSite)))
	a := New()
	a.Mount("/site", sub)
	feWant(t, feGet(a, "/site/assets/app.js"), 200, "console.log('app')")
	feWant(t, feGet(a, "/site/"), 200, "<h1>index</h1>")
	rec := feGet(a, "/site/sub")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/site/sub/" {
		t.Fatalf("redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	feWant(t, feGet(a, "/nope"), 404, feNotFound)
}

// An exception handler of the app answers the 404 of the frontend, as for any route.
func TestFrontendUsesTheExceptionHandlers(t *testing.T) {
	t.Parallel()
	a := New()
	a.Frontend("/", FrontendDir(feDir(t, feSite)))
	ExceptionHandler(a, func(_ context.Context, _ *Request, e *exceptions.HTTPException) (responses.Responder, error) {
		return responses.NewPlainTextResponse(e.StatusCode, "custom "+itoa(e.StatusCode)), nil
	})
	feWant(t, feGet(a, "/missing"), 404, "custom 404")
	feWant(t, feDo(a, "POST", "/assets/app.js"), 405, "custom 405")
}

func TestFrontendUnreadableFileIs401(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := feDir(t, feFiles{"index.html": "I", "locked/f.txt": "x"})
	if err := os.Chmod(filepath.Join(dir, "locked"), 0); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "locked"), 0o755) })
	a := New()
	a.Frontend("/", FrontendDir(dir))
	feWant(t, feGet(a, "/locked/f.txt"), 401, `{"detail":"Unauthorized"}`)
}

func TestFrontendRest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path, route string
		rest        string
		ok          bool
	}{
		{"/", "/", "", true},
		{"/", "/a/b", "a/b", true},
		{"/", "//a", "a", true},
		{"/app", "/app", "", true},
		{"/app", "/app/", "", true},
		{"/app", "/app/x/y", "x/y", true},
		{"/app", "/apple", "", false},
		{"/app", "/", "", false},
		{"/app/v1", "/app", "", false},
	} {
		rest, ok := frontendRest(tc.path, tc.route)
		if rest != tc.rest || ok != tc.ok {
			t.Errorf("frontendRest(%q, %q) = %q, %v; want %q, %v", tc.path, tc.route, rest, ok, tc.rest, tc.ok)
		}
	}
}

func TestFrontendFallbackFileThatVanishedIsAServerError(t *testing.T) {
	t.Parallel()
	dir := feDir(t, feFiles{"404.html": "P"})
	a := New()
	a.Frontend("/", FrontendDir(dir), WithFrontendFallback(Fallback404HTML))
	if err := os.Remove(filepath.Join(dir, "404.html")); err != nil {
		t.Fatal(err)
	}
	rec, c := plDo(a, "GET", "/x", "")
	if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "Frontend fallback file") {
		t.Fatalf("%d %v", rec.Code, c.errs)
	}
	var he *exceptions.HTTPException
	if errors.As(c.errs[0], &he) {
		t.Fatalf("an HTTPException: %v", he)
	}
}

// FrontendDir refuses a symbolic link that leads out of the directory; FrontendFS(os.DirFS)
// trusts the file system it is given and follows it (documented on FrontendFS).
func TestFrontendSymlinkOutsideDirVersusDirFS(t *testing.T) {
	t.Parallel()
	parent := feDir(t, feFiles{"secret.txt": "SECRET", "dist/index.html": "INDEX"})
	dist := filepath.Join(parent, "dist")
	if err := os.Symlink(filepath.Join(parent, "secret.txt"), filepath.Join(dist, "link.txt")); err != nil {
		t.Skip("symlinks: ", err)
	}
	a := New()
	a.Frontend("/dir", FrontendDir(dist))
	a.Frontend("/fs", FrontendFS(os.DirFS(dist)))
	feWant(t, feGet(a, "/dir/link.txt"), 404, feNotFound)
	feWant(t, feGet(a, "/fs/link.txt"), 200, "SECRET")
	feWant(t, feGet(a, "/dir/index.html"), 200, "INDEX")
}

// BenchmarkFrontendAsset serves one file of a build: FrontendDir opens the directory (an
// os.Root) for every Stat and Open, FrontendFS(os.DirFS) does not.
func BenchmarkFrontendAsset(b *testing.B) {
	dist := feDir(b, feSite)
	for name, src := range map[string]FrontendSource{"dir": FrontendDir(dist), "dirfs": FrontendFS(os.DirFS(dist))} {
		b.Run(name, func(b *testing.B) {
			a := New()
			a.Frontend("/", src)
			if err := a.Build(); err != nil {
				b.Fatal(err)
			}
			req := httptest.NewRequest("GET", "/assets/app.js", nil)
			b.ReportAllocs()
			for b.Loop() {
				rec := httptest.NewRecorder()
				a.ServeHTTP(rec, req)
				if rec.Code != 200 {
					b.Fatalf("status %d", rec.Code)
				}
			}
		})
	}
}
