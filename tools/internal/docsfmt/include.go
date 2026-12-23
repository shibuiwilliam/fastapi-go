package docsfmt

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Repo reads files of the repository and caches what it parses. The expansion
// of directives (docsmacro) and their validation (docscheck) share it.
type Repo struct {
	Root string

	sources map[string]*Source
	srcErr  map[string]error
	compat  []CompatRow
	compatE error
	loaded  bool
}

// NewRepo returns a Repo for the repository root.
func NewRepo(root string) *Repo {
	return &Repo{Root: root, sources: map[string]*Source{}, srcErr: map[string]error{}}
}

// Abs returns the file system path of a repository-relative path.
func (r *Repo) Abs(rel string) string { return filepath.Join(r.Root, filepath.FromSlash(rel)) }

// ReadFile reads a repository-relative file.
func (r *Repo) ReadFile(rel string) ([]byte, error) { return os.ReadFile(r.Abs(rel)) }

// Source loads (once) a file with its region markers.
func (r *Repo) Source(rel string) (*Source, error) {
	if s, ok := r.sources[rel]; ok {
		return s, r.srcErr[rel]
	}
	b, err := r.ReadFile(rel)
	if err != nil {
		r.sources[rel], r.srcErr[rel] = nil, err
		return nil, err
	}
	s, err := ParseSource(rel, b)
	r.sources[rel], r.srcErr[rel] = s, err
	return s, err
}

// Compat returns the rows of the compatibility matrix of docs/compat.md.
func (r *Repo) Compat() ([]CompatRow, error) {
	if !r.loaded {
		r.loaded = true
		b, err := r.ReadFile("docs/compat.md")
		if err != nil {
			r.compatE = err
		} else {
			r.compat = ParseCompat(string(b))
		}
	}
	return r.compat, r.compatE
}

// CompatByPath finds the matrix row of a page path.
func (r *Repo) CompatByPath(p string) (CompatRow, bool) {
	rows, _ := r.Compat()
	for _, row := range rows {
		if row.Path == p {
			return row, true
		}
	}
	return CompatRow{}, false
}

// Env is the context of one expansion: the language and the page that holds
// the directive.
type Env struct {
	Repo    *Repo
	Lang    string  // language code, "en" or another
	Page    string  // page path relative to site/docs/<lang>/ ("tutorial/body.md")
	Strings Strings // generated texts for Lang
	depth   int     // nesting of snippet expansion
}

// Error is a failed expansion. Check names the docscheck check that reports it
// (include, golden or compat); the message starts with that name.
type Error struct {
	Check string
	Msg   string
	// Warning marks a finding that does not stop staging.
	Warning bool
}

func (e *Error) Error() string { return e.Check + ": " + e.Msg }

func errInclude(format string, args ...any) *Error {
	return &Error{Check: "include", Msg: fmt.Sprintf(format, args...)}
}

func errGolden(format string, args ...any) *Error {
	return &Error{Check: "golden", Msg: fmt.Sprintf(format, args...)}
}

// Expansion is the result of expanding one directive.
type Expansion struct {
	Markdown string // text to put in place of the directive line (indented, no trailing newline)
	// Lines is the number of lines of the code or output that is shown (what
	// the 60-line rule of docscheck C02 counts).
	Lines int
	// Files are the repository-relative files that were read.
	Files []string
	// Regions are the regions that were selected, as (file, name).
	Regions []RegionRef
	// ExampleDir is "examples/<dir>" when the target is below examples/, else "".
	ExampleDir string
	// Golden reports that the directive showed golden output.
	Golden bool
}

// RegionRef names a region of a file.
type RegionRef struct{ File, Name string }

// allowedRoots are the places that a directive may read (section 4.1).
var allowedRoots = []string{"examples/", "compat/testdata/golden/", "snippets/"}

var allowedFiles = []string{"docs/benchmarks.md", "CHANGELOG.md"}

// CheckTarget validates the path of a directive target: repository-relative,
// no "..", and under one of the allowed roots.
func CheckTarget(p string) error {
	bad := errInclude("path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md (got %q)", p)
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || path.Clean(p) != p {
		return bad
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return bad
		}
	}
	for _, f := range allowedFiles {
		if p == f {
			return nil
		}
	}
	for _, r := range allowedRoots {
		if strings.HasPrefix(p, r) {
			return nil
		}
	}
	return bad
}

