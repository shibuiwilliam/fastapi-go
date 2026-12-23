// Command request-form-models ports the FastAPI tutorial page "Form Models"
// (docs/en/docs/tutorial/request-form-models.md,
// docs_src/request_form_models/tutorial001.py to tutorial005.py).
//
// A struct with the form tag and an empty name is a form model: its members are
// form fields, named by the json tag or snake_case, and validated together. The
// model setting extra:"forbid" rejects fields that the model does not declare.
// (The discriminated unions of tutorial006 and tutorial007 are not ported yet.)
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// FormData is
//
//	class FormData(BaseModel):
//	    username: str
//	    password: str
type FormData struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// tutorial001: a form model as the single form parameter.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/login/", func(ctx context.Context, in struct {
		Data FormData `form:""`
	}) (FormData, error) {
		return in.Data, nil
	}, fastapi.Name("login"))
	return app
}

// StrictFormData is FormData with model_config = {"extra": "forbid"}.
type StrictFormData struct {
	_        struct{} `extra:"forbid"`
	Username string   `json:"username"`
	Password string   `json:"password"`
}

// tutorial002: extra form fields are an error (type "extra_forbidden").
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/login/", func(ctx context.Context, in struct {
		Data StrictFormData `form:""`
	}) (any, error) {
		return map[string]string{"username": in.Data.Username, "password": in.Data.Password}, nil
	}, fastapi.Name("login"))
	return app
}

// Profile and Preferences are the models of tutorial003.
type Profile struct {
	Name string `json:"name"`
}

// Preferences has a list field with a default.
type Preferences struct {
	Tags []string `json:"tags" default:"[]"`
}

// tutorial003: several form models and a plain form field in one request. All
// of them read the same form.
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Profile     Profile     `form:""`
		Preferences Preferences `form:""`
		Token       string      `form:"token"`
	}) (any, error) {
		tags := in.Preferences.Tags
		if tags == nil {
			tags = []string{}
		}
		return map[string]any{
			"profile":     in.Profile,
			"preferences": map[string]any{"tags": tags},
			"token":       in.Token,
		}, nil
	}, fastapi.Name("create_profile"))
	return app
}

// tutorial004: a form model next to a file.
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Profile Profile             `form:""`
		Avatar  *fastapi.UploadFile `file:"avatar"`
	}) (any, error) {
		return map[string]any{"profile": in.Profile, "filename": in.Avatar.Filename}, nil
	}, fastapi.Name("create_profile"))
	return app
}

// AgedProfile is the model of tutorial005.
type AgedProfile struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// tutorial005: an optional form model (a pointer). It is only built when the
// request has at least one of its fields.
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Token   string       `form:"token"`
		Profile *AgedProfile `form:""`
	}) (any, error) {
		return map[string]any{"token": in.Token, "profile": in.Profile}, nil
	}, fastapi.Name("create_profile"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
}

func main() {
	uvicorn.Main(tutorials["002"]())
}
