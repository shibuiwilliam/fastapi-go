package schema

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// This file is the bookkeeping of $defs: the names of the definitions and how
// collisions are resolved (pydantic: get_defs_ref, _DefinitionsRemapping), the
// garbage collection and reference counting used by generate(), and the final key
// sort (GenerateJsonSchema.sort).
//
// A definition is first filed under a provisional name that is unique for the
// (type, mode) pair, the last of its candidates. Only when every type has been
// generated can the real name be chosen: "Item" is fine unless another schema
// wants the same name, which depends on all the other definitions. The "$ref"
// values written meanwhile contain the provisional names and are rewritten once.

// defRef returns {"$ref": ...} for the definition of t in the mode, building the
// definition (with body) the first time. A definition that is being built (a
// recursive type) is already known by its name.
func (g *SchemaGenerator) defRef(t *Type, mode Mode, body func(*Type, Mode) (*Object, error)) (*Object, error) {
	key := coreKey{t, mode}
	name, ok := g.core[key]
	if !ok {
		name = g.newDefName(t, mode)
		g.core[key] = name
		// A named struct ends the walk a recursion check cares about: what is inside it
		// may refer to the types around it, because it does so by reference.
		outer := g.busy
		g.busy = map[coreKey]bool{}
		b, err := body(t, mode)
		g.busy = outer
		if err != nil {
			delete(g.core, key)
			return nil, err
		}
		g.defs[name] = b
		g.order = append(g.order, name)
	}
	return objOf("$ref", g.refOf(name)), nil
}

func (g *SchemaGenerator) refOf(name string) string {
	return strings.ReplaceAll(g.cfg.refTemplate, "{model}", name)
}

// newDefName is get_defs_ref: it records the candidates of the definition and returns
// the last, which no other definition shares.
func (g *SchemaGenerator) newDefName(t *Type, mode Mode) string {
	modeTitle := "Input"
	if mode == ModeSerialization {
		modeTitle = "Output"
	}
	n := g.cfg.namer
	short := normalizeDefName(n.ShortName(t))
	qual := normalizeDefName(n.QualifiedName(t))
	idx, ok := g.occ[t]
	if !ok {
		g.occN[qual]++
		idx = g.occN[qual]
		g.occ[t] = idx
	}
	cands := []string{
		short,
		short + "-" + modeTitle,
		qual,
		qual + "-" + modeTitle,
		qual + "__" + strconv.Itoa(idx),
		qual + "-" + modeTitle + "__" + strconv.Itoa(idx),
	}
	name := cands[5]
	g.prio[name] = cands
	g.byRef[g.refOf(name)] = name
	return name
}

// remapping is _DefinitionsRemapping: the chosen name of every definition and the
// rewrite of "$ref" values.
type remapping struct {
	defs map[string]string
	refs map[string]string
}

// buildRemapping is _DefinitionsRemapping.from_prioritized_choices for the
// definitions in names: every definition takes its first candidate that no
// definition with a different schema also wants. Renaming one definition changes
// the schemas that refer to it, so the choice is repeated until it is stable.
func (g *SchemaGenerator) buildRemapping(names []string) (*remapping, error) {
	copied := make(map[string]*Object, len(names))
	for _, n := range names {
		copied[n] = cloneValue(g.defs[n]).(*Object)
	}
	// the JSON ref of every candidate
	toRef := map[string]string{}
	for _, cands := range g.prio {
		for _, c := range cands {
			toRef[c] = g.refOf(c)
		}
	}
	prev := map[string]bool{}
	for _, n := range names {
		prev[n] = true
	}
	for iter := 0; iter < 100; iter++ {
		// the distinct schemas that want each candidate
		wanted := map[string]map[string]bool{}
		for _, n := range names {
			k := canonKey(copied[n])
			for _, c := range g.prio[n] {
				if wanted[c] == nil {
					wanted[c] = map[string]bool{}
				}
				wanted[c][k] = true
			}
		}
		rm := &remapping{defs: map[string]string{}, refs: map[string]string{}}
		for _, n := range names {
			cands := g.prio[n]
			pick := -1
			for i, c := range cands {
				if len(wanted[c]) == 1 || g.cfg.mut.simpleNames {
					pick = i
					break
				}
			}
			if pick < 0 {
				return nil, fmt.Errorf("schema: no unique name for the definition %q (candidates %v)", n, cands)
			}
			rm.defs[n] = cands[pick]
			for _, c := range cands[pick:] {
				rm.refs[toRef[c]] = toRef[cands[pick]]
			}
		}
		cur := map[string]bool{}
		for _, n := range names {
			remapRefs(copied[n], rm.refs)
			cur[rm.defs[n]] = true
		}
		if sameSet(cur, prev) {
			return rm, nil
		}
		prev = cur
	}
	return nil, fmt.Errorf("schema: failed to simplify the JSON Schema definitions")
}

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// remapRefs rewrites the references in v in place: the "$ref" values and, as pydantic's
// remap_json_schema does, every string that is a reference (the values of a
// discriminator's mapping).
func remapRefs(v any, refs map[string]string) {
	switch x := v.(type) {
	case *Object:
		for k, e := range x.All() {
			switch y := e.(type) {
			case string:
				if to, ok := refs[y]; ok {
					x.Set(k, to)
				}
			default:
				remapRefs(e, refs)
			}
		}
	case []any:
		for i, e := range x {
			if y, ok := e.(string); ok {
				if to, ok := refs[y]; ok {
					x[i] = to
				}
				continue
			}
			remapRefs(e, refs)
		}
	}
}

