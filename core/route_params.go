package core

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// Route-level checks of the input struct. The analysis of the struct itself
// (internal/params/params.go) depends only on its type; what depends on the route is checked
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
func (e *routeEntry) checkParams(mode resolveMode, fullPath string, pattern *routing.Pattern) (*params.Dependant, []error) {
	if e.inType == nil {
		return nil, nil // a raw http.Handler route has no input struct
	}
	d, err := params.DependantOf(e.inType)
	if err != nil {
		var errs []error
		for _, sub := range params.FlattenErrors(nil, err) {
			errs = append(errs, &inputTypeError{typ: e.inType, msg: sub, route: e.label()})
		}
		return nil, errs
	}
	if err := d.ArgFieldsError(); err != nil {
		// The arg tag is for GraphQL and gRPC inputs (the extension bridge); a route
		// never sets such a field. The same for every route using the type.
		var errs []error
		for _, sub := range params.FlattenErrors(nil, err) {
			errs = append(errs, &inputTypeError{typ: e.inType, msg: sub, route: e.label()})
		}
		return nil, errs
	}
	if err := d.Prepare(); err != nil {
		// Mistakes the binder finds in the types (a pattern that does not compile,
		// a default that does not validate): the same for every route using the type.
		var errs []error
		for _, sub := range params.FlattenErrors(nil, err) {
			errs = append(errs, &inputTypeError{typ: e.inType, msg: sub, route: e.label()})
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
		for _, p := range d.Body {
			fail(p.Desc, "a WebSocket route cannot read a request body (%s parameter): the handshake has none", p.Source)
		}
		for _, in := range d.Injects {
			if in.Kind == reflectx.InjectRequest {
				fail(injectDesc(d, in), "*fastapi.Request is only injected into HTTP routes; use fastapi.HTTPConnection (or the *WebSocket argument) in a WebSocket route")
			}
		}
	default:
		for _, in := range d.Injects {
			if in.Kind == reflectx.InjectWebSocket {
				fail(injectDesc(d, in), "*fastapi.WebSocket is only injected into WebSocket routes; use *fastapi.Request or fastapi.HTTPConnection in an HTTP route")
			}
		}
	}

	if mode != resolveDoc && pattern != nil {
		names := pattern.ParamNames()
		for _, p := range d.Flat().Path {
			if !slices.Contains(names, p.Alias) {
				fail(p.Desc, "the route path %q has no {%s} placeholder (%s)",
					fullPath, p.Alias, describePlaceholders(names))
			}
		}
		// FastAPI asserts that a parameter named like a placeholder is a Path.
		// A header or cookie lives in its own namespace, and a Go field name
		// means nothing, so only the external name of a query, form, file or
		// body parameter counts.
		for _, p := range d.NonPathParams() {
			if slices.Contains(names, p.Alias) {
				fail(p.Desc, "Cannot use %s for path parameter %q: its name is also the {%s} placeholder of %q; declare it with a path tag (FastAPI asserts \"Cannot use `%s` for path param\")",
					p.Source, p.Alias, p.Alias, fullPath, capitalize(p.Source.String()))
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return d, nil
}

// injectDesc names an injected field in messages.
func injectDesc(d *params.Dependant, in params.Injection) string {
	return fmt.Sprintf("%s.%s", params.TypeLabel(d.Typ), in.GoName)
}

func describePlaceholders(names []string) string {
	if len(names) == 0 {
		return "it has no path parameters"
	}
	return "its placeholders: " + strings.Join(names, ", ")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// inputTypeError is a definition error of an input type: it is the same for every
// route that uses the type, so mergeTypeErrors reports it once.
type inputTypeError struct {
	typ   reflect.Type
	msg   error
	route string // the label of the route that met it
}

func (e *inputTypeError) Error() string { return fmt.Sprintf("fastapi: %s: %v", e.route, e.msg) }
func (e *inputTypeError) Unwrap() error { return e.msg }

// mergeTypeErrors reports each (input type, message) once, however many routes
// use the type: the first one stays where it was, and when several routes met it
// the message names them. Other errors pass through in order.
func mergeTypeErrors(errs []error) []error {
	type group struct {
		first  int
		routes []string
	}
	groups := map[string]*group{}
	key := func(e *inputTypeError) string { return e.typ.String() + "\x00" + e.msg.Error() }
	for i, err := range errs {
		var te *inputTypeError
		if !errors.As(err, &te) || te != err {
			continue
		}
		g := groups[key(te)]
		if g == nil {
			g = &group{first: i}
			groups[key(te)] = g
		}
		g.routes = append(g.routes, te.route)
	}
	out := make([]error, 0, len(errs))
	for i, err := range errs {
		te, ok := err.(*inputTypeError)
		if !ok {
			out = append(out, err)
			continue
		}
		g := groups[key(te)]
		if g.first != i {
			continue
		}
		if len(g.routes) == 1 {
			out = append(out, err)
			continue
		}
		shown := g.routes
		more := ""
		if len(shown) > 5 {
			more = fmt.Sprintf(" and %d more", len(shown)-5)
			shown = shown[:5]
		}
		out = append(out, fmt.Errorf("fastapi: %v\n  input type %s is used by %d routes: %s%s",
			te.msg, reflectx.TypeString(te.typ), len(g.routes), strings.Join(shown, ", "), more))
	}
	return out
}
