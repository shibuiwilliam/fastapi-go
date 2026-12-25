<!-- Research notes on the FastAPI core implementation
     Reference implementations: fastapi 0.168.4 @7cc661e (2026-12-22) / starlette @a82d635 (2026-12-19) / uvicorn @2a9369d (2026-12-19)
     Sources are under .ref/ (fetched with make ref). Written on 2026-12-23 by reading the source closely. When implementing, always re-check against the original source. -->

# FastAPI 0.168.4 core inventory (for FastAPI Go)

Everything below comes from reading the source at `.ref/fastapi/fastapi`. I did not modify any files. I confirmed a few behaviours by running small scripts against this exact source (Starlette 1.6.0 from the local uv cache, run offline with `python -I -B`, so no bytecode was written into the clone). Those scripts are in `(session scratchpad, not preserved)`. Tags: **[PY]** = depends on Python or Pydantic dynamism, with a Go mapping note. **[VERIFIED]** = I confirmed it at runtime.

## 0. What has changed since older FastAPI (where memory will be wrong)

- **`include_router` no longer copies routes.** It appends a lazy `_IncludedRouter` route (`routing.py:_IncludedRouter`). The effective per-route state (prefix, tags, deps and so on) is built lazily and cached against a router "routes version". Routes added to a child router *after* it is included are live. `app.routes` holds `_IncludedRouter` objects **[VERIFIED]**.
- **`Depends(scope="function"|"request"|"lifespan", max_concurrency=N)`.**
  - `scope="lifespan"` dependencies are resolved once at startup and shared across requests.
  - `max_concurrency` gives each `Depends` object its own semaphore.
- **Body limits:** `max_body_size` and `form_limits` (`max_fields`, `max_files`, `max_part_size`) can be set on the app, a router, `include_router` and a single route.
- **Streaming:** generator endpoints stream JSON Lines by default, SSE with `response_class=EventSourceResponse`, or raw chunks with any other `response_class`.
- **Native OpenTelemetry:** `FastAPI(telemetry={...})`. `opentelemetry-api>=1.44` is now a hard dependency.
- **`app.frontend(path, directory=...)`** serves an SPA/static build as low-priority routes.
- **`strict_content_type`** (default True): a body without a `Content-Type` header is not parsed as JSON.
- **Pydantic `dump_json` fast path** when a response model exists and no response class was set.
- **Deprecated or removed:** `on_event` is deprecated and the `root_path` constructor parameter is deprecated. `ORJSONResponse`/`UJSONResponse` are deprecated. Pydantic v1 is rejected (`PydanticV1NotSupportedError`). `example=` and `regex=` are deprecated.
- **OpenAPI** stays at 3.1.0. The cached schema is regenerated when routes change (`applications.py:FastAPI.openapi` compares `router._get_routes_version()`).

## 1. Public API surface

- **`fastapi`:** `FastAPI, APIRouter, BackgroundTasks, UploadFile, HTTPException, WebSocketException, Body, Cookie, Depends, File, Form, Header, Path, Query, Security, Request, Response, WebSocket, WebSocketDisconnect, status, __version__`.
- **`fastapi.responses`:** `Response, JSONResponse, HTMLResponse, PlainTextResponse, RedirectResponse, StreamingResponse, FileResponse, EventSourceResponse`, plus `UJSONResponse` and `ORJSONResponse` (both deprecated).
- **`fastapi.sse`:** `EventSourceResponse, ServerSentEvent, format_sse_event, KEEPALIVE_COMMENT` (the private `_PING_INTERVAL=15.0` can be monkeypatched).
- **`fastapi.security`:** `APIKeyQuery, APIKeyHeader, APIKeyCookie, HTTPBasic, HTTPBasicCredentials, HTTPBearer, HTTPDigest, HTTPAuthorizationCredentials, OAuth2, OAuth2PasswordBearer, OAuth2AuthorizationCodeBearer, OAuth2PasswordRequestForm, OAuth2PasswordRequestFormStrict, SecurityScopes, OpenIdConnect`. Also `security.utils.get_authorization_scheme_param` and `security.base.SecurityBase`.
- **`fastapi.exceptions`:** `HTTPException, WebSocketException, FastAPIError, DependencyScopeError, ValidationException, RequestValidationError, WebSocketRequestValidationError, ResponseValidationError, PydanticV1NotSupportedError, FastAPIDeprecationWarning, EndpointContext, RequestErrorModel, WebSocketErrorModel`.
- **`fastapi.exception_handlers`:** `http_exception_handler, request_validation_exception_handler, websocket_request_validation_exception_handler`.
- **`fastapi.encoders`:** `jsonable_encoder, ENCODERS_BY_TYPE, decimal_encoder, isoformat`.
- **`fastapi.concurrency`:** `run_in_threadpool, iterate_in_threadpool, run_until_first_complete, contextmanager_in_threadpool, asynccontextmanager`.
- **`fastapi.datastructures`:** `UploadFile, URL, Address, FormData, Headers, QueryParams, State, Default, DefaultPlaceholder`.
- **`fastapi.routing`:** `APIRouter, APIRoute, APIWebSocketRoute, Mount, request_response, websocket_session, get_request_handler, serialize_response, run_endpoint_function`. New: `RouteContext` and `iter_route_contexts`, which let integrations iterate the effective routes behind lazy includes.
- **`fastapi.params`:** `Param, Path, Query, Header, Cookie, Body, Form, File, Depends, Security, ParamTypes, Dependency`.
- **`fastapi.telemetry`:** `TelemetryConfig, TelemetryData, get_telemetry_data`.
- **`fastapi.openapi`:**
  - `utils.get_openapi`
  - `docs.get_swagger_ui_html`, `docs.get_redoc_html`, `docs.get_swagger_ui_oauth2_redirect_html`, `docs.swagger_ui_default_parameters`
  - `models.*` (OpenAPI pydantic models)
  - `constants` (`REF_PREFIX`, `METHODS_WITH_BODY`)
