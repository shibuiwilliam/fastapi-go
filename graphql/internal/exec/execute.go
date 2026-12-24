package exec

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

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
	// ftr traces the resolvers one by one; nil unless the tracer of the operation asks
	// for it (trace.go).
	ftr Tracer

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
	if tr := TracerFrom(ctx); tr != nil {
		return e.executeTraced(ctx, tr, req)
	}
	pr, resp := e.prepare(ctx, req, false)
	if resp != nil {
		return resp
	}
	return e.run(ctx, pr)
}

// executeTraced is Execute for an operation that a tracer follows (trace.go).
func (e *Engine) executeTraced(ctx context.Context, tr Tracer, req Request) (resp *Response) {
	ctx = tr.Start(ctx, req.Query)
	defer func() {
		if resp != nil {
			tr.Finish(resp.OperationType, resp.OperationName)
		} else { // a panic of http.ErrAbortHandler goes on
			tr.Finish("", "")
		}
	}()
	pr, resp := e.prepare(ctx, req, false)
	if resp != nil {
		tr.RequestFailed(ctx, resp.Errors)
		return resp
	}
	return e.run(ctx, pr)
}

// prepared is a request that passed every check that does not need to run
// anything: the compiled document, the selected operation, the coerced variables.
type prepared struct {
	d      *document
	p      *opPlan
	vars   map[string]any
	opType string
}

func (pr *prepared) name() string { return pr.p.op.Name }

// prepare is the first half of Execute. A failure is the request error that the
// response holds. A subscription is refused unless streaming (Start) asks for it.
func (e *Engine) prepare(ctx context.Context, req Request, streaming bool) (*prepared, *Response) {
	if req.Query == "" {
		return nil, &Response{Errors: []*ResponseError{requestError(CodeBadRequest, "Must provide query string.")}}
	}
	d := e.document(ctx, req.Query)
	if len(d.errs) > 0 {
		return nil, &Response{Errors: d.errs}
	}
	p, rerr := selectOperation(d, req.OperationName)
	if rerr != nil {
		return nil, &Response{Errors: []*ResponseError{rerr}}
	}
	opType := string(p.op.Operation)
	fail := func(errs ...*ResponseError) (*prepared, *Response) {
		return nil, &Response{Errors: errs, OperationType: opType, OperationName: p.op.Name}
	}
	if req.AllowedOperations != nil && !slices.Contains(req.AllowedOperations, model.Op(rootOf(p.op.Operation))) {
		return fail(requestError(CodeBadRequest, "Operation type %q is not allowed with this request.", opType))
	}
	if p.root == nil {
		return fail(requestError(CodeValidationFailed, "Schema is not configured for %ss.", opType))
	}
	if p.op.Operation == ast.Subscription && !streaming {
		return fail(requestError(CodeBadRequest, "Subscription operations are executed by a streaming transport, not by Execute."))
	}
	vars, verrs := e.coerceVariables(p, req.Variables)
	if len(verrs) > 0 {
		return fail(verrs...)
	}
	if p.depthEr != nil {
		return fail(p.depthEr)
	}
	if limit := e.limits.MaxComplexity; limit > 0 {
		if c := e.complexity(d, p, vars); c > limit {
			return fail(requestError(CodeValidationFailed, "Query complexity %d exceeds the maximum allowed complexity of %d.", c, limit))
		}
	}
	return &prepared{d: d, p: p, vars: vars, opType: opType}, nil
}

// run is the second half of Execute: the execution of a query or a mutation.
func (e *Engine) run(ctx context.Context, pr *prepared) *Response {
	d, p := pr.d, pr.p
	x := &execution{eng: e, doc: d, plan: p, vars: pr.vars, memo: d.memo, sched: newScheduler(e.maxPar)}
	if x.memo == nil {
		x.memo = newCollectMemo()
	}
	x.sched.running = 1 // the caller's own task
	x.ftr = fieldTracer(TracerFrom(ctx))
	ctx = context.WithValue(ctx, keySched, x.sched)

	root := &node{}
	c := x.collectRoot()
	x.execGroups(ctx, c, &objVal{}, nil, root, p.op.Operation == ast.Mutation)

	if x.abort != nil {
		panic(x.abort)
	}
	resp := &Response{OperationType: pr.opType, OperationName: pr.name(), HasData: true}
	resp.Data = root.appendJSON(nil)
	resp.Errors = root.collectErrors(nil)
	return resp
}

