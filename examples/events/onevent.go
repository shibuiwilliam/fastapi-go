package main

import (
	"context"
	"errors"
	"os"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// The apps of docs_src/events/tutorial001.py and tutorial002.py. FastAPI Go has no
// on_event: the code of the "startup" and "shutdown" events is the part before and after
// the yield of a lifespan (or a Lifespan function, which returns the shutdown function).

type nameOnly struct {
	Name string `json:"name"`
}

// tutorial001 is
//
//	items = {}
//
//	@app.on_event("startup")
//	async def startup_event():
//	    items["foo"] = {"name": "Fighters"}
//	    items["bar"] = {"name": "Tenders"}
//
//	@app.get("/items/{item_id}")
//	async def read_items(item_id: str):
//	    return items[item_id]
func tutorial001() *fastapi.App {
	var mu sync.Mutex
	items := map[string]nameOnly{}
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		mu.Lock()
		defer mu.Unlock()
		items["foo"] = nameOnly{"Fighters"}
		items["bar"] = nameOnly{"Tenders"}
		return nil, nil, nil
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

// tutorial002 is
//
//	@app.on_event("shutdown")
//	def shutdown_event():
//	    with open("log.txt", mode="a") as log:
//	        log.write("Application shutdown")
//
// logPath is where the shutdown writes (the Python tutorial writes log.txt in the
// working directory).
func tutorial002(logPath string) *fastapi.App {
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		return nil, func(context.Context) error {
			return appendFile(logPath, "Application shutdown")
		}, nil
	}))
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []nameOnly{{"Foo"}}, nil
	}, fastapi.Name("read_items"))
	return app
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
