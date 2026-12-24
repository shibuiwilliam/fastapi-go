package exec

import (
	"container/list"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/core"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// Documents (docs/design/graphql.md 8.4.2 and 8.4.3): parse and validate with
// gqlparser using the rule set of this engine (never the global one), keep the
// result, failures included, in an LRU cache, and compute what depends only on the
// text of the query once.

// maxCachedQueryLen is the longest query text that is cached.
const maxCachedQueryLen = 64 << 10

type rulesHolder struct{ r *rules.Rules }

func newRules(e *Engine) rulesHolder {
	r := rules.NewDefaultRules()
	r.AddRule("IntLiteralRange", intLiteralRange)
	if e.cfg.DisableIntrospection {
		r.AddRule("NoSchemaIntrospection", noSchemaIntrospection)
	}
	return rulesHolder{r}
}

// intLiteralRange: gqlparser does not look at the 32-bit range of an Int literal.
func intLiteralRange(observers *core.Events, addError core.AddErrFunc) {
	observers.OnValue(func(_ *core.Walker, v *ast.Value) {
		if v.Kind != ast.IntValue || v.Definition == nil || v.Definition.Name != "Int" {
			return
		}
		n, err := strconv.ParseInt(v.Raw, 10, 64)
		if err != nil || n < minInt32 || n > maxInt32 {
			addError(core.Message("Int cannot represent non 32-bit signed integer value: %s", v.Raw), core.At(v.Position))
		}
	})
}

// noSchemaIntrospection is graphql-js NoSchemaIntrospectionCustomRule.
func noSchemaIntrospection(observers *core.Events, addError core.AddErrFunc) {
	observers.OnField(func(_ *core.Walker, f *ast.Field) {
		if f.Name == "__schema" || f.Name == "__type" {
			addError(core.Message("GraphQL introspection has been disabled, but the requested query contained the field %q.", f.Name), core.At(f.Position))
		}
	})
}

// opPlan is what is computed once for an operation of a document.
type opPlan struct {
	op      *ast.OperationDefinition
	root    *typeInfo
	vars    []*tref
	depth   int
	depthEr *ResponseError
}

type document struct {
	q     *ast.QueryDocument
	errs  []*ResponseError
	ops   []*opPlan
	frags map[string]*ast.FragmentDefinition
	// dynamic: a directive somewhere may depend on variables, so the collected
	// fields of an execution are not shared between executions.
	dynamic bool
	memo    *collectMemo // shared by the executions when !dynamic
}

func (e *Engine) document(query string) *document {
	if d := e.docs.get(query); d != nil {
		return d
	}
	d := e.compile(query)
	if len(query) <= maxCachedQueryLen {
		e.docs.put(query, d)
	}
	return d
}

func (e *Engine) compile(query string) *document {
	d := &document{}
	q, err := parser.ParseQueryWithTokenLimit(&ast.Source{Input: query}, e.limits.MaxTokens)
	if err != nil {
		d.errs = convertGQLErrors(err, CodeParseFailed)
		return d
	}
	if verrs := validator.ValidateWithRules(e.schema.Loaded, q, e.rules.r); len(verrs) > 0 {
		d.errs = convertGQLList(verrs, CodeValidationFailed)
		return d
	}
	d.q = q
	d.frags = make(map[string]*ast.FragmentDefinition, len(q.Fragments))
	for _, f := range q.Fragments {
		d.frags[f.Name] = f
	}
	d.dynamic = hasDirectives(q)
	if !d.dynamic {
		d.memo = newCollectMemo()
	}
	for _, op := range q.Operations {
		p := &opPlan{op: op}
		p.root = e.roots[rootOf(op.Operation)]
		for _, vd := range op.VariableDefinitions {
			p.vars = append(p.vars, e.resolveAST(vd.Type))
		}
		p.depth = selectionDepth(d, op.SelectionSet, map[string]bool{})
		if m := e.limits.MaxDepth; m > 0 && p.depth > m {
			p.depthEr = requestError(CodeValidationFailed, "Query depth %d exceeds the maximum allowed depth of %d.", p.depth, m)
		}
		d.ops = append(d.ops, p)
	}
	return d
}

func rootOf(op ast.Operation) int {
	switch op {
	case ast.Mutation:
		return 1
	case ast.Subscription:
		return 2
	}
	return 0
}

// resolveAST resolves a type of the query. The validation has checked that the
// types exist.
func (e *Engine) resolveAST(t *ast.Type) *tref {
	if t.Elem != nil {
		return &tref{nonNull: t.NonNull, elem: e.resolveAST(t.Elem)}
	}
	return &tref{nonNull: t.NonNull, ti: e.types[t.NamedType]}
}

func hasDirectives(q *ast.QueryDocument) bool {
	var walk func(ast.SelectionSet) bool
	walk = func(set ast.SelectionSet) bool {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				if len(s.Directives) > 0 || walk(s.SelectionSet) {
					return true
				}
			case *ast.InlineFragment:
				if len(s.Directives) > 0 || walk(s.SelectionSet) {
					return true
				}
			case *ast.FragmentSpread:
				if len(s.Directives) > 0 {
					return true
				}
			}
		}
		return false
	}
	for _, f := range q.Fragments {
		if walk(f.SelectionSet) {
			return true
		}
	}
	for _, o := range q.Operations {
		if walk(o.SelectionSet) {
			return true
		}
	}
	return false
}

