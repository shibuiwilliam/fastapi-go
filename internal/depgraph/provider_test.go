package depgraph

import (
	"context"
	htemplate "html/template"
	"reflect"
	"strings"
	"testing"
	ttemplate "text/template"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// These tests need no App: a provider is built with NewFuncProvider /
// NewValueProvider, the registries are ProviderSets and the route is a Route.
// The App-level behaviour (Provide on a router, Build errors, Override) is
// tested in package core.

type (
	pvDB   struct{ name string }
	pvConf struct{ v string }
	pvPage struct {
		Skip int `query:"skip" default:"0"`
	}
	pvAuth struct {
		DB *pvDB `depends:""`
	}
	pvOut struct{ OK bool }
)

func pvMakeDB(context.Context, struct{}) (*pvDB, error)    { return &pvDB{name: "made"}, nil }
func pvMakeConf(context.Context, struct{}) (pvConf, error) { return pvConf{"c"}, nil }
func pvMakeAuth(context.Context, pvAuth) (*pvAuth, error)  { return nil, nil }
func pvTypeOf[T any]() reflect.Type                        { return reflect.TypeFor[T]() }
func pvFuncProvider[In, T any](fn func(context.Context, In) (T, error), opts ...di.ProvideOption) *Provider {
	return NewFuncProvider(fn, false, func(ctx context.Context, in In) (T, di.Cleanup, error) {
		v, err := fn(ctx, in)
		return v, nil, err
	}, opts)
}

// set returns a registry holding ps.
func pvSet(ps ...*Provider) *ProviderSet {
	s := &ProviderSet{}
	for _, p := range ps {
		s.Add(p)
	}
	return s
}

func BenchmarkProviderLookup(b *testing.B) {
	r1, r2, app := &ProviderSet{}, pvSet(pvFuncProvider(pvMakeConf)), pvSet(pvFuncProvider(pvMakeDB), NewValueProvider(pvOut{}))
	chain := ProviderChain{r1, r2, app}
	t := pvTypeOf[*pvDB]()
	b.ReportAllocs()
	for b.Loop() {
		if chain.Lookup(t) == nil {
			b.Fatal("not found")
		}
	}
}

func BenchmarkResolveTypeProvider(b *testing.B) {
	app := pvSet(pvFuncProvider(pvMakeDB), pvFuncProvider(pvMakeConf))
	chain := ProviderChain{&ProviderSet{}, app}
	var ov OverrideStore
	t := pvTypeOf[*pvDB]()
	b.ReportAllocs()
	for b.Loop() {
		if ResolveType(&ov, chain, t).Kind != ResProvider {
			b.Fatal("not found")
		}
	}
}

func BenchmarkResolveTypeStruct(b *testing.B) {
	chain := ProviderChain{&ProviderSet{}}
	var ov OverrideStore
	t := pvTypeOf[pvPage]()
	b.ReportAllocs()
	for b.Loop() {
		if ResolveType(&ov, chain, t).Kind != ResStruct {
			b.Fatal("not found")
		}
	}
}

// TestLookupDoesNotAllocate pins the 0 allocs/op of the lookup table.
func TestLookupDoesNotAllocate(t *testing.T) {
	var ov OverrideStore
	chain := ProviderChain{&ProviderSet{}, pvSet(pvFuncProvider(pvMakeDB))}
	typ := pvTypeOf[*pvDB]()
	if n := testing.AllocsPerRun(100, func() {
		if chain.Lookup(typ) == nil {
			t.Fatal("not found")
		}
	}); n != 0 {
		t.Errorf("lookup allocates %v times per run", n)
	}
	if n := testing.AllocsPerRun(100, func() {
		if ResolveType(&ov, chain, typ).Kind != ResProvider {
			t.Fatal("not found")
		}
	}); n != 0 {
		t.Errorf("ResolveType (provider) allocates %v times per run", n)
	}
}

func TestHintsAreCappedAndSeeOuterRouters(t *testing.T) {
	t.Parallel()
	app := pvSet(NewValueProvider(&pvDB{}))
	// A hint sees the registries of the outer routers, not only the innermost.
	got := nearTypes(ProviderChain{&ProviderSet{}, app}, reflect.TypeFor[pvDB]())
	if len(got) != 1 {
		t.Fatalf("hints = %v", got)
	}
	// A hint is capped at maxHints, however many look alike.
	type (
		n1 string
		n2 string
		n3 string
		n4 string
		n5 string
	)
	b := pvSet(NewValueProvider(n1("")), NewValueProvider(n2("")), NewValueProvider(n3("")), NewValueProvider(n4("")))
	if got := nearTypes(ProviderChain{b}, reflect.TypeFor[n5]()); len(got) != maxHints {
		t.Fatalf("hints = %v, want %d", got, maxHints)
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

// ---- tests of the new boundary (no App) -----------------------------------------

type pvHandlerIn struct {
	Auth *pvAuth `depends:""`
}

func TestCompileGraphOfAHandWrittenRoute(t *testing.T) {
	t.Parallel()
	// The route as core packs it: input type and analysis, the chain of
	// registries, no overrides.
	dep, err := paramsDependantOf[pvHandlerIn]()
	if err != nil {
		t.Fatal(err)
	}
	chain := ProviderChain{pvSet(pvFuncProvider(pvMakeDB), pvFuncProvider(pvMakeAuth))}
	r := &Route{Label: "GET /me", InType: reflect.TypeFor[pvHandlerIn](), Dependant: dep, Chain: chain}
	g, probs := CompileGraph(r)
	if len(probs) > 0 || g == nil {
		t.Fatalf("graph = %v, problems = %v", g, probs)
	}
	if len(g.Nodes) != 2 || g.Root.Edges[0].To.Typ != pvTypeOf[*pvAuth]() {
		t.Fatalf("nodes = %d, root edge = %v", len(g.Nodes), g.Root.Edges[0].To.Typ)
	}
	if g.Nodes[0].Typ != pvTypeOf[*pvDB]() || g.Nodes[0].Prov == nil || g.Nodes[0].Prov.Key != pvTypeOf[*pvDB]() {
		t.Errorf("the dependency must come before its dependant: %v", g.Nodes[0].Typ)
	}

	// An override replaces the provider, as the override store of the App does.
	var ov OverrideStore
	ovp := pvFuncProvider(pvMakeDB)
	if err := ovp.AsOverride(); err != nil {
		t.Fatal(err)
	}
	ov.Set(ovp.Key, ovp)
	r.Overrides = &ov
	g2, probs := CompileGraph(r)
	if len(probs) > 0 || !g2.Nodes[0].Override {
		t.Fatalf("override not used: %v %v", g2, probs)
	}

	// Raw routes and routes without an analysable input have no graph at all.
	if g, probs := CompileGraph(&Route{Raw: true}); g != nil || probs != nil {
		t.Errorf("raw route: %v %v", g, probs)
	}
	if g, probs := CompileGraph(&Route{InType: reflect.TypeFor[pvHandlerIn]()}); g != nil || probs != nil {
		t.Errorf("route whose input failed analysis: %v %v", g, probs)
	}
}

func TestCheckReportsMissingProvidersOncePerType(t *testing.T) {
	t.Parallel()
	dep, err := paramsDependantOf[pvHandlerIn]()
	if err != nil {
		t.Fatal(err)
	}
	empty := &ProviderSet{}
	var routes []*Route
	for _, label := range []string{"GET /a", "GET /b"} {
		routes = append(routes, &Route{Label: label, InType: reflect.TypeFor[pvHandlerIn](), Dependant: dep, Chain: ProviderChain{empty}})
	}
	graphs, errs := Check([]*ProviderSet{empty}, routes)
	if len(graphs) != 2 || graphs[0] != nil {
		t.Errorf("graphs = %v", graphs)
	}
	if len(errs) != 1 {
		t.Fatalf("errors = %v, want one for the two routes", errs)
	}
	// Types of this module print as fastapi.X (reflectx.TypeString).
	for _, want := range []string{"no provider for type *fastapi.pvDB", "GET /a (pvAuth.DB", "GET /b (pvAuth.DB"} {
		if !strings.Contains(errs[0].Error(), want) {
			t.Errorf("%q missing from %v", want, errs[0])
		}
	}
}

func TestSecurityProviderOfANilScheme(t *testing.T) {
	t.Parallel()
	type scheme struct{}
	var typed *scheme
	p := NewSecurityProvider(pvTypeOf[pvConf](), SecurityScheme{
		Value:    typed,
		Describe: func() (string, openapi.SecurityScheme) { panic("must not be called for a nil scheme") },
	}, nil)
	if len(p.Errs) != 1 || !strings.Contains(p.Errs[0].Error(), "the security scheme is a nil") {
		t.Fatalf("errs = %v", p.Errs)
	}
}

func TestAsOverrideRefusesAProviderWithErrors(t *testing.T) {
	t.Parallel()
	bad := pvFuncProvider(func(context.Context, int) (*pvDB, error) { return nil, nil })
	if err := bad.AsOverride(); err == nil || bad.Override {
		t.Fatalf("err = %v, override = %v", err, bad.Override)
	}
	ok := pvFuncProvider(pvMakeDB)
	if err := ok.AsOverride(); err != nil || !ok.Override || ok.Where != "the overrides" {
		t.Fatalf("err = %v, %+v", err, ok)
	}
}

func TestOverrideStoreGenerationCountsEveryChange(t *testing.T) {
	t.Parallel()
	var s OverrideStore
	typ := pvTypeOf[*pvDB]()
	gens := []uint64{s.Generation()}
	s.Set(typ, 1)
	gens = append(gens, s.Generation())
	s.Delete(typ)
	gens = append(gens, s.Generation())
	s.Clear()
	gens = append(gens, s.Generation())
	for i := 1; i < len(gens); i++ {
		if gens[i] <= gens[i-1] {
			t.Fatalf("generations %v must strictly increase", gens)
		}
	}
	if _, ok := s.Get(typ); ok || s.Len() != 0 {
		t.Errorf("override left: %d", s.Len())
	}
}
