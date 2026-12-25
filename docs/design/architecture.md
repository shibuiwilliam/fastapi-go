# Purpose and architecture (original CLAUDE.md §1, §4, §6, and §7)

This document moves over, word for word in PH-09 (2026-12-23), the original `CLAUDE.md` §1 (Purpose), §4 (Architecture), §6 (Python to Go mapping), and §7 (Goroutine usage policy). The sections with the same numbers in `CLAUDE.md` keep only the key points.

- **Section numbers are the same as in the original `CLAUDE.md`.** References such as "CLAUDE.md §4.3" and "CLAUDE.md §7" point to §4.3 and §7 of this document.
- **When to read it**: when deciding or implementing where packages go and which layers request handling uses (P1, P2, P3, P7, and so on), when designing something that uses goroutines, when checking how a Python concept maps to Go, and when checking the details of the definition of success or the non-goals.
- **Where the authority lies**: the authority for the public API is [`api.md`](api.md). The history of design decisions is the decision log in `PLAN.md`. If this document differs from them, they win, and this document is fixed (when you fix it, also update the key points in `CLAUDE.md`). The first sentence of §1 and the "Non-goals" are also kept word for word in `CLAUDE.md` §1, so when you change them, fix both.
- Unless noted otherwise, "§N" in the text is a section number of the original `CLAUDE.md`. §2, §3, and §10 to §14 are in `CLAUDE.md` (the second half of §2 is in [`../README.md`](../README.md) §2). §5 is in Appendix A of [`api.md`](api.md). §8 and §9 are in [`graphql.md`](graphql.md) and [`grpc.md`](grpc.md). §15 and §16 are in [`../harness/`](../harness/).

---

## 1. Purpose

FastAPI Go is a REST API framework that reimplements, in Go, Python's **FastAPI** (with its base, Starlette and Pydantic) and the ASGI server **uvicorn**.

- Provides **the same features, extensibility, interfaces, and developer experience as FastAPI**. Just by declaring types, you get the following.
  - Request parsing and validation
  - Dependency injection (DI)
  - Automatic OpenAPI 3.1 generation
  - Swagger UI / ReDoc
- **Make the most of Go's strengths.**
  - With no GIL, goroutines can process work truly in parallel.
  - Static types and generics make it type safe.
  - Compiles everything at startup, and keeps the overhead of request handling small.
  - Can be distributed as a single binary.
- Bundles a **server equivalent to uvicorn** as the `uvicorn` package. It reproduces uvicorn's settings, lifecycle, and runtime behavior.
  - Runtime behaviors reproduced: graceful shutdown, proxy headers, workers, reload, and access log.
- **Includes GraphQL and gRPC as standard.** They run on the same model definitions, the same DI, and the same validation engine as REST.

### Definition of success
1. Samples equivalent to each page of the official FastAPI documentation (`docs/en/docs/tutorial`, `advanced`) can be written in FastAPI Go. For the same request, the following match.
   - Status code
   - JSON (including the format of validation errors)
   - Main headers
   - An equivalent OpenAPI document
2. Throughput and latency are much better than FastAPI + uvicorn. The target is 10x or more on representative benchmarks.
3. It feels natural to Go developers. Specifically, it meets the following points.
   - Compatible with `net/http`
   - Accepts `context.Context`
   - Returns errors as `error`
   - Complete with only the standard tools (`go build` / `go test`)

### Non-goals
- Source compatibility with Python code, and interoperability with the Python runtime.
- Reproducing the ASGI protocol itself. In Go, `http.Handler` plays the role of ASGI.
- Pydantic v1 compatibility.
- Deprecated APIs of FastAPI and Starlette (`on_event`, `example=`, `regex=`, `ORJSONResponse`, `routes=`, and so on).
- Imitating implementation tricks specific to Python (threadpool, anyio, ContextVar tricks, and so on).

---

## 4. Architecture

### 4.1 Layer mapping

