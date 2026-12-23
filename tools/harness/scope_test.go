package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchGlob(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"schema/**", "schema/a.go", true},
		{"schema/**", "schema/sub/deep/a.go", true},
		{"schema/**", "schema", true},
		{"schema/**", "schemax/a.go", false},
		{"schema/", "schema/a.go", true},
		{"schema/", "schema", false},    // trailing slash: only what is below
		{"schema", "schema", true},      // no slash: the path itself ...
		{"schema", "schema/a.go", true}, // ... and everything below it
		{"schema", "schema/sub/a.go", true},
		{"schema", "schemas/a.go", false},
		{"schema/**", "schema", true},
		{"a/*/", "a/b/c.go", true},
		{"a/*/", "a/b", false},
		{"/", "a", false},
		{"schema/*.go", "schema/a.go", true},
		{"schema/*.go", "schema/sub/a.go", false},
		{"**/*_test.go", "a_test.go", true},
		{"**/*_test.go", "x/y/a_test.go", true},
		{"**/*_test.go", "x/y/a.go", false},
		{"tools/harness/**/*.go", "tools/harness/a.go", true},
		{"tools/harness/**/*.go", "tools/harness/t/u/a.go", true},
		{"tools/harness/**/*.go", "tools/harness/a.md", false},
		{"**", "any/thing", true},
		{"docs/**/README.md", "docs/README.md", true},
		{"./scripts/harness", "scripts/harness", true},
		{"scripts/harness", "scripts/harness2", false},
		{"a/**/b/**/c", "a/x/b/y/z/c", true},
		{"a/**/b/**/c", "a/x/c", false},
		{"[", "a", false}, // malformed patterns never match
	}
	for _, tt := range tests {
		if got := matchGlob(tt.pattern, tt.name); got != tt.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}

