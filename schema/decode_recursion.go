package schema

import "reflect"

// recursionLimit is how many levels of a recursive type the decoder follows
// (pydantic-core: RECURSION_GUARD_LIMIT = 255 definition references). A body nested
// deeper is a recursion_depth_exceeded error at that level, which also bounds the
// size of the error list: a recursive model nested to the parser's limit (10000)
// with an error at every level would otherwise produce O(depth^2) of locations.
const recursionLimit = 255

// addRecursion records recursion_depth_exceeded for in, or recursion_loop when the
// input refers back to itself (a tree built by a caller; parsed JSON has no
// cycles). The input of a cyclic value is left out: it could not be serialized.
func (st *decState) addRecursion(in any) {
	if isCyclic(in) {
		st.add("recursion_loop", nil)
		return
	}
	st.add("recursion_depth_exceeded", in)
}

// isCyclic reports whether the value tree contains a container that contains
// itself. It is only called on the error path.
func isCyclic(in any) bool {
	onPath := map[uintptr]bool{}
	var walk func(v any, depth int) bool
	walk = func(v any, depth int) bool {
		if depth > maxDecodeDepth {
			return true
		}
		var children func(func(any))
		var id uintptr
		switch x := v.(type) {
		case []any:
			if len(x) == 0 {
				return false
			}
			id = reflect.ValueOf(x).Pointer()
			children = func(f func(any)) {
				for _, e := range x {
					f(e)
				}
			}
		case map[string]any:
			id = reflect.ValueOf(x).Pointer()
			children = func(f func(any)) {
				for _, e := range x {
					f(e)
				}
			}
		default:
			return false
		}
		if onPath[id] {
			return true
		}
		onPath[id] = true
		found := false
		children(func(c any) {
			if !found && walk(c, depth+1) {
				found = true
			}
		})
		delete(onPath, id)
		return found
	}
	return walk(in, 0)
}

// markRecursive flags the decoders where a recursive type refers back to itself, so
// that the recursion guard counts one level per recursion step. A node is on a
// cycle when it belongs to a strongly connected component of more than one node or
// refers to itself. Among the members of a cycle the structs are flagged (a
// model is what pydantic puts in a definition); a cycle without a struct, such as
// type L []L, flags its slices, arrays and maps. Pointers and Opt are never
// flagged. The flags depend only on the graph, so concurrent calls from several
// roots store the same values.
func markRecursive(root *decoder) {
	type frame struct {
		d       *decoder
		index   int
		lowlink int
		onStack bool
	}
	var (
		counter int
		stack   []*decoder
		info    = map[*decoder]*frame{}
		visit   func(d *decoder)
	)
	children := func(d *decoder) []*decoder {
		var out []*decoder
		for i := range d.fields {
			out = append(out, d.fields[i].d)
		}
		out = append(out, d.elem, d.key)
		if d.union != nil {
			out = append(out, d.union.members...)
		}
		return out
	}
	visit = func(d *decoder) {
		f := &frame{d: d, index: counter, lowlink: counter, onStack: true}
		counter++
		info[d] = f
		stack = append(stack, d)
		selfLoop := false
		for _, c := range children(d) {
			if c == nil {
				continue
			}
			if c == d {
				selfLoop = true
			}
			cf, seen := info[c]
			switch {
			case !seen:
				visit(c)
				f.lowlink = min(f.lowlink, info[c].lowlink)
			case cf.onStack:
				f.lowlink = min(f.lowlink, cf.index)
			}
		}
		if f.lowlink != f.index {
			return
		}
		var scc []*decoder
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			info[top].onStack = false
			scc = append(scc, top)
			if top == d {
				break
			}
		}
		if len(scc) == 1 && !selfLoop {
			return
		}
		hasStruct := false
		for _, m := range scc {
			if m.kind == KindStruct {
				hasStruct = true
			}
		}
		for _, m := range scc {
			switch {
			case m.kind == KindStruct:
				m.recursive.Store(true)
			case !hasStruct && (m.kind == KindSlice || m.kind == KindArray || m.kind == KindMap):
				m.recursive.Store(true)
			}
		}
	}
	visit(root)
}
