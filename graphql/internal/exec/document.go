package exec

import (
	"container/list"
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"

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

// opPlan is what is computed once for an operation of a document. Like the whole
// document it is immutable once compile returns and is shared by every goroutine:
// depthEr in particular is handed out as it is, and nothing may change it.
type opPlan struct {
	op      *ast.OperationDefinition
	root    *typeInfo
	vars    []*tref
	depth   int
	depthEr *ResponseError
}

// document is the result of the compilation of a query text, a failure included. It
// is immutable and shared (cached, and given to concurrent requests): errs is
// returned to every request that sends the same text, so nothing may modify the
// errors or their extensions.
type document struct {
	q     *ast.QueryDocument
	errs  []*ResponseError
	ops   []*opPlan
	frags map[string]*ast.FragmentDefinition
	// dynamic: a @skip or @include takes a variable, so the collected fields of an
	// execution are not shared between executions.
	dynamic bool
	memo    *collectMemo // shared by the executions when !dynamic
}

// flight is one compilation in progress; the callers of the same text wait for it.
type flight struct {
	done chan struct{}
	d    *document // nil when the compilation panicked
}

// document returns the compiled document of a query text: from the cache, or by a
// compilation that concurrent callers of the same text share (single flight), so
// that a burst of identical requests (or of a text too long for the cache) parses
// and validates once.
func (e *Engine) document(ctx context.Context, query string) *document {
	if d := e.docs.get(query); d != nil {
		return d
	}
	for {
		e.flightMu.Lock()
		if f, ok := e.flights[query]; ok {
			e.flightMu.Unlock()
			<-f.done
			if f.d != nil {
				return f.d
			}
			continue // the leader panicked: compile again (and panic here too, if it does)
		}
		f := &flight{done: make(chan struct{})}
		e.flights[query] = f
		e.flightMu.Unlock()
		return e.lead(ctx, query, f)
	}
}

// lead compiles the text of the flight f and publishes the result. The flight is
// always ended, even when the compilation panics.
func (e *Engine) lead(ctx context.Context, query string, f *flight) *document {
	defer func() {
		e.flightMu.Lock()
		delete(e.flights, query)
		e.flightMu.Unlock()
		close(f.done)
	}()
	// A flight that ended just before this one began has put its result in the cache.
	if d := e.docs.get(query); d != nil {
		f.d = d
		return d
	}
	d := e.compile(ctx, query)
	if len(query) <= maxCachedQueryLen {
		e.docs.put(query, d)
	}
	f.d = d
	return d
}

// compile parses and validates the text of a query. A tracer in ctx (that of the request
// that leads the flight) is told about the two steps.
func (e *Engine) compile(ctx context.Context, query string) *document {
	e.compiles.Add(1)
	if e.compileHook != nil {
		e.compileHook()
	}
	d := &document{}
	tr := TracerFrom(ctx)
	var (
		q   *ast.QueryDocument
		err error
	)
	phase(ctx, tr, "parse", func() {
		q, err = parser.ParseQueryWithTokenLimit(&ast.Source{Input: query}, e.limits.MaxTokens)
	})
	if err != nil {
		d.errs = convertGQLErrors(err, CodeParseFailed)
		return d
	}
	var verrs gqlerror.List
	phase(ctx, tr, "validate", func() { verrs = validator.ValidateWithRules(e.schema.Loaded, q, e.rules.r) })
	if len(verrs) > 0 {
		d.errs = convertGQLList(verrs, CodeValidationFailed)
		return d
	}
	d.q = q
	d.frags = make(map[string]*ast.FragmentDefinition, len(q.Fragments))
	for _, f := range q.Fragments {
		d.frags[f.Name] = f
	}
	d.dynamic = hasVariableDirectives(q)
	if !d.dynamic {
		d.memo = newCollectMemo()
	}
	depths := &depthCalc{d: d, memo: map[string]int{}, busy: map[string]bool{}}
	for _, op := range q.Operations {
		p := &opPlan{op: op}
		p.root = e.roots[rootOf(op.Operation)]
		for _, vd := range op.VariableDefinitions {
			p.vars = append(p.vars, e.resolveAST(vd.Type))
		}
		p.depth = depths.set(op.SelectionSet)
		if m := e.limits.MaxDepth; m > 0 && p.depth > m {
			p.depthEr = requestError(CodeValidationFailed, "Query depth %d exceeds the maximum allowed depth of %d.", p.depth, m)
		}
		d.ops = append(d.ops, p)
	}
	return d
}

// phase runs f as the step name of a compilation, which the tracer (if any) sees.
func phase(ctx context.Context, tr Tracer, name string, f func()) {
	if tr == nil {
		f()
		return
	}
	defer tr.Phase(ctx, name)()
	f()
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

// hasVariableDirectives reports whether a @skip or @include of the document takes a
// variable: only then do the collected fields of an execution depend on the variables.
func hasVariableDirectives(q *ast.QueryDocument) bool {
	variable := func(dirs ast.DirectiveList) bool {
		for _, d := range dirs {
			if d.Name != "skip" && d.Name != "include" {
				continue
			}
			if a := d.Arguments.ForName("if"); a != nil && a.Value != nil && a.Value.Kind == ast.Variable {
				return true
			}
		}
		return false
	}
	var walk func(ast.SelectionSet) bool
	walk = func(set ast.SelectionSet) bool {
		for _, s := range set {
			switch s := s.(type) {
			case *ast.Field:
				if variable(s.Directives) || walk(s.SelectionSet) {
					return true
				}
			case *ast.InlineFragment:
				if variable(s.Directives) || walk(s.SelectionSet) {
					return true
				}
			case *ast.FragmentSpread:
				if variable(s.Directives) {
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

// depthCalc computes the depth of a selection set with the fragments expanded (the
// field of the root is 1). The introspection fields and __typename do not count. The
// depth of a fragment is computed once (a document of 2 KB may expand to 2^30
// fields), so the walk is linear in the size of the document.
type depthCalc struct {
	d    *document
	memo map[string]int  // the depth of each fragment
	busy map[string]bool // the fragments being computed (a cycle is rejected by validation)
}

func (c *depthCalc) set(set ast.SelectionSet) int {
	deepest := 0
	for _, s := range set {
		switch s := s.(type) {
		case *ast.Field:
			if len(s.Name) >= 2 && s.Name[:2] == "__" {
				continue
			}
			if n := 1 + c.set(s.SelectionSet); n > deepest {
				deepest = n
			}
		case *ast.InlineFragment:
			if n := c.set(s.SelectionSet); n > deepest {
				deepest = n
			}
		case *ast.FragmentSpread:
			if n := c.fragment(s.Name); n > deepest {
				deepest = n
			}
		}
	}
	return deepest
}

func (c *depthCalc) fragment(name string) int {
	if n, ok := c.memo[name]; ok {
		return n
	}
	f := c.d.frags[name]
	if f == nil || c.busy[name] {
		return 0
	}
	c.busy[name] = true
	n := c.set(f.SelectionSet)
	delete(c.busy, name)
	c.memo[name] = n
	return n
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
	var gl gqlerror.List
	if errors.As(err, &gl) {
		return convertGQLList(gl, code)
	}
	var ge *gqlerror.Error
	if errors.As(err, &ge) {
		return convertGQLList(gqlerror.List{ge}, code)
	}
	return []*ResponseError{requestError(code, "%s", err.Error())}
}

func convertGQLList(errs gqlerror.List, code string) []*ResponseError {
	out := make([]*ResponseError, 0, len(errs))
	for _, ge := range errs {
		re := &ResponseError{Message: ge.Message, Extensions: map[string]any{"code": code}}
		for _, l := range ge.Locations {
			re.Locations = append(re.Locations, Location{Line: l.Line, Column: l.Column})
		}
		out = append(out, re)
	}
	return out
}

// cache -------------------------------------------------------------------------

// The document cache (docs/design/graphql.md 8.4.2). A hit takes only a read lock
// and sets a flag on the entry, so concurrent requests do not queue on one mutex;
// the order of eviction is the "second chance" form of LRU: the oldest entry that
// was used since it was last looked at stays (and is moved to the front), the
// oldest one that was not used goes. The cache is bounded by the number of
// documents and by an estimate of their memory (the AST of a 64 KiB query is much
// larger than its text).

// defaultCacheBytes is the bound on the estimated memory of the cached documents.
const defaultCacheBytes = 64 << 20

type docCache struct {
	mu       sync.RWMutex
	max      int
	maxBytes int64
	bytes    int64
	ll       *list.List
	m        map[string]*list.Element
}

type docEntry struct {
	key  string
	doc  *document
	size int64
	used atomic.Bool // set by a hit, cleared when the eviction gives it a second chance
}

func newDocCache(n int) *docCache {
	if n == 0 {
		n = 1000
	}
	return &docCache{max: n, maxBytes: defaultCacheBytes, ll: list.New(), m: map[string]*list.Element{}}
}

func (c *docCache) get(q string) *document {
	if c.max < 0 {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if el, ok := c.m[q]; ok {
		e := el.Value.(*docEntry)
		if !e.used.Load() { // no write (no cache-line traffic) once it is marked
			e.used.Store(true)
		}
		return e.doc
	}
	return nil
}

func (c *docCache) put(q string, d *document) {
	if c.max < 0 {
		return
	}
	size := int64(len(q)) + estimateSize(d)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[q]; ok {
		e := el.Value.(*docEntry)
		c.bytes += size - e.size
		e.doc, e.size = d, size
		c.ll.MoveToFront(el)
	} else {
		if size > c.maxBytes {
			return // would evict everything else for nothing
		}
		c.m[q] = c.ll.PushFront(&docEntry{key: q, doc: d, size: size})
		c.bytes += size
	}
	// Every pass either removes an entry or clears a mark, so the loop ends.
	for c.ll.Len() > c.max || c.bytes > c.maxBytes {
		last := c.ll.Back()
		e := last.Value.(*docEntry)
		if e.used.Swap(false) && c.ll.Len() > 1 {
			c.ll.MoveToFront(last)
			continue
		}
		c.ll.Remove(last)
		delete(c.m, e.key)
		c.bytes -= e.size
	}
}

// size is the number of cached documents (for tests).
func (c *docCache) size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ll.Len()
}

// estimateSize is a rough count of the bytes that the AST and the plan of a
// document hold (not the text, which the caller adds). It is an estimate to bound
// the cache, not a measure.
func estimateSize(d *document) int64 {
	const (
		perDoc      = 512
		perField    = 320 // ast.Field with its position, alias, name
		perFragment = 192
		perSpread   = 160
		perArg      = 128
		perValue    = 112
		perDir      = 128
		perVar      = 192
		perError    = 512
	)
	n := int64(perDoc + perError*len(d.errs))
	if d.q == nil {
		return n
	}
	var value func(v *ast.Value) int64
	value = func(v *ast.Value) int64 {
		if v == nil {
			return 0
		}
		t := int64(perValue + len(v.Raw))
		for _, c := range v.Children {
			t += perValue + value(c.Value)
		}
		return t
	}
	args := func(as ast.ArgumentList) int64 {
		var t int64
		for _, a := range as {
			t += perArg + value(a.Value)
		}
		return t
	}
	dirs := func(ds ast.DirectiveList) int64 {
		var t int64
		for _, d := range ds {
			t += perDir + args(d.Arguments)
		}
		return t
	}
	var set func(ss ast.SelectionSet) int64
	set = func(ss ast.SelectionSet) int64 {
		var t int64
		for _, s := range ss {
			switch s := s.(type) {
			case *ast.Field:
				t += perField + int64(len(s.Name)+len(s.Alias)) + args(s.Arguments) + dirs(s.Directives) + set(s.SelectionSet)
			case *ast.InlineFragment:
				t += perFragment + dirs(s.Directives) + set(s.SelectionSet)
			case *ast.FragmentSpread:
				t += perSpread + dirs(s.Directives)
			}
		}
		return t
	}
	for _, op := range d.q.Operations {
		n += perFragment + 128 // the opPlan
		for _, vd := range op.VariableDefinitions {
			n += perVar + value(vd.DefaultValue) + dirs(vd.Directives)
		}
		n += dirs(op.Directives) + set(op.SelectionSet)
	}
	for _, f := range d.q.Fragments {
		n += perFragment + set(f.SelectionSet)
	}
	return n
}