// definitionsObject is the "$defs" object of the definitions in names under their
// final names; two definitions that ended up with the same name are the same schema.
func (g *SchemaGenerator) definitionsObject(names []string, rm *remapping) *Object {
	o := newObj()
	for _, n := range names {
		body := g.defs[n]
		remapRefs(body, rm.refs)
		o.Set(rm.defs[n], body)
	}
	return o
}

// refCounts is get_json_ref_counts: how often each reference occurs in the schema and
// in the definitions it reaches. A definition is entered once.
func (g *SchemaGenerator) refCounts(root *Object) map[string]int {
	counts := map[string]int{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case *Object:
			if ref, ok := getString(x, "$ref"); ok {
				seen := counts[ref] > 0
				counts[ref]++
				if seen {
					return
				}
				if body := g.defs[g.byRef[ref]]; body != nil {
					walk(body)
				}
			}
			for k, e := range x.All() {
				if _, isList := e.([]any); k == "examples" && isList {
					continue
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(root)
	return counts
}

// reachable is _garbage_collect_definitions: the definitions root refers to,
// directly or through other definitions, in the order they were built.
func (g *SchemaGenerator) reachable(root *Object) []string {
	keep := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case *Object:
			for k, e := range x.All() {
				if _, isList := e.([]any); k == "examples" && isList {
					continue
				}
				if r, isStr := e.(string); k == "$ref" && isStr {
					if name, ok := g.byRef[r]; ok && !keep[name] {
						keep[name] = true
						if body := g.defs[name]; body != nil {
							walk(body)
						}
					}
					continue
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(root)
	var out []string
	for _, n := range g.order {
		if keep[n] {
			out = append(out, n)
		}
	}
	return out
}

// cloneValue copies the Objects and lists of a schema.
func cloneValue(v any) any {
	switch x := v.(type) {
	case *Object:
		if x == nil {
			return v
		}
		o := newObj()
		for k, e := range x.All() {
			o.Set(k, cloneValue(e))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	}
	return v
}

// shallowCopy is dict.copy.
func shallowCopy(o *Object) *Object {
	c := newObj()
	for k, v := range o.All() {
		c.Set(k, v)
	}
	return c
}

// canonKey is a string that is equal for two schemas that are equal as JSON
// (an object's members in any order; the numbers 1 and 1.0 are equal, as in
// Python), pydantic's _make_json_hashable.
func canonKey(v any) string {
	var b strings.Builder
	writeCanon(&b, v)
	return b.String()
}

func writeCanon(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case string:
		b.WriteString(strconv.Quote(x))
	case int:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int8:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int16:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int32:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case uint:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint8:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint16:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint32:
		b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint64:
		b.WriteString(strconv.FormatUint(x, 10))
	case *big.Int:
		b.WriteString(x.String())
	case float32:
		writeCanonFloat(b, float64(x))
	case float64:
		writeCanonFloat(b, x)
	case *Object:
		keys := make([]string, 0, x.Len())
		for k := range x.Keys() {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(k))
			b.WriteByte(':')
			e, _ := x.Get(k)
			writeCanon(b, e)
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, e)
		}
		b.WriteByte(']')
	default:
		fmt.Fprintf(b, "%v", x)
	}
}

func writeCanonFloat(b *strings.Builder, f float64) {
	if f == math.Trunc(f) && math.Abs(f) < 1e18 {
		b.WriteString(strconv.FormatInt(int64(f), 10))
		return
	}
	b.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
}

// sortSchema is GenerateJsonSchema.sort / _sort_recursive: the keys of every object
// in ascending order, except the members of an object that is the value of
// "properties" or "default", which keep their order (what is below them is sorted
// again). parent is the key v is the value of. A list is sorted under the key of the
// object that holds it. The input is not modified.
func sortSchema(v any, parent string) any {
	switch x := v.(type) {
	case *Object:
		if x == nil {
			return v
		}
		keys := make([]string, 0, x.Len())
		for k := range x.Keys() {
			keys = append(keys, k)
		}
		if parent != "properties" && parent != "default" {
			sort.Strings(keys)
		}
		o := newObj()
		for _, k := range keys {
			e, _ := x.Get(k)
			o.Set(k, sortSchema(e, k))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = sortSchema(e, parent)
		}
		return out
	}
	return v
}
