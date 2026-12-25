<!-- Research notes on FastAPI OpenAPI/Security and Starlette
     Reference implementations: fastapi 0.168.4 @7cc661e (2026-12-22) / starlette @a82d635 (2026-12-19) / uvicorn @2a9369d (2026-12-19)
     Sources are under .ref/ (fetched with make ref). Written on 2026-12-23 by reading the source closely. When implementing, always re-check against the original source. -->

# Inventory: FastAPI 0.168.4 OpenAPI & security modules, plus Starlette 1.10.x

I read the source only and changed no files. Starlette's version is set dynamically, and its CHANGELOG ends at **1.10.0 (Oct 24 2026)**. File paths below are relative to `ref/fastapi/fastapi/` and `ref/starlette/starlette/`.

---

## A. OpenAPI generation (`openapi/utils.py`)

### Entry point: `get_openapi(...)`
- **Signature:** `get_openapi(title, version, openapi_version="3.1.0", summary, description, routes, webhooks, tags, servers, terms_of_service, contact, license_info, separate_input_output_schemas=True, external_docs)`.
  - The emitted version string is **"3.1.0"**. `app.openapi_version` is an attribute only (a documented "hack" to claim 3.0.2).
  - FastAPI has no `QUERY` method support. `METHODS_WITH_BODY = {GET, HEAD, POST, PUT, DELETE, PATCH}`, and `PathItem` has no `query` field.
- **Info object:** `{title, version}` plus `summary`, `description`, `termsOfService`, `contact`, `license` when each is truthy. `servers` is included only if non-empty.
- **Pipeline:**
  1. `get_fields_from_routes(routes + webhooks)` collects these `ModelField`s, but only for routes with `include_in_schema`:
     - `body_field`
     - `response_field`
     - `response_fields.values()` (the per-status models from `responses`)
     - `stream_item_field`
     - recursively, the fields of callback routes
     - every flat param of the dependant
  2. `get_definitions()` (`_compat/v2.py`) runs one Pydantic `GenerateJsonSchema(ref_template="#/components/schemas/{model}").generate_definitions` over all fields, each in its own mode:
     - request fields use `validation` mode; response fields use `serialization` mode.
     - With `separate_input_output_schemas=False`, everything is forced to validation mode, except fields whose models have `computed_fields`.
     - Every definition's `description` is truncated at `\f`.
  3. Then, per route context, `get_openapi_path()`:
     - `paths[path_format].update(ops)`
     - `components.securitySchemes.update(...)`
     - extra definitions (the 422 schemas) are merged in.
     - Webhooks work the same way, but go into `output["webhooks"][path_format]`.
  4. `components.schemas` is **sorted by key**. The final output is `jsonable_encoder(OpenAPI(**output), by_alias=True, exclude_none=True)`.
- **Byte-compatibility notes for Go:**
  - **Null-valued keys are stripped at every depth.** `jsonable_encoder` drops `None` dict values, and does so inside plain dicts too. So `"default": null` never appears. List elements are kept.
  - **Key order follows the Pydantic model field order**, with extra keys appended:
    - Top level: `openapi, info, jsonSchemaDialect, servers, paths, webhooks, components, security, tags, externalDocs`. So **`paths` comes before `components`**.
    - Operation: `tags, summary, description, externalDocs, operationId, parameters, requestBody, responses, callbacks, deprecated, security, servers`.
  - Go needs ordered maps to reproduce this.
- **Model naming and dedup are Pydantic behaviour.** `get_model_name_map`/`normalize_name` (`[^a-zA-Z0-9.\-_]` → `_`) are legacy and effectively unused.
  - When a model's validation and serialization schemas differ (and separation is on), Pydantic emits `Model-Input` / `Model-Output`.
  - Two models with the same `__name__` in different modules get module-qualified names (`pkg__mod__Model`). Pydantic simplifies refs to the shortest unique name.
  - Synthetic names:
    - `Body_{unique_id}` for embedded or multiple body params (`dependencies/utils.py:_get_body_field`)
    - `Response_{unique_id}` and `Response_{status}_{unique_id}` (field names only; they are not component names)
    - `StreamItem_{unique_id}`
- **`get_schema_from_model_field`** adds `"title": field_info.title or alias.title().replace("_"," ")` when the schema is not a `$ref`.
- **Bytes and files:** a custom `bytes_schema` emits `{"type":"string","contentMediaType":"application/octet-stream"}`, plus `contentEncoding: base64` if configured. `File` params also get `format: binary` for Swagger UI.

### `get_openapi_path(route, operation_ids, ...)`
Nothing is emitted unless `route.include_in_schema`. The route's methods are iterated directly; `route.methods` is a Python set, so give Go a deterministic order. One operation is built per method.

1. **Metadata** (`get_openapi_operation_metadata`):
   - `tags` if present.
   - `summary` = `route.summary` or `name.replace("_"," ").title()`. This uses Python `str.title` semantics: e.g. `item2x` → `Item2X`.
   - `description`, which defaults to the endpoint docstring, `cleandoc`'d and cut at `\f`.
   - `operationId` = `route.operation_id or route.unique_id`. A duplicate only triggers a `warnings.warn("Duplicate Operation ID ...")` and is still emitted.
   - `deprecated: true` if set.
   - **Default unique_id** (`utils.generate_unique_id`): `re.sub(r"\W","_", f"{name}{path_format}") + "_" + first_method.lower()`. For example, `read_item /items/{item_id} GET` → `read_item_items__item_id__get`.
2. **Security:**
   - `_get_openapi_dependency_data` walks the dependant tree as a preorder DFS: the stack is extended with reversed sub-dependencies.
   - Nodes are deduped by cache key `(call, sorted scopes if the node uses scopes, computed scope)`.
   - Scopes accumulate from parents, using `own_oauth_scopes` from `Security(scopes=...)`.
   - Every **non-root** node whose unwrapped call is a `SecurityBase` instance becomes a security requirement.
   - `_get_openapi_security_definitions` stores `securitySchemes[scheme_name] = jsonable_encoder(scheme.model, by_alias, exclude_none)`. Per operation it emits `security: [{name: [scopes...]}, ...]`, one dict per scheme in discovery order, with scopes merged and deduped.
3. **Parameters** (`_get_openapi_operation_parameters`):
   - Groups are emitted in order: path, query, header, cookie.
   - Param models (`Query(model)` etc.) are flattened to their fields.
   - Header names get `_` → `-` unless `convert_underscores=False`.
   - Each entry is `{name, in, required, schema}`, plus `description`, then `examples` (from `openapi_examples`) **or** `example`, plus `deprecated: true`.
   - `required` is false for every field of an optional param model.
   - Fields with `include_in_schema=False` are skipped.
   - Dedup is keyed by `(in, name)`, last one wins, but a **required** definition overrides a non-required one.
4. **requestBody:** only for methods in `METHODS_WITH_BODY` that have a `body_field`.
   - Shape: `{"required": true (only if required), "content": {media_type: {"schema", "examples"|"example"}}}`.
   - The media type comes from the Body param: `application/json`, `Form` → `application/x-www-form-urlencoded`, `File` → `multipart/form-data`.
5. **Callbacks:** each `APIRoute` in `route.callbacks` is rendered recursively.
   - Shape: `callbacks[callback.name] = {callback.path: path_item}`. Note it uses the raw `path`, which allows runtime expressions.
   - Callbacks share the `operation_ids` set.
   - Their securitySchemes and extra definitions are **discarded**. That is a quirk: `cb_security_schemes` and `cb_definitions` are never used.
