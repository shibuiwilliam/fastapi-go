package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// entry is one row of an index table.
type entry struct {
	Name       string // "Foo" or "Foo.Member"
	Decl       string // the declaration on one line
	Desc       string // first sentence of the doc comment, plain text
	Unstable   bool   // the doc comment has an "Unstable:" paragraph
	Deprecated bool   // the doc comment has a "Deprecated:" paragraph
	DepNote    string // first sentence of the Deprecated paragraph after the tag
}

// typeEntry is a type with its fields and methods.
type typeEntry struct {
	entry
	Members []entry
}

// pkgDoc is the documented public API of one package.
type pkgDoc struct {
	Name       string
	ImportPath string
	Synopsis   string
	Types      []typeEntry
	Funcs      []entry
	Consts     []entry
	Vars       []entry
}

// loaded is a parsed package.
type loaded struct {
	fset     *token.FileSet
	files    []*ast.File
	doc      *doc.Package
	name     string
	typeFile map[*ast.TypeSpec]*ast.File
}

// loader reads packages of one module. Files are selected with fixed build
// settings (linux, amd64, no cgo) so that the output does not depend on the
// machine that runs the tool.
type loader struct {
	root   string
	module string
	ctx    build.Context
	cache  map[string]*loaded
}

func newLoader(root string) (*loader, error) {
	mod, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", false
	return &loader{root: root, module: mod, ctx: ctx, cache: map[string]*loaded{}}, nil
}

// modulePath reads the module path of a go.mod file.
func modulePath(goMod string) (string, error) {
	b, err := os.ReadFile(goMod)
	if err != nil {
		return "", err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}
	return "", fmt.Errorf("%s: no module line", goMod)
}

func (l *loader) importPath(dir string) string {
	if dir == "." || dir == "" {
		return l.module
	}
	return l.module + "/" + filepath.ToSlash(dir)
}

