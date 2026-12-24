package model

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

const (
	dateTimeSpec = "https://scalars.graphql.org/andimarek/date-time"
	jsonSpec     = "https://ecma-international.org/wp-content/uploads/ECMA-404_2nd_edition_december_2017.pdf"
)

var (
	schemaPkg       = reflect.TypeFor[schema.Date]().PkgPath()
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
	textMarshaler   = reflect.TypeFor[encoding.TextMarshaler]()
	enumType        = reflect.TypeFor[schema.Enum]()
	builtinScalars  = [...]string{"Int", "Float", "String", "Boolean", "ID"}
	scalarSpecs     = map[string]string{"DateTime": dateTimeSpec, "JSON": jsonSpec}
)

// state is one Build.
type state struct {
	b      *Builder
	cfg    Config
	order  []*Def
	byName map[string]*Def
	errs   []error
	seen   map[string]bool

	objects      map[reflect.Type]*Def
	inputs       map[reflect.Type]*Def
	enums        map[reflect.Type]*Def
	texts        map[reflect.Type]*Def
	autoUnions   map[autoUnionKey]*Def
	abstract     map[reflect.Type]*typeReg
	abstractDefs map[reflect.Type]*Def
	ifacesOf     map[reflect.Type][]*typeReg
}

// hint carries what a struct field's graphql tag says about its type.
type hint struct{ union string }

// Build maps every registration to GraphQL types, prints the SDL and loads it
// with gqlparser. All definition errors found are returned together.
func (b *Builder) Build() (*Schema, error) {
	st := &state{
		b: b, cfg: b.cfg, byName: map[string]*Def{}, seen: map[string]bool{},
		objects: map[reflect.Type]*Def{}, inputs: map[reflect.Type]*Def{}, enums: map[reflect.Type]*Def{},
		texts: map[reflect.Type]*Def{}, autoUnions: map[autoUnionKey]*Def{},
		abstract: map[reflect.Type]*typeReg{}, abstractDefs: map[reflect.Type]*Def{},
		ifacesOf: map[reflect.Type][]*typeReg{},
	}
	for _, n := range builtinScalars {
		st.byName[n] = &Def{Kind: KindScalar, Name: n, Builtin: true}
	}
	st.prepare()
	if len(st.errs) == 0 {
		st.buildRoots()
		st.buildRegistered()
		if len(st.errs) == 0 {
			st.checkEmpty()
		}
	}
	if len(st.errs) > 0 {
		return nil, errors.Join(st.errs...)
	}
	return st.finish()
}

func (st *state) errorf(format string, args ...any) {
	msg := "graphql: " + fmt.Sprintf(format, args...)
	if st.seen[msg] {
		return
	}
	st.seen[msg] = true
	st.errs = append(st.errs, errors.New(msg))
}

// prepare checks the registrations of unions and interfaces and indexes them.
func (st *state) prepare() {
	for _, r := range st.b.regs {
		if r.kind != regUnion && r.kind != regInterface {
			continue
		}
		what := "graphql.Union"
		if r.kind == regInterface {
			what = "graphql.Interface"
		}
		if r.t.Kind() != reflect.Interface {
			st.errorf("%v is registered with %s but it must be a Go interface", goName(r.t), what)
			continue
		}
		if prev := st.abstract[r.t]; prev != nil && prev.kind != r.kind {
			st.errorf("%v is registered as both a union and an interface", goName(r.t))
			continue
		}
		st.abstract[r.t] = r
		if r.kind == regInterface && (r.fields == nil || r.fields.Kind() != reflect.Struct) {
			st.errorf("the fields type %v of interface %v must be a struct", goName(r.fields), goName(r.t))
			continue
		}
		for _, m := range r.members {
			if m.Kind() != reflect.Struct || m.Name() == "" {
				st.errorf("member %v of %v must be a named struct (graphql.Member takes the struct type, not a pointer)", goName(m), goName(r.t))
				continue
			}
			if r.t.NumMethod() > 0 && !m.Implements(r.t) && !reflect.PointerTo(m).Implements(r.t) {
				st.errorf("member %v does not implement %v", goName(m), goName(r.t))
				continue
			}
			if r.kind == regInterface {
				st.ifacesOf[m] = append(st.ifacesOf[m], r)
			}
		}
	}
}

