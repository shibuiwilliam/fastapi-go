package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The OpenAPI generator (FastAPI: fastapi/openapi/utils.py get_openapi and
// get_openapi_path).
//
// Generation has two phases because of the contract of schema.SchemaGenerator: every Add
// comes before Definitions, and the roots are read and changed only after it.
//
//  1. plan: for every documented route, compile its dependency graph and Add the schema
//     of every parameter, the body, the response model and the models of the additional
//     responses (FastAPI: get_fields_from_routes + get_definitions);
//  2. build: take Definitions, then assemble the operations as raw ordered dicts in the
//     insertion order of FastAPI's code and hand the tree to openapi.DocumentFromMap,
//     which applies the pydantic OpenAPI model like FastAPI's final OpenAPI(**output):
//     typed objects get the model's key order and float keywords, a path item with a
//     parameters list stays as FastAPI wrote it.

// oaKey identifies a parameter in the de-duplication.
type oaKey struct{ in, name string }

// oaHooks are the steps of the generator that a test may replace to break it on purpose
// (export_openapi_test.go), to show that the golden comparison notices when the
// generator goes wrong. Production code runs the defaults.
type oaHooks struct {
	// sortSchemas orders components.schemas (FastAPI: sorted(definitions)).
	sortSchemas func(defs *schema.Object)
	// dedup is the de-duplication of the parameters by (in, name); required holds the
	// required ones, which win over an optional one of the same key.
	dedup func(list []*rawMap, keys []oaKey, required []*rawMap) []any
	// want422 decides whether an operation gets the default 422 response, given
	// whether it has parameters or a body and the responses it already has.
	want422 func(hasInput bool, res *rawMap) bool
	// bodyModel says whether the body parameters are put in a Body_ model, given what
	// _should_embed_body_fields decided.
	bodyModel func(embed bool) bool
	// mergeResponse is deep_dict_update of an additional response into the response
	// that exists.
	mergeResponse func(dst, src *rawMap)
	// callbacks says whether the callback routers of a route are documented.
	callbacks func() bool
}

func defaultOAHooks() oaHooks {
	return oaHooks{
		sortSchemas:   func(defs *schema.Object) { defs.SortKeys() },
		dedup:         oaDedup,
		want422:       oaWant422,
		bodyModel:     func(embed bool) bool { return embed },
		mergeResponse: deepUpdate,
		callbacks:     func() bool { return true },
	}
}

// oaWant422 is FastAPI's condition of the default 422: the route has a parameter or a
// body, and no 422, 4XX or default response.
func oaWant422(hasInput bool, res *rawMap) bool {
	if !hasInput {
		return false
	}
	for _, k := range []string{"422", "4XX", "default"} {
		if _, ok := res.Get(k); ok {
			return false
		}
	}
	return true
}

// oaDedup keeps one parameter per (in, name) at the position of its first occurrence,
// the last definition winning, and then lets a required definition win over an optional
// one (get_openapi_path).
func oaDedup(list []*rawMap, keys []oaKey, required []*rawMap) []any {
	idx := map[oaKey]int{}
	var out []*rawMap
	for i, m := range list {
		if j, ok := idx[keys[i]]; ok {
			out[j] = m
			continue
		}
		idx[keys[i]] = len(out)
		out = append(out, m)
	}
	for _, m := range required {
		name, _ := m.Get("name")
		in, _ := m.Get("in")
		out[idx[oaKey{in.(string), name.(string)}]] = m
	}
	res := make([]any, len(out))
	for i, m := range out {
		res[i] = m
	}
	return res
}

// methods that have a request body in OpenAPI (fastapi.openapi.constants.METHODS_WITH_BODY).
var oaMethodsWithBody = map[string]bool{"GET": true, "HEAD": true, "POST": true, "PUT": true, "DELETE": true, "PATCH": true}

// oaStatusRanges are fastapi.openapi.utils.status_code_ranges.
var oaStatusRanges = map[string]string{
	"1XX": "Information", "2XX": "Success", "3XX": "Redirection", "4XX": "Client Error",
	"5XX": "Server Error", "DEFAULT": "Default Response",
}

// oaParam is one documented parameter of a route.
type oaParam struct {
	p      *params.Param
	parent *params.Param // the param model of a member
	in     string
	root   *schema.Object
}

// oaBody is the request body of a route.
type oaBody struct {
	media    string
	required bool
	root     *schema.Object // the schema root
	// title is set for a field whose schema is titled by FastAPI (a body that is a
	// single field); embedded bodies are references and need none.
	titled bool
	alias  string
	meta   *string
	// examples are the openapi_examples of a body that is a single field.
	examples *openapi.Map[*openapi.Example]
}

// oaAdditional is the model of an additional response.
type oaAdditional struct {
	key  string
	root *schema.Object
}

// oaCallback is one route of a callback router.
type oaCallback struct {
	name, path string
	plan       *oaPlan // nil for a route that is not an operation
}

// oaPlan is what the first phase decides about one route.
type oaPlan struct {
	rr     *resolvedRoute
	hidden bool // include_in_schema is false
	params []oaParam
	// anyParams: the route has a path, query, header or cookie parameter (hidden ones
	// count), which is one of the conditions of the 422 response.
	anyParams bool
	body      *oaBody
	resp      *schema.Object
	respAlias string
	item      *schema.Object // the item of a stream
	addl      []oaAdditional
	callbacks []oaCallback
	hasCbs    bool // the callbacks list is not empty
}

// oaGen is the state of one generation.
type oaGen struct {
	app   *App
	hooks oaHooks
	// err collects errors found while assembling (a value that cannot be encoded).
	err error
	// formFixes are the Body_ models that hold form models, rewritten after Definitions.
	formFixes []*oaFormFix
	sg        *schema.SchemaGenerator
	modeI     schema.Mode // the mode of request schemas
	modeO     schema.Mode // the mode of response schemas
}

// generateOpenAPI generates the document of the app as it is now.
func (a *App) generateOpenAPI() (*openapi.Document, error) {
	return a.generateOpenAPIWith(defaultOAHooks())
}

func (a *App) generateOpenAPIWith(h oaHooks) (*openapi.Document, error) {
	routes, errs, _ := a.resolveAll()
	if len(errs) > 0 {
		return nil, joinBuildErrors(errs)
	}
	g := &oaGen{
		app:   a,
		hooks: h,
		sg:    schema.NewSchemaGenerator(schema.WithRefTemplate("#/components/schemas/{model}"), schema.WithFastAPIBytes()),
		modeI: schema.ModeValidation,
		modeO: schema.ModeSerialization,
	}
	if !a.cfg.separateInputOutputSchemas {
		g.modeO = schema.ModeValidation
	}
	var paths, hooks []*oaPlan
	var errList []error
	for _, rr := range routes {
		if rr.entry.kind != routeAPI {
			continue
		}
		p, err := g.plan(rr, 0)
		if err != nil {
			errList = append(errList, err)
			continue
		}
		if len(rr.routers) > 0 && rr.routers[0] == a.webhooks && a.webhooks != a.router {
			hooks = append(hooks, p)
		} else {
			paths = append(paths, p)
		}
	}
	if len(errList) > 0 {
		return nil, joinBuildErrors(errList)
	}
	defs, err := g.sg.Definitions()
	if err != nil {
		return nil, joinBuildErrors([]error{err})
	}
	for _, fix := range g.formFixes {
		if err := g.applyFormBodySchema(defs, fix); err != nil {
			return nil, joinBuildErrors([]error{err})
		}
	}
	doc, err := g.build(defs, paths, hooks)
	if err == nil && g.err != nil {
		return nil, joinBuildErrors([]error{g.err})
	}
	return doc, err
}

// ---- phase 1: plan -------------------------------------------------------------------

func (g *oaGen) fail(rr *resolvedRoute, err error) error {
	return fmt.Errorf("fastapi: %s: OpenAPI: %w", rr.entry.label(), err)
}

// maxCallbackDepth stops a callback router that documents itself.
const maxCallbackDepth = 16

// plan compiles the route's dependency graph and adds its schemas.
func (g *oaGen) plan(rr *resolvedRoute, depth int) (*oaPlan, error) {
	p := &oaPlan{rr: rr}
	if !rr.includeInSchema() {
		p.hidden = true
		return p, nil
	}
	if err := g.planInput(rr, p); err != nil {
		return nil, err
	}
	if err := g.planOutput(rr, p); err != nil {
		return nil, err
	}
	if err := g.planCallbacks(rr, p, depth); err != nil {
		return nil, err
	}
	return p, nil
}

// graphOf compiles the dependency graph of rr, without the overrides (FastAPI
// documents route.dependant, which dependency_overrides never touch).
func (g *oaGen) graphOf(rr *resolvedRoute) *depgraph.Graph {
	dr := g.app.depRoute(rr)
	dr.Overrides = nil
	gr, _ := depgraph.CompileGraph(dr)
	if gr == nil {
		// An override may be what supplies a type; the check of Build used it.
		gr, _ = depgraph.CompileGraph(g.app.depRoute(rr))
	}
	return gr
}

func (g *oaGen) planInput(rr *resolvedRoute, p *oaPlan) error {
	gr := g.graphOf(rr)
	if gr == nil {
		return nil
	}
	groups := []struct {
		in string
		ps []*params.Param
	}{
		{"path", gr.Params.Path}, {"query", gr.Params.Query}, {"header", gr.Params.Header}, {"cookie", gr.Params.Cookie},
	}
	for _, grp := range groups {
		for _, leaf := range grp.ps {
			p.anyParams = true
			root, err := g.sg.AddField(paramField(leaf), g.modeI)
			if err != nil {
				return g.fail(rr, fmt.Errorf("parameter %q: %w", leaf.Alias, err))
			}
			p.params = append(p.params, oaParam{p: leaf, parent: leaf.Parent(), in: grp.in, root: root})
		}
	}
	return g.planBody(rr, p, gr)
}

// paramField is the schema field of a parameter or body field.
func paramField(p *params.Param) *schema.Field {
	t := p.TypeNode()
	if k := p.FileKind(); k != params.FileNone {
		t = oaFileType(k, !p.IsRequired())
	}
	if p.ModelIsPointer() && t != nil && t.Kind == schema.KindStruct {
		// The node of a param model is the struct; a *Model field accepts null.
		t = &schema.Type{Kind: schema.KindPtr, GoType: reflect.PointerTo(t.GoType), Elem: t}
	}
	return &schema.Field{Name: p.Alias, GoName: p.GoFieldName(), Type: t, Required: p.IsRequired(), Meta: p.Metadata()}
}

// oaUploadFile and oaFileBytes stand for the file types of FastAPI (UploadFile, and
// bytes read with File()) in the schema generator: they only have a JSON Schema.
type (
	oaUploadFile string
	oaFileBytes  string
)

// JSONSchema is UploadFile.__get_pydantic_json_schema__.
func (oaUploadFile) JSONSchema(schema.Mode) map[string]any {
	return map[string]any{"type": "string", "format": "binary", "contentMediaType": "application/octet-stream"}
}

// JSONSchema is the schema of bytes under File(): FastAPI's bytes schema plus the
// format that Swagger UI needs (_add_swagger_ui_file_format).
func (oaFileBytes) JSONSchema(schema.Mode) map[string]any {
	return map[string]any{"type": "string", "contentMediaType": "application/octet-stream", "format": "binary"}
}

// oaFileType returns the compiled type of a file parameter; a failure to compile one of
// these fixed types is a bug.
func oaFileType(k params.FileKind, optional bool) *schema.Type {
	var t reflect.Type
	switch k {
	case params.FileUpload:
		t = reflect.TypeFor[oaUploadFile]()
	case params.FileUploads:
		t = reflect.TypeFor[[]oaUploadFile]()
	case params.FileBytes:
		t = reflect.TypeFor[oaFileBytes]()
	default:
		t = reflect.TypeFor[[]oaFileBytes]()
	}
	if optional {
		t = reflect.PointerTo(t)
	}
	n, err := schema.Compile(t)
	if err != nil {
		panic(fmt.Sprintf("fastapi: OpenAPI: file type %v: %v", t, err))
	}
	return n
}

var oaBodyPlaceholder = reflect.TypeFor[struct{}]()

// oaBodyModelPkg is the module of the Body_ models FastAPI creates (create_model takes
// __module__ from its caller, fastapi/_compat/v2.py). Two such models whose schemas
// differ are told apart by it: fastapi___compat__v2__Body_x__1 (docs/design/schema-naming.md F4).
const oaBodyModelPkg = "fastapi._compat.v2"

// oaBodyName is the name of a body parameter in the Body_ model: its alias, or for a
// param model (which has none) its snake_case field name.
func oaBodyName(p *params.Param) string {
	if p.Alias != "" {
		return p.Alias
	}
	return reflectx.SnakeCase(p.GoFieldName())
}

// oaFormModel reports whether p is a form model (FastAPI: _get_form_models is not empty).
func oaFormModel(p *params.Param) bool { return p.IsModel() && p.Source == schema.SourceForm }

// oaFormFix is the post-processing of a Body_ model that holds form models
// (_apply_form_body_schema): its definition is rewritten after Definitions.
type oaFormFix struct {
	root   *schema.Object // the {"$ref": ...} root of the model
	params []*params.Param
}

// planBody is _get_body_field: the body is the first body parameter, or a synthesised
// Body_<unique id> model when the parameters are embedded or the first is a form model
// that can be null.
func (g *oaGen) planBody(rr *resolvedRoute, p *oaPlan, gr *depgraph.Graph) error {
	body := gr.Params.Body
	if len(body) == 0 {
		return nil
	}
	media := "application/json"
	switch gr.Media {
	case params.BodyForm:
		media = "application/x-www-form-urlencoded"
	case params.BodyMultipart:
		media = "multipart/form-data"
	}
	hasForm, nullableForm := false, false
	for _, bp := range body {
		if oaFormModel(bp) {
			hasForm = true
			nullableForm = nullableForm || bp.ModelIsPointer()
		}
	}
	if !g.hooks.bodyModel(gr.EmbedBody || nullableForm) {
		first := body[0]
		root, err := g.sg.AddField(paramField(first), g.modeI)
		if err != nil {
			return g.fail(rr, fmt.Errorf("request body: %w", err))
		}
		p.body = &oaBody{media: media, required: first.IsRequired(), root: root, titled: true, alias: first.Alias, meta: first.Metadata().Title}
		g.bodyExamples(rr, p.body)
		return nil
	}
	var fields []*schema.Field
	required := false
	for _, bp := range body {
		required = required || bp.IsRequired()
	}
	if hasForm {
		// Every field is named field_<index> and titled from its own name; the model
		// schema is rewritten afterwards (_apply_form_body_schema).
		for i, bp := range body {
			f := paramField(bp)
			f.Name = "field_" + strconv.Itoa(i)
			f.GoName = f.Name
			meta := f.Meta
			switch {
			case oaFormModel(bp) && !bp.ModelIsPointer() && !bp.IsModelUnion():
				meta.Title = nil // a bare reference has no title (a union has none to refer to)
			case meta.Title == nil || *meta.Title == "":
				t := strings.ReplaceAll(reflectx.Title(strings.ReplaceAll(oaBodyName(bp), "_", " ")), "_", " ")
				meta.Title = &t
			}
			f.Meta = meta
			fields = append(fields, f)
		}
	} else {
		// create_body_model: one field per name, the last declaration wins, the first
		// keeps the position.
		index := map[string]int{}
		for _, bp := range body {
			f := paramField(bp)
			if i, ok := index[f.Name]; ok {
				fields[i] = f
			} else {
				index[f.Name] = len(fields)
				fields = append(fields, f)
			}
		}
	}
	st := &schema.Type{
		Kind: schema.KindStruct, GoType: oaBodyPlaceholder,
		Name: schema.TypeName{PkgPath: oaBodyModelPkg, Name: "Body_" + rr.uniqueID}, Fields: fields,
	}
	root, err := g.sg.Add(st, g.modeI)
	if err != nil {
		return g.fail(rr, fmt.Errorf("request body: %w", err))
	}
	if !gr.EmbedBody {
		required = body[0].IsRequired() // the single field keeps its own requiredness
	}
	p.body = &oaBody{media: media, required: required, root: root}
	if hasForm {
		g.formFixes = append(g.formFixes, &oaFormFix{root: root, params: body})
	}
	return nil
}

// bodyExamples attaches the examples of the BodyExamples option to a body that is a
// single field (an embedded body is a fresh field in FastAPI and has none).
func (g *oaGen) bodyExamples(rr *resolvedRoute, b *oaBody) {
	b.examples = rr.entry.cfg.bodyExamples
}

// applyFormBodySchema is _apply_form_body_schema on the definition of a Body_ model.
func (g *oaGen) applyFormBodySchema(defs *schema.Object, fix *oaFormFix) error {
	ref, _ := fix.root.Get("$ref")
	name, ok := strings.CutPrefix(fmt.Sprint(ref), "#/components/schemas/")
	if !ok {
		return fmt.Errorf("fastapi: OpenAPI: the form body model %v has no definition", ref)
	}
	dv, _ := defs.Get(name)
	def, ok := dv.(*schema.Object)
	if !ok {
		return fmt.Errorf("fastapi: OpenAPI: the form body model %q has no definition", name)
	}
	pv, _ := def.Get("properties")
	fieldSchemas, _ := pv.(*schema.Object)
	def.Delete("properties")
	def.Delete("required")
	props := oaObj()
	var required []any
	var conds []any
	for i, bp := range fix.params {
		fv, _ := fieldSchemas.Get("field_" + strconv.Itoa(i))
		fs, _ := fv.(*schema.Object)
		if fs == nil {
			fs = oaObj()
		}
		if !oaFormModel(bp) {
			alias := bp.Alias
			if _, dup := props.Get(alias); dup {
				conds = append(conds, oaObj("properties", oaObj(alias, fs)))
			} else {
				props.Set(alias, fs)
			}
			if bp.IsRequired() && !slices.Contains(required, any(alias)) {
				required = append(required, alias)
			}
			continue
		}
		fs.Delete("default")
		if bp.ModelIsPointer() {
			// A flat form group is omitted through absent fields, not a null body.
			if av, ok := fs.Get("anyOf"); ok {
				var kept []any
				for _, c := range av.([]any) {
					if co, ok := c.(*schema.Object); ok {
						if t, _ := co.Get("type"); t == "null" {
							continue
						}
					}
					kept = append(kept, c)
				}
				fs.Set("anyOf", kept)
			}
			// The models of a union count together: any of them may take extras.
			var absent *schema.Object
			var names []string
			takesExtras := false
			for _, m := range bp.ModelTypes() {
				takesExtras = takesExtras || m.Config.Extra == reflectx.ExtraAllow || m.Config.Extra == reflectx.ExtraForbid
				for _, f := range m.Fields {
					names = append(names, f.Name)
				}
			}
			switch {
			case takesExtras:
				absent = oaObj("maxProperties", 0)
			default:
				slices.Sort(names)
				names = slices.Compact(names)
				if len(names) == 0 {
					absent = oaObj()
				} else {
					reqs := make([]any, len(names))
					for k, n := range names {
						reqs[k] = oaObj("required", []any{n})
					}
					absent = oaObj("not", oaObj("anyOf", reqs))
				}
			}
			if bp.IsRequired() {
				conds = append(conds, oaObj("not", absent))
			} else {
				fs = oaObj("anyOf", []any{absent, fs})
			}
		}
		conds = append(conds, fs)
	}
	if props.Len() > 0 {
		def.Set("properties", props)
	}
	if len(required) > 0 {
		def.Set("required", required)
	}
	def.Set("allOf", conds)
	def.SortKeys()
	return nil
}

func (g *oaGen) compile(t reflect.Type) (*schema.Type, error) { return schema.Compile(t) }

func (g *oaGen) planOutput(rr *resolvedRoute, p *oaPlan) error {
	if t := rr.responseModel; t != nil {
		n, err := g.compile(t)
		if err != nil {
			return g.fail(rr, fmt.Errorf("response model %s: %w", reflectx.TypeString(t), err))
		}
		if p.resp, err = g.sg.Add(n, g.modeO); err != nil {
			return g.fail(rr, fmt.Errorf("response model %s: %w", reflectx.TypeString(t), err))
		}
		p.respAlias = "Response_" + rr.uniqueID
	}
	if t := rr.streamItem; t != nil && (t.Kind() != reflect.Interface || t.NumMethod() != 0) {
		n, err := g.compile(t)
		if err != nil {
			return g.fail(rr, fmt.Errorf("stream item %s: %w", reflectx.TypeString(t), err))
		}
		if p.item, err = g.sg.Add(n, g.modeO); err != nil {
			return g.fail(rr, fmt.Errorf("stream item %s: %w", reflectx.TypeString(t), err))
		}
	}
	for _, k := range rr.common.responseKeys() {
		spec := rr.common.responses[k]
		if spec.Model == nil {
			continue
		}
		n, err := g.compile(spec.Model)
		if err != nil {
			return g.fail(rr, fmt.Errorf("response %s model %s: %w", k, reflectx.TypeString(spec.Model), err))
		}
		root, err := g.sg.Add(n, g.modeO)
		if err != nil {
			return g.fail(rr, fmt.Errorf("response %s model %s: %w", k, reflectx.TypeString(spec.Model), err))
		}
		p.addl = append(p.addl, oaAdditional{key: k, root: root})
	}
	return nil
}

// planCallbacks plans the routes of the callback routers of rr (FastAPI: route.callbacks,
// the routes of an APIRouter given to callbacks=).
func (g *oaGen) planCallbacks(rr *resolvedRoute, p *oaPlan, depth int) error {
	if !g.hooks.callbacks() || len(rr.common.callbacks) == 0 {
		return nil
	}
	if depth >= maxCallbackDepth {
		return g.fail(rr, errors.New("callbacks are nested too deeply (does a callback router document a route that uses it?)"))
	}
	var errs []error
	w := routerWalk{visit: func(v routeVisit) {
		p.hasCbs = true
		if v.entry.kind != routeAPI {
			return
		}
		crr, es := v.entry.resolveAs(resolveDoc, v.prefix, v.parent)
		if len(es) > 0 || crr == nil {
			errs = append(errs, es...)
			return
		}
		cp, err := g.plan(crr, depth+1)
		if err != nil {
			errs = append(errs, err)
			return
		}
		p.callbacks = append(p.callbacks, oaCallback{name: crr.name, path: crr.path, plan: cp})
	}}
	for _, cb := range rr.common.callbacks {
		if cb != nil {
			w.walk(cb, resolveDoc, "", commonConfig{}, nil)
		}
	}
	errs = append(errs, w.errs...)
	return errors.Join(errs...)
}

// ---- phase 2: build ----------------------------------------------------------------------

// oaOut collects what the operations of one document ask of its components.
type oaOut struct {
	defs    *schema.Object
	schemes *openapi.Map[openapi.SecurityScheme]
	// schemeRoute is the route that first used a name of schemes, for the error of a name
	// that two different schemes share.
	schemeRoute map[string]string
	// need422 is set when an operation (not of a callback) refers to
	// HTTPValidationError.
	need422 bool
}

func (g *oaGen) build(defs *schema.Object, paths, hooks []*oaPlan) (*openapi.Document, error) {
	cfg := &g.app.cfg
	out := &oaOut{defs: defs, schemes: openapi.NewMap[openapi.SecurityScheme](0), schemeRoute: map[string]string{}}
	for _, v := range defs.All() {
		// GenerateJsonSchema keeps what follows a form feed out of the description.
		if d, ok := v.(*schema.Object); ok {
			if s, ok := d.Get("description"); ok {
				if str, isStr := s.(string); isStr {
					d.Set("description", oaCutForm(str))
				}
			}
		}
	}
	pathsRaw := newRaw()
	hooksRaw := newRaw()
	for _, set := range []struct {
		plans []*oaPlan
		dst   *rawMap
	}{{paths, pathsRaw}, {hooks, hooksRaw}} {
		for _, p := range set.plans {
			item, need, err := g.pathItem(p, out, false)
			if err != nil {
				return nil, err
			}
			if item == nil || item.Len() == 0 {
				continue
			}
			out.need422 = out.need422 || need
			if cur, ok := set.dst.Get(p.rr.pathFormat); ok {
				for m, op := range item.All() {
					cur.(*rawMap).Set(m, op)
				}
			} else {
				set.dst.Set(p.rr.pathFormat, item)
			}
		}
	}
	if out.need422 {
		// FastAPI's definitions.update(...) overwrites a model of the application that
		// has one of these names (its own 422 response must resolve).
		defs.Set("ValidationError", validationErrorDefinition())
		defs.Set("HTTPValidationError", httpValidationErrorDefinition())
	}
	g.hooks.sortSchemas(defs)

	root := newRaw()
	root.Set("openapi", "3.1.0")
	info := &openapi.Info{
		Title: cfg.title, Version: cfg.version, Summary: cfg.doc.summary, Description: cfg.doc.description,
		TermsOfService: cfg.termsOfService, Contact: cfg.contact, License: cfg.license,
	}
	ir, err := oaJSONRaw(info)
	if err != nil {
		return nil, err
	}
	root.Set("info", ir)
	if len(cfg.servers) > 0 {
		servers := make([]any, len(cfg.servers))
		for i := range cfg.servers {
			if servers[i], err = oaJSONRaw(&cfg.servers[i]); err != nil {
				return nil, err
			}
		}
		root.Set("servers", servers)
	}
	comps := newRaw()
	if out.schemes.Len() > 0 {
		ss := newRaw()
		for k, v := range out.schemes.All() {
			sr, err := oaJSONRaw(v)
			if err != nil {
				return nil, err
			}
			ss.Set(k, sr)
		}
		comps.Set("securitySchemes", ss)
	}
	if defs.Len() > 0 {
		comps.Set("schemas", defs)
	}
	if comps.Len() > 0 {
		root.Set("components", comps)
	}
	root.Set("paths", pathsRaw)
	if hooksRaw.Len() > 0 {
		root.Set("webhooks", hooksRaw)
	}
	if len(cfg.openAPITags) > 0 {
		tags := make([]any, len(cfg.openAPITags))
		for i := range cfg.openAPITags {
			if tags[i], err = oaJSONRaw(&cfg.openAPITags[i]); err != nil {
				return nil, err
			}
		}
		root.Set("tags", tags)
	}
	if cfg.externalDocs != nil {
		er, err := oaJSONRaw(cfg.externalDocs)
		if err != nil {
			return nil, err
		}
		root.Set("externalDocs", er)
	}
	doc, err := openapi.DocumentFromMap(root)
	if err != nil {
		return nil, fmt.Errorf("fastapi: the generated OpenAPI document is invalid: %w", err)
	}
	return doc, nil
}

// oaJSONRaw converts a model of package openapi to a raw value through its JSON encoding.
func oaJSONRaw(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("fastapi: OpenAPI: %w", err)
	}
	return jsonx.ParseOrdered(b)
}

