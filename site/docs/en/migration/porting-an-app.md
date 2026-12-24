# Porting an App

This page moves a small FastAPI app to FastAPI Go, one step at a time. The app has the layout of the FastAPI tutorial [Bigger Applications](../tutorial/bigger-applications.md): shared dependencies, two routers, an admin router from another package, and a `main` file. After each step you can compile the Go code and compare it with the Python app that still runs.

The Go version of the app is the example `examples/bigger-applications` of the repository. It has tests, and they pass. Read the [Key Differences](concepts.md) first if you have not.

## The app to port { #the-app }

The Python app has five files:

```text
app/
├── main.py
├── dependencies.py
├── routers/
│   ├── items.py
│   └── users.py
└── internal/
    └── admin.py
```

In Go, a directory is a package, so each Python module becomes a package, except `main.py`, which is the `main` package:

| Python | Go | What it holds |
|---|---|---|
| `main.py` | `main.go` | The app, and the includes of the routers. |
| `dependencies.py` | `dependencies/` | The checks that the routers share. |
| `routers/items.py` | `routers/items/` | The router of `/items`. |
| `routers/users.py` | `routers/users/` | The router of `/users`. |
| `internal/admin.py` | `internal/admin/` | The router that another team shares. |

The directory `internal` has a meaning in Go: only the code in the tree of the parent directory of `internal` can import the packages inside it. In Python it is a name only.

## Plan the order { #plan }

Port from the leaves to the app. A file that nothing else imports can be checked on its own. For this app the order is:

1. The shared dependencies.
2. The routers, one at a time.
3. The `main` file, which includes them.
4. The tests.

Keep the Python app running while you port. You compare the two at the end of each step, with the same requests. Port the behavior that a client sees, and leave the internals alone. The first version of the Go code can be a line-by-line translation.

## Create the module { #create-the-module }

Create a module, and add FastAPI Go. Or let `fastapi-go new` do it, and replace its files. See [Installation](../install.md) and [Creating a Project](../cli/new.md):

```sh
mkdir app
cd app
go mod init example.com/app
go get github.com/shibuiwilliam/fastapi-go
```

The import path of the packages that you write starts with the module path, for example `example.com/app/dependencies`. There are no relative imports.

## Port the shared dependencies { #port-the-shared-dependencies }

The file `dependencies.py` has two functions. The app and the routers use them only for their effect: they raise an error when a token is wrong. The first reads a header:

```python
async def get_token_header(x_token: Annotated[str, Header()]):
    if x_token != "fake-super-secret-token":
        raise HTTPException(status_code=400, detail="X-Token header invalid")
```

A function is not a good key in Go, so a check that runs for its effect becomes a struct dependency: a struct with the tagged fields that the function had as parameters, and a `Resolve` method with its body. Return the error where Python raises it:

{* examples/bigger-applications/dependencies/dependencies.go region[token-header] title["dependencies/dependencies.go"] *}

- The parameter `x_token: Header()` is the field `XToken` with the tag `header:"x-token"`. The field has no pointer and no default, so a missing header is a `422`, as in FastAPI.
- `raise HTTPException(...)` is `return fastapi.NewHTTPException(...)`.

The second check reads the query parameter `token`, and it is ported in the same way:

{* examples/bigger-applications/dependencies/dependencies.go region[query-token] title["dependencies/dependencies.go"] *}

Build the package with `go build ./...`. Nothing uses the structs yet, but the compiler has checked them.

## Port a router { #port-a-router }

The router of the items has options that every route shares, and routes of its own:

```python
router = APIRouter(
    prefix="/items",
    tags=["items"],
    dependencies=[Depends(get_token_header)],
    responses={404: {"description": "Not found"}},
)

@router.get("/{item_id}")
async def read_item(item_id: str):
    if item_id not in fake_items_db:
        raise HTTPException(status_code=404, detail="Item not found")
    return {"name": fake_items_db[item_id]["name"], "item_id": item_id}
```

The constructor arguments become options of `fastapi.NewRouter`. A dependency in the list is named by its type, with `fastapi.Dep[T]()`:

{* examples/bigger-applications/routers/items/items.go region[router-options] title["routers/items/items.go"] *}

The module-level `router` becomes a function that builds and returns the router. Each call gives a new router, so two apps, such as two tests, never share one. The decorators become registration functions, which take the router in place of the app:

{* examples/bigger-applications/routers/items/items.go region[put-route] title["routers/items/items.go"] *}

The function `read_item` becomes a handler. The path parameter is a field of the input struct, and the error is returned:

{* examples/bigger-applications/routers/items/items.go region[read-item] title["routers/items/items.go"] *}

Two details are worth noticing:

- The handler returns `any`, as the Python function has no return annotation. The result is a struct with the fields in the order that the Python dict has, so the JSON has the same key order.
- The fake database in the Python file is a dict, and its order is the order of insertion. A Go `map` has no order, so the example keeps the order with an ordered object. See [Common Pitfalls](pitfalls.md#map-has-no-order).

Port the router of the users in the same way. When a router has no shared options, a plain `fastapi.NewRouter()` is enough, and each route has its own tag. Then compile again. The tutorial page [Bigger Applications](../tutorial/bigger-applications.md#create-a-router) walks through this router.

## Put the app together { #put-the-app-together }

In `main.py`, the app has a dependency of its own, includes the routers, and gives the admin router its settings at the include:

```python
app = FastAPI(dependencies=[Depends(get_query_token)])

app.include_router(users.router)
app.include_router(items.router)
app.include_router(
    admin.router,
    prefix="/admin",
    tags=["admin"],
    dependencies=[Depends(get_token_header)],
    responses={418: {"description": "I'm a teapot"}},
)
```

The Go code is the same, with the options as functions:

{* examples/bigger-applications/main.go region[app-dependencies,include-routers,include-admin] title["main.go"] *}

The function `users.Router()` uses the name of the package, so the two packages `users` and `items` can both export a function `Router`. The admin router has no prefix, tags, or dependencies of its own. The options of the include add them for this app only.

The route `GET /` of the app is registered after the includes, and `main` passes the app to the server:

{* examples/bigger-applications/main.go region[root] title["main.go"] *}

`uvicorn.Main(newApp())` starts the server. Build the program, so that the definitions are checked: the app reports a type without a provider, or a wrong tag, at the start, all in one message.

## Compare the answers { #compare-the-answers }

Run both apps, with the Python one on port `8000` and the Go one on port `8001`:

```sh
go run . --port 8001
```

Send the same requests to both. Compare the status, the body, and the headers that you care about. These are the requests of a good token, a wrong header, and a missing header, with the answers of FastAPI that the tests of the example check against:

{* compat/testdata/golden/bigger-applications/001/responses.json case[items-plumbus] *}

{* compat/testdata/golden/bigger-applications/001/responses.json case[items-bar-invalid-token-header] *}

{* compat/testdata/golden/bigger-applications/001/responses.json case[items-plumbus-missing-x-token] *}

The two checks run in the order app, then router, as in FastAPI. The `422` of a missing field has the same `type`, `loc`, and `msg`.

## Compare the OpenAPI documents { #compare-openapi }

The OpenAPI document is the other thing that clients see. Write both documents without a server, and compare them. The command `fastapi-go openapi` writes the document of the Go app. See [Exporting OpenAPI, Proto, and SDL](../cli/export.md):

```sh
fastapi-go openapi -o openapi-go.json
python -c "import json; from app.main import app; print(json.dumps(app.openapi()))" > openapi-py.json
diff <(jq . openapi-py.json) <(jq . openapi-go.json)
```

For the tested apps, the two documents are equal. For example, the tags of the route `PUT /items/{item_id}` are the tags of the router and of the route, in that order:

{* compat/testdata/golden/bigger-applications/001/openapi.json path[$.paths./items/{item_id}.put.tags] *}

When you port your own app, expect differences in the names of the schemas that come from Go type names, and in the places that [Intentional Differences](../compatibility/differences.md#openapi-and-docs) lists. A difference in `paths`, `parameters`, or `required` is a porting mistake. Look for a pointer that should not be one, or a missing tag.

## Port the tests { #port-the-tests }

A test with `TestClient` becomes a Go test with `fastapitest`. The client calls the app inside the test process, and it needs no server:

```python
def test_read_item_invalid_token_header():
    response = client.get(
        "/items/plumbus?token=jessica", headers={"X-Token": "invalid"}
    )
    assert response.status_code == 400
    assert response.json() == {"detail": "X-Token header invalid"}
```

{* examples/bigger-applications/main_test.go region[test-ported] title["main_test.go"] *}

Run it with the race detector. It finds the data races that your handlers may have, which Python did not have to think about:

```sh
go test -race ./...
```

To replace a dependency in a test, use `fastapi.Override`, which takes the place of `app.dependency_overrides`. See [Testing Dependencies with Overrides](../advanced/testing-dependencies.md).

## Port the rest { #port-the-rest }

The example has no middleware, lifespan, or database. Your app probably does. Each of these has its own page:

| In your app | Read |
|---|---|
| `@app.middleware("http")` and `add_middleware` | [Middleware](../tutorial/middleware.md), [CORS](../tutorial/cors.md) |
| `lifespan` and `on_event` | [Lifespan](../advanced/lifespan.md) |
| A database session with `yield` | [Dependencies with yield](../tutorial/dependencies/dependencies-with-yield.md), [SQL Databases](../tutorial/sql-databases.md) |
| `OAuth2PasswordBearer`, `HTTPBasic`, and JWT | [Security](../tutorial/security/index.md) |
| `BackgroundTasks` | [Background Tasks](../tutorial/background-tasks.md) |
| `StaticFiles`, `Jinja2Templates` | [Static Files](../tutorial/static-files.md), [Templates](../advanced/templates.md) |
| `WebSocket` | [WebSockets](../advanced/websockets.md) |
| Settings with `pydantic-settings` | [Settings](../advanced/settings.md) |
| `uvicorn` and `gunicorn` in a `Dockerfile` | [Deployment](../deployment/index.md) |

## Checklist { #checklist }

- Every route has a handler, and the OpenAPI document has the same paths, methods, and parameters.
- Every `raise` of an `HTTPException` is a `return` of an error.
- Every optional value is a pointer, or has a `default` tag.
- Shared state has a lock, and `go test -race` passes.
- The `Dockerfile` and the process manager start the binary.
- You read [Common Pitfalls](pitfalls.md).
