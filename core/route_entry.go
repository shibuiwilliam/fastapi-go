package core

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// routeKind says what a routeEntry is.
type routeKind uint8

const (
	// routeAPI is an HTTP path operation (FastAPI: APIRoute).
	routeAPI routeKind = iota + 1
	// routeWebSocket is a WebSocket endpoint (FastAPI: APIWebSocketRoute).
	routeWebSocket
	// routeRaw is a low-level route that serves an http.Handler (Starlette:
	// Route, added with App.AddRoute). It is never part of the OpenAPI document.
	routeRaw
	// routeInclude is not a route but a call of IncludeRouter, kept in the list of
	// the router it was made on so that included and own routes stay in
	// registration order (decision D-013). See include.go.
	routeInclude
	// routeMount is a mounted http.Handler (Starlette: Mount). path is the mount
	// path without its trailing slash. See mount.go.
	routeMount
	// routeHost is an http.Handler served for a host pattern (Starlette: Host);
	// the pattern is in path. See mount.go.
	routeHost
	// routeFrontend is a static frontend build (FastAPI: _FrontendRouteGroup's
	// _FrontendRoute), served as a low-priority route. path is the frontend path,
	// where "/" is the whole site. See frontend.go.
	routeFrontend
	// routeExtApp is not a route: it stands for the App itself as the owner of the
	// ExtInputs that an extension attached with AttachExtInputs, so that their entries are
	// compiled and named like those of a route (ext_protocol.go). It is never in a router.
	routeExtApp
)

func (k routeKind) String() string {
	switch k {
	case routeAPI:
		return "api"
	case routeWebSocket:
		return "websocket"
	case routeRaw:
		return "raw"
	case routeInclude:
		return "include"
	case routeMount:
		return "mount"
	case routeHost:
		return "host"
	case routeFrontend:
		return "frontend"
	case routeExtApp:
		return "app"
	}
	return "unknown"
}

// outKind classifies the Out type of a handler (docs/design/api.md §6).
type outKind uint8

const (
	// outModel is a struct, slice, map or scalar: the response model.
	outModel outKind = iota
	// outAny is the empty interface: no response model.
	outAny
	// outResponder is a Responder: written as is, no response model.
	outResponder
	// outSeq is iter.Seq[T], iter.Seq2[T, error] or <-chan T: a stream.
	outSeq
)

// outInfo is the analysis of a handler's Out type.
type outInfo struct {
	kind outKind
	// typ is the Out type as declared.
	typ reflect.Type
	// item is the element type of an outSeq, with a top-level pointer removed.
	item reflect.Type
	// rawItem is the element type of an outSeq as declared (a pointer is kept).
	rawItem reflect.Type
	// isChan: the stream is a receive channel, not an iterator function.
	isChan bool
}

// routeEntry is one registered route, as FastAPI's APIRoute / APIWebSocketRoute
// are after __init__: everything that can be derived from the registration call
// alone. What depends on the enclosing levels (the App, include_router) is
// computed by resolve.
//
// An entry is immutable once it is stored in a router.
type routeEntry struct {
	kind routeKind
	// path is the router prefix followed by the path given at registration
	// (FastAPI: route.path, which add_api_route builds as self.prefix + path),
	// as written, with convertors ("/files/{file_path:path}").
	path string
	// methods are the upper-case methods without duplicates, in registration
	// order; the first one gives the default operationId. Empty for WebSockets.
	methods []string
	// name is the route name (explicit, or the snake_case handler name). Empty if
	// it could not be derived (then errs says why).
	name string
	// fn describes the handler function.
	fn reflectx.FuncInfo
	// cfg holds the options given for this route only.
	cfg routeConfig
	// common is the router's own level followed by the route's: what FastAPI's
	// add_api_route bakes into the route. The levels above the router (the App,
	// include_router) are applied by resolve.
	common commonConfig
	// router is the router the route was registered on.
	router *APIRouter
	// inType is the handler's In type (a struct).
	inType reflect.Type
	// out describes the Out type; zero for WebSockets.
	out outInfo
	// pattern is the compiled path, or nil when the path does not start with "/"
	// (it is completed and compiled by resolve) or is invalid (errs says so).
	pattern *routing.Pattern
	// errs are the definition errors found at registration (reported by Build).
	errs []error

	// The following closures are the type-erased handler. They are provisional:
	// the request path (P2-10) may replace them by something cheaper once it is
	// designed.
	//
	// newIn returns a new *In.
	newIn func() any
	// call runs an HTTP handler; in must be a *In.
	call func(ctx context.Context, in any) (any, error)
	// wsCall runs a WebSocket handler; in must be a *In.
	wsCall func(ctx context.Context, ws *WebSocket, in any) error

	// raw is the handler of a routeRaw entry (see dispatch_route.go).
	raw *rawRoute

	// inc is the inclusion of a routeInclude entry (see include.go).
	inc *include

	// handler is the http.Handler of a routeMount or routeHost entry (see mount.go).
	handler http.Handler

	// frontend is the build of a routeFrontend entry (see frontend.go).
	frontend *frontendRoute
}

