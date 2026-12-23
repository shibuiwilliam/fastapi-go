package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// checkI18n is C15 (public-docs.md section 2.6).
func (c *checker) checkI18n() {
	for _, lang := range c.langs() {
		tree := c.pages[lang]
		var rels []string
		for rel := range tree {
			rels = append(rels, rel)
		}
		sort.Strings(rels)
		for _, rel := range rels {
			p := tree[rel]
			en := c.pages["en"][rel]
			switch {
			case en == nil:
				c.add(p.Path, 0, SevError, "C15", "i18n: %s/%s has no English source", lang, rel)
				continue
			case nonTranslated(rel):
				c.add(p.Path, 0, SevError, "C15", "i18n: %s/%s must not exist: %s is not translated (the site shows the English page)", lang, rel, rel)
				continue
			}
			c.compareStructure(lang, p, en)
			want := docsfmt.SourceHash(en.Src)
			got, _ := p.Doc.Front.Get("source_hash")
			if got != want {
				shown := got
				if shown == "" {
					shown = "none"
				}
				c.add(p.Path, 1, SevWarning, "C15", "i18n: %s/%s is outdated (source_hash %s != %s); update it and run \"go run ./tools/docsmacro stamp %s\"", lang, rel, shown, want, p.Path)
			}
		}
		c.reportMissing(lang, tree)
		if l := c.language(lang); l != nil && l.Enabled {
			c.checkLangFiles(lang)
		}
	}
}

func (c *checker) language(code string) *docsfmt.Language {
	for i := range c.languages {
		if c.languages[i].Code == code {
			return &c.languages[i]
		}
	}
	return nil
}

// reportMissing prints one info finding for the pages that a language lacks.
func (c *checker) reportMissing(lang string, tree map[string]*pageFile) {
	var missing []string
	total := 0
	for _, rel := range c.enRels {
		if nonTranslated(rel) {
			continue
		}
		total++
		if tree[rel] == nil {
			missing = append(missing, rel)
		}
	}
	if len(missing) == 0 {
		return
	}
	shown := missing
	if len(shown) > 20 {
		shown = shown[:20]
	}
	c.add("site/docs/"+lang, 0, SevInfo, "C15", "i18n: %s: %d of %d pages are not translated yet (%s%s)", lang, len(missing), total, strings.Join(shown, ", "), moreSuffix(len(missing), 20))
}

// checkLangFiles checks what an enabled language needs besides pages: the
// section titles of the nav and the three notices.
func (c *checker) checkLangFiles(lang string) {
	base := filepath.Join(c.opts.Root, "site", "i18n", lang)
	for _, f := range []string{"missing-translation.md", "outdated-translation.md", "translation-note.md"} {
		if _, err := os.Stat(filepath.Join(base, f)); err != nil {
			c.add("site/i18n/"+lang+"/"+f, 0, SevError, "C15", "i18n: site/i18n/%s/%s is missing; language %s is enabled", lang, f, lang)
		}
	}
	navFile := "site/i18n/" + lang + "/nav.tsv"
	rows, err := docsfmt.ReadTSV(filepath.Join(base, "nav.tsv"))
	if err != nil {
		c.add(navFile, 0, SevError, "C15", "i18n: %s is missing; language %s is enabled", navFile, lang)
		return
	}
	have := map[string]bool{}
	for _, r := range rows {
		if len(r.Fields) < 2 || strings.TrimSpace(r.Fields[1]) == "" {
			c.add(navFile, r.Line, SevError, "C15", "i18n: %s:%d must be \"English section title<TAB>translation\"", navFile, r.Line)
			continue
		}
		have[r.Fields[0]] = true
	}
	titles := map[string]bool{}
	for _, t := range docsfmt.NavSections(c.nav) {
		titles[t] = true
		if !have[t] {
			c.add(navFile, 0, SevError, "C15", "i18n: %s has no translation for the nav section %q", navFile, t)
		}
	}
	for _, r := range rows {
		if len(r.Fields) >= 2 && !titles[r.Fields[0]] {
			c.add(navFile, r.Line, SevWarning, "C15", "i18n: %s translates %q, which is not a section of the nav", navFile, r.Fields[0])
		}
	}
}

