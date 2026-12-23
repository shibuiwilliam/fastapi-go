package core

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// The injected types (P3-06; FastAPI: Request / HTTPConnection, Response, BackgroundTasks,
// SecurityScopes parameters of dependencies, solve_dependencies in
// fastapi/dependencies/utils.py): which are shared across the dependencies of one request
// and which are not. The values the golden test (di_golden_test.go, "/d/special", "/d/conn",
// "/d/scopes*") pins against FastAPI are not repeated here; these are the properties it
// cannot show: isolation between requests, and the exact accumulation of scopes.

type spShared struct{ id int }

// A request has its own Request, Response and BackgroundTasks, shared by the handler and
// every dependency of that request, and nothing is shared between requests (concurrent
// ones included, under -race): FastAPI creates the sub-response and the BackgroundTasks per
// request in solve_dependencies.
func TestInjectedValuesAreSharedWithinARequestAndIsolatedBetweenRequests(t *testing.T) {
	t.Parallel()
	type seen struct {
		req  [2]*Request
		resp [2]*responses.Response
		bg   [2]*responses.BackgroundTasks
	}
	var mu sync.Mutex
	var all []seen
	a := New()
	// The dependency records into slot 0, the handler into slot 1.
	var cur sync.Map // request id -> *seen
	Provide(a, func(_ context.Context, in struct {
		ID   int `query:"id"`
		Req  *Request
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (spShared, error) {
		s := &seen{}
		s.req[0], s.resp[0], s.bg[0] = in.Req, in.Resp, in.BG
		cur.Store(in.ID, s)
		return spShared{in.ID}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		D    spShared `depends:""`
		Req  *Request
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (string, error) {
		v, _ := cur.Load(in.D.id)
		s := v.(*seen)
		s.req[1], s.resp[1], s.bg[1] = in.Req, in.Resp, in.BG
		mu.Lock()
		all = append(all, *s)
		mu.Unlock()
		return "ok", nil
	}, Name("x"))
	plBuild(t, a)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			if rec, _ := slServe(a, fmt.Sprintf("/x?id=%d", i)); rec.Code != 200 {
				t.Errorf("request %d = %d", i, rec.Code)
			}
		})
	}
	wg.Wait()
	if len(all) != 40 {
		t.Fatalf("%d requests recorded", len(all))
	}
	reqs, resps, bgs := map[*Request]bool{}, map[*responses.Response]bool{}, map[*responses.BackgroundTasks]bool{}
	for _, s := range all {
		if s.req[0] == nil || s.req[0] != s.req[1] || s.resp[0] == nil || s.resp[0] != s.resp[1] || s.bg[0] == nil || s.bg[0] != s.bg[1] {
			t.Fatalf("not shared within the request: %+v", s)
		}
		reqs[s.req[0]], resps[s.resp[0]], bgs[s.bg[0]] = true, true, true
	}
	if len(reqs) != 40 || len(resps) != 40 || len(bgs) != 40 {
		t.Fatalf("shared between requests: %d requests, %d responses, %d background tasks for 40 requests", len(reqs), len(resps), len(bgs))
	}
}

