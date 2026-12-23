package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "update golden files")

func readFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "plan_basic.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create)", err)
	}
	if string(want) != got {
		t.Errorf("%s mismatch (run with -update to accept)\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

func TestParseFixtureGolden(t *testing.T) {
	p := ParsePlan(readFixture(t))
	if len(p.Problems) != 0 {
		t.Fatalf("problems: %v", p.Problems)
	}
	type task struct {
		ID, Title, Status, Phase, Agent, Deps, Note, DoneDate string
		Agents                                                []string
		Line, End                                             int
	}
	dump := struct {
		Tasks       []task
		Summary     []*PhaseRow
		Total       *TotalRow
		Milestones  []*Milestone
		Decisions   []*Decision
		LastUpdated *LastUpdated
	}{Summary: p.Summary, Total: p.Total, Milestones: p.Milestones, Decisions: p.Decisions, LastUpdated: p.LastUpdated}
	for _, tk := range p.Tasks {
		dump.Tasks = append(dump.Tasks, task{tk.ID, tk.Title, tk.Status.String(), tk.Phase, tk.AgentRaw, tk.DepsRaw, tk.Note, tk.DoneDate(), tk.Agents(), tk.Line + 1, tk.End})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(dump); err != nil {
		t.Fatal(err)
	}
	golden(t, "plan_basic.parsed.golden.json", buf.String())
}

func TestRoundTrip(t *testing.T) {
	text := readFixture(t)
	if got := ParsePlan(text).String(); got != text {
		t.Error("ParsePlan(text).String() != text")
	}
	noNL := strings.TrimSuffix(text, "\n")
	if got := ParsePlan(noNL).String(); got != noNL {
		t.Error("round trip without trailing newline failed")
	}
}

func TestLintFixtureClean(t *testing.T) {
	if issues := ParsePlan(readFixture(t)).Lint(); len(issues) != 0 {
		t.Fatalf("unexpected issues: %v", issues)
	}
}

func TestLintDetects(t *testing.T) {
	base := readFixture(t)
	tests := []struct {
		name    string
		mutate  func(string) string
		want    string // substring of an error (or warning when warn is set)
		warning bool
	}{
		{"duplicate id", func(s string) string {
			return strings.Replace(s, "**P0-02** Makefile", "**P0-01** Makefile", 1)
		}, "duplicate task ID P0-01", false},
		{"unknown dep", func(s string) string {
			return strings.Replace(s, "deps: P0-02 — agent: `impl`\n  - 内容: 型を作る", "deps: P9-99 — agent: `impl`\n  - 内容: 型を作る", 1)
		}, "unknown task P9-99", false},
		{"bad range", func(s string) string { return strings.Replace(s, "P1-01〜P1-02", "P1-02〜P1-01", 1) }, "reversed", false},
		{"unknown milestone", func(s string) string { return strings.Replace(s, ", M0 —", ", M7 —", 1) }, "unknown milestone M7", false},
		{"cycle", func(s string) string {
			return strings.Replace(s, "**P0-01** 骨格 — deps: なし", "**P0-01** 骨格 — deps: P0-02", 1)
		}, "dependency cycle: P0-01 -> P0-02 -> P0-01", false},
		{"self dep", func(s string) string { return strings.Replace(s, "deps: P1-01 — agent", "deps: P1-02 — agent", 1) }, "depends on itself", false},
		{"bad agent", func(s string) string { return strings.Replace(s, "agent: `design`", "agent: `review`", 1) }, `invalid agent "review"`, false},
		{"summary count", func(s string) string {
			return strings.Replace(s, "| P0 | 基盤 | M0 | 1 / 3 | 着手中 |", "| P0 | 基盤 | M0 | 2 / 3 | 着手中 |", 1)
		}, "P0 says 2 / 3 but tasks give 1 / 3", false},
		{"summary state", func(s string) string {
			return strings.Replace(s, "| P1 | ライブラリ | M1 | 0 / 3 | 未着手 |", "| P1 | ライブラリ | M1 | 0 / 3 | 完了 |", 1)
		}, `state is "完了" but should be "未着手"`, false},
		{"summary total", func(s string) string { return strings.Replace(s, "**1 / 8**", "**1 / 9**", 1) }, "total says 1 / 9", false},
		{"missing phase row", func(s string) string {
			return strings.Replace(s, "| P1 | ライブラリ | M1 | 0 / 3 | 未着手 |\n", "", 1)
		}, "phase P1 has tasks but no row", false},
		{"done without date", func(s string) string {
			return strings.Replace(s, "（2026-12-19 完了。メモ（括弧入り）あり）", "", 1)
		}, "no completion date", false},
		{"malformed task", func(s string) string {
			return strings.Replace(s, "— deps: P0-01 — agent: `impl`\n  - 内容: ターゲット", "— agent: `impl`\n  - 内容: ターゲット", 1)
		}, "malformed task line", false},
		{"bad decision date", func(s string) string {
			return strings.Replace(s, "| D-001 | 2026-12-19 |", "| D-001 | 2026-13-19 |", 1)
		}, "invalid date", false},
		{"duplicate decision", func(s string) string { return strings.Replace(s, "| D-002 |", "| D-001 |", 1) }, "duplicate decision ID D-001", false},
		{"blocked without reason", func(s string) string { return strings.Replace(s, "- [ ] **P0-02**", "- [!] **P0-02**", 1) }, "needs a reason", false},
		{"missing DoD", func(s string) string {
			return strings.Replace(s, "  - DoD: 動く。\n- [ ] **P0-03**", "- [ ] **P0-03**", 1)
		}, `missing "DoD"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mut := tt.mutate(base)
			if mut == base {
				t.Fatal("mutation did not change the fixture")
			}
			issues := ParsePlan(mut).Lint()
			for _, i := range issues {
				if strings.Contains(i.Msg, tt.want) && i.Warning == tt.warning {
					return
				}
			}
			t.Errorf("no issue containing %q (warning=%v); got %v", tt.want, tt.warning, issues)
		})
	}
}

func TestDepExpansion(t *testing.T) {
	p := ParsePlan(readFixture(t))
	tests := []struct {
		tok  string
		want []string
		err  string
	}{
		{"P0-02", []string{"P0-02"}, ""},
		{"P1-01〜P1-02", []string{"P1-01", "P1-02"}, ""},
		{"P0-*", []string{"P0-01", "P0-02", "P0-03"}, ""},
		{"M0", []string{"P0-01", "P0-02", "P0-03", "PH-01", "PH-02"}, ""},
		{"M1", []string{"P0-01", "P0-02", "P0-03", "PH-01", "PH-02", "P1-01", "P1-02", "P1-03"}, ""},
		{"P7-*", nil, "matches no task"},
		{"banana", nil, "unrecognized"},
	}
	for _, tt := range tests {
		got, err := p.ExpandDep(tt.tok)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%s: err = %v, want %q", tt.tok, err, tt.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, %v; want %v", tt.tok, got, err, tt.want)
		}
	}
	if got := DepTokens("P3-04、P1-01，P2-02"); !reflect.DeepEqual(got, []string{"P3-04", "P1-01", "P2-02"}) {
		t.Errorf("DepTokens full-width separators: %v", got)
	}
	if got := DepTokens("なし"); got != nil {
		t.Errorf("DepTokens(なし) = %v", got)
	}
}

func ids(ts []*Task) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

func TestReadyAndParallel(t *testing.T) {
	p := ParsePlan(readFixture(t))
	ready := p.Ready()
	if got, want := ids(ready), []string{"P0-02", "PH-01", "PH-02"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ready = %v, want %v", got, want)
	}
	// PH-01 is agent main: excluded from parallel candidates; PH-02 takes its phase slot.
	if got, want := ids(p.ParallelCandidates(ready)), []string{"P0-02", "PH-02"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parallel = %v, want %v", got, want)
	}
	// A task in progress occupies its phase.
	q, _, err := p.SetStatus("P0-02", StatusDoing, SetOptions{Date: "2026-12-21"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(q.Ready()), []string{"PH-01", "PH-02"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ready after doing = %v, want %v", got, want)
	}
	if got, want := ids(q.ParallelCandidates(q.Ready())), []string{"PH-02"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parallel after doing = %v, want %v", got, want)
	}
}

func TestDroppedDependencyIsSatisfied(t *testing.T) {
	p := ParsePlan(readFixture(t))
	q, _, err := p.SetStatus("P0-01", StatusDropped, SetOptions{Date: "2026-12-21", Note: "not needed"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(ids(q.Ready()), "P0-02") {
		t.Errorf("P0-02 should be ready when its dependency is dropped: %v", ids(q.Ready()))
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type step struct {
	id    string
	to    Status
	note  string
	date  string
	force bool
}

func TestSetGolden(t *testing.T) {
	tests := []struct {
		name  string
		steps []step
	}{
		{"doing", []step{{id: "P0-02", to: StatusDoing, date: "2026-12-21"}}},
		{"done_merges_last_updated", []step{
			{id: "P0-02", to: StatusDoing, date: "2026-12-20"},
			{id: "P0-02", to: StatusDone, date: "2026-12-20"},
		}},
		{"done_two_same_day", []step{
			{id: "P0-02", to: StatusDone, date: "2026-12-20", note: "検証済み"},
			{id: "PH-01", to: StatusDone, date: "2026-12-20"},
		}},
		{"done_keeps_existing_note", []step{{id: "P0-03", to: StatusDone, date: "2026-12-22", force: true}}},
		{"phase_complete", []step{
			{id: "PH-01", to: StatusDone, date: "2026-12-21"},
			{id: "PH-02", to: StatusDone, date: "2026-12-21"},
		}},
		{"reopen", []step{{id: "P0-01", to: StatusTodo, date: "2026-12-21"}}},
		// Intent: the reason of a blocked task is removed as a whole once the
		// task leaves the blocked state; only the state change itself remains.
		{"blocked_then_doing", []step{
			{id: "P0-02", to: StatusBlocked, date: "2026-12-21", note: "waiting for lint config"},
			{id: "P0-02", to: StatusDoing, date: "2026-12-22"},
		}},
		{"dropped", []step{{id: "P1-02", to: StatusDropped, date: "2026-12-21", note: "superseded"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := ParsePlan(readFixture(t))
			for _, s := range tt.steps {
				q, _, err := p.SetStatus(s.id, s.to, SetOptions{Date: s.date, Note: s.note, Force: s.force})
				if err != nil {
					t.Fatalf("%s -> %s: %v", s.id, s.to, err)
				}
				p = q
			}
			out := p.String()
			golden(t, "set_"+tt.name+".golden.md", out)
			// Whatever `set` produces must be self-consistent.
			if issues := ParsePlan(out).Lint(); HasErrors(issues) {
				t.Errorf("lint errors after set: %v", issues)
			}
		})
	}
}

func TestSetDoesNotMutateReceiver(t *testing.T) {
	text := readFixture(t)
	p := ParsePlan(text)
	if _, _, err := p.SetStatus("P0-02", StatusDone, SetOptions{Date: "2026-12-21"}); err != nil {
		t.Fatal(err)
	}
	if p.String() != text {
		t.Error("SetStatus modified the receiver")
	}
}

func TestSetNoOpAndErrors(t *testing.T) {
	p := ParsePlan(readFixture(t))
	opt := SetOptions{Date: "2026-12-21"}
	if q, changed, err := p.SetStatus("P0-01", StatusDone, opt); err != nil || changed || q.String() != p.String() {
		t.Errorf("done->done without note: changed=%v err=%v", changed, err)
	}
	tests := []struct {
		name string
		id   string
		to   Status
		opt  SetOptions
		want string
	}{
		{"unknown", "P9-99", StatusDone, opt, "unknown task"},
		{"unmet deps", "P0-03", StatusDoing, opt, "unfinished dependencies: PH-01"},
		{"blocked needs note", "P0-02", StatusBlocked, opt, "--note"},
		{"dropped needs note", "P0-02", StatusDropped, opt, "--note"},
		{"bad date", "P0-02", StatusDone, SetOptions{Date: "yesterday"}, "invalid date"},
	}
	for _, tt := range tests {
		_, _, err := p.SetStatus(tt.id, tt.to, tt.opt)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
	if _, _, err := p.SetStatus("P0-03", StatusDoing, SetOptions{Date: "2026-12-21", Force: true}); err != nil {
		t.Errorf("--force should allow doing: %v", err)
	}
}

// newTestCLI returns a cli writing to buffers, with a fixed clock, over a
// temporary copy of the fixture (the real PLAN.md is never touched).
func newTestCLI(t *testing.T) (c *cli, out, errw *bytes.Buffer, planPath string) {
	t.Helper()
	dir := t.TempDir()
	planPath = filepath.Join(dir, "PLAN.md")
	if err := os.WriteFile(planPath, []byte(readFixture(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errw = &bytes.Buffer{}, &bytes.Buffer{}
	c = &cli{
		out: out, err: errw,
		now:    func() time.Time { return time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local) },
		getenv: func(string) string { return "" },
		getwd:  func() (string, error) { return dir, nil },
	}
	return c, out, errw, planPath
}

func TestCLISetAndQuery(t *testing.T) {
	c, out, errw, path := newTestCLI(t)
	run := func(args ...string) int {
		out.Reset()
		errw.Reset()
		return c.run(args)
	}

	if code := run("plan", "lint"); code != 0 {
		t.Fatalf("lint: %d %s", code, errw)
	}
	// Flags after positionals; plan found by walking up from the cwd.
	if code := run("plan", "set", "P0-02", "done", "--note", "ok"); code != 0 {
		t.Fatalf("set: %d %s", code, errw)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{
		"- [x] **P0-02** Makefile — deps: P0-01 — agent: `impl`（2026-12-25 完了。ok）",
		"| P0 | 基盤 | M0 | 2 / 3 | 着手中 |",
		"**2 / 8**",
		"- 最終更新: 2026-12-25（P0-02 完了）",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PLAN.md missing %q", want)
		}
	}
	if code := run("plan", "lint"); code != 0 {
		t.Errorf("lint after set: %d %s", code, errw)
	}

	if code := run("plan", "list", "--status", "done"); code != 0 || out.String() != "[x] P0-01   impl       骨格\n[x] P0-02   impl       Makefile\n" {
		t.Errorf("list --status done: %d %q", code, out)
	}
	if code := run("plan", "list", "--agent", "docs", "--phase", "PH"); code != 0 || !strings.Contains(out.String(), "PH-02") || strings.Contains(out.String(), "P0-") {
		t.Errorf("list --agent docs --phase PH: %d %q", code, out)
	}

	if code := run("plan", "next", "--json"); code != 0 {
		t.Fatalf("next: %d %s", code, errw)
	}
	var next struct {
		Ready []struct{ ID string } `json:"ready"`
	}
	if err := json.Unmarshal(out.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range next.Ready {
		got = append(got, r.ID)
	}
	if want := []string{"PH-01", "PH-02", "P1-01"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ready = %v, want %v", got, want)
	}

	if code := run("plan", "show", "P0-03"); code != 0 || !strings.Contains(out.String(), "unmet: PH-01") || !strings.Contains(out.String(), "  - DoD: 文書がある。") {
		t.Errorf("show: %d %q", code, out)
	}
	if code := run("plan", "show", "D-002"); code != 0 || !strings.Contains(out.String(), "別のこと<br>二行目") {
		t.Errorf("show decision: %d %q", code, out)
	}
	if code := run("plan", "summary"); code != 0 || !strings.Contains(out.String(), "Total  2 / 8") {
		t.Errorf("summary: %d %q", code, out)
	}

	// Errors: exit codes and messages.
	if code := run("plan", "set", "P0-03", "doing"); code != 1 || !strings.Contains(errw.String(), "unfinished dependencies") {
		t.Errorf("set with unmet deps: %d %q", code, errw)
	}
	if code := run("plan", "set", "P0-03", "wip"); code != 2 {
		t.Errorf("set with bad state: %d", code)
	}
	if code := run("plan", "frobnicate"); code != 2 {
		t.Errorf("unknown plan command: %d", code)
	}
	if code := run("bogus"); code != 2 {
		t.Errorf("unknown command: %d", code)
	}
}

func TestCLIDryRunDoesNotWrite(t *testing.T) {
	c, out, _, path := newTestCLI(t)
	before, _ := os.ReadFile(path)
	if code := c.run([]string{"plan", "set", "P0-02", "doing", "--dry-run"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("--dry-run modified the file")
	}
	if !strings.Contains(out.String(), "+- [~] **P0-02**") {
		t.Errorf("dry-run output: %q", out)
	}
}

func TestCLILintFailureExitCode(t *testing.T) {
	c, _, errw, path := newTestCLI(t)
	bad := strings.Replace(readFixture(t), "**1 / 8**", "**5 / 8**", 1)
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := c.run([]string{"plan", "lint"}); code != 1 || !strings.Contains(errw.String(), "total says 5 / 8") {
		t.Errorf("lint on bad plan: %d %q", code, errw)
	}
}

// Intent: on a day that already lists completions, starting, reopening,
// blocking or dropping a task must not overwrite that completion history.
func TestLastUpdatedKeepsCompletionList(t *testing.T) {
	const want = "- 最終更新: 2026-12-20（A-01 完了）"
	tests := []struct {
		id   string
		to   Status
		note string
	}{
		{"P0-02", StatusDoing, ""},
		{"P0-01", StatusTodo, ""},
		{"P0-02", StatusBlocked, "waiting"},
		{"P1-02", StatusDropped, "x"},
	}
	for _, tt := range tests {
		q, _, err := ParsePlan(readFixture(t)).SetStatus(tt.id, tt.to, SetOptions{Date: "2026-12-20", Note: tt.note})
		if err != nil {
			t.Fatalf("%s -> %s: %v", tt.id, tt.to, err)
		}
		if got := q.Lines[q.LastUpdated.Line]; got != want {
			t.Errorf("%s -> %s: 最終更新 = %q, want %q", tt.id, tt.to, got, want)
		}
	}
	// On another day the line describes that day's change.
	q, _, err := ParsePlan(readFixture(t)).SetStatus("P0-02", StatusBlocked, SetOptions{Date: "2026-12-21", Note: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Lines[q.LastUpdated.Line]; got != "- 最終更新: 2026-12-21（P0-02 ブロック）" {
		t.Errorf("next-day 最終更新 = %q", got)
	}
}

// Intent: a blocked / dropped reason lives and dies with its state, while
// remarks written before it (here "並列可") survive every transition.
func TestReasonRemovedWhenLeavingState(t *testing.T) {
	p := ParsePlan(readFixture(t))
	note := func(p *Plan) string { return p.Task("P0-03").Note }
	steps := []struct {
		to       Status
		note     string
		wantNote string
	}{
		{StatusBlocked, "waiting", "並列可。ブロック: waiting"},
		{StatusBlocked, "more", "並列可。ブロック: waiting。more"}, // same state: the reason grows
		{StatusDropped, "obsolete", "並列可。取りやめ: obsolete"}, // old reason is replaced
		{StatusDoing, "", "並列可"},
		{StatusBlocked, "again", "並列可。ブロック: again"},
		{StatusTodo, "", "並列可"},
		{StatusDone, "", "2026-12-22 完了。並列可"},
	}
	for i, s := range steps {
		q, _, err := p.SetStatus("P0-03", s.to, SetOptions{Date: "2026-12-22", Note: s.note, Force: true})
		if err != nil {
			t.Fatalf("step %d (%s): %v", i, s.to, err)
		}
		if got := note(q); got != s.wantNote {
			t.Fatalf("step %d (%s): note = %q, want %q", i, s.to, got, s.wantNote)
		}
		if issues := q.Lint(); HasErrors(issues) {
			t.Fatalf("step %d: lint errors %v", i, issues)
		}
		p = q
	}
}

func TestWriteFileAtomicKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(realDir, "PLAN.md")
	link := filepath.Join(dir, "PLAN.md")
	if err := os.WriteFile(target, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := writeFileAtomic(link, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link was replaced by a regular file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new\n" {
		t.Errorf("target content = %q", b)
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o640 {
		t.Errorf("target mode = %v, want 0640", st.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(realDir, ".plan-*")); len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}
