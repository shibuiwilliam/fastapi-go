package exec

import (
	"sync"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// CollectFields (graphql-js collectFields; the spec's CollectFields) with a memo.
//
// The fields of a selection set that have the same response key are one
// fieldGroup. The result for an object type depends on the type (fragments with a
// type condition) and, when a directive uses a variable, on the variables. The
// groups are cached by (parent group, runtime type) for the span of one execution,
// or of the document when no directive can depend on a variable, so that a list of
// a thousand items collects its fields once.

// fieldGroup is the fields of one response key.
type fieldGroup struct {
	key      string
	fields   []*ast.Field
	fi       *fieldInfo // nil for __typename and the introspection fields
	typename bool
	// async: a resolver runs in the field or in its subtree, so it is worth a
	// goroutine. subAsync: a resolver runs in the subtree (the elements of a list
	// field are then completed as tasks).
	async, subAsync bool
}

// collected is the groups of a selection set on one object type.
type collected struct {
	groups []*fieldGroup
	keys   []string
	// hasRes: a field of the groups is a resolver, which needs a pointer to the
	// parent value.
	hasRes bool
	// lastAsync is the index of the last async group, or -1.
	lastAsync int
	anyAsync  bool
}

type collectKey struct {
	parent any // *fieldGroup or *opPlan
	typ    *typeInfo
}

// collectMemo holds what is computed from the document and shared: the collected
// groups, and whether a selection set runs a resolver.
type collectMemo struct {
	m     sync.Map // collectKey -> *collected
	async sync.Map // asyncKey -> bool
}

// asyncKey identifies a selection set of the AST (by its first selection, which no
// other set holds) on an object type.
type asyncKey struct {
	first ast.Selection
	typ   *typeInfo
}

func newCollectMemo() *collectMemo { return &collectMemo{} }

// collectFor returns the groups of the sub-selection of g on the object type ot.
func (x *execution) collectFor(g *fieldGroup, ot *typeInfo) *collected {
	k := collectKey{g, ot}
	if v, ok := x.memo.m.Load(k); ok {
		return v.(*collected)
	}
	var sets []ast.SelectionSet
	for _, f := range g.fields {
		if len(f.SelectionSet) > 0 {
			sets = append(sets, f.SelectionSet)
		}
	}
	c := x.collect(ot, sets)
	v, _ := x.memo.m.LoadOrStore(k, c)
	return v.(*collected)
}

// collectRoot returns the groups of the operation.
func (x *execution) collectRoot() *collected {
	k := collectKey{x.plan, x.plan.root}
	if v, ok := x.memo.m.Load(k); ok {
		return v.(*collected)
	}
	c := x.collect(x.plan.root, []ast.SelectionSet{x.plan.op.SelectionSet})
	v, _ := x.memo.m.LoadOrStore(k, c)
	return v.(*collected)
}

type collector struct {
	x       *execution
	ot      *typeInfo
	groups  []*fieldGroup
	idx     map[string]int
	visited map[string]bool
}

func (x *execution) collect(ot *typeInfo, sets []ast.SelectionSet) *collected {
	c := &collector{x: x, ot: ot, idx: map[string]int{}, visited: map[string]bool{}}
	for _, s := range sets {
		c.add(s)
	}
	out := &collected{groups: c.groups, keys: make([]string, len(c.groups)), lastAsync: -1}
	for i, g := range c.groups {
		out.keys[i] = g.key
		if g.fi != nil && g.fi.res != nil {
			out.hasRes = true
			g.async = true
		} else if g.fi != nil && g.fi.native != nil {
			out.hasRes = true // an introspection field reads its parent through a pointer
		}
		// A resolver anywhere under the field: look at the sub-selection on every
		// object type the field can return. This is a question about the AST nodes
		// (asyncSet, memoized by node and type), not a collection of the groups of
		// the sub-selection: collecting them here would visit every node once for
		// each path that reaches it, which is exponential for a fragment that is
		// spread twice in a chain, or for an abstract type that has the field itself.
		if g.fi != nil && !g.typename {
			if nt := g.fi.typ.named(); nt.composite() {
			sub:
				for _, f := range g.fields {
					if len(f.SelectionSet) == 0 {
						continue
					}
					for _, pt := range possibleObjects(nt) {
						if x.asyncSet(f.SelectionSet, pt) {
							g.subAsync = true
							break sub
						}
					}
				}
			}
		}
		if g.subAsync {
			g.async = true
		}
		if g.async {
			out.lastAsync = i
			out.anyAsync = true
		}
	}
	return out
}

// asyncSet reports whether the execution of set on the object type ot runs a
// resolver anywhere: in a field of the set (with the fragments that apply to ot and
// the directives applied), or in the sub-selection of such a field on any object
// type that the field can return. It is computed once for each (set, type).
func (x *execution) asyncSet(set ast.SelectionSet, ot *typeInfo) bool {
	if len(set) == 0 {
		return false
	}
	k := asyncKey{set[0], ot}
	if v, ok := x.memo.async.Load(k); ok {
		return v.(bool)
	}
	r := x.computeAsync(set, ot)
	x.memo.async.Store(k, r)
	return r
}

func (x *execution) computeAsync(set ast.SelectionSet, ot *typeInfo) bool {
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if !x.included(s.Directives) {
				continue
			}
			fi := ot.fields[s.Name]
			if fi == nil { // __typename, an introspection field
				continue
			}
			if fi.res != nil {
				return true
			}
			if nt := fi.typ.named(); nt.composite() {
				for _, pt := range possibleObjects(nt) {
					if x.asyncSet(s.SelectionSet, pt) {
						return true
					}
				}
			}
		case *ast.InlineFragment:
			if x.included(s.Directives) && x.typeMatches(ot, s.TypeCondition) && x.asyncSet(s.SelectionSet, ot) {
				return true
			}
		case *ast.FragmentSpread:
			if !x.included(s.Directives) {
				continue
			}
			if f := x.doc.frags[s.Name]; f != nil && x.typeMatches(ot, f.TypeCondition) && x.asyncSet(f.SelectionSet, ot) {
				return true
			}
		}
	}
	return false
}

