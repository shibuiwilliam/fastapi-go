package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// Severity of a finding.
type Severity string

// The severities. Errors fail the run; with -strict warnings fail it too;
// info findings are only counted (and printed with -v).
const (
	SevError   Severity = "error"
	SevWarning Severity = "warning"
	SevInfo    Severity = "info"
)

// Finding is one result of a check.
type Finding struct {
	Path     string   `json:"path"`
	Line     int      `json:"line"`
	Severity Severity `json:"severity"`
	Check    string   `json:"check"`
	Message  string   `json:"message"`
}

func (f Finding) String() string {
	loc := f.Path
	if f.Line > 0 {
		loc = fmt.Sprintf("%s:%d", f.Path, f.Line)
	}
	return fmt.Sprintf("%s: %s: [%s] %s", loc, f.Severity, f.Check, f.Message)
}

// Options are the inputs of Run.
type Options struct {
	Root    string
	Release bool     // stubs and "not started" matrix rows are errors
	Langs   []string // languages to check besides en; empty means every language that has a tree or is enabled
	Only    []string // check ids to run (for tests); empty means all
}

// pageFile is a Markdown page of one language tree.
type pageFile struct {
	Lang string
	Rel  string // path below site/docs/<lang>/
	Path string // repository-relative path
	Src  string
	Doc  *docsfmt.Doc
}

func (p *pageFile) isStub() bool {
	v, _ := p.Doc.Front.Get("stub")
	return v == "true"
}

// checker holds what the checks share.
type checker struct {
	opts Options
	repo *docsfmt.Repo
	out  []Finding

	// mkdocs.yml
	mkdocs         string
	mkdocsErr      error
	nav            []docsfmt.NavEntry
	navProblems    []docsfmt.NavProblem
	navFound       bool
	languages      []docsfmt.Language
	langDirs       []string                        // language trees present under site/docs (besides en)
	pages          map[string]map[string]*pageFile // lang -> rel -> page
	enRels         []string
	appendix       []docsfmt.PageRow
	appendixErr    error
	appendixProbs  []docsfmt.PageTableProblem
	compat         []docsfmt.CompatRow
	compatErr      error
	usedExamples   map[string]bool // examples/<dir> included by a page
	usedRegions    map[docsfmt.RegionRef]bool
	definedRegions map[docsfmt.RegionRef]int // region -> line of its marker
	regionsLoaded  bool
}

func (c *checker) add(p string, line int, sev Severity, check, format string, args ...any) {
	c.out = append(c.out, Finding{Path: p, Line: line, Severity: sev, Check: check, Message: fmt.Sprintf(format, args...)})
}

func (c *checker) wants(id string) bool {
	if len(c.opts.Only) == 0 {
		return true
	}
	for _, o := range c.opts.Only {
		if o == id {
			return true
		}
	}
	return false
}

// Run runs the checks and returns the findings sorted by file and line.
func Run(opts Options) ([]Finding, error) {
	c := &checker{opts: opts, repo: docsfmt.NewRepo(opts.Root), pages: map[string]map[string]*pageFile{},
		usedExamples: map[string]bool{}, usedRegions: map[docsfmt.RegionRef]bool{}, definedRegions: map[docsfmt.RegionRef]int{}}
	if err := c.load(); err != nil {
		return nil, err
	}
	checks := []struct {
		id string
		fn func()
	}{
		{"C01", c.checkIncludes}, // also C02 and the include part of C06/C07
		{"C03", c.checkLinks},
		{"C04", c.checkNav},
		{"C05", c.checkPages},
		{"C06", c.checkCompat},
		{"C07", c.checkExamples},
		{"C08", c.checkHeadings},
		{"C09", c.checkCode},
		{"C10", c.checkGlossary},
		{"C11", c.checkStyle},
		{"C12", c.checkImages},
		{"C13", c.checkFrontMatter},
		{"C14", c.checkReference},
		{"C15", c.checkI18n},
		{"C16", c.checkStubs},
		{"C17", c.checkConfig},
		{"C18", c.checkReadme},
		{"C19", c.checkInternalIDs},
		{"C20", c.checkMakeTargets},
	}
	for _, ch := range checks {
		if ch.id == "C01" {
			// the include pass produces C01, C02 and the compat part of C06;
			// it also feeds C07
			if c.wants("C01") || c.wants("C02") || c.wants("C07") || c.wants("C06") {
				ch.fn()
			}
			continue
		}
		if c.wants(ch.id) {
			ch.fn()
		}
	}
	out := c.filter()
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Check < b.Check
	})
	return out, nil
}

