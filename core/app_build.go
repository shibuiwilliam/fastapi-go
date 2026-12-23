package core

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// builtApp is the immutable result of one Build.
type builtApp struct {
	// handler is the assembled middleware stack; nil when err is set.
	handler http.Handler
	// err is the aggregated definition error (a *BuildError).
	err error
	// formLimits are the app-level form limits installed in every request.
	formLimits conninfo.FormLimits
	// logged is set once the error has been logged by ServeHTTP.
	logged atomic.Bool
}

// Build compiles the app and reports every definition error at once (missing
// providers, dependency cycles, scope violations, path/tag mismatches) as one
// *BuildError, so errors.Is and errors.As see each of them. It is idempotent and
// safe to call concurrently: the first call compiles and every call, concurrent
// or later, returns the same result.
//
// The first request, Startup and fastapitest.New call Build themselves. A build
// check or middleware factory must not call Build (or ServeHTTP): such a call
// returns a *BuildError that says so, instead of deadlocking.
func (a *App) Build() error {
	b := a.built.Load()
	if b == nil {
		b = a.build()
	}
	return b.err
}

// build compiles the app once. Concurrent callers wait for the one compiling.
// The checks and the middleware factories run without a.mu held, so they may
// call AddMiddleware (which panics, the app being frozen) or addBuildCheck
// (which takes effect on the next build).
func (a *App) build() *builtApp {
	if !a.buildMu.TryLock() {
		if a.buildOwner.Load() == goroutineID() {
			return &builtApp{err: joinBuildErrors([]error{errors.New("fastapi: Build or ServeHTTP called from a build check or a middleware factory while the app is being built")})}
		}
		a.buildMu.Lock()
	}
	defer a.buildMu.Unlock()
	if b := a.built.Load(); b != nil {
		return b
	}
	a.buildOwner.Store(goroutineID())
	defer a.buildOwner.Store(0)

	a.mu.Lock()
	a.frozen = true
	middlewares := slices.Clone(a.middlewares)
	checks := slices.Clone(a.checks)
	gen := a.checkGen
	a.mu.Unlock()

	b := a.compile(middlewares, checks)

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.checkGen == gen {
		// A check registered while compiling would be missing from b, so only
		// then is the result not kept and the next call compiles again.
		a.built.Store(b)
	}
	return b
}

// goroutineID returns the id of the calling goroutine. It is only used to
// detect a build that re-enters itself, on the contended path.
func goroutineID() uint64 {
	var buf [32]byte
	s := bytes.TrimPrefix(buf[:runtime.Stack(buf[:], false)], []byte("goroutine "))
	id, _ := strconv.ParseUint(string(s[:bytes.IndexByte(s, ' ')]), 10, 64)
	return id
}

// addBuildCheck registers a definition check that Build runs (in registration
// order, after the app's own configuration checks). Every failing check
// contributes its errors to the Build error; a check that panics contributes the
// panic as an error and does not stop the others. It is how the later parts of
// the framework (routes, dependency graph, OpenAPI) report definition errors.
//
// A check registered after Build makes the next Build compile again.
func (a *App) addBuildCheck(fn func() error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checks = append(a.checks, fn)
	a.checkGen++
	a.built.Store(nil)
}

// invalidate discards the result of the last Build, so that the next Build or
// request compiles again. Registrations after Build that change what is
// compiled (a late route or provider, P2-04 and later) call it; requests in
// flight keep using the build they started with. It does not unfreeze
// AddMiddleware.
func (a *App) invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkGen++
	a.built.Store(nil)
}

// compile runs the checks and assembles the stack. It does not hold a.mu.
func (a *App) compile(middlewares []Middleware, checks []func() error) (b *builtApp) {
	b = &builtApp{formLimits: a.cfg.formLimits()}
	defer func() {
		if v := recover(); v != nil {
			b.handler = nil
			b.err = joinBuildErrors([]error{fmt.Errorf("fastapi: build panicked: %v\n%s", v, debug.Stack())})
		}
	}()
	errs := a.cfg.validate()
	for _, check := range checks {
		errs = append(errs, runCheck(check)...)
	}
	if len(errs) > 0 {
		b.err = joinBuildErrors(errs)
		return b
	}
	h, err := a.assemble(middlewares)
	if err != nil {
		b.err = joinBuildErrors([]error{err})
		return b
	}
	b.handler = h
	return b
}

// runCheck runs one check, turning a panic into an error and flattening a
// joined error into its parts.
func runCheck(check func() error) (errs []error) {
	defer func() {
		if v := recover(); v != nil {
			errs = append(errs, fmt.Errorf("fastapi: build check panicked: %v\n%s", v, debug.Stack()))
		}
	}()
	return flatten(nil, check())
}

