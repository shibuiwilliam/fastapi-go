package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Config says where things are. All paths except Root are relative to Root.
type Config struct {
	Root    string // module root (the directory with go.mod, and the root package)
	API     string // the public API list, e.g. tools/facadegen/api.txt
	Surface string // the public surface snapshot, e.g. tools/facadegen/surface.txt
	Impl    string // the implementation tree, e.g. core ("core" and "core/..." are checked)
	Pkg     string // name of the root package, e.g. fastapi
}

// Result is the output of Generate.
type Result struct {
	// Skip is non-empty when there is nothing to generate yet (the list has no
	// entries, or the implementation tree does not exist).
	Skip string
	// Files holds the generated root files by base name.
	Files map[string][]byte
	// Surface is the content of the surface snapshot.
	Surface []byte

	cfg   Config
	order []string
	g     *generator
}

// Names returns the generated file names in the order of the API list.
func (r *Result) Names() []string { return append([]string(nil), r.order...) }

// Write stores the generated files and the surface snapshot below root, leaving
// files whose content is already right untouched.
func (r *Result) Write(root string) error {
	if r.Skip != "" {
		return nil
	}
	for _, name := range r.order {
		if err := writeIfChanged(filepath.Join(root, name), r.Files[name]); err != nil {
			return err
		}
	}
	return writeIfChanged(filepath.Join(root, filepath.FromSlash(r.cfg.Surface)), r.Surface)
}

