package analyzer

import (
	"fmt"
	"go/ast"
	"go/types"
	"strconv"
	"strings"
)

// checkStructs visits every struct type declared in the package: the tag checks
// are made on all of them, because a struct is only known to be an input or a
// model by how it is used, and the tags have one meaning wherever they are.
func (c *checker) checkStructs() {
	seen := map[*ast.StructType]bool{}
	for _, f := range c.pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.TypeSpec:
				if st, ok := n.Type.(*ast.StructType); ok && !seen[st] {
					seen[st] = true
					c.checkStruct(st, n.Name.Name)
				}
			case *ast.StructType:
				if !seen[n] {
					seen[n] = true
					c.checkStruct(n, "")
				}
			}
			return true
		})
	}
}

// pbField is a field that may need a pb tag.
type pbField struct {
	field *ast.Field
	name  string
	// number is the pb field number (valid or not); hasPB is set when there is a
	// numeric pb tag.
	hasPB bool
	// candidate is set when the field would be a gRPC message field (so it needs a
	// number).
	candidate bool
}

func (c *checker) checkStruct(st *ast.StructType, typeName string) {
	var pbFields []pbField
	pbNumbers := map[uint64]string{}
	for _, field := range st.Fields.List {
		for _, id := range field.Names {
			if v, ok := c.pass.TypesInfo.Defs[id].(*types.Var); ok {
				c.fields[v] = field
			}
		}
		typ := c.pass.TypesInfo.TypeOf(field.Type)
		var pairs []tagPair
		pos := field.Pos()
		if field.Tag != nil {
			pos = field.Tag.Pos()
			raw, err := strconv.Unquote(field.Tag.Value)
			if err == nil {
				var lerr error
				pairs, lerr = lexTag(raw)
				if dup, ok := lerr.(*duplicateKeyError); ok {
					c.reportf(pos, "%s", dup.Error())
					pairs = nil
				} else if lerr != nil {
					pairs = nil // go vet's structtag check reports the syntax
				}
			}
		}
		blank := len(field.Names) > 0
		first := ""
		for _, id := range field.Names {
			if id.Name != "_" {
				blank = false
			}
		}
		if len(field.Names) > 0 {
			first = field.Names[0].Name
		}
		if len(pairs) > 0 {
			var errs []string
			if blank {
				errs = append(errs, typoErrors(pairs)...)
				errs = append(errs, modelConfigErrors(pairs)...)
			} else {
				errs = c.fieldErrors(pairs, typ)
			}
			for _, e := range errs {
				c.reportf(pos, "%s", e)
			}
		}
		if len(field.Names) == 0 || blank {
			continue
		}
		pf := pbField{field: field, name: first, candidate: c.pbCandidate(field, first, pairs, typ)}
		if v, ok := lookup(pairs, "pb"); ok {
			if msg, hasNumber, n := pbTagError(v); msg != "" {
				c.reportf(pos, "pb: %s", msg)
			} else if hasNumber {
				pf.hasPB = true
				if prev, dup := pbNumbers[n]; dup {
					c.reportf(pos, "pb: field number %d is already used by %s", n, prev)
				} else {
					pbNumbers[n] = first
				}
			}
		}
		pbFields = append(pbFields, pf)
	}
	c.checkPartialPB(pbFields, typeName)
}

// fieldErrors returns the mistakes in the tags of one field.
func (c *checker) fieldErrors(pairs []tagPair, typ types.Type) []string {
	errs := typoErrors(pairs)
	source, e := parseSource(pairs)
	errs = append(errs, e...)
	ft, e := parseFieldTags(pairs, source)
	errs = append(errs, e...)
	if typ == nil || source.key == "depends" || source.key == "security" {
		return errs
	}
	s := c.classify(typ)
	if !ft.own.empty() {
		errs = append(errs, applicability(&ft.own, s, "")...)
	}
	if ft.items != nil && !ft.items.empty() {
		switch s.kind {
		case kSlice, kArray, kMap:
			errs = append(errs, applicability(ft.items, c.elemShape(s), itemsPrefix)...)
		case kUnknown:
		default:
			errs = append(errs, fmt.Sprintf("the items_ tags (constraints of the elements) apply to a slice, an array or a map, not to %s", s.name))
		}
	}
	// The values of path, query, header, cookie and form parameters are text, and
	// pydantic's Literal[1] rejects "1": an enum tag on a number or a bool never
	// matches there (schema LiteralNeverMatchesString).
	switch source.key {
	case "path", "query", "header", "cookie", "form":
		if ft.own.hasEnum && neverMatchesText(s) {
			errs = append(errs, enumNeverMatches("enum", s))
		}
		if ft.items != nil && ft.items.hasEnum {
			switch s.kind {
			case kSlice, kArray:
				if es := c.elemShape(s); neverMatchesText(es) {
					errs = append(errs, enumNeverMatches("items_enum", es))
				}
			}
		}
	}
	ptrOrOpt := c.isPtrOrOpt(typ)
	if source.key == "path" {
		switch {
		case s.kind == kStruct:
			errs = append(errs, "path parameter cannot be a struct")
		case ptrOrOpt:
			errs = append(errs, "path parameter is always required: it cannot be a pointer or Opt")
		case ft.hasDefault:
			errs = append(errs, "path parameter is always required: it cannot have a default")
		}
	}
	switch source.key {
	case "path", "query", "header", "cookie", "form", "file", "body":
		if ft.required && !ptrOrOpt {
			errs = append(errs, "required has no effect on a non-pointer, non-Opt field (it is already required unless it has a default)")
		}
	}
	return errs
}

