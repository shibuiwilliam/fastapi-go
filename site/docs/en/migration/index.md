# Coming from FastAPI

If you build APIs with FastAPI, you already know most of FastAPI Go. You declare the input and the output of each route, the framework validates the requests, and it builds an OpenAPI document and the interactive docs from your declarations. What changes is how you write it: Go has types, structs, and `error` values where Python has annotations, models, and exceptions.

This section is for you. It answers three questions: what stays the same, what you write differently, and what to watch out for when you move an app.

## The same API, written in Go { #the-same-api-in-go }

Here is a small FastAPI route:

```python
from fastapi import FastAPI

app = FastAPI()

@app.get("/items/{item_id}")
async def read_item(item_id: int, q: str | None = None):
    return {"item_id": item_id, "q": q}
```

This is the same API in FastAPI Go. The types are the response models, the handler reads its input from a struct, and the route is registered with a function:

{* examples/quickstart/main.go region[types,handlers,routes] *}

Both versions answer `GET /items/5?q=x` with the same JSON. `GET /items/foo` is a `422` with the same `detail` in both. Both serve `/openapi.json`, `/docs`, and `/redoc`.

## What stays the same { #what-stays-the-same }

FastAPI Go reproduces what a client can see. The reference is the behavior of the real FastAPI, and the tests compare the two (see [Compatibility](../compatibility/index.md)). These are matched exactly:

- The `422` response, with the `detail` list of `type`, `loc`, `msg`, `input`, and `ctx`, and the messages of Pydantic v2.
- The JSON bodies of the `404` and `405` responses, the `Allow` header, and the `307` redirect for a missing or extra trailing slash.
- The status code and the `WWW-Authenticate` header of each security scheme.
- The OpenAPI 3.1 document, including the order of its keys, the `operationId` of each route, and the sorted `components`.

The versions that FastAPI Go follows are:

| Project | Version |
|---|---|
| FastAPI | 0.168.4 |
| Starlette | 1.10 |
| uvicorn | 0.54 or later |
| Pydantic | 2.14 |

These are the answers that a client sees, so a client should keep working when you replace the Python service with the Go one. Check the places where the answers differ in [Intentional Differences](../compatibility/differences.md) first.

## What you write differently { #what-you-write-differently }

[Key Differences](concepts.md) explains each change with code. In short:

- **Types and tags, not annotations.** A struct describes the input. A tag on each field says where the value comes from (`query`, `path`, `body`, and so on) and which values are valid.
- **Registration functions, not decorators.** You write `fastapi.Get(app, "/", handler)`, because Go methods cannot have type parameters.
- **Dependencies by type, not by function.** A provider returns a value, and a field asks for that Go type.
- **Errors are values.** A handler returns an `error` where FastAPI raises an exception.
- **No `async def`.** Every handler is a plain function. The server runs each request in its own goroutine.
- **One binary.** The server is part of your program, so there is no `uvicorn main:app` and no virtual environment.

## What FastAPI Go does not do { #what-it-does-not-do }

Some things are left out on purpose:

- It does not run Python code, and it does not interoperate with Python. Your Python functions and Pydantic models have to be rewritten.
- It does not implement ASGI. In Go, an `http.Handler` plays that role, so an app is an `http.Handler`, and you can mount any other `http.Handler` in it.
- It does not support Pydantic v1.
- It does not support the deprecated parts of FastAPI and Starlette, such as `on_event`, `example=`, `regex=`, `ORJSONResponse`, and the `routes=` argument.

The [compatibility matrix](../compatibility/matrix.md) lists every page of the FastAPI documentation, and says whether FastAPI Go is compatible, has a Go alternative (for example `database/sql` instead of SQLModel), or does not support it.

## Where to go next { #where-to-go-next }

Read the pages in this order:

1. [Key Differences](concepts.md) shows how the ideas of FastAPI map to FastAPI Go.
2. [Python to Go Cheat Sheet](../learn/python-to-go.md) lists the names, one line each.
3. [Porting an App](porting-an-app.md) moves a small app, step by step.
4. [Common Pitfalls](pitfalls.md) lists the mistakes that a FastAPI developer makes first.

If Go is new to you, read [Go Types for FastAPI Developers](../learn/go-types.md) and [Concurrency and Goroutines](../learn/concurrency.md) first. The [Tutorial](../tutorial/index.md) follows the order of the FastAPI tutorial, so each page has a counterpart that you know.
