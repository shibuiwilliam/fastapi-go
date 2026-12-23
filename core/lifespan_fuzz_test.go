package core

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// FuzzLifespanChain builds a random graph of routers with lifespans that fail at
// startup or shutdown (a router can be included by two parents: a DAG, so its
// lifespan runs twice), and checks the invariants of the chain against a model:
// the startup order is the depth-first pre-order, the lifespans that started are
// shut down exactly once each in reverse order whether the startup succeeded or
// failed, every failing shutdown is reported, no state is left behind and the app
// can be started again.
func FuzzLifespanChain(f *testing.F) {
	f.Add([]byte{3, 0, 1, 2, 0})
	f.Add([]byte{5, 0x10, 0x21, 0x02, 0x33, 0x04})
	f.Add([]byte{0x20, 0x28, 0x60, 0x61, 0x62, 0x20, 0x40})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 26 {
			data = data[:26]
		}
		type spec struct {
			id        int
			failStart bool
			failStop  bool
		}
		name := func(id int) string { return string(rune('a' + id)) }
		var events []string
		startErr := errors.New("start")
		stopErrs := map[int]error{}
		mkLS := func(sp spec) LifespanFunc {
			stopErrs[sp.id] = errors.New("stop " + name(sp.id))
			return func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
				events = append(events, "+"+name(sp.id))
				if sp.failStart {
					return datastructures.State{"x": sp.id}, nil, startErr
				}
				return datastructures.State{"x": sp.id}, func(context.Context) error {
					events = append(events, "-"+name(sp.id))
					if sp.failStop {
						return stopErrs[sp.id]
					}
					return nil
				}, nil
			}
		}
		app := New()
		routers := []*APIRouter{app.apiRouter()}
		children := map[int][]int{} // node index -> included nodes, in order; node 0 is the app
		specs := make([]spec, len(data)+1)
		for i, b := range data {
			sp := spec{id: i, failStart: b&0x80 != 0 && b&0x07 == 0, failStop: b&0x40 != 0}
			pi := int(b>>3) % len(routers)
			r := NewRouter(Lifespan(mkLS(sp)))
			routers[pi].IncludeRouter(r)
			children[pi] = append(children[pi], i+1)
			specs[i+1] = sp
			routers = append(routers, r)
			// A second parent for an earlier router (index below r's own, so the graph
			// stays acyclic): the router, and what it includes, run twice.
			if b&0x20 != 0 && i > 0 {
				x := 1 + int(b)%i // an existing router, not the new one
				if p := int(b>>1) % x; p < x {
					routers[p].IncludeRouter(routers[x])
					children[p] = append(children[p], x)
				}
			}
		}
		// Model: the startup order is the pre-order of the include graph, cut after the
		// first lifespan that fails.
		var wantStarts []string
		failed := false
		var visit func(n int)
		visit = func(n int) {
			for _, c := range children[n] {
				if failed {
					return
				}
				wantStarts = append(wantStarts, name(specs[c].id))
				if specs[c].failStart {
					failed = true
					return
				}
				visit(c)
			}
		}
		visit(0)
		ctx := context.Background()
		for round := range 2 {
			events = nil
			err := app.Startup(ctx)
			var starts, stops []string
			for _, e := range events {
				if e[0] == '+' {
					starts = append(starts, e[1:])
				}
			}
			if !slices.Equal(starts, wantStarts) {
				t.Fatalf("round %d: starts %v, want %v", round, starts, wantStarts)
			}
			okStarts := slices.Clone(starts)
			if err != nil {
				okStarts = okStarts[:len(okStarts)-1] // the last start is the one that failed
				if !errors.Is(err, startErr) {
					t.Fatalf("round %d: Startup() = %v, want the start error", round, err)
				}
			}
			serr := app.Shutdown(ctx)
			if err != nil && serr != nil {
				t.Fatalf("round %d: Shutdown after a failed Startup = %v", round, serr)
			}
			// The unwinding of a failed startup reports its failing stops in Startup's error,
			// a normal shutdown in Shutdown's.
			report := serr
			if err != nil {
				report = err
			}
			for _, e := range events {
				if e[0] == '-' {
					stops = append(stops, e[1:])
				}
			}
			// Every start that succeeded has exactly one matching stop, in reverse order.
			want := slices.Clone(okStarts)
			slices.Reverse(want)
			if !slices.Equal(stops, want) {
				t.Fatalf("round %d: starts %v stops %v (err %v)", round, starts, stops, err)
			}
			// A failing stop is reported, a clean one is not.
			reported := map[int]bool{}
			for _, n := range okStarts {
				id := int(n[0] - 'a')
				if specs[id+1].failStop {
					reported[id] = true
				}
			}
			for id, e := range stopErrs {
				if errors.Is(report, e) != reported[id] {
					t.Fatalf("round %d: stop error of %s reported = %v, want %v (%v)", round, name(id), errors.Is(report, e), reported[id], report)
				}
			}
			if app.lifespan.state() != nil || app.lifespan.running {
				t.Fatalf("round %d: lifespan still running", round)
			}
		}
	})
}
