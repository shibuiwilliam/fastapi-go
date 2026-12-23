package core

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// A form field whose type is a union of models (P2-17; FastAPI 0.168 _get_form_union_models,
// _normalize_form_model; docs/design/union.md §8.2). The golden cases of the tutorial
// pages (compat/cases/request-form-models 006 and 007) pin the discriminated form; these
// pin the rest: the smart union, lists, extras, the optional union and what Build rejects.

type fuPerson struct {
	Name string   `json:"name"`
	Tags []string `json:"tags" default:"[]"`
}

type fuCompany struct {
	CompanyName string `json:"company_name"`
	Size        int    `json:"size" default:"1"`
}

type fuStrict struct {
	_    struct{} `extra:"forbid"`
	Code string   `json:"code"`
}

func fuPost(a *App, body string) (int, string) {
	req := httptest.NewRequest("POST", "/c", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestFormUnionSmart(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/c", func(_ context.Context, in struct {
		C schema.Union2[fuPerson, fuCompany] `form:""`
	}) (any, error) {
		return in.C, nil
	}, Name("c"))
	for _, tc := range []struct {
		name, body string
		code       int
		want       string
	}{
		{"person", "name=Ann", 200, `{"name":"Ann","tags":[]}`},
		{"person list", "name=Ann&tags=a&tags=b", 200, `{"name":"Ann","tags":["a","b"]}`},
		{"company", "company_name=Acme&size=3", 200, `{"company_name":"Acme","size":3}`},
		// Both fit: the one with more fields set wins.
		{"most fields", "name=Ann&company_name=Acme&size=3", 200, `{"company_name":"Acme","size":3}`},
		// Neither fits: the errors of every member, labelled by the model's name, with the
		// input that member saw: its own fields, then the others.
		{"neither", "x=1", 422, `{"detail":[` +
			`{"type":"missing","loc":["body","fuPerson","name"],"msg":"Field required","input":{"x":"1"}},` +
			`{"type":"missing","loc":["body","fuCompany","company_name"],"msg":"Field required","input":{"x":"1"}}]}`},
	} {
		code, body := fuPost(a, tc.body)
		if code != tc.code || body != tc.want {
			t.Errorf("%s:\n got %d %s\nwant %d %s", tc.name, code, body, tc.code, tc.want)
		}
	}
}

// A member that fails does not hide the others' errors: every member is reported.
func TestFormUnionBadMember(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/c", func(_ context.Context, in struct {
		C schema.Union2[fuPerson, fuCompany] `form:""`
	}) (any, error) {
		return in.C, nil
	}, Name("c"))
	code, body := fuPost(a, "company_name=Acme&size=x")
	if code != 422 || !strings.Contains(body, `"loc":["body","fuCompany","size"]`) || !strings.Contains(body, `"loc":["body","fuPerson","name"]`) {
		t.Errorf("%d %s", code, body)
	}
}

func TestFormUnionOptionalAndExtras(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/c", func(_ context.Context, in struct {
		C     *schema.Union2[fuPerson, fuStrict] `form:"" discriminator:"-"`
		Token string                             `form:"token"`
	}) (any, error) {
		if in.C == nil {
			return "none", nil
		}
		return in.C, nil
	}, Name("c"))
	// None of the model's fields is in the form: nil. (The model that forbids extras
	// counts every key as its own input, so any form is supplied.)
	if code, body := fuPost(a, "token=t"); code != 422 {
		t.Errorf("an extra-forbidding model counts the token as input: %d %s", code, body)
	}
	if code, body := fuPost(a, "name=Ann&token=t"); code != 200 || body != `{"name":"Ann","tags":[]}` {
		t.Errorf("person: %d %s", code, body)
	}
	// code=1 fits fuStrict only when nothing else is in the form; the token is an
	// extra of that model.
	code, body := fuPost(a, "code=1&token=t")
	var got struct {
		Detail []struct {
			Type string   `json:"type"`
			Loc  []string `json:"loc"`
		} `json:"detail"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 422 {
		t.Fatalf("%d %s", code, body)
	}
	var types []string
	for _, d := range got.Detail {
		types = append(types, d.Type+" "+strings.Join(d.Loc, "."))
	}
	if want := "missing body.fuPerson.name|extra_forbidden body.fuStrict.token"; strings.Join(types, "|") != want {
		t.Errorf("errors = %v, want %s", types, want)
	}
}

func TestFormUnionOptionalAbsent(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a, "/c", func(_ context.Context, in struct {
		C *schema.Union2[fuPerson, fuCompany] `form:""`
	}) (any, error) {
		if in.C == nil {
			return "none", nil
		}
		return in.C, nil
	}, Name("c"))
	if code, body := fuPost(a, "other=1"); code != 200 || body != `"none"` {
		t.Errorf("absent: %d %s", code, body)
	}
	if code, body := fuPost(a, ""); code != 200 || body != `"none"` {
		t.Errorf("empty: %d %s", code, body)
	}
	if code, body := fuPost(a, "name="); code == 200 {
		// the model is supplied (the key is there) but name is empty, which a required
		// form field does not accept
		t.Errorf("empty name: %d %s", code, body)
	}
}

func TestFormUnionBuildErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		reg  func(a *App)
		want string
	}{
		{"query", func(a *App) {
			Get(a, "/q", func(_ context.Context, in struct {
				C schema.Union2[fuPerson, fuCompany] `query:""`
			}) (any, error) {
				return nil, nil
			}, Name("q"))
		}, "query parameter must be a scalar"},
		{"opt", func(a *App) {
			Post(a, "/q", func(_ context.Context, in struct {
				C schema.Opt[schema.Union2[fuPerson, fuCompany]] `form:""`
			}) (any, error) {
				return nil, nil
			}, Name("q"))
		}, "cannot be an Opt"},
	} {
		a := New()
		tc.reg(a)
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Build = %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}
