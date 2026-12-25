package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runHook feeds input (a JSON object or raw text) to "harness hook <event>".
type resetString interface {
	Reset()
	String() string
}

func runHook(t *testing.T, c *cli, out, errw resetString, event string, input any) (code int, stdout, stderr string) {
	t.Helper()
	switch v := input.(type) {
	case string:
		c.in = strings.NewReader(v)
	case nil:
		c.in = strings.NewReader("")
	default:
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		c.in = bytes.NewReader(b)
	}
	out.Reset()
	errw.Reset()
	code = c.run([]string{"hook", event})
	return code, out.String(), errw.String()
}

func TestHookPreToolGuard(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	write(t, root, "docs/a.md", "x\n")
	if err := os.Symlink(filepath.Join(root, "PLAN.md"), filepath.Join(root, "docs", "plan-link.md")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	edit := func(agentType, tool, path string) map[string]any {
		m := map[string]any{
			"hook_event_name": "PreToolUse", "session_id": "s1", "cwd": root, "tool_name": tool,
			"tool_input":  map[string]any{"file_path": path, "unknown_field": []int{1}},
			"unknown_top": true,
		}
		if agentType != "" {
			m["agent_id"], m["agent_type"] = "agent-1", agentType
		}
		return m
	}
	bashIn := func(agentType, cmd string) map[string]any {
		m := map[string]any{"hook_event_name": "PreToolUse", "cwd": root, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		if agentType != "" {
			m["agent_id"], m["agent_type"] = "agent-1", agentType
		}
		return m
	}

	tests := []struct {
		name     string
		input    any
		wantCode int
		wantErr  string
	}{
		{"sub-agent edits PLAN.md", edit("fa-implementer", "Edit", filepath.Join(root, "PLAN.md")), 2, "PLAN.md"},
		{"relative path resolves against cwd", edit("fa-implementer", "Write", "PLAN.md"), 2, "PLAN.md"},
		{"symlink to PLAN.md", edit("fa-implementer", "Edit", filepath.Join(root, "docs", "plan-link.md")), 2, "PLAN.md"},
		{"new file below a symlinked dir is fine", edit("fa-implementer", "Write", filepath.Join(root, "docs", "new.md")), 0, ""},
		{"main edits PLAN.md", edit("", "Edit", filepath.Join(root, "PLAN.md")), 0, ""},
		{"sub-agent git commit", bashIn("fa-implementer", "git commit -m x"), 2, "git commit"},
		{"main git commit", bashIn("", "git commit -m x"), 0, ""},
		{"sub-agent go test", bashIn("fa-implementer", "go test ./..."), 0, ""},
		{"reviewer cannot rm", bashIn("fa-reviewer", "rm x"), 2, "reviewer"},
		{"reviewer can diff", bashIn("fa-reviewer", "git diff"), 0, ""},
		{"docwriter outside docs", edit("fa-docwriter", "Edit", filepath.Join(root, "a.go")), 2, "docwriter"},
		{"docwriter inside docs", edit("fa-docwriter", "Edit", filepath.Join(root, "docs", "a.md")), 0, ""},
		{"notebook_path", map[string]any{"cwd": root, "tool_name": "NotebookEdit", "agent_id": "a", "agent_type": "fa-tester",
			"tool_input": map[string]any{"notebook_path": filepath.Join(root, "PLAN.md")}}, 2, "PLAN.md"},
		{"other tool", map[string]any{"cwd": root, "tool_name": "Read", "agent_id": "a", "agent_type": "fa-reviewer", "tool_input": map[string]any{"file_path": "PLAN.md"}}, 0, ""},
		// fail-open: whatever the guard cannot judge is let through with a warning.
		{"invalid JSON", "{not json", 0, "warning"},
		{"empty stdin", nil, 0, "warning"},
		{"wrong type for tool_input", map[string]any{"tool_name": "Edit", "tool_input": "oops", "agent_id": "a", "agent_type": "fa-implementer"}, 0, ""},
		{"no tool_input", map[string]any{"tool_name": "Bash", "agent_id": "a", "agent_type": "fa-implementer"}, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runHook(t, c, out, errw, "pre-tool", tt.input)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", code, tt.wantCode, stdout, stderr)
			}
			if !strings.Contains(stderr, tt.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantErr)
			}
			if code == 2 && stdout != "" {
				t.Errorf("a denial must keep stdout empty (it is ignored with exit 2), got %q", stdout)
			}
		})
	}
}

