package main

import (
	"fmt"
	"regexp"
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

// Task is one "- [ ] **ID** title — deps: ... — agent: `x`（note）" entry.
type Task struct {
	ID       string
	Title    string
	Status   Status
	DepsRaw  string // text between "deps: " and " — agent:", verbatim
	AgentRaw string // text inside the agent code span, e.g. "impl→docs"
	Note     string // text inside the trailing full-width parentheses
	HasNote  bool
	Phase    string // "P0", "PH", "P12", ...
	Line     int    // 0-based index of the task line in Plan.Lines
	End      int    // exclusive end of the task body in Plan.Lines
}

// Agents returns the agent roles ("impl→docs" yields impl, docs).
func (t *Task) Agents() []string {
	return strings.Split(t.AgentRaw, "→")
}

var doneDateRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}) 完了(?:。|$)`)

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
}

// TotalRow is the "合計" row of the progress summary table.
type TotalRow struct {
	Done  int
	Total int
	Line  int
}

// Milestone is one row of the milestone table.
type Milestone struct {
	ID   string
	Name string
	Line int
}

// Decision is one row of the decision log.
type Decision struct {
	ID        string
	Date      string
	Decision  string
	Rationale string
	Line      int
}

// LastUpdated is the "- 最終更新: YYYY-MM-DD（note）" line.
type LastUpdated struct {
	Date string
	Note string
	Line int
}

// Problem is a structural problem found while parsing PLAN.md.
type Problem struct {
	Line int // 1-based; 0 when not tied to a line
	Msg  string
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("line %d: %s", p.Line, p.Msg)
	}
	return p.Msg
}

// Plan is a parsed PLAN.md. The original lines are retained so that edits are
// lossless.
type Plan struct {
	Lines      []string
	TrailingNL bool

	Tasks       []*Task
	Summary     []*PhaseRow
	Total       *TotalRow
	Milestones  []*Milestone
	Decisions   []*Decision
	LastUpdated *LastUpdated
	Problems    []Problem

	byID map[string]*Task
}

var (
	taskStartRe = regexp.MustCompile(`^- \[(.)\] \*\*([^*]+)\*\*`)
	taskLineRe  = regexp.MustCompile("^- \\[(.)\\] \\*\\*([A-Z]+[0-9]*-[0-9]+)\\*\\* (.+?) — deps: (.*?) — agent: `([^`]+)`(（(.*)）)?\\s*$")
	phaseRowRe  = regexp.MustCompile(`^\| ([A-Z]+[0-9]*) \| (.+?) \| (\S+) \| (\d+) / (\d+) \| (.+?) \|\s*$`)
	totalRowRe  = regexp.MustCompile(`^\| \*\*合計\*\* \| \| \| \*\*(\d+) / (\d+)\*\* \| \|\s*$`)
	lastUpdRe   = regexp.MustCompile(`^- 最終更新: (\S+?)(?:（(.*)）)?\s*$`)
	milestoneRe = regexp.MustCompile(`^\| (M\d+) \| (.+?) \| `)
	dateRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// ParsePlan parses PLAN.md text. It never fails; structural problems are
// collected in Plan.Problems (reported by "plan lint").
func ParsePlan(text string) *Plan {
	p := &Plan{byID: map[string]*Task{}}
	p.TrailingNL = strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	p.Lines = strings.Split(text, "\n")

	p.parseTasks()
	p.parseSummary()
	p.parseMilestones()
	p.parseDecisions()
	p.parseLastUpdated()
	return p
}

// String renders the plan back to text.
func (p *Plan) String() string {
	s := strings.Join(p.Lines, "\n")
	if p.TrailingNL {
		s += "\n"
	}
	return s
}

// Task returns the task with the given ID.
func (p *Plan) Task(id string) *Task { return p.byID[id] }

func (p *Plan) problem(line int, format string, args ...any) {
	p.Problems = append(p.Problems, Problem{Line: line + 1, Msg: fmt.Sprintf(format, args...)})
}

func (p *Plan) parseTasks() {
	var cur *Task
	closeCur := func(end int) {
		if cur == nil {
			return
		}
		// Exclude trailing blank lines from the body.
		for end > cur.Line+1 && strings.TrimSpace(p.Lines[end-1]) == "" {
			end--
		}
		cur.End = end
		cur = nil
	}
	for i, line := range p.Lines {
		if cur != nil && line != "" && !strings.HasPrefix(line, " ") {
			closeCur(i)
		}
		if !taskStartRe.MatchString(line) {
			continue
		}
		closeCur(i)
		m := taskLineRe.FindStringSubmatch(line)
		if m == nil {
			p.problem(i, "malformed task line: %s", truncate(line, 80))
			continue
		}
		st, ok := statusFromMarker(m[1])
		if !ok {
			p.problem(i, "unknown status marker %q", m[1])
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
			Line:     i,
		}
		p.Tasks = append(p.Tasks, t)
		if _, dup := p.byID[t.ID]; !dup {
			p.byID[t.ID] = t
		}
		cur = t
	}
	closeCur(len(p.Lines))
	if len(p.Tasks) == 0 {
		p.Problems = append(p.Problems, Problem{Msg: "no tasks found"})
	}
}

// sectionRange returns the [start, end) line range of the first "## " heading
// containing key, excluding the heading itself.
func (p *Plan) sectionRange(key string) (int, int, bool) {
	start := -1
	for i, line := range p.Lines {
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
		return start, len(p.Lines), true
	}
	return 0, 0, false
}

func (p *Plan) parseSummary() {
	s, e, ok := p.sectionRange("進捗サマリ")
	if !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"進捗サマリ\" not found"})
		return
	}
	for i := s; i < e; i++ {
		line := p.Lines[i]
		if m := phaseRowRe.FindStringSubmatch(line); len(m) > 0 && m[1] != "Phase" {
			d, _ := strconv.Atoi(m[4])
			t, _ := strconv.Atoi(m[5])
			p.Summary = append(p.Summary, &PhaseRow{Phase: m[1], Name: m[2], Milestone: m[3], Done: d, Total: t, State: m[6], Line: i})
		} else if m := totalRowRe.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			t, _ := strconv.Atoi(m[2])
			p.Total = &TotalRow{Done: d, Total: t, Line: i}
		} else if strings.HasPrefix(line, "| ") && strings.Contains(line, " / ") && !strings.HasPrefix(line, "| Phase") {
			p.problem(i, "malformed progress summary row: %s", truncate(line, 80))
		}
	}
	if len(p.Summary) == 0 {
		p.Problems = append(p.Problems, Problem{Msg: "progress summary table has no phase rows"})
	}
	if p.Total == nil {
		p.Problems = append(p.Problems, Problem{Msg: "progress summary table has no 合計 row"})
	}
}

