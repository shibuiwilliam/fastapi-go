package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

const differencesID = "differences-from-fastapi"

// checkCompat is C06: every row of docs/compat.md section 3 has a page of the
// same path that is in the nav and in appendix A under the same ID; the state
// is a known one; and the page has its "Differences from FastAPI" section.
// (An @fastapi directive that fails to expand is reported by the include pass.)
func (c *checker) checkCompat() {
	const compatFile = "docs/compat.md"
	if c.compatErr != nil {
		c.add(compatFile, 0, SevError, "C06", "compat: cannot read %s: %v", compatFile, c.compatErr)
		return
	}
	if len(c.compat) == 0 {
		c.add(compatFile, 0, SevError, "C06", "compat: no matrix rows found in section 3 of %s", compatFile)
		return
	}
	nav := c.navPages()
	appendixByID := map[string]docsfmt.PageRow{}
	appendixByPath := map[string]docsfmt.PageRow{}
	for _, r := range c.appendix {
		appendixByID[r.ID] = r
		appendixByPath[r.Path] = r
	}
	matrixPath := map[string]bool{}
	for _, row := range c.compat {
		matrixPath[row.Path] = true
		page := c.pages["en"][row.Path]
		if page == nil {
			c.add(compatFile, row.Line, SevError, "C06", "compat: %s %s has no page at site/docs/en/%s", row.ID, row.Path, row.Path)
			continue
		}
		if c.navFound && !nav[row.Path] {
			c.add(compatFile, row.Line, SevError, "C06", "compat: %s %s is not in nav", row.ID, row.Path)
		}
		if a, ok := appendixByID[row.ID]; c.appendixErr == nil && (!ok || a.Path != row.Path) {
			got := "no row"
			if ok {
				got = "path " + a.Path
			}
			c.add(compatFile, row.Line, SevError, "C06", "compat: %s %s does not match appendix A (%s)", row.ID, row.Path, got)
		}
		key := docsfmt.StatusKey(row.Status)
		if key == "" {
			c.add(compatFile, row.Line, SevError, "C06", "compat: unknown state %q for %s in docs/compat.md; add it to the status table (public-docs.md section 4.5)", row.Status, row.ID)
		}
		if c.opts.Release && key == docsfmt.StatusUnverified {
			c.add(compatFile, row.Line, SevError, "C06", "compat: %s %s is still %q (not verified against FastAPI); decide its state in P13-04 before the release", row.ID, row.Path, row.Status)
		}
		if page.isStub() {
			continue
		}
		c.checkDifferences(page, true)
	}
	// Pages of appendix A with a Differences entry that are not matrix pages.
	for _, r := range c.appendix {
		if matrixPath[r.Path] || r.Differences == docsfmt.Dash {
			continue
		}
		page := c.pages["en"][r.Path]
		if page == nil || page.isStub() {
			continue
		}
		c.checkDifferences(page, false)
	}
	// A matrix ID in appendix A without a row in compat.md.
	known := map[string]bool{}
	for _, row := range c.compat {
		known[row.ID] = true
	}
	for _, r := range c.appendix {
		if isMatrixID(r.ID) && !known[r.ID] {
			c.add("docs/design/public-docs.md", r.Line, SevError, "C06", "compat: row %s (%s) is a matrix ID but docs/compat.md section 3 has no such row", r.ID, r.Path)
		}
	}
}

// checkDifferences checks the "Differences from FastAPI" section of a page.
// A matrix page (matrix true) also needs the {* @fastapi *} line; the matrix
// index pages need only that line.
func (c *checker) checkDifferences(p *pageFile, matrix bool) {
	isIndex := strings.HasSuffix(p.Rel, "index.md") && (p.Rel == "index.md" || strings.HasSuffix(p.Rel, "/index.md"))
	if matrix && isIndex {
		if !hasDirective(p, "@fastapi") {
			c.add(p.Path, 0, SevError, "C06", "compat: %s lacks {* @fastapi *}", p.Rel)
		}
		return
	}
	var h *docsfmt.Heading
	hs := p.Doc.Headings()
	for i := range hs {
		if hs[i].Level == 2 && hs[i].ID == differencesID {
			h = &hs[i]
			break
		}
	}
	if h == nil {
		c.add(p.Path, 0, SevError, "C06", "compat: %s lacks the \"Differences from FastAPI\" section (## Differences from FastAPI { #%s })", p.Rel, differencesID)
		return
	}
	if h.Text != "Differences from FastAPI" {
		c.add(p.Path, h.Line, SevError, "C06", "compat: the heading must read \"Differences from FastAPI\", not %q", h.Text)
	}
	if !matrix {
		return
	}
	// the first non-blank line after the heading must be {* @fastapi *}
	for _, l := range p.Doc.Lines[h.Line:] {
		if strings.TrimSpace(l.Text) == "" {
			continue
		}
		if strings.TrimSpace(l.Text) != "{* @fastapi *}" {
			c.add(p.Path, l.N, SevError, "C06", "compat: the section must start with {* @fastapi *}")
		}
		return
	}
	c.add(p.Path, h.Line, SevError, "C06", "compat: the section must start with {* @fastapi *}")
}

