// Command handling-errors ports the FastAPI tutorial page "Handling Errors"
// (docs/en/docs/tutorial/handling-errors.md, docs_src/handling_errors/tutorial001..006.py).
//
// Each Python tutorial file declares its own app, so each one is a separate app
// constructor; tutorial004 to tutorial006 override the same handlers differently.
//
//	go run ./examples/handling-errors --tutorial 004 --port 8000
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

var items = map[string]string{"foo": "The Foo Wrestlers"}

// readItem is tutorial001 (the Python function has no return annotation, so the
// result type is any and there is no response model):
//
//	if item_id not in items:
//	    raise HTTPException(status_code=404, detail="Item not found")
//
//docs:start read-item
func readItem(ctx context.Context, in struct {
	ItemID string `path:"item_id"`
}) (any, error) {
	item, ok := items[in.ItemID]
	if !ok {
		return nil, fastapi.NewHTTPException(404, "Item not found")
	}
	return map[string]string{"item": item}, nil
}

//docs:end read-item

// tutorial001: raise an HTTPException; the client gets {"detail": "Item not found"}.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", readItem) // name "read_item"
	return app
}

// tutorial002: add custom headers to the error.
//
//	raise HTTPException(status_code=404, detail="Item not found",
//	                    headers={"X-Error": "There goes my error"})
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items-header/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (any, error) {
		item, ok := items[in.ItemID]
		if !ok {
			return nil, &fastapi.HTTPException{
				StatusCode: 404,
				Detail:     "Item not found",
				Headers:    map[string]string{"X-Error": "There goes my error"},
			}
		}
		return map[string]string{"item": item}, nil
	}, fastapi.Name("read_item_header"))
	return app
}

//docs:end tutorial002

// UnicornException is
//
//	class UnicornException(Exception):
//	    def __init__(self, name: str):
//	        self.name = name
//
//docs:start unicorn
type UnicornException struct{ Name string }

// Error implements error.
func (e *UnicornException) Error() string { return "unicorn " + e.Name }

//docs:end unicorn

// tutorial003: a custom exception and its handler.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *UnicornException) (fastapi.Responder, error) {
		return fastapi.NewJSONResponse(418, map[string]string{
			"message": fmt.Sprintf("Oops! %s did something. There goes a rainbow...", err.Name),
		}), nil
	})
	fastapi.Get(app, "/unicorns/{name}", func(ctx context.Context, in struct {
		Name string `path:"name"`
	}) (any, error) {
		if in.Name == "yolo" {
			return nil, &UnicornException{Name: in.Name}
		}
		return map[string]string{"unicorn_name": in.Name}, nil
	}, fastapi.Name("read_unicorn"))
	return app
}

//docs:end tutorial003

// readIntItem is the endpoint of tutorial004 and tutorial006.
//
//docs:start read-int-item
func readIntItem(ctx context.Context, in struct {
	ItemID int `path:"item_id"`
}) (any, error) {
	if in.ItemID == 3 {
		return nil, fastapi.NewHTTPException(418, "Nope! I don't like 3.")
	}
	return map[string]int{"item_id": in.ItemID}, nil
}

//docs:end read-int-item

// pyTuple is Python's repr of a location, for the message of tutorial004.
//
//docs:start py-tuple
func pyTuple(loc schema.Loc) string {
	parts := make([]string, len(loc))
	for i, it := range loc {
		if s, ok := it.(string); ok {
			parts[i] = "'" + s + "'"
		} else {
			parts[i] = fmt.Sprint(it)
		}
	}
	if len(parts) == 1 {
		return "(" + parts[0] + ",)"
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

//docs:end py-tuple

// tutorial004: override the default handlers. The HTTPException handler also answers
// the 404 and 405 of the router, as with Starlette's HTTPException handler.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.HTTPException) (fastapi.Responder, error) {
		return fastapi.NewPlainTextResponse(err.StatusCode, fmt.Sprint(err.Detail)), nil
	})
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.RequestValidationError) (fastapi.Responder, error) {
		message := "Validation errors:"
		for _, e := range err.Errors() {
			message += fmt.Sprintf("\nField: %s, Error: %s", pyTuple(e.Loc), e.Msg)
		}
		return fastapi.NewPlainTextResponse(400, message), nil
	})
	fastapi.Get(app, "/items/{item_id}", readIntItem, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial004

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    title: str
//	    size: int
//
//docs:start item-model
type Item struct {
	Title string `json:"title"`
	Size  int    `json:"size"`
}

//docs:end item-model

// tutorial005: use the RequestValidationError body in the response.
//
//	content=jsonable_encoder({"detail": exc.errors(), "body": exc.body})
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.RequestValidationError) (fastapi.Responder, error) {
		// jsonable_encoder({"detail": exc.errors(), "body": exc.body}): an ordered
		// object keeps "detail" before "body", as the dict does.
		content, cerr := schema.AppendJSONable(nil, schema.NewObject(
			schema.Member{Key: "detail", Value: err.Errors()},
			schema.Member{Key: "body", Value: err.Body},
		))
		if cerr != nil {
			return nil, fmt.Errorf("encoding the error: %w", cerr)
		}
		return fastapi.NewResponse(422, content, "application/json"), nil
	})
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (any, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"))
	return app
}

//docs:end tutorial005

// tutorial006: reuse the default handlers.
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.HTTPException) (fastapi.Responder, error) {
		log.Printf("OMG! An HTTP error!: %v", err)
		return fastapi.HTTPExceptionHandler(ctx, r, err)
	})
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.RequestValidationError) (fastapi.Responder, error) {
		log.Printf("OMG! The client sent invalid data!: %v", err)
		return fastapi.RequestValidationExceptionHandler(ctx, r, err)
	})
	fastapi.Get(app, "/items/{item_id}", readIntItem, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial006

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003,
	"004": tutorial004, "005": tutorial005, "006": tutorial006,
}

// selectTutorial removes --tutorial NAME (or --tutorial=NAME) from args and returns
// NAME, "003" when it is not given. The rest of the arguments are uvicorn's, which
// rejects an option it does not know, so the standard flag package cannot be used
// here.
func selectTutorial(args []string) (name string, rest []string) {
	name = "003"
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--tutorial" && i+1 < len(args):
			name = args[i+1]
			i++
		case strings.HasPrefix(a, "--tutorial="):
			name = strings.TrimPrefix(a, "--tutorial=")
		default:
			rest = append(rest, a)
		}
	}
	return name, rest
}

func main() {
	name, rest := selectTutorial(os.Args[1:])
	build, ok := tutorials[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown --tutorial %q (001 to 006)\n", name)
		os.Exit(2)
	}
	os.Args = append(os.Args[:1], rest...)
	uvicorn.Main(build())
}
