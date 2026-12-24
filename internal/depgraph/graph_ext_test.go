package depgraph

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// The compile options of an extension that solves several input structs for one
// operation (docs/design/graphql.md §8.5.2): SharedSlots, RootArgs and Sequential.

type (
	exOne struct {
		DB *pvDB `depends:""`
		ID int   `query:"id"`
		Bd struct {
			N int `json:"n"`
		} `body:""`
	}
	exTwo struct {
		Conf pvConf `depends:""`
		DB   *pvDB  `depends:""`
	}
	exFan struct {
		A pvConf `depends:""`
		B *pvDB  `depends:""`
	}
)

func exRoute[T any](chain ProviderChain, slots *SlotTable, opts func(*Route)) *Route {
	dep, err := paramsDependantOf[T]()
	if err != nil {
		panic(err)
	}
	r := &Route{Label: "ext", InType: reflect.TypeFor[T](), Dependant: dep, Chain: chain, SharedSlots: slots}
	if opts != nil {
		opts(r)
	}
	return r
}

func exChain(opts ...di.ProvideOption) ProviderChain {
	return ProviderChain{pvSet(pvFuncProvider(pvMakeDB), pvFuncProvider(pvMakeConf, opts...))}
}

func compileOK(t *testing.T, r *Route) *Graph {
	t.Helper()
	g, probs := CompileGraph(r)
	if len(probs) > 0 || g == nil {
		t.Fatalf("CompileGraph: graph %v, problems %+v", g, probs)
	}
	return g
}

func slotOf(t *testing.T, g *Graph, typ reflect.Type) int {
	t.Helper()
	for _, n := range g.Nodes {
		if n.Typ == typ {
			return n.CacheSlot
		}
	}
	t.Fatalf("no node for %v", typ)
	return -1
}

func TestSharedSlotsGiveEqualKeysTheSameSlot(t *testing.T) {
	t.Parallel()
	chain := exChain()
	// Without a shared table every graph numbers its keys from 0, so the same key can
	// have different slots.
	a := compileOK(t, exRoute[exOne](chain, nil, nil))
	b := compileOK(t, exRoute[exTwo](chain, nil, nil))
	if slotOf(t, a, pvTypeOf[*pvDB]()) != 0 || slotOf(t, b, pvTypeOf[*pvDB]()) != 1 {
		// exTwo asks for the conf first, so its db is the second key
		t.Fatalf("unshared slots: %d %d", slotOf(t, a, pvTypeOf[*pvDB]()), slotOf(t, b, pvTypeOf[*pvDB]()))
	}

	tab := &SlotTable{}
	a = compileOK(t, exRoute[exOne](chain, tab, nil))
	b = compileOK(t, exRoute[exTwo](chain, tab, nil))
	if sa, sb := slotOf(t, a, pvTypeOf[*pvDB]()), slotOf(t, b, pvTypeOf[*pvDB]()); sa != sb {
		t.Fatalf("the same key has slots %d and %d in graphs that share a table", sa, sb)
	}
	if got := tab.Len(); got != 2 {
		t.Fatalf("SlotTable.Len() = %d, want 2 (db, conf)", got)
	}
	// A graph's CacheSlots is the size of the table when it was compiled, so that a
	// solver can index the cache of the last graph with it.
	if b.CacheSlots != 2 || a.CacheSlots < 1 {
		t.Fatalf("CacheSlots a=%d b=%d", a.CacheSlots, b.CacheSlots)
	}
}

func TestRootArgsLeavesTheRootsArgumentsToTheCaller(t *testing.T) {
	t.Parallel()
	chain := exChain()
	plain := compileOK(t, exRoute[exOne](chain, nil, nil))
	if len(plain.Params.Query) != 1 || plain.Media == params.BodyNone {
		t.Fatalf("a normal route reads its query parameter and its body: %+v media %v", plain.Params, plain.Media)
	}
	g := compileOK(t, exRoute[exOne](chain, nil, func(r *Route) { r.RootArgs = true }))
	if !g.RootArgs {
		t.Error("Graph.RootArgs must say that the root's arguments are the caller's")
	}
	if len(g.Params.Query)+len(g.Params.Path)+len(g.Params.Body) != 0 {
		t.Errorf("the root's arguments must not be route parameters: %+v", g.Params)
	}
	if g.Media != params.BodyNone || g.EmbedBody {
		t.Errorf("no body is read: media %v embed %v", g.Media, g.EmbedBody)
	}
	// The dependencies of the root are still compiled.
	if len(g.Root.Edges) != 1 {
		t.Fatalf("root edges = %d, want the db", len(g.Root.Edges))
	}
}

func TestSequentialPlansNoRuns(t *testing.T) {
	t.Parallel()
	chain := ProviderChain{pvSet(
		pvFuncProvider(pvMakeDB, di.Concurrent(true)),
		pvFuncProvider(pvMakeConf, di.Concurrent(true)),
	)}
	g := compileOK(t, exRoute[exFan](chain, nil, nil))
	if !g.HasRuns {
		t.Fatal("two Concurrent siblings must make a run in a normal route")
	}
	g = compileOK(t, exRoute[exFan](chain, nil, func(r *Route) { r.Sequential = true }))
	if g.HasRuns || len(g.Root.Runs) != 0 {
		t.Fatalf("a Sequential graph has no runs: %+v", g.Root.Runs)
	}
}