6. **Main response:**
   - Status is `route.status_code`. If it is unset, the status is taken from the response class `__init__` default via `inspect.signature`: 200 for most classes, 307 for `RedirectResponse`.
   - `responses[status].description = route.response_description`, which defaults to `"Successful Response"`.
   - If `is_body_allowed_for_status_code` holds (None, `default`, or an `NXX` key is always allowed; otherwise status ≥200 and not 204/205/304), the content is chosen in this order:
     - **JSONL generator endpoint** (default response class plus a generator): `content["application/jsonl"] = {"itemSchema": schema or {}}`. Note this is `itemSchema`, an OpenAPI 3.2 keyword.
     - **SSE** (`EventSourceResponse` plus a generator): `content["text/event-stream"] = {"itemSchema": {type: object, properties: {data: string, event: string, id: string, retry: {integer, minimum 0}}}}`. With an item model, `data` becomes `{type: string, contentMediaType: application/json, contentSchema: <model>}` and `required: ["data"]`.
     - Otherwise, if the class has a `media_type`, `content[media_type].schema` is:
       - the response_model schema, or `{}`, for `JSONResponse` subclasses;
       - `{"type":"string"}` for any other class.
     - A class with no media_type gets no content.
7. **Additional `responses`:**
   - Each entry is deep-copied and its `model` popped. The key is `str(code).upper()`, with `DEFAULT` → `default`.
   - If a model exists, its schema is deep-merged into `content[route_media_type or "application/json"].schema`.
   - Description precedence:
     1. the explicit `description`
     2. an existing description (e.g. from the main response)
     3. the range text (`1XX` Information, `2XX` Success, `3XX` Redirection, `4XX` Client Error, `5XX` Server Error, `DEFAULT` Default Response) or the `http.client` reason phrase
     4. `"Additional Response"`
   - The entry is then `deep_dict_update`d onto the operation's response.
   - When FastAPI builds the route, a model on a no-body status trips an assertion.
8. **Default 422:**
   - Added when the route has any flat path/query/header/cookie param or a body field, **and** none of `422`, `4XX`, `default` is already among the responses.
   - Shape: `{"description":"Validation Error","content":{"application/json":{"schema":{"$ref":"#/components/schemas/HTTPValidationError"}}}}`.
   - The two schemas are added to components:
     - `ValidationError`: object; `loc` is an array of string|integer; `msg` string; `type` string (title "Error Type"); `input` (title Input); `ctx` object; `required: [loc, msg, type]`.
     - `HTTPValidationError`: `{detail: array of $ref ValidationError}`, with no `required`.
9. **`openapi_extra`** is deep-merged last with `deep_dict_update`. Nested dicts merge recursively, **lists concatenate**, and anything else overwrites. Then `path[method.lower()] = operation`.

### Wiring in `applications.py`
- **Caching:** `app.openapi()` caches the schema and regenerates it when `router._get_routes_version()` changes.
- **The `openapi_url` route** (`include_in_schema=False`): if the request carries `scope.root_path` and `root_path_in_servers` is set, it prepends `{"url": root_path}` to `servers` unless that URL is already present. This happens on a copy, per request.
- **Docs routes:** `/docs` and `/redoc` prefix `root_path` onto `openapi_url` and onto the oauth2 redirect URL.
- **Required metadata:** `title` and `version` are asserted when `openapi_url` is set.

### `openapi/models.py` classes
All classes subclass `BaseModelWithConfig` (`extra="allow"`), so arbitrary `x-` keys survive.
- **Document metadata:** `Contact`, `License` (`name`, `identifier`, `url`), `Info`, `ServerVariable`, `Server`, `Reference` (`$ref`), `Discriminator`, `XML`, `ExternalDocumentation`, `Tag`.
- **`Schema`:** full JSON Schema 2020-12.
  - Aliased keywords: `$schema`, `$vocabulary`, `$id`, `$anchor`, `$dynamicAnchor`, `$ref`, `$dynamicRef`, `$defs`, `$comment`, `not`, `if`, `else`.
  - Composition keywords: `allOf`, `anyOf`, `oneOf`, `prefixItems`, `items`, `contains`, `properties`, `patternProperties`, `additionalProperties`, `propertyNames`, `unevaluated*`.
  - Validation and annotation keywords: `type` (str or list), `enum`, `const`, numeric/string/array/object constraints, `dependentRequired`, `format`, `content*`, `title`, `description`, `default`, `deprecated`, `readOnly`, `writeOnly`, `examples`, `discriminator`, `xml`, `externalDocs`, and `example` (deprecated).
  - `SchemaOrBool = Schema | bool`.
- **Operations and payloads:** `Example` (a TypedDict: `summary`, `description`, `value`, `externalValue`), `ParameterInType` (query/header/path/cookie), `Encoding`, `MediaType` (`schema`, `example`, `examples`, `encoding`), `ParameterBase`, `Parameter` (`name`, `in`), `Header`, `RequestBody`, `Link`, `Response`, `Operation`, `PathItem` (`$ref`, `summary`, `description`, get/put/post/delete/options/head/patch/trace, `servers`, `parameters`).
- **Security:** `SecuritySchemeType` (apiKey/http/oauth2/openIdConnect), `SecurityBase` (`type`, `description`), `APIKeyIn`, `APIKey` (`in`, `name`), `HTTPBase` (`scheme`), `HTTPBearer` (`scheme="bearer"`, `bearerFormat`), `OAuthFlow` (`refreshUrl`, `scopes={}`), `OAuthFlowImplicit`, `OAuthFlowPassword`, `OAuthFlowClientCredentials`, `OAuthFlowAuthorizationCode`, `OAuthFlows`, `OAuth2` (`flows`), `OpenIdConnect` (`openIdConnectUrl`). `SecurityScheme` is the union of these.
- **Containers:** `Components` (`schemas`, `responses`, `parameters`, `examples`, `requestBodies`, `headers`, `securitySchemes`, `links`, `callbacks`, `pathItems`) and `OpenAPI`.
- **Constants** (`openapi/constants.py`): `REF_PREFIX = "#/components/schemas/"`, `REF_TEMPLATE`, `METHODS_WITH_BODY`.

---

## B. `openapi/docs.py`

### `get_swagger_ui_html(...)`
- **Parameters and defaults:**
  - `openapi_url`, `title`
  - `swagger_js_url="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"`
  - `swagger_css_url=".../swagger-ui-dist@5/swagger-ui.css"`
  - `swagger_favicon_url="https://fastapi.tiangolo.com/img/favicon.png"`
  - `oauth2_redirect_url=None`, `init_oauth=None`, `swagger_ui_parameters=None`
- **Defaults it merges over:** `swagger_ui_default_parameters = {"dom_id":"#swagger-ui","layout":"BaseLayout","deepLinking":true,"showExtensions":true,"showCommonExtensions":true}`; `swagger_ui_parameters` is applied on top (via `dict.update`).
- **Generated page:**
  - The head has a viewport meta, a CSS link, the favicon and the title.
  - The body has `<div id="swagger-ui">`, the bundle script, and then `const ui = SwaggerUIBundle({ url: '<openapi_url>',` followed by one `"key": value,` line per parameter.
  - Both keys and values go through `_html_safe_json`: `json.dumps` with `<`, `>`, `&` replaced by `<`, `>`, `&`.
  - Then, optionally, `oauth2RedirectUrl: window.location.origin + '<url>',`, then `presets: [SwaggerUIBundle.presets.apis, SwaggerUIBundle.SwaggerUIStandalonePreset], })`.
  - If `init_oauth` is set, `ui.initOAuth(<html-safe json>)` follows.
  - Note that `openapi_url` and `oauth2_redirect_url` are interpolated into the JS string **without escaping**.
- **App wiring:** the title is `f"{app.title} - Swagger UI"`. `swagger_ui_oauth2_redirect_url` defaults to `/docs/oauth2-redirect`.

