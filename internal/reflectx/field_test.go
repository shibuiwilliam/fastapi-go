package reflectx

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Stand-ins for the injection types of the root package. classifyInject is
// pointed at this package so that no import of the root package is needed.
type (
	Request         struct{}
	WebSocket       struct{}
	Response        struct{}
	BackgroundTasks struct{}
	SecurityScopes  struct{ Scopes []string }
	HTTPConnection  interface{ Foo() }
)

type Opt[T any] struct{ v T }

var testOpts = Options{
	Inject: func(t reflect.Type) InjectKind { return classifyInject(t, thisPkg) },
	IsOpt:  func(t reflect.Type) bool { return isOptType(t, thisPkg) },
}

var thisPkg = reflect.TypeFor[Request]().PkgPath()

type (
	body       struct{ Name string }
	pagination struct {
		Skip  int `query:"skip" default:"0" ge:"0"`
		Limit int `query:"limit" default:"100" le:"1000"`
	}
	token string
)

type readItemIn struct {
	ItemID  int        `path:"item_id" ge:"1"`
	Q       *string    `query:"q" max_length:"50"`
	XToken  string     `header:""`
	Session string     `cookie:"session_id"`
	Item    body       `body:""`
	Page    pagination `depends:"nocache,max_concurrency=2"`
	Tok     token      `security:"me items"`
	Req     *Request
	WS      *WebSocket
	Resp    *Response
	BG      *BackgroundTasks
	Scopes  SecurityScopes
	Conn    HTTPConnection
	Skipped string
	hidden  int
	_       struct{}
}

func fieldByName(t *testing.T, p *Plan, name string) *Field {
	t.Helper()
	for i := range p.Fields {
		if p.Fields[i].GoName == name {
			return &p.Fields[i]
		}
	}
	t.Fatalf("field %s not in plan; have %v", name, fieldNames(p))
	return nil
}

func fieldNames(p *Plan) []string {
	var n []string
	for _, f := range p.Fields {
		n = append(n, f.GoName)
	}
	return n
}

