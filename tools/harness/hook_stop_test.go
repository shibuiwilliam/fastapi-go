package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeExec struct {
	calls   []string
	out     string
	err     error
	timeout time.Duration
}

func (f *fakeExec) run(dir string, timeout time.Duration, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	f.timeout = timeout
	return []byte(f.out), f.err
}

const stopImpl = `{"task":"P1-03","role":"impl","status":"done","summary":"did it","files_changed":["schema/a.go"],` +
	`"tests":[{"cmd":"go test ./schema/...","result":"pass"}],"compat_notes":[],"decisions_needed":[],"followups":[]}`

func stopMsg(report string) string { return "All done.\n\n```harness-report\n" + report + "\n```\n" }

// stopEnv builds a cli and the hook input of one sub-agent stop.
func stopEnv(t *testing.T) (c *cli, ex *fakeExec, in map[string]any, root string, run func(msg string) (code int, stdout, stderr string)) {
	t.Helper()
	cc, o, e, r := newEnvCLI(t, briefPlan)
	ex = &fakeExec{}
	cc.execFn = ex.run
	write(t, r, "scripts/verify-quick", "#!/bin/sh\n")
	in = map[string]any{"hook_event_name": "SubagentStop", "session_id": "s1", "cwd": r, "agent_id": "agent-1", "agent_type": "fa-implementer"}
	run = func(msg string) (int, string, string) {
		in["last_assistant_message"] = msg
		return runHook(t, cc, o, e, "subagent-stop", in)
	}
	return cc, ex, in, r, run
}

// blockReason decodes {"decision":"block","reason":...}; ok is false when stdout is empty.
func blockReason(t *testing.T, stdout string) (reason string, blocked bool) {
	t.Helper()
	if strings.TrimSpace(stdout) == "" {
		return "", false
	}
	var res struct {
		Decision      string `json:"decision"`
		Reason        string `json:"reason"`
		SystemMessage string `json:"systemMessage"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if res.Decision == "block" {
		return res.Reason, true
	}
	return res.SystemMessage, false
}

func TestSubagentStopReportGate(t *testing.T) {
	tests := []struct {
		name      string
		agentType string
		msg       string
		wantBlock string // substring of the reason; "" = accepted
	}{
		{"valid impl report", "fa-implementer", stopMsg(stopImpl), ""},
		{"no report block", "fa-implementer", "I did the work, trust me.", "harness-report"},
		{"empty message", "fa-implementer", "", "harness-report"},
		{"broken JSON", "fa-implementer", stopMsg(`{"task":"P1-03",`), "invalid"},
		{"unclosed fence", "fa-implementer", "```harness-report\n" + stopImpl + "\n", "not closed"},
		{"invalid status", "fa-implementer", stopMsg(strings.Replace(stopImpl, `"done"`, `"great"`, 1)), "status"},
		{"role does not match the agent", "fa-implementer", stopMsg(strings.Replace(stopImpl, `"impl"`, `"test"`, 1)), "role"},
		{"valid test report from tester", "fa-tester", stopMsg(strings.Replace(stopImpl, `"impl"`, `"test"`, 1)), ""},
		{"valid design report", "fa-designer", stopMsg(strings.Replace(stopImpl, `"impl"`, `"design"`, 1)), ""},
		{"valid docs report", "fa-docwriter", stopMsg(strings.Replace(stopImpl, `"impl"`, `"docs"`, 1)), ""},
		{"valid review report", "fa-reviewer", stopMsg(`{"task":"P1-03","role":"review","verdict":"approve","findings":[]}`), ""},
		{"review: major but approve", "fa-reviewer", stopMsg(`{"task":"P1-03","role":"review","verdict":"approve","findings":[{"severity":"major","file":"a","line":1,"summary":"s"}]}`), "request_changes"},
		{"review report from an implementer", "fa-implementer", stopMsg(`{"task":"P1-03","role":"review","verdict":"approve","findings":[]}`), "role"},
		{"decisions_needed with done", "fa-implementer", stopMsg(strings.Replace(stopImpl, `"decisions_needed":[]`, `"decisions_needed":["x"]`, 1)), "needs_design"},
		{"not a harness agent", "general-purpose", "no report at all", ""},
		{"empty agent type", "", "no report at all", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ex, in, root, run := stopEnv(t)
			in["agent_type"] = tt.agentType
			code, stdout, stderr := run(tt.msg)
			if code != 0 {
				t.Fatalf("exit %d (a gate decision is carried by stdout, not the exit code): %s", code, stderr)
			}
			reason, blocked := blockReason(t, stdout)
			if tt.wantBlock == "" {
				if blocked {
					t.Fatalf("blocked: %s", reason)
				}
				if tt.agentType == "general-purpose" || tt.agentType == "" {
					if len(ex.calls) != 0 {
						t.Errorf("non-harness agents must not run gates: %v", ex.calls)
					}
					return
				}
				// Accepted reports are recorded.
				ents, _ := os.ReadDir(runDir(root, "P1-03"))
				var found bool
				for _, e := range ents {
					found = found || strings.HasSuffix(e.Name(), "-report.json")
				}
				if !found {
					t.Errorf("accepted report was not recorded in %s", runDir(root, "P1-03"))
				}
				return
			}
			if !blocked || !strings.Contains(reason, tt.wantBlock) {
				t.Fatalf("blocked=%v reason=%q; want a block mentioning %q", blocked, reason, tt.wantBlock)
			}
			if len(ex.calls) != 0 {
				t.Errorf("gates must not run for an invalid report: %v", ex.calls)
			}
			if listing, _ := os.ReadDir(runDir(root, "P1-03")); len(listing) != 0 {
				t.Errorf("an invalid report must not be recorded: %v", listing)
			}
		})
	}
}

