package core

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Expectations come from the reference implementation:
//
//   - .ref/fastapi/fastapi/utils.py: generate_unique_id, is_body_allowed_for_status_code
//   - .ref/fastapi/fastapi/routing.py: _populate_api_route_state, add_api_route
//   - .ref/fastapi/fastapi/openapi/utils.py: generate_operation_summary,
//     get_openapi_operation_metadata (Duplicate Operation ID)
//   - .ref/fastapi/tests/test_generate_unique_id_function.py

type rtItem struct {
	Name string `json:"name"`
}

// rtPathIn is an input type with no tagged field: the framework does not set
// ItemID, and no route path has to declare a placeholder for it.
type rtPathIn struct {
	ItemID int
}

func readItem(_ context.Context, _ rtPathIn) (rtItem, error)    { return rtItem{Name: "x"}, nil }
func createItem(_ context.Context, _ struct{}) (rtItem, error)  { return rtItem{}, nil }
func listItems(_ context.Context, _ struct{}) ([]rtItem, error) { return nil, nil }
func readFile(_ context.Context, _ struct{}) (string, error)    { return "", nil }
func postRoot(_ context.Context, _ struct{}) (rtItem, error)    { return rtItem{}, nil }
func postSecond(_ context.Context, _ struct{}) (rtItem, error)  { return rtItem{}, nil }
func anyOut(_ context.Context, _ struct{}) (any, error)         { return nil, nil }
func responderOut(_ context.Context, _ struct{}) (*responses.JSONResponse, error) {
	return responses.NewJSONResponse(200, nil), nil
}
func emptyOut(_ context.Context, _ struct{}) (struct{}, error) { return struct{}{}, nil }
func ptrOut(_ context.Context, _ struct{}) (*rtItem, error)    { return nil, nil }

type rtHandlers struct{ calls int }

func (rtHandlers) getUserMe(_ context.Context, _ struct{}) (rtItem, error) { return rtItem{}, nil }
func (h *rtHandlers) updateUser(_ context.Context, _ struct{}) (rtItem, error) {
	h.calls++
	return rtItem{Name: "updated"}, nil
}

// rtOnly returns the single entry of r.
func rtOnly(t *testing.T, r Registrar) *routeEntry {
	t.Helper()
	es := r.apiRouter().snapshot()
	if len(es) != 1 {
		t.Fatalf("router has %d routes, want 1", len(es))
	}
	return es[0]
}

// rtResolve resolves e and fails the test on definition errors.
func rtResolve(t *testing.T, e *routeEntry, prefix string, parents ...commonConfig) *resolvedRoute {
	t.Helper()
	rr, errs := e.resolve(prefix, parents...)
	if len(errs) != 0 {
		t.Fatalf("resolve: unexpected errors: %v", errs)
	}
	if rr == nil {
		t.Fatalf("resolve returned no route; entry errors: %v", e.errs)
	}
	return rr
}

