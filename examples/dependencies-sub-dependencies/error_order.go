package main

// The app of compat/cases/dependencies-sub-dependencies/100-error-order (it has no tutorial
// file: it is a Python app of this repository): sub-dependencies with parameters from every
// source, to compare the order of their errors and of the early exit with FastAPI.

import (
	"context"
	"net/http"
	"strconv"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Item is
//
//	class Item(BaseModel):
//	    name: str
//	    price: float
type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

type (
	// QValue is what dep_q returns, TokenValue what dep_token returns and SessionValue
	// what dep_session returns.
	QValue       int
	TokenValue   string
	SessionValue string
)

func errorOrderApp() *fastapi.App {
	app := fastapi.New()
	// async def dep_q(q: int)
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Q int `query:"q"`
	}) (QValue, error) {
		return QValue(in.Q), nil
	})
	// async def dep_token(x_token: Annotated[str, Header()], q: Annotated[int, Depends(dep_q)]):
	//     if x_token != "good":
	//         raise HTTPException(status_code=400, detail="bad token")
	fastapi.Provide(app, func(ctx context.Context, in struct {
		XToken string `header:"x-token"`
		Q      QValue `depends:""`
	}) (TokenValue, error) {
		if in.XToken != "good" {
			return "", fastapi.NewHTTPException(http.StatusBadRequest, "bad token")
		}
		return TokenValue(in.XToken + ":" + strconv.Itoa(int(in.Q))), nil
	})
	// async def dep_session(session: Annotated[str, Cookie()], page: int = 1)
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Session string `cookie:"session"`
		Page    int    `query:"page" default:"1"`
	}) (SessionValue, error) {
		return SessionValue(in.Session + ":" + strconv.Itoa(in.Page)), nil
	})
	fastapi.Post(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID  int          `path:"item_id"`
		Item    Item         `body:""`
		Token   TokenValue   `depends:""`
		Session SessionValue `depends:""`
		Limit   int          `query:"limit" default:"10"`
	}) (any, error) {
		return struct {
			ItemID  int    `json:"item_id"`
			Item    Item   `json:"item"`
			Token   string `json:"token"`
			Session string `json:"session"`
			Limit   int    `json:"limit"`
		}{in.ItemID, in.Item, string(in.Token), string(in.Session), in.Limit}, nil
	}, fastapi.Name("create_item"))
	return app
}
