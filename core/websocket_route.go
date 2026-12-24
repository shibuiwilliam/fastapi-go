package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The request pipeline of a WebSocket route (FastAPI: websocket_session and
// get_websocket_app in routing.py).
//
// FastAPI runs the whole connection inside the two exit stacks of the dependencies:
//
//	async with request_stack:                    # the dependencies of scope "request"
//	    async with function_stack:               # the dependencies of scope "function"
//	        solve the dependencies; raise WebSocketRequestValidationError on errors
//	        await endpoint(websocket, **values)  # the whole conversation
//
// and the exception handlers answer last. The same order here: the input struct and
// the dependencies are solved by the solver of the HTTP pipeline (pipeline_solve.go:
// the lifespan values, max_concurrency and the parallel branches all work), the
// handler runs for the whole connection, and then the function-scoped and the
// request-scoped cleanups run (in that order, each last to first) before the close
// that the error asks for is sent. There is no response, so the two scopes end
// together, when the handler returns; unlike an HTTP request nothing is left for a
// background goroutine.
//
// What an error of the handler or of a dependency does:
//
//   - *WebSocketException closes with its code and reason, and a
//     *WebSocketRequestValidationError with 1008 (policy violation) and the errors as
//     the JSON reason (webSocketClose). Before Accept the handshake is refused with 403
//     (uvicorn ignores code and reason then).
//   - A *WebSocketDisconnect (the client is gone: the handler returns what a receive or
//     send method returned) ends the connection without a report. FastAPI lets the
//     exception travel to the server, which logs it.
//   - Any other error, and a panic, reach the server-error layer, as for an HTTP route:
//     500 before Accept, and the transport dropped after it (uvicorn: no close frame).
//
// A WebSocket route has no body, no response and no background tasks: a *Request, or
// a *BackgroundTasks field, in the input of the route or of a dependency is a definition
// error that Build reports (FastAPI injects a BackgroundTasks whose tasks never run). A
// *Response field is injected and its headers and status are ignored, as in FastAPI.

// wsParams adapts a *WebSocket for the binder: a handshake has no body and no form.
type wsParams struct{ *WebSocket }

var errWebSocketNoBody = errors.New("fastapi: a WebSocket has no request body")

// FormData implements params.Request.
func (wsParams) FormData() (*datastructures.FormData, error) { return nil, errWebSocketNoBody }

// BodyBytes implements params.Request.
func (wsParams) BodyBytes() ([]byte, error) { return nil, errWebSocketNoBody }

// webSocketHandler compiles the WebSocket endpoint rr (FastAPI: APIWebSocketRoute).
// A definition error that only the compilation can find is returned; Build reports it.
func (a *App) webSocketHandler(rr *resolvedRoute) (http.Handler, error) {
	e := rr.entry
	p := &routePlan{
		app: a, rr: rr, entry: e, dep: rr.dep, label: e.label(), opFn: opFunction(e),
		endpoint: exceptions.EndpointContext{Function: e.funcName(), Path: "WS " + rr.pathFormat},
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
	p.bind = params.BindOptions{}
	pg := p.graphFor()
	if pg.g != nil {
		p.bind = pg.g.BindOptions()
	}
	if err := p.checkWebSocketInputs(pg); err != nil {
		return nil, err
	}
	return http.HandlerFunc(p.serveWebSocket), nil
}

// checkWebSocketInputs reports the injected values that a WebSocket route cannot
// have, in the input of the route and of its dependencies (route_params.go checks the
// route's own input at registration; this also sees the dependencies).
func (p *routePlan) checkWebSocketInputs(pg *planGraph) error {
	var msgs []string
	check := func(d *params.Dependant) {
		for _, in := range d.Injects {
			switch in.Kind {
			case reflectx.InjectRequest:
				msgs = append(msgs, fmt.Sprintf("%s: *fastapi.Request is only injected into HTTP routes; use fastapi.HTTPConnection (or *fastapi.WebSocket) in a WebSocket route", injectDesc(d, in)))
			case reflectx.InjectBackgroundTasks:
				msgs = append(msgs, fmt.Sprintf("%s: *fastapi.BackgroundTasks cannot be used in a WebSocket route: there is no response, so the tasks would never run", injectDesc(d, in)))
			}
		}
	}
	check(p.dep)
	if pg.g != nil {
		pg.g.Walk(func(n *depgraph.Node) {
			if n.Dep != nil && n.Dep != p.dep {
				check(n.Dep)
			}
		})
	}
	if len(msgs) == 0 {
		return nil
	}
	slices.Sort(msgs)
	msgs = slices.Compact(msgs)
	return fmt.Errorf("fastapi: %s: %s", p.label, strings.Join(msgs, "; "))
}

// serveWebSocket serves one connection (FastAPI: websocket_session's app).
func (p *routePlan) serveWebSocket(w http.ResponseWriter, r *http.Request) {
	ws := NewWebSocket(w, r)
	defer func() {
		// An error that goes to the server-error layer is answered there (a handshake
		// that is still open gets its 500 page, not the one that Abort writes).
		if v := recover(); v != nil {
			ws.abort(false)
			panic(v)
		}
		ws.Abort()
	}()
	ctx := r.Context()
	var iv injectValues
	err := p.connect(ctx, ws, &iv)
	if err == nil {
		return
	}
	if code, reason, ok := webSocketClose(err); ok {
		closeWebSocketWith(ctx, ws, code, reason)
		return
	}
	var wd *WebSocketDisconnect
	if errors.As(err, &wd) {
		return
	}
	panic(err)
}

// connect solves the input, runs the handler and then the cleanups of the dependencies
// that ran. The error is what the exception layer handles: that of the binding, of a
// dependency or of the handler, or the one that a cleanup left in its place. A panic
// goes through the cleanups too and is raised again (changed, if a cleanup changed it).
func (p *routePlan) connect(ctx context.Context, ws *WebSocket, iv *injectValues) (err error) {
	completed := false
	defer func() {
		v := recover()
		goexit := v == nil && !completed
		if len(iv.cleanups) == 0 {
			if v != nil {
				panic(v)
			}
			return
		}
		// A cleanup runs to completion even when the connection is gone.
		cctx := context.WithoutCancel(ctx)
		in := err
		switch {
		case v != nil:
			in = errorOf(v)
		case goexit:
			in = errGoexit
		}
		fnChanged, in := iv.unwind(cctx, true, in)
		reqChanged, in := iv.unwind(cctx, false, in)
		changed := fnChanged || reqChanged
		switch {
		case goexit:
			// Nothing will answer: the goroutine is going away.
			if changed {
				p.app.reportCleanup(ws.HTTPRequest(), in)
			}
		case v != nil && changed:
			panic(in)
		case v != nil:
			panic(v)
		default:
			err = in
		}
	}()
	pg := p.graphFor()
	if pg.needResp {
		// FastAPI hands a Response to a WebSocket route as well; nothing sends it.
		iv.response = &responses.Response{Headers: http.Header{}}
	}
	obs := observerIn(conninfo.Of(ws.HTTPRequest()))
	if obs != nil {
		if d := obs.Data(); d != nil {
			d.WebSocket = ws
		}
	}
	res, err := observeOp(ctx, obs, TelemetryOperationDependencies, p.opFn, func(c context.Context) (params.BindResult, error) {
		return p.buildWebSocketInput(c, pg, ws, iv)
	})
	if obs != nil {
		p.recordInput(obs, &res, err)
	}
	switch {
	case err != nil:
	case len(res.Errs) > 0:
		e := exceptions.NewWebSocketRequestValidationError(res.Errs)
		e.Endpoint = p.endpoint
		if obs != nil {
			obs.ValidationFailed(ctx, e)
		}
		err = e
	default:
		_, err = observeOp(ctx, obs, TelemetryOperationEndpoint, p.opFn, func(c context.Context) (struct{}, error) {
			return struct{}{}, p.entry.wsCall(c, ws, res.In.Addr().Interface())
		})
	}
	completed = true
	return err
}

// buildWebSocketInput is buildInput for a handshake: no body is read, and the
// WebSocket is what the input struct and the dependencies get for their
// *WebSocket and HTTPConnection fields.
func (p *routePlan) buildWebSocketInput(ctx context.Context, pg *planGraph, ws *WebSocket, iv *injectValues) (params.BindResult, error) {
	if pg.g == nil {
		if len(pg.probs) > 0 {
			return params.BindResult{}, pg.problemsError(p.label)
		}
		o := p.bind
		var pv params.InjectValues
		pv.WebSocket = ws
		if iv.response != nil {
			pv.Response = iv.response
		}
		o.Inject = &pv
		return params.BindInputWith(wsParams{ws}, p.dep, nil, o), nil
	}
	s := solver{ctx: ctx, req: wsParams{ws}, conn: ws, opts: pg.g.BindOptions(), life: p.app.lifespan.deps.Load(), gen: pg.gen}
	s.inj.WebSocket = ws
	return p.solveWith(&s, pg, iv)
}

// webSocketClose is the close that err asks for (see webSocketCloseFor, which this
// differs from in the reason of a validation error: the JSON of the errors is made
// to fit the 123 bytes of a close frame, see validationReason).
func webSocketClose(err error) (code int, reason string, ok bool) {
	var ve *exceptions.WebSocketRequestValidationError
	if errors.As(err, &ve) {
		return 1008, validationReason(ve.Errors()), true
	}
	return webSocketCloseFor(err)
}

// inputTooBig reports, without encoding it, whether v surely needs more than the
// frame: a string longer than it, or a list or map with more elements than 61 (an
// element takes 2 bytes at least).
func inputTooBig(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return len(x) > maxCloseReason
	case []byte:
		return len(x) > maxCloseReason
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() > maxCloseReason/2
	case reflect.String:
		return rv.Len() > maxCloseReason
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return false
		}
		return inputTooBig(rv.Elem().Interface())
	}
	return false
}

