package params

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Expectations come from the reference implementation:
//
//   - .ref/fastapi/fastapi/dependencies/utils.py: analyze_param, get_dependant,
//     add_param_to_fields, _get_flat_fields_from_params, get_flat_params,
//     _should_embed_body_fields, _get_param_model, _request_param_model_to_args
//   - .ref/fastapi/tests/test_path.py, test_query.py, test_param_models*.py,
//     test_query_param_models.py, test_header_param_models.py,
//     test_cookie_param_models.py, test_forms_*.py, test_infer_param_optionality.py
//
// The input struct plays the role of the endpoint signature, so the tags
// replace Annotated[..., Query(...)]; docs/design/api.md §4 is the contract.

type ppItem struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// dependantOfT analyses T and fails the test on errors.
func dependantOfT[T any](t *testing.T) *Dependant {
	t.Helper()
	d, err := DependantOf(reflect.TypeFor[T]())
	if err != nil {
		t.Fatalf("DependantOf(%v): %v", reflect.TypeFor[T](), err)
	}
	return d
}

// ppParam finds the parameter of the Go field name in ps.
func ppParam(t *testing.T, ps []*Param, goName string) *Param {
	t.Helper()
	for _, p := range ps {
		if p.goName == goName {
			return p
		}
	}
	t.Fatalf("no parameter for field %s in %v", goName, ppNames(ps))
	return nil
}

func ppNames(ps []*Param) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.goName + "=" + p.Alias
	}
	return out
}

func ppAliases(ps []*Param) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Alias
	}
	return out
}

func eqStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// ---------------------------------------------------------------------------
// Classification of the source tags.

type ppScalars struct {
	ItemID  int       `path:"item_id" ge:"1"`
	Derived int       `path:""`
	Q       *string   `query:"q" max_length:"50" description:"search"`
	Limit   int       `query:"limit" default:"100" le:"1000"`
	Tags    []string  `query:"tag"`
	OptTags *[]string `query:"opt_tag"`
	Since   time.Time `query:"since"`
	XToken  string    `header:""`
	Real    string    `header:"x_real"`
	Agents  []string  `header:"user-agent"`
	Session string    `cookie:"session_id"`
	Anon    string
}

func TestAnalyzeScalarSources(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppScalars](t)

	eqStrings(t, "path", ppAliases(d.Path), []string{"item_id", "derived"})
	eqStrings(t, "query", ppAliases(d.Query), []string{"q", "limit", "tag", "opt_tag", "since"})
	eqStrings(t, "header", ppAliases(d.Header), []string{"x-token", "x_real", "user-agent"})
	eqStrings(t, "cookie", ppAliases(d.Cookie), []string{"session_id"})
	if len(d.Body) != 0 || len(d.Deps) != 0 || len(d.Injects) != 0 {
		t.Errorf("unexpected body/deps/injects: %d/%d/%d", len(d.Body), len(d.Deps), len(d.Injects))
	}

	tests := []struct {
		list     []*Param
		field    string
		source   schema.Source
		kind     schema.Kind
		required bool
		multi    bool
		pick     pickRule
	}{
		{d.Path, "ItemID", schema.SourcePath, schema.KindInt, true, false, pickSingle},
		{d.Path, "Derived", schema.SourcePath, schema.KindInt, true, false, pickSingle},
		{d.Query, "Q", schema.SourceQuery, schema.KindPtr, false, false, pickLast},
		{d.Query, "Limit", schema.SourceQuery, schema.KindInt, false, false, pickLast},
		{d.Query, "Tags", schema.SourceQuery, schema.KindSlice, true, true, pickLast},
		{d.Query, "OptTags", schema.SourceQuery, schema.KindPtr, false, true, pickLast},
		{d.Query, "Since", schema.SourceQuery, schema.KindTime, true, false, pickLast},
		{d.Header, "XToken", schema.SourceHeader, schema.KindString, true, false, pickFirst},
		{d.Header, "Real", schema.SourceHeader, schema.KindString, true, false, pickFirst},
		{d.Header, "Agents", schema.SourceHeader, schema.KindSlice, true, true, pickFirst},
		{d.Cookie, "Session", schema.SourceCookie, schema.KindString, true, false, pickSingle},
	}
	for _, tc := range tests {
		t.Run(tc.field, func(t *testing.T) {
			t.Parallel()
			p := ppParam(t, tc.list, tc.field)
			if p.Source != tc.source {
				t.Errorf("source = %v, want %v", p.Source, tc.source)
			}
			if p.typ == nil || p.typ.Kind != tc.kind {
				t.Errorf("type kind = %v, want %v", p.typ, tc.kind)
			}
			if p.required != tc.required {
				t.Errorf("required = %v, want %v", p.required, tc.required)
			}
			if p.multi != tc.multi {
				t.Errorf("multi = %v, want %v", p.multi, tc.multi)
			}
			if p.pick != tc.pick {
				t.Errorf("pick = %v, want %v", p.pick, tc.pick)
			}
			if p.Model != nil {
				t.Errorf("a scalar parameter has a param model")
			}
		})
	}

	// Constraints and metadata are carried to the OpenAPI generator and to the
	// extraction code: the type node is the constrained derived node.
	id := ppParam(t, d.Path, "ItemID")
	if id.typ.Constraints == nil || id.typ.Constraints.Ge == nil || id.typ.Base == nil {
		t.Errorf("path ge:\"1\" not applied: %+v", id.typ.Constraints)
	}
	q := ppParam(t, d.Query, "Q")
	if q.meta.Description == nil || *q.meta.Description != "search" {
		t.Errorf("description = %v", q.meta.Description)
	}
	if !q.inSchema() {
		t.Errorf("a parameter is documented unless it is hidden")
	}
	lim := ppParam(t, d.Query, "Limit")
	if !lim.hasDefault() || *lim.meta.Default != "100" {
		t.Errorf("default = %v", lim.meta.Default)
	}
	if q.hasDefault() {
		t.Errorf("Q has no default")
	}
}

