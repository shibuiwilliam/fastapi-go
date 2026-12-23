package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/multipart"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The golden test of the request binder (P2-06, P2-07): testdata/bind_golden.json.gz
// holds, for 276 endpoints declared in testdata/gen_bind_golden.py, what real
// FastAPI 0.168.4 answered to 2925 requests. Every endpoint is rebuilt here as an
// input struct (reflect.StructOf) from the same declaration and every recorded
// request is replayed through bindInput; the 422 "detail", the 400 and the bound
// values must equal FastAPI's.

type bgDoc struct {
	FastAPI   string       `json:"fastapi"`
	Endpoints []bgEndpoint `json:"endpoints"`
}

type bgEndpoint struct {
	ID      string     `json:"id"`
	Method  string     `json:"method"`
	Path    string     `json:"path"`
	Strict  bool       `json:"strict"`
	Fields  []bgField  `json:"fields"`
	Results []bgResult `json:"results"`
}

type bgField struct {
	Name       string         `json:"name"`
	Source     string         `json:"source"`
	Type       string         `json:"type"`
	Nullable   bool           `json:"nullable"`
	Required   bool           `json:"required"`
	Default    any            `json:"default"`
	HasDefault bool           `json:"has_default"`
	Alias      *string        `json:"alias"`
	External   string         `json:"external"`
	Cons       map[string]any `json:"cons"`
	Embed      bool           `json:"embed"`
	Derived    bool           `json:"derived"`
	Optional   bool           `json:"optional"`
	Model      *bgModel       `json:"model"`
}

type bgModel struct {
	Extra   string    `json:"extra"`
	Members []bgField `json:"members"`
}

type bgResult struct {
	Name   string `json:"name"`
	Sent   bgSent `json:"sent"`
	Status int    `json:"status"`
	JSON   any    `json:"json"`
}

type bgSent struct {
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	Query      string            `json:"query"`
	Headers    [][]string        `json:"headers"`
	Body       *string           `json:"body"`
	PathParams map[string]string `json:"path_params"`
}

