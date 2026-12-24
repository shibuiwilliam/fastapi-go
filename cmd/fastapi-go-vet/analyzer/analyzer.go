// Package analyzer implements the fastapi-go vet analyzer: static checks of the
// struct tags and route registrations that fastapi-go would otherwise only
// reject when App.Build runs (or, for a misspelled tag, never).
//
// The analyzer reports, with a position on the tag or on the registration call:
//
//   - tag typos: an unknown tag key that is a near miss of a known one
//     (maxlength, gte, item_gt, quer) or an unknown option of a source tag;
//   - malformed tag values: a constraint that is not a number, a negative
//     length, a pattern that does not compile, a boolean tag that is not
//     "", "true" or "false", ...;
//   - constraints that do not suit the field type (min_length on an int, gt
//     on a string, items_gt on a scalar, a fraction as the bound of an int);
//   - path parameters that do not match the registered path (a `path` field
//     without a {placeholder}, a query field named like a placeholder);
//   - pb tags of the gRPC code-first mode: a number that is out of range,
//     reserved or used twice, and fields that lack the number (the tag names
//     and rules are provisional until grpcx exists).
//
// The rules are those of the fastapi-go runtime (internal/reflectx, schema and
// core), restated here because the analyzer cannot import an internal package
// of the framework. A rule is applied only when the analyzer is certain: a type
// it cannot classify (a named type with methods, a type from another library)
// is never reported, and a registration on an APIRouter is checked only for
// the mistakes that no router prefix can fix. Tag checks run in the packages
// that import fastapi-go.
//
// FastAPI counterpart: none. FastAPI reports the same mistakes at import time
// as Python exceptions or assertions; Go can report them at vet time.
package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// DefaultRoot is the import path of the fastapi-go module.
const DefaultRoot = "github.com/shibuiwilliam/fastapi-go"

// Analyzer is the fastapi-go vet analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "fastapivet",
	Doc: `check fastapi-go struct tags and route registrations

Reports misspelled tags, malformed tag values, constraints that do not suit the
type of the field, path parameters that do not match the registered path, and
pb tags that are out of range or missing.`,
	URL: "https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/vet.md",
	Run: run,
}

var rootPath string

func init() {
	Analyzer.Flags.StringVar(&rootPath, "root", DefaultRoot, "import path of the fastapi-go module")
}

// checker carries the state of one pass.
type checker struct {
	pass *analysis.Pass
	root string
	// fields maps the field objects declared in this package to their syntax, for the
	// diagnostics that start from a type (the gRPC rule).
	fields map[*types.Var]*ast.Field
	// reported records the fields that already have a pb diagnostic.
	reported map[*ast.Field]bool
}

func run(pass *analysis.Pass) (any, error) {
	root := rootPath
	if root == "" {
		root = DefaultRoot
	}
	c := &checker{pass: pass, root: root, fields: map[*types.Var]*ast.Field{}, reported: map[*ast.Field]bool{}}
	if pass.Pkg.Path() == root || strings.HasPrefix(pass.Pkg.Path(), root+"/") {
		return nil, nil // the framework's own packages are checked by its tests
	}
	if !c.importsFramework() {
		return nil, nil
	}
	c.checkStructs()
	for _, f := range pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				c.checkCall(call)
			}
			return true
		})
	}
	return nil, nil
}

// importsFramework reports whether the package imports fastapi-go (the root or
// any package below it).
func (c *checker) importsFramework() bool {
	for _, imp := range c.pass.Pkg.Imports() {
		if p := imp.Path(); p == c.root || strings.HasPrefix(p, c.root+"/") {
			return true
		}
	}
	return false
}

// inFramework reports whether pkg is the fastapi-go root package or its core
// implementation package (the root re-exports core's types as aliases, so a
// type may resolve to either).
func (c *checker) inFramework(pkg *types.Package) bool {
	return pkg != nil && (pkg.Path() == c.root || pkg.Path() == c.root+"/core")
}

func (c *checker) reportf(pos token.Pos, format string, args ...any) {
	c.pass.Report(analysis.Diagnostic{Pos: pos, Message: fmt.Sprintf(format, args...)})
}