### `get_redoc_html(...)`
- **Parameters:** `openapi_url`, `title`, `redoc_js_url="https://cdn.jsdelivr.net/npm/redoc@2/bundles/redoc.standalone.js"`, the same favicon, and `with_google_fonts=True`.
- **Generated page:** meta charset and viewport, the Montserrat/Roboto Google Fonts link, a `body{margin:0;padding:0}` style, a `<noscript>` notice, `<redoc spec-url="...">` and the script.
- **App wiring:** the title is `"{title} - ReDoc"`.

### `get_swagger_ui_oauth2_redirect_html()`
- A static page copied from swagger-ui v4.14.0 `oauth2-redirect.html`.
- It parses the hash or query string, checks `state`, and handles `accessCode`/`authorizationCode` flows via `window.opener.swaggerUIRedirectOauth2` (callback or errCb), then calls `window.close()`.

All three functions return an `HTMLResponse`.

---

## C. Security (`security/*.py`)

- **Base class:** `SecurityBase` has `.model` (an OpenAPI model) and `.scheme_name`, which defaults to the class name and is the key in `securitySchemes`.
- **How errors render:** errors are `HTTPException(401, "Not authenticated", headers={...})`. FastAPI's `http_exception_handler` renders them as **JSON `{"detail":"Not authenticated"}`** with those headers. (The handler returns a bodiless Response when the status disallows a body.)
- **Header parsing:** `utils.get_authorization_scheme_param(v)` partitions on the first space and returns `(scheme, rest.strip())`, or `("", "")` for empty input.

### API keys (`api_key.py`)
- **Classes:** `APIKeyQuery`, `APIKeyHeader` and `APIKeyCookie`, all with `(*, name, scheme_name=None, description=None, auto_error=True)`.
- **Lookup:**
  - `query_params.get(name)`. Note: this is the **last** value for a repeated key, because the multidict's `_dict` keeps the last value.
  - `headers.get(name)`, case-insensitive, first value.
  - `cookies.get(name)`.
- **Missing or empty value:** an empty string counts as missing (`if not api_key`). With `auto_error`, it raises 401 with `WWW-Authenticate: APIKey`; otherwise it returns `None`.
- **Return value:** a `str`.
- **Emitted scheme:** `{"type":"apiKey","in":"query|header|cookie","name":...}`, plus `description`.

### HTTP schemes (`http.py`)
- **Credential classes:**
  - `HTTPBasicCredentials(username, password)`
  - `HTTPAuthorizationCredentials(scheme, credentials)`
- **`HTTPBase(*, scheme, scheme_name, description, auto_error)`:**
  - Requires the Authorization header with both a scheme and credentials; it does **no scheme check**.
  - On failure: 401 with `WWW-Authenticate: <scheme.title()>`, or `None` without auto_error.
  - Returns `HTTPAuthorizationCredentials`.
  - Emits `{"type":"http","scheme":scheme}`.
- **`HTTPBasic(*, scheme_name, realm, description, auto_error)`:**
  - Missing header, or scheme ≠ `basic` (case-insensitive): 401 with `WWW-Authenticate: Basic`, or `Basic realm="<realm>"`; `None` without auto_error.
  - Then it runs `b64decode(param).decode("ascii")`.
  - **On `ValueError`, `UnicodeDecodeError` or `binascii.Error`, or when there is no `:`, it raises 401 even if `auto_error=False`.**
  - The string is split on the first `:`.
  - Go note: Python `b64decode` defaults to non-strict mode, discarding non-alphabet characters, but it still errors on bad padding.
  - Emits `{"type":"http","scheme":"basic"}`.
- **`HTTPBearer(*, bearerFormat, scheme_name, description, auto_error)`:**
  - A missing or partial header gives 401 or `None`. A scheme ≠ `bearer` also gives 401 or `None`.
  - Header: `WWW-Authenticate: Bearer`.
  - Returns credentials.
  - Emits `{"type":"http","scheme":"bearer"}`, plus `bearerFormat` when set.
- **`HTTPDigest`:** the same logic with the `digest` scheme and `WWW-Authenticate: Digest`. Returns raw credentials (no digest parsing). Emits `{"type":"http","scheme":"digest"}`.

### OAuth2 (`oauth2.py`)
- **`OAuth2(*, flows=OAuthFlows() | dict, scheme_name, description, auto_error)`:**
  - Requires the Authorization header to be present. Otherwise 401 with `WWW-Authenticate: Bearer`, or `None`.
  - **Returns the raw header value**, including `Bearer `.
  - Emits `{"type":"oauth2","flows":{...}}`.
- **`OAuth2PasswordBearer(tokenUrl, scheme_name=None, scopes=None, description=None, auto_error=True, refreshUrl=None)`:**
  - Flow: `password: {tokenUrl, refreshUrl, scopes}`. `scopes` is always emitted, `{}` by default; `refreshUrl` is dropped when None.
  - A missing header or scheme ≠ bearer gives 401 (`WWW-Authenticate: Bearer`) or `None`.
  - Returns the token part. Edge case: a bare `"Bearer"` returns `""` and does not raise.
- **`OAuth2AuthorizationCodeBearer(authorizationUrl, tokenUrl, refreshUrl=None, scheme_name, scopes, description, auto_error)`:** flow `authorizationCode`; otherwise the same behaviour.
- **`OAuth2PasswordRequestForm`:** this is a dependency class, not a SecurityBase.
  - Form fields: `grant_type: str|None` (pattern `^password$`), `username`, `password` (schema `format: password`), `scope=""`, `client_id=None`, `client_secret=None` (`format: password`).
  - Exposes `.scopes = scope.split()`.
  - **The Strict variant** makes `grant_type` required, and its password and client_secret fields lack `format: password`.
  - Because there are multiple Form fields, the body is embedded, giving component `Body_<unique_id>` with `application/x-www-form-urlencoded`.
- **`SecurityScopes(scopes=None)`:** `.scopes` is a list and `.scope_str` is the scopes joined by spaces. FastAPI injects the accumulated scopes of the dependency chain.

### OpenID Connect (`open_id_connect_url.py`)
- **`OpenIdConnect(*, openIdConnectUrl, scheme_name, description, auto_error)`:** like `OAuth2`, it returns the raw Authorization header. Failure gives 401 with `WWW-Authenticate: Bearer`.
- **Emitted scheme:** `{"type":"openIdConnect","openIdConnectUrl":...}`.

---

## D. Starlette, by module

### routing.py
- **`compile_path(path)`** (`routing.py:compile_path`):
  - Placeholder regex: `PARAM_REGEX = {([a-zA-Z_]\w*)(:[a-zA-Z_]\w*)?}`. The default convertor is `str`; an unknown convertor is an assertion error; a **duplicate name raises ValueError**.
  - Convertor regexes (`convertors.py`):
    - `str` `[^/]+`
    - `path` `.*`
    - `int` `[0-9]+`
    - `float` `[0-9]+(\.[0-9]+)?`
    - `uuid`: hex 8-4-4-4-12, with optional hyphens
  - `register_url_convertor` adds to a global registry.
  - **Two params in one segment:**
    - When the previous param was str/path in the same segment and the current one is str, its regex becomes `(?:(?!<lit>)[^/])+`, or `[^/]` if the literal between them is empty.
    - A path param after a path param becomes `(?:(?!<lit>).)*`.
    - **Go's RE2 has no lookahead.** Implement a custom segment matcher. For a single-character literal, `[^/<c>]+` is equivalent.
  - **Anchoring:** the regex is `^...\Z`.
  - **Host patterns** (not starting with `/`): the port is stripped from the pattern, unless it is an IPv6 bracket form, and matching is `re.IGNORECASE`.
  - **Returns** `(regex, path_format "{name}" form, convertors)`.