func (st *state) newDef(kind DefKind, name string, t reflect.Type) *Def {
	if prev := st.byName[name]; prev != nil {
		switch {
		case prev.Builtin:
			st.errorf("%q is a built-in GraphQL type name and cannot name %v", name, goName(t))
		case prev.GoType == nil:
			st.errorf("the type name %q is used by %v and by a built-in type of the schema (%s); give %v another name with graphql.TypeName", name, goName(t), prev.Kind, goName(t))
		default:
			st.errorf("the type name %q is used by both %v and %v; give one of them another name with graphql.TypeName", name, goName(prev.GoType), goName(t))
		}
		return nil
	}
	d := &Def{Kind: kind, Name: name, GoType: t}
	st.byName[name] = d
	st.order = append(st.order, d)
	return d
}

// nameFor returns the GraphQL name of the Go type t as the given kind of type.
func (st *state) nameFor(kind regKind, t reflect.Type) (string, bool) {
	if r := st.b.regIndex[regKey{kind, t}]; r != nil && r.meta.Name != "" {
		return st.checkName(r.meta.Name, t)
	}
	n := defName(t, st.cfg.IDType)
	if n == "" {
		st.errorf("%v has no name to derive a GraphQL name from; use a named type, or register it with graphql.TypeName", goName(t))
		return "", false
	}
	if kind == regInput {
		n += "Input"
	}
	return st.checkName(n, t)
}

func (st *state) checkName(n string, t reflect.Type) (string, bool) {
	if !ValidName(n) {
		st.errorf("invalid GraphQL type name %q (for %v); give it a valid one with graphql.TypeName", n, goName(t))
		return "", false
	}
	return n, true
}

func (st *state) regDescription(kind regKind, t reflect.Type) string {
	if r := st.b.regIndex[regKey{kind, t}]; r != nil {
		return r.meta.Description
	}
	return ""
}

// buildRoots creates Query, Mutation and Subscription and everything their
// fields reach, in that order.
func (st *state) buildRoots() {
	if len(st.b.roots[OpQuery]) == 0 {
		st.errorf("the schema has no Query fields; register at least one with graphql.Query")
	}
	for op := OpQuery; op <= OpSubscription; op++ {
		fields := st.b.roots[op]
		if len(fields) == 0 {
			continue
		}
		def := st.newDef(KindObject, op.RootName(), nil)
		if def == nil {
			continue
		}
		for _, f := range fields {
			st.addField(def, f, false)
		}
	}
}

// buildRegistered visits the explicit registrations that nothing reached, in
// registration order, then the members of unions and interfaces.
func (st *state) buildRegistered() {
	for _, r := range st.b.regs {
		switch r.kind {
		case regObject:
			st.object(r.t)
		case regInput:
			st.inputObject(r.t)
		case regEnum:
			if isEnum(r.t) {
				st.enum(r.t)
			} else {
				st.errorf("%v is registered with graphql.Enum but does not implement schema.Enum", goName(r.t))
			}
		case regScalar:
			st.textScalar(r.t, false)
		case regUnion, regInterface:
			if r.t.Kind() != reflect.Interface {
				continue
			}
			st.abstractDef(r)
			for _, m := range r.members {
				if m.Kind() == reflect.Struct && m.Name() != "" {
					st.object(m)
				}
			}
		}
	}
}

func (st *state) checkEmpty() {
	for _, d := range st.order {
		switch d.Kind {
		case KindObject, KindInterface:
			if len(d.Fields) == 0 {
				st.errorf("type %s (%v) has no fields", d.Name, goName(d.GoType))
			}
		case KindInputObject:
			if len(d.InputFields) == 0 {
				st.errorf("input type %s (%v) has no fields", d.Name, goName(d.GoType))
			}
		case KindUnion:
			if len(d.Members) == 0 {
				st.errorf("union %s (%v) has no members", d.Name, goName(d.GoType))
			}
		}
	}
}

// addField adds a root field or a resolver field to def.
func (st *state) addField(def *Def, r *rootReg, resolver bool) {
	loc := def.Name + "." + r.name
	if def.Field(r.name) != nil {
		st.errorf("%s: duplicate field %q (a resolver and a struct field of the same name? hide the struct field with `graphql:\"-\"`)", def.Name, r.name)
		return
	}
	ref := st.out(r.out, loc, hint{})
	args := st.args(r.args, loc)
	if ref == nil {
		return
	}
	def.Fields = append(def.Fields, &Field{
		Name: r.name, Description: r.meta.Description, Type: ref, Args: args, Deprecated: r.meta.Deprecated,
		Resolver: resolver, Cost: r.meta.Cost, ListSizeArg: r.meta.ListSizeArg, Impl: r.meta.Impl,
	})
}

