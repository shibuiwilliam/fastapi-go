# Public API review and stabilization for v0.1.0 (P13-07)

- Scope: the root `fastapi` (`tools/facadegen/api.txt` and `surface.txt`, and the defining packages `core`, `core/datastructures`, `core/responses`, `core/exceptions`, `core/di`), the public subpackages `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, `telemetry`, `graphql`, `grpcx` (including `grpcx/grpcxtest`), the CLI `cmd/fastapi-go`, and `cmd/fastapi-go-vet`.
- Status: **proposal**. AR-1 to AR-3 in §8 are waiting for the user's confirmation. This document does not change the code. After approval, implement the tasks in §6 (proposed from P13-10 on), and fix `api.md`, `examples/`, and the decision log together (CLAUDE.md §14).
- Authority: the authority for the public API is [`api.md`](api.md). This document records the judgments on what to fix before v0.1.0 and what not to change, together with their grounds.
- Policy: v0.1.0 is the first tag, so changing names and types is cheapest now. However, **only do now what cannot be fixed without breaking after publication: names, types, and removals**. Do not add features that can be added later, such as new options (§4.3).

---

## 0. Summary

1. **The overall shape is consistent.** The sealed option types, options that take `bool` for on/off, FastAPI names, Go initialisms, and the `func(ctx, In) (Out, error)` form are uniform from the root through the extension packages. Exported functions, types, and methods all have godoc. Only struct fields lack doc (§3.9).
2. **There are 12 breaking-change candidates.** Three are required (A1 to A3), and nine are recommended (B1 to B9). All have small impact. Only two of them, B6 and B7, appear in `examples/` (§4).
3. **The policy has a gap.** Nothing states what is promised during v0.x: the distinction between stable and experimental, how `Deprecated:` is used, and what is not guaranteed. It must be added to `api.md` before the first tag (§5, AR-1).
4. **The public APIs of GraphQL and gRPC are still provisional** (Q-15 and Q-16. D-094 and D-095). Either decide them before v0.1.0, or label those two packages "experimental" (AR-3).
5. **There is one blocker for the release.** If `cmd/fastapi-go-vet/go.mod` has a `replace`, `go install …/cmd/fastapi-go-vet@vX` fails. cli.md documents this command (§3.10, followup).

---

## 1. Scope and method

| Method | Content |
|---|---|
| Surface listing | `tools/facadegen/api.txt` (285 identifiers in the root), `surface.txt` (exported identifiers, fields, and methods of the implementation packages), and `go doc -short` / `go doc -all` for each package |
| godoc check | Walked all exported identifiers with `go/doc` and checked whether each has doc, and whether the first sentence starts with the identifier name. This was a scratch tool and is not kept in the repository |
| Initialism check | Checked whether exported identifiers contain `Id`, `Url`, `Json`, `Http`, `Api`, `Uuid`, `Sse`, `Tls`, `Ssl`, and similar |
| Leaks into internals | Checked from `go doc -all` whether types from `internal/…` appear in public declarations or field types |
| Correspondence with FastAPI | Extracted the arguments of `FastAPI.__init__`, `APIRouter.__init__`, `include_router`, `get`, `websocket`, and `frontend` from `.ref/fastapi/fastapi/applications.py` and `routing.py` with AST, and compared them with the Go options (Appendix B) |
| Impact estimate | For each candidate, counted with grep the number of files that use it in source, tests, `examples/`, `site/docs/`, and `docs/` |

Count of exported identifiers (functions, types, methods, fields, constants, and variables. Working tree as of 2026-12-24):

| Package | func | type | method | field | const | var |
|---|---:|---:|---:|---:|---:|---:|
| `fastapi` (root. Aliases and wrappers) | 159 | 102 | — | — | 18 | 6 |
| `core` (defining) | 109 | 43 | 89 | 54 | 14 | 5 |
| `core/datastructures` | 18 | 15 | 78 | 23 | 0 | 0 |
| `core/responses` | 28 | 19 | 35 | 65 | 1 | 1 |
| `core/exceptions` | 6 | 10 | 14 | 17 | 0 | 0 |
| `core/di` | 10 | 10 | 1 | 12 | 3 | 0 |
| `schema` | 56 | 54 | 174 | 68 | 51 | 1 |
| `openapi` | 6 | 39 | 45 | 233 | 7 | 1 |
| `security` | 3 | 23 | 69 | 80 | 0 | 0 |
| `middleware` | 42 | 17 | 23 | 5 | 3 | 0 |
| `fastapitest` | 19 | 11 | 45 | 30 | 2 | 0 |
| `uvicorn` | 8 | 8 | 9 | 63 | 1 | 2 |
| `graphql` | 58 | 14 | 6 | 0 | 0 | 0 |
| `grpcx` (+ `grpcxtest` 2) | 23 | 9 | 13 | 2 | 0 | 0 |
| `telemetry` | 13 | 2 | 4 | 0 | 0 | 0 |
| `settings` | 12 | 2 | 8 | 0 | 0 | 0 |
| `templating` | 12 | 6 | 10 | 1 | 0 | 0 |
| `staticfiles` | 9 | 3 | 1 | 0 | 0 | 0 |

---

## 2. Naming and shape rules (proposal to be decided in v0.1.0)

The rules were extracted from the existing decisions (C-1 to C-14, D-029, D-074, D-089, and others) and from the current code. The candidates in §4 are the ones that do not fit these rules. If approved, they are added to `api.md` as a new section (§5.3).

| ID | Rule | Examples and exceptions |
|---|---|---|
| R-1 | **Initialisms follow Go's style. FastAPI, Pydantic, and uvicorn names also use Go capitalization** | `OpenIDConnect`, `HTTPURL`, `SSEFields`. Word breaks that match uvicorn flags (`SSLKeyfile`, `WSMaxSize`) are kept as they are. The only violation is `openapi.OpenIdConnect` (A2) |
| R-2 | **Prefer the names of FastAPI and Starlette. Change them only when they collide with a Go type, function, or method** | `WebSocketRoute` (collides with type `WebSocket`), `CookieMap` (collides with `(*http.Request).Cookies`), `ApplyPatch` (collides with route registration `Patch`) |
| R-3 | **Constructors are `New` / `NewX`. Only wiring errors at startup panic, and a version that returns an error is provided alongside** | `staticfiles.New` / `Open`, `settings.Must` / `Load`, the same idea as `regexp.MustCompile` (CLAUDE.md §3, item 7) |
| R-4 | **Option functions are named after the setting itself. `With` is added only when (a) it collides with a type or function in the same package, (b) an ecosystem convention exists, or (c) it aligns with other options of the same option type** | (a) `WithFrontendFallback` (type `FrontendFallback`), `schema.WithNamer` (type `Namer`), `graphql.WithErrorPresenter` (type `ErrorPresenter`), `fastapitest.WithLifespan` (type `Lifespan`). (b) `telemetry.WithTracerProvider` and others (same as otelhttp). (c) `WithFrontendCheckDir` (D-089), `schema.WithRefTemplate` and others, `templating.WithStatus` and others. `WithWebSocketConfig` is not an option. It is a decorator-style function with the same form as `(*http.Request).WithContext` |
| R-5 | **On/off settings take a `bool`** (extends C-6 beyond the root). Settings without arguments are only presets and modes where there is no reason to turn them off | `Deprecated(true)`, `GraphiQL(false)`, `staticfiles.HTML(true)`. No arguments: `SafeLimits()`, `schema.PythonFloats()` and `ForValidation()`, `StreamReaderKeepOpen()`, `middleware.HTTPSRedirect()` and `SessionNoMaxAge()`, `fastapitest.NoLifespan()`. Violation: B1 |
| R-6 | **Option types.** Option groups accepted at several levels are expressed with a sealed interface and a named composite interface. If only one level accepts them, a function type over an unexported setting is fine. Only options that users may write themselves become a function type over a public type | Sealed: root, `core/di`, `graphql`, `grpcx`, `fastapitest`, `settings`. Function type over an unexported setting: `middleware`, `telemetry`, `StreamReaderOption`. Open function types: `CookieOption func(*http.Cookie)`, `templating.ResponseOption func(*TemplateResponse)`. Functions returning an anonymous interface: B9 |
| R-7 | **In DI declarations, when the same concept appears on both the provider and the use site, add `Provide…` / `Dep…`. If it appears on only one side, do not add it** | `ProvideScope` / `DepScope`, `DepMaxConcurrency`. Not added: `UseCache` (use site only), `Concurrent` (provider only). Violation: `MaxConcurrency` (B3) |
| R-8 | **Order of type parameters.** Handler registration follows the order of the function signature (`In, Out`). For DI, the type `T` that is supplied comes first, so that partial type arguments allow writing `Provide[*sql.DB](app, openDB)` | Registration: `Get[In, Out]`, `graphql.Query[In, Out]`, `grpcx.Unary[In, Out]`. DI: `Override[T, In]`, `ProvideValue[T]`, `ProvideSecurity[T]`, `ClearOverride[T]`, `Dep[T]`. Violations: `Provide[In, T]` and `ProvideWithCleanup[In, T]` (A3) |
| R-9 | **context.** Functions and methods that wait for I/O take `ctx` as the first argument. Retrieval from a context is `XFromContext(ctx)`, and retrieval from `*http.Request` is `XOf(r)`. If FastAPI has a function name, use it | Exceptions: `graphql.Method`'s `func(src *Src, ctx)`, which matches method expressions; `*Request` methods (they use `r.Context()`); `io.Reader` / `io.Writer`; and the test client. Retrieval: `graphql.InfoFromContext`, `middleware.SessionFromContext` / `SessionOf`, `telemetry.GetTelemetryData` (FastAPI's `get_telemetry_data`). Violations: B4 and B5 |
| R-10 | **Errors.** Error types are `…Error`, sentinels are `Err…`, and messages start with the package prefix (`fastapi:`, `uvicorn:`, `grpcx:`). They can be retrieved with `errors.As` / `errors.Is` even when wrapped. The validation error type implements `ValidationException` (`Errors() []schema.ErrorDetail`) | Exceptions are types that keep the FastAPI or Starlette exception names (`HTTPException`, `WebSocketException`, `WebSocketDisconnect`, and the interface `ValidationException`). Violation: `fastapitest.WebSocketDenial` (B6) |
| R-11 | **Middleware constructors use the Starlette class name without `Middleware`.** Keep the suffix only when it collides with a type in the same package | `CORS`, `GZip`, `TrustedHost`, `HTTPSRedirect`, `ProxyHeaders`. Kept: `SessionMiddleware` (type `Session`), `AuthenticationMiddleware` (type `Authentication`) |
| R-12 | **godoc.** Every exported identifier has doc. The first sentence starts with the identifier name, and states the corresponding FastAPI or Starlette name (or says "FastAPI has no counterpart" when there is none). Do not write internal IDs that have no meaning to users (task `P1-05`, decision `D-074`, `CLAUDE.md`) | Pointing to `docs/design/…` in the repository is fine. Violations: §3.9 |

---

## 3. Observations by aspect

### 3.1 Naming consistency

- **Initialisms**: Across all exported identifiers of all packages, the only violation is `openapi.OpenIdConnect` (A2). The field of the same type is `OpenIDConnectURL`, and the `security` type is `OpenIDConnect[T]`, so the naming is inconsistent both inside and outside the package.
- **`New…`**: Consistent. `grpcx.Of(app)` is an accessor that returns the one Server attached to an App (it returns the same one from the second call on), so not using `New` is correct.
- **`With…`**: Each falls under one of the three reasons in R-4. No name needs to change. The D-089 reason ("align with `WithWebSocketConfig` and the `With*` convention") is not accurate, because `WithWebSocketConfig` is not an option. However, the conclusion (avoid collision with type `FrontendFallback`) is correct under R-4 (a).
- **Namespace of the root**: Short names derived from FastAPI argument names (`Name`, `Status`, `Title`, `Version`, `Debug`, `Scope`, `State`) are kept. Two names are not FastAPI argument names and are easy to misread as another concept: `Operation` (the kind of telemetry operation. Easily confused with `openapi.Operation` and `OperationID`. B8) and `MaxConcurrency` (an option only for providers, but it looks like a general limit. B3).
- **Different names for the same concept**: Partial update is `ApplyPatch` / `ApplyPatchFrom` at the root, but `Patch` / `PatchFrom` in `schema` (B2). D-074 decided only the names at the root.
- **`Union2.GetN` and `schema.UnionHeld`**: The former is 1-based. The latter (an unstable helper API) is 0-based. Because helper APIs are explicitly unstable (§3.7), the names are not changed. It is only necessary to confirm that the godoc states "0-based".

### 3.2 Correspondence of names with FastAPI

- The names in the mapping table of `architecture.md` §6 and in the table of `api.md` §2.1 all exist in the current public API.
- The mapping of the arguments of FastAPI 0.168.4's `FastAPI()`, `APIRouter()`, `include_router()`, and route decorators to Go options is in Appendix B. **Only three are missing**, and all can be added later: `FastAPI(root_path=)` (C3), `response_model_by_alias=` (C2), and `APIRouter(redirect_slashes=)`. The last one is an argument that has no effect when a router is included, so it does not need to be added.
- `fastapi.APIRoute` does not correspond to FastAPI's `APIRoute` class. It corresponds to `@app.api_route(path, methods=...)`. It is enough for the godoc to say so, and the name is not changed (Go has no `route_class=`).
- Outdated descriptions: `architecture.md` §7, item 2, writes `fastapi.ParallelDependencies()` and `fastapi.Concurrent()` with no arguments (they now take `bool`). The line for constructor arguments in `docs/compat.md` says there is no option corresponding to `telemetry=` (now `fastapi.Telemetry(inst)` exists). Both are fixed in P13-13 in §6.

### 3.3 Option design

- **Correspondence by level**: Four compositions, `Option` (App, Router, Include, Route), `GroupOption` (Router, Include), `DocOption` (App, Route), and `LifespanOption` (App, Router), let the compiler check at which level a FastAPI argument applies. `StrictContentType` is an extension that accepts, at the position of FastAPI's internal precedence, an argument that FastAPI's include does not have. It is as described. `MaxBodySize`, `MaxFormFields`, `MaxFormFiles`, and `MaxFormPartSize` exist at all four levels, as in FastAPI.
- **Duplicates**: There are no duplicates that should be removed. `SafeLimits()` is in both the root and `graphql`. It expresses the same idea (set the limits for a public server all at once) under the same name, so it is fine that they match.
- **`Mount`, `WebSocketRoute`, and `Host` accept `RouteOption` and panic at registration on options that do not make sense** (api.md §8.2). Giving them their own option types would allow compile-time checks. However, that would change the return types of `Dependencies` (`Option`) and `Name` (`RouteOption`) to new compositions, and add one more level of composite interface. FastAPI's `websocket()` takes only two arguments, `name` and `dependencies`, and there is little room for misuse. So keep it as it is (D7).
- **`LifespanOption`** is a composition of App and Router, and its name comes from its content (`Lifespan`). If more options accepted by both App and Router are added in the future, add a composition named by its structure at that time. Changing the return type affects only users who write the type name. Do not change it now (D13).
- **On/off without arguments**: Three packages have settings that violate R-5 (B1). `fastapi.CookieSecure()` is a representative case, because the setting is often switched by configuration (only `Secure` in production). It is inconvenient that `CookieSecure(cfg.Secure)` cannot be written. `schema.ExcludeUnset()` is the same concept as `ResponseModelExcludeUnset(bool)` at the root, but its form differs.
- **Three kinds of option implementations** (sealed interface, function type over an unexported setting, function type over a public type) are used as R-6 describes. `staticfiles.Option func(*Handler)` and `templating.Option func(*Templates)` are function types over public types, but `Handler` and `Templates` have no exported fields. So users cannot write any option that does anything. Changing them later to function types over unexported settings would practically break nobody (D6).

### 3.4 Error types

| Type or value | How to retrieve | Observation |
|---|---|---|
| `*HTTPException{StatusCode, Detail, Headers}` | `errors.As` | `Headers map[string]string` follows C-7, matching FastAPI's dict. Its type differs from the response's `Headers http.Header`. Considering the ergonomics of literals (`map[string]string{"WWW-Authenticate": "Bearer"}`) and the key-normalization pitfall (writing lowercase keys in an `http.Header` literal means `Get` does not find them), keep it (D4). Multiple values are joined with commas |
| `ValidationException` (`Errors()`) | `errors.As(err, &ve)` (interface variable) | Implemented by four types: `RequestValidationError`, `WebSocketRequestValidationError`, `ResponseValidationError`, and `schema.ValidationError`. `settings.Load` also returns `*schema.ValidationError`, so the same handling works. Good |
| `*BuildError{Errs}` | `errors.As`, `Unwrap() []error` | Most of the inner error types are internal (`grpcx/internal/protogen.TagError`, `internal/reflectx.FieldError`). A definition error is meant to be read as a message, so there is no need to branch on its type. The inner types and messages are not guaranteed (§5.2) |
| `*DependencyScopeError` -> `*FastAPIError` | `errors.As` | An artificial hierarchy: `Unwrap` creates a `FastAPIError` each time, and `Is` compares by message. Kept as a reproduction of FastAPI's class hierarchy (D9) |
| `*WebSocketDisconnect{Code, Reason}`, `ErrWebSocketDisconnected` / `ErrWebSocketUsage` / `ErrWebSocketMessageType` | `errors.As` / `errors.Is` | Starlette names. The godoc says that sentinels are returned wrapped with details. Good |
| `ErrClientDisconnect`, `ErrStreamConsumed` | `errors.Is` | Good |
| `ErrMultipartNotImplemented` | — | **Will ship in the first release as deprecated**. It is a value that is no longer returned, and there is no reason to keep it for compatibility (A1) |
| `*BackgroundError{Err, Panic, Stack}` | `errors.As` | Good |
| `uvicorn.ConfigError{Option, Msg}`, `ExitError{Code, Err}`, `ErrForcedExit`, `ErrGracefulTimeout` | `errors.As` / `errors.Is` | Good |
| `middleware.AuthenticationError`, `templating.TemplateNotFoundError`, `schema.CompileError`, `SerializationError`, `JSONParseError`, `CustomError`, `openapi.DecodeError`, `ErrTooDeep` | `errors.As` | Good |
| `fastapitest.WebSocketCloseError`, **`WebSocketDenial`** | `errors.As` | `WebSocketDenial` is the type that `TryWebSocketConnect` returns as an error, but it does not end with `…Error`. It is also not a Starlette name (`WebSocketDenialResponse`) (B6) |
| `graphql.Error{Message, Extensions, Err}` | Returned by resolvers. The executor finds it with `errors.As` | An alias of a type in the internal package `graphql/internal/exec`. The godoc writes the fields in the alias's doc, and usability is sufficient. To reverse the alias direction, `exec` would have to import `graphql`, which creates a cycle, so keep it as is |
| gRPC status | `grpcx.ErrorHandler[E]`, `grpcx.CodeFromHTTPStatus` | The name differs from the root's `ExceptionHandler[E]`, but the meaning of the return value differs (`ErrorHandler` returns an error and maps it again through a table, and nil means decline). Using the same name would look like the same contract, so keep it (D8). **The godoc of `grpcx.ErrorHandler` is cut by a blank line, so `go doc` shows only the last two lines** (§3.9) |

### 3.5 Conventions for `context` and `error`

- Handlers, providers, exception handlers, middleware, Cleanup, BackgroundTasks, Lifespan, `SecurityScheme.Authenticate`, `graphql` resolvers, `grpcx` handlers, and the Loader fetch all take `ctx` as the first argument and return `error`.
- **The one violation is `(*WebSocket).Shutdown(code, reason) error`** (B5). It waits for the peer's close response (and returns an error on timeout). So although it is a method that waits on I/O, it does not take `ctx`. The same type's `Close(ctx, code, reason)` does take it. uvicorn would want to cut it off with the remaining graceful-shutdown time, so taking `ctx` is also more usable.
- `App.Build()`, `OpenAPI()`, and `Export(spec, w)` only use the CPU or write to an `io.Writer`, so they do not need `ctx`. `uvicorn.Run(h, cfg)` is the entry point of the whole process, which stops on signals. For stopping with a ctx, there is `NewServer(...).Serve(ctx)`. Good.
- The third argument of `templating.(*Templates).TemplateResponse(r, name, ctx map[string]any, ...)` is named `ctx`, but its type is a map. That is confusing given the `context.Context` convention. Argument names do not affect compatibility, so as a godoc fix, rename it to `data` or similar (§3.9).
- Retrieval function names follow R-9. The one violation is `fastapi.RequestObserverFrom(ctx)` (B4).

### 3.6 Boundary between the facade and implementation packages

- The root re-exports only the exported identifiers of `core/…` that do not have `//fastapi:internal` (guaranteed by facadegen check 3). There are 11 `//fastapi:internal` in `core`, 7 in `core/datastructures`, 5 in `core/responses`, and 4 in `core/di`. All of them have "for framework internals; not part of the public API" as the first line of their godoc.
- **`core.ExtSpec.Check func(e ExtEntry, g *depgraph.Graph) []error`** is the only place where a type from `internal/depgraph` appears in the type of an exported field of a public package. Outside the module, this function type cannot be written, because `depgraph` cannot be imported. So in practice it is for in-module use only, and it is closed as intended. `core` does not guarantee compatibility (D-060), so it can be fixed after v0.1.0 without breaking anything. Whether to move the bridge identifiers into `internal/` together (values that core registers and that touch App internals), or to pass an opaque core type to `Check`, is a cleanup for v0.2 or later (C5).
- The "component" API at the root (`FileETag`, `FileLastModified`, `IsNotModified`, `NewNotModifiedResponse`, `WithWebSocketConfig` and `WebSocketConfig.Track`, `Instrumentation`, `RequestObserver`, `ObserveRequest`, `IsObserved`, `TelemetryData`) is a legitimate entry point for servers other than `staticfiles` and `uvicorn`, and for third-party instrumentation. `staticfiles` and others can import only the root (depguard `facade-only`). Keep them. The naming problems are only `Operation` and `RequestObserverFrom` (B4 and B8).
- `App.Export`, `ExportKinds`, and `RequiresHTTP2` are methods exposed on `*App` for the structural interfaces of `uvicorn` (`Exporter` and `HTTP2Requirer`). Keep them.

