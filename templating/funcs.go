package templating

import (
	"errors"
	"fmt"
	"html/template"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// urlForer is what url_for needs from a request: *fastapi.Request,
// *fastapi.WebSocket and every fastapi.HTTPConnection implement it.
type urlForer interface {
	URLFor(name string, params map[string]string) (fastapi.URL, error)
}

// urlFor is the url_for template function (Starlette: the url_for global).
//
// Jinja2 passes the render context to a pass_context function implicitly;
// html/template functions cannot see the data, so the first argument is the
// request or the whole context:
//
//	{{ url_for $ "read_item" "id" .id }}            {{/* $ is the context map */}}
//	{{ url_for .request "static" "path" "/a.css" }}
//
// Limitation: "$" is the data of the template being executed, so inside a
// template that was called with other data ({{ template "link" .item }}, or a
// {{ block }} invoked with a different dot) it is that data, not the page's
// context. Either pass the whole context ({{ template "link" . }} and use
// .item inside), or give the data a "request" entry and call
// {{ url_for .request ... }} (a *fastapi.Request, or any value with a URLFor
// method). Inside {{ range }} and {{ with }}, "$" is still the root, and
// "$.request" is the request.
//
// name is the route name and the remaining arguments are path parameter
// name/value pairs; values are formatted with fmt.Sprint. The result is a
// fastapi.URL (absolute, like Request.url_for), so {{ (url_for ...).Path }} gives
// the path only.
func urlFor(from any, name string, kv ...any) (fastapi.URL, error) {
	conn, err := connOf(from)
	if err != nil {
		return fastapi.URL{}, err
	}
	if len(kv)%2 != 0 {
		return fastapi.URL{}, fmt.Errorf("url_for %q: odd number of path parameter arguments (want name/value pairs)", name)
	}
	var params map[string]string
	if len(kv) > 0 {
		params = make(map[string]string, len(kv)/2)
	}
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return fastapi.URL{}, fmt.Errorf("url_for %q: path parameter name %v must be a string, not %T", name, kv[i], kv[i])
		}
		params[k] = fmt.Sprint(kv[i+1])
	}
	return conn.URLFor(name, params)
}

// connOf finds the request in the first argument of url_for: the request
// itself, or a context map with a "request" entry (Starlette: context["request"]).
func connOf(from any) (urlForer, error) {
	if c, ok := from.(urlForer); ok && c != nil {
		return c, nil
	}
	if m, ok := from.(map[string]any); ok {
		if c, ok := m["request"].(urlForer); ok && c != nil {
			return c, nil
		}
	}
	return nil, errors.New(`url_for: no request in the template context (pass $ or .request as the first argument)`)
}

// builtinFuncs are the functions installed in every template; Funcs may
// override them (Starlette: env.globals.setdefault("url_for", ...)).
func builtinFuncs() template.FuncMap {
	return template.FuncMap{"url_for": urlFor}
}
