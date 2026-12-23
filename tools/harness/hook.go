package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Claude Code hook entry points (CLAUDE.md section 16.7, decisions D-019, D-020).
//
// "harness hook <event>" reads the hook's JSON from stdin. The contract is:
//   - exit 0, nothing on stdout: continue;
//   - exit 2, reason on stderr: deny the tool call (pre-tool) or tell Claude about
//     a problem (post-edit);
//   - exit 0 with {"decision":"block","reason":...} on stdout: send a sub-agent
//     back to work (subagent-stop);
//   - exit 0 with other stdout: context for the model (session-start,
//     subagent-start).
//
// Hooks fail open (principle 6 of section 16.1): anything the hook cannot
// handle (malformed input, an internal error, a panic) becomes a warning on
// stderr and exit 0, never a blocked session. Only the deliberate decisions
// above stop anything. The input parser ignores unknown fields and tolerates
// fields of an unexpected type.

const hookUsage = `usage: harness hook <event>

events (the JSON input arrives on stdin):
  session-start    print the tasks in progress, the ready tasks and .harness/handoff.md
  subagent-start   add the main tree's .ref/ path and role notes to a fa-* sub-agent's context
  pre-tool         guard Edit/Write/MultiEdit/NotebookEdit/Bash calls of sub-agents (exit 2 = deny)
  post-edit        gofmt edited Go files; lint the plan after an edit of PLAN.md or docs/plan/ (exit 2 = report problems)
  subagent-stop    validate the harness-report, run verify-quick and the scope check; send the
                   agent back ({"decision":"block"}) up to 3 times
`

// hookInput is the subset of the hook JSON that the harness uses.
type hookInput struct {
	Event                string
	SessionID            string
	Cwd                  string
	Source               string
	ToolName             string
	ToolInput            map[string]any
	AgentID              string
	AgentType            string
	AgentTranscriptPath  string
	LastAssistantMessage string
	HasLastMessage       bool // the key was present, even if empty
	StopHookActive       bool
	Oversize             bool // the input exceeded maxInput and was read as a stream (pre-tool only)

	parseErr error // set when the input could not be parsed (the zero value is used)
}

// parseHookInput decodes the hook JSON leniently.
func parseHookInput(data []byte) (*hookInput, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(data), &raw); err != nil {
		return &hookInput{}, fmt.Errorf("hook input is not a JSON object: %w", err)
	}
	str := func(key string) string {
		var s string
		if v, ok := raw[key]; ok && json.Unmarshal(v, &s) != nil {
			return ""
		}
		return s
	}
	in := &hookInput{
		Event: str("hook_event_name"), SessionID: str("session_id"), Cwd: str("cwd"), Source: str("source"),
		ToolName: str("tool_name"), AgentID: str("agent_id"), AgentType: str("agent_type"),
		AgentTranscriptPath: str("agent_transcript_path"),
	}
	if v, ok := raw["last_assistant_message"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil {
			in.LastAssistantMessage, in.HasLastMessage = s, true
		}
	}
	if v, ok := raw["stop_hook_active"]; ok {
		_ = json.Unmarshal(v, &in.StopHookActive)
	}
	if v, ok := raw["tool_input"]; ok {
		_ = json.Unmarshal(v, &in.ToolInput) // a non-object leaves it nil
	}
	return in, nil
}

// toolString returns a string field of tool_input ("" if absent or not a string).
func (in *hookInput) toolString(key string) string {
	s, _ := in.ToolInput[key].(string)
	return s
}

// hookEvents maps the command line event names to their handlers.
var hookEvents = map[string]func(c *cli, in *hookInput) int{
	"session-start":  (*cli).hookSessionStart,
	"subagent-start": (*cli).hookSubagentStart,
	"pre-tool":       (*cli).hookPreTool,
	"post-edit":      (*cli).hookPostEdit,
	"subagent-stop":  (*cli).hookSubagentStop,
}

func (c *cli) hookWarn(event, format string, args ...any) {
	fmt.Fprintf(c.err, "harness hook %s: warning: %s\n", event, fmt.Sprintf(format, args...))
}

