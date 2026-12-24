package analyzer

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// routeFuncs are the registration functions of the root package, and the index of
// their path argument.
var routeFuncs = map[string]bool{
	"Get": true, "Post": true, "Put": true, "Patch": true, "Delete": true,
	"Head": true, "Options": true, "Trace": true, "APIRoute": true, "WebSocketRoute": true,
}

// grpcFuncs are the code-first gRPC registration functions of grpcx. The package
// does not exist yet: the names are the ones of docs/design/grpc.md.
var grpcFuncs = map[string]bool{"Unary": true, "ServerStream": true, "ClientStream": true, "Bidi": true}

func (c *checker) checkCall(call *ast.CallExpr) {
	id := calleeIdent(call.Fun)
	if id == nil {
		return
	}
	fn, ok := c.pass.TypesInfo.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return
	}
	inst, hasInst := c.pass.TypesInfo.Instances[id]
	switch {
	case c.inFramework(fn.Pkg()) && routeFuncs[fn.Name()]:
		if hasInst && inst.TypeArgs.Len() >= 1 {
			c.checkRoute(call, inst.TypeArgs.At(0))
		}
	case fn.Pkg().Path() == c.root+"/grpcx" && grpcFuncs[fn.Name()]:
		if hasInst {
			c.checkGRPC(call, fn, inst.TypeArgs)
		}
	}
}

// calleeIdent returns the identifier that names the called function: the Sel of
// pkg.F, the F of F, looking through explicit instantiation and parentheses.
func calleeIdent(fun ast.Expr) *ast.Ident {
	for {
		switch f := fun.(type) {
		case *ast.ParenExpr:
			fun = f.X
		case *ast.IndexExpr:
			fun = f.X
		case *ast.IndexListExpr:
			fun = f.X
		case *ast.SelectorExpr:
			return f.Sel
		case *ast.Ident:
			return f
		default:
			return nil
		}
	}
}

// param is a parameter that the input struct of a route declares.
type param struct {
	source string // the tag key
	alias  string // the external name
	field  string // the Go field name
}

// inputParams lists the path, query, body, form and file parameters of the input
// struct in, flattening embedded structs that have no source tag (the rule of
// docs/design/api.md section 4.1). ok is false when the type is not a struct the
// analyzer can read.
func (c *checker) inputParams(in types.Type) (name string, params []param, ok bool) {
	in = types.Unalias(in)
	if n, isNamed := in.(*types.Named); isNamed {
		name = n.Obj().Name()
	} else {
		name = "struct"
	}
	st, isStruct := in.Underlying().(*types.Struct)
	if !isStruct {
		return name, nil, false
	}
	c.walkParams(st, 0, &params)
	return name, params, true
}

func (c *checker) walkParams(st *types.Struct, depth int, out *[]param) {
	if depth > maxWrapperDepth {
		return
	}
	for i := range st.NumFields() {
		f := st.Field(i)
		pairs, err := lexTag(st.Tag(i))
		if err != nil {
			continue
		}
		source, errs := parseSource(pairs)
		if len(errs) > 0 {
			continue // reported where the struct is declared
		}
		if source.key == "" {
			if f.Embedded() {
				t := types.Unalias(f.Type())
				if p, ok := t.(*types.Pointer); ok {
					t = types.Unalias(p.Elem())
				}
				if inner, ok := t.Underlying().(*types.Struct); ok {
					c.walkParams(inner, depth+1, out)
				}
			}
			continue
		}
		switch source.key {
		case "path", "query", "form", "file", "body":
		default:
			continue
		}
		alias := source.name
		if alias == "" {
			// A param model (a struct with an empty name) has no name of its own.
			if source.key != "path" && c.classify(f.Type()).kind == kStruct {
				continue
			}
			alias = snakeCase(f.Name())
		}
		*out = append(*out, param{source: source.key, alias: alias, field: f.Name()})
	}
}

