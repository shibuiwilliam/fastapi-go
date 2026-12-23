package core

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// Random dependency graphs: whatever the shape (cycles, missing providers, mixed
// scopes), compiling must terminate without a panic, report a cycle exactly when
// one is reachable from a route, report a missing provider exactly when one is
// reachable, and produce a well-formed graph when it reports nothing.

type (
	fzK0 int
	fzK1 int
	fzK2 int
	fzK3 int
	fzK4 int
	fzK5 int
	fzK6 int
	fzK7 int
)

// fzDeps are the Dependencies entries for fzKeys.
var fzDeps = []di.Dependency{
	di.Dep[fzK0](), di.Dep[fzK1](), di.Dep[fzK2](), di.Dep[fzK3](),
	di.Dep[fzK4](), di.Dep[fzK5](), di.Dep[fzK6](), di.Dep[fzK7](),
}

var fzKeys = []reflect.Type{
	reflect.TypeFor[fzK0](), reflect.TypeFor[fzK1](), reflect.TypeFor[fzK2](), reflect.TypeFor[fzK3](),
	reflect.TypeFor[fzK4](), reflect.TypeFor[fzK5](), reflect.TypeFor[fzK6](), reflect.TypeFor[fzK7](),
}

// fzModel is the random definition: for each key, whether it is provided and
// which keys its input depends on.
type fzModel struct {
	provided [8]bool
	deps     [8][]int
	// fields are the uses behind deps: the scope and nocache of each field.
	fields    [8][]fzField
	provScope [8]di.Scope
	cleanup   [8]bool
	roots     [][]int
}

type fzField struct {
	to      int
	scope   di.Scope
	nocache bool
}

// fzBuild registers a random model in a new App and returns it with the model.
func fzBuild(seed uint64, tags bool) (*App, *fzModel) {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	m := &fzModel{}
	a := New()
	scopes := []string{"", "function", "request", "lifespan"}
	for i := range fzKeys {
		if rng.IntN(5) == 0 && seed%4 < 2 {
			continue // not provided (half of the seeds provide every key)
		}
		m.provided[i] = true
		n := rng.IntN(4)
		if seed%2 == 0 && i == len(fzKeys)-1 {
			n = 0 // an acyclic model: a key depends on later keys only
		}
		var fields []reflect.StructField
		for j := 0; j < n; j++ {
			to := rng.IntN(len(fzKeys))
			if seed%2 == 0 {
				to = i + 1 + rng.IntN(len(fzKeys)-i-1)
			}
			m.deps[i] = append(m.deps[i], to)
			tag := `depends:""`
			fld := fzField{to: to}
			if tags {
				switch rng.IntN(6) {
				case 0:
					tag = `depends:"nocache"`
					fld.nocache = true
				case 1:
					fld.scope = di.Scope(scopes[1+rng.IntN(3)])
					tag = fmt.Sprintf(`depends:"scope=%s"`, fld.scope)
				case 2:
					tag = fmt.Sprintf(`security:"s%d"`, rng.IntN(3))
				}
			}
			m.fields[i] = append(m.fields[i], fld)
			fields = append(fields, reflect.StructField{
				Name: fmt.Sprintf("F%d", j), Type: fzKeys[to], Tag: reflect.StructTag(tag),
			})
		}
		in := reflect.StructOf(fields)
		d, err := params.DependantOf(in)
		if err != nil {
			panic(err)
		}
		p := &depgraph.Provider{Key: fzKeys[i], Kind: depgraph.ProvFunc, Name: "fz", In: in, Dep: d, Cleanup: rng.IntN(3) == 0}
		if tags {
			p.Cfg.Scope = di.Scope(scopes[rng.IntN(len(scopes))])
		}
		m.cleanup[i], m.provScope[i] = p.Cleanup, p.Cfg.Scope
		addProvider(a, p)
	}
	for r := 0; r < 1+rng.IntN(3); r++ {
		var deps []di.Dependency
		var root []int
		for j := 0; j < 1+rng.IntN(3); j++ {
			k := rng.IntN(len(fzKeys))
			root = append(root, k)
			deps = append(deps, fzDeps[k])
		}
		m.roots = append(m.roots, root)
		Get(a, fmt.Sprintf("/r%d", r), grH[struct{}], Name(fmt.Sprintf("r%d", r)), Dependencies(deps...))
	}
	return a, m
}

// reach returns whether a cycle and whether an unprovided key is reachable from
// the roots, by an independent depth-first search.
func (m *fzModel) reach() (cycle, missing bool) {
	const (
		white = iota
		grey
		black
	)
	color := make([]int, len(fzKeys))
	var dfs func(k int)
	dfs = func(k int) {
		if !m.provided[k] {
			missing = true
			return
		}
		switch color[k] {
		case grey:
			cycle = true
			return
		case black:
			return
		}
		color[k] = grey
		for _, to := range m.deps[k] {
			dfs(to)
		}
		color[k] = black
	}
	for _, root := range m.roots {
		for _, k := range root {
			dfs(k)
		}
	}
	return cycle, missing
}

