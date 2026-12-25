package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"text/template"
	"time"
)

const briefPlan = `# PLAN.md — brief fixture

- Last updated: 2026-12-20 (none)

## 2. Task list

### P1 Library (M1)

- [ ] **P1-01** Type system — deps: none — agent: ` + "`impl`" + `
  - Content:
    - Create ` + "`schema/coerce.go`" + `. CONTENT-MARKER
    - ref: read .ref/fastapi/fastapi/params.py, docs/reference/fastapi-core.md §2 and CLAUDE.md §5.2.
  - DoD: DOD-MARKER passes.
    - Second line of the DoD.
- [ ] **P1-02** Next — deps: P1-01 — agent: ` + "`docs`" + `
  - Content: Explain it.
  - DoD: Write it.
`

// newEnvCLI returns a cli rooted at a fresh temporary directory holding plan.
func newEnvCLI(t *testing.T, plan string) (c *cli, out, errw *bytes.Buffer, root string) {
	t.Helper()
	root = t.TempDir()
	if plan != "" {
		if err := os.WriteFile(filepath.Join(root, "PLAN.md"), []byte(plan), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, errw = &bytes.Buffer{}, &bytes.Buffer{}
	n := 0
	c = &cli{
		out: out, err: errw, in: strings.NewReader(""),
		now: func() time.Time {
			n++
			return time.Date(2026, 12, 25, 10, 0, n, 0, time.UTC)
		},
		getenv: func(k string) string {
			if k == "HARNESS_ROOT" {
				return root
			}
			return ""
		},
		getwd: func() (string, error) { return root, nil },
	}
	return c, out, errw, root
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBriefImpl(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)
	if code := c.run([]string{"brief", "P1-01", "--role", "impl", "--scope", "schema/**", "--scope", "docs/design/*.md"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	got := out.String()
	for _, want := range []string{
		"P1-01 in PLAN.md: Type system", "CONTENT-MARKER", "DOD-MARKER", "Second line of the DoD",
		filepath.Join(root, ".ref", "fastapi", "fastapi", "params.py"), // absolute reference path
		"docs/reference/fastapi-core.md", "CLAUDE.md §5.2",
		"`schema/**`", "`docs/design/*.md`", // scope
		root, // main working tree
		"Write the tests first",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("brief lacks %q\n%s", want, got)
		}
	}
	if !strings.Contains(got, `"impl"`) || !strings.Contains(got, `"P1-01"`) {
		t.Errorf("brief should tell the agent its report role/task:\n%s", got)
	}
	// Saved copy and scope sidecar.
	saved := readFile(t, filepath.Join(root, ".harness", "runs", "P1-01", "001-impl-brief.md"))
	if saved != got {
		t.Error("saved brief differs from stdout")
	}
	meta := readFile(t, filepath.Join(root, ".harness", "runs", "P1-01", "001-impl-brief.json"))
	if !strings.Contains(meta, "schema/**") {
		t.Errorf("sidecar lacks scope: %s", meta)
	}
	// A second brief gets the next number.
	out.Reset()
	if code := c.run([]string{"brief", "P1-01", "--role", "review"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	if _, err := os.Stat(filepath.Join(root, ".harness", "runs", "P1-01", "002-review-brief.md")); err != nil {
		t.Error(err)
	}
}

func TestBriefNoSave(t *testing.T) {
	c, out, _, root := newEnvCLI(t, briefPlan)
	if code := c.run([]string{"brief", "P1-02", "--role", "docs", "--no-save"}); code != 0 {
		t.Fatal(code)
	}
	if out.Len() == 0 {
		t.Error("nothing printed")
	}
	if _, err := os.Stat(filepath.Join(root, ".harness")); err == nil {
		t.Error("--no-save must not create .harness")
	}
}

// The review brief carries the DoD, references and the way to get the diff,
// and nothing of the implementer's conclusions.
func TestBriefReviewExcludesImplementerConclusions(t *testing.T) {
	c, out, errw, root := newEnvCLI(t, briefPlan)

	// An implementer report already recorded for the task.
	report := "done.\n```harness-report\n" + `{"task":"P1-01","role":"impl","status":"done","summary":"SECRET-IMPL-CONCLUSION all fixed",` +
		`"files_changed":["schema/IMPL-FILE-MARKER.go"],"tests":[{"cmd":"go test IMPL-CMD-MARKER","result":"pass"}],` +
		`"compat_notes":["IMPL-COMPAT-MARKER"],"decisions_needed":[],"followups":[]}` + "\n```\n"
	c.in = strings.NewReader(report)
	if code := c.run([]string{"report", "record"}); code != 0 {
		t.Fatalf("record: %d %s", code, errw)
	}
	out.Reset()
	if code := c.run([]string{"brief", "P1-01", "--role", "review"}); code != 0 {
		t.Fatalf("exit %d: %s", code, errw)
	}
	got := out.String()
	for _, want := range []string{"DOD-MARKER", "docs/reference/fastapi-core.md", "git diff", "Review of P1-01", "harness-report"} {
		if !strings.Contains(got, want) {
			t.Errorf("review brief lacks %q\n%s", want, got)
		}
	}
	for _, banned := range []string{"SECRET-IMPL-CONCLUSION", "IMPL-FILE-MARKER", "IMPL-CMD-MARKER", "IMPL-COMPAT-MARKER", "CONTENT-MARKER"} {
		if strings.Contains(got, banned) {
			t.Errorf("review brief must not contain %q\n%s", banned, got)
		}
	}
	// The same holds for the saved file.
	saved := readFile(t, filepath.Join(root, ".harness", "runs", "P1-01", "002-review-brief.md"))
	if strings.Contains(saved, "SECRET-IMPL-CONCLUSION") {
		t.Error("saved review brief leaks the implementer summary")
	}
}

func TestBriefAllRolesRender(t *testing.T) {
	for role, sub := range briefRoles {
		t.Run(role, func(t *testing.T) {
			c, out, errw, _ := newEnvCLI(t, briefPlan)
			if code := c.run([]string{"brief", "P1-01", "--role", role, "--no-save"}); code != 0 {
				t.Fatalf("exit %d: %s", code, errw)
			}
			if strings.Contains(out.String(), "<no value>") || strings.Contains(out.String(), "{{") {
				t.Errorf("unrendered template output:\n%s", out)
			}
			if !strings.Contains(out.String(), "P1-01") {
				t.Errorf("task ID missing (%s):\n%s", sub, out)
			}
		})
	}
}

func TestBriefErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"no role", []string{"brief", "P1-01"}, 2, "--role"},
		{"bad role", []string{"brief", "P1-01", "--role", "boss"}, 2, "--role"},
		{"no id", []string{"brief", "--role", "impl"}, 2, "task ID"},
		{"unknown task", []string{"brief", "P9-99", "--role", "impl"}, 1, "no task"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, errw, _ := newEnvCLI(t, briefPlan)
			if code := c.run(tt.args); code != tt.code || !strings.Contains(errw.String(), tt.msg) {
				t.Errorf("code=%d (want %d), stderr=%q (want %q)", code, tt.code, errw, tt.msg)
			}
		})
	}
}

func TestSplitTaskBody(t *testing.T) {
	p := ParsePlan(briefPlan)
	body, content, dod, refs := splitTaskBody(p, p.Task("P1-01"))
	if !strings.Contains(content, "CONTENT-MARKER") || strings.Contains(content, "DOD-MARKER") {
		t.Errorf("content = %q", content)
	}
	if !strings.HasPrefix(dod, "- DoD: DOD-MARKER") || !strings.Contains(dod, "Second line") {
		t.Errorf("dod = %q", dod)
	}
	if !strings.Contains(body, "CONTENT-MARKER") || !strings.Contains(body, "DOD-MARKER") {
		t.Errorf("body = %q", body)
	}
	want := []string{".ref/fastapi/fastapi/params.py", "docs/reference/fastapi-core.md", "CLAUDE.md §5.2"}
	if strings.Join(refs, "|") != strings.Join(want, "|") {
		t.Errorf("refs = %q, want %q", refs, want)
	}
}

// The review template cannot even reach the task body, content or scope: the
// data type has no such fields.
func TestReviewDataHasNoImplementerFields(t *testing.T) {
	rt := reflect.TypeOf(reviewData{})
	for _, banned := range []string{"Body", "Content", "Scope", "Deps", "TaskAgent", "Summary"} {
		if _, ok := rt.FieldByName(banned); ok {
			t.Errorf("reviewData must not have field %s", banned)
		}
	}
	tmpl, err := template.New("x").Parse("{{.Body}}")
	if err != nil {
		t.Fatal(err)
	}
	if err := tmpl.Execute(io.Discard, reviewData{}); err == nil {
		t.Error("a review template referencing .Body must fail to execute")
	}
	raw, err := templateFS.ReadFile("templates/review.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{".Body", ".Content", ".Scope"} {
		if strings.Contains(string(raw), banned) {
			t.Errorf("review template references %s", banned)
		}
	}
}
