package graphql

// Tests of the HTTP transport (P10-08): GraphQL over HTTP (2024 version, G-5), the
// media types, GET and POST, the limits and the error options. The expected values come
// from docs/design/graphql.md 8.6.2 and from the FastAPI tutorial (how-to/graphql.md).

import (
	"context"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

const userQuery = `{"query":"{ user { name, age } }"}`
const userData = `{"data":{"user":{"name":"Patrick","age":100}}}`

func TestPostTutorial001(t *testing.T) {
	e := tpMount(t)
	r := e.post(userQuery)
	wantBody(t, r, 200, userData)
	wantHeader(t, r, "Content-Type", "application/json")
	wantHeader(t, r, "Content-Length", "46")
}

func TestPostResponseMediaType(t *testing.T) {
	e := tpMount(t)
	if r := tpMount(t, SSETransport(false)).post(userQuery, "Accept", "text/event-stream"); r.StatusCode != 406 {
		t.Errorf("event stream only, SSE off: status %d, want 406", r.StatusCode)
	}
	tests := []struct {
		name, accept string
		media        string
		status       int
	}{
		{"none", "", "application/json", 200},
		{"json", "application/json", "application/json", 200},
		{"star", "*/*", "application/json", 200},
		{"application star", "application/*", "application/json", 200},
		{"graphql response", mtGR, mtGR + "; charset=utf-8", 200},
		{"graphql response first", mtGR + ", application/json;q=0.9", mtGR + "; charset=utf-8", 200},
		{"graphql response equal q", mtGR + ", application/json", mtGR + "; charset=utf-8", 200},
		{"json preferred", "application/json, " + mtGR + ";q=0.5", "application/json", 200},
		{"graphql response and star", mtGR + ", */*;q=0.8", mtGR + "; charset=utf-8", 200},
		{"graphql response q0", mtGR + ";q=0, application/json", "application/json", 200},
		{"json q0 star", "application/json;q=0, */*", "", 406},
		{"text", "text/plain", "", 406},
		{"html only", "text/html", "", 406},
		// "text/event-stream" alone is graphql-sse (sse_test.go); it is 406 only while SSE is off.
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hdr []string
			if tc.accept != "" {
				hdr = []string{"Accept", tc.accept}
			}
			r := e.post(userQuery, hdr...)
			if r.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d: %s", r.StatusCode, tc.status, r.Text())
			}
			if tc.status == 200 {
				wantHeader(t, r, "Content-Type", tc.media)
				if r.Text() != userData {
					t.Errorf("body = %s", r.Text())
				}
				return
			}
			wantHeader(t, r, "Content-Type", "application/json")
			if !strings.HasPrefix(r.Text(), `{"errors":[{"message":`) {
				t.Errorf("406 body = %s", r.Text())
			}
		})
	}
}

// The status table of 8.6.2: what a request error and a data result give under each
// media type.
func TestPostStatusTable(t *testing.T) {
	e := tpMount(t)
	tests := []struct {
		name string
		body string
		// the status under application/graphql-response+json and application/json
		gr, js int
		// a substring of the body
		sub string
		// whether the response has a "data" key
		data bool
	}{
		{"parse error", `{"query":"{ user "}`, 400, 200, `GRAPHQL_PARSE_FAILED`, false},
		{"validation error", `{"query":"{ nope }"}`, 400, 200, `GRAPHQL_VALIDATION_FAILED`, false},
		{"unknown operation name", `{"query":"query A { user { name } }","operationName":"B"}`, 400, 200, `"errors"`, false},
		{"variable error", `{"query":"query($n: Int!) { hello }","variables":{}}`, 400, 200, `"errors"`, false},
		{"empty query", `{"query":""}`, 400, 200, `"errors"`, false},
		{"subscription", `{"query":"subscription { ticks }"}`, 400, 200,
			`Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse).`, false},
		{"field error with data", `{"query":"{ user { name } maybe }"}`, 200, 200, `"data":{"user":{"name":"Patrick"},"maybe":null}`, true},
		{"null data", `{"query":"{ must }"}`, 200, 200, `"data":null`, true},
		{"coded error", `{"query":"{ known }"}`, 200, 200, `"code":"FORBIDDEN"`, true},
		{"mutation", `{"query":"mutation { setName(name: \"x\") }"}`, 200, 200, `{"data":{"setName":"x"}}`, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, c := range []struct {
				accept string
				status int
			}{{mtGR, tc.gr}, {mtJSON, tc.js}} {
				r := e.post(tc.body, "Accept", c.accept)
				if r.StatusCode != c.status {
					t.Errorf("%s: status = %d, want %d: %s", c.accept, r.StatusCode, c.status, r.Text())
				}
				if !strings.Contains(r.Text(), tc.sub) {
					t.Errorf("%s: body %s lacks %q", c.accept, r.Text(), tc.sub)
				}
				if has := strings.Contains(r.Text(), `"data":`); has != tc.data {
					t.Errorf("%s: has data = %v, want %v: %s", c.accept, has, tc.data, r.Text())
				}
				// A request error is a JSON object that has errors first.
				if !tc.data && !strings.HasPrefix(r.Text(), `{"errors":[`) {
					t.Errorf("%s: body = %s", c.accept, r.Text())
				}
			}
		})
	}
}