func TestSubagentStopBlockedStatusSkipsGates(t *testing.T) {
	for _, status := range []string{"blocked", "needs_design"} {
		t.Run(status, func(t *testing.T) {
			_, ex, _, _, run := stopEnv(t)
			ex.err = errors.New("verify would fail")
			rep := strings.Replace(stopImpl, `"done"`, `"`+status+`"`, 1)
			if status == "needs_design" {
				rep = strings.Replace(rep, `"decisions_needed":[]`, `"decisions_needed":["q"]`, 1)
			}
			code, stdout, stderr := run(stopMsg(rep))
			if reason, blocked := blockReason(t, stdout); code != 0 || blocked {
				t.Fatalf("exit %d blocked=%v %s %s", code, blocked, reason, stderr)
			}
			if len(ex.calls) != 0 {
				t.Errorf("gates ran: %v", ex.calls)
			}
		})
	}
}

func TestSubagentStopVerifyQuick(t *testing.T) {
	t.Run("passes", func(t *testing.T) {
		_, ex, _, _, run := stopEnv(t)
		ex.out = "verify-quick: ok"
		_, stdout, _ := run(stopMsg(stopImpl))
		if reason, blocked := blockReason(t, stdout); blocked {
			t.Fatalf("blocked: %s", reason)
		}
		if len(ex.calls) != 1 || !strings.HasSuffix(ex.calls[0], "scripts/verify-quick schema/a.go") {
			t.Errorf("calls = %q; want one run of scripts/verify-quick limited to the reported package", ex.calls)
		}
		if ex.timeout < time.Minute {
			t.Errorf("timeout %v is too short for a Go test run", ex.timeout)
		}
	})
	t.Run("fails", func(t *testing.T) {
		_, ex, _, root, run := stopEnv(t)
		ex.out = strings.Repeat("noise\n", 500) + "FAIL [schema] go test\n    --- FAIL: TestX\n"
		ex.err = errors.New("exit status 1")
		code, stdout, _ := run(stopMsg(stopImpl))
		reason, blocked := blockReason(t, stdout)
		if code != 0 || !blocked {
			t.Fatalf("exit %d blocked=%v", code, blocked)
		}
		if !strings.Contains(reason, "verify-quick") || !strings.Contains(reason, "--- FAIL: TestX") {
			t.Errorf("reason lacks the failure:\n%s", reason)
		}
		if len(reason) > 8000 {
			t.Errorf("reason is %d bytes; the output must be cut to its tail", len(reason))
		}
		logs, _ := filepath.Glob(filepath.Join(runDir(root, "P1-03"), "verify-*.log"))
		if len(logs) != 1 || !strings.Contains(readFile(t, logs[0]), "noise") {
			t.Errorf("verify log = %v; want one file with the full output", logs)
		}
		// A report that failed the gate is not recorded yet.
		if recs, _ := filepath.Glob(filepath.Join(runDir(root, "P1-03"), "*-report.json")); len(recs) != 0 {
			t.Errorf("recorded despite the rejection: %v", recs)
		}
	})
	t.Run("not run for review, docs and design", func(t *testing.T) {
		for agent, role := range map[string]string{"fa-reviewer": "review", "fa-docwriter": "docs", "fa-designer": "design"} {
			_, ex, in, _, run := stopEnv(t)
			in["agent_type"] = agent
			rep := strings.Replace(stopImpl, `"impl"`, `"`+role+`"`, 1)
			if role == "review" {
				rep = `{"task":"P1-03","role":"review","verdict":"approve","findings":[]}`
			}
			if _, stdout, _ := run(stopMsg(rep)); strings.Contains(stdout, "block") {
				t.Errorf("%s: %s", agent, stdout)
			}
			if len(ex.calls) != 0 {
				t.Errorf("%s: gates ran: %v", agent, ex.calls)
			}
		}
	})
	t.Run("tester is gated too", func(t *testing.T) {
		_, ex, in, _, run := stopEnv(t)
		in["agent_type"] = "fa-tester"
		ex.err = errors.New("exit status 1")
		_, stdout, _ := run(stopMsg(strings.Replace(stopImpl, `"impl"`, `"test"`, 1)))
		if _, blocked := blockReason(t, stdout); !blocked {
			t.Error("tester was not gated")
		}
	})
	t.Run("missing script is a warning, not a block", func(t *testing.T) {
		_, ex, _, root, run := stopEnv(t)
		if err := os.Remove(filepath.Join(root, "scripts/verify-quick")); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := run(stopMsg(stopImpl))
		if _, blocked := blockReason(t, stdout); code != 0 || blocked || !strings.Contains(stderr, "warning") {
			t.Errorf("exit %d stdout %q stderr %q", code, stdout, stderr)
		}
		if len(ex.calls) != 0 {
			t.Errorf("calls: %v", ex.calls)
		}
	})
}

