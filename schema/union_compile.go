package schema

import (
	"errors"
	"math"
	"reflect"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// This file compiles the union types (docs/design/union.md §4): the KindUnion
// node, the definition errors of §4.3 and the application of the discriminator
// and union_mode tags. The decoder, serializer and JSON Schema generator for
// KindUnion are later tasks (P1-19, P1-20, P1-21).

// compileUnion fills n, the node of the union type t (schema.Union2 ... Union8).
// The members are the type arguments, compiled to canonical nodes. A union has no
// name of its own, so n.Name stays zero: it is described in place and never
// becomes a JSON Schema component.
func (c *compiler) compileUnion(n *Type, t reflect.Type, s site) *Type {
	n.Name = TypeName{}
	n.Kind = KindUnion
	c.setHooks(n, t)
	members := reflect.Zero(t).Interface().(unionValue).unionMembers()
	if !c.checkUnionMembers(s, t, members) {
		return c.fail(t)
	}
	ok := true
	for _, mt := range members {
		if m := c.compile(mt, s); m != nil {
			n.Members = append(n.Members, m)
		} else {
			ok = false
		}
	}
	if !ok {
		return c.fail(t)
	}
	// The members' fields are complete (constraint tags applied) only after the
	// whole compilation, so whether they mark a discriminator is looked at then.
	// Mistakes in the marks are not errors here: they are reported where the union
	// is used without a discriminator tag (checkUnionUses), because a tag on the
	// field overrides the marks.
	c.hasUnion = true
	c.late = append(c.late, func() { n.Discriminator, _ = unionMarks(n) })
	return n
}

// checkUnionMembers reports the definition errors that need only the member types
// (docs/design/union.md §4.3, checks 1 to 4 and the member limit). It returns
// false when it found one. ut is the union type.
func (c *compiler) checkUnionMembers(s site, ut reflect.Type, members []reflect.Type) bool {
	ok := true
	bad := func(format string, args ...any) {
		ok = false
		c.errorf(s, "union %v: "+format, append([]any{ut}, args...)...)
	}
	if len(members) > maxUnionMembers {
		bad("a union has at most %d members, got %d", maxUnionMembers, len(members))
	}
	seen := make(map[reflect.Type]bool, len(members))
	for i, m := range members {
		switch {
		case m.Kind() == reflect.Pointer || reflectx.DefaultIsOpt(m):
			bad("member %d (%v) is nullable: a union member cannot be a pointer or Opt; make the union itself nullable (*schema.UnionN or Opt[schema.UnionN])", i+1, m)
		case m == typeRawJSON || (m.Kind() == reflect.Interface && m.NumMethod() == 0):
			bad("member %d (%v) is any: it would match every input; use a concrete type", i+1, m)
		case isUnionType(m):
			bad("member %d (%v) is itself a union: flatten the members into one schema.UnionN (at most %d)", i+1, m, maxUnionMembers)
		}
		if seen[m] {
			bad("member %d (%v) appears more than once", i+1, m)
		}
		seen[m] = true
	}
	return ok
}

// unionMarks evaluates the discriminator marks of the members of the canonical
// union node n (docs/design/union.md §3.3, rule 3): nil and no errors when no
// member marks anything (a smart union); the Discriminator when every member is a
// struct that marks the same field name and the tag values are valid; otherwise
// nil and the errors. A partial marking is an error rather than a silent smart
// union. The errors are not recorded anywhere: a use of the union with a
// discriminator tag ignores the marks (rules 1 and 2), so only a use without one
// reports them (checkUnionUses).
func unionMarks(n *Type) (*Discriminator, []error) {
	sub := &compiler{}
	d := sub.marksOf(site{typ: n.GoType}, n)
	return d, sub.errs
}

func (c *compiler) marksOf(s site, n *Type) *Discriminator {
	names := make([]string, len(n.Members))
	marked := 0
	for i, m := range n.Members {
		if m.Kind != KindStruct {
			continue
		}
		for _, f := range m.Fields {
			if f.DiscriminatorMark {
				names[i] = f.Name
				marked++
				break
			}
		}
	}
	if marked == 0 {
		return nil
	}
	for i, m := range n.Members {
		switch {
		case m.Kind != KindStruct:
			c.errorf(s, `union %v: member %v is not a struct but %d member(s) mark a discriminator (discriminator:""); mark every member or none, or add discriminator:"-" to the field to match without a discriminator`, n.GoType, m.GoType, marked)
			return nil
		case names[i] == "":
			c.errorf(s, `union %v: member %v has no discriminator mark but %d member(s) do; mark every member or none, or add discriminator:"-" to the field to match without a discriminator`, n.GoType, m.GoType, marked)
			return nil
		case names[i] != names[0]:
			c.errorf(s, `union %v: the discriminator marks name different fields (%q on %v, %q on %v)`, n.GoType, names[0], n.Members[0].GoType, names[i], m.GoType)
			return nil
		}
	}
	if d, ok := c.buildDiscriminator(s, n, names[0]); ok {
		return d
	}
	return nil
}

// checkUnionUses reports the mistakes in the discriminator marks of every union
// that a value of type t uses without a discriminator tag: t itself behind
// pointers and Opt, and the elements of slices, arrays and maps (where no tag can
// be written). tagged says that the field carries `discriminator:"name"` or
// `discriminator:"-"`, which applies to the union directly behind the pointers
// and Opt and replaces its marks. Unions inside structs are checked where those
// structs are compiled.
func (c *compiler) checkUnionUses(s site, t *Type, tagged bool, depth int) {
	if t == nil || depth > maxWrapperDepth {
		return
	}
	switch t.Kind {
	case KindPtr, KindOpt:
		c.checkUnionUses(s, t.Elem, tagged, depth+1)
	case KindSlice, KindArray, KindMap:
		c.checkUnionUses(s, t.Elem, false, depth+1)
	case KindUnion:
		if tagged {
			return
		}
		canon := t
		for canon.Base != nil {
			canon = canon.Base
		}
		_, errs := unionMarks(canon)
		for _, e := range errs {
			var ce *CompileError
			if errors.As(e, &ce) {
				e = ce.Err
			}
			c.errs = append(c.errs, &CompileError{GoType: s.typ, Field: s.field, Err: e})
		}
	}
}

// marksBad returns the nodes of the run that a use without a discriminator tag
// would reject: the unions with invalid marks and the pointers, Opt, slices,
// arrays and maps that lead to one. They are not cached, so that every Compile of
// such a type sees the error (a tagged field compiles them with the root check
// off, see compileWith).
func (c *compiler) marksBad() map[*Type]bool {
	if !c.hasUnion {
		return nil
	}
	bad := map[*Type]bool{}
	for _, n := range c.local {
		if n.Kind == KindUnion {
			if _, errs := unionMarks(n); len(errs) > 0 {
				bad[n] = true
			}
		}
	}
	for changed := len(bad) > 0; changed; {
		changed = false
		for _, n := range c.local {
			switch n.Kind {
			case KindPtr, KindOpt, KindSlice, KindArray, KindMap:
				if !bad[n] && bad[n.Elem] {
					bad[n], changed = true, true
				}
			}
		}
	}
	return bad
}

// buildDiscriminator maps the Literal values of the field name of every member of
// the union node u to the member that has it (pydantic: _ApplyInferredDiscriminator).
// The checks are pydantic's: a member must be a struct whose field has a Literal
// type, and no value may belong to two members. It returns false after recording
// the errors.
func (c *compiler) buildDiscriminator(s site, u *Type, name string) (*Discriminator, bool) {
	d := &Discriminator{Name: name}
	ok := true
	seen := map[any]bool{}
	for i, m := range u.Members {
		if m.Kind != KindStruct {
			c.errorf(s, "union %v: %v is not a valid discriminated union variant: a member must be a struct", u.GoType, m.GoType)
			ok = false
			continue
		}
		f := m.FieldByName(name)
		if f == nil || !literalTag(f.Type) {
			c.errorf(s, "union %v: %v needs field '%s' to be of type Literal (a string or integer field with an enum tag)", u.GoType, m.GoType, name)
			ok = false
			continue
		}
		for _, lit := range f.Type.Literal {
			v := tagValue(lit)
			if seen[v] {
				c.errorf(s, "union %v: Value %s for discriminator '%s' mapped to multiple choices", u.GoType, pyRepr(v), name)
				ok = false
				continue
			}
			seen[v] = true
			d.Choices = append(d.Choices, DiscriminatorChoice{Value: v, Member: i})
		}
	}
	return d, ok
}

// literalTag reports whether t can tag a member: a string or integer type with an
// enum tag (a Literal).
func literalTag(t *Type) bool {
	switch t.Kind {
	case KindString, KindInt, KindUint:
		return len(t.Literal) > 0
	}
	return false
}

// tagValue converts a Literal value of a string or integer type to the form kept
// in DiscriminatorChoice.Value: a string or an int64.
func tagValue(lit any) any {
	if v, ok := lit.(uint64); ok {
		return int64(v) // checked against the int64 range by checkMark
	}
	return lit
}

// checkMark validates the `discriminator:""` mark on the field pf of the struct
// t: it must be a string or integer field with an enum tag, whose values fit an
// int64 (docs/design/union.md §4.3, a struct is checked even when no union uses
// it).
func (c *compiler) checkMark(s site, pf *reflectx.Field) bool {
	if pf.Tags.Union.Mode != "" {
		c.errorf(s, `tag "union_mode" cannot be combined with the discriminator mark (discriminator:"")`)
		return false
	}
	switch pf.Type.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		for _, m := range pf.Tags.Constraints.Enum {
			if v, err := strconv.ParseUint(m, 10, 64); err == nil && v > math.MaxInt64 {
				c.errorf(s, `the discriminator mark: enum member %s does not fit an int64`, m)
				return false
			}
		}
	default:
		c.errorf(s, `the discriminator mark (discriminator:"") must be on a string or integer field, not %v`, pf.Type)
		return false
	}
	if pf.Tags.Constraints.Enum == nil {
		c.errorf(s, `the discriminator mark (discriminator:"") needs an enum tag: the tag values of the member (enum:"cat")`)
		return false
	}
	return true
}

