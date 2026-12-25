package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The tests of the split layout (docs/design/doc-structure.md section 5; PH-13).
// The fixture is testdata/split, the split form of testdata/plan_basic.md.

func lintTexts(texts map[string]string) []Issue {
	return ParsePlanFS("PLAN.md", texts["PLAN.md"], mapFS(texts)).Lint()
}

func TestLintSplitDetects(t *testing.T) {
	base := readSplitTexts(t)
	task := "- [ ] **%s** Added — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
	tests := []struct {
		name      string
		mutate    func(m map[string]string)
		want      string // substring of the message
		file      string // Issue.File
		warning   bool
		wantLine  bool
		wantClean bool // expect no issue at all
	}{
		{"clean fixture", func(m map[string]string) {}, "", "", false, false, true},
		{"duplicate id in one file", func(m map[string]string) {
			m["docs/plan/tasks-P1.md"] += "- [ ] **P1-01** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
		}, "duplicate task ID P1-01 (first at line 5)", "docs/plan/tasks-P1.md", false, true, false},
		{"duplicate id across files", func(m map[string]string) {
			m["docs/plan/tasks-P0.md"] += "- [ ] **P1-01** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
		}, "duplicate task ID P1-01 (first at docs/plan/tasks-P0.md:15)", "docs/plan/tasks-P1.md", false, true, false},
		{"task of phase P1 in the PH file", func(m map[string]string) {
			m["docs/plan/tasks-PH.md"] += "- [ ] **P1-01** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
		}, "belongs to phase P1 but this is the task file of phase PH", "docs/plan/tasks-PH.md", false, true, false},
		{"id prefix mismatch", func(m map[string]string) {
			m["docs/plan/tasks-P0.md"] += "- [ ] **P1-09** Stray — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
		}, "P1-09 belongs to phase P1 but this is the task file of phase P0", "docs/plan/tasks-P0.md", false, true, false},
		{"orphan task file", func(m map[string]string) {
			m["docs/plan/tasks-P9.md"] = "# P9 x\n\n" + strings.Replace(task, "%s", "P9-01", 1)
		}, "not linked from the phase table", "docs/plan/tasks-P9.md", false, false, false},
		{"mixed: a task in the index", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "## 3. Decision log", strings.Replace(task, "%s", "P1-09", 1)+"\n## 3. Decision log", 1)
		}, "mixed layout: 1 task(s) in PLAN.md", "PLAN.md", false, true, false},
		{"file name does not match the phase", func(m map[string]string) {
			m["docs/plan/tasks-p1.md"] = m["docs/plan/tasks-P1.md"]
			delete(m, "docs/plan/tasks-P1.md")
			m["PLAN.md"] = strings.ReplaceAll(m["PLAN.md"], "tasks-P1.md", "tasks-p1.md")
		}, "must be named tasks-P1.md", "PLAN.md", false, true, false},
		{"linked file is missing", func(m map[string]string) { delete(m, "docs/plan/tasks-P1.md") }, "cannot read docs/plan/tasks-P1.md", "PLAN.md", false, true, false},
		{"link escapes the plan directory", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "](docs/plan/tasks-P1.md)", "](../tasks-P1.md)", 1)
		}, "not a clean relative path", "PLAN.md", false, true, false},
		{"absolute link", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "](docs/plan/tasks-P1.md)", "](/etc/tasks-P1.md)", 1)
		}, "not a clean relative path", "PLAN.md", false, true, false},
		{"phase listed twice", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "| P1 | Library (M1) | [`docs/plan/tasks-P1.md`](docs/plan/tasks-P1.md) |", "| P1 | Library (M1) | [`docs/plan/tasks-P1.md`](docs/plan/tasks-P1.md) |\n| P1 | Again | [`docs/plan/tasks-P1.md`](docs/plan/tasks-P1.md) |", 1)
		}, "phase P1 is listed twice", "PLAN.md", false, true, false},
		{"summary lacks a phase of the table", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "| P1 | Library | M1 | 0 / 3 | Not started |\n", "", 1)
		}, "the phase table (P0 PH P1) and the progress summary (P0 PH)", "PLAN.md", false, true, false},
		{"summary order differs", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "| PH | Harness | M0 | 0 / 2 | Not started |\n| P1 | Library | M1 | 0 / 3 | Not started |", "| P1 | Library | M1 | 0 / 3 | Not started |\n| PH | Harness | M0 | 0 / 2 | Not started |", 1)
		}, "same phases in the same order", "PLAN.md", false, true, false},
		{"summary count counts all files", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "| P1 | Library | M1 | 0 / 3 | Not started |", "| P1 | Library | M1 | 0 / 4 | Not started |", 1)
		}, "P1 says 0 / 4 but tasks give 0 / 3", "PLAN.md", false, true, false},
		{"done in a task file changes the totals", func(m map[string]string) {
			m["docs/plan/tasks-P1.md"] = strings.Replace(m["docs/plan/tasks-P1.md"], "- [ ] **P1-01**", "- [x] **P1-01**", 1)
		}, "P1-01: done task has no completion date", "docs/plan/tasks-P1.md", false, true, false},
		{"decision row in the index", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "[`docs/plan/decisions.md`]", "| D-009 | 2026-12-19 | x | y |\n\n[`docs/plan/decisions.md`]", 1)
		}, "decision row in the index", "PLAN.md", false, true, false},
		{"question row in the index", func(m map[string]string) {
			m["PLAN.md"] += "\n| Q-09 | a | b | c |\n"
		}, "question row in the index", "PLAN.md", false, true, false},
		{"risk row in the index", func(m map[string]string) {
			m["PLAN.md"] += "\n| R-09 | a | b | c |\n"
		}, "risk row in the index", "PLAN.md", false, true, false},
		{"decision row with 3 cells", func(m map[string]string) {
			m["docs/plan/decisions.md"] += "| D-003 | 2026-12-21 | x |\n"
		}, "decision row must have 4 cells, got 3", "docs/plan/decisions.md", false, true, false},
		{"duplicate decision", func(m map[string]string) {
			m["docs/plan/decisions.md"] += "| D-001 | 2026-12-21 | x | y |\n"
		}, "duplicate decision ID D-001", "docs/plan/decisions.md", false, true, false},
		{"bad decision date", func(m map[string]string) {
			m["docs/plan/decisions.md"] += "| D-003 | 2026-13-21 | x | y |\n"
		}, "invalid date", "docs/plan/decisions.md", false, true, false},
		{"question with 3 cells", func(m map[string]string) {
			m["docs/plan/risks.md"] = strings.Replace(m["docs/plan/risks.md"], "| Q-01 | Something | P1 | Policy |", "| Q-01 | Something | P1 |", 1)
		}, "question row must have 4 cells, got 3", "docs/plan/risks.md", false, true, false},
		{"duplicate question", func(m map[string]string) {
			m["docs/plan/risks.md"] = strings.Replace(m["docs/plan/risks.md"], "| Q-01 | Something | P1 | Policy |", "| Q-01 | Something | P1 | Policy |\n| Q-01 | Same | P1 | Policy |", 1)
		}, "duplicate question ID Q-01", "docs/plan/risks.md", false, true, false},
		{"duplicate risk", func(m map[string]string) {
			m["docs/plan/risks.md"] += "| R-01 | Same | High | Mitigation |\n"
		}, "duplicate risk ID R-01", "docs/plan/risks.md", false, true, false},
		{"risk with 5 cells", func(m map[string]string) {
			m["docs/plan/risks.md"] += "| R-02 | a | b | c | d |\n"
		}, "risk row must have 4 cells, got 5", "docs/plan/risks.md", false, true, false},
		{"index without a link to the decision log", func(m map[string]string) {
			m["PLAN.md"] = strings.Replace(m["PLAN.md"], "[`docs/plan/decisions.md`](docs/plan/decisions.md) (from D-001; append-only)", "none", 1)
		}, "has no link to the file with the decision", "PLAN.md", false, false, false},
		{"dependency across files is checked", func(m map[string]string) {
			m["docs/plan/tasks-P1.md"] = strings.Replace(m["docs/plan/tasks-P1.md"], "deps: P0-02 — agent", "deps: P0-99 — agent", 1)
		}, "unknown task P0-99", "docs/plan/tasks-P1.md", false, true, false},
		{"cycle across files", func(m map[string]string) {
			m["docs/plan/tasks-P0.md"] = strings.Replace(m["docs/plan/tasks-P0.md"], "**P0-01** Skeleton — deps: none", "**P0-01** Skeleton — deps: P1-01", 1)
		}, "dependency cycle", "docs/plan/tasks-P0.md", false, true, false},
		{"missing DoD is a warning in its file", func(m map[string]string) {
			m["docs/plan/tasks-PH.md"] = strings.Replace(m["docs/plan/tasks-PH.md"], "  - DoD: It works.\n", "", 1)
		}, `missing "DoD"`, "docs/plan/tasks-PH.md", true, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := cloneTexts(base)
			tt.mutate(m)
			issues := lintTexts(m)
			if tt.wantClean {
				if len(issues) != 0 {
					t.Fatalf("issues: %v", issues)
				}
				return
			}
			for _, i := range issues {
				if strings.Contains(i.Msg, tt.want) && i.Warning == tt.warning {
					if i.File != tt.file {
						t.Errorf("issue %q is in %q, want %q", i, i.File, tt.file)
					}
					if tt.wantLine && i.Line == 0 {
						t.Errorf("issue %q has no line", i)
					}
					if tt.wantLine && !strings.Contains(i.String(), i.File+":") {
						t.Errorf("issue string %q lacks %q", i.String(), i.File+":")
					}
					return
				}
			}
			t.Errorf("no issue containing %q (warning=%v); got %v", tt.want, tt.warning, issues)
		})
	}
}

