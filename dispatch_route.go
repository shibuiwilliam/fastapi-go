package fastapi

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// rawRoute is the payload of a routeRaw entry: a plain http.Handler registered
// with AddRoute (Starlette: Route with an ASGI endpoint).
type rawRoute struct {
	handler http.Handler
}

// newRawEntry builds the entry of AddRoute. As with API routes only the misuse
// that is visible locally panics (a nil handler, an option a raw route does not
// accept); the rest (a bad path or method) is recorded and reported by Build.
func newRawEntry(r *APIRouter, path string, methods []string, h http.Handler, opts []RouteOption) *routeEntry {
	e := &routeEntry{
		kind: routeRaw,
		// Starlette's add_route does not use the prefix of the FastAPI router, and a
		// raw route does not inherit the router's other settings either: the prefix
		// that applies is the one of the includes above the router (see resolveAs).
		path:   path,
		router: r,
		raw:    &rawRoute{handler: h},
	}
	for _, o := range opts {
		if o != nil {
			o.applyRoute(&e.cfg)
		}
	}
	if bad := unsupportedRawOptions(e.cfg); len(bad) > 0 {
		panic(fmt.Sprintf("fastapi: AddRoute(%s): the options %s are not accepted (only Name and IncludeInSchema are)",
			e.path, strings.Join(bad, ", ")))
	}
	if e.cfg.common.maxBodySize != nil {
		e.errs = append(e.errs, fmt.Errorf("fastapi: AddRoute(%s): MaxBodySize on AddRoute is not supported yet (P5-02)", e.path))
	}
	switch {
	case len(methods) > 0:
		e.methods, e.errs = normalizeMethods(methods, e.errs)
	case methods == nil && isHandlerFunc(h):
		// Starlette: a function endpoint defaults to GET.
		e.methods = []string{http.MethodGet}
	}
	// No methods (a nil slice with a handler that is not a function, or an empty
	// slice) means every method, as for a Starlette endpoint that is an ASGI app
	// or has methods=[].
	//
	// Starlette's Route answers HEAD wherever it answers GET; API routes do not
	// (decision D-011).
	if slices.Contains(e.methods, http.MethodGet) && !slices.Contains(e.methods, http.MethodHead) {
		e.methods = append(e.methods, http.MethodHead)
	}
	e.common = e.cfg.common
	if strings.HasPrefix(e.path, "/") {
		if p, err := routing.Compile(e.path); err != nil {
			e.errs = append(e.errs, fmt.Errorf("fastapi: %s: invalid path %q: %v", e.label(), e.path, err))
		} else {
			e.pattern = p
		}
	}
	e.name = e.cfg.name
	if e.name == "" {
		e.name = rawHandlerName(h)
	}
	return e
}

// isHandlerFunc reports whether h is an http.HandlerFunc, the counterpart of a
// Starlette function endpoint.
func isHandlerFunc(h http.Handler) bool {
	_, ok := h.(http.HandlerFunc)
	return ok
}

// unsupportedRawOptions names the options set in c that a raw route does not
// accept: everything but Name and IncludeInSchema (MaxBodySize is a Build error,
// see newRawEntry).
func unsupportedRawOptions(c routeConfig) []string {
	c.common.includeInSchema = nil
	c.common.maxBodySize = nil
	bad := unsupportedWebSocketOptions(c)
	if len(c.common.dependencies) > 0 {
		bad = append(bad, "Dependencies")
	}
	return bad
}

// rawHandlerName is Starlette's get_name(endpoint): the function name, or the
// class name of the handler, unchanged. It is empty for a closure.
func rawHandlerName(h http.Handler) string {
	if f, ok := h.(http.HandlerFunc); ok {
		if info, err := reflectx.FuncOf(f); err == nil && !info.Closure {
			return info.Name
		}
		return ""
	}
	t := reflect.TypeOf(h)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return ""
	}
	return t.Name()
}