// gitRepo creates a temporary repository (with a PLAN.md, a .ref directory and a
// few source files, one commit) and returns a cli rooted at it.
func gitRepo(t *testing.T) (*cli, *strings.Builder, *strings.Builder, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	c, _, _, root := newEnvCLI(t, "# plan\n")
	outB, errB := &strings.Builder{}, &strings.Builder{}
	c.out, c.err = outB, errB
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root,
			"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(t, root, "schema/a.go", "package schema\n")
	write(t, root, "docs/x.md", "x\n")
	write(t, root, "dirty.go", "committed\n")
	write(t, root, ".gitignore", ".ref/\n.harness/\n")
	write(t, root, ".ref/fastapi/f.py", "ref\n")
	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	return c, outB, errB, root
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScopeCheck(t *testing.T) {
	tests := []struct {
		name       string
		preDirty   func(t *testing.T, root string) // before the snapshot
		change     func(t *testing.T, root string, git func(...string))
		allow      []string
		wantCode   int
		wantChange []string // substrings of the "changed:" lines (exact list)
		wantViol   []string // substrings of stderr
	}{
		{
			name:   "no changes",
			change: func(*testing.T, string, func(...string)) {},
			allow:  []string{"schema/**"},
		},
		{
			name: "changes inside the scope",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "schema/a.go", "package schema // edited\n")
				write(t, root, "schema/new_test.go", "package schema\n")
			},
			allow:      []string{"schema/**"},
			wantChange: []string{"schema/a.go", "schema/new_test.go"},
		},
		{
			name: "change outside the scope",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "schema/a.go", "edited\n")
				write(t, root, "docs/x.md", "edited\n")
			},
			allow:      []string{"schema/**"},
			wantCode:   1,
			wantChange: []string{"docs/x.md", "schema/a.go"},
			wantViol:   []string{"docs/x.md: outside the allowed scope"},
		},
		{
			name: "no allow list means only PLAN.md and .ref are protected",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "docs/x.md", "edited\n")
			},
			wantChange: []string{"docs/x.md"},
		},
		{
			name: "PLAN.md is always a violation, even when allowed",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "PLAN.md", "# edited\n")
			},
			allow:      []string{"**"},
			wantCode:   1,
			wantChange: []string{"PLAN.md"},
			wantViol:   []string{"PLAN.md"},
		},
		{
			name: ".ref change (ignored by git) is detected",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, ".ref/fastapi/f.py", "tampered, longer\n")
			},
			allow:    []string{"**"},
			wantCode: 1,
			wantViol: []string{".ref/"},
		},
		{
			name: "deleted file",
			change: func(t *testing.T, root string, _ func(...string)) {
				if err := os.Remove(filepath.Join(root, "docs/x.md")); err != nil {
					t.Fatal(err)
				}
			},
			allow:      []string{"schema/**"},
			wantCode:   1,
			wantChange: []string{"docs/x.md"},
			wantViol:   []string{"docs/x.md"},
		},
		{
			name: "files dirty before the snapshot are not blamed unless modified again",
			preDirty: func(t *testing.T, root string) {
				write(t, root, "dirty.go", "pre-existing edit\n")
				write(t, root, "untracked.txt", "u\n")
			},
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "schema/a.go", "edited\n")
			},
			allow:      []string{"schema/**"},
			wantChange: []string{"schema/a.go"},
		},
		{
			name: "a pre-dirty file modified again is reported",
			preDirty: func(t *testing.T, root string) {
				write(t, root, "dirty.go", "pre-existing edit\n")
			},
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "dirty.go", "second edit\n")
			},
			allow:      []string{"schema/**"},
			wantCode:   1,
			wantChange: []string{"dirty.go"},
			wantViol:   []string{"dirty.go"},
		},
		{
			name: "a change reverted to the snapshot state is not reported",
			change: func(t *testing.T, root string, _ func(...string)) {
				write(t, root, "docs/x.md", "temporary\n")
				write(t, root, "docs/x.md", "x\n")
			},
			allow: []string{"schema/**"},
		},
		{
			name: "changes committed after the snapshot are still seen",
			change: func(t *testing.T, root string, git func(...string)) {
				write(t, root, "docs/x.md", "committed later\n")
				write(t, root, "schema/b.go", "package schema\n")
				git("add", "-A")
				git("commit", "-q", "-m", "agent commit")
			},
			allow:      []string{"schema/**"},
			wantCode:   1,
			wantChange: []string{"docs/x.md", "schema/b.go"},
			wantViol:   []string{"docs/x.md"},
		},
		{
			name: "renames report both paths",
			change: func(t *testing.T, root string, git func(...string)) {
				git("mv", "docs/x.md", "docs/y.md")
			},
			allow:      []string{"docs/**"},
			wantChange: []string{"docs/x.md", "docs/y.md"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, out, errw, root := gitRepo(t)
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", root,
					"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, b)
				}
			}
			if tt.preDirty != nil {
				tt.preDirty(t, root)
			}
			if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 0 {
				t.Fatalf("snapshot: %d %s", code, errw)
			}
			tt.change(t, root, git)
			args := []string{"scope", "check", "P1-01"}
			for _, a := range tt.allow {
				args = append(args, "--allow", a)
			}
			out.Reset()
			errw.Reset()
			code := c.run(args)
			if code != tt.wantCode {
				t.Errorf("exit %d, want %d\nstdout: %s\nstderr: %s", code, tt.wantCode, out, errw)
			}
			var gotChanged []string
			for _, l := range strings.Split(out.String(), "\n") {
				if p, ok := strings.CutPrefix(l, "  changed: "); ok {
					gotChanged = append(gotChanged, p)
				}
			}
			if strings.Join(gotChanged, ",") != strings.Join(tt.wantChange, ",") {
				t.Errorf("changed = %v, want %v\n%s", gotChanged, tt.wantChange, out)
			}
			for _, v := range tt.wantViol {
				if !strings.Contains(errw.String(), v) {
					t.Errorf("stderr lacks %q: %s", v, errw)
				}
			}
			if tt.wantCode == 0 && errw.Len() != 0 {
				t.Errorf("unexpected stderr: %s", errw)
			}
			// Results are stored next to the snapshot, and .harness itself is never blamed.
			if _, err := os.Stat(filepath.Join(root, ".harness", "runs", "P1-01", "scope-snapshot-001.json")); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(filepath.Join(root, ".harness", "runs", "P1-01", "scope-check-001.json")); err != nil {
				t.Error(err)
			}
		})
	}
}