- **`to_string` assertions:** str must be non-empty with no `/`; int must be ≥0; float must be finite and ≥0, formatted as `"%0.20f"` with trailing zeros and dot stripped.
- **`Match` enum:** NONE, PARTIAL, FULL, compared by identity.
- **`Route(path, endpoint, *, methods, name, include_in_schema, middleware, max_body_size)`:**
  - A function or method endpoint is wrapped by `request_response`: a sync endpoint runs in the threadpool, and `wrap_app_handling_exceptions` is applied. Methods default to `["GET"]`.
  - A class endpoint is treated as raw ASGI, and `methods=None` means any method.
  - `HEAD` is auto-added when `GET` is present.
  - Wrapping order is middleware (reversed list) and then the body limit outermost.
  - **`matches`:** for http, it matches `get_route_path(scope)`, then converts params, merges them into the parent's `path_params`, and sets child scope `{endpoint, path_params}`. A method not in `methods` gives **PARTIAL**; otherwise FULL.
  - **`handle`:** a disallowed method returns 405 with `Allow: ", ".join(sorted(methods))`. Inside an app (`"app" in scope`) it raises `HTTPException(405)`; otherwise it returns `PlainTextResponse("Method Not Allowed")`.
- **`WebSocketRoute`:** websocket scope only, always FULL; function endpoints are wrapped by `websocket_session`.
- **`Mount(path, app=None, routes=None, name=None, *, middleware, max_body_size)`:**
  - The path is `rstrip("/")` and compiled as `path + "/{path:path}"`. So `/sub` itself does **not** match; redirect_slashes turns it into a 307 to `/sub/`.
  - Child scope:
    - `path_params`
    - `app_root_path` (set once, from the top-level root_path)
    - `root_path = root_path + matched_prefix`
    - `endpoint = app`
  - `scope.path` stays the full path. Sub-apps compute their route path via `get_route_path`, which strips `root_path` only at a segment boundary.
- **`Host(host, app, name)`:** parses the Host header with the strict `_utils._HOST_RE` and validates the port (≤65535). On failure it returns NONE; otherwise it lowercases and matches.
- **`url_path_for(name, **params)`:**
  - The name must be equal and the param set **exactly** equal; otherwise `NoMatchFound`.
  - Mount and Host names are hierarchical (`"mount:child"`). A named Mount also accepts `path=` directly.
  - The result is a `URLPath(str)` carrying `protocol` (`http`/`websocket`) and `host`. Construction escapes `\` to `%5C` and a leading `//` to `/%2F`.
  - `make_absolute_url(base)` picks http/https or ws/wss from `base.is_secure`.
  - Placeholder-looking values are preserved (1.10).
- **`Router(routes, redirect_slashes=True, default=None, lifespan=None, *, middleware, max_body_size)`, `Router.app`:**
  1. Sets `scope["router"]` if absent; lifespan scopes are delegated.
  2. The **first FULL** match sets `scope["route"]=route` (new in 1.7), updates the scope and calls handle.
  3. Otherwise the **first PARTIAL** is handled; this is what produces 405.
  4. Otherwise, for http with redirect_slashes and route path ≠ `/`, it toggles the trailing slash on `scope["path"]`. If any route matches the result (PARTIAL counts), it sends `RedirectResponse(str(URL(scope=redirect_scope)))`: an absolute URL with the query kept, status **307**.
  5. Otherwise `default`, which is `not_found`:
     - websocket: `websocket.close` 1000
     - http inside an app: `HTTPException(404)`
     - otherwise: plain "Not Found"
- **Lifespan (`Router.lifespan`):**
  1. Receives `lifespan.startup`, then enters `lifespan_context(app)`.
  2. A non-None yielded mapping is merged into `scope["state"]`. If the server provides no state, that is a RuntimeError.
  3. Sends `startup.complete`, then awaits the shutdown message.
  4. An exception gives `startup.failed` or `shutdown.failed` with the traceback text, and is re-raised. Success gives `shutdown.complete`.
  5. Generator and async-generator lifespans still work but emit a deprecation warning. **`on_startup`, `on_shutdown`, `on_event`, `add_event_handler`, `@app.route` and similar decorators were removed in 1.0.**
  6. Per-request `scope["state"]` is a shallow copy of the lifespan state, made by the server; TestClient uses `app_state.copy()`.
- **Go mapping:** a ServeMux-like matcher with ordered route iteration. Keep a route-path offset instead of mutating `r.URL.Path`, and keep a per-request context struct (route, path params, root_path, app_root_path).

### applications.py, exceptions, `_exception_handler.py`
- **`Starlette(debug=False, routes, middleware, exception_handlers, lifespan, *, max_body_size)`:** the stack is built lazily on the first call.
  - Order, outermost first:
    1. `ServerErrorMiddleware(handler = the handler for 500 or Exception, debug)`
    2. `RequestBodyLimitMiddleware`, if set
    3. user middleware, with the first list item outermost (`add_middleware` inserts at index 0, so the **last added is outermost**, and it raises after start)
    4. `ExceptionMiddleware(other handlers)`
    5. Router
  - `scope["app"] = app`.
- **`ExceptionMiddleware`:**
  - Puts `scope["starlette.exception_handlers"] = (exc_handlers, status_handlers)` into the scope.
  - Default handlers:
    - `HTTPException`: `PlainTextResponse(detail, status, headers)`, or an empty Response for 204/304.
    - `WebSocketException`: `websocket.close(code, reason)`.
- **`wrap_app_handling_exceptions`** (used both here and around each endpoint via `request_response`, so handler responses still pass through route and user middleware):
  - Lookup order: for an `HTTPException`, `status_handlers[status_code]` first, then an MRO walk over the exception class handlers.
  - If the response has already started, it raises a RuntimeError.
  - Sync handlers run in the threadpool.
  - The traceback is cleared after handling (1.10).
- **`HTTPException(status_code, detail=None, headers=None)`:** the default detail is the `http.client` reason phrase or `""`. **`WebSocketException(code, reason)`** is the websocket counterpart.
- **`ServerErrorMiddleware`:** http only. On an uncaught `Exception`:
  - In debug mode, the page is rendered in a thread (1.7). If `Accept` contains `text/html`, it is an HTML page with collapsible frames: 7 context lines, the current line highlighted, everything HTML-escaped. Otherwise it is a plain-text traceback. Status is 500.
  - Otherwise a custom handler runs, or `PlainTextResponse("Internal Server Error", 500)`.
  - The response is sent only if not already started, and the exception is **always re-raised**.

### requests.py
- **`HTTPConnection`** is a Mapping over the scope. Its properties:
  - **`url`:** `URL(scope=...)`. It escapes `?`, `#`, `\` in the path. The netloc is the Host header if it is valid under strict parsing; otherwise the `server` tuple (default port omitted, IPv6 bracketed); otherwise the URL is relative, with a leading `//` changed to `/%2F`.
  - **`base_url`:** `app_root_path` plus a trailing `/`, with no query.
  - **`headers`:** latin-1. **`query_params`:** `parse_qsl(keep_blank_values)`, decoded from latin-1 bytes; percent-escapes decode as UTF-8.
  - **`cookies`:** all `Cookie` headers merged. The lenient Django-style parser splits on `;` and the first `=`; a chunk without `=` gets key `""`; values go through Python `_unquote`, which strips quotes and decodes `\ooo` escapes.
  - **`client`:** `Address(host, port)` or None.
  - **`session`, `auth`, `user`:** assert that the corresponding middleware is installed; `session` also marks the session accessed.
  - **`state`:** `State(scope.setdefault("state", {}))`.
  - **`path_params`, `url_for(name, **p)`:** URL building goes through `scope["router"]` or `scope["app"]`, plus `base_url`.
