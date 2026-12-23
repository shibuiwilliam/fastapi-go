// Command body-fields ports the FastAPI tutorial page "Body - Fields"
// (docs/en/docs/tutorial/body-fields.md, docs_src/body_fields/tutorial001.py).
// The golden files compare the app with the real FastAPI
// (compat/cases/body-fields/001 and 001-non-an, see main_test.go).
//
//	go run ./examples/body-fields
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = Field(default=None, title="The description of the item", max_length=300)
//	    price: float = Field(gt=0, description="The price must be greater than zero")
//	    tax: float | None = None
//
// Field() is a set of struct tags next to the json name.
//
//docs:start item
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description" title:"The description of the item" max_length:"300"`
	Price       float64  `json:"price" gt:"0" description:"The price must be greater than zero"`
	Tax         *float64 `json:"tax"`
}

//docs:end item

// tutorial001: item: Annotated[Item, Body(embed=True)].
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:",embed"`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

// tutorials maps the tutorial number to its app; "001-non-an" is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "001-non-an": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