// execGroups executes the groups of a selection set on the object ov and fills out
// (an object node). The fields with a resolver in them run in goroutines (all but
// the last, which runs here); the others run here, in order. serial runs the
// fields one after the other (the root of a mutation).
//
// A panic in the execution of a field, on whichever goroutine, is the error of that
// field (execGroupSafe), and this function returns only after every goroutine that
// it started has ended, whatever happens here.
func (x *execution) execGroups(ctx context.Context, c *collected, ov *objVal, p *path, out *node, serial bool) {
	out.kind = objN
	out.keys = c.keys
	out.kids = make([]node, len(c.groups))
	if serial {
		for i, g := range c.groups {
			x.execGroupSafe(ctx, g, ov, p, &out.kids[i])
			if out.kids[i].isNull() && g.fi != nil && g.fi.typ.nonNull {
				out.nullify()
				out.keys = c.keys[:i+1]
				out.kids = out.kids[:i+1]
				return
			}
		}
		return
	}
	x.execParallel(ctx, c, ov, p, out)
	for i, g := range c.groups {
		if out.kids[i].isNull() && g.fi != nil && g.fi.typ.nonNull {
			out.nullify()
			return
		}
	}
}

// execParallel runs the groups of c; it waits for the goroutines that it started
// before it returns (deferred, so that a panic on this goroutine does not leave them
// behind writing into the result).
func (x *execution) execParallel(ctx context.Context, c *collected, ov *objVal, p *path, out *node) {
	if !c.anyAsync { // nothing runs user code: the plain loop, without a join
		for i, g := range c.groups {
			x.execGroupSafe(ctx, g, ov, p, &out.kids[i])
		}
		return
	}
	j := x.sched.newJoin()
	defer j.wait()
	for i, g := range c.groups {
		kid := &out.kids[i]
		if !g.async || i == c.lastAsync {
			continue
		}
		g := g
		j.fork()
		go func() {
			defer j.childDone()
			x.execGroupSafe(ctx, g, ov, p, kid)
		}()
	}
	// The synchronous fields and the last asynchronous one run here, in order.
	for i, g := range c.groups {
		if !g.async || i == c.lastAsync {
			x.execGroupSafe(ctx, g, ov, p, &out.kids[i])
		}
	}
}

// execGroupSafe is execGroup with the panic of the field turned into its error,
// whichever goroutine the field runs on. A field that runs no resolver (a struct
// field, whose value is already there) has nothing that user code can panic in but
// the marshaling of a scalar, and skips the defer: it is the hot path of a large
// response.
func (x *execution) execGroupSafe(ctx context.Context, g *fieldGroup, ov *objVal, p *path, out *node) {
	if !g.async {
		x.execGroup(ctx, g, ov, p, out)
		return
	}
	defer x.recoverTask(ctx, g, p, out)
	x.execGroup(ctx, g, ov, p, out)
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
	switch {
	case fi.native != nil:
		args, err := x.eng.coerceArgs(fi, g.fields[0], x.vars)
		if err != nil {
			x.failField(ctx, out, g, fp, err)
			return
		}
		var src any
		if ov.ptr.IsValid() {
			src = ov.ptr.Interface()
		}
		val = reflect.ValueOf(fi.native(x.eng, src, args))
	case fi.res == nil:
		rf := reflectx.Field{Index: fi.index}
		v, ok := rf.Value(ov.v, false)
		if ok {
			val = v
		}
	default:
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
	pc, err := x.prepareCall(ctx, g, ov, p)
	if err != nil {
		return reflect.Value{}, err
	}
	defer pc.task.release()
	cctx := pc.ctx
	if x.ftr != nil { // the resolver is traced: its span covers the call, not the wait for a slot
		var end func(error)
		cctx, end = x.ftr.Field(pc.ctx, FieldTrace{
			Coordinate: g.fi.coord, ParentType: g.fi.parent.name, Field: g.fi.name, ReturnType: g.fi.retType, Path: p.slice(),
		})
		out, err := x.safeCall(cctx, g.fi.res, pc.src, pc.in)
		end(err)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(out), nil
	}
	out, err := x.safeCall(cctx, g.fi.res, pc.src, pc.in)
	if err != nil {
		return reflect.Value{}, err
	}
	return reflect.ValueOf(out), nil
}

// preparedCall is a resolver call that is ready to run: the slot is held (release
// it), ctx is the context of the call, src and in its arguments.
type preparedCall struct {
	task *Task
	ctx  context.Context
	info *ResolveInfo
	src  any
	in   any
}

// prepareCall does everything that callResolver does before the call. On an error
// no slot is held.
func (x *execution) prepareCall(ctx context.Context, g *fieldGroup, ov *objVal, p *path) (pc preparedCall, err error) {
	fi := g.fi
	args, err := x.eng.coerceArgs(fi, g.fields[0], x.vars)
	if err != nil {
		return pc, err
	}
	task := x.sched.newTask()
	if err := task.acquire(ctx); err != nil {
		return pc, err
	}
	defer func() {
		if err != nil {
			task.release()
		}
	}()

	var src any
	if st := fi.res.SrcType(); st != nil {
		src, err = x.srcFor(ov, fi, st)
		if err != nil {
			return pc, err
		}
	}
	var in any
	if fi.res.NeedsSolve() {
		inputs := x.eng.cfg.Inputs
		if inputs == nil {
			return pc, &Error{Message: "Dependency injection is not available for this schema.", Extensions: map[string]any{"code": CodeInternal}}
		}
		sctx := context.WithValue(ctx, keyField, &fieldCtx{task: task})
		iv, errs, err := x.safeSolve(sctx, inputs, fi, args)
		if err != nil {
			return pc, err
		}
		if len(errs) > 0 {
			return pc, x.validationError(fi, errs)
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
		if errs, err := x.safeBind(fi, ip.Elem(), args); err != nil {
			return pc, err
		} else if len(errs) > 0 {
			return pc, x.validationError(fi, errs)
		}
		in = ip.Interface()
	}
	info := x.info(g, p)
	cctx := context.WithValue(ctx, keyField, &fieldCtx{info: info, task: task})
	return preparedCall{task: task, ctx: cctx, info: info, src: src, in: in}, nil
}

func (x *execution) validationError(fi *fieldInfo, errs []schema.ErrorDetail) error {
	for i := range errs {
		x.eng.translateLoc(fi, errs[i].Loc)
	}
	return schema.NewValidationError(errs...)
}

// safeBind binds the arguments to the input, a panic of the binding (a Validate
// hook of an input type, for instance) being an error.
func (x *execution) safeBind(fi *fieldInfo, in reflect.Value, args map[string]any) (errs []schema.ErrorDetail, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			errs, err = nil, x.panicError(rec)
		}
	}()
	return fi.res.Bind(in, args), nil
}

