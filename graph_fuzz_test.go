package fastapi

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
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

var fzKeys = []reflect.Type{
	reflect.TypeFor[fzK0](), reflect.TypeFor[fzK1](), reflect.TypeFor[fzK2](), reflect.TypeFor[fzK3](),
	reflect.TypeFor[fzK4](), reflect.TypeFor[fzK5](), reflect.TypeFor[fzK6](), reflect.TypeFor[fzK7](),
}

// fzModel is the random definition: for each key, whether it is provided and
// which keys its input depends on.
type fzModel struct {
	provided [8]bool
	deps     [8][]int
	roots    [][]int
}

// fzBuild registers a random model in a new App and returns it with the model.
func fzBuild(seed uint64, tags bool) (*App, *fzModel) {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	m := &fzModel{}
	a := New()
	scopes := []string{"", "function", "request", "lifespan"}
	for i := range fzKeys {
		if rng.IntN(5) == 0 {
			continue // not provided
		}
		m.provided[i] = true
		n := rng.IntN(4)
		var fields []reflect.StructField
		for j := 0; j < n; j++ {
			to := rng.IntN(len(fzKeys))
			m.deps[i] = append(m.deps[i], to)
			tag := `depends:""`
			if tags {
				switch rng.IntN(6) {
				case 0:
					tag = `depends:"nocache"`
				case 1:
					tag = fmt.Sprintf(`depends:"scope=%s"`, scopes[1+rng.IntN(3)])
				case 2:
					tag = fmt.Sprintf(`security:"s%d"`, rng.IntN(3))
				}
			}
			fields = append(fields, reflect.StructField{
				Name: fmt.Sprintf("F%d", j), Type: fzKeys[to], Tag: reflect.StructTag(tag),
			})
		}
		in := reflect.StructOf(fields)
		d, err := dependantOf(in)
		if err != nil {
			panic(err)
		}
		p := &provider{key: fzKeys[i], kind: provFunc, name: "fz", in: in, dep: d, cleanup: rng.IntN(3) == 0}
		if tags {
			p.cfg.scope = Scope(scopes[rng.IntN(len(scopes))])
		}
		addProvider(a, p)
	}
	for r := 0; r < 1+rng.IntN(3); r++ {
		var deps []Dependency
		var root []int
		for j := 0; j < 1+rng.IntN(3); j++ {
			k := rng.IntN(len(fzKeys))
			root = append(root, k)
			deps = append(deps, Dependency{typ: fzKeys[k]})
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

func fzCheck(t *testing.T, seed uint64, tags bool) {
	t.Helper()
	a, m := fzBuild(seed, tags)
	err := a.Build()
	var errs []string
	if err != nil {
		be, ok := err.(*BuildError)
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
	if err != nil {
		return
	}
	rrs, _, _ := a.resolveAll()
	for _, rr := range rrs {
		g, probs := a.compileGraph(rr)
		if len(probs) > 0 || g == nil {
			t.Fatalf("seed %d: Build passed but compile found %v", seed, probs)
		}
		fzWellFormed(t, seed, g)
	}
}

// fzWellFormed checks the invariants the solver relies on.
func fzWellFormed(t *testing.T, seed uint64, g *depGraph) {
	t.Helper()
	pos := map[*depNode]int{}
	keys := map[nodeKey]int{}
	for i, n := range g.nodes {
		if n.index != i {
			t.Fatalf("seed %d: node %d has index %d", seed, i, n.index)
		}
		pos[n] = i
		if n.useCache {
			keys[n.key]++
			if keys[n.key] > 1 {
				t.Fatalf("seed %d: two cached nodes with the key %+v", seed, n.key)
			}
		}
	}
	for i, n := range g.nodes {
		for _, e := range n.edges {
			j, ok := pos[e.to]
			if !ok || j >= i {
				t.Fatalf("seed %d: node %d (%v) depends on node %d, which does not come before it", seed, i, n.typ, j)
			}
		}
	}
	for _, e := range g.root.edges {
		if _, ok := pos[e.to]; !ok {
			t.Fatalf("seed %d: a root edge ends outside the graph", seed)
		}
	}
	// Reachability: every node is used.
	used := map[*depNode]bool{}
	g.walk(func(n *depNode) { used[n] = true })
	for _, n := range g.nodes {
		if !used[n] {
			t.Fatalf("seed %d: node %v is not reachable", seed, n.typ)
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
			if be, ok := a.Build().(*BuildError); ok {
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