// The order of the keys of a response is errors, data (graphql-js v16; compat note 2).
func TestResponseKeyOrder(t *testing.T) {
	e := tpMount(t)
	r := e.post(`{"query":"{ user { name } maybe }"}`)
	if !strings.HasPrefix(r.Text(), `{"errors":[`) || !strings.Contains(r.Text(), `],"data":{`) {
		t.Errorf("body = %s", r.Text())
	}
}

func TestPostMalformedRequests(t *testing.T) {
	e := tpMount(t)
	tests := []struct{ name, body, msg string }{
		{"not json", `{"query":`, "Unparsable JSON body"},
		{"empty body", ``, "Unparsable JSON body"},
		{"not an object", `"query"`, "JSON body must be an object"},
		{"null", `null`, "JSON body must be an object"},
		{"array without batching", `[{"query":"{ user { name } }"}]`, "JSON body must be an object"},
		{"missing query", `{}`, "Missing query"},
		{"null query", `{"query":null}`, "Missing query"},
		{"query not a string", `{"query":1}`, "Invalid query"},
		{"operationName not a string", `{"query":"{ user { name } }","operationName":1}`, "Invalid operationName"},
		{"variables not an object", `{"query":"{ user { name } }","variables":[]}`, "Invalid variables"},
		{"variables a string", `{"query":"{ user { name } }","variables":"{}"}`, "Invalid variables"},
		{"extensions not an object", `{"query":"{ user { name } }","extensions":"x"}`, "Invalid extensions"},
	}
	for _, tc := range tests {
		for _, accept := range []string{mtJSON, mtGR} {
			t.Run(tc.name+"/"+accept, func(t *testing.T) {
				r := e.post(tc.body, "Accept", accept)
				want := `{"errors":[{"message":"` + tc.msg + `"}]}`
				wantBody(t, r, 400, want)
				wantHeader(t, r, "Content-Type", "application/json")
			})
		}
	}
}

func TestPostNullableParameters(t *testing.T) {
	e := tpMount(t)
	r := e.post(`{"query":"{ user { name } }","operationName":null,"variables":null,"extensions":null,"unknown":1}`)
	wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
}

func TestPostContentType(t *testing.T) {
	e := tpMount(t)
	tests := []struct {
		name, ct string
		status   int
		body     string
	}{
		{"json", "application/json", 200, ""},
		{"json utf-8", "application/json; charset=utf-8", 200, ""},
		{"json UTF-8 upper", "Application/JSON; charset=UTF-8", 200, ""},
		{"json latin1", "application/json; charset=iso-8859-1", 415, ""},
		{"text", "text/plain", 415, ""},
		{"form", "application/x-www-form-urlencoded", 415, ""},
		{"none", "", 415, ""},
		{"garbage", "///;;", 415, ""},
		// multipart is an upload: this schema has an Upload, and the CSRF header is missing,
		// so it is a 400 here, not a 415 (see transport_upload_test.go).
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := e.postRaw(userQuery, tc.ct)
			if r.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d: %s", r.StatusCode, tc.status, r.Text())
			}
			if tc.status == 415 {
				wantBody(t, r, 415, `{"errors":[{"message":"Unsupported media type"}]}`)
			}
		})
	}
}