func flatten(dst []error, err error) []error {
	switch e := err.(type) {
	case nil:
		return dst
	case interface{ Unwrap() []error }:
		// errors.Join and BuildError: keep the parts individually.
		for _, sub := range e.Unwrap() {
			dst = flatten(dst, sub)
		}
		return dst
	}
	return append(dst, err)
}

// joinBuildErrors aggregates definition errors into a *BuildError, flattening
// nested BuildErrors and errors.Join results and dropping nil errors. It returns
// nil for no errors. It is the single place that decides the shape of the Build
// error.
func joinBuildErrors(errs []error) error {
	var flat []error
	for _, err := range errs {
		flat = flatten(flat, err)
	}
	if len(flat) == 0 {
		return nil
	}
	return &exceptions.BuildError{Errs: flat}
}

// validate checks the configuration given to New and returns every problem.
func (c *appConfig) validate() (errs []error) {
	if c.openAPIURL != "" {
		// FastAPI asserts these two in FastAPI.__init__.
		if c.title == "" {
			errs = append(errs, errors.New("fastapi: A title must be provided for OpenAPI, e.g.: 'My API'"))
		}
		if c.version == "" {
			errs = append(errs, errors.New("fastapi: A version must be provided for OpenAPI, e.g.: '2.1.0'"))
		}
	}
	// Starlette's Route asserts that a routed path starts with "/".
	p := c.docsPaths()
	for _, u := range []struct{ option, value string }{
		{"OpenAPIURL", p.openapi},
		{"DocsURL", p.docs},
		{"RedocURL", p.redoc},
		{"SwaggerUIOAuth2RedirectURL", p.oauth2Redirect},
	} {
		if u.value != "" && !strings.HasPrefix(u.value, "/") {
			errs = append(errs, fmt.Errorf("fastapi: %s(%q) must start with \"/\"", u.option, u.value))
		}
	}
	cm := c.common
	if cm.maxBodySize != nil && *cm.maxBodySize < 0 {
		errs = append(errs, errors.New("fastapi: MaxBodySize must not be negative"))
	}
	if cm.maxFormFields != nil && *cm.maxFormFields < 0 {
		errs = append(errs, errors.New("fastapi: MaxFormFields must not be negative"))
	}
	if cm.maxFormFiles != nil && *cm.maxFormFiles < 0 {
		errs = append(errs, errors.New("fastapi: MaxFormFiles must not be negative"))
	}
	if cm.maxFormPartSize != nil && *cm.maxFormPartSize < 0 {
		errs = append(errs, errors.New("fastapi: MaxFormPartSize must not be negative"))
	}
	return errs
}

// docsPaths are the paths of the routes that FastAPI.setup adds for the
// OpenAPI document and the docs pages; "" means the route does not exist.
type docsPaths struct {
	openapi        string
	docs           string
	oauth2Redirect string
	redoc          string
}

// docsPaths applies FastAPI.setup's rules: everything needs openapi_url; the
// OAuth2 redirect page needs the Swagger UI page.
func (c *appConfig) docsPaths() (p docsPaths) {
	if c.openAPIURL == "" {
		return p
	}
	p.openapi = c.openAPIURL
	if c.docsURL != "" {
		p.docs = c.docsURL
		p.oauth2Redirect = c.swaggerUIOAuth2RedirectURL
	}
	if c.redocURL != "" {
		p.redoc = c.redocURL
	}
	return p
}

// formLimits converts the app-level form limit options. A limit that was not
// given stays unset (the Starlette default); a limit given as 0 is recorded as
// an explicit 0, which for MaxFormFiles means that no file is accepted. There is
// no "unlimited": use a large value.
func (c *appConfig) formLimits() (l conninfo.FormLimits) {
	if c.common.maxFormFiles != nil {
		l = l.WithFiles(*c.common.maxFormFiles)
	}
	if c.common.maxFormFields != nil {
		l = l.WithFields(*c.common.maxFormFields)
	}
	if c.common.maxFormPartSize != nil {
		l = l.WithPartSize(int(min(*c.common.maxFormPartSize, math.MaxInt)))
	}
	return l
}

// serveBuildFailure answers a request on an app whose Build failed: the error
// goes to the srverr.Reporter of the request if there is one (otherwise it is
// logged, once per build) and the client gets a plain 500. A server that wants
// to refuse to start (uvicorn.Run, fastapitest.New) calls Build first and never
// gets here.
func (a *App) serveBuildFailure(w http.ResponseWriter, r *http.Request, b *builtApp) {
	if !srverr.Report(r.Context(), b.err) && b.logged.CompareAndSwap(false, true) {
		slog.ErrorContext(r.Context(), "fastapi: the app failed to build and cannot serve requests", "error", b.err)
	}
	_ = responses.NewPlainTextResponse(http.StatusInternalServerError, "Internal Server Error").WriteResponse(w, r)
}