// scopeModel is the independent oracle of the scope rules and of the node keys:
// it walks every path from the roots (the graph must have no cycle and no missing
// provider) and returns whether a rule is broken and the set of (type, computed
// scope) pairs that the graph must have as nodes.
func (m *fzModel) scopeModel() (broken bool, pairs map[[2]string]bool) {
	pairs = map[[2]string]bool{}
	var visit func(k int, use di.Scope)
	visit = func(k int, use di.Scope) {
		explicit := use
		if explicit == "" {
			explicit = m.provScope[k]
		}
		computed := explicit
		if computed == "" && m.cleanup[k] {
			computed = di.ScopeRequest
		}
		pairs[[2]string{fzKeys[k].String(), string(computed)}] = true
		for _, f := range m.fields[k] {
			child := f.scope
			if child == "" {
				child = m.provScope[f.to]
			}
			if explicit == di.ScopeLifespan && child != di.ScopeLifespan {
				broken = true
			}
			if m.cleanup[k] && computed == di.ScopeRequest && child == di.ScopeFunction {
				broken = true
			}
			if child == di.ScopeLifespan && f.nocache {
				broken = true
			}
			visit(f.to, f.scope)
		}
	}
	for _, root := range m.roots {
		for _, k := range root {
			visit(k, "")
		}
	}
	return broken, pairs
}

func fzCheck(t *testing.T, seed uint64, tags bool) {
	t.Helper()
	a, m := fzBuild(seed, tags)
	err := a.Build()
	var errs []string
	if err != nil {
		be, ok := err.(*exceptions.BuildError)
		if !ok {
			t.Fatalf("seed %d: %T", seed, err)
		}
		for _, e := range be.Errs {
			errs = append(errs, e.Error())
		}
	}
	cycle, missing := m.reach()
	if got := pvCount(errs, "dependency cycle") > 0; got != cycle {
		t.Fatalf("seed %d: cycle reported = %v, reachable = %v\n%q", seed, got, cycle, errs)
	}
	if got := pvCount(errs, "no provider for type") > 0; got != missing {
		t.Fatalf("seed %d: missing reported = %v, reachable = %v\n%q", seed, got, missing, errs)
	}
	if !cycle && !missing {
		broken, pairs := m.scopeModel()
		got := pvCount(errs, "lifespan dependency")+pvCount(errs, "has a scope of")+pvCount(errs, "cannot disable the cache") > 0
		if got != broken {
			t.Fatalf("seed %d: scope error reported = %v, expected %v\n%q", seed, got, broken, errs)
		}
		if !broken {
			rrs, _, _ := a.resolveAll()
			have := map[[2]string]bool{}
			for _, rr := range rrs {
				g, _ := depgraph.CompileGraph(a.depRoute(rr))
				if g == nil {
					t.Fatalf("seed %d: no graph", seed)
				}
				for _, n := range g.Nodes {
					have[[2]string{n.Typ.String(), string(n.Computed)}] = true
				}
			}
			if !reflect.DeepEqual(have, pairs) {
				t.Fatalf("seed %d: node (type, scope) pairs = %v, want %v", seed, have, pairs)
			}
		}
	}
	if err != nil {
		return
	}
	rrs, _, _ := a.resolveAll()
	for _, rr := range rrs {
		g, probs := depgraph.CompileGraph(a.depRoute(rr))
		if len(probs) > 0 || g == nil {
			t.Fatalf("seed %d: Build passed but compile found %v", seed, probs)
		}
		fzWellFormed(t, seed, g)
	}
}

// fzWellFormed checks the invariants the solver relies on.
func fzWellFormed(t *testing.T, seed uint64, g *depgraph.Graph) {
	t.Helper()
	pos := map[*depgraph.Node]int{}
	keys := map[depgraph.NodeKey]int{}
	for i, n := range g.Nodes {
		if n.Index != i {
			t.Fatalf("seed %d: node %d has index %d", seed, i, n.Index)
		}
		pos[n] = i
		if n.UseCache {
			keys[n.Key]++
			if keys[n.Key] > 1 {
				t.Fatalf("seed %d: two cached nodes with the key %+v", seed, n.Key)
			}
		}
	}
	for i, n := range g.Nodes {
		for _, e := range n.Edges {
			j, ok := pos[e.To]
			if !ok || j >= i {
				t.Fatalf("seed %d: node %d (%v) depends on node %d, which does not come before it", seed, i, n.Typ, j)
			}
		}
	}
	for _, e := range g.Root.Edges {
		if _, ok := pos[e.To]; !ok {
			t.Fatalf("seed %d: a root edge ends outside the graph", seed)
		}
	}
	// Reachability: every node is used.
	used := map[*depgraph.Node]bool{}
	g.Walk(func(n *depgraph.Node) { used[n] = true })
	for _, n := range g.Nodes {
		if !used[n] {
			t.Fatalf("seed %d: node %v is not reachable", seed, n.Typ)
		}
	}
}

func TestRandomGraphs(t *testing.T) {
	t.Parallel()
	for seed := uint64(1); seed <= 400; seed++ {
		fzCheck(t, seed, false)
		fzCheck(t, seed, true)
	}
}

func FuzzGraphCompile(f *testing.F) {
	for _, s := range []uint64{0, 1, 2, 7, 42, 1 << 40} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		fzCheck(t, seed, false)
		fzCheck(t, seed, true)
	})
}

func TestRandomGraphsAreDeterministic(t *testing.T) {
	t.Parallel()
	for seed := uint64(1); seed <= 50; seed++ {
		var first []string
		for range 3 {
			a, _ := fzBuild(seed, true)
			var errs []string
			if be, ok := a.Build().(*exceptions.BuildError); ok {
				for _, e := range be.Errs {
					errs = append(errs, e.Error())
				}
			}
			if first == nil {
				first = errs
			} else if !slices.Equal(first, errs) || strings.Join(first, "") != strings.Join(errs, "") {
				t.Fatalf("seed %d: errors differ between builds:\n%q\n%q", seed, first, errs)
			}
		}
	}
}
