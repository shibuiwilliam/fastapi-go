package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The protection of docs/plan/** (PH-13; docs/design/doc-structure.md section 5.5,
// requirements G1-G7). It is protected exactly like PLAN.md.

func TestKindOfRelPlan(t *testing.T) {
	tests := []struct{ rel, want string }{
		{"PLAN.md", "PLAN.md"},
		{"docs/plan", "PLAN.md"},
		{"docs/plan/tasks-P1.md", "PLAN.md"},
		{"docs/plan/decisions.md", "PLAN.md"},
		{"docs/plan/sub/x.md", "PLAN.md"},
		{"DOCS/Plan/Tasks-P1.md", "PLAN.md"}, // letter case is ignored
		{"Docs/PLAN", "PLAN.md"},
		{"docs/PLAN.md", ""}, // another file called PLAN.md is not the plan
		{"docs/plan.md", ""},
		{"docs/planning/x.md", ""},
		{"docs/plans/x.md", ""},
		{"docs", ""},
		{"x/docs/plan/a.md", ""}, // only the repository's docs/plan
		{"docs/design/doc-structure.md", ""},
	}
	for _, tt := range tests {
		if got := kindOfRel(tt.rel); got != tt.want {
			t.Errorf("kindOfRel(%q) = %q, want %q", tt.rel, got, tt.want)
		}
	}
}

func TestGuardEditDocsPlan(t *testing.T) {
	tests := []struct {
		name string
		in   guardInput
		deny string
	}{
		{"main edits docs/plan", edit("", "/repo/docs/plan/tasks-P1.md"), ""},
		{"impl edits a task file", edit("fa-implementer", "/repo/docs/plan/tasks-P1.md"), "PLAN.md"},
		{"impl edits the decision log", edit("fa-implementer", "/repo/docs/plan/decisions.md"), "docs/plan/"},
		{"impl edits risks relative", edit("fa-implementer", "docs/plan/risks.md"), "PLAN.md"},
		{"impl edits through ..", edit("fa-implementer", "./docs/x/../plan/tasks-P2.md"), "PLAN.md"},
		{"impl edits in a worktree", edit("fa-implementer", gWorktree+"/docs/plan/tasks-P2.md"), "PLAN.md"},
		{"impl edits with other letter case", edit("fa-implementer", "/repo/DOCS/PLAN/tasks-P1.md"), "PLAN.md"},
		{"impl creates a new file in docs/plan", edit("fa-implementer", "/repo/docs/plan/new.md"), "PLAN.md"},
		{"tester edits docs/plan", edit("fa-tester", "/repo/docs/plan/tasks-P1.md"), "PLAN.md"},
		{"designer edits docs/plan", edit("fa-designer", "/repo/docs/plan/tasks-P1.md"), "PLAN.md"},
		{"unknown agent edits docs/plan", edit("general-purpose", "/repo/docs/plan/tasks-P1.md"), "PLAN.md"},
		{"Write tool", func() guardInput { in := edit("fa-implementer", "/repo/docs/plan/x.md"); in.Tool = "Write"; return in }(), "PLAN.md"},
		{"MultiEdit tool", func() guardInput {
			in := edit("fa-implementer", "/repo/docs/plan/x.md")
			in.Tool = "MultiEdit"
			return in
		}(), "PLAN.md"},
		{"symlink resolved into docs/plan", func() guardInput {
			in := edit("fa-implementer", "/repo/link.md")
			in.Paths = []string{"/repo/link.md", "/repo/docs/plan/tasks-P1.md"}
			return in
		}(), "PLAN.md"},
		{"docs/PLAN.md stays allowed", edit("fa-implementer", "/repo/docs/PLAN.md"), ""},
		{"docs/plan.md stays allowed", edit("fa-implementer", "/repo/docs/plan.md"), ""},
		{"docs/planning stays allowed", edit("fa-implementer", "/repo/docs/planning/a.md"), ""},
		{"docs/design stays allowed", edit("fa-implementer", "/repo/docs/design/api.md"), ""},

		// The documentation writer: docs/** except docs/plan/** (G3).
		{"docwriter docs/plan", edit("fa-docwriter", "/repo/docs/plan/tasks-P1.md"), "PLAN.md"},
		{"docwriter docs/plan in a worktree", edit("fa-docwriter", gWorktree+"/docs/plan/decisions.md"), "PLAN.md"},
		{"docwriter docs/plan relative", edit("fa-docwriter", "docs/plan/risks.md"), "PLAN.md"},
		{"docwriter docs/plan with ..", edit("fa-docwriter", "/repo/docs/guide/../plan/x.md"), "PLAN.md"},
		{"docwriter docs/guide", edit("fa-docwriter", "/repo/docs/guide/a.md"), ""},
		{"docwriter docs/compat.md", edit("fa-docwriter", "/repo/docs/compat.md"), ""},
		{"docwriter docs/PLAN.md", edit("fa-docwriter", "/repo/docs/PLAN.md"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := guard(tt.in)
			if tt.deny == "" {
				if v.Deny {
					t.Fatalf("denied: %s", v.Reason)
				}
				return
			}
			if !v.Deny || !strings.Contains(v.Reason, tt.deny) {
				t.Fatalf("got deny=%v reason=%q; want a denial mentioning %q", v.Deny, v.Reason, tt.deny)
			}
		})
	}
	// The documentation writer's own message names the exclusion.
	if v := guard(edit("fa-docwriter", "/repo/schema/a.go")); !v.Deny || !strings.Contains(v.Reason, "except docs/plan/**") {
		t.Errorf("reason = %q", v.Reason)
	}
}

func TestGuardBashDocsPlan(t *testing.T) {
	const sub = "fa-implementer"
	tests := []struct {
		name  string
		agent string
		cmd   string
		deny  string
	}{
		{"redirect", sub, "echo x > docs/plan/decisions.md", "docs/plan/"},
		{"append", sub, "echo x >> docs/plan/tasks-P1.md", "docs/plan/"},
		{"absolute", sub, "echo x > /repo/docs/plan/tasks-P1.md", "docs/plan/"},
		{"heredoc", sub, "cat >> docs/plan/risks.md <<'EOF'\nx\nEOF", "docs/plan/"},
		{"tee", sub, "echo x | tee docs/plan/decisions.md", "docs/plan/"},
		{"tee -a", sub, "echo x | tee -a docs/plan/decisions.md", "docs/plan/"},
		{"sed -i", sub, "sed -i 's/a/b/' docs/plan/tasks-P1.md", "docs/plan/"},
		{"sed -i.bak", sub, "sed -i.bak 's/a/b/' docs/plan/tasks-P1.md", "docs/plan/"},
		{"perl -pi", sub, "perl -pi -e 's/a/b/' docs/plan/tasks-P1.md", "docs/plan/"},
		{"mv away", sub, "mv docs/plan/tasks-P1.md /tmp/x", "docs/plan/"},
		{"mv onto", sub, "mv /tmp/x docs/plan/tasks-P1.md", "docs/plan/"},
		{"mv the directory", sub, "mv docs/plan /tmp/plan", "docs/plan/"},
		{"cp onto", sub, "cp /tmp/x docs/plan/decisions.md", "docs/plan/"},
		{"cp into the directory", sub, "cp -t docs/plan /tmp/x", "docs/plan/"},
		{"rm", sub, "rm -f docs/plan/tasks-P1.md", "docs/plan/"},
		{"rm -r", sub, "rm -rf docs/plan", "docs/plan/"},
		{"truncate", sub, "truncate -s 0 docs/plan/decisions.md", "docs/plan/"},
		{"dd", sub, "dd if=/tmp/x of=docs/plan/risks.md", "docs/plan/"},
		{"touch", sub, "touch docs/plan/new.md", "docs/plan/"},
		{"variable path", sub, `echo x > "$ROOT/docs/plan/decisions.md"`, "docs/plan/"},
		{"glob in the file name", sub, "rm docs/plan/tasks-*.md", "docs/plan/"},
		{"glob in the directory", sub, "rm docs/pl*/tasks-P1.md", "docs/plan/"},
		{"glob for plan", sub, "rm -r docs/pla?", "docs/plan/"},
		{"glob after a variable", sub, "rm $ROOT/docs/plan/x.md", "docs/plan/"},
		{"through ..", sub, "echo x > docs/guide/../plan/decisions.md", "docs/plan/"},
		{"in a subshell after cd", sub, "cd docs && echo x > plan/decisions.md", "docs/plan/"},
		{"bash -c", sub, `bash -c 'echo x > docs/plan/decisions.md'`, "docs/plan/"},
		{"other letter case", sub, "echo x > DOCS/Plan/decisions.md", "docs/plan/"},
		{"tester", "fa-tester", "echo x > docs/plan/decisions.md", "docs/plan/"},
		{"reviewer redirect", "fa-reviewer", "echo x > docs/plan/decisions.md", "docs/plan/"},

		// Reading and look-alikes are fine.
		{"cat ok", sub, "cat docs/plan/tasks-P1.md", ""},
		{"grep ok", sub, "grep -n P1-03 docs/plan/tasks-P1.md", ""},
		{"ls ok", sub, "ls docs/plan", ""},
		{"cp from ok", sub, "cp docs/plan/decisions.md /tmp/d.md", ""},
		{"rm in docs ok", sub, "rm docs/guide/a.md", ""},
		{"rm docs/* is too broad to call", sub, "rm docs/*.md", ""},
		{"docs/PLAN.md ok", sub, "echo x > docs/PLAN.md", ""},
		{"docs/planning ok", sub, "echo x > docs/planning/x.md", ""},
		{"main session ok", "", "echo x > docs/plan/decisions.md", ""},

		// The harness commands that write the plan (G2).
		{"plan set", sub, "./scripts/harness plan set PH-13 done", "plan set"},
		{"plan split", sub, "./scripts/harness plan split", "plan split"},
		{"plan split dry-run is still a plan split", sub, "./scripts/harness plan split --dry-run", "plan split"},
		{"plan summary --write", sub, "./scripts/harness plan summary --write", "plan summary --write"},
		{"plan summary --json --write", sub, "./scripts/harness plan summary --json --write", "plan summary --write"},
		{"plan summary --write=true", sub, "harness plan summary --write=true", "plan summary --write"},
		{"go run plan split", sub, "go run ./tools/harness plan split", "plan split"},
		{"reviewer plan summary --write", "fa-reviewer", "./scripts/harness plan summary --write", "plan summary --write"},
		{"plan summary ok", sub, "./scripts/harness plan summary", ""},
		{"plan summary --json ok", sub, "./scripts/harness plan summary --json", ""},
		{"plan lint ok", sub, "./scripts/harness plan lint", ""},
		{"plan show ok", sub, "./scripts/harness plan show PH-13", ""},
		{"plan list ok", sub, "./scripts/harness plan list --phase PH", ""},
		{"not a sub-agent: plan split ok", "", "./scripts/harness plan split", ""},
		{"not a sub-agent: plan summary --write ok", "", "./scripts/harness plan summary --write", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := guard(bash(tt.agent, tt.cmd))
			if tt.deny == "" {
				if v.Deny {
					t.Fatalf("denied: %s", v.Reason)
				}
				return
			}
			if !v.Deny || !strings.Contains(v.Reason, tt.deny) {
				t.Fatalf("got deny=%v reason=%q; want a denial mentioning %q", v.Deny, v.Reason, tt.deny)
			}
		})
	}
}

