package exec

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type execution struct {
	eng   *Engine
	doc   *document
	plan  *opPlan
	vars  map[string]any
	memo  *collectMemo
	sched *Scheduler

	abortMu sync.Mutex
	abort   any
}

// objVal is the parent of a selection set: the struct value, and a pointer to it
// for the resolvers that are methods or fields of the type.
type objVal struct {
	t   *typeInfo
	v   reflect.Value
	ptr reflect.Value
}

// Execute runs one request (docs/design/graphql.md 8.4.1): the document, the
// operation, the variables, the limits, then the execution. It never returns an
// error: every failure is in the response. The one thing that escapes is a panic of
// http.ErrAbortHandler in a resolver, which is raised again here so that the
// server aborts the response.
func (e *Engine) Execute(ctx context.Context, req Request) *Response {
	if req.Query == "" {
		return &Response{Errors: []*ResponseError{requestError(CodeBadRequest, "Must provide query string.")}}
	}
	d := e.document(req.Query)
	if len(d.errs) > 0 {
		return &Response{Errors: d.errs}
	}
	p, rerr := selectOperation(d, req.OperationName)
	if rerr != nil {
		return &Response{Errors: []*ResponseError{rerr}}
	}
	opType := string(p.op.Operation)
	fail := func(errs ...*ResponseError) *Response {
		return &Response{Errors: errs, OperationType: opType}
	}
	if req.AllowedOperations != nil && !slices.Contains(req.AllowedOperations, model.Op(rootOf(p.op.Operation))) {
		return fail(requestError(CodeBadRequest, "Operation type %q is not allowed with this request.", opType))
	}
	if p.root == nil {
		return fail(requestError(CodeValidationFailed, "Schema is not configured for %ss.", opType))
	}
	if p.op.Operation == ast.Subscription {
		return fail(requestError(CodeBadRequest, "Subscription operations are executed by a streaming transport, not by Execute."))
	}
	if p.depthEr != nil {
		return fail(p.depthEr)
	}
	vars, verrs := e.coerceVariables(p, req.Variables)
	if len(verrs) > 0 {
		return fail(verrs...)
	}
	if max := e.limits.MaxComplexity; max > 0 {
		if c := e.complexity(d, p, vars); c > max {
			return fail(requestError(CodeValidationFailed, "Query complexity %d exceeds the maximum allowed complexity of %d.", c, max))
		}
	}

	x := &execution{eng: e, doc: d, plan: p, vars: vars, memo: d.memo, sched: newScheduler(e.maxPar)}
	if x.memo == nil {
		x.memo = newCollectMemo()
	}
	x.sched.running = 1 // the caller's own task
	ctx = context.WithValue(ctx, keySched, x.sched)

	root := &node{}
	c := x.collectRoot()
	x.execGroups(ctx, c, &objVal{}, nil, root, p.op.Operation == ast.Mutation)

	if x.abort != nil {
		panic(x.abort)
	}
	resp := &Response{OperationType: opType, HasData: true}
	resp.Data = root.appendJSON(nil)
	resp.Errors = root.collectErrors(nil)
	return resp
}

// execGroups executes the groups of a selection set on the object ov and fills out
// (an object node). The fields with a resolver in them run in goroutines (all but
// the last, which runs here); the others run here, in order. serial runs the
// fields one after the other (the root of a mutation).
func (x *execution) execGroups(ctx context.Context, c *collected, ov *objVal, p *path, out *node, serial bool) {
	out.kind = objN
	out.keys = c.keys
	out.kids = make([]node, len(c.groups))
	if serial {
		for i, g := range c.groups {
			x.execGroup(ctx, g, ov, p, &out.kids[i])
			if out.kids[i].isNull() && g.fi != nil && g.fi.typ.nonNull {
				out.nullify()
				out.keys = c.keys[:i+1]
				out.kids = out.kids[:i+1]
				return
			}
		}
		return
	}
	var j *join
	if c.anyAsync {
		j = x.sched.newJoin()
	}
	for i, g := range c.groups {
		kid := &out.kids[i]
		if !g.async || i == c.lastAsync {
			continue
		}
		g := g
		j.fork()
		go func() {
			defer j.childDone()
			defer x.recoverTask(ctx, g, p, kid)
			x.execGroup(ctx, g, ov, p, kid)
		}()
	}
	// The synchronous fields and the last asynchronous one run here, in order.
	for i, g := range c.groups {
		if !g.async || i == c.lastAsync {
			x.execGroup(ctx, g, ov, p, &out.kids[i])
		}
	}
	if j != nil {
		j.wait()
	}
	for i, g := range c.groups {
		if out.kids[i].isNull() && g.fi != nil && g.fi.typ.nonNull {
			out.nullify()
			return
		}
	}
}

