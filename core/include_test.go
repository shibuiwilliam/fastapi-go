package core

import (
	"context"
	"fmt"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Expectations come from the reference implementation:
//
//   - .ref/fastapi/fastapi/routing.py: APIRouter.include_router,
//     _RouterIncludeContext.for_include / combine,
//     _EffectiveRouteContext.from_api_route, _IncludedRouter
//   - .ref/fastapi/tests/test_include_router_defaults_overrides.py (the five
//     level matrix), test_router_include_context.py, test_empty_router.py,
//     test_router_prefix_with_template.py, test_include_route.py
//   - docs/reference/fastapi-core.md §2

// Response classes and dependency markers of the five-level matrix. The level
// is in the name; ResponseClass makes the level observable.
type (
	incRC0 struct{ responses.JSONResponse }
	incRC1 struct{ responses.JSONResponse }
	incRC2 struct{ responses.JSONResponse }
	incRC3 struct{ responses.JSONResponse }
	incRC4 struct{ responses.JSONResponse }
	incRC5 struct{ responses.JSONResponse }

	incD0 struct{}
	incD1 struct{}
	incD2 struct{}
	incD3 struct{}
	incD4 struct{}
	incD5 struct{}
)

var (
	incRCOf = []Option{
		ResponseClass[incRC0](), ResponseClass[incRC1](), ResponseClass[incRC2](),
		ResponseClass[incRC3](), ResponseClass[incRC4](), ResponseClass[incRC5](),
	}
	incRCTypes = []reflect.Type{
		reflect.TypeFor[incRC0](), reflect.TypeFor[incRC1](), reflect.TypeFor[incRC2](),
		reflect.TypeFor[incRC3](), reflect.TypeFor[incRC4](), reflect.TypeFor[incRC5](),
	}
	incDepOf = []di.Dependency{
		di.Dep[incD0](), di.Dep[incD1](), di.Dep[incD2](), di.Dep[incD3](), di.Dep[incD4](), di.Dep[incD5](),
	}
)

// incProvide registers a provider for each of the dependency markers: Build
// requires every Dependencies entry to be resolvable (P3-01).
func incProvide(a *App) *App {
	ProvideValue(a, incD0{})
	ProvideValue(a, incD1{})
	ProvideValue(a, incD2{})
	ProvideValue(a, incD3{})
	ProvideValue(a, incD4{})
	ProvideValue(a, incD5{})
	return a
}

// incEcho is a handler that answers with s, so that a test can see which route
// served a request.
func incEcho(s string) func(context.Context, struct{}) (string, error) {
	return func(context.Context, struct{}) (string, error) { return s, nil }
}

// incGet sends a request to a.
func incGet(a *App, method, target string) (code int, body string, allow string) {
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec.Code, strings.TrimSpace(rec.Body.String()), rec.Header().Get("Allow")
}

// incRoutes resolves a and returns the routes by path; it fails the test on
// definition errors.
func incRoutes(t testing.TB, a *App) map[string]*resolvedRoute {
	t.Helper()
	rrs, errs := a.resolveRoutes()
	if len(errs) != 0 {
		t.Fatalf("resolveRoutes: %v", errs)
	}
	m := map[string]*resolvedRoute{}
	for _, rr := range rrs {
		if _, dup := m[rr.path]; dup {
			t.Fatalf("path %s resolved twice", rr.path)
		}
		m[rr.path] = rr
	}
	return m
}

func incPaths(rrs []*resolvedRoute) (out []string) {
	for _, rr := range rrs {
		out = append(out, rr.path)
	}
	return out
}

func depTypes(deps []di.Dependency) (out []reflect.Type) {
	for _, d := range deps {
		out = append(out, di.SpecOf(d).Type)
	}
	return out
}

func respKeys(m map[string]ResponseSpec) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ---------------------------------------------------------------------------
// test_include_router_defaults_overrides.py

// incMatrix builds the application of the Python test: an app and two routers
// at levels 2 and 4, each of them in an overriding and in a default flavour,
// included with and without options.
func incMatrix() *App {
	cb := make([]*APIRouter, 6)
	for i := range cb {
		cb[i] = NewRouter()
		Get(cb[i], "/", incEcho("cb"), Name(fmt.Sprintf("callback%d", i)))
	}
	resp := func(a, b, level int) Option {
		return Responses(map[string]ResponseSpec{
			fmt.Sprint(a): {Description: fmt.Sprintf("Client error level %d", level)},
			fmt.Sprint(b): {Description: fmt.Sprintf("Server error level %d", level)},
		})
	}
	app := incProvide(New(
		Dependencies(incDepOf[0]),
		resp(400, 500, 0),
		incRCOf[0],
		Callbacks(cb[0]),
	))
	router2Override := NewRouter(
		Prefix("/level2"), Tags("level2a", "level2b"), Dependencies(incDepOf[2]),
		resp(402, 502, 2), incRCOf[2], Callbacks(cb[2]), Deprecated(true),
	)
	router2Default := NewRouter()
	router4Override := NewRouter(
		Prefix("/level4"), Tags("level4a", "level4b"), Dependencies(incDepOf[4]),
		resp(404, 504, 4), incRCOf[4], Callbacks(cb[4]), Deprecated(true),
	)
	router4Default := NewRouter()

	override := func(level int, tagPrefix string) []RouteOption {
		return []RouteOption{
			Tags(tagPrefix+"a", tagPrefix+"b"),
			resp(400+level, 500+level, level),
			Deprecated(true),
			Callbacks(cb[level]),
			Dependencies(incDepOf[level]),
			incRCOf[level],
		}
	}
	Get(app, "/override1", incEcho("path1_override"), append(override(1, "path1"), Name("path1_override"))...)
	Get(app, "/default1", incEcho("path1_default"), Name("path1_default"))
	for _, r := range []*APIRouter{router2Override, router2Default} {
		Get(r, "/override3", incEcho("path3_override"), append(override(3, "path3"), Name("path3_override"))...)
		Get(r, "/default3", incEcho("path3_default"), Name("path3_default"))
	}
	for _, r := range []*APIRouter{router4Override, router4Default} {
		Get(r, "/override5", incEcho("path5_override"), append(override(5, "path5"), Name("path5_override"))...)
		Get(r, "/default5", incEcho("path5_default"), Name("path5_default"))
	}
	level3 := []IncludeOption{
		Prefix("/level3"), Tags("level3a", "level3b"), Dependencies(incDepOf[3]),
		resp(403, 503, 3), incRCOf[3], Callbacks(cb[3]),
	}
	level1 := []IncludeOption{
		Prefix("/level1"), Tags("level1a", "level1b"), Dependencies(incDepOf[1]),
		resp(401, 501, 1), incRCOf[1], Callbacks(cb[1]),
	}
	for _, r2 := range []*APIRouter{router2Override, router2Default} {
		r2.IncludeRouter(router4Override, level3...)
		r2.IncludeRouter(router4Default, level3...)
		r2.IncludeRouter(router4Override)
		r2.IncludeRouter(router4Default)
	}
	app.IncludeRouter(router2Override, level1...)
	app.IncludeRouter(router2Default, level1...)
	app.IncludeRouter(router2Override)
	app.IncludeRouter(router2Default)
	return app
}

// incWant is the expectation of one cell of the matrix: o[i] says that level i
// overrides.
func incWant(o [6]bool, routeLevel3 bool) (tags []string, deps []reflect.Type, codes []string, cbs int, class reflect.Type, deprecated bool) {
	class = incRCTypes[0]
	deps = []reflect.Type{reflect.TypeFor[incD0]()}
	codes = []string{"400", "500"}
	cbs = 1
	tagNames := []string{"", "level1", "level2", "level3", "level4", "path5"}
	if routeLevel3 {
		// In the three-level test the third level is the route itself.
		tagNames[3] = "path3"
	}
	depTypesOf := []reflect.Type{
		nil, reflect.TypeFor[incD1](), reflect.TypeFor[incD2](), reflect.TypeFor[incD3](),
		reflect.TypeFor[incD4](), reflect.TypeFor[incD5](),
	}
	for l := 1; l <= 5; l++ {
		if !o[l] {
			continue
		}
		tags = append(tags, tagNames[l]+"a", tagNames[l]+"b")
		deps = append(deps, depTypesOf[l])
		codes = append(codes, fmt.Sprint(400+l), fmt.Sprint(500+l))
		cbs++
		class = incRCTypes[l]
		// Routers 2 and 4 and the routes are deprecated; the include options are not.
		if l == 2 || l == 4 || l == 5 || (l == 3 && routeLevel3) {
			deprecated = true
		}
	}
	slices.Sort(codes)
	return
}

func TestIncludeDefaultsOverridesLevel1(t *testing.T) {
	t.Parallel()
	app := incMatrix()
	routes := incRoutes(t, app)
	over := routes["/override1"]
	def := routes["/default1"]
	if over == nil || def == nil {
		t.Fatalf("routes missing: %d routes", len(routes))
	}
	eq(t, over.common.responseClass, incRCTypes[1])
	eq(t, depTypes(over.common.dependencies), []reflect.Type{reflect.TypeFor[incD0](), reflect.TypeFor[incD1]()})
	eq(t, def.common.responseClass, incRCTypes[0])
	eq(t, depTypes(def.common.dependencies), []reflect.Type{reflect.TypeFor[incD0]()})
	eq(t, def.deprecated(), false)
	eq(t, over.deprecated(), true)
	eq(t, over.common.tags, []string{"path1a", "path1b"})
	eq(t, respKeys(over.common.responses), []string{"400", "401", "500", "501"})
	eq(t, len(over.common.callbacks), 2)
}

func TestIncludeDefaultsOverridesLevel3(t *testing.T) {
	t.Parallel()
	app := incMatrix()
	routes := incRoutes(t, app)
	for mask := range 8 {
		o := [6]bool{false, mask&1 != 0, mask&2 != 0, mask&4 != 0}
		url := ""
		if o[1] {
			url += "/level1"
		}
		if o[2] {
			url += "/level2"
		}
		name := "path3_default"
		if o[3] {
			url += "/override3"
			name = "path3_override"
		} else {
			url += "/default3"
		}
		t.Run(url, func(t *testing.T) {
			t.Parallel()
			rr := routes[url]
			if rr == nil {
				t.Fatalf("no route %s", url)
			}
			tags, deps, codes, cbs, class, deprecated := incWant(o, true)
			eq(t, rr.name, name)
			eq(t, rr.common.tags, tags)
			eq(t, depTypes(rr.common.dependencies), deps)
			eq(t, respKeys(rr.common.responses), codes)
			eq(t, len(rr.common.callbacks), cbs)
			eq(t, rr.common.responseClass, class)
			eq(t, rr.deprecated(), deprecated)
			code, body, _ := incGet(app, "GET", url)
			eq(t, code, 200)
			eq(t, body, `"`+name+`"`)
		})
	}
}

func TestIncludeDefaultsOverridesLevel5(t *testing.T) {
	t.Parallel()
	app := incMatrix()
	routes := incRoutes(t, app)
	// The two routes of the app, and four inclusions of the two routers of
	// level 2, each with its two own routes and, behind four inclusions of the
	// routers of level 4, their two routes each.
	eq(t, len(routes), 2+4*(2+4*2))
	for mask := range 32 {
		o := [6]bool{false, mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0, mask&16 != 0}
		url := ""
		for l, seg := range []string{"", "/level1", "/level2", "/level3", "/level4"} {
			if o[l] && l > 0 {
				url += seg
			}
		}
		name := "path5_default"
		if o[5] {
			url += "/override5"
			name = "path5_override"
		} else {
			url += "/default5"
		}
		t.Run(url, func(t *testing.T) {
			t.Parallel()
			rr := routes[url]
			if rr == nil {
				t.Fatalf("no route %s", url)
			}
			tags, deps, codes, cbs, class, deprecated := incWant(o, false)
			eq(t, rr.name, name)
			eq(t, rr.common.tags, tags)
			eq(t, depTypes(rr.common.dependencies), deps)
			eq(t, respKeys(rr.common.responses), codes)
			eq(t, len(rr.common.callbacks), cbs)
			eq(t, rr.common.responseClass, class)
			eq(t, rr.deprecated(), deprecated)
			for l, c := range rr.common.responses {
				if !strings.Contains(c.Description, "level") {
					t.Errorf("response %s = %q", l, c.Description)
				}
			}
			code, body, _ := incGet(app, "GET", url)
			eq(t, code, 200)
			eq(t, body, `"`+name+`"`)
		})
	}
}

// ---------------------------------------------------------------------------
// The merge rules, level by level.

func TestIncludeMergeOrderAndRules(t *testing.T) {
	t.Parallel()
	// docs/reference/fastapi-core.md §2: tags and dependencies are [parent,
	// include, child router, route]; responses merge with the more specific
	// level winning; deprecated is an OR and include_in_schema an AND.
	cb := []*APIRouter{NewRouter(), NewRouter(), NewRouter(), NewRouter()}
	app := incProvide(New(
		Tags("app"), Dependencies(incDepOf[0]),
		Responses(map[string]ResponseSpec{"404": {Description: "app"}, "500": {Description: "app500"}}),
		Callbacks(cb[0]),
	))
	child := NewRouter(
		Tags("child"), Dependencies(incDepOf[2]),
		Responses(map[string]ResponseSpec{"404": {Description: "child"}}),
		Callbacks(cb[2]), Deprecated(false), IncludeInSchema(true),
	)
	Get(child, "/x", incEcho("x"), Name("x"),
		Tags("route"), Dependencies(incDepOf[3]),
		Responses(map[string]ResponseSpec{"404": {Description: "route"}, "418": {Description: "teapot"}}),
		Callbacks(cb[3]),
	)
	app.IncludeRouter(child, Prefix("/inc"), Tags("include"), Dependencies(incDepOf[1]),
		Responses(map[string]ResponseSpec{"404": {Description: "include"}, "400": {Description: "include400"}}),
		Callbacks(cb[1]), Deprecated(true), IncludeInSchema(false))
	rr := incRoutes(t, app)["/inc/x"]
	if rr == nil {
		t.Fatal("route missing")
	}
	eq(t, rr.common.tags, []string{"app", "include", "child", "route"})
	eq(t, depTypes(rr.common.dependencies), []reflect.Type{
		reflect.TypeFor[incD0](), reflect.TypeFor[incD1](), reflect.TypeFor[incD2](), reflect.TypeFor[incD3](),
	})
	eq(t, rr.common.callbacks, []*APIRouter{cb[0], cb[1], cb[2], cb[3]})
	eq(t, rr.common.responses["404"].Description, "route")
	eq(t, rr.common.responses["400"].Description, "include400")
	eq(t, rr.common.responses["500"].Description, "app500")
	eq(t, rr.common.responses["418"].Description, "teapot")
	eq(t, rr.deprecated(), true)
	eq(t, rr.includeInSchema(), false)
	ctx := rr.context()
	eq(t, ctx.Deprecated, true)
	eq(t, ctx.IncludeInSchema, false)
	eq(t, ctx.Tags, []string{"app", "include", "child", "route"})
	eq(t, ctx.Path, "/inc/x")
	eq(t, ctx.Name, "x")
}

func TestIncludeDeprecatedIsORAndIncludeInSchemaIsAND(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                 string
		app, router, include []Option
		route                []RouteOption
		dep                  bool
		inSchema             bool
	}{
		{"nothing", nil, nil, nil, nil, false, true},
		{"app deprecated", []Option{Deprecated(true)}, nil, nil, nil, true, true},
		{"include deprecated", nil, nil, []Option{Deprecated(true)}, nil, true, true},
		{"router deprecated", nil, []Option{Deprecated(true)}, nil, nil, true, true},
		{"route deprecated", nil, nil, nil, []RouteOption{Deprecated(true)}, true, true},
		{"deprecated false everywhere", []Option{Deprecated(false)}, []Option{Deprecated(false)}, []Option{Deprecated(false)}, []RouteOption{Deprecated(false)}, false, true},
		{"a true wins over false below", []Option{Deprecated(true)}, []Option{Deprecated(false)}, []Option{Deprecated(false)}, []RouteOption{Deprecated(false)}, true, true},
		{"app excluded", []Option{IncludeInSchema(false)}, nil, nil, nil, false, false},
		{"include excluded", nil, nil, []Option{IncludeInSchema(false)}, nil, false, false},
		{"router excluded", nil, []Option{IncludeInSchema(false)}, nil, nil, false, false},
		{"route excluded", nil, nil, nil, []RouteOption{IncludeInSchema(false)}, false, false},
		{"a false wins over true below", []Option{IncludeInSchema(false)}, []Option{IncludeInSchema(true)}, []Option{IncludeInSchema(true)}, []RouteOption{IncludeInSchema(true)}, false, false},
		{"true everywhere", []Option{IncludeInSchema(true)}, []Option{IncludeInSchema(true)}, []Option{IncludeInSchema(true)}, []RouteOption{IncludeInSchema(true)}, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var aopts []AppOption
			for _, o := range tc.app {
				aopts = append(aopts, o)
			}
			var ropts []RouterOption
			for _, o := range tc.router {
				ropts = append(ropts, o)
			}
			var iopts []IncludeOption
			for _, o := range tc.include {
				iopts = append(iopts, o)
			}
			app := New(aopts...)
			child := NewRouter(ropts...)
			Get(child, "/x", incEcho("x"), append([]RouteOption{Name("x")}, tc.route...)...)
			app.IncludeRouter(child, iopts...)
			rr := incRoutes(t, app)["/x"]
			eq(t, rr.deprecated(), tc.dep)
			eq(t, rr.includeInSchema(), tc.inSchema)
		})
	}
}

