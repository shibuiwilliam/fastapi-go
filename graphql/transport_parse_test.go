package graphql

// Unit tests and fuzz tests of the parsing of GraphQL HTTP requests: the parameters,
// the Accept header and the multipart map (docs/design/graphql.md 8.6.2, 8.6.3).

import (
	"net/url"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

func TestChooseMedia(t *testing.T) {
	tests := []struct {
		accept string
		sse    bool
		want   mediaType
	}{
		{"", false, mediaJSON},
		{"*/*", false, mediaJSON},
		{"application/*", false, mediaJSON},
		{"application/json", false, mediaJSON},
		{"APPLICATION/JSON", false, mediaJSON},
		{mtGR, false, mediaGraphQL},
		{mtGR + "; charset=utf-8", false, mediaGraphQL},
		{mtGR + ", application/json", false, mediaGraphQL},
		{"application/json, " + mtGR, false, mediaGraphQL},
		{"application/json, " + mtGR + ";q=0.5", false, mediaJSON},
		{mtGR + ";q=0.5, application/json", false, mediaJSON},
		{mtGR + ", */*;q=0.1", false, mediaGraphQL},
		{mtGR + ";q=0", false, mediaNone},
		{mtGR + ";q=0, application/json", false, mediaJSON},
		{"application/json;q=0", false, mediaNone},
		{"application/json;q=0, */*", false, mediaNone}, // the more specific range wins
		{"text/html, */*;q=0.8", false, mediaJSON},
		{"text/html", false, mediaNone},
		{"text/plain", false, mediaNone},
		{"text/event-stream", false, mediaNone},
		{"text/event-stream", true, mediaSSE},
		{"text/event-stream, application/json;q=0.5", true, mediaSSE},
		{"text/event-stream, application/json", true, mediaSSE},
		// On a tie the one that is listed first wins, so that a client that lists JSON first (a
		// generic client that adds event-stream) is not turned into a stream (the conservative
		// answer).
		{"application/json, text/event-stream", true, mediaJSON},
		{"text/event-stream, */*", true, mediaSSE},
		{"*/*, text/event-stream", true, mediaJSON},
		{"application/*, text/event-stream", true, mediaJSON},
		{mtGR + ", text/event-stream", true, mediaGraphQL},
		{"text/event-stream, " + mtGR, true, mediaSSE},
		{"application/json, text/event-stream;q=0.9", true, mediaJSON},
		{"application/json;q=0.5, text/event-stream", true, mediaSSE},
		{"application/json, text/event-stream;q=0.5", true, mediaJSON},
		{"*/*", true, mediaJSON},
		{"garbage", false, mediaNone},
		{";;;, application/json", false, mediaJSON},
		{"application/json;q=abc", false, mediaJSON},
		{"application/json;q=2", false, mediaJSON},
	}
	for _, tc := range tests {
		if got := chooseMedia(tc.accept, tc.sse); got != tc.want {
			t.Errorf("chooseMedia(%q, %v) = %v, want %v", tc.accept, tc.sse, got, tc.want)
		}
	}
}

func TestAcceptsHTML(t *testing.T) {
	for accept, want := range map[string]bool{
		"":          false,
		"*/*":       false,
		"text/html": true,
		"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8": true,
		"text/html;q=0":    false,
		"application/json": false,
		"TEXT/HTML":        true,
	} {
		if got := acceptsHTML(accept); got != want {
			t.Errorf("acceptsHTML(%q) = %v, want %v", accept, got, want)
		}
	}
}

func TestParseGetParams(t *testing.T) {
	q := url.Values{"query": {"{a}"}, "operationName": {"Op"}, "variables": {`{"x":1,"a":2}`}, "extensions": {`{"e":true}`}}
	p, herr := parseGetParams(q)
	if herr != nil {
		t.Fatal(herr)
	}
	if p.query != "{a}" || !p.hasQuery || p.operationName != "Op" {
		t.Errorf("params = %+v", p)
	}
	vars, ok := p.variables.(*jsonx.Object)
	if !ok || vars.Len() != 2 {
		t.Fatalf("variables = %#v", p.variables)
	}
	if keys := []string{}; true {
		for k := range vars.Keys() {
			keys = append(keys, k)
		}
		if keys[0] != "x" || keys[1] != "a" {
			t.Errorf("variables keys = %v, want the order of the text", keys)
		}
	}
	if p.extensions == nil {
		t.Error("extensions missing")
	}

	for name, tc := range map[string]struct {
		q   url.Values
		msg string
	}{
		"variables not JSON":      {url.Values{"query": {"{a}"}, "variables": {"{"}}, "Invalid variables"},
		"variables not an object": {url.Values{"query": {"{a}"}, "variables": {"1"}}, "Invalid variables"},
		"extensions not JSON":     {url.Values{"query": {"{a}"}, "extensions": {"x"}}, "Invalid extensions"},
		"extensions array":        {url.Values{"query": {"{a}"}, "extensions": {"[]"}}, "Invalid extensions"},
	} {
		if _, herr := parseGetParams(tc.q); herr == nil || herr.msg != tc.msg || herr.status != 400 {
			t.Errorf("%s: error = %v, want 400 %s", name, herr, tc.msg)
		}
	}
	// A parameter given twice is refused (Starlette reads the last, url.Values the first:
	// proxies and the server must not disagree on the request).
	for _, name := range []string{"query", "operationName", "variables", "extensions"} {
		q := url.Values{"query": {"{a}"}, "operationName": {"Op"}, "variables": {`{}`}, "extensions": {`{}`}}
		q[name] = append(q[name], q[name][0])
		if _, herr := parseGetParams(q); herr == nil || herr.status != 400 || herr.msg != "Duplicate parameter "+name {
			t.Errorf("%s twice: error = %v", name, herr)
		}
	}
	// null is "not given"
	p, herr = parseGetParams(url.Values{"query": {"{a}"}, "variables": {"null"}, "extensions": {"null"}})
	if herr != nil || p.variables != nil || p.extensions != nil {
		t.Errorf("null variables: %+v, %v", p, herr)
	}
	// no query: the caller decides (it may be an APQ request or GraphiQL)
	p, herr = parseGetParams(url.Values{})
	if herr != nil || p.hasQuery {
		t.Errorf("empty = %+v, %v", p, herr)
	}
}

func TestDecodeOperations(t *testing.T) {
	obj := func(s string) any {
		v, err := jsonx.ParseOrdered([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tests := []struct {
		name     string
		body     string
		batching int
		n        int
		batch    bool
		msg      string
	}{
		{"object", `{"query":"{a}"}`, 0, 1, false, ""},
		{"object with batching", `{"query":"{a}"}`, 3, 1, false, ""},
		{"array", `[{"query":"{a}"},{"query":"{b}"}]`, 3, 2, true, ""},
		{"array at max", `[{},{},{}]`, 3, 3, true, ""},
		{"array too long", `[{},{},{},{}]`, 3, 0, false, "Too many operations in the batch (the maximum is 3)"},
		{"empty array", `[]`, 3, 0, false, "The batch must not be empty"},
		{"array without batching", `[{}]`, 0, 0, false, "JSON body must be an object"},
		{"string", `"x"`, 3, 0, false, "JSON body must be an object"},
		{"number", `1`, 3, 0, false, "JSON body must be an object"},
		{"null", `null`, 3, 0, false, "JSON body must be an object"},
	}
	for _, tc := range tests {
		ops, batch, herr := decodeOperations(obj(tc.body), tc.batching)
		if tc.msg != "" {
			if herr == nil || herr.msg != tc.msg || herr.status != 400 {
				t.Errorf("%s: error = %v, want %s", tc.name, herr, tc.msg)
			}
			continue
		}
		if herr != nil || len(ops) != tc.n || batch != tc.batch {
			t.Errorf("%s: ops=%d batch=%v err=%v", tc.name, len(ops), batch, herr)
		}
	}
}

func TestParseJSONBody(t *testing.T) {
	if _, herr := parseJSONBody([]byte(`{"a":`)); herr == nil || herr.msg != "Unparsable JSON body" || herr.status != 400 {
		t.Errorf("error = %v", herr)
	}
	if _, herr := parseJSONBody([]byte("\xff")); herr == nil {
		t.Error("invalid UTF-8 accepted")
	}
	v, herr := parseJSONBody([]byte("\xef\xbb\xbf{\"a\":1}"))
	if herr != nil {
		t.Fatal(herr)
	}
	if _, ok := v.(*jsonx.Object); !ok {
		t.Errorf("value = %T", v)
	}
}

func TestParamsFromValue(t *testing.T) {
	parse := func(s string) (gqlParams, *httpError) {
		v, err := jsonx.ParseOrdered([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return paramsFromValue(v)
	}
	p, herr := parse(`{"query":"{a}","operationName":"X","variables":{"a":1},"extensions":{"b":2}}`)
	if herr != nil || p.query != "{a}" || p.operationName != "X" || p.variables == nil || p.extensions == nil || !p.hasQuery {
		t.Errorf("params = %+v, %v", p, herr)
	}
	for in, msg := range map[string]string{
		`1`:                                   "JSON body must be an object",
		`{"query":true}`:                      "Invalid query",
		`{"query":"x","operationName":false}`: "Invalid operationName",
		`{"query":"x","variables":3}`:         "Invalid variables",
		`{"query":"x","extensions":[1]}`:      "Invalid extensions",
	} {
		if _, herr := parse(in); herr == nil || herr.msg != msg {
			t.Errorf("%s: error = %v, want %s", in, herr, msg)
		}
	}
	// A missing or null query is not an error here (APQ and GraphiQL need to see it).
	for _, in := range []string{`{}`, `{"query":null}`} {
		if p, herr := parse(in); herr != nil || p.hasQuery {
			t.Errorf("%s: %+v, %v", in, p, herr)
		}
	}
}

func TestApplyUploadMap(t *testing.T) {
	file := &fastapi.UploadFile{Filename: "f"}
	files := func(name string) (*fastapi.UploadFile, bool) {
		if name == "0" || name == "1" || name == "2" || name == "3" {
			return file, true
		}
		return nil, false
	}
	parse := func(s string) any {
		v, err := jsonx.ParseOrdered([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	t.Run("object and list", func(t *testing.T) {
		ops := parse(`{"query":"q","variables":{"file":null,"files":[null,null],"nested":{"a":[{"f":null}]}}}`)
		m := parse(`{"0":["variables.file"],"1":["variables.files.0"],"2":["variables.files.1"],"3":["variables.nested.a.0.f"]}`)
		if herr := applyUploadMap(ops, m, files); herr != nil {
			t.Fatal(herr)
		}
		vars, _ := ops.(*jsonx.Object).Get("variables")
		vo := vars.(*jsonx.Object)
		if v, _ := vo.Get("file"); v != file {
			t.Errorf("file = %#v", v)
		}
		fl, _ := vo.Get("files")
		if l := fl.([]any); l[0] != file || l[1] != file {
			t.Errorf("files = %#v", l)
		}
		n, _ := vo.Get("nested")
		a, _ := n.(*jsonx.Object).Get("a")
		f0, _ := a.([]any)[0].(*jsonx.Object).Get("f")
		if f0 != file {
			t.Errorf("nested = %#v", f0)
		}
	})
	t.Run("batch", func(t *testing.T) {
		ops := parse(`[{"variables":{"file":null}},{"variables":{"file":null}}]`)
		if herr := applyUploadMap(ops, parse(`{"0":["0.variables.file"],"1":["1.variables.file"]}`), files); herr != nil {
			t.Fatal(herr)
		}
		second := ops.([]any)[1].(*jsonx.Object)
		v, _ := second.Get("variables")
		if f, _ := v.(*jsonx.Object).Get("file"); f != file {
			t.Errorf("file = %#v", f)
		}
	})
	t.Run("errors", func(t *testing.T) {
		for name, tc := range map[string]struct{ ops, m, msg string }{
			"map not an object":    {`{}`, `[]`, "Invalid map: must be an object"},
			"value not an array":   {`{}`, `{"0":1}`, `Invalid map: the value of "0" must be an array of paths`},
			"missing part":         {`{"a":null}`, `{"9":["a"]}`, `Missing file part "9" of the map`},
			"target not null":      {`{"a":1}`, `{"0":["a"]}`, `Invalid map: a does not point to a null in operations`},
			"target missing":       {`{"a":null}`, `{"0":["b"]}`, `Invalid map: b does not point to a null in operations`},
			"index not a number":   {`{"a":[null]}`, `{"0":["a.x"]}`, `Invalid map: a.x does not point to a null in operations`},
			"index negative":       {`{"a":[null]}`, `{"0":["a.-1"]}`, `Invalid map: a.-1 does not point to a null in operations`},
			"through a scalar":     {`{"a":1}`, `{"0":["a.b"]}`, `Invalid map: a.b does not point to a null in operations`},
			"empty path":           {`{"a":null}`, `{"0":[""]}`, `Invalid map: "" does not point to a null in operations`},
			"target a list itself": {`{"a":[null]}`, `{"0":["a"]}`, `Invalid map: a does not point to a null in operations`},
			// One part has one read position: it cannot serve two places that read it in
			// parallel (8.6.3).
			"one part, two places": {`{"a":null,"b":null}`, `{"0":["a","b"]}`, `Invalid map: the file part "0" is mapped to 2 places; map each part to one place`},
		} {
			herr := applyUploadMap(parse(tc.ops), parse(tc.m), files)
			if herr == nil || herr.msg != tc.msg || herr.status != 400 {
				t.Errorf("%s: error = %v, want %s", name, herr, tc.msg)
			}
		}
	})
}

func FuzzParseOperations(f *testing.F) {
	for _, s := range []string{
		`{"query":"{a}"}`, `[{"query":"{a}"}]`, `{"query":1}`, `{"variables":[]}`, `null`, ``, `{`,
		`{"query":"x","extensions":{"persistedQuery":{"version":1,"sha256Hash":"ab"}}}`,
		"\xef\xbb\xbf{}", `[[]]`, `{"query":"x","operationName":null,"variables":null,"extensions":null}`,
	} {
		f.Add([]byte(s), 3)
	}
	f.Fuzz(func(t *testing.T, data []byte, batching int) {
		v, herr := parseJSONBody(data)
		if herr != nil {
			if herr.status < 400 || herr.status > 499 || herr.msg == "" {
				t.Fatalf("bad error %+v", herr)
			}
			return
		}
		ops, batch, herr := decodeOperations(v, batching%8)
		if herr != nil {
			return
		}
		if len(ops) == 0 || (!batch && len(ops) != 1) {
			t.Fatalf("ops = %d, batch = %v", len(ops), batch)
		}
		for _, op := range ops {
			if _, herr := paramsFromValue(op); herr != nil && herr.status != 400 {
				t.Fatalf("status %d", herr.status)
			}
		}
	})
}

func FuzzParseGetParams(f *testing.F) {
	f.Add("{a}", "Op", `{"a":1}`, `{"b":2}`)
	f.Add("", "", "", "")
	f.Add("{a}", "", "[", "x")
	f.Fuzz(func(t *testing.T, query, op, vars, ext string) {
		p, herr := parseGetParams(url.Values{"query": {query}, "operationName": {op}, "variables": {vars}, "extensions": {ext}})
		if herr != nil {
			if herr.status != 400 {
				t.Fatalf("status %d", herr.status)
			}
			return
		}
		if p.hasQuery != (query != "") {
			t.Fatalf("hasQuery = %v for %q", p.hasQuery, query)
		}
	})
}

func FuzzChooseMedia(f *testing.F) {
	for _, s := range []string{"", "*/*", mtGR, "application/json;q=0.5, text/event-stream", ";;;,,,", "a/b;q=", "text/html;q=0.8,*/*;q=0.1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, accept string) {
		for _, sse := range []bool{false, true} {
			m := chooseMedia(accept, sse)
			if m == mediaSSE && !sse {
				t.Fatalf("sse chosen for %q with sse off", accept)
			}
		}
		acceptsHTML(accept)
	})
}

func FuzzApplyUploadMap(f *testing.F) {
	f.Add(`{"variables":{"f":null,"l":[null]}}`, `{"0":["variables.f","variables.l.0"]}`)
	f.Add(`[{"variables":{"f":null}}]`, `{"0":["0.variables.f"]}`)
	f.Add(`{}`, `{"0":[""]}`)
	f.Fuzz(func(t *testing.T, ops, m string) {
		o, err := jsonx.ParseOrdered([]byte(ops))
		if err != nil {
			return
		}
		mv, err := jsonx.ParseOrdered([]byte(m))
		if err != nil {
			return
		}
		file := &fastapi.UploadFile{}
		herr := applyUploadMap(o, mv, func(string) (*fastapi.UploadFile, bool) { return file, true })
		if herr != nil && herr.status != 400 {
			t.Fatalf("status %d", herr.status)
		}
	})
}