// oaCutForm keeps the text before the first form feed (FastAPI: description.split("\f")[0]).
func oaCutForm(s string) string {
	s, _, _ = strings.Cut(s, "\f")
	return s
}

func oaObj(kv ...any) *schema.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// validationErrorDefinition is fastapi.openapi.utils.validation_error_definition.
func validationErrorDefinition() *schema.Object {
	return oaObj(
		"title", "ValidationError",
		"type", "object",
		"properties", oaObj(
			"loc", oaObj("title", "Location", "type", "array", "items", oaObj("anyOf", []any{oaObj("type", "string"), oaObj("type", "integer")})),
			"msg", oaObj("title", "Message", "type", "string"),
			"type", oaObj("title", "Error Type", "type", "string"),
			"input", oaObj("title", "Input"),
			"ctx", oaObj("title", "Context", "type", "object"),
		),
		"required", []any{"loc", "msg", "type"},
	)
}

// httpValidationErrorDefinition is validation_error_response_definition.
func httpValidationErrorDefinition() *schema.Object {
	return oaObj(
		"title", "HTTPValidationError",
		"type", "object",
		"properties", oaObj("detail", oaObj("title", "Detail", "type", "array", "items", oaObj("$ref", "#/components/schemas/ValidationError"))),
	)
}

