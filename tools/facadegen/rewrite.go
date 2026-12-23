package main

import (
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"go/types"
	"path"
	"regexp"
	"strings"
)

// copier deep-copies type expressions into position-free nodes (which the
// printer lays out on one line), passing every identifier in type position and
// every package-qualified name through a hook. Field, parameter and method
// names are copied as they are.
type copier struct {
	ident func(*ast.Ident) (ast.Expr, error)
	sel   func(*ast.SelectorExpr) (ast.Expr, error)
}

// identityCopier copies expressions unchanged.
func identityCopier() *copier {
	return &copier{
		ident: func(id *ast.Ident) (ast.Expr, error) { return &ast.Ident{Name: id.Name}, nil },
		sel: func(s *ast.SelectorExpr) (ast.Expr, error) {
			x, ok := s.X.(*ast.Ident)
			if !ok {
				return nil, fmt.Errorf("unsupported qualified expression %s", exprString(s))
			}
			return &ast.SelectorExpr{X: &ast.Ident{Name: x.Name}, Sel: &ast.Ident{Name: s.Sel.Name}}, nil
		},
	}
}

func (c *copier) expr(e ast.Expr) (ast.Expr, error) {
	switch e := e.(type) {
	case nil:
		return nil, nil
	case *ast.Ident:
		return c.ident(e)
	case *ast.SelectorExpr:
		return c.sel(e)
	case *ast.StarExpr:
		x, err := c.expr(e.X)
		return &ast.StarExpr{X: x}, err
	case *ast.ParenExpr:
		x, err := c.expr(e.X)
		return &ast.ParenExpr{X: x}, err
	case *ast.Ellipsis:
		x, err := c.expr(e.Elt)
		return &ast.Ellipsis{Elt: x}, err
	case *ast.ArrayType:
		var ln ast.Expr
		if e.Len != nil {
			if _, dots := e.Len.(*ast.Ellipsis); dots {
				ln = &ast.Ellipsis{}
			} else {
				var err error
				if ln, err = c.expr(e.Len); err != nil {
					return nil, err
				}
			}
		}
		elt, err := c.expr(e.Elt)
		return &ast.ArrayType{Len: ln, Elt: elt}, err
	case *ast.MapType:
		k, err := c.expr(e.Key)
		if err != nil {
			return nil, err
		}
		v, err := c.expr(e.Value)
		return &ast.MapType{Key: k, Value: v}, err
	case *ast.ChanType:
		v, err := c.expr(e.Value)
		return &ast.ChanType{Dir: e.Dir, Value: v}, err
	case *ast.FuncType:
		ps, err := c.fields(e.Params)
		if err != nil {
			return nil, err
		}
		rs, err := c.fields(e.Results)
		return &ast.FuncType{Params: ps, Results: rs}, err
	case *ast.InterfaceType:
		return c.inlineType("interface", e.Methods, true)
	case *ast.StructType:
		return c.inlineType("struct", e.Fields, false)
	case *ast.IndexExpr:
		x, err := c.expr(e.X)
		if err != nil {
			return nil, err
		}
		i, err := c.expr(e.Index)
		return &ast.IndexExpr{X: x, Index: i}, err
	case *ast.IndexListExpr:
		x, err := c.expr(e.X)
		if err != nil {
			return nil, err
		}
		is := make([]ast.Expr, len(e.Indices))
		for i, ix := range e.Indices {
			if is[i], err = c.expr(ix); err != nil {
				return nil, err
			}
		}
		return &ast.IndexListExpr{X: x, Indices: is}, nil
	case *ast.UnaryExpr:
		x, err := c.expr(e.X)
		return &ast.UnaryExpr{Op: e.Op, X: x}, err
	case *ast.BinaryExpr:
		x, err := c.expr(e.X)
		if err != nil {
			return nil, err
		}
		y, err := c.expr(e.Y)
		return &ast.BinaryExpr{X: x, Op: e.Op, Y: y}, err
	case *ast.BasicLit:
		return &ast.BasicLit{Kind: e.Kind, Value: e.Value}, nil
	}
	return nil, fmt.Errorf("unsupported expression %T in a type", e)
}

