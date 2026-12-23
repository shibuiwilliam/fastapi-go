package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

const mkdocsPath = "site/mkdocs.yml"

// checkNav is C04: the nav is in the supported subset, its files exist, there
// are no duplicates and every English page is in it.
func (c *checker) checkNav() {
	if c.mkdocsErr != nil {
		c.add(mkdocsPath, 0, SevError, "C04", "nav: cannot read %s: %v", mkdocsPath, c.mkdocsErr)
		return
	}
	if !c.navFound {
		c.add(mkdocsPath, 0, SevError, "C04", "nav: %s has no nav", mkdocsPath)
		return
	}
	for _, p := range c.navProblems {
		c.add(mkdocsPath, p.Line, SevError, "C04", "nav: %s", p.Msg)
	}
	seen := map[string]int{}
	for _, e := range c.nav {
		if e.Section {
			continue
		}
		if first, dup := seen[e.Path]; dup {
			c.add(mkdocsPath, e.Line, SevError, "C04", "nav: %s is listed twice (first at line %d)", e.Path, first)
			continue
		}
		seen[e.Path] = e.Line
		if _, ok := c.pages["en"][e.Path]; !ok {
			c.add(mkdocsPath, e.Line, SevError, "C04", "nav: entry %s does not exist", e.Path)
		}
	}
	for _, rel := range c.enRels {
		if _, ok := seen[rel]; !ok {
			c.add("site/docs/en/"+rel, 0, SevError, "C04", "nav: site/docs/en/%s is not in nav", rel)
		}
	}
}

// navPages is the set of page paths in the nav.
func (c *checker) navPages() map[string]bool {
	set := map[string]bool{}
	for _, e := range c.nav {
		if !e.Section {
			set[e.Path] = true
		}
	}
	return set
}

// checkPages is C05: appendix A of the page design matches the nav.
func (c *checker) checkPages() {
	const appendixFile = "docs/design/public-docs.md"
	if c.appendixErr != nil {
		c.add(appendixFile, 0, SevError, "C05", "pages: cannot read %s: %v", appendixFile, c.appendixErr)
		return
	}
	for _, p := range c.appendixProbs {
		c.add(appendixFile, p.Line, SevError, "C05", "pages: %s", p.Msg)
	}
	if len(c.appendix) == 0 {
		c.add(appendixFile, 0, SevError, "C05", "pages: no page tables between <!-- docscheck:pages:begin --> and <!-- docscheck:pages:end -->")
		return
	}
	ids := map[string]int{}
	paths := map[string]string{}
	for _, r := range c.appendix {
		if !docsfmt.ValidPageID(r.ID) {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: ID %q has a wrong format (T01-T51, A01-A36, H01-H12 or <XX>-<NN> for ST, LN, GQ, GR, CL, DP, RF, MG, CP, AB, CT)", r.ID)
		}
		if first, dup := ids[r.ID]; dup {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: duplicate ID %s (first at line %d)", r.ID, first)
		}
		ids[r.ID] = r.Line
		if other, dup := paths[r.Path]; dup {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: %s is in the table twice (%s and %s)", r.Path, other, r.ID)
		}
		paths[r.Path] = r.ID
		if !strings.HasPrefix(r.Task, "P14-") {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: row %s has Task %q; it must be a P14- task", r.ID, r.Task)
		}
		isMatrix := isMatrixID(r.ID)
		if isMatrix && r.FastAPI != r.ID {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: row %s has FastAPI %q; a matrix page repeats its ID there", r.ID, r.FastAPI)
		}
		if !isMatrix && isMatrixID(r.FastAPI) {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: row %s has FastAPI %q, a matrix ID of another row", r.ID, r.FastAPI)
		}
	}
	if !c.navFound {
		return // C04 reports it
	}
	nav := c.navPages()
	for p := range nav {
		if _, ok := paths[p]; !ok {
			c.add(mkdocsPath, navLine(c.nav, p), SevError, "C05", "pages: %s is in nav but has no row in docs/design/public-docs.md appendix A", p)
		}
	}
	for _, r := range c.appendix {
		if !nav[r.Path] {
			c.add(appendixFile, r.Line, SevError, "C05", "pages: row %s (%s) is not in nav", r.ID, r.Path)
		}
	}
}

