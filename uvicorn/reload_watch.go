package uvicorn

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// File watching for --reload (uvicorn: supervisors/statreload.py, watchfilesreload.py and
// config.py:resolve_reload_patterns). uvicorn uses watchfiles when it is installed and
// polls the modification times (StatReload) otherwise; there is no native watcher in the
// standard library, so this is a poller: every ReloadDelay it walks the watched
// directories, and the files that pass the filter are compared by modification time and
// size. It is the same on every platform, and it has no dependency.
//
// What differs from uvicorn, besides the files being Go's: new and deleted files are
// changes (watchfiles reports them, StatReload does not); hidden directories (".git") and
// node_modules are not walked; and a directory in --reload-exclude is taken relative to the
// working directory, so that a relative name works.

// Defaults of the filter: uvicorn's are "*.py" and ".*", ".py[cod]", ".sw.*", "~*". A Go
// program is built from the .go files and the module files, and the tests are not part of
// it.
var (
	defaultReloadIncludes = []string{"*.go", "go.mod", "go.sum", "go.work"}
	defaultReloadExcludes = []string{".*", "*_test.go", ".sw.*", "~*"}
)

// reloadFilter is uvicorn's FileFilter.
type reloadFilter struct {
	includes    []string
	excludes    []string
	excludeDirs []string // absolute
}

// newReloadFilter builds the filter from the include and exclude patterns of the Config
// (after resolveReloadPatterns): an include that is excluded, and an exclude that is
// included, takes the default of the other out. A pattern in excludes that names a
// directory is a directory to skip.
func newReloadFilter(includes, excludes []string) *reloadFilter {
	f := &reloadFilter{}
	for _, d := range defaultReloadIncludes {
		if !slices.Contains(excludes, d) {
			f.includes = append(f.includes, d)
		}
	}
	f.includes = append(f.includes, includes...)
	f.includes = uniq(f.includes)
	for _, d := range defaultReloadExcludes {
		if !slices.Contains(includes, d) {
			f.excludes = append(f.excludes, d)
		}
	}
	for _, e := range excludes {
		if isDir(e) {
			if abs, err := filepath.Abs(e); err == nil {
				f.excludeDirs = append(f.excludeDirs, abs)
			}
		} else {
			f.excludes = append(f.excludes, e)
		}
	}
	f.excludes = uniq(f.excludes)
	return f
}

// match is FileFilter.__call__ for the absolute path of a file.
func (f *reloadFilter) match(p string) bool {
	for _, inc := range f.includes {
		if !pathMatch(p, inc) {
			continue
		}
		if strings.HasSuffix(p, inc) {
			return true // as uvicorn does when the name ends with the include pattern itself
		}
		for _, d := range f.excludeDirs {
			if within(p, d) {
				return false
			}
		}
		for _, exc := range f.excludes {
			if pathMatch(p, exc) {
				return false
			}
		}
		return true
	}
	return false
}

// pathMatch is pathlib's PurePath.match on a POSIX path: a relative pattern is matched
// against the last components of the path, an absolute one against all of it, and each
// component with fnmatch (* ? [seq] [!seq], case-sensitive; * stays within a component). A
// pattern that is not valid matches nothing.
func pathMatch(p, pattern string) bool {
	if pattern == "" {
		return false
	}
	pp := splitPath(filepath.ToSlash(p))
	pat := filepath.ToSlash(pattern)
	abs := strings.HasPrefix(pat, "/")
	pats := splitPath(pat)
	if abs {
		if !strings.HasPrefix(filepath.ToSlash(p), "/") || len(pp) != len(pats) {
			return false
		}
	} else if len(pp) < len(pats) {
		return false
	}
	pp = pp[len(pp)-len(pats):]
	for i, part := range pats {
		part = strings.ReplaceAll(part, "[!", "[^") // fnmatch negates with !, path.Match with ^
		ok, err := path.Match(part, pp[i])
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// splitPath splits a slash path into its components, without the root and without empty
// ones.
func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			out = append(out, s)
		}
	}
	return out
}