- **`Request`** adds:
  - **`method`, `receive`.**
  - **`stream()`:** yields non-empty chunks, then a final `b""`. It raises `ClientDisconnect` on `http.disconnect`. Consuming it twice without a cached body raises `RuntimeError("Stream consumed")`.
  - **`body()`:** cached. **`json()`:** `json.loads(body)`, with no content-type check.
  - **`form(*, max_files=1000, max_fields=1000, max_part_size=1MiB)`:** awaitable, or usable as an async context manager that closes files.
    - Dispatch is by `parse_options_header` on Content-Type: multipart, urlencoded, or else an empty FormData.
    - `MultiPartException` becomes `HTTPException(400, detail=msg)` inside an app.
    - The result is cached, so the first call's limits win.
  - **`close()`:** closes the form's files.
  - **`is_disconnected()`:** a non-blocking peek at receive. In Go, use `r.Context().Done()`.
  - **`send_push_promise(path)`:** needs the `http.response.push` extension. It copies the accept, accept-encoding, accept-language, cache-control and user-agent headers.
  - **`send_early_hints(link, *links)` (new in 1.8):** needs the `http.response.early_hint` extension. In Go, set `Link` headers and call `w.WriteHeader(103)`.

### responses.py
- **`Response(content=None, status_code=200, headers=None, media_type=None, background=None)`:**
  - **render:** None → `b""`; bytes, memoryview, or `str.encode(charset="utf-8")`.
  - **`init_headers`:**
    - Provided header names are lowercased.
    - `content-length` is added unless provided, or the status is <200, 204 or 304.
    - `content-type` is added unless provided. For `text/*` without a charset, `; charset=utf-8` is appended.
  - **`.headers`** is a MutableHeaders view over `raw_headers`.
  - **`__call__`:** sends start, then body, then runs the background task. On a websocket scope it rewrites messages to `websocket.http.response.*`, which is how denial responses work.
- **`set_cookie(key, value="", max_age=None, expires=None, path="/", domain=None, secure=False, httponly=False, samesite="lax", partitioned=False)`:**
  - `expires`: a datetime is formatted as RFC 1123 GMT; an int is seconds from now; a str is passed through.
  - `samesite` is asserted to be one of strict, lax or none. `partitioned` requires Python 3.14.
  - Output uses Python `SimpleCookie`: attributes are **sorted** and capitalized, and values with special characters are quoted. For example: `s="a b"; Domain=x.com; expires=...; HttpOnly; Max-Age=0; Path=/; SameSite=lax; Secure`. Each call appends a `set-cookie` header.
  - **`delete_cookie(key, path="/", domain, secure, httponly, samesite="lax", partitioned)`** sets `max_age=0, expires=0`, i.e. now.
- **Simple subclasses:**
  - `HTMLResponse`: `text/html`. `PlainTextResponse`: `text/plain`.
  - **`JSONResponse`:** `json.dumps(ensure_ascii=False, allow_nan=False, separators=(",",":"))`, so NaN raises. Go: disable `SetEscapeHTML`.
  - **`RedirectResponse(url, status_code=307, headers, background)`:** `location = quote(url, safe=":/%#?=@[]!$&'()*+,;")`, with an empty body.
- **`StreamingResponse(content, status_code, headers, media_type, background)`:**
  - Accepts a sync iterable (iterated in the threadpool) or an async iterable. There is no content-length.
  - Each chunk is sent with `more_body=True`, followed by a final empty chunk.
  - With ASGI spec_version ≥2.4, `OSError` becomes `ClientDisconnect`. Otherwise a concurrent task listens for `http.disconnect` and cancels streaming.
  - Go: write and `Flush()` per chunk, and watch `ctx.Done()`.
- **`FileResponse(path, status_code=200, headers, media_type, background, filename, stat_result, content_disposition_type="attachment")`:**
  - **Headers:**
    - media type: `guess_type(filename or path)`, else `application/octet-stream`
    - `accept-ranges: bytes`
    - content-disposition: `attachment; filename="x"`, or `attachment; filename*=utf-8''<pct>` when `quote(filename)` differs from the filename
    - stat headers via `setdefault`: `content-length`, `last-modified` (`formatdate` GMT), `etag = "\"" + md5(f"{st_mtime}-{st_size}") + "\""` (`st_mtime` is a Python float repr)
  - **Request handling:**
    - The file is opened with `O_NONBLOCK`, and anything that is not a regular file is rejected.
    - HEAD sends headers only.
    - Supports the `http.response.pathsend` extension.
    - On ASGI spec_version <2.4 it watches for disconnects (1.8).
  - **Range is used only if:**
    - status == 200,
    - a `Range` header is present,
    - the method is GET or HEAD (1.10),
    - and `If-Range` is absent or matches. A weak `W/` validator disables range; otherwise it must equal `last-modified` or `etag` exactly.
  - **Range parse errors:**
    - no `=`: 400 "Malformed range header."
    - unit ≠ bytes: 400 "Only support bytes range"
    - **more than 100 ranges: ignored, and the full 200 is served**
  - **Range part rules:**
    - empty parts, `-`, parts without a dash, and non-numeric parts are skipped
    - `-N`: `(max(size-N,0), size)`
    - `a-b`: end = `b+1` if `b < size`, else `size`
    - `a-`: end = `size`
  - **Range outcomes:**
    - no valid ranges: 400 "Range header: range must be requested"
    - any start outside `[0,size)`: **416**, empty body, `Content-Range: bytes */size`
    - start ≥ end: 400 "Range header: start must be less than end"
    - a single range: **206** with `content-range: bytes s-(e-1)/size` and `content-length`
    - multiple ranges: sorted and merged (overlapping or adjacent), **206** with `multipart/byteranges; boundary=<token_hex(13)>` and an exact precomputed length; parts are `--b\r\nContent-Type: <ct>\r\nContent-Range: bytes s-e/size\r\n\r\n<data>\r\n`, ending with `--b--`
    - a short file raises a RuntimeError
  - **There are no conditional 304s in FileResponse itself**; StaticFiles does that.
  - Go's `http.ServeContent` behaves differently here, so this needs a custom implementation.

### websockets.py
- **States:** `WebSocketState` has CONNECTING, CONNECTED, DISCONNECTED and RESPONSE. A `WebSocket` tracks `client_state` and `application_state` separately.
- **`receive()`:**
  - The first message must be `websocket.connect`.
  - After that only `receive` or `disconnect` is accepted.
  - After a disconnect it raises `WebSocketDisconnected`, a RuntimeError subclass (1.7).
- **`send()`:**
  - From CONNECTING: `accept`, `close`, or `websocket.http.response.start` (which moves to RESPONSE).
  - From CONNECTED: `send` or `close`. An `OSError` raises `WebSocketDisconnect(1006)`.
  - From RESPONSE: `http.response.body` until `more_body` is false.
  - After close: `WebSocketDisconnected`.
- **API:**
  - `accept(subprotocol=None, headers=None)` waits for `connect` first.
  - `receive_text`, `receive_bytes`, `receive_json(mode="text"|"binary")` require CONNECTED (otherwise "Need to call accept first") and raise `WebSocketDisconnect(code, reason)` on disconnect.
  - `iter_text`, `iter_bytes`, `iter_json` swallow the disconnect.
  - `send_text`, `send_bytes`, `send_json(mode)` (compact JSON).
  - `close(code=1000, reason=None)`.
  - `send_denial_response(response)` needs the `websocket.http.response` extension.
  - `WebSocketClose(code, reason)` is a tiny ASGI app.