func TestPlanWrites(t *testing.T) {
	tests := []struct {
		words []string
		want  string
	}{
		{[]string{"harness", "plan", "set", "X-1", "done"}, "set"},
		{[]string{"./scripts/harness", "plan", "split"}, "split"},
		{[]string{"env", "A=1", ".harness/bin/harness", "plan", "summary", "--write"}, "summary --write"},
		{[]string{"harness", "plan", "summary", "--json"}, ""},
		{[]string{"harness", "plan", "lint"}, ""},
		{[]string{"harness", "plan"}, ""},
		{[]string{"harness", "brief", "X-1"}, ""},
		{[]string{"other", "plan", "set"}, ""},
		{[]string{"echo", "harness", "plan", "set"}, "set"}, // as before: any "harness plan set" in the words counts
	}
	for _, tt := range tests {
		if got := planWrites(tt.words); got != tt.want {
			t.Errorf("planWrites(%v) = %q, want %q", tt.words, got, tt.want)
		}
	}
}

func TestReportedViolationsDocsPlan(t *testing.T) {
	got := reportedViolations([]string{"docs/plan/tasks-P1.md", "docs/plan/decisions.md", "DOCS/PLAN/x.md", "docs/PLAN.md", "docs/plan.md", "docs/guide/a.md"}, nil)
	if len(got) != 3 {
		t.Fatalf("violations = %v", got)
	}
	for _, v := range got {
		if !strings.Contains(v, "only the orchestrator may edit PLAN.md and docs/plan/") {
			t.Errorf("violation %q", v)
		}
	}
	// A scope that allows docs/** does not allow docs/plan/**.
	got = reportedViolations([]string{"docs/plan/tasks-P1.md", "docs/a.md"}, []string{"docs/**"})
	if len(got) != 1 || !strings.Contains(got[0], "docs/plan/tasks-P1.md") {
		t.Errorf("violations = %v", got)
	}
}