// load parses the package in dir (relative to the module root).
func (l *loader) load(dir string) (*loaded, error) {
	if lp, ok := l.cache[dir]; ok {
		return lp, nil
	}
	abs := filepath.Join(l.root, filepath.FromSlash(dir))
	bp, err := l.ctx.ImportDir(abs, 0)
	if err != nil {
		return nil, fmt.Errorf("package in %s: %w", dir, err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range bp.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(abs, name), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	lp := &loaded{fset: fset, files: files, name: bp.Name, typeFile: map[*ast.TypeSpec]*ast.File{}}
	for _, f := range files {
		for _, d := range f.Decls {
			if gd, ok := d.(*ast.GenDecl); ok {
				for _, s := range gd.Specs {
					if ts, ok := s.(*ast.TypeSpec); ok {
						lp.typeFile[ts] = f
					}
				}
			}
		}
	}
	lp.doc, err = doc.NewFromFiles(fset, files, l.importPath(dir))
	if err != nil {
		return nil, fmt.Errorf("package in %s: %w", dir, err)
	}
	l.cache[dir] = lp
	return lp, nil
}

// document extracts the public API of the package in dir. name is the package
// name that the identifiers are shown with.
func (l *loader) document(name, dir string) (*pkgDoc, error) {
	lp, err := l.load(dir)
	if err != nil {
		return nil, err
	}
	if lp.name != name {
		return nil, fmt.Errorf("package in %s is named %s, not %s", dir, lp.name, name)
	}
	p := &pkgDoc{Name: name, ImportPath: l.importPath(dir), Synopsis: firstSentence(lp.doc.Doc)}

	funcs := append([]*doc.Func(nil), lp.doc.Funcs...)
	values := func(vs []*doc.Value, isConst bool) []entry { return valueEntries(lp.fset, vs, isConst) }
	p.Consts = values(lp.doc.Consts, true)
	p.Vars = values(lp.doc.Vars, false)
	for _, tp := range lp.doc.Types {
		if !ast.IsExported(tp.Name) {
			continue
		}
		funcs = append(funcs, tp.Funcs...)
		p.Consts = append(p.Consts, values(tp.Consts, true)...)
		p.Vars = append(p.Vars, values(tp.Vars, false)...)
		p.Types = append(p.Types, l.typeEntry(lp, tp))
	}
	for _, f := range funcs {
		if ast.IsExported(f.Name) {
			p.Funcs = append(p.Funcs, funcEntry(lp.fset, f, f.Name))
		}
	}
	sortEntries(p.Funcs)
	sortEntries(p.Consts)
	sortEntries(p.Vars)
	sort.Slice(p.Types, func(i, j int) bool { return p.Types[i].Name < p.Types[j].Name })
	return p, nil
}

func sortEntries(es []entry) {
	sort.Slice(es, func(i, j int) bool { return es[i].Name < es[j].Name })
}

func (l *loader) typeEntry(lp *loaded, tp *doc.Type) typeEntry {
	te := typeEntry{entry: newEntry(tp.Name, "", tp.Doc)}
	ts := typeSpecOf(tp)
	if ts == nil {
		return te
	}
	te.Decl = typeHeader(lp.fset, ts)
	te.Members = l.members(lp, tp, tp.Name, 0)
	return te
}

func typeSpecOf(tp *doc.Type) *ast.TypeSpec {
	for _, s := range tp.Decl.Specs {
		if ts, ok := s.(*ast.TypeSpec); ok && ts.Name.Name == tp.Name {
			return ts
		}
	}
	return nil
}

// members lists the exported fields (or interface methods) and the methods of
// a type. For an alias of a type of another package of the module (the root
// package re-exports core this way) the members of the target are listed.
func (l *loader) members(lp *loaded, tp *doc.Type, shown string, depth int) []entry {
	ts := typeSpecOf(tp)
	if ts == nil {
		return nil
	}
	if ts.Assign.IsValid() && depth < 4 {
		if tlp, ttp := l.aliasTarget(lp, ts); ttp != nil {
			return l.members(tlp, ttp, shown, depth+1)
		}
	}
	var out []entry
	switch t := ts.Type.(type) {
	case *ast.StructType:
		out = append(out, fieldEntries(lp.fset, t.Fields, shown, false)...)
	case *ast.InterfaceType:
		out = append(out, fieldEntries(lp.fset, t.Methods, shown, true)...)
	}
	for _, m := range tp.Methods {
		if ast.IsExported(m.Name) {
			out = append(out, funcEntry(lp.fset, m, shown+"."+m.Name))
		}
	}
	return out
}

// aliasTarget resolves "type X = pkg.Y" (or pkg.Y[T]) to the documented type
// of a package of the same module.
func (l *loader) aliasTarget(lp *loaded, ts *ast.TypeSpec) (*loaded, *doc.Type) {
	expr := ts.Type
	for {
		switch e := expr.(type) {
		case *ast.IndexExpr:
			expr = e.X
			continue
		case *ast.IndexListExpr:
			expr = e.X
			continue
		}
		break
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return nil, nil
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil, nil
	}
	file := lp.typeFile[ts]
	if file == nil {
		return nil, nil
	}
	for _, imp := range file.Imports {
		ip, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		local := path.Base(ip)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		if local != pkgIdent.Name || !strings.HasPrefix(ip, l.module+"/") {
			continue
		}
		tlp, err := l.load(strings.TrimPrefix(ip, l.module+"/"))
		if err != nil {
			return nil, nil
		}
		for _, tp := range tlp.doc.Types {
			if tp.Name == sel.Sel.Name {
				return tlp, tp
			}
		}
	}
	return nil, nil
}

// fieldEntries lists the exported fields of a struct, or the exported methods
// of an interface when methods is true.
func fieldEntries(fset *token.FileSet, fl *ast.FieldList, shown string, methods bool) []entry {
	if fl == nil {
		return nil
	}
	var out []entry
	for _, f := range fl.List {
		text := f.Doc.Text()
		if text == "" {
			text = f.Comment.Text()
		}
		if len(f.Names) == 0 {
			if methods {
				continue // an embedded interface
			}
			name := embeddedName(f.Type)
			if ast.IsExported(name) {
				out = append(out, newEntry(shown+"."+name, fieldType(fset, f.Type), text))
			}
			continue
		}
		for _, n := range f.Names {
			if !n.IsExported() {
				continue
			}
			decl := n.Name + " " + fieldType(fset, f.Type)
			if methods {
				if ft, ok := f.Type.(*ast.FuncType); ok {
					decl = n.Name + strings.TrimPrefix(fieldType(fset, ft), "func")
				}
			}
			out = append(out, newEntry(shown+"."+n.Name, decl, text))
		}
	}
	return out
}

// embeddedName is the field name of an embedded field.
func embeddedName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return embeddedName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.IndexExpr:
		return embeddedName(t.X)
	case *ast.IndexListExpr:
		return embeddedName(t.X)
	}
	return ""
}

