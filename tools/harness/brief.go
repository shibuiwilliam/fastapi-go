package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates/*.md
var templateFS embed.FS

const briefUsage = `usage: harness brief <ID> --role <design|impl|test|review|docs> [--scope GLOB]... [--no-save] [--plan PATH]

Generates the request (brief) for a sub-agent from PLAN.md and the role template
(CLAUDE.md section 15.4). The brief is printed to stdout and saved as
.harness/runs/<ID>/NNN-<role>-brief.md (plus NNN-<role>-brief.json with the scope,
used by the SubagentStop gate). A review brief never contains the implementer's
conclusions: only the DoD, reference locations and how to obtain the diff.
`

var briefRoles = map[string]string{
	"design": "fa-designer",
	"impl":   "fa-implementer",
	"test":   "fa-tester",
	"review": "fa-reviewer",
	"docs":   "fa-docwriter",
}

// commonData is what every role template may use.
type commonData struct {
	ID       string
	Title    string
	Role     string
	Subagent string
	Root     string   // absolute path of the main working tree
	RefDir   string   // absolute path of <Root>/.ref
	Refs     []string // reference locations found in the task text
}

// authorData is the data of the design, impl, test and docs templates.
type authorData struct {
	commonData
	TaskAgent string
	Deps      string
	Body      string // the task body from the plan, de-indented
	Scope     []string
}

// reviewData is the data of the review template. It deliberately has no field
// for the task body, the content bullet, reports or the scope, so a review
// brief cannot carry the implementer's conclusions or plan (CLAUDE.md 15.2).
type reviewData struct {
	commonData
	DoD string
}

// briefMeta is the NNN-<role>-brief.json sidecar.
type briefMeta struct {
	Task  string   `json:"task"`
	Role  string   `json:"role"`
	Scope []string `json:"scope"`
	Time  string   `json:"time"`
}

var (
	bulletRe = regexp.MustCompile(`^ {2}- ([^:]+):`)
	// Reference locations: reference sources, notes, design, harness and plan docs,
	// the documentation index, and CLAUDE.md sections.
	refRe = regexp.MustCompile(`(?:\.ref/|docs/(?:reference|design|harness|plan)/)[A-Za-z0-9_./-]*[A-Za-z0-9_]|docs/README\.md|CLAUDE\.md\s*§[0-9]+(?:\.[0-9]+)*`)
)

// splitTaskBody extracts the body, the content bullet and the DoD bullet of a task.
func splitTaskBody(p *Plan, t *Task) (body, content, dod string, refs []string) {
	lines := p.BodyLines(t)
	dedent := func(ls []string) string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = strings.TrimPrefix(l, "  ")
		}
		return strings.TrimRight(strings.Join(out, "\n"), "\n")
	}
	body = dedent(lines)
	// Split into top-level bullets.
	var label string
	var cur []string
	flush := func() {
		switch label {
		case "Content":
			content = dedent(cur)
		case "DoD":
			dod = dedent(cur)
		}
		label, cur = "", nil
	}
	for _, l := range lines {
		if m := bulletRe.FindStringSubmatch(l); m != nil {
			flush()
			label = strings.TrimSpace(m[1])
		}
		cur = append(cur, l)
	}
	flush()

	seen := map[string]bool{}
	for _, r := range refRe.FindAllString(t.Title+"\n"+strings.Join(lines, "\n"), -1) {
		r = strings.Join(strings.Fields(r), " ")
		if !seen[r] {
			seen[r] = true
			refs = append(refs, r)
		}
	}
	return body, content, dod, refs
}

func (c *cli) briefCmd(args []string) int {
	f := c.newCmdFlags("brief")
	role := f.String("role", "", "design|impl|test|review|docs")
	noSave := f.Bool("no-save", false, "print only; do not write .harness/runs")
	var scope stringList
	f.Var(&scope, "scope", "glob the agent may edit (repeatable)")
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(c.out, briefUsage)
		return 0
	}
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprint(c.err, briefUsage)
		return c.cmdErr("brief", "exactly one task ID is required")
	}
	sub, known := briefRoles[*role]
	if !known {
		return c.cmdErr("brief", "--role must be one of design, impl, test, review, docs (got %q)", *role)
	}
	p, _, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	t := p.Task(pos[0])
	if t == nil {
		return c.failf("brief", "no task %q in the plan (PLAN.md and the task files it links)", pos[0])
	}
	root, err := c.rootDir()
	if err != nil {
		return c.failf("brief", "%v", err)
	}
	body, _, dod, refs := splitTaskBody(p, t)
	common := commonData{ID: t.ID, Title: t.Title, Role: *role, Subagent: sub, Root: root, RefDir: filepath.Join(root, ".ref")}
	for _, r := range refs {
		if strings.HasPrefix(r, ".ref/") {
			r = filepath.Join(root, r)
		}
		common.Refs = append(common.Refs, r)
	}
	var data any
	if *role == "review" {
		data = reviewData{commonData: common, DoD: dod}
	} else {
		data = authorData{commonData: common, TaskAgent: t.AgentRaw, Deps: t.DepsRaw, Body: body, Scope: scope}
	}
	tmpl, err := template.ParseFS(templateFS, "templates/"+*role+".md", "templates/_parts.md")
	if err != nil {
		return c.failf("brief", "template: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, *role+".md", data); err != nil {
		return c.failf("brief", "template: %v", err)
	}
	out := buf.Bytes()
	if !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, '\n')
	}
	if !*noSave {
		dir := runDir(root, t.ID)
		seq, release, err := reserveSeq(dir)
		if err != nil {
			return c.failf("brief", "%v", err)
		}
		defer release()
		// The sidecar goes first: a brief that exists always has its scope on disk.
		meta, _ := json.MarshalIndent(briefMeta{Task: t.ID, Role: *role, Scope: nonNil(scope), Time: c.now().Format("2006-01-02T15:04:05Z07:00")}, "", "  ")
		if _, err := writeNew(dir, seqName(seq, *role, "brief.json"), append(meta, '\n')); err != nil {
			return c.failf("brief", "%v", err)
		}
		path, err := writeNew(dir, seqName(seq, *role, "brief.md"), out)
		if err != nil {
			return c.failf("brief", "%v", err)
		}
		fmt.Fprintf(c.err, "harness: brief saved to %s\n", path)
	}
	_, _ = c.out.Write(out)
	return 0
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// latestScope returns the scope globs declared by the newest brief of a task.
// With a role, only briefs of that role count (and a brief without scope means
// "no scope"); with role "" the newest brief that declared any scope is used.
func latestScope(root, id, role string) []string {
	runs, err := listRuns(root, id)
	if err != nil {
		return nil
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Kind != "brief.json" || (role != "" && runs[i].Role != role) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(runDir(root, id), runs[i].Name))
		if err != nil {
			continue
		}
		var m briefMeta
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if role != "" || len(m.Scope) > 0 {
			return m.Scope
		}
	}
	return nil
}
