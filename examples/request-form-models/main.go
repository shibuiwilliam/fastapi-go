// Command request-form-models ports the FastAPI tutorial page "Form Models"
// (docs/en/docs/tutorial/request-form-models.md,
// docs_src/request_form_models/tutorial001.py to tutorial007.py).
//
// A struct with the form tag and an empty name is a form model: its members are
// form fields, named by the json tag or snake_case, and validated together. The
// model setting extra:"forbid" rejects fields that the model does not declare. A
// union of models (fastapi.Union2[A, B]) with the form tag and an empty name is a form
// model that is one of several: the discriminator tag names the field that tells
// which one (tutorials 006 and 007).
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
//
//docs:start tutorial001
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

//docs:end tutorial001

// tutorial002: extra form fields are an error (type "extra_forbidden"), like
// model_config = {"extra": "forbid"}.
//
//docs:start tutorial002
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

//docs:end tutorial002

// tutorial003: several form models and a plain form field in one request. All
// of them read the same form.
//
//docs:start tutorial003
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

//docs:end tutorial003

// tutorial004: a form model next to a file.
//
//docs:start tutorial004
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

//docs:end tutorial004

// tutorial005: an optional form model (a pointer). It is only built when the
// request has at least one of its fields.
//
//docs:start tutorial005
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

//docs:end tutorial005

// tutorial006: a discriminated union of form models, optional
// (contact: Annotated[Person | Company | None, Form(discriminator="kind")] = None).
// The pointer makes it optional: it is nil when the form has none of the fields of
// the models.
//
//	class Person(BaseModel):
//	    kind: Literal["person"]
//	    name: str
//
//	class Company(BaseModel):
//	    kind: Literal["company"]
//	    company_name: str
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	type Person struct {
		Kind string `json:"kind" enum:"person"`
		Name string `json:"name"`
	}
	type Company struct {
		Kind        string `json:"kind" enum:"company"`
		CompanyName string `json:"company_name"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/contacts/", func(ctx context.Context, in struct {
		Contact *fastapi.Union2[Person, Company] `form:"" discriminator:"kind"`
	}) (any, error) {
		return in.Contact, nil
	}, fastapi.Name("create_contact"))
	return app
}

//docs:end tutorial006

// tutorial007: two discriminated unions of form models and a plain field in one
// form. Contact is required, Notification is optional.
//
//	class Person(BaseModel):
//	    contact_type: Literal["person"]
//	    name: str
//
//	class Company(BaseModel):
//	    contact_type: Literal["company"]
//	    company_name: str
//
//	class Email(BaseModel):
//	    notification_type: Literal["email"]
//	    email: str
//
//	class SMS(BaseModel):
//	    notification_type: Literal["sms"]
//	    phone: str
//
//docs:start tutorial007
func tutorial007() *fastapi.App {
	type Person struct {
		ContactType string `json:"contact_type" enum:"person"`
		Name        string `json:"name"`
	}
	type Company struct {
		ContactType string `json:"contact_type" enum:"company"`
		CompanyName string `json:"company_name"`
	}
	type Email struct {
		NotificationType string `json:"notification_type" enum:"email"`
		Email            string `json:"email"`
	}
	type SMS struct {
		NotificationType string `json:"notification_type" enum:"sms"`
		Phone            string `json:"phone"`
	}
	type result struct {
		Contact      fastapi.Union2[Person, Company] `json:"contact"`
		Notification *fastapi.Union2[Email, SMS]     `json:"notification"`
		Token        string                          `json:"token"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/contacts/", func(ctx context.Context, in struct {
		Contact      fastapi.Union2[Person, Company] `form:"" discriminator:"contact_type"`
		Token        string                          `form:"token"`
		Notification *fastapi.Union2[Email, SMS]     `form:"" discriminator:"notification_type"`
	}) (any, error) {
		return result{in.Contact, in.Notification, in.Token}, nil
	}, fastapi.Name("create_contact"))
	return app
}

//docs:end tutorial007

// tutorials maps the tutorial number to its app; a "-non-an" twin is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
	"006": tutorial006, "007": tutorial007,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(tutorials["002"]())
}