type ppMeta struct {
	Hidden     string `query:"h" hidden:""`
	Deprecated string `query:"d" deprecated:""`
	Titled     string `query:"t" title:"T" examples:"[\"a\",\"b\"]" format:"password"`
	Req        *int   `query:"r" required:""`
}

func TestAnalyzeMetadata(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppMeta](t)
	if h := ppParam(t, d.Query, "Hidden"); h.inSchema() {
		t.Error("hidden parameter is in the schema")
	}
	if p := ppParam(t, d.Query, "Deprecated"); !p.meta.Deprecated {
		t.Error("deprecated not recorded")
	}
	tt := ppParam(t, d.Query, "Titled")
	if tt.meta.Title == nil || *tt.meta.Title != "T" || string(tt.meta.Examples) != `["a","b"]` ||
		tt.meta.Format == nil || *tt.meta.Format != "password" {
		t.Errorf("meta = %+v", tt.meta)
	}
	// `required` makes a nullable pointer required (api.md §4.2).
	if r := ppParam(t, d.Query, "Req"); !r.required {
		t.Error("*int with required:\"\" must be required")
	}
}

type ppBodies struct {
	Item  ppItem  `body:""`
	Count int     `body:"importance,embed"`
	Opt   *ppItem `body:"opt"`
}

func TestAnalyzeBody(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppBodies](t)
	eqStrings(t, "body", ppAliases(d.Body), []string{"item", "importance", "opt"})
	item := ppParam(t, d.Body, "Item")
	if item.Source != schema.SourceBody || item.typ.Kind != schema.KindStruct || !item.required || item.embed {
		t.Errorf("Item = %+v", item)
	}
	if c := ppParam(t, d.Body, "Count"); !c.embed || c.typ.Kind != schema.KindInt {
		t.Errorf("Count embed=%v kind=%v", c.embed, c.typ.Kind)
	}
	if o := ppParam(t, d.Body, "Opt"); o.required {
		t.Error("a pointer body is optional")
	}
	if len(d.Path)+len(d.Query)+len(d.Header)+len(d.Cookie) != 0 {
		t.Error("a body field leaked into the parameters")
	}
}

type ppForms struct {
	Username string   `form:"username"`
	Tags     []string `form:"tags"`
	Skip     *int     `form:"skip"`
}

type ppBodyList struct {
	Tags  []string `body:"tags,embed"`
	Items []ppItem `body:"items"`
}

// A JSON body value is one value whatever its type: only the text sources take
// repeated keys, so P2-07 must not read multi here.
func TestBodyListIsNotMulti(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppBodyList](t)
	for _, p := range d.Body {
		if p.multi {
			t.Errorf("body parameter %s is multi", p.goName)
		}
	}
}

type ppOptList struct {
	Tags schema.Opt[[]string] `query:"tags"`
	Hdr  schema.Opt[[]string] `header:"h" default:"[\"a\"]"`
}

func TestAnalyzeOptList(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppOptList](t)
	for _, p := range append(slicesClone(d.Query), d.Header...) {
		if !p.multi || p.required && p.hasDefault() {
			t.Errorf("%s: multi=%v required=%v", p.goName, p.multi, p.required)
		}
	}
	if ppParam(t, d.Query, "Tags").required {
		t.Error("Opt[[]string] is optional")
	}
}

func slicesClone(ps []*Param) []*Param { return append([]*Param(nil), ps...) }

func TestDependantOfConcurrent(t *testing.T) {
	t.Parallel()
	types := []reflect.Type{reflect.TypeFor[ppScalars](), reflect.TypeFor[ppModels](), reflect.TypeFor[ppQueryMap](), reflect.TypeFor[ppFiles]()}
	var wg sync.WaitGroup
	results := make([][]*Dependant, len(types))
	for i := range results {
		results[i] = make([]*Dependant, 16)
	}
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i, typ := range types {
				d, _ := DependantOf(typ)
				results[i][g] = d
			}
		}()
	}
	wg.Wait()
	for i := range types {
		for g := 1; g < 16; g++ {
			if results[i][g] != results[i][0] {
				t.Errorf("%v: goroutines saw different dependants", types[i])
			}
		}
	}
}

