// Command response-status-code ports the FastAPI tutorial page "Response Status
// Code" (docs/en/docs/tutorial/response-status-code.md,
// docs_src/response_status_code/tutorial00x.py). The golden files compare each
// app with the real FastAPI (compat/cases/response-status-code/NNN, see
// main_test.go).
//
//	go run ./examples/response-status-code
package main

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start app
type created struct {
	Name string `json:"name"`
}

func newApp(status int) *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Name string `query:"name"`
	}) (any, error) {
		return created{in.Name}, nil
	}, fastapi.Name("create_item"), fastapi.Status(status))
	return app
}

//docs:end app

// tutorial001: status_code=201.
//
//docs:start tutorial001
func tutorial001() *fastapi.App { return newApp(201) }

//docs:end tutorial001

// tutorial002: status_code=status.HTTP_201_CREATED.
//
//docs:start tutorial002
func tutorial002() *fastapi.App { return newApp(http.StatusCreated) }

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial002())
}
