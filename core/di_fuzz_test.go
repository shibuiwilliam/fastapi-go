package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
)

// FuzzSolver sends arbitrary requests through a diamond of dependencies in which every
// provider is, by the fuzzer's choice, the real one, one that returns an error, one
// that returns an HTTPException or one that panics (through Override, so the graph is
// compiled again for each combination). Whatever happens the app must answer, a
// failure that is a server error must be reported and nothing else may be, and the
// cache must hold: no provider runs more often than the uses allow.

type (
	fzA int
	fzB string
	fzC int
	fzD string
)

type fzE struct {
	N int `query:"e" default:"0"`
}

var fzEMode atomic.Int32

func (e *fzE) Resolve(context.Context) error {
	switch fzEMode.Load() {
	case 1:
		return errors.New("e failed")
	case 2:
		return exceptions.NewHTTPException(http.StatusTeapot, "e teapot")
	case 3:
		panic("e panics")
	}
	return nil
}

// fzRuns counts the runs of the providers; held counts the providers that returned a
// teardown and no error, whose cleanups the solver must hold.
type fzRuns struct{ a, b, c, d, held atomic.Int32 }

var fzMu sync.Mutex // the fuzz function is serial; this protects the shared app against -parallel

func fzBehave(mode int, name string) error {
	switch mode {
	case 1:
		return errors.New(name + " failed")
	case 2:
		return exceptions.NewHTTPException(http.StatusTeapot, name+" teapot")
	case 3:
		panic(name + " panics")
	}
	return nil
}

