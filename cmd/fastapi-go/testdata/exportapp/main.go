// Command exportapp is the program that the end-to-end tests of fastapi-go export from: one
// App with a REST route, a GraphQL schema (introspection off, no SDL route) and a code-first
// gRPC service. It lives under testdata so that no pattern builds it, and is built by its path.
package main

import (
	"context"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is a REST response, a GraphQL type and a gRPC message.
type Item struct {
	ID   int    `json:"id" pb:"1"`
	Name string `json:"name" pb:"2"`
}

// GetItemIn is the input of the three protocols.
type GetItemIn struct {
	ItemID int `path:"item_id" pb:"1" ge:"1"`
}

func getItem(_ context.Context, in GetItemIn) (*Item, error) {
	return &Item{ID: in.ItemID, Name: "item"}, nil
}

func newApp() *fastapi.App {
	app := fastapi.New(fastapi.Title("Export App"))
	fastapi.Get(app, "/items/{item_id}", getItem)

	svc := grpcx.NewService("items.v1.ItemService")
	grpcx.Unary(svc, "GetItem", getItem)
	grpcx.Of(app).Mount(svc)

	gql := graphql.NewSchema()
	graphql.Query(gql, "item", getItem)
	graphql.Mount(app, "/graphql", gql, graphql.Introspection(false))
	return app
}

func main() {
	if os.Getenv("EXPORTAPP_NOISE") != "" {
		println("stderr noise is fine") // stdout must stay clean for an export
	}
	uvicorn.Main(newApp())
}
