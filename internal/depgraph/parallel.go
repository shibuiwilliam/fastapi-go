package depgraph

import (
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// Parallel resolution of sibling dependencies (docs/design/api.md §5.2.6, P3-09).
//
// FastAPI resolves the dependencies of a dependant one after the other, in
// declaration order. This package decides, once per graph, which of the edges of a
// node the solver may resolve concurrently; the solver only follows the plan
// (Node.Runs). The default is the sequential order: a graph has no Runs unless the
// route opted in with ParallelDependencies, or a provider with Concurrent.
//
// A Run is a range of consecutive edges of one node: Edges[Lo:Hi]. Within it the
// solver starts one branch per edge, waits for all of them, and merges what they
// produced in edge order, so the errors, the cleanups and the values are the ones the
// sequential order would have given. For that to hold an edge may join a run only if
// its subtree has nothing whose result depends on when it runs relative to its
// siblings. Those edges are Serial: they keep their place in the sequence and end the
// run that is before them.
//
//   - A subtree whose node reads or writes the per-request *Response or
//     *BackgroundTasks. The headers and the tasks they add are ordered; two writers
//     running at once would race and the last write would depend on who finished
//     last.
//   - A subtree with a nocache use. The first use that finds the cache cell of a key
//     empty fills it (FastAPI: "if use_cache and key not in cache"), so which value
//     the cell holds would depend on who got there first.
//   - A use of a provider that has a limit (max_concurrency) and a teardown: its unit
//     is held until the cleanup, so two such uses in one request must meet the check
//     for a request that waits for itself (§5.2.5) in a fixed order.
//
// Lifespan-scoped dependencies and fixed values do nothing at request time; they can
// sit inside a run (they are resolved inline, without a goroutine) and never make
// one necessary.

// Run is a range of edges, Edges[Lo:Hi] of one node, whose targets the solver may
// resolve concurrently. It always has at least two edges that do work.
type Run struct{ Lo, Hi int }

// planParallel computes Serial for every node and Runs for every node that has
// some. It is the last step of CompileGraph; the nodes are in dependencies-first
// order, so the children of a node are done before it.
func (g *Graph) planParallel() {
	plan := func(n *Node) {
		n.Serial = nodeInjectsShared(n)
		for _, e := range n.Edges {
			if e.NoCache || e.To.Serial || edgeHoldsLimit(e) {
				n.Serial = true
			}
		}
		n.Runs = g.runsOf(n)
		if len(n.Runs) > 0 {
			g.HasRuns = true
		}
	}
	for _, n := range g.Nodes {
		plan(n)
	}
	plan(g.Root)
}

// nodeInjectsShared reports whether the input struct of n has a *Response or a
// *BackgroundTasks field.
func nodeInjectsShared(n *Node) bool {
	if n.Dep == nil {
		return false
	}
	for _, in := range n.Dep.Injects {
		if in.Kind == reflectx.InjectResponse || in.Kind == reflectx.InjectBackgroundTasks {
			return true
		}
	}
	return false
}

// edgeHoldsLimit reports whether the use e takes a unit of a limit that it holds
// until the cleanup of the request.
func edgeHoldsLimit(e *Edge) bool {
	return e.To.Cleanup && (e.Sem != nil || e.To.Sem != nil)
}

// edgeParallel classifies the use e: whether it may be in a run, and whether it is
// trivial (nothing to execute at request time, so it needs no goroutine).
func (g *Graph) edgeParallel(e *Edge) (ok, trivial bool) {
	if e.NoCache {
		return false, false
	}
	to := e.To
	if to.Scope == di.ScopeLifespan || to.Kind == NodeValue {
		return true, true
	}
	if to.Serial || edgeHoldsLimit(e) {
		return false, false
	}
	return g.Parallel || to.Concurrent, false
}

// runsOf finds the runs of the edges of n: the maximal ranges of consecutive uses
// that may run concurrently and contain at least two that do real work. Trivial uses
// at the ends of a range are left out.
func (g *Graph) runsOf(n *Node) []Run {
	var runs []Run
	lo, work := -1, 0
	closeRun := func(end int) {
		if lo >= 0 && work >= 2 {
			hi := end
			for lo < hi && IsTrivial(n.Edges[lo]) {
				lo++
			}
			for hi > lo && IsTrivial(n.Edges[hi-1]) {
				hi--
			}
			runs = append(runs, Run{Lo: lo, Hi: hi})
		}
		lo, work = -1, 0
	}
	for i, e := range n.Edges {
		ok, trivial := g.edgeParallel(e)
		if !ok {
			closeRun(i)
			continue
		}
		if lo < 0 {
			lo = i
		}
		if !trivial {
			work++
		}
	}
	closeRun(len(n.Edges))
	return runs
}

// IsTrivial reports whether resolving the use e does nothing at request time (a
// lifespan-scoped dependency, whose value Startup resolved, or a fixed value): the
// solver resolves it without a goroutine.
func IsTrivial(e *Edge) bool {
	return !e.NoCache && (e.To.Scope == di.ScopeLifespan || e.To.Kind == NodeValue)
}