### datastructures.py
- **`URL(url="" | scope= | **components)`:**
  - Accessors over `urlsplit`: scheme, netloc, path, query, fragment, username, password, hostname, port, `is_secure` (https or wss).
  - `replace(**kw)` rebuilds the netloc from hostname, port, user and password, bracketing IPv6.
  - Query helpers: `append_query_params`, `include_query_params`, `replace_query_params`, `remove_query_params`.
  - Equality compares strings; repr masks the password.
- **Multidicts** (`ImmutableMultiDict`, `MultiDict`): `_list` holds all pairs and `_dict` the **last** value per key. `getlist`, `multi_items`; mutators `setlist`, `append`, `poplist`, `update` (which replaces keys).
  - **Equality (1.10):** sorted by key with a stable sort, so value order within a key matters.
- **`QueryParams(str | bytes | mapping | list)`:** `str()` produces `urlencode`.
- **`Headers(headers= | raw= | scope=)`:**
  - Backed by a list of lowercase byte pairs, latin-1.
  - `get` and `__getitem__` return the **first** match; `getlist`; `raw`; `mutablecopy`; equality compares sorted lists.
- **`MutableHeaders`:**
  - `__setitem__` replaces the first occurrence and deletes duplicates.
  - `setdefault`, `append`, `update`, `|`, `|=`, `del`.
  - `add_vary_header(v)` joins all existing `Vary` values plus `v` with `", "`.
- **`UploadFile(file, *, size, filename, headers)`:**
  - Exposes `content_type`.
  - Async `read`, `write`, `seek`, `close`. These run in the threadpool once the `SpooledTemporaryFile` (1 MiB) has rolled to disk.
- **`FormData`:** a multidict of `str | UploadFile`, with `close()`.
- **`State`:** attribute and item access over a dict.
- **Small types:** `Address(host, port)` is a NamedTuple. `Secret` masks its repr. `CommaSeparatedStrings` uses shlex comma splitting (honours quotes). `URLPath` is described under routing.

### formparsers.py (python-multipart)
- **`FormParser`** (urlencoded):
  - Callbacks accumulate the field name and value. Their combined bytes over `max_part_size` raise `"Field exceeded maximum size of {KB}KB."`.
  - A count over `max_fields` raises `"Too many fields. Maximum number of fields is N."`.
  - Decoding is latin-1 followed by `unquote_plus`.
  - The last field is parsed even without a final empty chunk (1.10).
- **`MultiPartParser`** (spool and part limits both 1 MiB):
  - A missing boundary raises "Missing boundary in multipart."
  - Per-part Content-Disposition: a duplicate raises an error; a missing `name` raises `The Content-Disposition header field "name" must be provided.`
  - Parts **with a filename** count toward `max_files` ("Too many files...") and are streamed into a `SpooledTemporaryFile` with **no size cap**.
  - Other parts count toward `max_fields`, and their data over `max_part_size` raises `"Part exceeded maximum size of {KB}KB."`.
  - Names, filenames and values are decoded UTF-8 with a latin-1 fallback.
  - Parser errors become "Invalid multipart data.", which is surfaced as a 400 since 1.7. Files are closed on error.
  - Go: use streaming `mime/multipart.Reader.NextPart` with your own counters. Do not use `ReadForm`, whose limits differ.
- **Deprecated:** `FormMessage` (1.10).

### Middleware
- **`BaseHTTPMiddleware(app, dispatch=None)`** (http scope only):
  - **`call_next(request)`:**
    - Runs the downstream app in a task group.
    - Messages flow through an in-memory stream.
    - It returns a `_StreamingResponse` built from the start message's status and headers and the body iterator.
    - `http.response.debug` info is captured and `early_hint` messages are forwarded.
  - **Request body** (`_CachedRequest.wrapped_receive`): if dispatch called `body()`, downstream gets the cached body; if dispatch consumed the stream, downstream gets an empty body; otherwise chunks pass through.
  - **After the outer response is sent:** downstream `receive` returns `http.disconnect`. The downstream final-body send **blocks until the outer response is sent**, so inner background tasks run after delivery (1.7).
  - **Exceptions:** an app exception before the response starts is re-raised from `call_next`. No response at all raises `RuntimeError("No response returned.")`.
  - **Caveats:** contextvars do not propagate upward, and all streaming goes through a buffer.
  - Go: a `func(next) http.Handler` wrapper with a piped ResponseWriter.
- **`CORSMiddleware(allow_origins=(), allow_methods=("GET",), allow_headers=(), allow_credentials=False, allow_origin_regex=None, allow_private_network=False, expose_headers=(), max_age=600)`:**
  - **Configuration:**
    - `"*"` in `allow_methods` expands to `DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT, QUERY`.
    - Allowed headers are `sorted(SAFELISTED {Accept, Accept-Language, Content-Language, Content-Type} ∪ allow_headers)`.
    - `allow_origin_regex` uses `fullmatch`.
  - **Preflight** is triggered when `Origin` is present, the method is `OPTIONS`, and `Access-Control-Request-Method` is present. Response headers:
    - `Vary: Origin, Access-Control-Request-Method, Access-Control-Request-Headers, Access-Control-Request-Private-Network`
    - `Access-Control-Allow-Origin`: `*` only when all origins are allowed and credentials are off; otherwise the echoed origin, if allowed
    - `Access-Control-Allow-Methods`, `Access-Control-Max-Age`
    - `Access-Control-Allow-Headers`: the joined list, or **mirrors the requested headers** when `"*"`
    - `Allow-Credentials: true` if enabled
    - `Allow-Private-Network: true` when requested and allowed
  - **Preflight failures** accumulate: the origin, a method not in the list (case-sensitive comparison), any requested header (lowercased, stripped) not allowed, or private-network not allowed. The result is **400 `"Disallowed CORS origin, method, headers..."`**; success is 200 `"OK"`.
  - **Simple and actual responses:** when `Origin` is present, the static headers are added (ACAO `*`, credentials, expose-headers).
    - If all origins are allowed with credentials, or a specific origin is allowed: ACAO is set to that origin and `Vary: Origin` is appended.
    - In every other case, including when there is no Origin, `Vary: Origin` is still appended.
- **`GZipMiddleware(minimum_size=500, compresslevel=9, thread_minimum_size=128KiB, *, exclude_content_types=DEFAULT)`:**
  - **Default exclusions:** `application/grpc` (and `application/grpc+*`), `application/gzip`, `application/x-gzip`, `application/zip`, `audio/*`, `font/woff`, `font/woff2`, `image/avif`, `image/gif`, `image/jpeg`, `image/png`, `image/webp`, `text/event-stream`, `video/*`. Matching is on the type or `type/*`.
  - Compression is chosen if `"gzip"` appears as a substring of `Accept-Encoding` (no q-values); otherwise the `IdentityResponder` runs the same logic without compressing.
  - **Passed through immediately:** responses with an existing `Content-Encoding`, status 206, or an excluded type (1.8).
  - **Small responses:** a single chunk under `minimum_size` is passed through unchanged with no `Vary`.
  - **Otherwise:**
    - `Vary: Accept-Encoding` is added, **even by the identity responder**.
    - If compressed: `Content-Encoding: gzip` and a new `Content-Length`, which is removed when trailers are declared or when streaming.
    - Streaming chunks use `compress` plus `Z_SYNC_FLUSH`, and the stream is finished at the end.
    - Chunks ≥ `thread_minimum_size` are compressed in a worker thread (capacity 40).
    - `pathsend` is never compressed; trailers and early hints are forwarded.
- **`TrustedHostMiddleware(allowed_hosts=["*"], www_redirect=True)`:**
  - Wildcards are only allowed in the `*.example.com` form; patterns are lowercased.
  - An invalid or unparsable Host gives 400 "Invalid host header".
  - A match is exact, or a suffix match for wildcards.
  - If `www.<host>` is in the list, the response is a 307 to `www.`; otherwise 400.
  - Applies to http and websocket.
