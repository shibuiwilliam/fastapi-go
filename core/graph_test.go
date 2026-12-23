package core

import (
	"context"
	htemplate "html/template"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	ttemplate "text/template"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// Expectations come from the reference implementation:
//
//   - .ref/fastapi/fastapi/dependencies/utils.py: get_dependant (the sub-dependant
//     recursion, the DependencyScopeError rules), get_parameterless_sub_dependant
//     (dependencies=[...] are put first), _get_flat_body_params and
//     _should_embed_body_fields, get_flat_params;
//   - .ref/fastapi/fastapi/dependencies/models.py: _get_cache_key (call, the sorted
//     scopes only if the dependant uses scopes, the computed scope) and
//     _get_computed_scope;
//   - .ref/fastapi/fastapi/routing.py: _build_dependant_with_parameterless_dependencies
//     (the dependencies of every level, outermost first, before the parameters);
//   - .ref/fastapi/tests/test_dependency_yield_scope*.py, test_dependency_cache.py,
//     test_dependency_security_overrides.py, test_dependency_after_yield_*.py.

type grOut struct {
	OK bool `json:"ok"`
}

func grH[In any](context.Context, In) (grOut, error) { return grOut{}, nil }

// Dependency types (the keys).
type (
	grA struct{ N int }
	grB struct{ N int }
	grC struct{ N int }
	grD struct{ N int }
)

// Input structs of providers and handlers.
type (
	grInA struct {
		A *grA `depends:""`
	}
	grInB struct {
		B *grB `depends:""`
	}
	grInC struct {
		C *grC `depends:""`
	}
	grInAB struct {
		A *grA `depends:""`
		B *grB `depends:""`
	}
	grInBC struct {
		B *grB `depends:""`
		C *grC `depends:""`
	}
	grInQ struct {
		Q string `query:"q"`
	}
)

func grProv[T, In any](r Registrar, opts ...di.ProvideOption) {
	Provide(r, func(context.Context, In) (T, error) {
		var z T
		return z, nil
	}, opts...)
}

func grProvC[T, In any](r Registrar, opts ...di.ProvideOption) {
	ProvideWithCleanup(r, func(context.Context, In) (T, di.Cleanup, error) {
		var z T
		return z, nil, nil
	}, opts...)
}

// grGraphs resolves every route of a and compiles its graph. It fails the test on
// a definition error that is not a dependency problem.
func grGraphs(t *testing.T, a *App) map[string]*depGraph {
	t.Helper()
	rrs, errs, _ := a.resolveAll()
	if len(errs) > 0 {
		t.Fatalf("resolve: %v", errs)
	}
	out := map[string]*depGraph{}
	for _, rr := range rrs {
		g, probs := a.compileGraph(rr)
		if len(probs) > 0 {
			t.Fatalf("%s: dependency problems: %+v", rr.entry.label(), probs)
		}
		out[rr.entry.label()] = g
	}
	return out
}

func grNodeOf(t *testing.T, g *depGraph, typ reflect.Type) *depNode {
	t.Helper()
	var found *depNode
	for _, n := range g.nodes {
		if n.typ == typ {
			if found != nil && !n.useCache {
				continue
			}
			if found == nil {
				found = n
			}
		}
	}
	if found == nil {
		t.Fatalf("no node for %v in %v", typ, grTypes(g))
	}
	return found
}

func grTypes(g *depGraph) (out []string) {
	for _, n := range g.nodes {
		out = append(out, reflectx.TypeString(n.typ))
	}
	return out
}

func grErrs(t *testing.T, a *App) []string {
	t.Helper()
	return pvBuildErrors(t, a)
}

// ---- the graph of a route --------------------------------------------------

func TestGraphChain(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grB, struct{}](a)
	grProv[*grA, grInB](a)
	Get(a, "/x", grH[grInA], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	if g == nil || g.root == nil {
		t.Fatal("no graph")
	}
	// Dependencies come before the nodes that need them.
	if got, want := grTypes(g), []string{"*fastapi.grB", "*fastapi.grA"}; !slices.Equal(got, want) {
		t.Fatalf("nodes = %v, want %v", got, want)
	}
	if len(g.root.edges) != 1 {
		t.Fatalf("root edges = %d", len(g.root.edges))
	}
	e := g.root.edges[0]
	if e.to.typ != pvTypeOf[*grA]() || e.ref == nil || e.ref.GoName != "A" || e.to.kind != nodeFunc {
		t.Fatalf("root edge = %+v (node %+v)", e, e.to)
	}
	if len(e.to.edges) != 1 || e.to.edges[0].to.typ != pvTypeOf[*grB]() {
		t.Fatalf("A's edges = %+v", e.to.edges)
	}
	if e.to.dep == nil || e.to.dep.Typ != pvTypeOf[grInB]() {
		t.Fatalf("A's dependant = %+v", e.to.dep)
	}
	if g.root.dep == nil || g.root.dep.Typ != pvTypeOf[grInA]() {
		t.Fatalf("root dependant = %+v", g.root.dep)
	}
}

func TestGraphNoDependencies(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", grH[grInQ], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	if g == nil || len(g.nodes) != 0 || len(g.root.edges) != 0 {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.params.Query) != 1 {
		t.Fatalf("query params = %d", len(g.params.Query))
	}
}