func TestAnalyzeForm(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppForms](t)
	eqStrings(t, "body", ppAliases(d.Body), []string{"username", "tags", "skip"})
	for _, p := range d.Body {
		if p.Source != schema.SourceForm {
			t.Errorf("%s source = %v", p.goName, p.Source)
		}
		if p.pick != pickLast {
			t.Errorf("%s pick = %v, want last value (Starlette FormData.get)", p.goName, p.pick)
		}
	}
	if !ppParam(t, d.Body, "Tags").multi {
		t.Error("form []string is multi-valued")
	}
	if ppParam(t, d.Body, "Skip").required {
		t.Error("*int form field is optional")
	}
}

type ppFiles struct {
	One      *datastructures.UploadFile   `file:"one"`
	OptOne   *datastructures.UploadFile   `file:"opt_one,optional"`
	OptRaw   []byte                       `file:"opt_raw,optional"`
	OptMany  []*datastructures.UploadFile `file:"opt_many,optional"`
	Many     []*datastructures.UploadFile `file:"many"`
	Raw      []byte                       `file:"raw"`
	RawMany  [][]byte                     `file:"raw_many"`
	Caption  string                       `form:"caption"`
	Derived  *datastructures.UploadFile   `file:""`
	OptBytes *[]byte                      `file:"opt_bytes"`
}

func TestAnalyzeFile(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppFiles](t)
	tests := []struct {
		field    string
		alias    string
		kind     fileKind
		required bool
	}{
		{"One", "one", fileUpload, true},
		{"OptOne", "opt_one", fileUpload, false},
		{"OptRaw", "opt_raw", fileBytes, false},
		{"OptMany", "opt_many", fileUploads, false},
		{"Many", "many", fileUploads, true},
		{"Raw", "raw", fileBytes, true},
		{"RawMany", "raw_many", fileBytesList, true},
		{"Derived", "derived", fileUpload, true},
		{"OptBytes", "opt_bytes", fileBytes, false},
	}
	for _, tc := range tests {
		p := ppParam(t, d.Body, tc.field)
		if p.Source != schema.SourceFile || p.Alias != tc.alias || p.file != tc.kind || p.required != tc.required {
			t.Errorf("%s = source %v alias %q file %v required %v, want file %v alias %q required %v",
				tc.field, p.Source, p.Alias, p.file, p.required, tc.kind, tc.alias, tc.required)
		}
	}
	if c := ppParam(t, d.Body, "Caption"); c.Source != schema.SourceForm || c.file != fileNone {
		t.Errorf("Caption = %+v", c)
	}
	if !ppParam(t, d.Body, "Many").multi || !ppParam(t, d.Body, "RawMany").multi {
		t.Error("[]*UploadFile and [][]byte are multi-valued")
	}
}

// ---------------------------------------------------------------------------
// Injection, dependencies, hooks.

type ppUser struct{ Name string }

type ppDeps struct {
	User  ppUser  `depends:"nocache,scope=function"`
	Sec   ppUser  `security:"me items,max_concurrency=2"`
	Ptr   *ppUser `depends:""`
	Plain int
}

func TestAnalyzeDependencies(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppDeps](t)
	if len(d.Deps) != 3 {
		t.Fatalf("deps = %d, want 3", len(d.Deps))
	}
	u, s, p := d.Deps[0], d.Deps[1], d.Deps[2]
	if u.GoName != "User" || u.Typ != reflect.TypeFor[ppUser]() || u.security || !u.Opts.NoCache || u.Opts.Scope != reflectx.DepScopeFunction {
		t.Errorf("User = %+v", u)
	}
	if s.GoName != "Sec" || !s.security || !reflect.DeepEqual(s.Scopes, []string{"me", "items"}) || s.Opts.MaxConcurrency != 2 {
		t.Errorf("Sec = %+v", s)
	}
	if p.Typ != reflect.TypeFor[*ppUser]() {
		t.Errorf("Ptr type = %v", p.Typ)
	}
	if len(d.Query)+len(d.Body)+len(d.Injects) != 0 {
		t.Error("dependencies are not parameters")
	}
}

type ppHooked struct {
	Q string `query:"q"`
}

func (*ppHooked) Resolve(ctx context.Context) error            { return nil }
func (*ppHooked) Cleanup(ctx context.Context, err error) error { return err }

type ppResolveOnly struct {
	Q string `query:"q"`
}

func (ppResolveOnly) Resolve(ctx context.Context) error { return nil }

func TestAnalyzeHooks(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppHooked](t)
	if !d.HasResolve || !d.HasCleanup {
		t.Errorf("hooks = resolve %v cleanup %v, want both", d.HasResolve, d.HasCleanup)
	}
	r := dependantOfT[ppResolveOnly](t)
	if !r.HasResolve || r.HasCleanup {
		t.Errorf("hooks = resolve %v cleanup %v, want resolve only", r.HasResolve, r.HasCleanup)
	}
	if n := dependantOfT[ppScalars](t); n.HasResolve || n.HasCleanup {
		t.Error("a plain struct has no hooks")
	}
}