// label identifies the route in error messages: "GET /items/{item_id}".
func (e *routeEntry) label() string {
	switch e.kind {
	case routeWebSocket:
		return "WEBSOCKET " + e.path
	case routeInclude:
		return "IncludeRouter"
	case routeMount:
		return "Mount " + e.path
	case routeHost:
		return "Host " + e.path
	case routeFrontend:
		return "Frontend " + e.path
	case routeExtApp:
		return "the App"
	}
	return strings.Join(e.methods, ",") + " " + e.path
}

// funcName is the handler's name as FastAPI shows it in the duplicate operation
// id warning (endpoint.__name__): the snake_case function name, or the route
// name for closures.
func (e *routeEntry) funcName() string {
	if n := e.fn.SnakeName(); n != "" {
		return n
	}
	return e.name
}

// routeSpec is what the generic registration functions hand to
// buildRouteEntry: everything that needs the type parameters has been done.
type routeSpec struct {
	kind    routeKind
	path    string
	methods []string
	handler any // the handler function, used for its name
	inType  reflect.Type
	outType reflect.Type // nil for WebSockets
	opts    []RouteOption
	newIn   func() any
	call    func(ctx context.Context, in any) (any, error)
	wsCall  func(ctx context.Context, ws *WebSocket, in any) error
}

// buildRouteEntry applies the options and derives the name, the method list, the
// path pattern and the Out analysis. It panics only for misuse that is visible
// locally (options a WebSocket route does not accept); every other problem is
// recorded in the entry and reported by Build.
func buildRouteEntry(r *APIRouter, s routeSpec) *routeEntry {
	e := &routeEntry{
		kind:   s.kind,
		path:   r.cfg.group.prefix + s.path,
		router: r,
		inType: s.inType,
		newIn:  s.newIn,
		call:   s.call,
		wsCall: s.wsCall,
	}
	for _, o := range s.opts {
		if o != nil {
			o.applyRoute(&e.cfg)
		}
	}
	if s.kind == routeWebSocket {
		if bad := unsupportedWebSocketOptions(e.cfg); len(bad) > 0 {
			panic(fmt.Sprintf("fastapi: WebSocketRoute(%s): the options %s are not accepted (only Name and Dependencies are)",
				e.path, strings.Join(bad, ", ")))
		}
	} else {
		e.methods, e.errs = normalizeMethods(s.methods, e.errs)
	}
	e.common = combineCommon(r.cfg.common, e.cfg.common)
	label := e.label()
	fail := func(format string, args ...any) {
		e.errs = append(e.errs, fmt.Errorf("fastapi: %s: %s", label, fmt.Sprintf(format, args...)))
	}

	// Path. FastAPI's APIRoute does not require a leading "/": a router route may
	// be "" (the include prefix completes it), a webhook path is a name and a
	// callback path is an expression. The check that a path in the routing table
	// starts with "/" happens in resolve, on the joined path. A path that starts
	// with "/" is compiled here so that a bad convertor is reported at once.
	if strings.HasPrefix(e.path, "/") {
		if p, err := routing.Compile(e.path); err != nil {
			fail("invalid path %q: %v", e.path, err)
		} else {
			e.pattern = p
		}
	}

	// Name.
	e.name = e.cfg.name
	info, funcErr := reflectx.FuncOf(s.handler)
	if funcErr == nil {
		e.fn = info
	}
	if e.name == "" {
		switch {
		case funcErr != nil:
			fail("cannot derive the route name (%v); use fastapi.Name(...)", funcErr)
		case info.SnakeName() == "":
			fail("the handler is a closure or an anonymous function, so its name cannot be derived; use fastapi.Name(...) to give the route a name")
		default:
			e.name = info.SnakeName()
		}
	}

	// In must be a struct.
	if s.inType.Kind() != reflect.Struct {
		fail("the input type %s must be a struct (use struct{} for a handler without input)", reflectx.TypeString(s.inType))
	}

	// Out.
	if s.outType != nil {
		out, err := analyzeOut(s.outType)
		if err != nil {
			fail("%v", err)
		}
		e.out = out
	}

	// Status and limits.
	if st := e.cfg.status; st != 0 && (st < 100 || st > 999) {
		fail("invalid status code %d (want 100..999)", st)
	}
	e.errs = append(e.errs, e.cfg.common.validateLimits(label)...)
	return e
}

