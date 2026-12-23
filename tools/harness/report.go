package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const reportUsage = `usage: harness report <command> [flags]

commands:
  record   [--file PATH] [--task ID] [--gate-rejections N]
                       extract the last harness-report block from PATH (or stdin), validate it,
                       save .harness/runs/<ID>/NNN-<role>-report.json and append a line to
                       .harness/metrics.jsonl
  validate [--file PATH] [--task ID]
                       extract and validate only (exit 1 with the reasons on stderr)
  show     <ID> [--role R] [--all] [--json]
                       print the latest recorded report of a task (--all: every report)

The schema is CLAUDE.md section 16.6.
`

// Report is the author-side report (roles design, impl, test, docs).
type Report struct {
	Task            string       `json:"task"`
	Role            string       `json:"role"`
	Status          string       `json:"status"`
	Summary         string       `json:"summary"`
	FilesChanged    []string     `json:"files_changed"`
	Tests           []TestResult `json:"tests"`
	CompatNotes     []string     `json:"compat_notes"`
	DecisionsNeeded []string     `json:"decisions_needed"`
	Followups       []string     `json:"followups"`
}

// TestResult is one executed test command.
type TestResult struct {
	Cmd    string `json:"cmd"`
	Result string `json:"result"`
}

// ReviewReport is the review report (role review).
type ReviewReport struct {
	Task     string    `json:"task"`
	Role     string    `json:"role"`
	Verdict  string    `json:"verdict"`
	Findings []Finding `json:"findings"`
}

// Finding is one review finding.
type Finding struct {
	Severity        string `json:"severity"`
	File            string `json:"file"`
	Line            int    `json:"line"`
	Summary         string `json:"summary"`
	FailureScenario string `json:"failure_scenario"`
	Ref             string `json:"ref"`
}

// parsedReport is the result of extracting and validating one block.
type parsedReport struct {
	Raw    []byte // the JSON text of the block
	Task   string
	Role   string
	Status string // author roles
	// FilesChanged is the files_changed list of an author report.
	FilesChanged []string
	// Verdict and finding counts apply to the review role.
	Verdict  string
	Findings map[string]int
}

var (
	fenceOpenRe  = regexp.MustCompile("^[ \t]*(`{3,}|~{3,})[ \t]*harness-report[ \t]*$")
	authorRoles  = map[string]bool{"design": true, "impl": true, "test": true, "docs": true}
	statuses     = map[string]bool{"done": true, "blocked": true, "needs_design": true, "failed": true}
	verdicts     = map[string]bool{"approve": true, "request_changes": true}
	severities   = map[string]bool{"blocker": true, "major": true, "minor": true, "nit": true}
	testResults  = map[string]bool{"pass": true, "fail": true}
	severityList = []string{"blocker", "major", "minor", "nit"}
)

// extractReportBlock returns the JSON text of the last ```harness-report block.
func extractReportBlock(text string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var last []string
	found := false
	for i := 0; i < len(lines); i++ {
		m := fenceOpenRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		fence := m[1]
		j := i + 1
		var body []string
		closed := false
		for ; j < len(lines); j++ {
			if t := strings.TrimSpace(lines[j]); strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				closed = true
				break
			}
			body = append(body, lines[j])
		}
		if !closed {
			return "", fmt.Errorf("harness-report block starting at line %d is not closed", i+1)
		}
		last, found = body, true
		i = j
	}
	if !found {
		return "", fmt.Errorf("no ```harness-report block found")
	}
	return strings.Join(last, "\n"), nil
}

// decodeJSON decodes exactly one JSON value into v. Anything but whitespace
// after it (a second value, a stray "}" or "]") is an error. Unknown fields are allowed.
func decodeJSON(raw string, v any) error {
	dec := json.NewDecoder(strings.NewReader(raw))
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected data after the JSON object")
	}
	return nil
}

// parseReport validates the JSON text of a report. All problems are returned.
func parseReport(raw string) (*parsedReport, []string) {
	var head struct {
		Task string `json:"task"`
		Role string `json:"role"`
	}
	if err := decodeJSON(raw, &head); err != nil {
		return nil, []string{fmt.Sprintf("invalid JSON: %v", err)}
	}
	var probs []string
	add := func(format string, args ...any) { probs = append(probs, fmt.Sprintf(format, args...)) }
	if !taskIDRe.MatchString(head.Task) {
		add("task: %q is not a task ID (e.g. P1-03)", head.Task)
	}
	pr := &parsedReport{Raw: []byte(raw), Task: head.Task, Role: head.Role}
	switch {
	case head.Role == "review":
		var r ReviewReport
		if err := decodeJSON(raw, &r); err != nil {
			return nil, append(probs, fmt.Sprintf("invalid review report: %v", err))
		}
		probs = append(probs, validateReview(&r)...)
		pr.Verdict = r.Verdict
		pr.Findings = map[string]int{}
		for _, f := range r.Findings {
			pr.Findings[f.Severity]++
		}
	case authorRoles[head.Role]:
		var r Report
		if err := decodeJSON(raw, &r); err != nil {
			return nil, append(probs, fmt.Sprintf("invalid report: %v", err))
		}
		probs = append(probs, validateAuthor(&r)...)
		pr.Status = r.Status
		pr.FilesChanged = r.FilesChanged
	default:
		add("role: %q must be one of design, impl, test, docs, review", head.Role)
	}
	if len(probs) > 0 {
		return pr, probs
	}
	return pr, nil
}

