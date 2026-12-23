package core

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// A differential test of the parallel solver: for a random acyclic graph of providers
// (shared dependencies, nocache uses, required and optional query parameters, teardowns,
// providers that fail, answer with an HTTPException or panic, random delays), the same
// request is served by an app that resolves sequentially and by one that opts in
// (the route option, or Concurrent providers). The response, the reported error and the
// order of the cleanups must be the same. No run may panic out of the solver, deadlock
// or leave a goroutine behind (synctest checks that when the bubble ends).

// pzgModel is one random graph.
type pzgModel struct {
	nodes [8]pzgNode
	roots []pzgRoot
}

type pzgNode struct {
	deps    []int
	nocache []bool
	query   int // 0 none, 1 optional, 2 required
	cleanup bool
	conc    bool
	kind    int // pzOK, pzFail, pzHTTP, pzPanic
	delay   int // in units
}

type pzgRoot struct {
	key     int
	nocache bool
}

func pzgGenerate(seed uint64) *pzgModel {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	m := &pzgModel{}
	for i := range m.nodes {
		n := &m.nodes[i]
		if i < len(m.nodes)-1 {
			for range rng.IntN(4) {
				n.deps = append(n.deps, i+1+rng.IntN(len(m.nodes)-i-1))
				n.nocache = append(n.nocache, rng.IntN(8) == 0)
			}
		}
		n.query = rng.IntN(4) % 3 // optional is the most rare of the three... and absent the most common
		n.cleanup = rng.IntN(2) == 0
		n.conc = rng.IntN(2) == 0
		if rng.IntN(6) == 0 {
			n.kind = 1 + rng.IntN(3)
		}
		n.delay = rng.IntN(4)
	}
	for range 1 + rng.IntN(4) {
		m.roots = append(m.roots, pzgRoot{key: rng.IntN(len(m.nodes)), nocache: rng.IntN(10) == 0})
	}
	return m
}

func pzgDep(k int, nocache bool) di.Dependency {
	var opts []di.DepOption
	if nocache {
		opts = append(opts, di.UseCache(false))
	}
	switch k {
	case 0:
		return di.Dep[fzK0](opts...)
	case 1:
		return di.Dep[fzK1](opts...)
	case 2:
		return di.Dep[fzK2](opts...)
	case 3:
		return di.Dep[fzK3](opts...)
	case 4:
		return di.Dep[fzK4](opts...)
	case 5:
		return di.Dep[fzK5](opts...)
	case 6:
		return di.Dep[fzK6](opts...)
	}
	return di.Dep[fzK7](opts...)
}

// mode: 0 sequential, 1 the route option, 2 Concurrent providers (the ones whose conc is set).
func (m *pzgModel) build(mode int, unit time.Duration, lg *pzLog) *App {
	var a *App
	if mode == 1 {
		a = New(ParallelDependencies(true))
	} else {
		a = New()
	}
	for i := range m.nodes {
		nd := m.nodes[i]
		i := i
		var fields []reflect.StructField
		for j, to := range nd.deps {
			tag := `depends:""`
			if nd.nocache[j] {
				tag = `depends:"nocache"`
			}
			fields = append(fields, reflect.StructField{Name: fmt.Sprintf("D%d", j), Type: fzKeys[to], Tag: reflect.StructTag(tag)})
		}
		switch nd.query {
		case 1:
			fields = append(fields, reflect.StructField{Name: "Q", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(fmt.Sprintf(`query:"q%d" default:"0"`, i))})
		case 2:
			fields = append(fields, reflect.StructField{Name: "Q", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(fmt.Sprintf(`query:"q%d"`, i))})
		}
		in := reflect.StructOf(fields)
		d, err := params.DependantOf(in)
		if err != nil {
			panic(err)
		}
		name := fmt.Sprintf("k%d", i)
		p := &depgraph.Provider{
			Key: fzKeys[i], Kind: depgraph.ProvFunc, Name: name, In: in, Dep: d, Cleanup: nd.cleanup,
			NewIn: func() any { return reflect.New(in).Interface() },
			Call: func(ctx context.Context, _ any) (any, di.Cleanup, error) {
				lg.add("start " + name)
				if err := pzSleep(ctx, time.Duration(nd.delay)*unit); err != nil {
					return nil, nil, err
				}
				switch nd.kind {
				case pzFail:
					return nil, nil, errors.New(name + " failed")
				case pzHTTP:
					return nil, nil, exceptions.NewHTTPException(http.StatusTeapot, name+" teapot")
				case pzPanic:
					panic(name + " panics")
				}
				v := reflect.ValueOf(i).Convert(fzKeys[i]).Interface()
				if !nd.cleanup {
					return v, nil, nil
				}
				return v, func(context.Context, error) error {
					lg.add("cleanup " + name)
					return nil
				}, nil
			},
		}
		if mode == 2 && nd.conc {
			p.Cfg.Concurrent = true
		}
		addProvider(a, p)
	}
	var deps []di.Dependency
	for _, r := range m.roots {
		deps = append(deps, pzgDep(r.key, r.nocache))
	}
	Get(a, "/r", grH[struct{}], Name("r"), Dependencies(deps...))
	return a
}

