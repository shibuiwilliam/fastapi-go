package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const planUsage = `usage: harness plan <command> [flags]

commands:
  list [--phase P1] [--status todo|doing|done|blocked|dropped] [--agent impl] [--json]
  show <ID>                   task (or decision D-xxx) in full, with dependency state
  next [--limit N] [--agent A] [--json]
                              tasks that can start now, and a parallel candidate set
  set <ID> <state> [--note TEXT] [--date YYYY-MM-DD] [--force] [--dry-run]
                              state: todo|doing|done|blocked|dropped; updates the marker,
                              completion date, progress summary and 最終更新
  lint                        check PLAN.md structure (exit 1 on errors)
  summary [--json]            progress per phase, computed from the tasks

common flag: --plan PATH (default: $HARNESS_PLAN, $HARNESS_ROOT/PLAN.md, or PLAN.md found upward from the cwd)
`

// planCmd runs "harness plan ...". It returns the process exit code.
func (c *cli) planCmd(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(c.out, planUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list":
		return c.planList(rest)
	case "show":
		return c.planShow(rest)
	case "next":
		return c.planNext(rest)
	case "set":
		return c.planSet(rest)
	case "lint":
		return c.planLint(rest)
	case "summary":
		return c.planSummary(rest)
	}
	fmt.Fprintf(c.err, "harness plan: unknown command %q\n\n%s", sub, planUsage)
	return 2
}

// flags is a flag.FlagSet that tolerates flags after positional arguments
// ("set P0-03 doing --note x").
type flags struct {
	*flag.FlagSet
	plan *string
}

func (c *cli) newFlags(name string) *flags {
	fs := flag.NewFlagSet("plan "+name, flag.ContinueOnError)
	fs.SetOutput(c.err)
	return &flags{FlagSet: fs, plan: fs.String("plan", "", "path to PLAN.md")}
}

// parse returns the positional arguments. ok is false after a usage error.
func (f *flags) parse(args []string) (pos []string, ok bool) {
	for {
		if err := f.Parse(args); err != nil {
			return nil, false
		}
		if f.NArg() == 0 {
			return pos, true
		}
		pos = append(pos, f.Arg(0))
		args = f.Args()[1:]
	}
}

// planPath resolves the PLAN.md location.
func (c *cli) planPath(flagVal string) (string, error) {
	switch {
	case flagVal != "":
		return flagVal, nil
	case c.getenv("HARNESS_PLAN") != "":
		return c.getenv("HARNESS_PLAN"), nil
	case c.getenv("HARNESS_ROOT") != "":
		return filepath.Join(c.getenv("HARNESS_ROOT"), "PLAN.md"), nil
	}
	dir, err := c.getwd()
	if err != nil {
		return "", err
	}
	for {
		cand := filepath.Join(dir, "PLAN.md")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("PLAN.md not found (searched upward from the working directory; use --plan)")
		}
		dir = parent
	}
}

func (c *cli) loadPlan(flagVal string) (*Plan, string, bool) {
	path, err := c.planPath(flagVal)
	if err != nil {
		fmt.Fprintf(c.err, "harness: %v\n", err)
		return nil, "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(c.err, "harness: %v\n", err)
		return nil, "", false
	}
	return ParsePlan(string(data)), path, true
}

// taskJSON is the machine-readable form of a task.
type taskJSON struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Status   string   `json:"status"`
	Phase    string   `json:"phase"`
	Agent    string   `json:"agent"`
	Deps     string   `json:"deps"`
	Unmet    []string `json:"unmet_deps"`
	Note     string   `json:"note,omitempty"`
	DoneDate string   `json:"done_date,omitempty"`
	Line     int      `json:"line"`
}

func (p *Plan) taskJSON(t *Task) taskJSON {
	unmet := p.Unmet(t)
	if unmet == nil {
		unmet = []string{}
	}
	return taskJSON{ID: t.ID, Title: t.Title, Status: t.Status.String(), Phase: t.Phase, Agent: t.AgentRaw,
		Deps: t.DepsRaw, Unmet: unmet, Note: t.Note, DoneDate: t.DoneDate(), Line: t.Line + 1}
}