// kind of a directive target
type targetKind int

const (
	kindCode targetKind = iota
	kindRawMarkdown
	kindSnippet
	kindResponses
	kindOpenAPI
	kindBuiltin
)

func classify(d *Directive) targetKind {
	t := d.Target
	switch {
	case strings.HasPrefix(t, "@"):
		return kindBuiltin
	case strings.HasPrefix(t, "snippets/"):
		return kindSnippet
	case t == "docs/benchmarks.md" || t == "CHANGELOG.md":
		return kindRawMarkdown
	case path.Base(t) == "responses.json":
		return kindResponses
	case path.Base(t) == "openapi.json":
		return kindOpenAPI
	}
	return kindCode
}

var allowedOptions = map[targetKind][]string{
	kindCode:        {OptRegion, OptHl, OptTitle, OptLang, OptFull},
	kindRawMarkdown: {OptRegion},
	kindSnippet:     {},
	kindResponses:   {OptCase, OptShow, OptHeaders},
	kindOpenAPI:     {OptPath},
	kindBuiltin:     {},
}

// langOf returns the code-block language for a file (section 4.1).
func langOf(p string) string {
	base := path.Base(p)
	if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") {
		return "dockerfile"
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".go":
		return "go"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".proto":
		return "proto"
	case ".graphql", ".gql":
		return "graphql"
	case ".html", ".htm", ".gohtml", ".tmpl":
		return "html"
	case ".sh":
		return "sh"
	case ".py":
		return "python"
	case ".md":
		return "markdown"
	}
	return "text"
}

// Expand expands one directive into Markdown.
func (e *Env) Expand(d *Directive) (*Expansion, error) {
	kind := classify(d)
	if kind != kindBuiltin {
		if err := CheckTarget(d.Target); err != nil {
			return nil, err
		}
	} else if d.Target != "@fastapi" && d.Target != "@matrix" {
		return nil, errInclude("unknown built-in %q (use @fastapi or @matrix)", d.Target)
	}
	for _, o := range d.Options {
		ok := false
		for _, a := range allowedOptions[kind] {
			if a == o.Name {
				ok = true
			}
		}
		if !ok {
			return nil, errInclude("option %s[...] is not valid for %s (allowed: %s)", o.Name, d.Target, optionList(allowedOptions[kind]))
		}
	}
	var (
		exp *Expansion
		err error
	)
	switch kind {
	case kindBuiltin:
		exp, err = e.expandBuiltin(d)
	case kindSnippet:
		exp, err = e.expandSnippet(d)
	case kindRawMarkdown:
		exp, err = e.expandRawMarkdown(d)
	case kindResponses:
		exp, err = e.expandResponses(d)
	case kindOpenAPI:
		exp, err = e.expandOpenAPI(d)
	default:
		exp, err = e.expandCode(d)
	}
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(d.Target, "examples/") {
		parts := strings.SplitN(d.Target, "/", 3)
		if len(parts) >= 2 {
			exp.ExampleDir = "examples/" + parts[1]
		}
	}
	exp.Markdown = indentText(exp.Markdown, d.Indent)
	return exp, nil
}

func optionList(a []string) string {
	if len(a) == 0 {
		return "none"
	}
	return strings.Join(a, ", ")
}

func indentText(s, indent string) string {
	if indent == "" || s == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = indent + l
		}
	}
	return strings.Join(lines, "\n")
}

// fence returns the code block for text, with a fence long enough that the
// text cannot close it.
func fence(lang, title string, hl []int, text string) string {
	n := 3
	run := 0
	for _, c := range text {
		if c == '`' {
			run++
			if run >= n {
				n = run + 1
			}
		} else {
			run = 0
		}
	}
	ticks := strings.Repeat("`", n)
	info := lang
	if title != "" {
		info += fmt.Sprintf(" title=%q", title)
	}
	if len(hl) > 0 {
		parts := make([]string, len(hl))
		for i, h := range hl {
			parts[i] = fmt.Sprint(h)
		}
		info += fmt.Sprintf(" hl_lines=%q", strings.Join(parts, " "))
	}
	return ticks + info + "\n" + text + "\n" + ticks
}

