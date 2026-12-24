package uvicorn

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The file filter follows uvicorn's FileFilter (supervisors/watchfilesreload.py) and its
// patterns Path.match; the directories follow config.py:resolve_reload_patterns.

func TestPathMatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path, pattern string
		want          bool
	}{
		// Path.match: a relative pattern is matched from the right.
		{"/src/app/main.go", "*.go", true},
		{"/src/app/main.go", "app/*.go", true},
		{"/src/app/main.go", "src/*.go", false},
		{"/src/app/main.go", "src/*/*.go", true},
		{"/src/app/main.go", "main.go", true},
		{"/src/app/main.go", "ain.go", false},
		{"/src/app/main.go", "*.py", false},
		// An absolute pattern must match all of the path.
		{"/src/app/main.go", "/src/app/*.go", true},
		{"/src/app/main.go", "/app/*.go", false},
		{"/src/app/main.go", "/src/*.go", false},
		// fnmatch: ?, [seq], [!seq]; * does not cross a separator.
		{"/a/x1.go", "x?.go", true},
		{"/a/x1.go", "x[0-9].go", true},
		{"/a/xa.go", "x[!0-9].go", true},
		{"/a/x1.go", "x[!0-9].go", false},
		{"/a/b/c.go", "a*c.go", false},
		// The defaults of uvicorn's excludes.
		{"/a/.hidden", ".*", true},
		{"/a/mod.pyc", ".py[cod]", false}, // ".py[cod]" names the whole component
		{"/a/.pyc", ".py[cod]", true},
		{"/a/.sw.x", ".sw.*", true},
		{"/a/~file", "~*", true},
		{"/a/file~", "~*", false},
		// An invalid pattern matches nothing.
		{"/a/b", "[", false},
		{"/a/b", "", false},
	}
	for _, tt := range tests {
		if got := pathMatch(tt.path, tt.pattern); got != tt.want {
			t.Errorf("pathMatch(%q, %q) = %v, want %v", tt.path, tt.pattern, got, tt.want)
		}
	}
}

func TestReloadFilter(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	skip := filepath.Join(root, "skipme")
	if err := os.Mkdir(skip, 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name               string
		includes, excludes []string
		path               string
		want               bool
	}{
		{"go file", nil, nil, "/p/main.go", true},
		{"go.mod", nil, nil, "/p/go.mod", true},
		{"go.sum", nil, nil, "/p/go.sum", true},
		{"other file", nil, nil, "/p/notes.txt", false},
		{"test file is not part of the program", nil, nil, "/p/main_test.go", false},
		{"hidden file", nil, nil, "/p/.main.go", false},
		{"editor swap", nil, nil, "/p/.sw.go", false},
		{"editor backup", nil, nil, "/p/~main.go", false},
		{"include", []string{"*.html"}, nil, "/p/templates/a.html", true},
		{"include keeps the defaults", []string{"*.html"}, nil, "/p/main.go", true},
		{"include beats the default exclude", []string{"*_test.go"}, nil, "/p/main_test.go", true},
		{"include of a hidden file", []string{".*"}, nil, "/p/.env", true},
		{"exclude", nil, []string{"gen_*.go"}, "/p/gen_a.go", false},
		{"exclude of a default include drops it", nil, []string{"*.go"}, "/p/main.go", false},
		{"exclude of a default include leaves the others", nil, []string{"*.go"}, "/p/go.mod", true},
		{"exclude directory", nil, []string{skip}, filepath.Join(skip, "a.go"), false},
		{"exclude directory only that one", nil, []string{skip}, filepath.Join(root, "a.go"), true},
		// uvicorn returns True as soon as the file name ends with the include pattern
		// itself, before it looks at the excludes.
		{"endswith include wins over exclude", []string{"go.mod"}, []string{"go.*"}, "/p/go.mod", true},
		{"endswith include wins over exclude directory", []string{"go.mod"}, []string{skip}, filepath.Join(skip, "go.mod"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newReloadFilter(tt.includes, tt.excludes)
			if got := f.match(tt.path); got != tt.want {
				t.Errorf("match(%q) = %v, want %v (includes %v, excludes %v)", tt.path, got, tt.want, f.includes, f.excludes)
			}
		})
	}
}