func TestGraphSameTypeIsOneNode(t *testing.T) {
	t.Parallel()
	t.Run("diamond", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grC, struct{}](a)
		grProv[*grA, grInC](a)
		grProv[*grB, grInC](a)
		Get(a, "/x", grH[grInAB], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if len(g.nodes) != 3 {
			t.Fatalf("nodes = %v, want C, A, B", grTypes(g))
		}
		if got, want := grTypes(g), []string{"*fastapi.grC", "*fastapi.grA", "*fastapi.grB"}; !slices.Equal(got, want) {
			t.Fatalf("nodes = %v, want %v", got, want)
		}
		ca := grNodeOf(t, g, pvTypeOf[*grA]()).edges[0].to
		cb := grNodeOf(t, g, pvTypeOf[*grB]()).edges[0].to
		if ca != cb {
			t.Fatal("C must be one node shared by A and B")
		}
	})
	t.Run("two fields of one type", func(t *testing.T) {
		t.Parallel()
		type in struct {
			A1 *grA `depends:""`
			A2 *grA `depends:""`
		}
		a := New()
		grProv[*grA, struct{}](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if len(g.nodes) != 1 || len(g.root.edges) != 2 || g.root.edges[0].to != g.root.edges[1].to {
			t.Fatalf("nodes = %v, edges = %+v", grTypes(g), g.root.edges)
		}
		if g.root.edges[0].ref.GoName != "A1" || g.root.edges[1].ref.GoName != "A2" {
			t.Fatalf("edges lost their fields: %+v", g.root.edges)
		}
	})
	t.Run("nocache is a node of its own with the same key", func(t *testing.T) {
		t.Parallel()
		type in struct {
			A1 *grA `depends:""`
			A2 *grA `depends:"nocache"`
			A3 *grA `depends:"nocache"`
		}
		a := New()
		grProv[*grA, struct{}](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		e := g.root.edges
		if len(e) != 3 || e[0].to == e[1].to || e[1].to == e[2].to {
			t.Fatalf("edges = %+v", e)
		}
		if !e[0].to.useCache || e[1].to.useCache || e[2].to.useCache || !e[1].noCache {
			t.Fatalf("useCache = %v %v %v", e[0].to.useCache, e[1].to.useCache, e[2].to.useCache)
		}
		if e[0].to.key != e[1].to.key {
			t.Fatalf("keys differ: %+v %+v", e[0].to.key, e[1].to.key)
		}
	})
	t.Run("distinct named types are distinct", func(t *testing.T) {
		t.Parallel()
		type admin grA
		type in struct {
			A *grA  `depends:""`
			X admin `depends:""`
		}
		a := New()
		grProv[*grA, struct{}](a)
		grProv[admin, struct{}](a)
		Get(a, "/x", grH[in], Name("x"))
		if g := grGraphs(t, a)["GET /x"]; len(g.nodes) != 2 {
			t.Fatalf("nodes = %v", grTypes(g))
		}
	})
}

// A struct dependency recurses like a provider, and a generic one is a key per
// instantiation.
type grPage struct {
	Skip int  `query:"skip" default:"0"`
	DB   *grA `depends:""`
}

type grBox[T any] struct {
	V T `query:"v"`
}

func TestGraphStructDependencies(t *testing.T) {
	t.Parallel()
	t.Run("recursion and flat params", func(t *testing.T) {
		t.Parallel()
		type in struct {
			P grPage `depends:""`
			Q string `query:"q"`
		}
		a := New()
		grProv[*grA, struct{}](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if got, want := grTypes(g), []string{"*fastapi.grA", "fastapi.grPage"}; !slices.Equal(got, want) {
			t.Fatalf("nodes = %v, want %v", got, want)
		}
		if n := grNodeOf(t, g, pvTypeOf[grPage]()); n.kind != nodeStruct || n.prov != nil {
			t.Fatalf("node = %+v", n)
		}
		// The route's parameters: the handler's, then the struct dependency's.
		var names []string
		for _, p := range g.params.Query {
			names = append(names, p.Alias)
		}
		if !slices.Equal(names, []string{"q", "skip"}) {
			t.Fatalf("flat query = %v", names)
		}
	})
	t.Run("generic instantiations", func(t *testing.T) {
		t.Parallel()
		type in struct {
			I grBox[int]    `depends:""`
			S grBox[string] `depends:""`
			J grBox[int]    `depends:""`
		}
		a := New()
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if len(g.nodes) != 2 || len(g.root.edges) != 3 || g.root.edges[0].to != g.root.edges[2].to ||
			g.root.edges[0].to == g.root.edges[1].to {
			t.Fatalf("nodes = %v, edges = %+v", grTypes(g), g.root.edges)
		}
	})
	t.Run("a pointer is its own key", func(t *testing.T) {
		t.Parallel()
		type in struct {
			V *grBox[int] `depends:""`
			W grBox[int]  `depends:""`
		}
		a := New()
		Get(a, "/x", grH[in], Name("x"))
		if g := grGraphs(t, a)["GET /x"]; len(g.nodes) != 2 {
			t.Fatalf("nodes = %v", grTypes(g))
		}
	})
}

// ---- Dependencies(...) -----------------------------------------------------

func TestDependenciesOrder(t *testing.T) {
	t.Parallel()
	a := New(Dependencies(di.Dep[*grA]()))
	grProv[*grA, struct{}](a)
	grProv[*grB, struct{}](a)
	grProv[*grC, struct{}](a)
	grProv[*grD, struct{}](a)
	child := NewRouter(Dependencies(di.Dep[*grC]()))
	Get(child, "/x", grH[grInAB], Name("x"), Dependencies(di.Dep[*grD]()))
	a.IncludeRouter(child, Dependencies(di.Dep[*grB]()))
	g := grGraphs(t, a)["GET /x"]
	// app, include, router, route, then the input struct's own fields.
	var order []string
	for _, e := range g.root.edges {
		order = append(order, reflectx.TypeString(e.to.typ))
		if e.ref == nil != (len(order) <= 4) {
			t.Errorf("edge %d: ref = %v", len(order), e.ref)
		}
	}
	want := []string{"*fastapi.grA", "*fastapi.grB", "*fastapi.grC", "*fastapi.grD", "*fastapi.grA", "*fastapi.grB"}
	if !slices.Equal(order, want) {
		t.Fatalf("edges = %v, want %v", order, want)
	}
	// The cache: the field edges end at the nodes the Dependencies created.
	if g.root.edges[0].to != g.root.edges[4].to || g.root.edges[1].to != g.root.edges[5].to {
		t.Fatal("a type named by Dependencies and by a field is one node")
	}
	if len(g.nodes) != 4 {
		t.Fatalf("nodes = %v", grTypes(g))
	}
	if !strings.Contains(g.root.edges[0].desc, "Dependencies") {
		t.Errorf("desc = %q", g.root.edges[0].desc)
	}
}

func TestDependenciesSameTypeAtTwoLevels(t *testing.T) {
	t.Parallel()
	a := New(Dependencies(di.Dep[*grA]()))
	grProv[*grA, struct{}](a)
	Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grA]()))
	Get(a, "/y", grH[struct{}], Name("y"), Dependencies(di.Dep[*grA](di.UseCache(false))))
	gs := grGraphs(t, a)
	g := gs["GET /x"]
	if len(g.root.edges) != 2 || g.root.edges[0].to != g.root.edges[1].to || len(g.nodes) != 1 {
		t.Fatalf("edges = %+v nodes = %v", g.root.edges, grTypes(g))
	}
	g = gs["GET /y"]
	if len(g.root.edges) != 2 || g.root.edges[0].to == g.root.edges[1].to || len(g.nodes) != 2 {
		t.Fatalf("nocache: edges = %+v nodes = %v", g.root.edges, grTypes(g))
	}
}