// TestIncludePrecedenceChains checks every combination of levels that set a
// value for the settings with a precedence chain: the innermost level that sets
// a value wins. The levels, outermost first, are the app (A), the router that
// includes (P), the include call (I), the included router (C) and the route (R).
func TestIncludePrecedenceChains(t *testing.T) {
	t.Parallel()
	type setter func(level int) Option
	settings := []struct {
		name string
		set  setter
		got  func(rr *resolvedRoute) any
		want func(level int) any
	}{
		{"response class", func(l int) Option { return incRCOf[l] },
			func(rr *resolvedRoute) any { return rr.common.responseClass },
			func(l int) any { return incRCTypes[l] }},
		{"generate unique id", func(l int) Option {
			return GenerateUniqueID(func(RouteContext) string { return fmt.Sprint("id", l) })
		}, func(rr *resolvedRoute) any { return rr.uniqueID }, func(l int) any { return fmt.Sprint("id", l) }},
		{"strict content type", func(l int) Option { return StrictContentType(l%2 == 0) },
			func(rr *resolvedRoute) any { return *rr.common.strictContentType }, func(l int) any { return l%2 == 0 }},
		{"max body size", func(l int) Option { return MaxBodySize(int64(l * 10)) },
			func(rr *resolvedRoute) any { return *rr.common.maxBodySize }, func(l int) any { return int64(l * 10) }},
		{"max form fields", func(l int) Option { return MaxFormFields(l * 10) },
			func(rr *resolvedRoute) any { return *rr.common.maxFormFields }, func(l int) any { return l * 10 }},
		{"max form files", func(l int) Option { return MaxFormFiles(l * 10) },
			func(rr *resolvedRoute) any { return *rr.common.maxFormFiles }, func(l int) any { return l * 10 }},
		{"max form part size", func(l int) Option { return MaxFormPartSize(int64(l * 10)) },
			func(rr *resolvedRoute) any { return *rr.common.maxFormPartSize }, func(l int) any { return int64(l * 10) }},
		{"parallel dependencies", func(l int) Option { return ParallelDependencies(l%2 == 0) },
			func(rr *resolvedRoute) any { return *rr.common.parallelDependencies }, func(l int) any { return l%2 == 0 }},
	}
	// Level numbers: 1 app, 2 includer, 3 include call, 4 included router, 5 route.
	for _, s := range settings {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			for mask := 1; mask < 32; mask++ {
				on := func(l int) bool { return mask&(1<<(l-1)) != 0 }
				var aopts []AppOption
				var popts []RouterOption
				var iopts []IncludeOption
				var copts []RouterOption
				var ropts = []RouteOption{Name("x")}
				if on(1) {
					aopts = append(aopts, s.set(1))
				}
				if on(2) {
					popts = append(popts, s.set(2))
				}
				if on(3) {
					iopts = append(iopts, s.set(3))
				}
				if on(4) {
					copts = append(copts, s.set(4))
				}
				if on(5) {
					ropts = append(ropts, s.set(5))
				}
				app := New(aopts...)
				parent := NewRouter(popts...)
				child := NewRouter(copts...)
				Get(child, "/x", incEcho("x"), ropts...)
				parent.IncludeRouter(child, iopts...)
				app.IncludeRouter(parent)
				rr := incRoutes(t, app)["/x"]
				if rr == nil {
					t.Fatalf("mask %05b: no route", mask)
				}
				want := 0
				for l := 1; l <= 5; l++ {
					if on(l) {
						want = l
					}
				}
				if got := s.got(rr); !reflect.DeepEqual(got, s.want(want)) {
					t.Errorf("mask %05b: got %v, want the value of level %d (%v)", mask, got, want, s.want(want))
				}
			}
		})
	}
}

