package reflectx

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// RootPkg is the import path of the root fastapi package (the module path).
const RootPkg = "github.com/shibuiwilliam/fastapi-go"

// CorePkg is the import path of the implementation package core, which defines
// the types the root package re-exports as aliases (docs/design/layout.md).
const CorePkg = RootPkg + "/core"

// injectPkg returns the import path of the package that defines the injected
// type of the given name: Request, WebSocket, HTTPConnection, Response,
// BackgroundTasks and SecurityScopes are injected into input structs by type
// (api.md §4.1). A type moves to another implementation package by changing
// this table (layout.md §3.5 T6).
func injectPkg(name string) string {
	switch name {
	case "Request", "WebSocket", "HTTPConnection":
		return CorePkg
	case "Response", "BackgroundTasks":
		return CorePkg + "/responses"
	case "SecurityScopes":
		return CorePkg + "/di"
	}
	return ""
}

// InjectKind identifies a type that is injected without a tag.
type InjectKind uint8

// The injection kinds.
const (
	InjectNone InjectKind = iota
	InjectRequest
	InjectWebSocket
	InjectHTTPConnection
	InjectResponse
	InjectBackgroundTasks
	InjectSecurityScopes
)

var injectNames = [...]string{
	InjectNone: "none", InjectRequest: "Request", InjectWebSocket: "WebSocket",
	InjectHTTPConnection: "HTTPConnection", InjectResponse: "Response",
	InjectBackgroundTasks: "BackgroundTasks", InjectSecurityScopes: "SecurityScopes",
}

// String returns the name of the injected type ("Request"), or "none".
func (k InjectKind) String() string {
	if int(k) < len(injectNames) {
		return injectNames[k]
	}
	return fmt.Sprintf("InjectKind(%d)", k)
}

// DefaultInject classifies t against the framework's injection types:
// *Request, *WebSocket, HTTPConnection, *Response, *BackgroundTasks and
// SecurityScopes, as defined in the implementation packages (the root package
// only aliases them).
func DefaultInject(t reflect.Type) InjectKind { return classifyInjectBy(t, injectPkg) }

// classifyInject classifies t as DefaultInject does, with every injection type
// taken from the package root.
func classifyInject(t reflect.Type, root string) InjectKind {
	return classifyInjectBy(t, func(string) string { return root })
}

func classifyInjectBy(t reflect.Type, pkgOf func(name string) string) InjectKind {
	switch t.Kind() {
	case reflect.Pointer:
		e := t.Elem()
		if e.Kind() != reflect.Struct || e.PkgPath() == "" || e.PkgPath() != pkgOf(e.Name()) {
			return InjectNone
		}
		switch e.Name() {
		case "Request":
			return InjectRequest
		case "WebSocket":
			return InjectWebSocket
		case "Response":
			return InjectResponse
		case "BackgroundTasks":
			return InjectBackgroundTasks
		}
	case reflect.Interface:
		if t.Name() == "HTTPConnection" && t.PkgPath() != "" && t.PkgPath() == pkgOf(t.Name()) {
			return InjectHTTPConnection
		}
	case reflect.Struct:
		if t.Name() == "SecurityScopes" && t.PkgPath() != "" && t.PkgPath() == pkgOf(t.Name()) {
			return InjectSecurityScopes
		}
	}
	return InjectNone
}

// DefaultIsOpt reports whether t is schema.Opt[T] of this module.
func DefaultIsOpt(t reflect.Type) bool { return isOptType(t, RootPkg+"/schema") }

func isOptType(t reflect.Type, schemaPkg string) bool {
	return t.Kind() == reflect.Struct && t.PkgPath() == schemaPkg && strings.HasPrefix(t.Name(), "Opt[")
}

// DefaultIsUnion reports whether t is schema.Union2 ... schema.Union8 of this
// module (docs/design/union.md §3.1). An alias such as `type Pet = schema.Union2[Cat, Dog]`
// is the same type; a defined type `type Pet schema.Union2[Cat, Dog]` is not.
func DefaultIsUnion(t reflect.Type) bool { return isUnionType(t, RootPkg+"/schema") }

func isUnionType(t reflect.Type, schemaPkg string) bool {
	if t.Kind() != reflect.Struct || t.PkgPath() != schemaPkg {
		return false
	}
	n := t.Name()
	return len(n) > 6 && strings.HasPrefix(n, "Union") && n[5] >= '2' && n[5] <= '8' && n[6] == '['
}

