package dispatch

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// URL generation (Starlette: url_path_for, URLPath, request.url_for).
//
// A name is looked up in the router in registration order. A route matches when
// its name is the given one and the parameters are exactly its path parameters.
// A mount with a name N serves "N" (given the parameter "path": the rest of the
// path) and "N:child" (the child is looked up in the mounted handler, if it has a
// ReverseFunc: an *App does); a mount without a name passes every name through. A host does the same
// and also puts the host, built from its pattern, into the result.

// errNoMatch is what the reversal of one item returns when the item does not have
// the name: the router goes on with the next one.
var errNoMatch = errors.New("fastapi: no match")

func isNoMatch(err error) bool {
	var nm *routing.NoMatchFound
	return errors.Is(err, errNoMatch) || errors.As(err, &nm)
}

// NoMatch is NoMatchFound(name, path_params): the error of a name that matches
// nothing. The parameter names are sorted, as a map has no order.
func NoMatch(name string, params map[string]any) error {
	return &routing.NoMatchFound{Name: name, Params: slices.Sorted(maps.Keys(params))}
}

// URLPathFor is Router.url_path_for: the first item that has the name wins. It is
// the ReverseFunc of a mount whose handler is a router of this package.
func (d *Dispatcher) URLPathFor(name string, params map[string]any) (datastructures.URLPath, error) {
	for i := range d.items {
		p, err := d.items[i].reverse(name, params)
		switch {
		case err == nil:
			return p, nil
		case isNoMatch(err):
		default:
			return datastructures.URLPath{}, err
		}
	}
	return datastructures.URLPath{}, NoMatch(name, params)
}

// reverse is the url_path_for of one item (Route, WebSocketRoute, Mount, Host). It
// returns errNoMatch, or the error of the child, when the item does not have the
// name; any other error is a rejected parameter value.
func (it *Item) reverse(name string, params map[string]any) (datastructures.URLPath, error) {
	switch it.Kind {
	case KindRoute, KindWebSocket:
		if it.Name == "" || name != it.Name {
			return datastructures.URLPath{}, errNoMatch
		}
		path, err := it.Pattern.URLPath(params)
		if err != nil {
			if errors.Is(err, routing.ErrParamsMismatch) {
				return datastructures.URLPath{}, errNoMatch
			}
			return datastructures.URLPath{}, err
		}
		if it.Kind == KindWebSocket {
			return datastructures.NewURLPath(path, "websocket", ""), nil
		}
		return datastructures.NewURLPath(path, "http", ""), nil
	case KindMount:
		return it.reverseMount(name, params)
	case KindHost:
		return it.reverseHost(name, params)
	}
	return datastructures.URLPath{}, errNoMatch
}

// reverseMount is Mount.url_path_for.
func (it *Item) reverseMount(name string, params map[string]any) (datastructures.URLPath, error) {
	if it.Name != "" && name == it.Name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<mount_name>".
			p := maps.Clone(params)
			p["path"] = strings.TrimLeft(paramText(v), "/")
			path, remaining, err := it.Pattern.Replace(p)
			if err != nil {
				return datastructures.URLPath{}, err
			}
			if len(remaining) == 0 {
				return datastructures.NewURLPath(path, "", ""), nil
			}
		}
		return datastructures.URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.Name, name)
	if !ok {
		return datastructures.URLPath{}, errNoMatch
	}
	pathKwarg, hasPath := params["path"]
	p := maps.Clone(params)
	p["path"] = ""
	prefix, remaining, err := it.Pattern.Replace(p)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	if hasPath {
		remaining["path"] = pathKwarg
	}
	if it.Child == nil {
		return datastructures.URLPath{}, errNoMatch
	}
	url, err := it.Child(remainingName, remaining)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	// The host of the child is dropped, as Starlette does.
	return datastructures.NewURLPath(strings.TrimRight(prefix, "/")+url.Path, url.Protocol, ""), nil
}

// reverseHost is Host.url_path_for.
func (it *Item) reverseHost(name string, params map[string]any) (datastructures.URLPath, error) {
	if it.Name != "" && name == it.Name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<host_name>".
			p := maps.Clone(params)
			delete(p, "path")
			host, remaining, err := it.Pattern.Replace(p)
			if err != nil {
				return datastructures.URLPath{}, err
			}
			if len(remaining) == 0 {
				return datastructures.NewURLPath(paramText(v), "", host), nil
			}
		}
		return datastructures.URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.Name, name)
	if !ok {
		return datastructures.URLPath{}, errNoMatch
	}
	host, remaining, err := it.Pattern.Replace(params)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	if it.Child == nil {
		return datastructures.URLPath{}, errNoMatch
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	url, err := it.Child(remainingName, remaining)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	return datastructures.NewURLPath(url.Path, url.Protocol, host), nil
}

// childName is the name below a mount or host called mountName: the whole name when
// the mount has none, the part after "<mountName>:" otherwise.
func childName(mountName, name string) (string, bool) {
	if mountName == "" {
		return name, true
	}
	if rest, ok := strings.CutPrefix(name, mountName+":"); ok {
		return rest, true
	}
	return "", false
}

// paramText is the string of a parameter value that was not given as a string.
func paramText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