func (st *state) args(specs []ArgSpec, loc string) []*Arg {
	var out []*Arg
	seen := map[string]bool{}
	for _, s := range specs {
		aloc := loc + "(" + s.Name + ")"
		if !ValidName(s.Name) {
			st.errorf("%s: invalid argument name %q", loc, s.Name)
			continue
		}
		if seen[s.Name] {
			st.errorf("%s: duplicate argument %q", loc, s.Name)
			continue
		}
		seen[s.Name] = true
		hasDefault := s.Default != nil
		ref := st.in(s.Type, aloc, hasDefault)
		if ref == nil {
			continue
		}
		a := &Arg{Name: s.Name, Description: s.Description, Type: ref, Deprecated: s.Deprecated, GoType: s.Type, Required: s.Required}
		if hasDefault {
			lit, ok := st.literal(s.Type, *s.Default, aloc)
			if !ok {
				continue
			}
			a.Default, a.HasDefault = lit, true
		}
		if s.Deprecated != nil && ref.NonNull && !hasDefault {
			st.errorf("%s: a required argument cannot be deprecated (give it a default or make it optional)", aloc)
			continue
		}
		out = append(out, a)
	}
	return out
}

// graphql struct tag: `graphql:"name,deprecated=reason,union=Name"`, or "-".
type gqlTag struct {
	skip       bool
	name       string
	deprecated *string
	union      string
}

func parseGQLTag(tag string) (gqlTag, error) {
	var t gqlTag
	if tag == "" {
		return t, nil
	}
	if tag == "-" {
		t.skip = true
		return t, nil
	}
	name, rest, _ := strings.Cut(tag, ",")
	t.name = name
	for rest != "" {
		if reason, ok := strings.CutPrefix(rest, "deprecated="); ok {
			t.deprecated = &reason // the rest of the tag: a reason may contain commas
			break
		}
		var opt string
		opt, rest, _ = strings.Cut(rest, ",")
		switch {
		case strings.HasPrefix(opt, "union="):
			t.union = strings.TrimPrefix(opt, "union=")
		case opt == "deprecated":
			s := ""
			t.deprecated = &s
		case opt == "":
		default:
			return t, fmt.Errorf("unknown option %q in the graphql tag (use name, deprecated=reason or union=Name; \"-\" hides the field)", opt)
		}
	}
	return t, nil
}

func (st *state) fieldName(alias string, t gqlTag) string {
	switch {
	case t.name != "":
		return t.name
	case st.cfg.AutoCamelCase:
		return ToCamel(alias)
	}
	return alias
}

// structFields adds the fields of the struct t to the object or interface def:
// the exported members in declaration order, then the resolver fields registered
// for t and its embedded structs, in registration order.
func (st *state) structFields(def *Def, t reflect.Type) {
	plan, err := reflectx.ModelOf(t, reflectx.SourceBody, reflectx.Options{})
	if err != nil {
		st.errorf("%v: %v", goName(t), err)
		return
	}
	if plan.Config.Description != nil {
		def.Description = *plan.Config.Description
	}
	for i := range plan.Fields {
		f := &plan.Fields[i]
		sf := t.FieldByIndex(f.Index)
		tag, err := parseGQLTag(sf.Tag.Get("graphql"))
		loc := def.Name + "." + f.GoName
		if err != nil {
			st.errorf("%s: %v", loc, err)
			continue
		}
		if tag.skip {
			continue
		}
		name := st.fieldName(f.Alias, tag)
		if !ValidName(name) {
			st.errorf("%s: invalid GraphQL field name %q (set a valid one with a graphql tag)", loc, name)
			continue
		}
		if def.Field(name) != nil {
			st.errorf("%s: duplicate field %q (two members map to the same GraphQL name; rename one with a graphql tag)", def.Name, name)
			continue
		}
		ref := st.out(f.Type, loc, hint{union: tag.union})
		if ref == nil {
			continue
		}
		fld := &Field{Name: name, Type: ref, Index: f.Index}
		if f.Tags.Meta.Description != nil {
			fld.Description = *f.Tags.Meta.Description
		}
		if f.Tags.Meta.Deprecated {
			fld.Deprecated = new(string)
		}
		if tag.deprecated != nil {
			fld.Deprecated = tag.deprecated
		}
		def.Fields = append(def.Fields, fld)
	}
	srcs := embeddedStructs(t)
	for _, r := range st.b.resolvers {
		if srcs[r.src] {
			st.addField(def, &r.rootReg, true)
		}
	}
}

