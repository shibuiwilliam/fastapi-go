package core

import (
	"context"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Expectations come from .ref/fastapi/fastapi/routing.py (APIRouter.__init__,
// add_api_route, _RouterIncludeContext.for_include / combine,
// _EffectiveRouteContext.from_api_route) and docs/reference/fastapi-core.md §2.

func TestNewRouterPrefixValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prefix string
		want   string // substring of the error; "" means valid
	}{
		{"", ""},
		{"/users", ""},
		{"/users/{id}", ""},
		{"users", `must start with "/"`},
		{"/users/", `must not end with "/"`},
		{"/", `must not end with "/"`},
	}
	for _, tc := range tests {
		t.Run(tc.prefix, func(t *testing.T) {
			t.Parallel()
			r := NewRouter(Prefix(tc.prefix))
			errs := r.definitionErrors(map[*APIRouter]bool{})
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("errors = %v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), tc.want) {
				t.Fatalf("errors = %v, want one containing %q", errs, tc.want)
			}
		})
	}
}

func TestNewRouterConfigValidation(t *testing.T) {
	t.Parallel()
	r := NewRouter(MaxBodySize(-1), MaxFormFields(-2), MaxFormFiles(-3), MaxFormPartSize(-4))
	errs := r.definitionErrors(map[*APIRouter]bool{})
	if len(errs) != 4 {
		t.Fatalf("errors = %v, want 4", errs)
	}
}

func TestNewRouterIgnoresNilOptions(t *testing.T) {
	t.Parallel()
	r := NewRouter(nil, Tags("a"), nil)
	eq(t, r.cfg.common.tags, []string{"a"})
}

func TestRouterDefaultsAreBakedIntoRoutes(t *testing.T) {
	t.Parallel()
	// FastAPI add_api_route: tags, dependencies and callbacks are the router's
	// followed by the route's; responses are merged with the route winning;
	// deprecated is an OR; include_in_schema is an AND; response_class,
	// generate_unique_id_function, strict_content_type and max_body_size take
	// the route's value when it is set and the router's otherwise.
	cb := NewRouter()
	r := NewRouter(
		Tags("r1", "r2"),
		Dependencies(di.Dep[rtItem]()),
		Responses(map[string]ResponseSpec{"404": {Description: "router"}, "500": {Description: "router500"}}),
		Callbacks(cb),
		Deprecated(false),
		IncludeInSchema(true),
		ResponseClass[responses.HTMLResponse](),
		StrictContentType(false),
		MaxBodySize(100),
		MaxFormFields(10),
		MaxFormFiles(20),
	)
	Get(r, "/x", readItem,
		Tags("t"),
		Dependencies(di.Dep[rtPathIn]()),
		Responses(map[string]ResponseSpec{"404": {Description: "route"}}),
		Callbacks(NewRouter()),
		Deprecated(true),
		MaxBodySize(5),
		MaxFormFields(1),
	)
	c := rtOnly(t, r).common
	eq(t, c.tags, []string{"r1", "r2", "t"})
	eq(t, len(c.dependencies), 2)
	eq(t, di.SpecOf(c.dependencies[0]).Type, reflect.TypeFor[rtItem]())
	eq(t, di.SpecOf(c.dependencies[1]).Type, reflect.TypeFor[rtPathIn]())
	eq(t, c.responses["404"].Description, "route")
	eq(t, c.responses["500"].Description, "router500")
	eq(t, len(c.callbacks), 2)
	eq(t, c.callbacks[0], cb)
	eq(t, *c.deprecated, true)
	eq(t, *c.includeInSchema, true)
	eq(t, c.responseClass, reflect.TypeFor[responses.HTMLResponse]())
	eq(t, *c.strictContentType, false)
	eq(t, *c.maxBodySize, int64(5))
	eq(t, *c.maxFormFields, 1)
	eq(t, *c.maxFormFiles, 20)
	if c.maxFormPartSize != nil {
		t.Error("maxFormPartSize must stay unset")
	}
}