- **`HTTPSRedirectMiddleware`:** http→https and ws→wss with a **307**. The port is dropped if it is 80 or 443. An empty netloc gives 400.
- **`SessionMiddleware(secret_key, session_cookie="session", max_age=14d, path="/", same_site="lax", https_only=False, domain=None, partitioned=False)`:**
  - **Cookie payload:** `itsdangerous.TimestampSigner(secret).sign(b64encode(json))`. For interop: HMAC-SHA1 with key `sha1(b"itsdangerous.Signer"+b"signer"+secret)`, the format `value.b64url(ts_be_bytes).b64url(sig)` with no padding, and the signature over `value.ts`.
  - **Reading:** a bad or expired signature gives an empty `Session`.
  - **Tracking:** the `Session` dict tracks `accessed` and `modified`. Mutators mark it modified; `pop` and `setdefault` only when they change something.
  - **On response start:**
    - If accessed: `Vary: Cookie`.
    - If modified and non-empty: `Set-Cookie: session=<data>; path=/; Max-Age=N; httponly; samesite=lax[; secure][; domain=d][; partitioned]`. `Max-Age` is omitted when max_age is None, and `Max-Age=0` is emitted for 0.
    - If modified and now empty while it was initially non-empty: `session=null; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; ...`.
- **`AuthenticationMiddleware(backend, on_error=None)`:**
  - `backend.authenticate(conn)` returns `(AuthCredentials, BaseUser)`, or None, which defaults to `(AuthCredentials(), UnauthenticatedUser())`. The pair is stored in `scope["auth"]` and `scope["user"]`.
  - `AuthenticationError` gives `PlainTextResponse(str(exc), 400)`, or `websocket.close(1000)` on websockets.
  - **`requires(scopes, status_code=403, redirect=None)`:** a missing scope raises `HTTPException(status_code)`, or sends a 303 to `url_for(redirect)?next=<url>`; for websockets it closes.
  - **User classes:** `SimpleUser` and `UnauthenticatedUser` (`identity` added in 1.7).
- **`RequestBodyLimitMiddleware(app, max_body_size)`:** described in section E.
- **`OpenTelemetryMiddleware`:** described in section E.
- **`WSGIMiddleware`:** **deprecated** (warns on import; use a2wsgi instead).
  - Buffers the whole body and runs the WSGI app in a thread.
  - `build_environ` details: `SCRIPT_NAME` is root_path; `PATH_INFO` strips the root only at a segment boundary (1.10); `HTTP_*` keys are comma-joined; `SERVER_NAME`/`PORT` default to localhost:80.

### staticfiles.py
- **`StaticFiles(*, directory=None, packages=None, html=False, check_dir=True, follow_symlink=False)`:**
  - `packages` entries are `"pkg"` (meaning `pkg/statics`) or `(pkg, dir)`.
  - `check_dir` raises at construction if the directory is missing. A one-time `check_config` on first request raises a RuntimeError if the directory is missing or not a directory.
- **Request handling:**
  - A websocket scope is closed.
  - A method other than GET/HEAD gives `HTTPException(405, Allow: "GET, HEAD")`.
  - The path is `normpath(join(*route_path.split("/")))`.
- **`lookup_path`:**
  - Absolute paths are rejected (1.1).
  - Each directory is tried in order. With `follow_symlink=True` it uses `abspath`; otherwise `realpath`.
  - A `commonpath` containment check guards against traversal.
- **Errors:** `PermissionError` gives 401; `ENAMETOOLONG`, null bytes or `ValueError` give 404.
- **Serving:**
  - A regular file is served with a `FileResponse`.
  - In html mode, a directory with `index.html` is served, after a **307 redirect to add a trailing `/`** if missing.
  - In html mode, a missing file serves `404.html` with status 404, if it exists. Otherwise the result is `HTTPException(404)`.
- **Conditional GET (`is_not_modified`):**
  - `If-None-Match`: `*` matches; otherwise the response etag is compared against the comma-split tags with `W/` stripped.
  - Only when `If-None-Match` is absent: `If-Modified-Since` ≥ `last-modified`.
  - The 304 copies only cache-control, content-location, date, etag, expires and vary.

### templating.py
- **`Jinja2Templates(directory | env, *, context_processors)`:** exactly one of directory or env is required. With `directory`, autoescape uses `select_autoescape()` (1.0). A `url_for` global (pass_context, uses `request.url_for`) is installed.
- **`TemplateResponse(request, name, context=None, status_code=200, headers, media_type, background)`:**
  - `context.setdefault("request", request)` and context processors are merged in.
  - The template renders eagerly.
  - Sends `http.response.debug {template, context}` when the extension is present; TestClient exposes these as `response.template` and `response.context`.
  - The old `(name, context)` signature and `**env_options` were removed in 1.0.
- Go: `html/template`.

### testclient.py
- **`TestClient(app, base_url="http://testserver", raise_server_exceptions=True, root_path="", backend="asyncio", backend_options, cookies, headers, follow_redirects=True, client=("testclient", 50000))`:**
  - Subclass of an **httpx2** Client; plain httpx is deprecated. ASGI2 apps are wrapped.
  - `user-agent: testclient`.
- **Transport:**
  - Builds an http scope: `http_version 1.1`, path unquoted, `raw_path`, `root_path`, `query_string`, headers (host added), `client`, `server [host, port]`, extensions `{http.response.debug, http.response.trailers}`, and `state = app_state.copy()`.
  - Runs the app on an anyio BlockingPortal thread.
  - The request body is sent as one message; afterwards receive blocks until the response completes and then returns a disconnect.
  - **The response body is streamed** (1.9); closing an unfinished stream cancels the app.
  - No response start gives `AssertionError("TestClient did not receive any response.")`, or a 500 when not raising.
  - App exceptions are re-raised in the test if `raise_server_exceptions`.
  - Trailers appear in `response.extensions["http.response.trailers"]`.
- **WebSockets:**
  - `websocket_connect(url, subprotocols)` sets the upgrade headers, and the transport raises an internal `_Upgrade` carrying a `WebSocketTestSession`.
  - On enter, the session sends `websocket.connect` and awaits accept, close (raising `WebSocketDisconnect`) or a denial (raising `WebSocketDenialResponse`, an httpx.Response).
  - API: `send_text`, `send_bytes`, `send_json`, `receive_*`, `close`.
- **Lifespan:** `with TestClient(app):` runs the lifespan with `state=app_state`, waits for startup (a failure re-raises), and on exit sends `lifespan.shutdown`. Without `with`, **no lifespan runs**.
- Go: a `RoundTripper` calling `handler.ServeHTTP` in-process, and `httptest.Server` for websockets.

### Other modules
- **`background.py`:** `BackgroundTask(func, *a, **kw)` runs sync functions in the threadpool. `BackgroundTasks.add_task` runs tasks sequentially after the response body is sent, inside the same request call; an exception stops the remaining tasks.
- **`concurrency.py`:** `run_in_threadpool` (anyio, default limit 40) and `iterate_in_threadpool`; `run_until_first_complete` is deprecated. Go: goroutines.
- **`config.py`:**
  - `Config(env_file=None, environ=os.environ wrapper, env_prefix="", encoding="utf-8")`.
  - Lookup order: environ, then file, then default, else `KeyError`.
  - `cast=bool` accepts true/1/false/0, case-insensitive; a failed cast raises `ValueError("Config 'K' has value 'v'. Not a valid T.")`.
  - The `.env` parser takes `k=v` lines, skips `#` lines, strips whitespace and **one pair of matching outer quotes** (1.10). There is no `export` or inline-comment support.
  - `Environ` raises `EnvironError` on set or delete after a read.
  - A missing env file only warns.
