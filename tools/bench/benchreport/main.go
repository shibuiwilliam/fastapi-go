// Command benchreport turns the JSON files written by scripts/bench-compare
// into Markdown tables: for each configuration (processes/cores) and
// concurrency, one row per scenario with the median over the runs of the
// requests per second, the p50 and p99 latency, and the resident memory of
// FastAPI + uvicorn ("py") and FastAPI Go ("go"), and the ratio go / py.
// Development only.
//
//	go run ./tools/bench/benchreport .harness/bench/<timestamp>
//
// A result file is the JSON object of tools/bench/loadgen with the fields
// impl, config, scenario, run, rss_kb and rss_idle_kb added by the script.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// sample is one result file.
type sample struct {
	Impl     string  `json:"impl"`
	Config   string  `json:"config"`
	Scenario string  `json:"scenario"`
	Run      int     `json:"run"`
	Conns    int     `json:"connections"`
	RPS      float64 `json:"rps"`
	P50      float64 `json:"p50_ms"`
	P90      float64 `json:"p90_ms"`
	P99      float64 `json:"p99_ms"`
	P999     float64 `json:"p999_ms"`
	Requests int     `json:"requests"`
	Errors   int     `json:"errors"`
	NonOK    int     `json:"non_expected_status"`
	RSSKB    float64 `json:"rss_kb"`
	IdleKB   float64 `json:"rss_idle_kb"`
	Bytes    float64 `json:"body_bytes_per_request"`
}

// cpuSample is a cpu.<impl>.<config>.<scenario>.json file: the CPU time (user +
// system, all server processes) of one server's whole life, and the number of
// requests it answered (warm-ups included, estimated from the rates).
type cpuSample struct {
	Kind     string  `json:"kind"`
	Impl     string  `json:"impl"`
	Config   string  `json:"config"`
	Scenario string  `json:"scenario"`
	CPUSec   float64 `json:"cpu_sec"`
	Requests float64 `json:"requests_est"`
}

// micros is the CPU time per request in microseconds (0 if not measured).
func (c cpuSample) micros() float64 {
	if c.CPUSec <= 0 || c.Requests <= 0 {
		return 0
	}
	return c.CPUSec / c.Requests * 1e6
}

type cpuKey struct{ config, scenario, impl string }

// cell is the median over the runs of one (impl, config, conns, scenario).
type cell struct {
	n                     int
	rps, p50, p99, p999   float64
	rss, idle             float64
	rpsMin, rpsMax        float64
	errs, nonOK, requests int
	bytes                 float64
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

type key struct {
	config   string
	conns    int
	scenario string
	impl     string
}

func summarize(samples []sample) map[key]cell {
	groups := map[key][]sample{}
	for _, s := range samples {
		k := key{s.Config, s.Conns, s.Scenario, s.Impl}
		groups[k] = append(groups[k], s)
	}
	out := map[key]cell{}
	for k, g := range groups {
		col := func(f func(sample) float64) []float64 {
			v := make([]float64, len(g))
			for i, s := range g {
				v[i] = f(s)
			}
			return v
		}
		c := cell{
			n:      len(g),
			rps:    median(col(func(s sample) float64 { return s.RPS })),
			p50:    median(col(func(s sample) float64 { return s.P50 })),
			p99:    median(col(func(s sample) float64 { return s.P99 })),
			p999:   median(col(func(s sample) float64 { return s.P999 })),
			rss:    median(col(func(s sample) float64 { return s.RSSKB })),
			idle:   median(col(func(s sample) float64 { return s.IdleKB })),
			bytes:  median(col(func(s sample) float64 { return s.Bytes })),
			rpsMin: slices.Min(col(func(s sample) float64 { return s.RPS })),
			rpsMax: slices.Max(col(func(s sample) float64 { return s.RPS })),
		}
		for _, s := range g {
			c.errs += s.Errors
			c.nonOK += s.NonOK
			c.requests += s.Requests
		}
		out[k] = c
	}
	return out
}

func load(dir string) ([]sample, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var out []sample
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var s sample
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if s.Impl == "" || s.Scenario == "" || s.Config == "" || s.Run == 0 {
			continue // not a run file (a summary, a cpu file)
		}
		out = append(out, s)
	}
	return out, nil
}

func loadCPU(dir string) (map[cpuKey]cpuSample, error) {
	files, err := filepath.Glob(filepath.Join(dir, "cpu.*.json"))
	if err != nil {
		return nil, err
	}
	out := map[cpuKey]cpuSample{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var c cpuSample
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if c.Kind == "cpu" {
			out[cpuKey{c.Config, c.Scenario, c.Impl}] = c
		}
	}
	return out, nil
}

var scenarioOrder = []string{"hello", "validate", "nested", "di", "jsonl", "static"}