func (p *Plan) parseMilestones() {
	s, e, ok := p.sectionRange("マイルストーン")
	if !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"マイルストーン\" not found"})
		return
	}
	for i := s; i < e; i++ {
		if m := milestoneRe.FindStringSubmatch(p.Lines[i]); m != nil {
			p.Milestones = append(p.Milestones, &Milestone{ID: m[1], Name: m[2], Line: i})
		}
	}
}

func (p *Plan) parseDecisions() {
	s, e, ok := p.sectionRange("決定ログ")
	if !ok {
		p.Problems = append(p.Problems, Problem{Msg: "section \"決定ログ\" not found"})
		return
	}
	for i := s; i < e; i++ {
		line := p.Lines[i]
		if !strings.HasPrefix(line, "| D-") {
			continue
		}
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.TrimRight(line, " \t"), "| "), " |"), " | ")
		if len(cells) != 4 {
			p.problem(i, "decision row must have 4 cells, got %d", len(cells))
			continue
		}
		p.Decisions = append(p.Decisions, &Decision{ID: cells[0], Date: cells[1], Decision: cells[2], Rationale: cells[3], Line: i})
	}
}

func (p *Plan) parseLastUpdated() {
	for i, line := range p.Lines {
		if m := lastUpdRe.FindStringSubmatch(line); m != nil {
			p.LastUpdated = &LastUpdated{Date: m[1], Note: m[2], Line: i}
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