// neverMatchesText reports whether an enum on a value of shape s can never match a
// text value: the members are numbers or booleans.
func neverMatchesText(s shape) bool {
	switch s.kind {
	case kInt, kUint, kFloat, kBool:
		return true
	}
	return false
}

func enumNeverMatches(tag string, s shape) string {
	return fmt.Sprintf("the %s tag on %s never matches: the value of a path, query, header, cookie or form parameter is text, and pydantic's Literal[1] rejects \"1\" (literal_error); use a string type or a named type implementing Enum", tag, s.name)
}

// isPtrOrOpt reports whether t is a pointer or an Opt[T].
func (c *checker) isPtrOrOpt(t types.Type) bool {
	switch tt := types.Unalias(t).(type) {
	case *types.Pointer:
		return true
	case *types.Named:
		_, ok := c.optElem(tt)
		return ok
	}
	return false
}

// The range of protobuf field numbers, and the numbers the protobuf
// implementation reserves.
const (
	pbMin         = 1
	pbMax         = 1<<29 - 1
	pbReservedMin = 19000
	pbReservedMax = 19999
)

// pbTagError checks the value of a pb tag: the field number, optionally followed
// by options, or "-" for a field that is not part of the message. The options are
// not checked (they are not specified yet).
func pbTagError(v string) (msg string, hasNumber bool, n uint64) {
	num, _, _ := strings.Cut(v, ",")
	num = strings.TrimSpace(num)
	if num == "-" {
		return "", false, 0
	}
	n, err := strconv.ParseUint(num, 10, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return fmt.Sprintf("field number %s is out of range (%d to %d)", num, pbMin, pbMax), false, 0
		}
		return fmt.Sprintf("%q is not a field number (an integer from %d to %d, or \"-\")", v, pbMin, pbMax), false, 0
	}
	switch {
	case n < pbMin || n > pbMax:
		return fmt.Sprintf("field number %d is out of range (%d to %d)", n, pbMin, pbMax), false, 0
	case n >= pbReservedMin && n <= pbReservedMax:
		return fmt.Sprintf("field number %d is reserved (%d to %d)", n, pbReservedMin, pbReservedMax), false, 0
	}
	return "", true, n
}

// pbCandidate reports whether the field would be a field of a gRPC message: an
// exported, named field that is not left out (`json:"-"`, `pb:"-"`) and is not
// something that is injected or resolved (depends, security, metadata tags, the
// framework's Request, WebSocket, ...).
func (c *checker) pbCandidate(field *ast.Field, name string, pairs []tagPair, typ types.Type) bool {
	if len(field.Names) == 0 || !ast.IsExported(name) {
		return false
	}
	if v, ok := lookup(pairs, "json"); ok && v == "-" {
		return false
	}
	if _, ok := lookup(pairs, "pb"); ok {
		return false // numbered (or left out, or reported as malformed)
	}
	for _, k := range []string{"depends", "security", "metadata"} {
		if _, ok := lookup(pairs, k); ok {
			return false
		}
	}
	if typ != nil && c.isInjected(typ) {
		return false
	}
	return true
}

// isInjected reports whether t is one of the framework's injection types (Request,
// WebSocket, Response, BackgroundTasks, ...): a type of the framework other than
// Opt and UnionN.
func (c *checker) isInjected(t types.Type) bool {
	for {
		p, ok := types.Unalias(t).(*types.Pointer)
		if !ok {
			break
		}
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || !c.inFramework(n.Obj().Pkg()) {
		return false
	}
	name := n.Obj().Name()
	return name != "Opt" && !strings.HasPrefix(name, "Union")
}

// checkPartialPB reports, in a struct where some fields carry a pb number, the
// fields that do not.
func (c *checker) checkPartialPB(fields []pbField, typeName string) {
	numbered := false
	for _, f := range fields {
		numbered = numbered || f.hasPB
	}
	if !numbered {
		return
	}
	if typeName == "" {
		typeName = "the struct"
	}
	for _, f := range fields {
		if !f.candidate || f.hasPB {
			continue
		}
		c.reportMissingPB(f.field, f.name, fmt.Sprintf(", but other fields of %s do: gRPC code-first needs an explicit field number %s", typeName, pbHint))
	}
}

// pbHint is the tail of the missing-pb messages.
const pbHint = "(`pb:\"N\"`; `pb:\"-\"` leaves the field out)"

// reportMissingPB reports a field without a pb number; why continues the message.
func (c *checker) reportMissingPB(field *ast.Field, name, why string) {
	if c.reported[field] {
		return
	}
	c.reported[field] = true
	pos := field.Pos()
	if field.Tag != nil {
		pos = field.Tag.Pos()
	}
	c.reportf(pos, "field %s has no pb tag%s", name, why)
}