func order(name string) int {
	if i := slices.Index(scenarioOrder, name); i >= 0 {
		return i
	}
	return len(scenarioOrder)
}

func fmtInt(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func fmtMS(v float64) string {
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

func fmtMB(kb float64) string { return fmt.Sprintf("%.0f", kb/1024) }

func ratio(g, p float64) string {
	if p == 0 || g == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1fx", g/p)
}

// report writes the tables.
func report(w io.Writer, cells map[key]cell, cpu map[cpuKey]cpuSample) {
	type group struct {
		config string
		conns  int
	}
	seen := map[group]bool{}
	for k := range cells {
		seen[group{k.config, k.conns}] = true
	}
	groups := make([]group, 0, len(seen))
	for g := range seen {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].config != groups[j].config {
			return groups[i].config < groups[j].config
		}
		return groups[i].conns < groups[j].conns
	})
	for _, g := range groups {
		fmt.Fprintf(w, "#### config %s, %d connections\n\n", g.config, g.conns)
		fmt.Fprintln(w, "| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |")
		fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
		var names []string
		for k := range cells {
			if k.config == g.config && k.conns == g.conns && k.impl == "go" {
				names = append(names, k.scenario)
			}
		}
		for k := range cells {
			if k.config == g.config && k.conns == g.conns && k.impl == "py" && !slices.Contains(names, k.scenario) {
				names = append(names, k.scenario)
			}
		}
		sort.Slice(names, func(i, j int) bool {
			if order(names[i]) != order(names[j]) {
				return order(names[i]) < order(names[j])
			}
			return names[i] < names[j]
		})
		for _, n := range names {
			py, gof := cells[key{g.config, g.conns, n, "py"}], cells[key{g.config, g.conns, n, "go"}]
			fmt.Fprintf(w, "| %s | %s | %s | **%s** | %s | %s | %s | %s | %s | %s | %d+%d / %d+%d |\n",
				n, fmtInt(py.rps), fmtInt(gof.rps), ratio(gof.rps, py.rps),
				fmtMS(py.p50), fmtMS(gof.p50), fmtMS(py.p99), fmtMS(gof.p99),
				fmtMB(py.rss), fmtMB(gof.rss), py.errs, py.nonOK, gof.errs, gof.nonOK)
		}
		fmt.Fprintln(w)
	}
	reportCPU(w, cpu)
	fmt.Fprintln(w, "rps, p50 and p99 are medians over the runs of the same configuration; RSS is the median over the runs of the largest resident set size sampled after a run (all processes of the server). \"errors\" is connection errors + responses with an unexpected status, summed over the runs.")
}

// reportCPU writes one table per configuration of the CPU microseconds per
// request of the servers (only for configurations that have the measurement).
func reportCPU(w io.Writer, cpu map[cpuKey]cpuSample) {
	configs := map[string]bool{}
	for k := range cpu {
		configs[k.config] = true
	}
	names := make([]string, 0, len(configs))
	for c := range configs {
		names = append(names, c)
	}
	sort.Strings(names)
	if len(names) > 0 {
		fmt.Fprintln(w, "CPU per request: the CPU time (user + system, all processes of the server) of the whole life of a server (start-up, warm-ups and runs) divided by the requests it answered (warm-up requests estimated from the rate of the runs).")
		fmt.Fprintln(w)
	}
	for _, config := range names {
		fmt.Fprintf(w, "#### CPU per request, config %s\n\n", config)
		fmt.Fprintln(w, "| scenario | py us/req | go us/req | py / go |")
		fmt.Fprintln(w, "|---|---:|---:|---:|")
		var scenarios []string
		for k := range cpu {
			if k.config == config && k.impl == "go" {
				scenarios = append(scenarios, k.scenario)
			}
		}
		sort.Slice(scenarios, func(i, j int) bool {
			if order(scenarios[i]) != order(scenarios[j]) {
				return order(scenarios[i]) < order(scenarios[j])
			}
			return scenarios[i] < scenarios[j]
		})
		for _, n := range scenarios {
			py, gof := cpu[cpuKey{config, n, "py"}], cpu[cpuKey{config, n, "go"}]
			fmt.Fprintf(w, "| %s | %.1f | %.1f | **%s** |\n", n, py.micros(), gof.micros(), ratio(py.micros(), gof.micros()))
		}
		fmt.Fprintln(w)
	}
}

func main() {
	flag.Usage = func() { fmt.Fprintln(os.Stderr, "usage: benchreport <results dir>") }
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	samples, err := load(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchreport:", err)
		os.Exit(1)
	}
	if len(samples) == 0 {
		fmt.Fprintln(os.Stderr, "benchreport: no result files in", flag.Arg(0))
		os.Exit(1)
	}
	cpu, err := loadCPU(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchreport:", err)
		os.Exit(1)
	}
	report(os.Stdout, summarize(samples), cpu)
}
