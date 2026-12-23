package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// referencePackages are the public sub-packages whose exported identifiers
// reference/<pkg>.md must list (C14). A package that does not exist yet is
// skipped, so graphql, grpcx and telemetry join when they get Go code.
var referencePackages = []string{"schema", "openapi", "security", "middleware", "staticfiles", "templating", "fastapitest", "settings", "uvicorn", "graphql", "grpcx", "telemetry"}

var rootNameRE = regexp.MustCompile(`\bfastapi\.([A-Z][A-Za-z0-9_]*)`)

// apiNames reads tools/facadegen/api.txt: lines "<dir> Name Name ...", with
// "#" comments and "[file.go]" headers.
func (c *checker) apiNames() []string {
	b, err := os.ReadFile(filepath.Join(c.opts.Root, "tools", "facadegen", "api.txt"))
	if err != nil {
		return nil
	}
	var names []string
	for _, l := range docsfmt.SplitLines(string(b)) {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
			continue
		}
		fields := strings.Fields(t)
		names = append(names, fields[1:]...)
	}
	return names
}

// exportedNames lists the exported top-level identifiers (functions, types,
// constants, variables; not methods) of the non-test Go files in dir.
func exportedNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	fset := token.NewFileSet()
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					set[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							set[s.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, id := range s.Names {
							if id.IsExported() {
								set[id.Name] = true
							}
						}
					}
				}
			}
		}
	}
	return sortedKeys(set)
}

// checkReference is C14: the public API appears in reference/.
func (c *checker) checkReference() {
	const maxListed = 5
	report := func(page *pageFile, pagePath, label string, missing []string) {
		if len(missing) == 0 {
			return
		}
		if page != nil && page.isStub() {
			shown := missing
			if len(shown) > maxListed {
				shown = shown[:maxListed]
			}
			c.add(pagePath, 1, SevWarning, "C14", "reference: %s is still a stub; %d identifiers of %s are not documented yet (%s%s)",
				page.Rel, len(missing), label, strings.Join(shown, ", "), moreSuffix(len(missing), maxListed))
			return
		}
		for _, n := range missing {
			c.add(pagePath, 0, SevError, "C14", "reference: %s is not documented under %s", n, "reference/")
		}
	}

	// The root package: fastapi.<Name> in any page under reference/.
	if names := c.apiNames(); len(names) > 0 {
		documented := map[string]bool{}
		for rel, p := range c.pages["en"] {
			if !strings.HasPrefix(rel, "reference/") {
				continue
			}
			for _, m := range rootNameRE.FindAllStringSubmatch(p.Src, -1) {
				documented[m[1]] = true
			}
		}
		var missing []string
		for _, n := range names {
			if !documented[n] {
				missing = append(missing, "fastapi."+n)
			}
		}
		page := c.pages["en"]["reference/fastapi.md"]
		if page == nil {
			if len(missing) > 0 {
				c.add("site/docs/en/reference/fastapi.md", 0, SevError, "C14", "reference: reference/fastapi.md does not exist; %d names of tools/facadegen/api.txt are not documented", len(missing))
			}
		} else {
			report(page, page.Path, "tools/facadegen/api.txt", missing)
		}
	}

	// The public sub-packages: <pkg>.<Name> in reference/<pkg>.md.
	for _, pkg := range referencePackages {
		names := exportedNames(filepath.Join(c.opts.Root, pkg))
		if len(names) == 0 {
			continue
		}
		rel := "reference/" + pkg + ".md"
		page := c.pages["en"][rel]
		if page == nil {
			c.add("site/docs/en/"+rel, 0, SevError, "C14", "reference: %s does not exist; the identifiers of package %s are not documented", rel, pkg)
			continue
		}
		re := regexp.MustCompile(`\b` + regexp.QuoteMeta(pkg) + `\.([A-Z][A-Za-z0-9_]*)`)
		documented := map[string]bool{}
		for _, m := range re.FindAllStringSubmatch(page.Src, -1) {
			documented[m[1]] = true
		}
		var missing []string
		for _, n := range names {
			if !documented[n] {
				missing = append(missing, pkg+"."+n)
			}
		}
		if page.isStub() {
			report(page, page.Path, "package "+pkg, missing)
			continue
		}
		sort.Strings(missing)
		for _, n := range missing {
			c.add(page.Path, 0, SevError, "C14", "reference: %s is not documented in %s", n, rel)
		}
	}
}

func moreSuffix(total, shown int) string {
	if total <= shown {
		return ""
	}
	return ", ..."
}
