package core

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// Expectations come from starlette/middleware/errors.py (ServerErrorMiddleware:
// debug_response, generate_html, generate_plain_text, TEMPLATE, FRAME_TEMPLATE).

//go:noinline
func explode(v any) { panic(v) }

//go:noinline
func explodeNil() {
	m := nilMap()
	m["x"] = 1
}

//go:noinline
func nilMap() map[string]int { return nil }

func debugApp(h func(context.Context, none) (none, error)) *App {
	a := New(Debug(true))
	get(a, "/boom", h)
	return a
}

func TestDebugPageStructure(t *testing.T) {
	t.Parallel()
	a := debugApp(func(context.Context, none) (none, error) {
		explode(errors.New("oops <b>"))
		return none{}, nil
	})
	rec := do(a, "GET", "/boom", "Accept", "text/html")
	if rec.Code != 500 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	page := body(rec)
	for _, want := range []string{
		"<html>", "<style type='text/css'>", ".traceback-container {", "<h1>500 Server Error</h1>",
		"<h2>*errors.errorString: oops &lt;b&gt;</h2>",
		`<div class="traceback-container">`, `<p class="traceback-title">Traceback</p>`,
		`<p class="frame-title">File <span class="frame-filename">`,
		`class="collapse-btn"`, `function collapse(element)`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, "oops <b>") {
		t.Error("the error text is not escaped")
	}
	// The first frame is the one that panicked, expanded; the rest are collapsed.
	first := strings.Index(page, `<div id="`)
	if first < 0 || !strings.Contains(page[:first+400], "explode") {
		t.Errorf("the first frame is not the panic site: %.600s", page[first:])
	}
	if strings.Contains(page[first:strings.Index(page[first:], "</div>")+first], "collapsed") {
		t.Error("the first frame must not be collapsed")
	}
	if !strings.Contains(page, `source-code collapsed`) {
		t.Error("the outer frames are collapsed")
	}
	// The source around the frame is shown, the panicking line highlighted.
	if !strings.Contains(page, `<p class="center-line">`) || !strings.Contains(page, "panic(v)") {
		t.Error("no source context")
	}
}

func TestDebugPlainText(t *testing.T) {
	t.Parallel()
	a := debugApp(func(context.Context, none) (none, error) {
		explode(errors.New("oops"))
		return none{}, nil
	})
	for _, accept := range []string{"", "application/json", "*/*"} {
		rec := do(a, "GET", "/boom", "Accept", accept)
		if rec.Code != 500 || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("Accept %q: got %d %q", accept, rec.Code, rec.Header().Get("Content-Type"))
		}
		text := body(rec)
		if !strings.HasPrefix(text, "*errors.errorString: oops\n\n") {
			t.Errorf("Accept %q: text starts %.60q", accept, text)
		}
		// Innermost frame first, without the panic machinery or the layers' recovery.
		lines := strings.Split(text, "\n")
		if len(lines) < 4 || !strings.Contains(lines[2], "explode") || strings.Contains(text, "handleServerError") ||
			strings.Contains(text, "runtime/debug.Stack") || strings.Contains(text, "handleRaised") {
			t.Errorf("Accept %q: frames start %q", accept, lines[2:min(len(lines), 6)])
		}
		if !strings.Contains(text, "app_stack_debug_test.go:") {
			t.Errorf("no file and line in %q", text)
		}
	}
}

func TestDebugPageForRuntimeErrorAndNonError(t *testing.T) {
	t.Parallel()
	a := debugApp(func(context.Context, none) (none, error) { explodeNil(); return none{}, nil })
	rec := do(a, "GET", "/boom")
	text := body(rec)
	if !strings.Contains(text, "runtime.boundsError") && !strings.Contains(text, "assignment to entry in nil map") {
		t.Errorf("headline: %.100q", text)
	}
	if lines := strings.Split(text, "\n"); !strings.Contains(lines[2], "explodeNil") {
		t.Errorf("the runtime helpers are not trimmed: %q", lines[2])
	}

	b := debugApp(func(context.Context, none) (none, error) { explode("a string"); return none{}, nil })
	if text := body(do(b, "GET", "/boom")); !strings.HasPrefix(text, "panic: a string\n") {
		t.Errorf("non-error headline: %.60q", text)
	}
}

func TestDebugModeIgnoresHandlersAndStillReports(t *testing.T) {
	t.Parallel()
	a := debugApp(func(context.Context, none) (none, error) { return none{}, errors.New("plain error") })
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != 500 || !strings.HasPrefix(body(rec), "*errors.errorString: plain error") || len(c.errs) != 1 {
		t.Errorf("got %d %.80q, reported %v", rec.Code, body(rec), c.errs)
	}
}

func TestParseStackTrimsToThePanicSite(t *testing.T) {
	t.Parallel()
	stack := []byte(`goroutine 7 [running]:
runtime/debug.Stack()
	/go/src/runtime/debug/stack.go:26 +0x64
github.com/shibuiwilliam/fastapi-go/internal/srverr.NewPanicError(...)
	/x/srverr.go:44
github.com/shibuiwilliam/fastapi-go/core.handleServerError(...)
	/x/app_stack.go:10 +0x1
panic({0x1, 0x2})
	/go/src/runtime/panic.go:860 +0x12c
github.com/shibuiwilliam/fastapi-go/core.(*App).handleRaised(...)
	/x/app_stack.go:20 +0x2
panic({0x1, 0x2})
	/go/src/runtime/panic.go:860 +0x12c
runtime.panicmem(...)
	/go/src/runtime/panic.go:810
runtime.sigpanic()
	/go/src/runtime/signal_unix.go:900 +0x3
main.handler(...)
	/app/main.go:12 +0x9
net/http.HandlerFunc.ServeHTTP(...)
	/go/src/net/http/server.go:2220 +0x1
created by net/http.(*Server).Serve in goroutine 1
	/go/src/net/http/server.go:3000 +0x2
`)
	frames := parseStack(stack)
	if len(frames) != 2 || frames[0].fn != "main.handler" || frames[0].file != "/app/main.go" || frames[0].line != 12 ||
		frames[1].fn != "net/http.HandlerFunc.ServeHTTP" {
		t.Errorf("frames = %+v", frames)
	}
	if got := parseStack([]byte("garbage")); len(got) != 0 {
		t.Errorf("garbage gave %+v", got)
	}
}

func TestFuncName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"main.f()":                           "main.f",
		"pkg.(*T).M(0x1, {0x2, 0x3})":        "pkg.(*T).M",
		"pkg.F[...](...)":                    "pkg.F[...]",
		"pkg.(*T).M.func1({0x1?, 0x2?}, {})": "pkg.(*T).M.func1",
		"plain":                              "plain",
		"unbalanced)":                        "unbalanced)",
		"":                                   "",
	} {
		if got := funcName(in); got != want {
			t.Errorf("funcName(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzParseStack(f *testing.F) {
	f.Add([]byte("goroutine 1 [running]:\nmain.f()\n\t/a/b.go:3 +0x1\n"))
	f.Add([]byte("\t\n...\ncreated by x\n\tfoo:bar"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, fr := range parseStack(b) {
			_ = frameHTML(fr, true)
		}
	})
}
