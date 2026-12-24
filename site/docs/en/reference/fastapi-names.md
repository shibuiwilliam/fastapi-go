# FastAPI Names in FastAPI Go

This page maps the public names of FastAPI, Starlette, Pydantic, and uvicorn to the names of FastAPI Go. Look up a name that you know, and find the one to use. Names that FastAPI Go does not have are listed too, with the reason or a link.

Most of the work that `Query()`, `Path()`, `Body()`, and `Field()` do is written in struct tags, so you will see the word "tag" in many rows. See [Struct tags](struct-tags.md) for the tags and [Options](options.md) for the keyword arguments.

## Application and routing { #application-and-routing }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `FastAPI(...)` | `fastapi.New(opts...)` | The arguments are options. See [App options](options.md#app-options). |
| `APIRouter(...)` | `fastapi.NewRouter(opts...)` | The type is `fastapi.APIRouter`. |
| `@app.get(path)`, `@router.get(path)` | `fastapi.Get(app, path, handler, opts...)` | A function, not a call on the app. The first argument is an `*fastapi.App` or an `*fastapi.APIRouter`. |
| `@app.post`, `put`, `patch`, `delete`, `head`, `options`, `trace` | `fastapi.Post`, `fastapi.Put`, `fastapi.Patch`, `fastapi.Delete`, `fastapi.Head`, `fastapi.Options`, `fastapi.Trace` | |
| `app.add_api_route(path, f, methods=[...])` | `fastapi.APIRoute(app, path, methods, handler, opts...)` | One route for several methods. |
| `@app.websocket(path)`, `add_api_websocket_route` | `fastapi.WebSocketRoute(app, path, handler, opts...)` | The handler gets the `*fastapi.WebSocket`. |
| `app.include_router(router, prefix=...)` | `(*fastapi.App).IncludeRouter(router, opts...)` | The prefix is the option `fastapi.Prefix`. |
| `router.include_router(child)` | `(*fastapi.APIRouter).IncludeRouter(child, opts...)` | |
| `app.mount(path, other_app)` | `(*fastapi.App).Mount(path, handler, opts...)` | `handler` is any `http.Handler`. See [Mounting an `http.Handler`](../advanced/wsgi.md). |
| `Host(...)` of Starlette | `(*fastapi.App).Host(pattern, handler, opts...)` | |
| `app.frontend(...)` | `(*fastapi.App).Frontend(path, source, opts...)` | The source is `fastapi.FrontendDir` or `fastapi.FrontendFS`. |
| `app.add_middleware(M, ...)` | `(*fastapi.App).AddMiddleware(middleware)` | Any `func(http.Handler) http.Handler`. |
| `@app.middleware("http")` | `fastapi.HTTPMiddleware(fn)` | Give the result to `AddMiddleware`. |
| `@app.exception_handler(E)` | `fastapi.ExceptionHandler[E](app, h)` | See [Errors](errors.md#handling-errors). |
| `@app.exception_handler(404)` | `fastapi.StatusExceptionHandler(app, 404, h)` | |
| `app.state` | `(*fastapi.App).State()` | |
| `app.routes` | `(*fastapi.App).Routes()` | An iterator of `fastapi.RouteContext`. |
| `app.url_path_for(name, **params)` | `(*fastapi.App).URLPathFor(name, params)` | |
| `app.webhooks`, `webhooks=` | `(*fastapi.App).Webhooks()`, `fastapi.Webhooks` | |
| `app.openapi()` | `(*fastapi.App).OpenAPI()`, `(*fastapi.App).OpenAPIJSON()` | |
| `get_openapi(...)` | `(*fastapi.App).GenerateOpenAPI()` | |
| `app.openapi = custom_openapi` | `(*fastapi.App).SetOpenAPIFunc(fn)` | |
| `app.debug` | `(*fastapi.App).Debug()`, `fastapi.Debug` | |
| `lifespan=` | `fastapi.Lifespan(fn)` | On the app and on a router. |
| `RouteContext` | `fastapi.RouteContext` | The merged view of one route. |
| (no counterpart) | `(*fastapi.App).Build()` | Compiles the app and reports every definition error. It runs by itself when needed. |

## Parameters and models { #parameters-and-models }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `Query()`, `Path()`, `Header()`, `Cookie()` | The tags `query`, `path`, `header`, and `cookie` | See [Source tags](struct-tags.md#source-tags). |
| `Body()`, `Form()`, `File()` | The tags `body`, `form`, and `file` | |
| `Query(ge=1)`, `Field(max_length=5)` | `ge:"1"`, `max_length:"5"` | See [Constraint tags](struct-tags.md#constraint-tags). |
| `Query(alias="item-query")` | `query:"item-query"` | The name in the tag is the alias. |
| `Query(default=5)`, `= 5` | `default:"5"` | |
| `Query(include_in_schema=False)` | `hidden:""` | |
| `Query(openapi_examples=...)` | `fastapi.ParameterExamples`, `fastapi.BodyExamples` | Route options. |
| `Body(embed=True)` | `body:"name,embed"` | |
| `Depends(f)` | `fastapi.Provide(app, f)` and a field with `depends:""` | See [Dependencies](#dependencies). |
| `Security(f, scopes=[...])` | A field with `security:"scope1 scope2"` | |
| `Annotated[int, Query()]` aliases | A named type, such as `type ItemID int` | |
| `class Item(BaseModel)` | A struct | |
| `model_config = ConfigDict(extra="forbid")` | A field `_ struct{}` with the tag `extra:"forbid"` | See [Model settings](struct-tags.md#model-settings). |
| `@field_validator`, `@model_validator`, `AfterValidator` | A `Validate() error` method (the interface `schema.Validator`) | A `*schema.CustomError` sets the type and message. |
| `Optional[int] = None` | `*int` | |
| "Unset, null, or a value" (`model_fields_set`) | `fastapi.Opt[T]`, `fastapi.FieldsSet` | |
| `item.model_copy(update=patch.model_dump(exclude_unset=True))` | `fastapi.ApplyPatch(&stored, patch)` | `fastapi.ApplyPatchFrom` copies by name between two types. |
| `Union[A, B]` | `fastapi.Union2[A, B]` to `fastapi.Union8` | |
| `Literal["a", "b"]` | The tag `enum:"a,b"` | |
| `Enum` | A named type that implements `schema.Enum` | |
| `set[T]` | `fastapi.Set[T]` | |
| `EmailStr` | `fastapi.Email` | |
| `HttpUrl`, `AnyUrl` | `fastapi.HTTPURL`, `fastapi.AnyURL` | |
| `date`, `time` | `fastapi.Date`, `fastapi.TimeOfDay` | `time.Time` and `time.Duration` work too. |
| `SecretStr` | `settings.Secret` | |
| `TypeAdapter(T)` | `schema.TypeAdapter[T]` | |
| `model_dump_json()` | `schema.DumpJSON(v)` | |
| `model_json_schema()` | `schema.JSONSchema(t, mode)` | |
| `ValidationError` | `*schema.ValidationError` | |
| `PydanticCustomError` | `*schema.CustomError` | |
| `jsonable_encoder(obj)` | `fastapi.JSONableEncoder(obj)` | |

## Dependencies { #dependencies }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `Depends(get_db)` | `fastapi.Provide(app, getDB)` | The provider is found by the type that it returns. |
| `Depends(get_db)` with `yield` | `fastapi.ProvideWithCleanup(app, getDB)` | The provider returns a `fastapi.Cleanup` function. |
| A class as a dependency | A struct with `depends` or source tags | It needs no registration. |
| A constant as a dependency | `fastapi.ProvideValue(app, v)` | |
| `dependencies=[Depends(f)]` | `fastapi.Dependencies(fastapi.Dep[T]())` | |
| `Security(f, scopes=[...])` in `dependencies=` | `fastapi.Security[T](scopes...)` | |
| `Depends(f, use_cache=False)` | `depends:"nocache"`, `fastapi.UseCache(false)` | |
| `Depends(f, scope="function")` | `depends:"scope=function"`, `fastapi.DepScope`, `fastapi.ProvideScope` | |
| `Depends(f, max_concurrency=n)` | `depends:"max_concurrency=n"`, `fastapi.ProvideMaxConcurrency` | |
| `app.dependency_overrides[f] = g` | `fastapi.Override[T](app, g)` | Also `fastapi.OverrideValue` and `fastapi.OverrideWithCleanup`. |
| `app.dependency_overrides.clear()` | `(*fastapi.App).ClearOverrides()` | `fastapi.ClearOverride[T]` removes one. |
| `SecurityScopes` | `fastapi.SecurityScopes` | An injected field type. |
| `BackgroundTasks` | `*fastapi.BackgroundTasks` | An injected field type. |

## Request and WebSocket { #request-and-websocket }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `Request` | `*fastapi.Request` | An injected field type. |
| `HTTPConnection` | `fastapi.HTTPConnection` | An interface that `*fastapi.Request` and `*fastapi.WebSocket` implement. |
| `request.url`, `request.base_url` | `(*fastapi.Request).AbsoluteURL()`, `(*fastapi.Request).BaseURL()` | |
| `request.headers`, `request.query_params` | `(*fastapi.Request).Headers()`, `(*fastapi.Request).QueryParams()` | |
| `request.path_params`, `request.cookies` | `(*fastapi.Request).PathParams()`, `(*fastapi.Request).CookieMap()` | |
| `request.client`, `request.state`, `request.app` | `(*fastapi.Request).Client()`, `(*fastapi.Request).State()`, `(*fastapi.Request).App()` | |
| `request.url_for(name, **params)` | `(*fastapi.Request).URLFor(name, params)` | |
| `await request.body()` | `(*fastapi.Request).BodyBytes()` | |
| `await request.json()` | `(*fastapi.Request).JSON(&v)` | |
| `await request.form()` | `(*fastapi.Request).FormData()` | |
| `request.stream()` | `(*fastapi.Request).Stream()` | |
| `await request.is_disconnected()` | `(*fastapi.Request).IsDisconnected()` | |
| `request.scope`, `request.receive`, `request.send` | `(*fastapi.Request).HTTPRequest()` | The `*http.Request`. There is no ASGI scope. |
| `request.session` | `middleware.SessionOf(r)` | |
| `request.user`, `request.auth` | `middleware.UserOf(r)`, `middleware.AuthOf(r)` | |
| `UploadFile` | `*fastapi.UploadFile` | |
| `file.filename`, `file.size`, `file.headers` | The fields `Filename`, `Size`, and `Header` | |
| `file.content_type` | `(*fastapi.UploadFile).ContentType()` | |
| `await file.read()` | `(*fastapi.UploadFile).Read(p)`, `(*fastapi.UploadFile).ReadAll()` | |
| `file.write`, `file.seek`, `file.close` | `(*fastapi.UploadFile).Write`, `Seek`, `Close` | |
| `Headers`, `QueryParams`, `FormData`, `URL`, `State`, `Address` | `fastapi.Headers`, `fastapi.QueryParams`, `fastapi.FormData`, `fastapi.URL`, `fastapi.State`, `fastapi.Address` | |
| `WebSocket` | `*fastapi.WebSocket` | |
| `websocket.accept()` | `(*fastapi.WebSocket).Accept(ctx, opts...)` | |
| `websocket.receive_text()`, `receive_bytes()` | `(*fastapi.WebSocket).ReceiveText(ctx)`, `ReceiveBytes(ctx)` | |
| `websocket.receive_json()` | `(*fastapi.WebSocket).ReceiveJSON(ctx, &v)` | |
| `websocket.iter_text()`, `iter_bytes()`, `iter_json()` | `(*fastapi.WebSocket).IterText(ctx)`, `IterBytes(ctx)`, `IterJSON(ctx)` | Iterators for a `for range` loop. `fastapi.IterJSON[T]` decodes into a type. |
| `websocket.send_text()`, `send_bytes()`, `send_json()` | `(*fastapi.WebSocket).SendText`, `SendBytes`, `SendJSON` | |
| `websocket.close(code)` | `(*fastapi.WebSocket).Close(ctx, code, reason)` | |
| `websocket.client_state`, `application_state` | `(*fastapi.WebSocket).ClientState()`, `ApplicationState()` | The type is `fastapi.WebSocketState`. |
| `WebSocketDisconnect` | `*fastapi.WebSocketDisconnect` | |
| `WebSocketException` | `*fastapi.WebSocketException` | |

## Responses { #responses }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `Response(content, status_code, media_type)` | `fastapi.NewResponse(status, content, mediaType)` | |
| `JSONResponse(content, status_code)` | `fastapi.NewJSONResponse(status, content)` | |
| `HTMLResponse`, `PlainTextResponse` | `fastapi.NewHTMLResponse(status, content)`, `fastapi.NewPlainTextResponse(status, content)` | |
| `RedirectResponse(url)` | `fastapi.NewRedirectResponse(url)` | |
| `FileResponse(path)` | `fastapi.NewFileResponse(path)`, `fastapi.NewFileResponseFS(fsys, name)` | |
| `StreamingResponse(gen)` | `fastapi.NewStreamingResponse(seq, mediaType)` | The content is an `iter.Seq2[[]byte, error]`. |
| `EventSourceResponse`, `ServerSentEvent` | `fastapi.EventSourceResponse`, `fastapi.ServerSentEvent` | |
| `response_class=...` | `fastapi.ResponseClass[R]()` | A route option. |
| `response.set_cookie(...)` | `(*fastapi.Response).SetCookie(cookie)` | The cookie is an `*http.Cookie`. |
| `response.delete_cookie(...)` | `(*fastapi.Response).DeleteCookie(name, path, domain, opts...)` | |
| `response.headers[...] = ...` | `Headers` of `*fastapi.Response` | |
| `status.HTTP_201_CREATED` | `http.StatusCreated` | The constants of `net/http`. |
| `BackgroundTasks.add_task(f, ...)` | `(*fastapi.BackgroundTasks).AddTask(fn)` | The function is `func(ctx context.Context) error`. |
| `HTTPException(status, detail, headers)` | `fastapi.NewHTTPException(status, detail)` | A handler returns it as an `error`. |
| `RequestValidationError` | `*fastapi.RequestValidationError` | See [Errors](errors.md). |

## OpenAPI and docs { #openapi-and-docs }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `response_model=` | `fastapi.ResponseModel[T]()`, or the `Out` type of the handler | |
| `response_model_include`, `_exclude` | `fastapi.ResponseModelInclude`, `fastapi.ResponseModelExclude` | |
| `response_model_exclude_unset`, `_defaults`, `_none` | `fastapi.ResponseModelExcludeUnset`, `fastapi.ResponseModelExcludeDefaults`, `fastapi.ResponseModelExcludeNone` | |
| `status_code=` | `fastapi.Status(code)` | |
| `tags=`, `summary=`, `description=` | `fastapi.Tags`, `fastapi.Summary`, `fastapi.Description` | |
| `responses=` | `fastapi.Responses(map)` | The value type is `fastapi.ResponseSpec`. |
| `deprecated=`, `include_in_schema=` | `fastapi.Deprecated`, `fastapi.IncludeInSchema` | |
| `operation_id=`, `name=` | `fastapi.OperationID`, `fastapi.Name` | |
| `openapi_extra=` | `fastapi.OpenAPIExtra(map)` | |
| `generate_unique_id_function=` | `fastapi.GenerateUniqueID(fn)` | |
| `callbacks=` | `fastapi.Callbacks(routers...)` | |
| `get_swagger_ui_html(...)` | `fastapi.SwaggerUIHTML(config)` | |
| `get_redoc_html(...)` | `fastapi.ReDocHTML(config)` | |
| `get_swagger_ui_oauth2_redirect_html()` | `fastapi.SwaggerUIOAuth2RedirectHTML()` | |
| `swagger_ui_default_parameters` | `fastapi.SwaggerUIDefaultParameters()` | |
| `fastapi.openapi.models` | Package `openapi` | For example `openapi.Document` and `openapi.Info`. |

## Security { #security }

| FastAPI | FastAPI Go | Notes |
|---|---|---|
| `APIKeyHeader`, `APIKeyQuery`, `APIKeyCookie` | `security.APIKeyHeader[T]`, `security.APIKeyQuery[T]`, `security.APIKeyCookie[T]` | Register with `fastapi.ProvideSecurity`. |
| `HTTPBasic`, `HTTPBasicCredentials` | `security.HTTPBasic`, `security.HTTPBasicCredentials` | |
| `HTTPBearer`, `HTTPDigest` | `security.HTTPBearer[T]`, `security.HTTPDigest[T]` | `security.DefaultHTTPBearer` uses `security.HTTPAuthorizationCredentials`. |
| `HTTPAuthorizationCredentials` | `security.HTTPAuthorizationCredentials` | |
| `OAuth2` | `security.OAuth2[T]` | |
| `OAuth2PasswordBearer` | `security.OAuth2PasswordBearer[T]` | |
| `OAuth2AuthorizationCodeBearer` | `security.OAuth2AuthorizationCodeBearer[T]` | |
| `OAuth2PasswordRequestForm`, `OAuth2PasswordRequestFormStrict` | `security.OAuth2PasswordRequestForm`, `security.OAuth2PasswordRequestFormStrict` | A field of this type with the tag `depends:""` reads the login form. |
| `OpenIdConnect` | `security.OpenIDConnect[T]` | |
| `get_authorization_scheme_param` | `security.GetAuthorizationSchemeParam` | |
| `auto_error=False` | The field `DisableAutoError` | |

## Middleware, static files, templates, and tests { #middleware-static-files-templates-and-tests }

| FastAPI or Starlette | FastAPI Go | Notes |
|---|---|---|
| `CORSMiddleware` | `middleware.CORS(opts...)` | Options such as `middleware.CORSAllowOrigins`. |
| `GZipMiddleware` | `middleware.GZip(opts...)` | |
| `HTTPSRedirectMiddleware` | `middleware.HTTPSRedirect()` | |
| `TrustedHostMiddleware` | `middleware.TrustedHost(hosts, opts...)` | |
| `SessionMiddleware` | `middleware.SessionMiddleware(secret, opts...)` | |
| `AuthenticationMiddleware`, `requires` | `middleware.AuthenticationMiddleware(backend, opts...)`, `middleware.Requires(scopes)` | |
| `ProxyHeadersMiddleware` | `middleware.ProxyHeaders(opts...)` | |
| `WSGIMiddleware` | `(*fastapi.App).Mount(path, handler)` | Go has no WSGI. Mount any `http.Handler`. |
| `StaticFiles(directory=...)` | `staticfiles.New(staticfiles.Dir(dir), opts...)` | Mount it with `(*fastapi.App).Mount`. |
| `Jinja2Templates(directory=...)` | `templating.NewDir(dir, opts...)` | It uses `html/template`. |
| `templates.TemplateResponse(request, name, context)` | `(*templating.Templates).TemplateResponse(r, name, data, opts...)` | |
| `TestClient(app)` | `fastapitest.New(t, app)` | |
| `client.get(...)`, `post`, `put`, `delete` | `(*fastapitest.Client).Get`, `Post`, `Put`, `Delete` | |
| `client.websocket_connect(path)` | `(*fastapitest.Client).WebSocketConnect(path)` | |
| `with TestClient(app) as client` (runs the lifespan) | `fastapitest.WithLifespan()` | |
| `TestClient(raise_server_exceptions=...)` | `fastapitest.RaiseServerExceptions(bool)` | |
| `client.get(..., params=, headers=, cookies=, auth=)` | `fastapitest.Query`, `fastapitest.Header`, `fastapitest.Cookie`, `fastapitest.BasicAuth` | |
| `client.post(..., json=, data=, files=)` | `fastapitest.JSON`, `fastapitest.Form`, `fastapitest.File` | |

## Settings { #settings }

| FastAPI, Starlette, or pydantic-settings | FastAPI Go | Notes |
|---|---|---|
| `BaseSettings` | `settings.Load[T](opts...)` | `settings.Must[T]` panics instead of returning the error. |
| `SettingsConfigDict(env_file=".env")` | `settings.EnvFile(paths...)` | |
| `env_prefix` | `settings.Prefix(p)` | |
| `env_nested_delimiter` | `settings.NestedDelimiter(d)` | |
| `Field(validation_alias="NAME")` | The tag `env:"NAME"` | |
| `@lru_cache def get_settings()` | `sync.OnceValues` around `settings.Load` | |
| Starlette `Config`, `Secret` | `settings.Load`, `settings.Secret` | |

## Server { #server }

| uvicorn | FastAPI Go | Notes |
|---|---|---|
| `uvicorn.run(app, host=, port=)` | `uvicorn.Run(handler, uvicorn.Config{Host: ..., Port: ...})` | |
| `uvicorn main:app --port 80` | `uvicorn.Main(handler)`, then `go run . --port 80` | `uvicorn.ParseFlags` reads the flags of uvicorn. |
| `uvicorn.Config(...)` | `uvicorn.Config` | A struct. The zero value is the default of uvicorn. |
| `uvicorn.Server(config)`, `server.serve()` | `uvicorn.NewServer(handler, config)`, `(*uvicorn.Server).Serve(ctx)` | Cancel the context for a graceful shutdown. |
| `server.force_exit` | `(*uvicorn.Server).ForceExit()` | |
| `--reload` | `uvicorn.Reload(config, target)`, or `fastapi-go dev` | |
| `--workers` | `uvicorn.Config.Workers` | |
| `fastapi dev`, `fastapi run` | `fastapi-go dev`, `fastapi-go run` | See [CLI](../cli/index.md). |

## Names without a counterpart { #names-without-a-counterpart }

| FastAPI or Starlette | In FastAPI Go |
|---|---|
| `async def` and `def` handlers, `run_in_threadpool` | There is one kind of handler. Each request runs in its own goroutine. See [Concurrency](../learn/concurrency.md). |
| `@app.on_event("startup")`, `on_startup`, `on_shutdown` | Not provided, because FastAPI deprecated them. Use `fastapi.Lifespan`. |
| `routes=` of `FastAPI()` | Not provided, because FastAPI deprecated it. Use the registration functions. |
| `ORJSONResponse`, `UJSONResponse` | Not provided, because FastAPI deprecated them. The response model is written by `schema`. |
| `Query(regex=)`, `Body(example=)` | Not provided, because FastAPI deprecated them. Use `pattern` and `examples`. |
| `root_path=` of `FastAPI()` | There is no app option. The server sets the root path (`uvicorn.Config.RootPath`). See [Behind a proxy](../advanced/behind-a-proxy.md). |
| `ContextVar`, the ASGI `scope` | `context.Context` and the `*http.Request`. |
| Pydantic v1 | Not provided. |
| `openapi_version` | Not an option. The document is always OpenAPI 3.1. |

See [Intentional differences](../compatibility/differences.md) for the reasons, and [Porting an app](../migration/porting-an-app.md) for a walk through a real app.

## Differences from FastAPI { #differences-from-fastapi }

* **A registration function takes the app.** FastAPI calls `@app.get(path)` on the app. FastAPI Go calls `fastapi.Get(app, path, handler)`, because a Go method cannot have type parameters, and the type parameters are what give the handler its input and output types.
* **Names follow Go.** Acronyms are in capitals (`HTTPException`, `OpenAPIURL`), and the methods of the request are CamelCase (`BodyBytes`, not `body`). Where a name in Python collides with a Go idiom, the Go idiom wins.
* **One name for several Python names.** The struct tags replace `Query`, `Path`, `Header`, `Cookie`, `Body`, `Form`, `File`, and `Field`, and the providers replace the dependency functions. That is why the "FastAPI Go" column has tags in many rows.

See also: [Intentional differences](../compatibility/differences.md).
