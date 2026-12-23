package settings

import (
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// topGetter finds the value of a field of the settings struct in the Init
// values and the sources.
func (fl *filler) topGetter() getter {
	return func(i int, f *schema.Field, sf reflect.StructField) (any, string, bool) {
		p := &fl.plan[i]
		names := p.names
		display := p.upper
		if p.derived {
			display = fl.cfg.prefix + p.upper
			names = []string{display}
		} else if len(names) > 0 {
			display = names[0]
		}
		for _, k := range p.initKeys {
			if v, ok := fl.cfg.init[k]; ok {
				return v, display, true
			}
		}
		if fl.cfg.nested != "" && isComposite(f.Type) {
			if node, ok := fl.nestedTree(names); ok {
				return node, display, true
			}
		}
		for _, s := range fl.srcs {
			for _, n := range names {
				if v, ok := s.get(n); ok && (v != "" || !fl.cfg.ignoreEmpty) {
					return v, n, true
				}
			}
		}
		return nil, display, false
	}
}

// isComposite reports whether t is a struct or map, behind pointers and Opt.
func isComposite(t *schema.Type) bool {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	return t.Kind == schema.KindStruct || t.Kind == schema.KindMap
}

// nestedTree assembles the value of a struct or map field from the variables
// NAME (JSON) and NAME<delimiter>MEMBER..., merging the sources from the lowest
// priority to the highest; within a source the delimiter variables override the
// JSON. It returns a map, or the text of NAME when that is not a JSON object (so
// that fill reports it). The member names are lower-cased unless the config is
// case sensitive.
func (fl *filler) nestedTree(names []string) (any, bool) {
	var tree map[string]any
	var text any
	cs := fl.cfg.caseSensitive
	delim := fl.cfg.nested
	if !cs {
		delim = strings.ToLower(delim)
	}
	for si := len(fl.srcs) - 1; si >= 0; si-- {
		s := fl.srcs[si]
		for ni := len(names) - 1; ni >= 0; ni-- {
			n := names[ni]
			if v, ok := s.get(n); ok && (v != "" || !fl.cfg.ignoreEmpty) {
				if m, isMap := parseObject(v); isMap {
					if tree == nil {
						tree = map[string]any{}
					}
					text = nil
					mergeInto(tree, m, cs)
				} else {
					text, tree = v, nil
				}
			}
			prefix := n + fl.cfg.nested
			for _, k := range s.sortedKeys() {
				if len(k) <= len(prefix) {
					continue
				}
				if cs && k[:len(prefix)] != prefix || !cs && !strings.EqualFold(k[:len(prefix)], prefix) {
					continue
				}
				rest := k[len(prefix):]
				if !cs {
					rest = strings.ToLower(rest)
				}
				if tree == nil {
					tree, text = map[string]any{}, nil
				}
				setPath(tree, strings.Split(rest, delim), s.raw[k])
			}
		}
	}
	if tree != nil {
		return tree, true
	}
	if text != nil {
		return text, true
	}
	return nil, false
}

// parseObject decodes the text of a variable when it is a JSON object.
func parseObject(v string) (map[string]any, bool) {
	doc, err := jsonx.Parse([]byte(v))
	if err != nil {
		return nil, false
	}
	m, ok := doc.(map[string]any)
	return m, ok
}

// mergeInto copies src into dst, merging nested objects. Keys are lower-cased
// unless the config is case sensitive.
func mergeInto(dst, src map[string]any, cs bool) {
	for k, v := range src {
		if !cs {
			k = strings.ToLower(k)
		}
		if sm, ok := v.(map[string]any); ok {
			dm, ok := dst[k].(map[string]any)
			if !ok {
				dm = map[string]any{}
				dst[k] = dm
			}
			mergeInto(dm, sm, cs)
			continue
		}
		dst[k] = v
	}
}

// setPath stores v at the path inside tree, replacing a non-object on the way.
func setPath(tree map[string]any, path []string, v string) {
	for len(path) > 1 {
		next, ok := tree[path[0]].(map[string]any)
		if !ok {
			next = map[string]any{}
			tree[path[0]] = next
		}
		tree, path = next, path[1:]
	}
	if path[0] != "" {
		tree[path[0]] = v
	}
}

// nestedGetter finds the members of a struct inside a decoded object. Member
// names are the snake_case names of the Go fields (or the env tag names),
// compared without regard to case unless the config is case sensitive.
func nestedGetter(m map[string]any, cs bool) getter {
	keys := m
	if !cs {
		keys = make(map[string]any, len(m))
		for k, v := range m {
			keys[strings.ToLower(k)] = v
		}
	}
	return func(_ int, _ *schema.Field, sf reflect.StructField) (any, string, bool) {
		p := fieldPlan(sf)
		for _, k := range p.nestedKeys {
			if !cs {
				k = strings.ToLower(k)
			}
			if v, ok := keys[k]; ok {
				return v, p.nestedKeys[0], true
			}
		}
		return nil, p.nestedKeys[0], false
	}
}
