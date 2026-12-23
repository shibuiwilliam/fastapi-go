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
		kind:   routeRaw,
		path:   r.cfg.group.prefix + path,
		router: r,
		raw:    &rawRoute{handler: h},
	}
	for _, o := range opts {
		if o != nil {
			o.applyRoute(&e.cfg)
		}
	}
	if bad := unsupportedRawOptions(e.cfg); len(bad) > 0 {
		panic(fmt.Sprintf("fastapi: AddRoute(%s): the options %s are not accepted (only Name, IncludeInSchema and MaxBodySize are)",
			e.path, strings.Join(bad, ", ")))
	}
	e.methods, e.errs = normalizeMethods(methods, e.errs)
	// Starlette's Route answers HEAD wherever it answers GET; API routes do not
	// (decision D-011).
	if slices.Contains(e.methods, http.MethodGet) && !slices.Contains(e.methods, http.MethodHead) {
		e.methods = append(e.methods, http.MethodHead)
	}
	e.common = combineCommon(r.cfg.common, e.cfg.common)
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

// unsupportedRawOptions names the options set in c that a raw route does not
// accept: everything but Name, IncludeInSchema and MaxBodySize.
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
