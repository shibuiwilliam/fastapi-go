package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fence(json string) string {
	return "Final message.\n\n```harness-report\n" + json + "\n```\n"
}

const goodImpl = `{"task":"P1-03","role":"impl","status":"done","summary":"did it","files_changed":["a.go"],` +
	`"tests":[{"cmd":"go test ./...","result":"pass"}],"compat_notes":[],"decisions_needed":[],"followups":[]}`

const goodReview = `{"task":"P1-03","role":"review","verdict":"request_changes","findings":[` +
	`{"severity":"major","file":"a.go","line":42,"summary":"bug","failure_scenario":"x","ref":".ref/y"},` +
	`{"severity":"nit","file":"b.go","line":1,"summary":"style","failure_scenario":"","ref":""}]}`

func TestExtractReportBlock(t *testing.T) {
	tests := []struct {
		name, text, want, err string
	}{
		{"single", fence(`{"a":1}`), `{"a":1}`, ""},
		{"last wins", fence(`{"a":1}`) + "more\n" + fence(`{"a":2}`), `{"a":2}`, ""},
		{"other fences ignored", "```json\n{\"x\":0}\n```\n" + fence(`{"a":1}`), `{"a":1}`, ""},
		{"indented and tilde", "~~~harness-report\n{\"a\":3}\n~~~\n", `{"a":3}`, ""},
		{"crlf", "```harness-report\r\n{\"a\":4}\r\n```\r\n", `{"a":4}`, ""},
		{"longer fence", "````harness-report\n{\"a\":5}\n```\n````\n", "{\"a\":5}\n```", ""},
		{"none", "no block here\n```json\n{}\n```\n", "", "no ```harness-report block"},
		{"unclosed", "```harness-report\n{\"a\":1}\n", "", "not closed"},
		{"empty", "", "", "no ```harness-report block"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extractReportBlock(tt.text)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestParseReport(t *testing.T) {
	tests := []struct {
		name, json string
		wantErrs   []string // substrings, one per expected problem; nil = valid
	}{
		{"impl ok", goodImpl, nil},
		{"review ok", goodReview, nil},
		{"approve no findings", `{"task":"PH-04","role":"review","verdict":"approve","findings":[]}`, nil},
		{"approve with minor", `{"task":"PH-04","role":"review","verdict":"approve","findings":[{"severity":"minor","file":"a","line":1,"summary":"s"}]}`, nil},
		{"optional arrays missing", `{"task":"PH-04","role":"docs","status":"blocked","summary":"s"}`, nil},
		{"design needs_design", `{"task":"P0-05","role":"design","status":"needs_design","summary":"s","decisions_needed":["q"]}`, nil},
		{"not json", `{oops`, []string{"invalid JSON"}},
		{"bad task", `{"task":"x","role":"impl","status":"done","summary":"s"}`, []string{"task"}},
		{"bad role", `{"task":"P1-01","role":"main","status":"done","summary":"s"}`, []string{"role"}},
		{"bad status", `{"task":"P1-01","role":"impl","status":"ok","summary":"s"}`, []string{"status"}},
		{"empty summary", `{"task":"P1-01","role":"impl","status":"done","summary":" "}`, []string{"summary"}},
		{"decisions need needs_design", `{"task":"P1-01","role":"impl","status":"done","summary":"s","decisions_needed":["q"]}`, []string{"needs_design"}},
		{"bad test result", `{"task":"P1-01","role":"impl","status":"done","summary":"s","tests":[{"cmd":"go test","result":"ok"},{"cmd":"","result":"pass"}]}`,
			[]string{"tests[0].result", "tests[1].cmd"}},
		{"wrong type", `{"task":"P1-01","role":"impl","status":"done","summary":"s","files_changed":"a.go"}`, []string{"invalid report"}},
		{"bad verdict", `{"task":"P1-01","role":"review","verdict":"lgtm","findings":[]}`, []string{"verdict"}},
		{"blocker needs request_changes", `{"task":"P1-01","role":"review","verdict":"approve","findings":[{"severity":"blocker","file":"a","line":1,"summary":"s"}]}`, []string{"request_changes"}},
		{"major needs request_changes", `{"task":"P1-01","role":"review","verdict":"approve","findings":[{"severity":"major","file":"a","line":1,"summary":"s"}]}`, []string{"request_changes"}},
		{"bad severity and empty summary", `{"task":"P1-01","role":"review","verdict":"approve","findings":[{"severity":"huge","file":"a","line":-1,"summary":""}]}`,
			[]string{"severity", "summary", "line"}},
		{"trailing data", goodImpl + ` {}`, []string{"invalid"}},
		{"trailing brace", goodImpl + `}`, []string{"invalid"}},
		{"trailing bracket", goodImpl + ` ]`, []string{"invalid"}},
		{"trailing whitespace is fine", goodImpl + " \n\t ", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr, probs := parseReport(tt.json)
			if tt.wantErrs == nil {
				if len(probs) != 0 || pr == nil {
					t.Fatalf("unexpected problems: %v", probs)
				}
				return
			}
			joined := strings.Join(probs, "\n")
			if len(probs) != len(tt.wantErrs) {
				t.Errorf("problems = %q, want %d", probs, len(tt.wantErrs))
			}
			for _, w := range tt.wantErrs {
				if !strings.Contains(joined, w) {
					t.Errorf("problems %q lack %q", probs, w)
				}
			}
		})
	}
}

func TestReportRecordShowAndMetrics(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	runs := filepath.Join(root, ".harness", "runs", "P1-03")

	// A brief first, so the report pairs with its sequence number.
	if code := c.run([]string{"brief", "P1-01", "--role", "impl", "--no-save"}); code != 0 {
		t.Fatal(code)
	}
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "001-impl-brief.md"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	c.in = strings.NewReader(fence(goodImpl))
	out.Reset()
	if code := c.run([]string{"report", "record", "--gate-rejections", "2"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	if _, err := os.Stat(filepath.Join(runs, "001-impl-report.json")); err != nil {
		t.Errorf("report should reuse the brief number: %v", err)
	}
	// A second impl report (no new brief) gets a fresh number.
	c.in = strings.NewReader(fence(goodImpl))
	if code := c.run([]string{"report", "record"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	if _, err := os.Stat(filepath.Join(runs, "002-impl-report.json")); err != nil {
		t.Error(err)
	}
	// A review report from a file.
	rf := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(rf, []byte(fence(goodReview)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := c.run([]string{"report", "record", "P1-03", "--file", rf}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}

	// metrics.jsonl has one line per record.
	lines := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(root, ".harness", "metrics.jsonl"))), "\n")
	if len(lines) != 3 {
		t.Fatalf("metrics lines = %d: %q", len(lines), lines)
	}
	if !strings.Contains(lines[0], `"gate_rejections":2`) || !strings.Contains(lines[0], `"status":"done"`) {
		t.Errorf("line 0 = %s", lines[0])
	}
	if !strings.Contains(lines[2], `"verdict":"request_changes"`) || !strings.Contains(lines[2], `"major":1`) || !strings.Contains(lines[2], `"nit":1`) {
		t.Errorf("line 2 = %s", lines[2])
	}

	// show: latest by default, role filter, --all, --json.
	out.Reset()
	if code := c.run([]string{"report", "show", "P1-03"}); code != 0 {
		t.Fatal(code)
	}
	if !strings.Contains(out.String(), "review: request_changes") || !strings.Contains(out.String(), "[major] a.go:42 bug") {
		t.Errorf("show:\n%s", out)
	}
	out.Reset()
	c.run([]string{"report", "show", "P1-03", "--role", "impl", "--all"})
	if strings.Count(out.String(), "== ") != 2 || !strings.Contains(out.String(), "[pass] go test ./...") {
		t.Errorf("show --all:\n%s", out)
	}
	out.Reset()
	c.run([]string{"report", "show", "P1-03", "--role", "impl", "--json"})
	if !strings.HasPrefix(out.String(), "{") || !strings.Contains(out.String(), `"summary": "did it"`) {
		t.Errorf("show --json:\n%s", out)
	}
	if code := c.run([]string{"report", "show", "P9-99"}); code != 1 {
		t.Errorf("show of unknown task: %d", code)
	}
}

func TestReportValidateAndRejects(t *testing.T) {
	tests := []struct {
		name  string
		input string
		args  []string
		code  int
		msg   string
	}{
		{"valid", fence(goodImpl), nil, 0, ""},
		{"no block", "just text", nil, 1, "no ```harness-report block"},
		{"invalid", fence(`{"task":"P1-01","role":"impl","status":"done","summary":"s","decisions_needed":["q"]}`), nil, 1, "needs_design"},
		{"task mismatch", fence(goodImpl), []string{"P9-01"}, 1, "expected"},
		{"task match", fence(goodImpl), []string{"P1-03"}, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, out, errw, root := newEnvCLI(t, briefPlan)
			c.in = strings.NewReader(tt.input)
			code := c.run(append([]string{"report", "validate"}, tt.args...))
			if code != tt.code || !strings.Contains(errw.String(), tt.msg) {
				t.Errorf("code=%d (want %d) stderr=%q out=%q", code, tt.code, errw, out)
			}
			// validate never writes anything.
			if _, err := os.Stat(filepath.Join(root, ".harness")); err == nil {
				t.Error("validate must not create .harness")
			}
		})
	}
	// record of an invalid report records nothing.
	c, _, _, root := newEnvCLI(t, briefPlan)
	c.in = strings.NewReader(fence(`{"task":"P1-03","role":"impl","status":"bogus","summary":"s"}`))
	if code := c.run([]string{"report", "record"}); code != 1 {
		t.Errorf("code = %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, ".harness")); err == nil {
		t.Error("invalid record must not write anything")
	}
}

func TestReportShowRejectsBadID(t *testing.T) {
	c, _, errw, _ := newEnvCLI(t, briefPlan)
	if code := c.run([]string{"report", "show", "../../etc"}); code != 2 || !strings.Contains(errw.String(), "task ID") {
		t.Errorf("code=%d stderr=%q", code, errw)
	}
}

func TestReadInputLimit(t *testing.T) {
	c, _, _, _ := newEnvCLI(t, "# plan\n")
	c.in = strings.NewReader(strings.Repeat("x", maxInput+1))
	if _, err := c.readInput(""); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("err = %v", err)
	}
	c.in = strings.NewReader(strings.Repeat("x", maxInput))
	if data, err := c.readInput("-"); err != nil || len(data) != maxInput {
		t.Errorf("len=%d err=%v", len(data), err)
	}
	big := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", maxInput+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.readInput(big); err == nil {
		t.Error("oversized file accepted")
	}
}

func FuzzExtractReportBlock(f *testing.F) {
	for _, seed := range []string{
		fence(`{"a":1}`), fence(`{"a":1}`) + fence(`{"a":2}`), "```harness-report\n", "~~~harness-report\n{}\n~~~",
		"````harness-report\n```\n````", "", "```harness-report\r\n{}\r\n```", fence(goodImpl), fence(goodReview),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		block, err := extractReportBlock(text)
		if err != nil {
			return
		}
		// The block must come from the input, and validation must never panic.
		if !strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), block) {
			t.Fatalf("block %q is not part of the input %q", block, text)
		}
		parseReport(block)
	})
}