func TestRouteNameSummaryUniqueID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		reg     func(r Registrar)
		prefix  string
		path    string
		methods []string
		rname   string
		summary string
		uid     string
	}{
		{
			name: "get with path param", reg: func(r Registrar) { Get(r, "/items/{item_id}", readItem) },
			path: "/items/{item_id}", methods: []string{"GET"},
			rname: "read_item", summary: "Read Item", uid: "read_item_items__item_id__get",
		},
		{
			name: "trailing slash gives a double underscore", reg: func(r Registrar) { Post(r, "/items/", createItem) },
			path: "/items/", methods: []string{"POST"},
			rname: "create_item", summary: "Create Item", uid: "create_item_items__post",
		},
		{
			name: "convertor is dropped from the path format", reg: func(r Registrar) { Get(r, "/files/{file_path:path}", readFile) },
			path: "/files/{file_path:path}", methods: []string{"GET"},
			rname: "read_file", summary: "Read File", uid: "read_file_files__file_path__get",
		},
		{
			name: "put", reg: func(r Registrar) { Put(r, "/items", createItem) },
			path: "/items", methods: []string{"PUT"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_put",
		},
		{
			name: "patch", reg: func(r Registrar) { Patch(r, "/items", createItem) },
			path: "/items", methods: []string{"PATCH"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_patch",
		},
		{
			name: "delete", reg: func(r Registrar) { Delete(r, "/items", createItem) },
			path: "/items", methods: []string{"DELETE"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_delete",
		},
		{
			name: "head", reg: func(r Registrar) { Head(r, "/items", createItem) },
			path: "/items", methods: []string{"HEAD"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_head",
		},
		{
			name: "options", reg: func(r Registrar) { Options(r, "/items", createItem) },
			path: "/items", methods: []string{"OPTIONS"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_options",
		},
		{
			name: "trace", reg: func(r Registrar) { Trace(r, "/items", createItem) },
			path: "/items", methods: []string{"TRACE"}, rname: "create_item", summary: "Create Item", uid: "create_item_items_trace",
		},
		{
			name: "explicit name", reg: func(r Registrar) { Get(r, "/items", readItem, Name("fetch the item")) },
			path: "/items", methods: []string{"GET"},
			rname: "fetch the item", summary: "Fetch The Item", uid: "fetch_the_item_items_get",
		},
		{
			name: "explicit operation id wins", reg: func(r Registrar) { Get(r, "/items", readItem, OperationID("my_op")) },
			path: "/items", methods: []string{"GET"}, rname: "read_item", summary: "Read Item", uid: "my_op",
		},
		{
			name: "explicit summary", reg: func(r Registrar) { Get(r, "/items", readItem, Summary("Fetch")) },
			path: "/items", methods: []string{"GET"}, rname: "read_item", summary: "Fetch", uid: "read_item_items_get",
		},
		{
			name: "method value", reg: func(r Registrar) { Get(r, "/me", rtHandlers{}.getUserMe) },
			path: "/me", methods: []string{"GET"}, rname: "get_user_me", summary: "Get User Me", uid: "get_user_me_me_get",
		},
		{
			name: "pointer method value", reg: func(r Registrar) { Put(r, "/me", (&rtHandlers{}).updateUser) },
			path: "/me", methods: []string{"PUT"}, rname: "update_user", summary: "Update User", uid: "update_user_me_put",
		},
		{
			name: "closure with name", reg: func(r Registrar) {
				Get(r, "/c", func(context.Context, struct{}) (rtItem, error) { return rtItem{}, nil }, Name("read_item"))
			},
			path: "/c", methods: []string{"GET"}, rname: "read_item", summary: "Read Item", uid: "read_item_c_get",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := New()
			tc.reg(app)
			rr := rtResolve(t, rtOnly(t, app), "")
			eq(t, rr.path, tc.path)
			eq(t, rr.entry.methods, tc.methods)
			eq(t, rr.name, tc.rname)
			eq(t, rr.summary, tc.summary)
			eq(t, rr.uniqueID, tc.uid)
			if err := app.Build(); err != nil {
				t.Fatalf("Build: %v", err)
			}
		})
	}
}

func TestRouterPrefixIsPartOfThePath(t *testing.T) {
	t.Parallel()
	r := NewRouter(Prefix("/users"))
	Get(r, "/me", readItem)
	Get(r, "", readItem, Name("list_users"))
	es := r.snapshot()
	if len(es) != 2 {
		t.Fatalf("got %d routes", len(es))
	}
	eq(t, rtResolve(t, es[0], "").path, "/users/me")
	eq(t, rtResolve(t, es[0], "").uniqueID, "read_item_users_me_get")
	eq(t, rtResolve(t, es[1], "").path, "/users")
	eq(t, rtResolve(t, es[1], "").uniqueID, "list_users_users_get")
	// An include prefix is put in front of the router prefix.
	rr := rtResolve(t, es[0], "/v1")
	eq(t, rr.path, "/v1/users/me")
	eq(t, rr.pathFormat, "/v1/users/me")
	eq(t, rr.uniqueID, "read_item_v1_users_me_get")
}

func TestAPIRouteMethods(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		methods []string
		want    []string
		uid     string
	}{
		{"nil means GET", nil, []string{"GET"}, "read_item_x_get"},
		{"empty means GET", []string{}, []string{"GET"}, "read_item_x_get"},
		{"upper-cased, order kept, first gives the id", []string{"post", "get"}, []string{"POST", "GET"}, "read_item_x_post"},
		{"duplicates removed", []string{"GET", "get", "PUT"}, []string{"GET", "PUT"}, "read_item_x_get"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := New()
			APIRoute(app, "/x", tc.methods, readItem)
			rr := rtResolve(t, rtOnly(t, app), "")
			eq(t, rr.entry.methods, tc.want)
			eq(t, rr.uniqueID, tc.uid)
		})
	}
}

func TestClosureNeedsAName(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/c", func(context.Context, struct{}) (rtItem, error) { return rtItem{}, nil })
	err := app.Build()
	if err == nil {
		t.Fatal("Build: want an error for a closure without Name")
	}
	for _, want := range []string{"GET /c", "use fastapi.Name"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestRegistrationDefinitionErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		reg  func(r Registrar)
		want string
	}{
		{"path without slash on the app (a Starlette Route)", func(r Registrar) { Get(r, "items", readItem) }, `must start with "/"`},
		{"empty path on the app without a router prefix", func(r Registrar) { Get(r, "", readItem) }, `must start with "/"`},
		{"unknown convertor", func(r Registrar) { Get(r, "/x/{id:foo}", readItem) }, "Unknown path convertor 'foo'"},
		{"duplicate parameter", func(r Registrar) { Get(r, "/x/{id}/{id}", readItem) }, "Duplicated param"},
		{"204 with a response model", func(r Registrar) { Get(r, "/x", readItem, Status(http.StatusNoContent)) }, "Status code 204 must not have a response body"},
		{"304 with a response model", func(r Registrar) { Get(r, "/x", readItem, Status(http.StatusNotModified)) }, "Status code 304 must not have a response body"},
		{"1xx with a response model", func(r Registrar) { Get(r, "/x", readItem, Status(102)) }, "Status code 102 must not have a response body"},
		{"204 with explicit model", func(r Registrar) { Get(r, "/x", anyOut, Status(204), ResponseModel[rtItem]()) }, "Status code 204 must not have a response body"},
		{"status below range", func(r Registrar) { Get(r, "/x", anyOut, Status(99)) }, "status code 99"},
		{"status above range", func(r Registrar) { Get(r, "/x", anyOut, Status(1000)) }, "status code 1000"},
		{"In is not a struct", func(r Registrar) { Get(r, "/x", intIn) }, "must be a struct"},
		{"In is a pointer", func(r Registrar) { Get(r, "/x", ptrIn) }, "must be a struct"},
		{"Out is a func", func(r Registrar) { Get(r, "/x", funcOut) }, "unsupported response type"},
		{"Seq2 must yield error", func(r Registrar) { Get(r, "/x", seq2Bad) }, "iter.Seq2"},
		{"empty method", func(r Registrar) { APIRoute(r, "/x", []string{""}, readItem) }, "invalid HTTP method"},
		{"method with a space", func(r Registrar) { APIRoute(r, "/x", []string{"GE T"}, readItem) }, "invalid HTTP method"},
		{"negative max body size", func(r Registrar) { Get(r, "/x", readItem, MaxBodySize(-1)) }, "MaxBodySize must not be negative"},
		{"negative form fields", func(r Registrar) { Get(r, "/x", readItem, MaxFormFields(-1)) }, "MaxFormFields must not be negative"},
		{"negative form files", func(r Registrar) { Get(r, "/x", readItem, MaxFormFiles(-1)) }, "MaxFormFiles must not be negative"},
		{"negative form part size", func(r Registrar) { Get(r, "/x", readItem, MaxFormPartSize(-1)) }, "MaxFormPartSize must not be negative"},
		{"bad responses key", func(r Registrar) {
			Get(r, "/x", readItem, Responses(map[string]ResponseSpec{"abc": {Description: "d"}}))
		}, `invalid Responses key "abc"`},
		{"responses 204 with a model", func(r Registrar) {
			Get(r, "/x", readItem, Responses(map[string]ResponseSpec{"204": {Model: reflect.TypeFor[rtItem]()}}))
		}, "Status code 204 must not have a response body"},
		{"responses default with a model is fine for the check but 4XX key is valid", func(r Registrar) {
			Get(r, "/x", readItem, Responses(map[string]ResponseSpec{"4XX": {Model: reflect.TypeFor[rtItem]()}, "default": {Description: "d"}}))
		}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := New()
			tc.reg(app)
			err := app.Build()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Build: unexpected error %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Build: want an error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			var be *exceptions.BuildError
			if !errors.As(err, &be) {
				t.Fatalf("error %T is not a *BuildError", err)
			}
		})
	}
}

