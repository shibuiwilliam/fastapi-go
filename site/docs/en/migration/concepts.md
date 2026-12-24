# Key Differences

FastAPI reads Python annotations and function signatures. FastAPI Go reads Go types and struct tags. The jobs are the same: find where each value comes from, validate it, call your code, and describe the result in OpenAPI. This page shows how each idea of FastAPI is written in FastAPI Go.

The [Python to Go Cheat Sheet](../learn/python-to-go.md) lists the names in a table. This page explains the thinking behind them.

## Types and tags describe the input { #types-and-tags }

In FastAPI, the signature of the function is the declaration. A parameter that is in the path template is a path parameter, a Pydantic model is the body, and `Query()` or `Header()` changes the source:

```python
class Item(BaseModel):
    name: str
    description: str | None = None
    price: float
    tax: float | None = None

@app.put("/items/{item_id}")
async def update_item(item_id: int, item: Item, q: str | None = None):
    ...
```

Go has no annotations on parameters, so the declaration is a struct. A tag on each field names the source. `Item` is the body model, a plain struct with `json` tags. The input struct of the handler says where each value comes from:

{* examples/body/main.go region[item,tutorial004] *}

- `ItemID` has the tag `path:"item_id"`, so it is read from the path, and it must be an integer.
- `Item` has the tag `body:""`, so the request body is validated as an `Item`.
- `Q` is a query parameter. A pointer means that the client may leave it out.

The source tags are these:

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `Path()` | `path:"name"` | Always required. |
| `Query()` | `query:"name"` | A scalar, a slice for repeated keys, or a struct. |
| `Header()` | `header:"name"` | A name that you leave out becomes kebab-case, so `XToken` is `x-token`. |
| `Cookie()` | `cookie:"name"` | |
| `Body()` | `body:"name,embed"` | |
| `Form()` | `form:"name"` | |
| `File()` and `UploadFile` | `file:"name"` | A `*fastapi.UploadFile`. |
| `Depends()` | `depends:""` | A dependency, found by its type. |
| `Security()` | `security:"scopes"` | A security scheme. |

The tags for the rules come in a second group: `ge`, `gt`, `le`, `lt`, `multiple_of`, `min_length`, `max_length`, `pattern`, `enum`, `default`, `required`, and the metadata tags such as `description`. The [struct tags reference](../reference/struct-tags.md) lists them all.

Three habits change:

- **The pointer is the optional value.** `str | None` becomes `*string`. [Go Types for FastAPI Developers](../learn/go-types.md) explains pointers and `fastapi.Opt[T]`, which also tells "left out" from `null`.
- **No Pydantic models.** A model is a struct with `json` tags. Rules that you wrote as validators become a `Validate() error` method on the struct, or an `UnmarshalText` method on a type that parses itself.
- **A mistake in a tag stops the app.** A misspelled tag, or a constraint that does not fit the type, is reported when the app builds. See [Common Pitfalls](pitfalls.md#tag-mistakes).

## Registration functions replace decorators { #registration-functions }

FastAPI registers a route with a decorator, `@app.get("/items/{item_id}")`. In Go, a registration function takes the app, the path, the handler, and options:

```python
@app.get("/items/", status_code=201, tags=["items"])
async def create_item(item: Item): ...
```

In FastAPI Go, the same route is `fastapi.Get(app, "/items/", createItem, fastapi.Status(201), fastapi.Tags("items"))`. The registration is a function, and not a method, because Go methods cannot have type parameters. The handler has one shape: `func(ctx context.Context, in In) (Out, error)`. The framework reads the types `In` and `Out`.

The arguments of the FastAPI decorator become options:

| FastAPI argument | FastAPI Go option |
|---|---|
| `status_code=` | `fastapi.Status` |
| `tags=` | `fastapi.Tags` |
| `summary=`, and the docstring | `fastapi.Summary`, `fastapi.Description` |
| `response_model=` | The type `Out`, or `fastapi.ResponseModel[M]()` |
| `response_class=` | `fastapi.ResponseClass[R]()` |
| `responses=` | `fastapi.Responses` |
| `dependencies=[Depends(f)]` | `fastapi.Dependencies(fastapi.Dep[T]())` |
| `operation_id=` | `fastapi.OperationID` |

The name of the Python function gives the `operationId` and the summary. The `operationId` is the name, the path, and the method together, and the summary is the name as a title. FastAPI Go takes them from the name of the Go function in the same way, so `readItem` on `GET /items/{item_id}` gives the `operationId` `read_item_items__item_id__get` and the summary `Read Item`. An anonymous function has no name, so you give it one with `fastapi.Name("read_item")`.

## The return type is the response model { #response-model }

FastAPI uses the return annotation, or `response_model=`, to filter and validate what the function returns. In FastAPI Go, the type `Out` is the response model:

{* examples/response-model/main.go region[item,tutorial001] *}

The first handler receives an `Item` and returns an `Item`. The second returns a slice of `Item`. Both have a schema in OpenAPI, and the result is validated against it.

A handler that returns `any` has no response model, as a FastAPI function without a return annotation has none. The OpenAPI schema is empty, and the value is converted to JSON as it is. [Response Model](../tutorial/response-model.md) shows how to return a different type from the one you declare.

## Dependencies are found by type { #dependencies }

FastAPI identifies a dependency by the function that you pass to `Depends`. Go cannot use a function as a key in a readable way, so FastAPI Go identifies a dependency by the **type** that its provider returns:

```python
async def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100):
    return {"q": q, "skip": skip, "limit": limit}

@app.get("/items/")
async def read_items(commons: Annotated[dict, Depends(common_parameters)]):
    return commons
```

In Go, the provider is registered with `fastapi.Provide`, and a field with the tag `depends:""` asks for its type:

{* examples/dependencies-index/main.go region[commons-type,provider,alias,app] *}

The provider has the same shape as a handler, with an input struct that can read the query, the headers, and the body. `CommonParameters` is a named type, because the type is the key. Two dependencies with the same underlying type and a different meaning need two named types.

Other things follow from the key:

- The type must match exactly. `T` and `*T` are not the same dependency, and neither are an interface and its implementation.
- A struct that has tagged fields, or a `Resolve` method, is a dependency without registration. It replaces a class dependency: [Classes as Dependencies](../tutorial/dependencies/classes-as-dependencies.md) shows it.
- `dependencies=[Depends(check)]`, which runs a function only for its effect, becomes `fastapi.Dependencies(fastapi.Dep[Check]())` with a struct dependency. The routers page of [Porting an App](porting-an-app.md#port-the-shared-dependencies) shows an example.
- `app.dependency_overrides[f] = g` becomes `fastapi.Override(app, g)`, where `g` returns the same type as `f`.

Dependencies run in the order of the fields, as in FastAPI. They run one after another unless you ask for [concurrent providers](../learn/concurrency.md#dependencies-in-order).

## A cleanup replaces `yield` { #cleanup }

A FastAPI dependency with `yield` runs code after the response. In Go, the provider returns a cleanup function with the value:

```python
async def get_db():
    db = DBSession()
    try:
        yield db
    finally:
        db.close()
```

{* examples/dependencies-with-yield/main.go region[get-db] *}

Register such a provider with `fastapi.ProvideWithCleanup`. The cleanup runs when the scope of the dependency ends, in the reverse order of creation, and it always runs, as the `finally` block does. It receives the error of the request, or `nil`. [Dependencies with yield](../tutorial/dependencies/dependencies-with-yield.md) explains the scopes and the order.

## Errors are values { #errors }

FastAPI raises an exception, and a handler that you registered with `@app.exception_handler` turns it into a response. FastAPI Go has the same two parts, with `error` values:

```python
@app.get("/items/{item_id}")
async def read_item(item_id: str):
    if item_id not in items:
        raise HTTPException(status_code=404, detail="Item not found")
    return {"item": items[item_id]}
```

{* examples/handling-errors/main.go region[read-item] hl[6] *}

You **return** the error, and the handler stops there. `fastapi.NewHTTPException` only builds the error, so a call that you do not return has no effect.

`fastapi.ExceptionHandler` registers a handler for an error type, and the type of its `err` parameter selects the errors. A panic during a request is recovered, and the client gets a `500`. Use a panic only for a mistake in the program, as `regexp.MustCompile` does. [Handling Errors](../tutorial/handling-errors.md) has the full page.

## No `async`, and a context instead { #async }

FastAPI has `async def` handlers that run on the event loop, and `def` handlers that run in a threadpool. Go has neither distinction. A handler is a plain function, and the server runs each request in its own goroutine, so a handler that waits does not block the others. You do not need `run_in_threadpool`.

Three things take the place of what you used:

- **`ContextVar` becomes `context.Context`.** The context is the first argument of every handler and provider. Pass it to the calls that wait, such as a database query. It is cancelled when the client goes away.
- **Work after the response** uses `fastapi.BackgroundTasks`, with the same idea as in FastAPI.
- **Shared state needs a lock.** In an `async def` handler, the code between two `await` points never runs at the same time as the code of another handler. In Go, many handlers run at the same time. A map that two requests change needs a `sync.Mutex`.

[Concurrency and Goroutines](../learn/concurrency.md) covers all three, and the opt-in concurrent providers.

## The app is checked when it builds { #build }

A mistake in a FastAPI app usually shows when the module is imported, or on the first request that touches it. FastAPI Go compiles the app once, in `App.Build()`. It runs on its own before the first request, in `uvicorn.Main`, in the test client, and in `fastapi-go openapi`. `Build` compiles the routes, the dependency graph, the codecs, and the OpenAPI document.

Problems in the definitions are reported together, before a request is served: a type with no provider, a cycle between providers, a scope that a dependency cannot use, a `path` field that is not in the path, or an unknown tag. The program stops with all of them in one message.

The command `fastapi-go vet` finds the mistakes in tags and paths from the source, without starting the program. See [Checking Your Code with vet](../cli/vet.md).

## Lifespan { #lifespan }

FastAPI replaces `on_event("startup")` with a `lifespan` context manager. The deprecated `on_event` is not part of FastAPI Go. A lifespan is a function that starts what the app needs, and returns a function that stops it:

```python
@asynccontextmanager
async def lifespan(app: FastAPI):
    ml_models["answer"] = fake_model
    yield
    ml_models.clear()

app = FastAPI(lifespan=lifespan)
```

{* examples/events/main.go region[lifespan,app] *}

`fastapi.Lifespan` takes the function. The function returns the state of the app (it can be `nil`), a function that runs at shutdown, and an error. [Lifespan](../advanced/lifespan.md) describes when each part runs.

## Tests run in the same process { #testing }

`TestClient(app)` becomes `fastapitest.New(t, app)`. The client calls the app inside the test process, without a network. It runs the startup and the shutdown of the lifespan by default. Overrides take the place of `dependency_overrides`:

{* examples/testing-dependencies/main_test.go region[new-test-app,test-items] *}

The test is plain `go test`, so you need no pytest and no `httpx`. [Testing](../tutorial/testing.md) and [Testing Dependencies with Overrides](../advanced/testing-dependencies.md) have the details.

## The server is part of your program { #server }

You run a FastAPI app with `uvicorn main:app`, or with `fastapi dev`. In FastAPI Go, the server is a package of your program. Your `main` function passes the app to `uvicorn.Main`, and you build and run a single binary:

{* examples/quickstart/main.go region[main] *}

`uvicorn.Main` accepts the command-line options of uvicorn, such as `--port` and `--workers`, and the `UVICORN_*` environment variables. The `fastapi-go` command takes the place of `fastapi dev` and `fastapi run`. See [Run a Server Manually](../deployment/manually.md) and [Dev and Run](../cli/dev-and-run.md).

## Differences from FastAPI { #differences-from-fastapi }

The whole page is about differences in how you write code. In short:

* **Declaration.** Struct tags replace annotations, defaults such as `Query()`, and Pydantic models.
* **Registration.** Functions such as `fastapi.Get` replace decorators.
* **Dependencies.** The Go type of a field finds the provider, and a cleanup function replaces `yield`.
* **Errors.** A handler returns an `error`, and `fastapi.ExceptionHandler` turns it into a response.
* **Concurrency.** A handler is a plain function in its own goroutine, with a `context.Context` as the first argument.
* **Startup.** `App.Build()` checks all the definitions before the first request.

The differences that change an answer, such as the integer size, are in [Intentional Differences](../compatibility/differences.md).

## Where each idea goes next { #next }

| You want to know about | Read |
|---|---|
| A step-by-step port of a small app | [Porting an App](porting-an-app.md) |
| The mistakes to avoid | [Common Pitfalls](pitfalls.md) |
| Every name, one line each | [Python to Go Cheat Sheet](../learn/python-to-go.md) |
| What behaves differently, by area | [Intentional Differences](../compatibility/differences.md) |