// safeSolve is Inputs.Solve with the panic of a provider, of the binding that Solve
// asks for, or of Solve itself turned into an error. The panic of the binding is
// noted and answered with a validation error, so that Solve stops, and it is
// reported as the panic that it is after Solve returns.
func (x *execution) safeSolve(ctx context.Context, inputs Inputs, fi *fieldInfo, args map[string]any) (iv reflect.Value, errs []schema.ErrorDetail, err error) {
	var bindPanic atomic.Pointer[any]
	defer func() {
		if rec := recover(); rec != nil {
			iv, errs, err = reflect.Value{}, nil, x.panicError(rec)
		}
	}()
	iv, errs, err = inputs.Solve(ctx, fi.def, func(in reflect.Value) (errs []schema.ErrorDetail) {
		defer func() {
			if rec := recover(); rec != nil {
				bindPanic.Store(&rec)
				errs = []schema.ErrorDetail{{Type: "panic", Loc: schema.Loc{"args"}, Msg: "the binding of the arguments panicked"}}
			}
		}()
		return fi.res.Bind(in, args)
	})
	if p := bindPanic.Load(); p != nil {
		return reflect.Value{}, nil, x.panicError(*p)
	}
	return iv, errs, err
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
		idx, _ = embeddedPath(pt, st)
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
// struct type to (an anonymous field, at any depth), or nil. exported is false
// when a field on the path has an unexported name: reflect cannot give out a
// pointer to such a struct (without unsafe), so the resolvers of the embedded type
// are not available on the outer type.
func embeddedPath(from, to reflect.Type) (idx []int, exported bool) {
	seen := map[reflect.Type]bool{}
	exported = true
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
				exported = exported && sf.IsExported()
				return idx
			}
			if r := walk(ft, idx); r != nil {
				exported = exported && sf.IsExported()
				return r
			}
		}
		return nil
	}
	idx = walk(from, nil)
	return idx, exported
}

// fieldError is the error of the field at position p, as it is sent: presented, with
// the locations of the field's AST.
func (x *execution) fieldError(ctx context.Context, g *fieldGroup, p *path, err error) *ResponseError {
	if tr := TracerFrom(ctx); tr != nil {
		tr.Failed(ctx, err)
	}
	pe := x.eng.present(ctx, err)
	re := &ResponseError{Message: pe.Message, Path: p.slice(), Extensions: pe.Extensions}
	for _, f := range g.fields {
		if f.Position != nil {
			re.Locations = append(re.Locations, Location{Line: f.Position.Line, Column: f.Position.Column})
		}
	}
	return re
}

// failField records the error of a position and makes it null.
func (x *execution) failField(ctx context.Context, out *node, g *fieldGroup, p *path, err error) {
	out.err = x.fieldError(ctx, g, p, err)
	out.nullify()
}