func TestCombineCommon(t *testing.T) {
	t.Parallel()
	t.Run("zero values", func(t *testing.T) {
		t.Parallel()
		got := combineCommon(commonConfig{}, commonConfig{})
		if !reflect.ValueOf(got).IsZero() {
			t.Fatalf("got %#v", got)
		}
	})
	t.Run("slices concatenate parent first without sharing storage", func(t *testing.T) {
		t.Parallel()
		parent := commonConfig{tags: make([]string, 1, 8)}
		parent.tags[0] = "p"
		a := combineCommon(parent, commonConfig{tags: []string{"a"}})
		b := combineCommon(parent, commonConfig{tags: []string{"b"}})
		eq(t, a.tags, []string{"p", "a"})
		eq(t, b.tags, []string{"p", "b"})
		eq(t, parent.tags, []string{"p"})
	})
	t.Run("responses: child wins on clashes", func(t *testing.T) {
		t.Parallel()
		got := combineCommon(
			commonConfig{responses: map[string]ResponseSpec{"404": {Description: "p"}, "400": {Description: "p400"}}},
			commonConfig{responses: map[string]ResponseSpec{"404": {Description: "c"}}},
		)
		eq(t, got.responses["404"].Description, "c")
		eq(t, got.responses["400"].Description, "p400")
	})
	t.Run("response specs get their own top-level maps", func(t *testing.T) {
		t.Parallel()
		p := commonConfig{responses: map[string]ResponseSpec{"404": {Content: map[string]any{"a": 1}, Extra: map[string]any{"b": 2}}}}
		got := combineCommon(p, commonConfig{})
		got.responses["404"].Content["z"] = 9
		got.responses["404"].Extra["z"] = 9
		eq(t, len(p.responses["404"].Content), 1)
		eq(t, len(p.responses["404"].Extra), 1)
	})
	t.Run("inputs are not modified", func(t *testing.T) {
		t.Parallel()
		p := commonConfig{responses: map[string]ResponseSpec{"1": {}}}
		c := commonConfig{responses: map[string]ResponseSpec{"2": {}}}
		_ = combineCommon(p, c)
		eq(t, len(p.responses), 1)
		eq(t, len(c.responses), 1)
	})
	t.Run("deprecated is an OR", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			p, c *bool
			want *bool
		}{
			{nil, nil, nil},
			{ptr(true), nil, ptr(true)},
			{nil, ptr(true), ptr(true)},
			{ptr(true), ptr(false), ptr(true)},
			{ptr(false), ptr(false), ptr(false)},
			{ptr(false), nil, ptr(false)},
		}
		for _, tc := range tests {
			got := combineCommon(commonConfig{deprecated: tc.p}, commonConfig{deprecated: tc.c}).deprecated
			eq(t, got, tc.want)
		}
	})
	t.Run("include_in_schema is an AND", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			p, c *bool
			want *bool
		}{
			{nil, nil, nil},
			{ptr(false), nil, ptr(false)},
			{nil, ptr(false), ptr(false)},
			{ptr(true), ptr(false), ptr(false)},
			{ptr(true), ptr(true), ptr(true)},
			{ptr(false), ptr(true), ptr(false)},
		}
		for _, tc := range tests {
			got := combineCommon(commonConfig{includeInSchema: tc.p}, commonConfig{includeInSchema: tc.c}).includeInSchema
			eq(t, got, tc.want)
		}
	})
	t.Run("scalars: child wins when set", func(t *testing.T) {
		t.Parallel()
		p := commonConfig{
			responseClass: reflect.TypeFor[responses.HTMLResponse](), strictContentType: ptr(true), parallelDependencies: ptr(true),
			maxBodySize: ptr(int64(1)), maxFormFields: ptr(1), maxFormFiles: ptr(2), maxFormPartSize: ptr(int64(3)),
		}
		c := commonConfig{
			responseClass: reflect.TypeFor[responses.PlainTextResponse](), strictContentType: ptr(false), parallelDependencies: ptr(false),
			maxBodySize: ptr(int64(10)), maxFormFields: ptr(11),
		}
		got := combineCommon(p, c)
		eq(t, got.responseClass, reflect.TypeFor[responses.PlainTextResponse]())
		eq(t, *got.strictContentType, false)
		eq(t, *got.parallelDependencies, false)
		eq(t, *got.maxBodySize, int64(10))
		eq(t, *got.maxFormFields, 11)
		// Each form limit is inherited independently.
		eq(t, *got.maxFormFiles, 2)
		eq(t, *got.maxFormPartSize, int64(3))
		// And the parent's values survive an empty child.
		got = combineCommon(p, commonConfig{})
		eq(t, got.responseClass, reflect.TypeFor[responses.HTMLResponse]())
		eq(t, *got.maxBodySize, int64(1))
	})
	t.Run("generateUniqueID", func(t *testing.T) {
		t.Parallel()
		p := func(RouteContext) string { return "p" }
		c := func(RouteContext) string { return "c" }
		eq(t, combineCommon(commonConfig{generateUniqueID: p}, commonConfig{generateUniqueID: c}).generateUniqueID(RouteContext{}), "c")
		eq(t, combineCommon(commonConfig{generateUniqueID: p}, commonConfig{}).generateUniqueID(RouteContext{}), "p")
		if combineCommon(commonConfig{}, commonConfig{}).generateUniqueID != nil {
			t.Error("generateUniqueID must stay nil")
		}
	})
}