// hookCmd runs "harness hook <event>".
func (c *cli) hookCmd(args []string) (code int) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		if len(args) == 0 {
			fmt.Fprint(c.err, hookUsage)
			return 2
		}
		fmt.Fprint(c.out, hookUsage)
		return 0
	}
	event := args[0]
	defer func() {
		if r := recover(); r != nil {
			c.hookWarn(event, "internal error, continuing (fail-open): %v", r)
			code = 0
		}
	}()
	h := hookEvents[event]
	if h == nil {
		c.hookWarn(event, "unknown hook event %q (see \"harness hook help\"); continuing", event)
		return 0
	}
	return h(c, c.readHookInput(event))
}

// readHookInput reads and parses the hook JSON. An input above maxInput (a
// Write of a huge file, say) is not simply waved through: for pre-tool, the
// few fields the guard needs are extracted by streaming over the rest.
func (c *cli) readHookInput(event string) *hookInput {
	if c.in == nil {
		return &hookInput{parseErr: errors.New("no input")}
	}
	data, err := io.ReadAll(io.LimitReader(c.in, maxInput+1))
	if err != nil {
		return &hookInput{parseErr: err}
	}
	if len(data) <= maxInput {
		in, err := parseHookInput(data)
		if err != nil {
			in.parseErr = err
		}
		return in
	}
	if event != "pre-tool" {
		return &hookInput{parseErr: fmt.Errorf("input exceeds %d MiB", maxInput>>20)}
	}
	in, err := streamHookInput(io.MultiReader(bytes.NewReader(data), c.in))
	in.Oversize = true
	if err != nil {
		in.parseErr = err
	}
	return in
}

// failOpenOnBadInput prints a warning and reports whether the handler should stop.
func (c *cli) failOpenOnBadInput(event string, in *hookInput) bool {
	if in.parseErr != nil {
		c.hookWarn(event, "ignoring the input (%v); continuing", in.parseErr)
		return true
	}
	return false
}

// hookRoot returns the main working tree for a hook call.
func (c *cli) hookRoot(in *hookInput) (string, error) {
	if c.getenv("HARNESS_ROOT") == "" && in.Cwd != "" {
		return rootFrom(in.Cwd)
	}
	return c.rootDir()
}

// gitTopLevel returns the top directory of the work tree containing dir ("" if none).
func gitTopLevel(dir string) string {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// hookCwd returns the working directory of the call.
func (c *cli) hookCwd(in *hookInput) string {
	if in.Cwd != "" {
		return in.Cwd
	}
	if wd, err := c.getwd(); err == nil {
		return wd
	}
	return "."
}

// hookRoots returns the repository roots a path may be relative to: the main
// tree, $CLAUDE_PROJECT_DIR and the work tree of the call's cwd (a linked
// worktree), each also in its symbolic-link-resolved form.
func (c *cli) hookRoots(in *hookInput) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, q := range []string{p, evalSymlinksBest(p)} {
			if !seen[q] {
				seen[q] = true
				roots = append(roots, q)
			}
		}
	}
	if r, err := c.hookRoot(in); err == nil {
		add(r)
	}
	add(c.getenv("CLAUDE_PROJECT_DIR"))
	if in.Cwd != "" {
		add(gitTopLevel(in.Cwd))
	}
	return roots
}