- **Starlette re-exports:**
  - `fastapi.requests`: `Request, HTTPConnection`
  - `fastapi.websockets`: `WebSocket, WebSocketDisconnect, WebSocketState`
  - `fastapi.middleware`: `Middleware`; plus `.cors.CORSMiddleware`, `.gzip.GZipMiddleware`, `.httpsredirect`, `.trustedhost`, `.wsgi`, and FastAPI's own `.asyncexitstack.AsyncExitStackMiddleware`
  - `fastapi.staticfiles.StaticFiles`, `fastapi.templating.Jinja2Templates`, `fastapi.testclient.TestClient`
- **Other:** `fastapi.types` (`IncEx`, `DependencyCacheKey`), `fastapi.logger.logger`, and `fastapi.cli.main`, which only delegates to `fastapi_cli`.

## 2. FastAPI and APIRouter constructors, and include merging

**`FastAPI(...)`** (`applications.py:FastAPI.__init__`):

- **Telemetry and debug:** `telemetry` (TelemetryConfig dict) and `debug`.
- **Routes:** `routes` (deprecated, inherited from Starlette).
- **OpenAPI info:** `title="FastAPI"`, `summary`, `description`, `version="0.1.0"`, `terms_of_service`, `contact`, `license_info`, `openapi_tags`, `servers`, `openapi_external_docs`.
- **Docs URLs:** `openapi_url="/openapi.json"`, `docs_url="/docs"`, `redoc_url="/redoc"`, `swagger_ui_oauth2_redirect_url="/docs/oauth2-redirect"`, `swagger_ui_init_oauth`, `swagger_ui_parameters`.
- **Route defaults:** `dependencies`, `default_response_class=Default(JSONResponse)`, `redirect_slashes=True`, `responses`, `callbacks`, `deprecated`, `include_in_schema=True`, `generate_unique_id_function`.
- **Middleware and errors:** `middleware`, `exception_handlers`.
- **Lifecycle:** `on_startup`, `on_shutdown`, `lifespan`.
- **Proxy:** `root_path` (deprecated; when set it overwrites `scope["root_path"]` in `__call__`), `root_path_in_servers=True`.
- **Webhooks:** `webhooks` (an APIRouter).
- **Schema and body handling:** `separate_input_output_schemas=True`, `strict_content_type=True`, `max_body_size=None`, `form_limits=None`.
- **Attributes set on the instance:**
  - `openapi_version="3.1.0"`, `openapi_schema` (cache), `state=State()`
  - `dependency_overrides: dict[callable, callable]`
  - `router` = `APIRouter(..., dependency_overrides_provider=self)`
  - `user_middleware`, `exception_handlers`
- If `openapi_url` is set, `title` and `version` are asserted non-empty.
- Every route-default parameter above is forwarded to `self.router`.

**`APIRouter(...)`** (`routing.py:APIRouter.__init__`):

- **Parameters:** `prefix` (must start with "/" and not end with "/"), `tags`, `dependencies`, `default_response_class`, `responses`, `callbacks`, `routes` (deprecated), `redirect_slashes`, `default` (the 404 ASGI app), `dependency_overrides_provider`, `route_class=APIRoute`, `on_startup`, `on_shutdown`, `lifespan`, `deprecated`, `include_in_schema`, `generate_unique_id_function`, `strict_content_type=Default(True)`, `max_body_size`, `form_limits`.
- **Lifespan conversion:** a `lifespan` that is an async-generator function is wrapped with `asynccontextmanager`; a sync generator gets a sync-to-async lift. With no `lifespan`, `_DefaultLifespan(self)` runs `on_startup`/`on_shutdown`. Handlers may be sync or async (`_startup`, `_shutdown`).

**`include_router(router, prefix, tags, dependencies, default_response_class, responses, callbacks, deprecated, include_in_schema, generate_unique_id_function, max_body_size, form_limits)`** (`routing.py:APIRouter.include_router`, `_RouterIncludeContext.for_include/combine`, `_EffectiveRouteContext.from_api_route`):

- **Guards:** including a router into itself, or any inclusion cycle, raises. An empty prefix combined with an empty route path raises `FastAPIError`.
- **prefix:** parent.prefix + include prefix + (child route path, which already contains child.prefix). Nested includes concatenate.
- **tags:** [parent router tags, include tags, route tags (which already contain child router tags)].
- **dependencies:** [parent router deps, include deps, child router deps, route deps], in that order, with no duplication across nesting.
- **responses:** dict merge in which the more specific level wins (`{**include_ctx, **route}`).
- **callbacks:** concatenated.
- **deprecated:** OR of all levels. **include_in_schema:** AND of all levels.
- **Precedence chains** (`get_value_or_default` keeps the first value that is not a `DefaultPlaceholder`):
  - `response_class`: route's explicit `response_class` (or child router's `default_response_class`, already baked into the route at `add_api_route`) > included router's default > `include_router(default_response_class=)` > parent router default.
  - `generate_unique_id_function` and `strict_content_type`: same chain.
  - `max_body_size`: route > included router's own > include parameter > parent (first value that is not None).
  - `form_limits`: `{**include param, **included_router.form_limits}`. At request time each router applies its limits into `scope["fastapi"]["form_limits"]` as the request passes through (`_apply_router_form_limits`). The route's limits override last (`_resolve_form_limits`). Each key inherits independently.