func TestResolveReloadPatterns(t *testing.T) {
	t.Parallel()
	root := realTempDir(t)
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{root}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	a, ab, c := mk("a"), mk("a", "b"), mk("c")
	mk("static", "css")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("nested directories are dropped", func(t *testing.T) {
		t.Parallel()
		_, dirs := resolveReloadPatterns(nil, []string{ab, a, c, a}, root)
		if want := []string{a, c}; !slices.Equal(dirs, want) {
			t.Errorf("dirs = %v, want %v", dirs, want)
		}
	})
	t.Run("a directory that does not exist or is a file is dropped", func(t *testing.T) {
		t.Parallel()
		_, dirs := resolveReloadPatterns(nil, []string{filepath.Join(root, "nope"), filepath.Join(root, "file.txt"), c}, root)
		if want := []string{c}; !slices.Equal(dirs, want) {
			t.Errorf("dirs = %v, want %v", dirs, want)
		}
	})
	t.Run("a pattern that names a directory adds it", func(t *testing.T) {
		t.Parallel()
		pats, dirs := resolveReloadPatterns([]string{"a", "*.html"}, nil, root)
		if want := []string{a}; !slices.Equal(dirs, want) {
			t.Errorf("dirs = %v, want %v", dirs, want)
		}
		if !slices.Contains(pats, "a") || !slices.Contains(pats, "*.html") {
			t.Errorf("patterns = %v: they are kept as they are", pats)
		}
	})
	t.Run("a glob that matches directories adds them", func(t *testing.T) {
		t.Parallel()
		_, dirs := resolveReloadPatterns([]string{"st*"}, nil, root)
		if want := []string{filepath.Join(root, "static")}; !slices.Equal(dirs, want) {
			t.Errorf("dirs = %v, want %v", dirs, want)
		}
	})
	t.Run("the pattern .* adds nothing", func(t *testing.T) {
		t.Parallel()
		mk(".git")
		pats, dirs := resolveReloadPatterns([]string{".*"}, nil, root)
		if len(dirs) != 0 || !slices.Equal(pats, []string{".*"}) {
			t.Errorf("patterns %v, dirs %v", pats, dirs)
		}
	})
	t.Run("patterns are unique", func(t *testing.T) {
		t.Parallel()
		pats, _ := resolveReloadPatterns([]string{"*.go", "*.go", "*.txt"}, nil, root)
		if want := []string{"*.go", "*.txt"}; !slices.Equal(pats, want) {
			t.Errorf("patterns = %v, want %v", pats, want)
		}
	})
}

func TestReloadPlan(t *testing.T) {
	t.Parallel()
	root := realTempDir(t)
	for _, d := range []string{"app", "app/vendored", "lib", "other"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	app, lib := filepath.Join(root, "app"), filepath.Join(root, "lib")

	t.Run("nothing given watches the working directory", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{}, root)
		if !slices.Equal(p.dirs, []string{root}) || p.warning != "" {
			t.Errorf("dirs %v, warning %q", p.dirs, p.warning)
		}
	})
	t.Run("directories that are not valid fall back to the working directory", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{ReloadDirs: []string{filepath.Join(root, "nope")}}, root)
		if !slices.Equal(p.dirs, []string{root}) {
			t.Errorf("dirs = %v", p.dirs)
		}
		if !strings.Contains(p.warning, "did not contain valid directories, watching current working directory.") {
			t.Errorf("warning = %q", p.warning)
		}
	})
	t.Run("an excluded directory removes the watched ones under it", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{ReloadDirs: []string{app, lib}, ReloadExcludes: []string{app}}, root)
		if !slices.Equal(p.dirs, []string{lib}) {
			t.Errorf("dirs = %v", p.dirs)
		}
	})
	t.Run("an excluded directory inside a watched one is skipped, not removed", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{ReloadDirs: []string{app}, ReloadExcludes: []string{filepath.Join(app, "vendored")}}, root)
		if !slices.Equal(p.dirs, []string{app}) {
			t.Errorf("dirs = %v", p.dirs)
		}
		if !slices.Equal(p.excludeDirs, []string{filepath.Join(app, "vendored")}) {
			t.Errorf("excludeDirs = %v", p.excludeDirs)
		}
	})
	t.Run("an include that is also an exclude is dropped", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{ReloadIncludes: []string{"*.html", "*.css"}, ReloadExcludes: []string{"*.css"}}, root)
		if slices.Contains(p.filter.includes, "*.css") || !slices.Contains(p.filter.includes, "*.html") {
			t.Errorf("includes = %v", p.filter.includes)
		}
	})
	t.Run("an include directory is watched and nested ones are merged", func(t *testing.T) {
		t.Parallel()
		p := planReload(Config{ReloadDirs: []string{root}, ReloadIncludes: []string{"lib"}}, root)
		if !slices.Equal(p.dirs, []string{root}) {
			t.Errorf("dirs = %v", p.dirs)
		}
	})
}

