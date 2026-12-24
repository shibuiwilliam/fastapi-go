package model

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

const defaultDeprecationReason = "No longer supported"

// finish prints the SDL and has gqlparser load and validate it.
func (st *state) finish() (*Schema, error) {
	s := &Schema{Description: st.cfg.Description, Defs: st.order, byName: map[string]*Def{}}
	for _, d := range st.order {
		s.byName[d.Name] = d
	}
	s.SDL = printSchema(s)
	loaded, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: s.SDL})
	if err != nil {
		return nil, loadError(s, err)
	}
	s.Loaded = loaded
	return s, nil
}

// loadError turns a gqlparser error into a Build error that names the type (and
// the Go type) the SDL line belongs to.
func loadError(s *Schema, err error) error {
	var ge *gqlerror.Error
	if !errors.As(err, &ge) {
		return fmt.Errorf("graphql: invalid schema: %w", err)
	}
	msg := ge.Message
	if len(ge.Locations) > 0 {
		line := ge.Locations[0].Line
		idx := sort.Search(len(s.Defs), func(i int) bool { return s.Defs[i].line > line }) - 1
		if idx >= 0 {
			d := s.Defs[idx]
			where := fmt.Sprintf("in %s %s", d.Kind, d.Name)
			if d.GoType != nil {
				where += fmt.Sprintf(", Go type %v", goName(d.GoType))
			}
			return fmt.Errorf("graphql: invalid schema: %s (%s, line %d of the generated SDL)", msg, where, line)
		}
	}
	return fmt.Errorf("graphql: invalid schema: %s", msg)
}

// printSchema prints the schema like graphql-js printSchema (§8.3.9): no schema
// block when the roots have the standard names and there is no description,
// built-in scalars omitted, types in the order of s.Defs, blank line between
// types, one trailing newline.
func printSchema(s *Schema) string {
	var blocks []string
	if s.Description != "" {
		var roots []string
		for _, n := range []string{"Query", "Mutation", "Subscription"} {
			if s.byName[n] != nil {
				roots = append(roots, "  "+strings.ToLower(n)+": "+n)
			}
		}
		blocks = append(blocks, printDescription(s.Description, "", true)+"schema {\n"+strings.Join(roots, "\n")+"\n}")
	}
	line := 1
	for _, b := range blocks {
		line += strings.Count(b, "\n") + 2
	}
	for _, d := range s.Defs {
		if d.Builtin {
			continue
		}
		d.line = line
		b := printDef(d)
		blocks = append(blocks, b)
		line += strings.Count(b, "\n") + 2
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func printDef(d *Def) string {
	var b strings.Builder
	b.WriteString(printDescription(d.Description, "", true))
	switch d.Kind {
	case KindScalar:
		b.WriteString("scalar " + d.Name)
		if d.SpecifiedBy != "" {
			b.WriteString(" @specifiedBy(url: " + printString(d.SpecifiedBy) + ")")
		}
	case KindObject, KindInterface:
		b.WriteString(d.Kind.String() + " " + d.Name)
		if len(d.Interfaces) > 0 {
			b.WriteString(" implements " + strings.Join(d.Interfaces, " & "))
		}
		items := make([]string, len(d.Fields))
		for i, f := range d.Fields {
			items[i] = printDescription(f.Description, "  ", i == 0) + "  " + f.Name + printArgs(f.Args, "  ") + ": " + f.Type.String() + printDeprecated(f.Deprecated)
		}
		b.WriteString(printBlock(items))
	case KindUnion:
		b.WriteString("union " + d.Name)
		if len(d.Members) > 0 {
			b.WriteString(" = " + strings.Join(d.Members, " | "))
		}
	case KindEnum:
		items := make([]string, len(d.EnumValues))
		for i, v := range d.EnumValues {
			items[i] = "  " + v.Name
		}
		b.WriteString("enum " + d.Name + printBlock(items))
	case KindInputObject:
		items := make([]string, len(d.InputFields))
		for i, f := range d.InputFields {
			items[i] = printDescription(f.Description, "  ", i == 0) + "  " + printInputValue(f.Name, f.Type, f.Default, f.HasDefault, f.Deprecated)
		}
		b.WriteString("input " + d.Name + printBlock(items))
	}
	return b.String()
}

func printBlock(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return " {\n" + strings.Join(items, "\n") + "\n}"
}

func printArgs(args []*Arg, indent string) string {
	if len(args) == 0 {
		return ""
	}
	described := false
	for _, a := range args {
		if a.Description != "" {
			described = true
		}
	}
	if !described {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = printInputValue(a.Name, a.Type, a.Default, a.HasDefault, a.Deprecated)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = printDescription(a.Description, "  "+indent, i == 0) + "  " + indent + printInputValue(a.Name, a.Type, a.Default, a.HasDefault, a.Deprecated)
	}
	return "(\n" + strings.Join(parts, "\n") + "\n" + indent + ")"
}

func printInputValue(name string, t *TypeRef, def string, hasDef bool, dep *string) string {
	s := name + ": " + t.String()
	if hasDef {
		s += " = " + def
	}
	return s + printDeprecated(dep)
}

func printDeprecated(reason *string) string {
	if reason == nil {
		return ""
	}
	if *reason == "" || *reason == defaultDeprecationReason {
		return " @deprecated"
	}
	return " @deprecated(reason: " + printString(*reason) + ")"
}
