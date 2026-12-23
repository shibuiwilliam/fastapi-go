package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

const metricsUsage = `usage: harness metrics [--task ID] [--role R] [--json]

Summarizes .harness/metrics.jsonl: one line per recorded run (task, role,
status or verdict, findings by severity, number of gate rejections, time),
followed by totals per role.
`

// metricRecord is one line of .harness/metrics.jsonl (written by "report record").
type metricRecord struct {
	Time           string         `json:"time"`
	Task           string         `json:"task"`
	Role           string         `json:"role"`
	Status         string         `json:"status,omitempty"`
	Verdict        string         `json:"verdict,omitempty"`
	Findings       map[string]int `json:"findings,omitempty"`
	GateRejections int            `json:"gate_rejections"`
}

// appendMetric appends one record with a single O_APPEND write.
func appendMetric(root string, r metricRecord) error {
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(harnessDir(root), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(metricsPath(root), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// readMetrics reads all records; malformed lines are reported through warn.
func readMetrics(root string, warn func(line int, err error)) ([]metricRecord, error) {
	f, err := os.Open(metricsPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []metricRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r metricRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			warn(n, err)
			continue
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

func (c *cli) metricsCmd(args []string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(c.out, metricsUsage)
		return 0
	}
	f := c.newCmdFlags("metrics")
	task := f.String("task", "", "only this task")
	role := f.String("role", "", "only this role")
	asJSON := f.Bool("json", false, "JSON output")
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) > 0 {
		return c.cmdErr("metrics", "unexpected argument %q", pos[0])
	}
	root, err := c.rootDir()
	if err != nil {
		return c.failf("metrics", "%v", err)
	}
	all, err := readMetrics(root, func(line int, err error) {
		fmt.Fprintf(c.err, "harness metrics: warning: %s line %d: %v\n", metricsPath(root), line, err)
	})
	if err != nil {
		return c.failf("metrics", "%v", err)
	}
	var recs []metricRecord
	for _, r := range all {
		if (*task == "" || r.Task == *task) && (*role == "" || r.Role == *role) {
			recs = append(recs, r)
		}
	}
	totals := summarizeMetrics(recs)
	if *asJSON {
		c.writeJSON(struct {
			Records []metricRecord      `json:"records"`
			Totals  map[string]roleStat `json:"totals"`
		}{nonNilRecs(recs), totals})
		return 0
	}
	if len(recs) == 0 {
		fmt.Fprintln(c.out, "no recorded runs")
		return 0
	}
	fmt.Fprintf(c.out, "%-20s %-8s %-7s %-16s %-23s %s\n", "time", "task", "role", "status/verdict", "findings(B/M/m/n)", "gate")
	for _, r := range recs {
		fmt.Fprintf(c.out, "%-20s %-8s %-7s %-16s %-23s %-5d\n", r.Time, r.Task, r.Role,
			firstNonEmpty(r.Status, r.Verdict), findingsString(r.Findings), r.GateRejections)
	}
	roles := make([]string, 0, len(totals))
	for r := range totals {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	fmt.Fprintln(c.out, "\ntotals:")
	for _, r := range roles {
		t := totals[r]
		fmt.Fprintf(c.out, "  %-7s runs=%d findings(B/M/m/n)=%d/%d/%d/%d gate_rejections=%d  %s\n", r, t.Runs,
			t.Findings["blocker"], t.Findings["major"], t.Findings["minor"], t.Findings["nit"], t.GateRejections, outcomesString(t.Outcomes))
	}
	return 0
}

func nonNilRecs(r []metricRecord) []metricRecord {
	if r == nil {
		return []metricRecord{}
	}
	return r
}

// roleStat is the per-role total shown by "harness metrics".
type roleStat struct {
	Runs           int            `json:"runs"`
	Outcomes       map[string]int `json:"outcomes"` // status or verdict -> count
	Findings       map[string]int `json:"findings"`
	GateRejections int            `json:"gate_rejections"`
}

func summarizeMetrics(recs []metricRecord) map[string]roleStat {
	out := map[string]roleStat{}
	for _, r := range recs {
		s, ok := out[r.Role]
		if !ok {
			s = roleStat{Outcomes: map[string]int{}, Findings: map[string]int{}}
		}
		s.Runs++
		s.Outcomes[firstNonEmpty(r.Status, r.Verdict, "?")]++
		for sev, n := range r.Findings {
			s.Findings[sev] += n
		}
		s.GateRejections += r.GateRejections
		out[r.Role] = s
	}
	return out
}

func findingsString(m map[string]int) string {
	if len(m) == 0 {
		return "-"
	}
	parts := make([]string, len(severityList))
	for i, s := range severityList {
		parts[i] = fmt.Sprint(m[s])
	}
	return strings.Join(parts, "/")
}

func outcomesString(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, m[k])
	}
	return strings.Join(parts, " ")
}
