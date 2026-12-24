# Python to Go Cheat Sheet

Use this table to find the Go counterpart of a FastAPI, Starlette, Pydantic, or uvicorn name. The table is a guide, not a port. The other pages of this section explain the details. The [CLI](../cli/index.md) pages cover the `fastapi-go` commands.

| FastAPI / Python | FastAPI Go |
|---|---|
| `async def` and `def` path operation functions | A plain function. Each request runs in its own goroutine. |
| `run_in_threadpool` | Not needed. Handlers run in goroutines. |
| Type hints and `Annotated[...]` | Struct tags and generics: the `In` and `Out` types of a handler. |
| `BaseModel` and `Field()` | A struct with tags. The `schema` package reads the tags. |
| `model_validator(mode="after")` and `AfterValidator` | A `Validate() error` method. |
| `BeforeValidator` | A type that implements `encoding.TextUnmarshaler`. |
| `Depends(func)` and class dependencies | `fastapi.Provide`, and a struct with `depends:""` fields. |
| `yield` dependency | A provider registered with `fastapi.ProvideWithCleanup`, which returns a cleanup function. |
| `app.dependency_overrides[f] = g` | `fastapi.Override`. |
| `raise HTTPException(...)` | Return `fastapi.NewHTTPException(...)` as the error. |
| `@app.exception_handler(E)` | `fastapi.ExceptionHandler`. |
| Generator that `yield`s JSON Lines or SSE | `iter.Seq[T]` or `iter.Seq2[T, error]`. |
| `BackgroundTasks` | `fastapi.BackgroundTasks`, with `AddTask(func(ctx context.Context) error)`. |
| `ContextVar` | `context.Context`, passed as the first argument. |
| `UploadFile` | `*fastapi.UploadFile`. It is kept in memory up to 1 MiB, then written to a temporary file. |
| `jsonable_encoder` | `fastapi.JSONableEncoder`. |
| `lifespan` context manager | `fastapi.Lifespan`. |
| `TestClient` | `fastapitest.New(t, app)`. |
| `uvicorn main:app --port 80` | `uvicorn.Main(app)`, then `go run . --port 8001`. |
| `fastapi dev` and `uvicorn --reload` | `fastapi-go dev`, which rebuilds and restarts the program when a Go file changes. Or `--reload` on a program that calls `uvicorn.Main`. |
| `fastapi run` | `fastapi-go run`. |
| `fastapi new` | `fastapi-go new`. |
| Strawberry GraphQL, mounted as a router | `graphql.NewRouter`. See [GraphQL](../graphql/index.md). |
| OpenTelemetry instrumentation for FastAPI | The `telemetry` package and the `fastapi.Telemetry` option. See [OpenTelemetry](../advanced/opentelemetry.md). |
| `WSGIMiddleware` | Mount any `http.Handler` with `app.Mount`. |

## Differences from FastAPI { #differences-from-fastapi }

- **A table is a starting point.** Names and rules differ in places. For example, a Go `int` is 64 bits. Read the pages of this section before you port an app.
- **Registration with functions.** Go has no decorators. The registration functions take the app as an argument.
- **Errors are values.** Return an `error` where FastAPI raises an exception.

See also: [Compatibility differences](../compatibility/differences.md).
