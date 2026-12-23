// Command response-model ports the FastAPI tutorial page "Response Model -
// Return Type" (docs/en/docs/tutorial/response-model.md,
// docs_src/response_model/tutorialNNN.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (for example "003_01") to it. The golden files compare each
// app with the real FastAPI (compat/cases/response-model/NNN, see main_test.go).
//
// In Go the handler's result type is the response model (the return type
// annotation of the Python function), and fastapi.ResponseModel[M]() is
// response_model=M when the handler returns a different type or any.
//
// EmailStr is fastapi.Email.
//
// docs_src/response_model/tutorial003_04.py is Python-only: its return type
// annotation "Response | dict" is not a valid response model and FastAPI fails
// at startup (FastAPIError), which has no Go counterpart.
//
//	go run ./examples/response-model
package main

import (
	"context"
	"fmt"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//	    price: float
//	    tax: float | None = None
//	    tags: list[str] = []
//
//docs:start item
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Price       float64  `json:"price"`
	Tax         *float64 `json:"tax"`
	Tags        []string `json:"tags" default:"[]"`
}

//docs:end item

// tutorial001: response_model=Item and response_model=list[Item] with a return
// annotation of Any: the result is validated and filtered by the response model.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start tutorial001
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (Item, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"))
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) ([]Item, error) {
		return []Item{{Name: "Portal Gun", Price: 42.0}, {Name: "Plumbus", Price: 32.0}}, nil
	}, fastapi.Name("read_items"))
	//docs:end tutorial001
	return app
}

// UserIn is
//
//	class UserIn(BaseModel):
//	    username: str
//	    password: str
//	    email: EmailStr
//	    full_name: str | None = None
//
//docs:start user-in
type UserIn struct {
	Username string        `json:"username"`
	Password string        `json:"password"`
	Email    fastapi.Email `json:"email"`
	FullName *string       `json:"full_name"`
}

//docs:end user-in

// UserOut is UserIn without the password (tutorial003; BaseUser of tutorial003_01
// has the same members).
//
//docs:start user-out
type UserOut struct {
	Username string        `json:"username"`
	Email    fastapi.Email `json:"email"`
	FullName *string       `json:"full_name"`
}

//docs:end user-out

// tutorial002: the password is sent back (the tutorial's warning).
func tutorial002() *fastapi.App {
	app := fastapi.New()
	//docs:start user-in-route
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		User UserIn `body:""`
	}) (UserIn, error) {
		return in.User, nil
	}, fastapi.Name("create_user"))
	//docs:end user-in-route
	return app
}

// tutorial003: response_model=UserOut with the handler returning a UserIn.
func tutorial003() *fastapi.App {
	app := fastapi.New()
	//docs:start user-out-route
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		User UserIn `body:""`
	}) (any, error) {
		return in.User, nil
	}, fastapi.Name("create_user"), fastapi.ResponseModel[UserOut]())
	//docs:end user-out-route
	return app
}