func loadBindGolden(t testing.TB) *bgDoc {
	t.Helper()
	f, err := os.Open("testdata/bind_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var doc bgDoc
	if err := json.NewDecoder(zr).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return &doc
}

// bgText renders a JSON value as the text of a default tag: a scalar as its input
// text, a list as JSON.
func bgText(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func bgCamel(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if r == '_' {
			up = true
			continue
		}
		if up {
			b.WriteString(strings.ToUpper(string(r)))
			up = false
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func bgBaseType(f bgField) reflect.Type {
	t := f.Type
	var base reflect.Type
	switch {
	case t == "upload":
		return reflect.TypeFor[*datastructures.UploadFile]()
	case t == "uploads":
		base = reflect.TypeFor[[]*datastructures.UploadFile]()
	case t == "bytes":
		base = reflect.TypeFor[[]byte]()
	case t == "bytes_list":
		base = reflect.TypeFor[[][]byte]()
	case strings.HasPrefix(t, "list["):
		base = reflect.SliceOf(bgScalar(t[5 : len(t)-1]))
	default:
		base = bgScalar(t)
	}
	if f.Nullable {
		return reflect.PointerTo(base)
	}
	return base
}

func bgScalar(t string) reflect.Type {
	switch t {
	case "int":
		return reflect.TypeFor[int]()
	case "float":
		return reflect.TypeFor[float64]()
	case "str":
		return reflect.TypeFor[string]()
	case "bool":
		return reflect.TypeFor[bool]()
	}
	panic("unknown golden type " + t)
}

// bgTags builds the tag string of a field.
func bgTags(f bgField, member bool) string {
	var tags []string
	add := func(k, v string) { tags = append(tags, fmt.Sprintf("%s:%q", k, v)) }
	if member {
		if !f.Derived {
			add("json", f.External)
		}
	} else {
		name := f.External
		switch f.Source {
		case "body":
			if f.Embed {
				name += ",embed"
			}
		case "file":
			if f.Type == "upload" && f.Nullable {
				name += ",optional"
			}
		}
		if f.Model != nil {
			name = ""
			if f.Source == "body" {
				name = f.Name
				if f.Embed {
					name += ",embed"
				}
			}
		}
		add(f.Source, name)
	}
	if f.Nullable && f.Required && f.Model == nil {
		add("required", "")
	}
	if f.HasDefault {
		add("default", bgText(f.Default))
	}
	keys := make([]string, 0, len(f.Cons))
	for k := range f.Cons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(k, bgText(f.Cons[k]))
	}
	return strings.Join(tags, " ")
}

// bgInputType builds the input struct of an endpoint.
func bgInputType(ep bgEndpoint) reflect.Type {
	var fields []reflect.StructField
	for i, f := range ep.Fields {
		sf := reflect.StructField{Name: fmt.Sprintf("F%d", i)}
		if f.Model != nil {
			sf.Type = bgModelType(f)
		} else {
			sf.Type = bgBaseType(f)
		}
		sf.Tag = reflect.StructTag(bgTags(f, false))
		fields = append(fields, sf)
	}
	return reflect.StructOf(fields)
}

func bgModelType(f bgField) reflect.Type {
	var fields []reflect.StructField
	if f.Model.Extra != "ignore" {
		fields = append(fields, reflect.StructField{
			Name: "_", PkgPath: "fastapi_test", Type: reflect.TypeFor[struct{}](),
			Tag: reflect.StructTag(fmt.Sprintf("extra:%q", f.Model.Extra)),
		})
	}
	for _, m := range f.Model.Members {
		fields = append(fields, reflect.StructField{
			Name: bgCamel(m.Name), Type: bgBaseType(m), Tag: reflect.StructTag(bgTags(m, true)),
		})
	}
	st := reflect.StructOf(fields)
	if f.Optional {
		return reflect.PointerTo(st)
	}
	return st
}

// bgRequest rebuilds the request FastAPI's app saw.
func bgRequest(t *testing.T, s bgSent) *Request {
	t.Helper()
	url := "http://testserver" + s.Path
	if s.Query != "" {
		url += "?" + s.Query
	}
	var body io.Reader
	if s.Body != nil {
		b, err := base64.StdEncoding.DecodeString(*s.Body)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequest(s.Method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header = http.Header{}
	for _, h := range s.Headers {
		if h[0] == "host" {
			r.Host = h[1]
			continue
		}
		r.Header.Add(h[0], h[1])
	}
	req := NewRequest(r)
	if len(s.PathParams) > 0 {
		req = req.withConn(&conninfo.Info{PathParams: s.PathParams})
	}
	return req
}

// bgValues collects the bound values of an endpoint the way the Python endpoint
// returns them: {name: value}.
func bgValues(t *testing.T, ep bgEndpoint, in reflect.Value) any {
	t.Helper()
	out := map[string]any{}
	for i, f := range ep.Fields {
		out[f.Name] = bgValue(t, f, in.Field(i))
	}
	return bgNormalize(t, out)
}

func bgValue(t *testing.T, f bgField, v reflect.Value) any {
	if f.Model != nil {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
		}
		out := map[string]any{}
		idx := 0
		if f.Model.Extra != "ignore" {
			idx = 1
		}
		for j, m := range f.Model.Members {
			out[m.Name] = bgValue(t, m, v.Field(idx+j))
		}
		return out
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch x := v.Interface().(type) {
	case datastructures.UploadFile:
		return bgUpload(&x)
	case []*datastructures.UploadFile:
		out := make([]any, len(x))
		for i, f := range x {
			out[i] = bgUpload(f)
		}
		return out
	case []byte:
		return string(x)
	case [][]byte:
		out := make([]any, len(x))
		for i, b := range x {
			out[i] = string(b)
		}
		return out
	case []int, []float64, []string, []bool:
		// a nil slice is an empty list for Python
		if v.IsNil() {
			return []any{}
		}
	}
	return v.Interface()
}

func bgUpload(f *datastructures.UploadFile) map[string]any {
	return map[string]any{"filename": f.Filename, "size": f.Size, "content_type": f.ContentType()}
}

// bgMultipartForm parses the recorded multipart body with internal/multipart (the
// request's own FormData cannot until P5-01) and builds the FormData the binder
// takes.
func bgMultipartForm(t *testing.T, s bgSent) *datastructures.FormData {
	t.Helper()
	var ct string
	for _, h := range s.Headers {
		if h[0] == "content-type" {
			ct = h[1]
		}
	}
	body, err := base64.StdEncoding.DecodeString(*s.Body)
	if err != nil {
		t.Fatal(err)
	}
	form, err := multipart.Parse(context.Background(), ct, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("multipart.Parse: %v", err)
	}
	t.Cleanup(func() { form.Close() })
	var items []datastructures.FormItem
	for _, it := range form.Items {
		if it.File == nil {
			items = append(items, datastructures.FormItem{Key: it.Name, Value: it.Value})
			continue
		}
		h := textproto.MIMEHeader{}
		for _, hh := range it.File.Headers() {
			h.Add(hh.Name, hh.Value)
		}
		uf := datastructures.NewUploadFile(it.File.Filename, h)
		data, err := io.ReadAll(it.File)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := uf.Write(data); err != nil {
			t.Fatal(err)
		}
		_, _ = uf.Seek(0, io.SeekStart)
		items = append(items, datastructures.FormItem{Key: it.Name, File: uf})
	}
	return datastructures.NewFormData(items...)
}

// bgMaskFiles replaces the uploaded files in the inputs of errors by "<file>": FastAPI's
// jsonable_encoder renders the UploadFile object's __dict__, which is not reproducible.
func bgMaskFiles(errs []schema.ErrorDetail) []schema.ErrorDetail {
	out := make([]schema.ErrorDetail, len(errs))
	copy(out, errs)
	for i := range out {
		out[i].Input = bgMaskInput(out[i].Input)
	}
	return out
}

func bgMaskInput(v any) any {
	switch x := v.(type) {
	case *datastructures.UploadFile:
		return "<file>"
	case *jsonx.Object:
		m := map[string]any{}
		for k, val := range x.All() {
			m[k] = bgMaskInput(val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = bgMaskInput(e)
		}
		return out
	}
	return v
}

// bgMaskWant does the same to the recorded answer, where the file is the dict of
// its attributes.
func bgMaskWant(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["filename"]; ok {
			if _, ok := x["file"]; ok {
				return "<file>"
			}
		}
		out := map[string]any{}
		for k, e := range x {
			out[k] = bgMaskWant(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = bgMaskWant(e)
		}
		return out
	}
	return v
}

// bgHasHeaderModel reports whether the endpoint has a header param model, the only
// case where the order of extra_forbidden errors differs from FastAPI's: net/http does
// not keep the wire order of headers.
func bgHasHeaderModel(ep bgEndpoint) bool {
	for _, f := range ep.Fields {
		if f.Model != nil && f.Source == "header" {
			return true
		}
	}
	return false
}

// bgNormalize round-trips through JSON so that numbers and containers have the
// types a decoded golden has.
func bgNormalize(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %#v: %v", v, err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// bgDetail renders errors as FastAPI's 422 body.
func bgDetail(t *testing.T, errs []schema.ErrorDetail) any {
	t.Helper()
	b, err := schema.DumpJSONable(map[string]any{"detail": bgMaskFiles(errs)})
	if err != nil {
		t.Fatalf("encode detail: %v", err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// bgSortExtras puts the extra_forbidden errors in a fixed order. It is applied to
// endpoints with a header model only (see bgHasHeaderModel); every other source
// keeps FastAPI's first-seen order and is compared as it is. Nothing else is
// reordered.
func bgSortExtras(v any) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	d, ok := m["detail"].([]any)
	if !ok {
		return
	}
	var idx []int
	for i, e := range d {
		if em, ok := e.(map[string]any); ok && em["type"] == "extra_forbidden" {
			idx = append(idx, i)
		}
	}
	items := make([]any, len(idx))
	for k, i := range idx {
		items[k] = d[i]
	}
	sort.SliceStable(items, func(a, b int) bool {
		return fmt.Sprint(items[a].(map[string]any)["loc"]) < fmt.Sprint(items[b].(map[string]any)["loc"])
	})
	for k, i := range idx {
		d[i] = items[k]
	}
}

// bgSkip lists the recorded requests whose answer depends on a documented
// difference. Each reason is in docs/compat.md or a decision.
func bgSkip(ep bgEndpoint, r bgResult) string {
	switch {
	case strings.Contains(r.Name, "raw-invalid-nan"):
		// json.loads accepts NaN, the Go parser rejects it (decision D-027 D3); FastAPI's
		// own answer to the case is a 500 (a NaN cannot be rendered)
		return "D-027 D3: NaN is not accepted"
	}
	return ""
}

func TestBindGolden(t *testing.T) {
	t.Parallel()
	doc := loadBindGolden(t)
	if len(doc.Endpoints) == 0 {
		t.Fatal("empty golden")
	}
	total := 0
	for _, ep := range doc.Endpoints {
		t.Run(ep.ID, func(t *testing.T) {
			t.Parallel()
			typ := bgInputType(ep)
			dep, err := params.DependantOf(typ)
			if err != nil {
				t.Fatalf("dependantOf(%v): %v", typ, err)
			}
			if err := dep.Prepare(); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			for _, r := range ep.Results {
				if why := bgSkip(ep, r); why != "" {
					continue
				}
				req := bgRequest(t, r.Sent)
				opts := params.BindOptions{LenientContentType: !ep.Strict}
				var res params.BindResult
				var err error
				if bgIsMultipart(r.Sent) {
					res = params.BindInputWith(req, dep, &params.RequestBody{Kind: params.BodyFormData, Form: bgMultipartForm(t, r.Sent)}, opts)
				} else {
					res, err = params.BindInput(req, dep, opts)
				}
				name := ep.ID + "/" + r.Name
				var status int
				var got any
				var herr *exceptions.HTTPException
				var jerr *params.BodyJSONError
				switch {
				case errors.As(err, &jerr):
					status, got = 422, bgDetail(t, jerr.Errors())
				case errors.As(err, &herr):
					status, got = herr.StatusCode, map[string]any{"detail": herr.Detail}
				case err != nil:
					t.Errorf("%s: unexpected error %v", name, err)
					continue
				case len(res.Errs) > 0:
					status, got = 422, bgDetail(t, res.Errs)
				default:
					status, got = 200, bgValues(t, ep, res.In)
				}
				want := r.JSON
				if status == 422 && r.Status == 422 {
					if bgHasHeaderModel(ep) {
						bgSortExtras(got)
						bgSortExtras(want)
					}
					want = bgMaskWant(want)
				}
				if status != r.Status || !reflect.DeepEqual(got, want) {
					gb, _ := json.Marshal(got)
					wb, _ := json.Marshal(want)
					t.Errorf("%s\n request: %s %s?%s %v body=%v\n got  %d %s\n want %d %s", name, r.Sent.Method, r.Sent.Path, r.Sent.Query,
						r.Sent.Headers[len(r.Sent.Headers)-min(len(r.Sent.Headers), 3):], bgBodyText(r.Sent.Body), status, gb, r.Status, wb)
				}
			}
		})
		total += len(ep.Results)
	}
	t.Logf("%d endpoints, %d requests", len(doc.Endpoints), total)
}

func bgIsMultipart(s bgSent) bool {
	for _, h := range s.Headers {
		if h[0] == "content-type" && strings.HasPrefix(h[1], "multipart/form-data") {
			return true
		}
	}
	return false
}

func bgBodyText(b *string) string {
	if b == nil {
		return "<none>"
	}
	d, _ := base64.StdEncoding.DecodeString(*b)
	return string(d)
}
