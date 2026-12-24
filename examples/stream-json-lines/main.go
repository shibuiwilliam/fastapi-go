// Command stream-json-lines ports the FastAPI tutorial page "Stream JSON Lines"
// (docs/en/docs/advanced/stream-json-lines.md, docs_src/stream_json_lines/tutorial001.py).
//
// A handler that returns an iter.Seq (or an iter.Seq2 that yields an error, or a
// receive channel) is a stream: every item is validated against the item type and
// written as one line of application/jsonl, and flushed as soon as it is yielded.
// A generator without a return annotation in FastAPI is an iter.Seq[any] here: its
// items are written the way json.dumps writes them, with ", " and ": " as separators.
//
//	go run ./examples/stream-json-lines
package main

import (
	"context"
	"iter"
	"slices"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None
//
//docs:start item
type Item struct {
	Name        string  `json:"name"`
	Description *string `json:"description" required:""`
}

//docs:end item

func text(s string) *string { return &s }

//docs:start items
var items = []Item{
	{"Plumbus", text("A multi-purpose household device.")},
	{"Portal Gun", text("A portal opening device.")},
	{"Meeseeks Box", text("A box that summons a Meeseeks.")},
}

//docs:end items

// tutorial001: four generators, annotated or not, async or not. Go has no
// async/sync split, so the pairs share a handler.
func tutorial001() *fastapi.App {
	app := fastapi.New()

	// async def stream_items() -> AsyncIterable[Item]
	//docs:start typed
	typed := func(ctx context.Context, in struct{}) (iter.Seq[Item], error) {
		return slices.Values(items), nil
	}
	//docs:end typed
	// async def stream_items_no_annotation(): ... (items go through jsonable_encoder)
	//docs:start untyped
	untyped := func(ctx context.Context, in struct{}) (iter.Seq[any], error) {
		return func(yield func(any) bool) {
			for _, item := range items {
				if !yield(item) {
					return
				}
			}
		}, nil
	}
	//docs:end untyped
	//docs:start register
	fastapi.Get(app, "/items/stream", typed, fastapi.Name("stream_items"))
	//docs:end register
	fastapi.Get(app, "/items/stream-no-async", typed, fastapi.Name("stream_items_no_async"))
	//docs:start register-untyped
	fastapi.Get(app, "/items/stream-no-annotation", untyped, fastapi.Name("stream_items_no_annotation"))
	//docs:end register-untyped
	fastapi.Get(app, "/items/stream-no-async-no-annotation", untyped, fastapi.Name("stream_items_no_async_no_annotation"))
	return app
}

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