type ppBase struct {
	Skip int `query:"skip" default:"0"`
}

type ppEmbeds struct {
	ppBase
	Limit    int `query:"limit"`
	Out      string
	internal int //nolint:unused // proves that unexported untagged fields are ignored
}

func TestAnalyzeUntaggedAndEmbedded(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppEmbeds](t)
	eqStrings(t, "query", ppAliases(d.Query), []string{"skip", "limit"})
	// The compiled plan sets a field of the embedded struct through its index path.
	root := reflect.New(reflect.TypeFor[ppEmbeds]()).Elem()
	skip := ppParam(t, d.Query, "Skip")
	skip.slot.of(root).SetInt(7)
	ppParam(t, d.Query, "Limit").slot.of(root).SetInt(9)
	got := root.Interface().(ppEmbeds)
	if got.Skip != 7 || got.Limit != 9 || got.Out != "" {
		t.Errorf("filled = %+v", got)
	}
}

type ppEmbedPtr struct {
	*PPBasePtr
}

type PPBasePtr struct {
	Skip int `query:"skip"`
}

// An embedded pointer is allocated on the way (reflectx.Field.Value alloc).
func TestSlotAllocatesEmbeddedPointers(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppEmbedPtr](t)
	root := reflect.New(reflect.TypeFor[ppEmbedPtr]()).Elem()
	ppParam(t, d.Query, "Skip").slot.of(root).SetInt(5)
	if got := root.Interface().(ppEmbedPtr); got.PPBasePtr == nil || got.Skip != 5 {
		t.Errorf("filled = %+v", got)
	}
}

// ---------------------------------------------------------------------------
// Param models.

type ppFilter struct {
	_       struct{} `extra:"forbid" description:"Filters"`
	Limit   int      `json:"limit" default:"100" gt:"0" le:"100"`
	Offset  int      `json:"offset" default:"0" ge:"0"`
	OrderBy string   `json:"order_by" default:"created_at"`
	Tags    []string `json:"tags"`
}

type ppHeaders struct {
	HostName  string
	XTag      *string `json:"X_Tag"`
	SaveData  bool
	Traces    []string
	IfNoneMat *string `json:"if-none-match"`
}

type ppCookies struct {
	_         struct{} `extra:"forbid"`
	SessionID string
	Tracker   *string
}

type ppPage struct {
	Page int  `json:"page" default:"1"`
	Size *int `json:"size"`
}

type ppModels struct {
	F  ppFilter  `query:""`
	P  *ppPage   `query:""`
	H  ppHeaders `header:""`
	C  ppCookies `cookie:""`
	FM ppFilter  `form:""`
}

func TestAnalyzeParamModels(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppModels](t)
	f := ppParam(t, d.Query, "F")
	if f.Model == nil || f.Alias != "" || f.typ == nil || f.typ.Kind != schema.KindStruct {
		t.Fatalf("F = %+v", f)
	}
	if f.Model.extra != reflectx.ExtraForbid || f.Model.ptr {
		t.Errorf("model extra = %v ptr = %v", f.Model.extra, f.Model.ptr)
	}
	if !f.required {
		t.Error("a non-pointer model is always built (FastAPI: annotation is model): required")
	}
	eqStrings(t, "members", ppAliases(f.Model.members), []string{"limit", "offset", "order_by", "tags"})
	lim := ppParam(t, f.Model.members, "Limit")
	if lim.Source != schema.SourceQuery || lim.required || !lim.hasDefault() || lim.typ.Constraints == nil ||
		lim.typ.Constraints.Gt == nil || lim.pick != pickLast || lim.multi {
		t.Errorf("Limit member = %+v", lim)
	}
	if tg := ppParam(t, f.Model.members, "Tags"); !tg.multi || !tg.required {
		t.Errorf("Tags member multi=%v required=%v", tg.multi, tg.required)
	}
	// A member is set through its index inside the model struct.
	mv := reflect.New(f.Model.goType).Elem()
	lim.slot.of(mv).SetInt(50)
	if mv.Interface().(ppFilter).Limit != 50 {
		t.Error("member slot did not address Limit")
	}

	p := ppParam(t, d.Query, "P")
	if p.Model == nil || !p.Model.ptr || p.required {
		t.Errorf("P = ptr %v required %v, want an optional pointer model", p.Model.ptr, p.required)
	}

	// Header model: kebab-case from the field name; an explicit json name is kept
	// (FastAPI: convert_underscores applies only when alias == name).
	h := ppParam(t, d.Header, "H")
	eqStrings(t, "header members", ppAliases(h.Model.members),
		[]string{"host-name", "X_Tag", "save-data", "traces", "if-none-match"})
	for _, m := range h.Model.members {
		if m.Source != schema.SourceHeader || m.pick != pickFirst {
			t.Errorf("header member %s: source %v pick %v", m.goName, m.Source, m.pick)
		}
	}
	if !ppParam(t, h.Model.members, "Traces").multi {
		t.Error("header member []string is multi-valued")
	}

	c := ppParam(t, d.Cookie, "C")
	eqStrings(t, "cookie members", ppAliases(c.Model.members), []string{"session_id", "tracker"})
	if c.Model.extra != reflectx.ExtraForbid {
		t.Errorf("cookie model extra = %v", c.Model.extra)
	}

	fm := ppParam(t, d.Body, "FM")
	if fm.Source != schema.SourceForm || fm.Model == nil || fm.Model.members[0].Source != schema.SourceForm {
		t.Errorf("FM = %+v", fm)
	}

	// The flat view expands models into their members (FastAPI:
	// _get_flat_fields_from_params), for the OpenAPI parameters.
	fl := d.Flat()
	var qn []string
	for _, q := range fl.Query {
		qn = append(qn, q.Alias)
	}
	eqStrings(t, "flat query", qn, []string{
		"limit", "offset", "order_by", "tags", "page", "size"})
	if len(fl.Header) != 5 || len(fl.Cookie) != 2 {
		t.Errorf("flat header/cookie = %d/%d", len(fl.Header), len(fl.Cookie))
	}
}

