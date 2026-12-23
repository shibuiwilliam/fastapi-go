package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const scopeUsage = `usage: harness scope <command> [flags]

commands:
  snapshot <ID>                       record the git state (HEAD, changed files and their hashes)
                                      in .harness/runs/<ID>/scope-snapshot-NNN.json
  check <ID> [--allow GLOB]... [--role R] [--json] [--files PATH]... [--reported]
                                      list the files changed since the latest snapshot and report
                                      violations (exit 1): changes outside the allowed globs, and
                                      any change to PLAN.md, docs/plan/ or .ref/
                                      --files PATH / --reported check only the named files (or the
                                      files_changed of the latest recorded report of the task)
                                      instead of the whole tree: no snapshot is needed and what other
                                      agents changed meanwhile is ignored (this is what the
                                      SubagentStop gate does)

Globs are slash-separated paths relative to the repository root; "**" matches any number
of directories; "dir" matches the directory's contents, "dir/" only what is below it. Without
--allow, the scope declared by the newest brief of the task is used (see "harness brief
--scope"; with --role R, only briefs of that role count and one without scope means no scope);
with no scope at all, only PLAN.md, docs/plan/ and .ref/ are protected.
`

// scopeSnapshot is the content of scope-snapshot-NNN.json.
type scopeSnapshot struct {
	Task      string            `json:"task"`
	Time      string            `json:"time"`
	Head      string            `json:"head"`
	Dirty     map[string]string `json:"dirty"`      // changed path -> blob id, or "absent"
	RefDigest string            `json:"ref_digest"` // fingerprint of the .ref/ tree
}

// scopeResult is the content of scope-check-NNN.json.
type scopeResult struct {
	Task       string   `json:"task"`
	Time       string   `json:"time"`
	Snapshot   string   `json:"snapshot"`
	Allow      []string `json:"allow"`
	Changed    []string `json:"changed"`
	Violations []string `json:"violations"`
}

const absent = "absent"

// git runs git in dir and returns its stdout.
func git(dir string, args ...string) ([]byte, error) {
	return gitStdin(dir, "", args...)
}

// gitStdin is git with the given standard input.
func gitStdin(dir, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// gitHead returns the HEAD commit, or "" in a repository without commits.
func gitHead(dir string) string {
	out, err := git(dir, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ignoredPath reports whether the harness's own state directory contains p.
func ignoredPath(p string) bool {
	return p == ".harness" || strings.HasPrefix(p, ".harness/")
}

// dirtyPaths lists the paths with uncommitted changes (including untracked files).
func dirtyPaths(dir string) ([]string, error) {
	out, err := git(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	entries := strings.Split(string(out), "\x00")
	var paths []string
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		paths = append(paths, e[3:])
		if e[0] == 'R' || e[0] == 'C' || e[1] == 'R' || e[1] == 'C' {
			i++ // the next entry is the original path
			if i < len(entries) && entries[i] != "" {
				paths = append(paths, entries[i])
			}
		}
	}
	var keep []string
	for _, p := range paths {
		if !ignoredPath(p) {
			keep = append(keep, p)
		}
	}
	return keep, nil
}

// blobAt returns the blob id of path in commit, or absent.
func blobAt(dir, commit, p string) string {
	if commit == "" {
		return absent
	}
	out, err := git(dir, "rev-parse", "--verify", "-q", commit+":"+p)
	if err != nil {
		return absent
	}
	return strings.TrimSpace(string(out))
}

// worktreeBlob returns the blob id of the working tree entry, or absent. A
// symbolic link is hashed by its target string (what git stores), never by the
// content it points to, so a retargeted or broken link is noticed.
func worktreeBlob(dir, p string) string {
	full := filepath.Join(dir, filepath.FromSlash(p))
	fi, err := os.Lstat(full)
	if err != nil {
		return absent
	}
	if fi.IsDir() {
		return "dir"
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		if err != nil {
			return "unreadable"
		}
		out, err := gitStdin(dir, target, "hash-object", "--stdin")
		if err != nil {
			return "unreadable"
		}
		return strings.TrimSpace(string(out))
	}
	out, err := git(dir, "hash-object", "--", p)
	if err != nil {
		return "unreadable"
	}
	return strings.TrimSpace(string(out))
}

// refDigest fingerprints the .ref/ tree from file names, sizes and mtimes.
func refDigest(root string) string {
	base := filepath.Join(root, ".ref")
	if _, err := os.Stat(base); err != nil {
		return ""
	}
	h := sha256.New()
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // unreadable entries are simply left out
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil //nolint:nilerr // vanished entries are simply left out
		}
		rel, _ := filepath.Rel(base, p)
		fmt.Fprintf(h, "%s\x00%d\x00%d\n", filepath.ToSlash(rel), fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

func (c *cli) scopeCmd(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.err, scopeUsage)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(c.out, scopeUsage)
		return 0
	case "snapshot":
		return c.scopeSnapshot(args[1:])
	case "check":
		return c.scopeCheck(args[1:])
	}
	fmt.Fprintf(c.err, "harness scope: unknown command %q\n\n%s", args[0], scopeUsage)
	return 2
}

// scopeFileSeq returns the next NNN for files named scope-<kind>-NNN.json.
func scopeFileSeq(dir, kind string) (next int, latest string) {
	ents, _ := os.ReadDir(dir)
	prefix := "scope-" + kind + "-"
	highest := 0
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, prefix) || !strings.HasSuffix(n, ".json") {
			continue
		}
		if v, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(n, prefix), ".json")); err == nil && v > highest {
			highest, latest = v, n
		}
	}
	return highest + 1, latest
}

