package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// bigInput builds a PreToolUse input with a content field of the given size.
// order selects where the interesting fields sit relative to the content.
func bigInput(t *testing.T, tool string, toolInput map[string]any, agent bool, size int, contentFirst bool) string {
	t.Helper()
	var b bytes.Buffer
	content := strings.Repeat("x", size)
	enc := func(v any) string { j, _ := json.Marshal(v); return string(j) }
	b.WriteString(`{"hook_event_name":"PreToolUse","session_id":"s"`)
	if contentFirst {
		b.WriteString(`,"tool_input":{"content":` + enc(content))
		for k, v := range toolInput {
			b.WriteString(`,` + enc(k) + `:` + enc(v))
		}
		b.WriteString(`}`)
	}
	b.WriteString(`,"cwd":` + enc("/nonexistent-cwd") + `,"tool_name":` + enc(tool))
	if agent {
		b.WriteString(`,"agent_id":"a1","agent_type":"fa-implementer"`)
	}
	if !contentFirst {
		b.WriteString(`,"tool_input":{`)
		first := true
		for k, v := range toolInput {
			if !first {
				b.WriteString(",")
			}
			first = false
			b.WriteString(enc(k) + ":" + enc(v))
		}
		if !first {
			b.WriteString(",")
		}
		b.WriteString(`"content":` + enc(content) + `,"other":{"deep":[1,{"x":"}"}]}}`)
	}
	b.WriteString(`}`)
	return b.String()
}

func TestHookPreToolOversizedInput(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	plan := filepath.Join(root, "PLAN.md")
	size := maxInput + 1024
	tests := []struct {
		name     string
		input    func() string
		wantCode int
		wantErr  string
	}{
		{"huge Write to PLAN.md by a sub-agent", func() string {
			return bigInput(t, "Write", map[string]any{"file_path": plan}, true, size, false)
		}, 2, "PLAN.md"},
		{"huge content before the file path", func() string {
			return bigInput(t, "Write", map[string]any{"file_path": plan}, true, size, true)
		}, 2, "PLAN.md"},
		{"huge Write to an ordinary file", func() string {
			return bigInput(t, "Write", map[string]any{"file_path": filepath.Join(root, "docs", "big.txt")}, true, size, false)
		}, 0, ""},
		{"huge Write by the main session", func() string {
			return bigInput(t, "Write", map[string]any{"file_path": plan}, false, size, false)
		}, 0, ""},
		{"huge Write with no file path", func() string {
			return bigInput(t, "Write", map[string]any{}, true, size, false)
		}, 2, "cannot find the target"},
		{"huge Bash command with git commit", func() string {
			return bigInput(t, "Bash", map[string]any{"command": "git commit -m x # " + strings.Repeat("y", 100)}, true, size, false)
		}, 2, "git commit"},
		{"truncated huge input, edit tool known", func() string {
			s := bigInput(t, "Write", map[string]any{"file_path": plan}, true, size, false)
			return s[:len(s)-200] // cut inside the document
		}, 2, "cannot read the input"},
		{"truncated huge input without a sub-agent", func() string {
			s := bigInput(t, "Write", map[string]any{"file_path": plan}, false, size, false)
			return s[:len(s)-200]
		}, 0, "warning"},
		{"huge input of another tool", func() string {
			return bigInput(t, "Read", map[string]any{"file_path": plan}, true, size, false)
		}, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runHook(t, c, out, errw, "pre-tool", tt.input())
			if code != tt.wantCode || !strings.Contains(stderr, tt.wantErr) {
				t.Fatalf("exit %d, stderr %q; want exit %d with %q", code, truncate(stderr, 300), tt.wantCode, tt.wantErr)
			}
		})
	}
	// Other events do not stream: an oversized input is a warning and fails open.
	code, _, stderr := runHook(t, c, out, errw, "subagent-stop", bigInput(t, "Write", map[string]any{"file_path": plan}, true, size, false))
	if code != 0 || !strings.Contains(stderr, "exceeds") {
		t.Errorf("subagent-stop: exit %d stderr %q", code, truncate(stderr, 200))
	}
}

