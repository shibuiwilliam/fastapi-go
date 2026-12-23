// Command benchmedian summarises repeated `go test -bench` runs (development
// only, stdlib only). benchstat is not installed everywhere, and the project
// takes the median of several runs because other processes on a shared machine
// add upward noise.
//
//	go test -run='^$' -bench=. -benchmem -count=6 ./schema/ | go run ./tools/bench/benchmedian
//
// Input is read from the files named on the command line, or stdin. For each
// benchmark it prints the median, min and max ns/op and the median B/op and
// allocs/op, with the spread (max/min) as a rough noise indicator, as a
// Markdown table.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

type sample struct{ ns, bytes, allocs []float64 }

type entry struct {
	pkg, name string
	s         sample
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run reads the benchmark output from the named files (or stdin when there are
// none) and prints the median table.
func run(files []string, stdin io.Reader, stdout io.Writer) error {
	var in []io.Reader
	var opened []*os.File
	defer func() {
		for _, fh := range opened {
			fh.Close()
		}
	}()
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return err
		}
		opened = append(opened, fh)
		in = append(in, fh)
	}
	if len(in) == 0 {
		in = append(in, stdin)
	}
	entries, err := parse(io.MultiReader(in...))
	if err != nil {
		return err
	}
	render(stdout, entries)
	return nil
}

// parse reads `go test -bench` output. The package comes from "pkg:" lines, and
// the -N GOMAXPROCS suffix is stripped from names so runs on different machines
// line up.
func parse(r io.Reader) ([]*entry, error) {
	var (
		pkg   string
		order []*entry
		index = map[string]*entry{}
	)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "pkg: "); ok {
			pkg = strings.TrimSpace(rest)
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 || !strings.HasPrefix(f[0], "Benchmark") {
			continue
		}
		if _, err := strconv.Atoi(f[1]); err != nil {
			continue
		}
		name := f[0]
		if i := strings.LastIndexByte(name, '-'); i > 0 {
			if _, err := strconv.Atoi(name[i+1:]); err == nil {
				name = name[:i]
			}
		}
		key := pkg + "\x00" + name
		e := index[key]
		if e == nil {
			e = &entry{pkg: pkg, name: name}
			index[key] = e
			order = append(order, e)
		}
		for i := 2; i+1 < len(f); i += 2 {
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				continue
			}
			switch f[i+1] {
			case "ns/op":
				e.s.ns = append(e.s.ns, v)
			case "B/op":
				e.s.bytes = append(e.s.bytes, v)
			case "allocs/op":
				e.s.allocs = append(e.s.allocs, v)
			}
		}
	}
	return order, sc.Err()
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	if n := len(c); n%2 == 0 {
		return (c[n/2-1] + c[n/2]) / 2
	}
	return c[len(c)/2]
}

func minMax(v []float64) (lo, hi float64) {
	if len(v) == 0 {
		return 0, 0
	}
	lo, hi = v[0], v[0]
	for _, x := range v {
		lo, hi = min(lo, x), max(hi, x)
	}
	return
}

func fmtNum(v float64) string {
	switch {
	case v >= 100:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case v >= 10:
		return strconv.FormatFloat(v, 'f', 1, 64)
	default:
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
}

// fmtCount formats B/op and allocs/op: whole numbers stay whole.
func fmtCount(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func render(w io.Writer, entries []*entry) {
	last := "\x00"
	for _, e := range entries {
		if e.pkg != last {
			if last != "\x00" {
				fmt.Fprintln(w)
			}
			fmt.Fprintf(w, "### %s\n\n| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |\n|---|---:|---:|---:|---:|---:|\n", e.pkg)
			last = e.pkg
		}
		lo, hi := minMax(e.s.ns)
		fmt.Fprintf(w, "| %s | %d | %s | %s..%s | %s | %s |\n", e.name, len(e.s.ns),
			fmtNum(median(e.s.ns)), fmtNum(lo), fmtNum(hi), fmtCount(median(e.s.bytes)), fmtCount(median(e.s.allocs)))
	}
}