- **Lifespan merging:** the child's `on_startup`/`on_shutdown` handlers are appended to the parent's lists, and the parent's `lifespan_context` becomes `merged(parent outer, child inner)`. The yielded state dicts merge as `{**child, **parent}`, so the parent wins on key clashes.
  - **Quirk [VERIFIED]:** with default lifespans, a child router's `on_startup` handler runs **twice**. It is copied into the parent's list *and* the child's `_DefaultLifespan` runs inside the merged chain. A Go port should probably not replicate this.
- **Effective route construction:** state is built once per inclusion context. A ContextVar trick (`_effective_route_context_var`) makes custom `APIRoute.get_route_handler` and `matches` overrides still apply to included copies. Starlette `Route`, `WebSocketRoute`, `Mount` and `Host` get prefixed copies.
- **Matching:** `_IncludedRouter` does fast prefix rejection using the routers' common route prefix (`_common_route_prefix`, `_matches_prefix`). A FULL match is returned immediately; a PARTIAL match (405 candidate) is kept until a later FULL match appears.

## 3. Path-operation decorator parameters

`get/put/post/delete/options/head/patch/trace/api_route(methods=...)` and `add_api_route` accept:

- **Response model:** `response_model` (default `Default(None)` means "infer from the return annotation"; an explicit `None` disables it).
- **Status and docs:** `status_code` (IntEnum is normalised to int; a response model is asserted to be allowed for that status), `tags`, `dependencies`, `summary` (default `name.replace("_"," ").title()` in OpenAPI), `description` (default is the endpoint docstring, cut at the first `\f`), `response_description="Successful Response"`.
- **responses:** `{status|"4XX"|"default": {"model":..., "description":..., "content":...}}`. A `model` creates a serialization-mode field used for OpenAPI only.
- **Flags and identity:** `deprecated`, `operation_id`, `include_in_schema`, `response_class`, `name` (for `url_path_for`), `callbacks` (routes documented as OpenAPI callbacks), `openapi_extra` (deep-merged into the operation; lists are concatenated, `utils.deep_dict_update`), `generate_unique_id_function`.
- **Response filtering:** `response_model_include`, `response_model_exclude`, `response_model_by_alias=True`, `response_model_exclude_unset`, `response_model_exclude_defaults`, `response_model_exclude_none`.
- **Limits:** `max_body_size`, `form_limits`.
- **Only on `APIRouter.add_api_route`:** `strict_content_type` and `route_class_override`, not on the decorators. `FastAPI.add_api_route` lacks `callbacks`.

**Derivation rules** (`_populate_api_route_state`):

- `unique_id = operation_id or generate_unique_id(route)`, where the default is `re.sub(r"\W","_", name+path_format) + "_" + first_method.lower()`.
- **HEAD is not auto-added to GET routes** (APIRoute never calls `Route.__init__`): a HEAD request gets 405 **[VERIFIED]**.
- Response-model inference: if the return annotation is a `Response` subclass, there is no model. If the endpoint is a generator and the annotation is `AsyncIterable[T]`, `AsyncIterator`, `AsyncGenerator`, `Iterable`, `Iterator` or `Generator`, `T` becomes `stream_item_type`. That only happens when the response class is the default or `EventSourceResponse`, and `T` is not `ServerSentEvent`. Otherwise the annotation becomes the response model.
- The response and stream-item fields are named `Response_<uid>` and `StreamItem_<uid>`.

## 4. Parameter model

**Markers** (`params.py`; the `param_functions.py` factories return them):

- **`Param(FieldInfo)` subclasses:**
  - `Path` (no default allowed; asserted)
  - `Query`
  - `Header` (adds `convert_underscores=True`)
  - `Cookie`
- **Common options:** `default`, `default_factory`, `alias`, `alias_priority`, `validation_alias` (str, `AliasPath` or `AliasChoices`), `serialization_alias`, `title`, `description`, `gt/ge/lt/le`, `min_length/max_length`, `pattern` (`regex` is deprecated), `discriminator`, `strict`, `validate_default`, `union_mode`, `fail_fast`, `multiple_of`, `allow_inf_nan`, `max_digits`, `decimal_places`, `examples` (JSON-Schema list), `example` (deprecated), `openapi_examples` (`dict[str, Example]`, mapped to OpenAPI `examples`), `deprecated`, `include_in_schema`, `json_schema_extra`.
- **Alias defaulting:** if `validation_alias` is unset it becomes `alias`; if `serialization_alias` is unset it becomes `alias`.
- **Body family:** `Body(FieldInfo)` adds `embed` and `media_type="application/json"`. `Form(Body)` uses media type `application/x-www-form-urlencoded`; `File(Form)` uses `multipart/form-data`. `media_type` is used only for OpenAPI; the runtime does not enforce it.
- **Dependency markers:** `Depends(dependency=None, use_cache=True, scope=None, *, max_concurrency=None)` is a frozen dataclass. `scope="lifespan"` requires `use_cache=True`, and `max_concurrency` must be an int ≥1. `Security(Depends)` adds `scopes`. `Dependency = Depends | TypeForm`, so `dependencies=[...]` may also contain `Annotated[T, Depends()]` types or PEP 695 aliases.

**Classification** (`dependencies/utils.py:analyze_param`):

