package core

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// streamKind says how an iter.Seq result is sent.
type streamKind uint8

const (
	// streamNone: the handler does not return a stream.
	streamNone streamKind = iota
	// streamJSONL: JSON Lines (FastAPI: is_json_stream, the default response class).
	streamJSONL
	// streamSSE: Server-Sent Events (FastAPI: is_sse_stream).
	streamSSE
	// streamRaw: the chunks are passed to another response class untouched.
	streamRaw
)

var (
	eventSourceType    = reflect.TypeFor[responses.EventSourceResponse]()
	serverSentEventTyp = reflect.TypeFor[responses.ServerSentEvent]()
)

// combineCommon merges two adjacent levels of defaults, parent being the
// enclosing one (the App, a parent router, an include call) and child the
// enclosed one. It is the one place that holds FastAPI's merge rules
// (docs/reference/fastapi-core.md §2), so that the App, include_router and
// add_api_route all agree:
//
//   - tags, dependencies and callbacks: parent first, then child;
//   - responses: a map merge in which the child wins (a key keeps the position of
//     its first insertion, like a Python dict merge);
//   - deprecated: OR; include_in_schema: AND;
//   - response class, unique id function, strict_content_type, max_body_size,
//     parallel dependencies and each form limit: the child's value if set,
//     otherwise the parent's.
//
// The result has its own slices and its own responses map, and each
// ResponseSpec in it has its own top-level Content and Extra maps. The nested
// values (the maps inside Content and Extra, Model types) and the callback
// routers are shared with the inputs: code that deep-merges a spec into an
// OpenAPI document (P4) must copy before it modifies anything.
func combineCommon(parent, child commonConfig) commonConfig {
	out := commonConfig{
		tags:                 slices.Concat(parent.tags, child.tags),
		dependencies:         slices.Concat(parent.dependencies, child.dependencies),
		callbacks:            slices.Concat(parent.callbacks, child.callbacks),
		generateUniqueID:     pick(child.generateUniqueID != nil, child.generateUniqueID, parent.generateUniqueID),
		responseClass:        pick(child.responseClass != nil, child.responseClass, parent.responseClass),
		strictContentType:    pickPtr(child.strictContentType, parent.strictContentType),
		parallelDependencies: pickPtr(child.parallelDependencies, parent.parallelDependencies),
		maxBodySize:          pickPtr(child.maxBodySize, parent.maxBodySize),
		maxFormFields:        pickPtr(child.maxFormFields, parent.maxFormFields),
		maxFormFiles:         pickPtr(child.maxFormFiles, parent.maxFormFiles),
		maxFormPartSize:      pickPtr(child.maxFormPartSize, parent.maxFormPartSize),
	}
	if len(out.tags) == 0 {
		out.tags = nil
	}
	if len(out.dependencies) == 0 {
		out.dependencies = nil
	}
	if len(out.callbacks) == 0 {
		out.callbacks = nil
	}
	if len(parent.responses)+len(child.responses) > 0 {
		// {**parent, **child}: the child's value wins, a key keeps the position of
		// its first insertion.
		for _, k := range parent.responseKeys() {
			out.setResponse(k, cloneSpec(parent.responses[k]))
		}
		for _, k := range child.responseKeys() {
			out.setResponse(k, cloneSpec(child.responses[k]))
		}
	}
	if parent.deprecated != nil || child.deprecated != nil {
		out.deprecated = ptr((parent.deprecated != nil && *parent.deprecated) || (child.deprecated != nil && *child.deprecated))
	}
	if parent.includeInSchema != nil || child.includeInSchema != nil {
		out.includeInSchema = ptr((parent.includeInSchema == nil || *parent.includeInSchema) && (child.includeInSchema == nil || *child.includeInSchema))
	}
	return out
}

func cloneSpec(s ResponseSpec) ResponseSpec {
	s.Content = maps.Clone(s.Content)
	s.Extra = maps.Clone(s.Extra)
	return s
}

func pick[T any](useFirst bool, a, b T) T {
	if useFirst {
		return a
	}
	return b
}