// embeddedStructs returns t and the structs embedded in it without a json name
// (the ones whose fields are promoted), at any depth.
func embeddedStructs(t reflect.Type) map[reflect.Type]bool {
	out := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		if out[t] {
			return
		}
		out[t] = true
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if !sf.Anonymous {
				continue
			}
			if tag, ok := sf.Tag.Lookup("json"); ok && strings.Split(tag, ",")[0] != "" {
				continue
			}
			ft := sf.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				walk(ft)
			}
		}
	}
	walk(t)
	return out
}

// object returns the object type of the Go struct t, creating it (and, depth
// first, everything it reaches) on first use.
func (st *state) object(t reflect.Type) *Def {
	if d := st.objects[t]; d != nil {
		return d
	}
	if t.Kind() != reflect.Struct || t.Name() == "" {
		st.errorf("%v cannot be an object type: it must be a named struct", goName(t))
		return nil
	}
	name, ok := st.nameFor(regObject, t)
	if !ok {
		return nil
	}
	def := st.newDef(KindObject, name, t)
	if def == nil {
		return nil
	}
	st.objects[t] = def
	for _, a := range st.ifacesOf[t] {
		if idef := st.abstractDef(a); idef != nil {
			def.Interfaces = append(def.Interfaces, idef.Name)
		}
	}
	st.structFields(def, t)
	if d := st.regDescription(regObject, t); d != "" {
		def.Description = d
	}
	return def
}

// abstractDef returns the union or interface of a registration.
func (st *state) abstractDef(r *typeReg) *Def {
	if d := st.abstractDefs[r.t]; d != nil {
		return d
	}
	name := r.meta.Name
	if name == "" {
		name = defName(r.t, st.cfg.IDType)
	}
	name, ok := st.checkName(name, r.t)
	if !ok {
		return nil
	}
	kind := KindUnion
	if r.kind == regInterface {
		kind = KindInterface
	}
	def := st.newDef(kind, name, r.t)
	if def == nil {
		return nil
	}
	st.abstractDefs[r.t] = def
	def.Description = r.meta.Description
	if kind == KindUnion {
		for _, m := range r.members {
			if m.Kind() != reflect.Struct || m.Name() == "" {
				continue
			}
			if md := st.object(m); md != nil {
				def.Members = append(def.Members, md.Name)
			}
		}
		return def
	}
	st.structFields(def, r.fields)
	if r.meta.Description != "" {
		def.Description = r.meta.Description
	}
	return def
}

type autoUnionKey struct {
	t    reflect.Type
	name string // the union= override of the field, "" for the default name
}

