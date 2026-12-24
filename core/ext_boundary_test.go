package core_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The extension packages (graphql/, grpcx/) use the dependency engine of the REST routes
// through the bridge of package core (core/export_ext.go), and nothing else of core
// (docs/design/layout.md §2.4 and §3.4, graphql.md G-4). depguard keeps the imports apart
// (.golangci.yml: the rules graphql, graphql-bridge, grpcx, grpcx-bridge); this test is the
// same rule as a test, plus what depguard cannot say: the bridge files use only the
// identifiers that core marks //fastapi:internal in export*.go.

const modulePath = "github.com/shibuiwilliam/fastapi-go"

// isBridgeFile reports whether name is a file that may import package core: bridge.go and
// bridge_*.go, but not their tests (the depguard rules of .golangci.yml say the same).
func isBridgeFile(name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	return name == "bridge.go" || (strings.HasPrefix(name, "bridge_") && strings.HasSuffix(name, ".go"))
}

// bridgeIdentifiers returns the exported top-level identifiers of core that carry
// //fastapi:internal in a file named export.go or export_*.go.
func bridgeIdentifiers(t testing.TB) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	files, err := filepath.Glob("export*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		mark := func(doc *ast.CommentGroup, names ...*ast.Ident) {
			if doc == nil || !strings.Contains(doc.Text()+commentLines(doc), "//fastapi:internal") {
				return
			}
			for _, n := range names {
				if n.IsExported() {
					ids[n.Name] = true
				}
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					mark(d.Doc, d.Name)
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					doc := d.Doc
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						if sp.Doc != nil {
							doc = sp.Doc
						}
						mark(doc, sp.Name)
					case *ast.ValueSpec:
						if sp.Doc != nil {
							doc = sp.Doc
						}
						mark(doc, sp.Names...)
					}
				}
			}
		}
	}
	return ids
}

// commentLines returns the raw text of the comments of g (Text() drops directive lines).
func commentLines(g *ast.CommentGroup) string {
	var b strings.Builder
	for _, c := range g.List {
		b.WriteString(c.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// boundaryProblems checks one Go file of an extension package: name is its base name, src its
// source, bridge the identifiers of core that may be used.
func boundaryProblems(name string, src []byte, bridge map[string]bool) (problems []string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly|parser.SkipObjectResolution)
	if err != nil {
		return []string{err.Error()}
	}
	coreName := ""
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		switch {
		case strings.HasPrefix(path, modulePath+"/core/"):
			problems = append(problems, name+": imports "+path+"; import the root package (only bridge files import core itself)")
		case path == modulePath+"/core":
			if !isBridgeFile(name) {
				problems = append(problems, name+": imports core; only bridge.go and bridge_*.go (not their _test.go files) may")
				continue
			}
			coreName = "core"
			if im.Name != nil {
				coreName = im.Name.Name
			}
			if coreName == "_" || coreName == "." {
				problems = append(problems, name+": imports core as "+coreName+"; use a plain import so that the identifiers are checked")
				coreName = ""
			}
		}
	}
	if coreName == "" {
		return problems
	}
	full, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return append(problems, err.Error())
	}
	ast.Inspect(full, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == coreName && !bridge[sel.Sel.Name] {
			problems = append(problems, name+": uses core."+sel.Sel.Name+", which is not a bridge identifier (//fastapi:internal in core/export*.go)")
		}
		return true
	})
	return problems
}

func TestBoundaryChecker(t *testing.T) {
	t.Parallel()
	bridge := map[string]bool{"ExtInputs": true, "NewExtSession": true}
	tests := []struct {
		name, file, src string
		want            string // a substring of the one problem; "" for none
	}{
		{"root only", "x.go", `package p; import fastapi "github.com/shibuiwilliam/fastapi-go"; var _ fastapi.App`, ""},
		{"core in an ordinary file", "x.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs`, "only bridge.go"},
		{"core in bridge.go", "bridge.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs; var _ = core.NewExtSession`, ""},
		{"core in bridge_ext.go", "bridge_ext.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs`, ""},
		{"core in the test of bridge.go", "bridge_test.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs`, "only bridge.go"},
		{"core in the test of a bridge_ext.go", "bridge_ext_test.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs`, "only bridge.go"},
		{"a file that only looks like a bridge", "bridged.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ core.ExtInputs`, "only bridge.go"},
		{"an identifier that is not part of the bridge", "bridge.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core"; var _ = core.New`, "core.New"},
		{"core/di in a bridge file", "bridge.go", `package p; import "github.com/shibuiwilliam/fastapi-go/core/di"; var _ di.Scope`, "core/di"},
		{"a renamed import is checked", "bridge.go", `package p; import c "github.com/shibuiwilliam/fastapi-go/core"; var _ = c.Get`, "core.Get"},
		{"a blank import hides nothing", "bridge.go", `package p; import _ "github.com/shibuiwilliam/fastapi-go/core"`, "plain import"},
		{"a local variable named core is not the package", "x.go", `package p; type s struct{ core int }; func f(v s) int { return v.core }`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := boundaryProblems(tt.file, []byte(tt.src), bridge)
			switch {
			case tt.want == "" && len(got) != 0:
				t.Errorf("problems = %v, want none", got)
			case tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)):
				t.Errorf("problems = %v, want one that mentions %q", got, tt.want)
			}
		})
	}
}

// The identifiers that count as the bridge are the ones export_ext.go marks; a few that
// must be there, and none that is not marked.
func TestBridgeIdentifiers(t *testing.T) {
	t.Parallel()
	ids := bridgeIdentifiers(t)
	for _, want := range []string{"ExtEntry", "ExtSpec", "ExtInputs", "NewExtInputs", "WithExtInputs", "ExtSession", "NewExtSession", "ExtProtocol", "UseExtProtocol", "AttachExtInputs"} {
		if !ids[want] {
			t.Errorf("%s is not marked //fastapi:internal in core/export*.go", want)
		}
	}
	for _, not := range []string{"New", "App", "Get", "Request", "Provide"} {
		if ids[not] {
			t.Errorf("%s must not be a bridge identifier", not)
		}
	}
}

// TestExtensionsUseOnlyTheBridge walks graphql/ and grpcx/ (the files that exist now).
func TestExtensionsUseOnlyTheBridge(t *testing.T) {
	bridge := bridgeIdentifiers(t)
	var problems []string
	for _, dir := range []string{"../graphql", "../grpcx"} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, pr := range boundaryProblems(d.Name(), src, bridge) {
				problems = append(problems, filepath.ToSlash(p)+": "+pr)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
