package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// internalMarker is the directive that marks an exported identifier of an
// implementation package as used only between the framework's own packages
// (layout.md §4.2). Being a "//word:word" directive it is hidden from godoc.
const internalMarker = "//fastapi:internal"

type declKind int

const (
	kindType declKind = iota
	kindFunc
	kindConst
	kindVar
)

func (k declKind) String() string {
	return [...]string{"type", "func", "const", "var"}[k]
}

// decl is one top-level declaration of an implementation package.
type decl struct {
	kind declKind
	name string
	file string // base name of the source file

	astFile *ast.File
	gen     *ast.GenDecl   // types, consts and vars
	tspec   *ast.TypeSpec  // kindType
	vspec   *ast.ValueSpec // kindConst, kindVar
	fn      *ast.FuncDecl  // kindFunc

	// effType is the name of the type of a const after iota inheritance
	// ("" when untyped or when the type is not a plain identifier), and
	// effTypeExpr the type expression itself.
	effType     string
	effTypeExpr ast.Expr
}

// exported reports whether the declaration is part of the package's public
// identifiers.
func (d *decl) exported() bool { return ast.IsExported(d.name) }

// pkgInfo is a parsed implementation package.
type pkgInfo struct {
	dir     string // slash-separated, relative to the module root
	path    string // import path
	name    string // package name
	fset    *token.FileSet
	files   []*ast.File
	decls   map[string]*decl
	order   []*decl // source order, files sorted by name
	methods map[string][]*ast.FuncDecl
}

// loader parses packages of the module, once each.
type loader struct {
	root   string
	module string
	pkgs   map[string]*pkgInfo
}

func newLoader(root string) (*loader, error) {
	mod, err := modulePath(root)
	if err != nil {
		return nil, err
	}
	return &loader{root: root, module: mod, pkgs: map[string]*pkgInfo{}}, nil
}

var moduleLine = regexp.MustCompile(`^module\s+("?)([^\s"]+)("?)\s*(//.*)?$`)

// modulePath reads the module path from root/go.mod.
func modulePath(root string) (string, error) {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m := moduleLine.FindStringSubmatch(strings.TrimSpace(sc.Text())); m != nil {
			return m[2], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s: no module line", filepath.Join(root, "go.mod"))
}

// importPath returns the import path of a module directory.
func (l *loader) importPath(dir string) string { return l.module + "/" + dir }

// dirOf returns the module directory of an import path, if it is in the module.
func (l *loader) dirOf(importPath string) (string, bool) {
	rest, ok := strings.CutPrefix(importPath, l.module+"/")
	return rest, ok
}

// load parses the non-test Go files of a package directory. Files with build
// constraints are read too, so the public API does not depend on the platform;
// files constrained by "ignore" are skipped.
func (l *loader) load(dir string) (*pkgInfo, error) {
	if p, ok := l.pkgs[dir]; ok {
		return p, nil
	}
	abs := filepath.Join(l.root, filepath.FromSlash(dir))
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("package directory %s: %w", dir, err)
	}
	p := &pkgInfo{
		dir: dir, path: l.importPath(dir), fset: token.NewFileSet(),
		decls: map[string]*decl{}, methods: map[string][]*ast.FuncDecl{},
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") ||
			strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	var fileNames []string
	for _, n := range names {
		f, err := parser.ParseFile(p.fset, filepath.Join(abs, n), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("package directory %s: %w", dir, err)
		}
		if ignoredByTag(f) {
			continue
		}
		if p.name == "" {
			p.name = f.Name.Name
		} else if p.name != f.Name.Name {
			return nil, fmt.Errorf("package directory %s: files %s and %s declare packages %s and %s",
				dir, fileNames[0], n, p.name, f.Name.Name)
		}
		p.files = append(p.files, f)
		fileNames = append(fileNames, n)
	}
	if len(p.files) == 0 {
		return nil, fmt.Errorf("package directory %s: no Go files", dir)
	}
	for i, f := range p.files {
		p.collect(f, fileNames[i])
	}
	l.pkgs[dir] = p
	return p, nil
}

// ignoredByTag reports whether the file carries "//go:build ignore".
func ignoredByTag(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.TrimSpace(c.Text) == "//go:build ignore" {
				return true
			}
		}
	}
	return false
}

