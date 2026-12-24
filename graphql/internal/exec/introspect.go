package exec

import (
	"fmt"
	"sync"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// Introspection (docs/design/graphql.md 8.4.12; GraphQL spec 4.2; graphql-js
// type/introspection.ts).
//
// The schema of the introspection types (__Schema, __Type, ...) is read from the
// prelude that gqlparser's validator checks queries against, so the executor can answer
// every field that validation lets through. Each of those fields gets a native getter
// (introGetters), which runs on the goroutine that completes the parent and reads a
// plain Go value: the introspection data is built once from the model of the schema
// (types in the order of the SDL), is not changed afterwards, and is shared by all
// requests.

// nativeFunc computes the value of a field of an introspection type. src is the *iType,
// *iField ... that the field belongs to (nil for the fields of the query root). The
// result is a Go value that completion understands: a string, a bool, a slice, a
// pointer to one of the i* types, or nil for null.
type nativeFunc func(e *Engine, src any, args map[string]any) any

// introState is the lazily built introspection data of an engine.
type introState struct {
	once sync.Once
	data *introData
}

type introData struct {
	schema *iSchema
	byName map[string]*iType
}

type iSchema struct {
	description                  string
	types                        []*iType
	query, mutation, subscripton *iType
	directives                   []*iDirective
}

type iType struct {
	kind        string
	name        string // "" for LIST and NON_NULL
	description string
	specifiedBy string
	ofType      *iType
	fields      []*iField
	interfaces  []*iType
	possible    []*iType
	enumValues  []*iEnumValue
	inputFields []*iInputValue
}

type iField struct {
	name, description string
	args              []*iInputValue
	typ               *iType
	deprecated        *string
}

type iInputValue struct {
	name, description string
	typ               *iType
	defaultValue      *string
	deprecated        *string
}

type iEnumValue struct {
	name, description string
	deprecated        *string
}

type iDirective struct {
	name, description string
	repeatable        bool
	locations         []string
	args              []*iInputValue
}

// The order of the introspection types in "types" (graphql-js: introspectionTypes).
var introTypeNames = []string{"__Schema", "__Type", "__TypeKind", "__Field", "__InputValue", "__EnumValue", "__Directive", "__DirectiveLocation"}

// The specified directives in the order of "directives" (graphql-js: specifiedDirectives;
// @defer is not served, docs/design/graphql.md 8.1).
var introDirectiveNames = []string{"include", "skip", "deprecated", "specifiedBy", "oneOf"}

// introspection returns the data of the schema, building it on first use.
func (e *Engine) introspection() *introData {
	e.intro.once.Do(func() { e.intro.data = buildIntrospection(e.schema) })
	return e.intro.data
}

// addIntrospection gives the engine the introspection types and the root fields
// __schema and __type of the query root.
func (e *Engine) addIntrospection() []error {
	loaded := e.schema.Loaded
	if loaded == nil {
		return nil
	}
	var errs []error
	infos := map[string]*typeInfo{}
	for _, n := range introTypeNames {
		d := loaded.Types[n]
		if d == nil {
			errs = append(errs, fmt.Errorf("graphql: the introspection type %s is not in the schema prelude", n))
			continue
		}
		ti := &typeInfo{name: n, kind: model.KindObject, builtin: false}
		if d.Kind == ast.Enum {
			ti.kind = model.KindEnum
			ti.enumByName = map[string]*model.EnumValue{}
			ti.enumOf = map[any]string{}
			for _, v := range d.EnumValues {
				ti.enumByName[v.Name] = &model.EnumValue{Name: v.Name, Value: v.Name}
				ti.enumNames = append(ti.enumNames, v.Name)
				ti.enumOf[v.Name] = v.Name
			}
		} else {
			ti.fields = map[string]*fieldInfo{}
		}
		infos[n] = ti
		e.types[n] = ti
	}
	if len(errs) > 0 {
		return errs
	}
	for _, n := range introTypeNames {
		d, ti := loaded.Types[n], infos[n]
		if ti.kind != model.KindObject {
			continue
		}
		for _, f := range d.Fields {
			coord := n + "." + f.Name
			get := introGetters[coord]
			if get == nil {
				errs = append(errs, fmt.Errorf("graphql: the introspection field %s has no getter", coord))
				continue
			}
			fi, err := e.newIntroField(ti, coord, f.Name, f.Type, f.Arguments)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			fi.native = get
			ti.fields[f.Name] = fi
		}
	}
	if len(errs) > 0 {
		return errs
	}
	if q := e.roots[model.OpQuery]; q != nil && q.fields != nil {
		for _, f := range []struct {
			name string
			typ  *ast.Type
			args ast.ArgumentDefinitionList
		}{
			{"__schema", &ast.Type{NamedType: "__Schema", NonNull: true}, nil},
			{"__type", &ast.Type{NamedType: "__Type"}, ast.ArgumentDefinitionList{
				{Name: "name", Type: &ast.Type{NamedType: "String", NonNull: true}},
			}},
		} {
			coord := q.name + "." + f.name
			fi, err := e.newIntroField(q, coord, f.name, f.typ, f.args)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			fi.native = introGetters["Query."+f.name]
			q.fields[f.name] = fi
		}
	}
	return errs
}

func (e *Engine) newIntroField(parent *typeInfo, coord, name string, t *ast.Type, args ast.ArgumentDefinitionList) (*fieldInfo, error) {
	typ, err := e.resolve(astTypeRef(t))
	if err != nil {
		return nil, fmt.Errorf("graphql: field %s: %w", coord, err)
	}
	fi := &fieldInfo{name: name, parent: parent, typ: typ, coord: coord, cost: 1, retType: typ.String(), argByName: map[string]*argInfo{}}
	for _, a := range args {
		at, err := e.resolve(astTypeRef(a.Type))
		if err != nil {
			return nil, fmt.Errorf("graphql: argument %s(%s): %w", coord, a.Name, err)
		}
		ai := &argInfo{name: a.Name, typ: at, hasDefault: a.DefaultValue != nil}
		fi.args = append(fi.args, ai)
		fi.argByName[a.Name] = ai
	}
	return fi, nil
}

func astTypeRef(t *ast.Type) *model.TypeRef {
	if t.Elem != nil {
		return &model.TypeRef{Elem: astTypeRef(t.Elem), NonNull: t.NonNull}
	}
	return &model.TypeRef{Name: t.NamedType, NonNull: t.NonNull}
}

// ---- the getters ----------------------------------------------------------------

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func reasonOrNil(d *string) any {
	if d == nil {
		return nil
	}
	if *d == "" {
		return defaultDeprecationReason
	}
	return *d
}

const defaultDeprecationReason = "No longer supported"

func includeDeprecated(args map[string]any) bool {
	b, _ := args["includeDeprecated"].(bool)
	return b
}

// typed adapts a getter of the introspection type S: the executor hands it the *S that
// the field belongs to.
func typed[S any](f func(s *S, args map[string]any) any) nativeFunc {
	return func(_ *Engine, src any, args map[string]any) any { return f(src.(*S), args) }
}

func inputValues(l []*iInputValue, include bool) []*iInputValue {
	out := make([]*iInputValue, 0, len(l))
	for _, v := range l {
		if include || v.deprecated == nil {
			out = append(out, v)
		}
	}
	return out
}

var introGetters = map[string]nativeFunc{
	"Query.__schema": func(e *Engine, _ any, _ map[string]any) any { return e.introspection().schema },
	"Query.__type": func(e *Engine, _ any, args map[string]any) any {
		name, _ := args["name"].(string)
		if t := e.introspection().byName[name]; t != nil {
			return t
		}
		return nil
	},

	"__Schema.description": typed(func(s *iSchema, _ map[string]any) any { return strOrNil(s.description) }),
	"__Schema.types":       typed(func(s *iSchema, _ map[string]any) any { return s.types }),
	"__Schema.queryType":   typed(func(s *iSchema, _ map[string]any) any { return s.query }),
	"__Schema.mutationType": typed(func(s *iSchema, _ map[string]any) any {
		if s.mutation == nil {
			return nil
		}
		return s.mutation
	}),
	"__Schema.subscriptionType": typed(func(s *iSchema, _ map[string]any) any {
		if s.subscripton == nil {
			return nil
		}
		return s.subscripton
	}),
	"__Schema.directives": typed(func(s *iSchema, _ map[string]any) any { return s.directives }),

	"__Type.kind":           typed(func(t *iType, _ map[string]any) any { return t.kind }),
	"__Type.name":           typed(func(t *iType, _ map[string]any) any { return strOrNil(t.name) }),
	"__Type.description":    typed(func(t *iType, _ map[string]any) any { return strOrNil(t.description) }),
	"__Type.specifiedByURL": typed(func(t *iType, _ map[string]any) any { return strOrNil(t.specifiedBy) }),
	"__Type.fields": typed(func(t *iType, args map[string]any) any {
		if t.kind != "OBJECT" && t.kind != "INTERFACE" {
			return nil
		}
		inc := includeDeprecated(args)
		out := make([]*iField, 0, len(t.fields))
		for _, f := range t.fields {
			if inc || f.deprecated == nil {
				out = append(out, f)
			}
		}
		return out
	}),
	"__Type.interfaces": typed(func(t *iType, _ map[string]any) any {
		if t.kind != "OBJECT" && t.kind != "INTERFACE" {
			return nil
		}
		return t.interfaces
	}),
	"__Type.possibleTypes": typed(func(t *iType, _ map[string]any) any {
		if t.kind != "INTERFACE" && t.kind != "UNION" {
			return nil
		}
		return t.possible
	}),
	"__Type.enumValues": typed(func(t *iType, args map[string]any) any {
		if t.kind != "ENUM" {
			return nil
		}
		inc := includeDeprecated(args)
		out := make([]*iEnumValue, 0, len(t.enumValues))
		for _, v := range t.enumValues {
			if inc || v.deprecated == nil {
				out = append(out, v)
			}
		}
		return out
	}),
	"__Type.inputFields": typed(func(t *iType, args map[string]any) any {
		if t.kind != "INPUT_OBJECT" {
			return nil
		}
		return inputValues(t.inputFields, includeDeprecated(args))
	}),
	"__Type.ofType": typed(func(t *iType, _ map[string]any) any {
		if t.ofType == nil {
			return nil
		}
		return t.ofType
	}),
	// graphql-js: isOneOf is false for an input object that is not @oneOf (this
	// implementation has none) and null for every other kind.
	"__Type.isOneOf": typed(func(t *iType, _ map[string]any) any {
		if t.kind != "INPUT_OBJECT" {
			return nil
		}
		return false
	}),

	"__Field.name":        typed(func(f *iField, _ map[string]any) any { return f.name }),
	"__Field.description": typed(func(f *iField, _ map[string]any) any { return strOrNil(f.description) }),
	"__Field.args": typed(func(f *iField, args map[string]any) any {
		return inputValues(f.args, includeDeprecated(args))
	}),
	"__Field.type":              typed(func(f *iField, _ map[string]any) any { return f.typ }),
	"__Field.isDeprecated":      typed(func(f *iField, _ map[string]any) any { return f.deprecated != nil }),
	"__Field.deprecationReason": typed(func(f *iField, _ map[string]any) any { return reasonOrNil(f.deprecated) }),

	"__InputValue.name":        typed(func(v *iInputValue, _ map[string]any) any { return v.name }),
	"__InputValue.description": typed(func(v *iInputValue, _ map[string]any) any { return strOrNil(v.description) }),
	"__InputValue.type":        typed(func(v *iInputValue, _ map[string]any) any { return v.typ }),
	"__InputValue.defaultValue": typed(func(v *iInputValue, _ map[string]any) any {
		if v.defaultValue == nil {
			return nil
		}
		return *v.defaultValue
	}),
	"__InputValue.isDeprecated":      typed(func(v *iInputValue, _ map[string]any) any { return v.deprecated != nil }),
	"__InputValue.deprecationReason": typed(func(v *iInputValue, _ map[string]any) any { return reasonOrNil(v.deprecated) }),

	"__EnumValue.name":              typed(func(v *iEnumValue, _ map[string]any) any { return v.name }),
	"__EnumValue.description":       typed(func(v *iEnumValue, _ map[string]any) any { return strOrNil(v.description) }),
	"__EnumValue.isDeprecated":      typed(func(v *iEnumValue, _ map[string]any) any { return v.deprecated != nil }),
	"__EnumValue.deprecationReason": typed(func(v *iEnumValue, _ map[string]any) any { return reasonOrNil(v.deprecated) }),

	"__Directive.name":         typed(func(d *iDirective, _ map[string]any) any { return d.name }),
	"__Directive.description":  typed(func(d *iDirective, _ map[string]any) any { return strOrNil(d.description) }),
	"__Directive.isRepeatable": typed(func(d *iDirective, _ map[string]any) any { return d.repeatable }),
	"__Directive.locations":    typed(func(d *iDirective, _ map[string]any) any { return d.locations }),
	"__Directive.args": typed(func(d *iDirective, args map[string]any) any {
		return inputValues(d.args, includeDeprecated(args))
	}),
}

// ---- the data -------------------------------------------------------------------

type introBuilder struct {
	byName map[string]*iType
}

// buildIntrospection makes the introspection data of the schema: the types in the order
// of the SDL, then the built-in scalars and the introspection types, which are read from
// the prelude of the validator.
func buildIntrospection(s *model.Schema) *introData {
	b := &introBuilder{byName: map[string]*iType{}}
	loaded := s.Loaded
	prelude := func(name string) *ast.Definition {
		if loaded == nil {
			return nil
		}
		return loaded.Types[name]
	}

	var order []*iType
	shell := func(name, kind string) *iType {
		t := &iType{kind: kind, name: name}
		b.byName[name] = t
		order = append(order, t)
		return t
	}
	for _, d := range s.Defs {
		if d.Builtin {
			continue
		}
		t := shell(d.Name, defKind(d.Kind))
		if d.Kind == model.KindInterface {
			t.possible = []*iType{} // filled by the objects that implement it, in schema order
		}
	}
	// Like graphql-js, a built-in scalar is in the schema only when a type or a directive
	// refers to it. (String and Boolean are the types of the arguments of @deprecated,
	// @specifiedBy, @skip and @include.)
	used := usedBuiltinScalars(s)
	for _, n := range builtinScalarNames {
		if used[n] {
			shell(n, "SCALAR")
		}
	}
	for _, n := range introTypeNames {
		if d := prelude(n); d != nil {
			shell(n, string(d.Kind))
		}
	}

	for _, d := range s.Defs {
		if !d.Builtin {
			b.fillModel(b.byName[d.Name], d)
		}
	}
	for _, n := range builtinScalarNames {
		if t := b.byName[n]; t != nil {
			t.description = builtinScalarDescriptions[n]
		}
	}
	for _, n := range introTypeNames {
		if d := prelude(n); d != nil {
			b.fillAST(b.byName[n], d)
		}
	}

	sch := &iSchema{description: s.Description, types: order}
	sch.query = b.byName["Query"]
	if d := s.Def("Mutation"); d != nil {
		sch.mutation = b.byName["Mutation"]
	}
	if d := s.Def("Subscription"); d != nil {
		sch.subscripton = b.byName["Subscription"]
	}
	if loaded != nil {
		for _, n := range introDirectiveNames {
			if d := loaded.Directives[n]; d != nil {
				sch.directives = append(sch.directives, b.directive(d))
			}
		}
	}
	return &introData{schema: sch, byName: b.byName}
}

// The descriptions of the built-in scalars are those of graphql-js v16 (the prelude of
// gqlparser has an older wording for Float).
var builtinScalarDescriptions = map[string]string{
	"Int":     "The `Int` scalar type represents non-fractional signed whole numeric values. Int can represent values between -(2^31) and 2^31 - 1.",
	"Float":   "The `Float` scalar type represents signed double-precision fractional values as specified by [IEEE 754](https://en.wikipedia.org/wiki/IEEE_floating_point).",
	"String":  "The `String` scalar type represents textual data, represented as UTF-8 character sequences. The String type is most often used by GraphQL to represent free-form human-readable text.",
	"Boolean": "The `Boolean` scalar type represents `true` or `false`.",
	"ID":      "The `ID` scalar type represents a unique identifier, often used to refetch an object or as key for a cache. The ID type appears in a JSON response as a String; however, it is not intended to be human-readable. When expected as an input type, any string (such as `\"4\"`) or integer (such as `4`) input value will be accepted as an ID.",
}

// usedBuiltinScalars is the set of built-in scalars that the schema's types refer to,
// and String and Boolean, which the specified directives use.
func usedBuiltinScalars(s *model.Schema) map[string]bool {
	used := map[string]bool{"String": true, "Boolean": true}
	mark := func(r *model.TypeRef) {
		if r != nil {
			used[r.Named()] = true
		}
	}
	for _, d := range s.Defs {
		for _, f := range d.Fields {
			mark(f.Type)
			for _, a := range f.Args {
				mark(a.Type)
			}
		}
		for _, f := range d.InputFields {
			mark(f.Type)
		}
	}
	return used
}

func defKind(k model.DefKind) string {
	switch k {
	case model.KindObject:
		return "OBJECT"
	case model.KindInterface:
		return "INTERFACE"
	case model.KindUnion:
		return "UNION"
	case model.KindEnum:
		return "ENUM"
	case model.KindInputObject:
		return "INPUT_OBJECT"
	}
	return "SCALAR"
}

func (b *introBuilder) named(name string) *iType {
	if t := b.byName[name]; t != nil {
		return t
	}
	// Not reachable for a schema that gqlparser loaded; a placeholder keeps the answer
	// well formed.
	return &iType{kind: "SCALAR", name: name}
}

func (b *introBuilder) modelRef(r *model.TypeRef) *iType {
	var t *iType
	if r.Elem != nil {
		t = &iType{kind: "LIST", ofType: b.modelRef(r.Elem)}
	} else {
		t = b.named(r.Name)
	}
	if r.NonNull {
		t = &iType{kind: "NON_NULL", ofType: t}
	}
	return t
}

func (b *introBuilder) astRef(r *ast.Type) *iType {
	var t *iType
	if r.Elem != nil {
		t = &iType{kind: "LIST", ofType: b.astRef(r.Elem)}
	} else {
		t = b.named(r.NamedType)
	}
	if r.NonNull {
		t = &iType{kind: "NON_NULL", ofType: t}
	}
	return t
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (b *introBuilder) fillModel(t *iType, d *model.Def) {
	t.description = d.Description
	t.specifiedBy = d.SpecifiedBy
	switch d.Kind {
	case model.KindObject, model.KindInterface:
		t.fields = make([]*iField, 0, len(d.Fields))
		for _, f := range d.Fields {
			fld := &iField{name: f.Name, description: f.Description, typ: b.modelRef(f.Type), deprecated: f.Deprecated}
			for _, a := range f.Args {
				fld.args = append(fld.args, &iInputValue{
					name: a.Name, description: a.Description, typ: b.modelRef(a.Type),
					defaultValue: literal(a.Default, a.HasDefault), deprecated: a.Deprecated,
				})
			}
			t.fields = append(t.fields, fld)
		}
		t.interfaces = []*iType{}
		for _, n := range d.Interfaces {
			t.interfaces = append(t.interfaces, b.named(n))
		}
	case model.KindUnion:
		t.possible = []*iType{}
		for _, m := range d.Members {
			t.possible = append(t.possible, b.named(m))
		}
	case model.KindEnum:
		for _, v := range d.EnumValues {
			t.enumValues = append(t.enumValues, &iEnumValue{name: v.Name})
		}
	case model.KindInputObject:
		for _, f := range d.InputFields {
			t.inputFields = append(t.inputFields, &iInputValue{
				name: f.Name, description: f.Description, typ: b.modelRef(f.Type),
				defaultValue: literal(f.Default, f.HasDefault), deprecated: f.Deprecated,
			})
		}
	}
	if d.Kind == model.KindObject {
		// An object is a possible type of every interface it implements.
		for _, n := range d.Interfaces {
			if it := b.byName[n]; it != nil {
				it.possible = append(it.possible, t)
			}
		}
	}
}

func literal(s string, has bool) *string {
	if !has {
		return nil
	}
	return &s
}

// text is the description that graphql-js gives key, or the one of the prelude.
func text(key, fallback string) string {
	if s, ok := introDescriptions[key]; ok {
		return s
	}
	return fallback
}

func (b *introBuilder) fillAST(t *iType, d *ast.Definition) {
	t.description = text(d.Name, d.Description)
	switch d.Kind {
	case ast.Object:
		t.fields = make([]*iField, 0, len(d.Fields))
		for _, f := range d.Fields {
			t.fields = append(t.fields, &iField{
				name: f.Name, description: text(d.Name+"."+f.Name, f.Description), typ: b.astRef(f.Type),
				args: b.astArgs(d.Name+"."+f.Name, f.Arguments), deprecated: astDeprecated(f.Directives),
			})
		}
		t.interfaces = []*iType{}
	case ast.Enum:
		for _, v := range d.EnumValues {
			t.enumValues = append(t.enumValues, &iEnumValue{name: v.Name, description: text(d.Name+"."+v.Name, v.Description), deprecated: astDeprecated(v.Directives)})
		}
	}
}

// astArgs converts the arguments of the field or directive with the key (the key of
// the description table, "__Type.fields" or "@skip").
func (b *introBuilder) astArgs(key string, args ast.ArgumentDefinitionList) []*iInputValue {
	out := make([]*iInputValue, 0, len(args))
	for _, a := range args {
		v := &iInputValue{name: a.Name, description: text(key+"("+a.Name+")", a.Description), typ: b.astRef(a.Type), deprecated: astDeprecated(a.Directives)}
		if a.DefaultValue != nil {
			s := a.DefaultValue.String()
			v.defaultValue = &s
		}
		out = append(out, v)
	}
	return out
}

func (b *introBuilder) directive(d *ast.DirectiveDefinition) *iDirective {
	out := &iDirective{name: d.Name, description: text("@"+d.Name, d.Description), repeatable: d.IsRepeatable, args: b.astArgs("@"+d.Name, d.Arguments)}
	out.locations = make([]string, len(d.Locations))
	for i, l := range d.Locations {
		out.locations[i] = string(l)
	}
	return out
}

// astDeprecated reads @deprecated: nil when absent, "" for the default reason.
func astDeprecated(dirs ast.DirectiveList) *string {
	d := dirs.ForName("deprecated")
	if d == nil {
		return nil
	}
	reason := ""
	if a := d.Arguments.ForName("reason"); a != nil && a.Value != nil {
		reason = a.Value.Raw
	}
	return &reason
}
