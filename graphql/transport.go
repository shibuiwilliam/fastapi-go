package graphql

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The HTTP transport of a mounted schema (docs/design/graphql.md 8.6): GraphQL over
// HTTP, 2024 version (G-5). The handlers are API routes registered by Mount; they take
// the *fastapi.Request, read the GraphQL request out of it, and answer with a
// *fastapi.Response.

// httpIn is the input of the handlers: the request, which the framework injects.
type httpIn struct {
	Req *fastapi.Request
}

// mount is one mounting of a schema: the bridge to the App's dependencies, and the
// options.
type mount struct {
	b   *bridge
	s   *Schema
	cfg mountConfig
	// graphiql serves the GraphiQL page of a GET that asks for HTML (P10-07); nil
	// until then.
	graphiql func(req *fastapi.Request) (any, bool)
}

const preflightHeaderList = "GraphQL-Require-Preflight, Apollo-Require-Preflight, X-Apollo-Operation-Name"

var preflightHeaders = []string{"GraphQL-Require-Preflight", "Apollo-Require-Preflight", "X-Apollo-Operation-Name"}

// graphiqlOn reports whether the GraphiQL page is served: GraphiQL(true), or by default
// while introspection is on.
func (c *mountConfig) graphiqlOn() bool {
	if c.graphiql != nil {
		return *c.graphiql
	}
	return !c.introspectionOff
}

// ---- GET ------------------------------------------------------------------------

// handleGET answers a GET (Strawberry: handle_http_get): GraphiQL for a browser that
// asks for HTML, else a query in the query string.
func (m *mount) handleGET(ctx context.Context, in httpIn) (any, error) {
	req := in.Req
	accept := req.Header.Get("Accept")
	values := req.URL.Query()
	if values.Get("query") == "" && m.graphiql != nil && m.cfg.graphiqlOn() && acceptsHTML(accept) {
		if page, ok := m.graphiql(req); ok {
			return page, nil
		}
	}
	if !m.cfg.allowGET {
		return nil, fastapi.NewHTTPException(http.StatusNotFound, nil)
	}
	media := chooseMedia(accept, m.cfg.sse)
	if media == mediaNone {
		if values.Get("query") != "" || !acceptsHTML(accept) {
			return notAcceptable(), nil
		}
		media = mediaJSON // a browser that asked for GraphiQL, which is not served: say what is missing
	}
	p, herr := parseGetParams(values)
	if herr != nil {
		return herr.response(), nil
	}
	return m.single(ctx, req, p, media, true)
}

// ---- POST -----------------------------------------------------------------------

// handlePOST answers a POST (Strawberry: handle_http_post): a JSON body, a raw GraphQL
// document, or a multipart upload.
func (m *mount) handlePOST(ctx context.Context, in httpIn) (any, error) {
	req := in.Req
	media := chooseMedia(req.Header.Get("Accept"), m.cfg.sse)
	if media == mediaNone {
		return notAcceptable(), nil
	}
	mt, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil {
		return unsupportedMedia(), nil
	}
	if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
		return unsupportedMedia(), nil
	}
	switch mt {
	case "application/json":
		body, err := req.BodyBytes()
		if err != nil {
			return nil, err
		}
		v, herr := parseJSONBody(body)
		if herr != nil {
			return herr.response(), nil
		}
		return m.operations(ctx, req, v, media)
	case "application/graphql":
		body, err := req.BodyBytes()
		if err != nil {
			return nil, err
		}
		values := req.URL.Query()
		p, herr := parseGetParams(values)
		if herr != nil {
			return herr.response(), nil
		}
		p.query, p.hasQuery = string(body), len(body) > 0
		return m.single(ctx, req, p, media, false)
	case "multipart/form-data":
		return m.upload(ctx, req, media)
	}
	return unsupportedMedia(), nil
}