func (c *cli) scopeSnapshot(args []string) int {
	f := c.newCmdFlags("scope snapshot")
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) != 1 || !taskIDRe.MatchString(pos[0]) {
		return c.cmdErr("scope snapshot", "exactly one task ID is required")
	}
	id := pos[0]
	root, err := c.rootDir()
	if err != nil {
		return c.failf("scope snapshot", "%v", err)
	}
	snap := scopeSnapshot{Task: id, Time: c.now().Format("2006-01-02T15:04:05Z07:00"), Head: gitHead(root),
		Dirty: map[string]string{}, RefDigest: refDigest(root)}
	paths, err := dirtyPaths(root)
	if err != nil {
		return c.failf("scope snapshot", "%v", err)
	}
	for _, p := range paths {
		snap.Dirty[p] = worktreeBlob(root, p)
	}
	dir := runDir(root, id)
	data, _ := json.MarshalIndent(snap, "", "  ")
	path, err := createCounted(dir, "scope-snapshot-", ".json", append(data, '\n'))
	if err != nil {
		return c.failf("scope snapshot", "%v", err)
	}
	fmt.Fprintf(c.out, "snapshot %s: HEAD %s, %d changed file(s) -> %s\n", id, shortHash(snap.Head), len(snap.Dirty), path)
	return 0
}

