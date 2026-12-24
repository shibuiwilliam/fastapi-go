package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The request pipeline of an API route (FastAPI: get_request_handler, whose app()
// is the function that a Starlette Route serves; CLAUDE.md §4.3, the "Route" box):
//
//	bind        read the body once, then the path, query, header, cookie and body
//	            parameters into the input struct (bind*.go)       [P2-06, P2-07]
//	solve       resolve the dependencies of the input struct      [P3-03, pipeline_solve.go]
//	call        run the handler
//	respond     validate the result against the response model, serialize it, merge
//	            the injected Response, write it (pipeline_response.go)
//	after       run the BackgroundTasks after the response (pipeline_after.go)
//
// A routePlan is the compiled form of one route, built when the router is
// assembled (newRoutePlan): the Out type was classified at registration, the
// response model and the dump options are decided here, so a request does no
// reflection except for what params.BindInput does to fill the input struct. A plan is
// immutable and safe for concurrent use.
//
// Errors leave the pipeline through fail (pipeline_error.go), which classifies them.
// Until the exception layer exists (P2-09) fail writes the default responses itself;
// P2-09 turns it into "panic(err)" for everything but a client disconnect, and the
// layer answers.

// planKind says how the result of the handler is turned into a response.
type planKind uint8

const (
	// planModel: Out is a struct, slice, map or scalar (outModel).
	planModel planKind = iota + 1
	// planAny: Out is any (outAny). The value may also be a Responder.
	planAny
	// planResponder: Out is a Responder (outResponder).
	planResponder
	// planSeq: Out is an iter.Seq or a channel (outSeq): a stream (pipeline_stream.go).
	planSeq
)

// routePlan is the compiled request handler of one API route.
type routePlan struct {
	app   *App
	rr    *resolvedRoute
	entry *routeEntry
	dep   *params.Dependant
	// label is "GET /items/{item_id}", for messages.
	label string
	// opFn is the function name that the operation spans of the route report (the
	// symbol of the handler).
	opFn string
	// bind are the route-level options of the binder (the injected values are the
	// request's).
	bind params.BindOptions
	// formLimits are the form limits the route resolved (unset keys: the App's, else
	// the defaults); see pipeline_form.go.
	formLimits conninfo.FormLimits
	// status is the route's Status option, 0 when not set.
	status int
	kind   planKind
	// boxResponder is set when Out is a non-pointer type whose pointer implements
	// Responder (a JSONResponse returned by value): the value is boxed to its pointer.
	boxResponder reflect.Type
	// model is the response model; nil means no response model (jsonable encoder).
	model *respModel
	// class is the response class that renders a result that is not a Responder.
	class *classPlan
	// stream is the compiled stream of a route that returns an iter.Seq or a
	// channel (planSeq); nil otherwise.
	stream *streamPlan
	// endpoint identifies the route in ResponseValidationError.
	endpoint exceptions.EndpointContext
	// graph caches the compiled dependency graph of the route for one generation of
	// the App's overrides (see graphFor).
	graph atomic.Pointer[planGraph]
	// ext: the route has ExtInputs (WithExtInputs), so the request carries a handoff for
	// the cleanups of an ExtSession (export_ext.go).
	ext bool
}

// planGraph is the dependency graph of a route compiled for one generation of the
// overrides. g is nil, without problems, for a route that has nothing to resolve,
// and nil with problems when the route has a definition error that only shows with
// the overrides as they are now.
type planGraph struct {
	gen   uint64
	g     *depgraph.Graph
	probs []depgraph.Problem
	// needResp and needBG: the route or one of its dependencies has a *Response /
	// *BackgroundTasks field, so the request gets one, shared by all of them
	// (FastAPI: the sub_response and background_tasks of solve_dependencies).
	needResp, needBG bool
	// edges is the number of edges of the graph: the most values that the solver's
	// stack can hold.
	edges int
}

// newRoutePlan compiles rr. An error is a definition error that Build reports.
func (a *App) newRoutePlan(rr *resolvedRoute) (*routePlan, error) {
	e := rr.entry
	p := &routePlan{
		app: a, rr: rr, entry: e, dep: rr.dep, label: e.label(), opFn: opFunction(e), status: rr.status,
		formLimits: commonFormLimits(&rr.common),
		endpoint:   exceptions.EndpointContext{Function: e.funcName(), Path: e.label()},
		ext:        e.cfg.ext != nil,
	}
	if p.dep == nil {
		dep, err := params.DependantOf(e.inType)
		if err != nil {
			return nil, err
		}
		p.dep = dep
	}
	if err := p.dep.Prepare(); err != nil {
		return nil, err
	}
	// The route-level options of the binder come from the dependency graph (they
	// span the whole dependency tree). rr.graph is not used: it is only set on the
	// copy of the route that the Build check made, not on the one the router serves.
	p.bind = params.BindOptions{LenientContentType: rr.common.strictContentType != nil && !*rr.common.strictContentType}
	if pg := p.graphFor(); pg.g != nil {
		p.bind = pg.g.BindOptions()
	}
	switch e.out.kind {
	case outAny:
		p.kind = planAny
	case outResponder:
		p.kind = planResponder
		if t := e.out.typ; t.Kind() != reflect.Interface && t.Kind() != reflect.Pointer {
			p.boxResponder = t
		}
	case outSeq:
		p.kind = planSeq
	default:
		p.kind = planModel
	}
	if err := p.compileResponse(); err != nil {
		return nil, err
	}
	return p, nil
}

// injectValues are the framework values the pipeline holds for one request: the
// ones the input struct and the response need (the Request, the sub-response and
// the background tasks). The solver hands them to params.BindInputWith as
// params.InjectValues, for the handler's input and for every dependency.
type injectValues struct {
	request  *Request
	response *responses.Response
	bg       *responses.BackgroundTasks
	// cleanups are the teardowns of the dependencies that ran, in the order they were
	// resolved (see pendingCleanup). pipeline_cleanup.go runs them.
	cleanups []pendingCleanup
	// fnDone: the function-scoped cleanups ran (or none was held when the response was
	// written). handed: the request-scoped ones were handed to the goroutine of the
	// background tasks (detach).
	fnDone, handed bool
	// taskErr is the failure of a background task that ran inside WriteResponse (no sink
	// took it), for the request-scoped cleanups.
	taskErr error
}

// ServeHTTP runs the pipeline for one request (FastAPI: the app function of
// get_request_handler).
func (p *routePlan) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req := NewRequest(r)
	req.routeLimits = p.formLimits
	if p.ext {
		req.ext = &extHandoff{}
	}
	pg := p.graphFor()
	var iv injectValues
	iv.request = req
	// endErr is the error with which a request ends without answering (the client is
	// gone), for the cleanups. completed is set when ServeHTTP returns normally: a
	// deferred function that finds neither a panic nor completed runs because the
	// goroutine called runtime.Goexit.
	var endErr error
	completed := false
	// The cleanup phase (pipeline_cleanup.go): the cleanups of the dependencies that ran
	// and the uploaded files of the form, on every way out. A request that has neither
	// pays nothing: the panic that goes through is not even recovered.
	defer func() {
		if req.ext != nil {
			req.ext.moveTo(&iv) // the handler panicked before the move below
		}
		if iv.handed || (len(iv.cleanups) == 0 && req.form == nil) {
			return
		}
		p.finishDeferred(w, r, &iv, endErr, recover(), completed)
	}()
	if pg.needResp {
		// FastAPI: the sub-response of solve_dependencies, a Response without a status.
		// The handler and every dependency share it.
		iv.response = &responses.Response{Headers: http.Header{}}
	}
	if pg.needBG {
		iv.bg = responses.NewBackgroundTasks()
	}

	// The body is read before any dependency runs (FastAPI order), so a body that
	// cannot be read or parsed answers before anything else is looked at.
	ctx := r.Context()
	obs := observerIn(req.info())
	if obs != nil {
		if d := obs.Data(); d != nil {
			d.Request = req
		}
	}
	res, err := observeOp(ctx, obs, TelemetryOperationDependencies, p.opFn, func(c context.Context) (params.BindResult, error) {
		return p.buildInput(c, pg, req, &iv)
	})
	if obs != nil {
		p.recordInput(obs, &res, err)
	}
	switch {
	case err != nil:
		endErr = err
		p.fail(w, r, err)
	case len(res.Errs) > 0:
		ve := p.newRequestValidationError(res.Errs, res.Body.Value())
		if obs != nil {
			obs.ValidationFailed(ctx, ve)
		}
		p.fail(w, r, ve)
	default:
		out, err := observeOp(ctx, obs, TelemetryOperationEndpoint, p.opFn, func(c context.Context) (any, error) {
			return p.entry.call(c, res.In.Addr().Interface())
		})
		if req.ext != nil {
			// The cleanups of an ExtSession belong to the request from here on, so the
			// function scoped ones run before the response is written.
			req.ext.moveTo(&iv)
		}
		if err != nil {
			endErr = err
			p.fail(w, r, err)
		} else {
			p.respond(w, r, out, &iv)
		}
	}
	completed = true
}