// maxCloseReason is the most that a close frame can carry as the reason (RFC 6455
// §5.5: 125 bytes of control frame payload, 2 of them the code).
const maxCloseReason = 123

// validationReason is the close reason of a WebSocketRequestValidationError (FastAPI:
// reason=jsonable_encoder(exc.errors())). FastAPI hands the list to the server as it
// is, which cannot put it in a frame; here the reason is the JSON of the errors,
// made to fit maxCloseReason bytes while it stays valid JSON:
//
//  1. every error as pydantic reports it ({"type","loc","msg","input","ctx"});
//  2. every error without its input and ctx;
//  3. every error with only its type and loc;
//  4. as many of the first errors as fit, in the slimmest form (the one that fits
//     most); [] when not even one does.
func validationReason(errs []schema.ErrorDetail) string {
	if len(errs) == 0 {
		return "[]"
	}
	type slim struct {
		Type string     `json:"type"`
		Loc  schema.Loc `json:"loc"`
		Msg  string     `json:"msg"`
	}
	type mini struct {
		Type string     `json:"type"`
		Loc  schema.Loc `json:"loc"`
	}
	enc := func(v any) string {
		b, err := schema.AppendJSONable(nil, v)
		if err != nil {
			return ""
		}
		return string(b)
	}
	fits := func(s string) bool { return s != "" && len(s) <= maxCloseReason }
	// The full form is only tried when it can fit: an error is at least 40 bytes in it, and an
	// input that is longer than the frame is not encoded at all (a large body that failed
	// validation must not be serialised to be thrown away).
	if len(errs) <= 3 && !slices.ContainsFunc(errs, func(e schema.ErrorDetail) bool { return inputTooBig(e.Input) }) {
		if s := enc(errs); fits(s) {
			return s
		}
	}
	// A prefix of the list is enough to decide for the later forms: at most as many
	// errors as could fit even in the shortest form ("{"type":"","loc":[]}," is 19 bytes).
	const most = maxCloseReason/19 + 1
	slims := make([]slim, 0, min(len(errs), most))
	mins := make([]mini, 0, cap(slims))
	for _, e := range errs {
		slims = append(slims, slim{e.Type, e.Loc, e.Msg})
		mins = append(mins, mini{e.Type, e.Loc})
		if len(slims) == cap(slims) {
			break
		}
	}
	whole := len(errs) == len(slims)
	if whole {
		if s := enc(slims); fits(s) {
			return s
		}
		if s := enc(mins); fits(s) {
			return s
		}
	}
	for k := len(slims); k >= 1; k-- {
		if s := enc(slims[:k]); fits(s) {
			return s
		}
		if s := enc(mins[:k]); fits(s) {
			return s
		}
	}
	return "[]"
}
