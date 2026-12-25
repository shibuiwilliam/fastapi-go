package main

import (
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Status is the state of a PLAN.md task (CLAUDE.md section 13).
type Status int

// Task states. The marker characters are the ones used in PLAN.md.
const (
	StatusTodo    Status = iota // [ ]
	StatusDoing                 // [~]
	StatusDone                  // [x]
	StatusBlocked               // [!]
	StatusDropped               // [-]
)

var statusNames = [...]string{"todo", "doing", "done", "blocked", "dropped"}
var statusMarkers = [...]string{" ", "~", "x", "!", "-"}

// String returns the CLI name of the status (todo, doing, done, blocked, dropped).
func (s Status) String() string { return statusNames[s] }

// Marker returns the single marker character used inside "[ ]".
func (s Status) Marker() string { return statusMarkers[s] }

// ParseStatus converts a CLI status name to a Status.
func ParseStatus(name string) (Status, bool) {
	for i, n := range statusNames {
		if n == name {
			return Status(i), true
		}
	}
	return 0, false
}

func statusFromMarker(m string) (Status, bool) {
	for i, n := range statusMarkers {
		if n == m {
			return Status(i), true
		}
	}
	return 0, false
}

// Task is one "- [ ] **ID** title — deps: ... — agent: `x` (note)" entry.
type Task struct {
	ID       string
	Title    string
	Status   Status
	DepsRaw  string // text between "deps: " and " — agent:", verbatim
	AgentRaw string // text inside the agent code span, e.g. "impl→docs"
	Note     string // text inside the trailing parentheses
	HasNote  bool
	Phase    string    // "P0", "PH", "P12", ...
	File     *PlanFile // the file holding the task (PLAN.md itself in a single-file plan)
	Line     int       // 0-based index of the task line in File.Lines
	End      int       // exclusive end of the task body in File.Lines
}

// Agents returns the agent roles ("impl→docs" yields impl, docs).
func (t *Task) Agents() []string {
	return strings.Split(t.AgentRaw, "→")
}

var doneDateRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}) done(?:\.|$)`)

// DoneDate returns the completion date recorded in the note ("" if none).
func (t *Task) DoneDate() string {
	if m := doneDateRe.FindStringSubmatch(t.Note); m != nil {
		return m[1]
	}
	return ""
}

// PhaseRow is one row of the progress summary table.
type PhaseRow struct {
	Phase     string
	Name      string
	Milestone string // verbatim, e.g. "M1–M2"
	Done      int
	Total     int
	State     string
	Line      int
	File      string `json:"-"` // path of the file holding the row
}

// TotalRow is the "Total" row of the progress summary table.
type TotalRow struct {
	Done  int
	Total int
	Line  int
	File  string `json:"-"`
}

// Milestone is one row of the milestone table.
type Milestone struct {
	ID   string
	Name string
	Line int
	File string `json:"-"`
}

// Decision is one row of the decision log.
type Decision struct {
	ID        string
	Date      string
	Decision  string
	Rationale string
	Line      int
	File      string `json:"-"`
}

// Question is one row of the Open Questions table (ID, question, when to
// decide, current policy).
type Question struct {
	ID, Text, When, Policy string
	Line                   int // 0-based
	File                   string
}

// Risk is one row of the Risks table (ID, risk, impact, mitigation).
type Risk struct {
	ID, Text, Impact, Mitigation string
	Line                         int // 0-based
	File                         string
}

// LastUpdated is the "- Last updated: YYYY-MM-DD (note)" line.
type LastUpdated struct {
	Date string
	Note string
	Line int
	File string `json:"-"`
}

// Problem is a structural problem found while parsing the plan files.
type Problem struct {
	File string // path relative to the directory of PLAN.md; "" when not tied to a file
	Line int    // 1-based; 0 when not tied to a line
	Msg  string
}

func (p Problem) String() string {
	switch {
	case p.File != "" && p.Line > 0:
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Msg)
	case p.File != "":
		return fmt.Sprintf("%s: %s", p.File, p.Msg)
	case p.Line > 0:
		return fmt.Sprintf("line %d: %s", p.Line, p.Msg)
	}
	return p.Msg
}

// PlanFile is one Markdown file of the plan (the index PLAN.md, a phase task
// file, the decision log or the risk file). The original lines are retained so
// that edits are lossless.
type PlanFile struct {
	Path       string // slash-separated, relative to the directory of the index file
	Lines      []string
	TrailingNL bool
}

func newPlanFile(path, text string) *PlanFile {
	f := &PlanFile{Path: path, TrailingNL: strings.HasSuffix(text, "\n")}
	f.Lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return f
}

// String renders the file back to text.
func (f *PlanFile) String() string {
	s := strings.Join(f.Lines, "\n")
	if f.TrailingNL {
		s += "\n"
	}
	return s
}

// PhaseFile is one row of the phase table in the index's "Task list" section
// (split layout): a phase and the file holding its tasks.
type PhaseFile struct {
	Phase string
	Name  string
	Path  string
	Line  int // 0-based line in the index
}

// Plan is a parsed plan: PLAN.md alone (single-file layout) or PLAN.md as an
// index plus the files it links (split layout, docs/design/doc-structure.md
// section 5). The original lines are retained so that edits are lossless.
type Plan struct {
	// Lines and TrailingNL are those of the index file (Files[0]).
	Lines      []string
	TrailingNL bool

	// Files holds every file that was read, the index first. In the split
	// layout: the task files in the order of the phase table, then the decision
	// log and the risk file.
	Files      []*PlanFile
	Split      bool
	PhaseFiles []*PhaseFile // the index's phase table (split layout only)
	// DecisionsPath and RisksPath are the files of the decision log and of the
	// questions and risks (split layout only; empty when the index has no link).
	DecisionsPath, RisksPath string

	Tasks       []*Task
	Summary     []*PhaseRow
	Total       *TotalRow
	Milestones  []*Milestone
	Decisions   []*Decision
	Questions   []*Question
	Risks       []*Risk
	LastUpdated *LastUpdated
	Problems    []Problem

	byID    map[string]*Task
	byPath  map[string]*PlanFile
	idxPath string
}

var (
	taskStartRe = regexp.MustCompile(`^- \[(.)\] \*\*([^*]+)\*\*`)
	taskLineRe  = regexp.MustCompile("^- \\[(.)\\] \\*\\*([A-Z]+[0-9]*-[0-9]+)\\*\\* (.+?) — deps: (.*?) — agent: `([^`]+)`( *\\((.*)\\))?\\s*$")
	phaseRowRe  = regexp.MustCompile(`^\| ([A-Z]+[0-9]*) \| (.+?) \| (\S+) \| (\d+) / (\d+) \| (.+?) \|\s*$`)
	totalRowRe  = regexp.MustCompile(`^\| \*\*Total\*\* \| \| \| \*\*(\d+) / (\d+)\*\* \| \|\s*$`)
	lastUpdRe   = regexp.MustCompile(`^- Last updated: (\S+?)(?: ?\((.*)\))?\s*$`)
	milestoneRe = regexp.MustCompile(`^\| (M\d+) \| (.+?) \| `)
	dateRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	// phaseLinkRe matches a row of the phase table of the split index:
	// "| P0 | Name | [`docs/plan/tasks-P0.md`](docs/plan/tasks-P0.md) |".
	phaseLinkRe = regexp.MustCompile(`^\| ([A-Z]+\d*) \| (.+?) \| \[[^\]]*\]\(([^)\s]+)\)\s*\|\s*$`)
	linkRe      = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	taskFileRe  = regexp.MustCompile(`^tasks-(.+)\.md$`)
)

// ParsePlan parses the text of a single-file PLAN.md. It never fails;
// structural problems are collected in Plan.Problems (reported by "plan lint").
// No other file is read: an index that links task files is reported as a
// problem. Use ParsePlanFS to read a split plan.
func ParsePlan(text string) *Plan { return ParsePlanFS("PLAN.md", text, nil) }

// ParsePlanFS parses the index file (named indexPath, with the given text) and,
// when its "Task list" section links phase files, the files it links, reading
// them through fs. Paths are relative to the directory of the index file. fs may
// be nil (no other file can be read). It never fails; see ParsePlan.
func ParsePlanFS(indexPath, text string, fs *planFS) *Plan {
	p := &Plan{byID: map[string]*Task{}, byPath: map[string]*PlanFile{}, idxPath: indexPath}
	idx := newPlanFile(indexPath, text)
	p.Files = []*PlanFile{idx}
	p.byPath[indexPath] = idx
	p.Lines, p.TrailingNL = idx.Lines, idx.TrailingNL

	p.loadTasks(fs)
	p.parseSummary()
	p.parseMilestones()
	p.parseDecisions(fs)
	p.parseRisks(fs)
	p.parseLastUpdated()
	return p
}

// idx returns the index file.
func (p *Plan) idx() *PlanFile { return p.Files[0] }

// String renders the index file (PLAN.md) back to text. Use Texts for all files.
func (p *Plan) String() string { return p.idx().String() }

// Texts returns the text of every file, keyed by path.
func (p *Plan) Texts() map[string]string {
	m := make(map[string]string, len(p.Files))
	for _, f := range p.Files {
		m[f.Path] = f.String()
	}
	return m
}

// reparse parses the plan again from new file contents (the same layout rules).
func (p *Plan) reparse(texts map[string]string) *Plan {
	return ParsePlanFS(p.idxPath, texts[p.idxPath], mapFS(texts))
}

// Task returns the task with the given ID.
func (p *Plan) Task(id string) *Task { return p.byID[id] }

// BodyLines returns the lines below the task line up to the end of its body.
func (p *Plan) BodyLines(t *Task) []string { return t.File.Lines[t.Line+1 : t.End] }

func (p *Plan) problemIn(f *PlanFile, line int, format string, args ...any) {
	p.Problems = append(p.Problems, Problem{File: f.Path, Line: line + 1, Msg: fmt.Sprintf(format, args...)})
}

func (p *Plan) problem(line int, format string, args ...any) {
	p.problemIn(p.idx(), line, format, args...)
}

// problemFile records a problem that is tied to a file but not to a line.
func (p *Plan) problemFile(path, format string, args ...any) {
	p.Problems = append(p.Problems, Problem{File: path, Msg: fmt.Sprintf(format, args...)})
}

// ---- files ----

// planFS reads the files a split plan consists of. Paths are slash-separated
// and relative to the directory of PLAN.md.
type planFS struct {
	read func(rel string) (string, error)
	list func(dir string) []string // names of the files in dir
}

func (f *planFS) readFile(rel string) (string, error) {
	if f == nil || f.read == nil {
		return "", errors.New("no file system to read it from")
	}
	return f.read(rel)
}

func (f *planFS) listDir(dir string) []string {
	if f == nil || f.list == nil {
		return nil
	}
	return f.list(dir)
}

// validPlanPath reports whether rel is a clean relative path that stays inside
// the plan's directory.
func validPlanPath(rel string) bool {
	if rel == "" || pathpkg.IsAbs(rel) || strings.ContainsAny(rel, "\\\x00") {
		return false
	}
	c := pathpkg.Clean(rel)
	return c == rel && c != ".." && !strings.HasPrefix(c, "../")
}

// dirFS reads the plan files below root.
func dirFS(root string) *planFS {
	return &planFS{
		read: func(rel string) (string, error) {
			if !validPlanPath(rel) {
				return "", fmt.Errorf("invalid path %q", rel)
			}
			b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			return string(b), err
		},
		list: func(dir string) []string {
			if !validPlanPath(dir) {
				return nil
			}
			ents, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
			if err != nil {
				return nil
			}
			var names []string
			for _, e := range ents {
				if e.Type().IsRegular() {
					names = append(names, e.Name())
				}
			}
			return names
		},
	}
}

// mapFS serves files from memory (paths as keys).
func mapFS(files map[string]string) *planFS {
	return &planFS{
		read: func(rel string) (string, error) {
			if s, ok := files[rel]; ok {
				return s, nil
			}
			return "", fmt.Errorf("%s: %w", rel, os.ErrNotExist)
		},
		list: func(dir string) []string {
			var names []string
			for path := range files {
				if pathpkg.Dir(path) == dir {
					names = append(names, pathpkg.Base(path))
				}
			}
			sort.Strings(names)
			return names
		},
	}
}

// addFile reads a file into the plan once; it returns nil (with a problem
// recorded at the given index line) when it cannot be read.
func (p *Plan) addFile(fs *planFS, path string, indexLine int) *PlanFile {
	if f := p.byPath[path]; f != nil {
		return f
	}
	text, err := fs.readFile(path)
	if err != nil {
		p.problem(indexLine, "cannot read %s: %v", path, err)
		return nil
	}
	f := newPlanFile(path, text)
	p.Files = append(p.Files, f)
	p.byPath[path] = f
	return f
}

// parsePhaseLinks reads the phase table of the index's "Task list" section.
func (p *Plan) parsePhaseLinks() []*PhaseFile {
	s, e, ok := p.sectionRange("Task list")
	if !ok {
		return nil
	}
	var out []*PhaseFile
	lines := p.idx().Lines
	for i := s; i < e; i++ {
		if m := phaseLinkRe.FindStringSubmatch(lines[i]); len(m) > 0 && m[1] != "Phase" {
			out = append(out, &PhaseFile{Phase: m[1], Name: m[2], Path: m[3], Line: i})
		}
	}
	return out
}

// sectionLink returns the first link target in the section containing key, with
// the (0-based) line it is on.
func (p *Plan) sectionLink(key string) (string, int, bool) {
	s, e, ok := p.sectionRange(key)
	if !ok {
		return "", 0, false
	}
	for i := s; i < e; i++ {
		if m := linkRe.FindStringSubmatch(p.idx().Lines[i]); m != nil {
			return m[1], i, true
		}
	}
	return "", 0, false
}

// loadTasks parses the tasks of the index and, in the split layout, of the phase
// files (in the order of the phase table), and checks how the layout is used.
func (p *Plan) loadTasks(fs *planFS) {
	idx := p.idx()
	links := p.parsePhaseLinks()
	p.Split = len(links) > 0
	p.parseTasksIn(idx)
	nIdx := len(p.Tasks)
	if p.Split && nIdx > 0 {
		p.problem(p.Tasks[0].Line, "mixed layout: %d task(s) in %s although it links the task files of the phases; move them to the task files (first: %s)", nIdx, idx.Path, p.Tasks[0].ID)
	}

	linked := map[string]bool{}
	seenPhase := map[string]bool{}
	for _, l := range links {
		p.PhaseFiles = append(p.PhaseFiles, l)
		if seenPhase[l.Phase] {
			p.problem(l.Line, "phase %s is listed twice in the phase table", l.Phase)
			continue
		}
		seenPhase[l.Phase] = true
		if !validPlanPath(l.Path) {
			p.problem(l.Line, "phase %s: %q is not a clean relative path inside the plan directory", l.Phase, l.Path)
			continue
		}
		if linked[l.Path] {
			p.problem(l.Line, "%s is linked for more than one phase", l.Path)
			continue
		}
		linked[l.Path] = true
		if want := "tasks-" + l.Phase + ".md"; pathpkg.Base(l.Path) != want {
			p.problem(l.Line, "the task file of phase %s must be named %s (got %s)", l.Phase, want, l.Path)
		}
		f := p.addFile(fs, l.Path, l.Line)
		if f == nil {
			continue
		}
		first := len(p.Tasks)
		p.parseTasksIn(f)
		for _, t := range p.Tasks[first:] {
			if t.Phase != l.Phase {
				p.problemIn(f, t.Line, "%s belongs to phase %s but this is the task file of phase %s", t.ID, t.Phase, l.Phase)
			}
		}
	}

	// Task files that the index does not link (or, without a phase table, files
	// next to a PLAN.md that holds the tasks itself).
	dirs := []string{"docs/plan"}
	for _, l := range links {
		if validPlanPath(l.Path) {
			if d := pathpkg.Dir(l.Path); d != "." && d != dirs[0] {
				dirs = append(dirs, d)
			}
		}
	}
	seenDir := map[string]bool{}
	for _, d := range dirs {
		if seenDir[d] {
			continue
		}
		seenDir[d] = true
		for _, name := range fs.listDir(d) {
			path := pathpkg.Join(d, name)
			if !taskFileRe.MatchString(name) || linked[path] {
				continue
			}
			f := p.addFile(fs, path, 0)
			if f == nil {
				continue
			}
			before := len(p.Tasks)
			p.parseTasksIn(f)
			switch {
			case nIdx > 0 && len(p.Tasks) > before:
				p.problemFile(path, "mixed layout: tasks are in both %s and this file", idx.Path)
			default:
				p.problemFile(path, "task file is not linked from the phase table in the \"Task list\" section of %s", idx.Path)
			}
		}
	}
	if len(p.Tasks) == 0 {
		p.Problems = append(p.Problems, Problem{File: idx.Path, Msg: "no tasks found"})
	}
}

func (p *Plan) parseTasksIn(f *PlanFile) {
	var cur *Task
	closeCur := func(end int) {
		if cur == nil {
			return
		}
		// Exclude trailing blank lines from the body.
		for end > cur.Line+1 && strings.TrimSpace(f.Lines[end-1]) == "" {
			end--
		}
		cur.End = end
		cur = nil
	}
	for i, line := range f.Lines {
		if cur != nil && line != "" && !strings.HasPrefix(line, " ") {
			closeCur(i)
		}
		if !taskStartRe.MatchString(line) {
			continue
		}
		closeCur(i)
		m := taskLineRe.FindStringSubmatch(line)
		if m == nil {
			p.problemIn(f, i, "malformed task line: %s", truncate(line, 80))
			continue
		}
		st, ok := statusFromMarker(m[1])
		if !ok {
			p.problemIn(f, i, "unknown status marker %q", m[1])
			continue
		}
		t := &Task{
			ID:       m[2],
			Title:    m[3],
			Status:   st,
			DepsRaw:  m[4],
			AgentRaw: m[5],
			Note:     m[7],
			HasNote:  m[6] != "",
			Phase:    strings.SplitN(m[2], "-", 2)[0],
			File:     f,
			Line:     i,
		}
		p.Tasks = append(p.Tasks, t)
		if _, dup := p.byID[t.ID]; !dup {
			p.byID[t.ID] = t
		}
		cur = t
	}
	closeCur(len(f.Lines))
}

// sectionRange returns the [start, end) line range of the first "## " heading
// containing key, excluding the heading itself.
func (p *Plan) sectionRange(key string) (int, int, bool) {
	start := -1
	for i, line := range p.idx().Lines {
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		if start >= 0 {
			return start, i, true
		}
		if strings.Contains(line, key) {
			start = i + 1
		}
	}
	if start >= 0 {
		return start, len(p.idx().Lines), true
	}
	return 0, 0, false
}

func (p *Plan) parseSummary() {
	s, e, ok := p.sectionRange("Progress summary")
	if !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"Progress summary\" not found"})
		return
	}
	lines, path := p.idx().Lines, p.idxPath
	for i := s; i < e; i++ {
		line := lines[i]
		if m := phaseRowRe.FindStringSubmatch(line); len(m) > 0 && m[1] != "Phase" {
			d, _ := strconv.Atoi(m[4])
			t, _ := strconv.Atoi(m[5])
			p.Summary = append(p.Summary, &PhaseRow{Phase: m[1], Name: m[2], Milestone: m[3], Done: d, Total: t, State: m[6], Line: i, File: path})
		} else if m := totalRowRe.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			t, _ := strconv.Atoi(m[2])
			p.Total = &TotalRow{Done: d, Total: t, Line: i, File: path}
		} else if strings.HasPrefix(line, "| ") && strings.Contains(line, " / ") && !strings.HasPrefix(line, "| Phase") {
			p.problem(i, "malformed progress summary row: %s", truncate(line, 80))
		}
	}
	if len(p.Summary) == 0 {
		p.Problems = append(p.Problems, Problem{Msg: "progress summary table has no phase rows"})
	}
	if p.Total == nil {
		p.Problems = append(p.Problems, Problem{Msg: "progress summary table has no Total row"})
	}
}

