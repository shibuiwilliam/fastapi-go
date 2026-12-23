package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The SubagentStop gate (CLAUDE.md section 16.7).
//
// When a fa-* sub-agent tries to stop, the gate
//  1. extracts and validates its harness-report (the last message of the agent),
//  2. for impl and test agents whose status is not blocked/needs_design:
//     runs scripts/verify-quick and the scope check against the brief's scope,
//  3. sends the agent back with {"decision":"block","reason":...} if anything
//     failed, at most maxGateRejections times per agent; after that the stop is
//     let through and the orchestrator is told, so a persistent failure (for
//     instance one caused by another agent's half-finished edits) cannot trap an
//     agent.
// A report that passes (or that is let through after the cap) is recorded in
// .harness/runs and .harness/metrics.jsonl with the number of rejections.

const (
	maxGateRejections = 3
	verifyTimeout     = 10 * time.Minute
	reasonTailLines   = 60
	reasonTailBytes   = 4000
)

// gateState is .harness/gate/<key>.json.
type gateState struct {
	Rejections int    `json:"rejections"`
	Time       string `json:"time"`
}

var unsafeKeyRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func gateKey(in *hookInput) string {
	key := in.AgentID
	if key == "" {
		key = in.SessionID + "-" + in.AgentType
	}
	return unsafeKeyRe.ReplaceAllString(key, "_")
}

func gatePath(root, key string) string { return filepath.Join(harnessDir(root), "gate", key+".json") }

func loadGate(root, key string) gateState {
	var st gateState
	if data, err := os.ReadFile(gatePath(root, key)); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func (c *cli) saveGate(root, key string, st gateState) error {
	st.Time = c.now().Format("2006-01-02T15:04:05Z07:00")
	data, _ := json.Marshal(st)
	_, err := writeNew(filepath.Dir(gatePath(root, key)), key+".json", append(data, '\n'))
	return err
}

func clearGate(root, key string) { _ = os.Remove(gatePath(root, key)) }

// agentFinalMessage returns the final message of the agent: the
// last_assistant_message field if present, else the last assistant text of the
// agent's transcript. ok is false if neither is available.
func agentFinalMessage(in *hookInput) (text string, ok bool) {
	if in.HasLastMessage {
		return in.LastAssistantMessage, true
	}
	if in.AgentTranscriptPath != "" {
		if t, err := lastAssistantText(in.AgentTranscriptPath); err == nil {
			return t, true
		}
	}
	return "", false
}

const maxTranscript = 64 << 20

// lastAssistantText reads a JSON Lines transcript and returns the text of its
// last assistant message. Lines that do not parse are skipped; message shapes
// are matched loosely because the transcript format is not a stable contract.
func lastAssistantText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := bufio.NewReaderSize(io.LimitReader(f, maxTranscript), 1<<20)
	var last string
	var found bool
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if t, ok := assistantText(line); ok {
				last, found = t, true
			}
		}
		if err != nil {
			break
		}
	}
	if !found {
		return "", errors.New("no assistant message in the transcript")
	}
	return last, nil
}