func TestPostApplicationGraphQL(t *testing.T) {
	e := tpMount(t)
	r := e.postRaw(`{ user { name } }`, "application/graphql")
	wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
	// operationName and variables come from the query string.
	r = e.c.Post("/graphql",
		fastapitest.Body([]byte(`query A($n: String) { hello(name: $n) } query B { user { name } }`), "application/graphql"),
		fastapitest.Query("operationName", "A"), fastapitest.Query("variables", `{"n":"x"}`))
	wantBody(t, r, 200, `{"data":{"hello":"hello x"}}`)
	r = e.postRaw(``, "application/graphql")
	wantBody(t, r, 400, `{"errors":[{"message":"Missing query"}]}`)
}

func TestPostOperationNameAndVariables(t *testing.T) {
	e := tpMount(t)
	body := `{"query":"query A($n: String) { hello(name: $n) } query B { user { name } }","operationName":"A","variables":{"n":"ann"}}`
	wantBody(t, e.post(body), 200, `{"data":{"hello":"hello ann"}}`)
	// Several operations and no operationName is a request error.
	r := e.post(`{"query":"query A { user { name } } query B { user { age } }"}`)
	wantBody(t, r, 200, "")
	if !strings.HasPrefix(r.Text(), `{"errors":[`) {
		t.Errorf("body = %s", r.Text())
	}
}

func TestGET(t *testing.T) {
	e := tpMount(t)
	t.Run("query", func(t *testing.T) {
		r := e.get([]string{"query", "{ user { name, age } }"})
		wantBody(t, r, 200, userData)
		wantHeader(t, r, "Content-Type", "application/json")
	})
	t.Run("graphql response", func(t *testing.T) {
		r := e.get([]string{"query", "{ user { name } }"}, "Accept", mtGR)
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
		wantHeader(t, r, "Content-Type", mtGR+"; charset=utf-8")
	})
	t.Run("variables and operation name", func(t *testing.T) {
		r := e.get([]string{
			"query", "query A($n: String) { hello(name: $n) } query B { user { name } }",
			"operationName", "A", "variables", `{"n":"ann"}`, "extensions", `{"x":1}`})
		wantBody(t, r, 200, `{"data":{"hello":"hello ann"}}`)
	})
	t.Run("empty optional parameters", func(t *testing.T) {
		r := e.get([]string{"query", "{ user { name } }", "operationName", "", "variables", "", "extensions", ""})
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
	})
	t.Run("a parameter given twice", func(t *testing.T) {
		wantBody(t, e.get([]string{"query", "{ user { name } }", "query", "{ user { age } }"}), 400,
			`{"errors":[{"message":"Duplicate parameter query"}]}`)
		wantBody(t, e.get([]string{"query", "{ user { name } }", "operationName", "A", "operationName", "B"}), 400,
			`{"errors":[{"message":"Duplicate parameter operationName"}]}`)
	})
	t.Run("missing query", func(t *testing.T) {
		wantBody(t, e.get(nil), 400, `{"errors":[{"message":"Missing query"}]}`)
		wantBody(t, e.get([]string{"query", ""}), 400, `{"errors":[{"message":"Missing query"}]}`)
	})
	t.Run("bad variables", func(t *testing.T) {
		wantBody(t, e.get([]string{"query", "{ user { name } }", "variables", "{"}), 400, `{"errors":[{"message":"Invalid variables"}]}`)
		wantBody(t, e.get([]string{"query", "{ user { name } }", "variables", "[]"}), 400, `{"errors":[{"message":"Invalid variables"}]}`)
		wantBody(t, e.get([]string{"query", "{ user { name } }", "extensions", "1"}), 400, `{"errors":[{"message":"Invalid extensions"}]}`)
	})
	t.Run("mutation", func(t *testing.T) {
		for _, accept := range []string{mtJSON, mtGR} {
			r := e.get([]string{"query", `mutation { setName(name: "x") }`}, "Accept", accept)
			wantBody(t, r, 405, `{"errors":[{"message":"Can only perform a mutation operation from a POST request."}]}`)
			wantHeader(t, r, "Allow", "POST")
			wantHeader(t, r, "Content-Type", "application/json")
		}
		if strings.Contains(e.ev.all(), "setName") {
			t.Errorf("the mutation ran: %s", e.ev.all())
		}
	})
	t.Run("mutation chosen by operationName", func(t *testing.T) {
		r := e.get([]string{"query", `query Q { user { name } } mutation M { setName(name: "x") }`, "operationName", "M"})
		wantBody(t, r, 405, "")
		r = e.get([]string{"query", `query Q { user { name } } mutation M { setName(name: "x") }`, "operationName", "Q"})
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
	})
	t.Run("subscription", func(t *testing.T) {
		r := e.get([]string{"query", `subscription { ticks }`}, "Accept", mtGR)
		wantBody(t, r, 400, "")
		if !strings.Contains(r.Text(), "Subscriptions are only supported over WebSocket") {
			t.Errorf("body = %s", r.Text())
		}
	})
	t.Run("parse error", func(t *testing.T) {
		wantBody(t, e.get([]string{"query", "{"}, "Accept", mtGR), 400, "")
		wantBody(t, e.get([]string{"query", "{"}, "Accept", mtJSON), 200, "")
	})
}