// Options customise type recognition. The zero value uses the module's own
// types; tests and alternative roots override the hooks.
type Options struct {
	// Inject classifies injection types; nil means DefaultInject.
	Inject func(reflect.Type) InjectKind
	// IsOpt recognises the three-state optional type; nil means DefaultIsOpt.
	IsOpt func(reflect.Type) bool
	// IsUnion recognises schema.Union2 ... Union8; nil means DefaultIsUnion.
	IsUnion func(reflect.Type) bool
}

func (o Options) inject(t reflect.Type) InjectKind {
	if o.Inject != nil {
		return o.Inject(t)
	}
	return DefaultInject(t)
}

func (o Options) isOpt(t reflect.Type) bool {
	if o.IsOpt != nil {
		return o.IsOpt(t)
	}
	return DefaultIsOpt(t)
}

func (o Options) isUnion(t reflect.Type) bool {
	if o.IsUnion != nil {
		return o.IsUnion(t)
	}
	return DefaultIsUnion(t)
}

// Field is the analysed form of one struct field: everything the parameter
// compiler, the schema compiler and the DI planner need, with no further tag
// parsing.
type Field struct {
	// GoName is the Go field name.
	GoName string
	// Index is the path for reflect.Value.Field through embedded structs
	// (flattened embedded fields have more than one element).
	Index []int
	// Type is the Go type of the field.
	Type reflect.Type
	// Tags are the parsed tags.
	Tags FieldTags
	// Alias is the external name: the explicit tag name, or the derived one
	// (snake_case; kebab-case for header). For a member of a param or body
	// model it is the json name, else the derived one. Empty for depends,
	// security, injected fields and param models.
	Alias string
	// Inject is set for fields injected by type.
	Inject InjectKind
	// IsModel marks a param model: a non-scalar struct with an empty name in
	// a query / header / cookie / form tag.
	IsModel bool
	// Ptr reports a pointer type; IsOpt reports schema.Opt[T].
	Ptr, IsOpt bool
	// Required follows the table of api.md §4.2. Always true for path, never
	// for depends, security and injected fields.
	Required bool
}

// Source returns the field's source tag, SourceNone if it has none.
func (f *Field) Source() Source { return f.Tags.Source.Source }

// Value returns the field's value inside root (a struct value), following
// Index through embedded structs. A nil embedded pointer on the way is
// allocated when alloc is true; otherwise ok is false. root must be addressable
// for alloc to work and for the result to be settable.
func (f *Field) Value(root reflect.Value, alloc bool) (v reflect.Value, ok bool) {
	v = root
	for _, i := range f.Index {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !alloc {
					return reflect.Value{}, false
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v, true
}

// FieldError is a definition error attached to one field.
type FieldError struct {
	// Type is the struct type being analysed.
	Type reflect.Type
	// Field is the Go field name; empty for type-level errors.
	Field string
	Err   error
}

func (e *FieldError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%v: %v", e.Type, e.Err)
	}
	return fmt.Sprintf("%v.%s: %v", e.Type, e.Field, e.Err)
}

// Unwrap returns the underlying error.
func (e *FieldError) Unwrap() error { return e.Err }

// Plan is the analysed form of an input struct: its parameter, dependency and
// injected fields in declaration order, with untagged embedded structs
// flattened. Fields without a source tag and not of an injection type are not
// part of the plan: the framework never sets them (api.md §4.1).
type Plan struct {
	Type   reflect.Type
	Fields []Field
	// ArgFields are the exported fields that have an arg or a pb tag (other than "-") and
	// no source tag: the arguments of a GraphQL resolver or the fields of a gRPC request
	// message (docs/design/graphql.md §8.2.6, grpc.md §9.4). REST never sets them and they
	// are not in Fields; a constraint tag on them is not an error here. The caller rejects
	// them where an argument has no meaning (a REST route, a provider).
	ArgFields []ArgField
}

// ArgField is a field of an input struct that is an argument of an extension (GraphQL,
// gRPC) and has no REST source tag.
type ArgField struct {
	// GoName is the Go field name.
	GoName string
	// Index is the field's index path from the input struct.
	Index []int
	// Name is the value of the arg tag, verbatim; HasArg says that the tag is there.
	Name   string
	HasArg bool
	// PB is the value of the pb tag, verbatim; HasPB says that the tag is there.
	PB    string
	HasPB bool
	// MD is the value of the metadata tag, verbatim; HasMD says that the tag is there (a gRPC
	// field that is read from the metadata of the call; docs/design/grpc.md §9.4).
	MD    string
	HasMD bool
}

type planResult struct {
	plan *Plan
	err  error
}

var planCache sync.Map // reflect.Type -> *planResult

// PlanOf returns the Plan of the input struct type t using the default
// options. Results (including errors) are cached per type.
func PlanOf(t reflect.Type) (*Plan, error) {
	if r, ok := planCache.Load(t); ok {
		pr := r.(*planResult)
		return pr.plan, pr.err
	}
	p, err := BuildPlan(t, Options{})
	r, _ := planCache.LoadOrStore(t, &planResult{p, err})
	pr := r.(*planResult)
	return pr.plan, pr.err
}

// BuildPlan analyses the input struct t without caching. All definition
// errors found are returned together (errors.Join of *FieldError), so that
// Build() can report them in one go.
func BuildPlan(t reflect.Type, o Options) (*Plan, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("reflectx: input type %v must be a struct, not %v", t, t.Kind())
	}
	b := &builder{o: o, root: t, visiting: map[reflect.Type]bool{}}
	b.input(t, nil)
	b.fields = b.dedupe(b.fields, func(f *Field) (string, bool) {
		if f.Alias == "" || f.Source() == SourceNone {
			return "", false // injected fields, param models, depends, security
		}
		alias := f.Alias
		if f.Source() == SourceHeader {
			alias = strings.ToLower(alias) // header names are case-insensitive
		}
		return f.Source().String() + ":" + alias, true
	})
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	return &Plan{Type: t, Fields: b.fields, ArgFields: b.args}, nil
}