func TestIncludeFormLimitsInheritIndependently(t *testing.T) {
	t.Parallel()
	app := New(MaxFormFields(1), MaxFormFiles(2), MaxFormPartSize(3))
	child := NewRouter(MaxFormFiles(20))
	Get(child, "/x", incEcho("x"), Name("x"), MaxFormPartSize(300))
	app.IncludeRouter(child, MaxFormFields(100))
	rr := incRoutes(t, app)["/x"]
	eq(t, *rr.common.maxFormFields, 100)
	eq(t, *rr.common.maxFormFiles, 20)
	eq(t, *rr.common.maxFormPartSize, int64(300))
}

// ---------------------------------------------------------------------------
// Paths.

func TestIncludePrefixes(t *testing.T) {
	t.Parallel()
	// prefix = includer router prefix + include prefix + (child router prefix +
	// route path); nested includes concatenate.
	app := New()
	parent := NewRouter(Prefix("/p"))
	child := NewRouter(Prefix("/c"))
	Get(child, "/r", incEcho("child"), Name("child_route"))
	Get(parent, "/q", incEcho("parent"), Name("parent_route"))
	parent.IncludeRouter(child, Prefix("/i"))
	app.IncludeRouter(parent, Prefix("/o"))
	routes := incRoutes(t, app)
	eq(t, len(routes), 2)
	for _, path := range []string{"/o/p/q", "/o/p/i/c/r"} {
		if routes[path] == nil {
			t.Errorf("missing %s; have %v", path, routes)
		}
	}
	// The name is the route's, whatever the inclusion.
	eq(t, routes["/o/p/i/c/r"].name, "child_route")
	// The operationId is derived from the full path.
	eq(t, routes["/o/p/i/c/r"].uniqueID, "child_route_o_p_i_c_r_get")
	code, body, _ := incGet(app, "GET", "/o/p/i/c/r")
	eq(t, code, 200)
	eq(t, body, `"child"`)
	code, _, _ = incGet(app, "GET", "/p/i/c/r")
	eq(t, code, 404)
}

func TestIncludeUniqueIDFunctionSeesTheFullPath(t *testing.T) {
	t.Parallel()
	var seen []RouteContext
	app := New(GenerateUniqueID(func(rc RouteContext) string {
		seen = append(seen, rc)
		return rc.Name + "@" + rc.PathFormat
	}))
	child := NewRouter()
	Get(child, "/items/{item_id:int}", incEcho("x"), Name("read"))
	app.IncludeRouter(child, Prefix("/api"), Tags("t"))
	rr := incRoutes(t, app)["/api/items/{item_id:int}"]
	eq(t, rr.uniqueID, "read@/api/items/{item_id}")
	if len(seen) != 1 || seen[0].Path != "/api/items/{item_id:int}" || !slices.Equal(seen[0].Tags, []string{"t"}) {
		t.Fatalf("RouteContext = %+v", seen)
	}
}

func TestIncludePrefixValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prefix string
		want   string
	}{
		{"", ""},
		{"/v1", ""},
		{"/v1/{id}", ""},
		{"v1", `must start with "/"`},
		{"/v1/", `must not end with "/"`},
		{"/", `must not end with "/"`},
	}
	for _, tc := range tests {
		t.Run(tc.prefix, func(t *testing.T) {
			t.Parallel()
			app := New()
			child := NewRouter()
			Get(child, "/x", incEcho("x"), Name("x"))
			app.IncludeRouter(child, Prefix(tc.prefix))
			err := app.Build()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Build() = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() = %v, want %q", err, tc.want)
			}
		})
	}
}

