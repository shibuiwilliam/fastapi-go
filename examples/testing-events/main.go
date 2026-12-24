// Command testing-events ports the FastAPI page "Testing Events: lifespan and
// startup - shutdown" (docs/en/docs/advanced/testing-events.md,
// docs_src/app_testing/tutorial004.py).
//
// The app fills "items" in its lifespan and clears them at shutdown. The test
// (main_test.go) shows that fastapitest.New runs the lifespan for the life of the
// test, as "with TestClient(app)" does.
//
//	go run ./examples/testing-events --port 8000
package main

import (
	"context"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is a stored item.
type Item struct {
	Name string `json:"name"`
}

// Items is the "items" dict of the tutorial, owned by the app.
//
//docs:start items
type Items struct {
	mu sync.RWMutex
	m  map[string]Item
}

//docs:end items

// NewItems returns an empty store.
func NewItems() *Items { return &Items{m: map[string]Item{}} }

// Len returns the number of items.
func (s *Items) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.m)
}

func (s *Items) get(id string) (Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.m[id]
	return it, ok
}

func (s *Items) fill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m["foo"] = Item{Name: "Fighters"}
	s.m["bar"] = Item{Name: "Tenders"}
}

func (s *Items) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.m)
}

type readItemsIn struct {
	ItemID string `path:"item_id"`
	Items  *Items `depends:""`
}

//docs:start read-items
func readItems(ctx context.Context, in readItemsIn) (Item, error) {
	it, ok := in.Items.get(in.ItemID)
	if !ok {
		return Item{}, &fastapi.HTTPException{StatusCode: 404, Detail: "Item not found"}
	}
	return it, nil
}

//docs:end read-items

//docs:start app
func newApp(items *Items) *fastapi.App {
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		items.fill()
		return nil, func(ctx context.Context) error {
			items.clear() // clean up items
			return nil
		}, nil
	}))
	fastapi.ProvideValue(app, items)
	fastapi.Get(app, "/items/{item_id}", readItems)
	return app
}

//docs:end app

func main() {
	uvicorn.Main(newApp(NewItems()))
}
