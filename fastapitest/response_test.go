package fastapitest_test

import (
	"net/http"
	"testing"
	"testing/fstest"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/templating"
)

func jsonHandler(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Thing", "a")
		w.Header().Add("X-Thing", "b")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(body))
	})
}

func TestResponseAccessors(t *testing.T) {
	t.Parallel()
	r := fastapitest.New(t, jsonHandler(`{"a":1,"b":[1,2]}`)).Get("/")
	if r.StatusCode != 201 || r.Text() != `{"a":1,"b":[1,2]}` {
		t.Fatalf("= %d %q", r.StatusCode, r.Text())
	}
	if r.Header.Get("Content-Type") != "application/json" || len(r.Header.Values("X-Thing")) != 2 {
		t.Fatalf("header = %v", r.Header)
	}
	if r.IsRedirect() {
		t.Error("201 is not a redirect")
	}
	var v struct {
		A int
		B []int
	}
	r.JSON(&v)
	if v.A != 1 || len(v.B) != 2 {
		t.Fatalf("decoded %+v", v)
	}
	if r.Request == nil || r.Request.Method != "GET" || r.URL.String() != "http://testserver/" {
		t.Fatalf("Request %v URL %v", r.Request, r.URL)
	}
}

func TestAssertionsChainAndPass(t *testing.T) {
	t.Parallel()
	r := fastapitest.New(t, jsonHandler(`{"b":2,"a":[1,{"x":null}]}`)).Get("/")
	got := r.AssertStatus(201).
		AssertHeader("Content-Type", "application/json").
		AssertHeader("x-thing", "a").
		AssertJSON(`{"a":[1,{"x":null}],"b":2}`). // key order does not matter
		AssertJSON(map[string]any{"a": []any{1, map[string]any{"x": nil}}, "b": 2}).
		AssertText(`{"b":2,"a":[1,{"x":null}]}`)
	if got != r {
		t.Fatal("assertions must return the response")
	}
}

func TestAssertionFailures(t *testing.T) {
	t.Parallel()
	h := jsonHandler(`{"a":1}`)
	tests := []struct {
		name string
		want string
		fn   func(r *fastapitest.Response)
	}{
		{"status", "status = 201, want 200", func(r *fastapitest.Response) { r.AssertStatus(200) }},
		{"status shows the body", `{"a":1}`, func(r *fastapitest.Response) { r.AssertStatus(200) }},
		{"header", `header "Content-Type" = "application/json", want "text/plain"`, func(r *fastapitest.Response) { r.AssertHeader("Content-Type", "text/plain") }},
		{"missing header", `header "X-Nope"`, func(r *fastapitest.Response) { r.AssertHeader("X-Nope", "v") }},
		{"json", "JSON body", func(r *fastapitest.Response) { r.AssertJSON(`{"a":2}`) }},
		{"json number type", "JSON body", func(r *fastapitest.Response) { r.AssertJSON(`{"a":"1"}`) }},
		{"want is not json", "JSON", func(r *fastapitest.Response) { r.AssertJSON(`{`) }},
		{"want cannot be marshaled", "JSON", func(r *fastapitest.Response) { r.AssertJSON(make(chan int)) }},
		{"text", "body", func(r *fastapitest.Response) { r.AssertText("nope") }},
		{"decode", "JSON", func(r *fastapitest.Response) { var s string; r.JSON(&s) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mustFail(t, tc.want, func(ft *fakeTB) { tc.fn(fastapitest.New(ft, h).Get("/")) })
		})
	}
	mustFail(t, "JSON", func(ft *fakeTB) {
		fastapitest.New(ft, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not json")) })).Get("/").AssertJSON(`{}`)
	})
}

func TestAssertJSONComparesNumbersExactly(t *testing.T) {
	t.Parallel()
	h := jsonHandler(`{"big":12345678901234567890,"f":1.0}`)
	r := fastapitest.New(t, h).Get("/")
	r.AssertJSON(`{"big":12345678901234567890,"f":1.0}`)
	mustFail(t, "JSON body", func(ft *fakeTB) {
		fastapitest.New(ft, h).Get("/").AssertJSON(`{"big":12345678901234567891,"f":1.0}`)
	})
}

// templating.DebugReceiver: the client provides response.template and
// response.context (Starlette: test_debug_info_in_response_extensions_with_template).
func TestTemplateAndContext(t *testing.T) {
	t.Parallel()
	tpl := templating.New(fstest.MapFS{"index.html": {Data: []byte("Hello {{.name}}")}})
	app := fastapi.New()
	app.AddRoute("/", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := tpl.TemplateResponse(fastapi.NewRequest(r), "index.html", map[string]any{"name": "world"})
		if err != nil {
			panic(err)
		}
		if err := resp.WriteResponse(w, r); err != nil {
			panic(err)
		}
	}))
	app.AddRoute("/plain", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }))
	c := fastapitest.New(t, app)
	r := c.Get("/").AssertStatus(200).AssertText("Hello world")
	if r.TemplateName != "index.html" || r.Template == nil || r.Context["name"] != "world" {
		t.Fatalf("template = %q %v context = %v", r.TemplateName, r.Template, r.Context)
	}
	if _, ok := r.Context["request"]; !ok {
		t.Errorf("context lacks request: %v", r.Context)
	}
	if r := c.Get("/plain"); r.TemplateName != "" || r.Template != nil || r.Context != nil {
		t.Errorf("a plain response has no template: %q %v %v", r.TemplateName, r.Template, r.Context)
	}
}