func (e *Env) expandCode(d *Directive) (*Expansion, error) {
	src, err := e.Repo.Source(d.Target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errInclude("%s does not exist", d.Target)
		}
		return nil, errInclude("%v", err)
	}
	exp := &Expansion{Files: []string{d.Target}}
	var names []string
	if v, ok := d.Opt(OptRegion); ok {
		names = List(v)
		if len(names) == 0 {
			return nil, errInclude("region[] is empty in %s", d.Target)
		}
		for _, n := range names {
			exp.Regions = append(exp.Regions, RegionRef{File: d.Target, Name: n})
		}
	}
	sn, err := src.Snippet(names)
	if err != nil {
		return nil, errInclude("%v", err)
	}
	if sn.CodeLines() == 0 {
		return nil, errInclude("%s selects no lines", d.Target)
	}
	var hl []int
	if v, ok := d.Opt(OptHl); ok {
		nums, err := ParseHl(v)
		if err != nil {
			return nil, errInclude("%v", err)
		}
		for _, n := range nums {
			out := sn.OutputLine(n)
			if out == 0 {
				return nil, errInclude("hl[%d] is outside the snippet (%d lines)", n, sn.CodeLines())
			}
			hl = append(hl, out)
		}
	}
	lang := langOf(d.Target)
	if v, ok := d.Opt(OptLang); ok {
		if v == "" || strings.ContainsAny(v, " \t\"`") {
			return nil, errInclude("lang[%s] is not a language name", v)
		}
		lang = v
	}
	title, _ := d.Opt(OptTitle)
	md := fence(lang, title, hl, sn.Text())
	exp.Lines = len(sn.Lines)
	if v, ok := d.Opt(OptFull); ok {
		if v != "true" {
			return nil, errInclude("full[%s]: only full[true] is defined", v)
		}
		whole, err := src.Snippet(nil)
		if err != nil {
			return nil, errInclude("%v", err)
		}
		md += "\n\n/// details | " + e.Strings.Get("full.title") + "\n\n" + fence(lang, "", nil, whole.Text()) + "\n\n///"
	}
	exp.Markdown = md
	return exp, nil
}

func (e *Env) expandRawMarkdown(d *Directive) (*Expansion, error) {
	src, err := e.Repo.Source(d.Target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errInclude("%s does not exist", d.Target)
		}
		return nil, errInclude("%v", err)
	}
	exp := &Expansion{Files: []string{d.Target}}
	var parts [][]string
	if v, ok := d.Opt(OptRegion); ok {
		names := List(v)
		if len(names) == 0 {
			return nil, errInclude("region[] is empty in %s", d.Target)
		}
		for _, n := range names {
			r, ok := src.Regions[n]
			if !ok {
				return nil, errInclude("%v", &RegionNotFoundError{Path: d.Target, Name: n, Defined: src.RegionNames()})
			}
			exp.Regions = append(exp.Regions, RegionRef{File: d.Target, Name: n})
			parts = append(parts, trimBlank(src.withoutMarkers(r.Start+1, r.End-1)))
		}
	} else {
		parts = append(parts, trimBlank(src.withoutMarkers(1, len(src.Lines))))
	}
	var out []string
	for i, p := range parts {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, p...)
	}
	exp.Markdown = strings.Join(out, "\n")
	exp.Lines = len(out)
	return exp, nil
}

func (e *Env) expandSnippet(d *Directive) (*Expansion, error) {
	if e.depth >= 1 {
		return nil, errInclude("%s: a snippet cannot include another snippet", d.Target)
	}
	name := strings.TrimPrefix(d.Target, "snippets/")
	if !strings.HasSuffix(name, ".md") || strings.Contains(name, "/") {
		return nil, errInclude("a snippet is snippets/<name>.md (got %s)", d.Target)
	}
	var (
		data []byte
		rel  string
		err  error
	)
	for _, lang := range []string{e.Lang, "en"} {
		rel = "site/snippets/" + lang + "/" + name
		data, err = e.Repo.ReadFile(rel)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return nil, errInclude("%v", err)
		}
	}
	if err != nil {
		return nil, errInclude("snippet %s does not exist (looked in site/snippets/%s/ and site/snippets/en/)", d.Target, e.Lang)
	}
	sub := *e
	sub.depth++
	text, exps, err := sub.ExpandText(string(data))
	if err != nil {
		return nil, err
	}
	exp := &Expansion{Files: []string{rel}, Lines: len(SplitLines(text))}
	for _, x := range exps {
		exp.Files = append(exp.Files, x.Files...)
		exp.Regions = append(exp.Regions, x.Regions...)
	}
	exp.Markdown = strings.TrimRight(text, "\n")
	return exp, nil
}