// pickPtr returns a copy of child if it is set and of parent otherwise.
func pickPtr[T any](child, parent *T) *T {
	switch {
	case child != nil:
		return ptr(*child)
	case parent != nil:
		return ptr(*parent)
	}
	return nil
}

// resolvedRoute is a route as it behaves inside one particular App: the entry
// with the enclosing levels applied and every derived value computed (FastAPI:
// the effective route context of an included route, or the APIRoute itself for
// a route registered directly on the App).
type resolvedRoute struct {
	entry *routeEntry
	// path is the full path as written, convertors included.
	path string
	// pathFormat is path with the convertors removed ("/items/{item_id}").
	pathFormat string
	pattern    *routing.Pattern
	// common is every level merged: the enclosing levels, the router, the route.
	common commonConfig
	// routers are the routers on the way to the route, outermost first: the router
	// the walk started at (the App's root router, or the webhooks router) and each
	// router included on the path, ending with the router the route was registered
	// on. It is nil for a route that was not reached by a walk. The slice is shared
	// by the routes of one router and must not be modified.
	routers []*APIRouter
	name    string
	// summary is the explicit summary or the one derived from the name
	// ("read_item" -> "Read Item").
	summary     string
	description string
	// uniqueID is the operationId.
	uniqueID            string
	status              int
	responseDescription string
	// responseModel is the type documented and validated as the response body,
	// or nil.
	responseModel reflect.Type
	// stream and streamItem describe an iter.Seq result.
	stream     streamKind
	streamItem reflect.Type
	// dep is the analysis of the input struct (P2-05); nil when the analysis
	// failed (the errors were returned by resolve).
	dep *params.Dependant
	// graph is the dependency graph that the Build check compiled for this
	// resolvedRoute, for the check only. Dispatch resolves its own resolvedRoutes,
	// so the request path must not rely on it (it is nil there): it calls
	// depgraph.CompileGraph (App.depRoute(rr)) itself, again when the overrides change (see
	// depgraph.CompileGraph for the contract). Nil for a raw route and when the route has a
	// definition error.
	graph *depgraph.Graph
}

func (rr *resolvedRoute) deprecated() bool {
	return rr.common.deprecated != nil && *rr.common.deprecated
}

func (rr *resolvedRoute) includeInSchema() bool {
	return rr.common.includeInSchema == nil || *rr.common.includeInSchema
}

// context converts rr to the RouteContext that App.Routes returns.
func (rr *resolvedRoute) context() RouteContext {
	return RouteContext{
		Name:            rr.name,
		Path:            rr.path,
		PathFormat:      rr.pathFormat,
		Methods:         slices.Clone(rr.entry.methods),
		Tags:            slices.Clone(rr.common.tags),
		OperationID:     rr.uniqueID,
		Summary:         rr.entry.cfg.doc.summary,
		Deprecated:      rr.deprecated(),
		IncludeInSchema: rr.includeInSchema(),
	}
}

// resolveMode says how a route is used, which decides the checks on its path.
type resolveMode uint8

const (
	// resolveTable: a route registered on the App's own router; it goes into the
	// routing table, so its path must start with "/" (Starlette: "Routed paths
	// must start with '/'").
	resolveTable resolveMode = iota
	// resolveIncluded: a route reached through include_router. As resolveTable,
	// and an empty joined path is reported as FastAPI does when both the include
	// prefix and the route path are empty (P2-11 selects this mode).
	resolveIncluded
	// resolveDoc: a webhook or a callback route. It is only documented: its
	// "path" is a name or an expression and need not start with "/".
	resolveDoc
)

// pathError is the check of a joined path for routes that enter the routing
// table.
func pathError(full string, mode resolveMode) error {
	switch {
	case mode == resolveDoc:
		return nil
	case full == "" && mode == resolveIncluded:
		return errors.New("Prefix and path cannot be both empty (FastAPI: FastAPIError)") //nolint:staticcheck // mirrors FastAPI's message
	case !strings.HasPrefix(full, "/"):
		return fmt.Errorf("path %q must start with \"/\" (Starlette: Routed paths must start with '/')", full)
	}
	return nil
}