### 3.7 Marking unstable APIs

- `schema` has, in the same package, user-facing APIs (`Opt`, value types, `ErrorDetail`, `ValidationError`, `CustomError`, `Validator`, `Enum`, `JSONSchemaer`, `JSONSchemaExtender`, `Object`, `DumpOption` with `Dump…` / `Append…` / `JSONable`, `TypeAdapter`, `Encoder`, `JSONSchema`, `SchemaGenerator`). It also has the engine APIs for framework internals and extension packages (`Compile`, `CompileWith`, `CompileField`, the fields and methods of `Type` and `Field`, `Kind`, `Source`, `BytesMode`, `Hooks`, `Builder`, `Session`, `Stage`, the methods of `Decoder`, `TypeName`, the reflection helpers `Opt…` and `Union…`, `CheckValue`, `CallHook`, `ValidateValue`, `ValidateHook`, `SetFromString…`, `FieldDefault`, `DecodeUnionMembers`).
- The way instability is marked differs from identifier to identifier. "This API is unstable." appears in 15 places. `schema/messages.go` has "unstable until the constraint messages of P1-05 are in" (P1-05 is already done, so the note is outdated). The package doc does not explain the distinction between stable and unstable. In addition, `Field.Meta` (`reflectx.Meta`), `Field.JSON`, `Type.Config`, and `Type.Constraints` expose types from `internal/reflectx` in exported fields without aliases.
- **Recommendation**: For v0.1.0, do not move the engine APIs into `internal/`. Mark them "Unstable" and take them out of the compatibility scope (§5.2, AR-1). Moving them would rewrite most of `schema` and delay the release. The distinction between stable and unstable **must be written before the first tag, because removing the mark later would be a breaking change**. So only the display is done now (P13-12). Moving the engine APIs into `internal/` is an optional cleanup for v0.2 or later (C6).
- That `core/…` is outside the compatibility scope is written in D-060 and in each `doc.go`. This is sufficient.