// TestLintSingleWithOrphanFiles: a PLAN.md without a phase table (single-file layout)
// next to docs/plan/tasks-*.md is reported (H2).
func TestLintSingleWithOrphanFiles(t *testing.T) {
	single := readFixture(t)
	texts := map[string]string{"PLAN.md": single, "docs/plan/tasks-P1.md": readSplitTexts(t)["docs/plan/tasks-P1.md"]}
	p := ParsePlanFS("PLAN.md", single, mapFS(texts))
	if p.Split {
		t.Fatal("a PLAN.md without a phase table is a single-file plan")
	}
	found := false
	for _, i := range p.Lint() {
		if !i.Warning && i.File == "docs/plan/tasks-P1.md" && strings.Contains(i.Msg, "mixed layout: tasks are in both PLAN.md and this file") {
			found = true
		}
	}
	if !found {
		t.Errorf("no mixed-layout error: %v", p.Lint())
	}
	if len(p.Tasks) != len(ParsePlan(single).Tasks)+3 {
		t.Errorf("tasks of the orphan file are not read: %d", len(p.Tasks))
	}

	// Other files in docs/plan/ are not task files.
	p = ParsePlanFS("PLAN.md", single, mapFS(map[string]string{"PLAN.md": single, "docs/plan/notes.md": "x"}))
	for _, i := range p.Lint() {
		if strings.Contains(i.Msg, "orphan") || strings.Contains(i.Msg, "not linked") {
			t.Errorf("notes.md is not a task file: %v", i)
		}
	}
}