1. A PEP 695 `type` alias is unwrapped.
2. `Annotated[T, ...]`: the **last** FastAPI marker in the metadata wins (`_get_annotated_info`). A marker inside `Annotated` may not carry a default; the default comes from `= value`. Mixing a marker in `Annotated` with a marker as the default raises an assertion error.
3. `Depends()` with no callable uses the annotation type itself as the callable (class-based dependencies).
4. With no marker, an annotation that is a subclass of `Request`, `WebSocket`, `HTTPConnection`, `Response`, `BackgroundTasks` or `SecurityScopes` is a special injection (`add_non_field_param_to_dependency`).
5. With no marker:
   - a name found in the path's `{name}` set is a `Path` param;
   - `UploadFile`, `Optional[UploadFile]` or a sequence of them is a `File`;
   - a **non-scalar** type is `Body`;
   - anything else is `Query`.
   - "Non-scalar" (`_compat/shared.py:field_annotation_is_complex`) means `BaseModel`, `Mapping`, `UploadFile`, a sequence (list/tuple/set/frozenset/deque/Sequence, excluding str and bytes), a dataclass, a type with a pydantic core schema, or any Union containing one of those. So `q: list[int]` with no `Query()` becomes a **body** param **[VERIFIED]**.
6. Required-ness comes from whether a default exists, not from Optional: `x: int|None` with no default is required.
7. Path params must be scalar. Query params must be scalar, a scalar sequence, or a BaseModel (a param model).
8. Header alias defaults to `name.replace("_","-")` when `convert_underscores` is on and no alias is given.

**Request lookup** (`_get_param_aliases`): the validation alias (or alias) comes first. With `AliasChoices` of strings, each choice is tried in order and the first key present in the request wins. `AliasPath` uses only the primary alias. A model config with `validate_by_name` or `populate_by_name` also accepts the field name; `validate_by_alias=False` accepts only the field name. A Path param with `AliasChoices` resolves to whichever choice appears in the route path.

**Multi-values** (`_get_multidict_value`):

- A sequence annotation uses `getlist`. This covers repeated query keys and repeated headers **[VERIFIED]**.
- `Json[...]` fields are always read as a single value.
- For form data, `""` and empty file inputs (filename "" with size 0) count as missing.
- An empty list counts as missing (the default applies).
- Headers are case-insensitive. Cookies are a plain dict.

**Param models** (`_request_param_model_to_args`, for `Query`/`Header`/`Cookie` annotated as a BaseModel or `Optional[Model]`):

- Each model field is extracted by its aliases, with header underscore conversion per field.
- **All remaining request keys are passed in as extras**, grouped into lists when repeated, so `extra="forbid"` produces `extra_forbidden` errors at `["query","other"]` **[VERIFIED]**.
- If none of the model's names is present (and the model is not allow/forbid-with-input), the value is treated as missing and the default or None applies.
- Header error locations are rewritten to the actual header names.

**Form and File handling:**

- A Form model (BaseModel annotated as `Form`) is filled from the form's keys, including extras.
- A **union of form models** gets `BeforeValidator` normalisation per branch with `Tag` names (`_add_form_union_validators`).
- A `File` param typed `bytes` (or a sequence of bytes) reads the `UploadFile` contents and restores the file position (`_read_file_bytes`).
- In the JSON schema, `UploadFile` is `{"type":"string","format":"binary","contentMediaType":"application/octet-stream"}`.

**[PY]** Everything here is `inspect.signature`, `typing.get_origin`/`get_args` and Pydantic `FieldInfo`. In Go: a per-handler input struct with tags (`path:"id"`, `query:"q"`, `header:"x-token"`, `cookie:`, `body:"embed"`, `form:`, `file:`, plus validation tags), an explicit marker API, or code generation. Analysis happens once at route registration (`get_dependant`) and must produce the same Dependant tree.

## 5. Dependency injection

**`Dependant`** (`dependencies/models.py`, a slotted dataclass) has these fields:

- `path_params`, `query_params`, `header_params`, `cookie_params`, `body_params` (lists of ModelField)
- `dependencies` (sub-Dependants)
- `name`, `call`
- `request_param_name`, `websocket_param_name`, `http_connection_param_name`, `response_param_name`, `background_tasks_param_name`, `security_scopes_param_name`
- `own_oauth_scopes`, `parent_oauth_scopes`
- `use_cache`, `path`, `scope`, `concurrency`

**Build** (`get_dependant`, recursive at startup; `_build_dependant_with_parameterless_dependencies`):

- The endpoint's Dependant has `scope="function"`.
- Route-level `dependencies=[...]` are inserted as nameless sub-dependants at the front, preserving their order. Nameless means their values are not passed to the endpoint.
- **Scope rules** (`DependencyScopeError`):
  - A `lifespan` dependency's parameters must all be `Depends(scope="lifespan")`.
  - A yield dependency whose computed scope is `request` cannot depend on a `function`-scoped one.
  - The computed scope is the explicit scope, else `"request"` for generator dependencies, else None (`_get_computed_scope`).
- Classification of sync vs async vs generator unwraps `functools.partial`, `functools.wraps` wrappers and `__call__`, and is LRU-cached. **Classes are never treated as coroutines or generators**, so class dependencies are instantiated in the threadpool.

**`solve_dependencies`** (per request, recursive):

For each sub-dependant:

1. **`scope=="lifespan"`:** read the value from `scope["state"]["fastapi"]["lifespan_dependencies"] = (owner_app, cache)` by cache key. Raise `DependencyScopeError` if it is missing or the owner app does not match.
2. **Overrides:** look up `dependency_overrides_provider.dependency_overrides.get(original_call)`. A hit triggers a fresh `get_dependant(override)` on every request, inheriting parent scopes, `scope` and `concurrency`.
3. **Recurse first** into the sub-dependant's own children and parameters, *then* check the cache. As a consequence, a dependency used twice reports its parameter errors twice, even when cached **[VERIFIED]**. Errors stop the call for that branch but collection continues, so all errors are aggregated.
4. **Cache:** key = `(call, sorted(scopes) if it uses scopes else (), computed_scope or "")` (`_get_cache_key`). "Uses scopes" means it has own scopes, has a `SecurityScopes` parameter, is a `SecurityBase` instance, or any child uses scopes. `use_cache=False` skips the lookup, but the result is still stored if the key is absent. The cache lives per request and is shared across the whole tree.
5. **Call:**
   - Generators go through `_solve_generator`. Async-generator context managers are entered on the exit stack with a shielded-exit cancel scope. Sync generators go through `contextmanager_in_threadpool`: `__enter__` runs in the threadpool, `__exit__` runs shielded on its own 1-token limiter.
   - Coroutines are awaited.
   - Plain sync functions use `run_in_threadpool`.
   - With `concurrency` set, the call is wrapped in that `Depends` object's semaphore (per event loop, `RunVar`). Generators hold it until cleanup. A cache hit does not count as a call.
   - The value is placed in `values[name]` when the sub-dependant has a name.
6. Then the dependant's own parameters are validated:
   - path from `request.path_params`, query from `query_params`, header from `headers`, cookie from `cookies` (`request_params_to_args`);
   - body via `request_body_to_args`.
7. Special values are injected:
   - `HTTPConnection` → the request or websocket;
   - `Request` only for HTTP, `WebSocket` only for WS;
   - `BackgroundTasks` is created lazily and shared through the tree;
   - `Response` is a shared temporary `Response()` with `status_code=None` and no content-length;
   - `SecurityScopes(scopes=parent+own, deduped, order kept)`.

**Exit stacks:**

- `request_response` (`routing.py`) creates `scope["fastapi_inner_astack"]` (request scope) and, nested inside it, `scope["fastapi_function_astack"]`.
- The function stack closes as soon as the endpoint returns its Response object, **before** the response is sent, including before any streaming body. The request stack closes after `await response(...)`. Verified order: lifespan-start, f-enter, r-enter, endpoint, f-exit, r-exit, then lifespan-end at shutdown.
- A third stack, `fastapi_middleware_astack` from `AsyncExitStackMiddleware`, closes uploaded files.
- If the response was never awaited because an exception was swallowed in a yield dependency, `FastAPIError("Response not awaited...")` is raised.
- Exceptions propagate through the yield dependencies (they can catch or re-raise) before Starlette's `wrap_app_handling_exceptions` maps them to handlers.

**Lifespan dependencies** (`APIRouter._lifespan_dependencies`, merged as the outermost lifespan in `FastAPI.__init__`):

- At startup, every dependency root is collected from all routes, including included routers recursively, frontend groups and websocket routes (`_iter_dependency_roots`).
- `solve_dependencies(request=None)` then calls only the `lifespan` nodes, still descending through other nodes to find nested ones. Overrides apply, so they must be set before startup.
- Cleanup runs in reverse order at shutdown. A mounted sub-app has its own lifespan.

**Security:** each `SecurityBase` callable takes `HTTPConnection`, so it works for WebSockets too. On failure with `auto_error=True` it raises 401 `{"detail":"Not authenticated"}` with a `WWW-Authenticate` header (`APIKey`, `Basic[ realm=]`, `Bearer`, or `scheme.title()`); with `auto_error=False` it returns None. `OAuth2PasswordRequestForm` reads `grant_type` (pattern `^password$`; required in the Strict variant), `username`, `password`, `scope` (split on spaces into `scopes`), `client_id`, `client_secret`.

**[PY] Go mapping:** model the Dependant as an explicit graph of typed provider funcs. Yield dependencies become `func(...) (T, cleanup func(err error) error, error)` pushed onto LIFO stacks (function and request). The threadpool becomes goroutines. `max_concurrency` becomes a channel semaphore owned by the `Depends` value. The cache key becomes `(provider identity, scopes, scope)`. Overrides become a provider-identity map consulted during resolution.

## 6. Request handling pipeline (`routing.py:get_request_handler`, built once per route)

1. **Body read:**
   - **Form body** (`body_field` is a `params.Form`): `await request.form(**limits)`, using Starlette defaults of 1000 fields, 1000 files and 1 MiB per part, overridable by `form_limits`. Exceeding a limit becomes HTTP 400 from Starlette. `form.close` is pushed onto the middleware exit stack.
   - **Otherwise** the raw bytes are read. If they are non-empty:
     - With no `Content-Type`, JSON is parsed only when `strict_content_type=False`.
     - When the content type is `application/json` or `application/*+json`, the bytes are parsed as JSON.
     - For any other content type, the raw bytes become the body value. Validating a model against bytes gives `model_attributes_type` with the input shown as a string **[VERIFIED by tests]**.
     - An empty body leaves the value Undefined.
   - **Errors:**
     - `JSONDecodeError` becomes `RequestValidationError([{"type":"json_invalid","loc":["body", <char pos>],"msg":"JSON decode error","input":{},"ctx":{"error":<python json msg>}}])`. The message text and position are Python-specific.
     - A body-limit error is re-raised as 413.
     - An `HTTPException` is re-raised.
     - Anything else becomes 400 `"There was an error parsing the body"`.
2. **Body distribution** (`request_body_to_args`; the route-wide `embed_body_fields` comes from `_should_embed_body_fields`):
   - The body is **embedded** if there is more than one distinct body parameter name, if the first body param has `embed=True`, if a non-model `Form` param exists, or if form models are mixed.
   - Not embedded: the whole body is validated as one field at `loc=("body",)`.
   - Embedded: the body must be an object. Each field is looked up by alias, with the error at `("body", alias)`. A body that is not a dict (list, scalar, null) gives a missing error for each field.
   - Body params with the same name in different dependencies are deduplicated by name.
   - `_get_body_field` synthesises a `Body_<unique_id>` model for OpenAPI only. Its media type is multipart if any File is present, otherwise Form or JSON.