func shortHash(h string) string {
	if h == "" {
		return "(no commits)"
	}
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func (c *cli) scopeCheck(args []string) int {
	f := c.newCmdFlags("scope check")
	var allow stringList
	f.Var(&allow, "allow", "allowed glob (repeatable)")
	asJSON := f.Bool("json", false, "JSON output")
	role := f.String("role", "", "use the scope of the newest brief of this role (default: newest brief with a scope)")
	var files stringList
	f.Var(&files, "files", "check only this file (repeatable); see the usage text")
	reported := f.Bool("reported", false, "check only the files_changed of the latest recorded report of the task")
	pos, ok := f.parse(args)
	if !ok {
		return 2
	}
	if len(pos) != 1 || !taskIDRe.MatchString(pos[0]) {
		return c.cmdErr("scope check", "exactly one task ID is required")
	}
	id := pos[0]
	root, err := c.rootDir()
	if err != nil {
		return c.failf("scope check", "%v", err)
	}
	dir := runDir(root, id)
	if *reported {
		fc, err := latestReportedFiles(root, id, *role)
		if err != nil {
			return c.failf("scope check", "%v", err)
		}
		files = append(files, fc...)
	}
	if *reported || len(files) > 0 {
		if len(allow) == 0 {
			allow = latestScope(root, id, *role)
		}
		return c.scopeCheckFiles(root, id, files, allow, *asJSON)
	}
	_, latest := scopeFileSeq(dir, "snapshot")
	if latest == "" {
		return c.failf("scope check", "no snapshot for %s (run \"harness scope snapshot %s\" first)", id, id)
	}
	data, err := os.ReadFile(filepath.Join(dir, latest))
	if err != nil {
		return c.failf("scope check", "%v", err)
	}
	var snap scopeSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return c.failf("scope check", "%s: %v", latest, err)
	}
	if len(allow) == 0 {
		allow = latestScope(root, id, *role)
	}

	changed, err := changedSince(root, &snap)
	if err != nil {
		return c.failf("scope check", "%v", err)
	}
	res := scopeResult{Task: id, Time: c.now().Format("2006-01-02T15:04:05Z07:00"), Snapshot: latest,
		Allow: nonNil(allow), Changed: nonNil(changed), Violations: []string{}}
	for _, p := range changed {
		switch {
		case kindOfRel(p) == "PLAN.md":
			res.Violations = append(res.Violations, p+": only the orchestrator may edit the plan (PLAN.md and docs/plan/)")
		case p == ".ref" || strings.HasPrefix(p, ".ref/"):
			res.Violations = append(res.Violations, p+": .ref/ is read-only")
		case len(allow) > 0 && !matchAny(allow, p):
			res.Violations = append(res.Violations, p+": outside the allowed scope")
		}
	}
	if snap.RefDigest != refDigest(root) {
		res.Violations = append(res.Violations, ".ref/: the reference tree changed since the snapshot (read-only)")
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	if _, err := createCounted(dir, "scope-check-", ".json", append(out, '\n')); err != nil {
		return c.failf("scope check", "%v", err)
	}
	if *asJSON {
		c.writeJSON(res)
	} else {
		fmt.Fprintf(c.out, "scope %s: %d file(s) changed since %s\n", id, len(changed), latest)
		for _, p := range changed {
			fmt.Fprintf(c.out, "  changed: %s\n", p)
		}
		if len(allow) > 0 {
			fmt.Fprintf(c.out, "allowed: %s\n", strings.Join(allow, ", "))
		}
	}
	if len(res.Violations) > 0 {
		fmt.Fprintf(c.err, "harness scope check: %d violation(s) for %s:\n", len(res.Violations), id)
		for _, v := range res.Violations {
			fmt.Fprintf(c.err, "  - %s\n", v)
		}
		return 1
	}
	if !*asJSON {
		fmt.Fprintln(c.out, "ok")
	}
	return 0
}

// normalizeReported turns the paths of a report's files_changed into clean,
// slash-separated paths relative to the repository: absolute paths are made
// relative to the root they are in (the deepest one if several match), "./" and
// ".." are resolved, duplicates are dropped. Paths outside the repository (and
// empty ones) cannot be judged and are left out.
func normalizeReported(files, roots []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		var rel string
		if filepath.IsAbs(f) {
			best, found := "", false
			for _, r := range roots {
				if rr, ok := relToRoot(filepath.Clean(f), r); ok && rr != "." && (!found || len(rr) < len(best)) {
					best, found = rr, true
				}
			}
			if !found {
				continue
			}
			rel = best
		} else {
			rel = pathpkg.Clean(filepath.ToSlash(f))
			if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
				continue
			}
		}
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	return out
}