// inlineType renders an anonymous struct or interface type as one line of text
// ("struct{ A int; B string }") held in an identifier node, which the printer
// emits verbatim. Printing the nodes themselves would spread the type over
// several lines.
func (c *copier) inlineType(kw string, fl *ast.FieldList, iface bool) (ast.Expr, error) {
	if fl == nil || len(fl.List) == 0 {
		return &ast.Ident{Name: kw + "{}"}, nil
	}
	var parts []string
	for _, f := range fl.List {
		t, err := c.expr(f.Type)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, n := range f.Names {
			names = append(names, n.Name)
		}
		text := exprString(t)
		switch {
		case len(names) == 0:
		case iface:
			text = names[0] + strings.TrimPrefix(text, "func")
		default:
			text = strings.Join(names, ", ") + " " + text
		}
		if f.Tag != nil {
			text += " " + f.Tag.Value
		}
		parts = append(parts, text)
	}
	return &ast.Ident{Name: kw + "{ " + strings.Join(parts, "; ") + " }"}, nil
}

// fields copies a field list. Names are copied verbatim; only the types go
// through the hooks.
func (c *copier) fields(fl *ast.FieldList) (*ast.FieldList, error) {
	if fl == nil {
		return nil, nil
	}
	out := &ast.FieldList{}
	for _, f := range fl.List {
		t, err := c.expr(f.Type)
		if err != nil {
			return nil, err
		}
		nf := &ast.Field{Type: t}
		for _, n := range f.Names {
			nf.Names = append(nf.Names, &ast.Ident{Name: n.Name})
		}
		if f.Tag != nil {
			nf.Tag = &ast.BasicLit{Kind: f.Tag.Kind, Value: f.Tag.Value}
		}
		out.List = append(out.List, nf)
	}
	return out, nil
}

// exprString prints an expression.
func exprString(e ast.Expr) string {
	var b strings.Builder
	_ = printer.Fprint(&b, token.NewFileSet(), e)
	return b.String()
}

// oneLine prints an expression collapsed onto one line.
func oneLine(e ast.Expr) string {
	return strings.Join(strings.Fields(exprString(e)), " ")
}

// importSet tracks the imports of one generated file and the local name each
// path is known by. Two paths wanting the same name is an error.
type importSet struct {
	byPath map[string]string
	byName map[string]string
}

func newImportSet() *importSet {
	return &importSet{byPath: map[string]string{}, byName: map[string]string{}}
}

func (s *importSet) add(importPath, name string) error {
	if have, ok := s.byPath[importPath]; ok {
		if have != name {
			return fmt.Errorf("import %q is used as both %s and %s", importPath, have, name)
		}
		return nil
	}
	if other, ok := s.byName[name]; ok {
		return fmt.Errorf("imports %q and %q are both named %s; give one of them an alias in its source file", other, importPath, name)
	}
	s.byPath[importPath], s.byName[name] = name, importPath
	return nil
}

var majorSuffix = regexp.MustCompile(`^v\d+$`)

// guessPackageName returns the likely package name of a non-module import
// path: the last element, skipping a major-version suffix.
func guessPackageName(importPath string) string {
	parts := strings.Split(importPath, "/")
	name := parts[len(parts)-1]
	if majorSuffix.MatchString(name) && len(parts) > 1 {
		name = parts[len(parts)-2]
	}
	return name
}

// rewriter rewrites the types of one declaration's signature for the root
// package: identifiers of the implementation package that the root re-exports
// become bare names, other qualified names keep their import.
type rewriter struct {
	g       *generator
	pkg     *pkgInfo
	d       *decl
	imports *importSet
	tparams map[string]bool
	used    map[string]bool // import names the rewritten signature refers to
}

func (g *generator) newRewriter(d *decl, pkg *pkgInfo, imports *importSet) *rewriter {
	return &rewriter{g: g, pkg: pkg, d: d, imports: imports, tparams: map[string]bool{}, used: map[string]bool{}}
}