// recoverTask turns the panic of a task goroutine into the error of its position.
// It runs in the deferred call of the goroutine.
func (x *execution) recoverTask(ctx context.Context, g *fieldGroup, p *path, out *node) {
	r := recover()
	if r == nil {
		return
	}
	x.failField(ctx, out, g, p.field(g.key), x.panicError(r))
}

func (x *execution) panicError(r any) error {
	if r == http.ErrAbortHandler {
		x.abortMu.Lock()
		x.abort = r
		x.abortMu.Unlock()
		return errors.New("graphql: the response was aborted")
	}
	return srverr.NewPanicError(r)
}

// execGroup executes one field: it reads the struct field or runs the resolver,
// then completes the value.
func (x *execution) execGroup(ctx context.Context, g *fieldGroup, ov *objVal, p *path, out *node) {
	fp := p.field(g.key)
	if g.typename {
		out.kind = leafN
		out.leaf = appendQuoted(nil, x.typeNameOf(ov))
		return
	}
	fi := g.fi
	if fi == nil {
		x.failField(ctx, out, g, fp, &Error{Message: fmt.Sprintf("Cannot resolve %q: introspection is not available in this engine.", g.fields[0].Name), Extensions: map[string]any{"code": CodeInternal}})
		return
	}
	if err := ctx.Err(); err != nil && fi.res != nil {
		x.failField(ctx, out, g, fp, err)
		return
	}
	var val reflect.Value
	if fi.res == nil {
		rf := reflectx.Field{Index: fi.index}
		v, ok := rf.Value(ov.v, false)
		if ok {
			val = v
		}
	} else {
		v, err := x.callResolver(ctx, g, ov, fp)
		if err != nil {
			x.failField(ctx, out, g, fp, err)
			return
		}
		val = v
	}
	x.complete(ctx, fi.typ, g, val, fp, out)
}

// typeNameOf is the runtime object type name of the parent.
func (x *execution) typeNameOf(ov *objVal) string {
	if ov.t != nil {
		return ov.t.name
	}
	return x.plan.root.name
}

// callResolver runs the resolver of the group's field: it coerces the arguments,
// takes a slot, builds the input (with dependency injection when the resolver needs
// it) and calls it. The slot is held for the resolver code and the solving of its
// dependencies, not while the children of the field are completed.
func (x *execution) callResolver(ctx context.Context, g *fieldGroup, ov *objVal, p *path) (reflect.Value, error) {
	fi := g.fi
	args, err := x.eng.coerceArgs(fi, g.fields[0], x.vars)
	if err != nil {
		return reflect.Value{}, err
	}
	task := x.sched.newTask()
	if err := task.acquire(ctx); err != nil {
		return reflect.Value{}, err
	}
	defer task.release()

	var src any
	if st := fi.res.SrcType(); st != nil {
		src, err = x.srcFor(ov, fi, st)
		if err != nil {
			return reflect.Value{}, err
		}
	}
	var in any
	if fi.res.NeedsSolve() {
		inputs := x.eng.cfg.Inputs
		if inputs == nil {
			return reflect.Value{}, &Error{Message: "Dependency injection is not available for this schema.", Extensions: map[string]any{"code": CodeInternal}}
		}
		sctx := context.WithValue(ctx, keyField, &fieldCtx{task: task})
		iv, errs, err := inputs.Solve(sctx, fi.def, func(in reflect.Value) []schema.ErrorDetail {
			return fi.res.Bind(in, args)
		})
		if err != nil {
			return reflect.Value{}, err
		}
		if len(errs) > 0 {
			return reflect.Value{}, x.validationError(fi, errs)
		}
		if iv.CanAddr() {
			in = iv.Addr().Interface()
		} else {
			cp := reflect.New(iv.Type())
			cp.Elem().Set(iv)
			in = cp.Interface()
		}
	} else {
		ip := fi.res.NewIn()
		if errs := fi.res.Bind(ip.Elem(), args); len(errs) > 0 {
			return reflect.Value{}, x.validationError(fi, errs)
		}
		in = ip.Interface()
	}
	cctx := context.WithValue(ctx, keyField, &fieldCtx{info: x.info(g, p), task: task})
	out, err := x.safeCall(cctx, fi.res, src, in)
	if err != nil {
		return reflect.Value{}, err
	}
	return reflect.ValueOf(out), nil
}