// ExpandText expands every directive line of a Markdown text (outside code
// fences and front matter) and returns the new text and the expansions in
// order. The first failed directive stops it; the error mentions the line.
func (e *Env) ExpandText(src string) (string, []*Expansion, error) {
	doc := Parse(src)
	var (
		out []string
		exs []*Expansion
	)
	for _, l := range doc.Lines {
		if l.Kind != LineText || !IsDirectiveLine(l.Text) {
			out = append(out, l.Text)
			continue
		}
		d, err := ParseDirective(l.Text)
		if err != nil {
			return "", exs, fmt.Errorf("line %d: include: %w", l.N, err)
		}
		d.Line = l.N
		x, err := e.Expand(d)
		if err != nil {
			return "", exs, fmt.Errorf("line %d: %w", l.N, err)
		}
		exs = append(exs, x)
		out = append(out, x.Markdown)
	}
	return strings.Join(out, "\n") + "\n", exs, nil
}

func (e *Env) loadGolden(d *Directive) ([]GoldenResponse, *Scenario, []string, error) {
	data, err := e.Repo.ReadFile(d.Target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil, errInclude("%s does not exist", d.Target)
		}
		return nil, nil, nil, errInclude("%v", err)
	}
	files := []string{d.Target}
	var resp []GoldenResponse
	if path.Base(d.Target) == "responses.json" {
		resp, err = ParseResponses(data)
		if err != nil {
			return nil, nil, files, errGolden("%s: %v", d.Target, err)
		}
	}
	primary, fallback, ok := ScenarioPathFor(d.Target)
	if !ok {
		return resp, nil, files, errGolden("%s is not under a testdata/golden/ directory; its scenario.json cannot be found", d.Target)
	}
	sdata, serr := e.Repo.ReadFile(primary)
	scen := primary
	if serr != nil && os.IsNotExist(serr) {
		sdata, serr = e.Repo.ReadFile(fallback)
		scen = fallback
	}
	if serr != nil {
		return resp, nil, files, errGolden("scenario for %s not found (expected %s)", d.Target, primary)
	}
	files = append(files, scen)
	sc, err := ParseScenario(sdata)
	if err != nil {
		return resp, nil, files, errGolden("%s: %v", scen, err)
	}
	return resp, sc, files, nil
}

func (e *Env) expandResponses(d *Directive) (*Expansion, error) {
	caseVal, ok := d.Opt(OptCase)
	if !ok {
		return nil, errGolden("%s needs case[name]", d.Target)
	}
	names := List(caseVal)
	if len(names) == 0 {
		return nil, errGolden("case[] is empty")
	}
	showV, hasShow := d.Opt(OptShow)
	hdrV, hasHdr := d.Opt(OptHeaders)
	show, err := ParseShow(showV, hdrV, hasShow, hasHdr)
	if err != nil {
		return nil, errGolden("%v", err)
	}
	resp, sc, files, err := e.loadGolden(d)
	if err != nil {
		return nil, err
	}
	exp := &Expansion{Files: files, Golden: true}
	var blocks []string
	for _, name := range names {
		ri := -1
		for i, r := range resp {
			if r.Name == name {
				ri = i
				break
			}
		}
		if ri < 0 {
			hint := ""
			if s := Suggest(name, ResponseNames(resp)); s != "" {
				hint = fmt.Sprintf(" (did you mean %q?)", s)
			}
			return nil, errGolden("case %q not found in %s%s", name, d.Target, hint)
		}
		si := -1
		var scenNames []string
		for i, r := range sc.Requests {
			scenNames = append(scenNames, r.Name)
			if r.Name == name && si < 0 {
				si = i
			}
		}
		if si < 0 {
			hint := ""
			if s := Suggest(name, scenNames); s != "" {
				hint = fmt.Sprintf(" (did you mean %q?)", s)
			}
			return nil, errGolden("case %q not found in %s%s", name, files[len(files)-1], hint)
		}
		if sc.Requests[si].Skip != "" {
			return nil, errGolden("case %q is skipped in %s (%s); its golden is not what FastAPI Go returns", name, files[len(files)-1], sc.Requests[si].Skip)
		}
		for _, cb := range RenderCase(&sc.Requests[si], &resp[ri], show, e.Strings) {
			blocks = append(blocks, fence(cb.Lang, cb.Title, nil, cb.Text))
			exp.Lines += len(strings.Split(cb.Text, "\n"))
		}
	}
	exp.Markdown = strings.Join(blocks, "\n\n")
	return exp, nil
}