// .harness is not git-ignored in this repository layout; it must still never count.
func TestScopeIgnoresHarnessDir(t *testing.T) {
	c, out, errw, root := gitRepo(t)
	write(t, root, ".gitignore", "") // un-ignore .harness
	if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 0 {
		t.Fatal(errw)
	}
	write(t, root, "schema/a.go", "edited\n")
	out.Reset()
	if code := c.run([]string{"scope", "check", "P1-01", "--allow", "schema/**"}); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errw)
	}
	if strings.Contains(out.String(), ".harness") {
		t.Errorf(".harness must not be reported:\n%s", out)
	}
}

func TestScopeUsesBriefScope(t *testing.T) {
	c, out, errw, root := gitRepo(t)
	write(t, root, "PLAN.md", briefPlan)
	if code := c.run([]string{"brief", "P1-01", "--role", "impl", "--scope", "schema/**"}); code != 0 {
		t.Fatalf("brief: %d %s", code, errw)
	}
	// PLAN.md was modified by the test setup itself; snapshot after that.
	if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 0 {
		t.Fatal(errw)
	}
	write(t, root, "schema/a.go", "edited\n")
	write(t, root, "docs/x.md", "edited\n")
	out.Reset()
	errw.Reset()
	if code := c.run([]string{"scope", "check", "P1-01"}); code != 1 {
		t.Fatalf("exit %d: %s%s", code, out, errw)
	}
	if !strings.Contains(errw.String(), "docs/x.md: outside the allowed scope") || strings.Contains(errw.String(), "schema/a.go") {
		t.Errorf("stderr: %s", errw)
	}
}

func TestScopeErrors(t *testing.T) {
	c, _, errw, _ := gitRepo(t)
	tests := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"scope"}, 2, "usage"},
		{[]string{"scope", "bogus"}, 2, "unknown"},
		{[]string{"scope", "snapshot"}, 2, "task ID"},
		{[]string{"scope", "check", "P1-01"}, 1, "no snapshot"},
	}
	for _, tt := range tests {
		errw.Reset()
		if code := c.run(tt.args); code != tt.code || !strings.Contains(errw.String(), tt.msg) {
			t.Errorf("%v: code=%d stderr=%q", tt.args, code, errw)
		}
	}
}

func TestScopeNotAGitRepo(t *testing.T) {
	c, _, errw, _ := newEnvCLI(t, "# plan\n")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(c.getenv("HARNESS_ROOT")))
	if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 1 || !strings.Contains(errw.String(), "git") {
		t.Errorf("code=%d stderr=%q", code, errw)
	}
}

func FuzzMatchGlob(f *testing.F) {
	for _, seed := range [][2]string{
		{"schema/**", "schema/a.go"}, {"**/*_test.go", "x/a_test.go"}, {"a/**/b/**/c", "a/x/b/c"}, {"schema/", "schema/a"},
		{"[", "a"}, {"", ""}, {"**", "x/y"}, {"./a", "/a"}, {"a//b", "a/b"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, pattern, name string) {
		matchGlob(pattern, name) // must not panic
		if !matchGlob("**", name) {
			t.Fatalf("** must match %q", name)
		}
		// "dir" covers "dir/..." too ("." is excluded: "./x" is normalized to "x").
		if !strings.ContainsAny(pattern, "*?[\\/") && pattern != "" && pattern != "." && !matchGlob(pattern, pattern+"/x") {
			t.Fatalf("%q should match %q", pattern, pattern+"/x")
		}
	})
}