### 3.8 Extension packages (graphql, grpcx, telemetry, uvicorn)

- **graphql**: `MountOption` has 28 items, which is many, but each corresponds to a setting in Strawberry, graphql-ws, or Apollo, and there are no duplicates. Among the WebSocket-only options, `ConnectionInitTimeout`, `MaxOperationsPerConnection`, and `OnConnect` lack the `WebSocket` prefix, while `WebSocketMaxMessageSize`, `WebSocketWriteTimeout`, `WebSocketAllowedOrigins`, `WebSocketCheckOrigin`, and `WebSocketTransport` have it. The former are names of graphql-ws protocol concepts (`connection_init`, `onConnect`), and since connections exist only over WebSocket, the prefix is not needed. The latter add a prefix to general names that do not depend on the transport (message size, write timeout, Origin) to distinguish them. Write this distinction in the godoc of `Mount`, and keep the names (D3).
- **`graphql.TraceFields(bool)`**: The switch for operation spans in telemetry is `telemetry.OperationSpans(bool)`. If the graphql-side switch that creates spans per resolver is `FieldSpans(bool)`, the two read as a pair (B7).
- **`graphql.Description` and `graphql.TypeName`** return anonymous interfaces (`interface{ FieldOption; TypeOption; AbstractOption; SchemaOption }`), and `go doc` lists them as `interface{ ... }`. Give them names as the root's `DocOption` does (B9. A change that practically breaks nothing).
- **`graphql.Deprecated(reason string)`** has a different type from the root's `Deprecated(bool)` and `grpcx.Deprecated(bool)`. This is correct, because GraphQL's `@deprecated(reason:)` takes a reason.
- **grpcx**: `ServerOption` names follow grpc-go (`MaxRecvMsgSize(int)`, `MaxSendMsgSize(int)`, `UnaryInterceptors`). Its type differs from `graphql.WebSocketMaxMessageSize(int64)`, but that is correct, because it matches grpc-go's `grpc.MaxRecvMsgSize(int)`. `FileOption(name, value)` is a ServiceOption that adds `option go_package = ...` to .proto. By name it reads as an "option type", but it uses the proto term as is, so keep it.
- **Default mapping in grpcx**: An error that matches no rule is returned to the client as `Unknown` + `err.Error()` (same as grpc-go. RPC-5). This default reveals more information than REST's default (only `Internal Server Error`), and the godoc has a WARNING. A decision on default behavior is within the scope of Q-16, so this document does not cover it (decided in AR-3).
- **telemetry**: `New(opts...) *Instrumentation` and the root interface `fastapi.Instrumentation` have the same name. The former implements the latter, so misreading is unlikely. `With…Provider` follows the otel convention (R-4 (b)). `GetTelemetryData` is FastAPI's function name (R-9). **`TelemetryData` has public fields that core writes, and a log processor in another goroutine may read them** (backlog item from P12-01). Changing it to methods later would break it. So keep the type as it is, and write the contract in the godoc: "read synchronously, in the goroutine that handles the request" (the same as FastAPI's "Read the data synchronously while FastAPI handles the request" for `get_telemetry_data`. P13-12).
- **uvicorn**: The 56 fields of `Config` correspond one-to-one with uvicorn options (api.md §2.5, `optionRows` in `uvicorn/config_test.go`), plus Go-specific additions (`Listener`, `SystemdActivation`, `TLSConfigFactory`, `ReadHeaderTimeout`, `LogWriter`, and others). Negated bools (C-11) are also consistent. `uvicorn.Version = "0.54"` is "the version of uvicorn this package follows", and the godoc says it is not the version of this module. It corresponds to Python's `uvicorn.__version__`. Keep it (D10).

