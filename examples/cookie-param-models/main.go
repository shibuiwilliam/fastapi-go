// Command cookie-param-models ports the FastAPI tutorial page "Cookie Parameter
// Models" (docs/en/docs/tutorial/cookie-param-models.md,
// docs_src/cookie_param_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin) to it. The golden files compare each
// app with the real FastAPI (compat/cases/cookie-param-models/NNN, see
// main_test.go).
//
//	go run ./examples/cookie-param-models
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Cookies is
//
//	class Cookies(BaseModel):
//	    session_id: str
//	    fatebook_tracker: str | None = None
//	    googall_tracker: str | None = None
//
//docs:start model
type Cookies struct {
	SessionID       string  `json:"session_id"`
	FatebookTracker *string `json:"fatebook_tracker"`
	GoogallTracker  *string `json:"googall_tracker"`
}

//docs:end model

// tutorial001: cookies: Annotated[Cookies, Cookie()].
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start route
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Cookies Cookies `cookie:""`
	}) (any, error) {
		return in.Cookies, nil
	}, fastapi.Name("read_items"))
	//docs:end route
	return app
}

// ForbidCookies is Cookies with model_config = {"extra": "forbid"}.
//
//docs:start forbid
type ForbidCookies struct {
	_               struct{} `extra:"forbid"`
	SessionID       string   `json:"session_id"`
	FatebookTracker *string  `json:"fatebook_tracker"`
	GoogallTracker  *string  `json:"googall_tracker"`
}

//docs:end forbid

// tutorial002: extra="forbid": a cookie that is not in the model is an
// extra_forbidden error.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Cookies ForbidCookies `cookie:""`
	}) (any, error) {
		return in.Cookies, nil
	}, fastapi.Name("read_items"))
	return app
}

// Preferences is
//
//	class Preferences(BaseModel):
//	    theme: str
//	    locale: str
//
//docs:start preferences
type Preferences struct {
	Theme  string `json:"theme"`
	Locale string `json:"locale"`
}

//docs:end preferences

// tutorial003: preferences: Annotated[Preferences | None, Cookie()] = None. The
// model is built only when the request has at least one of its cookies.
func tutorial003() *fastapi.App {
	app := fastapi.New()
	//docs:start optional-route
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Preferences *Preferences `cookie:""`
	}) (any, error) {
		return in.Preferences, nil
	}, fastapi.Name("read_items"))
	//docs:end optional-route
	return app
}

var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(tutorials["001"]())
}
