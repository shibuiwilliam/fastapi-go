package main

import (
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// "plan split": turn a single-file PLAN.md into the index and the files below
// docs/plan/ (docs/design/doc-structure.md section 5.2). The result is verified
// before anything is written: the tasks (with their bodies), decisions, questions,
// risks, the progress summary, the milestones and every other line of the old
// plan must be in the new files.

const planDir = "docs/plan"

var phaseHeadingRe = regexp.MustCompile(`^### ([A-Z]+\d*) (.+)$`)

// splitFile is one file of the result.
type splitFile struct {
	Path string
	Text string
}

// splitPlan computes the files of the split layout (the index first) from a
// single-file plan, or explains why it cannot.
func splitPlan(p *Plan) ([]splitFile, error) {
	if p.Split {
		return nil, errors.New("the plan is already split")
	}
	if len(p.Files) > 1 {
		return nil, fmt.Errorf("there are task files next to %s that it does not link (%s): remove or link them first", p.idxPath, p.Files[1].Path)
	}
	if len(p.Tasks) == 0 {
		return nil, errors.New("no tasks to split")
	}
	lines := p.idx().Lines
	type sect struct {
		key        string
		head, s, e int
	}
	var sects []sect
	for _, key := range []string{"Task list", "Decision log", "Open Questions"} {
		s, e, ok := p.sectionRange(key)
		if !ok {
			return nil, fmt.Errorf("the %q section is missing", key)
		}
		sects = append(sects, sect{key, s - 1, s, e})
	}
	order := append([]sect(nil), sects...)
	sort.Slice(order, func(i, j int) bool { return order[i].head < order[j].head })
	for i := 1; i < len(order); i++ {
		if order[i].head == order[i-1].head {
			return nil, fmt.Errorf("the sections %q and %q are the same heading (line %d)", order[i-1].key, order[i].key, order[i].head+1)
		}
	}

	indexRef := "../../" + p.idxPath
	intro := "Index: [`" + p.idxPath + "`](" + indexRef + ")."
	var files []splitFile
	replacement := map[string][]string{}

	// Tasks: one file per phase.
	{
		t := sects[0]
		var heads []int
		for i := t.s; i < t.e; i++ {
			if strings.HasPrefix(lines[i], "### ") {
				heads = append(heads, i)
			}
		}
		if len(heads) == 0 {
			return nil, errors.New("no \"### <Phase> ...\" headings in the \"Task list\" section")
		}
		var pre []string
		pre = append(pre, trimBlock(lines[t.s:heads[0]])...)
		table := []string{"| Phase | Name | File |", "|---|---|---|"}
		seen := map[string]bool{}
		for k, h := range heads {
			m := phaseHeadingRe.FindStringSubmatch(lines[h])
			if m == nil {
				return nil, fmt.Errorf("%s:%d: heading %q is not \"### <Phase> <name>\"", p.idxPath, h+1, lines[h])
			}
			phase, name := m[1], m[2]
			if seen[phase] {
				return nil, fmt.Errorf("%s:%d: phase %s appears twice", p.idxPath, h+1, phase)
			}
			seen[phase] = true
			end := t.e
			if k+1 < len(heads) {
				end = heads[k+1]
			}
			body := trimBlock(lines[h+1 : end])
			if n := len(body); n > 0 && body[n-1] == "---" {
				body = trimBlock(body[:n-1])
			}
			path := planDir + "/tasks-" + phase + ".md"
			text := "# " + strings.TrimPrefix(lines[h], "### ") + "\n\n" +
				intro + " Format and operating rules: `CLAUDE.md` §13. Only the orchestrator edits this file.\n\n" +
				strings.Join(body, "\n") + "\n"
			files = append(files, splitFile{path, text})
			table = append(table, fmt.Sprintf("| %s | %s | [`%s`](%s) |", phase, name, path, path))
		}
		var rep []string
		if len(pre) > 0 {
			rep = append(rep, pre...)
			rep = append(rep, "")
		}
		replacement[t.key] = append(rep, table...)
	}

	// Decision log.
	{
		d := sects[1]
		body := trimBlock(lines[d.s:d.e])
		if n := len(body); n > 0 && body[n-1] == "---" {
			body = trimBlock(body[:n-1])
		}
		path := planDir + "/decisions.md"
		files = append(files, splitFile{path, "# Decision log\n\n" + intro + " Append-only (never rewrite the Decision text of an existing row).\n\n" + strings.Join(body, "\n") + "\n"})
		first := "D-001"
		if len(p.Decisions) > 0 {
			first = p.Decisions[0].ID
		}
		replacement[d.key] = []string{fmt.Sprintf("[`%s`](%s) (from %s; append-only)", path, path, first)}
	}

	// Open Questions / Risks: the sub-headings become sections of their own file.
	{
		r := sects[2]
		body := trimBlock(lines[r.s:r.e])
		if n := len(body); n > 0 && body[n-1] == "---" {
			body = trimBlock(body[:n-1])
		}
		for i, l := range body {
			if strings.HasPrefix(l, "### ") {
				body[i] = l[1:]
			}
		}
		path := planDir + "/risks.md"
		files = append(files, splitFile{path, "# Open Questions / Risks\n\n" + intro + "\n\n" + strings.Join(body, "\n") + "\n"})
		replacement[r.key] = []string{fmt.Sprintf("[`%s`](%s)", path, path)}
	}

	// The index: everything outside the three sections stays, in place.
	var out []string
	pos := 0
	for _, sc := range order {
		out = append(out, lines[pos:sc.head]...)
		out = append(out, lines[sc.head], "")
		out = append(out, replacement[sc.key]...)
		if last := trimBlock(lines[sc.s:sc.e]); len(last) > 0 && last[len(last)-1] == "---" {
			out = append(out, "", "---")
		}
		if sc.e < len(lines) {
			out = append(out, "")
		}
		pos = sc.e
	}
	out = append(out, lines[pos:]...)
	index := strings.Join(out, "\n") + "\n"
	files = append([]splitFile{{p.idxPath, index}}, files...)

	if err := verifySplit(p, files); err != nil {
		return nil, fmt.Errorf("self-check failed, nothing is written: %w", err)
	}
	return files, nil
}

// trimBlock drops the blank lines at both ends.
func trimBlock(ls []string) []string {
	for len(ls) > 0 && strings.TrimSpace(ls[0]) == "" {
		ls = ls[1:]
	}
	for len(ls) > 0 && strings.TrimSpace(ls[len(ls)-1]) == "" {
		ls = ls[:len(ls)-1]
	}
	return append([]string(nil), ls...)
}

// normalizeHeading drops the "#" marks of a heading line, so that a heading moved
// to another level still counts as the same line.
func normalizeHeading(l string) string {
	if strings.HasPrefix(l, "#") {
		return strings.TrimLeft(strings.TrimLeft(l, "#"), " ")
	}
	return l
}

// verifySplit checks that the files are the old plan, rearranged.
func verifySplit(old *Plan, files []splitFile) error {
	texts := map[string]string{}
	var all []string
	for _, f := range files {
		texts[f.Path] = f.Text
		all = append(all, strings.Split(f.Text, "\n")...)
	}
	q := ParsePlanFS(old.idxPath, texts[old.idxPath], mapFS(texts))
	if !q.Split {
		return errors.New("the new index has no phase table")
	}

	// Tasks: same IDs in the same order, same text (the line and its body).
	if len(q.Tasks) != len(old.Tasks) {
		return fmt.Errorf("%d tasks before, %d after", len(old.Tasks), len(q.Tasks))
	}
	for i, t := range old.Tasks {
		n := q.Tasks[i]
		if n.ID != t.ID || strings.Join(n.File.Lines[n.Line:n.End], "\n") != strings.Join(t.File.Lines[t.Line:t.End], "\n") {
			return fmt.Errorf("task %s differs after the split", t.ID)
		}
	}
	// Decisions, questions, risks: same rows.
	if len(q.Decisions) != len(old.Decisions) || len(q.Questions) != len(old.Questions) || len(q.Risks) != len(old.Risks) {
		return fmt.Errorf("decisions/questions/risks: %d/%d/%d before, %d/%d/%d after",
			len(old.Decisions), len(old.Questions), len(old.Risks), len(q.Decisions), len(q.Questions), len(q.Risks))
	}
	for i, d := range old.Decisions {
		if n := q.Decisions[i]; n.ID != d.ID || n.Date != d.Date || n.Decision != d.Decision || n.Rationale != d.Rationale {
			return fmt.Errorf("decision %s differs after the split", d.ID)
		}
	}
	for i, x := range old.Questions {
		if n := q.Questions[i]; *n != (Question{ID: x.ID, Text: x.Text, When: x.When, Policy: x.Policy, Line: n.Line, File: n.File}) {
			return fmt.Errorf("question %s differs after the split", x.ID)
		}
	}
	for i, x := range old.Risks {
		if n := q.Risks[i]; *n != (Risk{ID: x.ID, Text: x.Text, Impact: x.Impact, Mitigation: x.Mitigation, Line: n.Line, File: n.File}) {
			return fmt.Errorf("risk %s differs after the split", x.ID)
		}
	}
	// The index keeps the summary, the milestones and the header.
	oldL, newL := old.idx().Lines, q.idx().Lines
	if len(q.Summary) != len(old.Summary) || len(q.Milestones) != len(old.Milestones) {
		return errors.New("the progress summary or the milestones changed")
	}
	for i, r := range old.Summary {
		if newL[q.Summary[i].Line] != oldL[r.Line] {
			return fmt.Errorf("progress summary row %s changed", r.Phase)
		}
	}
	for i, m := range old.Milestones {
		if newL[q.Milestones[i].Line] != oldL[m.Line] {
			return fmt.Errorf("milestone %s changed", m.ID)
		}
	}
	if (old.LastUpdated == nil) != (q.LastUpdated == nil) || old.LastUpdated != nil && newL[q.LastUpdated.Line] != oldL[old.LastUpdated.Line] {
		return errors.New("the Last updated line changed")
	}
	// Every other line survives somewhere.
	have := map[string]bool{}
	for _, l := range all {
		have[normalizeHeading(l)] = true
	}
	for i, l := range oldL {
		if strings.TrimSpace(l) == "" || l == "---" || have[normalizeHeading(l)] {
			continue
		}
		return fmt.Errorf("line %d of %s is lost: %s", i+1, old.idxPath, truncate(l, 80))
	}
	// And the result must be at least as clean as the original.
	if before, after := errorCount(old.Lint()), errorCount(q.Lint()); after > before {
		return fmt.Errorf("the split plan has %d lint error(s) (the original had %d): %s", after, before, firstError(q.Lint()))
	}
	return nil
}

func firstError(issues []Issue) string {
	for _, i := range issues {
		if !i.Warning {
			return i.String()
		}
	}
	return ""
}

func (c *cli) planSplit(args []string) int {
	f := c.newFlags("split")
	dry := f.Bool("dry-run", false, "print the files and their sizes instead of writing")
	pos, ok := f.parse(args)
	if !ok || len(pos) > 0 {
		return c.usageErr("split takes no positional arguments")
	}
	p, path, ok := c.loadPlan(*f.plan)
	if !ok {
		return 1
	}
	files, err := splitPlan(p)
	if err != nil {
		fmt.Fprintf(c.err, "harness plan split: %v\n", err)
		return 1
	}
	for _, sf := range files {
		verb := "write"
		if *dry {
			verb = "would write"
		}
		fmt.Fprintf(c.out, "%s %s (%d lines)\n", verb, sf.Path, strings.Count(sf.Text, "\n"))
	}
	if *dry {
		return 0
	}
	root := filepath.Dir(path)
	for _, sf := range files[1:] {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(sf.Path))); err == nil {
			fmt.Fprintf(c.err, "harness plan split: %s already exists; refusing to overwrite it\n", sf.Path)
			return 1
		}
	}
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(pathpkg.Dir(files[1].Path))), 0o755); err != nil {
		fmt.Fprintf(c.err, "harness plan split: %v\n", err)
		return 1
	}
	var created []string
	// The new files first, the index last: a failure leaves the old PLAN.md in place.
	for i := 1; i <= len(files); i++ {
		sf := files[i%len(files)]
		target := filepath.Join(root, filepath.FromSlash(sf.Path))
		if err := c.writeFile(target, []byte(sf.Text)); err != nil {
			for _, x := range created {
				_ = os.Remove(x)
			}
			fmt.Fprintf(c.err, "harness plan split: %v; removed the %d file(s) created before the failure\n", err, len(created))
			return 1
		}
		if i < len(files) {
			created = append(created, target)
		}
	}
	return 0
}
