package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Tests of the request binder that the FastAPI golden (bind_golden_test.go) does
// not cover: Opt, Validate hooks, defaults, the failures of reading the body,
// files, injection and the model rules that need hand-built requests.

func btReq(method, target, body string, hdr ...string) *Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Add(hdr[i], hdr[i+1])
	}
	return NewRequest(r)
}

// btBind binds T from req.
func btBind[T any](t *testing.T, req *Request, o ...params.BindOptions) (T, []schema.ErrorDetail, error) {
	t.Helper()
	dep := dependantOfT[T](t)
	var opt params.BindOptions
	if len(o) > 0 {
		opt = o[0]
	}
	res, err := params.BindInput(req, dep, opt)
	if err != nil {
		var zero T
		return zero, nil, err
	}
	return res.In.Interface().(T), res.Errs, nil
}

func btMust[T any](t *testing.T, req *Request, o ...params.BindOptions) T {
	t.Helper()
	v, errs, err := btBind[T](t, req, o...)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if len(errs) > 0 {
		t.Fatalf("bind errors: %v", schema.NewValidationError(errs...))
	}
	return v
}

func btLocs(errs []schema.ErrorDetail) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.Type + " " + fmt.Sprint([]any(e.Loc))
	}
	return out
}

// ---------------------------------------------------------------------------

type btOptIn struct {
	Q schema.Opt[int]     `query:"q"`
	S schema.Opt[string]  `header:"x-s"`
	L schema.Opt[[]int]   `query:"l"`
	B schema.Opt[float64] `cookie:"b"`
}

