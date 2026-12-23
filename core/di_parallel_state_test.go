package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// P2-28 (1): siblings that run in parallel write to Request.State at the same time.
// With the map it was, that is "fatal error: concurrent map writes", which nothing
// recovers; the state is guarded now (run under -race).
func TestParallelSiblingsWriteRequestState(t *testing.T) {
	t.Parallel()
	lg := &pzLog{}
	a := New(ParallelDependencies(true))
	write := func(name string) func(context.Context, struct{ R *Request }) error {
		return func(_ context.Context, in struct{ R *Request }) error {
			for i := range 200 {
				in.R.State().Set(fmt.Sprintf("%s-%d", name, i), i)
				_, _ = in.R.State().Get("a-0")
			}
			return nil
		}
	}
	pzProv[pzA](a, "a", lg, write("a"))
	pzProv[pzB](a, "b", lg, write("b"))
	pzProv[pzC](a, "c", lg, write("c"))
	var seen atomic.Int32
	Get(a, "/x", func(_ context.Context, in struct {
		A pzA `depends:""`
		B pzB `depends:""`
		C pzC `depends:""`
		R *Request
	}) (string, error) {
		seen.Store(int32(in.R.State().Len()))
		return "ok", nil
	}, Name("x"))
	for range 20 {
		rec, _ := plDo(a, "GET", "/x", "")
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		if got := seen.Load(); got != 600 {
			t.Fatalf("the handler sees %d values, want 600", got)
		}
	}
}

//go:noinline
func pzExplodeInBranch(v any) { panic(v) }

// P2-28 (2): the report of the 500 shows the stack of the goroutine of the branch
// that panicked, not the place where the request goroutine raised it again.
func TestParallelBranchPanicStackIsReported(t *testing.T) {
	t.Parallel()
	build := func(opts ...AppOption) *App {
		lg := &pzLog{}
		a := New(append([]AppOption{ParallelDependencies(true)}, opts...)...)
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		pzProv[pzB](a, "b", lg, func(context.Context, pzNo) error { pzExplodeInBranch("b exploded"); return nil })
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		return a
	}
	t.Run("reporter", func(t *testing.T) {
		t.Parallel()
		rec, c, _ := pzServe(build(), "/x")
		if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
			t.Fatalf("= %d %q", rec.Code, rec.Body)
		}
		if len(c.errs) != 1 {
			t.Fatalf("reported %v", c.errs)
		}
		var pe *srverr.PanicError
		if !errors.As(c.errs[0], &pe) {
			t.Fatalf("reported %T, want a *srverr.PanicError", c.errs[0])
		}
		if pe.Value != "b exploded" {
			t.Errorf("Value = %v", pe.Value)
		}
		if !strings.Contains(string(pe.Stack), "pzExplodeInBranch") {
			t.Errorf("the stack lacks the frame of the panic:\n%s", pe.Stack)
		}
	})
	t.Run("debug page", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		build(Debug(true)).ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
		text := rec.Body.String()
		if rec.Code != 500 || !strings.HasPrefix(text, "panic: b exploded\n\n") {
			t.Fatalf("= %d %.80q", rec.Code, text)
		}
		lines := strings.Split(text, "\n")
		if len(lines) < 3 || !strings.Contains(lines[2], "pzExplodeInBranch") {
			t.Errorf("the first frame is not the panic site: %q", lines[2:min(len(lines), 6)])
		}
	})
}

// A parallel branch's panic is still the panic that a sequential one would be, whatever
// the stack travels in: an error value is handled by the exception handler for its type
// (and a catch-all one sees the value itself), http.ErrAbortHandler is not wrapped, and
// a cleanup is given the error.
func TestParallelPanicValuesKeepTheirMeaning(t *testing.T) {
	t.Parallel()
	build := func(v any) *App {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		pzProv[pzB](a, "b", lg, func(context.Context, pzNo) error { panic(v) })
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		return a
	}
	t.Run("typed handler", func(t *testing.T) {
		t.Parallel()
		a := build(&unicornError{Name: "yolo"})
		ExceptionHandler(a, func(ctx context.Context, r *Request, err *unicornError) (responses.Responder, error) {
			return responses.NewPlainTextResponse(418, "unicorn "+err.Name), nil
		})
		rec, _, _ := pzServe(a, "/x")
		if rec.Code != 418 || rec.Body.String() != "unicorn yolo" {
			t.Fatalf("= %d %q", rec.Code, rec.Body)
		}
	})
	t.Run("catch-all handler gets the value", func(t *testing.T) {
		t.Parallel()
		a := build(&unicornError{Name: "yolo"})
		var got error
		ExceptionHandler(a, func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
			got = err
			return responses.NewPlainTextResponse(418, "caught"), nil
		})
		rec, _, _ := pzServe(a, "/x")
		var ue *unicornError
		if rec.Code != 418 || !errors.As(got, &ue) || got != error(ue) {
			t.Fatalf("= %d %q, handler got %T", rec.Code, rec.Body, got)
		}
	})
	t.Run("abort", func(t *testing.T) {
		t.Parallel()
		a := build(http.ErrAbortHandler)
		var recovered any
		func() {
			defer func() { recovered = recover() }()
			a.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
		}()
		if recovered != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", recovered)
		}
	})
}
