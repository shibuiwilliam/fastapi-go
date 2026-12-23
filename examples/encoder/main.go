// Command encoder ports the FastAPI tutorial page "JSON Compatible Encoder"
// (docs/en/docs/tutorial/encoder.md, docs_src/encoder/tutorial001.py). The golden
// files compare the app with the real FastAPI (compat/cases/encoder/001, see
// main_test.go).
//
// jsonable_encoder is schema.JSONable: it turns a value with a time.Time into
// values that encoding/json writes as they are (the datetime becomes its ISO 8601
// text). The endpoint returns nothing, so the response is JSON null.
//
//	go run ./examples/encoder
package main

import (
	"context"
	"sync"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is
//
//	class Item(BaseModel):
//	    title: str
//	    timestamp: datetime
//	    description: str | None = None
//
//docs:start item-model
type Item struct {
	Title       string    `json:"title"`
	Timestamp   time.Time `json:"timestamp"`
	Description *string   `json:"description"`
}

//docs:end item-model

// tutorial001: fake_db[id] = jsonable_encoder(item).
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	var mu sync.Mutex
	fakeDB := map[string]any{}
	app := fastapi.New()
	fastapi.Put(app, "/items/{id}", func(ctx context.Context, in struct {
		ID   string `path:"id"`
		Item Item   `body:""`
	}) (any, error) {
		jsonCompatibleItemData, err := schema.JSONable(in.Item)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		fakeDB[in.ID] = jsonCompatibleItemData
		return nil, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
