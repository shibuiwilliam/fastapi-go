// Command metadata ports the FastAPI tutorial page "Metadata and Docs URLs"
// (docs/en/docs/tutorial/metadata.md, docs_src/metadata/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real FastAPI
// (compat/cases/metadata/NNN, see main_test.go): the items endpoint, the OpenAPI
// document, and the HTML of the docs pages.
//
//	go run ./examples/metadata
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

const description = `
ChimichangApp API helps you do awesome stuff. 🚀

## Items

You can **read items**.

## Users

You will be able to:

* **Create users** (_not implemented_).
* **Read users** (_not implemented_).
`

type named struct {
	Name string `json:"name"`
}

func readItems(items ...string) func(context.Context, struct{}) (any, error) {
	return func(context.Context, struct{}) (any, error) {
		out := make([]named, len(items))
		for i, n := range items {
			out[i] = named{n}
		}
		return out, nil
	}
}

func metadataApp(license openapi.License) *fastapi.App {
	app := fastapi.New(
		fastapi.Title("ChimichangApp"),
		fastapi.Description(description),
		fastapi.Summary("Deadpool's favorite app. Nuff said."),
		fastapi.Version("0.0.1"),
		fastapi.TermsOfService("http://example.com/terms/"),
		fastapi.Contact(openapi.Contact{
			Name:  "Deadpoolio the Amazing",
			URL:   "http://x-force.example.com/contact/",
			Email: "dp@x-force.example.com",
		}),
		fastapi.License(license),
	)
	fastapi.Get(app, "/items/", readItems("Katana"), fastapi.Name("read_items"))
	return app
}

// tutorial001: title, description, summary, version, terms_of_service, contact
// and license_info with a url.
func tutorial001() *fastapi.App {
	return metadataApp(openapi.License{Name: "Apache 2.0", URL: "https://www.apache.org/licenses/LICENSE-2.0.html"})
}

// tutorial001_1: license_info with an identifier.
func tutorial001_1() *fastapi.App {
	return metadataApp(openapi.License{Name: "Apache 2.0", Identifier: "Apache-2.0"})
}

// tutorial002: openapi_url="/api/v1/openapi.json".
func tutorial002() *fastapi.App {
	app := fastapi.New(fastapi.OpenAPIURL("/api/v1/openapi.json"))
	fastapi.Get(app, "/items/", readItems("Foo"), fastapi.Name("read_items"))
	return app
}

// tutorial003: docs_url="/documentation", redoc_url=None ("" turns a URL off).
func tutorial003() *fastapi.App {
	app := fastapi.New(fastapi.DocsURL("/documentation"), fastapi.RedocURL(""))
	fastapi.Get(app, "/items/", readItems("Foo"), fastapi.Name("read_items"))
	return app
}

// tutorial004: openapi_tags.
func tutorial004() *fastapi.App {
	app := fastapi.New(fastapi.OpenAPITags(
		openapi.Tag{
			Name:        "users",
			Description: "Operations with users. The **login** logic is also here.",
		},
		openapi.Tag{
			Name:        "items",
			Description: "Manage items. So _fancy_ they have their own docs.",
			ExternalDocs: &openapi.ExternalDocumentation{
				Description: "Items external docs",
				URL:         "https://fastapi.tiangolo.com/",
			},
		},
	))
	fastapi.Get(app, "/users/", readItems("Harry", "Ron"), fastapi.Name("get_users"), fastapi.Tags("users"))
	fastapi.Get(app, "/items/", readItems("wand", "flying broom"), fastapi.Name("get_items"), fastapi.Tags("items"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001_1": tutorial001_1, "002": tutorial002, "003": tutorial003, "004": tutorial004,
}

func main() {
	uvicorn.Main(tutorials["004"]())
}