func TestHookFailOpen(t *testing.T) {
	c, out, errw, _ := newEnvCLI(t, briefPlan)
	for _, event := range []string{"session-start", "subagent-start", "pre-tool", "post-edit", "subagent-stop"} {
		for _, input := range []any{"", "garbage", "[]", "null", `{"tool_name":5}`} {
			code, _, _ := runHook(t, c, out, errw, event, input)
			if code != 0 {
				t.Errorf("%s with input %v: exit %d, want 0 (fail-open)", event, input, code)
			}
		}
	}
	// An unknown event is a configuration mistake, but it must not stop the work either.
	if code, _, stderr := runHook(t, c, out, errw, "bogus", `{}`); code != 0 || !strings.Contains(stderr, "unknown hook event") {
		t.Errorf("unknown event: exit %d, stderr %q", code, stderr)
	}
	// "hook" without an event is a usage error.
	if code := c.run([]string{"hook"}); code != 2 {
		t.Errorf("hook without an event: exit %d, want 2", code)
	}
}

func TestHookRecoversFromPanic(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	c.getwd = func() (string, error) { panic("boom") }
	c.getenv = func(string) string { return "" }
	_ = root
	code, _, stderr := runHook(t, c, out, errw, "session-start", `{}`)
	if code != 0 || !strings.Contains(stderr, "warning") || !strings.Contains(stderr, "boom") {
		t.Errorf("exit %d, stderr %q; want 0 and a warning naming the panic", code, stderr)
	}
}

func TestHookSessionStart(t *testing.T) {
	plan := briefPlan + "\n- [~] **P1-03** In flight — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
	c, out, errw, root := newEnvCLI(t, plan)
	code, stdout, stderr := runHook(t, c, out, errw, "session-start", map[string]any{"hook_event_name": "SessionStart", "source": "startup", "cwd": root})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"P1-03", "In flight", "P1-01", "Type system"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}

	write(t, root, ".harness/handoff.md", "HANDOFF-MARKER\nnext: do things\n")
	_, stdout, _ = runHook(t, c, out, errw, "session-start", map[string]any{"source": "resume", "cwd": root})
	if !strings.Contains(stdout, "HANDOFF-MARKER") {
		t.Errorf("handoff is not shown:\n%s", stdout)
	}

	// A huge handoff is truncated.
	write(t, root, ".harness/handoff.md", strings.Repeat("0123456789", 5000))
	_, stdout, _ = runHook(t, c, out, errw, "session-start", map[string]any{"cwd": root})
	if len(stdout) > 12000 {
		t.Errorf("output is %d bytes; the handoff must be truncated", len(stdout))
	}

	// No PLAN.md: nothing to say, still exit 0.
	c2, out2, errw2, _ := newEnvCLI(t, "")
	if code, stdout, _ := runHook(t, c2, out2, errw2, "session-start", `{}`); code != 0 || strings.Contains(stdout, "P1-") {
		t.Errorf("without PLAN.md: exit %d, stdout %q", code, stdout)
	}
}

