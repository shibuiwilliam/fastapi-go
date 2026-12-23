// Command path-params ports the FastAPI tutorial page "Path Parameters"
// (docs/en/docs/tutorial/path-params.md, docs_src/path_params/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real
// FastAPI (compat/cases/path-params/NNN, see main_test.go).
//
//	go run ./examples/path-params
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start types
type itemID struct {
	ItemID any `json:"item_id"`
}

type itemIntID struct {
	ItemID int `json:"item_id"`
}

type userID struct {
	UserID string `json:"user_id"`
}

//docs:end types

// tutorial001: read_item(item_id) without a type annotation. FastAPI treats the
// parameter as a string, and so does the OpenAPI schema.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID any `path:"item_id"`
	}) (any, error) {
		return itemID{in.ItemID}, nil
	}, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial001

// tutorial002: item_id: int.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int `path:"item_id"`
	}) (any, error) {
		return itemIntID{in.ItemID}, nil
	}, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial002

// tutorial003: the fixed path /users/me is declared before /users/{user_id}.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/users/me", func(ctx context.Context, _ struct{}) (any, error) {
		return userID{"the current user"}, nil
	}, fastapi.Name("read_user_me"))
	fastapi.Get(app, "/users/{user_id}", func(ctx context.Context, in struct {
		UserID string `path:"user_id"`
	}) (any, error) {
		return userID{in.UserID}, nil
	}, fastapi.Name("read_user"))
	return app
}

//docs:end tutorial003

// tutorial003b: two operations on the same path and method. The first one wins
// at request time; the OpenAPI document lists both (FastAPI emits the second
// operation under the same path item, overwriting the first, with a different
// operationId, so the document is compared too).
//
//docs:start tutorial003b
func tutorial003b() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/users", func(ctx context.Context, _ struct{}) (any, error) {
		return []string{"Rick", "Morty"}, nil
	}, fastapi.Name("read_users"))
	fastapi.Get(app, "/users", func(ctx context.Context, _ struct{}) (any, error) {
		return []string{"Bean", "Elfo"}, nil
	}, fastapi.Name("read_users2"))
	return app
}

//docs:end tutorial003b

// tutorial004: file_path: str with the path convertor.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/files/{file_path:path}", func(ctx context.Context, in struct {
		FilePath string `path:"file_path"`
	}) (any, error) {
		return struct {
			FilePath string `json:"file_path"`
		}{in.FilePath}, nil
	}, fastapi.Name("read_file"))
	return app
}

//docs:end tutorial004

// ModelName is the Python
//
//	class ModelName(StrEnum):
//	    alexnet = "alexnet"
//	    resnet = "resnet"
//	    lenet = "lenet"
//
//docs:start model-name
type ModelName string

// The members of ModelName.
const (
	Alexnet ModelName = "alexnet"
	Resnet  ModelName = "resnet"
	Lenet   ModelName = "lenet"
)

// EnumValues implements schema.Enum: the type becomes a schema in $defs and
// any other value is an "enum" validation error.
func (ModelName) EnumValues() []any { return []any{Alexnet, Resnet, Lenet} }

//docs:end model-name

// tutorial005: model_name: ModelName.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	type result struct {
		ModelName ModelName `json:"model_name"`
		Message   string    `json:"message"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/models/{model_name}", func(ctx context.Context, in struct {
		ModelName ModelName `path:"model_name"`
	}) (any, error) {
		switch in.ModelName {
		case Alexnet:
			return result{in.ModelName, "Deep Learning FTW!"}, nil
		case Lenet:
			return result{in.ModelName, "LeCNN all the images"}, nil
		}
		return result{in.ModelName, "Have some residuals"}, nil
	}, fastapi.Name("get_model"))
	return app
}

//docs:end tutorial005

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "003b": tutorial003b,
	"004": tutorial004, "005": tutorial005,
}

func main() {
	uvicorn.Main(tutorials["005"]())
}