func TestBindOptIsUnsetWhenAbsent(t *testing.T) {
	t.Parallel()
	in := btMust[btOptIn](t, btReq("GET", "/", ""))
	if in.Q.IsSet() || in.S.IsSet() || in.L.IsSet() || in.B.IsSet() {
		t.Fatalf("absent parameters must be unset: %+v", in)
	}
	in = btMust[btOptIn](t, btReq("GET", "/?q=5&l=1&l=2", "", "X-S", "hi", "Cookie", "b=1.5"))
	if v, ok := in.Q.Get(); !ok || v != 5 {
		t.Errorf("Q = %+v", in.Q)
	}
	if v, ok := in.S.Get(); !ok || v != "hi" {
		t.Errorf("S = %+v", in.S)
	}
	if v, ok := in.L.Get(); !ok || !slices.Equal(v, []int{1, 2}) {
		t.Errorf("L = %+v", in.L)
	}
	if v, ok := in.B.Get(); !ok || v != 1.5 {
		t.Errorf("B = %+v", in.B)
	}
	_, errs, _ := btBind[btOptIn](t, btReq("GET", "/?q=x&l=1&l=y", ""))
	if got, want := btLocs(errs), []string{"int_parsing [query q]", "int_parsing [query l 1]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}

type btOptBody struct {
	A schema.Opt[int] `body:"a"`
	B schema.Opt[int] `body:"b"`
}

func TestBindOptBodyThreeStates(t *testing.T) {
	t.Parallel()
	in := btMust[btOptBody](t, btReq("POST", "/", `{"a": null, "b": 3}`, "Content-Type", "application/json"))
	if !in.A.IsNull() {
		t.Errorf("A = %+v, want null", in.A)
	}
	if v, ok := in.B.Get(); !ok || v != 3 {
		t.Errorf("B = %+v", in.B)
	}
	in = btMust[btOptBody](t, btReq("POST", "/", `{}`, "Content-Type", "application/json"))
	if in.A.IsSet() || in.B.IsSet() {
		t.Errorf("absent members must be unset: %+v", in)
	}
}

// ---------------------------------------------------------------------------
// Validate hooks.

type btEven int

func (e btEven) Validate() error {
	if e%2 != 0 {
		return errors.New("must be even")
	}
	return nil
}

type btHookIn struct {
	N  btEven   `query:"n"`
	Ns []btEven `query:"ns"`
	H  *btEven  `header:"x-h"`
}

func TestBindValidateHookOfParameters(t *testing.T) {
	t.Parallel()
	_, errs, err := btBind[btHookIn](t, btReq("GET", "/?n=3&ns=2&ns=5&ns=4", "", "X-H", "7"))
	if err != nil {
		t.Fatal(err)
	}
	got := btLocs(errs)
	want := []string{"value_error [query n]", "value_error [query ns 1]", "value_error [header x-h]"}
	if !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
	if errs[0].Msg != "Value error, must be even" || errs[0].Input != "3" {
		t.Errorf("error = %+v", errs[0])
	}
	if errs[1].Input != "5" {
		t.Errorf("element error input = %v, want the element text", errs[1].Input)
	}
	in := btMust[btHookIn](t, btReq("GET", "/?n=4&ns=2&ns=4", ""))
	if in.N != 4 || len(in.Ns) != 2 {
		t.Errorf("in = %+v", in)
	}
}

type btModelHook struct {
	A int `json:"a"`
	B int `json:"b"`
}

func (m btModelHook) Validate() error {
	if m.A > m.B {
		return errors.New("a must not exceed b")
	}
	return nil
}

type btModelHookIn struct {
	M btModelHook `query:""`
}

func TestBindParamModelValidateHook(t *testing.T) {
	t.Parallel()
	_, errs, _ := btBind[btModelHookIn](t, btReq("GET", "/?a=5&b=1", ""))
	if len(errs) != 1 || errs[0].Type != "value_error" || !slices.Equal(errs[0].Loc, schema.Loc{"query"}) {
		t.Fatalf("errors = %+v", errs)
	}
	in := btMust[btModelHookIn](t, btReq("GET", "/?a=1&b=5", ""))
	if in.M.A != 1 || in.M.B != 5 {
		t.Errorf("M = %+v", in.M)
	}
}

// ---------------------------------------------------------------------------
// Defaults.

type btDefaults struct {
	Limit int       `query:"limit" default:"50" le:"100"`
	P     *int      `query:"p" default:"7"`
	Tags  []string  `query:"tags" default:"[\"a\",\"b\"]"`
	Flag  bool      `header:"x-flag" default:"true"`
	Ratio float64   `cookie:"ratio" default:"0.5"`
	Opt   *[]int    `query:"opt"`
	Item  btDefItem `body:"item" default:"{\"n\":3}"`
}

type btDefItem struct {
	N int `json:"n"`
}

func TestBindDefaults(t *testing.T) {
	t.Parallel()
	in := btMust[btDefaults](t, btReq("POST", "/", ""))
	if in.Limit != 50 {
		t.Errorf("Limit = %d", in.Limit)
	}
	if in.P == nil || *in.P != 7 {
		t.Errorf("P = %v", in.P)
	}
	if !slices.Equal(in.Tags, []string{"a", "b"}) || !in.Flag || in.Ratio != 0.5 || in.Opt != nil || in.Item.N != 3 {
		t.Errorf("in = %+v", in)
	}
	// Two requests do not share the default slice.
	in.Tags[0] = "changed"
	in2 := btMust[btDefaults](t, btReq("POST", "/", ""))
	if in2.Tags[0] != "a" {
		t.Errorf("a default slice is shared between requests: %v", in2.Tags)
	}
	// A value in the request replaces the default and is validated.
	_, errs, _ := btBind[btDefaults](t, btReq("POST", "/?limit=500", ""))
	if len(errs) != 1 || errs[0].Type != "less_than_equal" {
		t.Errorf("errors = %+v", errs)
	}
}

// A default of a body parameter that does not validate is a definition error the
// binder finds (the analysis checks the defaults of text parameters).
type btBadDefault struct {
	Item btDefItem `body:"item" default:"{\"n\":\"x\"}"`
}

func TestBindPrepareReportsDefinitionErrors(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btBadDefault](t)
	err := dep.Prepare()
	if err == nil || !strings.Contains(err.Error(), "default") {
		t.Fatalf("prepare() = %v, want a default error", err)
	}
	// Build reports it with the route.
	app := New()
	Post(app, "/x", func(ctx context.Context, in btBadDefault) (struct{}, error) { return struct{}{}, nil }, Name("x"))
	if err := app.Build(); err == nil || !strings.Contains(err.Error(), "default") {
		t.Errorf("Build() = %v, want the default error", err)
	}
}

// ---------------------------------------------------------------------------
// Reading the body.

type btJSONOne struct {
	Item btDefItem `body:"item"`
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestBindBodyReadFailures(t *testing.T) {
	t.Parallel()
	mk := func(body io.Reader) *Request {
		r := httptest.NewRequest("POST", "/", body)
		r.Header.Set("Content-Type", "application/json")
		return NewRequest(r)
	}
	t.Run("max bytes is not a parse error", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"n":1234567890}`))
		r.Header.Set("Content-Type", "application/json")
		r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 4)
		_, _, err := btBind[btJSONOne](t, NewRequest(r))
		var mbe *http.MaxBytesError
		if !errors.As(err, &mbe) {
			t.Fatalf("err = %v, want *http.MaxBytesError", err)
		}
	})
	t.Run("client disconnect", func(t *testing.T) {
		t.Parallel()
		_, _, err := btBind[btJSONOne](t, mk(failingReader{io.ErrUnexpectedEOF}))
		if !errors.Is(err, responses.ErrClientDisconnect) {
			t.Fatalf("err = %v, want ErrClientDisconnect", err)
		}
	})
	t.Run("other read errors are 400", func(t *testing.T) {
		t.Parallel()
		_, _, err := btBind[btJSONOne](t, mk(failingReader{errors.New("boom")}))
		var he *exceptions.HTTPException
		if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != "There was an error parsing the body" {
			t.Fatalf("err = %#v, want 400", err)
		}
	})
	t.Run("short body with a Content-Length is a disconnect", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/", io.MultiReader(strings.NewReader(`{"n":`), failingReader{io.ErrUnexpectedEOF}))
		r.ContentLength = 100
		r.Header.Set("Content-Type", "application/json")
		_, _, err := btBind[btJSONOne](t, NewRequest(r))
		if !errors.Is(err, responses.ErrClientDisconnect) {
			t.Fatalf("err = %v, want ErrClientDisconnect", err)
		}
	})
	t.Run("chunked body", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("POST", "/", io.NopCloser(strings.NewReader(`{"n":4}`)))
		r.ContentLength = -1
		r.TransferEncoding = []string{"chunked"}
		r.Header.Set("Content-Type", "application/json")
		in := btMust[btJSONOne](t, NewRequest(r))
		if in.Item.N != 4 {
			t.Errorf("in = %+v", in)
		}
	})
	t.Run("a large body", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString(`{"n":1,"pad":[`)
		for i := range 200_000 {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString("12345")
		}
		b.WriteString(`]}`)
		in := btMust[btJSONOne](t, btReq("POST", "/", b.String(), "Content-Type", "application/json"))
		if in.Item.N != 1 {
			t.Errorf("in = %+v", in)
		}
	})
	t.Run("a route without body parameters never reads the body", func(t *testing.T) {
		t.Parallel()
		type noBody struct {
			Q int `query:"q"`
		}
		r := httptest.NewRequest("POST", "/?q=1", failingReader{errors.New("must not be read")})
		in := btMust[noBody](t, NewRequest(r))
		if in.Q != 1 {
			t.Errorf("in = %+v", in)
		}
	})
}

func TestBindJSONErrorCarriesTheDocument(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btJSONOne](t)
	_, err := params.BindInput(btReq("POST", "/", `{"item": }`, "Content-Type", "application/json"), dep, params.BindOptions{})
	var je *params.BodyJSONError
	if !errors.As(err, &je) {
		t.Fatalf("err = %v", err)
	}
	if string(je.Doc) != `{"item": }` || len(je.Errors()) != 1 || je.Errors()[0].Type != "json_invalid" {
		t.Errorf("error = %+v", je)
	}
	if !slices.Equal(je.Errors()[0].Loc, schema.Loc{"body", 9}) {
		t.Errorf("loc = %v", je.Errors()[0].Loc)
	}
}

func TestBindResultBody(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btJSONOne](t)
	res, err := params.BindInput(btReq("POST", "/", `{"item": 5}`, "Content-Type", "application/json"), dep, params.BindOptions{})
	if err != nil || len(res.Errs) != 1 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if v := res.Body.Value(); v == nil {
		t.Error("the parsed body is available to RequestValidationError")
	}
	res, _ = params.BindInput(btReq("POST", "/", ``), dep, params.BindOptions{})
	if res.Body.Value() != nil {
		t.Error("an empty body is None")
	}
	var nilBody *params.RequestBody
	if nilBody.Value() != nil {
		t.Error("nil requestBody")
	}
}

func TestBindEmbedBodyOption(t *testing.T) {
	t.Parallel()
	type one struct {
		N int `body:"n"`
	}
	// Alone, a body parameter takes the whole body ...
	in := btMust[one](t, btReq("POST", "/", `7`, "Content-Type", "application/json"))
	if in.N != 7 {
		t.Errorf("N = %d", in.N)
	}
	// ... unless the route embeds (the dependency tree has other body parameters).
	in = btMust[one](t, btReq("POST", "/", `{"n": 8}`, "Content-Type", "application/json"), params.BindOptions{EmbedBody: true})
	if in.N != 8 {
		t.Errorf("N = %d", in.N)
	}
}

// ---------------------------------------------------------------------------
// Forms.

type btFormIn struct {
	A int    `form:"a"`
	S string `form:"s" default:"dflt"`
}

func TestBindFormLimitsAndMultipart(t *testing.T) {
	t.Parallel()
	form := func(body string, ct string) *Request {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", ct)
		return NewRequest(r)
	}
	t.Run("urlencoded", func(t *testing.T) {
		t.Parallel()
		in := btMust[btFormIn](t, form("a=1&s=%C3%BC", "application/x-www-form-urlencoded"))
		if in.A != 1 || in.S != "ü" {
			t.Errorf("in = %+v", in)
		}
	})
	t.Run("form limit is the Starlette 400", func(t *testing.T) {
		t.Parallel()
		req := form("a=1&b=2", "application/x-www-form-urlencoded").withConn(&conninfo.Info{FormLimits: conninfo.FormLimits{}.WithFields(1)})
		_, _, err := btBind[btFormIn](t, req)
		var he *exceptions.HTTPException
		if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != "Too many fields. Maximum number of fields is 1." {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("multipart is parsed", func(t *testing.T) {
		t.Parallel()
		body := "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n7\r\n--B\r\nContent-Disposition: form-data; name=\"s\"\r\n\r\nx\r\n--B--\r\n"
		in := btMust[btFormIn](t, form(body, "multipart/form-data; boundary=B"))
		if in.A != 7 || in.S != "x" {
			t.Errorf("in = %+v", in)
		}
	})
	t.Run("a malformed multipart body is the Starlette 400", func(t *testing.T) {
		t.Parallel()
		_, _, err := btBind[btFormIn](t, form("--B\r\n\r\n--B--\r\n", "multipart/form-data; boundary=B"))
		var he *exceptions.HTTPException
		if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != `The Content-Disposition header field "name" must be provided.` {
			t.Fatalf("err = %#v", err)
		}
	})
}

type btFileIn struct {
	F  *datastructures.UploadFile   `file:"f"`
	O  *datastructures.UploadFile   `file:"o,optional"`
	Fs []*datastructures.UploadFile `file:"fs"`
	B  []byte                       `file:"b"`
	Bs [][]byte                     `file:"bs"`
}

func upload(name, content string) *datastructures.UploadFile {
	f := datastructures.NewUploadFile(name, nil)
	_, _ = f.Write([]byte(content))
	f.Seek(0, io.SeekStart)
	return f
}

func TestBindFiles(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btFileIn](t)
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	bind := func(items ...datastructures.FormItem) (btFileIn, []schema.ErrorDetail) {
		res := params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData(items...)}, params.BindOptions{})
		return res.In.Interface().(btFileIn), res.Errs
	}
	f1, f2 := upload("a.txt", "hello"), upload("b.txt", "world")
	in, errs := bind(
		datastructures.FormItem{Key: "f", File: f1},
		datastructures.FormItem{Key: "fs", File: f1}, datastructures.FormItem{Key: "fs", File: f2},
		datastructures.FormItem{Key: "b", File: f2},
		datastructures.FormItem{Key: "bs", File: f1}, datastructures.FormItem{Key: "bs", File: f2},
	)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", schema.NewValidationError(errs...))
	}
	if in.F != f1 || in.O != nil || len(in.Fs) != 2 || in.Fs[1] != f2 {
		t.Errorf("uploads = %+v", in)
	}
	if string(in.B) != "world" || len(in.Bs) != 2 || string(in.Bs[0]) != "hello" {
		t.Errorf("bytes = %q %q", in.B, in.Bs)
	}
	// The file is still readable from its start after the bytes were taken.
	if b, _ := io.ReadAll(f2); string(b) != "world" {
		t.Errorf("file position was disturbed: %q", b)
	}

	// An empty file input (a browser with no file chosen) is absent.
	_, errs = bind(datastructures.FormItem{Key: "f", File: upload("", "")}, datastructures.FormItem{Key: "fs", File: upload("", "")},
		datastructures.FormItem{Key: "b", File: upload("", "")}, datastructures.FormItem{Key: "bs", File: upload("", "")})
	if got, want := btLocs(errs), []string{"missing [body f]", "missing [body fs]", "missing [body b]", "missing [body bs]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}

	// Text where a file is expected: UploadFile refuses it, bytes accepts it.
	in, errs = bind(datastructures.FormItem{Key: "f", Value: "text"}, datastructures.FormItem{Key: "fs", Value: "x"}, datastructures.FormItem{Key: "fs", Value: "y"},
		datastructures.FormItem{Key: "b", Value: "raw"}, datastructures.FormItem{Key: "bs", Value: "r1"})
	if got, want := btLocs(errs), []string{"value_error [body f]", "value_error [body fs 0]", "value_error [body fs 1]"}; !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
	if errs[0].Msg != "Value error, Expected UploadFile, received: <class 'str'>" || errs[0].Input != "text" {
		t.Errorf("error = %+v", errs[0])
	}
	if string(in.B) != "raw" || len(in.Bs) != 1 || string(in.Bs[0]) != "r1" {
		t.Errorf("text taken as bytes: %q %q", in.B, in.Bs)
	}
}

type btFileOptional struct {
	Fs *[]*datastructures.UploadFile `file:"fs"`
}

func TestBindOptionalFileList(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btFileOptional](t)
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	res := params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData()}, params.BindOptions{})
	if len(res.Errs) != 0 || res.In.Interface().(btFileOptional).Fs != nil {
		t.Fatalf("absent optional list: %+v", res)
	}
	f := upload("a", "x")
	res = params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData(datastructures.FormItem{Key: "fs", File: f})}, params.BindOptions{})
	got := res.In.Interface().(btFileOptional).Fs
	if len(res.Errs) != 0 || got == nil || len(*got) != 1 {
		t.Fatalf("optional list: %+v", res)
	}
}

type btFormText struct {
	N int `form:"n"`
}

func TestBindFileWhereTextIsExpected(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btFormText](t)
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	res := params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData(datastructures.FormItem{Key: "n", File: upload("a", "1")})}, params.BindOptions{})
	if got, want := btLocs(res.Errs), []string{"int_type [body n]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Param models.

type btCookieModel struct {
	_ struct{} `extra:"forbid"`
	A string   `json:"a"`
}

type btCookieIn struct {
	C btCookieModel `cookie:""`
}

// The extras of a cookie model are reported in cookie order, deterministically
// (Python dicts keep insertion order; a Go map would not).
func TestBindCookieModelExtraOrder(t *testing.T) {
	t.Parallel()
	for range 20 {
		_, errs, _ := btBind[btCookieIn](t, btReq("GET", "/", "", "Cookie", "z=1; a=x; y=2; m=3; b=4"))
		if got, want := btLocs(errs), []string{"extra_forbidden [cookie z]", "extra_forbidden [cookie y]", "extra_forbidden [cookie m]", "extra_forbidden [cookie b]"}; !slices.Equal(got, want) {
			t.Fatalf("errors = %q, want %q", got, want)
		}
	}
	// A repeated cookie keeps its first position and takes its last value.
	_, errs, _ := btBind[btCookieIn](t, btReq("GET", "/", "", "Cookie", "q=1; a=x; r=2; q=3"))
	if len(errs) != 2 || errs[0].Loc[1] != "q" || errs[0].Input != "3" {
		t.Errorf("errors = %+v", errs)
	}
}

type btPtrModel struct {
	_ struct{} `extra:"forbid"`
	A int      `json:"a"`
}

type btPtrIn struct {
	M *btPtrModel `query:""`
}

type btPtrReqIn struct {
	M *btPtrModel `query:"" required:""`
}

type btPtrIgnore struct {
	A int `json:"a"`
}

type btPtrIgnoreIn struct {
	M *btPtrIgnore `query:""`
}

func TestBindOptionalParamModel(t *testing.T) {
	t.Parallel()
	// Nothing for the model in the request: nil, no error.
	in := btMust[btPtrIgnoreIn](t, btReq("GET", "/?other=1", ""))
	if in.M != nil {
		t.Errorf("M = %+v, want nil", in.M)
	}
	// One of its members: built (and the missing ones are reported).
	in = btMust[btPtrIgnoreIn](t, btReq("GET", "/?a=4", ""))
	if in.M == nil || in.M.A != 4 {
		t.Errorf("M = %+v", in.M)
	}
	// A model that forbids extras counts any parameter of the request as input.
	_, errs, _ := btBind[btPtrIn](t, btReq("GET", "/?other=1", ""))
	if got, want := btLocs(errs), []string{"missing [query a]", "extra_forbidden [query other]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
	if in := btMust[btPtrIn](t, btReq("GET", "/", "")); in.M != nil {
		t.Errorf("M = %+v, want nil for an empty request", in.M)
	}
	// required on a pointer model: nothing supplied is a missing model.
	_, errs, _ = btBind[btPtrReqIn](t, btReq("GET", "/", ""))
	if len(errs) != 1 || errs[0].Type != "missing" || !slices.Equal(errs[0].Loc, schema.Loc{"query"}) || errs[0].Input != nil {
		t.Errorf("errors = %+v", errs)
	}
}

// The missing-field input of a model is the model's input object, with the
// extras of the request in it (FastAPI's tests: the headers a client sends).
func TestBindModelMissingInputHoldsTheRequest(t *testing.T) {
	t.Parallel()
	type m struct {
		A string `json:"a"`
	}
	type in struct {
		M m `query:""`
	}
	_, errs, _ := btBind[in](t, btReq("GET", "/?b=1&b=2&c=3", ""))
	if len(errs) != 1 {
		t.Fatalf("errors = %+v", errs)
	}
	obj, ok := errs[0].Input.(interface{ Get(string) (any, bool) })
	if !ok {
		t.Fatalf("input is %T", errs[0].Input)
	}
	if v, _ := obj.Get("b"); !reflect.DeepEqual(v, []any{"1", "2"}) {
		t.Errorf("b = %#v", v)
	}
	if v, _ := obj.Get("c"); v != "3" {
		t.Errorf("c = %#v", v)
	}
}

// ---------------------------------------------------------------------------
// Injection.

type btInjectIn struct {
	Req  *Request
	Conn HTTPConnection
	Resp *responses.Response
	BG   *responses.BackgroundTasks
	Sc   di.SecurityScopes
	N    int `query:"n"`
}

func TestBindInject(t *testing.T) {
	t.Parallel()
	req := btReq("GET", "/?n=1", "")
	resp, bg := &responses.Response{}, responses.NewBackgroundTasks()
	in := btMust[btInjectIn](t, req, params.BindOptions{Inject: &params.InjectValues{
		Request: req, Response: resp, Background: bg, Scopes: di.SecurityScopes{Scopes: []string{"me"}},
	}})
	if in.Req != req || in.Conn != HTTPConnection(req) || in.Resp != resp || in.BG != bg || !slices.Equal(in.Sc.Scopes, []string{"me"}) || in.N != 1 {
		t.Errorf("in = %+v", in)
	}
	// Without values the fields stay zero.
	in = btMust[btInjectIn](t, btReq("GET", "/?n=1", ""))
	if in.Req != nil || in.Conn != nil || in.Resp != nil || in.BG != nil {
		t.Errorf("in = %+v", in)
	}
}

// ---------------------------------------------------------------------------
// Path parameters.

type btPathIn struct {
	ID int `path:"id" ge:"1"`
}

func TestBindPathParameters(t *testing.T) {
	t.Parallel()
	req := btReq("GET", "/items/5", "").withConn(&conninfo.Info{PathParams: map[string]string{"id": "5"}})
	if in := btMust[btPathIn](t, req); in.ID != 5 {
		t.Errorf("ID = %d", in.ID)
	}
	req = btReq("GET", "/items/0", "").withConn(&conninfo.Info{PathParams: map[string]string{"id": "0"}})
	_, errs, _ := btBind[btPathIn](t, req)
	if got, want := btLocs(errs), []string{"greater_than_equal [path id]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
	// The path parameter the router did not provide is missing.
	_, errs, _ = btBind[btPathIn](t, btReq("GET", "/", ""))
	if got, want := btLocs(errs), []string{"missing [path id]"}; !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
	// Without a router the net/http path value is used.
	r := httptest.NewRequest("GET", "/items/9", nil)
	r.SetPathValue("id", "9")
	if in := btMust[btPathIn](t, NewRequest(r)); in.ID != 9 {
		t.Errorf("ID = %d", in.ID)
	}
}

// ---------------------------------------------------------------------------
// The order of errors across sources.

type btOrderIn struct {
	B string `body:"b,embed"`
	C string `cookie:"c"`
	H string `header:"h"`
	Q string `query:"q"`
	P int    `path:"p"`
	A string `body:"a"`
}

func TestBindErrorOrderIsPathQueryHeaderCookieBody(t *testing.T) {
	t.Parallel()
	_, errs, _ := btBind[btOrderIn](t, btReq("POST", "/", `{}`, "Content-Type", "application/json"))
	want := []string{"missing [path p]", "missing [query q]", "missing [header h]", "missing [cookie c]", "missing [body b]", "missing [body a]"}
	if got := btLocs(errs); !slices.Equal(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Element hooks of lists.

type btOptHookIn struct {
	Ns schema.Opt[[]btEven] `query:"ns"`
}

type btHookArrayIn struct {
	A [2]btEven `query:"a"`
}

// Every element is validated on its own: a conversion error of one element does
// not hide the Validate failure of another.
func TestBindListElementHooksAreIndependent(t *testing.T) {
	t.Parallel()
	_, errs, _ := btBind[btHookIn](t, btReq("GET", "/?n=2&ns=3&ns=x&ns=4&ns=5", ""))
	want := []string{"value_error [query ns 0]", "int_parsing [query ns 1]", "value_error [query ns 3]"}
	if got := btLocs(errs); !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
	// An Opt list reaches its elements too.
	_, errs, _ = btBind[btOptHookIn](t, btReq("GET", "/?ns=2&ns=3", ""))
	if got, want := btLocs(errs), []string{"value_error [query ns 1]"}; !slices.Equal(got, want) {
		t.Fatalf("Opt errors = %q, want %q", got, want)
	}
	in := btMust[btOptHookIn](t, btReq("GET", "/?ns=2&ns=4", ""))
	if v, ok := in.Ns.Get(); !ok || len(v) != 2 {
		t.Errorf("Ns = %+v", in.Ns)
	}
	// A fixed-size array.
	_, errs, _ = btBind[btHookArrayIn](t, btReq("GET", "/?a=1&a=2", ""))
	if got, want := btLocs(errs), []string{"value_error [query a 0]"}; !slices.Equal(got, want) {
		t.Fatalf("array errors = %q, want %q", got, want)
	}
	// A list that fails as a whole reports no element.
	_, errs, _ = btBind[btHookArrayIn](t, btReq("GET", "/?a=1&a=2&a=3", ""))
	if len(errs) != 1 || errs[0].Type != "too_long" {
		t.Errorf("array too long: %q", btLocs(errs))
	}
}

// Files among the values of a list field are type errors at their positions,
// next to the errors of the text values around them.
type btFormList struct {
	Ls []string `form:"ls"`
	Ns []int    `form:"ns"`
}

func TestBindFilesInFormLists(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btFormList](t)
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	f := upload("a.txt", "x")
	res := params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData(
		datastructures.FormItem{Key: "ls", Value: "a"}, datastructures.FormItem{Key: "ls", File: f}, datastructures.FormItem{Key: "ls", Value: "b"},
		datastructures.FormItem{Key: "ns", Value: "1"}, datastructures.FormItem{Key: "ns", File: f}, datastructures.FormItem{Key: "ns", Value: "q"},
	)}, params.BindOptions{})
	want := []string{"string_type [body ls 1]", "int_type [body ns 1]", "int_parsing [body ns 2]"}
	if got := btLocs(res.Errs); !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
	if res.Errs[0].Input != f {
		t.Errorf("input = %v, want the file", res.Errs[0].Input)
	}
	// An empty file input in a list is dropped, as FastAPI does.
	res = params.BindInputWith(btReq("POST", "/", ""), dep, &params.RequestBody{Kind: params.BodyFormData, Form: datastructures.NewFormData(
		datastructures.FormItem{Key: "ls", Value: "a"}, datastructures.FormItem{Key: "ls", File: upload("", "")},
		datastructures.FormItem{Key: "ns", Value: "1"},
	)}, params.BindOptions{})
	if len(res.Errs) != 0 || !slices.Equal(res.In.Interface().(btFormList).Ls, []string{"a"}) {
		t.Errorf("res = %+v", res)
	}
}

// ---------------------------------------------------------------------------
// Concurrency: one dependant, many requests.

type btConcIn struct {
	ID   int             `path:"id" ge:"1"`
	Q    []int           `query:"q"`
	H    string          `header:"x-h" default:"d"`
	C    *string         `cookie:"c"`
	M    btPtrIgnore     `query:""`
	Item btDefItem       `body:"item,embed"`
	Even []btEven        `query:"even"`
	Opt  schema.Opt[int] `query:"opt"`
}

func TestBindConcurrentUse(t *testing.T) {
	t.Parallel()
	dep := dependantOfT[btConcIn](t) // a fresh dependant: prepare runs under contention
	var wg sync.WaitGroup
	for g := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				n := g*1000 + i
				target := fmt.Sprintf("/?q=%d&q=%d&a=%d&even=2&even=4&opt=%d", n, n+1, n, n)
				r := httptest.NewRequest("POST", target, strings.NewReader(fmt.Sprintf(`{"item":{"n":%d}}`, n)))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-H", fmt.Sprint(n))
				r.Header.Set("Cookie", "c=k")
				req := NewRequest(r).withConn(&conninfo.Info{PathParams: map[string]string{"id": fmt.Sprint(n + 1)}})
				res, err := params.BindInput(req, dep, params.BindOptions{})
				if err != nil || len(res.Errs) > 0 {
					t.Errorf("n=%d: err=%v errs=%v", n, err, res.Errs)
					return
				}
				in := res.In.Interface().(btConcIn)
				if in.ID != n+1 || !slices.Equal(in.Q, []int{n, n + 1}) || in.H != fmt.Sprint(n) || *in.C != "k" ||
					in.M.A != n || in.Item.N != n || len(in.Even) != 2 {
					t.Errorf("n=%d: in = %+v", n, in)
					return
				}
				if v, ok := in.Opt.Get(); !ok || v != n {
					t.Errorf("n=%d: Opt = %+v", n, in.Opt)
					return
				}
			}
		}()
	}
	wg.Wait()
}
