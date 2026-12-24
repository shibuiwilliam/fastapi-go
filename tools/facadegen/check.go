package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Violation is one failed check.
type Violation struct {
	Rule int // 1 generated files, 2 root files, 3 classification, 4 surface
	Msg  string
}

func (v Violation) String() string { return fmt.Sprintf("check %d: %s", v.Rule, v.Msg) }

// CheckResult is the outcome of Check.
type CheckResult struct {
	// Skip is non-empty when the checks do not apply yet (see Generate).
	Skip       string
	Violations []Violation
}

// Check runs the four checks of layout.md §2.4:
//
//  1. the generated root files match the files on disk byte for byte;
//  2. the root package has no Go files besides doc.go and the generated ones
//     (no _test.go either);
//  3. every exported top-level identifier of the implementation packages (the
//     Impl directory and below) is either listed in the API list or marked
//     //fastapi:internal, and not both; the Impl package itself carries markers
//     only in export.go and export_*.go (the bridge for extension packages such
//     as graphql/ and grpcx/);
//  4. the surface snapshot matches the implementation packages.
//
// A list without entries, or a missing implementation tree, skips the checks.
func Check(cfg Config) (CheckResult, error) {
	res, err := Generate(cfg)
	if err != nil {
		return CheckResult{}, err
	}
	if res.Skip != "" {
		return CheckResult{Skip: res.Skip}, nil
	}
	var cr CheckResult
	add := func(rule int, format string, args ...any) {
		cr.Violations = append(cr.Violations, Violation{Rule: rule, Msg: fmt.Sprintf(format, args...)})
	}

	// 1. Generated files.
	for _, name := range res.order {
		have, err := os.ReadFile(filepath.Join(cfg.Root, name))
		switch {
		case os.IsNotExist(err):
			add(1, "%s is missing; run go generate ./...", name)
		case err != nil:
			return cr, err
		case !bytes.Equal(have, res.Files[name]):
			add(1, "%s is stale: %s; run go generate ./...", name, firstDiff(have, res.Files[name]))
		}
	}

	// 2. Files of the root package.
	entries, err := os.ReadDir(cfg.Root)
	if err != nil {
		return cr, err
	}
	allowed := map[string]bool{"doc.go": true}
	for _, n := range res.order {
		allowed[n] = true
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || allowed[n] {
			continue
		}
		add(2, "%s: the root package may contain only doc.go and the files generated from %s (no hand-written code, no tests)", n, cfg.API)
	}

	// 3. Classification of the exported identifiers.
	dirs, err := subpackages(cfg.Root, cfg.Impl)
	if err != nil {
		return cr, err
	}
	for _, dir := range dirs {
		p, err := res.g.l.load(dir)
		if err != nil {
			return cr, err
		}
		var ds []*decl
		for _, d := range p.order {
			if d.exported() {
				ds = append(ds, d)
			}
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i].name < ds[j].name })
		for _, d := range ds {
			listed, internal := res.g.listed[listKey(dir, d.name)], d.internal()
			at := fmt.Sprintf("%s.%s (%s/%s)", dir, d.name, dir, d.file)
			switch {
			case listed && internal:
				add(3, "%s is both listed in %s and marked %s; it must be exactly one", at, cfg.API, internalMarker)
			case internal && dir == cfg.Impl && !isBridgeFile(d.file):
				add(3, "%s: package %s may use %s only in export.go and export_*.go (the bridge of extension packages, layout.md §2.4); list it in %s or unexport it",
					at, cfg.Impl, internalMarker, cfg.API)
			case !listed && !internal:
				add(3, "%s is neither listed in %s nor marked %s", at, cfg.API, internalMarker)
			}
		}
	}

	// 4. Surface snapshot.
	have, err := os.ReadFile(filepath.Join(cfg.Root, filepath.FromSlash(cfg.Surface)))
	switch {
	case os.IsNotExist(err):
		add(4, "%s is missing; run go generate ./...", cfg.Surface)
	case err != nil:
		return cr, err
	case !bytes.Equal(have, res.Surface):
		add(4, "%s is stale (the public surface of %s/... changed): %s; review the change, then run go generate ./...",
			cfg.Surface, cfg.Impl, firstDiff(have, res.Surface))
	}
	return cr, nil
}

// firstDiff describes the first line where have and want differ.
func firstDiff(have, want []byte) string {
	hl, wl := strings.Split(string(have), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(hl) || i < len(wl); i++ {
		var h, w string
		if i < len(hl) {
			h = hl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if h != w || i >= len(hl) || i >= len(wl) {
			return fmt.Sprintf("line %d is %q, want %q", i+1, h, w)
		}
	}
	return "contents differ"
}

// isBridgeFile reports whether a file of the Impl package may carry
// //fastapi:internal markers: export.go and export_*.go (graphql.md G-4).
func isBridgeFile(name string) bool {
	return name == "export.go" || (strings.HasPrefix(name, "export_") && strings.HasSuffix(name, ".go"))
}