3. **Solve dependencies** inside an `_operation("dependencies")` span. If there are errors, raise `RequestValidationError(errors, body=body, endpoint_ctx=...)`.
4. **Execute and serialize:**
   - **SSE** (`response_class` is a subclass of `EventSourceResponse` and the endpoint is a generator):
     - A producer task feeds a memory stream of size 1.
     - A keepalive task sends `KEEPALIVE_COMMENT` (`": ping\n\n"`) after 15 s idle.
     - The task group is entered on the request exit stack.
     - Sync generators run through `iterate_in_threadpool`.
     - Items:
       - A `ServerSentEvent` (not validated against the item type) uses `raw_data` as-is. Its `data` goes through `model_dump_json()` if it is a model, otherwise `json.dumps(jsonable_encoder(...))`. Strings get JSON quotes.
       - Plain items are validated against `stream_item_field` if it is set and serialized with compact Pydantic JSON; otherwise `jsonable_encoder` + `json.dumps` with NaN/Inf mapped to null.
     - Wire format (`sse.format_sse_event`): `": comment"` lines, `event:`, `data:` (one line per line of the payload), `id:`, `retry:`, then a blank line. Example **[VERIFIED]**: `data: {"x":1}\n\n: c\n: d\nevent: e\ndata: "hi"\nid: 1\nretry: 5\n\n`.
     - Response: `StreamingResponse(media_type="text/event-stream")` plus `Cache-Control: no-cache` and `X-Accel-Buffering: no`. Any HTTP method is allowed.
     - `ServerSentEvent` validation: `event` and `id` must be single-line; `id` may not contain NUL; `retry` ≥ 0; `data` and `raw_data` are mutually exclusive.
   - **JSONL** (generator with the default response class): each item is `_serialize_data(item) + b"\n"`, sent as `StreamingResponse(media_type="application/jsonl")`. Untyped items use Python `json.dumps` default separators, e.g. `{"a": null}` with spaces. Typed items use compact Pydantic JSON **[VERIFIED]**. Async generators get an `anyio.sleep(0)` checkpoint after each item.
   - **Raw stream** (generator with any other `response_class`): `response_class(content=gen, ...)`. Chunks pass through untouched.
   - **Normal** (`run_endpoint_function`: coroutine awaited, sync function in the threadpool):
     - **If a `Response` is returned:** it passes through. Only `background` is set (when None). **Headers and status from the injected `Response` are NOT merged** **[VERIFIED]**.
     - **Otherwise** `serialize_response`: if there is a `response_field`, `field.validate(content, loc=("response",))` with `from_attributes=True` (in the threadpool for sync endpoints). Failures raise `ResponseValidationError`. The value is then dumped with include/exclude/by_alias/exclude_unset/defaults/none.
     - **Fast path:** when a response field exists **and** the response class is still the placeholder (none set anywhere), `dump_json` produces bytes and the response is `Response(media_type="application/json")`. Otherwise it is dumped to JSON-able Python and passed to the response class. Without a response field, `jsonable_encoder(content)` is used.
     - The body is blanked for 1xx/204/205/304 (`utils.is_body_allowed_for_status_code`).
   - **Status precedence** (`_build_response_args`): the injected `Response.status_code` wins, then the route `status_code`, then the response class default **[VERIFIED: 202 beat 201]**. The injected Response's raw headers (Set-Cookie included) are appended. `background=` carries the BackgroundTasks.
5. **WebSockets** (`APIWebSocketRoute`, `get_websocket_app`, `websocket_session`): same exit stacks and DI, with no body. Errors raise `WebSocketRequestValidationError`. No HEAD or method logic applies.

## 7. Exceptions and default handlers

- **`HTTPException(status_code, detail=None, headers=None)`** subclasses the Starlette class; `detail` defaults to the HTTP phrase.
  - Handler (`exception_handlers.py`): `JSONResponse({"detail": detail}, status, headers)`, or an empty `Response` when the status forbids a body.
  - Defaults: 404 `{"detail":"Not Found"}`; 405 `{"detail":"Method Not Allowed"}` with `Allow`; 413 `{"detail":"Content Too Large"}`.
- **`WebSocketException(code, reason)`:** Starlette closes the socket with that code and reason.
- **`RequestValidationError(errors, body=, endpoint_ctx=)`** → 422 `{"detail": jsonable_encoder(errors)}`. Each error is the Pydantic shape `{"type","loc":[...],"msg","input", "ctx"?}` with `include_url=False`. A missing field gives `{"type":"missing","loc":["query","q"],"msg":"Field required","input":null}`. Locations start with `"path"`, `"query"`, `"header"`, `"cookie"` or `"body"`. Quirk: `ctx.error` holding a Python exception serializes as `{}`.
- **`WebSocketRequestValidationError`:** `websocket.close(code=1008, reason=jsonable_encoder(errors))`. The reason is passed as a **list**, not a string **[VERIFIED]**; a Go port should JSON-encode it and respect the 123-byte close-reason limit.
- **`ResponseValidationError`:** no handler is registered, so it falls through to `ServerErrorMiddleware` and becomes a 500 plain "Internal Server Error" (a traceback page in debug mode).
- **`ValidationException`** is the base class: `errors()`, endpoint context fields (`function`, `path` such as `"GET /items/{id}"`, `file`, `line`) and a `__str__` with a "File ..., line ..." block.
- **`FastAPIError(RuntimeError)`**, `DependencyScopeError`, `PydanticV1NotSupportedError`.
- Exception handlers keyed by `500` or `Exception` go to `ServerErrorMiddleware`. All others go to `ExceptionMiddleware`, looked up by status code or class MRO.