// resolve is resolveAs(resolveTable, ...): the common case of a route of the
// App's own router.
func (e *routeEntry) resolve(prefix string, parents ...commonConfig) (*resolvedRoute, []error) {
	return e.resolveAs(resolveTable, prefix, parents...)
}

// resolveAs applies the enclosing levels to e. prefix is put in front of the path
// (the include_router prefixes) and parents are the levels above the route's
// router, outermost first (the App, then each include call and parent router).
//
// It returns the definition errors that depend on those levels: a response
// model for a status that has no body, a bad Responses key. It returns a nil
// route, and no error, for an entry that already has registration errors
// (reported by definitionErrors); there is nothing sensible to resolve.
func (e *routeEntry) resolveAs(mode resolveMode, prefix string, parents ...commonConfig) (*resolvedRoute, []error) {
	if len(e.errs) > 0 || e.kind == routeInclude {
		// An include is not a route: the walk of the routers (routerWalk) follows it.
		return nil, nil
	}
	rr := &resolvedRoute{
		entry:   e,
		path:    prefix + e.path,
		pattern: e.pattern,
		name:    e.name,
		common:  e.common,
	}
	if e.kind == routeFrontend {
		// _join_frontend_paths: the frontend path "/" is the prefix itself.
		rr.path = joinFrontendPaths(prefix, e.path)
	}
	if e.kind != routeRaw {
		// A raw route is a Starlette Route: it takes only the prefix from the
		// levels above it (FastAPI's include copies it with the prefixed path, its
		// name and include_in_schema), not their tags, dependencies or defaults.
		for i := len(parents) - 1; i >= 0; i-- {
			rr.common = combineCommon(parents[i], rr.common)
		}
	}
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("fastapi: %s: %s", e.label(), fmt.Sprintf(format, args...)))
	}
	if err := pathError(rr.path, mode); err != nil {
		fail("%v", err)
		return nil, errs
	}
	if rr.pattern == nil || prefix != "" {
		// Routes whose own path does not start with "/" are completed by the
		// prefix; webhook and callback paths are compiled as Starlette compiles
		// a host pattern, which leaves them as they are.
		p, err := routing.Compile(rr.path)
		if err != nil {
			fail("invalid path %q: %v", rr.path, err)
			return nil, errs
		}
		rr.pattern = p
	}
	rr.pathFormat = rr.pattern.Format()
	var perrs []error
	rr.dep, perrs = e.checkParams(mode, rr.path, rr.pattern)
	errs = append(errs, perrs...)
	if e.kind != routeAPI {
		// WebSocket and raw routes have no operation: nothing else to derive.
		return rr, errs
	}

	rr.status = e.cfg.status
	// FastAPI cuts the description at the first form feed and strips it.
	rr.description = strings.TrimSpace(oaCutForm(e.cfg.doc.description))
	rr.responseDescription = e.cfg.responseDescription
	if rr.responseDescription == "" {
		rr.responseDescription = "Successful Response"
	}
	rr.summary = e.cfg.doc.summary
	if rr.summary == "" {
		rr.summary = reflectx.SummaryFromName(rr.name)
	}
	rr.resolveResponse()
	if rr.responseModel != nil && !bodyAllowedForStatus(rr.status) {
		fail("Status code %d must not have a response body", rr.status)
	}
	for _, k := range slices.Sorted(maps.Keys(rr.common.responses)) { // sorted: deterministic errors
		allowed, valid := responseKeyBodyAllowed(k)
		switch {
		case !valid:
			fail("invalid Responses key %q (want a status code from 100 to 999, \"1XX\" to \"5XX\" or \"default\")", k)
		case rr.common.responses[k].Model != nil && !allowed:
			fail("Status code %s must not have a response body", k)
		}
	}

	rr.uniqueID = e.cfg.operationID
	if rr.uniqueID == "" {
		if gen := rr.common.generateUniqueID; gen != nil {
			rr.uniqueID = gen(RouteContext{
				Name:            rr.name,
				Path:            rr.path,
				PathFormat:      rr.pathFormat,
				Methods:         slices.Clone(e.methods),
				Tags:            slices.Clone(rr.common.tags),
				Summary:         e.cfg.doc.summary,
				Deprecated:      rr.deprecated(),
				IncludeInSchema: rr.includeInSchema(),
			})
		} else {
			rr.uniqueID = reflectx.UniqueID(rr.name, rr.pathFormat, e.methods[0])
		}
	}
	return rr, errs
}