// NewField analyses one struct field in isolation: the field's tags are parsed
// and its name, source and required-ness are derived exactly as BuildPlan does
// for a field of an input struct (a field without a source tag is analysed as
// a member of a body model). Index is sf.Index. It is how a caller that has a
// single parameter field (for example one scalar with `path:"id" ge:"1"`)
// gets the same Field a plan would contain. Injection types are not
// classified: use Options.Inject on the type first.
func NewField(sf reflect.StructField, o Options) (Field, error) {
	ft, err := ParseFieldTags(string(sf.Tag))
	if err != nil {
		return Field{}, err
	}
	b := &builder{o: o, visiting: map[reflect.Type]bool{}}
	return b.newField(sf, sf.Index, ft)
}

// ModelPlan is the analysed form of a model struct (a body model or a param
// model): its members and its blank-field configuration.
type ModelPlan struct {
	Type   reflect.Type
	Fields []Field
	Config ModelConfig
}

// ModelOf analyses a model struct (a pointer to a struct is dereferenced).
// Members are the exported fields that are not json:"-", with untagged
// embedded structs flattened. A member's Alias is its json name, or the
// derived name: snake_case, and for src == SourceHeader kebab-case
// (FastAPI: convert_underscores). Source tags inside a model are errors.
func ModelOf(t reflect.Type, src Source, o Options) (*ModelPlan, error) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("reflectx: model type %v must be a struct, not %v", t, t.Kind())
	}
	b := &builder{o: o, root: t, visiting: map[reflect.Type]bool{}, header: src == SourceHeader}
	cfg := b.model(t, nil)
	b.fields = b.dedupe(b.fields, func(f *Field) (string, bool) { return strings.ToLower(f.Alias), f.Alias != "" })
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	return &ModelPlan{Type: t, Fields: b.fields, Config: cfg}, nil
}

type builder struct {
	o        Options
	root     reflect.Type
	header   bool
	visiting map[reflect.Type]bool
	fields   []Field
	args     []ArgField
	errs     []error
}

// dedupe resolves fields that claim the same external name. A field at a
// shallower depth (an outer struct) hides the same name promoted from an
// embedded struct, as Go's own selector rules do; two fields at the shallowest
// depth are a definition error. key returns the name to compare, or false for
// fields that have none.
func (b *builder) dedupe(fields []Field, key func(*Field) (string, bool)) []Field {
	type group struct {
		depth int
		first string // first field at the shallowest depth
		dup   bool
	}
	groups := map[string]*group{}
	for i := range fields {
		k, ok := key(&fields[i])
		if !ok {
			continue
		}
		d := len(fields[i].Index)
		g := groups[k]
		switch {
		case g == nil:
			groups[k] = &group{depth: d, first: fields[i].GoName}
		case d < g.depth:
			g.depth, g.first, g.dup = d, fields[i].GoName, false
		case d == g.depth:
			if !g.dup {
				g.dup = true
				b.fail(b.root, fields[i].GoName, fmt.Errorf("duplicate name %q: also used by field %s", fields[i].Alias, g.first))
			}
		}
	}
	out := fields[:0:0]
	for i := range fields {
		k, ok := key(&fields[i])
		if ok {
			if g := groups[k]; len(fields[i].Index) != g.depth || g.dup {
				continue
			}
		}
		out = append(out, fields[i])
	}
	return out
}