func TestBodylessStatusesAreFineWithoutAModel(t *testing.T) {
	t.Parallel()
	app := New()
	Delete(app, "/a", anyOut, Status(204))
	Delete(app, "/b", responderOut, Status(204))
	Delete(app, "/c", emptyOut, Status(204))
	Get(app, "/d", readItem, Status(201))
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
}

func TestBuildAggregatesRouteErrors(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "bad", readItem)
	Get(app, "/ok", readItem)
	Get(app, "/also/{id:nope}", readItem)
	Get(app, "/c", func(context.Context, struct{}) (rtItem, error) { return rtItem{}, nil })
	err := app.Build()
	var be *exceptions.BuildError
	if !errors.As(err, &be) {
		t.Fatalf("Build() = %v, want a *BuildError", err)
	}
	if len(be.Errs) != 3 {
		t.Fatalf("got %d errors, want 3:\n%v", len(be.Errs), err)
	}
}

func TestRegistrationPanics(t *testing.T) {
	t.Parallel()
	var nilApp *App
	tests := []struct {
		name string
		fn   func()
		want string
	}{
		{"nil handler", func() { Get[struct{}, rtItem](New(), "/x", nil) }, "nil handler"},
		{"nil registrar", func() { Get(nil, "/x", readItem) }, "nil Registrar"},
		{"nil app", func() { Get(nilApp, "/x", readItem) }, "nil Registrar"},
		{"nil websocket handler", func() { WebSocketRoute[struct{}](New(), "/ws", nil) }, "nil handler"},
		{"websocket rejects Tags", func() { WebSocketRoute(New(), "/ws", rtWS, Tags("a")) }, "not accepted"},
		{"websocket rejects Status", func() { WebSocketRoute(New(), "/ws", rtWS, Status(200)) }, "not accepted"},
		{"websocket rejects ResponseModel", func() { WebSocketRoute(New(), "/ws", rtWS, ResponseModel[rtItem]()) }, "not accepted"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				v := recover()
				if v == nil {
					t.Fatal("no panic")
				}
				if s, _ := v.(string); !strings.Contains(s, tc.want) {
					t.Fatalf("panic %v does not contain %q", v, tc.want)
				}
			}()
			tc.fn()
		})
	}
}