// unsupportedWebSocketOptions names the options set in c other than Name and
// Dependencies (FastAPI: APIWebSocketRoute takes only name and dependencies).
// The list is explicit on purpose: a field with a non-zero default added to
// routeConfig later must not make every WebSocket registration panic. A test
// checks that every field of routeConfig is listed.
func unsupportedWebSocketOptions(c routeConfig) (out []string) {
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"Tags", len(c.common.tags) > 0},
		{"Responses", c.common.responses != nil || len(c.common.responseOrder) > 0},
		{"Callbacks", len(c.common.callbacks) > 0},
		{"GenerateUniqueID", c.common.generateUniqueID != nil},
		{"ResponseClass", c.common.responseClass != nil},
		{"Deprecated", c.common.deprecated != nil},
		{"IncludeInSchema", c.common.includeInSchema != nil},
		{"StrictContentType", c.common.strictContentType != nil},
		{"ParallelDependencies", c.common.parallelDependencies != nil},
		{"MaxBodySize", c.common.maxBodySize != nil},
		{"MaxFormFields", c.common.maxFormFields != nil},
		{"MaxFormFiles", c.common.maxFormFiles != nil},
		{"MaxFormPartSize", c.common.maxFormPartSize != nil},
		{"Summary", c.doc.summary != ""},
		{"Description", c.doc.description != ""},
		{"OperationID", c.operationID != ""},
		{"Status", c.status != 0},
		{"ResponseDescription", c.responseDescription != ""},
		{"OpenAPIExtra", c.openAPIExtra != nil},
		{"ParameterExamples", len(c.paramExamples) > 0},
		{"BodyExamples", c.bodyExamples != nil},
		{"ResponseModel", c.responseModel != nil},
		{"ResponseModelExcludeUnset", c.excludeUnset},
		{"ResponseModelExcludeDefaults", c.excludeDefaults},
		{"ResponseModelExcludeNone", c.excludeNone},
		{"ResponseModelInclude", len(c.include) > 0},
		{"ResponseModelExclude", len(c.exclude) > 0},
	} {
		if f.set {
			out = append(out, f.name)
		}
	}
	return out
}

// normalizeMethods upper-cases methods and removes duplicates, keeping the
// order. No methods means GET (FastAPI: methods=None). An invalid method is
// appended to errs.
func normalizeMethods(methods []string, errs []error) ([]string, []error) {
	if len(methods) == 0 {
		return []string{"GET"}, errs
	}
	out := make([]string, 0, len(methods))
	for _, m := range methods {
		if !isHTTPToken(m) {
			errs = append(errs, fmt.Errorf("fastapi: invalid HTTP method %q", m))
			continue
		}
		m = strings.ToUpper(m)
		dup := false
		for _, o := range out {
			if o == m {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		out = []string{"GET"}
	}
	return out, errs
}

// isHTTPToken reports whether s is a non-empty RFC 9110 token.
func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

var (
	responderType = reflect.TypeFor[responses.Responder]()
	errorType     = reflect.TypeFor[error]()
	boolType      = reflect.TypeFor[bool]()
)

// analyzeOut classifies a handler's Out type. The error is a definition error.
func analyzeOut(t reflect.Type) (outInfo, error) {
	info := outInfo{typ: t, kind: outModel}
	switch {
	case t.Kind() == reflect.Interface && t.NumMethod() == 0:
		info.kind = outAny
	case t.Implements(responderType) || (t.Kind() != reflect.Interface && reflect.PointerTo(t).Implements(responderType)):
		info.kind = outResponder
	case t.Kind() == reflect.Func:
		item, err := seqItem(t)
		if err != nil {
			return info, err
		}
		info.kind, info.item, info.rawItem = outSeq, derefType(item), item
	case t.Kind() == reflect.Chan && t.ChanDir()&reflect.RecvDir != 0:
		info.kind, info.item, info.rawItem, info.isChan = outSeq, derefType(t.Elem()), t.Elem(), true
	case t.Kind() == reflect.Chan || t.Kind() == reflect.UnsafePointer:
		return info, fmt.Errorf("unsupported response type %s", reflectx.TypeString(t))
	}
	return info, nil
}

// seqItem returns the item type of an iter.Seq[T] or iter.Seq2[T, error] shaped
// function type.
func seqItem(t reflect.Type) (reflect.Type, error) {
	unsupported := fmt.Errorf("unsupported response type %s (a function type is accepted only as iter.Seq[T] or iter.Seq2[T, error])", reflectx.TypeString(t))
	if t.NumIn() != 1 || t.NumOut() != 0 || t.IsVariadic() {
		return nil, unsupported
	}
	y := t.In(0)
	if y.Kind() != reflect.Func || y.NumOut() != 1 || y.Out(0) != boolType || y.IsVariadic() {
		return nil, unsupported
	}
	switch y.NumIn() {
	case 1:
		return y.In(0), nil
	case 2:
		if y.In(1) != errorType {
			return nil, fmt.Errorf("unsupported response type %s: iter.Seq2 must yield (T, error)", reflectx.TypeString(t))
		}
		return y.In(0), nil
	}
	return nil, unsupported
}

// derefType removes one top-level pointer: a handler that returns *T is
// documented as T.
func derefType(t reflect.Type) reflect.Type {
	if t != nil && t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

// isEmptyStruct reports whether t is the unnamed type struct{}.
func isEmptyStruct(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t.NumField() == 0 && t.Name() == ""
}