// evalSymlinksBest resolves symbolic links in the longest existing prefix of abs.
func evalSymlinksBest(abs string) string {
	rest := ""
	cur := abs
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// pathCandidates returns the absolute form of p and, if different, its form with
// symbolic links resolved: both are checked by the guard.
func pathCandidates(p, cwd string) []string {
	abs := absPath(p, cwd)
	if r := evalSymlinksBest(abs); r != abs {
		return []string{abs, r}
	}
	return []string{abs}
}

// ---- execution helper ----

// errCannotRun marks a program that could not be started (as opposed to one
// that ran and failed).
var errCannotRun = errors.New("cannot run")

// execCmd runs a program in dir and returns its combined output.
func (c *cli) execCmd(dir string, timeout time.Duration, name string, args ...string) ([]byte, error) {
	if c.execFn != nil {
		return c.execFn(dir, timeout, name, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second // do not wait forever for grandchildren that keep the pipe open
	setProcessGroup(cmd)            // a timeout kills the whole process tree, not only the shell
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() != nil:
		err = fmt.Errorf("timed out after %v: %w", timeout, err)
	case err != nil && !errors.As(err, &exitErr):
		err = fmt.Errorf("%w %s: %v", errCannotRun, name, err)
	}
	return out, err
}

// ---- pre-tool ----

func isEditTool(name string) bool {
	switch name {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return true
	}
	return false
}

func (c *cli) hookPreTool(in *hookInput) int {
	_, harness := roleOf(in.AgentType)
	subagent := in.AgentID != "" || harness
	if in.parseErr != nil {
		// A call that cannot be read must not become a way around the guard: refuse
		// the edit of a sub-agent (the tool is known when the input was streamed);
		// everything else fails open.
		if isEditTool(in.ToolName) && subagent {
			fmt.Fprintf(c.err, "harness guard: cannot read the input of this %s call (%v); refusing it because the target file cannot be checked\n", in.ToolName, in.parseErr)
			return 2
		}
		c.failOpenOnBadInput("pre-tool", in)
		return 0
	}
	cwd := c.hookCwd(in)
	gi := guardInput{AgentID: in.AgentID, AgentType: in.AgentType, Tool: in.ToolName, Cwd: cwd, Home: c.homeDir(), Roots: c.hookRoots(in)}
	switch in.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		p := in.toolString("file_path")
		if p == "" {
			p = in.toolString("notebook_path")
		}
		if p == "" {
			if in.Oversize && subagent {
				fmt.Fprintf(c.err, "harness guard: cannot find the target file in the (very large) input of this %s call; refusing it\n", in.ToolName)
				return 2
			}
			return 0
		}
		gi.Paths = pathCandidates(p, cwd)
	case "Bash":
		gi.Command = in.toolString("command")
	default:
		return 0
	}
	v := guard(gi)
	if v.Deny {
		fmt.Fprintf(c.err, "harness guard: %s\n", v.Reason)
		return 2
	}
	if v.Warn != "" {
		c.hookWarn("pre-tool", "%s", v.Warn)
	}
	return 0
}

// homeDir returns the user's home directory ("" if unknown).
func (c *cli) homeDir() string {
	if h := c.getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// ---- session-start ----

const (
	sessionReadyLimit = 5
	handoffLimit      = 4000
)

func (c *cli) hookSessionStart(in *hookInput) int {
	root, err := c.hookRoot(in)
	if err != nil {
		c.hookWarn("session-start", "%v", err)
		return 0
	}
	var b strings.Builder
	if data, err := os.ReadFile(filepath.Join(root, "PLAN.md")); err == nil {
		p := ParsePlanFS("PLAN.md", string(data), dirFS(root))
		var doing []*Task
		for _, t := range p.Tasks {
			if t.Status == StatusDoing {
				doing = append(doing, t)
			}
		}
		ready := p.Ready()
		b.WriteString("[harness] plan status (PLAN.md and docs/plan/)\n")
		if len(doing) > 0 {
			b.WriteString("in progress:\n")
			for _, t := range doing {
				b.WriteString("  " + taskLine(t) + "\n")
			}
		}
		fmt.Fprintf(&b, "ready (%d):\n", len(ready))
		for i, t := range ready {
			if i == sessionReadyLimit {
				fmt.Fprintf(&b, "  ... %d more (./scripts/harness plan next)\n", len(ready)-i)
				break
			}
			b.WriteString("  " + taskLine(t) + "\n")
		}
	}
	if data, err := os.ReadFile(filepath.Join(harnessDir(root), "handoff.md")); err == nil && len(bytes.TrimSpace(data)) > 0 {
		text := string(data)
		if len(text) > handoffLimit {
			text = text[:handoffLimit] + "\n... (truncated; see .harness/handoff.md)"
		}
		b.WriteString("\n[harness] hand-over from the previous session (.harness/handoff.md):\n" + text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
	}
	_, _ = c.out.Write([]byte(b.String()))
	return 0
}

// ---- subagent-start ----

var roleNotes = map[string]string{
	"design": "You write designs and notes. Record decisions needed in decisions_needed (status needs_design) instead of guessing.",
	"impl": "Write the tests first, then the implementation. When you stop, the SubagentStop gate validates your harness-report, " +
		"runs scripts/verify-quick on the changed Go packages and checks that you stayed in the scope of your brief; fix what it reports.",
	"test": "Write the tests (and golden files) from the reference behavior. When you stop, the SubagentStop gate validates your " +
		"harness-report, runs scripts/verify-quick and checks the scope of your brief.",
	"review": "You are read-only: file edits are denied and Bash is limited to read-only commands (git diff/log/show, go test/vet, " +
		"./scripts/harness plan show, ...). Report findings with file:line and a failure scenario.",
	"docs": "You may edit only docs/** (except docs/plan/**, which is the plan), README.md, CHANGELOG.md, NOTICE and examples/**/README.md, and you have no Bash. " +
		"State only facts given in your brief or found in the source; list anything unverified in followups.",
}

func (c *cli) hookSubagentStart(in *hookInput) int {
	if c.failOpenOnBadInput("subagent-start", in) {
		return 0
	}
	role, harness := roleOf(in.AgentType)
	if !harness || role == "" {
		return 0
	}
	root, err := c.hookRoot(in)
	if err != nil {
		c.hookWarn("subagent-start", "%v", err)
		return 0
	}
	ctx := fmt.Sprintf("[harness] You are %s (role %q).\n"+
		"- Reference implementations (read-only, outside any worktree): %s\n"+
		"- Main working tree: %s\n"+
		"- Do not edit PLAN.md or docs/plan/ (the plan) and do not run git commit/push/reset/rebase/checkout --/clean: hooks deny them and the orchestrator does them.\n"+
		"- End your final message with a ```harness-report block (CLAUDE.md 16.6) whose role is %q.\n"+
		"- %s",
		in.AgentType, role, filepath.Join(root, ".ref"), root, role, roleNotes[role])
	res := map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "SubagentStart", "additionalContext": ctx}}
	c.writeHookJSON(res)
	return 0
}

// writeHookJSON prints v as one JSON line without HTML escaping.
func (c *cli) writeHookJSON(v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return
	}
	_, _ = c.out.Write(buf.Bytes())
}