func TestResolveAppliesTheParentLevelsInOrder(t *testing.T) {
	t.Parallel()
	// Levels from outermost to innermost: app, include, router and route (the
	// last two are already merged in the entry). Tags and dependencies are in
	// that order; deprecated is OR-ed and include_in_schema AND-ed across all.
	r := NewRouter(Tags("router"), Dependencies(di.Dep[rtPathIn]()))
	Get(r, "/x", readItem, Tags("route"), Deprecated(true))
	app := commonConfig{tags: []string{"app"}, dependencies: []di.Dependency{di.Dep[rtItem]()}, includeInSchema: ptr(true)}
	inc := commonConfig{tags: []string{"include"}, includeInSchema: ptr(false)}
	rr := rtResolve(t, rtOnly(t, r), "", app, inc)
	eq(t, rr.common.tags, []string{"app", "include", "router", "route"})
	eq(t, di.SpecOf(rr.common.dependencies[0]).Type, reflect.TypeFor[rtItem]())
	eq(t, di.SpecOf(rr.common.dependencies[1]).Type, reflect.TypeFor[rtPathIn]())
	eq(t, rr.includeInSchema(), false)
	eq(t, rr.deprecated(), true)
}

func TestRouterRegistrationNotifiesSubscribers(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	var n atomic.Int32
	r.subscribe(func() { n.Add(1) })
	r.subscribe(func() { n.Add(10) })
	Get(r, "/a", readItem)
	eq(t, n.Load(), int32(11))
	Post(r, "/b", readItem)
	eq(t, n.Load(), int32(22))
}

func TestRouterSnapshotIsStable(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	Get(r, "/a", readItem)
	snap := r.snapshot()
	Get(r, "/b", readItem)
	eq(t, len(snap), 1)
	eq(t, len(r.snapshot()), 2)
	eq(t, snap[0].path, "/a")
}

func TestRouterConcurrentRegistration(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	var seen atomic.Int32
	r.subscribe(func() { seen.Add(1) })
	const writers, perWriter = 8, 25
	var wg sync.WaitGroup
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range perWriter {
				Get(r, "/x", readItem)
				_ = r.snapshot()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			for _, e := range r.snapshot() {
				_ = e.path
			}
		}
	}()
	wg.Wait()
	eq(t, len(r.snapshot()), writers*perWriter)
	eq(t, seen.Load(), int32(writers*perWriter))
}

func TestAppRegistrationInvalidatesTheBuild(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/a", readItem)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	if app.built.Load() == nil {
		t.Fatal("Build did not store its result")
	}
	// A late route makes the next Build compile again ...
	Get(app, "/b", readItem, Name("other"))
	if app.built.Load() != nil {
		t.Fatal("registration after Build must invalidate the build")
	}
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	// ... and a late definition error is reported.
	Get(app, "no-slash", readItem)
	if app.built.Load() != nil {
		t.Fatal("registration after Build must invalidate the build")
	}
	if err := app.Build(); err == nil {
		t.Fatal("Build must report the late definition error")
	}
}

func TestAppChecksAreInstalledOnce(t *testing.T) {
	t.Parallel()
	app := New()
	for range 5 {
		Get(app, "/x", readItem)
	}
	app.mu.Lock()
	n := len(app.checks)
	app.mu.Unlock()
	eq(t, n, 1)
}

func TestAppDefaultsAreAppliedWhenResolving(t *testing.T) {
	t.Parallel()
	app := New(Tags("app"), Deprecated(true), ResponseClass[responses.HTMLResponse](), MaxBodySize(7))
	Get(app, "/x", readItem, Tags("route"))
	rrs, errs := app.resolveRoutes()
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	eq(t, len(rrs), 1)
	eq(t, rrs[0].common.tags, []string{"app", "route"})
	eq(t, rrs[0].deprecated(), true)
	eq(t, rrs[0].common.responseClass, reflect.TypeFor[responses.HTMLResponse]())
	eq(t, *rrs[0].common.maxBodySize, int64(7))
}

