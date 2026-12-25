package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Dependency tokens found in "deps:":
//
//	none            no dependency
//	P2-03           a task
//	P5-01~P5-08     an inclusive range within one phase
//	P12-*           every task of a phase
//	M3              a milestone: satisfied when every task of every phase whose
//	                last milestone is <= M3 is finished
var (
	taskIDRe   = regexp.MustCompile(`^([A-Z]+\d*)-(\d+)$`)
	depRangeRe = regexp.MustCompile(`^([A-Z]+\d*)-(\d+)[~\x{301C}\x{FF5E}]([A-Z]+\d*)-(\d+)$`)
	depWildRe  = regexp.MustCompile(`^([A-Z]+\d*)-\*$`)
	depMileRe  = regexp.MustCompile(`^M(\d+)$`)
	milestoneN = regexp.MustCompile(`M(\d+)`)
)

// DepTokens splits a raw deps string into tokens. It returns an empty slice for
// "none".
func DepTokens(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "none" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' })
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// ExpandDep resolves one dependency token to the task IDs it stands for.
func (p *Plan) ExpandDep(tok string) ([]string, error) {
	switch {
	case taskIDRe.MatchString(tok):
		if p.byID[tok] == nil {
			return nil, fmt.Errorf("unknown task %s", tok)
		}
		return []string{tok}, nil

	case depRangeRe.MatchString(tok):
		m := depRangeRe.FindStringSubmatch(tok)
		if m[1] != m[3] {
			return nil, fmt.Errorf("range %s spans different phases", tok)
		}
		lo, _ := strconv.Atoi(m[2])
		hi, _ := strconv.Atoi(m[4])
		if lo > hi {
			return nil, fmt.Errorf("range %s is reversed", tok)
		}
		var ids []string
		for _, t := range p.Tasks {
			if t.Phase != m[1] {
				continue
			}
			n, _ := strconv.Atoi(t.ID[len(t.Phase)+1:])
			if n >= lo && n <= hi {
				ids = append(ids, t.ID)
			}
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("range %s matches no task", tok)
		}
		return ids, nil

	case depWildRe.MatchString(tok):
		phase := depWildRe.FindStringSubmatch(tok)[1]
		var ids []string
		for _, t := range p.Tasks {
			if t.Phase == phase {
				ids = append(ids, t.ID)
			}
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("%s matches no task", tok)
		}
		return ids, nil

	case depMileRe.MatchString(tok):
		known := false
		for _, m := range p.Milestones {
			if m.ID == tok {
				known = true
			}
		}
		if !known {
			return nil, fmt.Errorf("unknown milestone %s", tok)
		}
		n, _ := strconv.Atoi(tok[1:])
		var ids []string
		for _, t := range p.Tasks {
			if end, ok := p.phaseMilestoneEnd(t.Phase); ok && end <= n {
				ids = append(ids, t.ID)
			}
		}
		return ids, nil
	}
	return nil, fmt.Errorf("unrecognized dependency %q", tok)
}

// phaseMilestoneEnd returns the last milestone number of a phase ("M1–M2" -> 2).
func (p *Plan) phaseMilestoneEnd(phase string) (int, bool) {
	for _, r := range p.Summary {
		if r.Phase != phase {
			continue
		}
		end, found := 0, false
		for _, m := range milestoneN.FindAllStringSubmatch(r.Milestone, -1) {
			n, _ := strconv.Atoi(m[1])
			if !found || n > end {
				end, found = n, true
			}
		}
		return end, found
	}
	return 0, false
}

// DepIDs returns the expanded, de-duplicated dependency task IDs of t.
// Unresolvable tokens are returned in errs.
func (p *Plan) DepIDs(t *Task) (ids []string, errs []error) {
	seen := map[string]bool{}
	for _, tok := range DepTokens(t.DepsRaw) {
		got, err := p.ExpandDep(tok)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, id := range got {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids, errs
}

// satisfied reports whether a dependency no longer blocks work. Dropped tasks
// count as satisfied because they will never be done.
func satisfied(s Status) bool { return s == StatusDone || s == StatusDropped }

// Unmet returns the dependency IDs of t that are not finished yet.
func (p *Plan) Unmet(t *Task) []string {
	ids, _ := p.DepIDs(t)
	var out []string
	for _, id := range ids {
		if d := p.byID[id]; d != nil && !satisfied(d.Status) {
			out = append(out, id)
		}
	}
	return out
}

// Ready returns the todo tasks whose dependencies are all finished, in plan order.
// Tasks with unresolvable dependencies are never ready.
func (p *Plan) Ready() []*Task {
	var out []*Task
	for _, t := range p.Tasks {
		if t.Status != StatusTodo {
			continue
		}
		if _, errs := p.DepIDs(t); len(errs) > 0 {
			continue
		}
		if len(p.Unmet(t)) == 0 {
			out = append(out, t)
		}
	}
	return out
}

// ParallelCandidates picks tasks from ready that are plausible to run side by
// side: at most one per phase, none from a phase that already has a task in
// progress, and never the orchestrator-only (main) tasks. Phases stand in for
// packages, so this is a heuristic; the orchestrator must still check scopes.
func (p *Plan) ParallelCandidates(ready []*Task) []*Task {
	busy := map[string]bool{}
	for _, t := range p.Tasks {
		if t.Status == StatusDoing {
			busy[t.Phase] = true
		}
	}
	var out []*Task
	for _, t := range ready {
		if busy[t.Phase] || len(t.Agents()) == 1 && t.Agents()[0] == "main" {
			continue
		}
		busy[t.Phase] = true
		out = append(out, t)
	}
	return out
}

// PhaseStat counts the tasks of a phase.
type PhaseStat struct {
	Phase   string `json:"phase"`
	Name    string `json:"name,omitempty"`
	Done    int    `json:"done"`
	Total   int    `json:"total"` // excludes dropped tasks
	Doing   int    `json:"doing"`
	Blocked int    `json:"blocked"`
	Dropped int    `json:"dropped"`
	State   string `json:"state"`
}

// Stats computes the per-phase progress. Phases appear in the order of the
// summary table, followed by phases only found in tasks.
func (p *Plan) Stats() []PhaseStat {
	idx := map[string]int{}
	var out []PhaseStat
	add := func(phase, name string) {
		if _, ok := idx[phase]; !ok {
			idx[phase] = len(out)
			out = append(out, PhaseStat{Phase: phase, Name: name})
		}
	}
	for _, r := range p.Summary {
		add(r.Phase, r.Name)
	}
	for _, t := range p.Tasks {
		add(t.Phase, "")
		s := &out[idx[t.Phase]]
		switch t.Status {
		case StatusDone:
			s.Done++
			s.Total++
		case StatusDropped:
			s.Dropped++
		case StatusDoing:
			s.Doing++
			s.Total++
		case StatusBlocked:
			s.Blocked++
			s.Total++
		default:
			s.Total++
		}
	}
	for i := range out {
		out[i].State = phaseState(out[i])
	}
	return out
}

func phaseState(s PhaseStat) string {
	switch {
	case s.Total > 0 && s.Done == s.Total:
		return "Done"
	case s.Done > 0 || s.Doing > 0 || s.Blocked > 0:
		return "In progress"
	default:
		return "Not started"
	}
}