// oaTitled sets the title that FastAPI gives to the schema of a field that is not a
// reference (get_schema_from_model_field): the field's own title, else its alias in title
// case.
func oaTitled(o *schema.Object, title *string, alias string) {
	if _, isRef := o.Get("$ref"); isRef {
		return
	}
	if title != nil && *title != "" {
		o.Set("title", *title)
		return
	}
	o.Set("title", strings.ReplaceAll(reflectx.Title(alias), "_", " "))
}

// paramTitleAlias is the name FastAPI titles a parameter by: its alias. A member of a
// header param model keeps its Python (snake_case) name there, because only a plain
// Header() parameter gets the hyphenated alias, so a derived name is snake_case again.
func paramTitleAlias(p *params.Param) string {
	if p.Parent() != nil && p.Source == schema.SourceHeader && p.Alias == reflectx.KebabCase(p.GoFieldName()) {
		return reflectx.SnakeCase(p.GoFieldName())
	}
	return p.Alias
}

// pathItem is get_openapi_path: the operations of a route by method. need422 says
// whether HTTPValidationError has to be defined. A callback route is built with
// callback set: its security schemes and definitions are dropped by FastAPI.
func (g *oaGen) pathItem(p *oaPlan, out *oaOut, callback bool) (item *rawMap, need422 bool, err error) {
	if p.hidden {
		return nil, false, nil
	}
	rr := p.rr
	item = newRaw()
	schemes, security, err := g.app.routeSecurityChecked(rr, callback)
	if err != nil {
		return nil, false, err
	}
	if !callback && schemes != nil {
		for k, v := range schemes.All() {
			if prev, ok := out.schemes.Get(k); ok && !reflect.DeepEqual(prev, v) {
				return nil, false, nameCollision(k, out.schemeRoute[k], rr.entry.label())
			}
			if _, ok := out.schemeRoute[k]; !ok {
				out.schemeRoute[k] = rr.entry.label()
			}
			out.schemes.Set(k, v)
		}
	}
	for _, method := range rr.entry.methods {
		op, need, err := g.operation(p, method, security, out)
		if err != nil {
			return nil, false, err
		}
		need422 = need422 || need
		item.Set(strings.ToLower(method), op)
	}
	if callback {
		need422 = false
	}
	return item, need422, nil
}