// structure is what a translation must share with its English page.
type structure struct {
	includes []docsfmt.Directive // in order, with line numbers
	ids      []string            // h2-h4 ids in order
	links    []string            // destinations, sorted
	blocks   []string            // language of each fenced block in order
}

func structureOf(p *pageFile) structure {
	var s structure
	for _, l := range p.Doc.Lines {
		if l.Kind == docsfmt.LineText && docsfmt.IsDirectiveLine(l.Text) {
			s.includes = append(s.includes, docsfmt.Directive{Line: l.N, Raw: strings.TrimSpace(l.Text)})
		}
		if l.Kind == docsfmt.LineFenceOpen {
			s.blocks = append(s.blocks, l.Lang)
		}
	}
	for _, h := range p.Doc.Headings() {
		if h.Level >= 2 && h.Level <= 4 {
			s.ids = append(s.ids, h.ID)
		}
	}
	for _, lk := range p.Doc.Links() {
		s.links = append(s.links, lk.Dest)
	}
	sort.Strings(s.links)
	return s
}

// compareStructure reports the differences between a translation and its
// English page: directives, heading ids, links and code blocks (comments inside
// a code block may be translated; its language and count may not change).
func (c *checker) compareStructure(lang string, p, en *pageFile) {
	a, b := structureOf(en), structureOf(p)
	name := lang + "/" + p.Rel
	for i := 0; i < len(a.includes) || i < len(b.includes); i++ {
		switch {
		case i >= len(b.includes):
			c.add(p.Path, 0, SevError, "C15", "i18n: %s: includes differ from the English page: missing %s", name, a.includes[i].Raw)
			i = len(a.includes)
		case i >= len(a.includes):
			c.add(p.Path, b.includes[i].Line, SevError, "C15", "i18n: %s: includes differ from the English page at line %d (unexpected %s)", name, b.includes[i].Line, b.includes[i].Raw)
			i = len(b.includes)
		case a.includes[i].Raw != b.includes[i].Raw:
			c.add(p.Path, b.includes[i].Line, SevError, "C15", "i18n: %s: includes differ from the English page at line %d (expected %s)", name, b.includes[i].Line, a.includes[i].Raw)
			i = max(len(a.includes), len(b.includes))
		}
	}
	if !equalStrings(a.ids, b.ids) {
		c.add(p.Path, 0, SevError, "C15", "i18n: %s: heading ids differ from the English page (English: %s; here: %s)", name, joinIDs(a.ids), joinIDs(b.ids))
	}
	if !equalStrings(a.links, b.links) {
		c.add(p.Path, 0, SevError, "C15", "i18n: %s: links differ from the English page (%s)", name, multisetDiff(a.links, b.links))
	}
	if !equalStrings(a.blocks, b.blocks) {
		c.add(p.Path, 0, SevError, "C15", "i18n: %s: code blocks differ from the English page (English has %d: %s; here %d: %s)", name, len(a.blocks), joinIDs(a.blocks), len(b.blocks), joinIDs(b.blocks))
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func joinIDs(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		if id == "" {
			id = "<no id>"
		}
		out[i] = id
	}
	return strings.Join(out, ", ")
}

// multisetDiff describes the destinations that are in one sorted list and not in the other.
func multisetDiff(en, tr []string) string {
	count := map[string]int{}
	for _, x := range en {
		count[x]++
	}
	for _, x := range tr {
		count[x]--
	}
	var missing, extra []string
	for k, n := range count {
		for ; n > 0; n-- {
			missing = append(missing, k)
		}
		for ; n < 0; n++ {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return fmt.Sprintf("missing: %s; extra: %s", orNone(missing), orNone(extra))
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}
