# Quick Start

In this guide you create a module, write an API with two routes, run it, and test it. You need Go 1.25 or later. See [Installation](install.md).

## Create the module { #create-the-module }

/// note | Before the first release
The `go get` command works after the repository is public and tagged. If `go run .` later reports a missing `go.sum` entry, run `go mod tidy`.
///

```sh
mkdir hello
cd hello
go mod init example.com/hello
go get github.com/shibuiwilliam/fastapi-go
```

## Write the API { #write-the-api }

Save the following file as `main.go`:

{* examples/quickstart/main.go *}

The file has three parts:

- `Greeting` and `Item` are the **response models**. Their fields and JSON names decide the response and the OpenAPI schema.
- `readItem` is a **handler**: a function from its input struct to an output and an error. Its input struct says that `item_id` is in the path and must be an integer, and that `q` is an optional query parameter. A pointer (`*string`) is optional, and it is `null` when the client sends nothing.
- `newApp` registers the handlers with `fastapi.Get`, and `main` serves the app with `uvicorn.Main`.

## Run it { #run-it }

```sh
go run .
```

The server listens on `127.0.0.1:8000` by default. To use another port, run `go run . --port 8001`. To see all the flags, run `go run . --help`.

From another terminal, send requests:

```sh
curl http://127.0.0.1:8000/
curl 'http://127.0.0.1:8000/items/5?q=somequery'
curl http://127.0.0.1:8000/items/5
curl http://127.0.0.1:8000/items/foo
```

The first three requests return these bodies:

```text
GET /                       {"Hello":"World"}
GET /items/5?q=somequery    {"item_id":5,"q":"somequery"}
GET /items/5                {"item_id":5,"q":null}
```

The request for `/items/foo` returns status `422` with this body:

```json
{"detail":[{"type":"int_parsing","loc":["path","item_id"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"foo"}]}
```

## Open the interactive docs { #open-the-interactive-docs }

- `http://127.0.0.1:8000/docs` shows Swagger UI.
- `http://127.0.0.1:8000/redoc` shows ReDoc.
- `http://127.0.0.1:8000/openapi.json` is the OpenAPI document. The `operationId` of `GET /` is `read_root__get`, which is derived from the handler name.

## Test the API { #test-the-api }

Save the following file as `main_test.go` in the same directory:

{* examples/quickstart/main_test.go *}

Run the tests:

```sh
go test ./...
```

The test client calls the app inside the test process, without a network.

## Next steps { #next-steps }

- [Learn](learn/index.md) explains the Go types, the struct tags, and the concurrency that the API uses.
- [First steps](tutorial/first-steps.md) starts the FastAPI tutorial pages.

## Differences from FastAPI { #differences-from-fastapi }

- **Routes are registered with functions.** `fastapi.Get(app, "/", readRoot)` takes the place of a decorator.
- **Handlers have one signature.** A handler is `func(ctx context.Context, in In) (Out, error)`. Its input is a struct, not a list of function parameters.
- **The server is a function call.** `uvicorn.Main(app)` takes the place of `uvicorn main:app`. It accepts uvicorn's command-line options and `UVICORN_*` variables, including `--reload` (Unix only; it rebuilds with `go build` and restarts the program, see [Dev and Run](cli/dev-and-run.md)).
- **The Go tools run the app and the tests.** `go run` and `go test` take the place of the `uvicorn` command and `pytest`.

See also: [Compatibility differences](compatibility/differences.md).
