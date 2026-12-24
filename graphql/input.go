package graphql

import (
	"fmt"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The input struct of a resolver (docs/design/graphql.md section 8.2.6). It is
// analysed once, when the resolver is registered. The analysis finds the
// GraphQL arguments (and the Go struct fields they are written to), the
// dependencies and the injected values, and reports the definition errors the
// GraphQL layer is responsible for. The dependency graph itself is checked by
// the App that the schema is mounted on (P10-05).

// argBinding is one GraphQL argument of a resolver and where its value goes in
// the input struct.
type argBinding struct {
	// spec is what the schema builder maps to the GraphQL argument.
	spec model.ArgSpec
	// index is the path of the Go field (reflect.Value.FieldByIndex) through the
	// embedded structs.
	index []int
	// source is the source tag of the field (path, query, body, form or file), or
	// reflectx.SourceNone for a field that has only an arg tag.
	source reflectx.Source
	// field is the compiled field (type node with the constraint tags applied),
	// nil when the field has no constraint tags or is a file.
	field *schema.Field
	// goName is the Go field name, for messages.
	goName string
}

// depBinding is a depends or security field.
type depBinding struct {
	goName   string
	index    []int
	typ      reflect.Type
	security bool
}

// injectBinding is a field that receives a framework value by its type:
// fastapi.HTTPConnection or fastapi.SecurityScopes (the only ones GraphQL
// allows, D-094 G-1).
type injectBinding struct {
	goName string
	index  []int
	kind   reflectx.InjectKind
}

// inSpec is the analysis of the input struct of one resolver.
type inSpec struct {
	typ     reflect.Type
	args    []argBinding
	deps    []depBinding
	injects []injectBinding
	// hasHeaderCookie: the struct has header or cookie parameters, which are
	// read from the HTTP request of the operation.
	hasHeaderCookie bool
}

// specs returns the argument specs for the schema builder.
func (in *inSpec) specs() []model.ArgSpec {
	if len(in.args) == 0 {
		return nil
	}
	out := make([]model.ArgSpec, len(in.args))
	for i := range in.args {
		out[i] = in.args[i].spec
	}
	return out
}

// needsSolve reports whether the struct needs the dependency solver at run
// time: anything but arguments.
func (in *inSpec) needsSolve() bool {
	return len(in.deps) > 0 || len(in.injects) > 0 || in.hasHeaderCookie
}

type inAnalyzer struct {
	label    string // "graphql field Query.item"
	tname    string // "GetItemIn"
	camel    bool
	spec     *inSpec
	errs     []error
	visiting map[reflect.Type]bool
}

func (a *inAnalyzer) failf(goName, format string, args ...any) {
	desc := a.tname
	if goName != "" {
		desc += "." + goName
	}
	a.errs = append(a.errs, fmt.Errorf("%s: %s: %s", a.label, desc, fmt.Sprintf(format, args...)))
}

// analyzeIn analyses the input struct type t of the resolver labelled label
// ("Query.item"). Every problem found is returned; the spec is usable (with the
// fields that were fine) even when there are errors, so that the schema
// builder reports its own errors too.
func analyzeIn(label string, t reflect.Type, autoCamel bool) (*inSpec, []error) {
	spec := &inSpec{typ: t}
	a := &inAnalyzer{label: "graphql field " + label, tname: typeLabel(t), camel: autoCamel, spec: spec, visiting: map[reflect.Type]bool{}}
	if t.Kind() != reflect.Struct {
		a.errs = append(a.errs, fmt.Errorf("%s: input type %s must be a struct, not a pointer or another type (use struct{} for a resolver without input)", a.label, t))
		return spec, a.errs
	}
	a.walk(t, nil)
	return spec, a.errs
}

// typeLabel is the short name of a type for messages: the name without the
// package, or the full string for an unnamed type.
func typeLabel(t reflect.Type) string {
	t = deref(t)
	if t.Name() != "" {
		return t.Name()
	}
	if t.Kind() == reflect.Struct {
		return "struct"
	}
	return t.String()
}

// injectNames are the names that messages use for the injection types.
var injectNames = map[reflectx.InjectKind]string{
	reflectx.InjectRequest:         "*fastapi.Request",
	reflectx.InjectWebSocket:       "*fastapi.WebSocket",
	reflectx.InjectResponse:        "*fastapi.Response",
	reflectx.InjectBackgroundTasks: "*fastapi.BackgroundTasks",
}

func childIndex(prefix []int, i int) []int {
	out := make([]int, len(prefix)+1)
	copy(out, prefix)
	out[len(prefix)] = i
	return out
}

func (a *inAnalyzer) walk(t reflect.Type, prefix []int) {
	if a.visiting[t] {
		return
	}
	a.visiting[t] = true
	defer delete(a.visiting, t)
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Name == "_" {
			continue
		}
		a.field(sf, childIndex(prefix, i))
	}
}

