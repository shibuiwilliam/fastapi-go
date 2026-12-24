package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// mtime is the modification time that every file of a fixture gets, so that Last-Modified
// and the ETag are the same as in the golden files (keep in sync with MTIME in
// compat/cases/frontend/*/app.py).
var mtime = time.Unix(1700000000, 0)

// fixture copies compat/cases/frontend/<name> to a new directory, with the modification
// time fixed, and returns it.
func fixture(t testing.TB, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "compat", "cases", "frontend", name)
	dst := filepath.Join(t.TempDir(), name)
	var paths []string
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		paths = append(paths, target)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

// TestGolden replays compat/cases/frontend/* (the requests of the tutorial pages plus edge
// cases) and compares status, headers, body and /openapi.json with what the real FastAPI
// answered. Each case runs its own copy of the build. "007" and "008" are not tutorial
// pages: they check the priority of the frontend and its dependencies.
func TestGolden(t *testing.T) {
	t.Parallel()
	with := func(f func(string) *fastapi.App, site string) func() *fastapi.App {
		return func() *fastapi.App { return f(fixture(t, site)) }
	}
	golden.RunPage(t, "../../compat", "frontend", map[string]func() *fastapi.App{
		"001":          with(tutorial001, "site"),
		"001-with-404": with(tutorial001, "site404"),
		"002":          with(tutorial002, "site404"),
		"003":          with(tutorial003, "site404"),
		"004":          with(tutorial004, "site"),
		"005":          with(tutorial005, "site404"),
		"006":          with(tutorial006, "site"),
		"007":          func() *fastapi.App { return priority(fixture(t, "site"), fixture(t, "site404")) },
		"008":          func() *fastapi.App { return withDependencies(fixture(t, "site")) },
	}, nil)
}

// priority is compat/cases/frontend/007/app.py: path operations and two frontends.
func priority(site, site404 string) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/api/items", func(context.Context, struct{}) (any, error) {
		return []map[string]int{{"id": 1}}, nil
	}, fastapi.Name("read_items"))
	fastapi.Get(app, "/api/slash/", func(context.Context, struct{}) (any, error) {
		return map[string]bool{"slash": true}, nil
	}, fastapi.Name("read_slash"))
	fastapi.Get(app, "/api/things/{thing_id}", func(_ context.Context, in struct {
		ThingID int `path:"thing_id"`
	}) (any, error) {
		return map[string]int{"thing_id": in.ThingID}, nil
	}, fastapi.Name("read_thing"))
	//docs:start shadow-route
	fastapi.Get(app, "/assets/dynamic", func(context.Context, struct{}) (any, error) {
		return map[string]bool{"dynamic": true}, nil
	}, fastapi.Name("read_dynamic"))
	//docs:end shadow-route
	//docs:start shadow-frontend
	app.Frontend("/", fastapi.FrontendDir(site), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	//docs:end shadow-frontend
	app.Frontend("/legacy", fastapi.FrontendDir(site404))
	app.Frontend("/legacy/v2", fastapi.FrontendDir(site), fastapi.WithFrontendFallback(fastapi.FallbackNone))
	return app
}

type (
	stamp struct{}
	guard struct{}
	mark  struct{}
)

// withDependencies is compat/cases/frontend/008/app.py: dependencies of the app, of a router
// and of an include run for the frontend, and set headers.
func withDependencies(site string) *fastapi.App {
	app := fastapi.New(fastapi.Dependencies(fastapi.Dep[stamp]()))
	fastapi.Provide(app, func(_ context.Context, in struct {
		Response *fastapi.Response
	}) (stamp, error) {
		in.Response.Headers.Set("x-stamp", "app")
		return stamp{}, nil
	})
	//docs:start guard-provider
	fastapi.Provide(app, func(_ context.Context, in struct {
		Token string `query:"token"`
	}) (guard, error) {
		if in.Token != "ok" {
			return guard{}, fastapi.NewHTTPException(http.StatusUnauthorized, "bad token")
		}
		return guard{}, nil
	})
	//docs:end guard-provider
	fastapi.Provide(app, func(_ context.Context, in struct {
		Response *fastapi.Response
	}) (mark, error) {
		in.Response.Headers.Set("x-mark", "include")
		return mark{}, nil
	})
	//docs:start guarded-frontend
	private := fastapi.NewRouter(fastapi.Dependencies(fastapi.Dep[guard]()))
	private.Frontend("/", fastapi.FrontendDir(site), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	public := fastapi.NewRouter()
	public.Frontend("/", fastapi.FrontendDir(site), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	app.IncludeRouter(private, fastapi.Prefix("/private"), fastapi.Dependencies(fastapi.Dep[mark]()))
	app.IncludeRouter(public, fastapi.Prefix("/public"))
	//docs:end guarded-frontend
	return app
}

// The directory of the build is read at every request: a build made after the app was
// created is served from then on (tutorial006, check_dir=False).
func TestBuildAppearsLater(t *testing.T) {
	t.Parallel()
	dist := filepath.Join(t.TempDir(), "dist")
	app := tutorial006(dist)
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/index.html", nil)
		func() {
			defer func() { _ = recover() }()
			app.ServeHTTP(rec, req)
		}()
		return rec
	}
	if rec := get(); rec.Code != 500 {
		t.Fatalf("before the build: %d", rec.Code)
	}
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<p>built</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := get(); rec.Code != 200 || rec.Body.String() != "<p>built</p>" {
		t.Fatalf("after the build: %d %q", rec.Code, rec.Body.String())
	}
}

// The other tutorials need the directory when the app is built (check_dir="auto" outside
// development): Build reports a missing one.
func TestMissingDirectoryIsABuildError(t *testing.T) {
	t.Setenv("FASTAPI_ENV", "")
	for name, mk := range map[string]func(string) *fastapi.App{
		"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
	} {
		err := mk(filepath.Join(t.TempDir(), "dist")).Build()
		if err == nil || !strings.Contains(err.Error(), "Frontend directory") {
			t.Errorf("tutorial%s: Build() = %v", name, err)
		}
	}
	if err := tutorial006(filepath.Join(t.TempDir(), "dist")).Build(); err != nil {
		t.Errorf("tutorial006: Build() = %v", err)
	}
}

// A frontend that is registered before a route still loses to it: the frontend only gets the
// requests that no route, mount or redirect matched (FastAPI: low priority routes).
func TestRouteWinsOverFrontendRegisteredFirst(t *testing.T) {
	t.Parallel()
	site := fixture(t, "site")
	//docs:start frontend-first
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(site), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	fastapi.Get(app, "/assets/app.js", func(context.Context, struct{}) (any, error) {
		return map[string]bool{"dynamic": true}, nil
	}, fastapi.Name("read_app_js"))
	//docs:end frontend-first

	for path, want := range map[string]string{
		"/assets/app.js":    `{"dynamic":true}`,
		"/assets/style.css": "", // not shadowed: the frontend serves the file
	} {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		isRoute := strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json")
		if (want != "") != isRoute {
			t.Errorf("%s: content type %q, body %q", path, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		if want != "" && rec.Body.String() != want {
			t.Errorf("%s: body %q, want %q", path, rec.Body.String(), want)
		}
	}
}