// TestSplitIndexWithoutFileSystem: an index that links files cannot be read without them.
func TestSplitIndexWithoutFileSystem(t *testing.T) {
	p := ParsePlan(readSplitTexts(t)["PLAN.md"])
	if !p.Split || len(p.Tasks) != 0 {
		t.Fatalf("split=%v tasks=%d", p.Split, len(p.Tasks))
	}
	if !HasErrors(p.Lint()) {
		t.Error("lint passes although no task file could be read")
	}
}

func TestSplitPhaseOrderFollowsTheIndex(t *testing.T) {
	// tasks-P10.md sorts before tasks-P2.md in a glob; the order must be the table's (H1).
	m := map[string]string{}
	var rows, sum []string
	for _, ph := range []string{"P2", "P10", "P1"} {
		m["docs/plan/tasks-"+ph+".md"] = "# " + ph + " x\n\n- [ ] **" + ph + "-01** t — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
		rows = append(rows, "| "+ph+" | n | [`docs/plan/tasks-"+ph+".md`](docs/plan/tasks-"+ph+".md) |")
		sum = append(sum, "| "+ph+" | n | M1 | 0 / 1 | Not started |")
	}
	m["PLAN.md"] = "# PLAN\n\n- Last updated: 2026-12-20 (x)\n\n## 0. Progress summary\n\n| Phase | Name | Milestone | Done / Total | Status |\n|---|---|---|---|---|\n" +
		strings.Join(sum, "\n") + "\n| **Total** | | | **0 / 3** | |\n\n## 1. Milestones\n\n| ID | Name | Exit Criteria |\n|---|---|---|\n| M1 | m | c |\n\n## 2. Task list\n\n| Phase | Name | File |\n|---|---|---|\n" +
		strings.Join(rows, "\n") + "\n\n## 3. Decision log\n\n[`docs/plan/decisions.md`](docs/plan/decisions.md)\n\n## 4. Open Questions / Risks\n\n[`docs/plan/risks.md`](docs/plan/risks.md)\n"
	m["docs/plan/decisions.md"] = "# d\n\n| ID | Date | Decision | Rationale / notes |\n|---|---|---|---|\n| D-001 | 2026-12-20 | a | b |\n"
	m["docs/plan/risks.md"] = "# r\n"
	p := ParsePlanFS("PLAN.md", m["PLAN.md"], mapFS(m))
	if got := ids(p.Tasks); !reflect.DeepEqual(got, []string{"P2-01", "P10-01", "P1-01"}) {
		t.Errorf("task order = %v", got)
	}
	if issues := p.Lint(); HasErrors(issues) {
		t.Errorf("lint: %v", issues)
	}
	if got := p.Ready(); !reflect.DeepEqual(ids(got), []string{"P2-01", "P10-01", "P1-01"}) {
		t.Errorf("ready order = %v", ids(got))
	}
}

