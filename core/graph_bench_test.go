package core

import (
	"fmt"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// benchGraphApp is an App with n routes that share a small provider tree: the
// handler needs A and B, A needs C, B needs C and D (a diamond), plus a struct
// dependency and two Dependencies entries.
func benchGraphApp(n int) *App {
	a := New(Dependencies(di.Dep[*grD]()))
	grProv[*grD, struct{}](a)
	grProv[*grC, struct{}](a)
	grProv[*grA, grInC](a)
	grProv[*grB, grInC](a)
	for i := range n {
		Get(a, fmt.Sprintf("/r%d/{id}", i), grH[grBenchIn], Name(fmt.Sprintf("r%d", i)), Dependencies(di.Dep[*grC]()))
	}
	return a
}

type grBenchIn struct {
	ID string `path:"id"`
	A  *grA   `depends:""`
	B  *grB   `depends:""`
	P  grPage `depends:""`
}

func BenchmarkCompileGraph(b *testing.B) {
	a := benchGraphApp(1000)
	// grPage needs a provider for *grA, which exists. Resolve once; the graph
	// compile is what is measured.
	rrs, errs, _ := a.resolveAll()
	if len(errs) > 0 {
		b.Fatal(errs)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, rr := range rrs {
			if g, probs := depgraph.CompileGraph(a.depRoute(rr)); g == nil || len(probs) > 0 {
				b.Fatal(probs)
			}
		}
	}
}

// BenchmarkBuildDependencies is the Build check of 1000 routes: resolve, compile
// and check every graph.
func BenchmarkBuildDependencies(b *testing.B) {
	a := benchGraphApp(1000)
	b.ReportAllocs()
	for b.Loop() {
		rrs, errs, entered := a.resolveAll()
		if len(errs) > 0 {
			b.Fatal(errs)
		}
		if errs := a.checkDependencies(rrs, entered); len(errs) > 0 {
			b.Fatal(errs)
		}
	}
}