func TestScopeSymlinkRetarget(t *testing.T) {
	c, out, errw, root := gitRepo(t)
	link := filepath.Join(root, "docs", "link")
	if err := os.Symlink("missing-a", link); err != nil { // a broken link
		t.Skip("symlinks unavailable:", err)
	}
	if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 0 {
		t.Fatal(errw)
	}
	// Unchanged: not reported.
	out.Reset()
	if code := c.run([]string{"scope", "check", "P1-01", "--allow", "schema/**"}); code != 0 {
		t.Fatalf("unchanged link reported: %s%s", out, errw)
	}
	// Retargeting a broken link to another broken target must be noticed.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing-b", link); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errw.Reset()
	if code := c.run([]string{"scope", "check", "P1-01", "--allow", "schema/**"}); code != 1 || !strings.Contains(out.String(), "changed: docs/link") {
		t.Errorf("retargeted link not detected: code=%d\n%s%s", code, out, errw)
	}
	// A link is hashed by its target string, as git stores it.
	want, err := gitStdin(root, "missing-b", "hash-object", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	if got := worktreeBlob(root, "docs/link"); got != strings.TrimSpace(string(want)) {
		t.Errorf("worktreeBlob = %q, want the hash of the link target string %q", got, want)
	}
}

// A committed symlink that is untouched must compare equal to its committed blob.
func TestScopeCommittedSymlinkUnchanged(t *testing.T) {
	_, _, _, root := gitRepo(t)
	if err := os.Symlink("a.go", filepath.Join(root, "schema", "alias.go")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "link"}} {
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
	}
	if got, want := worktreeBlob(root, "schema/alias.go"), blobAt(root, "HEAD", "schema/alias.go"); got != want {
		t.Errorf("worktree blob %s != committed blob %s", got, want)
	}
}

func TestScopeRoleScopes(t *testing.T) {
	c, out, errw, root := gitRepo(t)
	write(t, root, "PLAN.md", briefPlan)
	// impl declares schema/**; a later docs brief declares nothing.
	for _, args := range [][]string{
		{"brief", "P1-01", "--role", "impl", "--scope", "schema/**"},
		{"brief", "P1-01", "--role", "docs"},
	} {
		if code := c.run(args); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errw)
		}
	}
	if code := c.run([]string{"scope", "snapshot", "P1-01"}); code != 0 {
		t.Fatal(errw)
	}
	write(t, root, "docs/x.md", "edited\n")
	write(t, root, "schema/a.go", "edited\n")

	check := func(args ...string) (int, string) {
		out.Reset()
		errw.Reset()
		code := c.run(append([]string{"scope", "check", "P1-01"}, args...))
		return code, errw.String()
	}
	// The docs role has no scope: impl's scope must not apply to it.
	if code, e := check("--role", "docs"); code != 0 {
		t.Errorf("docs role: code=%d %s", code, e)
	}
	// The impl role sees its own scope.
	if code, e := check("--role", "impl"); code != 1 || !strings.Contains(e, "docs/x.md") || strings.Contains(e, "schema/a.go") {
		t.Errorf("impl role: code=%d %s", code, e)
	}
	// Without --role: the newest brief that declared any scope (impl), as before.
	if code, e := check(); code != 1 || !strings.Contains(e, "docs/x.md") {
		t.Errorf("no role: code=%d %s", code, e)
	}
}