func (g *oaGen) operation(p *oaPlan, method string, security []openapi.SecurityRequirement, out *oaOut) (*rawMap, bool, error) {
	rr := p.rr
	op := newRaw()
	// get_openapi_operation_metadata
	if len(rr.common.tags) > 0 {
		op.Set("tags", oaStrings(rr.common.tags))
	}
	op.Set("summary", rr.summary)
	if rr.description != "" {
		op.Set("description", rr.description)
	}
	op.Set("operationId", rr.uniqueID)
	if rr.deprecated() {
		op.Set("deprecated", true)
	}
	if len(security) > 0 {
		list := make([]any, len(security))
		for i, req := range security {
			m := newRaw()
			for k, scopes := range req.All() {
				m.Set(k, oaStrings(scopes))
			}
			list[i] = m
		}
		op.Set("security", list)
	}
	if ps := g.parameters(p); len(ps) > 0 {
		op.Set("parameters", ps)
	}
	if oaMethodsWithBody[method] && p.body != nil {
		op.Set("requestBody", g.requestBody(p.body))
	}
	if p.hasCbs {
		cbs := newRaw()
		for _, cb := range p.callbacks {
			cbItem, _, err := g.pathItem(cb.plan, out, true)
			if err != nil {
				return nil, false, err
			}
			if cbItem == nil {
				cbItem = newRaw() // include_in_schema=False: FastAPI still lists the path
			}
			entry := newRaw()
			entry.Set(cb.path, cbItem)
			cbs.Set(cb.name, entry)
		}
		op.Set("callbacks", cbs)
	}
	res, err := g.responses(p)
	if err != nil {
		return nil, false, err
	}
	op.Set("responses", res)
	need422 := false
	if g.hooks.want422(p.anyParams || p.body != nil, res) {
		res.Set("422", oaValidationResponse())
		need422 = true
	}
	if extra := rr.entry.cfg.openAPIExtra; extra != nil {
		if m, ok := rawOf(extra).(*rawMap); ok {
			deepUpdate(op, m)
		}
	}
	return op, need422, nil
}