func (p *Plan) parseMilestones() {
	s, e, ok := p.sectionRange("Milestones")
	if !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"Milestones\" not found"})
		return
	}
	for i := s; i < e; i++ {
		if m := milestoneRe.FindStringSubmatch(p.idx().Lines[i]); m != nil {
			p.Milestones = append(p.Milestones, &Milestone{ID: m[1], Name: m[2], Line: i, File: p.idxPath})
		}
	}
}

// tableCells splits a table row "| a | b | c |" into its cells.
func tableCells(line string) []string {
	return strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.TrimRight(line, " \t"), "| "), " |"), " | ")
}

// rowFile locates the file that holds the rows of a table that the split layout
// moved out of the index (section key). In the single-file layout it returns the
// index and the section's line range; in the split layout the whole linked file.
// The index must not keep any row with the prefix.
func (p *Plan) rowFile(fs *planFS, key, rowPrefix, what string) (f *PlanFile, s, e int, ok bool) {
	if !p.Split {
		s, e, ok = p.sectionRange(key)
		return p.idx(), s, e, ok
	}
	idx := p.idx()
	for i, l := range idx.Lines {
		if strings.HasPrefix(l, rowPrefix) {
			p.problem(i, "%s row in the index: with split task files, %s live in the linked file only", what, what)
			break
		}
	}
	link, line, found := p.sectionLink(key)
	if !found {
		if _, _, has := p.sectionRange(key); has {
			p.Problems = append(p.Problems, Problem{File: idx.Path, Msg: fmt.Sprintf("the %q section has no link to the file with the %s", key, what)})
		}
		return nil, 0, 0, false
	}
	if !validPlanPath(link) {
		p.problem(line, "%q is not a clean relative path inside the plan directory", link)
		return nil, 0, 0, false
	}
	f = p.addFile(fs, link, line)
	if f == nil {
		return nil, 0, 0, false
	}
	return f, 0, len(f.Lines), true
}

