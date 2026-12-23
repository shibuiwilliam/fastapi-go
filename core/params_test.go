package core

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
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
func dependantOfT[T any](t *testing.T) *dependant {
	t.Helper()
	d, err := dependantOf(reflect.TypeFor[T]())
	if err != nil {
		t.Fatalf("dependantOf(%v): %v", reflect.TypeFor[T](), err)
	}
	return d
}

// ppParam finds the parameter of the Go field name in ps.
func ppParam(t *testing.T, ps []*param, goName string) *param {
	t.Helper()
	for _, p := range ps {
		if p.goName == goName {
			return p
		}
	}
	t.Fatalf("no parameter for field %s in %v", goName, ppNames(ps))
	return nil
}

func ppNames(ps []*param) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.goName + "=" + p.alias
	}
	return out
}

func ppAliases(ps []*param) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.alias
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

	eqStrings(t, "path", ppAliases(d.path), []string{"item_id", "derived"})
	eqStrings(t, "query", ppAliases(d.query), []string{"q", "limit", "tag", "opt_tag", "since"})
	eqStrings(t, "header", ppAliases(d.header), []string{"x-token", "x_real", "user-agent"})
	eqStrings(t, "cookie", ppAliases(d.cookie), []string{"session_id"})
	if len(d.body) != 0 || len(d.deps) != 0 || len(d.injects) != 0 {
		t.Errorf("unexpected body/deps/injects: %d/%d/%d", len(d.body), len(d.deps), len(d.injects))
	}

	tests := []struct {
		list     []*param
		field    string
		source   schema.Source
		kind     schema.Kind
		required bool
		multi    bool
		pick     pickRule
	}{
		{d.path, "ItemID", schema.SourcePath, schema.KindInt, true, false, pickSingle},
		{d.path, "Derived", schema.SourcePath, schema.KindInt, true, false, pickSingle},
		{d.query, "Q", schema.SourceQuery, schema.KindPtr, false, false, pickLast},
		{d.query, "Limit", schema.SourceQuery, schema.KindInt, false, false, pickLast},
		{d.query, "Tags", schema.SourceQuery, schema.KindSlice, true, true, pickLast},
		{d.query, "OptTags", schema.SourceQuery, schema.KindPtr, false, true, pickLast},
		{d.query, "Since", schema.SourceQuery, schema.KindTime, true, false, pickLast},
		{d.header, "XToken", schema.SourceHeader, schema.KindString, true, false, pickFirst},
		{d.header, "Real", schema.SourceHeader, schema.KindString, true, false, pickFirst},
		{d.header, "Agents", schema.SourceHeader, schema.KindSlice, true, true, pickFirst},
		{d.cookie, "Session", schema.SourceCookie, schema.KindString, true, false, pickSingle},
	}
	for _, tc := range tests {
		t.Run(tc.field, func(t *testing.T) {
			t.Parallel()
			p := ppParam(t, tc.list, tc.field)
			if p.source != tc.source {
				t.Errorf("source = %v, want %v", p.source, tc.source)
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
			if p.model != nil {
				t.Errorf("a scalar parameter has a param model")
			}
		})
	}

	// Constraints and metadata are carried to the OpenAPI generator and to the
	// extraction code: the type node is the constrained derived node.
	id := ppParam(t, d.path, "ItemID")
	if id.typ.Constraints == nil || id.typ.Constraints.Ge == nil || id.typ.Base == nil {
		t.Errorf("path ge:\"1\" not applied: %+v", id.typ.Constraints)
	}
	q := ppParam(t, d.query, "Q")
	if q.meta.Description == nil || *q.meta.Description != "search" {
		t.Errorf("description = %v", q.meta.Description)
	}
	if !q.inSchema() {
		t.Errorf("a parameter is documented unless it is hidden")
	}
	lim := ppParam(t, d.query, "Limit")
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
	if h := ppParam(t, d.query, "Hidden"); h.inSchema() {
		t.Error("hidden parameter is in the schema")
	}
	if p := ppParam(t, d.query, "Deprecated"); !p.meta.Deprecated {
		t.Error("deprecated not recorded")
	}
	tt := ppParam(t, d.query, "Titled")
	if tt.meta.Title == nil || *tt.meta.Title != "T" || string(tt.meta.Examples) != `["a","b"]` ||
		tt.meta.Format == nil || *tt.meta.Format != "password" {
		t.Errorf("meta = %+v", tt.meta)
	}
	// `required` makes a nullable pointer required (api.md §4.2).
	if r := ppParam(t, d.query, "Req"); !r.required {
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
	eqStrings(t, "body", ppAliases(d.body), []string{"item", "importance", "opt"})
	item := ppParam(t, d.body, "Item")
	if item.source != schema.SourceBody || item.typ.Kind != schema.KindStruct || !item.required || item.embed {
		t.Errorf("Item = %+v", item)
	}
	if c := ppParam(t, d.body, "Count"); !c.embed || c.typ.Kind != schema.KindInt {
		t.Errorf("Count embed=%v kind=%v", c.embed, c.typ.Kind)
	}
	if o := ppParam(t, d.body, "Opt"); o.required {
		t.Error("a pointer body is optional")
	}
	if len(d.path)+len(d.query)+len(d.header)+len(d.cookie) != 0 {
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
	for _, p := range d.body {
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
	for _, p := range append(slicesClone(d.query), d.header...) {
		if !p.multi || p.required && p.hasDefault() {
			t.Errorf("%s: multi=%v required=%v", p.goName, p.multi, p.required)
		}
	}
	if ppParam(t, d.query, "Tags").required {
		t.Error("Opt[[]string] is optional")
	}
}

func slicesClone(ps []*param) []*param { return append([]*param(nil), ps...) }

func TestDependantOfConcurrent(t *testing.T) {
	t.Parallel()
	types := []reflect.Type{reflect.TypeFor[ppScalars](), reflect.TypeFor[ppModels](), reflect.TypeFor[ppQueryMap](), reflect.TypeFor[ppFiles]()}
	var wg sync.WaitGroup
	results := make([][]*dependant, len(types))
	for i := range results {
		results[i] = make([]*dependant, 16)
	}
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i, typ := range types {
				d, _ := dependantOf(typ)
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
	eqStrings(t, "body", ppAliases(d.body), []string{"username", "tags", "skip"})
	for _, p := range d.body {
		if p.source != schema.SourceForm {
			t.Errorf("%s source = %v", p.goName, p.source)
		}
		if p.pick != pickLast {
			t.Errorf("%s pick = %v, want last value (Starlette FormData.get)", p.goName, p.pick)
		}
	}
	if !ppParam(t, d.body, "Tags").multi {
		t.Error("form []string is multi-valued")
	}
	if ppParam(t, d.body, "Skip").required {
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
		p := ppParam(t, d.body, tc.field)
		if p.source != schema.SourceFile || p.alias != tc.alias || p.file != tc.kind || p.required != tc.required {
			t.Errorf("%s = source %v alias %q file %v required %v, want file %v alias %q required %v",
				tc.field, p.source, p.alias, p.file, p.required, tc.kind, tc.alias, tc.required)
		}
	}
	if c := ppParam(t, d.body, "Caption"); c.source != schema.SourceForm || c.file != fileNone {
		t.Errorf("Caption = %+v", c)
	}
	if !ppParam(t, d.body, "Many").multi || !ppParam(t, d.body, "RawMany").multi {
		t.Error("[]*UploadFile and [][]byte are multi-valued")
	}
}

// ---------------------------------------------------------------------------
// Injection, dependencies, hooks.

type ppInject struct {
	R    *Request
	WS   *WebSocket
	C    HTTPConnection
	Resp *responses.Response
	BG   *responses.BackgroundTasks
	S    di.SecurityScopes
	Q    string `query:"q"`
}

func TestAnalyzeInjection(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppInject](t)
	want := []struct {
		goName string
		kind   reflectx.InjectKind
	}{
		{"R", reflectx.InjectRequest},
		{"WS", reflectx.InjectWebSocket},
		{"C", reflectx.InjectHTTPConnection},
		{"Resp", reflectx.InjectResponse},
		{"BG", reflectx.InjectBackgroundTasks},
		{"S", reflectx.InjectSecurityScopes},
	}
	if len(d.injects) != len(want) {
		t.Fatalf("injects = %d, want %d", len(d.injects), len(want))
	}
	for i, w := range want {
		if d.injects[i].goName != w.goName || d.injects[i].kind != w.kind {
			t.Errorf("injects[%d] = %s/%v, want %s/%v", i, d.injects[i].goName, d.injects[i].kind, w.goName, w.kind)
		}
	}
	if len(d.query) != 1 {
		t.Errorf("query = %d, want 1: injected fields are not parameters", len(d.query))
	}
}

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
	if len(d.deps) != 3 {
		t.Fatalf("deps = %d, want 3", len(d.deps))
	}
	u, s, p := d.deps[0], d.deps[1], d.deps[2]
	if u.goName != "User" || u.typ != reflect.TypeFor[ppUser]() || u.security || !u.opts.NoCache || u.opts.Scope != reflectx.DepScopeFunction {
		t.Errorf("User = %+v", u)
	}
	if s.goName != "Sec" || !s.security || !reflect.DeepEqual(s.scopes, []string{"me", "items"}) || s.opts.MaxConcurrency != 2 {
		t.Errorf("Sec = %+v", s)
	}
	if p.typ != reflect.TypeFor[*ppUser]() {
		t.Errorf("Ptr type = %v", p.typ)
	}
	if len(d.query)+len(d.body)+len(d.injects) != 0 {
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
	if !d.hasResolve || !d.hasCleanup {
		t.Errorf("hooks = resolve %v cleanup %v, want both", d.hasResolve, d.hasCleanup)
	}
	r := dependantOfT[ppResolveOnly](t)
	if !r.hasResolve || r.hasCleanup {
		t.Errorf("hooks = resolve %v cleanup %v, want resolve only", r.hasResolve, r.hasCleanup)
	}
	if n := dependantOfT[ppScalars](t); n.hasResolve || n.hasCleanup {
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
	eqStrings(t, "query", ppAliases(d.query), []string{"skip", "limit"})
	// The compiled plan sets a field of the embedded struct through its index path.
	root := reflect.New(reflect.TypeFor[ppEmbeds]()).Elem()
	skip := ppParam(t, d.query, "Skip")
	skip.slot.of(root).SetInt(7)
	ppParam(t, d.query, "Limit").slot.of(root).SetInt(9)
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
	ppParam(t, d.query, "Skip").slot.of(root).SetInt(5)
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
	f := ppParam(t, d.query, "F")
	if f.model == nil || f.alias != "" || f.typ == nil || f.typ.Kind != schema.KindStruct {
		t.Fatalf("F = %+v", f)
	}
	if f.model.extra != reflectx.ExtraForbid || f.model.ptr {
		t.Errorf("model extra = %v ptr = %v", f.model.extra, f.model.ptr)
	}
	if !f.required {
		t.Error("a non-pointer model is always built (FastAPI: annotation is model): required")
	}
	eqStrings(t, "members", ppAliases(f.model.members), []string{"limit", "offset", "order_by", "tags"})
	lim := ppParam(t, f.model.members, "Limit")
	if lim.source != schema.SourceQuery || lim.required || !lim.hasDefault() || lim.typ.Constraints == nil ||
		lim.typ.Constraints.Gt == nil || lim.pick != pickLast || lim.multi {
		t.Errorf("Limit member = %+v", lim)
	}
	if tg := ppParam(t, f.model.members, "Tags"); !tg.multi || !tg.required {
		t.Errorf("Tags member multi=%v required=%v", tg.multi, tg.required)
	}
	// A member is set through its index inside the model struct.
	mv := reflect.New(f.model.goType).Elem()
	lim.slot.of(mv).SetInt(50)
	if mv.Interface().(ppFilter).Limit != 50 {
		t.Error("member slot did not address Limit")
	}

	p := ppParam(t, d.query, "P")
	if p.model == nil || !p.model.ptr || p.required {
		t.Errorf("P = ptr %v required %v, want an optional pointer model", p.model.ptr, p.required)
	}

	// Header model: kebab-case from the field name; an explicit json name is kept
	// (FastAPI: convert_underscores applies only when alias == name).
	h := ppParam(t, d.header, "H")
	eqStrings(t, "header members", ppAliases(h.model.members),
		[]string{"host-name", "X_Tag", "save-data", "traces", "if-none-match"})
	for _, m := range h.model.members {
		if m.source != schema.SourceHeader || m.pick != pickFirst {
			t.Errorf("header member %s: source %v pick %v", m.goName, m.source, m.pick)
		}
	}
	if !ppParam(t, h.model.members, "Traces").multi {
		t.Error("header member []string is multi-valued")
	}

	c := ppParam(t, d.cookie, "C")
	eqStrings(t, "cookie members", ppAliases(c.model.members), []string{"session_id", "tracker"})
	if c.model.extra != reflectx.ExtraForbid {
		t.Errorf("cookie model extra = %v", c.model.extra)
	}

	fm := ppParam(t, d.body, "FM")
	if fm.source != schema.SourceForm || fm.model == nil || fm.model.members[0].source != schema.SourceForm {
		t.Errorf("FM = %+v", fm)
	}

	// The flat view expands models into their members (FastAPI:
	// _get_flat_fields_from_params), for the OpenAPI parameters.
	fl := d.flat()
	var qn []string
	for _, q := range fl.query {
		qn = append(qn, q.alias)
	}
	eqStrings(t, "flat query", qn, []string{
		"limit", "offset", "order_by", "tags", "page", "size"})
	if len(fl.header) != 5 || len(fl.cookie) != 2 {
		t.Errorf("flat header/cookie = %d/%d", len(fl.header), len(fl.cookie))
	}
}

// ---------------------------------------------------------------------------
// Body distribution (docs/reference/fastapi-core.md §6, _should_embed_body_fields).

func TestShouldEmbedBody(t *testing.T) {
	t.Parallel()
	body := func(alias string, embed bool) *param {
		return &param{goName: alias, alias: alias, source: schema.SourceBody, embed: embed}
	}
	form := func(alias string) *param {
		return &param{goName: alias, alias: alias, source: schema.SourceForm}
	}
	formModel := func(alias string) *param {
		return &param{goName: alias, alias: alias, source: schema.SourceForm, model: &paramModel{}}
	}
	file := func(alias string) *param {
		return &param{goName: alias, alias: alias, source: schema.SourceFile}
	}
	tests := []struct {
		name string
		ps   []*param
		want bool
		kind bodyMedia
	}{
		{"no body", nil, false, bodyNone},
		{"single model", []*param{body("item", false)}, false, bodyJSON},
		{"single with embed", []*param{body("item", true)}, true, bodyJSON},
		{"two params", []*param{body("item", false), body("user", false)}, true, bodyJSON},
		{"same name twice (a dependency repeats it)", []*param{body("item", false), body("item", false)}, false, bodyJSON},
		{"embed on the first only", []*param{body("a", true), body("a", false)}, true, bodyJSON},
		{"embed on the second only", []*param{body("a", false), body("a", true)}, false, bodyJSON},
		{"single form scalar", []*param{form("username")}, true, bodyForm},
		{"single form model", []*param{formModel("login")}, false, bodyForm},
		{"form model twice", []*param{formModel("login"), formModel("login")}, false, bodyForm},
		{"form model then scalar of the same name", []*param{formModel("x"), form("x")}, true, bodyForm},
		{"two forms", []*param{form("a"), form("b")}, true, bodyForm},
		{"single file", []*param{file("f")}, true, bodyMultipart},
		{"form and file", []*param{form("caption"), file("f")}, true, bodyMultipart},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldEmbedBody(tc.ps); got != tc.want {
				t.Errorf("shouldEmbedBody = %v, want %v", got, tc.want)
			}
			if got := bodyMediaOf(tc.ps); got != tc.kind {
				t.Errorf("bodyMediaOf = %v, want %v", got, tc.kind)
			}
		})
	}
}

func TestDependantBodyViews(t *testing.T) {
	t.Parallel()
	d := dependantOfT[ppBodies](t)
	fl := d.flat()
	if len(fl.body) != 3 || !shouldEmbedBody(fl.body) || bodyMediaOf(fl.body) != bodyJSON {
		t.Errorf("flat body = %d embed=%v media=%v", len(fl.body), shouldEmbedBody(fl.body), bodyMediaOf(fl.body))
	}
	f := dependantOfT[ppForms](t).flat()
	if bodyMediaOf(f.body) != bodyForm || !shouldEmbedBody(f.body) {
		t.Errorf("form body media=%v embed=%v", bodyMediaOf(f.body), shouldEmbedBody(f.body))
	}
	fi := dependantOfT[ppFiles](t).flat()
	if bodyMediaOf(fi.body) != bodyMultipart {
		t.Errorf("file body media = %v", bodyMediaOf(fi.body))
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := dependantOf(tc.typ)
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
		reflect.TypeFor[ppGoodJSONDef](),
		reflect.TypeFor[struct{}](),
	} {
		if _, err := dependantOf(typ); err != nil {
			t.Errorf("%v: %v", typ, err)
		}
	}
}

func TestAnalyzeAggregatesEveryError(t *testing.T) {
	t.Parallel()
	_, err := dependantOf(reflect.TypeFor[ppTwoBad]())
	if err == nil {
		t.Fatal("no error")
	}
	n := len(flatten(nil, err))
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
	a, err := dependantOf(reflect.TypeFor[ppScalars]())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := dependantOf(reflect.TypeFor[ppScalars]())
	if a != b {
		t.Error("the dependant of a type is analysed once")
	}
	_, e1 := dependantOf(reflect.TypeFor[ppQueryMap]())
	_, e2 := dependantOf(reflect.TypeFor[ppQueryMap]())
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