func oaValidationResponse() *rawMap {
	r := newRaw()
	r.Set("description", "Validation Error")
	content := newRaw()
	mt := newRaw()
	mt.Set("schema", oaObj("$ref", "#/components/schemas/HTTPValidationError"))
	content.Set("application/json", mt)
	r.Set("content", content)
	return r
}

func oaStrings(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// parameters is get_openapi_operation_parameters and the de-duplication of
// get_openapi_path: path, query, header and cookie parameters in that order, one entry
// per (in, name) at the position of its first occurrence, a required definition winning
// over an optional one.
func (g *oaGen) parameters(p *oaPlan) []any {
	var list []*rawMap
	var required []*rawMap
	var keys []oaKey
	for _, pp := range p.params {
		if !oaDocumented(pp) {
			continue
		}
		leaf := pp.p
		optionalModel := pp.parent != nil && pp.parent.ModelIsPointer() && !pp.parent.IsRequired()
		isReq := leaf.IsRequired() && !optionalModel
		sch := pp.root.Clone()
		meta := leaf.Metadata()
		oaTitled(sch, meta.Title, paramTitleAlias(leaf))
		m := newRaw()
		m.Set("name", leaf.Alias)
		m.Set("in", pp.in)
		m.Set("required", isReq)
		m.Set("schema", sch)
		if meta.Description != nil && *meta.Description != "" {
			m.Set("description", *meta.Description)
		}
		if ex := p.paramExamples(pp); ex != nil {
			er, err := oaJSONRaw(ex)
			if err != nil {
				g.err = errors.Join(g.err, g.fail(p.rr, err))
			} else {
				m.Set("examples", er)
			}
		}
		if meta.Deprecated {
			m.Set("deprecated", true)
		}
		list = append(list, m)
		keys = append(keys, oaKey{pp.in, leaf.Alias})
		if isReq {
			required = append(required, m)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return g.hooks.dedup(list, keys, required)
}

// paramExamples returns the openapi_examples of a parameter, nil when it has none.
func (p *oaPlan) paramExamples(pp oaParam) *openapi.Map[*openapi.Example] {
	if pp.parent != nil {
		return nil // FastAPI reads them from the member's field, which has none
	}
	for _, e := range p.rr.entry.cfg.paramExamples {
		if string(e.in) == pp.in && e.name == pp.p.Alias && e.examples.Len() > 0 {
			return e.examples
		}
	}
	return nil
}

// oaDocumented reports whether a parameter is listed (include_in_schema of the parameter
// or of its param model).
func oaDocumented(pp oaParam) bool {
	if pp.parent != nil {
		return pp.parent.InSchema()
	}
	return pp.p.InSchema()
}

// requestBody is get_openapi_operation_request_body.
func (g *oaGen) requestBody(b *oaBody) *rawMap {
	s := b.root.Clone()
	if b.titled {
		oaTitled(s, b.meta, b.alias)
	}
	rb := newRaw()
	if b.required {
		rb.Set("required", true)
	}
	mt := newRaw()
	mt.Set("schema", s)
	if b.examples.Len() > 0 {
		er, err := oaJSONRaw(b.examples)
		if err != nil {
			g.err = errors.Join(g.err, err)
		} else {
			mt.Set("examples", er)
		}
	}
	content := newRaw()
	content.Set(b.media, mt)
	rb.Set("content", content)
	return rb
}

// oaClassMedia describes the response class of a route.
type oaClassMedia struct {
	status int // the default status of the class, 0 for 200
	media  string
	json   bool // a JSONResponse (or a subclass): its schema is the response model's
}

func oaResponseClass(t reflect.Type) oaClassMedia {
	if t == nil {
		return oaClassMedia{media: "application/json", json: true}
	}
	base := t
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	rc, ok := reflect.New(base).Interface().(responses.ResponseClassType)
	if !ok {
		return oaClassMedia{}
	}
	info := rc.ResponseClass()
	cm := oaClassMedia{media: info.MediaType, status: info.StatusCode}
	switch {
	case base == jsonResponseType, oaEmbeds(base, jsonResponseType, map[reflect.Type]bool{}):
		cm.json = true
	case info.Render == nil && isJSONMediaType(info.MediaType) && base != responseType:
		cm.json = true
	}
	return cm
}

func oaEmbeds(t, target reflect.Type, seen map[reflect.Type]bool) bool {
	if t == nil || t.Kind() != reflect.Struct || seen[t] {
		return false
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.Anonymous {
			continue
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft == target || oaEmbeds(ft, target, seen) {
			return true
		}
	}
	return false
}

var oaSSEEvent = func() *schema.Object {
	return oaObj("type", "object", "properties", oaObj(
		"data", oaObj("type", "string"),
		"event", oaObj("type", "string"),
		"id", oaObj("type", "string"),
		"retry", oaObj("type", "integer", "minimum", 0),
	))
}

// responses is the responses of get_openapi_path: the main response, the additional
// ones merged in, before the default 422.
func (g *oaGen) responses(p *oaPlan) (*rawMap, error) {
	rr := p.rr
	cls := oaResponseClass(rr.common.responseClass)
	status := "200"
	switch {
	case rr.status != 0:
		status = strconv.Itoa(rr.status)
	case cls.status != 0:
		status = strconv.Itoa(cls.status)
	}
	res := newRaw()
	main := newRaw()
	main.Set("description", rr.responseDescription)
	res.Set(status, main)
	if bodyAllowedForStatus(rr.status) {
		content := newRaw()
		switch {
		case rr.stream == streamJSONL:
			c := newRaw()
			if p.item != nil {
				s := p.item.Clone()
				oaTitled(s, nil, "StreamItem_"+rr.uniqueID)
				c.Set("itemSchema", s)
			} else {
				c.Set("itemSchema", oaObj())
			}
			content.Set("application/jsonl", c)
		case rr.stream == streamSSE:
			c := newRaw()
			item := oaSSEEvent()
			if p.item != nil {
				s := p.item.Clone()
				oaTitled(s, nil, "StreamItem_"+rr.uniqueID)
				item.Set("required", []any{"data"})
				props, _ := item.Get("properties")
				props.(*schema.Object).Set("data", oaObj("type", "string", "contentMediaType", "application/json", "contentSchema", s))
			}
			c.Set("itemSchema", item)
			content.Set("text/event-stream", c)
		case cls.media != "":
			s := oaObj("type", "string")
			if cls.json {
				s = oaObj()
				if p.resp != nil {
					s = p.resp.Clone()
					oaTitled(s, nil, p.respAlias)
				}
			}
			c := newRaw()
			c.Set("schema", s)
			content.Set(cls.media, c)
		}
		if content.Len() > 0 {
			main.Set("content", content)
		}
	}
	addl := map[string]*schema.Object{}
	for _, a := range p.addl {
		addl[a.key] = a.root
	}
	for _, k := range rr.common.responseKeys() {
		spec := rr.common.responses[k]
		key := strings.ToUpper(k)
		if key == "DEFAULT" {
			key = "default"
		}
		cur, ok := res.Get(key)
		var openapiResp *rawMap
		if ok {
			openapiResp = cur.(*rawMap)
		} else {
			openapiResp = newRaw()
			res.Set(key, openapiResp)
		}
		process := newRaw()
		if spec.Description != "" {
			process.Set("description", spec.Description)
		}
		if spec.Extra != nil {
			deepUpdate(process, rawOf(spec.Extra).(*rawMap))
		}
		if spec.Content != nil {
			c := rawOf(spec.Content).(*rawMap)
			if cur, ok := process.Get("content"); ok {
				deepUpdate(cur.(*rawMap), c)
			} else {
				process.Set("content", c)
			}
		}
		if root := addl[k]; root != nil {
			s := root.Clone()
			oaTitled(s, nil, "Response_"+k+"_"+rr.uniqueID)
			mediaType := cls.media
			if mediaType == "" {
				mediaType = "application/json"
			}
			content := oaChild(process, "content")
			mt := oaChild(content, mediaType)
			sch, hasSchema := mt.Get("schema")
			if !hasSchema {
				mt.Set("schema", s)
			} else {
				sm, _ := asRawMap(sch)
				if sm == nil {
					sm = newRaw()
				}
				deepUpdate(sm, rawOf(s).(*rawMap))
				mt.Set("schema", sm)
			}
		}
		desc := ""
		if d, ok := process.Get("description"); ok {
			desc, _ = d.(string)
		}
		if desc == "" {
			if d, ok := openapiResp.Get("description"); ok {
				desc, _ = d.(string)
			}
		}
		if desc == "" {
			desc = oaStatusText(strings.ToUpper(k))
		}
		if desc == "" {
			desc = "Additional Response"
		}
		g.hooks.mergeResponse(openapiResp, process)
		openapiResp.Set("description", desc)
	}
	return res, nil
}

// oaChild returns m[key] as a dict, creating it when it is missing (dict.setdefault).
func oaChild(m *rawMap, key string) *rawMap {
	if v, ok := m.Get(key); ok {
		if c, ok := asRawMap(v); ok {
			m.Set(key, c)
			return c
		}
	}
	c := newRaw()
	m.Set(key, c)
	return c
}

// oaStatusText is status_code_ranges.get(key) or http.client.responses.get(int(key)).
func oaStatusText(upperKey string) string {
	if s, ok := oaStatusRanges[upperKey]; ok {
		return s
	}
	n, err := strconv.Atoi(upperKey)
	if err != nil {
		return ""
	}
	return exceptions.StatusPhrase(n)
}