func writeIfChanged(p string, data []byte) error {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// generator holds the state of one Generate run.
type generator struct {
	cfg    Config
	l      *loader
	api    *apiList
	listed map[string]bool // listKey(dir, name): re-exported by the root
	plan   [][]*planItem   // per section
}

func listKey(dir, name string) string { return dir + "\x00" + name }

// planItem is one listed identifier with its resolved declaration.
type planItem struct {
	entry apiEntry
	pkg   *pkgInfo
	d     *decl
	// consts are the const blocks that come with a type entry.
	consts []*constBlock
}

// constBlock is the part of a const block that is re-exported with its type.
type constBlock struct {
	gen   *ast.GenDecl
	decls []*decl
}

// underImpl reports whether dir is the implementation tree or below it.
func (g *generator) underImpl(dir string) bool {
	return dir == g.cfg.Impl || strings.HasPrefix(dir, g.cfg.Impl+"/")
}

// Generate builds the root files and the surface snapshot from the API list.
// It returns a Result with Skip set when there is nothing to do yet.
func Generate(cfg Config) (*Result, error) {
	apiPath := filepath.Join(cfg.Root, filepath.FromSlash(cfg.API))
	data, err := os.ReadFile(apiPath)
	if err != nil {
		return nil, err
	}
	api, err := parseAPI(cfg.API, data)
	if err != nil {
		return nil, err
	}
	if api.count() == 0 {
		return &Result{Skip: cfg.API + " has no entries", cfg: cfg}, nil
	}
	if st, err := os.Stat(filepath.Join(cfg.Root, filepath.FromSlash(cfg.Impl))); err != nil || !st.IsDir() {
		return &Result{Skip: cfg.Impl + "/ does not exist yet", cfg: cfg}, nil
	}
	l, err := newLoader(cfg.Root)
	if err != nil {
		return nil, err
	}
	g := &generator{cfg: cfg, l: l, api: api, listed: map[string]bool{}}
	if err := g.makePlan(); err != nil {
		return nil, err
	}
	res := &Result{cfg: cfg, Files: map[string][]byte{}, g: g}
	for i, sec := range api.Files {
		out, err := g.renderFile(sec, g.plan[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sec.Name, err)
		}
		res.Files[sec.Name] = out
		res.order = append(res.order, sec.Name)
	}
	if res.Surface, err = buildSurface(l, cfg.Impl); err != nil {
		return nil, err
	}
	return res, nil
}

// makePlan resolves every listed identifier to its declaration and works out
// the constants that come with each listed type.
func (g *generator) makePlan() error {
	for _, sec := range g.api.Files {
		var items []*planItem
		for _, e := range sec.Entries {
			p, err := g.l.load(e.Dir)
			if err != nil {
				return fmt.Errorf("%s:%d: %w", g.cfg.API, e.Line, err)
			}
			d, ok := p.decls[e.Name]
			if !ok {
				return fmt.Errorf("%s:%d: %s.%s: no such top-level type, function, constant or variable (methods cannot be listed)",
					g.cfg.API, e.Line, e.Dir, e.Name)
			}
			g.listed[listKey(e.Dir, e.Name)] = true
			items = append(items, &planItem{entry: e, pkg: p, d: d})
		}
		g.plan = append(g.plan, items)
	}
	// Constants that belong to a listed type come with it, unless listed
	// themselves or internal.
	for _, items := range g.plan {
		for _, it := range items {
			if it.d.kind != kindType {
				continue
			}
			it.consts = g.constsOf(it)
			for _, b := range it.consts {
				for _, d := range b.decls {
					g.listed[listKey(it.pkg.dir, d.name)] = true
				}
			}
		}
	}
	return nil
}

// constsOf returns the const blocks associated with the type of it (the blocks
// whose typed specs all have that type, like go/doc's Type.Consts) keeping the
// exported, non-internal constants that are not listed on their own.
func (g *generator) constsOf(it *planItem) []*constBlock {
	byGen := map[*ast.GenDecl][]*decl{}
	var gens []*ast.GenDecl
	for _, d := range it.pkg.order {
		if d.kind != kindConst {
			continue
		}
		if _, ok := byGen[d.gen]; !ok {
			gens = append(gens, d.gen)
		}
		byGen[d.gen] = append(byGen[d.gen], d)
	}
	var out []*constBlock
	for _, gd := range gens {
		decls := byGen[gd]
		types := map[string]bool{}
		for _, d := range decls {
			if d.effType != "" {
				types[d.effType] = true
			}
		}
		if len(types) != 1 || !types[it.d.name] {
			continue
		}
		b := &constBlock{gen: gd}
		for _, d := range decls {
			if d.exported() && !d.internal() && !g.listed[listKey(it.pkg.dir, d.name)] {
				b.decls = append(b.decls, d)
			}
		}
		if len(b.decls) > 0 {
			out = append(out, b)
		}
	}
	return out
}

const generatedHeader = "// Code generated by tools/facadegen from %s. DO NOT EDIT."

// renderFile renders one generated root file.
func (g *generator) renderFile(sec apiSection, items []*planItem) ([]byte, error) {
	imports := newImportSet()
	var chunks []string
	for _, it := range items {
		var (
			chunk string
			err   error
		)
		switch it.d.kind {
		case kindType:
			chunk, err = g.renderType(it, imports)
		case kindFunc:
			chunk, err = g.renderFunc(it, imports)
		default:
			chunk, err = g.renderValue(it, imports)
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", g.cfg.API, it.entry.Line, err)
		}
		chunks = append(chunks, chunk)
	}
	var b strings.Builder
	fmt.Fprintf(&b, generatedHeader+"\n\npackage %s\n\n", g.cfg.API, g.cfg.Pkg)
	b.WriteString(importBlock(imports))
	b.WriteString(strings.Join(chunks, "\n"))
	out, err := format.Source([]byte(b.String()))
	if err != nil {
		return nil, fmt.Errorf("generated code does not parse: %w\n%s", err, b.String())
	}
	return out, nil
}

// importBlock renders the import declaration: standard library first, then the
// rest, each group sorted by path.
func importBlock(s *importSet) string {
	var std, other []string
	for p, name := range s.byPath {
		line := "\t" + fmt.Sprintf("%q", p)
		if name != guessPackageName(p) && name != path.Base(p) {
			line = "\t" + name + " " + fmt.Sprintf("%q", p)
		}
		first, _, _ := strings.Cut(p, "/")
		if strings.Contains(first, ".") {
			other = append(other, line)
		} else {
			std = append(std, line)
		}
	}
	if len(std)+len(other) == 0 {
		return ""
	}
	sort.Strings(std)
	sort.Strings(other)
	var b strings.Builder
	b.WriteString("import (\n")
	b.WriteString(strings.Join(std, "\n"))
	if len(std) > 0 && len(other) > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString(strings.Join(other, "\n"))
	b.WriteString("\n)\n\n")
	return b.String()
}

// directive matches comment lines such as //go:generate and //fastapi:internal,
// which godoc hides and which must not be copied into the root.
var directive = regexp.MustCompile(`^//[a-z0-9]+:[a-z0-9]`)

// docLines returns the lines of a doc comment as "//" comment lines, without
// directives and trailing blank lines.
func docLines(cg *ast.CommentGroup) []string {
	if cg == nil {
		return nil
	}
	var out []string
	for _, c := range cg.List {
		if !strings.HasPrefix(c.Text, "//") {
			// A /* */ comment: fall back to its text.
			out = out[:0]
			for _, l := range strings.Split(strings.TrimRight(cg.Text(), "\n"), "\n") {
				out = append(out, strings.TrimRight("// "+l, " "))
			}
			break
		}
		if directive.MatchString(c.Text) {
			continue
		}
		out = append(out, strings.TrimRight(c.Text, " \t"))
	}
	for len(out) > 0 && out[len(out)-1] == "//" {
		out = out[:len(out)-1]
	}
	return out
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// renderType renders `type X[...] = pkg.X[...]` and the constants that come
// with the type.
func (g *generator) renderType(it *planItem, imports *importSet) (string, error) {
	d, ts := it.d, it.d.tspec
	if err := imports.add(it.pkg.path, it.pkg.name); err != nil {
		return "", err
	}
	rw := g.newRewriter(d, it.pkg, imports)
	tpDecl, tpArgs, err := rw.typeParams(ts.TypeParams)
	if err != nil {
		return "", fmt.Errorf("%s: %w", rw.where(), err)
	}
	lines := docLines(d.docOf())
	if it.pkg.hasMethods(d) {
		if len(lines) > 0 {
			lines = append(lines, "//")
		}
		lines = append(lines, fmt.Sprintf("// See [%s.%s] for the methods.", it.pkg.name, d.name))
	}
	var b strings.Builder
	b.WriteString(joinLines(lines))
	fmt.Fprintf(&b, "type %s%s = %s.%s%s\n", d.name, tpDecl, it.pkg.name, d.name, tpArgs)
	for _, blk := range it.consts {
		b.WriteString("\n")
		b.WriteString(g.renderConstBlock(it.pkg, blk))
	}
	return b.String(), nil
}

// renderConstBlock renders the constants of a block as re-declarations.
func (g *generator) renderConstBlock(pkg *pkgInfo, blk *constBlock) string {
	var b strings.Builder
	if len(blk.decls) == 1 {
		d := blk.decls[0]
		doc := d.vspec.Doc
		if doc == nil {
			doc = blk.gen.Doc
		}
		b.WriteString(joinLines(docLines(doc)))
		fmt.Fprintf(&b, "const %s = %s.%s\n", d.name, pkg.name, d.name)
		return b.String()
	}
	b.WriteString(joinLines(docLines(blk.gen.Doc)))
	b.WriteString("const (\n")
	var lastSpec *ast.ValueSpec
	for _, d := range blk.decls {
		if d.vspec != lastSpec {
			b.WriteString(joinLines(docLines(d.vspec.Doc)))
			lastSpec = d.vspec
		}
		fmt.Fprintf(&b, "%s = %s.%s\n", d.name, pkg.name, d.name)
	}
	b.WriteString(")\n")
	return b.String()
}

// renderValue renders `const X = pkg.X` or `var X = pkg.X`.
func (g *generator) renderValue(it *planItem, imports *importSet) (string, error) {
	if err := imports.add(it.pkg.path, it.pkg.name); err != nil {
		return "", err
	}
	d := it.d
	var b strings.Builder
	b.WriteString(joinLines(docLines(d.docOf())))
	fmt.Fprintf(&b, "%s %s = %s.%s\n", d.kind, d.name, it.pkg.name, d.name)
	return b.String(), nil
}

// param is one parameter or result of a wrapper.
type param struct {
	names    []string
	typ      string
	variadic bool
}

// renderFunc renders a wrapper that calls the implementation function with
// explicit type arguments.
func (g *generator) renderFunc(it *planItem, imports *importSet) (string, error) {
	d, ft := it.d, it.d.fn.Type
	if err := imports.add(it.pkg.path, it.pkg.name); err != nil {
		return "", err
	}
	rw := g.newRewriter(d, it.pkg, imports)
	tpDecl, tpArgs, err := rw.typeParams(ft.TypeParams)
	if err != nil {
		return "", fmt.Errorf("%s: %w", rw.where(), err)
	}
	cp := rw.copier()
	params, err := rw.fieldParams(cp, ft.Params)
	if err != nil {
		return "", fmt.Errorf("%s: %w", rw.where(), err)
	}
	results, err := rw.fieldParams(cp, ft.Results)
	if err != nil {
		return "", fmt.Errorf("%s: %w", rw.where(), err)
	}

	// Names that would shadow the package of the callee (or any package named
	// in the signature) are replaced; unnamed and blank parameters get p<i>.
	taken := map[string]bool{it.pkg.name: true}
	for n := range rw.used {
		taken[n] = true
	}
	all := map[string]bool{}
	for _, ps := range [][]param{params, results} {
		for _, p := range ps {
			for _, n := range p.names {
				all[n] = true
			}
		}
	}
	idx := 0
	assign := func(ps []param, isParam bool) {
		for i := range ps {
			names := ps[i].names
			if len(names) == 0 {
				names = []string{""}
			}
			out := make([]string, len(names))
			for j, n := range names {
				switch {
				case isParam && (n == "" || n == "_"), taken[n]:
					out[j] = freshName(idx, all)
				case n == "":
					// An unnamed result stays unnamed (only when all are).
				default:
					out[j] = n
				}
				idx++
			}
			ps[i].names = out
		}
	}
	// Results are named only if the source names them.
	resultsNamed := len(results) > 0 && len(results[0].names) > 0
	assign(params, true)
	if resultsNamed {
		assign(results, false)
	}

	var args []string
	for i, p := range params {
		for j, n := range p.names {
			if p.variadic && i == len(params)-1 && j == len(p.names)-1 {
				n += "..."
			}
			args = append(args, n)
		}
	}

	var b strings.Builder
	b.WriteString(joinLines(docLines(d.docOf())))
	fmt.Fprintf(&b, "func %s%s(%s)%s {\n", d.name, tpDecl, joinParams(params), resultList(results, resultsNamed))
	call := fmt.Sprintf("%s.%s%s(%s)", it.pkg.name, d.name, tpArgs, strings.Join(args, ", "))
	if len(results) > 0 {
		b.WriteString("\treturn " + call + "\n")
	} else {
		b.WriteString("\t" + call + "\n")
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// freshName returns p<idx>, with underscores appended while it clashes.
func freshName(idx int, taken map[string]bool) string {
	n := fmt.Sprintf("p%d", idx)
	for taken[n] {
		n += "_"
	}
	taken[n] = true
	return n
}

// fieldParams copies a parameter or result list.
func (r *rewriter) fieldParams(c *copier, fl *ast.FieldList) ([]param, error) {
	if fl == nil {
		return nil, nil
	}
	var out []param
	for _, f := range fl.List {
		t, err := c.expr(f.Type)
		if err != nil {
			return nil, err
		}
		p := param{typ: exprString(t)}
		if _, ok := t.(*ast.Ellipsis); ok {
			p.variadic = true
		}
		for _, n := range f.Names {
			p.names = append(p.names, n.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

func joinParams(ps []param) string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		parts[i] = strings.Join(p.names, ", ") + " " + p.typ
	}
	return strings.Join(parts, ", ")
}

func resultList(rs []param, named bool) string {
	switch {
	case len(rs) == 0:
		return ""
	case !named && len(rs) == 1:
		return " " + rs[0].typ
	case !named:
		parts := make([]string, len(rs))
		for i, r := range rs {
			parts[i] = r.typ
		}
		return " (" + strings.Join(parts, ", ") + ")"
	}
	return " (" + joinParams(rs) + ")"
}