// graphFor returns the dependency graph of the route for the current overrides.
// Overrides can change after Build (Override, ClearOverride), so the graph is
// compiled again when the generation changed. The generation is read before the
// graph is compiled (which reads the overrides): a change in between leaves the
// cached entry stamped with the older generation, so it is rebuilt, never trusted.
func (p *routePlan) graphFor() *planGraph {
	gen := p.app.overrides.Generation()
	if pg := p.graph.Load(); pg != nil && pg.gen == gen {
		return pg
	}
	g, probs := depgraph.CompileGraph(p.app.depRoute(p.rr))
	pg := &planGraph{gen: gen, g: g, probs: probs}
	// The handler's own input first (p.dep is set before the first call), then the
	// dependencies' (the root of the graph is the same input, so this is only what a
	// route without a graph needs).
	pg.needResp, pg.needBG = injectsOf(p.dep)
	if g != nil {
		// The injected values of every dependency, the root included (its Dep is the
		// plan's own).
		g.Walk(func(n *depgraph.Node) {
			pg.edges += len(n.Edges)
			if n.Dep != nil {
				r, b := injectsOf(n.Dep)
				pg.needResp = pg.needResp || r
				pg.needBG = pg.needBG || b
			}
		})
	}
	p.graph.Store(pg)
	return pg
}