// test_empty_router.py and test_router_include_context.py
// (test_no_prefix_include_validation_*).
func TestIncludePrefixAndPathCannotBothBeEmpty(t *testing.T) {
	t.Parallel()
	const msg = "Prefix and path cannot be both empty"
	t.Run("a prefix completes the path", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter()
		Get(router, "", incEcho("empty"), Name("get_empty"))
		app.IncludeRouter(router, Prefix("/prefix"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, body, _ := incGet(app, "GET", "/prefix")
		eq(t, code, 200)
		eq(t, body, `"empty"`)
		// The Python test follows the redirect_slashes redirect.
		code, _, _ = incGet(app, "GET", "/prefix/")
		eq(t, code, 307)
	})
	t.Run("both empty", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter()
		Get(router, "", incEcho("empty"), Name("get_empty"))
		app.IncludeRouter(router)
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), msg) {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("the router prefix of the includer does not help", func(t *testing.T) {
		t.Parallel()
		// FastAPI checks the include prefix and the route path of the child.
		app := New()
		parent := NewRouter(Prefix("/parent"))
		router := NewRouter()
		Get(router, "", incEcho("empty"), Name("get_empty"))
		parent.IncludeRouter(router)
		app.IncludeRouter(parent, Prefix("/outer"))
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), msg) {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("a router prefix of the child completes the path", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter(Prefix("/items"))
		Get(router, "", incEcho("empty"), Name("get_empty"))
		app.IncludeRouter(router)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, _, _ := incGet(app, "GET", "/items")
		eq(t, code, 200)
	})
	t.Run("nested: the effective path is not empty", func(t *testing.T) {
		t.Parallel()
		app := New()
		leaf := NewRouter()
		Get(leaf, "", incEcho("leaf"), Name("read_items"))
		parent := NewRouter()
		parent.IncludeRouter(leaf, Prefix("/items"))
		app.IncludeRouter(parent)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, body, _ := incGet(app, "GET", "/items")
		eq(t, code, 200)
		eq(t, body, `"leaf"`)
	})
	t.Run("nested: empty at the inner include", func(t *testing.T) {
		t.Parallel()
		app := New()
		leaf := NewRouter()
		Get(leaf, "", incEcho("leaf"), Name("read_items"))
		parent := NewRouter()
		parent.IncludeRouter(leaf)
		app.IncludeRouter(parent, Prefix("/api"))
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), msg) {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("webhooks and callbacks are exempt", func(t *testing.T) {
		t.Parallel()
		app := New()
		Post(app.Webhooks(), "new-subscription", incEcho("w"), Name("hook"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
	})
}

// test_router_prefix_with_template.py and test_nested_dynamic_prefix_*.
type incTemplateIn struct {
	Segment string `path:"segment"`
	ID      string `path:"id"`
}

type incFileIn struct {
	FilePath string `path:"file_path"`
}

type incTenantIn struct {
	Version  int `path:"version"`
	TenantID int `path:"tenant_id"`
	ItemID   int `path:"item_id"`
}

func incOK(context.Context, struct{}) (string, error) { return "ok", nil }

func TestIncludePrefixWithTemplate(t *testing.T) {
	t.Parallel()
	t.Run("path parameter in the include prefix", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter()
		Get(router, "/users/{id}", func(context.Context, incTemplateIn) (string, error) { return "ok", nil }, Name("read_user"))
		app.IncludeRouter(router, Prefix("/{segment}"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, body, _ := incGet(app, "GET", "/seg/users/foo")
		eq(t, code, 200)
		eq(t, body, `"ok"`)
	})
	t.Run("router prefix and include prefix parameters", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter(Prefix("/tenants/{tenant_id}"))
		Get(router, "/items/{item_id}", func(context.Context, incTenantIn) (string, error) { return "ok", nil }, Name("read_item"))
		app.IncludeRouter(router, Prefix("/api/{version}"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		rr := incRoutes(t, app)["/api/{version}/tenants/{tenant_id}/items/{item_id}"]
		if rr == nil {
			t.Fatal("route missing")
		}
		code, _, _ := incGet(app, "GET", "/api/1/tenants/2/items/3")
		eq(t, code, 200)
	})
	t.Run("a path tag of the input that the full path lacks is an error", func(t *testing.T) {
		t.Parallel()
		app := New()
		router := NewRouter()
		Get(router, "/users/{id}", func(context.Context, incTemplateIn) (string, error) { return "ok", nil }, Name("read_user"))
		app.IncludeRouter(router)
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "segment") {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("a path convertor in a nested prefix", func(t *testing.T) {
		t.Parallel()
		router := NewRouter()
		Get(router, "", func(context.Context, incFileIn) (string, error) { return "ok", nil }, Name("read_metadata"))
		parent := NewRouter()
		parent.IncludeRouter(router, Prefix("/files/{file_path:path}/metadata"))
		app := New()
		app.IncludeRouter(parent, Prefix("/api"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, _, _ := incGet(app, "GET", "/api/files/images/cover.jpg/metadata")
		eq(t, code, 200)
		code, _, allow := incGet(app, "POST", "/api/files/images/cover.jpg/metadata")
		eq(t, code, 405)
		eq(t, allow, "GET")
	})
}

// ---------------------------------------------------------------------------
// Dispatch order (decision D-013) and matching.

func TestIncludeKeepsRegistrationOrder(t *testing.T) {
	t.Parallel()
	// Routes and includes are matched in the order they were registered, as
	// Starlette matches its route list: the first full match wins.
	app := New()
	Get(app, "/a/{p}", incEcho("first"), Name("first"))
	r1 := NewRouter()
	Get(r1, "/me", incEcho("included-me"), Name("me"))
	Get(r1, "/{q}", incEcho("included-q"), Name("q"))
	app.IncludeRouter(r1, Prefix("/a"))
	Get(app, "/a/last", incEcho("last"), Name("last"))
	r2 := NewRouter()
	Get(r2, "/b/me", incEcho("r2-me"), Name("b_me"))
	app.IncludeRouter(r2)
	Get(app, "/b/{x}", incEcho("b-x"), Name("b_x"))
	tests := []struct{ path, want string }{
		{"/a/me", "first"}, // registered before the include
		{"/a/last", "first"},
		{"/b/me", "r2-me"}, // the include before the pattern
	}
	for _, tc := range tests {
		code, body, _ := incGet(app, "GET", tc.path)
		eq(t, code, 200)
		eq(t, body, `"`+tc.want+`"`)
	}
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), []string{"/a/{p}", "/a/me", "/a/{q}", "/a/last", "/b/me", "/b/{x}"})
}

func TestIncludeOrderInsideAChild(t *testing.T) {
	t.Parallel()
	// The include sits between the routes of the router that includes: routes
	// registered later on that router come after the included ones.
	app := New()
	parent := NewRouter()
	child := NewRouter()
	Get(child, "/x/{v}", incEcho("child"), Name("child"))
	Get(parent, "/x/1", incEcho("before"), Name("before"))
	parent.IncludeRouter(child)
	Get(parent, "/x/2", incEcho("after"), Name("after"))
	app.IncludeRouter(parent)
	_, body, _ := incGet(app, "GET", "/x/1")
	eq(t, body, `"before"`)
	code, body, _ := incGet(app, "GET", "/x/2")
	eq(t, body, `"child"`) // the included catch-all comes before the later route
	eq(t, code, 200)
}

// test_later_full_match_wins_over_earlier_included_partial_match,
// test_included_partial_match_returns_405_when_no_later_full_match_exists and
// test_included_slash_redirect_does_not_block_later_exact_match.
func TestIncludeMatching(t *testing.T) {
	t.Parallel()
	t.Run("a later full match wins over an earlier partial", func(t *testing.T) {
		t.Parallel()
		app := New()
		g, p := NewRouter(), NewRouter()
		Get(g, "/items", incEcho("get"), Name("read_items"))
		Post(p, "/items", incEcho("post"), Name("create_item"))
		app.IncludeRouter(g, Prefix("/api"))
		app.IncludeRouter(p, Prefix("/api"))
		code, body, _ := incGet(app, "POST", "/api/items")
		eq(t, code, 200)
		eq(t, body, `"post"`)
		code, body, _ = incGet(app, "GET", "/api/items")
		eq(t, code, 200)
		eq(t, body, `"get"`)
	})
	t.Run("a partial match is a 405 with Allow", func(t *testing.T) {
		t.Parallel()
		app := New()
		g := NewRouter()
		Get(g, "/items", incEcho("get"), Name("read_items"))
		app.IncludeRouter(g, Prefix("/api"))
		code, _, allow := incGet(app, "POST", "/api/items")
		eq(t, code, 405)
		eq(t, allow, "GET")
		code, _, _ = incGet(app, "GET", "/api/other")
		eq(t, code, 404)
	})
	t.Run("a slash redirect does not block a later exact match", func(t *testing.T) {
		t.Parallel()
		app := New()
		a, b := NewRouter(), NewRouter()
		Get(a, "/items/", incEcho("slash"), Name("with_slash"))
		Get(b, "/items", incEcho("exact"), Name("without_slash"))
		app.IncludeRouter(a, Prefix("/api"))
		app.IncludeRouter(b, Prefix("/api"))
		code, body, _ := incGet(app, "GET", "/api/items")
		eq(t, code, 200)
		eq(t, body, `"exact"`)
	})
	t.Run("redirect_slashes works for an included route", func(t *testing.T) {
		t.Parallel()
		app := New()
		a := NewRouter()
		Get(a, "/items/", incEcho("slash"), Name("with_slash"))
		app.IncludeRouter(a, Prefix("/api"))
		code, _, _ := incGet(app, "GET", "/api/items")
		eq(t, code, 307)
	})
}

// ---------------------------------------------------------------------------
// Repeated and nested inclusion.

// test_repeated_deep_inclusions_handle_all_concrete_paths.
func TestIncludeTheSameRouterManyTimes(t *testing.T) {
	t.Parallel()
	shared := NewRouter()
	Get(shared, "/items", incEcho("items"), Name("read_items"))
	parent := NewRouter()
	parent.IncludeRouter(shared, Prefix("/a"))
	parent.IncludeRouter(shared, Prefix("/b"))
	app := New()
	app.IncludeRouter(parent, Prefix("/v1"))
	app.IncludeRouter(parent, Prefix("/v2"))
	paths := []string{"/v1/a/items", "/v1/b/items", "/v2/a/items", "/v2/b/items"}
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), paths)
	for _, p := range paths {
		code, body, _ := incGet(app, "GET", p)
		eq(t, code, 200)
		eq(t, body, `"items"`)
	}
	// Each inclusion has its own operationId, from its own path.
	ids := map[string]bool{}
	for _, rr := range rrs {
		ids[rr.uniqueID] = true
	}
	eq(t, len(ids), 4)
	// A diamond is not a cycle.
	if err := app.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
}

func TestIncludeTheSameRouterTwiceReportsItsErrorsOnce(t *testing.T) {
	t.Parallel()
	shared := NewRouter(Prefix("bad"))
	Get(shared, "/x", incEcho("x"), Name("x"))
	Get(shared, "/y", rtClosure()) // a closure without a name
	app := New()
	app.IncludeRouter(shared, Prefix("/a"))
	app.IncludeRouter(shared, Prefix("/b"))
	err := app.Build()
	if err == nil {
		t.Fatal("Build() = nil")
	}
	eq(t, strings.Count(err.Error(), `must start with "/"`), 1)
	eq(t, strings.Count(err.Error(), "use fastapi.Name"), 1)
}

func TestIncludeWebSocketRoutes(t *testing.T) {
	t.Parallel()
	// test_iter_route_contexts_supports_nested_repeated_live_websocket_routes:
	// the dependencies are the include's followed by the router's; the path is
	// the prefix chain.
	router := NewRouter(Prefix("/stream"), Dependencies(incDepOf[2]))
	parent := NewRouter(Prefix("/parent"))
	parent.IncludeRouter(router, Prefix("/child"))
	app := incProvide(New())
	for _, p := range []string{"/v1", "/v2"} {
		app.IncludeRouter(parent, Prefix(p), Dependencies(incDepOf[1]))
	}
	// Build first, so that the routes below are live additions.
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	WebSocketRoute(router, "/{job_id}", func(ctx context.Context, ws *WebSocket, in struct{}) error {
		calls.Add(1)
		return nil
	}, Name("stream"))
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), []string{"/v1/parent/child/stream/{job_id}", "/v2/parent/child/stream/{job_id}"})
	for _, rr := range rrs {
		eq(t, rr.entry.kind, routeWebSocket)
		eq(t, depTypes(rr.common.dependencies), []reflect.Type{reflect.TypeFor[incD1](), reflect.TypeFor[incD2]()})
	}
	for _, target := range []string{"/v1/parent/child/stream/7", "/v2/parent/child/stream/8"} {
		app.ServeHTTP(httptest.NewRecorder(), dpUpgrade("GET", target))
	}
	eq(t, calls.Load(), int32(2))
}

// test_include_route.py: a Starlette route (AddRoute) of a router is included
// too (without the router's own prefix: see TestIncludeRawRoutesFollowStarlette).
func TestIncludeRawRoutes(t *testing.T) {
	t.Parallel()
	router := NewRouter()
	router.AddRoute("/items/", nil, dpText("raw"), Name("read_items"))
	router.AddRoute("/post", []string{"POST"}, dpText("posted"))
	app := New()
	app.IncludeRouter(router, Prefix("/api"))
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), []string{"/api/items/", "/api/post"})
	eq(t, rrs[0].name, "read_items")
	code, body, _ := incGet(app, "GET", "/api/items/")
	eq(t, code, 200)
	eq(t, body, "raw")
	code, _, allow := incGet(app, "GET", "/api/post")
	eq(t, code, 405)
	eq(t, allow, "POST")
}

func TestIncludeEmptyRouter(t *testing.T) {
	t.Parallel()
	app := New()
	app.IncludeRouter(NewRouter(), Prefix("/x"))
	app.IncludeRouter(NewRouter())
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	code, _, _ := incGet(app, "GET", "/x")
	eq(t, code, 404)
}

func TestIncludeEmbeddedRegistrars(t *testing.T) {
	t.Parallel()
	app := New()
	child := NewRouter()
	Get(child, "/x", incEcho("x"), Name("x"))
	embeddedApp{app}.IncludeRouter(child, Prefix("/e"))
	embeddedRouter{NewRouter()}.IncludeRouter(child)
	if _, ok := incRoutes(t, app)["/e/x"]; !ok {
		t.Fatal("route missing")
	}
}

func TestIncludeNilRouterPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("IncludeRouter(nil) must panic")
		}
	}()
	New().IncludeRouter(nil)
}

