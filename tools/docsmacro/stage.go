package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

// StageOptions are the inputs of Stage.
type StageOptions struct {
	Root string // repository root
	Out  string // output directory, absolute or relative to the working directory
	Lang string // "all", "en" or a language code
}

// nonTranslated are the parts of the site that have no translation: the
// reference pages, the release notes and the generated matrix (section 2.2,
// as FastAPI's non_translated_sections).
func nonTranslated(rel string) bool {
	return strings.HasPrefix(rel, "reference/") || rel == "release-notes.md" || rel == "compatibility/matrix.md"
}

// EnabledLanguages returns "en" followed by the enabled languages of
// site/i18n/languages.tsv.
func EnabledLanguages(root string) ([]string, error) {
	langs, err := docsfmt.LoadLanguages(root)
	if err != nil {
		return nil, err
	}
	codes := []string{"en"}
	for _, l := range langs {
		if l.Enabled {
			codes = append(codes, l.Code)
		}
	}
	return codes, nil
}

// Stage writes site/build/stage/<lang>/ for the requested languages.
func Stage(opts StageOptions, log io.Writer) error {
	langs, err := docsfmt.LoadLanguages(opts.Root)
	if err != nil {
		return err
	}
	var codes []string
	switch opts.Lang {
	case "", "all":
		if codes, err = EnabledLanguages(opts.Root); err != nil {
			return err
		}
	case "en":
		codes = []string{"en"}
	default:
		found := false
		for _, l := range langs {
			if l.Code == opts.Lang {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("unknown language %q (site/i18n/languages.tsv lists: %s)", opts.Lang, languageCodes(langs))
		}
		codes = []string{opts.Lang}
	}
	var errs []error
	for _, code := range codes {
		if err := stageLang(opts, code, langs, log); err != nil {
			errs = append(errs, fmt.Errorf("language %s: %w", code, err))
			continue
		}
		fmt.Fprintf(log, "staged %s\n", filepath.Join(opts.Out, code))
	}
	return errors.Join(errs...)
}

func languageCodes(langs []docsfmt.Language) string {
	if len(langs) == 0 {
		return "none besides en"
	}
	var cs []string
	for _, l := range langs {
		cs = append(cs, l.Code)
	}
	return strings.Join(cs, ", ")
}

// stageLang builds the output of one language in memory and then writes only
// the files that changed, so that "mkdocs serve" does not see the whole tree
// disappear and come back on every restage.
func stageLang(opts StageOptions, lang string, langs []docsfmt.Language, log io.Writer) error {
	repo := docsfmt.NewRepo(opts.Root)
	site := filepath.Join(opts.Root, "site")
	strs, err := docsfmt.LoadStrings(filepath.Join(site, "i18n", lang, "strings.tsv"))
	if err != nil {
		return err
	}
	files := map[string][]byte{}

	// 1. English pages and assets.
	enRoot := filepath.Join(site, "docs", "en")
	pages := map[string]string{} // page path -> English source
	err = filepath.WalkDir(enRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(enRoot, p)
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(rel, ".md") {
			pages[rel] = string(data)
		} else {
			files["docs/"+rel] = data
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("reading site/docs/en: %w", err)
	}

	// 2. Translations replace English pages; the rest fall back to English.
	var notes translationNotes
	translated := map[string]string{}
	if lang != "en" {
		if notes, err = loadNotes(site, lang); err != nil {
			return err
		}
		base, err := os.ReadFile(filepath.Join(site, "mkdocs.yml"))
		if err != nil {
			return err
		}
		notes.siteURL, _ = docsfmt.ConfigScalar(string(base), "site_url")
		if !strings.HasSuffix(notes.siteURL, "/") {
			notes.siteURL += "/"
		}
		langRoot := filepath.Join(site, "docs", lang)
		if _, err := os.Stat(langRoot); err == nil {
			err = filepath.WalkDir(langRoot, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
					return err
				}
				rel, _ := filepath.Rel(langRoot, p)
				rel = filepath.ToSlash(rel)
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				if _, ok := pages[rel]; !ok {
					fmt.Fprintf(log, "warning: site/docs/%s/%s has no English source; ignored\n", lang, rel)
					return nil
				}
				translated[rel] = string(data)
				return nil
			})
			if err != nil {
				return fmt.Errorf("reading site/docs/%s: %w", lang, err)
			}
		}
	}

	// 3-4. Notes, directives, stub notices.
	var errs []error
	rels := make([]string, 0, len(pages))
	for rel := range pages {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		src, srcPath := pages[rel], "site/docs/en/"+rel
		tr, isTranslated := translated[rel]
		if isTranslated {
			src, srcPath = tr, "site/docs/"+lang+"/"+rel
		}
		out, err := buildPage(repo, strs, notes, lang, rel, src, pages[rel], isTranslated)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", srcPath, err))
			continue
		}
		files["docs/"+rel] = []byte(out)
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	// 5. The language's mkdocs.yml.
	cfg, err := buildConfig(opts, lang, langs, strs)
	if err != nil {
		return err
	}
	files["mkdocs.yml"] = []byte(cfg)
	return syncTree(filepath.Join(opts.Out, lang), files)
}

