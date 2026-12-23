package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMetrics(t *testing.T, root string, lines ...string) {
	t.Helper()
	p := filepath.Join(root, ".harness", "metrics.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	mImpl   = `{"time":"2026-12-25T10:00:01Z","task":"P1-01","role":"impl","status":"done","gate_rejections":1}`
	mReview = `{"time":"2026-12-25T10:05:00Z","task":"P1-01","role":"review","verdict":"request_changes","findings":{"major":2,"nit":1},"gate_rejections":0}`
	mOther  = `{"time":"2026-12-25T11:00:00Z","task":"P1-02","role":"impl","status":"needs_design","gate_rejections":3}`
)

func TestMetricsTable(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, "# plan\n")
	writeMetrics(t, root, mImpl, mReview, mOther, "", "{broken")
	if code := c.run([]string{"metrics"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	got := out.String()
	for _, want := range []string{"P1-01", "P1-02", "request_changes", "0/2/0/1", "needs_design", "2026-12-25T10:05:00Z",
		"impl    runs=2", "gate_rejections=4", "review  runs=1", "findings(B/M/m/n)=0/2/0/1"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(errw.String(), "line 5") {
		t.Errorf("a malformed line should be reported as a warning: %q", errw)
	}
}

func TestMetricsFilterAndJSON(t *testing.T) {
	c, out, _, root := newEnvCLI(t, "# plan\n")
	writeMetrics(t, root, mImpl, mReview, mOther)
	if code := c.run([]string{"metrics", "--task", "P1-01", "--json"}); code != 0 {
		t.Fatal(code)
	}
	var got struct {
		Records []metricRecord
		Totals  map[string]roleStat
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Records) != 2 || got.Totals["impl"].GateRejections != 1 || got.Totals["review"].Findings["major"] != 2 {
		t.Errorf("got %+v", got)
	}
	out.Reset()
	c.run([]string{"metrics", "--task", "P1-02", "--role", "review"})
	if !strings.Contains(out.String(), "no recorded runs") {
		t.Errorf("empty filter result: %q", out)
	}
}

func TestMetricsNoFile(t *testing.T) {
	c, out, _, _ := newEnvCLI(t, "# plan\n")
	if code := c.run([]string{"metrics"}); code != 0 || !strings.Contains(out.String(), "no recorded runs") {
		t.Errorf("code=%d out=%q", code, out)
	}
}