```
 Python                          Go (FastAPI Go)
 ─────────────────────────────── ───────────────────────────────────────────────────────
 uvicorn (ASGI server)       →   uvicorn/        net/http.Server-based server, CLI, supervisor
 ASGI (scope/receive/send)   →   net/http        http.Handler / ResponseWriter / Hijacker / context
 Starlette (toolkit)         →   core/ (Request/WebSocket, responses, data structures), internal/routing,
                                 middleware/, staticfiles/, templating/
 Pydantic                    →   schema/         validation, type conversion, serialization, JSON Schema
 FastAPI                     →   core/ (App, APIRouter, DI, exceptions), openapi/, security/, fastapitest/
                                 (all public names come from the facade in the root fastapi. The role is the same as fastapi/__init__.py.
                                  The split under core/ (datastructures, responses, exceptions, di) and the move into internal/
                                  (conninfo, params, depgraph) are done. See layout.md §3.2)
 (extensions)                →   graphql/, grpcx/, telemetry/, settings/, cmd/fastapi-go/
```

### 4.2 Directory layout (target)

```
fastapi-go/                      module github.com/shibuiwilliam/fastapi-go
├── doc.go                       package fastapi: facade of the public API (only the package doc is handwritten)
├── app.go di.go requests.go     generated by tools/facadegen from tools/facadegen/api.txt
│   responses.go                 type aliases and function wrappers (DO NOT EDIT)
├── core/                        implementation package (public, but compatibility is not guaranteed. Users do not import it)
│   ├── *.go                     package core: App, APIRouter, options, route registration, resolution, include, Mount,
│   │                            Request, WebSocket, pipeline, lifespan, exception handlers, Provide/Override,
│   │                            encoders, building of the route dependency graph (di_graph.go)
│   ├── datastructures/          Headers, QueryParams, FormData, URL, URLPath, UploadFile, State (Starlette's datastructures)
│   ├── responses/               Responder, each response class, Cookie, BackgroundTasks, streams (Starlette's responses and background)
│   ├── exceptions/              HTTPException and other exception types, BuildError (FastAPI's exceptions)
│   ├── di/                      DI declaration types (Scope, Cleanup, Dependency, Dep, Security, ProvideOption, and others)
│   └── testdata/                golden files (bind, response, mount) and generator scripts
├── schema/                      Equivalent to Pydantic (public package. Can be used on its own)
├── openapi/                     OpenAPI 3.1 model (order preserved), generator, Swagger UI/ReDoc
├── security/                    APIKey*, HTTPBasic/Bearer/Digest, OAuth2*, OpenIDConnect
├── middleware/                  cors, gzip, trustedhost, httpsredirect, sessions,
│                                authentication, proxyheaders, bodylimit
├── staticfiles/  templating/    StaticFiles (supports fs.FS / embed.FS), html/template
├── fastapitest/                 TestClient (in-process, WebSocket, lifespan)
├── settings/                    Equivalent to pydantic-settings / Starlette Config
├── telemetry/                   OpenTelemetry integration (dependency: go.opentelemetry.io/otel)
├── uvicorn/                     server core, Config, CLI flags, logs, supervisor (workers/reload)
├── graphql/                     code-first GraphQL (dependency: gqlparser)
├── grpcx/                       gRPC integration (dependencies: google.golang.org/grpc, protobuf)
├── internal/
│   ├── conninfo/                per-connection information (equivalent to the ASGI scope) and URL derivation
│   ├── params/                  parsing of input structs (Dependant) and binding (path, query, header, cookie, body)
│   ├── depgraph/                providers, override table, dependency graph compilation, checks for missing providers
│   ├── reflectx/                tag parsing, name conversion, field plans
│   ├── routing/                 path compilation, convertors, matchers, url_path_for
│   ├── wsproto/                 implementation of RFC 6455 / RFC 7692
│   ├── multipart/               form parser with streaming and limits
│   ├── jsonx/                   JSON codec abstraction, ordered objects
│   ├── urlx/                    URL (splitting and joining)
│   ├── respx/                   parts such as Cookie and quote
│   ├── srverr/                  parts for server errors (panic recovery)
│   ├── afterresp/               processing after sending (BackgroundTasks, cleanup)
│   └── exitstack/               LIFO cleanup stack
├── cmd/fastapi-go/              CLI: dev / run / openapi / proto / sdl / new
├── examples/                    ports of each official tutorial page (one page, one directory)
├── compat/                      differential test harness against Python FastAPI (for development only)
├── docs/                        design/, reference/, harness/, compat.md (list of intentional incompatibilities)
├── tools/facadegen/             generator for the root facade (generated from api.txt. The public surface is surface.txt)
├── tools/harness/               CLI of the development harness (stdlib only. §16)
├── scripts/harness              wrapper for the harness CLI (caches the build)
├── .claude/                     agents/ (fa-*), skills/, workflows/, settings.json (§16)
├── .harness/                    harness run records and handoffs (gitignore)
└── .ref/                        clone of the reference implementations (gitignore)
```