func (e *Env) expandOpenAPI(d *Directive) (*Expansion, error) {
	p, ok := d.Opt(OptPath)
	if !ok {
		return nil, errGolden("%s needs path[$.json.path]", d.Target)
	}
	_, sc, files, err := e.loadGolden(d)
	if err != nil {
		return nil, err
	}
	data, err := e.Repo.ReadFile(d.Target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errInclude("%s does not exist", d.Target)
		}
		return nil, errInclude("%v", err)
	}
	doc, err := ParseJSON(data)
	if err != nil {
		return nil, errGolden("%s: %v", d.Target, err)
	}
	sub, err := SelectJSON(doc, p)
	if err != nil {
		return nil, errGolden("path %s: %v", p, err)
	}
	if k, overlap := OverlapsKnownDiff(p, sc.KnownDiffs); overlap {
		return nil, errGolden("%s overlaps a known OpenAPI difference (%s)", p, k.Path)
	}
	text := FormatJSON(sub)
	return &Expansion{
		Markdown: fence("json", "", nil, text),
		Lines:    len(strings.Split(text, "\n")),
		Files:    files,
		Golden:   true,
	}, nil
}

// FastAPIURL returns the URL and the display name of FastAPI's page for a page
// path of the matrix.
func FastAPIURL(page string) (url, name string) {
	p := strings.TrimSuffix(page, ".md")
	if path.Base(p) == "index" {
		p = path.Dir(p)
		if p == "." {
			p = ""
		}
	}
	if p == "" {
		return "https://fastapi.tiangolo.com/", "index"
	}
	return "https://fastapi.tiangolo.com/" + p + "/", p
}

// RelLink returns the relative path from the page "from" to the page "to"
// (both relative to the docs root), for a Markdown link.
func RelLink(from, to string) string {
	dir := path.Dir(from)
	if dir == "." {
		return to
	}
	up := strings.Repeat("../", strings.Count(dir, "/")+1)
	return up + to
}

func (e *Env) expandBuiltin(d *Directive) (*Expansion, error) {
	exp := &Expansion{Files: []string{"docs/compat.md"}}
	switch d.Target {
	case "@fastapi":
		row, ok := e.Repo.CompatByPath(e.Page)
		if !ok {
			return nil, &Error{Check: "compat", Msg: fmt.Sprintf("@fastapi: %s is not in the compatibility matrix (docs/compat.md section 3); only matrix pages use it", e.Page)}
		}
		key := StatusKey(row.Status)
		if key == "" {
			return nil, &Error{Check: "compat", Msg: fmt.Sprintf("unknown state %q for %s in docs/compat.md; add it to the status table (public-docs.md section 4.5)", row.Status, row.ID)}
		}
		url, name := FastAPIURL(e.Page)
		line := e.Strings.Get("fastapi.line")
		line = strings.NewReplacer(
			"{page}", name,
			"{url}", url,
			"{status}", e.Strings.Get("status."+key),
			"{status_link}", RelLink(e.Page, "compatibility/index.md")+"#status",
		).Replace(line)
		exp.Markdown = line
		exp.Lines = 1
	case "@matrix":
		rows, err := e.Repo.Compat()
		if err != nil {
			return nil, &Error{Check: "compat", Msg: err.Error()}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", e.Strings.Get("matrix.col.fastapi"), e.Strings.Get("matrix.col.go"), e.Strings.Get("matrix.col.status"))
		for _, r := range rows {
			key := StatusKey(r.Status)
			if key == "" {
				return nil, &Error{Check: "compat", Msg: fmt.Sprintf("unknown state %q for %s in docs/compat.md; add it to the status table (public-docs.md section 4.5)", r.Status, r.ID)}
			}
			url, name := FastAPIURL(r.Path)
			fmt.Fprintf(&b, "| [%s](%s) | [%s](%s) | %s |\n", name, url, name, RelLink(e.Page, r.Path), e.Strings.Get("status."+key))
		}
		exp.Markdown = strings.TrimRight(b.String(), "\n")
		exp.Lines = len(rows) + 2
	}
	return exp, nil
}