// tutorial003_01: the return annotation -> BaseUser while the value is a UserIn,
// a subclass of BaseUser (an embedded struct in Go: the base members come first).
func tutorial003_01() *fastapi.App {
	//docs:start inherit
	type BaseUser struct {
		Username string        `json:"username"`
		Email    fastapi.Email `json:"email"`
		FullName *string       `json:"full_name"`
	}
	type UserIn struct {
		BaseUser
		Password string `json:"password"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		User UserIn `body:""`
	}) (any, error) {
		return in.User, nil
	}, fastapi.Name("create_user"), fastapi.ResponseModel[BaseUser]())
	//docs:end inherit
	return app
}

// tutorial003_02: -> Response. The handler returns a response object, so there
// is no response model.
func tutorial003_02() *fastapi.App {
	app := fastapi.New()
	//docs:start responder
	fastapi.Get(app, "/portal", func(ctx context.Context, in struct {
		Teleport bool `query:"teleport" default:"false"`
	}) (fastapi.Responder, error) {
		if in.Teleport {
			return fastapi.NewRedirectResponse("https://www.youtube.com/watch?v=dQw4w9WgXcQ"), nil
		}
		return fastapi.NewJSONResponse(200, map[string]string{"message": "Here's your interdimensional portal."}), nil
	}, fastapi.Name("get_portal"))
	//docs:end responder
	return app
}

// tutorial003_03: -> RedirectResponse.
func tutorial003_03() *fastapi.App {
	app := fastapi.New()
	//docs:start redirect
	fastapi.Get(app, "/teleport", func(ctx context.Context, _ struct{}) (*fastapi.RedirectResponse, error) {
		return fastapi.NewRedirectResponse("https://www.youtube.com/watch?v=dQw4w9WgXcQ"), nil
	}, fastapi.Name("get_teleport"))
	//docs:end redirect
	return app
}

// tutorial003_05: response_model=None with -> Response | dict: no response
// model, and either a response object or a dict.
func tutorial003_05() *fastapi.App {
	type message struct {
		Message string `json:"message"`
	}
	app := fastapi.New()
	//docs:start any-result
	fastapi.Get(app, "/portal", func(ctx context.Context, in struct {
		Teleport bool `query:"teleport" default:"false"`
	}) (any, error) {
		if in.Teleport {
			return fastapi.NewRedirectResponse("https://www.youtube.com/watch?v=dQw4w9WgXcQ"), nil
		}
		return message{"Here's your interdimensional portal."}, nil
	}, fastapi.Name("get_portal"))
	//docs:end any-result
	return app
}

// itemsOf validates the dicts of the tutorial like a body, so that the members a
// dict leaves out are unset (what response_model_exclude_unset needs).
func itemsOf[T any](docs map[string]string) map[string]T {
	adapter, err := schema.NewTypeAdapter[T]()
	if err != nil {
		panic(err)
	}
	items := map[string]T{}
	for id, doc := range docs {
		if items[id], err = adapter.ValidateJSON([]byte(doc)); err != nil {
			panic(err)
		}
	}
	return items
}

// lookup is items[item_id]: a missing key is a KeyError, a 500.
func lookup[T any](mu *sync.Mutex, items map[string]T, id string) (T, error) {
	mu.Lock()
	defer mu.Unlock()
	item, ok := items[id]
	if !ok {
		var zero T
		return zero, fmt.Errorf("KeyError: %q", id)
	}
	return item, nil
}

type itemID struct {
	ItemID string `path:"item_id"`
}

// tutorial004: response_model_exclude_unset=True leaves out the members that
// the stored dict does not have.
func tutorial004() *fastapi.App {
	// The Item of tutorial 004:
	//
	//	class Item(BaseModel):
	//	    name: str
	//	    description: str | None = None
	//	    price: float
	//	    tax: float = 10.5
	//	    tags: list[str] = []
	//
	// The Opt members remember whether the JSON had the key.
	//docs:start unset-model
	type Item struct {
		Name        string                `json:"name"`
		Description fastapi.Opt[string]   `json:"description"`
		Price       float64               `json:"price"`
		Tax         fastapi.Opt[float64]  `json:"tax" default:"10.5"`
		Tags        fastapi.Opt[[]string] `json:"tags" default:"[]"`
	}
	//docs:end unset-model
	var mu sync.Mutex
	items := itemsOf[Item](map[string]string{
		"foo": `{"name": "Foo", "price": 50.2}`,
		"bar": `{"name": "Bar", "description": "The bartenders", "price": 62, "tax": 20.2}`,
		"baz": `{"name": "Baz", "description": null, "price": 50.2, "tax": 10.5, "tags": []}`,
	})
	app := fastapi.New()
	//docs:start unset-route
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in itemID) (Item, error) {
		return lookup(&mu, items, in.ItemID)
	}, fastapi.Name("read_item"), fastapi.ResponseModelExcludeUnset(true))
	//docs:end unset-route
	return app
}

// item5Docs are the dicts of tutorials 005 and 006.
var item5Docs = map[string]string{
	"foo": `{"name": "Foo", "price": 50.2}`,
	"bar": `{"name": "Bar", "description": "The Bar fighters", "price": 62, "tax": 20.2}`,
	"baz": `{"name": "Baz", "description": "There goes my baz", "price": 50.2, "tax": 10.5}`,
}

// tutorial005: response_model_include and response_model_exclude as sets (in
// Go, both are a list of member names).
func tutorial005() *fastapi.App {
	// Item of tutorials 005 and 006 (no tags member). The type is declared here,
	// because its name is the schema name.
	type Item struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
		Price       float64 `json:"price"`
		Tax         float64 `json:"tax" default:"10.5"`
	}
	var mu sync.Mutex
	adapter, err := schema.NewTypeAdapter[Item]()
	if err != nil {
		panic(err)
	}
	items := map[string]Item{}
	for id, doc := range item5Docs {
		if items[id], err = adapter.ValidateJSON([]byte(doc)); err != nil {
			panic(err)
		}
	}
	get := func(ctx context.Context, in itemID) (Item, error) {
		mu.Lock()
		defer mu.Unlock()
		item, ok := items[in.ItemID]
		if !ok {
			return Item{}, fmt.Errorf("KeyError: %q", in.ItemID)
		}
		return item, nil
	}
	app := fastapi.New()
	//docs:start include-exclude
	fastapi.Get(app, "/items/{item_id}/name", get,
		fastapi.Name("read_item_name"), fastapi.ResponseModelInclude("name", "description"))
	fastapi.Get(app, "/items/{item_id}/public", get,
		fastapi.Name("read_item_public_data"), fastapi.ResponseModelExclude("tax"))
	//docs:end include-exclude
	return app
}

// tutorial006: the same with lists instead of sets.
func tutorial006() *fastapi.App { return tutorial005() }

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001_01": tutorial001, "002": tutorial002, "003": tutorial003,
	"003_01": tutorial003_01, "003_02": tutorial003_02, "003_03": tutorial003_03,
	"003_05": tutorial003_05, "004": tutorial004, "005": tutorial005, "006": tutorial006,
}

func main() {
	uvicorn.Main(tutorials["004"]())
}