// ---------------------------------------------------------------------------
// Body distribution (docs/reference/fastapi-core.md §6, _should_embed_body_fields).

func TestShouldEmbedBody(t *testing.T) {
	t.Parallel()
	body := func(alias string, embed bool) *Param {
		return &Param{goName: alias, Alias: alias, Source: schema.SourceBody, embed: embed}
	}
	form := func(alias string) *Param {
		return &Param{goName: alias, Alias: alias, Source: schema.SourceForm}
	}
	formModel := func(alias string) *Param {
		return &Param{goName: alias, Alias: alias, Source: schema.SourceForm, Model: &paramModel{}}
	}
	file := func(alias string) *Param {
		return &Param{goName: alias, Alias: alias, Source: schema.SourceFile}
	}
	tests := []struct {
		name string
		ps   []*Param
		want bool
		kind BodyMedia
	}{
		{"no body", nil, false, BodyNone},
		{"single model", []*Param{body("item", false)}, false, BodyJSON},
		{"single with embed", []*Param{body("item", true)}, true, BodyJSON},
		{"two params", []*Param{body("item", false), body("user", false)}, true, BodyJSON},
		{"same name twice (a dependency repeats it)", []*Param{body("item", false), body("item", false)}, false, BodyJSON},
		{"embed on the first only", []*Param{body("a", true), body("a", false)}, true, BodyJSON},
		{"embed on the second only", []*Param{body("a", false), body("a", true)}, false, BodyJSON},
		{"single form scalar", []*Param{form("username")}, true, BodyForm},
		{"single form model", []*Param{formModel("login")}, false, BodyForm},
		{"form model twice", []*Param{formModel("login"), formModel("login")}, false, BodyForm},
		{"form model then scalar of the same name", []*Param{formModel("x"), form("x")}, true, BodyForm},
		{"two forms", []*Param{form("a"), form("b")}, true, BodyForm},
		{"single file", []*Param{file("f")}, true, BodyMultipart},
		{"form and file", []*Param{form("caption"), file("f")}, true, BodyMultipart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ShouldEmbedBody(tc.ps); got != tc.want {
				t.Errorf("ShouldEmbedBody = %v, want %v", got, tc.want)
			}
			if got := BodyMediaOf(tc.ps); got != tc.kind {
				t.Errorf("BodyMediaOf = %v, want %v", got, tc.kind)
			}
		})
	}
}

func TestDependantBodyViews(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppBodies](t)
	fl := d.Flat()
	if len(fl.Body) != 3 || !ShouldEmbedBody(fl.Body) || BodyMediaOf(fl.Body) != BodyJSON {
		t.Errorf("flat body = %d embed=%v media=%v", len(fl.Body), ShouldEmbedBody(fl.Body), BodyMediaOf(fl.Body))
	}
	f := dependantOfT[ppForms](t).Flat()
	if BodyMediaOf(f.Body) != BodyForm || !ShouldEmbedBody(f.Body) {
		t.Errorf("form body media=%v embed=%v", BodyMediaOf(f.Body), ShouldEmbedBody(f.Body))
	}
	fi := dependantOfT[ppFiles](t).Flat()
	if BodyMediaOf(fi.Body) != BodyMultipart {
		t.Errorf("file body media = %v", BodyMediaOf(fi.Body))
	}
}

// ---------------------------------------------------------------------------
// Definition errors. Every message names the Go field and its tag, so that the
// cause is found without a debugger.