func hasDirective(p *pageFile, target string) bool {
	for _, l := range p.Doc.Lines {
		if l.Kind == docsfmt.LineText && strings.TrimSpace(l.Text) == "{* "+target+" *}" {
			return true
		}
	}
	return false
}

// checkExamples is C07 (the include pass has recorded what the pages include).
func (c *checker) checkExamples() {
	c.loadRegions()
	allow, allowErrs := c.loadUnreferenced()
	for _, e := range allowErrs {
		c.add("site/docscheck/unreferenced-examples.txt", e.line, SevError, "C07", "examples: %s", e.msg)
	}
	listedBy := map[string][]docsfmt.PageRow{} // examples/<dir> -> appendix rows that list it
	for _, r := range c.appendix {
		for _, e := range r.Examples {
			listedBy[e] = append(listedBy[e], r)
		}
	}
	// (a) every example directory is included somewhere
	entries, _ := os.ReadDir(filepath.Join(c.opts.Root, "examples"))
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), "_") && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, "examples/"+e.Name())
		}
	}
	sort.Strings(dirs)
	var pending []string // not included yet, and every page that lists them is a stub
	for _, dir := range dirs {
		if c.usedExamples[dir] || allow[dir] {
			continue
		}
		rows := listedBy[dir]
		switch {
		case len(rows) == 0:
			// While pages are still being written, an example can precede the
			// row of appendix A that will list it: a warning until no stub is left.
			sev := SevError
			if c.hasStubs() {
				sev = SevWarning
			}
			c.add(dir, 0, sev, "C07", "examples: %s is not included by any page (list it in site/docscheck/unreferenced-examples.txt with a reason if intended)", dir)
		case allStubs(c, rows):
			pending = append(pending, dir)
		}
	}
	if len(pending) > 0 {
		shown := pending
		if len(shown) > 5 {
			shown = shown[:5]
		}
		c.add("examples", 0, SevWarning, "C07", "examples: %d example directories are not included yet because the pages that list them are stubs (%s%s)", len(pending), strings.Join(shown, ", "), moreSuffix(len(pending), 5))
	}
	// (b) the examples that appendix A lists are included by their page
	for _, r := range c.appendix {
		page := c.pages["en"][r.Path]
		if page == nil || page.isStub() {
			continue
		}
		included := c.pageExamples(page)
		for _, e := range r.Examples {
			if !included[e] {
				c.add("docs/design/public-docs.md", r.Line, SevError, "C07", "pages: row %s lists %s but %s does not include it", r.ID, e, r.Path)
			}
		}
	}
	// (c) regions that no page uses
	var refs []docsfmt.RegionRef
	for ref := range c.definedRegions {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].File != refs[j].File {
			return refs[i].File < refs[j].File
		}
		return refs[i].Name < refs[j].Name
	})
	for _, ref := range refs {
		if !c.usedRegions[ref] {
			c.add(ref.File, c.definedRegions[ref], SevWarning, "C07", "examples: region %q in %s is never included", ref.Name, ref.File)
		}
	}
}

func allStubs(c *checker, rows []docsfmt.PageRow) bool {
	for _, r := range rows {
		if p := c.pages["en"][r.Path]; p != nil && !p.isStub() {
			return false
		}
	}
	return true
}

// pageExamples returns the example directories that a page includes directly.
func (c *checker) pageExamples(p *pageFile) map[string]bool {
	out := map[string]bool{}
	env := &docsfmt.Env{Repo: c.repo, Lang: "en", Page: p.Rel, Strings: docsfmt.DefaultStrings()}
	for _, l := range p.Doc.Lines {
		if l.Kind != docsfmt.LineText || !docsfmt.IsDirectiveLine(l.Text) {
			continue
		}
		d, err := docsfmt.ParseDirective(l.Text)
		if err != nil {
			continue
		}
		x, err := env.Expand(d)
		if err != nil {
			continue
		}
		if x.ExampleDir != "" {
			out[x.ExampleDir] = true
		}
		for _, f := range x.Files {
			if dir, ok := exampleDirOf(f); ok {
				out[dir] = true
			}
		}
	}
	return out
}

type allowErr struct {
	line int
	msg  string
}

// loadUnreferenced reads site/docscheck/unreferenced-examples.txt.
func (c *checker) loadUnreferenced() (map[string]bool, []allowErr) {
	set := map[string]bool{}
	var errs []allowErr
	rows, err := docsfmt.ReadTSV(filepath.Join(c.opts.Root, "site", "docscheck", "unreferenced-examples.txt"))
	if err != nil {
		return set, nil
	}
	for _, r := range rows {
		dir := strings.TrimSpace(r.Fields[0])
		if !strings.HasPrefix(dir, "examples/") {
			errs = append(errs, allowErr{r.Line, "an entry is examples/<dir><TAB># reason, got " + dir})
			continue
		}
		if len(r.Fields) < 2 || strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Fields[1]), "#")) == "" {
			errs = append(errs, allowErr{r.Line, dir + " has no reason (examples/<dir><TAB># reason)"})
		}
		set[strings.TrimRight(dir, "/")] = true
	}
	return set, errs
}

// hasStubs reports whether any English page is still a stub.
func (c *checker) hasStubs() bool {
	for _, p := range c.pages["en"] {
		if p.isStub() {
			return true
		}
	}
	return false
}