func intIn(context.Context, int) (rtItem, error)                        { return rtItem{}, nil }
func ptrIn(context.Context, *rtPathIn) (rtItem, error)                  { return rtItem{}, nil }
func funcOut(context.Context, struct{}) (func(), error)                 { return nil, nil }
func seq2Bad(context.Context, struct{}) (iter.Seq2[rtItem, int], error) { return nil, nil }
func rtSeq(context.Context, struct{}) (iter.Seq[rtItem], error)         { return nil, nil }
func rtSeq2(context.Context, struct{}) (iter.Seq2[*rtItem, error], error) {
	return nil, nil
}
func rtSSESeq(context.Context, struct{}) (iter.Seq[responses.ServerSentEvent], error) {
	return nil, nil
}

func rtWS(_ context.Context, _ *WebSocket, _ struct{}) error { return nil }

func TestWebSocketRouteRegistration(t *testing.T) {
	t.Parallel()
	app := New()
	ProvideValue(app, rtItem{}) // Dep[rtItem] needs a provider (P3-01)
	WebSocketRoute(app, "/ws/{client_id}", rtWS)
	WebSocketRoute(app, "/ws2", rtWS, Name("chat"), Dependencies(di.Dep[rtItem]()))
	es := app.router.snapshot()
	if len(es) != 2 {
		t.Fatalf("got %d routes", len(es))
	}
	rr := rtResolve(t, es[0], "")
	eq(t, rr.entry.kind, routeWebSocket)
	eq(t, rr.name, "rt_ws")
	eq(t, rr.path, "/ws/{client_id}")
	eq(t, rr.pathFormat, "/ws/{client_id}")
	if len(rr.entry.methods) != 0 {
		t.Errorf("websocket route has methods %v", rr.entry.methods)
	}
	rr2 := rtResolve(t, es[1], "")
	eq(t, rr2.name, "chat")
	eq(t, len(rr2.common.dependencies), 1)
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
	// Bad path and closure without a name are definition errors.
	bad := New()
	WebSocketRoute(bad, "ws", rtWS)
	WebSocketRoute(bad, "/c", func(context.Context, *WebSocket, struct{}) error { return nil })
	var be *exceptions.BuildError
	if !errors.As(bad.Build(), &be) || len(be.Errs) != 2 {
		t.Fatalf("Build() = %v, want 2 errors", bad.Build())
	}
}

