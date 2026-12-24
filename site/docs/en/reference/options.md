# Options

Options are the keyword arguments of FastAPI. `fastapi.New`, `fastapi.NewRouter`, `(*fastapi.App).IncludeRouter`, and the route registration functions all take options. This page lists every option with its type, its default, what it does, and the FastAPI argument it replaces.

## Option levels { #option-levels }

FastAPI accepts the same keyword argument in several places: `FastAPI()`, `APIRouter()`, `include_router()`, and the decorators that register a route. FastAPI Go gives each place its own option interface, so an option that does not fit a place is a compile error, not a silent no-op.

| Level | Where you pass options | Interface | FastAPI |
|---|---|---|---|
| App | `fastapi.New(opts...)` | `fastapi.AppOption` | `FastAPI(...)` |
| Router | `fastapi.NewRouter(opts...)` | `fastapi.RouterOption` | `APIRouter(...)` |
| Include | `app.IncludeRouter(router, opts...)` | `fastapi.IncludeOption` | `include_router(...)` |
| Route | `fastapi.Get(app, path, handler, opts...)` and the other registration functions | `fastapi.RouteOption` | `@app.get(...)`, `add_api_route(...)` |

An option that is valid at several levels is one value that implements several interfaces. These interface names show up in the tables below:

| Type | Accepted at |
|---|---|
| `fastapi.Option` | App, router, include, and route. |
| `fastapi.GroupOption` | Router and include. |
| `fastapi.DocOption` | App and route. |
| `fastapi.LifespanOption` | App and router. |
| `fastapi.AppOption` | App only. |
| `fastapi.RouteOption` | Route only. |

The interfaces are sealed. You cannot write an option of your own.

Boolean options take a `bool`: `fastapi.Deprecated(true)`, `fastapi.Debug(cfg.Debug)`. A configuration value can go straight in.

## Options for every level { #options-for-every-level }

