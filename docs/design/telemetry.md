# Design of telemetry (P12-01)

This document ports FastAPI 0.168's built-in OpenTelemetry integration (`fastapi/telemetry/{_api,_asgi,_runtime}.py`, `docs/en/docs/advanced/opentelemetry.md`, `tests/test_telemetry/`) to Go. The authority for the specification is the source of the reference implementation. The research notes are in `docs/reference/fastapi-core.md` §9. The decision is D-092 (the otel dependency goes in the root go.mod, and the core does not import otel).

## 1. Policy

- **The core does not know otel.** `core` has only two small interfaces (`Instrumentation`, `RequestObserver`) and the call points. The implementation is the `telemetry` package (it depends on the otel api and sdk). Check that `go.opentelemetry.io` does not appear in `go list -deps ./core/... .`.
- **Nothing is paid when disabled.** An App without the `Telemetry` option adds no layer. A call point is one comparison of whether `conninfo.Info.Observer` is nil, and it allocates nothing (`observeOp` only calls `f(ctx)` when `obs == nil`. `core/instrument_bench_test.go` fixes the same allocs/op as `Hello`).
- **The observer of each request is a `RequestObserver`.** The outermost layer returned by `Instrumentation.Wrap` decides whether to observe the request. If it does, `core.ObserveRequest(r, obs)` puts the observer into the context and `conninfo.Info`. This corresponds to FastAPI's `scope["fastapi.telemetry"]`. A mounted child App does not observe twice when it finds an observer. A request that is `exclude`d gets a no-op observer, so that the child App does not observe it (FastAPI sets `scope["fastapi.telemetry"] = None`).

## 2. Shape of the core (`core/instrument.go`)

| Element | Content |
|---|---|
| `Instrumentation` | `Wrap(next http.Handler) http.Handler`, `Startup(ctx)`, `Shutdown(ctx)`. Passed with `Telemetry(inst)` (an AppOption. FastAPI's `telemetry=`). `Wrap` enters the **outermost** layer (outside the server-error layer), so the status after it has become 500 is visible. `Startup` is called by `App.Startup` before the lifespan function, and `Shutdown` is called by `App.Shutdown` after the lifespan ends (FastAPI's lifespan wrapper) |
| `RequestObserver` | `Operation(ctx, op, function) (ctx, end func(err))`, `RouteSelected(route, mount)`, `ValidationFailed(ctx, err)`, `Exception(ctx, err, stack)`, `Data() *TelemetryData` |
| `TelemetryOperation` | `dependencies` / `endpoint` / `serialization` / `background_task` (span names are `fastapi.<op>`) |
| `TelemetryData` | `Request`, `WebSocket`, `Body`, `Values` (a pointer to the input struct), `Errors`. Filled at the same points as FastAPI's `TelemetryData` |
| `ObserveRequest(r, obs)` / `IsObserved(r)` / `RequestObserverFromContext(ctx)` | Used by implementers of `Wrap`. `ObserveRequest` also installs the background task hook (`internal/afterresp.TaskHook`) |

