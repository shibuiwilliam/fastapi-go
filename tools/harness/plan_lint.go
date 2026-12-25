package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Issue is one finding of "plan lint".
type Issue struct {
	Warning bool
	File    string // path relative to the directory of PLAN.md; "" when not tied to a file
	Line    int    // 1-based; 0 when not tied to a line
	Msg     string
}

func (i Issue) String() string {
	sev := "error"
	if i.Warning {
		sev = "warning"
	}
	switch {
	case i.File != "" && i.Line > 0:
		return fmt.Sprintf("%s: %s:%d: %s", sev, i.File, i.Line, i.Msg)
	case i.File != "":
		return fmt.Sprintf("%s: %s: %s", sev, i.File, i.Msg)
	case i.Line > 0:
		return fmt.Sprintf("%s: line %d: %s", sev, i.Line, i.Msg)
	}
	return fmt.Sprintf("%s: %s", sev, i.Msg)
}

var validAgents = map[string]bool{"design": true, "impl": true, "test": true, "docs": true, "main": true}

func validDate(s string) bool {
	if !dateRe.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// Lint checks the structure of the plan, across all of its files: unique IDs,
// dependency resolution and cycles, agent names, the progress summary, completion
// dates, the decision log, the questions and risks, and in the split layout the
// phase table and the files it links.
func (p *Plan) Lint() []Issue {
	var issues []Issue
	idxPath := p.idxPath
	errorIn := func(file string, line int, format string, args ...any) {
		issues = append(issues, Issue{File: file, Line: line + 1, Msg: fmt.Sprintf(format, args...)})
	}
	warnIn := func(file string, line int, format string, args ...any) {
		issues = append(issues, Issue{Warning: true, File: file, Line: line + 1, Msg: fmt.Sprintf(format, args...)})
	}
	// errorf and warnf report in the index (progress summary, header).
	errorf := func(line int, format string, args ...any) { errorIn(idxPath, line, format, args...) }
	warnf := func(line int, format string, args ...any) { warnIn(idxPath, line, format, args...) }

	for _, pr := range p.Problems {
		issues = append(issues, Issue{File: pr.File, Line: pr.Line, Msg: pr.Msg})
	}

	// Task IDs, agents, notes, body items.
	seen := map[string]*Task{}
	for _, t := range p.Tasks {
		if first, dup := seen[t.ID]; dup {
			if first.File == t.File {
				errorIn(t.File.Path, t.Line, "duplicate task ID %s (first at line %d)", t.ID, first.Line+1)
			} else {
				errorIn(t.File.Path, t.Line, "duplicate task ID %s (first at %s:%d)", t.ID, first.File.Path, first.Line+1)
			}
		} else {
			seen[t.ID] = t
		}
		for _, a := range t.Agents() {
			if !validAgents[a] {
				errorIn(t.File.Path, t.Line, "%s: invalid agent %q (want design, impl, test, docs, main; joined by →)", t.ID, a)
			}
		}
		date := t.DoneDate()
		switch t.Status {
		case StatusDone:
			if date == "" {
				errorIn(t.File.Path, t.Line, "%s: done task has no completion date (expected note starting with \"YYYY-MM-DD done\")", t.ID)
			} else if !validDate(date) {
				errorIn(t.File.Path, t.Line, "%s: invalid completion date %q", t.ID, date)
			}
		case StatusBlocked, StatusDropped:
			if strings.TrimSpace(t.Note) == "" {
				errorIn(t.File.Path, t.Line, "%s: %s task needs a reason in the trailing (...)", t.ID, t.Status)
			}
			fallthrough
		default:
			if date != "" {
				warnIn(t.File.Path, t.Line, "%s: %s task carries a completion date", t.ID, t.Status)
			}
		}
		var hasContent, hasDoD bool
		for i := t.Line + 1; i < t.End; i++ {
			l := t.File.Lines[i]
			hasContent = hasContent || strings.HasPrefix(l, "  - Content")
			hasDoD = hasDoD || strings.HasPrefix(l, "  - DoD")
		}
		if !hasContent {
			warnIn(t.File.Path, t.Line, "%s: missing \"Content\" item", t.ID)
		}
		if !hasDoD {
			warnIn(t.File.Path, t.Line, "%s: missing \"DoD\" item", t.ID)
		}
	}

	// Dependencies.
	graph := map[string][]string{}
	for _, t := range p.Tasks {
		if seen[t.ID] != t {
			continue
		}
		toks := DepTokens(t.DepsRaw)
		if strings.Contains(t.DepsRaw, "none") && len(toks) > 0 {
			errorIn(t.File.Path, t.Line, "%s: \"none\" cannot be combined with other dependencies", t.ID)
		}
		ids, errs := p.DepIDs(t)
		for _, err := range errs {
			errorIn(t.File.Path, t.Line, "%s: %v", t.ID, err)
		}
		for _, id := range ids {
			if id == t.ID {
				errorIn(t.File.Path, t.Line, "%s: depends on itself", t.ID)
				continue
			}
			graph[t.ID] = append(graph[t.ID], id)
			if t.Status == StatusDone && !satisfied(p.byID[id].Status) {
				warnIn(t.File.Path, t.Line, "%s is done but its dependency %s is not", t.ID, id)
			}
		}
	}
	for _, cyc := range findCycles(p, graph) {
		errorIn(p.byID[cyc[0]].File.Path, p.byID[cyc[0]].Line, "dependency cycle: %s", strings.Join(cyc, " -> "))
	}

	// Progress summary.
	stats := p.Stats()
	rows := map[string]*PhaseRow{}
	for _, r := range p.Summary {
		if _, dup := rows[r.Phase]; dup {
			errorf(r.Line, "duplicate phase row %s in progress summary", r.Phase)
		}
		rows[r.Phase] = r
	}
	totalDone, totalAll := 0, 0
	for _, s := range stats {
		totalDone += s.Done
		totalAll += s.Total
		r := rows[s.Phase]
		if r == nil {
			issues = append(issues, Issue{Msg: fmt.Sprintf("phase %s has tasks but no row in the progress summary", s.Phase)})
			continue
		}
		if r.Done != s.Done || r.Total != s.Total {
			errorf(r.Line, "progress summary %s says %d / %d but tasks give %d / %d", s.Phase, r.Done, r.Total, s.Done, s.Total)
		}
		if r.State != s.State {
			errorf(r.Line, "progress summary %s state is %q but should be %q", s.Phase, r.State, s.State)
		}
		if s.Total == 0 {
			warnf(r.Line, "phase %s has no tasks", s.Phase)
		}
	}
	if p.Total != nil && (p.Total.Done != totalDone || p.Total.Total != totalAll) {
		errorf(p.Total.Line, "progress summary total says %d / %d but tasks give %d / %d", p.Total.Done, p.Total.Total, totalDone, totalAll)
	}

	// Last updated.
	if p.LastUpdated == nil {
		warnf(-1, "no \"Last updated\" line in the header")
	} else if !validDate(p.LastUpdated.Date) {
		errorf(p.LastUpdated.Line, "invalid last-updated date %q", p.LastUpdated.Date)
	}

	// Milestones and decisions.
	mseen := map[string]bool{}
	for _, m := range p.Milestones {
		if mseen[m.ID] {
			errorf(m.Line, "duplicate milestone %s", m.ID)
		}
		mseen[m.ID] = true
	}
	dseen := map[string]bool{}
	for _, d := range p.Decisions {
		if dseen[d.ID] {
			errorIn(d.File, d.Line, "duplicate decision ID %s", d.ID)
		}
		dseen[d.ID] = true
		if !validDate(d.Date) {
			errorIn(d.File, d.Line, "%s: invalid date %q", d.ID, d.Date)
		}
		if strings.TrimSpace(d.Decision) == "" {
			errorIn(d.File, d.Line, "%s: empty decision", d.ID)
		}
	}
	qseen := map[string]bool{}
	for _, q := range p.Questions {
		if qseen[q.ID] {
			errorIn(q.File, q.Line, "duplicate question ID %s", q.ID)
		}
		qseen[q.ID] = true
	}
	rseen := map[string]bool{}
	for _, r := range p.Risks {
		if rseen[r.ID] {
			errorIn(r.File, r.Line, "duplicate risk ID %s", r.ID)
		}
		rseen[r.ID] = true
	}

	// Split layout: the phase table and the progress summary list the same phases
	// in the same order.
	if p.Split {
		var table, rows []string
		for _, f := range p.PhaseFiles {
			table = append(table, f.Phase)
		}
		for _, r := range p.Summary {
			rows = append(rows, r.Phase)
		}
		if !slices.Equal(table, rows) {
			line := 0
			if len(p.PhaseFiles) > 0 {
				line = p.PhaseFiles[0].Line
			}
			errorf(line, "the phase table (%s) and the progress summary (%s) must list the same phases in the same order", strings.Join(table, " "), strings.Join(rows, " "))
		}
	}
	return issues
}

// errorCount counts the errors (not the warnings) among issues.
func errorCount(issues []Issue) int {
	n := 0
	for _, i := range issues {
		if !i.Warning {
			n++
		}
	}
	return n
}

// HasErrors reports whether any issue is an error (not a warning).
func HasErrors(issues []Issue) bool {
	for _, i := range issues {
		if !i.Warning {
			return true
		}
	}
	return false
}

// findCycles returns one representative cycle per strongly connected back edge
// found by a depth-first search, in plan order.
func findCycles(p *Plan, graph map[string][]string) [][]string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var cycles [][]string
	var visit func(id string)
	visit = func(id string) {
		color[id] = grey
		stack = append(stack, id)
		for _, d := range graph[id] {
			switch color[d] {
			case white:
				visit(d)
			case grey:
				i := len(stack) - 1
				for stack[i] != d {
					i--
				}
				cyc := append(append([]string{}, stack[i:]...), d)
				cycles = append(cycles, cyc)
			}
		}
		stack = stack[:len(stack)-1]
		color[id] = black
	}
	for _, t := range p.Tasks {
		if color[t.ID] == white {
			visit(t.ID)
		}
	}
	return cycles
}