func (p *Plan) parseDecisions(fs *planFS) {
	if _, _, ok := p.sectionRange("Decision log"); !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"Decision log\" not found"})
		return
	}
	f, s, e, ok := p.rowFile(fs, "Decision log", "| D-", "decision")
	if !ok {
		return
	}
	if p.Split {
		p.DecisionsPath = f.Path
	}
	for i := s; i < e; i++ {
		line := f.Lines[i]
		if !strings.HasPrefix(line, "| D-") {
			continue
		}
		cells := tableCells(line)
		if len(cells) != 4 {
			p.problemIn(f, i, "decision row must have 4 cells, got %d", len(cells))
			continue
		}
		p.Decisions = append(p.Decisions, &Decision{ID: cells[0], Date: cells[1], Decision: cells[2], Rationale: cells[3], Line: i, File: f.Path})
	}
}

// parseRisks reads the Open Questions and Risks tables.
func (p *Plan) parseRisks(fs *planFS) {
	if p.Split {
		// The two tables share one file; the index keeps neither.
		for _, kind := range []struct{ prefix, what string }{{"| Q-", "question"}, {"| R-", "risk"}} {
			for i, l := range p.idx().Lines {
				if strings.HasPrefix(l, kind.prefix) {
					p.problem(i, "%s row in the index: with split task files, open questions and risks live in the linked file only", kind.what)
					break
				}
			}
		}
	}
	var f *PlanFile
	var s, e int
	if p.Split {
		link, line, found := p.sectionLink("Open Questions")
		if !found {
			if _, _, has := p.sectionRange("Open Questions"); has {
				p.Problems = append(p.Problems, Problem{File: p.idxPath, Msg: "the \"Open Questions\" section has no link to the file with the questions and risks"})
			}
			return
		}
		if !validPlanPath(link) {
			p.problem(line, "%q is not a clean relative path inside the plan directory", link)
			return
		}
		if f = p.addFile(fs, link, line); f == nil {
			return
		}
		p.RisksPath = f.Path
		s, e = 0, len(f.Lines)
	} else {
		var ok bool
		if s, e, ok = p.sectionRange("Open Questions"); !ok {
			return
		}
		f = p.idx()
	}
	for i := s; i < e; i++ {
		line := f.Lines[i]
		switch {
		case strings.HasPrefix(line, "| Q-"):
			c := tableCells(line)
			if len(c) != 4 {
				p.problemIn(f, i, "question row must have 4 cells, got %d", len(c))
				continue
			}
			p.Questions = append(p.Questions, &Question{ID: c[0], Text: c[1], When: c[2], Policy: c[3], Line: i, File: f.Path})
		case strings.HasPrefix(line, "| R-"):
			c := tableCells(line)
			if len(c) != 4 {
				p.problemIn(f, i, "risk row must have 4 cells, got %d", len(c))
				continue
			}
			p.Risks = append(p.Risks, &Risk{ID: c[0], Text: c[1], Impact: c[2], Mitigation: c[3], Line: i, File: f.Path})
		}
	}
}

func (p *Plan) parseLastUpdated() {
	for i, line := range p.idx().Lines {
		if m := lastUpdRe.FindStringSubmatch(line); m != nil {
			p.LastUpdated = &LastUpdated{Date: m[1], Note: m[2], Line: i, File: p.idxPath}
			return
		}
		if strings.HasPrefix(line, "## ") {
			return // only the header block counts
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