// reportedViolations judges reported files (relative, normalized): PLAN.md and
// .ref/ may never be among them, and with a non-empty allow list every file must
// match one of its globs.
func reportedViolations(files, allow []string) []string {
	var v []string
	for _, p := range files {
		switch kindOfRel(p) { // letter case is ignored: PLAN.md and plan.md are the same file on macOS
		case "PLAN.md":
			v = append(v, p+": only the orchestrator may edit PLAN.md and docs/plan/ (listed in files_changed)")
		case ".ref":
			v = append(v, p+": .ref/ is read-only (listed in files_changed)")
		case ".git":
			v = append(v, p+": .git/ must not be modified (listed in files_changed)")
		case ".claude":
			v = append(v, p+": the harness configuration (.claude/settings.json, agents, skills, workflows) is edited by the orchestrator only (listed in files_changed)")
		default:
			if len(allow) > 0 && !matchAny(allow, p) {
				v = append(v, p+": outside the allowed scope")
			}
		}
	}
	return v
}

// latestReportedFiles returns files_changed of the newest recorded author report
// of the task (of the role, if given).
func latestReportedFiles(root, id, role string) ([]string, error) {
	runs, err := listRuns(root, id)
	if err != nil {
		return nil, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Kind != "report.json" || (role != "" && runs[i].Role != role) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(runDir(root, id), runs[i].Name))
		if err != nil {
			return nil, err
		}
		var r Report
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, fmt.Errorf("%s: %v", runs[i].Name, err)
		}
		return r.FilesChanged, nil
	}
	return nil, fmt.Errorf("no recorded report for %s (use --files)", id)
}

// scopeCheckFiles is "scope check" for an explicit list of files.
func (c *cli) scopeCheckFiles(root, id string, files, allow []string, asJSON bool) int {
	rels := normalizeReported(files, []string{root})
	res := scopeResult{Task: id, Time: c.now().Format("2006-01-02T15:04:05Z07:00"), Snapshot: "(reported files)",
		Allow: nonNil(allow), Changed: nonNil(rels), Violations: nonNil(reportedViolations(rels, allow))}
	out, _ := json.MarshalIndent(res, "", "  ")
	if _, err := createCounted(runDir(root, id), "scope-check-", ".json", append(out, '\n')); err != nil {
		return c.failf("scope check", "%v", err)
	}
	if asJSON {
		c.writeJSON(res)
	} else {
		fmt.Fprintf(c.out, "scope %s: %d reported file(s)\n", id, len(rels))
		for _, p := range rels {
			fmt.Fprintf(c.out, "  reported: %s\n", p)
		}
		if len(allow) > 0 {
			fmt.Fprintf(c.out, "allowed: %s\n", strings.Join(allow, ", "))
		}
	}
	if len(res.Violations) > 0 {
		fmt.Fprintf(c.err, "harness scope check: %d violation(s) for %s:\n", len(res.Violations), id)
		for _, v := range res.Violations {
			fmt.Fprintf(c.err, "  - %s\n", v)
		}
		return 1
	}
	if !asJSON {
		fmt.Fprintln(c.out, "ok")
	}
	return 0
}

// changedSince lists the files whose content differs from the snapshot state.
func changedSince(root string, snap *scopeSnapshot) ([]string, error) {
	cand := map[string]bool{}
	for p := range snap.Dirty {
		cand[p] = true
	}
	now, err := dirtyPaths(root)
	if err != nil {
		return nil, err
	}
	for _, p := range now {
		cand[p] = true
	}
	if head := gitHead(root); head != snap.Head && head != "" {
		var out []byte
		if snap.Head == "" {
			out, err = git(root, "ls-tree", "-r", "--name-only", "-z", head)
		} else {
			out, err = git(root, "diff", "--name-only", "-z", snap.Head, head)
		}
		if err != nil {
			return nil, err
		}
		for _, p := range strings.Split(string(out), "\x00") {
			if p != "" && !ignoredPath(p) {
				cand[p] = true
			}
		}
	}
	var changed []string
	for p := range cand {
		before, ok := snap.Dirty[p]
		if !ok {
			before = blobAt(root, snap.Head, p)
		}
		if before != worktreeBlob(root, p) {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed, nil
}