func TestHookSubagentStart(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	tests := []struct {
		agentType string
		want      []string
		notWant   []string
	}{
		{"fa-implementer", []string{filepath.Join(root, ".ref"), "harness-report", "PLAN.md"}, []string{"docs/**"}},
		{"fa-reviewer", []string{filepath.Join(root, ".ref"), "harness-report", "read-only"}, nil},
		{"fa-docwriter", []string{"docs/**", "harness-report"}, nil},
		{"fa-designer", []string{filepath.Join(root, ".ref")}, nil},
		{"fa-tester", []string{filepath.Join(root, ".ref")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.agentType, func(t *testing.T) {
			code, stdout, stderr := runHook(t, c, out, errw, "subagent-start", map[string]any{
				"hook_event_name": "SubagentStart", "agent_id": "a1", "agent_type": tt.agentType, "cwd": root})
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			var res struct {
				HookSpecificOutput struct {
					HookEventName     string `json:"hookEventName"`
					AdditionalContext string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal([]byte(stdout), &res); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
			}
			if res.HookSpecificOutput.HookEventName != "SubagentStart" {
				t.Errorf("hookEventName = %q", res.HookSpecificOutput.HookEventName)
			}
			ctx := res.HookSpecificOutput.AdditionalContext
			for _, w := range tt.want {
				if !strings.Contains(ctx, w) {
					t.Errorf("context lacks %q:\n%s", w, ctx)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(ctx, w) {
					t.Errorf("context must not contain %q:\n%s", w, ctx)
				}
			}
		})
	}

	// Agents that are not part of the harness get nothing.
	_, stdout, _ := runHook(t, c, out, errw, "subagent-start", map[string]any{"agent_id": "a1", "agent_type": "Explore", "cwd": root})
	if stdout != "" {
		t.Errorf("non-harness agent got %q", stdout)
	}
}

func hasGofmt() bool { _, err := exec.LookPath("gofmt"); return err == nil }

func TestHookPostEdit(t *testing.T) {
	if !hasGofmt() {
		t.Skip("gofmt not available")
	}
	c, out, errw, root := newEnvCLI(t, briefPlan)
	const ugly = "package x\nfunc  F( ) {\nreturn\n}\n"
	const pretty = "package x\n\nfunc F() {\n\treturn\n}\n"
	post := func(tool, path string) (int, string) {
		code, _, stderr := runHook(t, c, out, errw, "post-edit", map[string]any{
			"hook_event_name": "PostToolUse", "cwd": root, "tool_name": tool,
			"tool_input": map[string]any{"file_path": path}, "tool_response": map[string]any{"success": true}})
		return code, stderr
	}

	t.Run("gofmt is applied", func(t *testing.T) {
		write(t, root, "pkg/a.go", ugly)
		if code, stderr := post("Edit", filepath.Join(root, "pkg/a.go")); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
		if got := readFile(t, filepath.Join(root, "pkg/a.go")); got != pretty {
			t.Errorf("file = %q, want %q", got, pretty)
		}
	})
	t.Run("relative path and Write", func(t *testing.T) {
		write(t, root, "pkg/b.go", ugly)
		if code, _ := post("Write", "pkg/b.go"); code != 0 {
			t.Fatal(code)
		}
		if got := readFile(t, filepath.Join(root, "pkg/b.go")); got != pretty {
			t.Errorf("file = %q", got)
		}
	})
	t.Run("non-Go files are left alone", func(t *testing.T) {
		write(t, root, "pkg/c.txt", ugly)
		if code, _ := post("Edit", filepath.Join(root, "pkg/c.txt")); code != 0 {
			t.Fatal(code)
		}
		if got := readFile(t, filepath.Join(root, "pkg/c.txt")); got != ugly {
			t.Errorf("file was rewritten: %q", got)
		}
	})
	t.Run(".ref is never rewritten", func(t *testing.T) {
		write(t, root, ".ref/fastapi/x.go", ugly)
		if code, _ := post("Edit", filepath.Join(root, ".ref/fastapi/x.go")); code != 0 {
			t.Fatal(code)
		}
		if got := readFile(t, filepath.Join(root, ".ref/fastapi/x.go")); got != ugly {
			t.Errorf("file was rewritten: %q", got)
		}
	})
	t.Run("syntax errors only warn", func(t *testing.T) {
		write(t, root, "pkg/bad.go", "package x\nfunc (\n")
		code, stderr := post("Edit", filepath.Join(root, "pkg/bad.go"))
		if code != 0 || !strings.Contains(stderr, "warning") {
			t.Errorf("exit %d, stderr %q; want 0 with a warning", code, stderr)
		}
		if got := readFile(t, filepath.Join(root, "pkg/bad.go")); got != "package x\nfunc (\n" {
			t.Errorf("file was changed: %q", got)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		if code, _ := post("Edit", filepath.Join(root, "pkg/gone.go")); code != 0 {
			t.Errorf("exit %d", code)
		}
	})
	t.Run("MultiEdit", func(t *testing.T) {
		write(t, root, "pkg/m.go", ugly)
		if code, _ := post("MultiEdit", filepath.Join(root, "pkg/m.go")); code != 0 {
			t.Fatal(code)
		}
		if got := readFile(t, filepath.Join(root, "pkg/m.go")); got != pretty {
			t.Errorf("file = %q", got)
		}
	})
}

func TestHookPostEditPlanLint(t *testing.T) {
	valid := readFile(t, filepath.Join("testdata", "plan_basic.md"))
	c, out, errw, root := newEnvCLI(t, valid)
	post := func(path string) (int, string) {
		code, _, stderr := runHook(t, c, out, errw, "post-edit", map[string]any{
			"cwd": root, "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
		return code, stderr
	}
	// A structurally valid PLAN.md: lint's errors (not warnings) matter.
	if code, stderr := post(filepath.Join(root, "PLAN.md")); code != 0 {
		t.Fatalf("clean plan: exit %d: %s", code, stderr)
	}
	broken := valid + "\n- [ ] **P0-02** Duplicate — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n"
	write(t, root, "PLAN.md", broken)
	code, stderr := post(filepath.Join(root, "PLAN.md"))
	if code != 2 || !strings.Contains(stderr, "duplicate task ID P0-02") {
		t.Errorf("broken plan: exit %d, stderr %q; want 2 with the lint error", code, stderr)
	}
	// Another PLAN.md elsewhere is not the plan.
	write(t, root, "docs/PLAN.md", broken)
	if code, _ := post(filepath.Join(root, "docs/PLAN.md")); code != 0 {
		t.Errorf("docs/PLAN.md must not be linted, exit %d", code)
	}
}

func TestExecCmdDefault(t *testing.T) {
	c := &cli{}
	out, err := c.execCmd(t.TempDir(), 5*time.Second, "sh", "-c", "echo hi; echo err >&2; exit 3")
	if err == nil || !strings.Contains(string(out), "hi") || !strings.Contains(string(out), "err") {
		t.Errorf("out=%q err=%v; want combined output and an error", out, err)
	}
	if _, err := c.execCmd(t.TempDir(), 100*time.Millisecond, "sleep", "5"); err == nil {
		t.Error("a command exceeding the timeout must fail")
	}
}
