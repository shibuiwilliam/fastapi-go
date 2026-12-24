package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"syscall"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Building the response of a handler result (FastAPI: the part of
// get_request_handler after the endpoint ran, serialize_response and
// _build_response_args). docs/design/api.md §6 is the contract:
//
//   - A result that is a Responder is written as is (FastAPI: isinstance(raw_response,
//     Response)). The injected *Response is not merged into it, its status is not
//     applied; the request's BackgroundTasks become its Background if it has none.
//   - Otherwise the result is validated and serialized by the response model (when
//     there is one), the status is the injected Response's, else the route's, else
//     200, the headers and cookies of the injected Response are added after the
//     response class's own, and the body is dropped for 1xx, 204, 205 and 304.

// respMode says what the response model does to a result.
type respMode uint8

const (
	// respDirect: the result already has the model's type and the type has no
	// constraint or Validate hook; it is serialized as it is (no validation cost).
	respDirect respMode = iota + 1
	// respValidate: the result has the model's type, which has constraints or a
	// Validate hook; the result is validated, then serialized as it is.
	respValidate
	// respConvert: the result is another type (a parent model, any, a map); it is
	// validated into the model and the model value is serialized (the data filter of
	// FastAPI's response_model).
	respConvert
)

// respModel is the response model of a route.
type respModel struct {
	typ  reflect.Type // the model type, a top-level pointer removed
	mode respMode
	// dec validates into typ; nil in respDirect unless Out is a pointer, whose nil
	// is reported through it.
	dec *schema.Decoder
	// ptrOut: Out is *T, so a nil result is not a T (docs/design/api.md §6).
	ptrOut bool
	// opts are the dump options of the route (include, exclude, exclude_unset,
	// exclude_defaults, exclude_none, and Python's float format for an explicit
	// response class); nil when there are none. One DumpSettings, so a call is
	// allocation free.
	opts []schema.DumpOption
}

// classKind is how a response class renders a result that is not a Responder.
type classKind uint8

const (
	// classJSON renders JSON: the default (no response class) and JSONResponse.
	classJSON classKind = iota + 1
	// classText renders a string: HTMLResponse and PlainTextResponse.
	classText
	// classRaw renders a string or bytes: Response.
	classRaw
	// classCustom renders with ResponseClassInfo.Render.
	classCustom
	// classNone cannot render a value (StreamingResponse and EventSourceResponse,
	// and the classes that embed them, need an iter.Seq: pipeline_stream.go).
	classNone
)

// classPlan is the compiled response class of a route.
type classPlan struct {
	kind classKind
	name string
	// explicit: a response class was set (FastAPI: not a DefaultPlaceholder). With a
	// response model, JSON is then written the way json.dumps writes floats.
	explicit bool
	// contentType is the complete Content-Type value ("" for none).
	contentType string
	render      func(status int, content any) (responses.Responder, error)
	// streaming: the class is StreamingResponse or embeds it (a raw stream is sent
	// with it).
	streaming bool
}

var (
	jsonResponseType      = reflect.TypeFor[responses.JSONResponse]()
	htmlResponseType      = reflect.TypeFor[responses.HTMLResponse]()
	plainTextResponseType = reflect.TypeFor[responses.PlainTextResponse]()
	responseType          = reflect.TypeFor[responses.Response]()
	streamingResponseType = reflect.TypeFor[responses.StreamingResponse]()
)

// compileClass resolves the response class of a route.
func compileClass(t reflect.Type) (*classPlan, error) {
	if t == nil {
		return &classPlan{kind: classJSON, contentType: "application/json"}, nil
	}
	base := t
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	c := &classPlan{explicit: true, name: base.Name()}
	switch base {
	case jsonResponseType:
		c.kind, c.contentType = classJSON, "application/json"
		return c, nil
	case htmlResponseType:
		c.kind, c.contentType = classText, responses.MediaTypeHeader("text/html")
		return c, nil
	case plainTextResponseType:
		c.kind, c.contentType = classText, responses.MediaTypeHeader("text/plain")
		return c, nil
	case responseType:
		c.kind = classRaw
		return c, nil
	case streamingResponseType:
		c.kind, c.streaming = classNone, true
		return c, nil
	case eventSourceType:
		c.kind = classNone
		return c, nil
	}
	rc, ok := reflect.New(base).Interface().(responses.ResponseClassType)
	if !ok {
		return nil, fmt.Errorf("the response class %s does not implement ResponseClassType", reflectx.TypeString(t))
	}
	info := rc.ResponseClass()
	c.contentType = responses.MediaTypeHeader(info.MediaType)
	switch {
	case embedsStruct(base, streamingResponseType, map[reflect.Type]bool{}):
		// A user-defined class that embeds StreamingResponse (FastAPI: a subclass).
		c.kind, c.streaming = classNone, true
	case isEventSourceClass(base):
		c.kind = classNone
	case info.Render != nil:
		c.kind, c.render = classCustom, info.Render
	case isJSONMediaType(info.MediaType):
		// A class that embeds JSONResponse and only changes the media type
		// (FastAPI: class X(JSONResponse): media_type = ...).
		c.kind = classJSON
	case strings.HasPrefix(info.MediaType, "text/"):
		c.kind = classText
	default:
		return nil, fmt.Errorf("the response class %s has no Render function and its media type %q is neither JSON nor text",
			reflectx.TypeString(t), info.MediaType)
	}
	return c, nil
}

func isJSONMediaType(mt string) bool {
	mt, _, _ = strings.Cut(mt, ";")
	mt = strings.ToLower(strings.TrimSpace(mt))
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// compileResponse decides the response class and the response model of the plan.
func (p *routePlan) compileResponse() error {
	c, err := compileClass(p.rr.common.responseClass)
	if err != nil {
		return fmt.Errorf("fastapi: %s: %w", p.label, err)
	}
	p.class = c
	if c.kind == classNone && p.kind == planModel {
		// StreamingResponse and EventSourceResponse (and the classes that embed them) render
		// a stream; a handler that returns a struct, slice, map or scalar cannot use them.
		// (A handler that returns any or a Responder can: its value may be a response.)
		return fmt.Errorf("fastapi: %s: the response class %s renders a stream: the handler must return an iter.Seq, an iter.Seq2, a channel or a Responder, not %s",
			p.label, c.name, reflectx.TypeString(p.entry.out.typ))
	}
	if p.kind == planSeq {
		// A stream has no response model: its items are validated one by one
		// (pipeline_stream.go).
		return p.compileStream()
	}
	t := p.rr.responseModel
	if t == nil || p.kind == planResponder {
		// A Responder result is never validated.
		return nil
	}
	m, err := p.newRespModel(t)
	if err != nil {
		return fmt.Errorf("fastapi: %s: response model %s: %w", p.label, reflectx.TypeString(t), err)
	}
	p.model = m
	return nil
}

func (p *routePlan) newRespModel(t reflect.Type) (*respModel, error) {
	return p.buildModel(t, p.entry.out.typ, p.kind == planModel)
}

// buildModel compiles the model t. out is the type of the values that are
// validated against it; same says that they have the model's own type (a result
// of Out, or an item of a stream), so that the check can be skipped or done
// without a conversion.
func (p *routePlan) buildModel(t, out reflect.Type, same bool) (*respModel, error) {
	node, err := schema.Compile(t)
	if err != nil {
		return nil, err
	}
	m := &respModel{typ: t, mode: respConvert}
	if same {
		m.ptrOut = out.Kind() == reflect.Pointer
		if derefType(out) == t {
			m.mode = respDirect
			if hasChecks(node, map[*schema.Type]bool{}) {
				m.mode = respValidate
			}
		}
	}
	if m.mode != respDirect || m.ptrOut {
		if m.dec, err = node.Decoder(); err != nil {
			return nil, err
		}
	}
	cfg := p.entry.cfg
	var dopts []schema.DumpOption
	if cfg.excludeUnset {
		dopts = append(dopts, schema.ExcludeUnset(true))
	}
	if cfg.excludeDefaults {
		dopts = append(dopts, schema.ExcludeDefaults(true))
	}
	if cfg.excludeNone {
		dopts = append(dopts, schema.ExcludeNone(true))
	}
	if len(cfg.include) > 0 {
		dopts = append(dopts, schema.Include(cfg.include...))
	}
	if len(cfg.exclude) > 0 {
		dopts = append(dopts, schema.Exclude(cfg.exclude...))
	}
	if p.class.explicit {
		dopts = append(dopts, schema.PythonFloats())
	}
	if len(dopts) > 0 {
		m.opts = []schema.DumpOption{schema.NewDumpSettings(dopts...)}
	}
	// Warm the encoder cache, so that the first request does not pay for it. A
	// failure is not reported: it may be the zero value that cannot be written.
	if same {
		_, _ = schema.AppendJSON(nil, reflect.Zero(out).Interface())
	}
	return m, nil
}

// hasChecks reports whether a value of type t can violate something the type
// declares: a constraint tag, an enum tag or a Validate method, anywhere in it.
// Only such types are validated when the result has the model's own type; the
// others cannot be wrong, so they cost nothing.
func hasChecks(t *schema.Type, seen map[*schema.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if t.Constraints != nil || t.Literal != nil || t.Hooks.Validate || t.Enum != nil {
		return true
	}
	if hasChecks(t.Elem, seen) || hasChecks(t.Key, seen) {
		return true
	}
	for _, f := range t.Fields {
		if hasChecks(f.Type, seen) {
			return true
		}
	}
	return false
}

// bodyBufs holds the buffers that JSON bodies are serialized into.
var bodyBufs = sync.Pool{New: func() any { b := make([]byte, 0, 1024); return &b }}

const maxPooledBody = 256 << 10

func getBodyBuf() *[]byte {
	bp := bodyBufs.Get().(*[]byte)
	*bp = (*bp)[:0]
	return bp
}

func putBodyBuf(bp *[]byte) {
	if cap(*bp) <= maxPooledBody {
		bodyBufs.Put(bp)
	}
}

// respond writes the response for the handler result out.
func (p *routePlan) respond(w http.ResponseWriter, r *http.Request, out any, iv *injectValues) {
	switch p.kind {
	case planResponder, planAny:
		if resp, ok := p.responderOf(out); ok {
			p.writeResponder(w, r, resp, iv)
			return
		}
		if p.kind == planResponder {
			panic(fmt.Errorf("fastapi: %s: the handler returned a nil Responder", p.label))
		}
	case planSeq:
		p.respondStream(w, r, out, iv)
		return
	}

	status := p.status
	if iv.response != nil && iv.response.StatusCode != 0 {
		status = iv.response.StatusCode
	}
	o := responses.Outgoing{Status: status, ContentType: p.class.contentType, Background: iv.bg}
	if iv.response != nil {
		o.Headers = iv.response.Headers
	}
	if status != 0 && !bodyAllowedForStatus(status) && p.model == nil {
		// Nothing to validate and nothing to send. The headers of the class stay
		// (FastAPI sends Content-Type: application/json with a 204).
		p.writeOutgoing(w, r, &o, iv)
		return
	}

	obs := observerIn(iv.request.info())
	switch p.class.kind {
	case classJSON:
		bp := getBodyBuf()
		defer putBodyBuf(bp)
		b, err := observeOp(r.Context(), obs, TelemetryOperationSerialization, p.opFn, func(context.Context) ([]byte, error) {
			return p.encodeJSON(*bp, out)
		})
		if err != nil {
			panic(err)
		}
		*bp = b
		o.Body = b
		p.writeOutgoing(w, r, &o, iv)
	case classText, classRaw:
		v, err := observeOp(r.Context(), obs, TelemetryOperationSerialization, p.opFn, func(context.Context) (any, error) {
			return p.value(out)
		})
		if err != nil {
			panic(err)
		}
		switch s := v.(type) {
		case string:
			o.Text = s
		case []byte:
			o.Body = s
		default:
			panic(fmt.Errorf("fastapi: %s: a route with the response class %s must return a string (or []byte), not %s",
				p.label, p.class.name, reflectx.TypeString(reflect.TypeOf(v))))
		}
		p.writeOutgoing(w, r, &o, iv)
	case classCustom:
		content, err := observeOp(r.Context(), obs, TelemetryOperationSerialization, p.opFn, func(context.Context) (any, error) {
			return p.jsonValue(out)
		})
		if err != nil {
			panic(err)
		}
		resp, err := p.class.render(max(status, 0), content)
		if err != nil {
			panic(fmt.Errorf("fastapi: %s: rendering the response class %s: %w", p.label, p.class.name, err))
		}
		if resp == nil {
			panic(fmt.Errorf("fastapi: %s: the response class %s rendered no response", p.label, p.class.name))
		}
		if len(o.Headers) > 0 {
			resp = headerResponder{resp, o.Headers}
		}
		p.writeResponder(w, r, resp, iv)
	default:
		panic(fmt.Errorf("fastapi: %s: the response class %s cannot render the handler's result (it needs an iter.Seq, an iter.Seq2 or a channel)",
			p.label, p.class.name))
	}
}

// writeOutgoing writes a response the pipeline built itself. The background tasks
// are handed to the after-response sink, so they run after the handler returned.
func (p *routePlan) writeOutgoing(w http.ResponseWriter, r *http.Request, o *responses.Outgoing, iv *injectValues) {
	var st *afterState
	if o.Background != nil && len(responses.Tasks(o.Background)) > 0 {
		st, r = withAfterState(r)
	}
	if err := checkFinalStatus(o.Status); err != nil {
		panic(err)
	}
	// The response is built: the function-scoped cleanups run before it is written.
	iv.beforeSend(r.Context())
	if err := responses.WriteOut(w, r, o); err != nil {
		// The status was checked, so this is a write (or flush) that failed: the
		// client is gone.
		p.writeFailed(w, r, st, errTransport{err}, iv)
		return
	}
	p.app.runAfter(r, st, iv)
}

// writeResponder writes a Responder result and attaches the request's background
// tasks to it (FastAPI: raw_response.background = solved_result.background_tasks
// when the response has none).
func (p *routePlan) writeResponder(w http.ResponseWriter, r *http.Request, resp responses.Responder, iv *injectValues) {
	bg := iv.bg
	resp, handled := attachBackground(resp, bg)
	var st *afterState
	if bgOf(resp) != nil || (bg != nil && len(responses.Tasks(bg)) > 0) {
		st, r = withAfterState(r)
	}
	// The response is built: the function-scoped cleanups run before it is written.
	iv.beforeSend(r.Context())
	err := resp.WriteResponse(w, r)
	if err == nil && !handled && bg != nil && len(responses.Tasks(bg)) > 0 {
		// A Responder that has no Background field: the tasks run after it.
		err = responses.RunBackground(w, r, bg)
	}
	if err != nil {
		p.writeFailed(w, r, st, err, iv)
		return
	}
	p.app.runAfter(r, st, iv)
}

// writeFailed handles the error of WriteResponse (the contract is on Responder):
// a disconnect and a failed background task are not failures of the response; any
// other error is a server error, which the server-error layer answers with a 500 if
// nothing was written yet and by aborting the connection otherwise.
func (p *routePlan) writeFailed(_ http.ResponseWriter, r *http.Request, st *afterState, err error, iv *injectValues) {
	var be *responses.BackgroundError
	switch {
	case errors.As(err, &be):
		p.app.reportBackground(r, err)
		iv.taskErr = err
		p.app.runAfter(r, st, iv)
	case isTransportError(err), r.Context().Err() != nil:
		// The client is gone (or the write failed because it is): nothing to answer.
		// Background tasks still run after a disconnect (D-044); they were handed to
		// the sink already.
		p.app.runAfter(r, st, iv)
	default:
		panic(err)
	}
}

// errTransport marks an error of writing to the connection.
type errTransport struct{ error }

func (e errTransport) Unwrap() error { return e.error }

// isTransportError reports whether err is the loss of the client rather than a
// failure of the application: a disconnect, a write to a closed or reset
// connection, a broken pipe. Such errors never reach the server-error layer, so a
// client that goes away does not fill the log. An error that a Responder made up
// (a missing file, a bad status) is not one.
func isTransportError(err error) bool {
	var te errTransport
	var ne *net.OpError
	return errors.Is(err, responses.ErrClientDisconnect) || errors.As(err, &te) || errors.As(err, &ne) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, io.ErrClosedPipe) || errors.Is(err, http.ErrAbortHandler)
}

// responderOf returns the Responder that the result is, if it is one.
func (p *routePlan) responderOf(out any) (responses.Responder, bool) {
	if p.boxResponder != nil {
		rv := reflect.New(p.boxResponder)
		rv.Elem().Set(reflect.ValueOf(out))
		return rv.Interface().(responses.Responder), true
	}
	resp, ok := out.(responses.Responder)
	if ok && isNilPointer(resp) {
		return nil, false
	}
	return resp, ok
}

// isNilPointer reports whether v is a nil pointer in an interface.
func isNilPointer(v any) bool {
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// headerResponder adds headers to the response of another Responder (the headers of
// the injected Response, for a response class that renders itself).
type headerResponder struct {
	responses.Responder
	hdr http.Header
}

func (h headerResponder) WriteResponse(w http.ResponseWriter, r *http.Request) error {
	dst := w.Header()
	for k, vs := range h.hdr {
		ck := http.CanonicalHeaderKey(k)
		dst[ck] = append(dst[ck], vs...)
	}
	return h.Responder.WriteResponse(w, r)
}

// attachBackground sets the request's background tasks as the Background of the
// response when the response has a Background field that is nil (FastAPI:
// "if raw_response.background is None"). The response is copied, because a handler
// may return a value that it shares between requests. handled is false for a
// Responder that has no Background field.
func attachBackground(resp responses.Responder, bg *responses.BackgroundTasks) (responses.Responder, bool) {
	if bg == nil || len(responses.Tasks(bg)) == 0 {
		return resp, true
	}
	switch x := resp.(type) {
	case *responses.Response:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.JSONResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.HTMLResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.PlainTextResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.RedirectResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.StreamingResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	case *responses.FileResponse:
		if x.Background == nil {
			c := *x
			c.Background = bg
			return &c, true
		}
	default:
		return resp, false
	}
	return resp, true // the response has its own Background
}

// bgOf returns the Background of a built-in response, or nil.
func bgOf(resp responses.Responder) *responses.BackgroundTasks {
	var b *responses.BackgroundTasks
	switch x := resp.(type) {
	case *responses.Response:
		b = x.Background
	case *responses.JSONResponse:
		b = x.Background
	case *responses.HTMLResponse:
		b = x.Background
	case *responses.PlainTextResponse:
		b = x.Background
	case *responses.RedirectResponse:
		b = x.Background
	case *responses.StreamingResponse:
		b = x.Background
	case *responses.FileResponse:
		b = x.Background
	}
	if b == nil || len(responses.Tasks(b)) == 0 {
		return nil
	}
	return b
}

// encodeJSON appends the JSON of the result to dst: through the response model when
// there is one (FastAPI: field.validate and field.serialize, written in pydantic's
// format, or in json.dumps's when a response class was set), or through
// jsonable_encoder and JSONResponse when there is none. Options such as include and
// exclude only apply to a response model, as in FastAPI.
func (p *routePlan) encodeJSON(dst []byte, out any) ([]byte, error) {
	m := p.model
	if m == nil {
		return schema.AppendJSONable(dst, out)
	}
	v, err := p.value(out)
	if err != nil {
		return dst, err
	}
	return schema.AppendJSON(dst, v, m.opts...)
}

// value applies the response model to the result: it returns the result itself, or
// the value of the model type that the result was converted to, or a
// *exceptions.ResponseValidationError.
func (p *routePlan) value(out any) (any, error) {
	return p.valueWith(p.model, out)
}

// valueWith is value for the model m (the model of a route, or of the items of a
// stream).
func (p *routePlan) valueWith(m *respModel, out any) (any, error) {
	if m == nil {
		return out, nil
	}
	if m.mode == respDirect && (!m.ptrOut || !isNilPointer(out)) {
		return out, nil
	}
	dst, err := p.validate(m, out)
	if err != nil {
		return nil, err
	}
	if m.mode == respConvert {
		return dst.Interface(), nil
	}
	return out, nil
}

// validate checks the result against the response model: it is serialized (with
// schema.ForValidation, so that a member that omitempty or omitzero would leave out
// is still there, as the attribute of a pydantic model always is) and read back
// through the model's decoder, which is what pydantic's validation of the
// response content does (FastAPI: field.validate(response_content, loc=("response",))).
// The error is a *exceptions.ResponseValidationError, a server error.
func (p *routePlan) validate(m *respModel, out any) (reflect.Value, error) {
	var tree any
	dst := reflect.New(m.typ).Elem()
	if out != nil && (!m.ptrOut || !isNilPointer(out)) {
		b, err := schema.DumpJSON(out, schema.ForValidation())
		if err != nil {
			return reflect.Value{}, err
		}
		// What the encoder wrote needs no conversion in almost every case: it is read into
		// the value without the tree (Decoder.DecodeJSON); when that does not apply, the tree
		// path below decodes it and reports whatever is wrong.
		if m.dec.DecodeJSON(dst, b) {
			return dst, nil
		}
		if tree, err = schema.ParseJSON(b); err != nil {
			return reflect.Value{}, err
		}
	}
	if errs := m.dec.Decode(dst, tree, schema.Loc{"response"}); len(errs) > 0 {
		return reflect.Value{}, p.newResponseValidationError(errs, out)
	}
	return dst, nil
}

// jsonValue is the result as a JSON-compatible value (FastAPI: the content that
// serialize_response returns, which a response class is given): nil, bool, string,
// int64 or *big.Int, float64, []any, and *schema.Object for an object, which keeps
// the order in which the members were written (a Python dict keeps insertion order).
func (p *routePlan) jsonValue(out any) (any, error) {
	b, err := p.encodeJSON(nil, out)
	if err != nil {
		return nil, err
	}
	return jsonx.ParseOrdered(b)
}

// withAfterState returns r with an after-response sink in its context and the state
// that collects what the sink is given.
func withAfterState(r *http.Request) (*afterState, *http.Request) {
	st := &afterState{}
	return st, r.WithContext(afterresp.WithSink(r.Context(), st.add))
}

// afterState collects the work that the response classes hand to the sink.
type afterState struct {
	runs []func(ctx context.Context) error
}

func (s *afterState) add(run func(ctx context.Context) error) { s.runs = append(s.runs, run) }