func rtClosure() func(context.Context, struct{}) (rtItem, error) {
	return func(context.Context, struct{}) (rtItem, error) { return rtItem{}, nil }
}

func TestWebhookRoutesAreCheckedAndInvalidate(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/a", readItem)
	// A webhook path is a name; it need not start with "/".
	Post(app.Webhooks(), "new-subscription", readItem)
	if err := app.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
	// Registering on app.Webhooks() after Build makes the next Build compile
	// again, and a definition error in it is reported.
	Post(app.Webhooks(), "/x", rtClosure())
	if app.built.Load() != nil {
		t.Fatal("webhook registration must invalidate the build")
	}
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("Build() = %v", err)
	}
}

func TestWebhooksOnlyApp(t *testing.T) {
	t.Parallel()
	// Nothing is registered on the app itself.
	app := New()
	Post(app.Webhooks(), "/x", rtClosure())
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("Build() = %v", err)
	}
}

func TestWebhooksOptionRouter(t *testing.T) {
	t.Parallel()
	wh := NewRouter()
	app := New(Webhooks(wh))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	Post(wh, "new-subscription", readItem)
	if app.built.Load() != nil {
		t.Fatal("registration on the Webhooks router must invalidate the build")
	}
	if err := app.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
	Post(wh, "other", rtClosure())
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("Build() = %v", err)
	}
}

