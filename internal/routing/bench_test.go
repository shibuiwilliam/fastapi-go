package routing

import (
	"fmt"
	"testing"
)

func BenchmarkMatchStatic(b *testing.B) {
	p := mustCompile(b, "/api/v1/users/me")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if !p.Match("/api/v1/users/me", &ps) {
			b.Fatal("no match")
		}
	}
}

func BenchmarkMatchOneParam(b *testing.B) {
	p := mustCompile(b, "/users/{id:int}")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if !p.Match("/users/12345", &ps) {
			b.Fatal("no match")
		}
	}
}

func BenchmarkMatchMultiParamSegment(b *testing.B) {
	p := mustCompile(b, "/date/{year}-{month}-{day}")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if !p.Match("/date/2024-05-06", &ps) {
			b.Fatal("no match")
		}
	}
}

func BenchmarkMatchPathParam(b *testing.B) {
	p := mustCompile(b, "/files/{p:path}")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if !p.Match("/files/a/b/c/d/e.txt", &ps) {
			b.Fatal("no match")
		}
	}
}

func BenchmarkMatchMiss(b *testing.B) {
	p := mustCompile(b, "/users/{id:int}/items/{item}")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if p.Match("/users/12345/other/x", &ps) {
			b.Fatal("match")
		}
	}
}

func BenchmarkMatchHost(b *testing.B) {
	p := mustCompile(b, "{sub}.example.org")
	var ps Params
	b.ReportAllocs()
	for b.Loop() {
		ps.Reset()
		if !p.MatchHost("api.example.org:8000", &ps) {
			b.Fatal("no match")
		}
	}
}

func benchTable(b *testing.B, n int) *Table {
	var tb TableBuilder
	for i := 0; i < n; i++ {
		for _, path := range []string{
			fmt.Sprintf("/r%d/items", i),
			fmt.Sprintf("/r%d/items/{id:int}", i),
			fmt.Sprintf("/r%d/items/{id:int}/sub/{name}", i),
		} {
			if _, err := tb.Add(Entry{Pattern: mustCompile(b, path), Scopes: ScopeHTTP, Methods: []string{"GET", "POST"}}); err != nil {
				b.Fatal(err)
			}
		}
	}
	// A catch-all registered last: only reached after everything else.
	if _, err := tb.Add(Entry{Pattern: mustCompile(b, "/{rest:path}"), Scopes: ScopeHTTP}); err != nil {
		b.Fatal(err)
	}
	return tb.Build()
}

func BenchmarkTableLookup(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		tb := benchTable(b, n)
		b.Run(fmt.Sprintf("routes=%d/hit-param", 3*n+1), func(b *testing.B) {
			var ps Params
			path := fmt.Sprintf("/r%d/items/42/sub/x", n-1)
			b.ReportAllocs()
			for b.Loop() {
				ps.Reset()
				if idx, m := tb.Lookup(ScopeHTTP, path, "GET", &ps); m != MatchFull || idx != 3*(n-1)+2 {
					b.Fatal(idx, m)
				}
			}
		})
		b.Run(fmt.Sprintf("routes=%d/catch-all", 3*n+1), func(b *testing.B) {
			var ps Params
			b.ReportAllocs()
			for b.Loop() {
				ps.Reset()
				if _, m := tb.Lookup(ScopeHTTP, "/nothing/here", "GET", &ps); m != MatchFull {
					b.Fatal(m)
				}
			}
		})
		b.Run(fmt.Sprintf("routes=%d/partial", 3*n+1), func(b *testing.B) {
			var ps Params
			path := fmt.Sprintf("/r%d/items", n/2)
			b.ReportAllocs()
			for b.Loop() {
				ps.Reset()
				// PUT is not allowed by the route; only the catch-all matches fully.
				if _, m := tb.Lookup(ScopeHTTP, path, "PUT", &ps); m != MatchFull {
					b.Fatal(m)
				}
			}
		})
	}
}

func BenchmarkCompile(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Compile("/users/{user_id:int}/items/{item}-{ext}"); err != nil {
			b.Fatal(err)
		}
	}
}