func isMatrixID(id string) bool {
	return len(id) == 3 && (id[0] == 'T' || id[0] == 'A' || id[0] == 'H') && id[1] >= '0' && id[1] <= '9' && id[2] >= '0' && id[2] <= '9'
}

func navLine(nav []docsfmt.NavEntry, p string) int {
	for _, e := range nav {
		if !e.Section && e.Path == p {
			return e.Line
		}
	}
	return 0
}

// checkConfig is C17: the base mkdocs.yml.
func (c *checker) checkConfig() {
	if c.mkdocsErr != nil {
		c.add(mkdocsPath, 0, SevError, "C17", "config: cannot read %s: %v", mkdocsPath, c.mkdocsErr)
		return
	}
	mod := c.modulePath()
	owner, repo := splitModule(mod)
	if owner == "" {
		c.add("go.mod", 0, SevError, "C17", "config: go.mod has no module github.com/<owner>/<repo> line; cannot check site_url and repo_url")
	} else {
		wantSite := fmt.Sprintf("https://%s.github.io/%s/", owner, repo)
		wantRepo := fmt.Sprintf("https://github.com/%s/%s", owner, repo)
		if v, line := docsfmt.ConfigScalar(c.mkdocs, "site_url"); v != wantSite {
			c.add(mkdocsPath, line, SevError, "C17", "config: site_url must be %s (go.mod: %s)", wantSite, mod)
		}
		if v, line := docsfmt.ConfigScalar(c.mkdocs, "repo_url"); v != wantRepo {
			c.add(mkdocsPath, line, SevError, "C17", "config: repo_url must be %s (go.mod: %s)", wantRepo, mod)
		}
	}
	names, lines, found := docsfmt.ConfigPlugins(c.mkdocs)
	if !found {
		c.add(mkdocsPath, 0, SevError, "C17", "config: plugins must list search")
	}
	hasSearch := false
	for i, n := range names {
		if n == "search" {
			hasSearch = true
			continue
		}
		c.add(mkdocsPath, lines[i], SevError, "C17", "config: plugin %q is not allowed (only search; public-docs.md section 3.8)", n)
	}
	if found && !hasSearch {
		c.add(mkdocsPath, 0, SevError, "C17", "config: plugins must list search")
	}
	for _, k := range []string{"INHERIT", "docs_dir", "site_dir"} {
		if line, ok := docsfmt.ConfigHasKey(c.mkdocs, k); ok {
			c.add(mkdocsPath, line, SevError, "C17", "config: the base configuration must not set %s (docsmacro stage writes it into each language's mkdocs.yml)", k)
		}
	}
	if line, ok := docsfmt.ConfigHasNestedKey(c.mkdocs, "theme", "custom_dir"); ok {
		c.add(mkdocsPath, line, SevError, "C17", "config: the base configuration must not set theme.custom_dir (docsmacro stage writes it)")
	}
}

// modulePath reads the module path from go.mod.
func (c *checker) modulePath() string {
	b, err := os.ReadFile(filepath.Join(c.opts.Root, "go.mod"))
	if err != nil {
		return ""
	}
	for _, l := range docsfmt.SplitLines(string(b)) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

func splitModule(mod string) (owner, repo string) {
	rest, ok := strings.CutPrefix(mod, "github.com/")
	if !ok {
		return "", ""
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", ""
	}
	return parts[0], parts[1]
}

// checkStubs is C16.
func (c *checker) checkStubs() {
	sev := SevInfo
	if c.opts.Release {
		sev = SevError
	}
	for _, p := range c.allPages() {
		if p.isStub() {
			c.add(p.Path, 1, sev, "C16", "stub: %s is still a stub", p.Rel)
		}
	}
}

// sortedKeys returns the keys of a set in order.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