// target is the request: for each key with a query parameter, qmask (2 bits each) says
// whether it is absent, valid or invalid.
func (m *pzgModel) target(qmask uint16) string {
	var parts []string
	for i, n := range m.nodes {
		if n.query == 0 {
			continue
		}
		switch (qmask >> (2 * i)) & 3 {
		case 1, 3:
			parts = append(parts, fmt.Sprintf("q%d=1", i))
		case 2:
			parts = append(parts, fmt.Sprintf("q%d=x", i))
		}
	}
	return "/r?" + strings.Join(parts, "&")
}

// pzgCheck serves the request to the sequential app and to the parallel one and
// compares them.
func pzgCheck(t *testing.T, seed uint64, qmask uint16, unit time.Duration) {
	t.Helper()
	m := pzgGenerate(seed)
	target := m.target(qmask)
	lgS := &pzLog{}
	seq := m.build(0, unit, lgS)
	recS, cS := plDo(seq, "GET", target, "")
	cuWait(seq)
	for _, mode := range []int{1, 2} {
		lgP := &pzLog{}
		par := m.build(mode, unit, lgP)
		recP, cP := plDo(par, "GET", target, "")
		cuWait(par)
		where := fmt.Sprintf("seed %d mask %#x mode %d %s", seed, qmask, mode, target)
		if recS.Code != recP.Code || recS.Body.String() != recP.Body.String() {
			t.Fatalf("%s:\nsequential %d %q\nparallel   %d %q\nmodel %+v", where, recS.Code, recS.Body, recP.Code, recP.Body, m)
		}
		if len(cS.errs) != len(cP.errs) || (len(cS.errs) > 0 && cS.errs[0].Error() != cP.errs[0].Error()) {
			t.Fatalf("%s: reported errors differ:\nsequential %v\nparallel   %v", where, cS.errs, cP.errs)
		}
		cs, cp := cleanupsOf(lgS.list()), cleanupsOf(lgP.list())
		if recS.Code == 200 || recS.Code == 422 {
			if !slices.Equal(cs, cp) {
				t.Fatalf("%s: cleanups differ:\nsequential %v\nparallel   %v\nparallel events %v\nmodel %+v", where, cs, cp, lgP.list(), m)
			}
			continue
		}
		if !pzSubsequence(cs, cp) {
			t.Fatalf("%s: sequential cleanups %v are not an ordered part of the parallel ones %v", where, cs, cp)
		}
	}
}

// TestParallelDifferential runs many random graphs in fake time.
func TestParallelDifferential(t *testing.T) {
	t.Parallel()
	for chunk := range 8 {
		t.Run(fmt.Sprint("chunk", chunk), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				rng := rand.New(rand.NewPCG(uint64(chunk), 99))
				for i := range 150 {
					seed := uint64(chunk*1000 + i)
					pzgCheck(t, seed, uint16(rng.Uint32()), 10*time.Millisecond)
				}
			})
		})
	}
}

// FuzzParallelDifferential does the same with real time (a delay unit of 20 microseconds)
// for the fuzzer's seeds, under the race detector when it is on.
func FuzzParallelDifferential(f *testing.F) {
	for i := range 20 {
		f.Add(uint64(i), uint16(i*0x1111))
	}
	f.Fuzz(func(t *testing.T, seed uint64, qmask uint16) {
		pzgCheck(t, seed, qmask, 20*time.Microsecond)
	})
}
