package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMedian(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   []float64
		want float64
	}{
		{nil, 0},
		{[]float64{5}, 5},
		{[]float64{3, 1, 2}, 2},
		{[]float64{4, 1, 3, 2}, 2.5},
		{[]float64{100, 1, 1, 1, 1000}, 1}, // outliers do not move the median
	} {
		if got := median(tc.in); got != tc.want {
			t.Errorf("median(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseAndRender(t *testing.T) {
	t.Parallel()
	const in = `goos: darwin
pkg: example.com/a
BenchmarkX-18   	 1000	  100.0 ns/op	  16 B/op	  1 allocs/op
BenchmarkX-18   	 1000	  300.0 ns/op	  16 B/op	  1 allocs/op
BenchmarkX-18   	 1000	  110.0 ns/op	  16 B/op	  1 allocs/op
BenchmarkY/sub=1-18 	 10	  5.5 ns/op	  80.00 MB/s	  0 B/op	  0 allocs/op
pkg: example.com/b
BenchmarkX-18   	 1000	  7.0 ns/op
PASS
`
	got, err := parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries, want 3 (same name in two packages stays apart)", len(got))
	}
	if m := median(got[0].s.ns); m != 110 {
		t.Errorf("median ns/op = %v, want 110 (the 300 outlier must not count)", m)
	}
	if got[0].name != "BenchmarkX" {
		t.Errorf("name = %q, want the -N suffix stripped", got[0].name)
	}
	if m := median(got[1].s.ns); m != 5.5 || median(got[1].s.allocs) != 0 {
		t.Errorf("MB/s column broke parsing: %+v", got[1].s)
	}
	var buf bytes.Buffer
	render(&buf, got)
	for _, want := range []string{"### example.com/a", "### example.com/b", "| BenchmarkX | 3 | 110 | 100..300 | 16 | 1 |"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, buf.String())
		}
	}
}