func TestEntryCallsTheHandler(t *testing.T) {
	t.Parallel()
	h := &rtHandlers{}
	app := New()
	Put(app, "/me", h.updateUser)
	e := rtOnly(t, app)
	eq(t, e.inType, reflect.TypeFor[struct{}]())
	in := e.newIn()
	if _, ok := in.(*struct{}); !ok {
		t.Fatalf("newIn() = %T, want *struct{}", in)
	}
	out, err := e.call(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, out, any(rtItem{Name: "updated"}))
	eq(t, h.calls, 1)

	Get(app, "/items/{item_id}", readItem)
	e2 := app.router.snapshot()[1]
	eq(t, e2.inType, reflect.TypeFor[rtPathIn]())
	pin := e2.newIn().(*rtPathIn)
	pin.ItemID = 5
	if _, err := e2.call(context.Background(), pin); err != nil {
		t.Fatal(err)
	}

	var gotWS *WebSocket
	WebSocketRoute(app, "/ws", func(_ context.Context, ws *WebSocket, _ struct{}) error { gotWS = ws; return errors.New("boom") }, Name("w"))
	e3 := app.router.snapshot()[2]
	ws := &WebSocket{}
	if err := e3.wsCall(context.Background(), ws, e3.newIn()); err == nil || err.Error() != "boom" {
		t.Fatalf("wsCall error = %v", err)
	}
	if gotWS != ws {
		t.Fatal("wsCall did not pass the websocket")
	}
}