## 8. `jsonable_encoder` (`encoders.py`)

Parameters: `include`, `exclude`, `by_alias=True`, `exclude_unset`, `exclude_defaults`, `exclude_none`, `custom_encoder`, `sqlalchemy_safe=True`. Order of evaluation:

1. `custom_encoder`: exact type match first, then `isinstance`.
2. **BaseModel:** `model_dump(mode="json", include, exclude, by_alias, exclude_unset/none/defaults)`, then the result is recursed. `custom_encoder` is not propagated into this branch.
3. **Dataclass:** `dataclasses.asdict`, then recursed.
4. **Values returned as-is or converted directly:** Enum → `.value`; PurePath → `str`; str, int, float and None as-is; PydanticUndefined → None.
5. **dict:** keys filtered by include/exclude (top level only). Keys starting with `_sa` are dropped when `sqlalchemy_safe`. None values are dropped when `exclude_none`. Keys and values are both encoded.
6. **list/set/frozenset/generator/tuple/deque** become lists.
7. **`ENCODERS_BY_TYPE`** (exact type first, then isinstance):
   - bytes → `.decode()`
   - date, datetime, time → `isoformat()`
   - timedelta → total seconds (float)
   - Decimal → int if the exponent is ≥ 0, else float
   - frozenset, set, deque, generator → list
   - IPv4/IPv6 Address, Interface, Network → str
   - NameEmail, Path, SecretStr, SecretBytes (masked str), UUID, Url, AnyUrl, Color → str
   - Pattern → `.pattern`
8. A Pydantic v1 instance raises an error.
9. Fallback: `dict(obj)`, else `vars(obj)`, else `ValueError`.

NaN and Inf are not rejected here, but `JSONResponse` uses `allow_nan=False` (and `ensure_ascii=False`, compact separators), so they fail at render time.

## 9. Telemetry (`telemetry/*`, `applications.py:__call__`)

- **`TelemetryConfig`:**
  - `tracer_provider`, `meter_provider`, `logger_provider` (all default to the global providers)
  - `tracing=True`, `metrics=True`, `logs=True`, `operation_spans=True`
  - `auto_configure` (env `FASTAPI_OTEL_AUTO_CONFIGURE=true`)
  - `exclude(scope) -> bool`
- **Enablement:** active only if some enabled signal has an explicit or configured (non-proxy) global provider. It turns off automatically when the legacy `opentelemetry-instrumentation-asgi` middleware is detected in the stack. The `scope["fastapi.telemetry"]` key stops mounted FastAPI apps from instrumenting twice.
- **Server span:** named `"{METHOD} {http.route}"`, `"HTTP"` for unknown methods, or `"WS ..."`. It extracts the parent context from headers.
  - Attributes: `url.scheme`, `url.path`, `url.query` (with `X-Amz-Signature`, `sig` and similar redacted), `http.request.method`(`_original`), `network.protocol.version`, `server.address/port`, `http.route`, `http.response.status_code`, `error.type`.
  - The route is filled in by `_route_selected` during routing, including mount prefixes.
  - Unknown methods are configurable via `OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS`.
  - A status ≥500, an exception, a client disconnect or an incomplete response marks the span as an error.
- **Operation child spans:** `fastapi.dependencies`, `fastapi.endpoint`, `fastapi.serialization`, `fastapi.background_task` (each task in `BackgroundTasks.__call__`), with attribute `code.function.name`. HTTPException and validation errors are not marked as span errors.
- **Metrics (HTTP only):** histogram `http.server.request.duration` in seconds with fixed buckets, and up/down counter `http.server.active_requests`.
- **Logs:**
  - `fastapi.validation.failed` (WARN, attributes are the error count and route only)
  - `http.server.request.exception` and `fastapi.websocket.exception` (ERROR, with the exception), recorded via `ExceptionTelemetryMiddleware` and the outer wrapper
  - Normal WS closes (1000/1001) are ignored.
- **`get_telemetry_data()`** returns `TelemetryData(request, websocket, body, values, errors)` for the current request via OTel context.
- **Auto-configure** (`_runtime.py`): at `lifespan.startup` it adds OTLP http/protobuf exporters from `OTEL_*` environment variables, and flushes them at shutdown.

## 10. Lifespan, middleware, root_path, redirects, docs

- **Middleware stack** (`FastAPI.build_middleware_stack`, outermost first):
  1. `ServerErrorMiddleware(handler=500/Exception handler, debug)`
  2. `ExceptionTelemetryMiddleware`
  3. `AppBodyLimitMiddleware(max_body_size)`
  4. user middleware (`add_middleware` inserts at index 0, so the last one added is outermost; `@app.middleware("http")` uses `BaseHTTPMiddleware`)
  5. `ExceptionMiddleware(handlers)`
  6. `AsyncExitStackMiddleware`
  7. the router
