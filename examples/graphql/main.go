// Command graphql is a GraphQL endpoint next to the REST routes. It corresponds to the
// FastAPI how-to page "GraphQL" (docs/en/docs/how-to/graphql.md), which mounts an
// external library; here the schema is built from Go types by package graphql and
// mounted like a router:
//
//	go run ./examples/graphql --port 8000
//
//	curl -X POST localhost:8000/graphql -H 'Content-Type: application/json' \
//	     -d '{"query": "{ user { name, age } }"}'
//
// With GRAPHQL_EXAMPLE=full the same command serves the fuller bookshop of full.go: a
// DataLoader, a subscription, dependency injection, validation, GraphiQL, the SDL and
// telemetry.
//
//docs:start imports
package main

import (
	"context"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// User is an object type with two fields. A Go struct is an object type; the json tags
// give the field names.
//
//docs:start schema
type User struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// newSchema builds a schema whose only field is the query user, which always returns
// the same value.
func newSchema() *graphql.Schema {
	s := graphql.NewSchema()
	graphql.Query(s, "user", func(ctx context.Context, _ struct{}) (User, error) {
		return User{Name: "Patrick", Age: 100}, nil
	})
	return s
}

//docs:end schema

// newApp includes the GraphQL router with the prefix /graphql, the way any router is
// included.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	app.IncludeRouter(graphql.NewRouter(newSchema()), fastapi.Prefix("/graphql"))
	return app
}

//docs:end app

// tutorials maps the tutorial number to its app; compat/cases/graphql/NNN holds the
// golden files (see main_test.go).
var tutorials = map[string]func() *fastapi.App{"001": newApp}

//docs:start main
func main() {
	if os.Getenv("GRAPHQL_EXAMPLE") == "full" { // the bookshop of full.go
		uvicorn.Main(newFullApp(newStore(), fastapi.Telemetry(newTelemetry())))
		return
	}
	uvicorn.Main(newApp())
}

//docs:end main