// applyUnionTags returns the node for a field whose type is t and that carries
// the discriminator or union_mode tags ut: a copy of the canonical union node
// (found behind pointers and Opt, which are copied around it) with the field's
// matching mode, or nil after recording an error. The canonical nodes are never
// modified. It must run when the nodes it reads are complete: for a struct field,
// after the whole compilation (compiler.late).
func (c *compiler) applyUnionTags(s site, t *Type, ut *reflectx.UnionTag, depth int) *Type {
	if depth > maxWrapperDepth {
		c.errorf(s, "type %v is a pointer chain too deep to apply the union tags to", t.GoType)
		return nil
	}
	switch t.Kind {
	case KindPtr, KindOpt:
		inner := c.applyUnionTags(s, t.Elem, ut, depth+1)
		if inner == nil {
			return nil
		}
		if inner == t.Elem {
			return t
		}
		d := t.derive()
		d.Elem = inner
		return d
	case KindUnion:
		return c.unionUse(s, t, ut)
	}
	tag := "union_mode"
	if ut.Discriminator != nil {
		tag = "discriminator"
	}
	c.errorf(s, "tag %q does not apply to %v (%v): it is not a union; for a list or map of unions mark the tag field of the members instead (discriminator:\"\")", tag, t.GoType, t.Kind)
	return nil
}