func TestGETDisabled(t *testing.T) {
	e := tpMount(t, AllowGET(false), GraphiQL(false))
	for _, p := range [][]string{nil, {"query", "{ user { name } }"}} {
		r := e.get(p)
		wantBody(t, r, 404, `{"detail":"Not Found"}`)
	}
	// POST still works.
	wantBody(t, e.post(userQuery), 200, userData)
}

// GET answers without a query are 400 when GET is allowed and GraphiQL is not served
// (P10-07 serves it).
func TestGETWithoutQueryAndHTML(t *testing.T) {
	e := tpMount(t, GraphiQL(false))
	r := e.get(nil, "Accept", "text/html")
	wantBody(t, r, 400, `{"errors":[{"message":"Missing query"}]}`)
}

func TestMethodsAndPaths(t *testing.T) {
	e := tpMount(t)
	r := e.c.Put("/graphql")
	if r.StatusCode != 405 {
		t.Errorf("PUT status = %d", r.StatusCode)
	}
	// As in Starlette, the Allow header is that of the first route that matches the path.
	if allow := r.Header.Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q", allow)
	}
}

func TestMaskErrorsDefault(t *testing.T) {
	const masked = `{"errors":[{"message":"Internal Server Error","locations":[{"line":1,"column":3}],"path":["maybe"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"maybe":null}}`
	const open = `{"errors":[{"message":"secret detail","locations":[{"line":1,"column":3}],"path":["maybe"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"maybe":null}}`
	q := `{"query":"{ maybe }"}`
	tests := []struct {
		name    string
		app     []fastapi.AppOption
		opts    []MountOption
		want    string
		wantLog bool
	}{
		{"default masks", nil, nil, masked, true},
		{"debug app shows", []fastapi.AppOption{fastapi.Debug(true)}, nil, open, true},
		{"MaskErrors(false)", nil, []MountOption{MaskErrors(false)}, open, true},
		{"MaskErrors(true) in debug", []fastapi.AppOption{fastapi.Debug(true)}, []MountOption{MaskErrors(true)}, masked, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := tpMountApp(t, tc.app, tc.opts...)
			r := e.post(q)
			wantBody(t, r, 200, tc.want)
			if len(r.ServerErrors) != 1 {
				t.Errorf("server errors = %v, want the resolver's error reported once", r.ServerErrors)
			}
		})
	}
	// A *graphql.Error is never masked.
	e := tpMount(t)
	r := e.post(`{"query":"{ known }"}`)
	if !strings.Contains(r.Text(), `"message":"not allowed"`) {
		t.Errorf("body = %s", r.Text())
	}
}

