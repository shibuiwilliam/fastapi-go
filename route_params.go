package fastapi

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// Route-level checks of the input struct. The analysis of the struct itself
// (params.go) depends only on its type; what depends on the route is checked
// here, once the route's final path is known (the include prefixes may carry path
// parameters), and reported by Build together with every other definition error.

// checkParams returns the dependant of e's input type and the definition errors
// that concern this route: the analysis errors of the struct, and the
// route-dependent rules. fullPath is the path as it enters the routing table and
// pattern its compiled form.
//
// FastAPI finds a path parameter by the name of the endpoint parameter, so a
// name that is not in the path simply is not a path parameter, and the one thing
// it asserts is the converse: a parameter whose name is in the path must be a
// Path ("Cannot use `Query` for path param 'item_id'"). Go declares path
// parameters with a tag, so both directions are checked: a path tag that names no
// placeholder, and a non-path field named like a placeholder.
func (e *routeEntry) checkParams(mode resolveMode, fullPath string, pattern *routing.Pattern) (*dependant, []error) {
	if e.inType == nil {
		return nil, nil // a raw http.Handler route has no input struct
	}
	d, err := dependantOf(e.inType)
	if err != nil {
		var errs []error
		for _, sub := range flatten(nil, err) {
			errs = append(errs, fmt.Errorf("fastapi: %s: %w", e.label(), sub))
		}
		return nil, errs
	}
	var errs []error
	fail := func(desc, format string, args ...any) {
		errs = append(errs, fmt.Errorf("fastapi: %s: %s: %s", e.label(), desc, fmt.Sprintf(format, args...)))
	}

	switch e.kind {
	case routeWebSocket:
		// A WebSocket handshake has no body (FastAPI: APIWebSocketRoute solves the
		// dependencies with no body), and the Request is only injected for HTTP.
		for _, p := range d.body {
			fail(p.desc, "a WebSocket route cannot read a request body (%s parameter): the handshake has none", p.source)
		}
		for _, in := range d.injects {
			if in.kind == reflectx.InjectRequest {
				fail(injectDesc(d, in), "*fastapi.Request is only injected into HTTP routes; use fastapi.HTTPConnection (or the *WebSocket argument) in a WebSocket route")
			}
		}
	default:
		for _, in := range d.injects {
			if in.kind == reflectx.InjectWebSocket {
				fail(injectDesc(d, in), "*fastapi.WebSocket is only injected into WebSocket routes; use *fastapi.Request or fastapi.HTTPConnection in an HTTP route")
			}
		}
	}

	if mode != resolveDoc && pattern != nil {
		names := pattern.ParamNames()
		for _, p := range d.flat().path {
			if !slices.Contains(names, p.alias) {
				fail(p.desc, "the route path %q has no {%s} placeholder (%s)",
					fullPath, p.alias, describePlaceholders(names))
			}
		}
		for _, p := range d.nonPathParams() {
			if n := reflectx.SnakeCase(p.goName); slices.Contains(names, n) {
				fail(p.desc, "Cannot use %s for path parameter %q: the field is named like the {%s} placeholder of %q; declare it with a path tag (FastAPI asserts \"Cannot use `%s` for path param\")",
					p.source, n, n, fullPath, capitalize(p.source.String()))
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return d, nil
}

// injectDesc names an injected field in messages.
func injectDesc(d *dependant, in injection) string {
	return fmt.Sprintf("%s.%s", typeLabel(d.typ), in.goName)
}

// nonPathParams returns the top-level parameters that are not path parameters
// (the ones FastAPI would reject for a name that is in the path).
func (d *dependant) nonPathParams() (out []*param) {
	for _, list := range [][]*param{d.query, d.header, d.cookie, d.body} {
		out = append(out, list...)
	}
	return out
}

func describePlaceholders(names []string) string {
	if len(names) == 0 {
		return "it has no path parameters"
	}
	return "its placeholders: " + strings.Join(names, ", ")
}

// paramWarnings returns one message for each operation of routes that is a GET or
// HEAD with a request body: FastAPI allows it, but HTTP gives a GET body no
// meaning and many clients, proxies and caches drop it.
func paramWarnings(routes []*resolvedRoute) (msgs []string) {
	for _, rr := range routes {
		if rr == nil || rr.dep == nil || rr.entry.kind != routeAPI {
			continue
		}
		body := rr.dep.flat().body
		if len(body) == 0 {
			continue
		}
		for _, m := range rr.entry.methods {
			if m != "GET" && m != "HEAD" {
				continue
			}
			kind := "a request body"
			if bodyMediaOf(body) != bodyJSON {
				kind = "a request body (a form)"
			}
			msgs = append(msgs, fmt.Sprintf("%s %s: the input declares %s (%s); FastAPI allows it, but a %s body has no defined meaning and many clients and proxies drop it",
				m, rr.path, kind, body[0].desc, m))
		}
	}
	return msgs
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
