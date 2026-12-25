package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// splitDir is the split layout of testdata/plan_basic.md (docs/design/doc-structure.md
// section 5.2). TestSplitGolden regenerates it with -update.
var splitDir = filepath.Join("testdata", "split")

// readSplitTexts reads every file of the split fixture, keyed by path.
func readSplitTexts(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(splitDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(splitDir, p)
		m[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m) == 0 {
		t.Fatal("testdata/split is empty (run go test -update -run TestSplitGolden)")
	}
	return m
}

func splitFixture(t *testing.T) *Plan {
	t.Helper()
	texts := readSplitTexts(t)
	return ParsePlanFS("PLAN.md", texts["PLAN.md"], mapFS(texts))
}

// cloneTexts copies the file map so that a test can break it.
func cloneTexts(m map[string]string) map[string]string {
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func TestSplitGolden(t *testing.T) {
	files, err := splitPlan(ParsePlan(readFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.RemoveAll(splitDir); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			path := filepath.Join(splitDir, filepath.FromSlash(f.Path))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(f.Text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	have := readSplitTexts(t)
	var got []string
	for _, f := range files {
		got = append(got, f.Path)
		if want, ok := have[f.Path]; !ok || want != f.Text {
			t.Errorf("%s differs from testdata/split (run with -update to accept)\n--- want\n%s\n--- got\n%s", f.Path, want, f.Text)
		}
	}
	var want []string
	for p := range have {
		want = append(want, p)
	}
	sort.Strings(want)
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files: got %v, want %v", got, want)
	}
}

// TestSplitFixtureParse: the split layout parses to the same plan as the single
// file: same tasks (with their text) in the same order, same decisions.
func TestSplitFixtureParse(t *testing.T) {
	single := ParsePlan(readFixture(t))
	sp := splitFixture(t)
	if len(sp.Problems) != 0 {
		t.Fatalf("problems: %v", sp.Problems)
	}
	if !sp.Split || len(sp.PhaseFiles) != 3 || sp.DecisionsPath != "docs/plan/decisions.md" || sp.RisksPath != "docs/plan/risks.md" {
		t.Fatalf("split=%v phases=%d decisions=%q risks=%q", sp.Split, len(sp.PhaseFiles), sp.DecisionsPath, sp.RisksPath)
	}
	if len(sp.Tasks) != len(single.Tasks) {
		t.Fatalf("%d tasks, want %d", len(sp.Tasks), len(single.Tasks))
	}
	for i, want := range single.Tasks {
		got := sp.Tasks[i]
		if got.ID != want.ID || got.Status != want.Status || got.Note != want.Note || got.DepsRaw != want.DepsRaw ||
			strings.Join(got.File.Lines[got.Line:got.End], "\n") != strings.Join(want.File.Lines[want.Line:want.End], "\n") {
			t.Errorf("task %d: %+v, want %+v", i, got, want)
		}
	}
	if len(sp.Decisions) != 2 || len(sp.Questions) != 1 || len(sp.Risks) != 1 {
		t.Errorf("decisions/questions/risks = %d/%d/%d", len(sp.Decisions), len(sp.Questions), len(sp.Risks))
	}
	if issues := sp.Lint(); len(issues) != 0 {
		t.Errorf("lint: %v", issues)
	}

	// Golden: the model with the files and lines (H3).
	type task struct {
		ID, Status, File string
		Line, End        int
	}
	type row struct {
		ID, File string
		Line     int
	}
	dump := struct {
		Tasks                    []task
		PhaseFiles               []*PhaseFile
		Decisions, Questions     []row
		DecisionsPath, RisksPath string
		Summary, LastUpdated     row
		IssueString              string
		ProblemString            string
		FileOnlyIssue            string
	}{PhaseFiles: sp.PhaseFiles, DecisionsPath: sp.DecisionsPath, RisksPath: sp.RisksPath}
	for _, tk := range sp.Tasks {
		dump.Tasks = append(dump.Tasks, task{tk.ID, tk.Status.String(), tk.File.Path, tk.Line + 1, tk.End})
	}
	for _, d := range sp.Decisions {
		dump.Decisions = append(dump.Decisions, row{d.ID, d.File, d.Line + 1})
	}
	for _, q := range sp.Questions {
		dump.Questions = append(dump.Questions, row{q.ID, q.File, q.Line + 1})
	}
	dump.Summary = row{sp.Summary[0].Phase, sp.Summary[0].File, sp.Summary[0].Line + 1}
	dump.LastUpdated = row{sp.LastUpdated.Date, sp.LastUpdated.File, sp.LastUpdated.Line + 1}
	dump.IssueString = Issue{File: "docs/plan/tasks-P1.md", Line: 12, Msg: "x"}.String()
	dump.ProblemString = Problem{File: "docs/plan/tasks-P1.md", Line: 12, Msg: "x"}.String()
	dump.FileOnlyIssue = Issue{Warning: true, File: "docs/plan/risks.md", Msg: "y"}.String()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(dump); err != nil {
		t.Fatal(err)
	}
	golden(t, "split.parsed.golden.json", buf.String())
}

// TestSplitIndexIsShort: the index of a split plan has no task, decision, question
// or risk row (section 5.3, invariant 3).
func TestSplitIndexIsShort(t *testing.T) {
	idx := readSplitTexts(t)["PLAN.md"]
	for _, bad := range []string{"- [", "| D-", "| Q-", "| R-", "### P0"} {
		if strings.Contains(idx, "\n"+bad) {
			t.Errorf("the index contains %q", bad)
		}
	}
}

// TestSplitRefusals: what plan split will not do.
func TestSplitRefusals(t *testing.T) {
	if _, err := splitPlan(splitFixture(t)); err == nil || !strings.Contains(err.Error(), "already split") {
		t.Errorf("split of a split plan: %v", err)
	}
	base := readFixture(t)
	tests := []struct {
		name   string
		mutate func(string) string
		want   string
	}{
		{"no tasks section", func(s string) string { return strings.Replace(s, "## 2. Task list", "## 2. List", 1) }, "Task list"},
		{"no decisions section", func(s string) string { return strings.Replace(s, "## 3. Decision log", "## 3. Log", 1) }, "Decision log"},
		{"no risks section", func(s string) string { return strings.Replace(s, "## 4. Open Questions / Risks", "## 4. Questions", 1) }, "Open Questions"},
		{"phase heading without a phase", func(s string) string {
			return strings.Replace(s, "### P1 Library (M1)", "### Library (M1)", 1)
		}, "not \"### <Phase> <name>\""},
		{"phase twice", func(s string) string {
			return strings.Replace(s, "### PH Harness (M0)", "### P0 Harness (M0)", 1)
		}, "appears twice"},
		{"task of another phase", func(s string) string {
			return strings.Replace(s, "- [ ] **PH-02**", "- [ ] **P1-09**", 1)
		}, "belongs to phase"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mut := tt.mutate(base)
			if mut == base {
				t.Fatal("mutation did not change the fixture")
			}
			_, err := splitPlan(ParsePlan(mut))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

// TestVerifySplitDetectsLoss: the self-check refuses a result that lost something.
func TestVerifySplitDetectsLoss(t *testing.T) {
	old := ParsePlan(readFixture(t))
	files, err := splitPlan(old)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(f *splitFile)
		path   string
		want   string
	}{
		{"task body line lost", func(f *splitFile) { f.Text = strings.Replace(f.Text, "  - DoD: It works.\n", "", 1) }, "docs/plan/tasks-P0.md", "differs"},
		{"decision row changed", func(f *splitFile) { f.Text = strings.Replace(f.Text, "Reason 2", "Reason 3", 1) }, "docs/plan/decisions.md", "decision D-002"},
		{"decision row lost", func(f *splitFile) {
			f.Text = strings.Replace(f.Text, "| D-001 | 2026-12-19 | Decided something | Reason |\n", "", 1)
		}, "docs/plan/decisions.md", "decisions/questions/risks"},
		{"question row lost", func(f *splitFile) { f.Text = strings.Replace(f.Text, "| Q-01 | Something | P1 | Policy |\n", "", 1) }, "docs/plan/risks.md", "decisions/questions/risks"},
		{"milestone changed", func(f *splitFile) {
			f.Text = strings.Replace(f.Text, "| M1 | Hello | It runs |", "| M1 | Hello | It does not run |", 1)
		}, "PLAN.md", "milestone M1"},
		{"summary changed", func(f *splitFile) {
			f.Text = strings.Replace(f.Text, "| P0 | Foundation | M0 | 1 / 3 | In progress |", "| P0 | Foundation | M0 | 2 / 3 | In progress |", 1)
		}, "PLAN.md", "progress summary row P0"},
		{"other line lost", func(f *splitFile) { f.Text = strings.Replace(f.Text, "- Example\n", "", 1) }, "PLAN.md", "is lost"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := append([]splitFile(nil), files...)
			found := false
			for i := range cp {
				if cp[i].Path == tt.path {
					before := cp[i].Text
					tt.mutate(&cp[i])
					found = cp[i].Text != before
				}
			}
			if !found {
				t.Fatal("mutation did not change the file")
			}
			err := verifySplit(old, cp)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
	if err := verifySplit(old, files); err != nil {
		t.Errorf("unmutated: %v", err)
	}
}

func TestPlanSplitCLI(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, readFixture(t))
	run := func(args ...string) int {
		out.Reset()
		errw.Reset()
		return c.run(args)
	}
	if code := run("plan", "split", "--dry-run"); code != 0 || !strings.Contains(out.String(), "would write docs/plan/tasks-P1.md") {
		t.Fatalf("dry-run: exit %d\n%s%s", code, out.String(), errw.String())
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "plan")); err == nil {
		t.Fatal("dry-run wrote files")
	}
	if code := run("plan", "split"); code != 0 {
		t.Fatalf("split: exit %d\n%s", code, errw.String())
	}
	want := readSplitTexts(t)
	for path, text := range want {
		if got := readFile(t, filepath.Join(root, filepath.FromSlash(path))); got != text {
			t.Errorf("%s differs from testdata/split", path)
		}
	}
	if code := run("plan", "lint"); code != 0 {
		t.Errorf("lint after split: exit %d\n%s", code, errw.String())
	}
	if code := run("plan", "split"); code != 1 || !strings.Contains(errw.String(), "already split") {
		t.Errorf("second split: exit %d\n%s", code, errw.String())
	}
}

func TestPlanSplitRefusesToOverwrite(t *testing.T) {
	c, _, errw, root := newEnvCLI(t, readFixture(t))
	// A stale decision log that the index would not link.
	write(t, root, "docs/plan/decisions.md", "old\n")
	if code := c.run([]string{"plan", "split"}); code != 1 || !strings.Contains(errw.String(), "already exists") {
		t.Fatalf("exit %d\n%s", code, errw.String())
	}
	if got := readFile(t, filepath.Join(root, "PLAN.md")); got != readFixture(t) {
		t.Error("PLAN.md was modified")
	}
	if got := readFile(t, filepath.Join(root, "docs/plan/decisions.md")); got != "old\n" {
		t.Error("the existing file was overwritten")
	}
	if _, err := os.Stat(filepath.Join(root, "docs/plan/tasks-P0.md")); err == nil {
		t.Error("task files were created")
	}
}

func TestPlanSplitWriteFailureCleansUp(t *testing.T) {
	c, _, errw, root := newEnvCLI(t, readFixture(t))
	n := 0
	c.writeFileFn = func(path string, data []byte) error {
		n++
		if n == 3 {
			return os.ErrPermission
		}
		return writeFileAtomic(path, data)
	}
	if code := c.run([]string{"plan", "split"}); code != 1 || !strings.Contains(errw.String(), "removed the 2 file(s)") {
		t.Fatalf("exit %d\n%s", code, errw.String())
	}
	if got := readFile(t, filepath.Join(root, "PLAN.md")); got != readFixture(t) {
		t.Error("PLAN.md was modified")
	}
	for _, p := range []string{"docs/plan/tasks-P0.md", "docs/plan/tasks-PH.md"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Errorf("%s was not removed", p)
		}
	}
}

// TestDecisionsAppendOnly uses a real git repository.
func TestDecisionsAppendOnly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	c, out, errw, root := newEnvCLI(t, readFixture(t))
	if code := c.run([]string{"plan", "split"}); code != 0 {
		t.Fatal(errw.String())
	}
	g := func(args ...string) {
		t.Helper()
		if _, err := git(root, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...); err != nil {
			t.Skip("git unusable:", err)
		}
	}
	g("init", "-q")
	g("add", "-A")
	g("commit", "-q", "-m", "init")

	lint := func() (int, string) {
		out.Reset()
		errw.Reset()
		code := c.run([]string{"plan", "lint"})
		return code, errw.String()
	}
	if code, msg := lint(); code != 0 || strings.Contains(msg, "append-only") {
		t.Fatalf("clean: exit %d\n%s", code, msg)
	}
	path := filepath.Join(root, "docs/plan/decisions.md")
	orig := readFile(t, path)

	// A new decision: fine. A note added to the rationale: fine.
	write(t, root, "docs/plan/decisions.md", strings.Replace(orig, "| Reason 2 |", "| Reason 2 -> settled in D-003 |", 1)+"| D-003 | 2026-12-21 | Added | Reason |\n")
	if code, msg := lint(); code != 0 || strings.Contains(msg, "append-only") {
		t.Errorf("append: exit %d\n%s", code, msg)
	}
	// Changing the decision text: a warning (exit stays 0).
	write(t, root, "docs/plan/decisions.md", strings.Replace(orig, "Decided something", "Another decision", 1))
	if code, msg := lint(); code != 0 || !strings.Contains(msg, "warning: docs/plan/decisions.md:") || !strings.Contains(msg, "D-001") || !strings.Contains(msg, "append-only") {
		t.Errorf("changed: exit %d\n%s", code, msg)
	}
	// Removing a row: a warning.
	write(t, root, "docs/plan/decisions.md", strings.Replace(orig, "| D-001 | 2026-12-19 | Decided something | Reason |\n", "", 1))
	if code, msg := lint(); code != 0 || !strings.Contains(msg, "D-001 was in HEAD but is gone") {
		t.Errorf("removed: exit %d\n%s", code, msg)
	}
}