func TestSubagentStopRejectionCap(t *testing.T) {
	_, ex, in, root, run := stopEnv(t)
	ex.err = errors.New("exit status 1")
	ex.out = "FAIL"
	for i := 1; i <= 3; i++ {
		_, stdout, _ := run(stopMsg(stopImpl))
		if _, blocked := blockReason(t, stdout); !blocked {
			t.Fatalf("attempt %d was not blocked: %q", i, stdout)
		}
	}
	// The fourth attempt is let through: the orchestrator takes over.
	code, stdout, stderr := run(stopMsg(stopImpl))
	msg, blocked := blockReason(t, stdout)
	if code != 0 || blocked {
		t.Fatalf("attempt 4: exit %d blocked=%v %s", code, blocked, stdout)
	}
	if !strings.Contains(msg+stderr, "3") {
		t.Errorf("the caller is not told about the exhausted retries: %q / %q", msg, stderr)
	}
	// The report is recorded together with the number of rejections.
	recs, _ := filepath.Glob(filepath.Join(runDir(root, "P1-03"), "*-report.json"))
	if len(recs) != 1 {
		t.Fatalf("reports = %v", recs)
	}
	metrics := readFile(t, metricsPath(root))
	if !strings.Contains(metrics, `"gate_rejections":3`) {
		t.Errorf("metrics = %s", metrics)
	}
	// Another agent starts with a clean count.
	in["agent_id"] = "agent-2"
	if _, stdout, _ := run(stopMsg(stopImpl)); !strings.Contains(stdout, `"block"`) {
		t.Errorf("a new agent must be gated again: %q", stdout)
	}
}

func TestSubagentStopRejectionCountsAreRecorded(t *testing.T) {
	_, ex, _, root, run := stopEnv(t)
	// Two missing reports, then a good one.
	for range 2 {
		if _, stdout, _ := run("no report"); !strings.Contains(stdout, `"block"`) {
			t.Fatalf("not blocked: %q", stdout)
		}
	}
	_, stdout, _ := run(stopMsg(stopImpl))
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("accepted stop must print nothing, got %q", stdout)
	}
	if !strings.Contains(readFile(t, metricsPath(root)), `"gate_rejections":2`) {
		t.Errorf("metrics = %s", readFile(t, metricsPath(root)))
	}
	if len(ex.calls) != 1 {
		t.Errorf("calls = %v", ex.calls)
	}
	// The counter is cleared once the agent is accepted.
	if left, _ := filepath.Glob(filepath.Join(harnessDir(root), "gate", "*")); len(left) != 0 {
		t.Errorf("gate state left behind: %v", left)
	}
}