- **`endpoints.py`:**
  - **`HTTPEndpoint`:** allowed methods are those among GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS, QUERY that have a handler; HEAD is allowed if `get` exists, and HEAD falls back to `get`. A 405 carries `Allow` in that order (raised as an exception inside an app).
  - **`WebSocketEndpoint`:** `encoding` is text, bytes, json or None, with hooks `on_connect` (default accept), `on_receive` and `on_disconnect(code)`. A decode mismatch or bad JSON closes with 1003 and raises; any exception sets close code 1011.
- **`schemas.py`:** `SchemaGenerator(base_schema)` builds YAML from docstrings (text after `---`); `OpenAPIResponse` uses `application/vnd.oai.openapi`. QUERY is included only for OpenAPI ≥3.2. FastAPI does not use it.
- **`status.py`:**
  - All HTTP constants, including `HTTP_103_EARLY_HINTS`, `HTTP_413_CONTENT_TOO_LARGE`, `HTTP_414_URI_TOO_LONG`, `HTTP_416_RANGE_NOT_SATISFIABLE`, `HTTP_422_UNPROCESSABLE_CONTENT` and `HTTP_425_TOO_EARLY`, plus `WS_1000`–`WS_1015`.
  - The old names (`..._REQUEST_ENTITY_TOO_LARGE`, `..._UNPROCESSABLE_ENTITY`, etc.) are served via module `__getattr__` with a deprecation warning.

---

## E. What changed since Starlette 0.4x (from the CHANGELOG and code)

### Request body limit (1.6)
- `max_body_size` is accepted by `Starlette`, `Router`, `Route` and `Mount`, and `middleware/body_limit.py:RequestBodyLimitMiddleware` is applied to http only.
- **Where it sits:** at app level it is placed directly inside ServerErrorMiddleware. On a route or mount it wraps the endpoint plus that route's middleware.
- **One responder per request:** the first limiter installs a responder in `scope["starlette._body_limit_responder"]` and sets `scope["starlette.max_body_size"]`.
  - **Nested limiters** (e.g. a route inside an app) just overwrite `active.max_body_size`. So **the innermost (most specific) limit wins, whether it is higher or lower**.
  - If the bytes already read exceed the new limit, the nested limiter raises 413 immediately.
  - The previous scope value is restored in `finally`.
- **Enforcement:**
  - On every receive: a declared `Content-Length` over the limit raises immediately; otherwise `http.request` body bytes are accumulated and checked.
  - Even if the app never reads the body, `send_with_limit` swaps the app's response for a 413 at `http.response.start` when Content-Length exceeds the limit.
- **Response:** `PlainTextResponse("Content Too Large", 413)` if the response has not started; otherwise the error is re-raised.
- **FastAPI integration:** `fastapi/_body_limit.py` unwraps ExceptionGroups around the private `_RequestBodyTooLarge` and `_RequestBodyLimitResponseSent` exceptions, and adds `AppBodyLimitMiddleware` and `validate_max_body_size` (a non-negative int).
- Go: wrap `r.Body` with a counting reader, like `http.MaxBytesReader` but with an overridable per-route limit, plus an early check on `r.ContentLength`.

### OpenTelemetry middleware (1.7, experimental)
- **Signature:** `OpenTelemetryMiddleware(app, *, excluded_urls=() | "re1,re2", tracer_provider=None, meter_provider=None)`. **`meter_provider` is stored but unused**; no metrics are emitted.
- **Skips:** non-http scopes, re-entry (guarded by `scope["starlette.opentelemetry"]`), a NoOp tracer provider, and excluded URLs (regex `search` on the full URL).
- **Span:** a SERVER span named by method, with context extracted from the request headers via `propagate.extract`.
- **Attributes:**
  - `http.request.method` (uppercased), plus `http.request.method_original` if it differed
  - `url.path`, `url.scheme`, `url.query`
  - `server.address` and `server.port`, falling back to scope `server`
  - `network.protocol.version`, `client.address`, `user_agent.original`
- **On response start:** `http.response.status_code`. A status ≥500 sets `error.type=str(status)` and status ERROR.
- **On exception:** `error.type` is set to the exception qualname, and the exception is re-raised.
- **Finally:** the span is renamed to `"{METHOD} {route}"` and `http.route` is set, using `root_path.rstrip("/") + route.path_format`. For a Mount it uses root_path.
- This relies on the new **`scope["route"]`** set by the Router.

### Other new or changed behaviour
- **Removed in 1.0:** `on_startup`, `on_shutdown`, `on_event`, `add_event_handler`, `@app.route`, `@app.websocket_route`, `@app.exception_handler` and `@app.middleware`; `Jinja2Templates` `**env_options` and the old `TemplateResponse` signature; `FileResponse(method=)`. `Jinja2Templates` autoescape now defaults to on.
- **Sessions:** access and modification tracking with `Vary: Cookie` (1.0), `partitioned` (1.7), and `Max-Age=0` (1.8).
- **FileResponse:**
  - Range hardening: sort-merge, 100-range cap, 416 now with `bytes */N`, CRLF multipart boundaries, clamped suffixes.
  - Range is ignored when the status is not 200 (1.7), for weak If-Range (1.8), and for methods other than GET/HEAD (1.10).
  - Fallback media type `application/octet-stream` (1.1).
  - Stops on client disconnect (1.8).
- **GZip:**
  - Switched to `zlib.compressobj` with lazy allocation and threaded compression above `thread_minimum_size` (1.4).
  - `exclude_content_types` parameter and expanded default list (1.5).
  - Per-chunk flush and 206 skipping (1.5).
  - gRPC exclusion, trailers and early-hint passthrough, and immediately sent start messages (1.8).
- **New HTTP features:** `QUERY` method in HTTPEndpoint, CORS and schemas (1.7). HTTP 103 via `Request.send_early_hints` (1.8). Response trailers in TestClient (1.7). The `http.response.debug` extension carries template info (1.6).
- **WebSockets:** `WebSocketDisconnected` (a RuntimeError subclass) for using a closed socket (1.7). Denial responses for Streaming and File responses (1.0).
- **CORS:** `allow_private_network` (0.51). `Vary: Origin` on all responses, and preflight varies on all request headers (1.7). An explicit origin is returned when credentials are on (1.0).
- **Host handling:** strict Host-header parsing used consistently by `URL`, `Host` routing, TrustedHost and HTTPSRedirect, with IPv6 support (1.7). Case-insensitive host matching (1.9).
- **URL building:** `request.url` and `url_path_for` percent-escape `?`, `#`, `\` and a leading `//` (1.9).
- **Form parsing:** `max_fields` and `max_part_size` enforced inside the parser callbacks (1.3.1). A 400 on invalid multipart input (1.7). URL-encoded fields built in callbacks (1.10).
- **Multidict equality** is by key with value order kept (1.10). `State` supports dict-style access (0.52).
- **TestClient:** uses httpx2 (1.2), and response bodies are streamed (1.9).
- **Platform and errors:** Python ≥3.11 (1.8) and AnyIO 4 (1.7). `HTTPException` accepts non-standard codes without a detail (1.7). Handled exceptions have their tracebacks cleared (1.10). `BaseHTTPMiddleware` runs background tasks after the send (1.7).

### Go mapping caveats
- **Routing regexes:** RE2 lacks lookahead.
- **Multidict lookups:** `QueryParams.get` returns the last value, but `Headers.get` returns the first.
- **Cookies:** Python `SimpleCookie` quoting and sorted attributes.
- **JSON encoding:** compact separators and no HTML escaping.
- **OpenAPI output:** ordered keys plus recursive null-stripping.
- **Sets:** Python set iteration order (`route.methods`, `unique_id`) must be made deterministic.
