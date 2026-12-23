// Command body-updates ports the FastAPI tutorial page "Body - Updates"
// (docs/en/docs/tutorial/body-updates.md, docs_src/body_updates/tutorial001.py
// and tutorial002.py).
//
// tutorial001 replaces a stored item with PUT. tutorial002 updates it partially
// with PATCH: only the fields that the client sent are changed, and a field that
// is sent as null is changed to null. Python tells those apart with pydantic's
// model_fields_set (model_dump(exclude_unset=True)); Go does it with fastapi.Opt,
// a field that is unset, null or a value.
//
//	go run ./examples/body-updates --port 8000   # serves tutorial002
package main

import (
	"context"
	"fmt"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str | None = None
//	    description: str | None = None
//	    price: float | None = None
//	    tax: float = 10.5
//	    tags: list[str] = []
//
// An Opt member is unset when the JSON has no such key, null when it is null and
// a value otherwise. A member with a default tag that the client leaves out holds
// the default but is still unset, so a patch does not overwrite the stored value
// with it, and an Opt with a default that is not null (tax) does not accept null,
// as in Python.
//
//docs:start item-model
type Item struct {
	Name        fastapi.Opt[string]   `json:"name"`
	Description fastapi.Opt[string]   `json:"description"`
	Price       fastapi.Opt[float64]  `json:"price"`
	Tax         fastapi.Opt[float64]  `json:"tax" default:"10.5"`
	Tags        fastapi.Opt[[]string] `json:"tags" default:"[]"`
}

//docs:end item-model

// store is the in-memory table of the tutorial (the `items` dict). Each app has
// its own, and handlers run concurrently, so it has a lock.
type store struct {
	mu    sync.Mutex
	items map[string]Item
}

// newStore returns the three items of the tutorial. They are written as the
// dicts of the Python code and validated like a body, so the members that a dict
// leaves out have their defaults.
func newStore() *store {
	adapter, err := schema.NewTypeAdapter[Item]()
	if err != nil {
		panic(err)
	}
	items := map[string]Item{}
	for id, doc := range map[string]string{
		"foo": `{"name": "Foo", "price": 50.2}`,
		"bar": `{"name": "Bar", "description": "The bartenders", "price": 62, "tax": 20.2}`,
		"baz": `{"name": "Baz", "description": null, "price": 50.2, "tax": 10.5, "tags": []}`,
	} {
		item, err := adapter.ValidateJSON([]byte(doc))
		if err != nil {
			panic(err)
		}
		items[id] = item
	}
	return &store{items: items}
}

func (s *store) get(id string) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		// The Python tutorial does items[item_id] and fails with a KeyError, which
		// is a 500: an error that is not an HTTPException is a server error too.
		return Item{}, fmt.Errorf("KeyError: %q", id)
	}
	return item, nil
}

type readItemIn struct {
	ItemID string `path:"item_id"`
}

//docs:start update-in
type updateItemIn struct {
	ItemID string `path:"item_id"`
	Item   Item   `body:""`
}

//docs:end update-in

func readItem(s *store) func(context.Context, readItemIn) (Item, error) {
	return func(_ context.Context, in readItemIn) (Item, error) { return s.get(in.ItemID) }
}

// tutorial001:
//
//	@app.put("/items/{item_id}", response_model=Item)
//	async def update_item(item_id: str, item: Item):
//	    update_item_encoded = jsonable_encoder(item)
//	    items[item_id] = update_item_encoded
//	    return update_item_encoded
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	s := newStore()
	fastapi.Get(app, "/items/{item_id}", readItem(s), fastapi.Name("read_item"))
	fastapi.Put(app, "/items/{item_id}", func(_ context.Context, in updateItemIn) (Item, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.items[in.ItemID] = in.Item
		return in.Item, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

// tutorial002:
//
//	@app.patch("/items/{item_id}")
//	async def update_item(item_id: str, item: Item) -> Item:
//	    stored_item_data = items[item_id]
//	    stored_item_model = Item(**stored_item_data)
//	    update_data = item.model_dump(exclude_unset=True)
//	    updated_item = stored_item_model.model_copy(update=update_data)
//	    items[item_id] = jsonable_encoder(updated_item)
//	    return updated_item
//
// model_dump(exclude_unset=True) followed by model_copy(update=...) is
// fastapi.ApplyPatch: it copies the members that the request set (a value or
// null) over the stored item.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	s := newStore()
	fastapi.Get(app, "/items/{item_id}", readItem(s), fastapi.Name("read_item"))
	fastapi.Patch(app, "/items/{item_id}", func(_ context.Context, in updateItemIn) (Item, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		stored, ok := s.items[in.ItemID]
		if !ok {
			return Item{}, fmt.Errorf("KeyError: %q", in.ItemID) // a 500, like Python's KeyError
		}
		// stored is a copy of the map's value: ApplyPatch changes the copy, and the
		// lock held since the read makes the read-patch-write one step
		fastapi.ApplyPatch(&stored, in.Item)
		s.items[in.ItemID] = stored
		return stored, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorials["002"]())
}