// translationNotes are the notices of a language (site/i18n/<lang>/*.md). The
// placeholder {en_url} in them is the URL of the English version of the page.
type translationNotes struct {
	missing, outdated, translation string
	siteURL                        string // of the English site, with a trailing slash
}

// forPage returns the note text with {en_url} filled in for the page rel.
func (n translationNotes) forPage(note, rel string) string {
	p := strings.TrimSuffix(rel, ".md")
	if path.Base(p) == "index" {
		p = strings.TrimSuffix(path.Dir(p), ".")
	}
	url := n.siteURL
	if p != "" {
		url += p + "/"
	}
	return strings.ReplaceAll(note, "{en_url}", url)
}

func loadNotes(site, lang string) (translationNotes, error) {
	var n translationNotes
	for _, f := range []struct {
		name string
		dst  *string
	}{{"missing-translation.md", &n.missing}, {"outdated-translation.md", &n.outdated}, {"translation-note.md", &n.translation}} {
		p := filepath.Join(site, "i18n", lang, f.name)
		b, err := os.ReadFile(p)
		if err != nil {
			return n, fmt.Errorf("site/i18n/%s/%s: %w", lang, f.name, err)
		}
		*f.dst = strings.TrimSpace(string(b))
	}
	return n, nil
}

// buildPage produces the final Markdown of one page.
func buildPage(repo *docsfmt.Repo, strs docsfmt.Strings, notes translationNotes, lang, rel, src, enSrc string, translated bool) (string, error) {
	text := src
	if lang != "en" {
		switch {
		case translated:
			ins := notes.forPage(notes.translation, rel)
			if got, _ := docsfmt.Parse(src).Front.Get("source_hash"); got != docsfmt.SourceHash(enSrc) {
				ins += "\n\n" + notes.forPage(notes.outdated, rel)
			}
			text = insertAfterH1(text, ins)
		default:
			text = docsfmt.SetFrontMatterKey(text, "i18n_fallback", "true")
			if !nonTranslated(rel) {
				text = insertAfterH1(text, notes.forPage(notes.missing, rel))
			}
		}
	}
	env := &docsfmt.Env{Repo: repo, Lang: lang, Page: rel, Strings: strs}
	text, _, err := env.ExpandText(text)
	if err != nil {
		return "", err
	}
	if v, _ := docsfmt.Parse(text).Front.Get("stub"); v == "true" {
		text = insertAfterH1(text, "/// warning | "+strs.Get("stub.title")+"\n\n"+strs.Get("stub.body")+"\n\n///")
	}
	return text, nil
}

