package fastapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fzIn struct {
	ID    int      `path:"id"`
	Q     *string  `query:"q"`
	Limit int      `query:"limit" default:"10" ge:"1" le:"100"`
	Tags  []string `query:"tag"`
	Agent string   `header:"x-agent" default:"none"`
	Body  *pgBody  `body:""`
}

// FuzzPipeline sends arbitrary queries, headers and bodies through the whole
// application. The pipeline must always answer: with the handler's result, a 400
// or a 422, never with a server error (the route cannot fail for any input).
func FuzzPipeline(f *testing.F) {
	f.Add("/items/1?q=a&limit=5&tag=x&tag=y", "agent", "application/json", `{"n":1,"label":"l"}`)
	f.Add("/items/x", "", "", "")
	f.Add("/items/2?limit=0", "", "text/plain", "plain")
	f.Add("/items/3?q=%ff", "a\x00b", "application/json", `{"n":"x"`)
	f.Add("/items/4", "x", "application/json", "\xff\xfe")
	f.Add("/items/5?tag=", "", "application/x-www-form-urlencoded", "n=1")
	a := New()
	Post(a, "/items/{id}", func(_ context.Context, in fzIn) (any, error) {
		return struct {
			ID    int      `json:"id"`
			Limit int      `json:"limit"`
			Tags  []string `json:"tags"`
			Agent string   `json:"agent"`
			Body  *pgBody  `json:"body"`
		}{in.ID, in.Limit, in.Tags, in.Agent, in.Body}, nil
	}, Name("items"))
	if err := a.Build(); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, target, agent, ctype, body string) {
		if !strings.HasPrefix(target, "/") || strings.ContainsAny(target, " \r\n\x00#") {
			t.Skip()
		}
		req, err := http.NewRequest("POST", "http://testserver"+target, strings.NewReader(body))
		if err != nil {
			t.Skip()
		}
		if agent != "" && !strings.ContainsAny(agent, "\r\n\x00") {
			req.Header.Set("X-Agent", agent)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		switch rec.Code {
		case 200, 400, 404, 405, 307, 422:
		default:
			t.Fatalf("%q %q: status %d, body %q", target, body, rec.Code, rec.Body)
		}
		if rec.Code == 200 || rec.Code == 422 {
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("status %d with Content-Type %q", rec.Code, ct)
			}
		}
	})
}