func assistantText(line []byte) (string, bool) {
	var e struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Message *struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil {
		return "", false
	}
	role, content := e.Role, e.Content
	if e.Message != nil {
		if e.Message.Role != "" {
			role = e.Message.Role
		}
		if len(e.Message.Content) > 0 {
			content = e.Message.Content
		}
	}
	if e.Type != "assistant" && role != "assistant" {
		return "", false
	}
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s, s != ""
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

func (c *cli) hookSubagentStop(in *hookInput) int {
	const event = "subagent-stop"
	if c.failOpenOnBadInput(event, in) {
		return 0
	}
	role, harness := roleOf(in.AgentType)
	if !harness || role == "" {
		return 0
	}
	root, err := c.hookRoot(in)
	if err != nil {
		c.hookWarn(event, "%v", err)
		return 0
	}
	text, ok := agentFinalMessage(in)
	if !ok {
		c.hookWarn(event, "cannot read the final message of %s (no last_assistant_message and no readable agent_transcript_path); the gate is skipped", in.AgentType)
		return 0
	}

	key := gateKey(in)
	state := loadGate(root, key)
	pr, failures := c.gateReport(text, role, in.AgentType)
	if pr != nil && len(failures) == 0 && role != "design" && role != "docs" && role != "review" &&
		pr.Status != "blocked" && pr.Status != "needs_design" {
		failures = append(failures, c.gateChecks(root, in, pr, role)...)
	}

	if len(failures) == 0 {
		c.gateAccept(event, root, key, pr, state.Rejections)
		return 0
	}
	if state.Rejections >= maxGateRejections {
		// Give up: let the stop through, record what we have, tell the orchestrator.
		if pr != nil {
			c.gateAccept(event, root, key, pr, state.Rejections)
		} else {
			clearGate(root, key)
		}
		msg := fmt.Sprintf("harness gate: %s was sent back %d times and is now let through with unresolved problems; the orchestrator must check it. Last problems: %s",
			in.AgentType, state.Rejections, strings.Join(firstLines(failures, 3), " | "))
		c.hookWarn(event, "%s", msg)
		c.writeHookJSON(map[string]any{"systemMessage": msg})
		return 0
	}
	state.Rejections++
	if err := c.saveGate(root, key, state); err != nil {
		// Without a counter the loop could not be bounded: let the agent go.
		c.hookWarn(event, "cannot save the gate state (%v); not sending the agent back", err)
		return 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "harness gate: this stop was rejected (attempt %d of %d allowed). Fix the problems below, then finish again with a corrected final message that ends with a ```harness-report block (CLAUDE.md 16.6).\n", state.Rejections, maxGateRejections)
	for i, f := range failures {
		fmt.Fprintf(&b, "\n%d. %s\n", i+1, f)
	}
	c.writeHookJSON(map[string]any{"decision": "block", "reason": b.String()})
	return 0
}

func firstLines(items []string, n int) []string {
	var out []string
	for i, it := range items {
		if i == n {
			break
		}
		line, _, _ := strings.Cut(it, "\n")
		out = append(out, line)
	}
	return out
}

// gateAccept records a report and clears the agent's rejection counter.
func (c *cli) gateAccept(event, root, key string, pr *parsedReport, rejections int) {
	clearGate(root, key)
	if pr == nil {
		return
	}
	if _, err := c.recordReport(root, pr, rejections); err != nil {
		c.hookWarn(event, "cannot record the report: %v", err)
	}
}

// gateReport extracts and validates the report of the final message. pr is nil
// when no report could be parsed at all.
func (c *cli) gateReport(text, role, agentType string) (*parsedReport, []string) {
	block, err := extractReportBlock(text)
	if err != nil {
		return nil, []string{fmt.Sprintf("report: %v. End your final message with a ```harness-report fenced JSON block (CLAUDE.md 16.6, field list in your brief).", err)}
	}
	pr, probs := parseReport(block)
	var failures []string
	if len(probs) > 0 {
		var b strings.Builder
		b.WriteString("report: the harness-report block is invalid:")
		for _, p := range probs {
			b.WriteString("\n   - " + p)
		}
		failures = append(failures, b.String())
		if pr == nil {
			return nil, failures
		}
	}
	if pr != nil && pr.Role != role {
		failures = append(failures, fmt.Sprintf("report: role is %q but you are %s, whose reports must have role %q.", pr.Role, agentType, role))
	}
	if len(failures) > 0 {
		return nil, failures
	}
	return pr, nil
}

// verifyArgs selects, from the reported files, those that decide which packages
// scripts/verify-quick checks: Go files, files below testdata/, module files and
// the facade list and snapshot of tools/facadegen.
func verifyArgs(files []string) []string {
	var out []string
	for _, f := range files {
		switch base := filepath.Base(f); {
		case strings.HasSuffix(f, ".go"), base == "go.mod", base == "go.sum", base == "go.work", base == "go.work.sum",
			strings.HasPrefix(f, "testdata/"), strings.Contains(f, "/testdata/"),
			f == "tools/facadegen/api.txt", f == "tools/facadegen/surface.txt":
			out = append(out, f)
		}
	}
	return out
}

// gateChecks runs verify-quick and the scope check of an impl or test report.
//
// Both look only at the files the agent reported in files_changed, never at the
// state of the whole tree: other agents work in the same tree at the same time,
// and their half-finished packages or out-of-scope edits are not this agent's
// doing. A report without files_changed cannot be checked; that is only a warning.
func (c *cli) gateChecks(root string, in *hookInput, pr *parsedReport, role string) []string {
	const event = "subagent-stop"
	script := c.findVerifyScript(root, in)
	roots := c.hookRoots(in)
	if script != "" {
		roots = append(roots, filepath.Dir(filepath.Dir(script)))
	}
	files := normalizeReported(pr.FilesChanged, roots)
	if len(files) == 0 {
		c.hookWarn(event, "files_changed of the %s report is empty or lists no file inside the repository; verify-quick and the scope check are skipped", pr.Task)
		return nil
	}
	var failures []string
	shown := strings.Join(files, ", ")

	// verify-quick, for the packages of the reported Go files only
	if args := verifyArgs(files); len(args) > 0 {
		if script == "" {
			c.hookWarn(event, "scripts/verify-quick not found; verification skipped")
		} else {
			timeout := verifyTimeout
			if v := c.getenv("HARNESS_VERIFY_TIMEOUT"); v != "" {
				if d, err := time.ParseDuration(v); err == nil && d > 0 {
					timeout = d
				}
			}
			out, err := c.execCmd(filepath.Dir(filepath.Dir(script)), timeout, script, args...)
			switch {
			case err == nil:
			case errors.Is(err, errCannotRun):
				c.hookWarn(event, "%v; verification skipped", err)
			default:
				logPath, _ := createCounted(runDir(root, pr.Task), "verify-", ".log", out)
				msg := fmt.Sprintf("verify-quick failed (%v) for the packages of the files in your files_changed (%s). Fix the failures; last output:\n%s",
					err, strings.Join(args, ", "), indent(tail(string(out), reasonTailLines, reasonTailBytes)))
				if logPath != "" {
					msg += "\n   (full log: " + logPath + ")"
				}
				failures = append(failures, msg)
			}
		}
	}

	// scope: the reported files must be inside the brief's scope, and PLAN.md, docs/plan/ and .ref/ are never allowed
	if viol := reportedViolations(files, latestScope(root, pr.Task, role)); len(viol) > 0 {
		for i := range viol {
			viol[i] = "  - " + viol[i]
		}
		failures = append(failures, "scope check failed: these files from your files_changed ("+shown+") are not allowed for your brief. Revert them:\n"+strings.Join(viol, "\n"))
	}
	return failures
}

// findVerifyScript locates scripts/verify-quick: in the work tree of the call
// first (a linked worktree has its own copy), then in the main tree.
func (c *cli) findVerifyScript(root string, in *hookInput) string {
	var dirs []string
	if in.Cwd != "" {
		if top := gitTopLevel(in.Cwd); top != "" {
			dirs = append(dirs, top)
		}
		dirs = append(dirs, in.Cwd)
	}
	dirs = append(dirs, root)
	for _, d := range dirs {
		p := filepath.Join(d, "scripts", "verify-quick")
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// tail returns the last maxLines lines of s, cut to at most maxBytes bytes from the front.
func tail(s string, maxLines, maxBytes int) string {
	s = strings.TrimRight(s, "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	s = strings.Join(lines, "\n")
	if len(s) > maxBytes {
		s = "..." + s[len(s)-maxBytes:]
	}
	return s
}

func indent(s string) string {
	return "   " + strings.ReplaceAll(s, "\n", "\n   ")
}