Call points (these correspond to FastAPI's `_operation`, `_route_selected`, `_validation_failed`, `ExceptionTelemetryMiddleware`, and `get_telemetry_data`):

- **dependencies**: `routePlan.buildInput` (HTTP) and `buildWebSocketInput` (WebSocket). In Go, reading and validating the body is in the same call as binding, so the `dependencies` span includes body reading (in FastAPI, it comes after body reading). A body that cannot be read, is too large, or whose client disconnected results in a 4xx, and it is not made a span error (`opError`).
- **endpoint**: The handler call. **serialization**: The part that validates the result with the response model and serializes it (JSON, text, custom classes). It does not exist for routes that return a `Responder` or for streams (FastAPI also has none when a Response is returned).
- **background_task**: `responses.runTask`. `afterresp.TaskHook` looks up the observer, so each `BackgroundTasks` task becomes one span. Tasks run after the response, so they are not included in the length of the server span (same as FastAPI).
- **RouteSelected**: Called when the router matches (an exact match, a partial match that becomes 405, the redirect target of `redirect_slashes`, Frontend). `route` is `pattern.Format()` (`/items/{item_id}`, and `/sub/{path}` for a mount). The observer accumulates the mount prefixes (FastAPI's `_mount_prefix`). Even if a mounted child App has no `Telemetry`, the child's routes are reported when the parent observes.
- **ValidationFailed**: Where a validation error that results in 422 is created (`ServeHTTP`, the JSON error of `fail`, WebSocket).
- **Exception**: `exceptionTelemetryLayer`. Inside the server-error layer, it passes an error that no handler answered (a panic) to the observer, and then panics again. It does not pass `http.ErrAbortHandler`.

Differences (recorded in `docs/compat.md`): Span names, attributes, metric names, and log event names are the same as FastAPI. `code.function.name` is the Go function symbol (`pkg/path.Func`), `error.type` is `pkgpath.TypeName`, and `exception.stacktrace` in the exception log is the Go stack. The server span ends "when the handler returns" (not at the final body send of ASGI).

## 3. The `telemetry` package

```go
tel := telemetry.New(
    telemetry.WithTracerProvider(tp),  // If omitted, uses the global otel.GetTracerProvider()
    telemetry.WithMeterProvider(mp),
    telemetry.WithLoggerProvider(lp),  // If omitted, otel/log/global
    telemetry.Tracing(true), telemetry.Metrics(true), telemetry.Logs(true),
    telemetry.OperationSpans(true),
    telemetry.AutoConfigure(true),     // If omitted, the env var FASTAPI_OTEL_AUTO_CONFIGURE=true
    telemetry.Exclude(func(r *http.Request) bool { return r.URL.Path == "/health" }),
)
app := fastapi.New(fastapi.Telemetry(tel))
data := telemetry.GetTelemetryData(ctx) // Also works from the context of a record in a log processor
```

| FastAPI (`TelemetryConfig`) | Go |
|---|---|
| `tracer_provider` / `meter_provider` / `logger_provider` | `WithTracerProvider` / `WithMeterProvider` / `WithLoggerProvider` |
| `tracing` / `metrics` / `logs` / `operation_spans` (default True) | `Tracing` / `Metrics` / `Logs` / `OperationSpans` |
| `auto_configure` (default is the environment variable. An explicit value overrides the environment variable) | `AutoConfigure` (same) |
| `exclude(scope)` | `Exclude(func(*http.Request) bool)` |
| `get_telemetry_data(context)` | `GetTelemetryData(ctx)` |
| (global propagator) | `WithPropagator`. The default is `otel.GetTextMapPropagator()`. When nothing is set (`Fields()` is empty), it is TraceContext + Baggage (same as the Python default) |
| `OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS` | `New` reads the same environment variable |

**Deciding whether it is enabled** (FastAPI's `NativeTelemetry.enabled` / `__call__`): It observes if at least one of the enabled signals has an explicitly given provider, or has a global provider that is not "unset" (otel's lazy proxy or noop). The check is made per request (a global may be set later), and the result is cached per provider. If there is none, it passes through without putting in an observer.

**Server span**: The name is first `"{METHOD}"` (an unknown method gives `HTTP`, and WebSocket gives `WS`). When the route is decided, it is updated to `"{METHOD} {http.route}"`. The parent is taken from the `traceparent` / `baggage` headers (if there are several `baggage` headers, they are joined with `,`). Attributes: `url.scheme`, `url.path`, `url.query` (the values of `X-Amz-Signature`, `X-Amz-Credential`, `X-Amz-Security-Token`, `sig`, and `X-Goog-Signature` are replaced with `REDACTED`), `http.request.method` (for an unknown method, `_OTHER` and `http.request.method_original`), `network.protocol.version`, `server.address` / `server.port` (from the Host header; if absent, the connection address; if there is no port, the default for the scheme), `http.route`, `http.response.status_code`, `error.type`. WebSocket uses `network.protocol.name=websocket` and does not set `url.path`. A 5xx status, no response started, a panic, or a client disconnect makes the span an error. For WebSocket, only when it exits by a panic. HTTPException and validation errors do not make it an error.

**Metrics** (HTTP only): histogram `http.server.request.duration` (unit s, bounds from 0.005 to 10), and up/down counter `http.server.active_requests`.

**Logs**: `fastapi.validation.failed` (WARN. Attributes are only the error count and `http.route`. Input values are not included), `http.server.request.exception` / `fastapi.websocket.exception` (ERROR. `exception.type` / `exception.message` / `exception.stacktrace`). They are emitted even if the server span is not sampled. A normal WebSocket close (1000 / 1001) is not emitted.

**gRPC calls** (P11-08. `telemetry/rpc.go`): `Wrap` records a request that is `POST` and has a `Content-Type` of `application/grpc` (with `+subtype` or `;params`, and also `application/grpc-web` and `grpc-web-text`) using the **rpc conventions**, not HTTP. Telemetry does not import grpc. It decides only from the Content-Type, the response headers, and `RouteSelected`. The schema is the newer rpc conventions of 1.44.0, the same version as HTTP (`rpc.system.name` and others. The older `rpc.system`, `rpc.service`, `rpc.grpc.status_code`, and `rpc.server.duration` (ms) are not used).
- Span name: `pkg.Service/Method` (`rpc.method`). Until grpcx calls `RouteSelected("/pkg.Service/Method", false)`, it is `grpc`. If it is never called (a method the server does not have), it stays `grpc`. The parent is taken from `traceparent`, as with HTTP (the metadata is HTTP/2 headers).
- Attributes: `rpc.system.name=grpc`, `rpc.method` (if not called, `_OTHER` and `rpc.method_original`), `rpc.response.status_code` (the code name, such as `OK` or `NOT_FOUND`), `error.type` (only on failure. Same names), `server.address` / `server.port`, `network.peer.address` / `network.peer.port` (the connection address). `http.*` and `url.*` are not set. Metadata (including `authorization`) and messages are never included.
- Code: The response's `Grpc-Status` (in the trailer, or in the headers for Trailers-Only. It is read from the response writer's header map after the handler returns. Also checks the ones with `http.TrailerPrefix`). If there is none, the HTTP status is mapped with the gRPC specification's table (400 Internal, 401 Unauthenticated, 403 PermissionDenied, 404 Unimplemented, 429, 502, 503, and 504 Unavailable, others Unknown). If the response is not complete (200 with no trailer) or the value is invalid, the code is `UNKNOWN`. A panic gives `INTERNAL`.
- Failure: `UNKNOWN`, `DEADLINE_EXCEEDED`, `UNIMPLEMENTED`, `INTERNAL`, `UNAVAILABLE`, and `DATA_LOSS` set the span status to Error and add `error.type`. Other codes are treated as answered to the client, and the status is Unset.
- Metrics: histogram `rpc.server.call.duration` (unit s, bounds the same as HTTP). Attributes are `rpc.system.name`, `rpc.method` (unknown is `_OTHER`. Unlimited names that the caller can choose are not included), `rpc.response.status_code`, and `error.type`. HTTP metrics (`http.server.*`) are not emitted, and there is no active-count counter. `rpc.server.request.size` / `response.size` are not implemented.
- Logs: `fastapi.validation.failed` (WARN. `rpc.method` and the error count), `rpc.server.call.exception` (ERROR. `rpc.method` and `exception.*`).
- Operation spans (`fastapi.dependencies` / `endpoint` / `serialization`) are reported by grpcx through `RequestObserver.Operation` (grpc.md §9.12). Exclusion (`Exclude`) and enabling or disabling each signal are the same as HTTP.

**Automatic configuration** (`Startup`): When `AutoConfigure` is true and `OTEL_SDK_DISABLED` is not true, for each signal it checks `OTEL_EXPORTER_OTLP_{TRACES,METRICS,LOGS}_ENDPOINT` (if absent, `OTEL_EXPORTER_OTLP_ENDPOINT` with `/v1/<signal>`), and adds an OTLP **http/protobuf** exporter. `OTEL_{signal}_EXPORTER` is `otlp` (default) or `none`. The only protocol is `http/protobuf`. Others are warned about and not configured (FastAPI prints an error message but does not stop startup). If a provider is given explicitly, processors or readers are added to it. If not, an SDK provider is created and registered globally (if one is already set, it is added to that). What was added is flushed with `ForceFlush` and stopped with `Close(ctx)` in `Shutdown`. Each provider gets an addition only once.

- Added dependencies: the `go.opentelemetry.io/otel` family (api, sdk, sdk/metric, log, sdk/log, the three OTLP/HTTP exporters, and `sdk/trace/tracetest` for tests). `go.opentelemetry.io/otel` uses 1.46.0. (1.47 and later require go 1.26, which does not match `go 1.25` in `go.mod`. 1.46.0 was released on 2026-08-25.) The OTLP exporters depend on protobuf and gRPC transitively.

## 4. GraphQL operations (P10-10. `telemetry/graphql.go`)

Operations of a schema mounted with `graphql.Mount` appear as operation spans under the HTTP server span (`POST /graphql`). `reqState` implements the two methods of `graphql.TraceObserver` (`GraphQLOperation` and `GraphQLField`, using basic types only), so `telemetry` does not import `graphql`. For the whole integration, see `docs/design/graphql.md` §8.6.10.

Follows the OpenTelemetry semantic conventions for GraphQL (`graphql.*`. In this version, the schema 1.44.0 still has stability development):

| Target | Span name | Attributes |
|---|---|---|
| operation | `{graphql.operation.type} {graphql.operation.name}` (if anonymous, `{type}`; if it fails before an operation is selected, `graphql`) | `graphql.operation.type` (`query`, `mutation`, `subscription`), `graphql.operation.name` (when there is a name), `graphql.document` (only when `GraphQLDocument(true)`). On failure, `error.type` and status Error |
| Document compilation | `fastapi.graphql.parse` and `fastapi.graphql.validate` (only for requests that were not in the cache. Children of the operation) | None (`code.function.name` is not set either) |
| Resolver (`graphql.FieldSpans(true)`) | Schema coordinate (`Query.item`) | `graphql.field.coordinate`, `graphql.field.name`, `graphql.field.type` (the return type), `graphql.field.path` (`items.0.name`). The conventions have no span for fields, so the names follow OpenTelemetry's JavaScript GraphQL instrumentation. On failure, `error.type` and status Error |

- The kind is INTERNAL (the HTTP server span is the parent). The conventions assume SERVER, but INTERNAL is correct in this position (same as the gRPC operation span).
- **Operation spans follow `OperationSpans(false)`, `Tracing(false)`, and `Exclude`** (the same `opTracer` as other operation spans). `GraphQLDocument` defaults to false. The document is the string exactly as the client wrote it, and literals may contain secrets. Variable values are never output, under any setting.
- The definition of failure is as in graphql.md §8.6.10. An answer (`*graphql.Error`, and an `HTTPException` below 500) and a request error (syntax, validation, variables, constraint tags) are not failures, and they do not make the operation span an Error. Request errors and argument validation errors emit `fastapi.validation.failed` (WARN, with the count and `http.route`). An error with no answer emits `http.server.request.exception` (ERROR. `exception.*`), and **the HTTP server span also becomes an Error** (same handling as a REST 500. The HTTP status stays 200).
- A subscription is one span for the whole operation (WebSocket and SSE. It ends when the connection ends or when the client sends `complete`). It does not create a span per event. A batch gets one span per operation.