// autoUnion maps schema.UnionN to a union named after its members.
func (st *state) autoUnion(t reflect.Type, h hint, loc string) *Def {
	key := autoUnionKey{t, h.union}
	if d := st.autoUnions[key]; d != nil {
		return d
	}
	ct, err := schema.Compile(t)
	if err != nil {
		st.errorf("%s: %v", loc, err)
		return nil
	}
	var members []reflect.Type
	var names []string
	for _, m := range ct.Members {
		mt := m.GoType
		if mt.Kind() != reflect.Struct || mt.Name() == "" {
			st.errorf("%s: %v has a member (%v) that is not a named struct; a GraphQL union can only hold objects (use JSON for a union with scalars)", loc, goName(t), goName(mt))
			return nil
		}
		n, ok := st.nameFor(regObject, mt)
		if !ok {
			return nil
		}
		members = append(members, mt)
		names = append(names, n)
	}
	name := h.union
	if name == "" {
		name = strings.Join(names, "")
	}
	if name, ok := st.checkName(name, t); ok {
		if prev := st.byName[name]; prev != nil && prev.Kind == KindUnion && slicesEqual(prev.Members, names) {
			st.autoUnions[key] = prev
			return prev
		}
		def := st.newDef(KindUnion, name, t)
		if def == nil {
			return nil
		}
		st.autoUnions[key] = def
		for _, m := range members {
			if md := st.object(m); md != nil {
				def.Members = append(def.Members, md.Name)
			}
		}
		return def
	}
	return nil
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// scalarDef returns the scalar with a predefined name, creating it on first use.
func (st *state) scalarDef(name string) *Def {
	if d := st.byName[name]; d != nil {
		if d.Kind == KindScalar && (d.Builtin || d.GoType == nil) {
			return d
		}
		st.errorf("the type name %q is used by %v but the schema also needs the built-in scalar %s; give that type another name with graphql.TypeName", name, goName(d.GoType), name)
		return nil
	}
	d := st.newDef(KindScalar, name, nil)
	if d != nil {
		d.SpecifiedBy = scalarSpecs[name]
	}
	return d
}

func (st *state) textScalar(t reflect.Type, output bool) *Def {
	if d := st.texts[t]; d != nil {
		return d
	}
	if !reflect.PointerTo(t).Implements(textUnmarshaler) {
		st.errorf("%v is registered with graphql.Scalar but its pointer does not implement encoding.TextUnmarshaler", goName(t))
		return nil
	}
	if output && !t.Implements(textMarshaler) && !reflect.PointerTo(t).Implements(textMarshaler) {
		st.errorf("%v is a custom scalar (it implements UnmarshalText) but has no MarshalText, so it cannot be returned", goName(t))
		return nil
	}
	name, ok := st.nameFor(regScalar, t)
	if !ok {
		return nil
	}
	d := st.newDef(KindScalar, name, t)
	if d == nil {
		return nil
	}
	d.Description = st.regDescription(regScalar, t)
	st.texts[t] = d
	return d
}

func isEnum(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return t.Implements(enumType) || reflect.PointerTo(t).Implements(enumType)
	}
	return false
}

func (st *state) enum(t reflect.Type) *Def {
	if d := st.enums[t]; d != nil {
		return d
	}
	ct, err := schema.Compile(t)
	if err != nil {
		st.errorf("%v", err)
		return nil
	}
	if ct.Kind != schema.KindEnum || ct.Enum == nil {
		st.errorf("%v is not an enum type", goName(t))
		return nil
	}
	name, ok := st.nameFor(regEnum, t)
	if !ok {
		return nil
	}
	var names []string
	if ng, ok := reflect.New(t).Interface().(interface{ GraphQLEnumNames() []string }); ok {
		names = ng.GraphQLEnumNames()
		if len(names) != len(ct.Enum.Values) {
			st.errorf("%v: GraphQLEnumNames returned %d names for %d values", goName(t), len(names), len(ct.Enum.Values))
			return nil
		}
	} else {
		if ct.Enum.Base != schema.KindString {
			st.errorf("%v: the enum values are not strings, so GraphQL names are needed: implement GraphQLEnumNames() []string (same order as EnumValues)", goName(t))
			return nil
		}
		for _, v := range ct.Enum.Values {
			names = append(names, v.Value.(string))
		}
	}
	vals := make([]*EnumValue, len(names))
	for i, n := range names {
		if !ValidName(n) || n == "true" || n == "false" || n == "null" {
			st.errorf("%v: %q is not usable as a GraphQL enum value name; implement GraphQLEnumNames() []string to name the values", goName(t), n)
			return nil
		}
		vals[i] = &EnumValue{Name: n, Value: ct.Enum.Values[i].Value}
	}
	def := st.newDef(KindEnum, name, t)
	if def == nil {
		return nil
	}
	def.Description = st.regDescription(regEnum, t)
	def.EnumValues = vals
	st.enums[t] = def
	return def
}