// upload is a multipart request of graphql-multipart-request-spec.
func (m *mount) upload(ctx context.Context, req *fastapi.Request, media mediaType) (any, error) {
	if !m.hasUpload() {
		return unsupportedMedia(), nil
	}
	if m.cfg.uploadCSRF && !hasPreflightHeader(req.Header) {
		return badRequest("Missing a header that triggers a CORS preflight request. " +
			"Provide a non-empty value for one of the headers: " + preflightHeaderList + ".").response(), nil
	}
	form, err := req.FormData()
	if err != nil {
		return nil, err
	}
	opsText, ok := form.Value("operations")
	if !ok {
		return badRequest("Missing multipart field 'operations'").response(), nil
	}
	mapText, ok := form.Value("map")
	if !ok {
		return badRequest("Missing multipart field 'map'").response(), nil
	}
	ops, herr := parseJSONBody([]byte(opsText))
	if herr != nil {
		return badRequest("Invalid operations: " + herr.msg).response(), nil
	}
	if _, _, herr := decodeOperations(ops, m.cfg.batching); herr != nil {
		return badRequest("Invalid operations: " + herr.msg).response(), nil
	}
	mv, herr := parseJSONBody([]byte(mapText))
	if herr != nil {
		return badRequest("Invalid map: " + herr.msg).response(), nil
	}
	if herr := applyUploadMap(ops, mv, form.File); herr != nil {
		return herr.response(), nil
	}
	return m.operations(ctx, req, ops, media)
}

// hasUpload reports whether the schema has the Upload scalar, the only reason to accept
// a multipart body.
func (m *mount) hasUpload() bool {
	sm := m.s.model()
	return sm != nil && sm.Def("Upload") != nil
}

func hasPreflightHeader(h http.Header) bool {
	for _, name := range preflightHeaders {
		if h.Get(name) != "" {
			return true
		}
	}
	return false
}

// ---- operations -----------------------------------------------------------------

// operations runs the operation or the batch that a parsed JSON body holds.
func (m *mount) operations(ctx context.Context, req *fastapi.Request, body any, media mediaType) (any, error) {
	ops, batch, herr := decodeOperations(body, m.cfg.batching)
	if herr != nil {
		return herr.response(), nil
	}
	if batch && media == mediaSSE {
		return badRequest("A batch is not supported over graphql-sse").response(), nil
	}
	if !batch {
		p, herr := paramsFromValue(ops[0])
		if herr != nil {
			return herr.response(), nil
		}
		return m.single(ctx, req, p, media, false)
	}
	return m.batch(ctx, req, ops)
}

// single runs one operation and writes its result.
func (m *mount) single(ctx context.Context, req *fastapi.Request, p gqlParams, media mediaType, get bool) (any, error) {
	if media == mediaSSE {
		return m.sse(ctx, req, p, get)
	}
	if resp, herr := m.resolveQuery(ctx, &p); herr != nil {
		return herr.response(), nil
	} else if resp != nil {
		return respond(resp, media, get), nil
	}
	resp, err := m.b.execute(ctx, req, m.execRequest(p, get))
	if err != nil {
		return nil, err
	}
	return respond(resp, media, get), nil
}

func (m *mount) execRequest(p gqlParams, get bool) exec.Request {
	r := exec.Request{Query: p.query, OperationName: p.operationName, Variables: p.variables}
	if get {
		r.AllowedOperations = []model.Op{model.OpQuery} // a mutation over GET is refused
	}
	return r
}