func FuzzSolver(f *testing.F) {
	f.Add(uint16(0), "/x?a=1&b=x&e=1", "h", "s", `{"n":1,"label":"l"}`)
	f.Add(uint16(0), "/x", "", "", "")
	f.Add(uint16(0b01_00_00_00_00), "/x?a=1", "h", "", "")
	f.Add(uint16(0b10_00_00_00_00), "/x?a=x", "h", "", "{")
	f.Add(uint16(0b11_00_00_00_00), "/x?a=1&b=1", "h", "c", `{"n":"x"}`)
	f.Add(uint16(0b00_00_00_01_10), "/x?a=1", "", "", "")
	f.Add(uint16(0b00_00_11_00_00), "/x?a=1&e=2", "h", "", "")
	f.Add(uint16(0b00_10_00_00_00), "/x?a=1", "h", "", "")
	var runs fzRuns
	a := New()
	ProvideWithCleanup(a, func(_ context.Context, in struct {
		Q int `query:"a" default:"0"`
	}) (fzA, di.Cleanup, error) {
		runs.a.Add(1)
		runs.held.Add(1)
		return fzA(in.Q), func(context.Context, error) error { return nil }, nil
	})
	Provide(a, func(_ context.Context, in struct {
		A fzA    `depends:""`
		Q string `query:"b" default:"b"`
	}) (fzB, error) {
		runs.b.Add(1)
		return fzB(in.Q), nil
	})
	Provide(a, func(_ context.Context, in struct {
		A fzA `depends:""`
		B fzB `depends:"nocache"`
	}) (fzC, error) {
		runs.c.Add(1)
		return fzC(int(in.A) + len(in.B)), nil
	})
	Provide(a, func(_ context.Context, in struct {
		C fzC    `depends:""`
		B fzB    `depends:""`
		H string `header:"x-d" default:"d"`
	}) (fzD, error) {
		runs.d.Add(1)
		return fzD(in.H), nil
	})
	Post(a, "/x", func(_ context.Context, in struct {
		D    fzD     `depends:""`
		C    fzC     `depends:""`
		E    *fzE    `depends:""`
		A    fzA     `depends:"nocache"`
		S    *string `cookie:"s"`
		Body *pgBody `body:""`
	}) (any, error) {
		return map[string]any{"d": string(in.D), "c": int(in.C), "a": int(in.A), "e": in.E.N}, nil
	}, Name("x"))
	if err := a.Build(); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, modes uint16, target, header, cookie, body string) {
		if !strings.HasPrefix(target, "/") || strings.ContainsAny(target, " \r\n\x00#") {
			t.Skip()
		}
		req, err := http.NewRequest("POST", "http://testserver"+target, strings.NewReader(body))
		if err != nil {
			t.Skip()
		}
		if header != "" && !strings.ContainsAny(header, "\r\n\x00") {
			req.Header.Set("X-D", header)
		}
		if cookie != "" && !strings.ContainsAny(cookie, "\r\n\x00;,= ") {
			req.Header.Set("Cookie", "s="+cookie)
		}
		req.Header.Set("Content-Type", "application/json")

		fzMu.Lock()
		defer fzMu.Unlock()
		defer a.ClearOverrides()
		runs.a.Store(0)
		runs.b.Store(0)
		runs.c.Store(0)
		runs.d.Store(0)
		runs.held.Store(0)
		fzEMode.Store(int32(modes >> 8 & 3))
		defer fzEMode.Store(0)
		m := func(i int) int { return int(modes >> (2 * i) & 3) }
		if mode := m(0); mode != 0 {
			Override[fzA](a, func(_ context.Context, in struct {
				Q int `query:"a" default:"0"`
			}) (fzA, error) {
				runs.a.Add(1)
				return fzA(in.Q), fzBehave(mode, "a")
			})
		}
		if mode := m(1); mode != 0 {
			Override[fzB](a, func(_ context.Context, in struct {
				A fzA `depends:""`
			}) (fzB, error) {
				runs.b.Add(1)
				return "ov", fzBehave(mode, "b")
			})
		}
		if mode := m(2); mode != 0 {
			Override[fzC](a, func(_ context.Context, in struct {
				B fzB `depends:""`
			}) (fzC, error) {
				runs.c.Add(1)
				return 1, fzBehave(mode, "c")
			})
		}
		if mode := m(3); mode != 0 {
			Override[fzD](a, func(context.Context, struct{}) (fzD, error) {
				runs.d.Add(1)
				return "ov", fzBehave(mode, "d")
			})
		}

		c := &collector{}
		rec := serveWithReporter(a, c, req)
		switch rec.Code {
		case 200, 307, 400, 404, 405, 418, 422, 500:
		default:
			t.Fatalf("%q %q: status %d, body %q", target, body, rec.Code, rec.Body)
		}
		if (rec.Code == 500) != (len(c.errs) > 0) {
			t.Fatalf("status %d but %d errors reported: %v", rec.Code, len(c.errs), c.errs)
		}
		if rec.Code == 200 && !json.Valid(rec.Body.Bytes()) {
			t.Fatalf("invalid JSON %q", rec.Body)
		}
		// A is used by B and C (one cache key) and once more without the cache; B is used
		// by C without the cache and by D with it.
		if runs.a.Load() > 2 || runs.b.Load() > 2 || runs.c.Load() > 1 || runs.d.Load() > 1 {
			t.Fatalf("runs a=%d b=%d c=%d d=%d", runs.a.Load(), runs.b.Load(), runs.c.Load(), runs.d.Load())
		}
		if rec.Code == 200 && (runs.a.Load() == 0 || runs.d.Load() != 1) {
			t.Fatalf("a successful request ran a=%d d=%d", runs.a.Load(), runs.d.Load())
		}

		// The cleanups of the providers that completed are held whatever stopped the
		// request, a panic included.
		runs.held.Store(0)
		p := slPlanOf(a)
		iv := &injectValues{}
		func() {
			defer func() { _ = recover() }()
			hr := httptest.NewRequest("POST", "http://testserver"+target, strings.NewReader(body))
			hr.Header = req.Header.Clone()
			_, _ = p.solve(hr.Context(), p.graphFor(), NewRequest(hr), iv)
		}()
		if int(runs.held.Load()) != len(iv.cleanups) {
			t.Fatalf("%d providers returned a teardown, %d held", runs.held.Load(), len(iv.cleanups))
		}
	})
}

// slPlanOf returns the plan of the only API route of an app that was built.
func slPlanOf(a *App) *routePlan {
	var p *routePlan
	for _, it := range a.dispatch.Load().Items() {
		if rp, ok := it.Handler.(*routePlan); ok {
			p = rp
		}
	}
	return p
}
