# Common Pitfalls

These are the places where a FastAPI developer most often goes wrong in the first weeks. Each item says what you expect from FastAPI, what happens in FastAPI Go, and what to do. The items are the ones that you can see from the outside. [Intentional Differences](../compatibility/differences.md) lists the rest, area by area.

## Routes and input { #routes-and-input }

### A mistake in a tag stops the app { #tag-mistakes }

**You expect:** a typo such as `Query(max_lenght=3)` is a `TypeError` when the module loads, because `Query` is a function with named arguments.

**In FastAPI Go:** the tags are strings, so the compiler cannot check them. The app checks them when it builds, and it does not start if one is wrong. The checks are stricter than FastAPI's:

- A key that is not a known tag, such as `maxlength`, is an error with a "did you mean" hint.
- A constraint, `default`, or `description` tag on a field with no source tag (`query`, `path`, and so on) is an error.
- `required` on a value that cannot be missing is an error.
- A constraint that does not fit the type, such as `min_length` on a number, is an error.

**What to do:** run `fastapi-go vet` in your editor or in CI. It reports the same mistakes with the line of the source. See [Checking Your Code with vet](../cli/vet.md).

### Optional is a pointer, and the rest is required { #optional-is-a-pointer }

**You expect:** `q: str | None = None` is optional, and `q: str = "x"` has a default.

**In FastAPI Go:** a field is required unless it is a pointer or has a `default` tag. A `*string` is `nil` when the client sends nothing, and the response writes it as `null`. A plain `string` field without a default is required, so a client that leaves it out gets a `422` with the type `missing`.