### 3.9 Consistency with documentation

- The number of exported functions, types, methods, and interface methods without doc is **0**.
- The number of exported identifiers whose doc's first sentence does not start with the identifier name is **1**: `grpcx.ErrorHandler`. There is a blank line between the doc body and the function, so `go doc` shows only the two lines starting "Handlers are registered before the App is built; …" (`grpcx/errmap.go:116`).
- Exported fields without doc: `openapi` 199 (OpenAPI models. Many type docs state the output keys), `security` 42, `core/responses` 26, `fastapitest` 19, `schema` 16, `core/datastructures` 13, `core/exceptions` 11, and 19 others. Many are explained in the type doc, such as `HTTPException.StatusCode` / `Detail` / `Headers`. At a minimum, fill in the types that the root re-exports (`HTTPException`, `WebSocketException`, `EndpointContext`, `BuildError`, response types such as `JSONResponse`, `ServerSentEvent`, `Address`, `KeyValue`, `FormItem`, `URLReplace`) and the fields of `schema.ErrorDetail` (P13-12). The rest can wait until v0.2 or later (C10).
- **The output of `go doc -all` contains internal references that have no meaning to users**: Task IDs (`P1-05` and others) appear 11 times in `schema`, 3 times in `core`, and 3 times elsewhere. Decision IDs (`D-0xx`) appear 8 times in `core`, 5 times in `schema`, and 2 times elsewhere. `CLAUDE.md` appears 2 times in the root, 1 time in `core`, and 1 time in `core/di`. pkg.go.dev is the first document many people read, so remove them or replace them with public explanations before v0.1.0 (R-12. P13-12). Paths to `docs/design/…` (about 45 places) can be looked up in the repository, so they may stay.
- Outdated descriptions: the godoc of `ParameterExamples` says "decision pending, api.md section 8.3" (D-074 decided "do not add tags"). `schema/messages.go` says "unstable until … P1-05". §3.2 lists `architecture.md` §7 and `docs/compat.md`.
- Aliases' docs: `NoMatchFoundError` and `PathParamError` at the root, and `schema.Object`, `Member`, `Source`, `BytesMode`, `graphql.Error`, `ErrorPresenter`, and `ResolveInfo` are aliases of types in internal packages. So `go doc` does not show their fields and methods. `graphql.Error`, `ResolveInfo`, and `NoMatchFoundError` have their contents written in the alias doc. The methods of `schema.Object` (which users use in `JSONSchemaExtender`) are not documented (C9).

### 3.10 CLI and vet

