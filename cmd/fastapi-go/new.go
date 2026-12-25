package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

const newHelp = `Usage: fastapi-go new [OPTIONS] NAME

Make a project in the directory NAME ("." for the current directory, named after it) (FastAPI: the project templates of
project-generation.md): go.mod, main.go (an app with two path operations),
main_test.go, README.md and .gitignore. The directory is created, or must be empty.
Then "go mod tidy" fetches the dependencies.

Options:
  --module TEXT         The module path (letters, digits and - . _ ~ in /-separated
                        elements, as for go mod init). [default: NAME]
  --version TEXT        The version of fastapi-go to require: vX.Y.Z, vX.Y.Z-pre, a
                        pseudo-version or "latest".
                        [default: the version of this command, or the latest]
  --replace PATH        Use a local copy of fastapi-go (a replace directive).
  --no-tidy             Do not run "go mod tidy".
  --help                Show this message and exit.
`

var newDefs = []optDef{
	{name: "module", kind: optString},
	{name: "version", kind: optString},
	{name: "replace", kind: optString},
	{name: "no-tidy", kind: optBool},
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// versionRE is a semantic version with the "v" (a pseudo-version is a pre-release), as the
// go command writes it in go.mod.
var versionRE = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// validVersion checks the value of --version: "latest" or a version for go.mod. The value
// goes into a go.mod file, so a line break or a space must not get through.
func validVersion(v string) error {
	if v == "latest" || versionRE.MatchString(v) {
		return nil
	}
	return fmt.Errorf("%q is not a version: use vX.Y.Z, vX.Y.Z-pre, a pseudo-version or latest", v)
}

// validModulePath checks the value of --module with the rules of golang.org/x/mod/module
// CheckPath, without the requirement of a dot in the first element (go mod init accepts
// "myapp"): non-empty, no leading "-", elements separated by "/" that are not empty, do not
// begin or end with a dot, and have only the ASCII letters, digits and "-._~". The value
// goes into a go.mod file, so a line break, a space or a quote must not get through.
func validModulePath(path string) error {
	if path == "" {
		return errors.New("the module path is empty")
	}
	if path[0] == '-' {
		return fmt.Errorf("%q begins with a dash", path)
	}
	for _, elem := range strings.Split(path, "/") {
		switch {
		case elem == "":
			return fmt.Errorf("%q has an empty path element", path)
		case elem[0] == '.' || elem[len(elem)-1] == '.':
			return fmt.Errorf("%q has a path element (%q) that begins or ends with a dot", path, elem)
		}
		for _, r := range elem {
			if isAlnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'; !isAlnum && !strings.ContainsRune("-._~", r) {
				return fmt.Errorf("%q has a character that is not allowed in a module path (%q)", path, r)
			}
		}
	}
	return nil
}

type projectData struct {
	Name, Title, Module, Version, Replace string
}

func runNew(ctx context.Context, st streams, args []string) int {
	p, err := parse(newDefs, args)
	if errors.Is(err, errHelp) {
		fmt.Fprint(st.stdout, newHelp)
		return 0
	}
	if err == nil && len(p.pos) != 1 {
		err = usagef("Missing argument 'NAME'.")
	}
	if err != nil {
		return fail(st, "new", err)
	}
	dir := p.pos[0]
	name := filepath.Base(filepath.Clean(dir))
	if dir != "" && filepath.Clean(dir) == "." {
		// "new .": the project is made in the current directory and named after it.
		abs, err := filepath.Abs(dir)
		if err != nil {
			return fail(st, "new", err)
		}
		name = filepath.Base(abs)
	}
	if dir == "" || !nameRE.MatchString(name) {
		return fail(st, "new", usagef("Invalid project name %q: use letters, digits, '.', '_' and '-'.", dir))
	}
	d := projectData{Name: name, Title: titleOf(name), Module: p.str("module", name), Version: p.str("version", "")}
	if err := validModulePath(d.Module); err != nil {
		return fail(st, "new", usagef("Invalid value for '--module': %v", err))
	}
	latest := false
	if _, ok := p.strs["version"]; ok {
		if err := validVersion(d.Version); err != nil {
			return fail(st, "new", usagef("Invalid value for '--version': %v", err))
		}
		if d.Version == "latest" {
			d.Version = "" // go mod tidy resolves it
			latest = true
		}
	}
	if r, ok := p.strs["replace"]; ok {
		abs, err := filepath.Abs(r)
		if err != nil {
			return fail(st, "new", err)
		}
		d.Replace = abs
	}
	if d.Version == "" && !latest {
		if d.Replace != "" {
			// The replace directive decides, so the version is a fixed placeholder. A
			// build from a tagged checkout reports a pseudo-version that would make the
			// generated go.mod depend on where the CLI was built.
			d.Version = "v0.0.0"
		} else if v := version(); strings.HasPrefix(v, "v") {
			d.Version = v
		}
	}
	if err := makeProject(dir, d); err != nil {
		return fail(st, "new", err)
	}
	fmt.Fprintf(st.stdout, "Created %s (module %s)\n", dir, d.Module)
	if !p.bools["no-tidy"] {
		cmd := exec.CommandContext(ctx, "go", "mod", "tidy")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(st.stderr, "Warning: go mod tidy failed (%v); run it in %s when the dependencies can be fetched.\n%s", err, dir, out)
		}
	}
	if filepath.Clean(dir) == "." {
		fmt.Fprintf(st.stdout, "\nNext steps:\n  fastapi-go dev\n")
	} else {
		fmt.Fprintf(st.stdout, "\nNext steps:\n  cd %s\n  fastapi-go dev\n", dir)
	}
	return 0
}

// makeProject writes the files of the project into dir.
func makeProject(dir string, d projectData) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("the directory %s is not empty", dir)
	}
	files := []struct{ tmpl, name string }{
		{"go.mod.tmpl", "go.mod"},
		{"main.go.tmpl", "main.go"},
		{"main_test.go.tmpl", "main_test.go"},
		{"README.md.tmpl", "README.md"},
		{"gitignore.tmpl", ".gitignore"},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		t, err := template.ParseFS(templateFS, "templates/"+f.tmpl)
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(dir, f.name))
		if err != nil {
			return err
		}
		err = t.Execute(out, d)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// titleOf makes the title of the app from the project name: "my-app" is "My App".
func titleOf(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