**What to do:** use a pointer for `X | None`, and the tag `default:"..."` for a default. Use `fastapi.Opt[T]` when a partial update must tell "left out" from `null`. See [Go Types for FastAPI Developers](../learn/go-types.md#pointers).

### Integers are 64 bits, and NaN is not JSON { #integers-and-nan }

**You expect:** a Python `int` has no limit, and `json.loads` accepts `NaN` and `Infinity`.

**In FastAPI Go:**

- A value that does not fit in 64 bits, such as the path value `12345678901234567890`, is a `422`, where FastAPI answers `200`.
- A body that contains `NaN`, `Infinity`, or `-Infinity` is rejected with the error type `json_invalid`, as any invalid JSON is.

**What to do:** if you need a number that large, send it as a string and parse it in your code.

### Header names have two forms { #header-names }

**You expect:** `x_token: str = Header()` reads the header `x-token`, because FastAPI turns underscores into hyphens.

**In FastAPI Go:** the conversion happens only for a name that the framework derives from the Go field name: `XToken` becomes `x-token`. A name that you write in the tag is used as written. To match a header that has an underscore, write the whole name, as in `header:"x_token"`. Header names are not case-sensitive in either framework.

### A closure needs a name { #closures-need-names }

**You expect:** the name of the function gives the `operationId` (with the path and the method) and the summary.

**In FastAPI Go:** it does the same for a named function. `readItem` on `GET /items/{item_id}` gets the `operationId` `read_item_items__item_id__get` and the summary `Read Item`. An anonymous function has no name, so the app does not build until you add `fastapi.Name("read_item")` to the registration. The error message says `use fastapi.Name`.

### The query helpers of the request return the last value { #query-last-value }

**You expect:** the same as Starlette. `request.query_params.get("a")` returns the last value of `?a=1&a=2`.

**In FastAPI Go:** `QueryParams().Get` of `*fastapi.Request` returns the last value too, but `url.Values.Get` of `net/http` returns the first. If you convert one to the other in your own code, the answer changes.

## Responses and errors { #responses-and-errors }

### Return the error, do not only build it { #return-the-error }

**You expect:** `raise HTTPException(...)` stops the function.

**In FastAPI Go:** `fastapi.NewHTTPException(...)` builds a value, and nothing else happens. The handler stops only when you return it: `return nil, fastapi.NewHTTPException(404, "not found")`. Go accepts a call whose result you ignore, so a call without `return` compiles and does nothing. Check for the `return` in review. See [Handling Errors](../tutorial/handling-errors.md).

### A map has no order { #map-has-no-order }

**You expect:** a dict keeps its insertion order, and the JSON keeps it too.

**In FastAPI Go:** a Go `map` has no order, and its keys are written in sorted order. A struct writes its fields in the order of the declaration. When the order of the keys matters, and no struct fits, use an ordered object:

{* examples/bigger-applications/routers/items/items.go region[ordered-dict] *}

Most clients ignore the order of keys. It matters when a client or a test compares the exact bytes of the body.

### `any` means no response model { #any-means-no-model }

**You expect:** a function without a return annotation has no response model.

**In FastAPI Go:** the same holds. A handler whose result type is `any` has an empty schema in OpenAPI, and the result is not filtered or validated. You can do this by accident, because `any` compiles with every return value. Name the result type when you want the schema, the filtering, and the validation. See [Response Model](../tutorial/response-model.md).

### Statuses without a body { #statuses-without-a-body }

**You expect:** a custom handler can return a body with `204` or `304`.

**In FastAPI Go:** the status line says there is no body, and `net/http` does not send one. The route answers the status and the headers only. See [Intentional Differences: Responses, status codes, and errors](../compatibility/differences.md#responses-and-errors).

### No docstrings { #no-docstrings }

**You expect:** the docstring of a function is its description in the docs.

**In FastAPI Go:** the compiled program has no doc comments, so FastAPI Go cannot read them. Give the text to `fastapi.Description`. See [Path Operation Configuration](../tutorial/path-operation-configuration.md#a-long-description).

## Dependencies { #dependencies }

### The type must match exactly { #exact-types }

**You expect:** `Depends(get_user)` finds the function you named.

**In FastAPI Go:** a field finds a provider by its type, and `User` and `*User` are different types. So are an interface and the type that implements it. If a provider returns `User` and a field asks for `*User`, the app does not build, and the error says `no provider for type *User`. The same happens when a provider returns `*pgStore` and a field asks for the interface `Store`. The error adds a hint with the types that are close, such as `did you mean *pgStore?`.

**What to do:** register the provider with the type that the field asks for. For an interface, write a provider whose result type is the interface. When two dependencies have the same underlying type, give each a named type: `type AdminUser User`. See [Dependencies are matched by type](../tutorial/dependencies/index.md#matched-by-type).

### One provider for each type { #one-provider }

**You expect:** you can have many functions that return a dict.

**In FastAPI Go:** registering two providers of the same type on one router or app is an error, because the app would not know which to use. A router can provide a type that the app also provides: the one closest to the route wins. Make a named type for each meaning.

### An override is for tests { #override-is-for-tests }

**You expect:** `dependency_overrides` can supply a dependency that has no provider.

**In FastAPI Go:** the app builds if an override covers a type, so a missing provider can hide. When you remove the override, the type has no provider, and a request that needs it answers `500`. Keep a provider for every type, and use `fastapi.Override` only to replace it in tests. See [Testing Dependencies with Overrides](../advanced/testing-dependencies.md#overrides-are-for-tests).

## Concurrency { #concurrency }

### Handlers run at the same time { #shared-state }

**You expect:** shared state is safe, because one event loop runs one handler at a time.

**In FastAPI Go:** each request runs in its own goroutine, on all the cores. A map or a counter that two requests change is a data race. Guard it with a `sync.Mutex`, or give each request its own value with a dependency. Run your tests with `go test -race`, which finds the races that happen in the test. See [Work after the response](../learn/concurrency.md#background-tasks), in Concurrency and Goroutines.

### A background task outlives the request { #background-tasks }

**You expect:** the same as FastAPI: the task runs after the response.

**In FastAPI Go:** the tasks of one request run in the order they were added, and a task that returns an error stops the rest. The context that a task receives is **not** cancelled when the request ends, so a task can finish its work. It is cancelled when the graceful-shutdown timeout expires. See [Background Tasks](../tutorial/background-tasks.md).

## The app and the server { #app-and-server }

### The constructor has no startup arguments { #constructor-arguments }

**You expect:** `FastAPI(on_startup=[...], middleware=[...], exception_handlers={...})`.

**In FastAPI Go:** `on_event`, `on_startup`, `on_shutdown`, `routes=`, and `root_path=` do not exist. Use `fastapi.Lifespan` for startup and shutdown, `app.AddMiddleware` for middleware, and `fastapi.ExceptionHandler` for exception handlers. `AddMiddleware` panics when you call it after the app was built. The root path comes from the server. See [Lifespan](../advanced/lifespan.md) and [Middleware](../tutorial/middleware.md).

### A mounted app does not start with its parent { #mounted-lifespan }

**You expect:** a sub-application starts with the main app.

**In FastAPI Go:** as in Starlette, starting the parent does not run the lifespan of a mounted `*fastapi.App`. If the sub-application needs one, call its `Startup` and `Shutdown` yourself. The definition errors of a mounted app are reported when the parent builds. See [Sub Applications](../advanced/sub-applications.md).

### Unions are explicit types { #unions }

**You expect:** `int | str` works anywhere.

**In FastAPI Go:** a value that can have several types is `fastapi.Union2[int, string]`, up to `Union8`. A member cannot be a pointer, an `Opt`, `any`, or another union. See [Either type: unions](../advanced/advanced-python-types.md#either-type-unions), in Advanced Types in Go.

### Static files are served more strictly { #static-files }

**You expect:** Starlette normalizes the path, so `/static//a.css` and `/static/x/../a.css` serve the file.

**In FastAPI Go:** the handler answers `404` for a path with `..`, an empty segment, a backslash, or a NUL byte. It also answers `404` for a symbolic link that leads out of the directory. A file with a backslash in its name cannot be served. See [Static Files](../tutorial/static-files.md#safe-paths).

### The command line is the program { #command-line }

**You expect:** `uvicorn main:app --workers 4`, or `fastapi run`.

**In FastAPI Go:** the server is in your program, so you run the binary: `./app --workers 4`. The program accepts the options of uvicorn, with these differences:

- There is no `APP` argument, because `uvicorn.Main(app)` already has the app.
- The options `--loop`, `--http`, `--app-dir`, `--factory`, and `--reset-contextvars` are accepted and ignored. `--interface wsgi` is an error.
- `--reload` rebuilds the binary on a change, and it works on Unix only. `--workers` also works on Unix only.
- The default `Server` header is `fastapi-go`, and the server gives up on a connection that does not send its headers within 10 seconds.

Change your `Dockerfile` and your process manager to start the binary. See [Server Settings and Options](../deployment/server-settings.md) and [Run a Server Manually](../deployment/manually.md).