func validateAuthor(r *Report) []string {
	var probs []string
	add := func(format string, args ...any) { probs = append(probs, fmt.Sprintf(format, args...)) }
	if !statuses[r.Status] {
		add("status: %q must be one of done, blocked, needs_design, failed", r.Status)
	}
	if strings.TrimSpace(r.Summary) == "" {
		add("summary: must not be empty")
	}
	for i, t := range r.Tests {
		if strings.TrimSpace(t.Cmd) == "" {
			add("tests[%d].cmd: must not be empty", i)
		}
		if !testResults[t.Result] {
			add("tests[%d].result: %q must be pass or fail", i, t.Result)
		}
	}
	if len(r.DecisionsNeeded) > 0 && r.Status != "needs_design" {
		add("decisions_needed is not empty, so status must be needs_design (got %q)", r.Status)
	}
	return probs
}

func validateReview(r *ReviewReport) []string {
	var probs []string
	add := func(format string, args ...any) { probs = append(probs, fmt.Sprintf(format, args...)) }
	if !verdicts[r.Verdict] {
		add("verdict: %q must be approve or request_changes", r.Verdict)
	}
	blocking := 0
	for i, f := range r.Findings {
		if !severities[f.Severity] {
			add("findings[%d].severity: %q must be one of blocker, major, minor, nit", i, f.Severity)
		}
		if f.Severity == "blocker" || f.Severity == "major" {
			blocking++
		}
		if strings.TrimSpace(f.Summary) == "" {
			add("findings[%d].summary: must not be empty", i)
		}
		if f.Line < 0 {
			add("findings[%d].line: must not be negative", i)
		}
	}
	if blocking > 0 && r.Verdict != "request_changes" {
		add("%d blocker/major finding(s) present, so verdict must be request_changes (got %q)", blocking, r.Verdict)
	}
	return probs
}

func (c *cli) reportCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.err, reportUsage)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(c.out, reportUsage)
		return 0
	case "record":
		return c.reportRecord(args[1:], true)
	case "validate":
		return c.reportRecord(args[1:], false)
	case "show":
		return c.reportShow(args[1:])
	}
	fmt.Fprintf(c.err, "harness report: unknown command %q\n\n%s", args[0], reportUsage)
	return 2
}

// loadReport reads, extracts and validates a report from --file or stdin.
func (c *cli) loadReport(cmd, file, wantTask string) (*parsedReport, bool) {
	data, err := c.readInput(file)
	if err != nil {
		c.failf(cmd, "%v", err)
		return nil, false
	}
	block, err := extractReportBlock(string(data))
	if err != nil {
		c.failf(cmd, "%v", err)
		return nil, false
	}
	pr, probs := parseReport(block)
	if wantTask != "" && pr != nil && pr.Task != wantTask {
		probs = append(probs, fmt.Sprintf("task: report is for %q but %q was expected", pr.Task, wantTask))
	}
	if len(probs) > 0 {
		fmt.Fprintf(c.err, "harness %s: invalid harness-report:\n", cmd)
		for _, p := range probs {
			fmt.Fprintf(c.err, "  - %s\n", p)
		}
		return nil, false
	}
	return pr, true
}

func (c *cli) reportRecord(args []string, record bool) int {
	cmd := "report validate"
	if record {
		cmd = "report record"
	}
	f := c.newCmdFlags(cmd)
	file := f.String("file", "", "read the agent output from this file (default: stdin)")
	task := f.String("task", "", "expected task ID (also accepted as a positional argument)")
	rejections := f.Int("gate-rejections", 0, "number of times the gate sent this run back (recorded in metrics)")
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) > 1 {
		return c.cmdErr(cmd, "at most one task ID may be given")
	}
	if len(pos) == 1 {
		*task = pos[0]
	}
	pr, ok := c.loadReport(cmd, *file, *task)
	if !ok {
		return 1
	}
	if !record {
		fmt.Fprintf(c.out, "ok: %s %s %s\n", pr.Task, pr.Role, firstNonEmpty(pr.Status, pr.Verdict))
		return 0
	}
	root, err := c.rootDir()
	if err != nil {
		return c.failf(cmd, "%v", err)
	}
	path, err := c.recordReport(root, pr, *rejections)
	if err != nil {
		return c.failf(cmd, "%v", err)
	}
	fmt.Fprintf(c.out, "recorded %s (%s %s)\n", path, pr.Role, firstNonEmpty(pr.Status, pr.Verdict))
	return 0
}