// What a dependency puts in the injected Response (header, status) is part of the answer,
// and the tasks it adds run after it, before the handler's (the order of the additions).
func TestInjectedResponseAndBackgroundTasksOfDependenciesReachTheAnswer(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (spShared, error) {
		in.Resp.Headers.Set("X-From-Dep", "1")
		in.Resp.StatusCode = http.StatusAccepted
		in.BG.AddTask(log.task("dep task"))
		return spShared{}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		D  spShared `depends:""`
		BG *responses.BackgroundTasks
	}) (string, error) {
		in.BG.AddTask(log.task("handler task"))
		return "ok", nil
	}, Name("x"))
	rec, _ := slServe(a, "/x")
	cuWait(a)
	if rec.Code != http.StatusAccepted || rec.Header().Get("X-From-Dep") != "1" || rec.Body.String() != `"ok"` {
		t.Fatalf("= %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
	if got := log.all(); !slices.Equal(got, []string{"dep task", "handler task"}) {
		t.Fatalf("tasks = %v", got)
	}
}

// SecurityScopes (FastAPI: _get_oauth_scopes): a dependency gets the scopes of every
// dependant above it, outermost first, then its own, without duplicates and in order of first
// appearance; a dependency reached through two parents with different scopes runs once per
// distinct scope set, and each gets its own scopes (test_security_scopes_sub_dependency,
// test_security_scopes_dont_propagate).
func TestSecurityScopesAccumulateFromParentToChild(t *testing.T) {
	t.Parallel()
	type (
		leaf  []string
		mid   []string
		other []string
	)
	var mu sync.Mutex
	runs := map[string]int{}
	a := New()
	Provide(a, func(_ context.Context, in struct{ SC di.SecurityScopes }) (leaf, error) {
		mu.Lock()
		runs["leaf "+in.SC.ScopeStr()]++
		mu.Unlock()
		return leaf(in.SC.Scopes), nil
	})
	Provide(a, func(_ context.Context, in struct {
		SC   di.SecurityScopes
		Leaf leaf `security:"c b"`
	}) (mid, error) {
		return append(mid{"mid:" + in.SC.ScopeStr()}, in.Leaf...), nil
	})
	Provide(a, func(_ context.Context, in struct {
		Leaf leaf `depends:""`
	}) (other, error) {
		return other(in.Leaf), nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		Mid   mid   `security:"a b"`
		Other other `security:"z"`
		Plain leaf  `depends:""`
	}) (map[string][]string, error) {
		return map[string][]string{"mid": in.Mid, "other": in.Other, "plain": in.Plain}, nil
	}, Name("x"))
	rec, c := slServe(a, "/x")
	if rec.Code != 200 || len(c.errs) != 0 {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, c.errs)
	}
	// mid has the scopes "a b"; its leaf "a b c" (parent first, then its own, b once);
	// other has "z" and its leaf "z" too (the leaf has no scopes of its own to add);
	// Plain is reached from the route directly with no scopes, so it is its own run.
	want := `{"mid":["mid:a b","a","b","c"],"other":["z"],"plain":[]}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %s\nwant   %s", got, want)
	}
	for _, k := range []string{"leaf a b c", "leaf z", "leaf "} {
		if runs[k] != 1 {
			t.Fatalf("runs = %v: %q must run once", runs, k)
		}
	}
	if len(runs) != 3 {
		t.Fatalf("runs = %v", runs)
	}
}

// A dependency that does not use scopes anywhere below it is shared whatever scopes the
// dependants above it carry (FastAPI: _uses_scopes is false, the cache key has no scopes), so
// it runs once; one that takes SecurityScopes is a different dependency for each scope set.
func TestSecurityScopesOnlySplitTheDependenciesThatUseThem(t *testing.T) {
	t.Parallel()
	type (
		plain  struct{}
		scoped struct{}
		top1   struct{}
		top2   struct{}
	)
	var plainRuns, scopedRuns int
	a := New()
	Provide(a, func(context.Context, struct{}) (plain, error) { plainRuns++; return plain{}, nil })
	Provide(a, func(_ context.Context, in struct {
		SC di.SecurityScopes
		P  plain `depends:""`
	}) (scoped, error) {
		scopedRuns++
		return scoped{}, nil
	})
	Provide(a, func(_ context.Context, in struct {
		S scoped `depends:""`
		P plain  `depends:""`
	}) (top1, error) {
		return top1{}, nil
	})
	Provide(a, func(_ context.Context, in struct {
		S scoped `depends:""`
		P plain  `depends:""`
	}) (top2, error) {
		return top2{}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		A top1 `security:"one"`
		B top2 `security:"two"`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if rec, c := slServe(a, "/x"); rec.Code != 200 || len(c.errs) != 0 {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, c.errs)
	}
	if plainRuns != 1 || scopedRuns != 2 {
		t.Fatalf("plain ran %d times (want 1), scoped %d times (want 2)", plainRuns, scopedRuns)
	}
}