func (b *builder) fail(t reflect.Type, field string, err error) {
	b.errs = append(b.errs, &FieldError{Type: t, Field: field, Err: err})
}

func childIndex(prefix []int, i int) []int {
	idx := make([]int, len(prefix)+1)
	copy(idx, prefix)
	idx[len(prefix)] = i
	return idx
}

// structOf returns the struct type behind t or *t, or nil.
func structOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return t
	}
	return nil
}

// embedOK reports whether an embedded field can be flattened: an embedded
// pointer needs to be allocatable through reflect, which requires an exported
// type name.
func embedOK(sf reflect.StructField) error {
	if sf.Type.Kind() == reflect.Pointer && !sf.IsExported() {
		return fmt.Errorf("embedded pointer to unexported type %v cannot be allocated; export the type or embed it by value", sf.Type.Elem())
	}
	return nil
}

func (b *builder) input(t reflect.Type, prefix []int) {
	if b.visiting[t] {
		return
	}
	b.visiting[t] = true
	defer delete(b.visiting, t)
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Name == "_" {
			continue
		}
		ft, err := ParseFieldTags(string(sf.Tag))
		if err != nil {
			b.fail(b.root, sf.Name, err)
			continue
		}
		idx := childIndex(prefix, i)
		if ft.Source.Source != SourceNone {
			if !sf.IsExported() {
				b.fail(b.root, sf.Name, fmt.Errorf("%s tag on an unexported field cannot be set", ft.Source.Source))
				continue
			}
			f, err := b.newField(sf, idx, ft)
			if err != nil {
				b.fail(b.root, sf.Name, err)
				continue
			}
			b.fields = append(b.fields, f)
			continue
		}
		arg, isArg := argTagOf(sf)
		if ft.FirstConstraintTag != "" && sf.IsExported() && !isArg.any() {
			b.fail(b.root, sf.Name, fmt.Errorf(
				"tag %q on a field with no source tag has no effect; add one of path, query, header, cookie, body, form, file, depends or security (did you forget `query:\"...\"`?)",
				ft.FirstConstraintTag))
			continue
		}
		if k := b.o.inject(sf.Type); k != InjectNone {
			if sf.IsExported() {
				b.fields = append(b.fields, Field{
					GoName: sf.Name, Index: idx, Type: sf.Type, Tags: ft, Inject: k,
					Ptr: sf.Type.Kind() == reflect.Pointer,
				})
			}
			continue
		}
		if isArg.any() && sf.IsExported() {
			// An argument of GraphQL / gRPC: one field, even if it is an embedded struct.
			b.args = append(b.args, ArgField{GoName: sf.Name, Index: idx, Name: arg.arg, HasArg: isArg.arg, PB: arg.pb, HasPB: isArg.pb, MD: arg.md, HasMD: isArg.md})
			continue
		}
		if sf.Anonymous {
			if st := structOf(sf.Type); st != nil && !b.o.isUnion(st) {
				if err := embedOK(sf); err != nil {
					b.fail(b.root, sf.Name, err)
					continue
				}
				b.input(st, idx)
			}
		}
	}
}

// argTags are the values of the argument tags of a field, and which of them are there.
type argTags struct{ arg, pb, md string }

// argPresence says which argument tags a field has.
type argPresence struct{ arg, pb, md bool }

func (p argPresence) any() bool { return p.arg || p.pb || p.md }

// argTagOf returns the values of sf's arg, pb and metadata tags and which of them make the
// field an argument: a tag with a value other than "-" (arg:"-" and pb:"-" keep a REST-only
// field out of the arguments and say nothing else; the empty tag is reported by the extension;
// the metadata tag has no "-").
func argTagOf(sf reflect.StructField) (argTags, argPresence) {
	var v argTags
	var p argPresence
	if t, ok := sf.Tag.Lookup("arg"); ok && t != "-" {
		v.arg, p.arg = t, true
	}
	if t, ok := sf.Tag.Lookup("pb"); ok && t != "-" {
		v.pb, p.pb = t, true
	}
	if t, ok := sf.Tag.Lookup("metadata"); ok {
		v.md, p.md = t, true
	}
	return v, p
}

