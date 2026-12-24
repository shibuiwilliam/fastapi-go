package core

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

var update = flag.Bool("update", false, "rewrite core/testdata/debug/*.golden")

// golden compares got with testdata/debug/<name>; with -update it rewrites the file.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "debug", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./core -run %s -update)", err, t.Name())
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file (-update rewrites it)\n--- got ---\n%s", name, got)
	}
}

// syntheticPanic is a PanicError whose stack is fixed text, so that the pages are
// the same on every machine: the one frame with a readable source file points to
// testdata/debug/handler.go.txt (the tests run in the package directory).
func syntheticPanic() *srverr.PanicError {
	stack := `goroutine 7 [running]:
runtime/debug.Stack()
	/nonexistent/go/src/runtime/debug/stack.go:26 +0x5e
github.com/shibuiwilliam/fastapi-go/internal/srverr.NewPanicError({0x1, 0x2})
	/src/internal/srverr/srverr.go:53 +0x25
panic({0x1, 0x2})
	/nonexistent/go/src/runtime/panic.go:800 +0x132
example.com/app.readItem({0x3, 0x4}, {0x5})
	testdata/debug/handler.go.txt:9 +0x1d
example.com/app.wrap.func1({0x3, 0x4}, {0x5})
	/src/app/wrap.go:20 +0x2f
net/http.HandlerFunc.ServeHTTP(0x6, {0x7, 0x8}, 0x9)
	/nonexistent/go/src/net/http/server.go:2220 +0x29
created by main.main in goroutine 1
	/src/main.go:5 +0x10
`
	return &srverr.PanicError{Value: errors.New("assignment to <entry> in nil map"), Stack: []byte(stack)}
}

func TestDebugPagesGolden(t *testing.T) {
	// Not parallel: -update writes files.
	pe := syntheticPanic()
	golden(t, "traceback.golden.html", debugHTML(pe))
	golden(t, "traceback.golden.txt", debugText(pe))
}

// The traceback pages show the panic and the code, never the request: the values of
// Authorization, Cookie and the query string must not appear.
func TestDebugPageDoesNotShowRequestSecrets(t *testing.T) {
	t.Parallel()
	a := debugApp(func(context.Context, none) (none, error) {
		explode(errors.New("oops"))
		return none{}, nil
	})
	// Built at run time, so that the source lines shown for this test's own frame
	// do not contain it.
	secret := strings.Join([]string{"hunter", "2", "value"}, "-")
	for _, accept := range []string{"text/html", "text/plain"} {
		req := httptest.NewRequest("GET", "/boom?token="+secret, nil)
		req.Header.Set("Accept", accept)
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Cookie", "session="+secret)
		req.Header.Set("X-API-Key", secret)
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if rec.Code != 500 {
			t.Fatalf("status %d", rec.Code)
		}
		if got := body(rec); strings.Contains(got, secret) {
			t.Errorf("Accept %q: the page shows request data", accept)
		}
	}
}

// debugRoutesApp is an app with every kind of entry in the table.
func debugRoutesApp() *App {
	a := New(Debug(true), OpenAPIURL(""))
	get(a, "/items/{item_id}", func(context.Context, struct {
		ItemID int `path:"item_id"`
	}) (none, error) {
		return none{}, nil
	}, Name("read_item"))
	post(a, "/items", func(context.Context, none) (none, error) { return none{}, nil }, Name("create_item"))
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, none) error { return nil }, Name("chat"))
	a.AddRoute("/raw", []string{"GET"}, http.NotFoundHandler(), Name("raw"))
	a.Mount("/static", http.NotFoundHandler())
	r := NewRouter(Prefix("/v1"))
	get(r, "/ping", func(context.Context, none) (none, error) { return none{}, nil }, Name("ping"))
	a.IncludeRouter(r)
	return a
}

func TestDebugRouteTableGolden(t *testing.T) {
	a := debugRoutesApp()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	golden(t, "routes.golden.txt", a.debugRouteTable())
}

func TestDebugRouteTableIncludesDocsRoutes(t *testing.T) {
	t.Parallel()
	a := New(Debug(true))
	get(a, "/x", func(context.Context, none) (none, error) { return none{}, nil })
	table := a.debugRouteTable()
	for _, want := range []string{"/openapi.json", "/docs", "/redoc", "/x"} {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}
}

// logCapture installs a slog handler for the test. The tests that use it do not run
// in parallel because the default logger is global.
type logCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *logCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func captureLogs(t *testing.T) *logCapture {
	t.Helper()
	c := &logCapture{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(c, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return c
}

func TestStartupLogsRoutesInDebugMode(t *testing.T) {
	logs := captureLogs(t)
	a := debugRoutesApp()
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	out := logs.buf.String()
	for _, want := range []string{"debug mode", "never in production", "/items/{item_id}", "create_item"} {
		if !strings.Contains(out, want) {
			t.Errorf("startup log lacks %q:\n%s", want, out)
		}
	}
}

func TestStartupDoesNotLogRoutesWithoutDebug(t *testing.T) {
	logs := captureLogs(t)
	a := New()
	get(a, "/items", func(context.Context, none) (none, error) { return none{}, nil })
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	if out := logs.buf.String(); strings.Contains(out, "/items") || strings.Contains(out, "debug mode") {
		t.Errorf("routes logged without debug:\n%s", out)
	}
}

func brokenApp(opts ...AppOption) *App {
	a := New(opts...)
	// Two routes whose input names a path parameter that the path does not have.
	get(a, "/items/{item_id}", func(context.Context, struct {
		ItemID int `path:"id"`
	}) (none, error) {
		return none{}, nil
	}, Name("read_item"))
	get(a, "/users/{user_id}", func(context.Context, struct {
		UserID int `path:"uid"`
	}) (none, error) {
		return none{}, nil
	}, Name("read_user"))
	return a
}

func TestDebugBuildFailurePageGolden(t *testing.T) {
	logs := captureLogs(t)
	a := brokenApp(Debug(true))
	if a.Build() == nil {
		t.Fatal("the app should not build")
	}
	text := do(a, "GET", "/items/1")
	html := do(a, "GET", "/items/1", "Accept", "text/html,application/xhtml+xml")
	if text.Code != 500 || html.Code != 500 {
		t.Fatalf("status %d, %d", text.Code, html.Code)
	}
	if ct := text.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("text content type %q", ct)
	}
	if ct := html.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("html content type %q", ct)
	}
	golden(t, "build_failure.golden.txt", body(text))
	golden(t, "build_failure.golden.html", body(html))
	if !strings.Contains(logs.buf.String(), "failed to build") {
		t.Errorf("the failure is not logged:\n%s", logs.buf.String())
	}
}

func TestBuildFailureWithoutDebugStaysPlain(t *testing.T) {
	logs := captureLogs(t)
	a := brokenApp()
	rec := do(a, "GET", "/items/1", "Accept", "text/html")
	if rec.Code != 500 || body(rec) != "Internal Server Error" {
		t.Errorf("got %d %q: the definition errors must not reach the client", rec.Code, body(rec))
	}
	if !strings.Contains(logs.buf.String(), "failed to build") {
		t.Error("the failure is not logged")
	}
}
