package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMedian(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   []float64
		want float64
	}{{nil, 0}, {[]float64{5}, 5}, {[]float64{3, 1, 2}, 2}, {[]float64{4, 1, 2, 3}, 2.5}} {
		if got := median(tc.in); got != tc.want {
			t.Errorf("median(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name string, s sample) {
		b, _ := json.Marshal(s)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i, rps := range []float64{900, 1000, 1100} {
		write("py"+string(rune('a'+i))+".json", sample{Impl: "py", Config: "1p", Scenario: "hello", Run: i + 1, Conns: 64, RPS: rps, P50: 2, P99: 9, RSSKB: 100 * 1024})
		write("go"+string(rune('a'+i))+".json", sample{Impl: "go", Config: "1p", Scenario: "hello", Run: i + 1, Conns: 64, RPS: rps * 10, P50: 0.2, P99: 1, RSSKB: 20 * 1024, Errors: 1})
	}
	write("summary.json", sample{}) // ignored: no impl
	for impl, cpu := range map[string]float64{"py": 10, "go": 1} {
		b, _ := json.Marshal(cpuSample{Kind: "cpu", Impl: impl, Config: "1p", Scenario: "hello", CPUSec: cpu, Requests: 10000})
		if err := os.WriteFile(filepath.Join(dir, "cpu."+impl+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cpuByKey, err := loadCPU(dir)
	if err != nil || len(cpuByKey) != 2 {
		t.Fatalf("loadCPU: %v, %v", cpuByKey, err)
	}
	samples, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 6 {
		t.Fatalf("loaded %d samples, want 6", len(samples))
	}
	var buf bytes.Buffer
	report(&buf, summarize(samples), cpuByKey)
	out := buf.String()
	for _, want := range []string{"config 1p, 64 connections", "| hello | 1,000 | 10,000 | **10.0x** |", "| 100 | 20 | 0+0 / 3+0 |", "CPU per request, config 1p", "| hello | 1000.0 | 100.0 | **10.0x** |"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}