// TestSetSplit: a state change updates the file that holds the task, and the
// progress summary and the last-updated line in PLAN.md; nothing else (H6, H12).
func TestSetSplit(t *testing.T) {
	p := splitFixture(t)
	before := p.Texts()
	tests := []struct {
		name    string
		id      string
		to      Status
		opt     SetOptions
		changed []string
		check   func(t *testing.T, after map[string]string)
	}{
		{"doing", "P1-01", StatusDoing, SetOptions{Date: "2026-12-21", Force: true}, []string{"docs/plan/tasks-P1.md", "PLAN.md"}, func(t *testing.T, a map[string]string) {
			if !strings.Contains(a["docs/plan/tasks-P1.md"], "- [~] **P1-01** Types") {
				t.Error("marker not changed in the task file")
			}
			if !strings.Contains(a["PLAN.md"], "| P1 | Library | M1 | 0 / 3 | In progress |") || !strings.Contains(a["PLAN.md"], "- Last updated: 2026-12-21 (P1-01 started)") {
				t.Errorf("index not updated:\n%s", a["PLAN.md"])
			}
		}},
		{"done", "P0-02", StatusDone, SetOptions{Date: "2026-12-21"}, []string{"docs/plan/tasks-P0.md", "PLAN.md"}, func(t *testing.T, a map[string]string) {
			if !strings.Contains(a["docs/plan/tasks-P0.md"], "- [x] **P0-02** Makefile — deps: P0-01 — agent: `impl` (2026-12-21 done)") {
				t.Errorf("task file:\n%s", a["docs/plan/tasks-P0.md"])
			}
			if !strings.Contains(a["PLAN.md"], "| P0 | Foundation | M0 | 2 / 3 | In progress |") || !strings.Contains(a["PLAN.md"], "**2 / 8**") {
				t.Errorf("summary:\n%s", a["PLAN.md"])
			}
		}},
		{"dropped changes the total", "PH-02", StatusDropped, SetOptions{Date: "2026-12-21", Note: "not needed"}, []string{"docs/plan/tasks-PH.md", "PLAN.md"}, func(t *testing.T, a map[string]string) {
			if !strings.Contains(a["PLAN.md"], "| PH | Harness | M0 | 0 / 1 | Not started |") || !strings.Contains(a["PLAN.md"], "**1 / 7**") {
				t.Errorf("summary:\n%s", a["PLAN.md"])
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, changed, err := p.SetStatus(tt.id, tt.to, tt.opt)
			if err != nil || !changed {
				t.Fatalf("changed=%v err=%v", changed, err)
			}
			after := q.Texts()
			got := changedFiles(p, q)
			if !reflect.DeepEqual(got, tt.changed) {
				t.Errorf("changed files = %v, want %v", got, tt.changed)
			}
			for path, text := range before {
				if after[path] != text && !contains(tt.changed, path) {
					t.Errorf("%s changed unexpectedly", path)
				}
			}
			if HasErrors(q.Lint()) {
				t.Errorf("lint after set: %v", q.Lint())
			}
			if !q.Split || len(q.Tasks) != len(p.Tasks) {
				t.Errorf("layout lost: split=%v tasks=%d", q.Split, len(q.Tasks))
			}
			tt.check(t, after)
			if tt.name == "done" {
				var b strings.Builder
				for _, path := range tt.changed {
					b.WriteString("=== " + path + " ===\n" + after[path] + "\n")
				}
				golden(t, "split_set_done_P0-02.golden.txt", b.String())
			}
			// The receiver is untouched.
			if !reflect.DeepEqual(p.Texts(), before) {
				t.Error("SetStatus modified the receiver")
			}
		})
	}
	// Nothing to do: no file changes.
	if q, changed, err := p.SetStatus("P0-01", StatusDone, SetOptions{Date: "2026-12-21"}); err != nil || changed || len(changedFiles(p, q)) != 0 {
		t.Errorf("no-op: changed=%v err=%v", changed, err)
	}
	// Unmet dependencies are found across files.
	if _, _, err := p.SetStatus("P1-01", StatusDoing, SetOptions{Date: "2026-12-21"}); err == nil || !strings.Contains(err.Error(), "P0-02") {
		t.Errorf("err = %v", err)
	}
}

// TestSetRefusesToMakeThingsWorse: a change that would add a lint error is not made.
func TestSetRefusesToMakeThingsWorse(t *testing.T) {
	m := cloneTexts(readSplitTexts(t))
	// The index lacks the summary row of P1: after any change the plan still has that error,
	// so set is fine; but a set in a plan whose index has no Last updated line must fail early.
	m["PLAN.md"] = strings.Replace(m["PLAN.md"], "- Last updated: 2026-12-20 (A-01 done)\n", "", 1)
	p := ParsePlanFS("PLAN.md", m["PLAN.md"], mapFS(m))
	if _, _, err := p.SetStatus("P0-02", StatusDone, SetOptions{Date: "2026-12-21"}); err == nil || !strings.Contains(err.Error(), "Last updated") {
		t.Errorf("err = %v", err)
	}
}

// ---- the CLI ----

func TestCLISplitQueries(t *testing.T) {
	c, o, e, root := newEnvCLI(t, "")
	for path, text := range readSplitTexts(t) {
		write(t, root, path, text)
	}
	run := func(args ...string) (int, string) {
		o.Reset()
		e.Reset()
		code := c.run(args)
		return code, o.String()
	}
	if code, out := run("plan", "list"); code != 0 || !strings.HasPrefix(out, "[x] P0-01   impl       Skeleton\n") || strings.Count(out, "\n") != 8 {
		t.Errorf("list: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "list", "--phase", "P1", "--json"); code != 0 || !strings.Contains(out, `"file": "docs/plan/tasks-P1.md"`) || strings.Contains(out, "P0-01") {
		t.Errorf("list --json: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "next"); code != 0 || !strings.Contains(out, "[ ] P0-02") || !strings.Contains(out, "[ ] PH-01") || strings.Contains(out, "P1-01") {
		t.Errorf("next: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "summary"); code != 0 || !strings.Contains(out, "Total  1 / 8") {
		t.Errorf("summary: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "show", "P1-03"); code != 0 || !strings.Contains(out, "file: docs/plan/tasks-P1.md\nlines: 11-13\n") || !strings.Contains(out, "- [ ] **P1-03** Integration tests") || !strings.Contains(out, "  - DoD: It passes.") {
		t.Errorf("show task: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "show", "D-002"); code != 0 || !strings.Contains(out, "file: docs/plan/decisions.md:8") || !strings.Contains(out, "Another thing<br>second line") {
		t.Errorf("show decision: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "show", "Q-01"); code != 0 || !strings.Contains(out, "file: docs/plan/risks.md:") || !strings.Contains(out, "current policy: Policy") {
		t.Errorf("show question: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "show", "R-01"); code != 0 || !strings.Contains(out, "file: docs/plan/risks.md:") || !strings.Contains(out, "impact: High") || !strings.Contains(out, "mitigation: Mitigation") {
		t.Errorf("show risk: exit %d\n%s", code, out)
	}
	if code, out := run("plan", "show", "M1"); code != 0 || !strings.Contains(out, "file: PLAN.md:") || !strings.Contains(out, "| M1 | Hello | It runs |") {
		t.Errorf("show milestone: exit %d\n%s", code, out)
	}
	if code, _ := run("plan", "show", "X-99"); code != 1 || !strings.Contains(e.String(), "no task, decision, question, risk or milestone") {
		t.Errorf("show unknown: exit %d %s", code, e.String())
	}
	if code, out := run("plan", "lint"); code != 0 || !strings.Contains(out, "ok (8 tasks") {
		t.Errorf("lint: exit %d\n%s%s", code, out, e.String())
	}
}

func TestCLISetSplitWritesTwoFiles(t *testing.T) {
	c, o, e, root := newEnvCLI(t, "")
	texts := readSplitTexts(t)
	for path, text := range texts {
		write(t, root, path, text)
	}
	if code := c.run([]string{"plan", "set", "P0-02", "done", "--date", "2026-12-21", "--dry-run"}); code != 0 || !strings.Contains(o.String(), "@@ docs/plan/tasks-P0.md") || !strings.Contains(o.String(), "@@ PLAN.md") || !strings.Contains(o.String(), "+- [x] **P0-02**") {
		t.Fatalf("dry-run: exit %d\n%s%s", code, o.String(), e.String())
	}
	for path, text := range texts {
		if readFile(t, filepath.Join(root, filepath.FromSlash(path))) != text {
			t.Fatalf("dry-run wrote %s", path)
		}
	}
	o.Reset()
	if code := c.run([]string{"plan", "set", "P0-02", "done", "--date", "2026-12-21"}); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.String())
	}
	for path, text := range texts {
		got := readFile(t, filepath.Join(root, filepath.FromSlash(path)))
		changed := path == "PLAN.md" || path == "docs/plan/tasks-P0.md"
		if (got != text) != changed {
			t.Errorf("%s: changed=%v, want %v", path, got != text, changed)
		}
	}
	if code := c.run([]string{"plan", "lint"}); code != 0 {
		t.Errorf("lint after set: %s", e.String())
	}
}

// TestCLISetRollsBack: a failure while writing the second file restores the first (H6).
func TestCLISetRollsBack(t *testing.T) {
	texts := readSplitTexts(t)
	tests := []struct {
		name      string
		failOn    int // 1-based number of the write call that fails
		restoreOK bool
		wantMsg   string
	}{
		{"second write fails", 2, true, "restored 1 file(s)"},
		{"first write fails", 1, true, "restored 0 file(s)"},
		{"restore fails too", 2, false, "COULD NOT RESTORE docs/plan/tasks-P0.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, e, root := newEnvCLI(t, "")
			for path, text := range texts {
				write(t, root, path, text)
			}
			calls := 0
			c.writeFileFn = func(path string, data []byte) error {
				calls++
				if calls == tt.failOn || (!tt.restoreOK && calls > tt.failOn) {
					return errors.New("disk full")
				}
				return writeFileAtomic(path, data)
			}
			if code := c.run([]string{"plan", "set", "P0-02", "done", "--date", "2026-12-21"}); code != 1 || !strings.Contains(e.String(), "disk full") || !strings.Contains(e.String(), tt.wantMsg) {
				t.Fatalf("exit %d\n%s", code, e.String())
			}
			if !tt.restoreOK {
				return
			}
			for path, text := range texts {
				if got := readFile(t, filepath.Join(root, filepath.FromSlash(path))); got != text {
					t.Errorf("%s was left modified", path)
				}
			}
			if entries, _ := filepath.Glob(filepath.Join(root, "docs/plan/.plan-*.tmp")); len(entries) != 0 {
				t.Errorf("temporary files left: %v", entries)
			}
		})
	}
}

func TestCLISummaryWrite(t *testing.T) {
	c, o, e, root := newEnvCLI(t, "")
	texts := cloneTexts(readSplitTexts(t))
	// A hand edit that left the summary stale: P0 shows 0 / 3 and the total 0 / 8.
	texts["PLAN.md"] = strings.Replace(strings.Replace(texts["PLAN.md"], "| P0 | Foundation | M0 | 1 / 3 | In progress |", "| P0 | Foundation | M0 | 0 / 3 | Not started |", 1), "**1 / 8**", "**0 / 8**", 1)
	for path, text := range texts {
		write(t, root, path, text)
	}
	if code := c.run([]string{"plan", "lint"}); code != 1 {
		t.Fatalf("stale summary must fail lint, exit %d", code)
	}
	o.Reset()
	if code := c.run([]string{"plan", "summary", "--write"}); code != 0 || !strings.Contains(o.String(), "progress summary updated in PLAN.md") {
		t.Fatalf("exit %d\n%s%s", code, o.String(), e.String())
	}
	if got := readFile(t, filepath.Join(root, "PLAN.md")); got != readSplitTexts(t)["PLAN.md"] {
		t.Errorf("PLAN.md is not the fixture again:\n%s", got)
	}
	for path, text := range texts {
		if path != "PLAN.md" && readFile(t, filepath.Join(root, filepath.FromSlash(path))) != text {
			t.Errorf("%s was modified", path)
		}
	}
	if code := c.run([]string{"plan", "lint"}); code != 0 {
		t.Errorf("lint after --write: %s", e.String())
	}
	o.Reset()
	if code := c.run([]string{"plan", "summary", "--write"}); code != 0 || !strings.Contains(o.String(), "up to date") {
		t.Errorf("second --write: exit %d\n%s", code, o.String())
	}
}

func TestCLILintReportsFileAndLine(t *testing.T) {
	c, _, e, root := newEnvCLI(t, "")
	texts := cloneTexts(readSplitTexts(t))
	texts["docs/plan/tasks-P1.md"] += "- [ ] **P1-01** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
	for path, text := range texts {
		write(t, root, path, text)
	}
	if code := c.run([]string{"plan", "lint"}); code != 1 || !strings.Contains(e.String(), "error: docs/plan/tasks-P1.md:14: duplicate task ID P1-01") {
		t.Errorf("exit %d\n%s", code, e.String())
	}
}

// TestPlanPathDirectories: PLAN.md keeps being found the old way; the other files are
// read relative to it (H1), also when the plan is given with --plan elsewhere.
func TestPlanPathFlag(t *testing.T) {
	c, o, e, _ := newEnvCLI(t, "")
	dir := t.TempDir()
	for path, text := range readSplitTexts(t) {
		write(t, dir, path, text)
	}
	if code := c.run([]string{"plan", "list", "--plan", filepath.Join(dir, "PLAN.md"), "--phase", "PH"}); code != 0 || !strings.Contains(o.String(), "PH-02") {
		t.Errorf("exit %d\n%s%s", code, o.String(), e.String())
	}
}

func TestBriefFromSplitPlan(t *testing.T) {
	c, o, e, root := newEnvCLI(t, "")
	texts := cloneTexts(readSplitTexts(t))
	texts["docs/plan/tasks-P1.md"] = strings.Replace(texts["docs/plan/tasks-P1.md"], "  - Content: Build the types.",
		"  - Content: Build the types. See docs/harness/design.md §16.7, docs/plan/risks.md, docs/README.md §1, CLAUDE.md §13", 1)
	for path, text := range texts {
		write(t, root, path, text)
	}
	if code := c.run([]string{"brief", "P1-01", "--role", "impl", "--no-save"}); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.String())
	}
	got := o.String()
	for _, want := range []string{"P1-01 in PLAN.md: Types", "Build the types.", "- docs/harness/design.md", "- docs/plan/risks.md", "- docs/README.md", "- CLAUDE.md §13", "PLAN.md and `docs/plan/`"} {
		if !strings.Contains(got, want) {
			t.Errorf("brief lacks %q:\n%s", want, got)
		}
	}
	if code := c.run([]string{"brief", "P9-99", "--role", "impl", "--no-save"}); code != 1 || !strings.Contains(e.String(), "no task \"P9-99\" in the plan") {
		t.Errorf("unknown task: exit %d %s", code, e.String())
	}
}

func TestFixtureHasNoStrayFiles(t *testing.T) {
	var got []string
	for p := range readSplitTexts(t) {
		got = append(got, p)
	}
	if len(got) != 6 {
		t.Errorf("fixture files: %v", got)
	}
	if _, err := os.Stat(filepath.Join(splitDir, "docs", "plan", "risks.md")); err != nil {
		t.Error(err)
	}
}

func FuzzParsePlanFS(f *testing.F) {
	split := map[string]string{}
	err := filepath.WalkDir(splitDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(splitDir, p)
		split[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		f.Fatal(err)
	}
	single, _ := os.ReadFile(filepath.Join("testdata", "plan_basic.md"))
	f.Add(split["PLAN.md"], split["docs/plan/tasks-P1.md"], split["docs/plan/decisions.md"])
	f.Add(string(single), "", "")
	f.Add("## 2. Task list\n| P1 | x | [a](../b.md) |\n## 3. Decision log\n[x](docs/plan/decisions.md)\n", "- [ ] **P1-01** t — deps: M9 — agent: `impl`\n", "| D-1 | x |")
	f.Fuzz(func(t *testing.T, index, tasks, decisions string) {
		files := map[string]string{"PLAN.md": index, "docs/plan/tasks-P1.md": tasks, "docs/plan/tasks-P0.md": tasks, "docs/plan/decisions.md": decisions, "docs/plan/risks.md": decisions}
		p := ParsePlanFS("PLAN.md", index, mapFS(files))
		_ = p.Lint()
		_ = p.Ready()
		for _, tk := range p.Tasks {
			_, _, _ = p.SetStatus(tk.ID, StatusDoing, SetOptions{Date: "2026-12-21", Force: true})
		}
		if _, err := splitPlan(ParsePlan(index)); err != nil {
			_ = err
		}
	})
}
