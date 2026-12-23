package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
)

// FuzzCleanupModel checks the cleanup phase against a small model of FastAPI's rules: six
// sibling dependencies with yield, each in the function or the request scope (three
// routes), each cleanup returning nothing, the error it got, a new plain error or a new
// HTTPException; the handler succeeding, returning an HTTPException or a plain error or
// panicking. The model says which cleanup ran in which order with which error in flight,
// whether the response was sent before the request-scoped cleanups, and what the answer
// is (the status of the error that is left, unless the response had been sent).

type (
	cf0 string
	cf1 string
	cf2 string
	cf3 string
	cf4 string
	cf5 string
)

type (
	cfIn0 struct {
		M int `query:"m0" default:"0"`
	}
	cfIn1 struct {
		M int `query:"m1" default:"0"`
	}
	cfIn2 struct {
		M int `query:"m2" default:"0"`
	}
	cfIn3 struct {
		M int `query:"m3" default:"0"`
	}
	cfIn4 struct {
		M int `query:"m4" default:"0"`
	}
	cfIn5 struct {
		M int `query:"m5" default:"0"`
	}
)

func cfProvide[T ~string, In interface{ mode() int }](a *App, log *diLog, name string) {
	ProvideWithCleanup(a, func(_ context.Context, in In) (T, di.Cleanup, error) {
		log.add(name + ":start")
		mode := in.mode()
		return T(name), func(_ context.Context, err error) error {
			log.add(name + ":exit(" + clKind(err) + ")")
			switch mode {
			case 1:
				return err
			case 2:
				return &clBoom{name}
			case 3:
				return exceptions.NewHTTPException(http.StatusBadRequest, name)
			}
			return nil
		}, nil
	})
}

func (i cfIn0) mode() int { return i.M }
func (i cfIn1) mode() int { return i.M }
func (i cfIn2) mode() int { return i.M }
func (i cfIn3) mode() int { return i.M }
func (i cfIn4) mode() int { return i.M }
func (i cfIn5) mode() int { return i.M }

func cfDo(h int, log *diLog) (clOut, error) {
	log.add("handler")
	switch h {
	case 1:
		return nil, exceptions.NewHTTPException(http.StatusNotFound, "nf")
	case 2:
		return nil, &clBoom{"handler"}
	case 3:
		panic(&clBoom{"handler"})
	}
	return clOut{"ok": true}, nil
}

// cfScopes are the scopes of the dependencies of the three routes: true is function.
var cfScopes = [3][6]bool{
	{false, false, false, false, false, false},
	{true, true, true, true, true, true},
	{true, false, true, false, true, false},
}

func cfApp(log *diLog) *App {
	a := New()
	cfProvide[cf0, cfIn0](a, log, "d0")
	cfProvide[cf1, cfIn1](a, log, "d1")
	cfProvide[cf2, cfIn2](a, log, "d2")
	cfProvide[cf3, cfIn3](a, log, "d3")
	cfProvide[cf4, cfIn4](a, log, "d4")
	cfProvide[cf5, cfIn5](a, log, "d5")
	Get(a, "/0", func(_ context.Context, in struct {
		A cf0 `depends:""`
		B cf1 `depends:""`
		C cf2 `depends:""`
		D cf3 `depends:""`
		E cf4 `depends:""`
		F cf5 `depends:""`
		H int `query:"h" default:"0"`
	}) (clOut, error) {
		return cfDo(in.H, log)
	}, Name("r0"))
	Get(a, "/1", func(_ context.Context, in struct {
		A cf0 `depends:"scope=function"`
		B cf1 `depends:"scope=function"`
		C cf2 `depends:"scope=function"`
		D cf3 `depends:"scope=function"`
		E cf4 `depends:"scope=function"`
		F cf5 `depends:"scope=function"`
		H int `query:"h" default:"0"`
	}) (clOut, error) {
		return cfDo(in.H, log)
	}, Name("r1"))
	Get(a, "/2", func(_ context.Context, in struct {
		A cf0 `depends:"scope=function"`
		B cf1 `depends:""`
		C cf2 `depends:"scope=function"`
		D cf3 `depends:""`
		E cf4 `depends:"scope=function"`
		F cf5 `depends:""`
		H int `query:"h" default:"0"`
	}) (clOut, error) {
		return cfDo(in.H, log)
	}, Name("r2"))
	return a
}

// cfModel is the expectation: the log and the status.
func cfModel(route, handler int, modes [6]int) (log []string, status int) {
	for i := range 6 {
		log = append(log, fmt.Sprintf("d%d:start", i))
	}
	log = append(log, "handler")
	// kind of the error in flight: "" none, "H404", "H400", "Boom".
	kind := ""
	switch handler {
	case 1:
		kind = "H404"
	case 2, 3:
		kind = "Boom"
	}
	name := map[string]string{"": "None", "H404": "HTTPException", "H400": "HTTPException", "Boom": "Boom"}
	stage := func(function bool) (changed bool) {
		for i := 5; i >= 0; i-- {
			if cfScopes[route][i] != function {
				continue
			}
			log = append(log, fmt.Sprintf("d%d:exit(%s)", i, name[kind]))
			switch modes[i] {
			case 2:
				kind, changed = "Boom", true
			case 3:
				kind, changed = "H400", true
			}
		}
		return changed
	}
	sent := func() { log = append(log, "send") }
	stage(true)
	respond := handler == 0 && kind == ""
	if respond {
		sent()
		stage(false)
		return log, 200
	}
	stage(false)
	sent()
	switch kind {
	case "H404":
		status = 404
	case "H400":
		status = 400
	default:
		status = 500
	}
	return log, status
}

func FuzzCleanupModel(f *testing.F) {
	f.Add(uint8(0), uint8(0), uint32(0))
	f.Add(uint8(1), uint8(1), uint32(0))
	f.Add(uint8(2), uint8(2), uint32(0))
	f.Add(uint8(0), uint8(3), uint32(1<<4|2<<6))
	f.Add(uint8(2), uint8(0), uint32(2<<2|3<<8))
	f.Add(uint8(1), uint8(0), uint32(3<<0))
	f.Add(uint8(2), uint8(1), uint32(3<<10|2<<4))
	f.Add(uint8(0), uint8(0), uint32(3<<6))
	log := &diLog{}
	a := cfApp(log)
	f.Fuzz(func(t *testing.T, route, handler uint8, m uint32) {
		r, h := int(route%3), int(handler%4)
		var modes [6]int
		var q []string
		for i := range 6 {
			modes[i] = int(m>>(2*i)) & 3
			q = append(q, fmt.Sprintf("m%d=%d", i, modes[i]))
		}
		url := fmt.Sprintf("/%d?h=%d&%s", r, h, strings.Join(q, "&"))
		log.reset()
		rec := httptest.NewRecorder()
		a.ServeHTTP(&clSendWriter{ResponseWriter: rec, log: log}, httptest.NewRequest("GET", url, nil))
		cuWait(a)
		wantLog, wantStatus := cfModel(r, h, modes)
		if rec.Code != wantStatus {
			t.Errorf("%s: status = %d, want %d (%s)", url, rec.Code, wantStatus, rec.Body)
		}
		if got := log.all(); !slices.Equal(got, wantLog) {
			t.Errorf("%s:\n got  %v\n want %v", url, got, wantLog)
		}
	})
}