// within reports whether p is inside the directory dir (not dir itself).
func within(p, dir string) bool {
	return strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func uniq(s []string) []string {
	var out []string
	for _, v := range s {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// resolveReloadPatterns is config.py:resolve_reload_patterns: the patterns (unique, as
// they were given) and the directories that they and dirs name, as absolute paths with
// links resolved. A pattern that is the path of a directory, or a glob that matches
// directories (in cwd), adds them; ".*" adds nothing; a directory that does not exist is
// dropped; one inside another is dropped. The directories are sorted.
func resolveReloadPatterns(patterns, dirs []string, cwd string) ([]string, []string) {
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(cwd, p)
	}
	all := slices.Clone(dirs)
	for _, p := range patterns {
		if p == ".*" {
			continue
		}
		if isDir(abs(p)) {
			all = append(all, p)
			continue
		}
		matches, _ := filepath.Glob(abs(p))
		for _, m := range matches {
			if isDir(m) {
				all = append(all, m)
			}
		}
	}
	var resolved []string
	for _, d := range all {
		r, err := filepath.EvalSymlinks(abs(d))
		if err != nil {
			continue
		}
		if r, err = filepath.Abs(r); err == nil && isDir(r) {
			resolved = append(resolved, r)
		}
	}
	resolved = uniq(resolved)
	// Shallower paths first, so that testing against the ones kept is enough.
	sort.SliceStable(resolved, func(i, j int) bool {
		return strings.Count(resolved[i], string(filepath.Separator)) < strings.Count(resolved[j], string(filepath.Separator))
	})
	var kept []string
	for _, d := range resolved {
		nested := false
		for _, k := range kept {
			if within(d, k) {
				nested = true
				break
			}
		}
		if !nested {
			kept = append(kept, d)
		}
	}
	sort.Strings(kept)
	return uniq(patterns), kept
}

// reloadPlan is what the reloader watches: the Config's reload options resolved the way
// uvicorn's Config.__init__ does.
type reloadPlan struct {
	dirs        []string // the directories to walk
	excludeDirs []string // directories not to walk
	filter      *reloadFilter
	warning     string // to log at WARNING, if any
}

// planReload resolves ReloadDirs, ReloadIncludes and ReloadExcludes against cwd.
func planReload(c Config, cwd string) reloadPlan {
	includes, dirs := resolveReloadPatterns(c.ReloadIncludes, c.ReloadDirs, cwd)
	excludes, excludeDirs := resolveReloadPatterns(c.ReloadExcludes, nil, cwd)
	var kept []string
	for _, d := range dirs {
		skip := false
		for _, x := range excludeDirs {
			if d == x || within(d, x) {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, d)
		}
	}
	dirs = kept
	var inc []string
	for _, p := range includes {
		if !slices.Contains(excludes, p) {
			inc = append(inc, p)
		}
	}
	p := reloadPlan{excludeDirs: excludeDirs}
	if len(dirs) == 0 {
		if len(c.ReloadDirs) > 0 {
			p.warning = "Provided reload directories " + pyList(c.ReloadDirs) + " did not contain valid directories, watching current working directory."
		}
		dirs = []string{cwd}
	}
	p.dirs = dirs
	p.filter = newReloadFilter(inc, excludes)
	return p
}

// pyList formats a list of strings as Python's repr does, which is how uvicorn logs the
// directories it watches.
func pyList(s []string) string {
	q := make([]string, len(s))
	for i, v := range s {
		if strings.Contains(v, "'") && !strings.Contains(v, `"`) {
			q[i] = `"` + v + `"`
		} else {
			q[i] = "'" + strings.ReplaceAll(v, "'", `\'`) + "'"
		}
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// fileSig is what the poller compares: a file changed when its modification time or its
// size did.
type fileSig struct {
	mod  time.Time
	size int64
}

// pollWatcher finds the files that changed between two polls.
type pollWatcher struct {
	dirs        []string
	excludeDirs []string
	filter      *reloadFilter
	prev        map[string]fileSig // nil until the first poll
}

func newPollWatcher(dirs, excludeDirs []string, filter *reloadFilter) *pollWatcher {
	return &pollWatcher{dirs: dirs, excludeDirs: excludeDirs, filter: filter}
}

// skipDir says that the walk does not enter the directory name at p.
func (w *pollWatcher) skipDir(p, name string) bool {
	if strings.HasPrefix(name, ".") || name == "node_modules" {
		return true
	}
	return slices.Contains(w.excludeDirs, p) || slices.Contains(w.filter.excludeDirs, p)
}

// scan walks the directories and returns the files that pass the filter. A directory or
// file that cannot be read is skipped (watchfiles: ignore_permission_denied).
func (w *pollWatcher) scan() map[string]fileSig {
	cur := map[string]fileSig{}
	for _, root := range w.dirs {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != root && w.skipDir(p, d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !w.filter.match(p) {
				return nil
			}
			var fi fs.FileInfo
			if d.Type()&fs.ModeSymlink != 0 {
				fi, err = os.Stat(p) // the file the link points at
			} else {
				fi, err = d.Info()
			}
			if err != nil || fi.IsDir() {
				return nil
			}
			cur[p] = fileSig{mod: fi.ModTime(), size: fi.Size()}
			return nil
		})
	}
	return cur
}

// poll returns the files that were added, changed or deleted since the last poll, sorted.
// The first poll takes the baseline and returns nothing.
func (w *pollWatcher) poll() []string {
	cur := w.scan()
	prev := w.prev
	w.prev = cur
	if prev == nil {
		return nil
	}
	var changed []string
	for p, sig := range cur {
		if old, ok := prev[p]; !ok || old != sig {
			changed = append(changed, p)
		}
	}
	for p := range prev {
		if _, ok := cur[p]; !ok {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
}
