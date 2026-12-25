package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// SetOptions control Plan.SetStatus.
type SetOptions struct {
	Date  string // YYYY-MM-DD used for the completion date and the last-updated line
	Note  string // reason (blocked / dropped) or extra remark
	Force bool   // allow doing while dependencies are unfinished
}

// Reason prefixes written into the task note for non-done terminal-ish states.
const (
	blockedPrefix = "blocked: "
	droppedPrefix = "dropped: "
)

var datePrefixRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} done(?:\.|$)`)

var stateLabels = [...]string{"reopened", "started", "done", "blocked", "dropped"}

// SetStatus changes the state of a task and keeps the derived parts of the plan
// consistent (the task line is changed in the file that holds the task, the rest
// in the index PLAN.md): the marker, the completion date in the task note, the progress
// summary table (every row and the total) and the "Last updated" line. It returns
// false when nothing changed. The receiver is not modified; the result is a new
// plan, and Texts of both tell which files changed.
func (p *Plan) SetStatus(id string, to Status, opt SetOptions) (*Plan, bool, error) {
	t := p.byID[id]
	if t == nil {
		return nil, false, fmt.Errorf("unknown task %s", id)
	}
	if !validDate(opt.Date) {
		return nil, false, fmt.Errorf("invalid date %q (want YYYY-MM-DD)", opt.Date)
	}
	opt.Note = strings.TrimSpace(opt.Note)
	if (to == StatusBlocked || to == StatusDropped) && opt.Note == "" && t.Status != to {
		return nil, false, fmt.Errorf("--note (the reason) is required for %s", to)
	}
	if t.Status == to && opt.Note == "" {
		return p, false, nil
	}
	if to == StatusDoing && !opt.Force {
		if unmet := p.Unmet(t); len(unmet) > 0 {
			return nil, false, fmt.Errorf("%s has unfinished dependencies: %s (use --force to override)", id, strings.Join(unmet, ", "))
		}
	}

	// 1. The task line, in a copy of the text of the file that holds it (the
	// receiver is left untouched).
	texts := p.Texts()
	lines := append([]string(nil), t.File.Lines...)
	lines[t.Line] = renderTaskLine(t, to, rewriteNote(t, to, opt))
	texts[t.File.Path] = (&PlanFile{Lines: lines, TrailingNL: t.File.TrailingNL}).String()

	// 2. Re-parse so that the statistics reflect the new state; the progress
	// summary and the last-updated line live in the index (PLAN.md).
	q := p.reparse(texts)
	q.updateSummary()

	// 3. Last updated.
	if err := q.updateLastUpdated(id, to, opt.Date); err != nil {
		return nil, false, err
	}
	q = q.reparse(q.Texts())

	// 4. The change must not make the plan worse.
	if before, after := errorCount(p.Lint()), errorCount(q.Lint()); after > before {
		return nil, false, fmt.Errorf("refusing to write: the change would add %d lint error(s) (run \"plan lint\" on the result)", after-before)
	}
	return q, true, nil
}

func renderTaskLine(t *Task, st Status, note string) string {
	line := fmt.Sprintf("- [%s] **%s** %s — deps: %s — agent: `%s`", st.Marker(), t.ID, t.Title, t.DepsRaw, t.AgentRaw)
	if note != "" {
		line += " (" + note + ")"
	}
	return line
}

// rewriteNote computes the trailing (...) text of the task after the change.
// The note is composed as [date prefix] + remarks [+ ". " + reason prefix + reason].
// The reason of a blocked / dropped task is removed as a whole when the task
// moves to another state, so a stale reason never outlives the state it explains.
func rewriteNote(t *Task, to Status, opt SetOptions) string {
	rest := t.Note
	// Strip the date written by an earlier completion.
	if loc := datePrefixRe.FindStringIndex(rest); loc != nil {
		rest = rest[loc[1]:]
	}
	sameState := t.Status == to
	if !sameState {
		rest = stripReason(rest)
	}
	// Keep the original date when a done task only receives a remark.
	date := opt.Date
	if sameState && to == StatusDone {
		if d := t.DoneDate(); d != "" {
			date = d
		}
	}

	switch to {
	case StatusDone:
		return joinNote(date+" done", joinNote(rest, opt.Note))
	case StatusBlocked, StatusDropped:
		if sameState {
			return joinNote(rest, opt.Note) // the reason is already part of rest
		}
		prefix := blockedPrefix
		if to == StatusDropped {
			prefix = droppedPrefix
		}
		return joinNote(rest, prefix+opt.Note)
	}
	return joinNote(rest, opt.Note)
}

// stripReason removes a "blocked: ..." / "dropped: ..." reason, which always
// runs to the end of the note, together with the separator before it.
func stripReason(note string) string {
	for _, p := range []string{blockedPrefix, droppedPrefix} {
		if strings.HasPrefix(note, p) {
			return ""
		}
		if i := strings.Index(note, ". "+p); i >= 0 {
			return note[:i]
		}
	}
	return note
}

func joinNote(a, b string) string {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return strings.TrimSuffix(a, ".") + ". " + b
}

// updateSummary rewrites every phase row and the total row from the tasks.
func (p *Plan) updateSummary() {
	stats := map[string]PhaseStat{}
	totalDone, totalAll := 0, 0
	for _, s := range p.Stats() {
		stats[s.Phase] = s
		totalDone += s.Done
		totalAll += s.Total
	}
	for _, r := range p.Summary {
		s, ok := stats[r.Phase]
		if !ok {
			continue
		}
		p.idx().Lines[r.Line] = fmt.Sprintf("| %s | %s | %s | %d / %d | %s |", r.Phase, r.Name, r.Milestone, s.Done, s.Total, s.State)
	}
	if p.Total != nil {
		p.idx().Lines[p.Total.Line] = fmt.Sprintf("| **Total** | | | **%d / %d** | |", totalDone, totalAll)
	}
}

// updateLastUpdated rewrites "- Last updated: DATE (ID done)". Changes of the same
// kind on the same day are merged: "(A, B done)". On a day that already lists
// completions, other state changes leave the line as it is.
func (p *Plan) updateLastUpdated(id string, to Status, date string) error {
	lu := p.LastUpdated
	if lu == nil {
		return errors.New("no \"- Last updated: ...\" line in the PLAN.md header")
	}
	label := stateLabels[to]
	// Only a completion extends the list of tasks completed today. Any other
	// change (start, reopen, block, drop) on the same day leaves that history
	// alone; the date is already today's.
	if to != StatusDone && lu.Date == date && strings.HasSuffix(lu.Note, " "+stateLabels[StatusDone]) {
		return nil
	}
	note := id + " " + label
	if lu.Date == date && strings.HasSuffix(lu.Note, " "+label) {
		ids := strings.Split(strings.TrimSuffix(lu.Note, " "+label), ", ")
		found := false
		for _, x := range ids {
			found = found || x == id
		}
		if !found {
			ids = append(ids, id)
		}
		note = strings.Join(ids, ", ") + " " + label
	}
	p.idx().Lines[lu.Line] = fmt.Sprintf("- Last updated: %s (%s)", date, note)
	return nil
}
