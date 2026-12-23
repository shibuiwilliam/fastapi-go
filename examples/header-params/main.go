// Command header-params ports the FastAPI tutorial page "Header Parameters"
// (docs/en/docs/tutorial/header-params.md, docs_src/header_params/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin, the same tutorial written without
// Annotated) to it. The golden files compare each app with the real FastAPI
// (compat/cases/header-params/NNN, see main_test.go).
//
//	go run ./examples/header-params
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001: user_agent: Annotated[str | None, Header()] = None. The Python
// name user_agent becomes the header User-Agent (underscores to hyphens); the Go
// field name UserAgent gets the same treatment.
func tutorial001() *fastapi.App {
	//docs:start user-agent
	type result struct {
		UserAgent *string `json:"User-Agent"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		UserAgent *string `header:"user-agent"`
	}) (any, error) {
		return result{in.UserAgent}, nil
	}, fastapi.Name("read_items"))
	//docs:end user-agent
	return app
}

// tutorial002: Header(convert_underscores=False). The header name is spelled
// out: an explicit name is used as it is.
func tutorial002() *fastapi.App {
	//docs:start convert-underscores
	type result struct {
		StrangeHeader *string `json:"strange_header"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		StrangeHeader *string `header:"strange_header"`
	}) (any, error) {
		return result{in.StrangeHeader}, nil
	}, fastapi.Name("read_items"))
	//docs:end convert-underscores
	return app
}

// tutorial003: x_token: Annotated[list[str] | None, Header()] = None collects
// every X-Token header.
func tutorial003() *fastapi.App {
	//docs:start list
	type result struct {
		XTokenValues *[]string `json:"X-Token values"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		XToken *[]string `header:"x-token"`
	}) (any, error) {
		return result{in.XToken}, nil
	}, fastapi.Name("read_items"))
	//docs:end list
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