// fieldType prints a type on one line; a struct or interface body is elided.
func fieldType(fset *token.FileSet, e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StructType:
		if t.Fields != nil && len(t.Fields.List) > 0 {
			return "struct{ ... }"
		}
	case *ast.InterfaceType:
		if t.Methods != nil && len(t.Methods.List) > 0 {
			return "interface{ ... }"
		}
	}
	return oneLine(fset, e, true)
}

func funcEntry(fset *token.FileSet, f *doc.Func, name string) entry {
	d := *f.Decl
	d.Doc, d.Body = nil, nil
	return newEntry(name, oneLine(fset, &d, true), f.Doc)
}

// typeHeader prints "type Name[T any] struct" for a struct or interface and
// the whole declaration for any other type.
func typeHeader(fset *token.FileSet, ts *ast.TypeSpec) string {
	spec := *ts
	spec.Doc, spec.Comment = nil, nil
	switch ts.Type.(type) {
	case *ast.StructType:
		spec.Type = &ast.Ident{Name: "struct"}
	case *ast.InterfaceType:
		spec.Type = &ast.Ident{Name: "interface"}
	}
	return oneLine(fset, &ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{&spec}}, true)
}

const maxValueLen = 60

// valueEntries lists the exported names of constant or variable declarations.
func valueEntries(fset *token.FileSet, vs []*doc.Value, isConst bool) []entry {
	var out []entry
	kw := "var"
	if isConst {
		kw = "const"
	}
	for _, v := range vs {
		var inherited ast.Expr // the type of the previous spec of a const block
		for _, s := range v.Decl.Specs {
			spec, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typ := spec.Type
			if isConst {
				if typ == nil && len(spec.Values) == 0 {
					typ = inherited
				} else {
					inherited = spec.Type
				}
			}
			text := spec.Doc.Text()
			if text == "" {
				text = spec.Comment.Text()
			}
			if text == "" {
				text = v.Doc
			}
			for i, n := range spec.Names {
				if !n.IsExported() {
					continue
				}
				decl := kw + " " + n.Name
				if typ != nil {
					decl += " " + oneLine(fset, typ, true)
				}
				if len(spec.Values) == len(spec.Names) {
					if val, ok := shortValue(fset, spec.Values[i]); ok {
						decl += " = " + val
					}
				}
				out = append(out, newEntry(n.Name, decl, text))
			}
		}
	}
	return out
}

// shortValue prints an initializer when it is a short single line.
func shortValue(fset *token.FileSet, e ast.Expr) (string, bool) {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, e); err != nil || bytes.Contains(buf.Bytes(), []byte("\n")) {
		return "", false
	}
	s := buf.String()
	if len(s) > maxValueLen || strings.Contains(s, "`") {
		return "", false
	}
	return s, true
}

// oneLine prints a node on one line: white space is collapsed and the
// brackets of a multi-line parameter list are closed up.
func oneLine(fset *token.FileSet, node any, fixPunct bool) string {
	var buf bytes.Buffer
	cfg := printer.Config{Mode: printer.UseSpaces, Tabwidth: 8}
	if err := cfg.Fprint(&buf, fset, node); err != nil {
		return ""
	}
	s := strings.Join(strings.Fields(buf.String()), " ")
	if fixPunct {
		for _, r := range [][2]string{{"( ", "("}, {", )", ")"}, {" )", ")"}, {"[ ", "["}, {", ]", "]"}, {" ]", "]"}} {
			s = strings.ReplaceAll(s, r[0], r[1])
		}
	}
	return s
}

// newEntry builds a row from a doc comment text.
func newEntry(name, decl, docText string) entry {
	e := entry{Name: name, Decl: decl}
	var plain []string
	for _, para := range strings.Split(strings.ReplaceAll(strings.TrimSpace(docText), "\r\n", "\n"), "\n\n") {
		para = strings.TrimSpace(para)
		switch {
		case strings.HasPrefix(para, "Unstable:"):
			e.Unstable = true
		case strings.HasPrefix(para, "Deprecated:"):
			e.Deprecated = true
			e.DepNote = capitalize(firstSentence(strings.TrimPrefix(para, "Deprecated:")))
		default:
			plain = append(plain, para)
		}
	}
	if len(plain) > 0 {
		e.Desc = firstSentence(plain[0])
	}
	return e
}

func capitalize(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}
