package core

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The request pipeline of an API route (FastAPI: get_request_handler, whose app()
// is the function that a Starlette Route serves; CLAUDE.md §4.3, the "Route" box):
//
//	bind        read the body once, then the path, query, header, cookie and body
//	            parameters into the input struct (bind*.go)       [P2-06, P2-07]
//	solve       resolve the dependencies of the input struct      [P3-03, see buildInput]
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
	// planSeq: Out is an iter.Seq (outSeq); streaming is P5-06.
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
	// bind are the route-level options of the binder (the injected values are the
	// request's).
	bind params.BindOptions
	// status is the route's Status option, 0 when not set.
	status int
	kind   planKind
	// needResp and needBG: the input struct has a *Response / *BackgroundTasks field,
	// so the request gets one.
	needResp, needBG bool
	// boxResponder is set when Out is a non-pointer type whose pointer implements
	// Responder (a JSONResponse returned by value): the value is boxed to its pointer.
	boxResponder reflect.Type
	// model is the response model; nil means no response model (jsonable encoder).
	model *respModel
	// class is the response class that renders a result that is not a Responder.
	class *classPlan
	// endpoint identifies the route in ResponseValidationError.
	endpoint exceptions.EndpointContext
	// graph caches the compiled dependency graph of the route for one generation of
	// the App's overrides (see graphFor).
	graph atomic.Pointer[planGraph]
}

// planGraph is the dependency graph of a route compiled for one generation of the
// overrides. g is nil, without problems, for a route that has nothing to resolve,
// and nil with problems when the route has a definition error that only shows with
// the overrides as they are now.
type planGraph struct {
	gen   uint64
	g     *depgraph.Graph
	probs []depgraph.Problem
}

// newRoutePlan compiles rr. An error is a definition error that Build reports.
func (a *App) newRoutePlan(rr *resolvedRoute) (*routePlan, error) {
	e := rr.entry
	p := &routePlan{
		app: a, rr: rr, entry: e, dep: rr.dep, label: e.label(), status: rr.status,
		endpoint: exceptions.EndpointContext{Function: e.funcName(), Path: e.label()},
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
	for _, in := range p.dep.Injects {
		switch in.Kind {
		case reflectx.InjectResponse:
			p.needResp = true
		case reflectx.InjectBackgroundTasks:
			p.needBG = true
		}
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
// the background tasks). buildInput hands them to params.BindInput as
// params.InjectValues.
type injectValues struct {
	request  *Request
	response *responses.Response
	bg       *responses.BackgroundTasks
}

// ServeHTTP runs the pipeline for one request (FastAPI: the app function of
// get_request_handler).
func (p *routePlan) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req := NewRequest(r)
	var iv injectValues
	iv.request = req
	if p.needResp {
		// FastAPI: the sub-response of solve_dependencies, a Response without a status.
		iv.response = &responses.Response{Headers: http.Header{}}
	}
	if p.needBG {
		iv.bg = responses.NewBackgroundTasks()
	}

	// The body is read before any dependency runs (FastAPI order), so a body that
	// cannot be read or parsed answers before anything else is looked at.
	res, err := p.buildInput(req, &iv)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	if len(res.Errs) > 0 {
		p.fail(w, r, &requestValidationError{errs: res.Errs, body: res.Body.Value(), endpoint: p.endpoint})
		return
	}

	out, err := p.entry.call(r.Context(), res.In.Addr().Interface())
	if err != nil {
		p.fail(w, r, err)
		return
	}
	p.respond(w, r, out, &iv)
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
	p.graph.Store(pg)
	return pg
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

// buildInput builds the input struct of the request: the parameters and the body
// (params.BindInput) and, once P3-03 exists, the dependencies. It is the extension point
// of the solver: P3-03 replaces the body with "read the body once (readBody with
// g.media and g.lenient), bind the root with params.BindInputWith, run the nodes",
// keeping the contract:
//
//   - an error is one of the failures of params.BindInput (see there) or an error of a
//     provider, and stops the request;
//   - Errs are the 422 details of the whole tree, in FastAPI's order; In is
//     meaningful only when Errs is empty.
//
// Two rules for the solver (review of P3-02):
//
//   - FastAPI solves a dependency once per use, recursively: even when its value is
//     cached, the parameter errors of its sub-dependencies are reported for every
//     use (dependencies/utils.py, solve_dependencies). Walk g.root's edges per use
//     instead of visiting g.nodes once each.
//   - The cache is keyed by the node's key (the type, the security scopes and the
//     computed scope), not by the node.
//
// A graph that does not compile with the current overrides (a definition error
// introduced by an Override made after Build) answers with a server error.
func (p *routePlan) buildInput(req *Request, iv *injectValues) (params.BindResult, error) {
	pg := p.graphFor()
	if pg.g == nil && len(pg.probs) > 0 {
		return params.BindResult{}, pg.problemsError(p.label)
	}
	o := p.bind
	if pg.g != nil {
		o = pg.g.BindOptions()
	}
	// params takes the injected values as any: a nil pointer must stay a nil
	// interface so that the field keeps its zero value.
	var pv params.InjectValues
	if iv.request != nil {
		pv.Request = iv.request
	}
	if iv.response != nil {
		pv.Response = iv.response
	}
	if iv.bg != nil {
		pv.Background = iv.bg
	}
	o.Inject = &pv
	return params.BindInput(req, p.dep, o)
}