func TestDependenciesThroughNestedIncludes(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, struct{}](a)
	grProv[*grB, struct{}](a)
	grProv[*grC, struct{}](a)
	inner := NewRouter(Dependencies(di.Dep[*grC]()))
	Get(inner, "/leaf", grH[struct{}], Name("leaf"))
	mid := NewRouter(Dependencies(di.Dep[*grB]()))
	mid.IncludeRouter(inner, Prefix("/inner"))
	a.IncludeRouter(mid, Prefix("/mid"), Dependencies(di.Dep[*grA]()))
	g := grGraphs(t, a)["GET /leaf"]
	var order []string
	for _, e := range g.root.edges {
		order = append(order, reflectx.TypeString(e.to.typ))
	}
	if want := []string{"*fastapi.grA", "*fastapi.grB", "*fastapi.grC"}; !slices.Equal(order, want) {
		t.Fatalf("edges = %v, want %v", order, want)
	}
}

func TestDependenciesOnWebSocketAndWebhooks(t *testing.T) {
	t.Parallel()
	a := New(Dependencies(di.Dep[*grA]()))
	grProv[*grA, struct{}](a)
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct{}) error { return nil }, Name("ws"))
	g := grGraphs(t, a)["WEBSOCKET /ws"]
	if g == nil || len(g.root.edges) != 1 {
		t.Fatalf("graph = %+v", g)
	}
}

func TestZeroDependencyIsAnError(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dependency{}))
	errs := grErrs(t, a)
	if len(errs) != 1 || !strings.Contains(errs[0], "Dep[T]()") {
		t.Fatalf("errors = %q", errs)
	}
}

// ---- providers of the include path -----------------------------------------

func TestGraphUsesTheProviderOfTheIncludePath(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, struct{}](a)
	r1, r2 := NewRouter(), NewRouter()
	grProv[*grA, struct{}](r1)
	Get(r1, "/one", grH[grInA], Name("one"))
	Get(r2, "/two", grH[grInA], Name("two"))
	a.IncludeRouter(r1)
	a.IncludeRouter(r2)
	gs := grGraphs(t, a)
	if p := gs["GET /one"].root.edges[0].to.prov; p == nil || p.owner != r1 {
		t.Fatalf("/one uses %+v", p)
	}
	if p := gs["GET /two"].root.edges[0].to.prov; p == nil || p.owner != a.router {
		t.Fatalf("/two uses %+v", p)
	}
}

func TestGraphUsesOverrides(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, grInB](a)
	grProv[*grB, struct{}](a)
	grProv[*grC, struct{}](a)
	Get(a, "/x", grH[grInA], Name("x"))
	// The override has its own input: the graph follows it.
	Override(a, func(context.Context, grInC) (*grA, error) { return &grA{}, nil })
	g := grGraphs(t, a)["GET /x"]
	n := g.root.edges[0].to
	if n.prov == nil || !n.prov.override || len(n.edges) != 1 || n.edges[0].to.typ != pvTypeOf[*grC]() {
		t.Fatalf("node = %+v", n)
	}
	ClearOverride[*grA](a)
	g = grGraphs(t, a)["GET /x"]
	if n := g.root.edges[0].to; n.prov.override || n.edges[0].to.typ != pvTypeOf[*grB]() {
		t.Fatalf("after ClearOverride: %+v", n)
	}
}

func TestGraphOfAValueProvider(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideValue(a, &grA{N: 1})
	Get(a, "/x", grH[grInA], Name("x"))
	n := grGraphs(t, a)["GET /x"].root.edges[0].to
	if n.kind != nodeValue || n.dep != nil || len(n.edges) != 0 || n.cleanup {
		t.Fatalf("node = %+v", n)
	}
}

// ---- cycles ----------------------------------------------------------------

type (
	// grSelf depends on itself.
	grSelf struct {
		Me *grSelf `depends:""`
	}
	// grPing and grPong depend on each other.
	grPing struct {
		Pong *grPong `depends:""`
	}
	grPong struct {
		Ping *grPing `depends:""`
	}
	grInPing struct {
		P *grPing `depends:""`
	}
	grInPong struct {
		P *grPong `depends:""`
	}
	grInSelf struct {
		S *grSelf `depends:""`
	}
)