- The subcommands of `fastapi-go` (`dev`, `run`, `openapi`, `proto`, `sdl`, `vet`, `new`, `version`) and their flags match the fastapi-cli and uvicorn names (`--host`, `--port`, `--reload / --no-reload`, `--root-path`, `--proxy-headers / --no-proxy-headers`, `--forwarded-allow-ips`, `--workers`). Go-specific items (`--timeout DURATION`, `new --module / --version / --replace / --no-tidy`) are also consistent. Environment variables are `FASTAPI_GO_*` (`FASTAPI_GO_DEBUG`, `FASTAPI_GO_EXPORT`) and names that come from FastAPI and uvicorn (`FASTAPI_OTEL_AUTO_CONFIGURE`, `UVICORN_*`). No change is needed.
- **`cmd/fastapi-go-vet` is a separate module. Its `go.mod` has `replace github.com/shibuiwilliam/fastapi-go => ../..` and a require of the root at `v0.0.0-00010101000000-000000000000`** (D-093). `go install <package>@<version>` fails if the module's `go.mod` has a `replace`. cli.md §6, the message of `fastapi-go vet` (`cmd/fastapi-go/vet.go`), and the public page `site/docs/en/cli/vet.md` all instruct `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@<version>`. So even if a tag is created, the instruction as it stands will not install. Only tests import the root (`sync_test.go` and others). The release procedure (P13-08) should include: (1) tag `v0.1.0` on the root, (2) remove `replace` from the vet `go.mod` and require the root's `v0.1.0`, (3) tag `cmd/fastapi-go-vet/v0.1.0`. During development, use `go.work` for both (gitignored; `make` creates it, or CI runs `go work init`) (followup).
- **Splitting the modules**: If graphql, grpcx, and telemetry became separate modules, otel, grpc, and gqlparser would disappear from the requirement graph of go.mod for REST-only users, and MVS lower bounds would no longer take effect. However, graphql and grpcx use the `//fastapi:internal` bridges in `core` and the internal packages `internal/depgraph`, `internal/params`, `internal/reflectx`, `internal/srverr`, and `internal/jsonx`. Their internal packages (`graphql/internal/exec`, `grpcx/internal/wire`) use the unstable helper APIs of `schema` (`OptStateOf`, `UnionHeld`, and others). telemetry uses `internal/conninfo` (confirmed with `go list -f '{{.Imports}}'`). If the modules were split, these would become contracts between modules, and they would break when MVS selects a combination of a new root and an old graphql. Being free to change the internal bridges matters more, so **keep a single module while v0.x** (confirmation of D-092. D5).

---

## 4. Breaking change candidates

### 4.1 List (by priority)

The impact column is "the number of files that use it" (source / tests / `examples/` / `site/docs/` / `docs/`). Generated files (the root facade, `surface.txt`) are fixed by `go generate ./...`.

| ID | Current | Proposal | Impact | Risk | Recommendation |
|---|---|---|---|---|---|
| **A1** | `fastapi.ErrMultipartNotImplemented` (`Deprecated:`. No longer returned) | Remove it | 2/0/0/0/2 (`core/request.go`, generated files, `api.md` §2.1) | None (code that compares with a value that is never returned is always false) | **Do now (required)** |
| **A2** | `openapi.OpenIdConnect` (the field is `OpenIDConnectURL`) | Rename to `openapi.OpenIDConnect` | 6/2/0/0/5 (`openapi/security.go`, `marshal.go`, `decode.go`, `security/oauth2.go`, the doc of `core/di.go`, generated files, `api.md`) | The type name becomes the same as `security.OpenIDConnect[T]`, but the packages differ. In FastAPI too, `fastapi.security.OpenIdConnect` and `fastapi.openapi.models.OpenIdConnect` share a name | **Do now (required)** |
| **A3** | `Provide[In, T]` and `ProvideWithCleanup[In, T]` (other DI functions such as `Override[T, In]` put `T` first) | `Provide[T, In]` and `ProvideWithCleanup[T, In]` | 2/2/0/0/1 (`core/di.go`, generated files, two explicit type-argument lines in `core/provider_test.go`, `api.md` §5.1) | Code that calls them with inference is unchanged. Only code that writes explicit type arguments fails to compile (none in examples or site) | **Do now (required)** |
| **B1** | Settings on/off without arguments: `CookieHTTPOnly()`, `CookieSecure()`, `CookiePartitioned()` (root), `schema.ExcludeUnset()`, `ExcludeDefaults()`, `ExcludeNone()`, `settings.CaseSensitive()`, `IgnoreEmpty()`, `RedactInputs()` | All take `(bool)` (R-5) | Cookie: 2/1/0/1/2, schema: 2/13/0/0/0, settings: 1/3/0/1/0 | Code of users that passes `schema.Exclude*` to `JSONableEncoder` changes (none in examples or site) | Do now (recommended) |
| **B2** | `schema.Patch` / `PatchFrom` (the root uses `ApplyPatch` / `ApplyPatchFrom`) | Rename to `schema.ApplyPatch` / `ApplyPatchFrom`. The godoc's "see core.ApplyPatch" also becomes `fastapi.ApplyPatch` | 5/0/0/0/1 | None (examples use the root names) | Do now (recommended) |
| **B3** | `fastapi.MaxConcurrency(n)` (ProvideOption) and `DepMaxConcurrency(n)` (DepOption) | Rename to `ProvideMaxConcurrency(n)` (R-7. Pairs with `ProvideScope` / `DepScope`) | 3/10/0/1/1 | None | Do now (recommended) |
| **B4** | `fastapi.RequestObserverFrom(ctx)` | `RequestObserverFromContext(ctx)` (R-9) | 6/2/0/0/3 (`core/instrument.go`, `telemetry`) | None (only instrumentation implementers use it) | Do now (recommended) |
| **B5** | `(*WebSocket).Shutdown(code, reason) error` (waits but has no ctx) | `Shutdown(ctx, code, reason) error`. When ctx ends, stop waiting and return an error (R-9) | 3/3/0/0/0 (`core/websocket.go`, `internal/wsconfig.Closer`, `uvicorn/websocket.go`. Tests in core and graphql) | uvicorn can pass the remaining graceful-shutdown ctx (a behavior improvement). Decide during implementation how the wait limit is handled (whether the current fixed timeout or ctx takes precedence) | Do now (recommended) |
| **B6** | `fastapitest.WebSocketDenial` (an error type) | Rename to `WebSocketDenialError` (R-10) | 2/5/2/1/1 | Two example files and one site page change | Do now (recommended) |
| **B7** | `graphql.TraceFields(bool)` | `graphql.FieldSpans(bool)` (pairs with `telemetry.OperationSpans`) | 6/3/2/3/3 | Two examples and three site pages change (the widest of the candidates) | Do now (recommended. May be dropped) |
| **B8** | Root `fastapi.Operation` (kind of telemetry operation) and `OperationDependencies`, `OperationEndpoint`, `OperationSerialization`, `OperationBackgroundTask` | Rename to `TelemetryOperation` and others (`TelemetryOperationDependencies` and so on). Do not rename the method `RequestObserver.Operation(ctx, op TelemetryOperation, function string)` | 10/5/0/0/1 (`core/instrument.go`, `telemetry`, observation points in `graphql` and `grpcx`) | The name gets longer, but only instrumentation implementers write it | Do now (recommended. May be dropped) |
| **B9** | `graphql.Description` and `graphql.TypeName` return anonymous interfaces | Return named compositions `graphql.DocOption` (Field, Type, Abstract, Schema) and `graphql.NameOption` (Type, Abstract) | 1/0/0/0/1 | The types have the same method set, so only code that puts the function value into a variable of a specific function type breaks (practically none) | Do now (while at it) |

### 4.2 Notes on each candidate

- **A1**: Also remove "(deprecated. No longer returned)" from `api.md` §2.1. Since v0.1.0 is the first release, do not write it in `CHANGELOG`.
- **A2**: Fix the godoc list of implementations of `openapi.SecurityScheme`, `openapi/decode.go`, the return value of `security.OpenIDConnect.OpenAPISecurityScheme` (`security/oauth2.go`), and `security/oauth2_test.go` and `openapi/build_test.go`. JSON output (`"type":"openIdConnect"`, `"openIdConnectUrl"`) does not change.
- **A3**: Signatures after the rewrite:

  ```go
  func Provide[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption)
  func ProvideWithCleanup[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption)
  ```

  The same way of writing as `api.md` §1.1, where `Override[CurrentUser](app, fake)` specifies T and infers In, also works for `Provide` (`fastapi.Provide[*sql.DB](app, openDB)` can be read as a declaration that "this function supplies `*sql.DB`").