// inputObject returns the input object type of the Go struct t.
func (st *state) inputObject(t reflect.Type) *Def {
	if d := st.inputs[t]; d != nil {
		return d
	}
	if t.Kind() != reflect.Struct || t.Name() == "" {
		st.errorf("%v cannot be an input object type: it must be a named struct (an anonymous struct has no name)", goName(t))
		return nil
	}
	name, ok := st.nameFor(regInput, t)
	if !ok {
		return nil
	}
	def := st.newDef(KindInputObject, name, t)
	if def == nil {
		return nil
	}
	st.inputs[t] = def
	plan, err := reflectx.ModelOf(t, reflectx.SourceBody, reflectx.Options{})
	if err != nil {
		st.errorf("%v: %v", goName(t), err)
		return def
	}
	if plan.Config.Description != nil {
		def.Description = *plan.Config.Description
	}
	if d := st.regDescription(regInput, t); d != "" {
		def.Description = d
	}
	for i := range plan.Fields {
		f := &plan.Fields[i]
		sf := t.FieldByIndex(f.Index)
		tag, err := parseGQLTag(sf.Tag.Get("graphql"))
		loc := def.Name + "." + f.GoName
		if err != nil {
			st.errorf("%s: %v", loc, err)
			continue
		}
		if tag.skip {
			continue
		}
		fname := st.fieldName(f.Alias, tag)
		if !ValidName(fname) {
			st.errorf("%s: invalid GraphQL field name %q (set a valid one with a graphql tag)", loc, fname)
			continue
		}
		dup := false
		for _, o := range def.InputFields {
			if o.Name == fname {
				dup = true
			}
		}
		if dup {
			st.errorf("%s: duplicate field %q (two members map to the same GraphQL name; rename one with a graphql tag)", def.Name, fname)
			continue
		}
		hasDefault := f.Tags.Meta.Default != nil
		ref := st.in(f.Type, loc, hasDefault)
		if ref == nil {
			continue
		}
		fld := &InputField{Name: fname, Type: ref, Alias: f.Alias, Index: f.Index, GoType: f.Type, Required: f.Required}
		if f.Tags.Meta.Description != nil {
			fld.Description = *f.Tags.Meta.Description
		}
		if hasDefault {
			lit, ok := st.literal(f.Type, *f.Tags.Meta.Default, loc)
			if !ok {
				continue
			}
			fld.Default, fld.HasDefault = lit, true
		}
		if f.Tags.Meta.Deprecated {
			fld.Deprecated = new(string)
		}
		if tag.deprecated != nil {
			fld.Deprecated = tag.deprecated
		}
		if fld.Deprecated != nil && ref.NonNull && !hasDefault {
			st.errorf("%s: a required field cannot be deprecated (give it a default or make it optional)", loc)
			continue
		}
		def.InputFields = append(def.InputFields, fld)
	}
	return def
}

func isOpt(t reflect.Type) bool { return reflectx.DefaultIsOpt(t) }

func isSet(t reflect.Type) bool {
	return t.Kind() == reflect.Map && t.PkgPath() == schemaPkg && strings.HasPrefix(t.Name(), "Set[")
}

func (st *state) isUpload(t reflect.Type) bool {
	if st.cfg.UploadType != nil {
		return t == st.cfg.UploadType
	}
	return t.Name() == "UploadFile" && strings.HasSuffix(t.PkgPath(), "/core/datastructures")
}

// scalarFor returns the GraphQL scalar of the Go types that map to a fixed one
// (§8.3.2): ID, the date and time types, UUID, addresses, URLs, JSON.
func (st *state) scalarFor(t reflect.Type) (string, bool) {
	if t.Name() == "" {
		return "", false
	}
	if st.cfg.IDType != nil && t == st.cfg.IDType {
		return "ID", true
	}
	n, ok := knownScalars[qualName(t)]
	return n, ok
}

func (st *state) builtinRef(name string) *TypeRef { return named(name, true) }

func kindScalarName(k reflect.Kind) string {
	switch k {
	case reflect.Bool:
		return "Boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "Int"
	case reflect.Float32, reflect.Float64:
		return "Float"
	case reflect.String:
		return "String"
	}
	return ""
}

