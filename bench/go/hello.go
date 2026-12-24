package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Hello is the response model of GET / (Python: class Hello(BaseModel)).
type Hello struct {
	Message string `json:"message"`
}

// registerHello is scenario 1: GET / returns {"message":"hello"}.
func registerHello(app *fastapi.App) {
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (Hello, error) {
		return Hello{Message: "hello"}, nil
	}, fastapi.Name("hello"))
}