// filter drops the findings of checks that were not asked for (the include
// pass emits C01, C02 and C06 findings together).
func (c *checker) filter() []Finding {
	if len(c.opts.Only) == 0 {
		return dedupe(c.out)
	}
	var out []Finding
	for _, f := range c.out {
		if c.wants(f.Check) {
			out = append(out, f)
		}
	}
	return dedupe(out)
}

func dedupe(in []Finding) []Finding {
	seen := map[Finding]bool{}
	var out []Finding
	for _, f := range in {
		if seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// load reads everything the checks need. Missing optional inputs are not
// errors here; the checks that need them report their absence.
func (c *checker) load() error {
	root := c.opts.Root
	if _, err := os.Stat(filepath.Join(root, "site")); err != nil {
		return fmt.Errorf("%s does not look like the repository root (no site/ directory)", root)
	}
	b, err := os.ReadFile(filepath.Join(root, "site", "mkdocs.yml"))
	c.mkdocs, c.mkdocsErr = string(b), err
	if err == nil {
		c.nav, c.navProblems, c.navFound = docsfmt.ParseNav(c.mkdocs)
	}
	if c.languages, err = docsfmt.LoadLanguages(root); err != nil {
		return err
	}
	docsRoot := filepath.Join(root, "site", "docs")
	entries, err := os.ReadDir(docsRoot)
	if err != nil {
		return fmt.Errorf("reading site/docs: %w", err)
	}
	var langs []string
	for _, e := range entries {
		if e.IsDir() {
			langs = append(langs, e.Name())
		}
	}
	for _, l := range langs {
		if err := c.loadTree(l); err != nil {
			return err
		}
		if l != "en" {
			c.langDirs = append(c.langDirs, l)
		}
	}
	if c.pages["en"] == nil {
		c.pages["en"] = map[string]*pageFile{}
	}
	for rel := range c.pages["en"] {
		c.enRels = append(c.enRels, rel)
	}
	sort.Strings(c.enRels)

	if data, err := os.ReadFile(filepath.Join(root, "docs", "design", "public-docs.md")); err != nil {
		c.appendixErr = err
	} else {
		c.appendix, c.appendixProbs = docsfmt.ParsePageTables(string(data))
	}
	c.compat, c.compatErr = c.repo.Compat()
	return nil
}

func (c *checker) loadTree(lang string) error {
	base := filepath.Join(c.opts.Root, "site", "docs", lang)
	c.pages[lang] = map[string]*pageFile{}
	return filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		rel = filepath.ToSlash(rel)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(bytes.ToValidUTF8(b, []byte("�")))
		c.pages[lang][rel] = &pageFile{Lang: lang, Rel: rel, Path: path.Join("site/docs", lang, rel), Src: src, Doc: docsfmt.Parse(src)}
		return nil
	})
}

// langs returns the language trees to check besides English, honoring -lang.
func (c *checker) langs() []string {
	set := map[string]bool{}
	for _, l := range c.langDirs {
		set[l] = true
	}
	for _, l := range c.languages {
		if l.Enabled {
			set[l.Code] = true
		}
	}
	var out []string
	for l := range set {
		if len(c.opts.Langs) > 0 && !contains(c.opts.Langs, l) {
			continue
		}
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// allPages returns the pages of every checked tree, English first, sorted by path.
func (c *checker) allPages() []*pageFile {
	var out []*pageFile
	for _, rel := range c.enRels {
		out = append(out, c.pages["en"][rel])
	}
	for _, l := range c.langs() {
		var rels []string
		for rel := range c.pages[l] {
			rels = append(rels, rel)
		}
		sort.Strings(rels)
		for _, rel := range rels {
			out = append(out, c.pages[l][rel])
		}
	}
	return out
}

// nonTranslated mirrors docsmacro: no translation exists for these.
func nonTranslated(rel string) bool {
	return strings.HasPrefix(rel, "reference/") || rel == "release-notes.md" || rel == "compatibility/matrix.md"
}