- **B1**: New signatures: `CookieHTTPOnly(on bool)`, `CookieSecure(on bool)`, `CookiePartitioned(on bool)`, `schema.ExcludeUnset(on bool)`, `schema.ExcludeDefaults(on bool)`, `schema.ExcludeNone(on bool)`, `settings.CaseSensitive(on bool)`, `settings.IgnoreEmpty(on bool)`, `settings.RedactInputs(on bool)`. false means "keep the default" (if the same option is passed twice, the later one wins).
- **B3**: The struct tag `max_concurrency=N` (the limit declared at the use site) does not change. Fix the cross-references in `api.md` §5.1 and §5.2.5, and the `di` godoc (the `DepMaxConcurrency` note "give the provider MaxConcurrency instead").
- **B5**: After the rewrite: `func (ws *WebSocket) Shutdown(ctx context.Context, code int, reason string) error`. Give `internal/wsconfig.Closer` the same form, and have uvicorn's `wsRegistry.goodbye` pass the graceful-shutdown ctx.
- **B7 and B8**: Both are renames to avoid misreading. The function does not change. Since their impact is wider than the others, keep the option to drop them open in AR-2.
- **B9**: The name `DocOption` follows the same idea as the root's `DocOption` (Summary and Description can be used on both App and routes): "anywhere a description can be attached".

### 4.3 Deferred to v0.2 or later (can be added or fixed later without breaking)