func TestDisplayList(t *testing.T) {
	t.Parallel()
	// Python's repr of a list of str, which uvicorn logs: ['/a', '/b'].
	if got, want := pyList([]string{"/a", "/b"}), "['/a', '/b']"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := pyList(nil); got != "[]" {
		t.Errorf("got %s", got)
	}
}

// realTempDir is t.TempDir with its symbolic links resolved (macOS keeps it under /var, which
// is a link), for the code that resolves paths.
func realTempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// touch writes a file and sets its modification time, so that a change is seen however
// coarse the clock of the file system is.
func touch(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestPollWatcher(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	t0 := time.Now().Add(-time.Hour)
	touch(t, filepath.Join(root, "main.go"), "package main", t0)
	touch(t, filepath.Join(root, "pkg", "a.go"), "package pkg", t0)
	touch(t, filepath.Join(root, "notes.txt"), "x", t0)
	touch(t, filepath.Join(root, ".git", "x.go"), "x", t0)
	touch(t, filepath.Join(root, "node_modules", "x.go"), "x", t0)
	touch(t, filepath.Join(root, "skipme", "x.go"), "x", t0)

	w := newPollWatcher([]string{root}, []string{filepath.Join(root, "skipme")}, newReloadFilter(nil, nil))
	w.poll() // the first poll takes the baseline
	if got := w.poll(); len(got) != 0 {
		t.Fatalf("no change, but %v", got)
	}

	check := func(what string, do func(), want ...string) {
		t.Helper()
		do()
		got := w.poll()
		for i := range want {
			want[i] = filepath.Join(root, want[i])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: changes = %v, want %v", what, got, want)
		}
		if again := w.poll(); len(again) != 0 {
			t.Errorf("%s: seen again: %v", what, again)
		}
	}
	t1 := t0.Add(time.Minute)
	check("modified", func() { touch(t, filepath.Join(root, "main.go"), "package main", t1) }, "main.go")
	check("same time, other size", func() { touch(t, filepath.Join(root, "main.go"), "package main // x", t1) }, "main.go")
	check("added", func() { touch(t, filepath.Join(root, "pkg", "b.go"), "package pkg", t1) }, filepath.Join("pkg", "b.go"))
	check("deleted", func() { os.Remove(filepath.Join(root, "pkg", "a.go")) }, filepath.Join("pkg", "a.go"))
	check("not a watched kind of file", func() { touch(t, filepath.Join(root, "notes.txt"), "changed", t1) })
	check("hidden directory", func() { touch(t, filepath.Join(root, ".git", "x.go"), "changed", t1) })
	check("node_modules", func() { touch(t, filepath.Join(root, "node_modules", "x.go"), "changed", t1) })
	check("excluded directory", func() { touch(t, filepath.Join(root, "skipme", "x.go"), "changed", t1) })
	check("several at once, in order", func() {
		touch(t, filepath.Join(root, "z.go"), "z", t1)
		touch(t, filepath.Join(root, "a.go"), "a", t1)
	}, "a.go", "z.go")
}

func TestPollWatcherIgnoresUnreadableDirectories(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	root := t.TempDir()
	touch(t, filepath.Join(root, "ok.go"), "x", time.Now().Add(-time.Hour))
	locked := filepath.Join(root, "locked")
	touch(t, filepath.Join(locked, "x.go"), "x", time.Now().Add(-time.Hour))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	w := newPollWatcher([]string{root}, nil, newReloadFilter(nil, nil))
	w.poll()
	touch(t, filepath.Join(root, "ok.go"), "changed", time.Now())
	if got := w.poll(); len(got) != 1 {
		t.Errorf("changes = %v", got)
	}
}