All public names are under `fastapi.*`. The Starlette layer is not made into a separate package for users. In Go, `net/http` takes on much of Starlette's role. The implementation lives in `core/` (with `core/datastructures`, `core/responses`, `core/exceptions`, and `core/di` under it) and in `internal/`. The root is a facade that re-exports them (D-059, D-060). The split into `core/datastructures`, `core/responses`, `core/exceptions`, and `core/di` (S2), and into `internal/conninfo`, `internal/params`, `internal/depgraph` (S3-S5), and `internal/dispatch` (S6; the request-time router and the reverse-URL lookup) is done. `mount.go` and `App.URLPathFor` remain in `core/`. For the layout and the stages, see [`layout.md`](layout.md) §3, §5, and §6.

### 4.3 Request flow

```
uvicorn.Server   connection tracking / limit_concurrency / proxy headers / default headers / access log
 └→ App.ServeHTTP
     ServerError        panic recovery, 500 handler, traceback page in debug mode (outermost layer)
     ExceptionTelemetry only when telemetry is enabled
     AppBodyLimit       max_body_size (app level)
     user middlewares   middleware added later with AddMiddleware is outer (the same as FastAPI)
     Exception          HTTPException / RequestValidationError / ExceptionHandler[E]
     ExitStack          closing of UploadFile, and so on
     Router             FULL match → PARTIAL (405) → redirect_slashes (307) → frontend → 404
      └→ Route          BodyLimit(route) → request handler:
           read body → dependency resolution (function / request scope cleanup stacks)
           → handler execution → serialization (response model / JSONL / SSE / Responder pass-through)
           → function-scope cleanup (before sending) → response sent
           → BackgroundTasks → request-scope cleanup (after sending. If there are tasks, after the last task. api.md §5.2.3)
```

---

## 6. Python to Go mapping

