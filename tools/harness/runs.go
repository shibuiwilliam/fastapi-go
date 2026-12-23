package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Shared helpers for the run-record based commands (brief, report, scope,
// metrics). All of them keep their state under <root>/.harness (CLAUDE.md
// section 16.10); <root> is $HARNESS_ROOT or the directory holding PLAN.md.

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// newCmdFlags returns a flag set for a top-level command with the common
// --plan flag. Flags may follow positional arguments (see flags.parse).
func (c *cli) newCmdFlags(name string) *flags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.err)
	return &flags{FlagSet: fs, plan: fs.String("plan", "", "path to PLAN.md")}
}

func (c *cli) cmdErr(cmd, format string, args ...any) int {
	fmt.Fprintf(c.err, "harness %s: %s\n", cmd, fmt.Sprintf(format, args...))
	return 2
}

func (c *cli) failf(cmd, format string, args ...any) int {
	fmt.Fprintf(c.err, "harness %s: %s\n", cmd, fmt.Sprintf(format, args...))
	return 1
}

// rootDir returns the main working tree, in this order:
//  1. $HARNESS_ROOT;
//  2. the parent of the git common directory ("git rev-parse --git-common-dir"),
//     which is the main working tree even when the cwd is inside a linked worktree;
//  3. the nearest directory above the cwd that contains PLAN.md or .harness.
func (c *cli) rootDir() (string, error) {
	if r := c.getenv("HARNESS_ROOT"); r != "" {
		return filepath.Abs(r)
	}
	dir, err := c.getwd()
	if err != nil {
		return "", err
	}
	return rootFrom(dir)
}

// rootFrom is rootDir's search (steps 2 and 3) starting at dir.
func rootFrom(dir string) (string, error) {
	if root := gitMainTree(dir); root != "" {
		return root, nil
	}
	for {
		for _, marker := range []string{"PLAN.md", ".harness"} {
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("cannot locate the repository root (set HARNESS_ROOT)")
		}
		dir = parent
	}
}

// gitMainTree returns the main working tree of the repository containing dir,
// or "" when dir is not in a (non-bare) git repository or git is unavailable.
func gitMainTree(dir string) string {
	out, err := git(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return ""
	}
	common := strings.TrimSpace(string(out))
	if common == "" {
		return ""
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	common = filepath.Clean(common)
	if filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}

func harnessDir(root string) string { return filepath.Join(root, ".harness") }

func runDir(root, id string) string { return filepath.Join(harnessDir(root), "runs", id) }

func metricsPath(root string) string { return filepath.Join(harnessDir(root), "metrics.jsonl") }

// seqRe matches the NNN prefix of run record files ("003-impl-brief.md").
var seqRe = regexp.MustCompile(`^(\d{3,})-([a-z]+)-(brief\.md|brief\.json|report\.json)$`)

// runEntry is one NNN-<role>-<kind> file in a run directory.
type runEntry struct {
	Seq  int
	Role string
	Kind string // brief.md, brief.json, report.json
	Name string
}

// listRuns returns the run records of a task sorted by sequence number.
// A missing directory yields no entries.
func listRuns(root, id string) ([]runEntry, error) {
	ents, err := os.ReadDir(runDir(root, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []runEntry
	for _, e := range ents {
		if m := seqRe.FindStringSubmatch(e.Name()); m != nil {
			n, _ := strconv.Atoi(m[1])
			out = append(out, runEntry{Seq: n, Role: m[2], Kind: m[3], Name: e.Name()})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func maxSeq(runs []runEntry) int {
	m := 0
	for _, r := range runs {
		if r.Seq > m {
			m = r.Seq
		}
	}
	return m
}

func seqName(seq int, role, kind string) string {
	return fmt.Sprintf("%03d-%s-%s", seq, role, kind)
}

// writeNew writes a file below dir, creating the directories. The content
// becomes visible atomically (temporary file + rename).
func writeNew(dir, name string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	p := filepath.Join(dir, name)
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return p, nil
}

// numberedRe matches the leading sequence number of any record file
// ("003-impl-brief.md", "007.seq", "scope-..." does not match).
var numberedRe = regexp.MustCompile(`^(\d{3,})[-.]`)

func highestNumber(dir string) int {
	ents, _ := os.ReadDir(dir)
	highest := 0
	for _, e := range ents {
		if m := numberedRe.FindStringSubmatch(e.Name()); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > highest {
				highest = n
			}
		}
	}
	return highest
}

// reserveSeq claims the next NNN of a run directory by exclusively creating
// the marker file NNN.seq, so concurrent callers never get the same number.
// The caller removes the marker with release once its files exist.
func reserveSeq(dir string) (seq int, release func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, nil, err
	}
	for range 10000 {
		n := highestNumber(dir) + 1
		marker := filepath.Join(dir, fmt.Sprintf("%03d.seq", n))
		f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		_ = f.Close()
		// A holder may have written its files and dropped its marker between our
		// scan and our claim; such a number is taken.
		if taken, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%03d-*", n))); len(taken) > 0 {
			_ = os.Remove(marker)
			continue
		}
		return n, func() { _ = os.Remove(marker) }, nil
	}
	return 0, nil, errors.New("cannot reserve a sequence number (too many collisions)")
}

// createExcl creates dir/name, failing with os.ErrExist if it exists.
func createExcl(dir, name string, data []byte) (string, error) {
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return "", err
	}
	return p, f.Close()
}

// createCounted writes dir/<prefix><NNN><suffix> with the next free NNN of that
// family, retrying when another process takes the number first.
func createCounted(dir, prefix, suffix string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for range 10000 {
		n := 1
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if v, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(e.Name(), prefix), suffix)); err == nil &&
				strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), suffix) && v >= n {
				n = v + 1
			}
		}
		p, err := createExcl(dir, fmt.Sprintf("%s%03d%s", prefix, n, suffix), data)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return p, err
	}
	return "", errors.New("cannot allocate a file number (too many collisions)")
}

// maxInput bounds what "report record|validate" reads (agent output).
const maxInput = 8 << 20

func (c *cli) readInput(file string) ([]byte, error) {
	var r io.Reader
	if file != "" && file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	} else {
		if c.in == nil {
			return nil, errors.New("no input: use --file or pipe the agent output to stdin")
		}
		r = c.in
	}
	data, err := io.ReadAll(io.LimitReader(r, maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxInput {
		return nil, fmt.Errorf("input exceeds %d MiB", maxInput>>20)
	}
	return data, nil
}