// batch runs the operations of a batch in parallel, each in its own session, and
// answers the array of their results.
func (m *mount) batch(ctx context.Context, req *fastapi.Request, ops []any) (any, error) {
	// Invariant: every session is opened, one after the other on this goroutine, before
	// the first operation runs. Opening a session (core.NewExtSession) builds the lazily
	// cached parts of the request (headers, query, cookies, state, URLs) the first time,
	// which is not safe to do from several goroutines; the executions that follow run in
	// parallel and only read them. Do not start an operation while others are still
	// being opened.
	type slot struct {
		resp *exec.Response
		op   *httpOp
		p    gqlParams
		herr *httpError
	}
	slots := make([]slot, len(ops))
	finishAll := func() {
		for i := range slots {
			if slots[i].op != nil {
				slots[i].op.finish()
			}
		}
	}
	for i, v := range ops {
		p, herr := paramsFromValue(v)
		if herr != nil {
			slots[i].herr = herr
			continue
		}
		slots[i].p = p
		op, err := m.b.openHTTP(ctx, req)
		if err != nil {
			finishAll()
			return nil, err
		}
		slots[i].op = op
	}

	var (
		wg       sync.WaitGroup
		panicMu  sync.Mutex
		panicVal any
	)
	for i := range slots {
		s := &slots[i]
		if s.op == nil {
			continue
		}
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil { // http.ErrAbortHandler of a resolver
					panicMu.Lock()
					panicVal = r
					panicMu.Unlock()
				}
				s.op.finish()
			}()
			resp, herr := m.resolveQuery(ctx, &s.p)
			switch {
			case herr != nil:
				s.herr = herr
			case resp != nil:
				s.resp = resp
			default:
				s.resp = s.op.run(m.execRequest(s.p, false))
			}
		})
	}
	wg.Wait()
	if panicVal != nil {
		panic(panicVal)
	}

	out := []byte{'['}
	for i := range slots {
		if i > 0 {
			out = append(out, ',')
		}
		resp := slots[i].resp
		if slots[i].herr != nil {
			resp = &exec.Response{Errors: []*exec.ResponseError{{Message: slots[i].herr.msg}}}
		} else {
			_ = refuseOperation(resp, false) // the wording of a subscription, as for a single operation
		}
		out = resp.AppendJSON(out)
	}
	out = append(out, ']')
	return fastapi.NewResponse(http.StatusOK, out, mimeJSON), nil
}

// ---- responses ------------------------------------------------------------------

const notAcceptableMessage = "Not acceptable: this endpoint answers with application/graphql-response+json or application/json"

// respond writes the result of an operation (8.6.2): errors, data, extensions; the
// status is 200 whenever the operation ran, and for a request error (no data) 400 if
// the client accepts application/graphql-response+json, else 200.
func respond(resp *exec.Response, media mediaType, get bool) *fastapi.Response {
	if herr := refuseOperation(resp, get); herr != nil {
		return herr.response()
	}
	status := http.StatusOK
	ct := mimeJSON
	if media == mediaGraphQL {
		ct = mimeGraphQL + "; charset=utf-8"
		if !resp.HasData {
			status = http.StatusBadRequest
		}
	}
	return fastapi.NewResponse(status, resp.AppendJSON(nil), ct)
}

// refuseOperation rewrites the request error that the executor answers for an operation
// type that this transport does not run, so that the wording does not depend on the
// executor's: a mutation over GET becomes the 405 error that it returns, a subscription
// gets the message of 8.6.2 in place (the executor's message, a request error with the
// code BAD_REQUEST and no data, is replaced; the 200 or 400 status is the caller's).
func refuseOperation(resp *exec.Response, get bool) *httpError {
	if resp.HasData || len(resp.Errors) != 1 {
		return nil
	}
	e := resp.Errors[0]
	if code, _ := e.Extensions["code"].(string); code != exec.CodeBadRequest {
		return nil
	}
	switch resp.OperationType {
	case "mutation":
		if get {
			return &httpError{status: http.StatusMethodNotAllowed,
				msg:    "Can only perform a mutation operation from a POST request.",
				header: http.Header{"Allow": {http.MethodPost}}}
		}
	case "subscription":
		e.Message = "Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse)."
	}
	return nil
}

// response is the answer to a failure of the HTTP request: {"errors":[{"message":...}]}.
func (e *httpError) response() *fastapi.Response {
	body := append([]byte(`{"errors":[{"message":`), jsonx.AppendString(nil, e.msg)...)
	body = append(body, `}]}`...)
	r := fastapi.NewResponse(e.status, body, mimeJSON)
	if len(e.header) > 0 {
		r.Headers = e.header
	}
	return r
}

func notAcceptable() *fastapi.Response {
	return (&httpError{status: http.StatusNotAcceptable, msg: notAcceptableMessage}).response()
}

func unsupportedMedia() *fastapi.Response {
	return (&httpError{status: http.StatusUnsupportedMediaType, msg: "Unsupported media type"}).response()
}
