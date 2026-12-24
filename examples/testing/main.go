// Command testing ports the apps of the FastAPI tutorial page "Testing"
// (docs/en/docs/tutorial/testing.md, docs_src/app_testing/tutorial001.py to
// tutorial004.py and app_a, app_b). The golden files compare each app with the real
// FastAPI (compat/cases/testing/NNN, see main_test.go).
//
// The tutorial is about the tests that sit next to the apps: they use Starlette's
// TestClient, here fastapitest (see the tests of the other examples). What is
// compared is the application part.
//
// FastAPI's on_event("startup") and the lifespan are both a Lifespan function in Go, so
// tutorial003 and tutorial004 are the same app; the items are filled when the app
// starts (the TestClient context manager runs it in FastAPI, App.Startup here).
//
//	go run ./examples/testing
package main

import (
	"context"
	"errors"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start message
type message struct {
	Msg string `json:"msg"`
}

//docs:end message

// tutorial001: GET / answers {"msg": "Hello World"}.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (any, error) {
		return message{"Hello World"}, nil
	}, fastapi.Name("read_main"))
	return app
}

//docs:end tutorial001

// tutorial002: the same app with a WebSocket route that sends {"msg": "Hello WebSocket"}
// and closes.
func tutorial002() *fastapi.App {
	app := tutorial001()
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendJSON(ctx, message{"Hello WebSocket"}); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("websocket"))
	return app
}

type name struct {
	Name string `json:"name"`
}

// tutorial003 and tutorial004: items that are filled at startup (on_event("startup") or
// a lifespan, which also clears them at shutdown). The items are owned by the app.
//
//docs:start items-app
func itemsApp() *fastapi.App {
	var mu sync.Mutex
	items := map[string]name{}
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		mu.Lock()
		items["foo"] = name{"Fighters"}
		items["bar"] = name{"Tenders"}
		mu.Unlock()
		return nil, func(context.Context) error {
			mu.Lock()
			clear(items)
			mu.Unlock()
			return nil
		}, nil
	}))
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		item, ok := items[in.ItemID]
		if !ok {
			return nil, errors.New("KeyError: " + in.ItemID) // a 500, like Python's KeyError
		}
		return item, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end items-app

// tutorial003: the startup event.
func tutorial003() *fastapi.App { return itemsApp() }

// tutorial004: the lifespan.
func tutorial004() *fastapi.App { return itemsApp() }

// appA is app_a/main.py: GET / answers {"msg": "Hello World"}.
//
//docs:start app-a
func appA() *fastapi.App { return tutorial001() }

//docs:end app-a

// Item is the model of app_b.
//
//docs:start item
type Item struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
}

const fakeSecretToken = "coneofsilence"

//docs:end item

// appB is app_b/main.py: a bigger application with a required header and a fake database.
//
//docs:start app-b
func appB() *fastapi.App {
	var mu sync.Mutex
	desc := func(s string) *string { return &s }
	fakeDB := map[string]Item{
		"foo": {"foo", "Foo", desc("There goes my hero")},
		"bar": {"bar", "Bar", desc("The bartenders")},
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
		XToken string `header:"x-token"`
	}) (Item, error) {
		if in.XToken != fakeSecretToken {
			return Item{}, fastapi.NewHTTPException(400, "Invalid X-Token header")
		}
		mu.Lock()
		defer mu.Unlock()
		item, ok := fakeDB[in.ItemID]
		if !ok {
			return Item{}, fastapi.NewHTTPException(404, "Item not found")
		}
		return item, nil
	}, fastapi.Name("read_main"))
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item   Item   `body:""`
		XToken string `header:"x-token"`
	}) (Item, error) {
		if in.XToken != fakeSecretToken {
			return Item{}, fastapi.NewHTTPException(400, "Invalid X-Token header")
		}
		mu.Lock()
		defer mu.Unlock()
		if _, ok := fakeDB[in.Item.ID]; ok {
			return Item{}, fastapi.NewHTTPException(409, "Item already exists")
		}
		fakeDB[in.Item.ID] = in.Item
		return in.Item, nil
	}, fastapi.Name("create_item"))
	return app
}

//docs:end app-b

func main() {
	uvicorn.Main(tutorial004())
}