- **Per-route layers inside the router:** each route's ASGI app is `wrap_app_with_body_limit(request_response(handler), max_body_size)`. `request_response` wraps the handler in Starlette's `wrap_app_handling_exceptions` plus the two exit stacks.
- **`FastAPI.__call__`:** applies the deprecated `root_path`, routes lifespan events through the telemetry auto-configure wrapper, and wraps HTTP/WS in `NativeTelemetry` when it is enabled.
- **Body limit** (Starlette 1.6 `RequestBodyLimitMiddleware`):
  - It counts the bytes actually received, so chunked bodies count too, and rejects early on `Content-Length`. The innermost configured limit replaces the outer one in the active responder.
  - The 413 is raised as `HTTPException("Content Too Large")`. If the app never reads the body and `Content-Length` exceeds the limit, the 413 replaces the response at `http.response.start`.
  - FastAPI unwraps `ExceptionGroup`s that contain only body-limit errors (`_body_limit.py`). For mounted apps it answers the 413 itself, before `ServerErrorMiddleware` could turn it into a 500.
- **Routing** (`APIRouter.app`):
  - Starlette Router middleware applies when the router has a `max_body_size`.
  - The router applies its form limits and sets `scope["router"]`.
  - The first FULL match wins; otherwise the first PARTIAL match (405).
  - `redirect_slashes`: for HTTP when the path is not "/", toggle the trailing slash and issue a **307 redirect** if any route matches.
  - **Low-priority routes** (frontend) come next, most specific first. Then `default` (404).
  - `scope["route"]` is the original APIRoute. The effective context lives in `scope["fastapi"]["effective_route_context"]`.
- **Docs routes** (`FastAPI.setup`; plain Starlette routes with `include_in_schema=False`): `openapi_url`, `docs_url`, `swagger_ui_oauth2_redirect_url`, `redoc_url`.
  - Each prefixes URLs with `scope["root_path"]`.
  - `/openapi.json` prepends `{"url": root_path}` to `servers` when `root_path_in_servers` is on and that URL is not already listed.
  - Swagger and ReDoc load from the jsDelivr CDN (`swagger-ui-dist@5`, `redoc@2`). Swagger defaults: `deepLinking`, `showExtensions`, `showCommonExtensions`, `BaseLayout`.
- **OpenAPI 422:** a 422 `HTTPValidationError` response is added only when the route has params or a body, and no `422`, `4XX` or `default` response is declared.

## 11. Other things a faithful reimplementation must cover

- **`frontend()` / SPA serving** (`_FrontendRouteGroup`, `_FrontendStaticFiles`):
  - Only GET and HEAD are served. For other methods: 405 if the file exists, else 404.
  - A directory index redirects to the trailing-slash URL. `follow_symlink=False`.
  - `fallback`:
    - `"404.html"`: served with status 404.
    - `"index.html"`: served with status 200, but only when `Accept` includes `text/html` or `application/xhtml+xml` with q≠0.
    - `"auto"`: 404.html if it exists, else index.html.
    - `None`: plain 404.
  - `check_dir="auto"` skips the directory check with a warning when `FASTAPI_ENV=development`.
  - Router and include dependencies run before serving, and their headers and background tasks are merged.
- **Live inclusion:** routes-version invalidation, a thread-safe candidate cache, `url_path_for` through effective contexts, and `iter_route_contexts`/`RouteContext` (which `get_openapi` consumes).
- **`max_concurrency`:** identity is per `Depends` object; reuse the same object to share a limit.
- **`strict_content_type`:** a CSRF mitigation. It inherits app → include → route.
- **Non-finite float normalisation** (NaN/Inf → null) for untyped JSONL and SSE items only.
- **OpenAPI streams:**
  - JSONL responses document `content["application/jsonl"]["itemSchema"]`.
  - SSE documents `text/event-stream` with an itemSchema of `{data, event, id, retry}`. When the item type is known, `data` becomes `{"type":"string","contentMediaType":"application/json","contentSchema":...}`.
- **`separate_input_output_schemas`:** separate `-Input`/`-Output` schemas. When False, the validation schema is used for both unless the model has computed fields.
- **Pydantic error format and coercion semantics** (lax mode, `from_attributes=True` for responses). **[PY]** A Go port needs its own binder and validator that emit Pydantic-compatible `type`/`msg` strings (`missing`, `int_parsing`, `string_too_short`, `greater_than_equal`, `extra_forbidden`, `model_attributes_type`, …) and `loc` arrays.
- **`exclude_unset`** needs field-presence tracking. **[PY]** In Go: a presence bitmap or `Optional[T]` wrapper types.
- **JSON Schema generation** with `$defs` naming via `get_model_name_map` (normalized names; collisions use the module path). **[PY]** In Go: a reflection-based schema generator.
- **Background tasks** run sequentially after the response is sent (sync tasks in the threadpool). A WebSocket `Request` parameter is never filled (only `HTTPConnection` or `WebSocket` are).
- **Deprecation surface to keep or drop:** `on_event`, `root_path`, `routes=`, `example`, `regex`, `ORJSONResponse`/`UJSONResponse`, `generate_operation_id_for_path`.
- **Python-only internals a Go port can skip:** the multipart-library install check (`ensure_multipart_is_installed`), and the `from __future__ import annotations` concurrency-key workaround (`_get_parameter_limit`).

**Summary of Go mappings for [PY] items:**

| Python mechanism | Go equivalent |
|---|---|
| Signature/Annotated introspection | Registration-time reflection over tagged input structs (or codegen), building the same Dependant tree |
| Pydantic TypeAdapter | Generic codec + validator interface per type |
| async/threadpool | Goroutines |
| Generators | `iter.Seq[T]` or channels for JSONL/SSE |
| `AsyncExitStack` | Per-request LIFO cleanup stacks: function stack (before send) and request stack (after send) |
| ContextVars / OTel context | `context.Context` |
| Exceptions + handlers | Typed errors with `errors.As` lookup by type/status, plus panic recovery in the ServerError layer |
| Lifespan | `Startup`/`Shutdown` phases resolving lifespan-scoped providers into an app-level cache keyed like the request cache |