func (c *cli) writeJSON(v any) {
	enc := json.NewEncoder(c.out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func taskLine(t *Task) string {
	return fmt.Sprintf("[%s] %-7s %-10s %s", t.Status.Marker(), t.ID, t.AgentRaw, t.Title)
}

func hasAgent(t *Task, agent string) bool {
	for _, a := range t.Agents() {
		if a == agent {
			return true
		}
	}
	return false
}

func (c *cli) planList(args []string) int {
	f := c.newFlags("list")
	phase := f.String("phase", "", "only this phase (e.g. P1, PH)")
	status := f.String("status", "", "only this status")
	agent := f.String("agent", "", "only this agent")
	asJSON := f.Bool("json", false, "JSON output")
	pos, ok := f.parse(args)
	if !ok || len(pos) > 0 {
		return c.usageErr("list takes no positional arguments")
	}
	var want *Status
	if *status != "" {
		s, ok := ParseStatus(*status)
		if !ok {
			return c.usageErr("unknown status %q", *status)
		}
		want = &s
	}
	p, _, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	var out []*Task
	for _, t := range p.Tasks {
		if (*phase != "" && t.Phase != *phase) || (want != nil && t.Status != *want) || (*agent != "" && !hasAgent(t, *agent)) {
			continue
		}
		out = append(out, t)
	}
	if *asJSON {
		list := make([]taskJSON, 0, len(out))
		for _, t := range out {
			list = append(list, p.taskJSON(t))
		}
		c.writeJSON(list)
		return 0
	}
	for _, t := range out {
		fmt.Fprintln(c.out, taskLine(t))
	}
	return 0
}

func (c *cli) planShow(args []string) int {
	f := c.newFlags("show")
	pos, ok := f.parse(args)
	if !ok || len(pos) != 1 {
		return c.usageErr("show takes exactly one ID")
	}
	p, _, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	id := pos[0]
	if t := p.Task(id); t != nil {
		fmt.Fprintf(c.out, "%s  status: %s  phase: %s  agent: %s\n", t.ID, t.Status, t.Phase, t.AgentRaw)
		fmt.Fprintf(c.out, "deps: %s\n", t.DepsRaw)
		ids, errs := p.DepIDs(t)
		for _, e := range errs {
			fmt.Fprintf(c.out, "  ! %v\n", e)
		}
		if len(ids) > 0 {
			var parts []string
			for _, d := range ids {
				parts = append(parts, fmt.Sprintf("%s(%s)", d, p.byID[d].Status))
			}
			fmt.Fprintf(c.out, "  resolved: %s\n", strings.Join(parts, " "))
		}
		if unmet := p.Unmet(t); len(unmet) > 0 {
			fmt.Fprintf(c.out, "  unmet: %s\n", strings.Join(unmet, ", "))
		}
		fmt.Fprintf(c.out, "lines: %d-%d\n\n", t.Line+1, t.End)
		for _, l := range p.Lines[t.Line:t.End] {
			fmt.Fprintln(c.out, l)
		}
		return 0
	}
	for _, d := range p.Decisions {
		if d.ID == id {
			fmt.Fprintf(c.out, "%s  %s\n決定: %s\n理由: %s\n", d.ID, d.Date, d.Decision, d.Rationale)
			return 0
		}
	}
	fmt.Fprintf(c.err, "harness: no task or decision %q\n", id)
	return 1
}

func (c *cli) planNext(args []string) int {
	f := c.newFlags("next")
	limit := f.Int("limit", 0, "show at most N tasks (0 = all)")
	agent := f.String("agent", "", "only this agent")
	asJSON := f.Bool("json", false, "JSON output")
	pos, ok := f.parse(args)
	if !ok || len(pos) > 0 {
		return c.usageErr("next takes no positional arguments")
	}
	p, _, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	var doing []*Task
	for _, t := range p.Tasks {
		if t.Status == StatusDoing {
			doing = append(doing, t)
		}
	}
	filter := func(in []*Task) []*Task {
		var out []*Task
		for _, t := range in {
			if *agent == "" || hasAgent(t, *agent) {
				out = append(out, t)
			}
		}
		if *limit > 0 && len(out) > *limit {
			out = out[:*limit]
		}
		return out
	}
	allReady := p.Ready()
	ready := filter(allReady)
	parallel := filter(p.ParallelCandidates(allReady))

	if *asJSON {
		conv := func(ts []*Task) []taskJSON {
			out := make([]taskJSON, 0, len(ts))
			for _, t := range ts {
				out = append(out, p.taskJSON(t))
			}
			return out
		}
		c.writeJSON(map[string]any{"in_progress": conv(doing), "ready": conv(ready), "parallel": conv(parallel)})
		return 0
	}
	if len(doing) > 0 {
		fmt.Fprintln(c.out, "in progress:")
		for _, t := range doing {
			fmt.Fprintln(c.out, "  "+taskLine(t))
		}
	}
	fmt.Fprintf(c.out, "ready (%d):\n", len(ready))
	for _, t := range ready {
		fmt.Fprintln(c.out, "  "+taskLine(t))
	}
	if len(parallel) > 1 {
		ids := make([]string, len(parallel))
		for i, t := range parallel {
			ids[i] = t.ID
		}
		fmt.Fprintf(c.out, "parallel candidates (one per phase; heuristic, check scopes): %s\n", strings.Join(ids, " "))
	}
	return 0
}

func (c *cli) planSet(args []string) int {
	f := c.newFlags("set")
	note := f.String("note", "", "reason or remark added to the task note")
	date := f.String("date", "", "date to record (default: today)")
	force := f.Bool("force", false, "allow doing with unfinished dependencies")
	dry := f.Bool("dry-run", false, "print the changed lines instead of writing")
	pos, ok := f.parse(args)
	if !ok || len(pos) != 2 {
		return c.usageErr("set takes <ID> <todo|doing|done|blocked|dropped>")
	}
	to, ok := ParseStatus(pos[1])
	if !ok {
		return c.usageErr("unknown state %q (want todo, doing, done, blocked, dropped)", pos[1])
	}
	if *date == "" {
		*date = c.now().Format("2006-01-02")
	}
	p, path, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	old := p.Task(pos[0])
	from := ""
	if old != nil {
		from = old.Status.String()
	}
	q, changed, err := p.SetStatus(pos[0], to, SetOptions{Date: *date, Note: *note, Force: *force})
	if err != nil {
		fmt.Fprintf(c.err, "harness: %v\n", err)
		return 1
	}
	if !changed {
		fmt.Fprintf(c.out, "%s is already %s; nothing to do\n", pos[0], to)
		return 0
	}
	if *dry {
		before, after := p.Lines, q.Lines
		for i := range after {
			if i < len(before) && before[i] != after[i] {
				fmt.Fprintf(c.out, "-%s\n+%s\n", before[i], after[i])
			}
		}
		return 0
	}
	if err := writeFileAtomic(path, []byte(q.String())); err != nil {
		fmt.Fprintf(c.err, "harness: %v\n", err)
		return 1
	}
	fmt.Fprintf(c.out, "%s: %s -> %s\n", pos[0], from, to)
	return 0
}

func (c *cli) planLint(args []string) int {
	f := c.newFlags("lint")
	pos, ok := f.parse(args)
	if !ok || len(pos) > 0 {
		return c.usageErr("lint takes no positional arguments")
	}
	p, path, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	issues := p.Lint()
	errs, warns := 0, 0
	for _, i := range issues {
		if i.Warning {
			warns++
			fmt.Fprintln(c.err, i)
		} else {
			errs++
			fmt.Fprintln(c.err, i)
		}
	}
	if errs > 0 {
		fmt.Fprintf(c.err, "plan lint: %s: %d error(s), %d warning(s)\n", path, errs, warns)
		return 1
	}
	fmt.Fprintf(c.out, "plan lint: ok (%d tasks, %d warning(s))\n", len(p.Tasks), warns)
	return 0
}

func (c *cli) planSummary(args []string) int {
	f := c.newFlags("summary")
	asJSON := f.Bool("json", false, "JSON output")
	pos, ok := f.parse(args)
	if !ok || len(pos) > 0 {
		return c.usageErr("summary takes no positional arguments")
	}
	p, _, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	stats := p.Stats()
	done, total := 0, 0
	for _, s := range stats {
		done += s.Done
		total += s.Total
	}
	if *asJSON {
		c.writeJSON(map[string]any{"phases": stats, "done": done, "total": total})
		return 0
	}
	fmt.Fprintf(c.out, "%-6s %-9s %-8s %s\n", "Phase", "Done", "State", "Name")
	for _, s := range stats {
		fmt.Fprintf(c.out, "%-6s %-9s %-8s %s\n", s.Phase, fmt.Sprintf("%d / %d", s.Done, s.Total), s.State, s.Name)
	}
	fmt.Fprintf(c.out, "%-6s %d / %d\n", "Total", done, total)
	return 0
}

func (c *cli) usageErr(format string, args ...any) int {
	fmt.Fprintf(c.err, "harness plan: "+format+"\n", args...)
	return 2
}

// writeFileAtomic replaces path via a temporary file in the same directory.
// If path is a symbolic link, the file it points to is replaced and the link is kept.
func writeFileAtomic(path string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plan-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
