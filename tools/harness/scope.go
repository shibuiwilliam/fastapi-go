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
  check <ID> [--allow GLOB]... [--role R] [--json]
                                      list the files changed since the latest snapshot and report
                                      violations (exit 1): changes outside the allowed globs, and
                                      any change to PLAN.md or .ref/

Globs are slash-separated paths relative to the repository root; "**" matches any number
of directories; "dir" matches the directory's contents, "dir/" only what is below it. Without
--allow, the scope declared by the newest brief of the task is used (see "harness brief
--scope"; with --role R, only briefs of that role count and one without scope means no scope);
with no scope at all, only PLAN.md and .ref/ are protected.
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
		case p == "PLAN.md":
			res.Violations = append(res.Violations, "PLAN.md: only the orchestrator may edit it")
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