func TestWithErrorPresenter(t *testing.T) {
	e := tpMount(t, WithErrorPresenter(func(_ context.Context, err error) *Error {
		if err.Error() == "secret detail" {
			return &Error{Message: "presented", Extensions: map[string]any{"code": "CUSTOM", "a": 1}}
		}
		return nil
	}))
	r := e.post(`{"query":"{ maybe known }"}`)
	if !strings.Contains(r.Text(), `"message":"presented"`) || !strings.Contains(r.Text(), `"extensions":{"code":"CUSTOM","a":1}`) {
		t.Errorf("body = %s", r.Text())
	}
	if !strings.Contains(r.Text(), `"message":"not allowed"`) {
		t.Errorf("a nil presenter result falls back: %s", r.Text())
	}
}

func TestLimitsAndIntrospectionOptions(t *testing.T) {
	deep := `{"query":"{ nested { a { b { c } } } }"}`
	t.Run("unlimited by default", func(t *testing.T) {
		wantBody(t, tpMount(t).post(deep), 200, `{"data":{"nested":{"a":{"b":{"c":"deep"}}}}}`)
	})
	t.Run("MaxDepth", func(t *testing.T) {
		e := tpMount(t, MaxDepth(3))
		r := e.post(deep, "Accept", mtGR)
		wantBody(t, r, 400, "")
		if !strings.Contains(r.Text(), "depth") {
			t.Errorf("body = %s", r.Text())
		}
		wantBody(t, tpMount(t, MaxDepth(4)).post(deep), 200, "")
	})
	t.Run("MaxComplexity", func(t *testing.T) {
		wantBody(t, tpMount(t, MaxComplexity(3)).post(deep, "Accept", mtGR), 400, "")
		wantBody(t, tpMount(t, MaxComplexity(100)).post(deep), 200, "")
	})
	t.Run("MaxTokens", func(t *testing.T) {
		wantBody(t, tpMount(t, MaxTokens(5)).post(deep, "Accept", mtGR), 400, "")
		wantBody(t, tpMount(t, MaxTokens(500)).post(deep), 200, "")
	})
	t.Run("SafeLimits", func(t *testing.T) {
		wantBody(t, tpMount(t, SafeLimits()).post(deep), 200, "")
		// a later individual option wins
		wantBody(t, tpMount(t, SafeLimits(), MaxDepth(2)).post(deep, "Accept", mtGR), 400, "")
	})
	t.Run("Introspection", func(t *testing.T) {
		q := `{"query":"{ __schema { queryType { name } } }"}`
		r := tpMount(t, Introspection(false)).post(q, "Accept", mtGR)
		wantBody(t, r, 400, "")
		if !strings.Contains(r.Text(), "introspection") {
			t.Errorf("body = %s", r.Text())
		}
	})
	t.Run("MaxParallelism and DocumentCacheSize", func(t *testing.T) {
		e := tpMount(t, MaxParallelism(1), DocumentCacheSize(10), DefaultListSize(5))
		wantBody(t, e.post(userQuery), 200, userData)
	})
}

func TestBodyLimit(t *testing.T) {
	e := tpMount(t, RouteOptions(fastapi.MaxBodySize(30)))
	r := e.post(userQuery)
	wantBody(t, r, 413, "")
	if !strings.Contains(r.Text(), "Content Too Large") {
		t.Errorf("body = %s", r.Text())
	}
	wantBody(t, e.post(`{"query":"{__typename}"}`), 200, "")
}

func TestAppBodyLimit(t *testing.T) {
	e := tpMountApp(t, []fastapi.AppOption{fastapi.MaxBodySize(20)})
	wantBody(t, e.post(userQuery), 413, "")
}