// unionUse applies the tags to the union node t (docs/design/union.md §3.3).
func (c *compiler) unionUse(s site, t *Type, ut *reflectx.UnionTag) *Type {
	mode := UnionSmart
	if ut.Mode == reflectx.UnionModeLeftToRight {
		mode = UnionLeftToRight
	}
	disc := ut.Discriminator
	switch {
	case disc != nil && *disc == "":
		// Defensive: a field's mark is handled by compileStruct and CompileField before
		// the tags get here, so only a direct caller of applyUnionTags can reach this.
		c.errorf(s, `the discriminator mark (discriminator:"") belongs to the tag field of a union member, not to a union field; name the field to match on (discriminator:"pet_type")`)
		return nil
	case disc != nil && *disc != "-":
		if ut.Mode != "" {
			c.errorf(s, "tags discriminator and union_mode cannot be combined: a tagged union has no matching mode")
			return nil
		}
		d := t.derive()
		dd, ok := c.buildDiscriminator(s, t, *disc)
		if !ok {
			return nil
		}
		d.Discriminator, d.UnionMode = dd, UnionSmart
		return d
	case disc != nil: // "-": ignore the members' marks
		if t.Discriminator == nil && t.UnionMode == mode {
			return t
		}
		d := t.derive()
		d.Discriminator, d.UnionMode = nil, mode
		return d
	}
	// only union_mode
	if t.Discriminator != nil {
		c.errorf(s, `tag "union_mode" cannot be applied to %v: its members mark a discriminator, so it is a tagged union; add discriminator:"-" to match in the given mode instead`, t.GoType)
		return nil
	}
	if t.UnionMode == mode {
		return t
	}
	d := t.derive()
	d.UnionMode = mode
	return d
}

// unionTagsOf returns the tags of a field, or nil when it has neither of them.
func unionTagsOf(ut *reflectx.UnionTag) *reflectx.UnionTag {
	if ut.Discriminator == nil && ut.Mode == "" {
		return nil
	}
	return ut
}