// insertAfterH1 puts block (a Markdown block) after the first h1 of text, or at
// the top of the body when there is none.
func insertAfterH1(text, block string) string {
	if strings.TrimSpace(block) == "" {
		return text
	}
	doc := docsfmt.Parse(text)
	at := -1 // index of the line after which to insert; -1 means before line 0
	for i, l := range doc.Lines {
		if l.Kind == docsfmt.LineFront {
			at = i
			continue
		}
		if l.Kind == docsfmt.LineText && strings.HasPrefix(l.Text, "# ") {
			at = i
			break
		}
	}
	var out []string
	for i, l := range doc.Lines {
		out = append(out, l.Text)
		if i == at {
			out = append(out, "", block)
			if i+1 < len(doc.Lines) && strings.TrimSpace(doc.Lines[i+1].Text) != "" {
				out = append(out, "")
			}
		}
	}
	if at == -1 {
		out = append([]string{block, ""}, out...)
	}
	return strings.Join(out, "\n") + "\n"
}

// buildConfig writes the mkdocs.yml of one language (section 3.3).
func buildConfig(opts StageOptions, lang string, langs []docsfmt.Language, strs docsfmt.Strings) (string, error) {
	site := filepath.Join(opts.Root, "site")
	baseSrc, err := os.ReadFile(filepath.Join(site, "mkdocs.yml"))
	if err != nil {
		return "", err
	}
	siteURL, line := docsfmt.ConfigScalar(string(baseSrc), "site_url")
	if line == 0 || siteURL == "" {
		return "", errors.New("site/mkdocs.yml has no site_url")
	}
	if !strings.HasSuffix(siteURL, "/") {
		siteURL += "/"
	}
	outLang := filepath.Join(opts.Out, lang)
	relTo := func(target string) string {
		a, err1 := filepath.Abs(outLang)
		b, err2 := filepath.Abs(target)
		if err1 != nil || err2 != nil {
			return filepath.ToSlash(target)
		}
		r, err := filepath.Rel(a, b)
		if err != nil {
			return filepath.ToSlash(target)
		}
		return filepath.ToSlash(r)
	}
	html := filepath.Join(filepath.Dir(opts.Out), "html")
	var b strings.Builder
	b.WriteString("# Generated by docsmacro stage from site/mkdocs.yml. Do not edit.\n")
	fmt.Fprintf(&b, "INHERIT: %s\n", relTo(filepath.Join(site, "mkdocs.yml")))
	b.WriteString("docs_dir: docs\n")
	if lang == "en" {
		fmt.Fprintf(&b, "site_dir: %s\n", relTo(html))
	} else {
		fmt.Fprintf(&b, "site_dir: %s\n", relTo(filepath.Join(html, lang)))
		fmt.Fprintf(&b, "site_url: %s%s/\n", siteURL, lang)
		fmt.Fprintf(&b, "site_description: %s\n", quote(strs.Get("site_description")))
	}
	fmt.Fprintf(&b, "edit_uri: edit/main/site/docs/%s/\n", lang)
	b.WriteString("theme:\n")
	fmt.Fprintf(&b, "  language: %s\n", lang)
	fmt.Fprintf(&b, "  custom_dir: %s\n", relTo(filepath.Join(site, "overrides")))

	var cur *docsfmt.Language
	var enabled []docsfmt.Language
	for i, l := range langs {
		if l.Enabled {
			enabled = append(enabled, l)
		}
		if l.Code == lang {
			cur = &langs[i]
		}
	}
	if cur != nil && cur.SearchLang != "" {
		b.WriteString("plugins:\n  - search:\n      lang: [" + strings.Join(strings.Split(cur.SearchLang, ","), ", ") + "]\n")
	}
	if len(enabled) > 0 {
		b.WriteString("extra:\n  alternate:\n")
		fmt.Fprintf(&b, "    - {name: English, link: %s, lang: en}\n", siteURL)
		for _, l := range enabled {
			fmt.Fprintf(&b, "    - {name: %s, link: %s%s/, lang: %s}\n", quote(l.Name), siteURL, l.Code, l.Code)
		}
	}
	if lang != "en" {
		entries, problems, found := docsfmt.ParseNav(string(baseSrc))
		if !found || len(problems) > 0 {
			return "", fmt.Errorf("site/mkdocs.yml: the nav is missing or unsupported (run go run ./tools/docscheck)")
		}
		trans := map[string]string{}
		rows, err := docsfmt.ReadTSV(filepath.Join(site, "i18n", lang, "nav.tsv"))
		if err != nil {
			return "", fmt.Errorf("site/i18n/%s/nav.tsv: %w", lang, err)
		}
		for _, r := range rows {
			if len(r.Fields) < 2 {
				return "", fmt.Errorf("site/i18n/%s/nav.tsv:%d: want English<TAB>translation", lang, r.Line)
			}
			trans[r.Fields[0]] = r.Fields[1]
		}
		b.WriteString(docsfmt.RenderNav(entries, trans))
	}
	return b.String(), nil
}

