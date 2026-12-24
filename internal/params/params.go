package params

import (
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The Dependant of an input struct (FastAPI: fastapi.dependencies.models.Dependant
// as built by get_dependant and analyze_param).
//
// An input struct plays the role of an endpoint signature: its tagged fields are
// the parameters (docs/design/api.md §4). The analysis runs once per struct type
// and produces a dependant that holds, for every field, everything the later
// stages need and nothing they would have to rediscover with reflection:
//
//   - the extraction code (P2-06, P2-07) reads the parameter lists: source, name,
//     compiled type node, required, default, how many values it takes and which
//     one it uses, and where in the struct the value goes (slot);
//   - the OpenAPI generator (P4-02) reads the same lists, with the metadata;
//   - the DI resolver (P3) reads deps, injects and the hooks.
//
// Dependant is an internal contract between those
// stages. Sub-dependencies are only recorded (DepRef); resolving them is P3.

// pickRule says which of several values of one name a scalar parameter uses.
type pickRule uint8

const (
	// pickSingle: there is one value (a path parameter, a cookie).
	pickSingle pickRule = iota
	// pickFirst: the first value (a header; Starlette Headers.get).
	pickFirst
	// pickLast: the last value (a query or form key; Starlette QueryParams.get /
	// FormData.get return the last one).
	pickLast
)

func (r pickRule) String() string {
	switch r {
	case pickSingle:
		return "single"
	case pickFirst:
		return "first"
	case pickLast:
		return "last"
	}
	return fmt.Sprintf("pickRule(%d)", r)
}

// fileKind is the Go type of a file parameter.
type fileKind uint8

const (
	// fileNone: not a file parameter.
	fileNone fileKind = iota
	// fileUpload is *UploadFile (FastAPI: UploadFile).
	fileUpload
	// fileUploads is []*UploadFile (FastAPI: list[UploadFile]).
	fileUploads
	// fileBytes is []byte (FastAPI: bytes = File()): the file's contents.
	fileBytes
	// fileBytesList is [][]byte (FastAPI: list[bytes] = File()).
	fileBytesList
)

func (k fileKind) String() string {
	switch k {
	case fileNone:
		return "none"
	case fileUpload:
		return "upload"
	case fileUploads:
		return "uploads"
	case fileBytes:
		return "bytes"
	case fileBytesList:
		return "bytes-list"
	}
	return fmt.Sprintf("fileKind(%d)", k)
}

// slot is the compiled place of a field inside the input struct: the index path
// through embedded structs. It is how the hot path writes a value without
// looking at tags or names.
type slot struct{ index []int }

// of returns the field's value inside root, which must be an addressable struct
// value. A nil embedded pointer on the way is allocated.
func (s slot) of(root reflect.Value) reflect.Value {
	if len(s.index) == 1 {
		return root.Field(s.index[0])
	}
	// The same walk as reflectx.Field.Value(root, true), without allocating a Field.
	v := root
	for _, i := range s.index {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v
}

// Param is one parameter: a path, query, header, cookie, body, form or file
// field of an input struct (FastAPI: a ModelField with a Param or Body
// FieldInfo), or a member of a param model.
type Param struct {
	// goName is the Go field name.
	goName string
	slot
	// Source is the tag key: SourcePath, SourceQuery, SourceHeader,
	// SourceCookie, SourceBody, SourceForm or SourceFile.
	Source schema.Source
	// Alias is the external name: the name in the tag or the derived one
	// (snake_case; kebab-case for a header). Empty for a param model.
	Alias string
	// typ is the compiled type node with the field's constraint tags applied.
	// For a param model it is the model's struct node. Nil for a file parameter
	// of UploadFile type.
	typ *schema.Type
	// goType is the declared Go type of the field.
	goType reflect.Type
	// required follows docs/design/api.md §4.2.
	required bool
	// multi: the parameter takes every value of the name (a slice or array
	// after pointers and Opt are removed; FastAPI: is_sequence_field).
	multi bool
	// pick is the value rule of a scalar parameter.
	pick pickRule
	// meta holds default, title, description, examples, format, deprecated and
	// hidden.
	meta reflectx.Meta
	// embed is the `embed` option of a body tag (FastAPI: Body(embed=True)).
	embed bool
	// file is the kind of a file parameter.
	file fileKind
	// Model is set for a param model (a struct under query:"", header:"",
	// cookie:"" or form:"").
	Model *paramModel
	// Desc names the field in messages: `GetItemIn.ItemID (path "item_id")`.
	Desc string
	// bind is what the request binder compiled for the parameter (bind.go); nil
	// until Dependant.Prepare has run.
	bind *paramBind
	// parent is the param model a member belongs to; nil for any other parameter.
	// The OpenAPI generator reads it (see openapi.go).
	parent *Param
}

// hasDefault reports whether a default tag is present.
func (p *Param) hasDefault() bool { return p.meta.Default != nil }

// inSchema reports whether the parameter is documented (FastAPI:
// include_in_schema).
func (p *Param) inSchema() bool { return !p.meta.Hidden }

// paramModel is a struct used as a group of query, header, cookie or form
// parameters (FastAPI: a BaseModel annotated as Query(), Header(), ...). Its
// members are looked up by their own names; what the request has besides them
// is the model's extras.
type paramModel struct {
	// typ is the struct node (CompileWith(struct, source)).
	typ *schema.Type
	// goType is the struct type (a pointer is removed).
	goType reflect.Type
	// ptr: the field is *Model, so it is nil when none of the members is present.
	ptr bool
	// extra is the model's extra="forbid|allow|ignore".
	extra reflectx.ExtraMode
	// members are the model's fields as parameters, in declaration order. The
	// slot of a member addresses the field inside the model struct.
	members []*Param
	// branches are the models of a union of form models (Union2[A, B] under form:""
	// and an optional discriminator): typ is then the union node (or a pointer to
	// it), members is empty, and each branch is a model of its own that reads the
	// fields that are its own from the same form.
	branches []*paramModel
	// names are, for a branch, the request names of its members (see paramBind.names).
	names []string
}

// Injection is a field that receives a framework value by its type.
type Injection struct {
	GoName string
	slot
	Kind reflectx.InjectKind
	typ  reflect.Type
}

// DepRef is a `depends` or `security` field: a sub-dependency. P3 resolves it;
// P2-05 only records what the tag says.
type DepRef struct {
	GoName string
	slot
	// Typ is the Go type of the field, the key of the dependency.
	Typ reflect.Type
	// security is true for a security tag.
	security bool
	// Scopes are the OAuth2 scopes of a security tag.
	Scopes []string
	// Opts are the options of the tag (nocache, scope=, max_concurrency=).
	Opts reflectx.DepOptions
	Desc string
}

// Dependant is the analysis of one input struct type (FastAPI: Dependant). It is
// immutable and shared by every route that uses the type.
type Dependant struct {
	// Typ is the analysed struct type.
	Typ reflect.Type
	// Path, Query, Header, Cookie and Body hold the parameters in declaration
	// order. Body holds the body, form and file parameters together, as FastAPI's
	// body_params does; use the source to tell them apart. A param model is one
	// entry (see Flat).
	Path, Query, Header, Cookie, Body []*Param
	// Injects are the fields that receive the Request, Response and so on.
	Injects []Injection
	// Deps are the sub-dependencies, in declaration order.
	Deps []*DepRef
	// HasResolve and HasCleanup: the struct (as a pointer) implements ResolveHook
	// and CleanupHook.
	HasResolve, HasCleanup bool
	// ArgFields are the fields with an arg or pb tag and no source tag: the arguments of a
	// GraphQL resolver or the fields of a gRPC request message, which the extension binds
	// itself (docs/design/graphql.md §8.2.6, grpc.md §9.4). They are not parameters: the
	// binder never touches them, and they are not in the OpenAPI input. Where an argument
	// has no meaning (a REST route, a provider, a struct dependency) the caller rejects
	// them with ArgFieldsError.
	ArgFields []reflectx.ArgField

	// The request binder's compiled form (bind.go), built once by prepare.
	prep    sync.Once
	prepErr error
	// embed is ShouldEmbedBody(body); media is BodyMediaOf(body).
	embed bool
	media BodyMedia
}

// FlatParams is the dependant's path, query, header and cookie parameters with
// every param model replaced by its members (FastAPI: get_flat_params /
// _get_flat_fields_from_params). The body list is unchanged: a form model stays
// whole, because ShouldEmbedBody and the form extraction work on the model. Once
// sub-dependencies are analysed (P3), flat also gathers theirs.
type FlatParams struct {
	Path, Query, Header, Cookie, Body []*Param
}

// Flat returns the flattened parameters.
func (d *Dependant) Flat() FlatParams {
	return FlatParams{
		Path:   flattenModels(d.Path),
		Query:  flattenModels(d.Query),
		Header: flattenModels(d.Header),
		Cookie: flattenModels(d.Cookie),
		Body:   d.Body, // form models stay whole: ShouldEmbedBody looks at them
	}
}

// NonPathParams returns the top-level query, form, file and body parameters that
// have a name of their own (a param model has none).
func (d *Dependant) NonPathParams() (out []*Param) {
	for _, list := range [][]*Param{d.Query, d.Body} {
		for _, p := range list {
			if p.Model == nil {
				out = append(out, p)
			}
		}
	}
	return out
}

func flattenModels(ps []*Param) []*Param {
	out := make([]*Param, 0, len(ps))
	for _, p := range ps {
		if p.Model != nil {
			out = append(out, p.Model.members...)
			continue
		}
		out = append(out, p)
	}
	return out
}

// dependantResult is a cached analysis, a success or the error.
type dependantResult struct {
	dep *Dependant
	err error
}

// dependantCache caches DependantOf by struct type. Like reflectx's plan cache it
// is a pure function of the type, so sharing it between Apps cannot make tests
// interfere.
var dependantCache sync.Map // reflect.Type -> *dependantResult

// DependantOf returns the dependant of the input struct type t. Every definition
// error found is returned together (an errors.Join of one error per problem),
// each naming its field. The result, including an error, is cached.
func DependantOf(t reflect.Type) (*Dependant, error) {
	if r, ok := dependantCache.Load(t); ok {
		res := r.(*dependantResult)
		return res.dep, res.err
	}
	d, err := analyzeInput(t)
	r, _ := dependantCache.LoadOrStore(t, &dependantResult{d, err})
	res := r.(*dependantResult)
	return res.dep, res.err
}

var (
	resolveHookType = reflect.TypeFor[di.ResolveHook]()
	cleanupHookType = reflect.TypeFor[di.CleanupHook]()
)

// analyzer carries the state of one analysis.
type analyzer struct {
	t     reflect.Type
	label string
	d     *Dependant
	errs  []error
}

// TypeLabel is the short name of a type in messages: "GetItemIn" (no package),
// or "struct" for an anonymous struct.
func TypeLabel(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Name() != "" {
		return t.Name()
	}
	if t.Kind() == reflect.Struct {
		return "struct"
	}
	return reflectx.TypeString(t)
}

// fieldDesc names a field with its tag: `GetItemIn.ItemID (path "item_id")`.
func fieldDesc(label, goName string, src schema.Source, alias string) string {
	if src == schema.SourceNone {
		return label + "." + goName
	}
	return fmt.Sprintf("%s.%s (%s %q)", label, goName, src, alias)
}

func (a *analyzer) failf(desc, format string, args ...any) {
	a.errs = append(a.errs, fmt.Errorf("%s: %s", desc, fmt.Sprintf(format, args...)))
}

// analyzeInput analyses the struct type t (FastAPI: get_dependant).
func analyzeInput(t reflect.Type) (*Dependant, error) {
	a := &analyzer{t: t, label: TypeLabel(t), d: &Dependant{Typ: t}}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input type %s must be a struct (use struct{} for a handler without input)", reflectx.TypeString(t))
	}
	plan, err := reflectx.PlanOf(t)
	if err != nil {
		return nil, a.fromReflectx(err)
	}
	pt := reflect.PointerTo(t)
	a.d.HasResolve = pt.Implements(resolveHookType)
	a.d.HasCleanup = pt.Implements(cleanupHookType)

	for i := range plan.Fields {
		f := &plan.Fields[i]
		switch {
		case f.Inject != reflectx.InjectNone:
			a.d.Injects = append(a.d.Injects, Injection{
				GoName: f.GoName, slot: slot{f.Index}, Kind: f.Inject, typ: f.Type,
			})
		case f.Source() == reflectx.SourceDepends || f.Source() == reflectx.SourceSecurity:
			a.d.Deps = append(a.d.Deps, &DepRef{
				GoName: f.GoName, slot: slot{f.Index}, Typ: f.Type,
				security: f.Source() == reflectx.SourceSecurity,
				Scopes:   f.Tags.Source.Scopes, Opts: f.Tags.Source.Dep,
				Desc: fieldDesc(a.label, f.GoName, f.Source(), ""),
			})
		default:
			a.param(f)
		}
	}
	a.d.ArgFields = plan.ArgFields
	a.checkNames()
	a.checkBodyKinds()
	if len(a.errs) > 0 {
		return nil, errors.Join(a.errs...)
	}
	return a.d, nil
}

// Without returns the analysis of the same type without the parameters (path, query, header,
// cookie, body, form and file) of the top-level fields for which drop returns true: the
// binder does not bind them and nobody checks them (docs/design/grpc.md §9.2.3: the fields
// that the gRPC caller owns). The injections and sub-dependencies are kept, and so is d
// itself, when nothing is dropped; d is not changed. The parameters are shared with d, so d
// is prepared first (see Prepare) and the error of that is returned.
func (d *Dependant) Without(drop func(reflect.StructField) bool) (*Dependant, error) {
	if err := d.Prepare(); err != nil {
		return nil, err
	}
	filter := func(list []*Param) []*Param {
		var out []*Param
		cut := false
		for _, p := range list {
			if len(p.index) > 0 && drop(d.Typ.Field(p.index[0])) {
				cut = true
				continue
			}
			out = append(out, p)
		}
		if !cut {
			return list
		}
		return out
	}
	nd := &Dependant{
		Typ: d.Typ, Injects: d.Injects, Deps: d.Deps,
		HasResolve: d.HasResolve, HasCleanup: d.HasCleanup, ArgFields: d.ArgFields,
	}
	nd.Path, nd.Query, nd.Header = filter(d.Path), filter(d.Query), filter(d.Header)
	nd.Cookie, nd.Body = filter(d.Cookie), filter(d.Body)
	if len(nd.Path) == len(d.Path) && len(nd.Query) == len(d.Query) && len(nd.Header) == len(d.Header) &&
		len(nd.Cookie) == len(d.Cookie) && len(nd.Body) == len(d.Body) {
		return d, nil
	}
	// The parameters were prepared with d; only what depends on the whole list is made again.
	nd.prep.Do(func() {
		nd.media = BodyMediaOf(nd.Body)
		nd.embed = ShouldEmbedBody(nd.Body)
	})
	return nd, nil
}

// ArgFieldsError reports the argument fields (ArgFields) as definition errors, one per
// field, or returns nil if there are none. A REST route, a provider's input and a struct
// dependency call it: the arg, pb and metadata tags are read by the GraphQL and gRPC extensions only,
// so a field that has one and no source tag would stay at its zero value. An extension's own
// input struct does not call it.
func (d *Dependant) ArgFieldsError() error {
	if len(d.ArgFields) == 0 {
		return nil
	}
	label := TypeLabel(d.Typ)
	errs := make([]error, 0, len(d.ArgFields))
	for _, f := range d.ArgFields {
		var tags, which string
		switch {
		case f.HasMD:
			tags, which = fmt.Sprintf("metadata:%q", f.MD), "the metadata tag is"
		case f.HasArg && f.HasPB:
			tags, which = fmt.Sprintf("arg:%q pb:%q", f.Name, f.PB), "the arg and pb tags are"
		case f.HasPB:
			tags, which = fmt.Sprintf("pb:%q", f.PB), "the pb tag is"
		default:
			tags, which = fmt.Sprintf("arg:%q", f.Name), "the arg tag is"
		}
		errs = append(errs, fmt.Errorf(
			"%s.%s (%s): %s only valid in GraphQL and gRPC inputs, a REST handler, provider or dependency never sets it; "+
				"add a source tag (path, query, header, cookie, body, form or file) next to it to share the field with REST, or remove the field from this input",
			label, f.GoName, tags, which))
	}
	return errors.Join(errs...)
}

// fromReflectx rewrites the field errors of the tag analysis in the form of this
// package's messages: `GetItemIn.ItemID (path "item_id"): ...`.
func (a *analyzer) fromReflectx(err error) error {
	var out []error
	for _, e := range FlattenErrors(nil, err) {
		var fe *reflectx.FieldError
		if !errors.As(e, &fe) {
			out = append(out, e)
			continue
		}
		if fe.Field == "" {
			out = append(out, fmt.Errorf("%s: %w", a.label, fe.Err))
			continue
		}
		out = append(out, fmt.Errorf("%s: %w", a.describeByName(fe.Field), fe.Err))
	}
	return errors.Join(out...)
}

// describeByName is fieldDesc for a field known by its Go name, best effort: the
// tag is parsed again to name the source and the alias.
func (a *analyzer) describeByName(goName string) string {
	sf, ok := a.t.FieldByName(goName)
	if !ok {
		return a.label + "." + goName
	}
	ft, err := reflectx.ParseFieldTags(string(sf.Tag))
	if err != nil || ft.Source.Source == reflectx.SourceNone {
		return a.label + "." + goName
	}
	return fieldDesc(a.label, goName, ft.Source.Source, ft.Source.Name)
}

// param analyses one field with a parameter source tag and adds it to the
// dependant (FastAPI: analyze_param + add_param_to_fields).
func (a *analyzer) param(f *reflectx.Field) {
	src := f.Source()
	desc := fieldDesc(a.label, f.GoName, src, f.Alias)
	p := &Param{
		goName: f.GoName, slot: slot{f.Index}, Source: src, Alias: f.Alias,
		goType: f.Type, required: f.Required, meta: f.Tags.Meta,
		embed: f.Tags.Source.Embed, Desc: desc,
	}
	sf := a.t.FieldByIndex(f.Index)

	if src == reflectx.SourceFile {
		if !a.fileParam(p, f, sf) {
			return
		}
		a.d.Body = append(a.d.Body, p)
		return
	}

	fld, err := schema.CompileField(sf)
	if err != nil {
		a.failf(desc, "%v", err)
		return
	}
	p.typ = fld.Type
	p.required = fld.Required
	p.multi, p.pick = valueRule(src, p.typ)

	// A form field with an empty name whose type is a union of models: a form model
	// that is one of several (FastAPI 0.168: Form(discriminator=...) on A | B).
	if src == reflectx.SourceForm && !f.IsModel && f.Tags.Source.Name == "" {
		if models := formUnionModels(p.typ); models != nil {
			if !a.formUnion(p, f, models) {
				return
			}
			a.d.Body = append(a.d.Body, p)
			return
		}
	}

	switch src {
	case reflectx.SourcePath:
		if shapeOf(p.typ) != shapeScalar {
			a.failf(desc, "path parameter must be a scalar, not %s (FastAPI: \"Path params must be of one of the supported types\")", reflectx.TypeString(f.Type))
			return
		}
	case reflectx.SourceQuery, reflectx.SourceHeader, reflectx.SourceForm:
		if f.IsModel {
			break
		}
		if shapeOf(p.typ) == shapeComplex {
			a.failf(desc, "%s parameter must be a scalar, a list of scalars or a struct (param model), not %s", src, reflectx.TypeString(f.Type))
			return
		}
	case reflectx.SourceCookie:
		if f.IsModel {
			break
		}
		switch shapeOf(p.typ) {
		case shapeSeq:
			a.failf(desc, "cookie parameter must be a scalar or a struct (param model); a list is not supported because a cookie has one value (FastAPI reads it as a single string), not %s", reflectx.TypeString(f.Type))
			return
		case shapeComplex:
			a.failf(desc, "cookie parameter must be a scalar or a struct (param model), not %s", reflectx.TypeString(f.Type))
			return
		}
	}

	if f.IsModel {
		if !a.paramModel(p, f, fld) {
			return
		}
	} else if src != reflectx.SourceBody {
		a.checkStringSource(desc, p)
	}

	switch src {
	case reflectx.SourcePath:
		a.d.Path = append(a.d.Path, p)
	case reflectx.SourceQuery:
		a.d.Query = append(a.d.Query, p)
	case reflectx.SourceHeader:
		a.d.Header = append(a.d.Header, p)
	case reflectx.SourceCookie:
		a.d.Cookie = append(a.d.Cookie, p)
	default: // body, form
		a.d.Body = append(a.d.Body, p)
	}
}

// valueRule returns how many values a parameter takes and which one a scalar
// uses (api.md §2.2: the header takes the first value; query and form the last).
func valueRule(src schema.Source, typ *schema.Type) (multi bool, pick pickRule) {
	// A JSON body value is one value whatever its type; only the text sources
	// take repeated keys.
	multi = src != schema.SourceBody && shapeOf(typ) == shapeSeq
	switch src {
	case reflectx.SourceHeader:
		pick = pickFirst
	case reflectx.SourceQuery, reflectx.SourceForm:
		pick = pickLast
	}
	return multi, pick
}

// checkStringSource applies the checks of a value that arrives as text (path,
// query, header, cookie, form): the enum tag (a pydantic Literal) of a non-string
// type can never match (decision D-047), and a default must convert.
func (a *analyzer) checkStringSource(desc string, p *Param) {
	if p.typ == nil {
		return
	}
	if p.typ.LiteralNeverMatchesString() {
		a.failf(desc, "the enum tag on %s never matches: a %s value is text, and pydantic's Literal[1] rejects \"1\" (literal_error); use a string type or a named type implementing schema.Enum",
			reflectx.TypeString(p.goType), p.Source)
		return
	}
	a.checkDefault(desc, p)
}

// checkDefault verifies, at Build time, that the default tag of a text source
// converts to the field's type. A composite default is JSON. (A default of a
// body field is checked by the body decoder.)
func (a *analyzer) checkDefault(desc string, p *Param) {
	def := p.meta.Default
	if def == nil || p.typ == nil {
		return
	}
	switch shapeOf(p.typ) {
	case shapeSeq:
		if !validJSONArray(*def) {
			a.failf(desc, "default %q must be a JSON array for a list parameter", *def)
			return
		}
		a.checkListDefault(desc, p, *def)
	case shapeScalar:
		dst := reflect.New(p.typ.GoType).Elem()
		if d := p.typ.SetFromString(dst, *def); d != nil {
			a.failf(desc, "default %q is not a valid value: %s", *def, d.Msg)
		}
	}
}

// checkListDefault decodes the JSON default of a list parameter with the type's
// decoder, so that a wrong element (`[]int` with default `["x"]`) is a Build error.
func (a *analyzer) checkListDefault(desc string, p *Param, def string) {
	dec, err := p.typ.Decoder()
	if err != nil {
		a.failf(desc, "cannot check default %q: %v", def, err)
		return
	}
	v, err := schema.ParseJSON([]byte(def))
	if err != nil {
		a.failf(desc, "default %q is not valid JSON: %v", def, err)
		return
	}
	if errs := dec.Decode(reflect.New(p.typ.GoType).Elem(), v, nil); len(errs) > 0 {
		a.failf(desc, "default %q is not a valid value: %s (at %v)", def, errs[0].Msg, errs[0].Loc)
	}
}

// InjectDesc names the injected field in of the input struct d in messages
// ("GetItemIn.Req").
func InjectDesc(d *Dependant, in Injection) string {
	return fmt.Sprintf("%s.%s", TypeLabel(d.Typ), in.GoName)
}