// selectionDepth is the depth of a selection set with the fragments expanded (the
// field of the root is 1). The introspection fields and __typename do not count.
func selectionDepth(d *document, set ast.SelectionSet, seen map[string]bool) int {
	max := 0
	for _, s := range set {
		switch s := s.(type) {
		case *ast.Field:
			if len(s.Name) >= 2 && s.Name[:2] == "__" {
				continue
			}
			if n := 1 + selectionDepth(d, s.SelectionSet, seen); n > max {
				max = n
			}
		case *ast.InlineFragment:
			if n := selectionDepth(d, s.SelectionSet, seen); n > max {
				max = n
			}
		case *ast.FragmentSpread:
			f := d.frags[s.Name]
			if f == nil || seen[s.Name] {
				continue
			}
			seen[s.Name] = true
			if n := selectionDepth(d, f.SelectionSet, seen); n > max {
				max = n
			}
			delete(seen, s.Name)
		}
	}
	return max
}

// selectOperation is graphql-js getOperation.
func selectOperation(d *document, name string) (*opPlan, *ResponseError) {
	var found *opPlan
	for _, p := range d.ops {
		if name == "" {
			if found != nil {
				return nil, requestError(CodeOperationFailure, "Must provide operation name if query contains multiple operations.")
			}
			found = p
		} else if p.op.Name == name {
			found = p
		}
	}
	if found == nil {
		if name != "" {
			return nil, requestError(CodeOperationFailure, "Unknown operation named %q.", name)
		}
		return nil, requestError(CodeOperationFailure, "Must provide an operation.")
	}
	return found, nil
}

func convertGQLErrors(err error, code string) []*ResponseError {
	var list gqlerror.List
	if errors.As(err, &list) {
		return convertGQLList(list, code)
	}
	var ge *gqlerror.Error
	if errors.As(err, &ge) {
		return convertGQLList(gqlerror.List{ge}, code)
	}
	return []*ResponseError{requestError(code, "%s", err.Error())}
}

func convertGQLList(list gqlerror.List, code string) []*ResponseError {
	out := make([]*ResponseError, 0, len(list))
	for _, ge := range list {
		re := &ResponseError{Message: ge.Message, Extensions: map[string]any{"code": code}}
		for _, l := range ge.Locations {
			re.Locations = append(re.Locations, Location{Line: l.Line, Column: l.Column})
		}
		out = append(out, re)
	}
	return out
}

// cache -------------------------------------------------------------------------

type docCache struct {
	mu  sync.Mutex
	max int
	ll  *list.List
	m   map[string]*list.Element
}

type docEntry struct {
	key string
	doc *document
}

func newDocCache(n int) *docCache {
	if n == 0 {
		n = 1000
	}
	return &docCache{max: n, ll: list.New(), m: map[string]*list.Element{}}
}

func (c *docCache) get(q string) *document {
	if c.max < 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[q]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*docEntry).doc
	}
	return nil
}

func (c *docCache) put(q string, d *document) {
	if c.max < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[q]; ok {
		c.ll.MoveToFront(el)
		el.Value.(*docEntry).doc = d
		return
	}
	c.m[q] = c.ll.PushFront(&docEntry{q, d})
	for c.ll.Len() > c.max {
		last := c.ll.Back()
		c.ll.Remove(last)
		delete(c.m, last.Value.(*docEntry).key)
	}
}

// size is the number of cached documents (for tests).
func (c *docCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

var _ = fmt.Sprintf