// injectsOf reports whether the input struct d has a *Response and a
// *BackgroundTasks field.
func injectsOf(d *params.Dependant) (resp, bg bool) {
	for _, in := range d.Injects {
		switch in.Kind {
		case reflectx.InjectResponse:
			resp = true
		case reflectx.InjectBackgroundTasks:
			bg = true
		}
	}
	return resp, bg
}

// problemsError describes the definition errors that the overrides of the moment
// caused (a type that nothing provides any more, a scope violation).
func (pg *planGraph) problemsError(label string) error {
	var parts []string
	for _, pr := range pg.probs {
		switch {
		case pr.Err != nil:
			parts = append(parts, pr.Err.Error())
		case pr.Msg != "":
			parts = append(parts, pr.Msg)
		case pr.Typ != nil:
			parts = append(parts, "problem with type "+reflectx.TypeString(pr.Typ))
		default:
			parts = append(parts, fmt.Sprintf("dependency problem (kind %d)", pr.Kind))
		}
	}
	return errors.New("fastapi: " + label + ": the dependencies cannot be resolved with the current overrides: " + strings.Join(parts, "; "))
}

// buildInput builds the input struct of the request: the parameters, the body and
// the dependencies. It is the solver's entry (pipeline_solve.go). The contract:
//
//   - an error is one of the failures of params.BindInput (see there) or an error of a
//     provider, and stops the request;
//   - Errs are the 422 details of the whole tree, in FastAPI's order; In is
//     meaningful only when Errs is empty.
//
// A graph that does not compile with the current overrides (a definition error
// introduced by an Override made after Build) answers with a server error. A route
// without a dependency graph (the analysis of its input failed; Build reports that)
// binds only its own parameters.
func (p *routePlan) buildInput(ctx context.Context, pg *planGraph, req *Request, iv *injectValues) (params.BindResult, error) {
	if pg.g == nil {
		if len(pg.probs) > 0 {
			return params.BindResult{}, pg.problemsError(p.label)
		}
		o := p.bind
		// params takes the injected values as any: a nil pointer must stay a nil
		// interface so that the field keeps its zero value.
		var pv params.InjectValues
		pv.Request = req
		if iv.response != nil {
			pv.Response = iv.response
		}
		if iv.bg != nil {
			pv.Background = iv.bg
		}
		o.Inject = &pv
		return params.BindInput(req, p.dep, o)
	}
	return p.solve(ctx, pg, req, iv)
}