func TestOutAnalysis(t *testing.T) {
	t.Parallel()
	seq, seq2, sseSeq := rtSeq, rtSeq2, rtSSESeq
	tests := []struct {
		name   string
		reg    func(r Registrar)
		parent []commonConfig
		model  reflect.Type
		item   reflect.Type
		stream streamKind
	}{
		{"struct", func(r Registrar) { Get(r, "/x", readItem) }, nil, reflect.TypeFor[rtItem](), nil, streamNone},
		{"slice", func(r Registrar) { Get(r, "/x", listItems) }, nil, reflect.TypeFor[[]rtItem](), nil, streamNone},
		{"scalar", func(r Registrar) { Get(r, "/x", readFile) }, nil, reflect.TypeFor[string](), nil, streamNone},
		{"top-level pointer is documented as T", func(r Registrar) { Get(r, "/x", ptrOut) }, nil, reflect.TypeFor[rtItem](), nil, streamNone},
		{"any has no model", func(r Registrar) { Get(r, "/x", anyOut) }, nil, nil, nil, streamNone},
		{"responder has no model", func(r Registrar) { Get(r, "/x", responderOut) }, nil, nil, nil, streamNone},
		{"empty struct is a model with an allowed status", func(r Registrar) { Get(r, "/x", emptyOut) }, nil, reflect.TypeFor[struct{}](), nil, streamNone},
		{"empty struct is no content with 204", func(r Registrar) { Get(r, "/x", emptyOut, Status(204)) }, nil, nil, nil, streamNone},
		{"explicit model on any", func(r Registrar) { Get(r, "/x", anyOut, ResponseModel[rtItem]()) }, nil, reflect.TypeFor[rtItem](), nil, streamNone},
		{"explicit pointer model is dereferenced", func(r Registrar) { Get(r, "/x", anyOut, ResponseModel[*rtItem]()) }, nil, reflect.TypeFor[rtItem](), nil, streamNone},
		{"explicit model overrides the Out type", func(r Registrar) { Get(r, "/x", readItem, ResponseModel[[]rtItem]()) }, nil, reflect.TypeFor[[]rtItem](), nil, streamNone},
		{"explicit any disables the model", func(r Registrar) { Get(r, "/x", readItem, ResponseModel[any]()) }, nil, nil, nil, streamNone},
		{"Seq is JSON Lines", func(r Registrar) { Get(r, "/x", seq) }, nil, nil, reflect.TypeFor[rtItem](), streamJSONL},
		{"Seq2 item is dereferenced", func(r Registrar) { Get(r, "/x", seq2) }, nil, nil, reflect.TypeFor[rtItem](), streamJSONL},
		{"Seq with SSE class", func(r Registrar) { Get(r, "/x", seq, ResponseClass[responses.EventSourceResponse]()) }, nil, nil, reflect.TypeFor[rtItem](), streamSSE},
		{"SSE class from an outer level", func(r Registrar) { Get(r, "/x", seq) }, []commonConfig{{responseClass: reflect.TypeFor[responses.EventSourceResponse]()}}, nil, reflect.TypeFor[rtItem](), streamSSE},
		{"SSE of ServerSentEvent has no item type", func(r Registrar) { Get(r, "/x", sseSeq, ResponseClass[responses.EventSourceResponse]()) }, nil, nil, nil, streamSSE},
		{"Seq with another class is a raw stream", func(r Registrar) { Get(r, "/x", seq, ResponseClass[responses.StreamingResponse]()) }, nil, nil, nil, streamRaw},
		{"explicit model on a stream", func(r Registrar) { Get(r, "/x", seq, ResponseModel[rtItem]()) }, nil, reflect.TypeFor[rtItem](), nil, streamJSONL},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := New()
			tc.reg(app)
			rr := rtResolve(t, rtOnly(t, app), "", tc.parent...)
			eq(t, rr.responseModel, tc.model)
			eq(t, rr.streamItem, tc.item)
			eq(t, rr.stream, tc.stream)
		})
	}
}

func TestResolveReportsErrorsOfMergedLevels(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/x", readItem)
	e := rtOnly(t, app)
	// An outer level that declares a response with a model for a status without
	// a body is reported for the route that inherits it (FastAPI asserts it in
	// add_api_route with the combined responses).
	parent := commonConfig{responses: map[string]ResponseSpec{"205": {Model: reflect.TypeFor[rtItem]()}}}
	_, errs := e.resolve("", parent)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "Status code 205 must not have a response body") {
		t.Fatalf("errs = %v", errs)
	}
}

func TestRouteContextPassedToGenerateUniqueID(t *testing.T) {
	t.Parallel()
	var got RouteContext
	gen := func(rc RouteContext) string { got = rc; return "id_" + rc.Name }
	r := NewRouter(Prefix("/users"), Tags("r"), Deprecated(true))
	APIRoute(r, "/{user_id:int}", []string{"GET", "HEAD"}, readItem,
		Tags("t"), Summary("S"), GenerateUniqueID(gen), IncludeInSchema(false))
	rr := rtResolve(t, rtOnly(t, r), "/v1", commonConfig{tags: []string{"app"}})
	eq(t, rr.uniqueID, "id_read_item")
	eq(t, got, RouteContext{
		Name:            "read_item",
		Path:            "/v1/users/{user_id:int}",
		PathFormat:      "/v1/users/{user_id}",
		Methods:         []string{"GET", "HEAD"},
		Tags:            []string{"app", "r", "t"},
		OperationID:     "",
		Summary:         "S",
		Deprecated:      true,
		IncludeInSchema: false,
	})
	eq(t, rr.context(), RouteContext{
		Name: "read_item", Path: "/v1/users/{user_id:int}", PathFormat: "/v1/users/{user_id}",
		Methods: []string{"GET", "HEAD"}, Tags: []string{"app", "r", "t"}, OperationID: "id_read_item",
		Summary: "S", Deprecated: true, IncludeInSchema: false,
	})
}

