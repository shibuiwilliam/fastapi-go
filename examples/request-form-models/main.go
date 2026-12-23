// Command request-form-models ports the FastAPI tutorial page "Form Models"
// (docs/en/docs/tutorial/request-form-models.md,
// docs_src/request_form_models/tutorial001.py to tutorial007.py; 006 and 007, the
// discriminated unions, are blocked until the parameters accept union form models).
//
// A struct with the form tag and an empty name is a form model: its members are
// form fields, named by the json tag or snake_case, and validated together. The
// model setting extra:"forbid" rejects fields that the model does not declare.
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// formData is the result of tutorials 001 and 002 (the dict that "return data"
// makes of the model).
type formResult struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// tutorial001: a form model as the single form parameter.
//
//	class FormData(BaseModel):
//	    username: str
//	    password: str
func tutorial001() *fastapi.App {
	type FormData struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/login/", func(ctx context.Context, in struct {
		Data FormData `form:""`
	}) (any, error) {
		return in.Data, nil
	}, fastapi.Name("login"))
	return app
}

// tutorial002: extra form fields are an error (type "extra_forbidden"), like
// model_config = {"extra": "forbid"}.
func tutorial002() *fastapi.App {
	type FormData struct {
		_        struct{} `extra:"forbid"`
		Username string   `json:"username"`
		Password string   `json:"password"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/login/", func(ctx context.Context, in struct {
		Data FormData `form:""`
	}) (any, error) {
		return formResult{in.Data.Username, in.Data.Password}, nil
	}, fastapi.Name("login"))
	return app
}

// tutorial003: several form models and a plain form field in one request. All
// of them read the same form.
func tutorial003() *fastapi.App {
	type Profile struct {
		Name string `json:"name"`
	}
	type Preferences struct {
		Tags []string `json:"tags" default:"[]"`
	}
	type result struct {
		Profile     Profile     `json:"profile"`
		Preferences Preferences `json:"preferences"`
		Token       string      `json:"token"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Profile     Profile     `form:""`
		Preferences Preferences `form:""`
		Token       string      `form:"token"`
	}) (any, error) {
		if in.Preferences.Tags == nil {
			in.Preferences.Tags = []string{}
		}
		return result{in.Profile, in.Preferences, in.Token}, nil
	}, fastapi.Name("create_profile"))
	return app
}

// tutorial004: a form model next to a file.
func tutorial004() *fastapi.App {
	type Profile struct {
		Name string `json:"name"`
	}
	type result struct {
		Profile  Profile `json:"profile"`
		Filename string  `json:"filename"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Profile Profile             `form:""`
		Avatar  *fastapi.UploadFile `file:"avatar"`
	}) (any, error) {
		return result{in.Profile, in.Avatar.Filename}, nil
	}, fastapi.Name("create_profile"))
	return app
}

// tutorial005: an optional form model (a pointer). It is only built when the
// request has at least one of its fields.
func tutorial005() *fastapi.App {
	type Profile struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	type result struct {
		Token   string   `json:"token"`
		Profile *Profile `json:"profile"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Token   string   `form:"token"`
		Profile *Profile `form:""`
	}) (any, error) {
		return result{in.Token, in.Profile}, nil
	}, fastapi.Name("create_profile"))
	return app
}

// tutorials maps the tutorial number to its app; a "-non-an" twin is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

// blocked lists the golden cases that cannot be ported yet, with the reason.
var blocked = map[string]string{
	"006":        "a discriminated union form model (Union2 with form:\"\" discriminator:\"kind\") is rejected at Build: \"form parameter must be a scalar, a list of scalars or a struct\" (P2-17)",
	"006-non-an": "same as 006 (P2-17)",
	"007":        "two discriminated union form models: rejected at Build like 006 (P2-17)",
	"007-non-an": "same as 007 (P2-17)",
}

func main() {
	uvicorn.Main(tutorials["002"]())
}