func TestCallbackRouters(t *testing.T) {
	t.Parallel()
	// The callback path of the OpenAPI callbacks tutorial is an expression.
	const cbPath = "{$callback_url}/invoices/{$request.body.id}"
	t.Run("route-level callback", func(t *testing.T) {
		t.Parallel()
		cb := NewRouter()
		Post(cb, cbPath, readItem)
		app := New()
		Get(app, "/a", readItem, Callbacks(cb))
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
		es := cb.snapshot()
		rr, errs := es[0].resolveAs(resolveDoc, "")
		if len(errs) != 0 || rr == nil {
			t.Fatalf("resolve: %v", errs)
		}
		eq(t, rr.pathFormat, cbPath)
		// A late registration on the callback router makes the app compile again.
		Post(cb, "x", rtClosure())
		if app.built.Load() != nil {
			t.Fatal("callback registration must invalidate the build")
		}
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("app-level callback", func(t *testing.T) {
		t.Parallel()
		cb := NewRouter()
		Post(cb, cbPath, rtClosure())
		app := New(Callbacks(cb))
		Get(app, "/a", readItem)
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("app-level callback without routes, registered after build", func(t *testing.T) {
		t.Parallel()
		cb := NewRouter()
		app := New(Callbacks(cb))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		Post(cb, cbPath, readItem)
		if app.built.Load() != nil {
			t.Fatal("callback registration must invalidate the build")
		}
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("nested callbacks are checked", func(t *testing.T) {
		t.Parallel()
		inner := NewRouter()
		Post(inner, "x", rtClosure())
		outer := NewRouter()
		Post(outer, cbPath, readItem, Callbacks(inner))
		app := New(Callbacks(outer))
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("a callback status without a body", func(t *testing.T) {
		t.Parallel()
		cb := NewRouter()
		Post(cb, cbPath, readItem, Status(204))
		app := New(Callbacks(cb))
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "Status code 204 must not have a response body") {
			t.Fatalf("Build() = %v", err)
		}
	})
}

// test_empty_router.py: a router route "" is completed by the include prefix.
func TestEmptyPathRoutes(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	Get(r, "", readItem)
	e := rtOnly(t, r)
	// Registration accepts the empty path.
	eq(t, len(e.errs), 0)
	rr, errs := e.resolveAs(resolveIncluded, "/prefix")
	if len(errs) != 0 || rr == nil {
		t.Fatalf("errs = %v", errs)
	}
	eq(t, rr.path, "/prefix")
	eq(t, rr.pathFormat, "/prefix")
	eq(t, rr.uniqueID, "read_item_prefix_get")
	// Both the include prefix and the path empty is an include-time error.
	_, errs = e.resolveAs(resolveIncluded, "")
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "Prefix and path cannot be both empty") {
		t.Fatalf("errs = %v", errs)
	}
	// A route registered directly on the app is a Starlette Route: it must start with "/".
	app := New()
	Get(app, "", readItem)
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), `must start with "/"`) {
		t.Fatalf("Build() = %v", err)
	}
	// A router prefix completes the path.
	r2 := NewRouter(Prefix("/users"))
	Get(r2, "", readItem)
	app2 := New()
	app2.router.add(rtOnly(t, r2))
	if err := app2.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
}

func TestResolveChecksTheJoinedPath(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	Get(r, "items", readItem)
	e := rtOnly(t, r)
	eq(t, len(e.errs), 0)
	if _, errs := e.resolve(""); len(errs) != 1 {
		t.Fatalf("errs = %v", errs)
	}
	// A prefix that makes the path start with "/" is accepted, as in FastAPI
	// where the joined path is what Starlette checks.
	rr, errs := e.resolveAs(resolveIncluded, "/v1")
	if len(errs) != 0 || rr.path != "/v1items" {
		t.Fatalf("rr = %+v errs = %v", rr, errs)
	}
	// A bad convertor in the joined path is reported by resolve.
	r2 := NewRouter()
	Get(r2, "{id:nope}", readItem)
	if _, errs := rtOnly(t, r2).resolveAs(resolveIncluded, "/x/"); len(errs) != 1 || !strings.Contains(errs[0].Error(), "Unknown path convertor 'nope'") {
		t.Fatalf("errs = %v", errs)
	}
	// Documentation-only routes are not checked.
	if _, errs := e.resolveAs(resolveDoc, ""); len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
}

type embeddedApp struct{ *App }
type embeddedRouter struct{ *APIRouter }

func TestRegistrarEmbedding(t *testing.T) {
	t.Parallel()
	app := New()
	Get(embeddedApp{app}, "/a", readItem)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	Get(embeddedApp{app}, "/c", rtClosure())
	if app.built.Load() != nil {
		t.Fatal("registration through an embedding type must invalidate the build")
	}
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("Build() = %v", err)
	}
	eq(t, len(app.router.snapshot()), 2)

	r := NewRouter()
	Get(embeddedRouter{r}, "/a", readItem)
	eq(t, len(r.snapshot()), 1)
}

func TestSubscribeAppDoesNotRetainTheApp(t *testing.T) {
	// Not parallel: it relies on the garbage collector.
	shared := NewRouter()
	const n = 1000
	var first weak.Pointer[App]
	for i := range n {
		app := New()
		shared.subscribeApp(app)
		if i == 0 {
			first = weak.Make(app)
		}
	}
	eq(t, len(shared.subs), n)
	for range 3 {
		runtime.GC()
	}
	if first.Value() != nil {
		t.Fatal("the shared router keeps an App alive")
	}
	// The dead subscriptions are dropped by the next registration.
	Get(shared, "/x", readItem)
	if got := len(shared.subs); got != 0 {
		t.Fatalf("%d subscriptions left after a registration", got)
	}
}

func TestSubscribeAppInvalidatesAndUnsubscribes(t *testing.T) {
	t.Parallel()
	shared := NewRouter()
	app := New()
	Get(app, "/a", readItem)
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	unsub := shared.subscribeApp(app)
	Get(shared, "/s", readItem)
	if app.built.Load() != nil {
		t.Fatal("registration on a subscribed router must invalidate the build")
	}
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	unsub()
	Get(shared, "/t", readItem)
	if app.built.Load() == nil {
		t.Fatal("an unsubscribed App must not be invalidated")
	}
}

func TestBuildWarningsAreLoggedOnce(t *testing.T) {
	t.Parallel()
	app := New()
	if !app.warnOnce("m") {
		t.Fatal("first warning must be logged")
	}
	if app.warnOnce("m") {
		t.Fatal("a repeated warning must be suppressed")
	}
	if !app.warnOnce("other") {
		t.Fatal("a different warning must be logged")
	}
}

func TestStandaloneRouterDoesNotNeedAnApp(t *testing.T) {
	t.Parallel()
	r := NewRouter(Prefix("/users"))
	Get(r, "/me", readItem)
	Get(r, "bad", readItem)
	errs := r.definitionErrors(map[*APIRouter]bool{})
	// The bad route is "/usersbad": it starts with "/" because of the prefix, so
	// it is accepted (as in FastAPI, where prefix + path is what is checked).
	eq(t, len(errs), 0)
	eq(t, r.snapshot()[1].path, "/usersbad")
}