// TestScopeCheckDocsPlan: the full-tree scope check treats docs/plan/** like PLAN.md (G6).
func TestScopeCheckDocsPlan(t *testing.T) {
	c, _, errB, root := gitRepo(t)
	if code := c.run([]string{"scope", "snapshot", "X-1"}); code != 0 {
		t.Fatalf("snapshot: %s", errB)
	}
	write(t, root, "docs/plan/tasks-P1.md", "x\n")
	write(t, root, "docs/x.md", "changed\n")
	errB.Reset()
	if code := c.run([]string{"scope", "check", "X-1", "--allow", "docs/**"}); code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, errB)
	}
	if !strings.Contains(errB.String(), "docs/plan/tasks-P1.md: only the orchestrator may edit the plan (PLAN.md and docs/plan/)") {
		t.Errorf("stderr:\n%s", errB)
	}
	if strings.Contains(errB.String(), "docs/x.md") {
		t.Errorf("docs/x.md is within the scope:\n%s", errB)
	}
}

// ---- hooks ----

func TestHookPreToolDocsPlan(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	write(t, root, "docs/plan/tasks-P1.md", "x\n")
	if err := os.Symlink(filepath.Join(root, "docs", "plan", "tasks-P1.md"), filepath.Join(root, "docs", "alias.md")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	edit := func(agentType, tool, path string) map[string]any {
		m := map[string]any{"hook_event_name": "PreToolUse", "cwd": root, "tool_name": tool, "tool_input": map[string]any{"file_path": path}}
		if agentType != "" {
			m["agent_id"], m["agent_type"] = "agent-1", agentType
		}
		return m
	}
	tests := []struct {
		name  string
		input map[string]any
		code  int
	}{
		{"sub-agent edits a task file", edit("fa-implementer", "Edit", filepath.Join(root, "docs/plan/tasks-P1.md")), 2},
		{"relative path", edit("fa-implementer", "Write", "docs/plan/new.md"), 2},
		{"symlink to a task file", edit("fa-implementer", "Edit", filepath.Join(root, "docs/alias.md")), 2},
		{"docwriter", edit("fa-docwriter", "Edit", filepath.Join(root, "docs/plan/decisions.md")), 2},
		{"docwriter in docs", edit("fa-docwriter", "Edit", filepath.Join(root, "docs/a.md")), 0},
		{"main session", edit("", "Edit", filepath.Join(root, "docs/plan/tasks-P1.md")), 0},
		{"sub-agent edits docs/PLAN.md", edit("fa-implementer", "Edit", filepath.Join(root, "docs/PLAN.md")), 0},
		{"Bash redirect", map[string]any{"cwd": root, "tool_name": "Bash", "agent_id": "a", "agent_type": "fa-implementer",
			"tool_input": map[string]any{"command": "echo x > docs/plan/decisions.md"}}, 2},
		{"Bash plan split", map[string]any{"cwd": root, "tool_name": "Bash", "agent_id": "a", "agent_type": "fa-implementer",
			"tool_input": map[string]any{"command": "./scripts/harness plan split"}}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runHook(t, c, out, errw, "pre-tool", tt.input)
			if code != tt.code {
				t.Errorf("exit %d (stderr %q), want %d", code, stderr, tt.code)
			}
			if tt.code == 2 && !strings.Contains(stderr, "docs/plan/") {
				t.Errorf("stderr %q does not name docs/plan/", stderr)
			}
		})
	}
}