func TestGenerateUniqueIDPrecedence(t *testing.T) {
	t.Parallel()
	// Port of tests/test_generate_unique_id_function.py: the function of the
	// most specific level wins. Levels: app (foo), the router (bar), the include
	// call (baz), the route.
	foo := func(rc RouteContext) string { return "foo_" + rc.Name }
	bar := func(rc RouteContext) string { return "bar_" + rc.Name }
	baz := func(rc RouteContext) string { return "baz_" + rc.Name }
	appLevel := commonConfig{generateUniqueID: foo}
	includeLevel := commonConfig{generateUniqueID: baz}
	tests := []struct {
		name    string
		router  []RouterOption
		route   []RouteOption
		parents []commonConfig
		want    string
	}{
		{"app level", nil, nil, []commonConfig{appLevel}, "foo_post_root"},
		{"router overrides app", []RouterOption{GenerateUniqueID(bar)}, nil, []commonConfig{appLevel}, "bar_post_root"},
		{"router beats include", []RouterOption{GenerateUniqueID(bar)}, nil, []commonConfig{appLevel, includeLevel}, "bar_post_root"},
		{"include beats app", nil, nil, []commonConfig{appLevel, includeLevel}, "baz_post_root"},
		{"route beats router", []RouterOption{GenerateUniqueID(bar)}, []RouteOption{GenerateUniqueID(baz)}, []commonConfig{appLevel}, "baz_post_root"},
		{"route beats app", nil, []RouteOption{GenerateUniqueID(baz)}, []commonConfig{appLevel}, "baz_post_root"},
		{"default when nothing is set", nil, nil, nil, "post_root__post"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := NewRouter(tc.router...)
			Post(r, "/", postRoot, tc.route...)
			rr := rtResolve(t, rtOnly(t, r), "", tc.parents...)
			eq(t, rr.uniqueID, tc.want)
		})
	}
}

func TestExplicitOperationIDSkipsTheGenerator(t *testing.T) {
	t.Parallel()
	called := false
	r := NewRouter()
	Get(r, "/x", readItem, OperationID("explicit"), GenerateUniqueID(func(RouteContext) string { called = true; return "gen" }))
	rr := rtResolve(t, rtOnly(t, r), "")
	eq(t, rr.uniqueID, "explicit")
	if called {
		t.Error("generator called although operation_id is set")
	}
}

func TestDuplicateOperationIDs(t *testing.T) {
	t.Parallel()
	same := GenerateUniqueID(func(RouteContext) string { return "foo" })
	app := New(same)
	Post(app, "/", postRoot)
	Post(app, "/second", postSecond)
	Post(app, "/third", postSecond)
	Post(app, "/hidden", postSecond, IncludeInSchema(false))
	rrs, errs := app.resolveRoutes()
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	msgs := duplicateOperationIDs(rrs)
	// FastAPI warns for every operation after the first with the same id, and
	// only for routes that are in the schema.
	want := []string{
		"Duplicate Operation ID foo for function post_second",
		"Duplicate Operation ID foo for function post_second",
	}
	eq(t, msgs, want)

	// A route with several methods reports the same id once per extra method.
	app2 := New()
	APIRoute(app2, "/x", []string{"GET", "POST"}, readItem)
	rrs2, _ := app2.resolveRoutes()
	eq(t, duplicateOperationIDs(rrs2), []string{"Duplicate Operation ID read_item_x_get for function read_item"})

	app3 := New()
	Get(app3, "/a", readItem)
	Get(app3, "/b", readItem)
	rrs3, _ := app3.resolveRoutes()
	eq(t, len(duplicateOperationIDs(rrs3)), 0)
}

func TestBodyAllowedForStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		key  string
		want bool
		ok   bool
	}{
		{"200", true, true}, {"201", true, true}, {"204", false, true}, {"205", false, true}, {"304", false, true},
		{"100", false, true}, {"199", false, true}, {"404", true, true}, {"default", true, true}, {"DEFAULT", true, true},
		{"1XX", true, true}, {"2XX", true, true}, {"5xx", true, true}, {"6XX", false, false}, {"abc", false, false},
		{"", false, false}, {"99", false, false}, {"1000", false, false}, {"20", false, false}, {"+200", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			allowed, valid := responseKeyBodyAllowed(tc.key)
			if valid != tc.ok || (valid && allowed != tc.want) {
				t.Errorf("responseKeyBodyAllowed(%q) = %v, %v; want %v, %v", tc.key, allowed, valid, tc.want, tc.ok)
			}
		})
	}
}

type rtSSE struct{ responses.EventSourceResponse }
type rtSSEPtr struct{ *rtSSE }
type rtCycle struct{ *rtCycle }

func TestEventSourceClassDetection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  reflect.Type
		want bool
	}{
		{"EventSourceResponse", reflect.TypeFor[responses.EventSourceResponse](), true},
		{"embedding it", reflect.TypeFor[rtSSE](), true},
		{"embedding a pointer to an embedder", reflect.TypeFor[rtSSEPtr](), true},
		{"pointer", reflect.TypeFor[*rtSSE](), true},
		{"StreamingResponse", reflect.TypeFor[responses.StreamingResponse](), false},
		{"HTMLResponse", reflect.TypeFor[responses.HTMLResponse](), false},
		{"a self-embedding type terminates", reflect.TypeFor[rtCycle](), false},
		{"nil", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			eq(t, isEventSourceClass(tc.typ), tc.want)
		})
	}
	app := New()
	Get(app, "/x", rtSeq, ResponseClass[rtSSE]())
	rr := rtResolve(t, rtOnly(t, app), "")
	eq(t, rr.stream, streamSSE)
}

// leafFields returns the non-struct fields of v (recursing into struct fields)
// as settable values, with their names.
func leafFields(v reflect.Value) (names []string, vals []reflect.Value) {
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() == reflect.Struct {
			n, vs := leafFields(f)
			names, vals = append(names, n...), append(vals, vs...)
			continue
		}
		// The fields are unexported: reach them through their address.
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		names, vals = append(names, v.Type().Field(i).Name), append(vals, f)
	}
	return names, vals
}

// unsupportedWebSocketOptions lists the options explicitly; this test makes
// sure that a field added to routeConfig is added to the list too.
func TestUnsupportedWebSocketOptionsListsEveryField(t *testing.T) {
	t.Parallel()
	var probe routeConfig
	names, _ := leafFields(reflect.ValueOf(&probe).Elem())
	if len(names) < 20 {
		t.Fatalf("only %d fields found", len(names))
	}
	for i, name := range names {
		var c routeConfig
		_, vals := leafFields(reflect.ValueOf(&c).Elem())
		setNonZero(t, vals[i])
		got := unsupportedWebSocketOptions(c)
		if name == "name" || name == "dependencies" || name == "ext" {
			if len(got) != 0 {
				t.Errorf("field %s is accepted for WebSockets but reported: %v", name, got)
			}
			continue
		}
		if len(got) != 1 {
			t.Errorf("field %s is not covered by unsupportedWebSocketOptions (got %v)", name, got)
		}
	}
	// And the zero config reports nothing.
	eq(t, len(unsupportedWebSocketOptions(routeConfig{})), 0)
}

func setNonZero(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Func:
		v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value {
			return []reflect.Value{reflect.Zero(v.Type().Out(0))}
		}))
	case reflect.Interface:
		v.Set(reflect.ValueOf(reflect.TypeFor[int]()))
	default:
		t.Fatalf("setNonZero: unsupported kind %s", v.Kind())
	}
}
