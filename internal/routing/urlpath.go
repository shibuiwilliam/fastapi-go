package routing

import (
	"errors"
	"fmt"
	"strings"
)

// ErrParamsMismatch is returned by [Pattern.URLPath] when the given
// parameters are not exactly the parameters of the pattern. A router treats it
// like Starlette treats NoMatchFound inside a route and tries the next route.
var ErrParamsMismatch = errors.New("routing: path parameters do not match the pattern")

// ParamError reports a parameter value its convertor rejected in
// [Pattern.Replace] (the AssertionError / ValueError of Convertor.to_string).
// Unlike [ErrParamsMismatch] it is a real error that a router must not swallow.
type ParamError struct {
	Param string
	Err   error
}

func (e *ParamError) Error() string {
	return fmt.Sprintf("invalid value for path parameter %q: %s", e.Param, e.Err)
}

func (e *ParamError) Unwrap() error { return e.Err }

// NoMatchFound is starlette.routing.NoMatchFound, the error of a failed
// url_path_for. Params lists the names of the parameters that were given, in
// the order the caller wants them reported.
type NoMatchFound struct {
	Name   string
	Params []string
}

func (e *NoMatchFound) Error() string {
	return fmt.Sprintf("No route exists for name %q and params %q.", e.Name, strings.Join(e.Params, ", "))
}

// URLPath builds the URL path of a route (Route.url_path_for without the name
// check): params must hold exactly the parameters of the pattern, each value
// is validated and formatted by its convertor, and the result is passed through
// [NormalizeURLPath]. A wrong set of parameters gives [ErrParamsMismatch]; a
// value the convertor rejects gives a [*ParamError].
func (p *Pattern) URLPath(params map[string]any) (string, error) {
	if len(params) != len(p.names) {
		return "", ErrParamsMismatch
	}
	for _, n := range p.names {
		if _, ok := params[n]; !ok {
			return "", ErrParamsMismatch
		}
	}
	path, _, err := p.Replace(params)
	if err != nil {
		return "", err
	}
	return NormalizeURLPath(path), nil
}

// Replace is replace_params: it substitutes the parameters present in params
// into the pattern's format and returns the result together with the entries
// of params that did not belong to the pattern. A parameter that is missing
// from params stays in the output as "{name}" (Mount.url_path_for relies on
// that). params is not modified; remaining is nil when nothing is left.
func (p *Pattern) Replace(params map[string]any) (path string, remaining map[string]any, err error) {
	var sb strings.Builder
	used := 0
	for i, name := range p.names {
		sb.WriteString(p.lits[i])
		v, ok := params[name]
		if !ok {
			sb.WriteString("{" + name + "}")
			continue
		}
		s, cerr := p.convs[i].ToString(v)
		if cerr != nil {
			return "", nil, &ParamError{Param: name, Err: cerr}
		}
		sb.WriteString(s)
		used++
	}
	sb.WriteString(p.lits[len(p.names)])
	if used < len(params) {
		remaining = make(map[string]any, len(params)-used)
		for k, v := range params {
			if _, ok := p.Convertor(k); !ok {
				remaining[k] = v
			}
		}
	}
	return sb.String(), remaining, nil
}

// NormalizeURLPath is what datastructures.URLPath does to its path: a
// backslash becomes "%5C", and a leading "//", which would be parsed as an
// authority, becomes "/%2F".
func NormalizeURLPath(path string) string {
	if strings.IndexByte(path, '\\') >= 0 {
		path = strings.ReplaceAll(path, `\`, "%5C")
	}
	if strings.HasPrefix(path, "//") {
		path = "/%2F" + path[2:]
	}
	return path
}

// RoutePath is starlette._utils.get_route_path: the path with rootPath
// removed, where it is a prefix that ends at a segment boundary. Otherwise the
// path is returned unchanged.
func RoutePath(path, rootPath string) string {
	if rootPath == "" || !strings.HasPrefix(path, rootPath) {
		return path
	}
	if path == rootPath {
		return ""
	}
	if path[len(rootPath)] == '/' {
		return path[len(rootPath):]
	}
	return path
}

// MountSplit is the arithmetic of Mount.matches: given the route path that
// matched a mount pattern and the value of its "path" parameter, it returns
// the matched prefix (what is appended to root_path) and the remaining path
// ("/" + path) the child sees.
func MountSplit(routePath, pathParam string) (matched, remaining string) {
	// A route path that matched a mount pattern ends with "/" + pathParam: slice it
	// instead of building the string, which would allocate on every request.
	if n := len(pathParam) + 1; len(routePath) >= n && routePath[len(routePath)-n] == '/' && routePath[len(routePath)-n+1:] == pathParam {
		return routePath[:len(routePath)-n], routePath[len(routePath)-n:]
	}
	remaining = "/" + pathParam
	return routePath[:len(routePath)-len(remaining)], remaining
}
