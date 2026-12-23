package core

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// FuzzLifespanChain builds a random tree of routers with lifespans that fail at
// startup or shutdown, and checks the invariants of the chain against a model: the
// startup order is the depth-first pre-order, the lifespans that started are shut
// down exactly once in reverse order whether the startup succeeded or failed, no
// state is left behind and the app can be started again.
func FuzzLifespanChain(f *testing.F) {
	f.Add([]byte{3, 0, 1, 2, 0})
	f.Add([]byte{5, 0x10, 0x21, 0x02, 0x33, 0x04})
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
		var events []string
		mkLS := func(sp spec) LifespanFunc {
			return func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
				events = append(events, "+"+string(rune('a'+sp.id)))
				if sp.failStart {
					return datastructures.State{"x": sp.id}, nil, errors.New("start")
				}
				return datastructures.State{"x": sp.id}, func(context.Context) error {
					events = append(events, "-"+string(rune('a'+sp.id)))
					if sp.failStop {
						return errors.New("stop")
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
			sp := spec{id: i % 26, failStart: b&0x80 != 0 && b&0x07 == 0, failStop: b&0x40 != 0}
			pi := int(b>>3) % len(routers)
			parent := routers[pi]
			children[pi] = append(children[pi], i+1)
			specs[i+1] = sp
			r := NewRouter(Lifespan(mkLS(sp)))
			parent.IncludeRouter(r)
			routers = append(routers, r)
		}
		// Model: the startup order is the pre-order of the include tree, cut after
		// the first lifespan that fails.
		var wantStarts []string
		failed := false
		var visit func(n int)
		visit = func(n int) {
			for _, c := range children[n] {
				if failed {
					return
				}
				wantStarts = append(wantStarts, string(rune('a'+specs[c].id)))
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
			serr := app.Shutdown(ctx)
			if err != nil {
				if serr != nil {
					t.Fatalf("round %d: Shutdown after a failed Startup = %v", round, serr)
				}
			}
			// Every start that succeeded has exactly one matching stop, in reverse order.
			var starts, stops []string
			for _, e := range events {
				if e[0] == '+' {
					starts = append(starts, e[1:])
				} else {
					stops = append(stops, e[1:])
				}
			}
			if !slices.Equal(starts, wantStarts) {
				t.Fatalf("round %d: starts %v, want %v", round, starts, wantStarts)
			}
			okStarts := slices.Clone(starts)
			if err != nil {
				okStarts = okStarts[:len(okStarts)-1] // the last start is the one that failed
			}
			slices.Reverse(okStarts)
			if !slices.Equal(stops, okStarts) {
				t.Fatalf("round %d: starts %v stops %v (err %v)", round, starts, stops, err)
			}
			if app.lifespan.state() != nil || app.lifespan.running {
				t.Fatalf("round %d: lifespan still running", round)
			}
		}
	})
}