func (x *execution) validationError(fi *fieldInfo, errs []schema.ErrorDetail) error {
	for i := range errs {
		x.eng.translateLoc(fi, errs[i].Loc)
	}
	return schema.NewValidationError(errs...)
}

func (x *execution) safeCall(ctx context.Context, r Resolver, src, in any) (out any, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			out, err = nil, x.panicError(rec)
		}
	}()
	return r.Call(ctx, src, in)
}

func (x *execution) info(g *fieldGroup, p *path) *ResolveInfo {
	fi := g.fi
	return &ResolveInfo{
		FieldName: fi.name, Alias: g.key, ParentType: fi.parent.name, ReturnType: fi.retType,
		Path: p.slice(), OperationName: x.plan.op.Name, OperationType: string(x.plan.op.Operation),
		selected: func() []string { return x.selectedNames(g) },
	}
}

// srcFor returns the *Src that a resolver of the struct type st takes: the parent
// itself, or the embedded struct of the parent whose promoted resolver it is.
func (x *execution) srcFor(ov *objVal, fi *fieldInfo, st reflect.Type) (any, error) {
	if !ov.ptr.IsValid() {
		return nil, fmt.Errorf("graphql: field %s has no parent value", fi.coord)
	}
	pt := ov.v.Type()
	if pt == st {
		return ov.ptr.Interface(), nil
	}
	var idx []int
	if v, ok := fi.srcMu.Load(pt); ok {
		idx, _ = v.([]int)
	} else {
		idx = embeddedPath(pt, st)
		fi.srcMu.Store(pt, idx)
	}
	if idx == nil {
		return nil, fmt.Errorf("graphql: field %s: %v is not embedded in %v", fi.coord, st, pt)
	}
	v := ov.v
	for _, i := range idx {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return nil, fmt.Errorf("graphql: field %s: the embedded %v of %v is nil", fi.coord, st, pt)
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, fmt.Errorf("graphql: field %s: the embedded %v of %v is nil", fi.coord, st, pt)
		}
		return v.Interface(), nil
	}
	if !v.CanAddr() {
		cp := reflect.New(v.Type())
		cp.Elem().Set(v)
		return cp.Interface(), nil
	}
	return v.Addr().Interface(), nil
}

// embeddedPath finds the index path from the struct type from to the embedded
// struct type to (an anonymous field, at any depth), or nil.
func embeddedPath(from, to reflect.Type) []int {
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type, prefix []int) []int
	walk = func(t reflect.Type, prefix []int) []int {
		if seen[t] {
			return nil
		}
		seen[t] = true
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if !sf.Anonymous {
				continue
			}
			ft := sf.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() != reflect.Struct {
				continue
			}
			idx := append(slices.Clone(prefix), i)
			if ft == to {
				return idx
			}
			if r := walk(ft, idx); r != nil {
				return r
			}
		}
		return nil
	}
	return walk(from, nil)
}

// failField records the error of a position and makes it null.
func (x *execution) failField(ctx context.Context, out *node, g *fieldGroup, p *path, err error) {
	pe := x.eng.present(ctx, err)
	re := &ResponseError{Message: pe.Message, Path: p.slice(), Extensions: pe.Extensions}
	for _, f := range g.fields {
		if f.Position != nil {
			re.Locations = append(re.Locations, Location{Line: f.Position.Line, Column: f.Position.Column})
		}
	}
	out.err = re
	out.nullify()
}