func TestBuildPlanBasic(t *testing.T) {
	t.Parallel()
	p, err := BuildPlan(reflect.TypeFor[readItemIn](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ItemID", "Q", "XToken", "Session", "Item", "Page", "Tok", "Req", "WS", "Resp", "BG", "Scopes", "Conn"}
	if got := fieldNames(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}

	f := fieldByName(t, p, "ItemID")
	if f.Source() != SourcePath || f.Alias != "item_id" || !f.Required || f.Inject != InjectNone || f.IsModel {
		t.Errorf("ItemID = %+v", f)
	}
	if c := f.Tags.Constraints; c.Ge == nil || c.Ge.Int != 1 {
		t.Errorf("ItemID.Ge = %+v", c.Ge)
	}

	f = fieldByName(t, p, "Q")
	if f.Source() != SourceQuery || f.Alias != "q" || f.Required || !f.Ptr {
		t.Errorf("Q = %+v", f)
	}
	f = fieldByName(t, p, "XToken")
	if f.Source() != SourceHeader || f.Alias != "x-token" || !f.Required {
		t.Errorf("XToken = %+v", f)
	}
	f = fieldByName(t, p, "Session")
	if f.Source() != SourceCookie || f.Alias != "session_id" {
		t.Errorf("Session = %+v", f)
	}
	f = fieldByName(t, p, "Item")
	if f.Source() != SourceBody || f.Alias != "item" || !f.Required {
		t.Errorf("Item = %+v", f)
	}
	f = fieldByName(t, p, "Page")
	if f.Source() != SourceDepends || f.Required || !f.Tags.Source.Dep.NoCache || f.Tags.Source.Dep.MaxConcurrency != 2 {
		t.Errorf("Page = %+v", f)
	}
	f = fieldByName(t, p, "Tok")
	if f.Source() != SourceSecurity || !reflect.DeepEqual(f.Tags.Source.Scopes, []string{"me", "items"}) {
		t.Errorf("Tok = %+v", f)
	}
	for name, kind := range map[string]InjectKind{
		"Req": InjectRequest, "WS": InjectWebSocket, "Resp": InjectResponse,
		"BG": InjectBackgroundTasks, "Scopes": InjectSecurityScopes, "Conn": InjectHTTPConnection,
	} {
		f := fieldByName(t, p, name)
		if f.Inject != kind || f.Source() != SourceNone || f.Required {
			t.Errorf("%s = %+v, want inject %v", name, f, kind)
		}
	}
}

func TestInjectKindString(t *testing.T) {
	t.Parallel()
	for k := InjectNone; k <= InjectSecurityScopes; k++ {
		if k.String() == "" || strings.HasPrefix(k.String(), "InjectKind(") {
			t.Errorf("InjectKind(%d).String() = %q", k, k.String())
		}
	}
	for s := SourceNone; s <= SourceSecurity; s++ {
		if strings.HasPrefix(s.String(), "Source(") {
			t.Errorf("Source(%d).String() = %q", s, s.String())
		}
	}
}

func TestClassifyInject(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		want InjectKind
	}{
		{reflect.TypeFor[*Request](), InjectRequest},
		{reflect.TypeFor[Request](), InjectNone}, // must be a pointer
		{reflect.TypeFor[*WebSocket](), InjectWebSocket},
		{reflect.TypeFor[HTTPConnection](), InjectHTTPConnection},
		{reflect.TypeFor[*Response](), InjectResponse},
		{reflect.TypeFor[*BackgroundTasks](), InjectBackgroundTasks},
		{reflect.TypeFor[SecurityScopes](), InjectSecurityScopes},
		{reflect.TypeFor[*SecurityScopes](), InjectNone},
		{reflect.TypeFor[string](), InjectNone},
		{reflect.TypeFor[*time.Time](), InjectNone},
	}
	for _, c := range tests {
		if got := classifyInject(c.typ, thisPkg); got != c.want {
			t.Errorf("classifyInject(%v) = %v, want %v", c.typ, got, c.want)
		}
	}
	// A type of the same name in another package is not an injection type.
	if got := classifyInject(reflect.TypeFor[time.Time](), thisPkg); got != InjectNone {
		t.Errorf("time.Time classified as %v", got)
	}
	// The default classifier looks at the module's root package only.
	if got := DefaultInject(reflect.TypeFor[*Request]()); got != InjectNone {
		t.Errorf("DefaultInject accepted a foreign Request: %v", got)
	}
	if RootPkg != "github.com/shibuiwilliam/fastapi-go" {
		t.Errorf("RootPkg = %q", RootPkg)
	}
}

func TestIsOptType(t *testing.T) {
	t.Parallel()
	if !isOptType(reflect.TypeFor[Opt[int]](), thisPkg) {
		t.Error("Opt[int] not recognised")
	}
	if isOptType(reflect.TypeFor[*Opt[int]](), thisPkg) {
		t.Error("pointer to opt recognised")
	}
	if isOptType(reflect.TypeFor[body](), thisPkg) || isOptType(reflect.TypeFor[int](), thisPkg) {
		t.Error("non-opt recognised")
	}
	if isOptType(reflect.TypeFor[Opt[int]](), "other/pkg") {
		t.Error("opt from another package recognised")
	}
}

type commonIn struct {
	Limit int `query:"limit" default:"10"`
}

type withEmbedded struct {
	commonIn
	*PtrEmbedded
	ID int `path:"id"`
}

type PtrEmbedded struct {
	Offset int `query:"offset" default:"0"`
}

// Pager is exported so that a tagged embedded field of this type is settable.
type Pager struct {
	Limit int `query:"limit" default:"10"`
}

type withTaggedEmbedded struct {
	Pager `depends:""`
}

type withUnexportedPtrEmbedded struct {
	*unexportedPtr
}
type unexportedPtr struct {
	A int `query:"a"`
}

func TestBuildPlanEmbedded(t *testing.T) {
	t.Parallel()
	p, err := BuildPlan(reflect.TypeFor[withEmbedded](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fieldNames(p), []string{"Limit", "Offset", "ID"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	if got := fieldByName(t, p, "Limit").Index; !reflect.DeepEqual(got, []int{0, 0}) {
		t.Errorf("Limit.Index = %v", got)
	}
	if got := fieldByName(t, p, "Offset").Index; !reflect.DeepEqual(got, []int{1, 0}) {
		t.Errorf("Offset.Index = %v", got)
	}
	if got := fieldByName(t, p, "ID").Index; !reflect.DeepEqual(got, []int{2}) {
		t.Errorf("ID.Index = %v", got)
	}

	// Field.Value follows indices, allocating nil embedded pointers when asked.
	var in withEmbedded
	rv := reflect.ValueOf(&in).Elem()
	off := fieldByName(t, p, "Offset")
	if _, ok := off.Value(rv, false); ok {
		t.Error("Value(alloc=false) through nil embedded pointer reported ok")
	}
	v, ok := off.Value(rv, true)
	if !ok {
		t.Fatal("Value(alloc=true) failed")
	}
	v.SetInt(7)
	if in.PtrEmbedded == nil || in.Offset != 7 {
		t.Errorf("embedded pointer not allocated/set: %+v", in)
	}
	if v, ok := fieldByName(t, p, "Limit").Value(rv, false); !ok || !v.CanSet() {
		t.Errorf("Limit value ok=%v", ok)
	}

	// A tagged embedded struct is one field, not flattened.
	p, err = BuildPlan(reflect.TypeFor[withTaggedEmbedded](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if got := fieldNames(p); !reflect.DeepEqual(got, []string{"Pager"}) || p.Fields[0].Source() != SourceDepends {
		t.Errorf("fields = %v", got)
	}

	// Allocating a nil pointer to an unexported embedded type is impossible.
	_, err = BuildPlan(reflect.TypeFor[withUnexportedPtrEmbedded](), testOpts)
	if err == nil || !strings.Contains(err.Error(), "unexported") {
		t.Errorf("err = %v", err)
	}
}

func TestBuildPlanErrors(t *testing.T) {
	t.Parallel()
	type pathPtr struct {
		ID *int `path:"id"`
	}
	type pathDefault struct {
		ID int `path:"id" default:"1"`
	}
	type pathOpt struct {
		ID Opt[int] `path:"id"`
	}
	type twoSources struct {
		A int `path:"a" query:"a"`
	}
	type unexportedTagged struct {
		a int `query:"a"`
	}
	type requiredOnValue struct {
		A int `query:"a" required:""`
	}
	type requiredWithDefault struct {
		A *int `query:"a" required:"" default:"1"`
	}
	// go vet rejects a literal malformed tag, so build the type dynamically.
	malformed := reflect.StructOf([]reflect.StructField{
		{Name: "A", Type: reflect.TypeFor[int](), Tag: `query:"a" ge:5`},
	})
	type modelWithName struct {
		F pagination `query:"f"`
	}
	type pathStruct struct {
		F pagination `path:"f"`
	}
	type badTag struct {
		A int `query:"a" ge:"x"`
	}
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"not a struct", reflect.TypeFor[int](), "struct"},
		{"pointer to struct", reflect.TypeFor[*pathPtr](), "struct"},
		{"path pointer", reflect.TypeFor[pathPtr](), "path"},
		{"path default", reflect.TypeFor[pathDefault](), "default"},
		{"path opt", reflect.TypeFor[pathOpt](), "path"},
		{"two sources", reflect.TypeFor[twoSources](), "more than one source"},
		{"unexported tagged", reflect.TypeFor[unexportedTagged](), "unexported"},
		{"required on value", reflect.TypeFor[requiredOnValue](), "required"},
		{"required with default", reflect.TypeFor[requiredWithDefault](), "required"},
		{"malformed tag", malformed, "quoted"},
		{"named param model", reflect.TypeFor[modelWithName](), "param model"},
		{"path struct", reflect.TypeFor[pathStruct](), "path"},
		{"bad constraint", reflect.TypeFor[badTag](), "ge"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			_, err := BuildPlan(c.typ, testOpts)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want containing %q", err, c.want)
			}
		})
	}
}

func TestBuildPlanAggregatesErrors(t *testing.T) {
	t.Parallel()
	type many struct {
		A *int `path:"a"`
		B int  `path:"b" default:"1"`
		C int  `query:"c" ge:"zz"`
		D int  `query:"d"` // fine
	}
	_, err := BuildPlan(reflect.TypeFor[many](), testOpts)
	if err == nil {
		t.Fatal("want error")
	}
	msg := err.Error()
	for _, want := range []string{"many.A", "many.B", "many.C"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not mention %s:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "many.D") {
		t.Errorf("error mentions the valid field D:\n%s", msg)
	}
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field == "" {
		t.Errorf("errors.As(*FieldError) failed for %v", err)
	}
}

func TestRequiredRules(t *testing.T) {
	t.Parallel()
	type in struct {
		Val        string      `query:"a"`
		ValDef     string      `query:"b" default:"x"`
		Slice      []string    `query:"c"`
		SliceDef   []string    `query:"d" default:"[]"`
		Ptr        *string     `query:"e"`
		PtrReq     *string     `query:"f" required:""`
		PtrDef     *string     `query:"g" default:"x"`
		Opt        Opt[string] `query:"h"`
		OptReq     Opt[string] `query:"i" required:"true"`
		BodyReq    body        `body:""`
		BodyPtr    *body       `body:""`
		FileBytes  []byte      `file:"j"`
		FilePtr    *Request    `file:"k"` // type is irrelevant here: only pointer-ness counts
		DepsNeverR pagination  `depends:""`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"Val": true, "ValDef": false, "Slice": true, "SliceDef": false,
		"Ptr": false, "PtrReq": true, "PtrDef": false, "Opt": false, "OptReq": true,
		"BodyReq": true, "BodyPtr": false, "FileBytes": true, "FilePtr": false, "DepsNeverR": false,
	}
	for name, req := range want {
		f := fieldByName(t, p, name)
		if f.Required != req {
			t.Errorf("%s: Required = %v, want %v", name, f.Required, req)
		}
	}
	if !fieldByName(t, p, "Opt").IsOpt || fieldByName(t, p, "Val").IsOpt {
		t.Error("IsOpt wrong")
	}
	if f := fieldByName(t, p, "PtrDef"); f.Tags.Meta.Default == nil || *f.Tags.Meta.Default != "x" {
		t.Errorf("PtrDef default = %v", f.Tags.Meta.Default)
	}
}

func TestParamModelFields(t *testing.T) {
	t.Parallel()
	type filter struct {
		_      struct{} `extra:"forbid" description:"Filters for the item list"`
		Limit  int      `json:"limit" default:"100" gt:"0" le:"100"`
		TagLst []string `json:"tag_list,omitempty"`
		XToken string
		Skip   int `json:"-"`
		Opt    Opt[int]
		hidden int
	}
	type in struct {
		F    filter     `query:""`
		FPtr *filter    `header:""`
		T    time.Time  `query:""`
		TP   *time.Time `query:"tp"`
		O    Opt[int]   `query:""`
		Name string     `query:""`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if f := fieldByName(t, p, "F"); !f.IsModel || f.Alias != "" {
		t.Errorf("F = %+v", f)
	}
	if f := fieldByName(t, p, "FPtr"); !f.IsModel || !f.Ptr {
		t.Errorf("FPtr = %+v", f)
	}
	for _, n := range []string{"T", "TP", "O", "Name"} {
		if fieldByName(t, p, n).IsModel {
			t.Errorf("%s is not a param model", n)
		}
	}
	if f := fieldByName(t, p, "T"); f.Alias != "t" {
		t.Errorf("T.Alias = %q", f.Alias)
	}

	m, err := ModelOf(reflect.TypeFor[filter](), SourceQuery, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := m.Config.Extra, ExtraForbid; got != want {
		t.Errorf("Extra = %v", got)
	}
	if d := m.Config.Description; d == nil || *d != "Filters for the item list" {
		t.Errorf("Description = %v", d)
	}
	var aliases []string
	for _, f := range m.Fields {
		aliases = append(aliases, f.Alias)
	}
	if want := []string{"limit", "tag_list", "x_token", "opt"}; !reflect.DeepEqual(aliases, want) {
		t.Errorf("query aliases = %v, want %v", aliases, want)
	}
	if f := m.Fields[0]; f.Tags.Constraints.Gt == nil || f.Tags.Meta.Default == nil || f.Required {
		t.Errorf("Limit = %+v", f)
	}

	// Header models turn derived underscores into hyphens; explicit json names stay.
	mh, err := ModelOf(reflect.TypeFor[filter](), SourceHeader, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	aliases = nil
	for _, f := range mh.Fields {
		aliases = append(aliases, f.Alias)
	}
	if want := []string{"limit", "tag_list", "x-token", "opt"}; !reflect.DeepEqual(aliases, want) {
		t.Errorf("header aliases = %v, want %v", aliases, want)
	}
}

func TestModelOfEmbeddedAndErrors(t *testing.T) {
	t.Parallel()
	type base struct {
		ID int `json:"id"`
	}
	type named struct {
		N int `json:"n"`
	}
	type model struct {
		base
		Inner named    `json:"inner"`
		_     struct{} `title:"M"`
		_     struct{} `extra:"allow"`
	}
	m, err := ModelOf(reflect.TypeFor[model](), SourceBody, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range m.Fields {
		names = append(names, f.Alias)
	}
	if want := []string{"id", "inner"}; !reflect.DeepEqual(names, want) {
		t.Errorf("aliases = %v, want %v", names, want)
	}
	if m.Config.Extra != ExtraAllow || m.Config.Title == nil || *m.Config.Title != "M" {
		t.Errorf("Config = %+v", m.Config)
	}

	type srcInModel struct {
		A int `query:"a"`
	}
	if _, err := ModelOf(reflect.TypeFor[srcInModel](), SourceQuery, testOpts); err == nil || !strings.Contains(err.Error(), "source tag") {
		t.Errorf("source tag in model: err = %v", err)
	}
	type dupExtra struct {
		_ struct{} `extra:"allow"`
		_ struct{} `extra:"forbid"`
	}
	if _, err := ModelOf(reflect.TypeFor[dupExtra](), SourceBody, testOpts); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("dup extra: err = %v", err)
	}
	type badModelTag struct {
		_ struct{} `extra:"nope"`
	}
	if _, err := ModelOf(reflect.TypeFor[badModelTag](), SourceBody, testOpts); err == nil {
		t.Error("bad extra accepted")
	}
	if _, err := ModelOf(reflect.TypeFor[int](), SourceBody, testOpts); err == nil {
		t.Error("non-struct accepted")
	}
}

func TestPlanOfCaches(t *testing.T) {
	t.Parallel()
	type in struct {
		A int `query:"a"`
	}
	p1, err := PlanOf(reflect.TypeFor[in]())
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := PlanOf(reflect.TypeFor[in]())
	if p1 != p2 {
		t.Error("PlanOf did not return the cached plan")
	}
	type bad struct {
		A *int `path:"a"`
	}
	_, e1 := PlanOf(reflect.TypeFor[bad]())
	_, e2 := PlanOf(reflect.TypeFor[bad]())
	if e1 == nil || e1 != e2 {
		t.Errorf("errors not cached: %v / %v", e1, e2)
	}
}

func BenchmarkBuildPlan(b *testing.B) {
	t := reflect.TypeFor[readItemIn]()
	for b.Loop() {
		if _, err := BuildPlan(t, testOpts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPlanOfCached(b *testing.B) {
	t := reflect.TypeFor[pagination]()
	_, _ = PlanOf(t)
	for b.Loop() {
		_, _ = PlanOf(t)
	}
}

func TestUntaggedConstraintsAreErrors(t *testing.T) {
	t.Parallel()
	type fine struct {
		Out   string `json:"out"`
		Plain int
		Q     string `query:"q" max_length:"5"`
		priv  string `description:"unexported fields are not checked"` //nolint:unused
	}
	if _, err := BuildPlan(reflect.TypeFor[fine](), testOpts); err != nil {
		t.Fatalf("output fields must stay allowed: %v", err)
	}
	type maxOnly struct {
		Q string `max_length:"5"`
	}
	type descOnly struct {
		Q string `description:"x"`
	}
	type defOnly struct {
		Q int `json:"q" default:"1"`
	}
	type hiddenOnly struct {
		Q int `hidden:""`
	}
	type injected struct {
		R *Request `description:"x"`
	}
	for name, typ := range map[string]reflect.Type{
		"max_length": reflect.TypeFor[maxOnly](), "description": reflect.TypeFor[descOnly](),
		"default": reflect.TypeFor[defOnly](), "hidden": reflect.TypeFor[hiddenOnly](),
		"injected": reflect.TypeFor[injected](),
	} {
		_, err := BuildPlan(typ, testOpts)
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, "no source tag") || !strings.Contains(msg, "query") {
			t.Errorf("%s: error should hint at the missing source tag: %v", name, err)
		}
	}
	// Models (body / param models) legitimately carry constraints without a source tag.
	type model struct {
		N int `json:"n" ge:"1"`
	}
	if _, err := ModelOf(reflect.TypeFor[model](), SourceBody, testOpts); err != nil {
		t.Errorf("model member constraints: %v", err)
	}
}

func TestDuplicateAliases(t *testing.T) {
	t.Parallel()
	type base struct {
		ID   int    `query:"id"`
		Name string `query:"name"`
	}
	type shadow struct {
		base
		ID string `query:"id"`
	}
	p, err := BuildPlan(reflect.TypeFor[shadow](), testOpts)
	if err != nil {
		t.Fatalf("outer field must shadow the embedded one: %v", err)
	}
	if got, want := fieldNames(p), []string{"Name", "ID"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	if f := fieldByName(t, p, "ID"); f.Type.Kind() != reflect.String || len(f.Index) != 1 {
		t.Errorf("surviving ID = %+v", f)
	}

	// Different sources do not collide.
	type sources struct {
		A int `query:"x"`
		B int `header:"x"`
		C int `cookie:"x"`
	}
	if _, err := BuildPlan(reflect.TypeFor[sources](), testOpts); err != nil {
		t.Errorf("same alias, different sources: %v", err)
	}

	type same struct {
		A int `query:"x"`
		B int `query:"x"`
	}
	type derived struct {
		Item_ID int `query:"item_id"`
		ItemID  int `query:"" `
	}
	type headers struct {
		A string `header:"X-Token"`
		B string `header:"x-token"`
	}
	type sibA struct {
		ID int `query:"id"`
	}
	type sibB struct {
		ID int `query:"id"`
	}
	type siblings struct {
		sibA
		sibB
	}
	for name, typ := range map[string]reflect.Type{
		"same depth": reflect.TypeFor[same](), "derived collision": reflect.TypeFor[derived](),
		"header case": reflect.TypeFor[headers](), "sibling embeds": reflect.TypeFor[siblings](),
	} {
		_, err := BuildPlan(typ, testOpts)
		if err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Errorf("%s: error = %v, want a duplicate error", name, err)
		}
	}

	// Models: the same rules on json / derived names.
	type mbase struct {
		ID int `json:"id"`
		N  int `json:"n"`
	}
	type mshadow struct {
		mbase
		ID string `json:"id"`
	}
	m, err := ModelOf(reflect.TypeFor[mshadow](), SourceBody, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Fields) != 2 || m.Fields[1].GoName != "ID" || m.Fields[1].Type.Kind() != reflect.String {
		t.Errorf("model fields = %+v", m.Fields)
	}
	// go vet rejects the duplicate json tag literally, so build the type dynamically.
	mdup := reflect.StructOf([]reflect.StructField{
		{Name: "A", Type: reflect.TypeFor[int](), Tag: `json:"x"`},
		{Name: "B", Type: reflect.TypeFor[int](), Tag: `json:"x"`},
	})
	if _, err := ModelOf(mdup, SourceBody, testOpts); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("model dup: %v", err)
	}
}

func TestModelConfigInheritance(t *testing.T) {
	t.Parallel()
	type inner struct {
		_ struct{} `extra:"allow" title:"Inner"`
		A int      `json:"a"`
	}
	type override struct {
		inner
		_ struct{} `extra:"forbid"`
		B int      `json:"b"`
	}
	m, err := ModelOf(reflect.TypeFor[override](), SourceBody, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if m.Config.Extra != ExtraForbid {
		t.Errorf("outer extra must win: %v", m.Config.Extra)
	}
	if m.Config.Title == nil || *m.Config.Title != "Inner" {
		t.Errorf("title must be inherited: %v", m.Config.Title)
	}

	type mid struct {
		inner
		_ struct{} `description:"Mid" title:"Mid"`
	}
	type deep struct {
		mid
		B int `json:"b"`
	}
	m, err = ModelOf(reflect.TypeFor[deep](), SourceBody, testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if m.Config.Extra != ExtraAllow || *m.Config.Title != "Mid" || *m.Config.Description != "Mid" {
		t.Errorf("deep inheritance: %+v", m.Config)
	}

	// Siblings with different keys combine; the same key at the same level conflicts.
	type sibExtra struct {
		_ struct{} `extra:"allow"`
		A int      `json:"a"`
	}
	type sibTitle struct {
		_ struct{} `title:"T"`
		B int      `json:"b"`
	}
	type sibExtra2 struct {
		_ struct{} `extra:"forbid"`
		C int      `json:"c"`
	}
	type okSiblings struct {
		sibExtra
		sibTitle
	}
	m, err = ModelOf(reflect.TypeFor[okSiblings](), SourceBody, testOpts)
	if err != nil || m.Config.Extra != ExtraAllow || m.Config.Title == nil {
		t.Errorf("siblings: %+v, %v", m, err)
	}
	type badSiblings struct {
		sibExtra
		sibExtra2
	}
	if _, err := ModelOf(reflect.TypeFor[badSiblings](), SourceBody, testOpts); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("sibling conflict: %v", err)
	}
}
