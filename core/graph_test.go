package core

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/openapi"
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
func grGraphs(t *testing.T, a *App) map[string]*depgraph.Graph {
	t.Helper()
	rrs, errs, _ := a.resolveAll()
	if len(errs) > 0 {
		t.Fatalf("resolve: %v", errs)
	}
	out := map[string]*depgraph.Graph{}
	for _, rr := range rrs {
		g, probs := depgraph.CompileGraph(a.depRoute(rr))
		if len(probs) > 0 {
			t.Fatalf("%s: dependency problems: %+v", rr.entry.label(), probs)
		}
		out[rr.entry.label()] = g
	}
	return out
}

func grNodeOf(t *testing.T, g *depgraph.Graph, typ reflect.Type) *depgraph.Node {
	t.Helper()
	var found *depgraph.Node
	for _, n := range g.Nodes {
		if n.Typ == typ {
			if found != nil && !n.UseCache {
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

func grTypes(g *depgraph.Graph) (out []string) {
	for _, n := range g.Nodes {
		out = append(out, reflectx.TypeString(n.Typ))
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
	if g == nil || g.Root == nil {
		t.Fatal("no graph")
	}
	// Dependencies come before the nodes that need them.
	if got, want := grTypes(g), []string{"*fastapi.grB", "*fastapi.grA"}; !slices.Equal(got, want) {
		t.Fatalf("nodes = %v, want %v", got, want)
	}
	if len(g.Root.Edges) != 1 {
		t.Fatalf("root edges = %d", len(g.Root.Edges))
	}
	e := g.Root.Edges[0]
	if e.To.Typ != pvTypeOf[*grA]() || e.Ref == nil || e.Ref.GoName != "A" || e.To.Kind != depgraph.NodeFunc {
		t.Fatalf("root edge = %+v (node %+v)", e, e.To)
	}
	if len(e.To.Edges) != 1 || e.To.Edges[0].To.Typ != pvTypeOf[*grB]() {
		t.Fatalf("A's edges = %+v", e.To.Edges)
	}
	if e.To.Dep == nil || e.To.Dep.Typ != pvTypeOf[grInB]() {
		t.Fatalf("A's dependant = %+v", e.To.Dep)
	}
	if g.Root.Dep == nil || g.Root.Dep.Typ != pvTypeOf[grInA]() {
		t.Fatalf("root dependant = %+v", g.Root.Dep)
	}
}

func TestGraphNoDependencies(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", grH[grInQ], Name("x"))
	g := grGraphs(t, a)["GET /x"]
	if g == nil || len(g.Nodes) != 0 || len(g.Root.Edges) != 0 {
		t.Fatalf("graph = %+v", g)
	}
	if len(g.Params.Query) != 1 {
		t.Fatalf("query params = %d", len(g.Params.Query))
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
		if len(g.Nodes) != 3 {
			t.Fatalf("nodes = %v, want C, A, B", grTypes(g))
		}
		if got, want := grTypes(g), []string{"*fastapi.grC", "*fastapi.grA", "*fastapi.grB"}; !slices.Equal(got, want) {
			t.Fatalf("nodes = %v, want %v", got, want)
		}
		ca := grNodeOf(t, g, pvTypeOf[*grA]()).Edges[0].To
		cb := grNodeOf(t, g, pvTypeOf[*grB]()).Edges[0].To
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
		if len(g.Nodes) != 1 || len(g.Root.Edges) != 2 || g.Root.Edges[0].To != g.Root.Edges[1].To {
			t.Fatalf("nodes = %v, edges = %+v", grTypes(g), g.Root.Edges)
		}
		if g.Root.Edges[0].Ref.GoName != "A1" || g.Root.Edges[1].Ref.GoName != "A2" {
			t.Fatalf("edges lost their fields: %+v", g.Root.Edges)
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
		e := g.Root.Edges
		if len(e) != 3 || e[0].To == e[1].To || e[1].To == e[2].To {
			t.Fatalf("edges = %+v", e)
		}
		if !e[0].To.UseCache || e[1].To.UseCache || e[2].To.UseCache || !e[1].NoCache {
			t.Fatalf("useCache = %v %v %v", e[0].To.UseCache, e[1].To.UseCache, e[2].To.UseCache)
		}
		if e[0].To.Key != e[1].To.Key {
			t.Fatalf("keys differ: %+v %+v", e[0].To.Key, e[1].To.Key)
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
		if g := grGraphs(t, a)["GET /x"]; len(g.Nodes) != 2 {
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
		if n := grNodeOf(t, g, pvTypeOf[grPage]()); n.Kind != depgraph.NodeStruct || n.Prov != nil {
			t.Fatalf("node = %+v", n)
		}
		// The route's parameters: the handler's, then the struct dependency's.
		var names []string
		for _, p := range g.Params.Query {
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
		if len(g.Nodes) != 2 || len(g.Root.Edges) != 3 || g.Root.Edges[0].To != g.Root.Edges[2].To ||
			g.Root.Edges[0].To == g.Root.Edges[1].To {
			t.Fatalf("nodes = %v, edges = %+v", grTypes(g), g.Root.Edges)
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
		if g := grGraphs(t, a)["GET /x"]; len(g.Nodes) != 2 {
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
	for _, e := range g.Root.Edges {
		order = append(order, reflectx.TypeString(e.To.Typ))
		if e.Ref == nil != (len(order) <= 4) {
			t.Errorf("edge %d: ref = %v", len(order), e.Ref)
		}
	}
	want := []string{"*fastapi.grA", "*fastapi.grB", "*fastapi.grC", "*fastapi.grD", "*fastapi.grA", "*fastapi.grB"}
	if !slices.Equal(order, want) {
		t.Fatalf("edges = %v, want %v", order, want)
	}
	// The cache: the field edges end at the nodes the Dependencies created.
	if g.Root.Edges[0].To != g.Root.Edges[4].To || g.Root.Edges[1].To != g.Root.Edges[5].To {
		t.Fatal("a type named by Dependencies and by a field is one node")
	}
	if len(g.Nodes) != 4 {
		t.Fatalf("nodes = %v", grTypes(g))
	}
	if !strings.Contains(g.Root.Edges[0].Desc, "Dependencies") {
		t.Errorf("desc = %q", g.Root.Edges[0].Desc)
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
	if len(g.Root.Edges) != 2 || g.Root.Edges[0].To != g.Root.Edges[1].To || len(g.Nodes) != 1 {
		t.Fatalf("edges = %+v nodes = %v", g.Root.Edges, grTypes(g))
	}
	g = gs["GET /y"]
	if len(g.Root.Edges) != 2 || g.Root.Edges[0].To == g.Root.Edges[1].To || len(g.Nodes) != 2 {
		t.Fatalf("nocache: edges = %+v nodes = %v", g.Root.Edges, grTypes(g))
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
	for _, e := range g.Root.Edges {
		order = append(order, reflectx.TypeString(e.To.Typ))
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
	if g == nil || len(g.Root.Edges) != 1 {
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
	if p := gs["GET /one"].Root.Edges[0].To.Prov; p == nil || p.Owner != r1 {
		t.Fatalf("/one uses %+v", p)
	}
	if p := gs["GET /two"].Root.Edges[0].To.Prov; p == nil || p.Owner != a.router {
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
	n := g.Root.Edges[0].To
	if n.Prov == nil || !n.Prov.Override || len(n.Edges) != 1 || n.Edges[0].To.Typ != pvTypeOf[*grC]() {
		t.Fatalf("node = %+v", n)
	}
	ClearOverride[*grA](a)
	g = grGraphs(t, a)["GET /x"]
	if n := g.Root.Edges[0].To; n.Prov.Override || n.Edges[0].To.Typ != pvTypeOf[*grB]() {
		t.Fatalf("after ClearOverride: %+v", n)
	}
}

func TestGraphOfAValueProvider(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideValue(a, &grA{N: 1})
	Get(a, "/x", grH[grInA], Name("x"))
	n := grGraphs(t, a)["GET /x"].Root.Edges[0].To
	if n.Kind != depgraph.NodeValue || n.Dep != nil || len(n.Edges) != 0 || n.Cleanup {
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
		if n.Scope != tc.scope || n.Computed != tc.computed || n.Cleanup != tc.cleanup {
			t.Errorf("%v: scope %q computed %q cleanup %v, want %q %q %v", tc.typ, n.Scope, n.Computed, n.Cleanup, tc.scope, tc.computed, tc.cleanup)
		}
	}
	if g.Root.Computed != di.ScopeFunction {
		t.Errorf("the handler is function scoped (FastAPI: get_dependant(scope=\"function\")), got %q", g.Root.Computed)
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
	e := g.Root.Edges
	if len(g.Nodes) != 2 || e[0].To == e[1].To || e[0].To != e[2].To {
		t.Fatalf("nodes = %v", grTypes(g))
	}
}

func TestOverrideInheritsTheScopeOfTheProvider(t *testing.T) {
	t.Parallel()
	a := New()
	grProv[*grA, struct{}](a, di.ProvideScope(di.ScopeLifespan))
	Override(a, func(context.Context, struct{}) (*grA, error) { return &grA{}, nil })
	Get(a, "/x", grH[grInA], Name("x"))
	n := grGraphs(t, a)["GET /x"].Root.Edges[0].To
	if n.Scope != di.ScopeLifespan {
		t.Fatalf("scope = %q", n.Scope)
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
		e := g.Root.Edges
		if len(g.Nodes) != 3 {
			t.Fatalf("nodes = %v, want 3 (me, admin, admin+me)", grTypes(g))
		}
		if e[0].To != e[2].To || e[0].To == e[1].To || e[3].To != e[4].To {
			t.Fatalf("edges do not follow the scope sets")
		}
		if !slices.Equal(e[0].To.Scopes, []string{"me"}) || !slices.Equal(e[3].To.Scopes, []string{"admin", "me"}) {
			t.Fatalf("scopes = %v, %v", e[0].To.Scopes, e[3].To.Scopes)
		}
		if !e[0].To.UsesScopes {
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
		if len(g.Nodes) != 1 || g.Nodes[0].UsesScopes || len(g.Nodes[0].Scopes) != 0 {
			t.Fatalf("nodes = %+v", g.Nodes)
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
		for _, n := range g.Nodes {
			if n.Typ == pvTypeOf[grTok]() {
				tokens++
				scopes = append(scopes, n.Scopes)
				if n.Kind != depgraph.NodeSecurity || !n.UsesScopes {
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
		if n := grNodeOf(t, g, pvTypeOf[*grScoped]()); !slices.Equal(n.Scopes, []string{"a", "b", "c"}) {
			t.Fatalf("scopes = %v", n.Scopes)
		}
	})
	t.Run("the scopes of Dependencies", func(t *testing.T) {
		t.Parallel()
		a := New()
		grProv[*grScoped, grScopedIn](a)
		Get(a, "/x", grH[struct{}], Name("x"), Dependencies(di.Security[*grScoped]("one", "two")))
		g := grGraphs(t, a)["GET /x"]
		if n := g.Root.Edges[0].To; !slices.Equal(n.Scopes, []string{"one", "two"}) || !slices.Equal(g.Root.Edges[0].Scopes, []string{"one", "two"}) {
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
		if len(g.Nodes) != 4 { // two scoped, two users
			t.Fatalf("nodes = %v", grTypes(g))
		}
	})
}

type pvSchemeT struct{ name string }

func (s pvSchemeT) Authenticate(context.Context, HTTPConnection) (grTok, error) { return "t", nil }
func (s pvSchemeT) SecuritySchemeName() string                                  { return s.name }
func (s pvSchemeT) OpenAPISecurityScheme() SecuritySchemeObject {
	return &openapi.HTTPBase{Scheme: "bearer"}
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
			if g.EmbedBody != tc.embed || g.Media != tc.media {
				t.Fatalf("embed = %v media = %v, want %v %v", g.EmbedBody, g.Media, tc.embed, tc.media)
			}
			if o := g.BindOptions(); o.EmbedBody != tc.embed || o.LenientContentType {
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
	if !gs["GET /lenient"].Lenient || !gs["GET /lenient"].BindOptions().LenientContentType {
		t.Error("the router's StrictContentType(false) must make the route lenient")
	}
	if gs["GET /strict"].Lenient {
		t.Error("the default is strict")
	}
}

func TestGraphParallelDependenciesOption(t *testing.T) {
	t.Parallel()
	a := New(ParallelDependencies(true))
	Get(a, "/x", grH[struct{}], Name("x"))
	if g := grGraphs(t, a)["GET /x"]; !g.Parallel {
		t.Error("ParallelDependencies(true) must reach the graph")
	}
	b := New()
	Get(b, "/x", grH[struct{}], Name("x"))
	if g := grGraphs(t, b)["GET /x"]; g.Parallel {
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
	if len(g.Params.Path) != 1 {
		t.Fatalf("path params = %d", len(g.Params.Path))
	}
	// Two providers share the input type but are two dependants of the route;
	// both are listed (FastAPI lists the parameters of each dependant).
	if len(g.Params.Query) != 2 || len(g.Params.Header) != 2 {
		t.Fatalf("query = %d header = %d", len(g.Params.Query), len(g.Params.Header))
	}
	var seen []string
	g.Walk(func(n *depgraph.Node) { seen = append(seen, n.Kind.String()) })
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
		if g, probs := depgraph.CompileGraph(a.depRoute(rr)); g != nil || probs != nil {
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
	g1, _ := depgraph.CompileGraph(a.depRoute(rrs[0]))
	g2, _ := depgraph.CompileGraph(a.depRoute(rrs[0]))
	if !slices.Equal(grTypes(g1), grTypes(g2)) || len(g1.Root.Edges) != len(g2.Root.Edges) {
		t.Fatalf("%v vs %v", grTypes(g1), grTypes(g2))
	}
	if g1.Root == g2.Root {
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
	n1, n2 := gs["GET /app"].Root.Edges[0].To, gs["GET /router"].Root.Edges[0].To
	if n1.Prov == nil || n2.Prov == nil || n1.Prov == n2.Prov {
		t.Fatalf("providers: %v %v", n1.Prov, n2.Prov)
	}
	if n1.Key == n2.Key {
		t.Fatalf("two providers of one type must have two keys: %+v", n1.Key)
	}
	// The same provider in two routes has the same key.
	Get(a, "/app2", grH[grInA], Name("app2"))
	gs = grGraphs(t, a)
	if gs["GET /app2"].Root.Edges[0].To.Key != n1.Key {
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
	if g.Root.CacheSlot != -1 {
		t.Errorf("root slot = %d", g.Root.CacheSlot)
	}
	if g.CacheSlots != 2 {
		t.Fatalf("cacheSlots = %d, want 2 (A and B)", g.CacheSlots)
	}
	e := g.Root.Edges
	if e[0].To.CacheSlot != e[2].To.CacheSlot || e[0].To.CacheSlot != e[3].To.CacheSlot || e[0].To.CacheSlot == e[1].To.CacheSlot {
		t.Fatalf("slots: %d %d %d %d", e[0].To.CacheSlot, e[1].To.CacheSlot, e[2].To.CacheSlot, e[3].To.CacheSlot)
	}
	if e[0].To == e[2].To || e[0].To != e[3].To {
		t.Fatal("nocache must be a node of its own, the cached uses one node")
	}
	for _, n := range g.Nodes {
		if n.CacheSlot < 0 || n.CacheSlot >= g.CacheSlots {
			t.Errorf("slot %d out of range", n.CacheSlot)
		}
	}
}