// out maps a Go type used as a field result to a GraphQL type reference.
func (st *state) out(t reflect.Type, loc string, h hint) *TypeRef {
	switch {
	case t == nil:
		st.errorf("%s: no result type", loc)
		return nil
	case t.Kind() == reflect.Pointer:
		if r := st.out(t.Elem(), loc, h); r != nil {
			return r.nullable()
		}
		return nil
	case isOpt(t):
		if r := st.out(t.Field(0).Type, loc, h); r != nil {
			return r.nullable()
		}
		return nil
	case isSet(t):
		if e := st.out(t.Key(), loc, h); e != nil {
			return listOf(e)
		}
		return nil
	case reflectx.DefaultIsUnion(t):
		if d := st.autoUnion(t, h, loc); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	if n, ok := st.scalarFor(t); ok {
		if st.scalarDef(n) == nil {
			return nil
		}
		return named(n, n != "JSON")
	}
	if st.isUpload(t) {
		st.errorf("%s: %v is input-only (an upload cannot be returned)", loc, goName(t))
		return nil
	}
	if isEnum(t) {
		if d := st.enum(t); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	if t.Kind() != reflect.Interface && reflect.PointerTo(t).Implements(textUnmarshaler) {
		if d := st.textScalar(t, true); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	if n := kindScalarName(t.Kind()); n != "" {
		return st.builtinRef(n)
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			st.errorf("%s: %v is a byte slice ([]byte), which has no unique GraphQL representation; use string or graphql.ID", loc, goName(t))
			return nil
		}
		if e := st.out(t.Elem(), loc, h); e != nil {
			return listOf(e)
		}
		return nil
	case reflect.Map:
		if st.scalarDef("JSON") == nil {
			return nil
		}
		return named("JSON", false)
	case reflect.Interface:
		if r := st.abstract[t]; r != nil {
			if d := st.abstractDef(r); d != nil {
				return named(d.Name, false)
			}
			return nil
		}
		if t.NumMethod() == 0 {
			if st.scalarDef("JSON") == nil {
				return nil
			}
			return named("JSON", false)
		}
		st.errorf("%s: the Go interface %v is not a GraphQL type; register it with graphql.Union or graphql.Interface", loc, goName(t))
		return nil
	case reflect.Struct:
		if t.Name() == "" {
			if t.NumField() == 0 {
				if st.scalarDef("Void") == nil {
					return nil
				}
				return named("Void", false)
			}
			st.errorf("%s: an anonymous struct cannot be a GraphQL type; give the struct a name", loc)
			return nil
		}
		if d := st.object(t); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	st.errorf("%s: %v has no GraphQL representation", loc, goName(t))
	return nil
}

// in maps a Go type used as an argument or an input field to a GraphQL type
// reference (§8.3.3). hasDefault says that a default tag is present, which
// makes an Opt non-null (it cannot be null in REST either).
func (st *state) in(t reflect.Type, loc string, hasDefault bool) *TypeRef {
	switch {
	case t == nil:
		st.errorf("%s: no type", loc)
		return nil
	case t.Kind() == reflect.Pointer:
		if r := st.in(t.Elem(), loc, false); r != nil {
			return r.nullable()
		}
		return nil
	case isOpt(t):
		r := st.in(t.Field(0).Type, loc, false)
		if r == nil {
			return nil
		}
		if hasDefault {
			return r
		}
		return r.nullable()
	case isSet(t):
		if e := st.in(t.Key(), loc, false); e != nil {
			return listOf(e)
		}
		return nil
	case reflectx.DefaultIsUnion(t):
		st.errorf("%s: %v cannot be used as an input: GraphQL has no input unions", loc, goName(t))
		return nil
	}
	if n, ok := st.scalarFor(t); ok {
		if st.scalarDef(n) == nil {
			return nil
		}
		return named(n, true)
	}
	if st.isUpload(t) {
		if st.scalarDef("Upload") == nil {
			return nil
		}
		return named("Upload", true)
	}
	if isEnum(t) {
		if d := st.enum(t); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	if t.Kind() != reflect.Interface && reflect.PointerTo(t).Implements(textUnmarshaler) {
		if d := st.textScalar(t, false); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	if n := kindScalarName(t.Kind()); n != "" {
		return st.builtinRef(n)
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			st.errorf("%s: %v is a byte slice ([]byte), which has no unique GraphQL representation; use string or graphql.ID", loc, goName(t))
			return nil
		}
		if et := t.Elem(); et.Kind() == reflect.Pointer && st.isUpload(et.Elem()) {
			// []*UploadFile is how REST declares several files: no null elements.
			if e := st.in(et.Elem(), loc, false); e != nil {
				return listOf(e)
			}
			return nil
		}
		if e := st.in(t.Elem(), loc, false); e != nil {
			return listOf(e)
		}
		return nil
	case reflect.Map:
		if st.scalarDef("JSON") == nil {
			return nil
		}
		return named("JSON", true)
	case reflect.Interface:
		if t.NumMethod() == 0 && st.abstract[t] == nil {
			if st.scalarDef("JSON") == nil {
				return nil
			}
			return named("JSON", false)
		}
		st.errorf("%s: the Go interface %v cannot be used as an input", loc, goName(t))
		return nil
	case reflect.Struct:
		if t.Name() == "" {
			st.errorf("%s: an anonymous struct cannot be an input type; give the struct a name", loc)
			return nil
		}
		if d := st.inputObject(t); d != nil {
			return named(d.Name, true)
		}
		return nil
	}
	st.errorf("%s: %v has no GraphQL representation as an input", loc, goName(t))
	return nil
}