func TestSubagentStopTranscriptFallback(t *testing.T) {
	// A fresh environment so that the transcript is the only source.
	cc, out, errw, root2 := newEnvCLI(t, briefPlan)
	ex := &fakeExec{}
	cc.execFn = ex.run
	write(t, root2, "scripts/verify-quick", "")
	tr := filepath.Join(root2, "agent.jsonl")
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"do it"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{}}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"early text"}]}}`,
		`not json at all`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":` + jsonString(stopMsg(stopImpl)) + `}]}}`,
	}
	if err := os.WriteFile(tr, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runHook(t, cc, out, errw, "subagent-stop", map[string]any{
		"cwd": root2, "agent_id": "t1", "agent_type": "fa-implementer", "agent_transcript_path": tr})
	if reason, blocked := blockReason(t, stdout); code != 0 || blocked {
		t.Fatalf("exit %d blocked=%v %s %s", code, blocked, reason, stderr)
	}
	if recs, _ := filepath.Glob(filepath.Join(runDir(root2, "P1-03"), "*-report.json")); len(recs) != 1 {
		t.Errorf("report from the transcript was not recorded: %v", recs)
	}

	// A transcript whose last assistant message has no report is rejected.
	lines = append(lines, `{"type":"assistant","message":{"role":"assistant","content":"just prose"}}`)
	if err := os.WriteFile(tr, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ = runHook(t, cc, out, errw, "subagent-stop", map[string]any{
		"cwd": root2, "agent_id": "t2", "agent_type": "fa-implementer", "agent_transcript_path": tr})
	if _, blocked := blockReason(t, stdout); !blocked {
		t.Errorf("a final message without a report was accepted: %q", stdout)
	}

	// No message and no readable transcript: the gate cannot judge and lets the agent go.
	code, stdout, stderr = runHook(t, cc, out, errw, "subagent-stop", map[string]any{
		"cwd": root2, "agent_id": "t3", "agent_type": "fa-implementer", "agent_transcript_path": filepath.Join(root2, "missing.jsonl")})
	if _, blocked := blockReason(t, stdout); code != 0 || blocked || !strings.Contains(stderr, "warning") {
		t.Errorf("exit %d stdout %q stderr %q; want a warning and no block", code, stdout, stderr)
	}
	code, stdout, stderr = runHook(t, cc, out, errw, "subagent-stop", map[string]any{
		"cwd": root2, "agent_id": "t4", "agent_type": "fa-implementer"})
	if _, blocked := blockReason(t, stdout); code != 0 || blocked || !strings.Contains(stderr, "warning") {
		t.Errorf("exit %d stdout %q stderr %q; want a warning and no block", code, stdout, stderr)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// reportWith builds an impl report for P1-03 with the given files_changed and status.
func reportWith(status string, files ...string) string {
	b, _ := json.Marshal(map[string]any{
		"task": "P1-03", "role": "impl", "status": status, "summary": "did it", "files_changed": files,
		"tests": []any{}, "compat_notes": []string{}, "decisions_needed": []string{}, "followups": []string{},
	})
	return stopMsg(string(b))
}

// parallelEnv is a temporary git repository in which agent A (fa-implementer,
// task P1-03, scope schema/**) is about to stop while agent B has made its own
// uncommitted changes in the same tree.
type parallelEnv struct {
	run  func(msg string) (int, string, string)
	root string
	ex   *fakeExec
}

func newParallelEnv(t *testing.T, scope []string) *parallelEnv {
	t.Helper()
	c, o, e, root := gitRepo(t)
	ex := &fakeExec{}
	c.execFn = ex.run
	write(t, root, "scripts/verify-quick", "")
	meta, _ := json.Marshal(briefMeta{Task: "P1-03", Role: "impl", Scope: scope})
	write(t, root, ".harness/runs/P1-03/001-impl-brief.json", string(meta))
	write(t, root, ".harness/runs/P1-03/001-impl-brief.md", "brief")
	in := map[string]any{"cwd": root, "agent_id": "a1", "agent_type": "fa-implementer"}
	return &parallelEnv{root: root, ex: ex, run: func(msg string) (int, string, string) {
		in["last_assistant_message"] = msg
		return runHook(t, c, o, e, "subagent-stop", in)
	}}
}

// The gate looks only at what the agent reported in files_changed: changes made
// by other agents in the same tree (and the state of .ref/) are not its business.
func TestSubagentStopScopeUsesReportedFiles(t *testing.T) {
	abs := func(root, rel string) string { return filepath.Join(root, rel) }
	tests := []struct {
		name      string
		scope     []string
		files     func(root string) []string
		other     func(t *testing.T, root string) // agent B's work, present in the tree
		wantBlock []string                        // substrings of the reason; nil = accepted
		verifyArg string                          // expected arguments of verify-quick ("" = not run)
	}{
		{
			name:  "B's changes outside A's scope are ignored",
			scope: []string{"schema/**"},
			files: func(string) []string { return []string{"schema/a.go"} },
			other: func(t *testing.T, root string) {
				write(t, root, "docs/x.md", "B\n")
				write(t, root, "request.go", "package b\n")
			},
			verifyArg: "schema/a.go",
		},
		{
			name:  "B's broken Go package and .ref changes are ignored",
			scope: []string{"schema/**"},
			files: func(string) []string { return []string{"schema/a.go"} },
			other: func(t *testing.T, root string) {
				write(t, root, "other/broken.go", "package other\nfunc (\n")
				write(t, root, ".ref/fastapi/f.py", "B tampered with a different size\n")
			},
			verifyArg: "schema/a.go",
		},
		{
			name:      "B edited PLAN.md meanwhile (orchestrator): ignored",
			scope:     []string{"schema/**"},
			files:     func(string) []string { return []string{"schema/a.go"} },
			other:     func(t *testing.T, root string) { write(t, root, "PLAN.md", "# updated\n") },
			verifyArg: "schema/a.go",
		},
		{
			name:      "A reports a file outside its scope",
			scope:     []string{"schema/**"},
			files:     func(string) []string { return []string{"schema/a.go", "docs/x.md"} },
			wantBlock: []string{"docs/x.md", "outside the allowed scope"},
			verifyArg: "schema/a.go",
		},
		{
			name:      "A reports a file by absolute path inside its scope",
			scope:     []string{"schema/**"},
			files:     func(root string) []string { return []string{abs(root, "schema/a.go")} },
			verifyArg: "schema/a.go",
		},
		{
			name:      "A reports a file by absolute path outside its scope",
			scope:     []string{"schema/**"},
			files:     func(root string) []string { return []string{abs(root, "docs/x.md")} },
			wantBlock: []string{"docs/x.md"},
		},
		{
			name:      "dotted relative paths are normalized",
			scope:     []string{"schema/**"},
			files:     func(string) []string { return []string{"./schema/../schema/a.go", "docs/../docs/y.md"} },
			wantBlock: []string{"docs/y.md"},
			verifyArg: "schema/a.go",
		},
		{
			name:      "A lists PLAN.md",
			scope:     []string{"schema/**", "PLAN.md"},
			files:     func(string) []string { return []string{"schema/a.go", "PLAN.md"} },
			wantBlock: []string{"PLAN.md", "files_changed"},
			verifyArg: "schema/a.go",
		},
		{
			name:      "A lists a file in .ref",
			scope:     nil,
			files:     func(string) []string { return []string{".ref/fastapi/f.py"} },
			wantBlock: []string{".ref/fastapi/f.py"},
		},
		{
			name:  "no scope in the brief: only PLAN.md and .ref are protected",
			scope: nil,
			files: func(string) []string { return []string{"docs/x.md"} },
		},
		{
			name:  "files outside the repository cannot be judged and are skipped",
			scope: []string{"schema/**"},
			files: func(string) []string { return []string{"/tmp/scratch/notes.txt", "../elsewhere.go"} },
		},
		{
			name:  "only Go-relevant files select the packages",
			scope: []string{"schema/**", "docs/**"},
			files: func(string) []string {
				return []string{"schema/a.go", "schema/a_test.go", "docs/x.md", "schema/testdata/t.json", "schema/sub/b.go"}
			},
			verifyArg: "schema/a.go schema/a_test.go schema/testdata/t.json schema/sub/b.go",
		},
		{
			name:  "no Go files: verify-quick is not run",
			scope: []string{"docs/**"},
			files: func(string) []string { return []string{"docs/x.md"} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newParallelEnv(t, tt.scope)
			if tt.other != nil {
				tt.other(t, env.root)
			}
			code, stdout, stderr := env.run(reportWith("done", tt.files(env.root)...))
			reason, blocked := blockReason(t, stdout)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			if tt.wantBlock == nil {
				if blocked {
					t.Fatalf("blocked: %s", reason)
				}
			} else {
				if !blocked {
					t.Fatalf("not blocked; want a block mentioning %q (stdout %q)", tt.wantBlock, stdout)
				}
				for _, w := range tt.wantBlock {
					if !strings.Contains(reason, w) {
						t.Errorf("reason lacks %q:\n%s", w, reason)
					}
				}
			}
			var got string
			if len(env.ex.calls) > 0 {
				_, got, _ = strings.Cut(env.ex.calls[0], "scripts/verify-quick")
				got = strings.TrimSpace(got)
			}
			if got != tt.verifyArg {
				t.Errorf("verify-quick arguments = %q, want %q", got, tt.verifyArg)
			}
		})
	}
}

func TestSubagentStopEmptyFilesChangedSkipsChecks(t *testing.T) {
	env := newParallelEnv(t, []string{"schema/**"})
	env.ex.err = errors.New("exit status 1")
	write(t, env.root, "docs/x.md", "B\n")
	for name, msg := range map[string]string{
		"empty":   reportWith("done"),
		"missing": stopMsg(`{"task":"P1-03","role":"impl","status":"done","summary":"s"}`),
	} {
		code, stdout, stderr := env.run(msg)
		if reason, blocked := blockReason(t, stdout); code != 0 || blocked {
			t.Fatalf("%s: exit %d blocked=%v %s", name, code, blocked, reason)
		}
		if !strings.Contains(stderr, "files_changed") || !strings.Contains(stderr, "warning") {
			t.Errorf("%s: stderr = %q; want a warning about the empty files_changed", name, stderr)
		}
	}
	if len(env.ex.calls) != 0 {
		t.Errorf("checks ran: %v", env.ex.calls)
	}
	// An invalid report is still sent back.
	if _, stdout, _ := env.run("no report"); !strings.Contains(stdout, `"block"`) {
		t.Errorf("a missing report must still be rejected: %q", stdout)
	}
}

func TestSubagentStopVerifyFailureNamesTheFiles(t *testing.T) {
	env := newParallelEnv(t, []string{"schema/**"})
	env.ex.err = errors.New("exit status 1")
	env.ex.out = "FAIL [schema] go test\n"
	_, stdout, _ := env.run(reportWith("done", "schema/a.go", "docs/x.md"))
	reason, blocked := blockReason(t, stdout)
	if !blocked || !strings.Contains(reason, "schema/a.go") || !strings.Contains(reason, "files_changed") {
		t.Fatalf("blocked=%v reason=%q; want the files from files_changed to be named", blocked, reason)
	}
	// There is no way out through the report: a "followups" note does not change the verdict.
	rep := strings.Replace(reportWith("done", "schema/a.go"), `"followups":[]`, `"followups":["failure is caused by another agent"]`, 1)
	if _, stdout, _ := env.run(rep); !strings.Contains(stdout, `"block"`) {
		t.Errorf("a followups note must not let a failing run through: %q", stdout)
	}
}

func TestSubagentStopBlockedStatusSkipsScope(t *testing.T) {
	env := newParallelEnv(t, []string{"schema/**"})
	_, stdout, _ := env.run(reportWith("blocked", "docs/x.md"))
	if reason, blocked := blockReason(t, stdout); blocked {
		t.Fatalf("blocked: %s", reason)
	}
	if len(env.ex.calls) != 0 {
		t.Errorf("calls: %v", env.ex.calls)
	}
}

// With the real scripts/verify-quick and a real Go module: agent B's broken
// package must not matter, agent A's own broken package must.
func TestSubagentStopRealVerifyQuick(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "verify-quick"))
	if err != nil {
		t.Skip("scripts/verify-quick not found:", err)
	}
	t.Setenv("VERIFY_QUICK_RACE", "0")
	c, o, e, root := gitRepo(t)
	write(t, root, "go.mod", "module example.com/t\n\ngo 1.25\n")
	write(t, root, "schema/a.go", "package schema\n\nfunc A() int { return 1 }\n")
	write(t, root, "other/broken.go", "package other\nfunc (\n") // agent B, still working
	write(t, root, "scripts/verify-quick", string(script))
	if err := os.Chmod(filepath.Join(root, "scripts", "verify-quick"), 0o755); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"cwd": root, "agent_id": "a1", "agent_type": "fa-implementer"}
	run := func(msg string) string {
		in["last_assistant_message"] = msg
		_, stdout, _ := runHook(t, c, o, e, "subagent-stop", in)
		return stdout
	}

	if reason, blocked := blockReason(t, run(reportWith("done", "schema/a.go"))); blocked {
		t.Fatalf("A was sent back because of B's package: %s", reason)
	}
	write(t, root, "schema/a.go", "package schema\n\nfunc A() int { return \n")
	in["agent_id"] = "a2"
	reason, blocked := blockReason(t, run(reportWith("done", "schema/a.go")))
	if !blocked || !strings.Contains(reason, "schema") || strings.Contains(reason, "other") {
		t.Fatalf("blocked=%v; want a rejection about schema only:\n%s", blocked, reason)
	}
}