type (
	ppPathSlice struct {
		IDs []int `path:"ids"`
	}
	ppPathStruct struct {
		ID ppItem `path:"id"`
	}
	ppPathPtr struct {
		ID *int `path:"id"`
	}
	ppPathDef struct {
		ID int `path:"id" default:"1"`
	}
	ppQueryMap struct {
		M map[string]string `query:"m"`
	}
	ppQueryItems struct {
		Items []ppItem `query:"items"`
	}
	ppCookieList struct {
		C []string `cookie:"c"`
	}
	ppHeaderMap struct {
		H map[string]string `header:"h"`
	}
	ppFormStruct struct {
		F ppItem `form:"f"`
	}

	ppBodyAndForm struct {
		B ppItem `body:""`
		F string `form:"f"`
	}
	ppBodyAndFile struct {
		B ppItem                     `body:""`
		F *datastructures.UploadFile `file:"f"`
	}
	ppFileString struct {
		F string `file:"f"`
	}
	ppFileInts struct {
		F []int `file:"f"`
	}
	ppFileMin struct {
		F *datastructures.UploadFile `file:"f" min_length:"1"`
	}
	ppFileDefault struct {
		F []byte `file:"f" default:"abc"`
	}
	ppEnumIntQuery struct {
		N int `query:"n" enum:"1,2"`
	}
	ppEnumIntList struct {
		N []int `query:"n" items_enum:"1,2"`
	}
	ppFileItems struct {
		F []*datastructures.UploadFile `file:"f" items_min_length:"1"`
	}
	ppItemsOnScalar struct {
		N int `query:"n" items_gt:"1"`
	}
	ppItemsOKQuery struct {
		N []int    `query:"n" items_ge:"1" max_length:"3"`
		S []string `header:"s" items_enum:"a,b"`
	}
	ppEnumPtrInt struct {
		N *int `header:"n" enum:"1,2"`
	}
	ppEnumFloat struct {
		N float64 `cookie:"n" enum:"1.5"`
	}
	ppEnumBool struct {
		N bool `form:"n" enum:"true"`
	}
	ppEnumOKQuery struct {
		N string `query:"n" enum:"a,b"`
	}
	ppEnumOKBody struct {
		N int `body:"n,embed" enum:"1,2"`
	}
	ppBadDefault struct {
		N int `query:"n" default:"abc"`
	}
	ppBadJSONDef struct {
		T []string `query:"t" default:"a"`
	}
	ppBadListElem struct {
		T []int `query:"t" default:"[\"x\"]"`
	}
	ppBadOptList struct {
		T schema.Opt[[]int] `header:"t" default:"[1,\"y\"]"`
	}
	ppOptionalReq struct {
		F *datastructures.UploadFile `file:"f,optional" required:""`
	}
	ppOptionalOnQuery struct {
		Q string `query:"q,optional"`
	}
	ppGoodJSONDef struct {
		T []string `query:"t" default:"[\"a\",\"b\"]"`
	}
	ppTypo struct {
		X int `query:"x" maxlength:"3"`
	}
	ppTwoSources struct {
		X int `query:"x" depends:""`
	}
	ppMemberStruct struct {
		Inner ppNested `query:""`
	}
	ppNested       struct{ In ppItem }
	ppCookieMember struct {
		Inner ppCookieModel `cookie:""`
	}
	ppCookieModel struct{ Tags []string }
	ppUnknownKind struct {
		F func() `query:"f"`
	}
	ppDupAlias struct {
		A string   `query:"limit"`
		F ppFilter `query:""`
	}
	ppDupHeader struct {
		A string    `header:"Host-Name"`
		H ppHeaders `header:""`
	}
	ppDupModels struct {
		A ppFilter `query:""`
		B ppFilter `query:""`
	}
	ppDupDirect struct {
		A string `query:"q"`
		B string `query:"q"`
	}
	ppTwoBad struct {
		A []int          `path:"a"`
		B map[string]int `query:"b"`
		C string         `file:"c"`
	}
)

// Union parameters (docs/design/union.md §8.1): a union of scalars is a scalar, with
// a sequence among them a sequence, and a union with a complex member is a Build
// error in a text source.
type (
	ppComplexUnionQuery struct {
		U schema.Union2[ppItem, int] `query:"u"`
	}
	ppSeqUnionQuery struct {
		U schema.Union2[[]int, int] `query:"u"`
	}
	ppSeqUnionCookie struct {
		U schema.Union2[[]int, int] `cookie:"u"`
	}
	ppQueryUnion struct {
		U schema.Union2[int, string] `query:"u"`
	}
	ppPathUnion struct {
		U schema.Union2[int, string] `path:"u"`
	}
	ppHeaderUnion struct {
		U *schema.Union2[int, string] `header:"u"`
	}
	ppCookieUnion struct {
		U schema.Union2[int, string] `cookie:"u"`
	}
	ppFormUnion struct {
		U schema.Union2[int, string] `form:"u"`
	}
	ppQueryUnions struct {
		U []schema.Union2[int, string] `query:"u"`
	}
	ppBodyUnion struct {
		U schema.Union2[int, string] `body:""`
	}
)

func TestAnalyzeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  reflect.Type
		want []string // every substring must appear in the error
	}{
		{"path slice", reflect.TypeFor[ppPathSlice](), []string{"ppPathSlice.IDs", `path "ids"`, "scalar"}},
		{"path struct", reflect.TypeFor[ppPathStruct](), []string{"ppPathStruct.ID", "path", "struct"}},
		{"path pointer", reflect.TypeFor[ppPathPtr](), []string{"ppPathPtr.ID", "path parameter", "required"}},
		{"path default", reflect.TypeFor[ppPathDef](), []string{"ppPathDef.ID", "path parameter", "default"}},
		{"query map", reflect.TypeFor[ppQueryMap](), []string{"ppQueryMap.M", `query "m"`, "scalar", "list", "struct"}},
		{"query list of structs", reflect.TypeFor[ppQueryItems](), []string{"ppQueryItems.Items", `query "items"`, "scalar"}},
		{"cookie list", reflect.TypeFor[ppCookieList](), []string{"ppCookieList.C", `cookie "c"`, "list"}},
		{"header map", reflect.TypeFor[ppHeaderMap](), []string{"ppHeaderMap.H", `header "h"`}},
		{"form struct", reflect.TypeFor[ppFormStruct](), []string{"ppFormStruct.F", `form "f"`}},
		{"body and form", reflect.TypeFor[ppBodyAndForm](), []string{"ppBodyAndForm", "body", "form", "ppBodyAndForm.B", "ppBodyAndForm.F"}},
		{"body and file", reflect.TypeFor[ppBodyAndFile](), []string{"ppBodyAndFile", "body", "file"}},
		{"file of string", reflect.TypeFor[ppFileString](), []string{"ppFileString.F", `file "f"`, "*fastapi.UploadFile", "[]byte"}},
		{"file of ints", reflect.TypeFor[ppFileInts](), []string{"ppFileInts.F", `file "f"`}},
		{"file with a constraint", reflect.TypeFor[ppFileMin](), []string{"ppFileMin.F", `file "f"`, "min_length"}},
		{"file with a default", reflect.TypeFor[ppFileDefault](), []string{"ppFileDefault.F", "default"}},
		{"enum of ints in a query", reflect.TypeFor[ppEnumIntQuery](), []string{"ppEnumIntQuery.N", `query "n"`, "enum", "string", "literal_error"}},
		{"enum of ints behind a pointer in a header", reflect.TypeFor[ppEnumPtrInt](), []string{"ppEnumPtrInt.N", `header "n"`, "enum"}},
		{"enum of floats in a cookie", reflect.TypeFor[ppEnumFloat](), []string{"ppEnumFloat.N", `cookie "n"`, "enum"}},
		{"enum of bools in a form", reflect.TypeFor[ppEnumBool](), []string{"ppEnumBool.N", `form "n"`, "enum"}},
		{"enum of ints in a repeated query", reflect.TypeFor[ppEnumIntList](), []string{"ppEnumIntList.N", `query "n"`, "enum", "literal_error"}},
		{"file list with an element constraint", reflect.TypeFor[ppFileItems](), []string{"ppFileItems.F", `file "f"`, "items_"}},
		{"items_ on a scalar", reflect.TypeFor[ppItemsOnScalar](), []string{"ppItemsOnScalar.N", "items_"}},
		{"bad scalar default", reflect.TypeFor[ppBadDefault](), []string{"ppBadDefault.N", `query "n"`, "default", `"abc"`}},
		{"bad json default", reflect.TypeFor[ppBadJSONDef](), []string{"ppBadJSONDef.T", `query "t"`, "default", "JSON"}},
		{"bad element of a list default", reflect.TypeFor[ppBadListElem](), []string{"ppBadListElem.T", `query "t"`, "default", "valid"}},
		{"bad element of an Opt list default", reflect.TypeFor[ppBadOptList](), []string{"ppBadOptList.T", `header "t"`, "default"}},
		{"optional and required", reflect.TypeFor[ppOptionalReq](), []string{"ppOptionalReq.F", `file "f"`, "optional", "required"}},
		{"optional outside a file tag", reflect.TypeFor[ppOptionalOnQuery](), []string{"ppOptionalOnQuery.Q", "unknown option"}},
		{"typo in a tag", reflect.TypeFor[ppTypo](), []string{"ppTypo.X", "maxlength", "max_length"}},
		{"two source tags", reflect.TypeFor[ppTwoSources](), []string{"ppTwoSources.X", "more than one source tag"}},
		{"model member is a struct", reflect.TypeFor[ppMemberStruct](), []string{"ppMemberStruct.Inner", `query ""`, "ppNested.In", "scalar"}},
		{"cookie model member is a list", reflect.TypeFor[ppCookieMember](), []string{"ppCookieMember.Inner", "ppCookieModel.Tags", "cookie"}},
		{"unsupported type", reflect.TypeFor[ppUnknownKind](), []string{"ppUnknownKind.F", `query "f"`}},
		{"member collides with a scalar", reflect.TypeFor[ppDupAlias](), []string{"ppDupAlias", `"limit"`, "ppDupAlias.A", "ppDupAlias.F"}},
		{"header collision ignores case", reflect.TypeFor[ppDupHeader](), []string{"ppDupHeader", `"host-name"`, "ppDupHeader.A", "ppDupHeader.H"}},
		{"two models share names", reflect.TypeFor[ppDupModels](), []string{"ppDupModels", `"limit"`, "ppDupModels.A", "ppDupModels.B"}},
		{"duplicate query names", reflect.TypeFor[ppDupDirect](), []string{"ppDupDirect", `"q"`}},
		{"not a struct", reflect.TypeFor[int](), []string{"int", "struct"}},
		{"union with a model in a query", reflect.TypeFor[ppComplexUnionQuery](), []string{"ppComplexUnionQuery.U", `query "u"`, "scalar"}},
		{"union with a list in a cookie", reflect.TypeFor[ppSeqUnionCookie](), []string{"ppSeqUnionCookie.U", `cookie "u"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := DependantOf(tc.typ)
			if err == nil {
				t.Fatalf("no error for %v", tc.typ)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error does not contain %q:\n%v", w, err)
				}
			}
		})
	}
}

func TestAnalyzeAcceptsValidDefinitions(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[ppEnumOKQuery](),
		reflect.TypeFor[ppEnumOKBody](), // an integer enum is fine for a JSON body
		reflect.TypeFor[ppItemsOKQuery](),
		reflect.TypeFor[ppGoodJSONDef](),
		reflect.TypeFor[ppBodyUnion](), // a union is fine as a JSON body
		reflect.TypeFor[ppPathUnion](),
		reflect.TypeFor[ppQueryUnion](),
		reflect.TypeFor[ppHeaderUnion](),
		reflect.TypeFor[ppCookieUnion](),
		reflect.TypeFor[ppFormUnion](),
		reflect.TypeFor[ppQueryUnions](),
		reflect.TypeFor[ppSeqUnionQuery](),
		reflect.TypeFor[struct{}](),
	} {
		if _, err := DependantOf(typ); err != nil {
			t.Errorf("%v: %v", typ, err)
		}
	}
}

func TestAnalyzeAggregatesEveryError(t *testing.T) {
	t.Parallel()
	_, err := DependantOf(reflect.TypeFor[ppTwoBad]())
	if err == nil {
		t.Fatal("no error")
	}
	n := len(FlattenErrors(nil, err))
	if n != 3 {
		t.Errorf("%d errors, want 3 (one per bad field):\n%v", n, err)
	}
	for _, w := range []string{"ppTwoBad.A", "ppTwoBad.B", "ppTwoBad.C"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error does not mention %s:\n%v", w, err)
		}
	}
}

func TestDependantOfIsCached(t *testing.T) {
	t.Parallel()
	a, err := DependantOf(reflect.TypeFor[ppScalars]())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := DependantOf(reflect.TypeFor[ppScalars]())
	if a != b {
		t.Error("the dependant of a type is analysed once")
	}
	_, e1 := DependantOf(reflect.TypeFor[ppQueryMap]())
	_, e2 := DependantOf(reflect.TypeFor[ppQueryMap]())
	if e1 == nil || e1 != e2 {
		t.Error("an error result is cached too")
	}
}

func TestShapeOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		want shape
	}{
		{reflect.TypeFor[int](), shapeScalar},
		{reflect.TypeFor[*string](), shapeScalar},
		{reflect.TypeFor[schema.Opt[int]](), shapeScalar},
		{reflect.TypeFor[[]byte](), shapeScalar},
		{reflect.TypeFor[time.Time](), shapeScalar},
		{reflect.TypeFor[time.Duration](), shapeScalar},
		{reflect.TypeFor[any](), shapeScalar},
		{reflect.TypeFor[[]string](), shapeSeq},
		{reflect.TypeFor[*[]int](), shapeSeq},
		{reflect.TypeFor[schema.Opt[[]string]](), shapeSeq},
		{reflect.TypeFor[[2]int](), shapeSeq},
		{reflect.TypeFor[[]*int](), shapeSeq},
		{reflect.TypeFor[[][]string](), shapeComplex},
		{reflect.TypeFor[[]ppItem](), shapeComplex},
		{reflect.TypeFor[map[string]string](), shapeComplex},
		{reflect.TypeFor[ppItem](), shapeComplex},
		{reflect.TypeFor[*ppItem](), shapeComplex},
		// the parameter shapes of unions (docs/design/union.md §8.1)
		{reflect.TypeFor[schema.Union2[int, string]](), shapeScalar},
		{reflect.TypeFor[*schema.Union2[int, string]](), shapeScalar},
		{reflect.TypeFor[[]schema.Union2[int, string]](), shapeSeq},
		{reflect.TypeFor[schema.Union2[[]int, int]](), shapeSeq},
		{reflect.TypeFor[schema.Union2[[]int, []string]](), shapeSeq},
		{reflect.TypeFor[schema.Union2[ppItem, int]](), shapeComplex},
		{reflect.TypeFor[schema.Union2[[]ppItem, int]](), shapeComplex},
		{reflect.TypeFor[[]schema.Union2[ppItem, int]](), shapeComplex},
	}
	for _, tc := range tests {
		typ, err := schema.Compile(tc.typ)
		if err != nil {
			t.Fatalf("%v: %v", tc.typ, err)
		}
		if got := shapeOf(typ); got != tc.want {
			t.Errorf("shapeOf(%v) = %v, want %v", tc.typ, got, tc.want)
		}
	}
}