// ---- post-edit ----

var goFileRe = regexp.MustCompile(`\.go$`)

func (c *cli) hookPostEdit(in *hookInput) int {
	if c.failOpenOnBadInput("post-edit", in) {
		return 0
	}
	switch in.ToolName {
	case "Edit", "Write", "MultiEdit":
	default:
		return 0
	}
	p := in.toolString("file_path")
	if p == "" {
		return 0
	}
	cwd := c.hookCwd(in)
	abs := absPath(p, cwd)
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	roots := c.hookRoots(in)
	switch protectedKind(abs, cwd, roots) {
	case ".ref":
		return 0
	case "PLAN.md":
		return c.lintPlanFile(planIndexOf(abs, roots))
	}
	if goFileRe.MatchString(abs) && !pathHasElement(abs, "testdata") {
		if out, err := c.execCmd(filepath.Dir(abs), time.Minute, "gofmt", "-w", abs); err != nil {
			c.hookWarn("post-edit", "gofmt %s: %v: %s", abs, err, strings.TrimSpace(string(out)))
		}
	}
	return 0
}

func pathHasElement(p, elem string) bool {
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == elem {
			return true
		}
	}
	return false
}

// planIndexOf returns the PLAN.md that an edited plan file belongs to: the file
// itself if it is a PLAN.md, else the PLAN.md of the repository root that holds
// it (the file is below docs/plan/).
func planIndexOf(abs string, roots []string) string {
	if strings.EqualFold(filepath.Base(abs), "PLAN.md") {
		return abs
	}
	for _, root := range roots {
		if rel, ok := relToRoot(abs, root); ok && kindOfRel(rel) == "PLAN.md" {
			return filepath.Join(root, "PLAN.md")
		}
	}
	return abs
}

// lintPlanFile reports lint errors of the plan (PLAN.md and the files it links) to
// Claude (exit 2); warnings are ignored.
func (c *cli) lintPlanFile(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		c.hookWarn("post-edit", "%v", err)
		return 0
	}
	var errs []string
	for _, i := range ParsePlanFS(filepath.Base(path), string(data), dirFS(filepath.Dir(path))).Lint() {
		if !i.Warning {
			errs = append(errs, "  - "+i.String())
		}
	}
	if len(errs) == 0 {
		return 0
	}
	fmt.Fprintf(c.err, "harness plan lint: the plan (PLAN.md and docs/plan/) has %d error(s) after this edit; fix them (./scripts/harness plan lint):\n%s\n", len(errs), strings.Join(errs, "\n"))
	return 2
}