// checkRoute checks the path parameters of one registration against its path.
//
// A `path` field without a {placeholder} is a mistake only when the whole path
// is known, which it is on an *App: an APIRouter adds a prefix that may hold the
// placeholder. A query, form, file or body field that has the name of a
// placeholder is a mistake for any prefix (FastAPI asserts "Cannot use Query for
// path param").
func (c *checker) checkRoute(call *ast.CallExpr, in types.Type) {
	if len(call.Args) < 2 {
		return
	}
	tv, ok := c.pass.TypesInfo.Types[call.Args[1]]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return
	}
	path := constant.StringVal(tv.Value)
	name, params, ok := c.inputParams(in)
	if !ok {
		return
	}
	names := placeholders(path)
	full := c.isAppArg(call.Args[0])
	for _, p := range params {
		switch {
		case p.source == "path":
			if full && !slices.Contains(names, p.alias) {
				c.reportf(call.Pos(), "path parameter %q (%s.%s) has no {%s} placeholder in %q (%s)",
					p.alias, name, p.field, p.alias, path, describePlaceholders(names))
			}
		case slices.Contains(names, p.alias):
			c.reportf(call.Pos(), "%s parameter %q (%s.%s) is also the {%s} placeholder of %q: declare it with a path tag (FastAPI asserts \"Cannot use `%s` for path param\")",
				p.source, p.alias, name, p.field, p.alias, path, strings.ToUpper(p.source[:1])+p.source[1:])
		}
	}
}

func describePlaceholders(names []string) string {
	if len(names) == 0 {
		return "the path has no placeholders"
	}
	return "placeholders: " + strings.Join(names, ", ")
}

// isAppArg reports whether the registrar argument is a *App (not an APIRouter or
// the Registrar interface).
func (c *checker) isAppArg(arg ast.Expr) bool {
	t := c.pass.TypesInfo.TypeOf(arg)
	if t == nil {
		return false
	}
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := types.Unalias(p.Elem()).(*types.Named)
	return ok && n.Obj().Name() == "App" && c.inFramework(n.Obj().Pkg())
}

// checkGRPC reports the fields without a pb number in the message types of a gRPC
// registration. A struct that has some numbered fields is reported by the struct
// check; this one finds the structs that have none and are reachable from the
// input and output types.
func (c *checker) checkGRPC(call *ast.CallExpr, fn *types.Func, targs *types.TypeList) {
	method := fn.Name()
	for _, a := range call.Args {
		if tv, ok := c.pass.TypesInfo.Types[a]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			method = strconv.Quote(constant.StringVal(tv.Value))
			break
		}
	}
	seen := map[*types.Named]bool{}
	var walk func(t types.Type, depth int)
	walk = func(t types.Type, depth int) {
		if depth > maxWrapperDepth {
			return
		}
		switch tt := types.Unalias(t).(type) {
		case *types.Pointer:
			walk(tt.Elem(), depth+1)
		case *types.Slice:
			walk(tt.Elem(), depth+1)
		case *types.Array:
			walk(tt.Elem(), depth+1)
		case *types.Map:
			walk(tt.Key(), depth+1)
			walk(tt.Elem(), depth+1)
		case *types.Named:
			if seen[tt] {
				return
			}
			seen[tt] = true
			for i := range tt.TypeArgs().Len() {
				walk(tt.TypeArgs().At(i), depth+1)
			}
			if tt.Obj().Pkg() != c.pass.Pkg {
				return
			}
			if st, ok := tt.Underlying().(*types.Struct); ok {
				c.checkMessageStruct(tt, st, method, fn, depth)
				for i := range st.NumFields() {
					walk(st.Field(i).Type(), depth+1)
				}
			}
		}
	}
	for i := range targs.Len() {
		walk(targs.At(i), 0)
	}
}

// checkMessageStruct reports the fields of a message struct that have no pb tag,
// when the struct has no numbered field at all.
func (c *checker) checkMessageStruct(n *types.Named, st *types.Struct, method string, fn *types.Func, _ int) {
	for i := range st.NumFields() {
		if v, ok := lookup(mustLex(st.Tag(i)), "pb"); ok && strings.TrimSpace(v) != "-" {
			return // some field is numbered: the struct check reports the rest
		}
	}
	for i := range st.NumFields() {
		f := st.Field(i)
		field, ok := c.fields[f]
		if !ok {
			continue
		}
		pairs := mustLex(st.Tag(i))
		if !c.pbCandidate(field, f.Name(), pairs, f.Type()) {
			continue
		}
		c.reportMissingPB(field, f.Name(), fmt.Sprintf(": %s is used by the gRPC method %s (grpcx.%s), which needs an explicit field number %s",
			n.Obj().Name(), method, fn.Name(), pbHint))
	}
}

func mustLex(tag string) []tagPair {
	pairs, _ := lexTag(tag)
	return pairs
}