func (r *rewriter) where() string { return r.pkg.dir + "." + r.d.name }

func (r *rewriter) copier() *copier {
	return &copier{ident: r.ident, sel: r.sel}
}

func (r *rewriter) ident(id *ast.Ident) (ast.Expr, error) {
	n := id.Name
	if r.tparams[n] || types.Universe.Lookup(n) != nil {
		return &ast.Ident{Name: n}, nil
	}
	if target, ok := r.pkg.decls[n]; ok {
		if target.exported() && r.g.listed[listKey(r.pkg.dir, n)] {
			return &ast.Ident{Name: n}, nil
		}
		return nil, fmt.Errorf("%s: the signature refers to %s.%s, which is not listed in %s; list it, or change the signature",
			r.where(), r.pkg.dir, n, r.g.cfg.API)
	}
	return nil, fmt.Errorf("%s: cannot resolve identifier %s in the signature", r.where(), n)
}

func (r *rewriter) sel(s *ast.SelectorExpr) (ast.Expr, error) {
	x, ok := s.X.(*ast.Ident)
	if !ok {
		return nil, fmt.Errorf("%s: unsupported qualified expression %s in the signature", r.where(), exprString(s))
	}
	spec := r.findImport(x.Name)
	if spec == nil {
		return nil, fmt.Errorf("%s: cannot resolve package qualifier %s in %s", r.where(), x.Name, exprString(s))
	}
	importPath := strings.Trim(spec.Path.Value, "\"`")
	dir, local := r.g.l.dirOf(importPath)
	if local {
		if r.g.listed[listKey(dir, s.Sel.Name)] {
			return &ast.Ident{Name: s.Sel.Name}, nil
		}
		if r.g.underImpl(dir) {
			return nil, fmt.Errorf("%s: the signature refers to %s.%s, which is not listed in %s; list it, or change the signature",
				r.where(), dir, s.Sel.Name, r.g.cfg.API)
		}
	}
	name := x.Name
	if local {
		other, err := r.g.l.load(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.where(), err)
		}
		if spec.Name == nil {
			name = other.name
		}
	}
	if err := r.imports.add(importPath, name); err != nil {
		return nil, fmt.Errorf("%s: %w", r.where(), err)
	}
	r.used[name] = true
	return &ast.SelectorExpr{X: &ast.Ident{Name: name}, Sel: &ast.Ident{Name: s.Sel.Name}}, nil
}

// findImport returns the import of the declaration's file that is known as name.
func (r *rewriter) findImport(name string) *ast.ImportSpec {
	for _, spec := range r.d.astFile.Imports {
		importPath := strings.Trim(spec.Path.Value, "\"`")
		var have string
		switch {
		case spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == "."):
			continue
		case spec.Name != nil:
			have = spec.Name.Name
		default:
			have = guessPackageName(importPath)
			if dir, ok := r.g.l.dirOf(importPath); ok {
				if p, err := r.g.l.load(dir); err == nil {
					have = p.name
				} else {
					have = path.Base(dir)
				}
			}
		}
		if have == name {
			return spec
		}
	}
	return nil
}

// typeParams rewrites the type parameter list of a declaration. It returns
// the declaration form ("[In, Out any]"), the argument form ("[In, Out]") and
// registers the names so that identifiers resolve to them.
func (r *rewriter) typeParams(fl *ast.FieldList) (decl, args string, err error) {
	if fl == nil || len(fl.List) == 0 {
		return "", "", nil
	}
	for _, f := range fl.List {
		for _, n := range f.Names {
			r.tparams[n.Name] = true
		}
	}
	var groups, names []string
	for _, f := range fl.List {
		c, err := r.copier().expr(f.Type)
		if err != nil {
			return "", "", err
		}
		var ns []string
		for _, n := range f.Names {
			ns = append(ns, n.Name)
		}
		names = append(names, ns...)
		groups = append(groups, strings.Join(ns, ", ")+" "+exprString(c))
	}
	return "[" + strings.Join(groups, ", ") + "]", "[" + strings.Join(names, ", ") + "]", nil
}
