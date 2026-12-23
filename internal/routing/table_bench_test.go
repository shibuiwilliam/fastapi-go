package routing

import (
	"fmt"
	"testing"
)

// Table.Lookup against route tables of exactly 100, 1000 and 10000 routes
// (P1-13). bench_test.go has the 31/301/3001-route tables built from 3 routes
// per group with a catch-all; these add the sizes the plan asks for, a layout
// that shares a long prefix (a typical versioned REST API: every route is under
// /api/v1/) and the parallel case.
//
// Starlette does a linear scan of the route list, so its cost is O(routes). The
// numbers here are the Go table's own; there is no like for like Python figure
// yet (see docs/benchmarks.md).

// benchSharedPrefixTable builds n routes of the shape
//
//	/api/v1/r<i>            (GET, POST)
//	/api/v1/r<i>/{id:int}   (GET, PUT, DELETE)
//
// half of each, n in total. No catch-all, so a miss is a real miss.
func benchSharedPrefixTable(b *testing.B, n int) *Table {
	b.Helper()
	var tb TableBuilder
	for i := 0; i < n/2; i++ {
		for _, e := range []struct {
			path    string
			methods []string
		}{
			{fmt.Sprintf("/api/v1/r%d", i), []string{"GET", "POST"}},
			{fmt.Sprintf("/api/v1/r%d/{id:int}", i), []string{"GET", "PUT", "DELETE"}},
		} {
			if _, err := tb.Add(Entry{Pattern: mustCompile(b, e.path), Scopes: ScopeHTTP, Methods: e.methods}); err != nil {
				b.Fatal(err)
			}
		}
	}
	return tb.Build()
}

// benchFlatTable builds n routes with distinct first segments, a mix of static
// and parameterised ones (/s<i>/list and /p<i>/{id:int}), no catch-all.
func benchFlatTable(b *testing.B, n int) *Table {
	b.Helper()
	var tb TableBuilder
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("/s%d/list", i)
		if i%2 == 1 {
			path = fmt.Sprintf("/p%d/{id:int}", i)
		}
		if _, err := tb.Add(Entry{Pattern: mustCompile(b, path), Scopes: ScopeHTTP, Methods: []string{"GET"}}); err != nil {
			b.Fatal(err)
		}
	}
	return tb.Build()
}

type lookupCase struct {
	name   string
	path   string
	method string
	want   Match
}

func runLookups(b *testing.B, tb *Table, cases []lookupCase) {
	b.Helper()
	for _, c := range cases {
		var ps Params
		if _, m := tb.Lookup(ScopeHTTP, c.path, c.method, &ps); m != c.want {
			b.Fatalf("%s: Lookup(%q, %q) = %v, want %v", c.name, c.path, c.method, m, c.want)
		}
		b.Run(c.name, func(b *testing.B) {
			var ps Params
			b.ReportAllocs()
			for b.Loop() {
				ps.Reset()
				tb.Lookup(ScopeHTTP, c.path, c.method, &ps)
			}
		})
	}
}

func BenchmarkTableLookupSharedPrefix(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		tb := benchSharedPrefixTable(b, n)
		last := n/2 - 1
		b.Run(fmt.Sprintf("routes=%d", n), func(b *testing.B) {
			runLookups(b, tb, []lookupCase{
				{"static-first", "/api/v1/r0", "GET", MatchFull},
				{"static-last", fmt.Sprintf("/api/v1/r%d", last), "GET", MatchFull},
				{"param-last", fmt.Sprintf("/api/v1/r%d/12345", last), "DELETE", MatchFull},
				{"miss-404", "/api/v1/nope/1", "GET", MatchNone},
				{"wrong-method-405", fmt.Sprintf("/api/v1/r%d", last), "DELETE", MatchPartial},
			})
		})
	}
}

func BenchmarkTableLookupFlat(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		tb := benchFlatTable(b, n)
		lastStatic := n - 2 // even index: static
		lastParam := n - 1  // odd index: parameterised
		if lastStatic%2 != 0 {
			lastStatic--
		}
		if lastParam%2 != 1 {
			lastParam--
		}
		b.Run(fmt.Sprintf("routes=%d", n), func(b *testing.B) {
			runLookups(b, tb, []lookupCase{
				{"static-last", fmt.Sprintf("/s%d/list", lastStatic), "GET", MatchFull},
				{"param-last", fmt.Sprintf("/p%d/42", lastParam), "GET", MatchFull},
				{"miss-404", "/zzz/1", "GET", MatchNone},
			})
		})
	}
}

// BenchmarkTableLookupParallel looks up from GOMAXPROCS goroutines, each with its
// own Params. The table is immutable after Build, so this should scale.
func BenchmarkTableLookupParallel(b *testing.B) {
	tb := benchSharedPrefixTable(b, 1000)
	path := "/api/v1/r499/12345"
	if _, m := tb.Lookup(ScopeHTTP, path, "GET", new(Params)); m != MatchFull {
		b.Fatal(m)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		var ps Params
		for pb.Next() {
			ps.Reset()
			tb.Lookup(ScopeHTTP, path, "GET", &ps)
		}
	})
}