func (a *inAnalyzer) field(sf reflect.StructField, idx []int) {
	ft, err := reflectx.ParseFieldTags(string(sf.Tag))
	if err != nil {
		a.failf(sf.Name, "%v", err)
		return
	}
	argTag, hasArg := sf.Tag.Lookup("arg")
	src := ft.Source.Source
	if hasArg && argTag == "" {
		a.failf(sf.Name, `empty arg tag (give the argument a name, or write arg:"-" to keep a REST-only parameter out of GraphQL)`)
		return
	}
	if hasArg && !sf.IsExported() {
		a.failf(sf.Name, "arg tag on an unexported field cannot be set")
		return
	}

	switch src {
	case reflectx.SourceDepends, reflectx.SourceSecurity:
		if hasArg {
			a.failf(sf.Name, "the arg tag cannot be combined with a %s tag (a dependency is not an argument)", src)
			return
		}
		if !a.newField(sf) {
			return
		}
		a.spec.deps = append(a.spec.deps, depBinding{goName: sf.Name, index: idx, typ: sf.Type, security: src == reflectx.SourceSecurity})

	case reflectx.SourceHeader, reflectx.SourceCookie:
		if hasArg && argTag != "-" {
			a.failf(sf.Name, "the arg tag cannot be combined with a %s tag (a %s parameter is read from the HTTP request, not from the arguments)", src, src)
			return
		}
		f, ok := a.newFieldOf(sf)
		if !ok {
			return
		}
		if f.IsModel {
			a.paramModelError(sf.Name, src)
			return
		}
		a.spec.hasHeaderCookie = true

	case reflectx.SourcePath, reflectx.SourceQuery, reflectx.SourceBody, reflectx.SourceForm, reflectx.SourceFile:
		f, ok := a.newFieldOf(sf)
		if !ok {
			return
		}
		if f.IsModel {
			a.paramModelError(sf.Name, src)
			return
		}
		if hasArg && argTag == "-" {
			return // a REST-only parameter: zero in GraphQL
		}
		name := argTag
		if !hasArg {
			name = f.Alias
			if a.camel {
				name = model.ToCamel(name)
			}
		}
		a.addArg(sf, idx, ft, f, name, src)

	default: // no source tag
		if k := reflectx.DefaultInject(sf.Type); k != reflectx.InjectNone {
			if hasArg {
				a.failf(sf.Name, "the arg tag on a field of the injected type %s (an injected value is not an argument)", sf.Type)
				return
			}
			if !sf.IsExported() {
				return
			}
			switch k {
			case reflectx.InjectHTTPConnection, reflectx.InjectSecurityScopes:
				a.spec.injects = append(a.spec.injects, injectBinding{goName: sf.Name, index: idx, kind: k})
			default:
				a.failf(sf.Name, "%s is not available in GraphQL; use fastapi.HTTPConnection (a resolver has no single HTTP request or response)", injectNames[k])
			}
			return
		}
		if hasArg {
			if argTag == "-" {
				return
			}
			f, ok := a.newFieldOf(sf)
			if !ok {
				return
			}
			a.addArg(sf, idx, ft, f, argTag, reflectx.SourceNone)
			return
		}
		if ft.FirstConstraintTag != "" && sf.IsExported() {
			a.failf(sf.Name, "tag %q on a field with no source tag has no effect; add arg:\"name\" to make the field a GraphQL argument, or a source tag (path, query, body, form, file, header, cookie, depends or security)", ft.FirstConstraintTag)
			return
		}
		if sf.Anonymous {
			if st := structOf(sf.Type); st != nil && !reflectx.DefaultIsUnion(st) {
				if sf.Type.Kind() == reflect.Pointer && !sf.IsExported() {
					a.failf(sf.Name, "embedded pointer to unexported type %v cannot be allocated; export the type or embed it by value", sf.Type.Elem())
					return
				}
				a.walk(st, idx)
			}
		}
	}
}