func TestBriefConcurrentNumbering(t *testing.T) {
	const n = 40
	c, _, _, root := newEnvCLI(t, briefPlan)
	roles := []string{"impl", "review", "docs", "test"}
	done := make(chan error, n)
	for i := range n {
		go func() {
			// Each goroutine has its own cli (and buffers); they share the directory.
			cc, _, errw, _ := newEnvCLI(t, "")
			cc.getenv = c.getenv
			cc.getwd = c.getwd
			if code := cc.run([]string{"brief", "P1-01", "--role", roles[i%len(roles)], "--scope", "schema/**"}); code != 0 {
				done <- fmt.Errorf("exit %d: %s", code, errw)
				return
			}
			done <- nil
		}()
	}
	for range n {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	runs, err := listRuns(root, "P1-01")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]int{}
	for _, r := range runs {
		if r.Kind == "brief.md" {
			seen[r.Seq]++
		}
	}
	if len(seen) != n {
		t.Errorf("got %d distinct briefs, want %d: %v", len(seen), n, seen)
	}
	for seq, k := range seen {
		if k != 1 {
			t.Errorf("number %03d used %d times", seq, k)
		}
	}
	for _, r := range runs {
		if r.Kind == "brief.md" {
			// Every brief has its sidecar with the scope (never a scope-less window).
			meta := readFile(t, filepath.Join(runDir(root, "P1-01"), strings.TrimSuffix(r.Name, ".md")+".json"))
			if !strings.Contains(meta, "schema/**") {
				t.Errorf("%s: sidecar without scope: %s", r.Name, meta)
			}
		}
	}
	ents, _ := os.ReadDir(runDir(root, "P1-01"))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".seq") || strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("leftover file %s", e.Name())
		}
	}
}

func TestCreateCountedConcurrent(t *testing.T) {
	dir := t.TempDir()
	const n = 30
	done := make(chan string, n)
	for range n {
		go func() {
			p, err := createCounted(dir, "scope-check-", ".json", []byte("{}"))
			if err != nil {
				t.Error(err)
			}
			done <- p
		}()
	}
	seen := map[string]bool{}
	for range n {
		seen[<-done] = true
	}
	if len(seen) != n {
		t.Errorf("distinct files = %d, want %d", len(seen), n)
	}
}

func TestRootDirInLinkedWorktree(t *testing.T) {
	c, _, errw, main := gitRepo(t)
	write(t, main, "PLAN.md", briefPlan)
	g := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", main, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
	}
	g("add", "-A")
	g("commit", "-q", "-m", "plan")
	wt := filepath.Join(t.TempDir(), "wt")
	g("worktree", "add", "-q", "-b", "feature", wt)

	// A cli started inside the linked worktree, without HARNESS_ROOT.
	wc := &cli{out: &strings.Builder{}, err: errw, in: strings.NewReader(""), now: c.now,
		getenv: func(string) string { return "" },
		getwd:  func() (string, error) { return filepath.Join(wt, "schema"), nil }}
	got, err := wc.rootDir()
	if err != nil {
		t.Fatal(err)
	}
	if !sameDir(t, got, main) {
		t.Fatalf("rootDir = %s, want the main working tree %s", got, main)
	}

	// brief run from the worktree: .ref absolute path and .harness are the main tree's.
	var out strings.Builder
	wc.out = &out
	wc.getwd = func() (string, error) { return wt, nil }
	if code := wc.run([]string{"brief", "P1-01", "--role", "impl"}); code != 0 {
		t.Fatalf("brief: %d %s", code, errw)
	}
	mainResolved, _ := filepath.EvalSymlinks(main)
	if !strings.Contains(out.String(), filepath.Join(mainResolved, ".ref")) && !strings.Contains(out.String(), filepath.Join(main, ".ref")) {
		t.Errorf("brief does not point to the main tree's .ref:\n%s", out.String())
	}
	if strings.Contains(out.String(), wt) {
		t.Errorf("brief mentions the worktree path %s", wt)
	}
	if _, err := os.Stat(filepath.Join(main, ".harness", "runs", "P1-01", "001-impl-brief.md")); err != nil {
		t.Errorf("brief not saved under the main tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, ".harness")); err == nil {
		t.Error(".harness created inside the worktree")
	}

	// HARNESS_ROOT still wins.
	wc.getenv = func(k string) string {
		if k == "HARNESS_ROOT" {
			return "/explicit"
		}
		return ""
	}
	if got, _ := wc.rootDir(); got != "/explicit" {
		t.Errorf("HARNESS_ROOT ignored: %s", got)
	}
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	return ra == rb
}