// resolveResponse decides the response model and the stream of rr from the Out
// type, ResponseModel and the effective response class (FastAPI:
// _populate_api_route_state, "Detect generator endpoints").
func (rr *resolvedRoute) resolveResponse() {
	e := rr.entry
	cls := rr.common.responseClass
	if e.out.kind == outSeq {
		switch cls {
		case nil:
			rr.stream = streamJSONL
		default:
			if isEventSourceClass(cls) {
				rr.stream = streamSSE
			} else {
				rr.stream = streamRaw
			}
		}
	}
	if m := e.cfg.responseModel; m != nil {
		// An explicit model replaces the inference, also for streams.
		if m.Kind() == reflect.Interface && m.NumMethod() == 0 {
			return
		}
		rr.responseModel = derefType(m)
		return
	}
	switch e.out.kind {
	case outModel:
		if isEmptyStruct(e.out.typ) && !bodyAllowedForStatus(rr.status) {
			// struct{} stands for "no content" (FastAPI: "-> None").
			return
		}
		rr.responseModel = derefType(e.out.typ)
	case outSeq:
		// A raw stream and a stream of ServerSentEvent have no item schema.
		if rr.stream != streamRaw && e.out.item != serverSentEventTyp {
			rr.streamItem = e.out.item
		}
	}
}

// isEventSourceClass reports whether the response class t is EventSourceResponse
// or a struct that embeds it, directly or through other embedded structs
// (FastAPI: lenient_issubclass(response_class, EventSourceResponse)).
func isEventSourceClass(t reflect.Type) bool {
	return embedsEventSource(t, map[reflect.Type]bool{})
}

func embedsEventSource(t reflect.Type, seen map[reflect.Type]bool) bool {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if t == eventSourceType {
		return true
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous && embedsEventSource(f.Type, seen) {
			return true
		}
	}
	return false
}

// bodyAllowedForStatus is FastAPI's is_body_allowed_for_status_code for a
// numeric status; 0 (not set) allows a body.
func bodyAllowedForStatus(code int) bool {
	if code == 0 {
		return true
	}
	return code >= 200 && code != 204 && code != 205 && code != 304
}

// responseKeyBodyAllowed interprets a key of Responses: a status code, a range
// ("4XX") or "default". valid is false for any other key. allowed is
// is_body_allowed_for_status_code.
func responseKeyBodyAllowed(key string) (allowed, valid bool) {
	up := strings.ToUpper(key)
	if up == "DEFAULT" {
		return true, true
	}
	if len(up) == 3 && up[0] >= '1' && up[0] <= '5' && up[1] == 'X' && up[2] == 'X' {
		return true, true
	}
	if len(key) != 3 {
		return false, false
	}
	for i := 0; i < 3; i++ {
		if key[i] < '0' || key[i] > '9' {
			return false, false
		}
	}
	n, err := strconv.Atoi(key)
	if err != nil || n < 100 {
		return false, false
	}
	return bodyAllowedForStatus(n), true
}

// duplicateOperationIDs returns one message for every operation, after the
// first, that has an operationId used before, for the routes that appear in the
// OpenAPI document (FastAPI: the "Duplicate Operation ID" warning of
// get_openapi_operation_metadata, which counts every method of a route).
func duplicateOperationIDs(routes []*resolvedRoute) (msgs []string) {
	seen := map[string]bool{}
	for _, rr := range routes {
		if rr == nil || rr.entry.kind != routeAPI || !rr.includeInSchema() {
			continue
		}
		for range rr.entry.methods {
			if seen[rr.uniqueID] {
				msgs = append(msgs, fmt.Sprintf("Duplicate Operation ID %s for function %s", rr.uniqueID, rr.entry.funcName()))
			}
			seen[rr.uniqueID] = true
		}
	}
	return msgs
}
