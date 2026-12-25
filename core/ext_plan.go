package core

import (
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// The compiled ExtInputs of one route (a dispatch.Item has it in Ext, set by App.itemOf): what a
// session reads to solve the entries (docs/design/graphql.md §8.5.2).

// extPlan is the ExtInputs x as the route rr serves them.
type extPlan struct {
	app *App
	rr  *resolvedRoute
	x   *ExtInputs
	// graphs caches the compiled graphs of the entries for one generation of the App's
	// overrides (see graphsFor).
	graphs atomic.Pointer[extGraphs]
}

// extGraphs are the dependency graphs of the entries for one generation of the overrides.
// They share one numbering of the cache keys (depgraph.SlotTable), so one cache of
// `slots` cells serves a session whichever entries it solves.
type extGraphs struct {
	gen uint64
	// g[i] is the graph of entry i; nil, with probs[i], when the overrides of the moment
	// make it fail to compile; nil without problems for an entry that could not be
	// analysed (Build reports that).
	g     []*depgraph.Graph
	probs [][]depgraph.Problem
	// edges[i] is the number of edges of g[i]: the most values that the solver's stack
	// holds.
	edges []int
	slots int
}

// graphsFor returns the graphs of the entries for the current overrides. Like
// routePlan.graphFor it reads the generation before compiling, so that a change in between
// leaves a stale entry that is rebuilt, never trusted.
func (p *extPlan) graphsFor() *extGraphs {
	gen := p.app.overrides.Generation()
	if eg := p.graphs.Load(); eg != nil && eg.gen == gen {
		return eg
	}
	x := p.x
	x.prepare()
	n := len(x.entries)
	eg := &extGraphs{gen: gen, g: make([]*depgraph.Graph, n), probs: make([][]depgraph.Problem, n), edges: make([]int, n)}
	slots := &depgraph.SlotTable{}
	for i := range x.entries {
		if x.deps[i] == nil {
			continue
		}
		g, probs := depgraph.CompileGraph(p.app.extDepRoute(p.rr, x, i, slots))
		eg.g[i], eg.probs[i] = g, probs
		if g != nil {
			g.Walk(func(nd *depgraph.Node) { eg.edges[i] += len(nd.Edges) })
		}
	}
	eg.slots = slots.Len()
	p.graphs.Store(eg)
	return eg
}