// collect records the top-level declarations of one file. A name declared in
// several files (platform variants) keeps its first declaration.
func (p *pkgInfo) collect(f *ast.File, file string) {
	add := func(d *decl) {
		if d.name == "_" || d.name == "init" {
			return
		}
		if _, dup := p.decls[d.name]; dup {
			return
		}
		d.file, d.astFile = file, f
		p.decls[d.name] = d
		p.order = append(p.order, d)
	}
	for _, dd := range f.Decls {
		switch dd := dd.(type) {
		case *ast.FuncDecl:
			if dd.Recv != nil {
				if recv := recvTypeName(dd); recv != "" {
					p.methods[recv] = append(p.methods[recv], dd)
				}
				continue
			}
			add(&decl{kind: kindFunc, name: dd.Name.Name, fn: dd})
		case *ast.GenDecl:
			p.collectGen(dd, add)
		}
	}
}

func (p *pkgInfo) collectGen(g *ast.GenDecl, add func(*decl)) {
	switch g.Tok {
	case token.TYPE:
		for _, s := range g.Specs {
			ts := s.(*ast.TypeSpec)
			add(&decl{kind: kindType, name: ts.Name.Name, gen: g, tspec: ts})
		}
	case token.VAR:
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for _, n := range vs.Names {
				add(&decl{kind: kindVar, name: n.Name, gen: g, vspec: vs})
			}
		}
	case token.CONST:
		// A spec without type and values repeats the previous one (iota).
		var typ string
		var typExpr ast.Expr
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			switch {
			case vs.Type != nil:
				typ, typExpr = "", vs.Type
				if id, ok := vs.Type.(*ast.Ident); ok {
					typ = id.Name
				}
			case len(vs.Values) > 0:
				typ, typExpr = "", nil
			}
			for _, n := range vs.Names {
				add(&decl{kind: kindConst, name: n.Name, gen: g, vspec: vs, effType: typ, effTypeExpr: typExpr})
			}
		}
	}
}

// recvTypeName returns the base type name of a method's receiver.
func recvTypeName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return ""
	}
	t := fn.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.ParenExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// docOf returns the doc comment of a declaration.
func (d *decl) docOf() *ast.CommentGroup {
	switch d.kind {
	case kindFunc:
		return d.fn.Doc
	case kindType:
		if d.tspec.Doc != nil {
			return d.tspec.Doc
		}
		if len(d.gen.Specs) == 1 {
			return d.gen.Doc
		}
	default:
		if d.vspec.Doc != nil {
			return d.vspec.Doc
		}
		if len(d.gen.Specs) == 1 {
			return d.gen.Doc
		}
	}
	return nil
}

// internal reports whether the declaration carries the //fastapi:internal
// directive, on its own doc comment or on the doc comment of its block.
func (d *decl) internal() bool {
	groups := []*ast.CommentGroup{d.docOf()}
	switch d.kind {
	case kindFunc:
	case kindType:
		groups = append(groups, d.tspec.Doc, d.gen.Doc)
	default:
		groups = append(groups, d.vspec.Doc, d.gen.Doc)
	}
	for _, cg := range groups {
		if hasMarker(cg) {
			return true
		}
	}
	return false
}

func hasMarker(cg *ast.CommentGroup) bool {
	if cg == nil {
		return false
	}
	for _, c := range cg.List {
		if strings.TrimSpace(c.Text) == internalMarker {
			return true
		}
	}
	return false
}

// hasMethods reports whether the type has exported methods that the root's
// alias does not show: declared methods, or an interface with exported methods
// or embedded elements.
func (p *pkgInfo) hasMethods(d *decl) bool {
	for _, m := range p.methods[d.name] {
		if m.Name.IsExported() {
			return true
		}
	}
	if it, ok := d.tspec.Type.(*ast.InterfaceType); ok && it.Methods != nil {
		for _, f := range it.Methods.List {
			if len(f.Names) == 0 {
				// An embedded interface may bring methods; a union or ~T
				// element (a constraint's type set) does not.
				switch e := f.Type.(type) {
				case *ast.Ident:
					if types.Universe.Lookup(e.Name) == nil {
						return true
					}
				case *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
					return true
				}
				continue
			}
			for _, n := range f.Names {
				if n.IsExported() {
					return true
				}
			}
		}
	}
	return false
}

// subpackages returns, in sorted order, the directories of root/dir and below
// that contain non-test Go files, skipping internal, testdata and hidden
// directories.
func subpackages(root, dir string) ([]string, error) {
	var out []string
	var walk func(rel string) error
	walk = func(rel string) error {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		hasGo := false
		for _, e := range entries {
			n := e.Name()
			switch {
			case e.IsDir():
				if n == "internal" || n == "testdata" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
					continue
				}
				if err := walk(path.Join(rel, n)); err != nil {
					return err
				}
			case strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go"):
				hasGo = true
			}
		}
		if hasGo {
			out = append(out, rel)
		}
		return nil
	}
	if err := walk(dir); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}