// model collects the members of t and returns its model configuration: the
// blank-field settings of t itself override those inherited from embedded
// structs (pydantic: a subclass's model_config overrides its parent's), while
// the same key set by two sibling embedded structs is a conflict.
func (b *builder) model(t reflect.Type, prefix []int) ModelConfig {
	if b.visiting[t] {
		return ModelConfig{}
	}
	b.visiting[t] = true
	defer delete(b.visiting, t)
	var own, embedded ModelConfig
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Name == "_" {
			mc, err := ParseModelConfig(string(sf.Tag))
			if err == nil {
				err = own.merge(mc)
			}
			if err != nil {
				b.fail(b.root, "_", err)
			}
			continue
		}
		ft, err := ParseFieldTags(string(sf.Tag))
		if err != nil {
			b.fail(b.root, sf.Name, err)
			continue
		}
		if ft.Source.Source != SourceNone {
			b.fail(b.root, sf.Name, fmt.Errorf("source tag %q is not allowed on a member of a model", ft.Source.Source))
			continue
		}
		if ft.JSON.Skip {
			continue
		}
		idx := childIndex(prefix, i)
		if sf.Anonymous && ft.JSON.Name == "" {
			if st := structOf(sf.Type); st != nil && !b.o.isUnion(st) {
				if err := embedOK(sf); err != nil {
					b.fail(b.root, sf.Name, err)
					continue
				}
				if err := embedded.merge(b.model(st, idx)); err != nil {
					b.fail(b.root, sf.Name, fmt.Errorf("embedded models conflict: %w", err))
				}
				continue
			}
		}
		if !sf.IsExported() {
			continue
		}
		f, err := b.newField(sf, idx, ft)
		if err != nil {
			b.fail(b.root, sf.Name, err)
			continue
		}
		b.fields = append(b.fields, f)
	}
	return embedded.override(own)
}

var textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()

// isParamModelType reports whether t (or *t) is a struct that is not a scalar:
// not Opt[T] and not a TextUnmarshaler such as time.Time.
func (b *builder) isParamModelType(t reflect.Type) bool {
	st := structOf(t)
	if st == nil || b.o.isOpt(st) || b.o.isUnion(st) {
		return false
	}
	return !reflect.PointerTo(st).Implements(textUnmarshaler)
}

func (b *builder) newField(sf reflect.StructField, idx []int, ft FieldTags) (Field, error) {
	f := Field{
		GoName: sf.Name, Index: idx, Type: sf.Type, Tags: ft,
		Ptr: sf.Type.Kind() == reflect.Pointer, IsOpt: b.o.isOpt(sf.Type),
	}
	src := ft.Source.Source
	name := ft.Source.Name
	hasDefault := ft.Meta.Default != nil

	derive := func() string {
		if src == SourceHeader || (src == SourceNone && b.header) {
			return KebabCase(sf.Name)
		}
		return SnakeCase(sf.Name)
	}

	switch src {
	case SourceNone: // member of a model
		switch {
		case ft.JSON.Name != "":
			f.Alias = ft.JSON.Name
		case b.header:
			f.Alias = KebabCase(sf.Name)
		default:
			f.Alias = SnakeCase(sf.Name)
		}
	case SourceQuery, SourceHeader, SourceCookie, SourceForm:
		isModel := b.isParamModelType(sf.Type)
		switch {
		case isModel && name == "":
			f.IsModel = true
		case isModel:
			return f, fmt.Errorf("%s tag of a param model (struct) must have an empty name, got %q", src, name)
		case name != "":
			f.Alias = name
		default:
			f.Alias = derive()
		}
	case SourcePath:
		if b.isParamModelType(sf.Type) {
			return f, errors.New("path parameter cannot be a struct")
		}
		if f.Ptr || f.IsOpt {
			return f, errors.New("path parameter is always required: it cannot be a pointer or Opt")
		}
		if hasDefault {
			return f, errors.New("path parameter is always required: it cannot have a default")
		}
		f.Alias = pick(name, derive)
	case SourceBody, SourceFile:
		f.Alias = pick(name, derive)
	}

	if ft.Meta.Required && !f.Ptr && !f.IsOpt {
		return f, errors.New("required has no effect on a non-pointer, non-Opt field (it is already required unless it has a default)")
	}
	switch {
	case src == SourcePath:
		f.Required = true
	case src == SourceDepends || src == SourceSecurity:
		f.Required = false
	case f.Ptr || f.IsOpt:
		f.Required = ft.Meta.Required
	default:
		f.Required = !hasDefault
	}
	return f, nil
}

func pick(name string, derive func() string) string {
	if name != "" {
		return name
	}
	return derive()
}