func possibleObjects(t *typeInfo) []*typeInfo {
	if t.kind == model.KindObject {
		return []*typeInfo{t}
	}
	return t.possible
}

func (c *collector) add(set ast.SelectionSet) {
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if !c.x.included(s.Directives) {
				continue
			}
			key := s.Alias
			if key == "" {
				key = s.Name
			}
			if i, ok := c.idx[key]; ok {
				c.groups[i].fields = append(c.groups[i].fields, s)
				continue
			}
			g := &fieldGroup{key: key, fields: []*ast.Field{s}}
			if s.Name == "__typename" {
				g.typename = true
			} else {
				g.fi = c.ot.fields[s.Name]
			}
			c.idx[key] = len(c.groups)
			c.groups = append(c.groups, g)
		case *ast.InlineFragment:
			if !c.x.included(s.Directives) || !c.matches(s.TypeCondition) {
				continue
			}
			c.add(s.SelectionSet)
		case *ast.FragmentSpread:
			if c.visited[s.Name] || !c.x.included(s.Directives) {
				continue
			}
			c.visited[s.Name] = true
			f := c.x.doc.frags[s.Name]
			if f == nil || !c.matches(f.TypeCondition) {
				continue
			}
			c.add(f.SelectionSet)
		}
	}
}

// matches is graphql-js doesFragmentConditionMatch.
func (c *collector) matches(cond string) bool { return c.x.typeMatches(c.ot, cond) }

func (x *execution) typeMatches(ot *typeInfo, cond string) bool {
	if cond == "" {
		return true
	}
	ct := x.eng.types[cond]
	if ct == nil {
		return false
	}
	if ct == ot {
		return true
	}
	return ct.abstract() && ct.possibleSet[ot]
}

// included is shouldIncludeNode: @skip(if:) and @include(if:).
func (x *execution) included(dirs ast.DirectiveList) bool {
	if len(dirs) == 0 {
		return true
	}
	if d := dirs.ForName("skip"); d != nil && x.directiveIf(d) {
		return false
	}
	if d := dirs.ForName("include"); d != nil && !x.directiveIf(d) {
		return false
	}
	return true
}

func (x *execution) directiveIf(d *ast.Directive) bool {
	a := d.Arguments.ForName("if")
	if a == nil || a.Value == nil {
		return false
	}
	switch a.Value.Kind {
	case ast.BooleanValue:
		return a.Value.Raw == "true"
	case ast.Variable:
		b, _ := x.vars[a.Value.Raw].(bool)
		return b
	}
	return false
}

// selectedNames lists the names of the fields selected directly under g, over every
// object type the field can return (ResolveInfo.SelectedFields).
func (x *execution) selectedNames(g *fieldGroup) []string {
	if g.fi == nil {
		return nil
	}
	nt := g.fi.typ.named()
	if !nt.composite() {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, pt := range possibleObjects(nt) {
		for _, cg := range x.collectFor(g, pt).groups {
			name := cg.key
			if len(cg.fields) > 0 {
				name = cg.fields[0].Name
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}
