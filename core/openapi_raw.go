package core

import (
	"maps"
	"slices"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// The raw tree of the OpenAPI generator. FastAPI builds the document as Python
// dicts in a particular insertion order and then validates it with the OpenAPI
// model; the generator does the same with ordered maps and hands the tree to
// openapi.DocumentFromMap (see the documentation of package openapi). The values of the
// tree are *openapi.Map[any] (a dict), []any (a list), *jsonx.Object (a JSON Schema
// that the schema generator produced) and scalars.

// rawMap is an ordered dict of the raw tree.
type rawMap = openapi.Map[any]

func newRaw() *rawMap { return openapi.NewMap[any](4) }

// rawOf converts a value given by the application (an OpenAPIExtra, the Content or
// Extra of a ResponseSpec, ...) to a fresh raw value, so that the tree never shares
// structure with the configuration. A Go map has no order: its keys are taken in sorted
// order. Ordered values (*openapi.Map[any], *jsonx.Object) keep their order, which is
// how an application gets a particular key order into the document.
func rawOf(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := openapi.NewMap[any](len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			m.Set(k, rawOf(x[k]))
		}
		return m
	case map[string]string:
		m := openapi.NewMap[any](len(x))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			m.Set(k, x[k])
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rawOf(e)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out
	case *openapi.Map[any]:
		if x == nil {
			return nil
		}
		m := openapi.NewMap[any](x.Len())
		for k, e := range x.All() {
			m.Set(k, rawOf(e))
		}
		return m
	case *jsonx.Object:
		if x == nil {
			return nil
		}
		m := openapi.NewMap[any](x.Len())
		for k, e := range x.All() {
			m.Set(k, rawOf(e))
		}
		return m
	}
	return v
}

// asRawMap returns v as a dict of the tree: a *rawMap, or a JSON Schema object (which
// is converted; the caller stores the result back).
func asRawMap(v any) (*rawMap, bool) {
	switch x := v.(type) {
	case *rawMap:
		return x, x != nil
	case *jsonx.Object:
		if x == nil {
			return nil, false
		}
		m, _ := rawOf(x).(*rawMap)
		return m, true
	}
	return nil, false
}

// deepUpdate is FastAPI's deep_dict_update(main, update): a key that holds a dict on
// both sides is merged recursively, a key that holds a list on both sides is
// concatenated, anything else is replaced. A new key goes to the end; a replaced key
// keeps its position. update is copied.
func deepUpdate(main *rawMap, update *rawMap) {
	for k, uv := range update.All() {
		mv, ok := main.Get(k)
		if ok {
			if md, isDict := asRawMap(mv); isDict {
				if ud, uIsDict := asRawMap(uv); uIsDict {
					deepUpdate(md, ud)
					main.Set(k, md)
					continue
				}
			}
			if ml, isList := mv.([]any); isList {
				if ul, uIsList := uv.([]any); uIsList {
					main.Set(k, slices.Concat(ml, rawOf(ul).([]any)))
					continue
				}
			}
		}
		main.Set(k, rawOf(uv))
	}
}