// structOf returns the struct type of t or *t, or nil.
func structOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return t
	}
	return nil
}

func (a *inAnalyzer) paramModelError(goName string, src reflectx.Source) {
	a.failf(goName, "a %s param model (a struct under %s:\"\") is not supported in a GraphQL resolver; write the parameters individually", src, src)
}

// newField runs the tag analysis of the REST input struct on one field and
// reports its errors (the same messages as a REST input).
func (a *inAnalyzer) newField(sf reflect.StructField) bool {
	_, ok := a.newFieldOf(sf)
	return ok
}

func (a *inAnalyzer) newFieldOf(sf reflect.StructField) (reflectx.Field, bool) {
	if !sf.IsExported() {
		a.failf(sf.Name, "a tagged field cannot be unexported (the value cannot be set)")
		return reflectx.Field{}, false
	}
	f, err := reflectx.NewField(sf, reflectx.Options{})
	if err != nil {
		a.failf(sf.Name, "%v", err)
		return f, false
	}
	return f, true
}

func hasConstraints(c *reflectx.Constraints) bool {
	return c.Items != nil || c.Gt != nil || c.Ge != nil || c.Lt != nil || c.Le != nil || c.MultipleOf != nil ||
		c.MinLength != nil || c.MaxLength != nil || c.Pattern != nil || c.Enum != nil
}

func (a *inAnalyzer) addArg(sf reflect.StructField, idx []int, ft reflectx.FieldTags, f reflectx.Field, name string, src reflectx.Source) {
	required := ft.Meta.Required && (f.Ptr || f.IsOpt)
	if src == reflectx.SourceFile && sf.Type.Kind() == reflect.Pointer && isUploadType(sf.Type) && !ft.Source.Optional {
		// A file parameter is required unless the tag says `optional` (D-049; REST: the
		// pointer is the only way to write UploadFile). The schema type stays Upload,
		// like any "pointer + required" argument (docs/design/graphql.md 8.3.3).
		required = true
	}
	b := argBinding{
		spec: model.ArgSpec{
			Name: name, Type: sf.Type, Default: ft.Meta.Default,
			Required: required,
		},
		index: idx, source: src, goName: sf.Name,
	}
	if ft.Meta.Description != nil {
		b.spec.Description = *ft.Meta.Description
	}
	if ft.Meta.Deprecated {
		b.spec.Deprecated = new(string)
	}
	// The constraint tags are checked against the type here (max_length on an
	// int is a definition error). Without constraint tags the schema builder
	// reports what is wrong with the type itself.
	if src != reflectx.SourceFile && hasConstraints(&ft.Constraints) {
		fld, err := schema.CompileField(sf)
		if err != nil {
			for _, e := range flattenErrors(err) {
				a.failf(sf.Name, "%v", e)
			}
			return
		}
		b.field = fld
	}
	a.spec.args = append(a.spec.args, b)
}

func flattenErrors(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, flattenErrors(e)...)
		}
		return out
	}
	return []error{err}
}