| ID | Content | Reason |
|---|---|---|
| C1 | Re-export `schema.UUID` at the root (`Date`, `Email`, `HTTPURL` and others are already there) | Adding does not break |
| C2 | `ResponseModelByAlias(bool)` (FastAPI's `response_model_by_alias=`. Already recorded as a follow-up in compat.md) | Adding does not break |
| C3 | `RootPath(string)` AppOption (FastAPI's `FastAPI(root_path=)`) | Adding does not break |
| C4 | An option to replace `schema.Namer` from App (F5 of schema-naming.md). The name follows R-4 as `SchemaNamer(n schema.Namer) AppOption` (not the provisional `WithSchemaNamer`) | Adding does not break. Needs user confirmation (F5) |
| C5 | Move the bridge identifiers of `core` (`Ext…`, `AddExporter`, `WithExtInputs`) into `internal/`, or make `*depgraph.Graph` in `ExtSpec.Check` an opaque type | `core` is outside the compatibility scope (D-060) |
| C6 | Move the engine APIs of `schema` into `internal/` | If v0.1.0 marks them "Unstable" (§3.7), removing the mark later does not break the promise |
| C7 | A public sentinel for rejecting WebSocket Origin (backlog P14-11) | Adding does not break |
| C8 | Allow `middleware.Session` and `User` to be received as DI dependencies (backlog P7-05/06) | Adding does not break |
| C9 | Write fields and methods in the doc of aliases of internal types (such as `schema.Object`) | Documentation only |
| C10 | Docs for the remaining exported fields (such as `openapi` models) | Documentation only |
### 4.4 Not doing

| ID | Content | Reason |
|---|---|---|
| D1 | Unify how `With…` is applied | Can be explained by the three reasons in R-4. D-089 also decided it |
| D2 | The suffix of `middleware.SessionMiddleware` and `AuthenticationMiddleware` | R-11. Collides with types `Session` and `Authentication` |
| D3 | Prefixes of graphql WebSocket-only options | §3.8. Distinction between protocol concept names and general names |
| D4 | Change `HTTPException.Headers` to `http.Header` | C-7. §3.4 |
| D5 | Make graphql, grpcx, and telemetry separate modules | §3.10. Internal bridges would become contracts between modules |
| D6 | Unify option implementations into one kind | The distinction in R-6 is enough. Closing `staticfiles.Option` and others later practically breaks nothing |
| D7 | Create dedicated option types for `Mount`, `WebSocketRoute`, and `Host` | §3.3. Adds one level of composite interface for little reduction in misuse |
| D8 | Rename `grpcx.ErrorHandler` to `ExceptionHandler` | §3.4. The contract differs |
| D9 | Remove `FastAPIError` and `DependencyScopeError.Unwrap` / `Is` | Reproduction of FastAPI's class hierarchy. Causes no harm |
| D10 | Rename `uvicorn.Version` | Corresponds to `uvicorn.__version__`. The godoc explains its meaning |
| D11 | Align the arguments of response constructors (`NewJSONResponse(status, content)` and `NewStreamingResponse(content, mediaType)`) | "Frequently changed values are arguments, the rest are fields" is already consistent |
| D12 | Make `staticfiles.New` not panic | R-3. A wiring error at startup, and `Open` exists |
| D13 | Make `LifespanOption` a structural name | §3.3 |
| D14 | Presets and modes without arguments (`SafeLimits()`, `PythonFloats()`, `ForValidation()`, `StreamReaderKeepOpen()`, `HTTPSRedirect()`, `SessionNoMaxAge()`, `NoLifespan()`, `WithLifespan()`) | Exceptions to R-5 |
| D15 | Put `T` first in route registration type parameters | R-8. Registration follows the function signature order |
| D16 | Give `fastapitest.WebSocketSession.SendJSONBinary` the same `mode` argument as the server side | Test ergonomics. Even Starlette's TestClient rarely uses `send_json(mode=)` |
| D17 | Remove the `With` from `telemetry.With…Provider` | otel convention |

---

## 5. Proposed compatibility policy (to be added to `api.md` as a new section)

### 5.1 Versioning

- The modules are `github.com/shibuiwilliam/fastapi-go` (a single module that includes graphql, grpcx, and telemetry) and the separate module `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet` (tags are `cmd/fastapi-go-vet/vX.Y.Z`). Both versions are raised together.
- Follow semantic versioning. **While v0.x, a minor release (v0.2.0) may break compatibility. A patch release (v0.1.1) does not break it.**
- Breaking changes are written in the "Breaking changes" section of `CHANGELOG.md`, with migration notes (old code -> new code).
- Behavior changes made to match FastAPI (fixing a recorded incompatibility) change observable results (status, JSON, headers, OpenAPI). So they ship in a minor release and are written under "Behavior changes". Security fixes may ship in a patch release.
- Raising the version of tracked FastAPI, Starlette, uvicorn, or pydantic is a minor change. The corresponding versions are written in the table of `CLAUDE.md` §2 and in the godoc of each package (such as `uvicorn.Version`).
- Raising the minimum Go version (the `go` directive in `go.mod`, which supports the latest two releases) is a minor change. Raising dependencies (grpc, otel, gqlparser) is a minor or patch change.

### 5.2 What is guaranteed

**Stable track** (when a minor release breaks something, keep the old name for one minor release by the procedure in §5.4):

- The exported identifiers of the root `fastapi` (names, signatures, and behavior written in godoc).
- The public subpackages `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, and `uvicorn`, and the identifiers of `schema` that are not marked "Unstable".
- The syntax and meaning of tags on input structs (`api.md` §4).
- The CLI `fastapi-go` subcommands, flags, exit codes, and environment variables (`FASTAPI_GO_*`), plus the flags that `uvicorn.Main` interprets and `UVICORN_*`.

**Experimental track** (may break without notice in a minor release. Written in `CHANGELOG`):

- `graphql`, `grpcx` (including `grpcxtest`), and `telemetry`. Move them to the stable track once Q-15 and Q-16 are decided (AR-3).
- Identifiers of `schema` marked "Unstable" (the engine APIs of §3.7).

**Not guaranteed**:

- `core/…` (D-060), `internal/…`, and identifiers with `//fastapi:internal`.
- Diagnostic messages of `fastapi-go-vet` (flags are on the stable track).
- Error messages. However, those that reproduce messages of FastAPI, pydantic, or uvicorn (the `type` and `msg` of 422, the detail of `HTTPException`, the click messages of uvicorn's `ConfigError`, and the log format parts that match uvicorn) follow the messages of the tracked version. They may change when that version is raised.
- The types and messages of the errors inside `BuildError`, the contents of the debug page, performance, and the number and scheduling of goroutines.
- Parts of the OpenAPI output that cannot be compared with FastAPI (the order of items that Go extensions add).

### 5.3 Handling `Deprecated:`

- When renaming or removing an identifier on the stable track, keep the old identifier. Write `// Deprecated: Use X instead.` in the last paragraph of its godoc (Go convention. staticcheck SA1019 and gopls report it), and **remove it in the next minor release** (from v1 on, keep it until the next major release). For the old root names, keep them in the facadegen list, and write `Deprecated:` at the defining location.
- Do not use it on the experimental track or on things that are not guaranteed. Not using `Deprecated:` on `//fastapi:internal` follows item C in layout.md §4.2.
- As of v0.1.0, do not keep any identifier marked `Deprecated:` (A1).

### 5.4 Conditions for v1.0 (guideline)

Decide Q-15 and Q-16, move graphql and grpcx to the stable track, complete the compatibility matrix (P13-04), and release two minor versions in a row with no breaking changes to the root's public API.

### 5.5 Section of rules to add to `api.md`

Add R-1 to R-12 in §2 as "Naming and shape rules for the public API". New public API additions and their reviews refer to this section.

---

## 6. Proposed split of implementation tasks (from P13-10 on)

The DoD of P13-07 (recording in the decision log) is met by approval of this document and by copying it into §7. Implementation is done in the following tasks. P13-10 and P13-11 were split so that they touch no overlapping files, and can run in parallel in the same wave (`api.md` and `site/` are left to P13-13). Both change the public API, so review (R2) checks whether the names and types match Appendix A, whether old names remain, and whether `examples/` use the new forms. Only two places overlap: (1) `OpenIdConnect` in the doc of `core/di.go` (A2) is fixed by P13-10, because A3 is also fixed in the same file. (2) The generated files at the root (`app.go`, `di.go`, and others, whose docs are copied from the defining locations) may change in both tasks, so re-run `go generate ./...` when the wave is integrated.

| ID | Owner | Content | deps | DoD |
|---|---|---|---|---|
| **P13-10** | `impl` (review R2: public API) | Breaking changes in the root, core, and instrumentation: A1 (remove `ErrMultipartNotImplemented`), A3 (type parameter order of `Provide` / `ProvideWithCleanup`), the three Cookie items of B1 (`core/responses`), B3 (`ProvideMaxConcurrency`. `core/di`), B4 (`RequestObserverFromContext`), B5 (`WebSocket.Shutdown(ctx, …)`. Including `internal/wsconfig` and `uvicorn/websocket.go`), B7 (`graphql.FieldSpans`. `graphql/mount.go`, `observe.go`, `bridge.go`, `telemetry/graphql.go`, `telemetry.go`), B8 (`TelemetryOperation`. `telemetry/request.go`, `graphql/observe.go`, including the call sites in `grpcx/methods.go` and `invoke.go`). B4, B7, and B8 touch the same observation files, so they are in one task. Fix `tools/facadegen/api.txt` and run `go generate ./...`, and update `surface.txt`. Update the relevant places in `examples/` (`examples/graphql`) | Approval of P13-07 (AR-2) | The grep for old names returns 0 in source, tests, and `examples/` (except the decision log and CHANGELOG). The facadegen checks pass. T1 (gofmt, vet, `go test -race -count=1`, lint) for the changed packages. `examples/` compile and their tests pass |
| **P13-11** | `impl` (review R2: public API) | Breaking changes in the subpackages: A2 (`openapi.OpenIDConnect`, including `security/oauth2.go`), the `schema.Exclude*` and the three `settings` items of B1, B2 (`schema.ApplyPatch` / `ApplyPatchFrom`), B6 (`fastapitest.WebSocketDenialError`), B9 (`graphql.DocOption` / `NameOption`. `graphql/options.go` only). Update the relevant places in `examples/` | Approval of P13-07 (AR-2) | Same as P13-10 (in the target packages) |
| **P13-12** | `impl` | Godoc cleanup (does not change code behavior): the blank line in the doc of `grpcx.ErrorHandler` (`grpcx/errmap.go:116`); removal of internal IDs (`P…`, `D-…`, `CLAUDE.md`) that appear in `go doc -all`, or their replacement with public explanations; fixing outdated descriptions (`ParameterExamples`, `schema/messages.go`); writing the stable/unstable distinction in the package doc of `schema`, and giving each engine API identifier a unified "Unstable:" paragraph (§3.7); checking the docs of the `core` bridge identifiers; the synchronization contract of `TelemetryData`; renaming the argument `ctx` of `templating.TemplateResponse` to `data`; the docs of the types the root re-exports and of the fields of `schema.ErrorDetail` (§3.9); and describing the naming of WebSocket options in the `graphql.Mount` doc (D3) | P13-10, P13-11 (run after them, because they touch the same files) | Re-run the §3.9 checks of this document (missing docs, first sentence, grep for internal IDs) and confirm that the target counts are 0. `go doc ./schema` shows the stable/unstable distinction |
| **P13-13** | `design` (documents. `site/` is `impl`) | Follow-up on documents: add §5 (compatibility policy) and the R-1 to R-12 sections to `api.md`, and update the names in §2.1, §2.2, §5.1, §8.2, and others to the new ones. Update the `ParallelDependencies()` / `Concurrent()` in `architecture.md` §7, the `telemetry=` line in `docs/compat.md`, and the vet install steps in `cli.md` (`go install …@vX.Y.Z` with a pinned version). The outdated names in `site/docs/` (about 7 pages, including those on Cookie, `settings`, `MaxConcurrency`, `WebSocketDenial`, and `TraceFields`) are fixed by `fa-implementer` (D-088) | P13-10, P13-11 | grep for old names in `docs/` and `site/docs/` returns 0 (except the decision log). `make docs-check` passes |
| **P13-14** | `main` | Release preparation (the step before P13-08): document in `docs/` the procedure to remove `replace` from `cmd/fastapi-go-vet/go.mod` and require the root version; the development `go.work` (created by `make`, or by `go work init` in CI); the `CHANGELOG.md` skeleton (v0.1.0 is the first version, so "Breaking changes" is empty); and the tag order (root, then `cmd/fastapi-go-vet`) | P13-13 | A procedure document exists in which it is confirmed, with a temporary version, that `go install ./cmd/fastapi-go-vet` and `go build` without `replace` pass |

If AR-3 chooses to decide graphql and grpcx, add the decision of Q-15 and Q-16 (the approval record of G-1 to G-5 and RPC-1 to RPC-5, and the implementation of any changes) as P13-15 (`design`). If they are labeled "experimental", P13-12 states in the package docs of `graphql`, `grpcx`, and `telemetry` that they are on the experimental track.

---

## 7. Proposed entries for the decision log

The numbers use the first free number at the time of transcription (below, they are provisionally written as D-1xx).

| Item | Decision | Rationale |
|---|---|---|
| D-1xx (P13-07 a) | Decide the naming and shape rules R-1 to R-12 for the public API (§2 of this document) and add them to `api.md`. New public APIs and their reviews follow them | Generalizes the existing decisions (C-6, D-029, D-074, D-089) and stops the variation between packages |
| D-1xx (P13-07 b) | Before v0.1.0, make the breaking changes A1 to A3 and B1 to B9 (§4.1 of this document) in one batch (part of them dropped according to the result of AR-2) | They cannot be fixed without breaking after publication. Each has little impact |
| D-1xx (P13-07 c) | Compatibility policy (§5 of this document): while v0.x, a minor release may break compatibility, and a patch release does not. Separate the stable track (the root, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, the stable part of `schema`, tags, and the CLI) from the experimental track (`graphql`, `grpcx`, `telemetry`, and the "Unstable" parts of `schema`). Renaming an identifier on the stable track keeps the old name for one minor release with `Deprecated:`. `core/…`, `internal/…`, `//fastapi:internal`, and error messages (except those that reproduce FastAPI and other messages) are not guaranteed | If the scope of promises is not decided before the first tag, narrowing it later becomes a breaking change |
| D-1xx (P13-07 d) | In v0.1.0, do not move the engine APIs of `schema` into `internal/`. Mark them "Unstable" explicitly. Moving them is an optional cleanup for v0.2 or later | Moving them would rewrite most of `schema`. Showing the mark is enough to take them out of the promised scope |
| D-1xx (P13-07 e) | Keep a single module while v0.x (confirmation of D-092). Do not make graphql, grpcx, and telemetry separate modules | graphql and grpcx use the bridges of core, `internal/…`, and the unstable helper APIs of `schema`, and telemetry uses `internal/conninfo`. Splitting would make them contracts between modules |
| D-1xx (P13-07 f) | At release, `cmd/fastapi-go-vet` removes `replace`, requires the root version, and then gets the tag `cmd/fastapi-go-vet/vX.Y.Z`. During development, use `go.work` | `go install …@vX` rejects a module that has `replace` |

---

## 8. Items to confirm (need the user's confirmation)

| ID | Content | Recommendation |
|---|---|---|
| **AR-1** | Whether the compatibility policy (§5) may be added to `api.md`. In particular: (1) while v0.x, a minor release may break compatibility; (2) the distinction between the stable and experimental tracks, with `graphql`, `grpcx`, and `telemetry` on the experimental track; (3) marking the engine APIs of `schema` as "Unstable" and placing them outside the guarantee (not moved to `internal/`); and (4) keeping a single module | As proposed |
| **AR-2** | Whether the breaking changes A1 to A3 and B1 to B9 (§4.1) may be made in one batch before v0.1.0. Specify any you want to drop. In particular, B7 (`TraceFields` -> `FieldSpans`. Two examples and three site pages), which has a wide impact, and B8 (`Operation` -> `TelemetryOperation`), which makes the name longer | A1 to A3 are required. B1 to B6 and B9 are recommended. B7 and B8 are recommended but may be dropped |
| **AR-3** | For the public APIs of graphql and grpcx (G-1 to G-5 of Q-15, and RPC-1 to RPC-5 of Q-16. Provisional under D-094 and D-095): decide them before v0.1.0 with the recommended proposals, or defer the decision to v0.2 and label them as experimental tracks in v0.1.0 | For v0.1.0, label them as experimental and defer the decision to v0.2. The handling of the GraphQL over HTTP version (G-5) and the default gRPC error mapping (RPC-5) should be decided after hearing from users. If you choose to decide them, add P13-15 |

---

## Appendix A. Before and after (if §4.1 is approved)

| Before | After | Package |
|---|---|---|
| `ErrMultipartNotImplemented` | (removed) | `fastapi` |
| `openapi.OpenIdConnect` | `openapi.OpenIDConnect` | `openapi` |
| `Provide[In, T]`, `ProvideWithCleanup[In, T]` | `Provide[T, In]`, `ProvideWithCleanup[T, In]` | `fastapi` |
| `CookieHTTPOnly()`, `CookieSecure()`, `CookiePartitioned()` | `CookieHTTPOnly(bool)`, `CookieSecure(bool)`, `CookiePartitioned(bool)` | `fastapi` |
| `schema.ExcludeUnset()`, `ExcludeDefaults()`, `ExcludeNone()` | `schema.ExcludeUnset(bool)`, `ExcludeDefaults(bool)`, `ExcludeNone(bool)` | `schema` |
| `settings.CaseSensitive()`, `IgnoreEmpty()`, `RedactInputs()` | `settings.CaseSensitive(bool)`, `IgnoreEmpty(bool)`, `RedactInputs(bool)` | `settings` |
| `schema.Patch`, `schema.PatchFrom` | `schema.ApplyPatch`, `schema.ApplyPatchFrom` | `schema` |
| `MaxConcurrency(n)` | `ProvideMaxConcurrency(n)` | `fastapi` |
| `RequestObserverFrom(ctx)` | `RequestObserverFromContext(ctx)` | `fastapi` |
| `(*WebSocket).Shutdown(code, reason)` | `(*WebSocket).Shutdown(ctx, code, reason)` | `fastapi` (`core`) |
| `fastapitest.WebSocketDenial` | `fastapitest.WebSocketDenialError` | `fastapitest` |
| `graphql.TraceFields(bool)` | `graphql.FieldSpans(bool)` | `graphql` |
| `Operation`, `OperationDependencies`, `OperationEndpoint`, `OperationSerialization`, `OperationBackgroundTask` | `TelemetryOperation`, `TelemetryOperationDependencies`, `TelemetryOperationEndpoint`, `TelemetryOperationSerialization`, `TelemetryOperationBackgroundTask` | `fastapi` |
| `graphql.Description` / `TypeName` return value `interface{ … }` | `graphql.DocOption` / `graphql.NameOption` | `graphql` |

## Appendix B. Arguments of FastAPI 0.168.4 and Go options

Arguments extracted from `.ref/fastapi/fastapi/applications.py` and `routing.py` (deprecated ones excluded).

| FastAPI argument | `FastAPI()` | `APIRouter()` | `include_router()` | Route | Go |
|---|:-:|:-:|:-:|:-:|---|
| `telemetry` | ○ | | | | `Telemetry` (AppOption) |
| `debug` | ○ | | | | `Debug` |
| `title` / `version` / `terms_of_service` / `contact` / `license_info` | ○ | | | | `Title` / `Version` / `TermsOfService` / `Contact` / `License` |
| `summary` / `description` | ○ | | | ○ | `Summary` / `Description` (DocOption) |
| `openapi_url` / `openapi_tags` / `servers` / `openapi_external_docs` / `webhooks` | ○ | | | | `OpenAPIURL` / `OpenAPITags` / `Servers` / `OpenAPIExternalDocs` / `Webhooks` |
| `docs_url` / `redoc_url` / `swagger_ui_oauth2_redirect_url` / `swagger_ui_init_oauth` / `swagger_ui_parameters` | ○ | | | | AppOption with the same name |
| `root_path` | ○ | | | | **Not provided** (only the server's `--root-path`. C3) |
| `root_path_in_servers` / `separate_input_output_schemas` | ○ | | | | AppOption with the same name |
| `redirect_slashes` | ○ | ○ | | | `RedirectSlashes` (App only. A router's value has no effect when it is included) |
| `lifespan` | ○ | ○ | | | `Lifespan` (LifespanOption) |
| `middleware` / `exception_handlers` | ○ | | | | `AddMiddleware` / `ExceptionHandler` |
| `prefix` | | ○ | ○ | | `Prefix` (GroupOption) |
| `tags` / `dependencies` / `responses` / `callbacks` / `deprecated` / `include_in_schema` / `generate_unique_id_function` / `max_body_size` / `form_limits` | ○ | ○ | ○ | ○ | `Tags` / `Dependencies` / `Responses` / `Callbacks` / `Deprecated` / `IncludeInSchema` / `GenerateUniqueID` / `MaxBodySize` / `MaxFormFields`, `MaxFormFiles`, `MaxFormPartSize` (Option) |
| `default_response_class` / `response_class` | ○ | ○ | ○ | ○ | `ResponseClass[R]()` (Option) |
| `strict_content_type` | ○ | ○ | (not provided) | (argument of `APIRoute`. Not in the decorator) | `StrictContentType` (Option. Extension for include and routes) |
| `response_model` / `status_code` / `operation_id` / `name` / `response_description` / `openapi_extra` | | | | ○ | `ResponseModel[T]()` / `Status` / `OperationID` / `Name` / `ResponseDescription` / `OpenAPIExtra` |
| `response_model_include` / `_exclude` / `_exclude_unset` / `_exclude_defaults` / `_exclude_none` | | | | ○ | `ResponseModelInclude` and others |
| `response_model_by_alias` | | | | ○ | **Not provided** (C2) |
| `route_class` / `default` / `dependency_overrides_provider` | | ○ | | | Not provided (Go has no subclasses; internal use) |
| `websocket(name, dependencies)` | ○ | ○ | | | `Name` / `Dependencies` on `WebSocketRoute` |
| `frontend(directory, fallback, check_dir)` | ○ | | | | `FrontendDir` / `WithFrontendFallback` / `WithFrontendCheckDir` on `Frontend` |
| (extension) | | | | | `ParallelDependencies` (Option), `SafeLimits` and `BackgroundWorkers` (AppOption), `ParameterExamples` and `BodyExamples` (RouteOption) |