func TestReportedHelpers(t *testing.T) {
	roots := []string{"/repo", "/repo/.claude/worktrees/w1"}
	rel := normalizeReported([]string{"a.go", "./b/../c.go", "/repo/d/e.go", "/repo/.claude/worktrees/w1/f.go", "/tmp/x", "../up.go", "", "a.go"}, roots)
	want := []string{"a.go", "c.go", "d/e.go", "f.go"}
	if strings.Join(rel, ",") != strings.Join(want, ",") {
		t.Errorf("normalizeReported = %q, want %q", rel, want)
	}
	if got := strings.Join(verifyArgs([]string{"a.go", "x_test.go", "d/testdata/t.txt", "go.mod", "docs/a.md", "Makefile"}), ","); got != "a.go,x_test.go,d/testdata/t.txt,go.mod" {
		t.Errorf("verifyArgs = %q", got)
	}
}

func TestScopeCheckReportedFiles(t *testing.T) {
	c, out, errw, root := gitRepo(t)
	run := func(args ...string) (int, string) {
		out.Reset()
		errw.Reset()
		code := c.run(append([]string{"scope", "check", "P1-03"}, args...))
		return code, errw.String()
	}
	// No snapshot is needed, and whatever else is changed in the tree is ignored.
	write(t, root, "docs/other-agent.md", "B\n")
	if code, stderr := run("--files", "schema/a.go", "--allow", "schema/**"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	code, stderr := run("--files", "schema/a.go", "--files", "docs/x.md", "--allow", "schema/**")
	if code != 1 || !strings.Contains(stderr, "docs/x.md: outside the allowed scope") || strings.Contains(stderr, "other-agent") {
		t.Errorf("exit %d stderr %q", code, stderr)
	}
	if code, stderr := run("--files", "PLAN.md"); code != 1 || !strings.Contains(stderr, "PLAN.md") {
		t.Errorf("PLAN.md: exit %d stderr %q", code, stderr)
	}
	// --reported reads files_changed of the latest recorded report.
	if code, _ := run("--reported"); code != 1 {
		t.Errorf("--reported without a report: exit %d, want 1", code)
	}
	pr, probs := parseReport(strings.TrimSuffix(strings.TrimPrefix(reportWith("done", "schema/a.go", "docs/x.md"), "All done.\n\n```harness-report\n"), "\n```\n"))
	if probs != nil {
		t.Fatal(probs)
	}
	if _, err := c.recordReport(root, pr, 0); err != nil {
		t.Fatal(err)
	}
	code, stderr = run("--reported", "--allow", "schema/**")
	if code != 1 || !strings.Contains(stderr, "docs/x.md") {
		t.Errorf("--reported: exit %d stderr %q", code, stderr)
	}
	if code, stderr := run("--reported", "--allow", "schema/**", "--allow", "docs/**"); code != 0 {
		t.Errorf("--reported inside the scope: exit %d stderr %q", code, stderr)
	}
}
