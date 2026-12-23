# First Steps

The simplest FastAPI Go app is one file with one route. This page builds it, runs it, and explains it line by line.

## The simplest app { #the-simplest-app }

Save this code as `main.go`. The dots show code that this page leaves out between the parts:

{* examples/first-steps/main.go region[imports,app,main] title["main.go"] *}

## Run it { #run-it }

Run the program. In the repository, run `go run ./examples/first-steps`. In your own module, run `go run .`:

```sh
go run .
```

The server prints a line like this when it is ready:

```text
INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)
```

That line tells you the address of your app on your machine. To stop the server, press `CTRL+C`.

## Check it { #check-it }

Open `http://127.0.0.1:8000/` in your browser, or send the request with `curl http://127.0.0.1:8000/`. The app answers with a JSON body:

{* compat/testdata/golden/first-steps/001/responses.json case[root] *}

The `Content-Type` is `application/json`, and the body is the map that the handler returns.

### Requests that match no route { #requests-that-match-no-route }

A path that no route handles gets a `404` with a JSON body. A path that exists, but not for the method you used, gets a `405`, and the `Allow` header lists the methods that the path accepts:

{* compat/testdata/golden/first-steps/001/responses.json case[not-found] show[response] *}

{* compat/testdata/golden/first-steps/001/responses.json case[method-not-allowed] headers[content-type,allow] *}

### Interactive API docs { #interactive-api-docs }

Open `http://127.0.0.1:8000/docs`. You see the Swagger UI, which lists your routes and lets you call them from the browser. FastAPI Go builds this page from your code, so you write no extra documentation.

### Alternative API docs { #alternative-api-docs }

Open `http://127.0.0.1:8000/redoc`. You see ReDoc, a second view of the same API.

To change the title of the docs, or to turn the pages off, see [Metadata and Docs URLs](metadata.md).

## OpenAPI { #openapi }

FastAPI Go generates a "schema" of your whole API with the OpenAPI standard. A schema is a description of something: here, of your routes, the parameters they take, and the data they return. The OpenAPI schema is the document that the two docs pages above read.

The schema describes the data in your API with JSON Schema, which is part of OpenAPI 3.1.

### Check the `openapi.json` { #check-the-openapi-json }

Open `http://127.0.0.1:8000/openapi.json`. You get the schema as JSON. For this app, it is:

{* compat/testdata/golden/first-steps/001/openapi.json path[$] *}

The response schema of `GET /` is `{}`, because the handler returns `any`. The next steps explain why.

### What OpenAPI is for { #what-openapi-is-for }

The OpenAPI schema drives the two docs pages. Because it is a standard, many tools can use it too. For example, you can generate client code for your API in many languages. See [Generating SDKs](../advanced/generate-clients.md).

## The code, step by step { #the-code-step-by-step }

### Step 1: import `fastapi` { #step-1-import-fastapi }

{* examples/first-steps/main.go region[imports] hl[6] title["main.go"] *}

The root package of the module is named `fastapi`. The import line gives it that name explicitly, because the last element of the import path is `fastapi-go`. The `uvicorn` package comes from the same module. It holds the server.

### Step 2: create the app { #step-2-create-the-app }

{* examples/first-steps/main.go region[app] hl[6] title["main.go"] *}

`fastapi.New()` returns a `*fastapi.App`. It is the main point of interaction for your API: you register routes on it, and the server runs it. An app is also a standard `http.Handler`, so you can use it with other Go HTTP code.

`New` takes options, such as the title and the version of the API. See [Metadata and Docs URLs](metadata.md).

### Step 3: write the handler { #step-3-write-the-handler }

{* examples/first-steps/main.go region[app] hl[1:3] title["main.go"] *}

A **handler** is the function that answers a request. It has one shape: `func(ctx context.Context, in In) (Out, error)`.

- `ctx` is the `context.Context` of the request. It is cancelled when the client goes away.
- `in` is the **input struct**. Its fields describe the path, query, header, and body values that the handler needs. This handler needs none, so the input is an empty `struct{}`.
- The result is the output and an `error`. This handler returns a map and `nil`.

You do not mark a handler as asynchronous. The server runs every request in its own goroutine, so a handler can wait for a database or a network call and other requests keep going. See [Concurrency and Goroutines](../learn/concurrency.md).

### Step 4: register the route { #step-4-register-the-route }

{* examples/first-steps/main.go region[app] hl[7] title["main.go"] *}

`fastapi.Get(app, "/", root)` registers the handler as a route. A route is a path and an HTTP method:

- **Path**: `/`. It is the part of the URL after the host.
- **Method**: `GET`, the one in the name of the function. The same family has `fastapi.Post`, `fastapi.Put`, `fastapi.Patch`, `fastapi.Delete`, `fastapi.Head`, `fastapi.Options`, and `fastapi.Trace`.

Go has no generic methods, so a registration function is a function of the package, and the app is its first argument. The input and output types are inferred from the handler.

The route gets a name from the function name. `root` becomes the summary `Root` and the operation ID `root__get` in the OpenAPI schema, as you saw above.

### Step 5: return the content { #step-5-return-the-content }

{* examples/first-steps/main.go region[app] hl[2] title["main.go"] *}

You can return a map, a struct, or a slice. FastAPI Go converts the value to JSON.

Here the output type is `any`, so the route has no response model, and the response schema is `{}`. When the output type is a struct, it becomes the response model: it decides the JSON and the schema. See [Response Model - Return Type](response-model.md).

### Step 6: serve the app { #step-6-serve-the-app }

{* examples/first-steps/main.go region[main] title["main.go"] *}

`uvicorn.Main` runs the app as a server. It reads uvicorn's command-line flags (`--host`, `--port`, and the others) and the `UVICORN_*` environment variables, and it exits the process when the server stops. `newApp` builds the app, so a test can build the same app without starting a server.

## Recap { #recap }

- Import `fastapi` and create an app with `fastapi.New()`.
- Write a handler: `func(ctx context.Context, in In) (Out, error)`.
- Register it with a registration function such as `fastapi.Get(app, path, handler)`.
- Serve the app with `uvicorn.Main(app)`, and run it with `go run`.
- Open `/docs` and `/redoc` for the interactive documentation, and `/openapi.json` for the schema.

Next: [Path Parameters](path-params.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Registration function, not a decorator.** FastAPI marks a function with `@app.get("/")`. FastAPI Go calls `fastapi.Get(app, "/", root)`.
* **One handler shape.** A handler is `func(ctx context.Context, in In) (Out, error)`. It returns an `error` where a FastAPI function would raise an exception.
* **No `async def`.** FastAPI's `tutorial003` shows the same route as a plain `def`. In Go there is no such choice, and the app is the same.
* **Return type.** In FastAPI, a return annotation sets the response model. In FastAPI Go, the output type `Out` does. The example uses `any`, which matches the unannotated function of the FastAPI page.
* **Docs pages.** `/docs`, `/redoc`, and `/openapi.json` are served on the same URLs.
* **Running.** `uvicorn main:app` or `fastapi dev` becomes `go run`, with `uvicorn.Main(app)` in `main`.

See also: [Compatibility differences](../compatibility/differences.md), [Quick Start](../quickstart.md).
