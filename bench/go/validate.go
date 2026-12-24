package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// ItemOut is the response model of GET /items/{item_id}.
type ItemOut struct {
	ItemID int    `json:"item_id"`
	Q      string `json:"q"`
	Limit  int    `json:"limit"`
}

// registerValidate is scenario 2: path and query constraints.
//
//	item_id: Annotated[int, Path(ge=1)]
//	q: Annotated[str, Query(min_length=3, max_length=50)]
//	limit: Annotated[int, Query(ge=1, le=100)] = 10
func registerValidate(app *fastapi.App) {
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int    `path:"item_id" ge:"1"`
		Q      string `query:"q" min_length:"3" max_length:"50"`
		Limit  int    `query:"limit" ge:"1" le:"100" default:"10"`
	}) (ItemOut, error) {
		return ItemOut{ItemID: in.ItemID, Q: in.Q, Limit: in.Limit}, nil
	}, fastapi.Name("read_item"))
}