func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// syncTree makes dst contain exactly files (path relative to dst -> content):
// it writes the files whose content differs and removes the others.
func syncTree(dst string, files map[string][]byte) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	existing := map[string]bool{}
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dst, p)
		existing[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(dst, filepath.FromSlash(n))
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, files[n]) {
			delete(existing, n)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, files[n], 0o644); err != nil {
			return err
		}
		delete(existing, n)
	}
	for n := range existing {
		if err := os.Remove(filepath.Join(dst, filepath.FromSlash(n))); err != nil {
			return err
		}
	}
	// remove directories that became empty
	var dirs []string
	_ = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != dst {
			dirs = append(dirs, p)
		}
		return nil
	})
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, d := range dirs {
		_ = os.Remove(d) // fails (and is ignored) when the directory is not empty
	}
	return nil
}

// Show prints the lines that a directive with the given target and regions
// would show, numbered the way hl[...] counts them (docs/design/public-docs.md
// section 4.3).
func Show(root, target string, regions []string, w io.Writer) error {
	if err := docsfmt.CheckTarget(target); err != nil {
		return err
	}
	repo := docsfmt.NewRepo(root)
	src, err := repo.Source(target)
	if err != nil {
		return err
	}
	sn, err := src.Snippet(regions)
	if err != nil {
		return err
	}
	n := 0
	for _, l := range sn.Lines {
		if l.Ellipsis {
			fmt.Fprintf(w, "     %s\n", l.Text)
			continue
		}
		n++
		fmt.Fprintf(w, "%4d %s\n", n, l.Text)
	}
	return nil
}

// Stamp writes the current source_hash of the English page into the front
// matter of a translated page (section 2.6).
func Stamp(root, file string, w io.Writer) error {
	abs := file
	if !filepath.IsAbs(abs) {
		if _, err := os.Stat(abs); err != nil {
			abs = filepath.Join(root, file)
		}
	}
	rel, err := filepath.Rel(filepath.Join(root, "site", "docs"), abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return usageErr("%s is not under site/docs/", file)
	}
	rel = filepath.ToSlash(rel)
	lang, page, ok := strings.Cut(rel, "/")
	if !ok || lang == "en" || !strings.HasSuffix(page, ".md") {
		return usageErr("%s is not a translated page (site/docs/<lang>/<page>.md with a language other than en)", file)
	}
	enSrc, err := os.ReadFile(filepath.Join(root, "site", "docs", "en", filepath.FromSlash(page)))
	if err != nil {
		return fmt.Errorf("the English page of %s: %w", file, err)
	}
	cur, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	hash := docsfmt.SourceHash(string(enSrc))
	if err := os.WriteFile(abs, []byte(docsfmt.SetFrontMatterKey(string(cur), "source_hash", hash)), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s: source_hash %s\n", path.Join("site/docs", rel), hash)
	return nil
}

// fingerprint hashes the names, sizes and modification times of the files that
// stage reads, so that Watch can tell when to stage again.
func fingerprint(root string) string {
	h := sha256.New()
	for _, p := range []string{"site/docs", "site/i18n", "site/snippets", "site/mkdocs.yml", "site/overrides", "examples", "compat/testdata/golden", "compat/cases", "docs/compat.md", "docs/benchmarks.md", "CHANGELOG.md"} {
		_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(p)), func(q string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if info, err := d.Info(); err == nil {
				fmt.Fprintf(h, "%s|%d|%d\n", q, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return hex.EncodeToString(h.Sum(nil))
}