These options have the type `fastapi.Option`. You can set them on the app, on a router, on one include, and on one route. How the levels combine is described in [How levels combine](#how-levels-combine).

| Option | Argument | Default | Meaning | FastAPI |
|---|---|---|---|---|
| `fastapi.Tags(tags ...string)` | OpenAPI tags. | None. | Tags for the operations. On the app, it applies the tags to every route, which is an extension. | `tags=` |
| `fastapi.Dependencies(deps ...fastapi.Dependency)` | `fastapi.Dep[T]()` and `fastapi.Security[T](scopes...)` values. | None. | Dependencies that run for their side effects. Their values are not given to the handler. | `dependencies=[Depends(...)]` |
| `fastapi.Responses(m map[string]fastapi.ResponseSpec)` | A map from `"404"`, `"4XX"`, or `"default"` to a `ResponseSpec`. | None. | Extra responses for OpenAPI. | `responses=` |
| `fastapi.Callbacks(routers ...*fastapi.APIRouter)` | Routers whose routes describe the callbacks. | None. | OpenAPI callbacks. | `callbacks=` |
| `fastapi.Deprecated(bool)` | Boolean. | Not deprecated. | Marks operations as deprecated. | `deprecated=` |
| `fastapi.IncludeInSchema(bool)` | Boolean. | `true`. | Whether operations appear in OpenAPI. | `include_in_schema=` |
| `fastapi.StrictContentType(bool)` | Boolean. | `true`. | When `true`, a body without a `Content-Type` header is not read as JSON. | `strict_content_type=` |
| `fastapi.MaxBodySize(n int64)` | Bytes. | No limit. | The largest request body. `0` allows only an empty body. | `max_body_size=` |
| `fastapi.MaxFormFields(n int)` | A count. | 1000. | The most form fields that are not files. | `form_limits={"max_fields": n}` |
| `fastapi.MaxFormFiles(n int)` | A count. | 1000. | The most uploaded files. | `form_limits={"max_files": n}` |
| `fastapi.MaxFormPartSize(n int64)` | Bytes. | 1 MiB. | The largest text part of a form. It does not apply to files. | `form_limits={"max_part_size": n}` |
| `fastapi.ResponseClass[R]()` | A response class type. | The JSON response class. | How a result that is not a response is written, and the media type that OpenAPI documents. | `response_class=`, `default_response_class=` |
| `fastapi.GenerateUniqueID(fn func(fastapi.RouteContext) string)` | A function. | FastAPI's rule for `operationId`. | Replaces the `operationId` generator. | `generate_unique_id_function=` |
| `fastapi.ParallelDependencies(bool)` | Boolean. | `false`. | Resolves independent dependencies at the same time. | None. An extension. |

See [Request body limits](../advanced/request-body-limits.md) for the body and form limits, and [Dependencies](../tutorial/dependencies/index.md) for `Dependencies`.

## Options for routers and includes { #router-options }

| Option | Type | Argument | Meaning | FastAPI |
|---|---|---|---|---|
| `fastapi.Prefix(prefix string)` | `fastapi.GroupOption` | A path that starts with `/` and does not end with `/`. | The path prefix of every route in the router. A wrong prefix is a definition error. | `prefix=` |
| `fastapi.Lifespan(fn fastapi.LifespanFunc)` | `fastapi.LifespanOption` | `func(ctx, app) (State, ShutdownFunc, error)`. | Code that runs at startup and shutdown. It works on the app and on a router. | `lifespan=` |

A router also takes all the options of the previous section. An include takes `Prefix` and those options, too.

## Options for the app and routes { #doc-options }

These two options have the type `fastapi.DocOption`. On the app they set the OpenAPI `info`. On a route they set the operation.

| Option | Default | Meaning | FastAPI |
|---|---|---|---|
| `fastapi.Summary(s string)` | On a route, derived from the route name (`read_item` becomes `Read Item`). | The summary. | `summary=` |
| `fastapi.Description(s string)` | None. Go has no docstring, so a route has no implicit description. | The description. On a route, it stops at the first form feed (`\f`). | `description=` |

## App options { #app-options }

These options have the type `fastapi.AppOption`. They go to `fastapi.New`.

| Option | Argument | Default | Meaning | FastAPI |
|---|---|---|---|---|
| `fastapi.Title(s string)` | Text. | `FastAPI` | The OpenAPI `info.title`. | `title=` |
| `fastapi.Version(s string)` | Text. | `0.1.0` | The OpenAPI `info.version`. | `version=` |
| `fastapi.TermsOfService(url string)` | A URL. | None. | The OpenAPI `info.termsOfService`. | `terms_of_service=` |
| `fastapi.Contact(c openapi.Contact)` | A contact. | None. | The OpenAPI `info.contact`. | `contact=` |
| `fastapi.License(l openapi.License)` | A license. | None. | The OpenAPI `info.license`. | `license_info=` |
| `fastapi.Servers(servers ...openapi.Server)` | Servers. | None. | The OpenAPI `servers`. Repeated calls add to the list. | `servers=` |
| `fastapi.OpenAPITags(tags ...openapi.Tag)` | Tag metadata. | None. | The OpenAPI `tags`, in the given order. Repeated calls add to the list. | `openapi_tags=` |
| `fastapi.OpenAPIExternalDocs(d openapi.ExternalDocumentation)` | A link. | None. | The OpenAPI `externalDocs`. | `openapi_external_docs=` |
| `fastapi.OpenAPIURL(path string)` | A path. | `/openapi.json` | The path of the OpenAPI document. An empty string turns off the document and the docs pages. | `openapi_url=` |
| `fastapi.DocsURL(path string)` | A path. | `/docs` | The path of Swagger UI. An empty string turns it off. | `docs_url=` |
| `fastapi.RedocURL(path string)` | A path. | `/redoc` | The path of ReDoc. An empty string turns it off. | `redoc_url=` |
| `fastapi.SwaggerUIOAuth2RedirectURL(path string)` | A path. | `/docs/oauth2-redirect` | The path of the OAuth2 redirect page. An empty string turns it off. | `swagger_ui_oauth2_redirect_url=` |
| `fastapi.SwaggerUIInitOAuth(m map[string]any)` | A map. | None. | Settings that Swagger UI passes to `initOAuth`. | `swagger_ui_init_oauth=` |
| `fastapi.SwaggerUIParameters(m map[string]any)` | A map. | `fastapi.SwaggerUIDefaultParameters()` | Swagger UI parameters, merged over the defaults. | `swagger_ui_parameters=` |
| `fastapi.RootPathInServers(bool)` | Boolean. | `true` | Add the root path of the request to the OpenAPI `servers`. | `root_path_in_servers=` |
| `fastapi.SeparateInputOutputSchemas(bool)` | Boolean. | `true` | Make separate `-Input` and `-Output` schemas where the input and the output schema differ. | `separate_input_output_schemas=` |
| `fastapi.RedirectSlashes(bool)` | Boolean. | `true` | The 307 redirect between `/path` and `/path/`. | `redirect_slashes=` |
| `fastapi.Debug(bool)` | Boolean. | `false`, or `true` when the environment variable `FASTAPI_GO_DEBUG` is a true value. | Shows a traceback page for an unhandled error, shows a failed `Build` to the client, and logs the route table at startup. For development only. | `debug=` |
| `fastapi.Webhooks(r *fastapi.APIRouter)` | A router. | The app makes its own. | The router whose routes are the OpenAPI webhooks. | `webhooks=` |
| `fastapi.BackgroundWorkers(n int)` | A count. | No limit. | The most background task lists that run at the same time. | None. An extension. |
| `fastapi.SafeLimits()` | None. | Not set. | Sets a body limit of 100 MiB, 100 files, 1000 fields, and 1 MiB per text part, for every limit that the app does not set itself. | None. An extension. |
| `fastapi.Telemetry(inst fastapi.Instrumentation)` | An instrumentation. | None. | Observes requests. The [telemetry package](telemetry.md) provides one. | None. An extension. |

A few notes:

- The root path of a proxy is not an app option. The server provides it (`uvicorn.Config.RootPath`, the `--root-path` flag), and so does a mount prefix. See [Behind a proxy](../advanced/behind-a-proxy.md).
- `fastapi.DocsURL("")` also turns off the OAuth2 redirect page. `fastapi.OpenAPIURL("")` turns off the document and all the docs pages.
- `on_startup`, `on_shutdown`, `on_event`, and `routes=` have no option. `fastapi.Lifespan` and the registration functions replace them.

## Route options { #route-options }

These options have the type `fastapi.RouteOption`. They go after the handler in a registration function.

| Option | Argument | Default | Meaning | FastAPI |
|---|---|---|---|---|
| `fastapi.Name(name string)` | Text. | Derived from the handler function name (`readItem` becomes `read_item`). | The route name, used for URL building and for the default summary and `operationId`. A closure needs a name: without it, `Build` reports an error. | `name=` |
| `fastapi.OperationID(id string)` | Text. | Generated. | The OpenAPI `operationId`. | `operation_id=` |
| `fastapi.Status(code int)` | A status code. | The default of the response class, 200 for JSON. | The status code of a successful response. Use the `net/http` constants, such as `http.StatusCreated`. | `status_code=` |
| `fastapi.ResponseDescription(s string)` | Text. | `Successful Response` | The description of the success response in OpenAPI. | `response_description=` |
| `fastapi.OpenAPIExtra(m map[string]any)` | A map. | None. | Merged into the OpenAPI operation. Maps merge deeply, lists are joined, and other values replace. | `openapi_extra=` |
| `fastapi.ParameterExamples(in, name, examples)` | The location, the name, and an `*openapi.Map[*openapi.Example]`. | None. | Named examples of a parameter. | `openapi_examples=` of `Query()` and the others |
| `fastapi.BodyExamples(examples)` | An `*openapi.Map[*openapi.Example]`. | None. | Named examples of the body. They show only when the body is one field. | `openapi_examples=` of `Body()` |
| `fastapi.ResponseModel[T]()` | A type. | The `Out` type of the handler. | The response model, when it differs from `Out`. The result is checked and filtered through it. | `response_model=` |
| `fastapi.ResponseModelInclude(fields ...string)` | JSON names. A nested name is written `owner.name`. | None. | Keep only these fields. | `response_model_include=` |
| `fastapi.ResponseModelExclude(fields ...string)` | JSON names. | None. | Drop these fields. | `response_model_exclude=` |
| `fastapi.ResponseModelExcludeUnset(bool)` | Boolean. | `false` | Drop fields that were never set. It tracks only `schema.Opt[T]` members. | `response_model_exclude_unset=` |
| `fastapi.ResponseModelExcludeDefaults(bool)` | Boolean. | `false` | Drop fields that equal their default. | `response_model_exclude_defaults=` |
| `fastapi.ResponseModelExcludeNone(bool)` | Boolean. | `false` | Drop fields that are null. | `response_model_exclude_none=` |

`fastapi.WebSocketRoute` accepts only `Name` and `Dependencies`. `Mount` and `Host` accept only `Name`, and `AddRoute` accepts only `Name`, `IncludeInSchema`, and `MaxBodySize`. Any other option there panics when you register the route. See [Response model](../tutorial/response-model.md) for the `ResponseModel` options.

Route options go after the handler. This route has a name and a status:

{* examples/path-operation-configuration/main.go region[tutorial001] hl[3] *}

## How levels combine { #how-levels-combine }

When the same option is set at several levels, the framework combines the values as FastAPI does. In the list, "outer" means the app, then a parent router, then the include, then the router, and "inner" means the route.

| Option | Rule |
|---|---|
| `Tags`, `Dependencies`, `Callbacks` | Concatenated, outer first. Dependencies run in that order. |
| `Responses` | Merged by key. An inner level wins on the same key, and a key keeps the position where it was first set. In one call, the keys are taken in sorted order. |
| `Deprecated` | OR. A route is deprecated if any level says so. |
| `IncludeInSchema` | AND. A route is shown only if every level shows it. |
| `ResponseClass`, `GenerateUniqueID`, `StrictContentType`, `ParallelDependencies` | The innermost level that sets it wins. |
| `MaxBodySize` | The innermost level that sets it wins. A mounted app inherits the limit of its parent. |
| `MaxFormFields`, `MaxFormFiles`, `MaxFormPartSize` | Each one on its own, the innermost wins. |
| `Prefix` | Prefixes are joined, outer first. |

## Other options { #other-options }

Some functions take an option type of their own. They are listed here so that you can find them.

| Option | Type | Used by | Meaning |
|---|---|---|---|
| `fastapi.ProvideScope(s)` | `fastapi.ProvideOption` | `fastapi.Provide` | The default scope of a provider: `fastapi.ScopeFunction`, `fastapi.ScopeRequest`, or `fastapi.ScopeLifespan`. |
| `fastapi.ProvideMaxConcurrency(n)` | `fastapi.ProvideOption` | `fastapi.Provide` | At most `n` executions of the provider at the same time. |
| `fastapi.Concurrent(bool)` | `fastapi.ProvideOption` | `fastapi.Provide` | Allow the provider to run at the same time as its siblings. |
| `fastapi.UseCache(bool)` | `fastapi.DepOption` | `fastapi.Dep` | Whether the value is shared within the request. The default is `true`; `fastapi.UseCache(false)` is the `nocache` tag option. |
| `fastapi.DepScope(s)` | `fastapi.DepOption` | `fastapi.Dep` | The same as the `scope=` tag option. |
| `fastapi.DepMaxConcurrency(n)` | `fastapi.DepOption` | `fastapi.Dep` | The same as the `max_concurrency=` tag option. |
| `fastapi.WithFrontendFallback(f)` | `fastapi.FrontendOption` | `(*fastapi.App).Frontend` | What to serve for an unknown path of a single-page app. |
| `fastapi.WithFrontendCheckDir(bool)` | `fastapi.FrontendOption` | `(*fastapi.App).Frontend` | Whether to check that the directory exists. |
| `fastapi.AcceptSubprotocol(p)`, `fastapi.AcceptHeaders(h)`, `fastapi.AcceptConfig(cfg)` | `fastapi.AcceptOption` | `(*fastapi.WebSocket).Accept` | The subprotocol, the headers, and the settings of an accepted WebSocket. |
| `fastapi.CookieHTTPOnly`, `fastapi.CookieSecure`, `fastapi.CookieSameSite`, `fastapi.CookiePartitioned` | `fastapi.CookieOption` | `(*fastapi.Response).DeleteCookie` and the other response classes | The attributes of a cookie that is deleted. |
| `fastapi.UploadSpoolDir(dir)`, `fastapi.UploadSpoolMax(n)` | `fastapi.UploadFileOption` | `fastapi.NewUploadFile` | Where and after how many bytes an upload moves to a temporary file. |

The options of the other packages are on their pages: [middleware](middleware.md), [staticfiles](staticfiles.md), [templating](templating.md), [fastapitest](fastapitest.md), [settings](settings.md), [uvicorn](uvicorn.md), [graphql](graphql.md), [grpcx](grpcx.md), and [telemetry](telemetry.md).