func TestHookPostEditLintsTheSplitPlan(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, "")
	texts := readSplitTexts(t)
	for path, text := range texts {
		write(t, root, path, text)
	}
	post := func(path string) (int, string) {
		code, _, stderr := runHook(t, c, out, errw, "post-edit", map[string]any{
			"cwd": root, "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
		return code, stderr
	}
	for _, p := range []string{"PLAN.md", "docs/plan/tasks-P1.md", "docs/plan/decisions.md"} {
		if code, stderr := post(filepath.Join(root, p)); code != 0 {
			t.Fatalf("clean plan, %s: exit %d: %s", p, code, stderr)
		}
	}
	// An error in a task file is reported when the task file is edited ...
	write(t, root, "docs/plan/tasks-P1.md", texts["docs/plan/tasks-P1.md"]+"- [ ] **P1-01** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n")
	code, stderr := post(filepath.Join(root, "docs/plan/tasks-P1.md"))
	if code != 2 || !strings.Contains(stderr, "docs/plan/tasks-P1.md:14: duplicate task ID P1-01") {
		t.Errorf("broken task file: exit %d, stderr %q", code, stderr)
	}
	// ... and when the decision log is edited (the whole plan is linted).
	if code, stderr := post(filepath.Join(root, "docs/plan/decisions.md")); code != 2 || !strings.Contains(stderr, "duplicate task ID") {
		t.Errorf("edit of the decision log: exit %d, stderr %q", code, stderr)
	}
	write(t, root, "docs/plan/tasks-P1.md", texts["docs/plan/tasks-P1.md"])
	write(t, root, "docs/plan/decisions.md", texts["docs/plan/decisions.md"]+"| D-003 | 2026-12-21 | x |\n")
	if code, stderr := post(filepath.Join(root, "docs/plan/decisions.md")); code != 2 || !strings.Contains(stderr, "decision row must have 4 cells") {
		t.Errorf("broken decision log: exit %d, stderr %q", code, stderr)
	}
	// docs/PLAN.md and ordinary docs are not the plan.
	write(t, root, "docs/a.md", "x\n")
	if code, _ := post(filepath.Join(root, "docs/a.md")); code != 0 {
		t.Errorf("docs/a.md: exit %d", code)
	}
}

func TestHookSessionStartSplitPlan(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, "")
	texts := cloneTexts(readSplitTexts(t))
	texts["docs/plan/tasks-P1.md"] = strings.Replace(texts["docs/plan/tasks-P1.md"], "- [ ] **P1-01**", "- [~] **P1-01**", 1)
	for path, text := range texts {
		write(t, root, path, text)
	}
	code, stdout, stderr := runHook(t, c, out, errw, "session-start", map[string]any{"hook_event_name": "SessionStart", "source": "startup", "cwd": root})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"PLAN.md and docs/plan/", "in progress:", "P1-01", "ready (", "P0-02", "PH-01"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestHookSubagentStartMentionsDocsPlan(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	for agent, want := range map[string][]string{
		"fa-implementer": {"PLAN.md or docs/plan/"},
		"fa-docwriter":   {"except docs/plan/**"},
	} {
		code, stdout, stderr := runHook(t, c, out, errw, "subagent-start", map[string]any{"hook_event_name": "SubagentStart", "agent_id": "a1", "agent_type": agent, "cwd": root})
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", agent, code, stderr)
		}
		var res struct {
			HookSpecificOutput struct {
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(res.HookSpecificOutput.AdditionalContext, w) {
				t.Errorf("%s: context lacks %q:\n%s", agent, w, res.HookSpecificOutput.AdditionalContext)
			}
		}
	}
}