| FastAPI / Starlette / Pydantic / uvicorn | FastAPI Go |
|---|---|
| `async def` / `def` endpoints | A plain function. Each request runs in its own goroutine, so no distinction is needed |
| threadpool (`run_in_threadpool`) | Not needed (goroutines) |
| Type hints and `Annotated[...]` | struct tags + generics (`In` / `Out` type parameters) |
| `BaseModel` / `Field()` | struct + tags (`schema` package) |
| `model_validator` / `field_validator` | `Validate() error` / `UnmarshalText` on a custom type |
| `Depends(func)` / class dependencies | `fastapi.Provide(r, fn)` / struct dependencies (`depends:""`) |
| `yield` dependencies | `fastapi.Cleanup` / `Cleanup(ctx, err)` hook |
| `AsyncExitStack` | `internal/exitstack` (two levels: function and request) |
| `app.dependency_overrides[f] = g` | `fastapi.Override[T](app, g)` |
| `raise HTTPException(...)` | `return ..., fastapi.NewHTTPException(...)` |
| `@app.exception_handler(E)` | `fastapi.ExceptionHandler[E](app, fn)` |
| Generators (`yield` for JSONL / SSE) | `iter.Seq[T]` / `iter.Seq2[T, error]` |
| ContextVar | `context.Context` |
| ASGI scope | `*http.Request` + values in the context (route, root_path, state) |
| `lifespan` async context manager | `fastapi.Lifespan(func(...) (State, ShutdownFunc, error))` |
| `TestClient` | `fastapitest.New(t, app)` |
| `jsonable_encoder` | `fastapi.JSONableEncoder` |
| `UploadFile` (SpooledTemporaryFile) | `*fastapi.UploadFile` (moved to a temporary file once it exceeds 1 MiB) |
| `uvicorn main:app --port 80` | `uvicorn.Main(app)` + `go run . --port 80` |
| `uvicorn --reload` / `fastapi dev` | `fastapi-go dev` |
| WSGIMiddleware | Any `http.Handler` with `app.Mount` |

---

## 7. How to use goroutines (value specific to Go)

1. **Parallelism at the request level.**
   - net/http assigns a goroutine to each connection (to each stream in HTTP/2), so one process can use all cores.
   - There is no throttling from the sync / async distinction or from a threadpool limit (anyio's default of 40).
   - uvicorn's `--workers` is not for "using multiple cores". It becomes an option for process isolation and for recycling during long-running operation.
2. **Parallel dependency resolution (opt-in).**
   - Sibling nodes in the dependency DAG that do not depend on each other are resolved concurrently with `errgroup`. A per-request cache runs once, using singleflight.
   - The order of errors and cleanups is fixed in **declaration order** to keep it deterministic.
   - There are two ways to enable it.
     - Set `fastapi.ParallelDependencies(true)` on the app, router, or route (takes a bool. R-5 in api.md §14).
     - Add `fastapi.Concurrent(true)` to a provider (for dependencies that do I/O).
   - **The default is sequential** (Q-03: a benchmark confirmed that when dependencies are CPU-bound only, parallel is a disadvantage, and it helps only when waiting on I/O. So it is opt-in). For details, see api.md §5.2.6.
   - What may run in parallel is a set of consecutive sibling uses. Subtrees that touch `*Response` / `*BackgroundTasks`, subtrees that include `nocache`, and uses that have `max_concurrency` and a cleanup are resolved sequentially in their original position. The response, the order of 422 errors, the reported error (the first failure in edge order), and the cleanup order (reverse of resolution order) are the same as in sequential resolution.
3. **lifespan dependencies are resolved in parallel at startup** (this shortens initialization of things such as DB pools and cache clients).
4. **`max_concurrency`** is implemented with a semaphore per dependency (`chan struct{}`). Acquisition respects the ctx.
5. **BackgroundTasks**
   - Runs in a goroutine after the response completes. The order within one request is sequential, the same as FastAPI.
   - Tracked in the app's task registry, and graceful shutdown waits for completion.
   - A worker pool with a limit is also provided as an option.
6. **Streaming**
   - Backpressure comes from a producer goroutine and a channel with buffer 1.
   - A ticker is used for the SSE keepalive.
   - When the client disconnects, cancel the ctx so that the producer is reliably stopped.
7. **GraphQL**: sibling fields of a query are resolved in parallel (with a limit). Mutations run serially, as the spec requires. N+1 is resolved with the batch window of DataLoader.
8. **gRPC**: uses a goroutine per stream. HTTP/2 multiplexing runs on the same port as REST.
9. **Rules for concurrency safety**
   - The App is immutable after `Build()` (adding routes swaps in a new copy atomically, copy-on-write).
   - Request state is not shared.
   - Caches use `sync.Map` / `atomic`.
   - **Every goroutine has an owner and an exit path.**
   - `-race` is required in CI.