// The resolvers use the dependencies of the App; the session of an operation is
// ended with the request (cleanup after the response is built).
func TestDependencySessionPerOperation(t *testing.T) {
	e := tpMount(t)
	wantBody(t, e.post(`{"query":"{ a: conn b: conn }"}`), 200, `{"data":{"a":1,"b":1}}`)
	wantBody(t, e.post(`{"query":"{ conn }"}`), 200, `{"data":{"conn":2}}`)
	if got, want := e.ev.all(), "open1,close1,open2,close2"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
	// GET shares the rule.
	wantBody(t, e.get([]string{"query", "{ conn }"}), 200, `{"data":{"conn":3}}`)
}

func TestMountOpenAPI(t *testing.T) {
	e := tpMount(t)
	r := e.c.Get("/openapi.json")
	wantBody(t, r, 200, "")
	got := r.Text()
	for _, sub := range []string{
		`"/graphql":{"get":{"summary":"Handle Http Get","operationId":"handle_http_get_graphql_get","responses":{"200":{"description":"The GraphiQL integrated development environment.","content":{"application/json":{"schema":{}}}},"404":{"description":"Not found if GraphiQL or query via GET are not enabled."}}},"post":{"summary":"Handle Http Post","operationId":"handle_http_post_graphql_post","responses":{"200":{"description":"Successful Response","content":{"application/json":{"schema":{}}}}}}}`,
	} {
		if !strings.Contains(got, sub) {
			t.Errorf("openapi.json lacks\n%s\nin\n%s", sub, got)
		}
	}
}

func TestNewRouterAndIncludeRouterPrefix(t *testing.T) {
	leakCheck(t)
	app := fastapi.New()
	s := tpSchema(nil)
	tpProviders(app, &tpEvents{})
	app.IncludeRouter(NewRouter(s), fastapi.Prefix("/graphql"))
	c := fastapitest.New(t, app)
	wantBody(t, c.Post("/graphql", fastapitest.JSON(map[string]any{"query": "{ user { name, age } }"})), 200, userData)
	r := c.Get("/openapi.json")
	if !strings.Contains(r.Text(), `"operationId":"handle_http_post_graphql_post"`) {
		t.Errorf("openapi.json = %s", r.Text())
	}
}

func TestRouteOptionsAppearInOpenAPI(t *testing.T) {
	e := tpMount(t, RouteOptions(fastapi.Tags("graphql")))
	r := e.c.Get("/openapi.json")
	if n := strings.Count(r.Text(), `"tags":["graphql"]`); n != 2 {
		t.Errorf("tags appear %d times, want 2 (GET and POST): %s", n, r.Text())
	}
}

// Mount is a registration, not a Build: fields registered after it are served.
func TestMountBeforeRegistration(t *testing.T) {
	leakCheck(t)
	app := fastapi.New()
	s := NewSchema()
	Mount(app, "/graphql", s)
	Query(s, "late", gqNoop)
	c := fastapitest.New(t, app)
	wantBody(t, c.Post("/graphql", fastapitest.JSON(map[string]any{"query": "{ late }"})), 200, `{"data":{"late":true}}`)
}

// A schema with a definition error is a Build error of the App.
func TestMountBuildError(t *testing.T) {
	app := fastapi.New()
	Mount(app, "/graphql", NewSchema()) // no Query
	if err := app.Build(); err == nil {
		t.Fatal("Build succeeded for a schema without a Query")
	}
}

// Two mounts of one schema with different limits.
func TestTwoMountsOneSchema(t *testing.T) {
	leakCheck(t)
	app := fastapi.New()
	s := tpSchema(nil)
	tpProviders(app, &tpEvents{})
	Mount(app, "/public", s, MaxDepth(2), Introspection(false))
	Mount(app, "/internal", s)
	c := fastapitest.New(t, app)
	deep := map[string]any{"query": "{ nested { a { b { c } } } }"}
	wantBody(t, c.Post("/public", fastapitest.JSON(deep), fastapitest.Header("Accept", mtGR)), 400, "")
	wantBody(t, c.Post("/internal", fastapitest.JSON(deep)), 200, `{"data":{"nested":{"a":{"b":{"c":"deep"}}}}}`)
}
