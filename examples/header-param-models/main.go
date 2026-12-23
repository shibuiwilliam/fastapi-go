// Command header-param-models ports the FastAPI tutorial page "Header Parameter
// Models" (docs/en/docs/tutorial/header-param-models.md,
// docs_src/header_param_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin) to it. The golden files compare each
// app with the real FastAPI (compat/cases/header-param-models/NNN, see
// main_test.go).
//
// The member names of a header model come from the json tag or, without one, are
// derived from the Go field name (SaveData is save_data, and the header save-data:
// only a derived name has its underscores turned into hyphens, like FastAPI's
// convert_underscores, which applies when the alias is the field name). The
// JSON keys of the response use the same derived snake_case names.
//
//	go run ./examples/header-param-models
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// CommonHeaders is
//
//	class CommonHeaders(BaseModel):
//	    host: str
//	    save_data: bool
//	    if_modified_since: str | None = None
//	    traceparent: str | None = None
//	    x_tag: list[str] = []
//
// The header names are host, save-data, if-modified-since, traceparent and
// x-tag; the JSON keys of the response are the snake_case names.
//
//docs:start model
type CommonHeaders struct {
	Host            string
	SaveData        bool
	IfModifiedSince *string
	Traceparent     *string
	XTag            []string `default:"[]"`
}

//docs:end model

// tutorial001: headers: Annotated[CommonHeaders, Header()].
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start route
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Headers CommonHeaders `header:""`
	}) (any, error) {
		return in.Headers, nil
	}, fastapi.Name("read_items"))
	//docs:end route
	return app
}

// ForbidCommonHeaders is CommonHeaders with model_config = {"extra": "forbid"}.
//
//docs:start forbid
type ForbidCommonHeaders struct {
	_               struct{} `extra:"forbid"`
	Host            string
	SaveData        bool
	IfModifiedSince *string
	Traceparent     *string
	XTag            []string `default:"[]"`
}

//docs:end forbid

// tutorial002: extra="forbid": any other header is an extra_forbidden error.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Headers ForbidCommonHeaders `header:""`
	}) (any, error) {
		return in.Headers, nil
	}, fastapi.Name("read_items"))
	return app
}

// UnderscoreHeaders is CommonHeaders for Header(convert_underscores=False): the
// header names keep their underscores (save_data, x_tag, ...). An explicit
// json name is used as it is, so the same tags name the header and the key.
//
//docs:start underscore
type UnderscoreHeaders struct {
	Host            string   `json:"host"`
	SaveData        bool     `json:"save_data"`
	IfModifiedSince *string  `json:"if_modified_since"`
	Traceparent     *string  `json:"traceparent"`
	XTag            []string `json:"x_tag" default:"[]"`
}

//docs:end underscore

// tutorial003: Header(convert_underscores=False). Without a derived name (the
// json tags are explicit) nothing is converted, which is the same declaration;
// the two models differ only in how the header names are derived, see
// examples/header-param-models/main_test.go for the 001 declaration without tags.
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Headers UnderscoreHeaders `header:""`
	}) (any, error) {
		return in.Headers, nil
	}, fastapi.Name("read_items"))
	return app
}

// ClientHeaders is
//
//	class ClientHeaders(BaseModel):
//	    x_client_name: str
//	    x_client_version: str
//
//docs:start client
type ClientHeaders struct {
	XClientName    string
	XClientVersion string
}

//docs:end client

// tutorial004: client: Annotated[ClientHeaders | None, Header()] = None. The
// model is only built when the request has at least one of its headers.
func tutorial004() *fastapi.App {
	app := fastapi.New()
	//docs:start client-route
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Client *ClientHeaders `header:""`
	}) (any, error) {
		return in.Client, nil
	}, fastapi.Name("read_items"))
	//docs:end client-route
	return app
}

var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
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
