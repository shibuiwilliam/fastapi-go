# Intentional Differences

FastAPI Go aims to behave like FastAPI, but in some places it does not. This page lists those places and says why. If you see a difference that is not here, it is a bug or a gap in this list, and you can [report it](index.md#report-a-difference).

Each item says what FastAPI does, what FastAPI Go does, and why. The reasons fall into five groups:

- **Go.** The language or the standard library cannot do what Python does, or does it differently.
- **Safer.** FastAPI Go is stricter on purpose, so that a mistake is found when the app starts, or so that an input cannot do harm.
- **FastAPI quirk.** FastAPI behaves in a way that looks like a bug or an accident, so FastAPI Go does not copy it.
- **Scope.** The feature is Python-specific or deprecated, and the project does not aim to support it.
- **Extension.** FastAPI Go adds something that FastAPI does not have. It is listed so that you know it is not FastAPI behavior.

The differences in how you write code, such as tags on a struct instead of a function signature, are not repeated here. They are in [Migrating from FastAPI](../migration/index.md) and in the section "Differences from FastAPI" of each page.

## What FastAPI Go does not copy { #scope }

* **Python itself.** There is no source compatibility with Python code, no way to call Python from the app, and no ASGI. A `http.Handler` plays the role of an ASGI app. Why: Scope. The project is a Go framework, not a Python runtime.
* **Pydantic v1.** Only the behavior and the messages of Pydantic v2 are reproduced. Why: Scope. The how-to page about migrating from Pydantic v1 to v2 says so too.
* **Deprecated APIs.** The `on_event` handlers, `example=`, `regex=`, `routes=`, `ORJSONResponse`, and `UJSONResponse` have no counterpart. Why: Scope. FastAPI and Starlette have deprecated them.
* **Python implementation tricks.** There are no thread pools, no anyio, and no context variables. A handler runs in the goroutine of the request, and the request-scoped values travel in the `context.Context`. Why: Go.
* **Constructor arguments.** `middleware=`, `exception_handlers=`, `on_startup=`, `on_shutdown=`, and `root_path=` have no option. Use `AddMiddleware` and `ExceptionHandler`, and the lifespan. The root path comes from the server. Why: Scope. The first two have a Go function, and FastAPI has deprecated the others.
* **Package static files.** The `packages=` option of `StaticFiles` serves files from a Python package. Use `staticfiles.Union(...)` and `staticfiles.FS` with an `embed.FS`. Why: Scope. A Python package does not exist in Go.
* **WSGI.** There is no WSGI. Mount any `http.Handler` with `app.Mount`. Why: Scope and Go.
* **YAML request bodies.** The example of the advanced path operation configuration that reads a YAML body is not ported. Why: Go. The standard library has no YAML parser, and the core uses the standard library only.
* **`fastapi` command options.** The `--entrypoint` and `--app` options, the `[tool.fastapi]` entry in `pyproject.toml`, and the cloud commands have no counterpart. The entry point of an app is the `main` function of its package. Why: Scope.

## Parameters and body { #parameters-and-body }

* **Stricter input structs.** FastAPI Go checks the tags of an input struct when the app starts, and it reports a mistake with a "did you mean" hint for a mistyped key: a constraint, default, or description tag without a source tag, an unknown tag key, `required` on a value that cannot be missing, and a constraint on a `depends` or `security` field. A foreign tag named `metadata` on an input struct is also an error, because the tag is used for gRPC method inputs. Why: Safer.
* **Integers are 64 bits.** Python integers have no limit. In Go an `int` has 64 bits, so a larger value is a `422` error, where FastAPI answers `200`. Why: Go.
* **`NaN` and `Infinity` in JSON.** Python's parser accepts `NaN`, `Infinity`, and `-Infinity`, and FastAPI then fails with a `500` when it writes the value. FastAPI Go rejects them with the error type `json_invalid`. A value such as `1e400` is read as infinity, as in Python. Why: FastAPI quirk. They are not JSON.
* **Body encodings.** Only UTF-8 is accepted, and a byte order mark is allowed. A JSON body in UTF-16 gets `400`, where Python detects the encoding and answers `422` with `json_invalid`. Why: Go.
* **Bytes that are not UTF-8.** When a body that is not valid UTF-8 appears as the `input` of a `422` error, the bad bytes are replaced with U+FFFD. FastAPI answers `500`, because it cannot encode the input. Why: FastAPI quirk.
* **Header names in models.** Go's `net/http` does not keep the order in which headers arrive. The `extra_forbidden` errors of a header model are in the order of the names, with `Host` first. Query, form, and cookie models keep the order of the input as FastAPI does. Why: Go.
* **A file in a text field.** The error is the error of the field's type, such as `string_type`. The `input` of the error is not the dump of the upload object, as it is in FastAPI. Why: Go.
* **Names of struct members.** A member without a `json` tag is named in snake_case in the schema and in the JSON, not with the Go name. Why: Go. Go field names are in CamelCase, and Python parameter names are not.
* **Errors are not capped.** As in FastAPI, a very large array with an invalid item in every position produces a very large `422` body. Put a limit on the body size with `MaxBodySize` or `SafeLimits`. Why: same as FastAPI.

## Validation and types { #validation-and-types }

* **Constraints on slices and maps.** `gt`, `ge`, `lt`, `le`, and `multiple_of` on a slice or a map are an error at startup. Pydantic accepts the model and fails with a `500` when a request arrives. Why: Safer.
* **Element constraints.** A constraint tag applies to the container itself. To constrain the elements, use the `items_` tags, which go one level deep. Why: Go. A Go field has one tag, not one annotation for the container and one for its elements.
* **Regular expressions.** `pattern` uses Go's RE2 syntax, which has no lookaround and no backreferences. Such a pattern is an error at startup. The classes `\w`, `\d`, and `\s` are read as Unicode classes, as in Python. Why: Go.
* **Unions.** A union has at most eight members. A nested union, a member that can be null, and a duplicate member are errors at startup, where Pydantic flattens them. A member with its own constraint, such as `Annotated[str, Field(max_length=2)]`, cannot be written. A discriminator is one JSON name. Callable discriminators, custom union errors, and nested discriminated unions are not supported. Why: Go. A Go type cannot express a flattened union.
* **`Opt[T]` for partial updates.** FastAPI tracks the fields that a request set with `model_fields_set`. FastAPI Go tracks only the fields of the type `Opt[T]`. Plain values and pointers always appear in the output and are never copied by `ApplyPatch`. `ApplyPatch` is shallow, like `model_copy(update=...)`. Why: Go.
* **Dates and times.** `Date` and `TimeOfDay` do not accept the `gt`, `ge`, `lt`, and `le` constraints, and a zero or impossible value is an encoding error. A time given as a number is read as UTC. Why: Go.
* **Durations.** A `time.Duration` holds about 292 years in each direction. A longer input is an error. Why: Go.
* **Sets.** `schema.Set[T]` writes its items in sorted order, where Python's order is not defined. Why: Go.
* **Email addresses.** The validator follows email-validator but does not reproduce Unicode normalization of the local part, the messages of invalid Punycode labels, or all character names. Why: Go. The standard library has no Unicode normalization and no IDNA tables.
* **URLs.** `HTTPURL` and `AnyURL` follow the WHATWG rules of Pydantic, including `url_too_long`, `url_scheme`, and the normalization of the host. The check is not protection against server-side request forgery. Addresses of the loopback, the link-local, and the private ranges are accepted. Why: same as Pydantic.
* **Maps and key order.** A Go map has no order, so a `dict` response is written with its keys sorted. Use a struct or `*schema.Object` to keep an order. A float with an integer value, such as `1.0`, is written as `1`. Why: Go.
* **Descriptions.** A Python docstring becomes the description of a model. A Go doc comment cannot be read at run time, so pass the text with the `description` tag or with the `Description` option. Why: Go.

## Responses, status codes, and errors { #responses-and-errors }

* **Status `205`.** FastAPI sends the body that it wrote and the length of that body. FastAPI Go sends no body and `Content-Length: 0`. Why: FastAPI quirk. HTTP says that a `205` response has no content.
* **Invalid statuses.** A status below 100 or above 999, or a `1xx` status other than `101`, gives a `500` before anything is written. Why: Go. `net/http` cannot write such a status.
* **One `HTTPException` type.** FastAPI has its own class and the class of Starlette. A handler for `*HTTPException` here also answers the `404` and `405` of the router. Use `StatusExceptionHandler` to change only those. Why: Go. There is no class hierarchy.
* **Which handler matches.** FastAPI picks the most specific class of the error. FastAPI Go checks the chain of wrapped errors from the outside, and in each step it uses the first registered handler that matches. A broad interface registered early hides a specific handler registered later. Why: Go.
* **Handler for `500`.** `StatusExceptionHandler(app, 500, h)` handles an `HTTPException` with status `500`. It is also the server-error handler: for a panic or an unhandled error it receives a generated `HTTPException` with status `500`. Why: Go.
* **Errors that reach the top.** FastAPI raises the exception again after it answers `500`. FastAPI Go reports it to a reporter, or to `slog` when there is none. A panic after the response has started aborts the connection. Why: Go.
* **Debug page.** The debug page shows the stack of Go. Its HTML and CSS follow Starlette. Why: Go.
* **Bodies for `204` and `304`.** A custom handler can return a body for these statuses, but `net/http` does not send it. Why: Go.
* **Duplicate headers.** If you inject a `*Response` that sets `Content-Type` or `Content-Length`, FastAPI sends the header twice. FastAPI Go sends it once, and your value wins. Why: FastAPI quirk.
* **Response validation.** FastAPI does not validate a value that is already an instance of the response model, so an instance made with `model_construct` passes. FastAPI Go checks values of types that have constraint tags, enum tags, or a `Validate` method, and answers `500` for a value that breaks them. This includes `NaN`, which FastAPI would write as `null`. Why: Go. A Go value is not checked when it is built.
* **Enums.** A result that is not one of the enum values is a `ResponseValidationError` and a `500`. Why: Go.
* **Cookies.** `Partitioned` is accepted on every runtime. A value above U+00FF is written as UTF-8. A negative `MaxAge` becomes `Max-Age=0`. `expires` takes a `time.Time`, not an integer offset. A `Path` or `Domain` with a semicolon, a control character, or a non-ASCII character is dropped, as `net/http` does. A cookie name that is not valid makes `SetCookie` panic. Why: Go.
* **Failed background tasks.** A failure or panic of a background task is returned as `*BackgroundError`. The response has already been sent, so the app only logs it. Why: Go.
* **Client disconnects.** A write that fails because the client went away is treated as a disconnect and is not reported as a server error. Why: Go.

## Routing, mounting, and static files { #routing-and-mounting }

* **Cycles.** A cycle of included routers is an error from `Build()`. FastAPI finds it with an assertion. The same router included under several parents is not a cycle. Why: Safer.
* **Lifespan of included routers.** The lifespan of the app and of the included routers form one chain, which is read when `Startup` runs. FastAPI takes a snapshot when `include_router` is called. Why: Safer. A lifespan that is added to a router after it was included is not lost.
* **Router lifecycle options.** Routers have no `on_startup` or `on_shutdown`, so FastAPI's behavior that runs a child router's `on_startup` twice does not exist here. Why: FastAPI quirk.
* **Raw routes.** A route added with `AddRoute` does not get the prefix of the router, and it does not inherit the dependencies or tags of the router, the include call, or the app. Only the prefix of the include call applies. This is the behavior of FastAPI too. Why: same as FastAPI.
* **`Responses` order.** Inside a single `Responses(...)` call the keys are sorted, because a Go map has no order. The order between levels is the same as in FastAPI. Why: Go.
* **Mounted apps.** `Build` also builds every mounted `*App` and reports its errors with the mount path. FastAPI finds them on the first request. A mounted `*App` sees the whole path. Another `http.Handler` gets a copy with the prefix removed. Mounting an app on itself, or a mount path that does not start with `/`, is an error. Why: Safer.
* **Mounted lifespan.** The `Startup` of the parent does not start the lifespan of a mounted app, as in Starlette. A mounted app inherits the lifespan state of its parent. Why: same as Starlette.
* **Path rewriting.** A middleware inside a mounted `*App` cannot change the path to change the routing. In an app that is not mounted, it can. Why: Go. A mounted `*App` routes with the path that the first mount fixed.
* **Work limit of the router.** One match has a budget of work. When it is used up, the route is treated as not matching, where Python is slow but matches. A custom convertor receives at most 8 KiB for one parameter. Why: Safer. This protects the server from requests built to be slow.
* **Convertor patterns.** A custom convertor uses RE2. Lookaround, backreferences, and possessive quantifiers are errors when you register it. Why: Go.
* **Path values.** The `int` convertor accepts more than 4300 digits and gives a `*big.Int`, where Python 3.11 and later fail with `500`. A UUID given to an `int` convertor of `URLPathFor` is an error, not a number. Why: Go.
* **Host patterns.** Only ASCII letters are matched without regard to case. Why: Go.
* **Static files and odd paths.** A path with `..`, an empty segment (`//`), a NUL byte, a backslash, or invalid UTF-8 gets `404`. Starlette normalizes the path and serves the file. A file name that contains a backslash cannot be served. Why: Safer. One URL names one file, so a rule for a path cannot be bypassed by another spelling. The `Frontend` helper follows the same rule.
* **Symbolic links.** By default, a link that leaves the directory gets `404`, even if its target is an absolute path that is inside the directory. `FollowSymlinks(true)` serves anything that the process can read. Why: Safer. The check uses `os.Root`.
* **Files with no modification time.** For a file system such as `embed.FS`, `Last-Modified` and `ETag` use the time when the handler was created. Pass the build time with `ModTime` when you run several replicas. Why: Go. A zero time would give a date in the year 1 and an `ETag` that depends on the size only.
* **Directory check.** The directory of a `StaticFiles` handler is checked once, on the first request. `staticfiles.New` panics when it cannot be created, and `Open` returns an error. Why: Go.
* **Errors of mounted static files.** Inside an app, `404` and `405` answers go through the handlers of the app and have the JSON form, with `Allow: GET, HEAD` for `405`. A handler used alone, outside an app, writes plain text as Starlette does. Why: same as Starlette.
* **The `Location` of an HTML redirect.** It is an absolute URL. When the handler is used behind `http.StripPrefix` or another router, the prefix is lost. Why: Go.

## Dependencies { #dependencies }

* **Dependencies are found by type.** In FastAPI a function is the key. In FastAPI Go the type is the key, so a type that has no provider, no override, and no struct form is an error from `Build()`. The message lists the routes that need it, five at most. Why: Go.
* **Duplicates.** Registering the same type twice in one router or app is an error. `Override` is different: the last one wins. Why: Safer. It catches a definition where it is unclear which provider is meant.
* **Exact types.** `T` and `*T`, an interface and its implementation, and named types are different keys. There is no implicit conversion. Use a named type to tell two values of the same type apart. Why: Go.
* **Cycles.** A dependency cycle is an error from `Build()`. FastAPI recurses without end. Why: Safer.
* **Scopes.** The scope rules are the ones of FastAPI. A provider can also declare its own scope with `ProvideScope`. A function-scope provider under a request-scope parent that has a cleanup is an error. An `Override` that declares no scope keeps the scope of the provider that it replaces. Why: Go.
* **Overrides at run time.** `Override` applies to the whole app, from the next request on. A change made while a request runs is seen by the next request, where FastAPI reads the overrides for each dependency. After `Startup`, a change to an override of a lifespan dependency makes the requests that use it fail with `500` and a log message, where FastAPI returns the value from startup. Why: Go.
* **Lifespan dependencies.** Independent lifespan dependencies start in parallel, where FastAPI starts them one after another. When several fail, all the errors are joined. Only dependencies of routes start. Calling `Startup` twice is an error. Why: Go.
* **`max_concurrency`.** A request that waits for a unit that it holds itself gets an error, where FastAPI waits forever. A wait that ends with a deadline gives `500`, and a canceled wait, which means that the client left, gets no answer. A per-declaration limit on a lifespan dependency is an error from `Build()`. Use `ProvideMaxConcurrency`. Why: Go.
* **Swallowing errors in cleanup.** A `yield` dependency of FastAPI that swallows an `HTTPException` makes the app fail with an `UnboundLocalError`. A cleanup in FastAPI Go cannot swallow an error, so the client gets the original `HTTPException`. Why: FastAPI quirk.
* **What a cleanup receives.** A cleanup gets `nil` on success, and the error on failure. A different error that it returns replaces the original. When the handler ended with `runtime.Goexit`, it gets an error and not `nil`. Why: Go.

## Security { #security }

* **No missing values.** With `auto_error=False`, FastAPI passes `None` when a credential is missing. FastAPI Go passes the zero value, an empty string for text. For `OAuth2PasswordBearer`, the header `Authorization: Bearer` with no token and a missing header give the same empty value, where FastAPI tells them apart. Test for an empty value. Why: Go.
* **Changing the error.** Go has no subclasses, so overriding `make_not_authenticated_error` is the field `NotAuthenticatedError` of each scheme. Why: Go.
* **Names of schemes.** Two different schemes with the same name are an error from `Build()`. FastAPI silently keeps the last one. Why: Safer.
* **`HTTPBearer` and `HTTPDigest`.** They take the type of the credentials as a type parameter, because a type identifies a dependency. The same credential type cannot serve two schemes. `DefaultHTTPBearer` and `DefaultHTTPDigest` give the same type, so one app cannot use both. Why: Go.
* **`OAuth2Flow`.** FastAPI has four flow classes. FastAPI Go has one type, and `Validate` rejects a URL that does not belong to the flow, because the generated OpenAPI would drop it. Why: Go.
* **Realm of `HTTPBasic`.** A quote or a backslash in the realm is escaped in `WWW-Authenticate`. FastAPI writes it as it is, which breaks the header. A value that cannot be decoded, is not ASCII, or has no colon gets `401`, even with `DisableAutoError`. Why: FastAPI quirk.
* **Scheme checks at startup.** Each scheme has `Validate`, and `ProvideSecurity` calls it, so an empty `Name`, `TokenURL`, or `AuthorizationURL` is an error when the app starts. Why: Safer.
* **Secrets in logs.** `HTTPBasicCredentials`, the bearer credentials, and the OAuth2 password form write `[REDACTED]` to `slog` and `fmt`. FastAPI's `repr` shows them. JSON output and the fields are not changed. A credential inside a slice, a map, or another struct is still written by the JSON handler of `slog`. Why: Safer.
* **Authentication middleware.** `AuthenticationMiddleware` answers a WebSocket handshake with `403` without calling `on_error`. `Requires` writes `{"detail": <phrase>}` itself and does not go through the exception handlers. A panic, or an error that is not an `AuthenticationError`, gives `500`. Why: Safer. The middleware fails closed.
* **Sessions.** `SameSite=None` or `Partitioned` without `SessionHTTPSOnly(true)` panics when you register the middleware, because browsers drop that cookie. Starlette accepts it. A signed payload that is not a JSON object gives an empty session, where Starlette fails with `500`. Deleting a missing key is not a change. A map or slice that `Session.Get` returns is shared with the session, so call `Set` after you change it. The session reaches a handler through `middleware.SessionOf(r)`. Why: Safer and Go.
* **Examples.** The password-hashing example uses SHA-256 in place of Argon2, because the standard library has no Argon2. The JWT code is a small HS256 implementation that produces the same tokens as PyJWT and checks the usual claims, but it does not accept an `exp` written as a numeric string. Why: Go.

## OpenAPI and the docs pages { #openapi-and-docs }

* **What is the same.** The `openapi.json` of the tested apps is equal to the output of FastAPI byte for byte, and so are the Swagger UI, ReDoc, and OAuth2 redirect pages, when the title and the URLs do not contain `'`, `"`, `&`, `<`, or `>`. No intentional difference remains in the output of the tested cases.
* **Escaping in the docs pages.** The titles and URLs in the HTML are escaped for their place. FastAPI pastes them in unchanged, so a title such as `</title><script>` can inject code. The rendered page is the same. Why: Safer.
* **Errors at startup.** The document is generated by `Build()`, so a schema that cannot be generated is an error at startup. FastAPI fails on the first request to `/openapi.json`. The same holds for a `swagger_ui_parameters` value that is not JSON, and for a stream route whose return type cannot be streamed. Why: Safer.
* **Order of methods.** The operations of a route with several methods are in the order of registration. FastAPI uses a set, so its order is not defined. Why: Go.
* **Order of keys.** A Go map has no order. Keys of `OpenAPIExtra` and of the `Content` and `Extra` of a response spec are sorted, and so are the keys of `swagger_ui_parameters` and `init_oauth`, after the FastAPI defaults. Pass `*openapi.Map[any]` when the order matters. Why: Go.
* **Schema names.** The base of a name is the type name, without the package. The arguments of a generic type are written as in Python, for example `list[str]`, and a `main` package gives `main__Item`, where Pydantic gives `__main____Item`. The import path of a type argument is part of the name, so the name does not depend on the order in which types are registered. Why: Go.
* **Fixed-size arrays.** `[N]T` is written with `prefixItems`, like a Python tuple. When N is above 1024, or when the nested result would be very large, it is written with `items`, `minItems`, and `maxItems`. Why: Go.
* **Input and output schemas.** The rules for `-Input` and `-Output` are those of Pydantic, so a model such as the tutorial's `Item` stays one schema. Go has no computed fields, so you declare a different output shape with `JSONSchemaExtender`. With `separate_input_output_schemas=False`, FastAPI keeps the split for a model with computed fields, and FastAPI Go always uses one schema. Why: Go.
* **Nullable pointers.** A `*T` whose `T` has its own JSON Schema is written as `anyOf` with `T` and `null`. Why: Go.
* **Not supported yet.** `include_in_schema=false` on a model field has no counterpart. Why: it is not implemented yet. This is a gap, not a decision.
* **Docs routes.** The routes of `/openapi.json`, `/docs`, `/docs/oauth2-redirect`, and `/redoc` are not in `App.Routes()`, but their names work with URL generation. They come before your own routes, as in FastAPI. Why: Go.
* **Custom OpenAPI functions.** The function you give to `SetOpenAPIFunc` runs once for each `Build`. Calling `App.OpenAPI` inside it is an error, not a deadlock. Why: Go.

## Middleware { #middleware }

* **Writing middleware.** Any `func(http.Handler) http.Handler` works. `AddMiddleware` after `Build` panics, like Starlette. Why: Go.
* **`HTTPMiddleware`.** `next` can be called once. If the handler below writes nothing, the answer is an empty `200`, where Starlette raises "No response returned". The writer below has `Flush` but no `Hijacker`. A background task starts as soon as the route handler returns, so it can run at the same time as the code that comes after `next.ServeHTTP` in a standard middleware. A task must not use a resource that such a middleware closes after `next.ServeHTTP`. Why: Go.
* **CORS.** An `Origin` or an `Access-Control-Request-Headers` value with control characters is never reflected. `allow_origin_regex` uses RE2 and is wrapped in `^(?:...)$`. An invalid pattern panics at registration. CORS headers are added even when the handler writes nothing. The `413` answer of the app-wide body limit has no CORS headers, as in FastAPI. Why: Go.
* **GZip.** An empty body, `204`, and `304` pass through. Starlette compresses an empty body and adds `Vary`. A response that declares a `Trailer` is not compressed. There is no `thread_minimum_size`. For a streaming response the middleware keeps the first piece until the second write, a flush, or the end, so a streaming handler should flush after each piece. Levels outside 0 to 9 and -1 panic. Why: Go.
* **TrustedHost.** An empty or `nil` list of hosts panics at registration. To allow every host, pass `[]string{"*"}`. A host with a byte above 0x7f is invalid. `X-Forwarded-Host` is not read. Why: Safer. In Python, `None` allows all and `[]` allows none, and Go's `nil` could be mistaken for the first.
* **HTTPSRedirect.** An IPv6 host keeps its brackets on ports 80 and 443. A `Host` with invalid syntax is not copied into `Location`. Why: FastAPI quirk. Starlette builds a URL that is not valid.

## Application lifecycle { #lifecycle }

* **Lifespan only.** There are no `on_startup` or `on_event` handlers. Use a lifespan. Why: Scope.
* **Order.** Lifespans start in the order of the app and then the included routers, depth first. The state is merged into a new map and the parent's keys win. `Shutdown` runs in reverse order. Why: same as FastAPI.
* **Errors.** Each started lifespan is stopped even when an inner one fails to start. FastAPI needs `try/finally` for this. All the errors of `Shutdown` are joined, where FastAPI reports the last. Why: Safer.
* **Request state.** `request.state.user = u` is `Set("user", u)` on `Request.State()`, which is protected by a mutex. The state of the app and of the lifespan is a plain map. Why: Go.

## Forms and uploads { #forms-and-files }

* **Parser version.** The multipart parser follows python-multipart 0.0.37. A body with only LF line endings is rejected. More than 8 headers in a part, a header line above 4224 bytes, and a boundary above 256 bytes give `Invalid multipart data.` Why: same as the reference.
* **Missing closing boundary.** The completed parts are kept, and the unfinished part is dropped and its temporary file is closed. Starlette leaks the file. If the body has no boundary at all, the answer is `Invalid multipart data.` Why: FastAPI quirk.
* **Uploaded files.** `UploadFile.Size` is the real size of the file. A file larger than 1 MiB goes to a temporary file, which is removed from the directory as soon as it is created on Unix. The file has its own read offset, so you do not need `seek(0)`. Files stay open until the last background task has finished, or until the handler ends when there is none. Why: Go.
* **Limits.** The defaults are those of FastAPI: 1000 files, 1000 fields, and 1 MiB for a text part, with no limit on the size of a file. A negative limit means no limit and `0` allows nothing. Because the form is parsed before the dependencies, set `MaxBodySize` or use `SafeLimits` on routes that accept uploads. Why: same as FastAPI.
* **Form in handlers.** `Request.FormData()` inside a handler uses the form limits of the route, where `request.form()` of FastAPI uses the defaults. Why: Go.

## Streaming and server-sent events { #streaming-and-sse }

* **Chunk boundaries.** FastAPI and uvicorn send one HTTP chunk for each item that a generator yields. When the producer is fast, FastAPI Go puts neighboring items into one `Flush`, and so into one chunk, which has up to 16 KiB. When the producer waits for I/O, a timer, or a channel, each item is flushed at once. The bytes are the same, only the cut points are different. A client cannot see them, because HTTP clients do not treat the chunks of `Transfer-Encoding: chunked` as separate messages. Why: Go. In a benchmark with 1000 lines, one `write` for each line used 99 percent of the CPU.
* **JSON Lines.** Return `iter.Seq[T]`, `iter.Seq2[T, error]`, or `<-chan T`. Typed items are compact JSON, and `iter.Seq[any]` is written in the format of Python's `json.dumps`. An error, a failed validation, or a panic after the status was sent aborts the connection and does not give `500`. Why: Go.
* **Server-sent events.** The framework checks each event before it writes it. An empty `id` or an empty `raw_data` needs `ResetID` or `EmptyData`, because a Go string cannot tell empty from unset. FastAPI Go sends the headers before it starts the iteration, and it delivers every event that was yielded before an error, where FastAPI can lose buffered events. Why: Go.
* **Items that are pointers.** The item of a stream of `*T` is documented as `T`. FastAPI documents `anyOf` with `T` and `null`. Why: Go.

## WebSockets { #websockets }

* **HTTP/2.** WebSocket over HTTP/2 (RFC 8441) is not supported, as in uvicorn. Why: same as uvicorn.
* **Close codes.** A received `1015` or a length that is not minimal gets close code `1002`. A lost transport is reported as `1006`. A peer that does not answer a close frame is dropped after 10 seconds, where uvicorn drops the connection at once. A missed keepalive closes with `1011` and the reason `keepalive ping timeout`. Why: Go. The behavior follows RFC 6455.
* **Compression.** The standard library cannot set the window size of `permessage-deflate`. With `server_max_window_bits=N` below 15, only messages of at most 2^N bytes are compressed, and a larger message is sent uncompressed. `client_max_window_bits` is accepted but not repeated in the answer. With context takeover, one connection uses about 1 MiB. Why: Go.
* **Validation errors.** A `WebSocketRequestValidationError` closes with `1008`. The reason is a JSON string that fits in 123 bytes, because a close frame cannot carry more. It is cut down in steps, from the full error list to `type`, `loc`, and `msg`, then `type` and `loc`, then a few errors, then `[]`. A rejection before `accept` is HTTP `403` on a real server. Why: Go.
* **Errors after accept.** A panic or an error after accept drops the connection with no close frame, as uvicorn does. A handler that returns `*WebSocketDisconnect` ends in silence, where FastAPI lets the server log an unhandled exception. A user `ExceptionHandler` does not apply to WebSocket routes. Why: Go.
* **What a WebSocket route can use.** A `*Request` or `*BackgroundTasks` in a WebSocket route or in its dependencies is an error from `Build()`. FastAPI injects `BackgroundTasks` but never runs the tasks. Why: Safer.
* **Shutdown.** `(*WebSocket).Shutdown(ctx, ...)` sends the close frame once, even when `ctx` has ended. The context only bounds the wait for the peer's close frame. Why: Go.
* **Settings outside `uvicorn`.** With a plain `net/http` server or `fastapitest`, the defaults are 16 MiB for a message, no ping, and no compression, not the defaults of uvicorn (a 20 second ping, with compression). A route cannot turn off the ping or the compression of the server, because the zero value of `AcceptConfig` means "not set". A ping interval of `0` means the default of 20 seconds, and a negative value turns it off. Why: Go.

## Server and command line { #server }

* **`Server` header.** The default is `Server: fastapi-go`, not `uvicorn`. `--header Server:X` replaces it. A header that your handler sets wins over a default header, where uvicorn sends both. Why: Go. A false name would be wrong.
* **Slow clients.** `ReadHeaderTimeout` is 10 seconds by default, and a negative value turns it off. uvicorn has no limit on reading the headers. Why: Safer. It stops slowloris attacks.
* **Header size.** `--h11-max-incomplete-event-size` sets `MaxHeaderBytes`. A request that is too large gets `431`, where the h11 implementation answers `400`. The default limit is that of `net/http`, 1 MiB. Why: Go.
* **Bad requests.** `net/http` answers `400 Bad Request` and does not write the uvicorn log line. Why: Go.
* **Panic without a response.** A panic before the response starts gives `500 Internal Server Error` as `text/plain`, with `Content-Length` and `Connection: close`. The stack goes to the log only. A handler that returns without writing also gives `500`, as in uvicorn, where plain `net/http` would send an empty `200`. Why: Go.
* **Wrong `Content-Length`.** A body longer than the declared length is cut, and `Write` returns `http.ErrContentLength`. A shorter body is logged and the connection is closed. Why: Go.
* **Limits.** `--limit-concurrency` counts requests in flight, not connections, and `0` means no limit. uvicorn counts connections, and with `0` it refuses every request. The limit also applies to WebSocket upgrades. The answer is `503 Service Unavailable`. `--limit-max-requests` counts a response when the handler returned and the client is still connected. Why: Go.
* **Lame duck.** During the lame-duck period, idle connections are not closed at a random time in the first half. They stay until the next request or the keep-alive timeout. Why: Go.
* **Addresses.** A host name is resolved, and the server listens on every address, for example `127.0.0.1` and `::1`. With port `0`, all addresses share the port of the first one. An IPv6 address that cannot be bound is skipped with a warning when the others work. Why: Go.
* **Validated flags.** `Config.Validate` checks ranges and gives exit code `2`. A `--header` with an invalid name or value is a `ConfigError` at startup. Why: Safer.
* **Flags that are ignored.** The `APP` argument does not exist, because `uvicorn.Main` takes the handler. `--loop`, `--http`, `--app-dir`, `--factory`, and `--reset-contextvars` are accepted and ignored. `--interface wsgi` is rejected. Why: Scope. They only mean something for the Python process model.
* **Reload.** `--reload` runs `go build` and replaces the child with the new binary, and the old child keeps serving while it builds. It polls the files. It does not use OS notifications. It works on Unix only. The default patterns are for Go: `*.go`, `go.mod`, `go.sum`, and `go.work` are watched, and test files do not trigger a restart. Added and deleted files count as changes. Why: Go.
* **Workers.** `--workers` works on Unix only. The parent starts the program again for each worker. When a worker exits with code `3`, the supervisor exits with `3`. To use a new binary, restart the supervisor. Workers that fail are restarted with a back-off of 0.5 to 30 seconds. Why: Go.
* **TLS and HTTP/2.** `--ssl-ciphers` can choose only from the 17 TLS 1.2 suites that `crypto/tls` offers. Unset means the defaults of Go. TLS 1.3 suites cannot be configured. An `--ssl-*` option without a certificate is an error, where uvicorn ignores it and serves plain text. HTTP/2 is off by default, as in uvicorn. With `--http2`, TLS uses ALPN, and plain text uses prior knowledge, which is an extension. `Upgrade: h2c` is not supported. Why: Go.
* **Signals and exit codes.** `Main` raises `SIGTERM` again after a graceful stop, and `Run` returns `nil`. A second `SIGINT` forces the exit. As PID 1 in a container, `Main` exits with `0`, as uvicorn does. Why: Go.
* **Logs.** The format of the log follows uvicorn. Control characters and untrusted text in a message are escaped. `--log-config` takes JSON only, with a subset of `dictConfig`. Why: Safer and Go.

## Testing { #testing }

* **Lifespan in tests.** `fastapitest.New` runs the lifespan by default. Starlette does it only inside `with TestClient(app)`. `NoLifespan()` turns it off. Clients of the same app share one lifespan. Why: Go.
* **Server errors.** An exception in the app fails the test with `t.Fatalf` and a stack. Call the client from the goroutine of the test. `RaiseServerExceptions(false)` gives the `500` response instead. Why: Go.
* **Responses and cookies.** A handler that writes nothing gives an empty `200`. `Content-Length` and `Date` are not added, and `Content-Type` is sniffed as in `net/http`. The test client has its own cookie jar and follows the redirect rules of httpx. Why: Go.
* **Waiting for tasks.** `App.WaitBackground(ctx)` waits for the tasks of the whole app. Starlette waits for the tasks of the request only. Why: Go.
* **WebSockets.** The test client is `fastapitest.WebSocketConnect`, which works in memory. Why: Go.

## OpenTelemetry { #telemetry }

The core has only an `Instrumentation` interface, which you set with `fastapi.Telemetry`. The OpenTelemetry implementation is in the `telemetry` package. Span names, attribute names, metric names, units, buckets, log events, `FASTAPI_OTEL_AUTO_CONFIGURE`, and `OTEL_SDK_DISABLED` follow FastAPI.

* **End of the server span.** It ends when the handler returns. FastAPI ends it at the last body message. The span of the dependencies includes reading the body. Why: Go.
* **Names.** `code.function.name` is a Go function symbol, `error.type` is `pkgpath.TypeName`, and `exception.stacktrace` is a Go stack. Why: Go.
* **Auto-configuration.** The Go SDK cannot add a metric reader or a log processor to an existing provider. When the global meter or logger provider is already set, a warning is written and nothing is changed. `Close` takes the place of the `atexit` hook. Why: Go.
* **Propagation.** The default is TraceContext and Baggage. `OTEL_PROPAGATORS` is not read. Why: Go.
* **Rejected handshakes.** A WebSocket handshake that is rejected gets `http.response.status_code=403` on its span. FastAPI does not set it. Why: FastAPI quirk.

## Command line { #cli }

* **`dev` turns on debug.** `fastapi dev` does not turn on debug. `fastapi-go dev` does, so that you get the debug pages and the list of routes. It sets `FASTAPI_GO_DEBUG=1` for the child, and `--no-debug` turns it off. A warning appears when the host is not a loopback address. `fastapi-go run` removes the variable from the environment of the child. Why: Extension.
* **Export.** `fastapi-go openapi`, `sdl`, and `proto` start your program with a hidden flag, which works only when the environment variable `FASTAPI_GO_EXPORT=1` is set by the command. Without it, the program exits with code `2` and does not serve. Why: Safer. An argument alone cannot bypass `Introspection(false)`.
* **Platforms.** `dev` works on Unix only, because it uses the reloader. The other commands work on Windows, but they are not tested there. If the command is killed with `SIGKILL`, Linux ends the child with it. Other systems can leave it running. Why: Go.
* **`new`.** It validates `--module` and `--version`, so a value cannot add a directive to `go.mod`. `proto -o` does not write outside the output directory, including through symbolic links. Why: Safer.

## GraphQL { #graphql }

FastAPI has no GraphQL. The comparison is with the Strawberry example in the FastAPI documentation. A successful response and the `/openapi.json` entry are equal to it byte for byte.

* **Dependencies and validation.** Strawberry has no dependency injection. FastAPI Go uses the same dependencies and constraint tags as REST. A violation is `BAD_USER_INPUT`, and `extensions.detail` has the same list as a `422`. Why: Extension.
* **Order of keys.** A response with errors has `errors` before `data`, as in graphql-js. Strawberry puts `data` first. The error messages are the ones of graphql-js. Why: Go.
* **HTTP status.** The rules are those of the 2024 version of GraphQL over HTTP. With `Accept: application/graphql-response+json`, a request that cannot run gets `400`. With `application/json` only, it gets `200` and `errors`. A request that ran always gets `200`. Why: Go.
* **Errors that are not known.** The message is `Internal Server Error`, and the error is reported as a `500` is in REST. Strawberry and graphql-js show the text of the error. Why: Safer.
* **Order of errors.** Errors are in the order of their position in the result. Siblings run in parallel, so a failure in a non-null field does not stop the errors of its siblings. Why: Go.
* **Scalars.** A badly formatted `DateTime` in a variable is a field error `BAD_USER_INPUT`, not a request error. The messages that quote a value are cut to a fixed length. Why: Go.
* **Directives and features.** `@defer` is ignored and the query runs normally. `@stream`, custom directives, Federation, and input unions are not supported. Why: Scope.
* **Empty lists.** A `nil` slice is written as `[]`. For `null`, return a pointer to a slice. Why: Go.
* **Introspection cost.** With `MaxComplexity`, each `__schema` or `__type` adds the number of types to the complexity. `Introspection(false)` still lets suggestions in errors reveal names, so check access in the resolvers. Why: Safer.
* **GraphiQL.** The page builds the URL of the GraphQL route in the browser, so a forged `Host` header cannot enter the page. It is sent with `X-Frame-Options: DENY`. Why: Safer.
* **Uploads and GET.** A `map` that sends one multipart part to several paths gets `400`. A repeated query parameter in a GET gets `400`. `HEAD` gets `405`, and a mutation by GET gets `405`. Uploads need a header such as `GraphQL-Require-Preflight`. Why: Safer.
* **Subscriptions.** The `graphql-transport-ws` and `graphql-sse` protocols are supported. The old `graphql-ws` subprotocol and the single connection mode of graphql-sse are not. The `connection_init` timeout is 3 seconds and a ping does not extend it. Why: Scope.
* **WebSocket origin.** The GraphQL WebSocket route rejects with `403` a handshake whose `Origin` differs from `Host`. Clients that send no `Origin` pass. The WebSocket routes of the root package accept every origin, as in uvicorn and Starlette. Why: Safer.
* **Limits.** `SafeLimits()` turns on a set of limits: depth, complexity, tokens, operations for each connection, and the size of a WebSocket message. They are off by default, as in Strawberry. Why: Extension.

## gRPC and gRPC-Web { #grpc }

FastAPI has no gRPC. The comparison is with the gRPC-Web specification and with the same service served over gRPC.

* **Status.** The status is always in the trailer frame at the end of the body, even when there is no message. The HTTP status is `200`. The status is also copied to the HTTP trailer as `Grpc-Status`, for telemetry. Why: Go.
* **Text format.** A `-text` response is a series of base64 pieces, each with padding. A client decodes piece by piece and not with one `atob` for the whole body. A request body with invalid or cut-off base64 is `Internal`. Why: Go.
* **HTTP/1.1.** Client-stream and bidirectional methods give `Unimplemented` over HTTP/1.1, because `net/http` discards the unread request once the response starts. Why: Go.
* **Read deadline.** On HTTP/1.1, `grpc-timeout` also sets the read deadline of the connection, which `http.Server.ReadTimeout` can only shorten. Why: Go.
* **Metadata.** Hop-by-hop headers are removed from the incoming metadata. They and `content-length` are removed from the outgoing metadata, also for plain gRPC. Why: Safer.
* **CORS.** A gRPC-Web POST is answered before the middleware of the app, so set CORS on the app and on `grpcx.WebMiddleware`. App middleware, including authentication, does not apply to gRPC-Web. Do authentication in an interceptor or in the service. Why: Go.
* **Content types.** Only `application/grpc-web` and its `+proto`, `-text`, and `-text+proto` forms are gRPC-Web. Others, such as `+json`, get `Unimplemented`. Connect is not supported. Why: Scope.

## Additions that FastAPI does not have { #extensions }

These are not differences in behavior, but you will not find them in FastAPI. Each is off by default or does not change the answers of a FastAPI-style app.

* **Safe limits.** `SafeLimits()` sets `MaxBodySize` to 100 MiB, `MaxFormFiles` to 100, `MaxFormFields` to 1000, and `MaxFormPartSize` to 1 MiB where you have not set them. By default there is no limit, as in FastAPI.
* **Parallel dependencies.** `ParallelDependencies` and `Concurrent` resolve independent providers at the same time. The default is sequential, as in FastAPI, and the observable result is the same.
* **Background workers.** `BackgroundWorkers(n)` bounds how many response task lists run at the same time. Tasks of one response run in order.
* **Frontend.** `App.Frontend` serves a single-page app from a directory or a file system, with fallback rules.
* **Startup checks.** `Build()` reports all the errors of the definitions at once: missing providers, cycles, scope errors, and bad tags.
* **HTTP/2 and h2c.** `--http2` works for plain-text connections with prior knowledge, which uvicorn does not do.
* **Redacted secrets.** Credential types write `[REDACTED]` to logs.

See also the [matrix](matrix.md) for the status of each page, and the [release notes](../release-notes.md) for the differences that changed between versions.