func TestStreamHookInput(t *testing.T) {
	in, err := streamHookInput(strings.NewReader(`{"a":[1,2,{"b":"}"}],"tool_name":"Edit","tool_input":{"x":{"y":[]},"file_path":"/p/q","command":"ls"},"agent_id":"z","cwd":7,"agent_type":"fa-tester"}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.ToolName != "Edit" || in.AgentID != "z" || in.AgentType != "fa-tester" || in.toolString("file_path") != "/p/q" || in.toolString("command") != "ls" || in.Cwd != "" {
		t.Errorf("got %+v", in)
	}
	if _, err := streamHookInput(strings.NewReader(`[]`)); err == nil {
		t.Error("an array must be an error")
	}
	if in, err := streamHookInput(strings.NewReader(`{"tool_name":"Write","tool_input":{"file_path":"/p"`)); err == nil || in.ToolName != "Write" {
		t.Errorf("truncated: tool %q err %v; want the tool name and an error", in.ToolName, err)
	}
	// "tool_input" that is not an object is skipped.
	if in, err := streamHookInput(strings.NewReader(`{"tool_input":[1,[2]],"tool_name":"Bash"}`)); err != nil || in.ToolName != "Bash" {
		t.Errorf("err %v tool %q", err, in.ToolName)
	}
}

// The wrapper keeps using the last binary that built when the source is broken.
func TestWrapperKeepsPreviousBinaryWhenBuildFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash wrapper")
	}
	for _, tool := range []string{"go", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "not available")
		}
	}
	wrapper, err := os.ReadFile(filepath.Join("..", "..", "scripts", "harness"))
	if err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	write(t, root, "go.mod", "module example.com/w\n\ngo 1.25\n")
	write(t, root, "tools/harness/main.go", "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v1\") }\n")
	write(t, root, "scripts/harness", string(wrapper))
	if err := os.Chmod(filepath.Join(root, "scripts", "harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func() (string, string, int) {
		cmd := exec.Command(filepath.Join(root, "scripts", "harness"))
		cmd.Env = append(os.Environ(), "HARNESS_ROOT="+root)
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return strings.TrimSpace(o.String()), e.String(), code
	}
	if out, errOut, code := run(); out != "v1" || code != 0 {
		t.Fatalf("first run: %q %q %d", out, errOut, code)
	}
	time.Sleep(1100 * time.Millisecond) // make the broken source newer than the binary
	write(t, root, "tools/harness/main.go", "package main\n\nfunc main() { this does not compile }\n")
	out, errOut, code := run()
	if out != "v1" || code != 0 || !strings.Contains(errOut, "previous binary") {
		t.Fatalf("broken source: out %q stderr %q code %d; want the old binary to run", out, errOut, code)
	}
	// It is not rebuilt on every call while the source stays broken ...
	if _, errOut, _ := run(); strings.Contains(errOut, "build failed") {
		t.Errorf("second run rebuilt a source that did not change: %q", errOut)
	}
	// ... and a fixed source takes over again.
	time.Sleep(1100 * time.Millisecond)
	write(t, root, "tools/harness/main.go", "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v2\") }\n")
	if out, errOut, _ := run(); out != "v2" {
		t.Errorf("fixed source: %q %q", out, errOut)
	}
}

func TestWrapperWithoutPreviousBinaryFailsOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash wrapper")
	}
	wrapper, err := os.ReadFile(filepath.Join("..", "..", "scripts", "harness"))
	if err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	write(t, root, "go.mod", "module example.com/w\n\ngo 1.25\n")
	write(t, root, "tools/harness/main.go", "package main\n\nfunc main() { broken }\n")
	write(t, root, "scripts/harness", string(wrapper))
	if err := os.Chmod(filepath.Join(root, "scripts", "harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(root, "scripts", "harness"))
	cmd.Env = append(os.Environ(), "HARNESS_ROOT="+root)
	var e bytes.Buffer
	cmd.Stderr = &e
	if err := cmd.Run(); err != nil || !strings.Contains(e.String(), "no previous binary") {
		t.Errorf("err %v stderr %q; want exit 0 and a warning", err, e.String())
	}
}

// A timeout kills the whole process group, not only the shell.
func TestExecCmdTimeoutKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	c := &cli{}
	start := time.Now()
	_, err := c.execCmd(dir, 500*time.Millisecond, "sh", "-c", "sleep 60 & echo $! > "+pidFile+"; wait")
	if err == nil {
		t.Fatal("want a timeout error")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if pid <= 0 {
		t.Fatalf("bad pid %q", data)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("the background child (pid %d) survived the timeout", pid)
}

func TestReportedViolationsIgnoreCase(t *testing.T) {
	got := reportedViolations([]string{"plan.md", "Plan.MD", ".REF/a", ".Ref", ".git/config", ".GIT/x", "schema/a.go", ".gitignore", ".github/x.yml",
		".claude/worktrees/x/a.go", ".claudeignore"}, nil)
	if len(got) != 6 {
		t.Fatalf("got %d violations: %q", len(got), got)
	}
	for _, v := range got {
		if strings.HasPrefix(v, "schema") || strings.HasPrefix(v, ".gitignore") || strings.HasPrefix(v, ".github") ||
			strings.HasPrefix(v, ".claude/worktrees") || strings.HasPrefix(v, ".claudeignore") {
			t.Errorf("wrongly reported: %s", v)
		}
	}
}

func TestReportedViolationsHarnessConfig(t *testing.T) {
	got := reportedViolations([]string{".claude/settings.json", ".claude/settings.local.json", ".claude/agents/fa-tester.md", ".Claude/SKILLS/x/SKILL.md",
		".claude/workflows/w.js", "tools/harness/hook.go"}, []string{"tools/harness/**", ".claude/**"})
	if len(got) != 5 {
		t.Fatalf("got %d violations: %q", len(got), got)
	}
	for _, v := range got {
		if !strings.Contains(v, "orchestrator only") {
			t.Errorf("unexpected message %q", v)
		}
	}
}

func TestHookPostEditPlanLintIgnoresCase(t *testing.T) {
	valid := readFile(t, filepath.Join("testdata", "plan_basic.md"))
	c, out, errw, root := newEnvCLI(t, valid)
	write(t, root, "PLAN.md", valid+"\n- [ ] **P0-02** dup — deps: none — agent: `impl`\n  - Content: x\n  - DoD: y\n")
	// A path in another letter case still names PLAN.md on a case-insensitive file system.
	alt := filepath.Join(root, "plan.md")
	if _, err := os.Stat(alt); err != nil {
		t.Skip("case-sensitive file system")
	}
	code, _, stderr := runHook(t, c, out, errw, "post-edit", map[string]any{"cwd": root, "tool_name": "Edit", "tool_input": map[string]any{"file_path": alt}})
	if code != 2 || !strings.Contains(stderr, "duplicate task ID") {
		t.Errorf("exit %d stderr %q", code, stderr)
	}
}
