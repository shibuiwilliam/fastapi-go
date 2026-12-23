package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// goldenLineLimit is the longest golden output a page may show (C02).
const goldenLineLimit = 60

// loadRegions finds the region markers of every file under examples/ so that
// C01 can report broken markers and C07 can report regions that no page uses.
func (c *checker) loadRegions() {
	if c.regionsLoaded {
		return
	}
	c.regionsLoaded = true
	base := filepath.Join(c.opts.Root, "examples")
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == ".git" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 4<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte("docs:")) {
			return nil
		}
		rel, _ := filepath.Rel(c.opts.Root, p)
		rel = filepath.ToSlash(rel)
		src, err := docsfmt.ParseSource(rel, b)
		if err != nil {
			c.add(rel, markerErrLine(err), SevError, "C01", "include: %s", trimPos(err.Error(), rel))
			return nil
		}
		for name, r := range src.Regions {
			c.definedRegions[docsfmt.RegionRef{File: rel, Name: name}] = r.Start
		}
		return nil
	})
}

// markerErrLine extracts N from "path:N: message".
func markerErrLine(err error) int {
	parts := strings.SplitN(err.Error(), ":", 3)
	if len(parts) == 3 {
		var n int
		if _, e := fmt.Sscanf(parts[1], "%d", &n); e == nil {
			return n
		}
	}
	return 0
}

func trimPos(msg, rel string) string {
	if rest, ok := strings.CutPrefix(msg, rel+":"); ok {
		if _, after, ok := strings.Cut(rest, ": "); ok {
			return after
		}
	}
	return msg
}

// checkIncludes expands every directive of every page and snippet: C01 (the
// directive and its target), C02 (golden output), and C06 for @fastapi and
// @matrix. It records what the pages include for C07.
func (c *checker) checkIncludes() {
	c.loadRegions()
	for _, p := range c.allPages() {
		c.checkPageIncludes(p)
	}
	// snippets are checked on their own, in every language directory
	for _, lang := range append([]string{"en"}, c.snippetLangs()...) {
		dir := filepath.Join(c.opts.Root, "site", "snippets", lang)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			rel := "site/snippets/" + lang + "/" + e.Name()
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			c.checkText(rel, string(b), lang, "snippet.md", 1, false)
		}
	}
}

func (c *checker) snippetLangs() []string {
	entries, err := os.ReadDir(filepath.Join(c.opts.Root, "site", "snippets"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "en" {
			out = append(out, e.Name())
		}
	}
	return out
}

func (c *checker) checkPageIncludes(p *pageFile) {
	c.checkText(p.Path, p.Src, p.Lang, p.Rel, 1, true)
}

// checkText expands the directives of one Markdown text.
func (c *checker) checkText(file, src, lang, page string, _ int, isPage bool) {
	strs, err := docsfmt.LoadStrings(filepath.Join(c.opts.Root, "site", "i18n", lang, "strings.tsv"))
	if err != nil {
		strs = docsfmt.DefaultStrings()
	}
	env := &docsfmt.Env{Repo: c.repo, Lang: lang, Page: page, Strings: strs}
	doc := docsfmt.Parse(src)
	for _, l := range doc.Lines {
		if l.Kind != docsfmt.LineText {
			continue
		}
		t := strings.TrimSpace(l.Text)
		if !docsfmt.IsDirectiveLine(l.Text) {
			if strings.HasPrefix(t, "{*") {
				c.add(file, l.N, SevError, "C01", "include: a directive must be on one line and end with *}: %s", t)
			}
			continue
		}
		d, err := docsfmt.ParseDirective(l.Text)
		if err != nil {
			c.add(file, l.N, SevError, "C01", "include: %v", err)
			continue
		}
		d.Line = l.N
		if d.IsBuiltin() && !isPage {
			c.add(file, l.N, SevError, "C01", "include: %s is only valid in a page of the site, not in a snippet", d.Target)
			continue
		}
		x, err := env.Expand(d)
		if err != nil {
			c.addExpandError(file, l.N, err)
			continue
		}
		for _, r := range x.Regions {
			c.usedRegions[r] = true
		}
		if x.ExampleDir != "" {
			c.usedExamples[x.ExampleDir] = true
		}
		if x.Golden && x.Lines > goldenLineLimit {
			c.add(file, l.N, SevWarning, "C02", "golden: the output is %d lines (limit %d); select less with case[...] or path[...]", x.Lines, goldenLineLimit)
		}
		// Files a snippet pulls in count as included too.
		for _, f := range x.Files {
			if dir, ok := exampleDirOf(f); ok {
				c.usedExamples[dir] = true
			}
		}
	}
}

func exampleDirOf(f string) (string, bool) {
	rest, ok := strings.CutPrefix(f, "examples/")
	if !ok {
		return "", false
	}
	dir, _, _ := strings.Cut(rest, "/")
	if dir == "" || strings.HasPrefix(dir, "_") {
		return "", false
	}
	return "examples/" + dir, true
}

func (c *checker) addExpandError(file string, line int, err error) {
	var e *docsfmt.Error
	if errors.As(err, &e) {
		check := "C01"
		switch e.Check {
		case "golden":
			check = "C02"
		case "compat":
			check = "C06"
		}
		sev := SevError
		if e.Warning {
			sev = SevWarning
		}
		c.add(file, line, sev, check, "%s", e.Error())
		return
	}
	c.add(file, line, SevError, "C01", "include: %v", err)
}
