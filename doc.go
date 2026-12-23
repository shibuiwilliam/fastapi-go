// Package fastapi is a Go reimplementation of FastAPI (version 0.168.4
// behaviour), together with the parts of Starlette, Pydantic and uvicorn it is
// built on.
//
// It provides App and APIRouter, typed parameter binding, dependency injection,
// OpenAPI 3.1 generation, and Starlette-equivalent Request / Response /
// WebSocket types. An *App implements net/http.Handler.
//
// A handler is a function func(ctx context.Context, in In) (Out, error). The
// input struct In declares the path, query, header, cookie and body parameters
// with struct tags, and Out is the response model:
//
//	type GetItem struct {
//		ID int `path:"id"`
//	}
//
//	app := fastapi.New(fastapi.Title("Items"))
//	fastapi.Get(app, "/items/{id}", func(ctx context.Context, in GetItem) (Item, error) {
//		return Item{ID: in.ID}, nil
//	})
//	http.ListenAndServe(":8000", app)
//
// # Packages
//
// This package is the only one to import for the API: it re-exports, under the
// same names, the types and functions that are implemented in the packages
// below it (type aliases, function wrappers, constants and variables, generated
// by tools/facadegen from tools/facadegen/api.txt). The related packages are
// imported separately: schema (validation and JSON Schema), openapi (the
// OpenAPI model), security, middleware, staticfiles, templating, fastapitest
// (the test client) and uvicorn (the server).
//
// # Where the documentation of methods lives
//
// Because the names here are aliases (type App = core.App), the fields and
// methods of a type are documented with its definition, in the implementation
// package github.com/shibuiwilliam/fastapi-go/core (for example core.App,
// core.Request and core.WebSocket). Read them there, for instance with
//
//	go doc github.com/shibuiwilliam/fastapi-go/core.App.Build
//
// but do not import core or the packages below it: they are implementation
// packages without a compatibility guarantee. Use the names of this package,
// which are the same types.
//
// # Names
//
// FastAPI names are kept where Go allows: APIRouter, HTTPException,
// BackgroundTasks, UploadFile and JSONResponse. Each identifier documents the
// FastAPI or Starlette name it corresponds to.
package fastapi

//go:generate go run ./tools/facadegen
