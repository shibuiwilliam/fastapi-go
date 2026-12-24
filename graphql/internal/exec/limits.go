package exec

import (
	"strconv"

	"github.com/vektah/gqlparser/v2/ast"
)

// complexity computes the cost of an operation (docs/design/graphql.md 8.4.11):
// the Cost of each field (default 1) plus the complexity of its children, times the
// size of the list when the field is a list (the value of its ListSizeArg, else
// Limits.DefaultListSize). Fragments are expanded, @skip and @include are applied
// with the variables, and the introspection fields are not counted. It needs the
// values of the variables, so it runs after their coercion.
func (e *Engine) complexity(d *document, p *opPlan, vars map[string]any) int {
	x := &execution{eng: e, doc: d, plan: p, vars: vars}
	return x.setComplexity(p.root, p.op.SelectionSet, map[string]bool{})
}

func (x *execution) setComplexity(parent *typeInfo, set ast.SelectionSet, visited map[string]bool) int {
	total := 0
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if !x.included(s.Directives) || len(s.Name) >= 2 && s.Name[:2] == "__" {
				continue
			}
			fi := parent.fields[s.Name]
			if fi == nil {
				continue
			}
			total += fi.cost
			if len(s.SelectionSet) == 0 {
				continue
			}
			child := x.setComplexity(fi.typ.named(), s.SelectionSet, visited)
			total += child * x.listSize(fi, s)
		case *ast.InlineFragment:
			if !x.included(s.Directives) {
				continue
			}
			pt := parent
			if s.TypeCondition != "" {
				if t := x.eng.types[s.TypeCondition]; t != nil {
					pt = t
				}
			}
			total += x.setComplexity(pt, s.SelectionSet, visited)
		case *ast.FragmentSpread:
			f := x.doc.frags[s.Name]
			if f == nil || visited[s.Name] || !x.included(s.Directives) {
				continue
			}
			visited[s.Name] = true
			pt := parent
			if t := x.eng.types[f.TypeCondition]; t != nil {
				pt = t
			}
			total += x.setComplexity(pt, f.SelectionSet, visited)
			delete(visited, s.Name)
		}
	}
	return total
}

// listSize is the multiplier of the children of a field.
func (x *execution) listSize(fi *fieldInfo, f *ast.Field) int {
	if fi.typ.elem == nil {
		return 1
	}
	if fi.listSize != "" {
		if a := f.Arguments.ForName(fi.listSize); a != nil && a.Value != nil {
			if n, ok := x.intValue(a.Value); ok {
				if n < 0 {
					return 0
				}
				return n
			}
		}
		if ai := fi.argByName[fi.listSize]; ai != nil && f.Arguments.ForName(fi.listSize) == nil {
			// not given: the default of the argument is unknown to the executor, use the
			// default list size
			return x.defaultListSize()
		}
	}
	return x.defaultListSize()
}

func (x *execution) defaultListSize() int {
	if n := x.eng.limits.DefaultListSize; n > 0 {
		return n
	}
	return 1
}

func (x *execution) intValue(v *ast.Value) (int, bool) {
	switch v.Kind {
	case ast.IntValue:
		n, err := strconv.Atoi(v.Raw)
		return n, err == nil
	case ast.Variable:
		switch n := x.vars[v.Raw].(type) {
		case int64:
			return int(n), true
		}
	}
	return 0, false
}