func TestIncludeIgnoresNilOptions(t *testing.T) {
	t.Parallel()
	app := New()
	child := NewRouter()
	Get(child, "/x", incEcho("x"), Name("x"))
	app.IncludeRouter(child, nil, Prefix("/p"), nil)
	if _, ok := incRoutes(t, app)["/p/x"]; !ok {
		t.Fatal("route missing")
	}
}

func TestIncludeEntryIsNotARoute(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	r.IncludeRouter(NewRouter())
	es := r.snapshot()
	eq(t, len(es), 1)
	eq(t, es[0].kind, routeInclude)
	rr, errs := es[0].resolve("")
	if rr != nil || len(errs) != 0 {
		t.Fatalf("resolve = %v, %v", rr, errs)
	}
	eq(t, es[0].kind.String(), "include")
}

// ---------------------------------------------------------------------------
// Definition errors.

func TestIncludeDefinitionErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func() *App
		want  []string
	}{
		{"negative limits", func() *App {
			app := New()
			app.IncludeRouter(NewRouter(), MaxBodySize(-1), MaxFormFields(-1), MaxFormFiles(-1), MaxFormPartSize(-1))
			return app
		}, []string{"MaxBodySize must not be negative", "MaxFormFields must not be negative", "MaxFormFiles must not be negative", "MaxFormPartSize must not be negative"}},
		{"invalid responses key at the include level", func() *App {
			app := New()
			child := NewRouter()
			Get(child, "/x", incEcho("x"), Name("x"))
			app.IncludeRouter(child, Responses(map[string]ResponseSpec{"nope": {Description: "d"}}))
			return app
		}, []string{`invalid Responses key "nope"`}},
		{"a response model for a status without a body, at the include level", func() *App {
			app := New()
			child := NewRouter()
			Get(child, "/x", incEcho("x"), Name("x"))
			app.IncludeRouter(child, Responses(map[string]ResponseSpec{"204": {Model: reflect.TypeFor[rtItem]()}}))
			return app
		}, []string{"Status code 204 must not have a response body"}},
		{"an error of the included router", func() *App {
			app := New()
			child := NewRouter(Prefix("x"))
			Get(child, "/ok", incEcho("x"), Name("x"))
			app.IncludeRouter(child)
			return app
		}, []string{`router prefix "x"`}},
		{"an error of a nested router", func() *App {
			app := New()
			child, leaf := NewRouter(), NewRouter()
			Get(leaf, "no-slash", rtClosure())
			child.IncludeRouter(leaf, Prefix("/l"))
			app.IncludeRouter(child, Prefix("/c"))
			return app
		}, []string{"use fastapi.Name"}},
		{"a bad callback router in an include", func() *App {
			app := New()
			child := NewRouter()
			Get(child, "/x", incEcho("x"), Name("x"))
			cb := NewRouter()
			Post(cb, "cb", rtClosure())
			app.IncludeRouter(child, Callbacks(cb))
			return app
		}, []string{"use fastapi.Name"}},
		{"a bad route path completed only by the prefix is fine, without it an error", func() *App {
			app := New()
			child := NewRouter()
			Get(child, "items", incEcho("x"), Name("x"))
			app.IncludeRouter(child)
			return app
		}, []string{`must start with "/"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.build().Build()
			if err == nil {
				t.Fatal("Build() = nil")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Build() = %v, want %q", err, w)
				}
			}
		})
	}
}

func TestIncludeErrorsAreAggregated(t *testing.T) {
	t.Parallel()
	app := New()
	a, b := NewRouter(), NewRouter()
	Get(a, "", incEcho("x"), Name("a"))
	Get(b, "bad", incEcho("x"), Name("b"))
	app.IncludeRouter(a, Prefix("noslash"))
	app.IncludeRouter(a)
	app.IncludeRouter(b)
	var be *exceptions.BuildError
	err := app.Build()
	if err == nil {
		t.Fatal("Build() = nil")
	}
	if !asBuildError(err, &be) || len(be.Errs) < 3 {
		t.Fatalf("Build() = %v", err)
	}
}

func asBuildError(err error, target **exceptions.BuildError) bool {
	be, ok := err.(*exceptions.BuildError)
	if ok {
		*target = be
	}
	return ok
}

// ---------------------------------------------------------------------------
// Cycles.

func TestIncludeCycles(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func() *App
	}{
		{"into itself", func() *App {
			r := NewRouter()
			Get(r, "/x", incEcho("x"), Name("x"))
			r.IncludeRouter(r, Prefix("/self"))
			app := New()
			app.IncludeRouter(r)
			return app
		}},
		{"two routers", func() *App {
			a, b := NewRouter(), NewRouter()
			Get(a, "/a", incEcho("a"), Name("a"))
			Get(b, "/b", incEcho("b"), Name("b"))
			a.IncludeRouter(b, Prefix("/b"))
			b.IncludeRouter(a, Prefix("/a"))
			app := New()
			app.IncludeRouter(a)
			return app
		}},
		{"three routers", func() *App {
			a, b, c := NewRouter(), NewRouter(), NewRouter()
			a.IncludeRouter(b, Prefix("/b"))
			b.IncludeRouter(c, Prefix("/c"))
			c.IncludeRouter(a, Prefix("/a"))
			app := New()
			app.IncludeRouter(c)
			return app
		}},
		{"the app's own router", func() *App {
			app := New()
			app.router.IncludeRouter(app.router)
			return app
		}},
		{"closed after the app included it (live)", func() *App {
			a, b := NewRouter(), NewRouter()
			app := New()
			app.IncludeRouter(a)
			a.IncludeRouter(b, Prefix("/b"))
			if err := app.Build(); err != nil {
				panic(err)
			}
			b.IncludeRouter(a, Prefix("/a"))
			return app
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := tc.build()
			err := app.Build()
			if err == nil || !strings.Contains(err.Error(), "inclusion cycle") {
				t.Fatalf("Build() = %v, want an inclusion cycle error", err)
			}
			// The app does not hang and answers 500, as for any failed build.
			code, _, _ := incGet(app, "GET", "/x")
			eq(t, code, 500)
		})
	}
	t.Run("a diamond is not a cycle", func(t *testing.T) {
		t.Parallel()
		leaf, l, r, top := NewRouter(), NewRouter(), NewRouter(), NewRouter()
		Get(leaf, "/x", incEcho("x"), Name("x"))
		l.IncludeRouter(leaf, Prefix("/l"))
		r.IncludeRouter(leaf, Prefix("/r"))
		top.IncludeRouter(l)
		top.IncludeRouter(r)
		app := New()
		app.IncludeRouter(top)
		eq(t, len(incRoutes(t, app)), 2)
	})
}

// ---------------------------------------------------------------------------
// Live inclusion.

// test_live_route_addition_*, test_nested_router_added_after_parent_inclusion_is_live
// and test_included_router_updates_common_prefix_after_route_addition.
func TestIncludeIsLive(t *testing.T) {
	t.Parallel()
	t.Run("a route added to the child after include and after Build", func(t *testing.T) {
		t.Parallel()
		child := NewRouter()
		app := New()
		app.IncludeRouter(child, Prefix("/api"), Tags("included"),
			Responses(map[string]ResponseSpec{"418": {Description: "Teapot"}}))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		code, _, _ := incGet(app, "GET", "/api/later")
		eq(t, code, 404)
		Get(child, "/later", incEcho("later"), Name("read_later"))
		if app.built.Load() != nil {
			t.Fatal("a registration on an included router must invalidate the build")
		}
		code, body, _ := incGet(app, "GET", "/api/later")
		eq(t, code, 200)
		eq(t, body, `"later"`)
		rr := incRoutes(t, app)["/api/later"]
		eq(t, rr.common.tags, []string{"included"})
		eq(t, rr.common.responses["418"].Description, "Teapot")
	})
	t.Run("a router included after the parent was included", func(t *testing.T) {
		t.Parallel()
		parent, child := NewRouter(), NewRouter()
		app := New()
		app.IncludeRouter(parent, Prefix("/api"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		parent.IncludeRouter(child, Prefix("/child"), Tags("child"))
		if app.built.Load() != nil {
			t.Fatal("an include on an included router must invalidate the build")
		}
		Get(child, "/items", incEcho("item"), Name("read_items"))
		code, body, _ := incGet(app, "GET", "/api/child/items")
		eq(t, code, 200)
		eq(t, body, `"item"`)
		eq(t, incRoutes(t, app)["/api/child/items"].common.tags, []string{"child"})
	})
	t.Run("a route added to a grandchild invalidates the app", func(t *testing.T) {
		t.Parallel()
		a, b, c := NewRouter(), NewRouter(), NewRouter()
		a.IncludeRouter(b, Prefix("/b"))
		b.IncludeRouter(c, Prefix("/c"))
		app := New()
		app.IncludeRouter(a, Prefix("/a"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		Get(c, "/x", incEcho("deep"), Name("x"))
		code, body, _ := incGet(app, "GET", "/a/b/c/x")
		eq(t, code, 200)
		eq(t, body, `"deep"`)
	})
	t.Run("a late definition error is reported", func(t *testing.T) {
		t.Parallel()
		child := NewRouter()
		app := New()
		app.IncludeRouter(child)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		Get(child, "bad", rtClosure())
		if err := app.Build(); err == nil {
			t.Fatal("Build() = nil")
		}
	})
	t.Run("a prefix with a parameter", func(t *testing.T) {
		t.Parallel()
		router := NewRouter()
		Get(router, "/users", incEcho("users"), Name("read_users"))
		app := New()
		app.IncludeRouter(router, Prefix("/api/{version}"))
		code, _, _ := incGet(app, "GET", "/api/v1/users")
		eq(t, code, 200)
		Get(router, "/health", incEcho("ok"), Name("health"))
		code, body, _ := incGet(app, "GET", "/api/v1/health")
		eq(t, code, 200)
		eq(t, body, `"ok"`)
	})
	t.Run("one router in several apps", func(t *testing.T) {
		t.Parallel()
		shared := NewRouter()
		apps := []*App{New(), New(), New()}
		for i, app := range apps {
			app.IncludeRouter(shared, Prefix(fmt.Sprintf("/a%d", i)))
			if err := app.Build(); err != nil {
				t.Fatal(err)
			}
		}
		Get(shared, "/x", incEcho("x"), Name("x"))
		for i, app := range apps {
			code, _, _ := incGet(app, "GET", fmt.Sprintf("/a%d/x", i))
			eq(t, code, 200)
		}
	})
}

func TestIncludedRoutersDoNotRetainApps(t *testing.T) {
	// Not parallel: it relies on the garbage collector.
	shared := NewRouter()
	Get(shared, "/x", incEcho("x"), Name("x"))
	const n = 200
	var first weak.Pointer[App]
	for i := range n {
		app := New()
		app.IncludeRouter(shared, Prefix("/p"))
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = weak.Make(app)
		}
	}
	eq(t, len(shared.subs), n)
	for range 3 {
		runtime.GC()
	}
	if first.Value() != nil {
		t.Fatal("a router that is included in many apps keeps an App alive")
	}
	Get(shared, "/y", incEcho("y"), Name("y"))
	if got := len(shared.subs); got != 0 {
		t.Fatalf("%d subscriptions left after a registration", got)
	}
}

func TestIncludeBuildSubscribesOnce(t *testing.T) {
	t.Parallel()
	shared := NewRouter()
	Get(shared, "/x", incEcho("x"), Name("x"))
	app := New()
	app.IncludeRouter(shared, Prefix("/a"))
	app.IncludeRouter(shared, Prefix("/b"))
	for range 5 {
		app.invalidate()
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
	}
	shared.mu.Lock()
	n := len(shared.subs)
	shared.mu.Unlock()
	eq(t, n, 1)
}

// ---------------------------------------------------------------------------
// Webhooks and callbacks.

func TestIncludeAndWebhooks(t *testing.T) {
	t.Parallel()
	// App.IncludeRouter does not touch the webhooks, and the app defaults do not
	// apply to them; webhook paths are names.
	app := New(Tags("app"))
	child := NewRouter()
	Get(child, "/x", incEcho("x"), Name("x"))
	app.IncludeRouter(child, Prefix("/api"))
	Post(app.Webhooks(), "new-subscription", incEcho("w"), Name("hook"))
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), []string{"/api/x", "new-subscription"})
	eq(t, rrs[0].common.tags, []string{"app"})
	eq(t, len(rrs[1].common.tags), 0)
	code, _, _ := incGet(app, "POST", "/new-subscription")
	eq(t, code, 404)
	// A router included into the webhooks router documents its webhooks.
	more := NewRouter()
	Post(more, "other-event", incEcho("w"), Name("other"))
	app.Webhooks().IncludeRouter(more)
	rrs, errs = app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, incPaths(rrs), []string{"/api/x", "new-subscription", "other-event"})
}

func TestIncludeCallbacksAreWatched(t *testing.T) {
	t.Parallel()
	cb := NewRouter()
	child := NewRouter()
	Get(child, "/x", incEcho("x"), Name("x"))
	app := New()
	app.IncludeRouter(child, Callbacks(cb))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	Post(cb, "{$callback_url}", incEcho("cb"), Name("cb"))
	if app.built.Load() != nil {
		t.Fatal("a registration on a callback router given to IncludeRouter must invalidate the build")
	}
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	Post(cb, "bad", rtClosure())
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("Build() = %v", err)
	}
}

// ---------------------------------------------------------------------------
// Concurrency.

func TestIncludeConcurrentRegistrationBuildAndServe(t *testing.T) {
	t.Parallel()
	app := New()
	parent, child := NewRouter(), NewRouter()
	Get(child, "/seed", incEcho("seed"), Name("seed"))
	parent.IncludeRouter(child, Prefix("/c"))
	app.IncludeRouter(parent, Prefix("/p"))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	// Writers: routes on the child and the parent, and more includes.
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				name := fmt.Sprintf("w%d_%d", w, i)
				switch (w + i) % 3 {
				case 0:
					Get(child, "/"+name, incEcho(name), Name(name))
				case 1:
					Get(parent, "/"+name, incEcho(name), Name(name))
				default:
					extra := NewRouter()
					Get(extra, "/x", incEcho(name), Name(name))
					parent.IncludeRouter(extra, Prefix("/"+name))
				}
			}
		}()
	}
	// Readers: requests and builds.
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if code, _, _ := incGet(app, "GET", "/p/c/seed"); code != 200 {
					t.Errorf("GET /p/c/seed = %d", code)
					return
				}
				_ = app.Build()
				runtime.Gosched()
			}
		}()
	}
	wg.Wait()
	close(stop)
	readers.Wait()
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	// Every registration is visible: 1 seed + 100 routes or includes.
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, len(rrs), 101)
	for w := range 4 {
		for i := range 25 {
			name := fmt.Sprintf("w%d_%d", w, i)
			var url string
			switch (w + i) % 3 {
			case 0:
				url = "/p/c/" + name
			case 1:
				url = "/p/" + name
			default:
				url = "/p/" + name + "/x"
			}
			if code, body, _ := incGet(app, "GET", url); code != 200 || body != `"`+name+`"` {
				t.Errorf("GET %s = %d %s", url, code, body)
			}
		}
	}
}

func TestIncludeConcurrentInclusionOfOneRouter(t *testing.T) {
	t.Parallel()
	shared := NewRouter()
	Get(shared, "/x", incEcho("x"), Name("x"))
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20 {
				app := New()
				app.IncludeRouter(shared, Prefix(fmt.Sprintf("/g%d_%d", g, i)))
				if err := app.Build(); err != nil {
					t.Error(err)
					return
				}
				if g == 0 && i%5 == 0 {
					Get(shared, fmt.Sprintf("/late%d", i), incEcho("l"), Name(fmt.Sprintf("late%d", i)))
				}
			}
		}()
	}
	wg.Wait()
}

// ---------------------------------------------------------------------------
// Benchmarks: the cost of resolving included routes and the effect on dispatch.

// incBenchApp builds an app with includes routers of perRouter routes each.
func incBenchApp(includes, perRouter int, included bool) *App {
	app := incProvide(New(Tags("app"), Dependencies(incDepOf[0])))
	for i := range includes {
		r := NewRouter(Tags("r"))
		for j := range perRouter {
			name := fmt.Sprintf("op_%d_%d", i, j)
			if included {
				Get(r, fmt.Sprintf("/items%d/{id}", j), incEcho("x"), Name(name), Tags("route"))
			} else {
				Get(app, fmt.Sprintf("/g%d/items%d/{id}", i, j), incEcho("x"), Name(name), Tags("r", "route"))
			}
		}
		if included {
			app.IncludeRouter(r, Prefix(fmt.Sprintf("/g%d", i)), Tags("inc"))
		}
	}
	return app
}

func BenchmarkBuildIncluded(b *testing.B) {
	for _, size := range []struct{ includes, per int }{{1, 100}, {10, 100}, {100, 10}} {
		for _, included := range []bool{false, true} {
			name := fmt.Sprintf("includes=%d/routes=%d/included=%v", size.includes, size.per, included)
			b.Run(name, func(b *testing.B) {
				app := incBenchApp(size.includes, size.per, included)
				b.ReportAllocs()
				for b.Loop() {
					app.invalidate()
					if err := app.Build(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkDispatchIncluded(b *testing.B) {
	for _, included := range []bool{false, true} {
		b.Run(fmt.Sprintf("included=%v", included), func(b *testing.B) {
			app := incBenchApp(10, 50, included)
			if err := app.Build(); err != nil {
				b.Fatal(err)
			}
			req := httptest.NewRequest("GET", "/g9/items49/1", nil)
			rec := httptest.NewRecorder()
			b.ReportAllocs()
			for b.Loop() {
				rec.Body.Reset()
				app.ServeHTTP(rec, req)
			}
			if rec.Code != 200 {
				b.Fatalf("status %d", rec.Code)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Providers along the include path (P3-01 review).

func TestIncludeProvidersAlongTheIncludePath(t *testing.T) {
	t.Parallel()
	t.Run("a provider on the outer router serves the inner router's route", func(t *testing.T) {
		t.Parallel()
		outer, inner := NewRouter(), NewRouter()
		Provide(outer, pvMakeDB)
		Get(inner, "/x", pvDBHandler, Name("x"))
		outer.IncludeRouter(inner)
		app := New()
		app.IncludeRouter(outer)
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("three levels: the provider of the first serves the route of the third", func(t *testing.T) {
		t.Parallel()
		a, b, c := NewRouter(), NewRouter(), NewRouter()
		Provide(a, pvMakeDB)
		Get(c, "/x", pvDBHandler, Name("x"))
		b.IncludeRouter(c, Prefix("/c"))
		a.IncludeRouter(b, Prefix("/b"))
		app := New()
		app.IncludeRouter(a, Prefix("/a"))
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("a router that is not on the path does not provide", func(t *testing.T) {
		t.Parallel()
		sibling, inner := NewRouter(), NewRouter()
		Provide(sibling, pvMakeDB)
		Get(inner, "/x", pvDBHandler, Name("x"))
		app := New()
		app.IncludeRouter(sibling, Prefix("/s"))
		app.IncludeRouter(inner, Prefix("/i"))
		err := app.Build()
		if err == nil || !strings.Contains(err.Error(), "no provider for type *fastapi.pvDB") {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("the same router under two parents is resolved per path", func(t *testing.T) {
		t.Parallel()
		withDB, without, shared := NewRouter(), NewRouter(), NewRouter()
		Provide(withDB, pvMakeDB)
		Get(shared, "/x", pvDBHandler, Name("x"))
		withDB.IncludeRouter(shared)
		without.IncludeRouter(shared)
		app := New()
		app.IncludeRouter(withDB, Prefix("/with"))
		app.IncludeRouter(without, Prefix("/without"))
		err := app.Build()
		if err == nil || !strings.Contains(err.Error(), "no provider for type *fastapi.pvDB") {
			t.Fatalf("Build() = %v", err)
		}
		// One of the two paths is fine: the type is reported once.
		eq(t, strings.Count(err.Error(), "no provider for type"), 1)
		// With the provider on the App both paths work.
		ProvideValue(app, &pvDB{})
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
	})
	t.Run("a router closer to the route wins over an outer one, and the App is last", func(t *testing.T) {
		t.Parallel()
		outer, inner := NewRouter(), NewRouter()
		Provide(outer, pvMakeDB)
		Provide(inner, pvMakeDB2) // the same type at two levels is not a duplicate
		Get(inner, "/x", pvDBHandler, Name("x"))
		outer.IncludeRouter(inner)
		app := New()
		ProvideValue(app, &pvDB{})
		app.IncludeRouter(outer)
		if err := app.Build(); err != nil {
			t.Fatalf("Build() = %v", err)
		}
	})
}

func TestIncludeReportsProviderRegistrationErrorsOfIncludedRouters(t *testing.T) {
	t.Parallel()
	// A router that has no routes, only providers, is not reached through any
	// route, yet its duplicate registrations are definition errors.
	outer, providers := NewRouter(), NewRouter()
	Provide(providers, pvMakeDB)
	Provide(providers, pvMakeDB2)
	outer.IncludeRouter(providers, Prefix("/p"))
	app := New()
	app.IncludeRouter(outer)
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("Build() = %v", err)
	}
	eq(t, strings.Count(err.Error(), "more than once"), 1)
}

func TestIncludeResolvedRouteCarriesItsRouters(t *testing.T) {
	t.Parallel()
	a, b := NewRouter(), NewRouter()
	Get(b, "/x", incEcho("x"), Name("x"))
	a.IncludeRouter(b)
	app := New()
	app.IncludeRouter(a)
	rrs, errs := app.resolveRoutes()
	eq(t, len(errs), 0)
	eq(t, len(rrs), 1)
	eq(t, rrs[0].routers, []*APIRouter{app.router, a, b})
	// The slice is a copy: it is not changed by what the walk does next.
	app.IncludeRouter(NewRouter())
	rrs2, _ := app.resolveRoutes()
	eq(t, rrs[0].routers, []*APIRouter{app.router, a, b})
	eq(t, rrs2[0].routers, []*APIRouter{app.router, a, b})
}

// ---------------------------------------------------------------------------
// The order of the responses (openapi/utils.py: {**app, **router, **include,
// **child, **route}).

func TestResponsesKeepTheOrderOfTheLevels(t *testing.T) {
	t.Parallel()
	spec := func(d string) ResponseSpec { return ResponseSpec{Description: d} }
	app := New(Responses(map[string]ResponseSpec{"500": spec("app500")}))
	child := NewRouter(Responses(map[string]ResponseSpec{"404": spec("child404")}))
	Get(child, "/x", incEcho("x"), Name("x"),
		Responses(map[string]ResponseSpec{"500": spec("route500"), "418": spec("route418")}))
	app.IncludeRouter(child, Responses(map[string]ResponseSpec{"400": spec("inc400")}))
	rr := incRoutes(t, app)["/x"]
	// A key given again by an inner level keeps the position of its first insertion.
	eq(t, rr.common.responseKeys(), []string{"500", "400", "404", "418"})
	eq(t, rr.common.responses["500"].Description, "route500")
}

func TestResponsesOptionOrderIsDeterministic(t *testing.T) {
	t.Parallel()
	spec := ResponseSpec{Description: "d"}
	var c commonConfig
	Responses(map[string]ResponseSpec{"500": spec, "404": spec, "default": spec, "4XX": spec, "200": spec}).(commonOption)(&c)
	// One map has no order of its own: its keys are sorted.
	eq(t, c.responseKeys(), []string{"200", "404", "4XX", "500", "default"})
	Responses(map[string]ResponseSpec{"201": spec, "200": spec}).(commonOption)(&c)
	eq(t, c.responseKeys(), []string{"200", "404", "4XX", "500", "default", "201"})
}

func TestCombineCommonResponsesOrder(t *testing.T) {
	t.Parallel()
	mk := func(keys ...string) commonConfig {
		var c commonConfig
		for _, k := range keys {
			c.setResponse(k, ResponseSpec{Description: k})
		}
		return c
	}
	got := combineCommon(mk("500"), mk("404"))
	eq(t, got.responseKeys(), []string{"500", "404"})
	got = combineCommon(mk("500", "404"), mk("404", "400", "500"))
	eq(t, got.responseKeys(), []string{"500", "404", "400"})
	// A config built without an order (a map literal) falls back to sorted keys.
	lit := commonConfig{responses: map[string]ResponseSpec{"b": {}, "a": {}}}
	eq(t, lit.responseKeys(), []string{"a", "b"})
	eq(t, combineCommon(lit, mk("c")).responseKeys(), []string{"a", "b", "c"})
	// The inputs are not changed.
	eq(t, mk("500").responseKeys(), []string{"500"})
}

// ---------------------------------------------------------------------------
// Raw routes follow Starlette: no router prefix, no inherited levels.

func TestIncludeRawRoutesFollowStarlette(t *testing.T) {
	t.Parallel()
	router := NewRouter(Prefix("/r"), Tags("t"), Dependencies(incDepOf[1]))
	router.AddRoute("/items/", nil, dpText("raw"), Name("read_items"))
	app := New(Dependencies(incDepOf[0]))
	app.IncludeRouter(router, Prefix("/api"), Dependencies(incDepOf[2]))
	// No providers are registered: a raw route has no dependencies, so Build must
	// not ask for any.
	if err := app.Build(); err != nil {
		t.Fatalf("Build() = %v", err)
	}
	rrs, _ := app.resolveRoutes()
	eq(t, incPaths(rrs), []string{"/api/items/"})
	eq(t, len(rrs[0].common.dependencies), 0)
	eq(t, len(rrs[0].common.tags), 0)
	code, body, _ := incGet(app, "GET", "/api/items/")
	eq(t, code, 200)
	eq(t, body, "raw")
	code, _, _ = incGet(app, "GET", "/api/r/items/")
	eq(t, code, 404)
}

// ---------------------------------------------------------------------------
// Repeated errors.

func TestIncludeRepeatedErrorsAreReportedOnce(t *testing.T) {
	t.Parallel()
	shared := NewRouter()
	Get(shared, "", incEcho("x"), Name("x"))
	app := New()
	app.IncludeRouter(shared)
	app.IncludeRouter(shared)
	err := app.Build()
	if err == nil {
		t.Fatal("Build() = nil")
	}
	eq(t, strings.Count(err.Error(), "Prefix and path cannot be both empty"), 1)

	a, b := NewRouter(), NewRouter()
	a.IncludeRouter(b, Prefix("/b"))
	b.IncludeRouter(a, Prefix("/a"))
	app = New()
	app.IncludeRouter(a, Prefix("/one"))
	app.IncludeRouter(a, Prefix("/two"))
	err = app.Build()
	if err == nil {
		t.Fatal("Build() = nil")
	}
	eq(t, strings.Count(err.Error(), "inclusion cycle"), 1)
}
