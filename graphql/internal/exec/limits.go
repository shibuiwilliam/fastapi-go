package exec

import (
	"math"
	"strconv"

	"github.com/vektah/gqlparser/v2/ast"
)

// complexity computes the cost of an operation (docs/design/graphql.md 8.4.11):
// the Cost of each field (default 1) plus the complexity of its children, times the
// size of the list when the field is a list (the value of its ListSizeArg, else
// the default of that argument, else Limits.DefaultListSize). Fragments are
// expanded, @skip and @include are applied with the variables. The subtree of an
// introspection field is not counted, but each __schema and __type is a field that
// costs as many as the schema has types (introspectionCost), so that a request cannot
// repeat it a thousand times under aliases for free. It needs the values of the
// variables, so it runs after their coercion.
//
// The cost of a fragment is computed once per operation (a document may expand to
// 2^n fields with n fragments), and the arithmetic saturates at maxCost instead of
// wrapping around, so that the walk is linear in the size of the document and a
// product of large list sizes is never mistaken for a small number.
func (e *Engine) complexity(d *document, p *opPlan, vars map[string]any) int {
	x := &execution{eng: e, doc: d, plan: p, vars: vars}
	c := &complexityCalc{x: x, memo: map[fragKey]int{}, busy: map[string]bool{}}
	return c.set(p.root, p.op.SelectionSet)
}

// maxCost is the saturation value of the complexity.
const maxCost = math.MaxInt

func satAdd(a, b int) int {
	if a > maxCost-b {
		return maxCost
	}
	return a + b
}

func satMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	if a > maxCost/b {
		return maxCost
	}
	return a * b
}

// fragKey identifies the cost of a fragment on a parent type.
type fragKey struct {
	name string
	typ  *typeInfo
}

type complexityCalc struct {
	x    *execution
	memo map[fragKey]int
	busy map[string]bool // the fragments being computed (a cycle is rejected by validation)
}

// introspectionCost is the cost of one __schema or __type field: the number of types
// of the schema (the types of introspection included), which is the size of what a
// client can list under it. graphql-js counts nothing; this is the one place where the
// executor is stricter, and only where a complexity limit is set.
func (c *complexityCalc) introspectionCost() int { return len(c.x.eng.types) }

func (c *complexityCalc) set(parent *typeInfo, set ast.SelectionSet) int {
	x := c.x
	total := 0
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if !x.included(s.Directives) {
				continue
			}
			if s.Name == "__schema" || s.Name == "__type" {
				total = satAdd(total, c.introspectionCost())
				continue
			}
			if len(s.Name) >= 2 && s.Name[:2] == "__" {
				continue
			}
			fi := parent.fields[s.Name]
			if fi == nil {
				continue
			}
			total = satAdd(total, fi.cost)
			if len(s.SelectionSet) == 0 {
				continue
			}
			child := c.set(fi.typ.named(), s.SelectionSet)
			total = satAdd(total, satMul(child, x.listSize(fi, s)))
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
			total = satAdd(total, c.set(pt, s.SelectionSet))
		case *ast.FragmentSpread:
			f := x.doc.frags[s.Name]
			if f == nil || c.busy[s.Name] || !x.included(s.Directives) {
				continue
			}
			pt := parent
			if t := x.eng.types[f.TypeCondition]; t != nil {
				pt = t
			}
			k := fragKey{s.Name, pt}
			v, ok := c.memo[k]
			if !ok {
				c.busy[s.Name] = true
				v = c.set(pt, f.SelectionSet)
				delete(c.busy, s.Name)
				c.memo[k] = v
			}
			total = satAdd(total, v)
		}
	}
	return total
}

// listSize is the multiplier of the children of a field: the value of the
// ListSizeArg when it is given (a literal or a variable), else the default value of
// that argument when it is an integer, else Limits.DefaultListSize.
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
			if _, given := x.vars[a.Value.Raw]; a.Value.Kind == ast.Variable && !given && fi.listSizeDefault > 0 {
				return fi.listSizeDefault // a variable without a value leaves the default
			}
		} else if fi.listSizeDefault > 0 {
			return fi.listSizeDefault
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
		if n, ok := x.vars[v.Raw].(int64); ok {
			return int(n), true
		}
	}
	return 0, false
}