func TestCyclesAreBuildErrors(t *testing.T) {
	t.Parallel()
	t.Run("a struct dependency on itself", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/x", grH[grInSelf], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 {
			t.Fatalf("errors = %q", errs)
		}
		for _, want := range []string{"dependency cycle", "*fastapi.grSelf -> *fastapi.grSelf", "GET /x"} {
			if !strings.Contains(errs[0], want) {
				t.Errorf("error %q lacks %q", errs[0], want)
			}
		}
	})
	t.Run("two struct dependencies", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/x", grH[grInPing], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 || !strings.Contains(errs[0], "dependency cycle") ||
			!strings.Contains(errs[0], "*fastapi.grPing -> *fastapi.grPong -> *fastapi.grPing") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("a provider on itself", func(t *testing.T) {
		t.Parallel()
		type in struct {
			A *grA `depends:""`
		}
		a := New()
		grProv[*grA, in](a)
		Get(a, "/x", grH[grInA], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 || !strings.Contains(errs[0], "*fastapi.grA -> *fastapi.grA") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("providers in a ring of three", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grA, grInB](a)
		grProv[*grB, grInC](a)
		grProv[*grC, grInA](a)
		Get(a, "/x", grH[grInA], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 || !strings.Contains(errs[0], "*fastapi.grA -> *fastapi.grB -> *fastapi.grC -> *fastapi.grA") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("a provider and a struct dependency", func(t *testing.T) {
		t.Parallel()
		type pin struct {
			P *grPing `depends:""`
		}
		a := New()
		// The ring is Ping -> Pong -> grA (a provider) -> Ping.
		grProv[*grA, pin](a)
		Provide(a, func(context.Context, grInA) (*grPong, error) { return nil, nil })
		Get(a, "/x", grH[grInPing], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 || !strings.Contains(errs[0], "dependency cycle") ||
			!strings.Contains(errs[0], "*fastapi.grPing") || !strings.Contains(errs[0], "*fastapi.grA") ||
			!strings.Contains(errs[0], "*fastapi.grPong") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("through Dependencies", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grSelf]()))
		errs := grErrs(t, a)
		if len(errs) != 1 || !strings.Contains(errs[0], "*fastapi.grSelf -> *fastapi.grSelf") ||
			!strings.Contains(errs[0], "Dependencies") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("with nocache", func(t *testing.T) {
		t.Parallel()
		type in struct {
			P *grPing `depends:"nocache"`
		}
		a := New()
		Get(a, "/x", grH[in], Name("x"))
		if errs := grErrs(t, a); len(errs) != 1 || !strings.Contains(errs[0], "dependency cycle") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("the same ring from two entry points is one error", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/ping", grH[grInPing], Name("ping"))
		Get(a, "/pong", grH[grInPong], Name("pong"))
		errs := grErrs(t, a)
		if len(errs) != 1 {
			t.Fatalf("errors = %q", errs)
		}
		for _, want := range []string{"GET /ping", "GET /pong"} {
			if !strings.Contains(errs[0], want) {
				t.Errorf("error %q lacks %q", errs[0], want)
			}
		}
	})
	t.Run("a cycle is reported with a missing provider", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/x", grH[grInSelf], Name("x"))
		Get(a, "/y", grH[grInB], Name("y"))
		errs := grErrs(t, a)
		if pvCount(errs, "dependency cycle") != 1 || pvCount(errs, "no provider for type *fastapi.grB") != 1 {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("the tail before the ring is not part of it", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grC, grInPing](a)
		Get(a, "/x", grH[grInC], Name("x"))
		errs := grErrs(t, a)
		if len(errs) != 1 || strings.Contains(strings.SplitN(errs[0], "\n", 2)[0], "grC") {
			t.Fatalf("errors = %q", errs)
		}
	})
	t.Run("an acyclic reuse is not a cycle", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grC, struct{}](a)
		grProv[*grA, grInC](a)
		grProv[*grB, grInAC](a)
		Get(a, "/x", grH[grInB], Name("x"))
		if errs := grErrs(t, a); errs != nil {
			t.Fatalf("errors = %q", errs)
		}
	})
}

type grInAC struct {
	A *grA `depends:""`
	C *grC `depends:""`
}

// ---- scopes ----------------------------------------------------------------

func TestScopeRules(t *testing.T) {
	t.Parallel()
	type (
		inFnB struct {
			B *grB `depends:"scope=function"`
		}
		inLifeB struct {
			B *grB `depends:"scope=lifespan"`
		}
		inLifeBNoCache struct {
			B *grB `depends:"scope=lifespan,nocache"`
		}
		inHandlerLife struct {
			A *grA `depends:"scope=lifespan"`
		}
		inHandlerFn struct {
			A *grA `depends:"scope=function"`
		}
		inHandlerReq struct {
			A *grA `depends:"scope=request"`
		}
	)
	cases := []struct {
		name  string
		setup func(a *App)
		in    func(a *App)
		// want are substrings of the single error; empty means Build succeeds.
		want []string
	}{
		{
			name: "lifespan provider with a query parameter",
			setup: func(a *App) {
				grProv[*grA, grInQ](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "requires", `scope "lifespan"`, "grInQ.Q"},
		},
		{
			name: "lifespan provider with a path parameter",
			setup: func(a *App) {
				grProv[*grA, struct {
					ID string `path:"id"`
				}](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "path"},
		},
		{
			name: "lifespan provider with a header",
			setup: func(a *App) {
				grProv[*grA, struct {
					H string `header:"x-h"`
				}](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "header"},
		},
		{
			name: "lifespan provider with a cookie",
			setup: func(a *App) {
				grProv[*grA, struct {
					C string `cookie:"c"`
				}](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "cookie"},
		},
		{
			name: "lifespan provider with a body",
			setup: func(a *App) {
				grProv[*grA, struct {
					B grBodyV `body:"b"`
				}](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "body"},
		},
		{
			name: "lifespan provider with injected SecurityScopes",
			setup: func(a *App) {
				grProv[*grA, grScopedIn](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "Scopes"},
		},
		{
			name:  "lifespan struct dependency with a parameter",
			setup: func(a *App) {},
			in: func(a *App) {
				Get(a, "/x", grH[struct {
					P grLifeQ `depends:"scope=lifespan"`
				}], Name("x"))
			},
			want: []string{"lifespan dependency", "struct dependency", "grLifeQ.Q"},
		},
		{
			name: "lifespan struct dependency on a dependency without scope",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
			},
			in: func(a *App) {
				Get(a, "/x", grH[struct {
					P *grLifeParent `depends:"scope=lifespan"`
				}], Name("x"))
			},
			want: []string{"lifespan dependency", "struct dependency", "grLifeParent.B"},
		},
		{
			name: "lifespan entry of Dependencies with a child without scope",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, grInB](a)
			},
			in: func(a *App) {
				Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grA](di.DepScope(di.ScopeLifespan))))
			},
			want: []string{"lifespan dependency", "grInB.B"},
		},
		{
			name: "lifespan entry of Dependencies with lifespan children",
			setup: func(a *App) {
				grProv[*grB, struct{}](a, di.ProvideScope(di.ScopeLifespan))
				grProv[*grA, grInB](a)
			},
			in: func(a *App) {
				Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grA](di.DepScope(di.ScopeLifespan))))
			},
		},
		{
			name: "lifespan provider with an injected request",
			setup: func(a *App) {
				grProv[*grA, struct{ R *Request }](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "R"},
		},
		{
			name: "lifespan provider on a dependency without scope",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, grInB](a, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan dependency", "*fastapi.grA", "grInB.B"},
		},
		{
			name: "lifespan provider on lifespan providers",
			setup: func(a *App) {
				grProv[*grB, struct{}](a, di.ProvideScope(di.ScopeLifespan))
				grProv[*grA, grInB](a, di.ProvideScope(di.ScopeLifespan))
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "lifespan provider on a value",
			setup: func(a *App) {
				ProvideValue(a, &grB{})
				grProv[*grA, grInB](a, di.ProvideScope(di.ScopeLifespan))
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "lifespan provider on a dependency that the use site makes lifespan",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, inLifeB](a, di.ProvideScope(di.ScopeLifespan))
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "lifespan at the use site",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, grInB](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[inHandlerLife], Name("x")) },
			want: []string{"lifespan dependency", "grInB.B"},
		},
		{
			name: "lifespan with nocache",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, inLifeBNoCache](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{"lifespan", "nocache"},
		},
		{
			name: "lifespan with UseCache(false) in Dependencies",
			setup: func(a *App) {
				grProv[*grA, struct{}](a)
			},
			in: func(a *App) {
				Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grA](di.DepScope(di.ScopeLifespan), di.UseCache(false))))
			},
			want: []string{"lifespan", "UseCache(false)"},
		},
		{
			name: "a security scheme cannot be lifespan",
			setup: func(a *App) {
				ProvideSecurity(a, pvScheme{name: "s"}, di.ProvideScope(di.ScopeLifespan))
			},
			in:   func(a *App) { Get(a, "/x", grH[pvTokenIn], Name("x")) },
			want: []string{"security scheme", "lifespan"},
		},
		{
			name: "request provider on a function-scoped dependency",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProvC[*grA, inFnB](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{`scope of "request"`, `"function"`, "*fastapi.grA"},
		},
		{
			name: "request provider on a provider that declares function",
			setup: func(a *App) {
				grProv[*grB, struct{}](a, di.ProvideScope(di.ScopeFunction))
				grProvC[*grA, grInB](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
			want: []string{`"request"`, `"function"`},
		},
		{
			name: "function-scoped cleanup provider on a function-scoped dependency",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProvC[*grA, inFnB](a, di.ProvideScope(di.ScopeFunction))
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "function at the use site of a cleanup provider",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProvC[*grA, inFnB](a)
			},
			in: func(a *App) { Get(a, "/x", grH[inHandlerFn], Name("x")) },
		},
		{
			name: "request at the use site of a cleanup provider",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProvC[*grA, inFnB](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[inHandlerReq], Name("x")) },
			want: []string{`"request"`, `"function"`},
		},
		{
			name: "plain provider on a function-scoped dependency",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
				grProv[*grA, inFnB](a)
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "request provider on a request provider",
			setup: func(a *App) {
				grProvC[*grB, struct{}](a)
				grProvC[*grA, grInB](a)
			},
			in: func(a *App) { Get(a, "/x", grH[grInA], Name("x")) },
		},
		{
			name: "the handler may use function scope",
			setup: func(a *App) {
				grProvC[*grA, struct{}](a)
			},
			in: func(a *App) { Get(a, "/x", grH[inHandlerFn], Name("x")) },
		},
		{
			name: "a struct dependency with a Cleanup is request scoped",
			setup: func(a *App) {
				grProv[*grB, struct{}](a)
			},
			in:   func(a *App) { Get(a, "/x", grH[grHookIn], Name("x")) },
			want: []string{`scope of "request"`, "grHookDep"},
		},
		{
			name: "invalid scope at the use site",
			setup: func(a *App) {
				grProv[*grA, struct{}](a)
			},
			in: func(a *App) {
				Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Dep[*grA](di.DepScope("forever"))))
			},
			want: []string{`invalid scope "forever"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.setup(a)
			tc.in(a)
			errs := grErrs(t, a)
			if len(tc.want) == 0 {
				if errs != nil {
					t.Fatalf("Build: %q", errs)
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("errors = %q, want one", errs)
			}
			for _, w := range tc.want {
				if !strings.Contains(errs[0], w) {
					t.Errorf("error %q lacks %q", errs[0], w)
				}
			}
			if !strings.Contains(errs[0], "GET /x") {
				t.Errorf("error %q does not name the route", errs[0])
			}
		})
	}
}

// grLifeQ is a struct dependency that reads a query parameter.
type grLifeQ struct {
	Q string `query:"q"`
}

// grLifeParent is a struct dependency that depends on a provider.
type grLifeParent struct {
	B *grB `depends:""`
}

// grHookDep is a struct dependency with teardown, so its scope is request.
type grHookDep struct {
	B *grB `depends:"scope=function"`
}

func (*grHookDep) Cleanup(_ context.Context, err error) error { return err }

type grHookIn struct {
	H *grHookDep `depends:""`
}

func TestScopeErrorsAreReportedOnceForManyRoutes(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, grInQ](a, di.ProvideScope(di.ScopeLifespan))
	for _, p := range []string{"/a", "/b", "/c"} {
		Get(a, p, grH[grInA], Name("h"+p[1:]))
	}
	errs := grErrs(t, a)
	if len(errs) != 1 {
		t.Fatalf("errors = %q", errs)
	}
	for _, p := range []string{"GET /a", "GET /b", "GET /c"} {
		if !strings.Contains(errs[0], p) {
			t.Errorf("error %q lacks %q", errs[0], p)
		}
	}
}

func TestScopeOfTheNode(t *testing.T) {
	t.Parallel()
	type in struct {
		A *grA `depends:"scope=function"`
		B *grB `depends:""`
		C *grC `depends:""`
		D *grD `depends:""`
	}
	a := New()
	grProv[*grA, struct{}](a)
	grProvC[*grB, struct{}](a)
	grProv[*grC, struct{}](a, di.ProvideScope(di.ScopeLifespan))
	grProvC[*grD, struct{}](a, di.ProvideScope(di.ScopeFunction))
	Get(a, "/x", grH[in], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	for _, tc := range []struct {
		typ              reflect.Type
		scope, computed  di.Scope
		cleanup, lifeish bool
	}{
		{pvTypeOf[*grA](), di.ScopeFunction, di.ScopeFunction, false, false},
		{pvTypeOf[*grB](), "", di.ScopeRequest, true, false},
		{pvTypeOf[*grC](), di.ScopeLifespan, di.ScopeLifespan, false, true},
		{pvTypeOf[*grD](), di.ScopeFunction, di.ScopeFunction, true, false},
	} {
		n := grNodeOf(t, g, tc.typ)
		if n.scope != tc.scope || n.computed != tc.computed || n.cleanup != tc.cleanup {
			t.Errorf("%v: scope %q computed %q cleanup %v, want %q %q %v", tc.typ, n.scope, n.computed, n.cleanup, tc.scope, tc.computed, tc.cleanup)
		}
	}
	if g.root.computed != di.ScopeFunction {
		t.Errorf("the handler is function scoped (FastAPI: get_dependant(scope=\"function\")), got %q", g.root.computed)
	}
}

func TestSameTypeWithDifferentScopesIsTwoNodes(t *testing.T) {
	t.Parallel()
	// FastAPI's cache key holds the computed scope.
	type in struct {
		A1 *grA `depends:"scope=function"`
		A2 *grA `depends:"scope=request"`
		A3 *grA `depends:"scope=function"`
	}
	a := New()
	grProv[*grA, struct{}](a)
	Get(a, "/x", grH[in], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	e := g.root.edges
	if len(g.nodes) != 2 || e[0].to == e[1].to || e[0].to != e[2].to {
		t.Fatalf("nodes = %v", grTypes(g))
	}
}

func TestOverrideInheritsTheScopeOfTheProvider(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, struct{}](a, di.ProvideScope(di.ScopeLifespan))
	Override(a, func(context.Context, struct{}) (*grA, error) { return &grA{}, nil })
	Get(a, "/x", grH[grInA], Name("x"))
	n := grGraphs(t, a)["GET /x"].root.edges[0].to
	if n.scope != di.ScopeLifespan {
		t.Fatalf("scope = %q", n.scope)
	}
}

// ---- security scopes and the cache key ----------------------------------------

type (
	grTok  string
	grUser struct{ Name string }
	// grScoped reads the scopes it was requested with.
	grScopedIn struct {
		Scopes di.SecurityScopes
	}
	grScoped struct{ N int }
	grTokIn  struct {
		T grTok `security:""`
	}
)

func TestSecurityScopesInTheCacheKey(t *testing.T) {
	t.Parallel()
	t.Run("a dependency that uses scopes is a node per scope set", func(t *testing.T) {
		t.Parallel()
		type in struct {
			U1 *grScoped `security:"me"`
			U2 *grScoped `security:"admin"`
			U3 *grScoped `security:"me"`
			U4 *grScoped `security:"admin me"`
			U5 *grScoped `security:"me admin"`
		}
		a := New()
		grProv[*grScoped, grScopedIn](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		e := g.root.edges
		if len(g.nodes) != 3 {
			t.Fatalf("nodes = %v, want 3 (me, admin, admin+me)", grTypes(g))
		}
		if e[0].to != e[2].to || e[0].to == e[1].to || e[3].to != e[4].to {
			t.Fatalf("edges do not follow the scope sets")
		}
		if !slices.Equal(e[0].to.scopes, []string{"me"}) || !slices.Equal(e[3].to.scopes, []string{"admin", "me"}) {
			t.Fatalf("scopes = %v, %v", e[0].to.scopes, e[3].to.scopes)
		}
		if !e[0].to.usesScopes {
			t.Error("usesScopes")
		}
	})
	t.Run("a dependency that ignores scopes is one node", func(t *testing.T) {
		t.Parallel()
		type in struct {
			U1 *grA `depends:""`
			U2 *grA `depends:""`
		}
		a := New()
		grProv[*grA, struct{}](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if len(g.nodes) != 1 || g.nodes[0].usesScopes || len(g.nodes[0].scopes) != 0 {
			t.Fatalf("nodes = %+v", g.nodes)
		}
	})
	t.Run("scopes pass down to the dependencies", func(t *testing.T) {
		t.Parallel()
		// Handler -security:"x"-> user -depends-> token (a security scheme). The
		// token inherits x, and the token the handler asks for directly has its own.
		type userIn struct {
			T grTok `depends:""`
		}
		type in struct {
			U *grUser `security:"x"`
			T grTok   `security:"a b"`
		}
		a := New()
		ProvideSecurity(a, pvSchemeT{name: "s"})
		grProv[*grUser, userIn](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		tokens := 0
		var scopes [][]string
		for _, n := range g.nodes {
			if n.typ == pvTypeOf[grTok]() {
				tokens++
				scopes = append(scopes, n.scopes)
				if n.kind != nodeSecurity || !n.usesScopes {
					t.Errorf("token node = %+v", n)
				}
			}
		}
		if tokens != 2 {
			t.Fatalf("token nodes = %d, want 2 (scopes x, and a b)", tokens)
		}
		if !slices.ContainsFunc(scopes, func(s []string) bool { return slices.Equal(s, []string{"x"}) }) ||
			!slices.ContainsFunc(scopes, func(s []string) bool { return slices.Equal(s, []string{"a", "b"}) }) {
			t.Fatalf("scopes = %v", scopes)
		}
	})
	t.Run("parent scopes come first and are not repeated", func(t *testing.T) {
		t.Parallel()
		type inner struct {
			S *grScoped `security:"b c"`
		}
		type in struct {
			U *grUser `security:"a b"`
		}
		a := New()
		grProv[*grScoped, grScopedIn](a)
		grProv[*grUser, inner](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if n := grNodeOf(t, g, pvTypeOf[*grScoped]()); !slices.Equal(n.scopes, []string{"a", "b", "c"}) {
			t.Fatalf("scopes = %v", n.scopes)
		}
	})
	t.Run("the scopes of Dependencies", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grScoped, grScopedIn](a)
		Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Security[*grScoped]("one", "two")))
		g := grGraphs(t, a)["GET /x"]
		if n := g.root.edges[0].to; !slices.Equal(n.scopes, []string{"one", "two"}) || !slices.Equal(g.root.edges[0].scopes, []string{"one", "two"}) {
			t.Fatalf("node = %+v", n)
		}
	})
	t.Run("a dependency of a dependency that uses scopes uses them too", func(t *testing.T) {
		t.Parallel()
		type midIn struct {
			S *grScoped `depends:""`
		}
		type in struct {
			M1 *grUser `security:"p"`
			M2 *grUser `security:"q"`
		}
		a := New()
		grProv[*grScoped, grScopedIn](a)
		grProv[*grUser, midIn](a)
		Get(a, "/x", grH[in], Name("x"))
		g := grGraphs(t, a)["GET /x"]
		if len(g.nodes) != 4 { // two scoped, two users
			t.Fatalf("nodes = %v", grTypes(g))
		}
	})
}

type pvSchemeT struct{ name string }

func (s pvSchemeT) Authenticate(context.Context, HTTPConnection) (grTok, error) { return "t", nil }
func (s pvSchemeT) SecuritySchemeName() string                                  { return s.name }
func (s pvSchemeT) OpenAPISecurityScheme() SecuritySchemeObject {
	return SecuritySchemeObject{"type": "http", "scheme": "bearer"}
}

// ---- the route's body --------------------------------------------------------

type grBodyV struct {
	Name string `json:"name"`
}

type (
	grDepY struct {
		Y grBodyV `body:"y"`
	}
	grDepY2 struct {
		Y grBodyV `body:"y"`
	}
	grDepF struct {
		F string `form:"f"`
	}
)

func TestGraphBodyEmbedding(t *testing.T) {
	t.Parallel()
	type (
		inX struct {
			X grBodyV `body:"x"`
		}
		inXY struct {
			X grBodyV `body:"x"`
			D *grDepY `depends:""`
		}
		inY struct {
			D *grDepY `depends:""`
		}
		inYY struct {
			D  *grDepY  `depends:""`
			D2 *grDepY2 `depends:""`
		}
		inXEmbed struct {
			X grBodyV `body:"x,embed"`
		}
		inForm struct {
			X grBodyV `body:"x"`
			D *grDepF `depends:""`
		}
	)
	cases := []struct {
		name  string
		route func(a *App)
		embed bool
		media params.BodyMedia
	}{
		{"none", func(a *App) { Get(a, "/x", grH[struct{}], Name("x")) }, false, params.BodyNone},
		{"one body", func(a *App) { Get(a, "/x", grH[inX], Name("x")) }, false, params.BodyJSON},
		{"embed option", func(a *App) { Get(a, "/x", grH[inXEmbed], Name("x")) }, true, params.BodyJSON},
		{"body in the handler and in a dependency", func(a *App) { Get(a, "/x", grH[inXY], Name("x")) }, true, params.BodyJSON},
		{"body only in a dependency", func(a *App) { Get(a, "/x", grH[inY], Name("x")) }, false, params.BodyJSON},
		{"the same name in two dependencies", func(a *App) { Get(a, "/x", grH[inYY], Name("x")) }, false, params.BodyJSON},
		{"form in a dependency, body in the handler", func(a *App) { Get(a, "/x", grH[inForm], Name("x")) }, true, params.BodyForm},
		{"body in Dependencies", func(a *App) {
			Get(a, "/x", grH[inX], Name("x"), Dependencies(di.Dep[*grDepY]()))
		}, true, params.BodyJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.route(a)
			g := grGraphs(t, a)["GET /x"]
			if g.embedBody != tc.embed || g.media != tc.media {
				t.Fatalf("embed = %v media = %v, want %v %v", g.embedBody, g.media, tc.embed, tc.media)
			}
			if o := g.bindOptions(); o.EmbedBody != tc.embed || o.LenientContentType {
				t.Fatalf("bindOptions = %+v", o)
			}
		})
	}
}

func TestGraphLenientContentType(t *testing.T) {
	t.Parallel()
	a := New()
	r := NewRouter(StrictContentType(false))
	Get(r, "/lenient", grH[struct{}], Name("l"))
	Get(a, "/strict", grH[struct{}], Name("s"))
	a.IncludeRouter(r)
	gs := grGraphs(t, a)
	if !gs["GET /lenient"].lenient || !gs["GET /lenient"].bindOptions().LenientContentType {
		t.Error("the router's StrictContentType(false) must make the route lenient")
	}
	if gs["GET /strict"].lenient {
		t.Error("the default is strict")
	}
}

func TestGraphParallelDependenciesOption(t *testing.T) {
	t.Parallel()
	a := New(ParallelDependencies(true))
	Get(a, "/x", grH[struct{}], Name("x"))
	if g := grGraphs(t, a)["GET /x"]; !g.parallel {
		t.Error("ParallelDependencies(true) must reach the graph")
	}
	b := New()
	Get(b, "/x", grH[struct{}], Name("x"))
	if g := grGraphs(t, b)["GET /x"]; g.parallel {
		t.Error("parallel must default to false")
	}
}

// ---- walk and flat parameters -----------------------------------------------

func TestGraphWalkAndFlatParams(t *testing.T) {
	t.Parallel()
	type pin struct {
		Q string `query:"q"`
		H string `header:"x-h"`
	}
	type in struct {
		A  *grA   `depends:""`
		B  *grB   `depends:""`
		ID string `path:"id"`
	}
	a := New()
	grProv[*grA, pin](a)
	grProv[*grB, pin](a)
	Get(a, "/x/{id}", grH[in], Name("x"))
	g := grGraphs(t, a)["GET /x/{id}"]
	if len(g.params.Path) != 1 {
		t.Fatalf("path params = %d", len(g.params.Path))
	}
	// Two providers share the input type but are two dependants of the route;
	// both are listed (FastAPI lists the parameters of each dependant).
	if len(g.params.Query) != 2 || len(g.params.Header) != 2 {
		t.Fatalf("query = %d header = %d", len(g.params.Query), len(g.params.Header))
	}
	var seen []string
	g.walk(func(n *depNode) { seen = append(seen, n.kind.String()) })
	if !slices.Equal(seen, []string{"root", "func", "func"}) {
		t.Fatalf("walk = %v", seen)
	}
}

func TestGraphOfRawAndBrokenRoutes(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/raw", nil, nilHandler{})
	rrs, _, _ := a.resolveAll()
	for _, rr := range rrs {
		if g, probs := a.compileGraph(rr); g != nil || probs != nil {
			t.Fatalf("raw route: %+v %v", g, probs)
		}
	}
}

type nilHandler struct{}

func (nilHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

func TestInputTypeErrorOfAProviderIsReportedOnce(t *testing.T) {
	t.Parallel()
	// A provider's input that the binder cannot compile (a body default that does not
	// validate) is a Build error of the dependency graph, once for every route.
	type badIn struct {
		Item grBodyV `body:"item" default:"{\"name\":1}"`
	}
	a := New()
	grProv[*grA, badIn](a)
	Get(a, "/a", grH[grInA], Name("a"))
	Get(a, "/b", grH[grInA], Name("b"))
	errs := grErrs(t, a)
	if len(errs) != 1 || !strings.Contains(errs[0], "badIn") {
		t.Fatalf("errors = %q", errs)
	}
}

func TestGraphIsStableAcrossCompiles(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grC, struct{}](a)
	grProv[*grA, grInC](a)
	grProv[*grB, grInAC](a)
	Get(a, "/x", grH[grInAB], Name("x"))
	rrs, _, _ := a.resolveAll()
	g1, _ := a.compileGraph(rrs[0])
	g2, _ := a.compileGraph(rrs[0])
	if !slices.Equal(grTypes(g1), grTypes(g2)) || len(g1.root.edges) != len(g2.root.edges) {
		t.Fatalf("%v vs %v", grTypes(g1), grTypes(g2))
	}
	if g1.root == g2.root {
		t.Fatal("each compile builds its own graph")
	}
}

// ---- the key carries the provider ------------------------------------------

func TestSameTypeFromTwoProvidersIsTwoKeys(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, struct{}](a, di.ProvideScope(di.ScopeLifespan))
	r := NewRouter()
	grProv[*grA, struct{}](r, di.ProvideScope(di.ScopeLifespan))
	Get(a, "/app", grH[grInA], Name("app"))
	Get(r, "/router", grH[grInA], Name("router"))
	a.IncludeRouter(r)
	gs := grGraphs(t, a)
	n1, n2 := gs["GET /app"].root.edges[0].to, gs["GET /router"].root.edges[0].to
	if n1.prov == nil || n2.prov == nil || n1.prov == n2.prov {
		t.Fatalf("providers: %v %v", n1.prov, n2.prov)
	}
	if n1.key == n2.key {
		t.Fatalf("two providers of one type must have two keys: %+v", n1.key)
	}
	// The same provider in two routes has the same key.
	Get(a, "/app2", grH[grInA], Name("app2"))
	gs = grGraphs(t, a)
	if gs["GET /app2"].root.edges[0].to.key != n1.key {
		t.Fatal("one provider, one key")
	}
}

func TestCacheSlots(t *testing.T) {
	t.Parallel()
	type in struct {
		A1 *grA `depends:""`
		B  *grB `depends:""`
		A2 *grA `depends:"nocache"`
		A3 *grA `depends:""`
	}
	a := New()
	grProv[*grA, struct{}](a)
	grProv[*grB, grInA](a)
	Get(a, "/x", grH[in], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	if g.root.cacheSlot != -1 {
		t.Errorf("root slot = %d", g.root.cacheSlot)
	}
	if g.cacheSlots != 2 {
		t.Fatalf("cacheSlots = %d, want 2 (A and B)", g.cacheSlots)
	}
	e := g.root.edges
	if e[0].to.cacheSlot != e[2].to.cacheSlot || e[0].to.cacheSlot != e[3].to.cacheSlot || e[0].to.cacheSlot == e[1].to.cacheSlot {
		t.Fatalf("slots: %d %d %d %d", e[0].to.cacheSlot, e[1].to.cacheSlot, e[2].to.cacheSlot, e[3].to.cacheSlot)
	}
	if e[0].to == e[2].to || e[0].to != e[3].to {
		t.Fatal("nocache must be a node of its own, the cached uses one node")
	}
	for _, n := range g.nodes {
		if n.cacheSlot < 0 || n.cacheSlot >= g.cacheSlots {
			t.Errorf("slot %d out of range", n.cacheSlot)
		}
	}
}

func TestCycleMessageOrdersByImportPath(t *testing.T) {
	t.Parallel()
	// text/template.Template and html/template.Template print the same name; the
	// message must not depend on which one the walk met first.
	a, b := reflect.TypeFor[ttemplate.Template](), reflect.TypeFor[htemplate.Template]()
	if a.String() != b.String() {
		t.Skip("the types print differently")
	}
	if typeSortKey(a) == typeSortKey(b) {
		t.Fatal("typeSortKey must tell the import paths apart")
	}
	m1 := cycleMessage([]reflect.Type{a, b})
	m2 := cycleMessage([]reflect.Type{b, a})
	if m1 != m2 {
		t.Fatalf("the same cycle reads differently:\n%s\n%s", m1, m2)
	}
}