// recordReport saves a validated report as .harness/runs/<task>/NNN-<role>-report.json
// and appends a line to .harness/metrics.jsonl. It returns the path of the saved file.
func (c *cli) recordReport(root string, pr *parsedReport, rejections int) (string, error) {
	runs, err := listRuns(root, pr.Task)
	if err != nil {
		return "", err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, pr.Raw, "", "  "); err != nil {
		return "", err
	}
	pretty.WriteByte('\n')
	dir := runDir(root, pr.Task)
	path := ""
	if seq, paired := pairedSeq(runs, pr.Role); paired {
		// Take the number of the matching brief; never overwrite another report.
		path, err = createExcl(dir, seqName(seq, pr.Role, "report.json"), pretty.Bytes())
		if errors.Is(err, os.ErrExist) {
			path, err = "", nil
		}
	}
	if path == "" {
		var seq int
		var release func()
		if seq, release, err = reserveSeq(dir); err == nil {
			defer release()
			path, err = createExcl(dir, seqName(seq, pr.Role, "report.json"), pretty.Bytes())
		}
	}
	if err != nil {
		return "", err
	}
	rec := metricRecord{
		Time: c.now().Format("2006-01-02T15:04:05Z07:00"), Task: pr.Task, Role: pr.Role,
		Status: pr.Status, Verdict: pr.Verdict, Findings: pr.Findings, GateRejections: rejections,
	}
	if err := appendMetric(root, rec); err != nil {
		return "", err
	}
	return path, nil
}

// pairedSeq returns the number of the newest brief of the role if it has no
// report yet.
func pairedSeq(runs []runEntry, role string) (int, bool) {
	hasReport := map[int]bool{}
	for _, r := range runs {
		if r.Kind == "report.json" && r.Role == role {
			hasReport[r.Seq] = true
		}
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if r := runs[i]; r.Kind == "brief.md" && r.Role == role {
			return r.Seq, !hasReport[r.Seq]
		}
	}
	return 0, false
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func (c *cli) reportShow(args []string) int {
	f := c.newCmdFlags("report show")
	role := f.String("role", "", "only reports of this role")
	all := f.Bool("all", false, "show every report, oldest first")
	asJSON := f.Bool("json", false, "print the raw JSON")
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) != 1 || !taskIDRe.MatchString(pos[0]) {
		return c.cmdErr("report show", "exactly one task ID is required")
	}
	root, err := c.rootDir()
	if err != nil {
		return c.failf("report show", "%v", err)
	}
	runs, err := listRuns(root, pos[0])
	if err != nil {
		return c.failf("report show", "%v", err)
	}
	var sel []runEntry
	for _, r := range runs {
		if r.Kind == "report.json" && (*role == "" || r.Role == *role) {
			sel = append(sel, r)
		}
	}
	if len(sel) == 0 {
		return c.failf("report show", "no recorded report for %s", pos[0])
	}
	if !*all {
		sel = sel[len(sel)-1:]
	}
	for i, r := range sel {
		data, err := os.ReadFile(filepath.Join(runDir(root, pos[0]), r.Name))
		if err != nil {
			return c.failf("report show", "%v", err)
		}
		if *asJSON {
			_, _ = c.out.Write(data)
			continue
		}
		if i > 0 {
			fmt.Fprintln(c.out)
		}
		c.printReport(r.Name, data)
	}
	return 0
}

func (c *cli) printReport(name string, data []byte) {
	fmt.Fprintf(c.out, "== %s\n", name)
	var head struct{ Role string }
	_ = json.Unmarshal(data, &head)
	if head.Role == "review" {
		var r ReviewReport
		if json.Unmarshal(data, &r) != nil {
			fmt.Fprintf(c.out, "%s", data)
			return
		}
		fmt.Fprintf(c.out, "%s review: %s (%d finding(s))\n", r.Task, r.Verdict, len(r.Findings))
		for _, f := range r.Findings {
			fmt.Fprintf(c.out, "  [%s] %s:%d %s\n", f.Severity, f.File, f.Line, f.Summary)
			if f.FailureScenario != "" {
				fmt.Fprintf(c.out, "      scenario: %s\n", f.FailureScenario)
			}
			if f.Ref != "" {
				fmt.Fprintf(c.out, "      ref: %s\n", f.Ref)
			}
		}
		return
	}
	var r Report
	if json.Unmarshal(data, &r) != nil {
		fmt.Fprintf(c.out, "%s", data)
		return
	}
	fmt.Fprintf(c.out, "%s %s: %s\n%s\n", r.Task, r.Role, r.Status, r.Summary)
	printList := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(c.out, "%s:\n", title)
		for _, it := range items {
			fmt.Fprintf(c.out, "  - %s\n", it)
		}
	}
	printList("files_changed", r.FilesChanged)
	if len(r.Tests) > 0 {
		fmt.Fprintln(c.out, "tests:")
		for _, t := range r.Tests {
			fmt.Fprintf(c.out, "  - [%s] %s\n", t.Result, t.Cmd)
		}
	}
	printList("compat_notes", r.CompatNotes)
	printList("decisions_needed", r.DecisionsNeeded)
	printList("followups", r.Followups)
}
