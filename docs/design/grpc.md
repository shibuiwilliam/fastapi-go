# gRPC design (`grpcx/`)

The initial design in the original `CLAUDE.md` §9 (moved in PH-09; the original text is in appendix A) was rewritten in P11-01 (2026-12-24) as a design at a level of detail that can be implemented. `CLAUDE.md` §9 keeps only the key points.

- **Status**: design (P11-01). The proposed update to decision log D-008 and the new proposed decisions are in §9.19. **RPC-1 to RPC-5 (§9.19.2), which affect the public API and dependencies, await the user's confirmation**. P11-02 and later do not start until they are confirmed (the IDs use the RPC- prefix to tell them apart from G-1 to G-5 in graphql.md).
- **When to read**: all P11 (gRPC) tasks. The unified handler is in [`api.md`](api.md) §1.5, DI in api.md §5, errors in api.md §7, HTTP/2 and uvicorn in api.md §2.5 ("TLS and HTTP/2") and D-063, and layers and locations in [`layout.md`](layout.md) §3.
- **Section numbers**: The §9 of the original `CLAUDE.md` is kept, and 9.x sections are placed under it (the existing reference "grpc.md §9" still works as is).
- **Basis**: The sources of grpc-go v1.84.1 and protobuf-go v1.36.12 (downloaded with `go mod download` into `$GOMODCACHE`), the gRPC over HTTP/2 specification (`PROTOCOL-HTTP2.md`), the gRPC-Web specification (`PROTOCOL-WEB.md`), the Connect protocol specification, and the spike for this task (§9.1.2, appendix B). FastAPI has no gRPC, so there are two sources of truth for observable behavior: **"the gRPC specification and grpc-go's behavior", and "the meaning of validation, DI, and errors, the same as REST"**.

---

## 9. gRPC design (`grpcx/`)

### 9.0 Conclusion (summary)

| Item | Decision (recommended) | Section |
|---|---|---|
| Dependencies and versions | `google.golang.org/grpc` **v1.84.1** (v1.85 and later require `go 1.26`, which conflicts with this project's `go 1.25`. The root go.mod already has v1.83.1 as an indirect dependency through the OTLP exporter of telemetry), `google.golang.org/protobuf` **v1.36.12**, `google.golang.org/genproto/googleapis/rpc` (for `errdetails`. Already indirect). grpcx is placed in the same module | §9.1.1, RPC-3 |
| Same port | **Implement a custom gRPC transport on top of net/http** (grpc-go's `ServeHTTP` is not used). `*fastapi.App` passes requests with `Content-Type: application/grpc*` to grpcx **before the middleware** | §9.2, §9.9 |
| Dedicated port | **grpc-go's native transport** (`*grpc.Server`). `(*grpcx.Server).NativeServer` serves the same services (when performance is needed. R-03) | §9.10 |
| Standard mode | `*grpcx.Server` implements `grpc.ServiceRegistrar`. `pb.RegisterGreeterServer(grpcx.Of(app), impl)`. `grpcx.Register(app, pb.RegisterXServer, impl)` is not adopted because its type cannot be inferred (confirmed in the spike) | §9.3.2, RPC-2 |
| Code-first | `svc := grpcx.NewService("items.v1.ItemService")`, `grpcx.Unary` / `ServerStream` / `ClientStream` / `BidiStream`, `grpcx.Of(app).Mount(svc)`. The descriptor is built as a `FileDescriptorProto` from the Go types and `pb:"N"` tags, and validated with `protodesc.NewFile` | §9.3.3, §9.5 |
| Codec | **A custom codec that uses protowire** (a plan compiled for each type). dynamicpb is used only for interoperability tests | §9.6 |
| DI, validation, errors | Uses the same engine as REST. **It shares the `//fastapi:internal` bridge in core (`ExtInputs` / `ExtSession`, P10-11) that GraphQL also uses, and adds the five points that gRPC needs (dispatch before the middleware, inputs attached to the App, exclusion of field-level binding, two-stage cleanup, and sessions outside a route)**. The only addition to the public API is `(*App).RequiresHTTP2` | §9.2.3, §9.7, RPC-1 |
| Errors | `*status.Status` → as is, `grpcx.ErrorHandler` → the user's mapping, `*HTTPException` → table 9.8.2, validation error → `InvalidArgument` + `google.rpc.BadRequest`, panic → `Internal`, others → `Unknown` + `err.Error()` (same as grpc-go) | §9.8, RPC-5 |
| Unified handler | The same `func(ctx, In) (Out, error)` can be passed to `fastapi.Get` / `grpcx.Unary` / `graphql.Query`. As with GraphQL, only the injected types `HTTPConnection` and `SecurityScopes` are allowed, and `*Request`, `*Response`, `*WebSocket`, and `*BackgroundTasks` cause a Build error | §9.4, §9.13, RPC-4 |
| Reflection, health, `.proto` | `grpcx.Reflection(true)` (uses a descriptor resolver for each App), `grpcx.Health(true)` (`grpc/health`), `grpcx.ProtoURL("/proto")` and `(*Server).ProtoFiles()` (for the CLI) | §9.11 |
| Telemetry and logging | Dispatch is placed inside `Instrumentation.Wrap` (P12-01), so the telemetry server span also covers gRPC (switches to the rpc conventions based on Content-Type). grpcx reports the operation spans of `RequestObserver` (dependencies, endpoint, serialization), and validation failures and errors. User interceptors take grpc-go types as they are | §9.12 |
| gRPC-Web / Connect (P11-10) | gRPC-Web (binary and text, unary and server-stream) is implemented (same port only. It can be turned off with `GRPCWeb(false)`). Connect was deferred because it needs the proto3 JSON mapping | §9.16 |
| Tasks | Adds the gRPC extensions of the core bridge (proposed P11-11, after P10-11) and the auxiliary schema API (proposed P11-12), and revises the deps and content of P11-02, P11-04 to P11-08, and P11-10 | §9.15 |

### 9.1 Premises and basis

#### 9.1.1 Dependencies and versions

| Module | Version | Release date | `go` directive | Reason |
|---|---|---|---|---|
| `google.golang.org/grpc` | v1.84.1 | 2026-12-09 | `go 1.25.0` | The latest version that is at least 14 days old and works with this project's `go 1.25`. v1.85.0 (2026-10-27) and v1.85.1 (2026-12-09) require `go 1.26.0`. v1.86.0 (2026-12-11) is less than 14 days old |
| `google.golang.org/protobuf` | v1.36.12 | 2026-08-10 | `go 1.23` | The latest stable version (v1.37.0-rc.1 is an RC) |
| `google.golang.org/genproto/googleapis/rpc` | The version in go.mod as is (in the working tree on 2026-12-24, `v0.0.0-20260819154853-08b0e4226688` through telemetry. It is newer than `v0.0.0-20260706201446-f0a921348800`, which grpc-go v1.84.1 requires) | — | — | grpc-go's `status` already uses it. grpcx imports `errdetails` (`google.rpc.BadRequest`). No new module is added |

- The root `go.mod` already includes `google.golang.org/grpc` v1.83.1, `google.golang.org/protobuf` v1.36.12, `genproto/googleapis/rpc`, `golang.org/x/net`, and others as indirect dependencies of the OTLP exporter added by the telemetry in P12-01 (D-092). grpcx makes these direct dependencies and raises grpc to v1.84.1 (MVS. If added alone, the indirect dependencies would be `golang.org/x/net` v0.57.0, `x/sys` v0.47.0, and `x/text` v0.40.0, all with `go 1.25.0`. Confirmed with `go mod tidy` in the spike). Core packages do not import these (the depguard `core` rule stays as is). If a user does not import grpcx, they are not included in the build.
- **Risk**: grpc-go's `go` directive may overtake this project's minimum version (proposed R-xx, §9.18). Stay on the 1.84 line until this project moves to `go 1.26`.
- Add `google.golang.org/genproto/googleapis/rpc` to the depguard `grpcx` rule (RPC-3).

#### 9.1.2 Spike (done in this task. The code is in the session scratchpad. Key points are in appendix B)

| Check | Result |
|---|---|
| Custom transport (a net/http handler that implements `grpc.ServiceRegistrar`) serves protoc-generated code (`interop/grpc_testing.TestService` of grpc-go) | The standard grpc-go client passes unary, unimplemented methods (`Unimplemented`), and bidi |
| grpcurl, the same way (reflection uses a bidi stream) | `list`, `describe`, the health `Check`, and unary calls from JSON pass |
| Performance (unary, 32 bytes, including the grpc-go client, on a shared 18-core machine. High variance) | Native `grpc.Server` 20 to 37 µs/op, 149 allocs. Custom (net/http) 43 to 49 µs/op, 159 to 167 allocs. grpc-go's `ServeHTTP` 50 to 60 µs/op, 214 to 222 allocs. Bidi round trips are all 65 to 75 µs, so the difference is small |
| Dynamically built `FileDescriptorProto` (proto3, `optional`, map, oneof, enum, import of `google/protobuf/timestamp.proto`) | `protodesc.NewFile` passes. **If a real oneof is not declared before the synthetic oneofs (proto3 `optional` `_name`), it is an error** (`must be declared before synthetic oneofs`) |
| Native `grpc.Server` + dynamic `grpc.ServiceDesc` + delegating codec (`grpc.ForceServerCodecV2`) | Passes with the dynamicpb client |
| Reflection with a resolver for each App (the generated `protoregistry.Files` → `protoregistry.GlobalFiles`) | `ListServices` and the code-first files (including the dependency `timestamp.proto`) are returned |
| Type inference of the public API | `Unary` / `ServerStream` / `ClientStream` / `BidiStream` can be inferred. `Register[S any](app, func(grpc.ServiceRegistrar, S), impl S)` cannot be inferred, because the concrete type of `impl` does not match `S` (an interface) (`type *greeter of &greeter{} does not match inferred type TestServiceServer for S`) |

Conclusion: grpc-go's `ServeHTTP` is slow because it uses 3 goroutines and writes through a channel (`internal/transport/handler_server.go`). The custom implementation is faster than that, but about 1.3 to 2.4 times slower than native (the cost of the net/http HTTP/2 server). So **the same port uses the custom transport, and the dedicated port uses native**.

### 9.2 Overall structure

#### 9.2.1 Two transports

| | Same port (default) | Dedicated port (opt-in) |
|---|---|---|
| Implementation | grpcx's custom transport (HTTP/2 on net/http. Served by uvicorn) | grpc-go's `*grpc.Server` (the user calls `Serve(lis)`) |
| How to enable | Enabled by calling `grpcx.Of(app)` (disabled with `SamePort(false)`) | `gs, err := grpcx.Of(app).NativeServer(opts...)` |
| HTTP/2 | uvicorn enables it automatically through `HTTP2Requirer` (h2c with prior knowledge for plaintext, `h2` via ALPN for TLS. D-063) | grpc-go's own |
| Connection passed to DI | A real `*http.Request` | A `*http.Request` synthesized from the metadata and peer (§9.10) |
| grpc-go's `ServerOption` (keepalive, `StatsHandler`, credentials, etc.) | Not usable (HTTP/2 settings are in uvicorn) | Usable |
| Performance | HTTP/2 on net/http | grpc-go native (about 1.3 to 2.4 times faster for unary. §9.1.2) |
| gRPC-Web (P11-10) | Served (default. Stop it with `GRPCWeb(false)`. Both HTTP/1.1 and HTTP/2. §9.16) | Not served |

In both cases, method execution (decoding, validation, DI, handlers, error mapping, interceptors, logging, operation spans) is done by **the same code** (the "invoker" in §9.7). The transports differ only in frame reading and writing, headers and trailers, compression, and extracting the deadline.

#### 9.2.2 Request flow (same port)

Protocol dispatch is added to the flow in `architecture.md` §4.3.

```
uvicorn.Server (httpguard: access log, default headers, limits)
  └ *fastapi.App.ServeHTTP (Build on first request)
       └ Instrumentation.Wrap (P12-01. Only when Telemetry is attached. Server span)
            ├ [new] Protocol dispatch: ask ExtProtocol.MatchRequest(r) in the order attached; if true, end with ExtProtocol.ServeHTTP
            │      └ grpcx (custom transport)
            │           log → panic recovery → frame reading → [code-first] decode
            │           → user interceptor → validation, metadata, DI (core bridge) → handler
            │           → function-scope cleanup → send → status (trailer) → request-scope cleanup
            └ Otherwise (REST): ServerError → ExceptionTelemetry → AppBodyLimit → user middlewares → Exception → ExitStack → Router → Route
```

- **gRPC does not go through the middleware stack.** Reasons: (1) HTTP middleware (CORS, Session, `AuthenticationMiddleware`, `HTTPMiddleware`) writes HTTP error responses and breaks gRPC responses, which require trailers. `HTTPMiddleware` wraps the downstream in a coroutine and does not guarantee trailers or full-duplex streams. (2) The App's `MaxBodySize` is a limit on the whole request and cuts off long client streams. The gRPC limit is per message (§9.9.5). (3) This is the same as grpc-go's recommended setup (dispatch by Content-Type first, then the multiplexer). Cross-cutting concerns are written as gRPC interceptors (§9.12).
- **Warning (security): Because middleware does not apply, authentication and authorization do not apply either.** Authentication (`AuthenticationMiddleware`, Security dependencies), CORS, `TrustedHost`, `MaxBodySize`, `ProxyHeaders`, and so on, as well as the App's middleware and the `Dependencies(...)` of the App and routers, apply only to REST routes and **do not apply** to services registered with `grpcx.Of(app)`. If a service is registered on an App with global authentication, the service is **exposed without authentication**. Until interceptors exist (§9.12, P11-06 and later), check the metadata (`authorization`) inside the method (inside the dependency for code-first) to authenticate and authorize. This warning is also written in the package documentation of `grpcx` and the godoc of `Of`.
- Exception: The uvicorn layer (access log, default headers, `LimitConcurrency`, and `Connection: close` for lame duck) is outside the App, so it also applies to gRPC. The access log looks like `"POST /items.v1.ItemService/GetItem HTTP/2" 200 OK` (the gRPC status is a trailer after HTTP 200, so it does not appear. It is supplemented by the logging in §9.12).
- **root_path**: As with routing, core passes `ExtProtocol.ServeHTTP` a copy whose `r.URL.Path` has the App's root_path removed. gRPC clients send `/package.Service/Method`, so normally there is no root_path.

#### 9.2.3 Interface with core (shares the GraphQL bridge. Proposed new task P11-11)

grpcx uses the same DI as REST (providers, Override, caching, scopes and cleanup, lifespan dependencies, `max_concurrency`, security). The DI implementation (solver, cleanup, graph) is in the non-public part of `core`. The GraphQL design (P10-01, D-094) decided to reuse this through **the `//fastapi:internal` bridge in core** (`ExtInputs` / `ExtSession` in `core/export_ext.go`. graphql.md §8.5.2, implementation in P10-11. The proposal in graphql.md G-4 is to relax check 3 in layout.md only for `core/export*.go`). **grpcx uses the same bridge and adds only the five points that gRPC needs** (not part of the public API. The only addition is `(*App).RequiresHTTP2`). It does not have a separate mechanism for each transport.

gRPC differs from GraphQL in three ways: (1) gRPC is not on a route (it is dispatched before the middleware. §9.2.2). (2) What skips binding is not the source kind but a field that has `pb` or `metadata`. (3) Function-scope cleanup runs before the response is sent, and request-scope cleanup runs after the status (as in REST). Cleanup is called in two steps. The additions for this (all in `core/export_ext.go`, `//fastapi:internal`. Names are fixed in P11-11):

```go
// (A) A transport that is dispatched before the middleware.
type ExtProtocol interface {
	// MatchRequest returns whether r is a request for this protocol (it looks only at the headers and does not read the body).
	MatchRequest(r *http.Request) bool
	// ServeHTTP handles requests for which MatchRequest returns true. r carries the App's connection info,
	// and r.URL.Path has root_path removed. The protocol handles panics and errors itself.
	ServeHTTP(w http.ResponseWriter, r *http.Request)
	// BuildProtocol is called first in App.Build (before route compilation). Errors go into *BuildError.
	BuildProtocol(app *App) error
	// RequiresHTTP2 is reflected in (*App).RequiresHTTP2 (called after Build).
	RequiresHTTP2() bool
}

// UseExtProtocol returns the protocol of type P if app has one attached. Otherwise it attaches newP() and returns it.
// Attaching a new one after Build panics.
func UseExtProtocol[P ExtProtocol](app *App, newP func() P) P

// (B) ExtInputs attached to the App, not to a route (the providers belong to the App). Build
// compiles and checks the entries, and Startup starts the lifespan dependencies.
func AttachExtInputs(app *App, x *ExtInputs)

// (C) Top-level fields that the caller fills in. Added to ExtSpec. Whatever the source tag is,
// the binder neither binds nor checks them (gRPC's pb and metadata. GraphQL's RootArgs is this special case).
//	Owned func(f reflect.StructField) bool
// it resolves to an input that the caller builds first and fills in the Owned fields (gRPC decodes before the user interceptor
// so that it passes *In to the interceptor). in is the reflect.Value of *In, and inputErrs are
// its validation errors, placed after sub-dependencies and header / cookie. The same rules as Solve(ctx, i, bindArgs).
func (s *ExtSession) SolveInto(ctx context.Context, i int, in reflect.Value, inputErrs []schema.ErrorDetail) (errs []schema.ErrorDetail, err error)

// (D) The end of a session with own == true is split into two calls (Finish(err) is the same as EndFunction followed by End).
func (s *ExtSession) EndFunction(err error) error // function-scope cleanup (LIFO). Before the response is written
func (s *ExtSession) End(err error)               // request-scope cleanup. After the response, in a tracked goroutine

// (E) Inputs attached with AttachExtInputs can create sessions outside a route (before the middleware, or on the dedicated port).
// If the context of conn has no App connection info, NewExtSession adds it.

// Public API (re-exported by the root. Implements uvicorn.HTTP2Requirer)
func (a *App) RequiresHTTP2() bool // true if any attached protocol requires HTTP/2
```

**Decided form (implemented in P11-11. Only the differences are listed)**: The names and forms are as above (`ExtProtocol`, `UseExtProtocol[P]`, `AttachExtInputs`, `ExtSpec.Owned`, `(*ExtSession).SolveInto`, `(*App).RequiresHTTP2`). The implementation is in `core/export_ext_protocol.go` (declarations of A and B), `core/export_ext.go` (Owned and SolveInto), and `core/ext_protocol.go` (App side).

- **`Owned`** is called once per top-level field at `Build`. It removes **only the parameters** of path / query / header / cookie / body / form / file from the marked fields from the analysis result (`params.Dependant.Without`). So the binder neither binds nor checks them, and they are not in the graph passed to `Check`. Injected types and `depends` / `security` fields are not removed (grpcx itself makes a Build error when they are combined with `pb`). A `pb:"N"` field without a source tag is first added to `ArgFields` in the analysis result (`argTagOf` was extended to `pb`. Adding a constraint tag does not cause an error). For REST routes, providers, and struct dependencies, `ArgFieldsError` makes a Build error (the message names `pb:"N"`).
- For **`SolveInto`**, `in` is `*In`. A different type or nil returns an error. The resolution is the same as `Solve`, and it does not touch the `Owned` fields of `in`. The order of validation errors is "sub-dependencies → header / cookie → `inputErrs`".
- Inputs attached with **`AttachExtInputs`** belong to only one App (attaching to a different App panics. Attaching again to the same App does nothing). If attached to an App that is already built, they are compiled again at the next Build, the same as routes registered late. The label of the entry is `"<Label> (the App)"`.
- **Sessions outside a route** are only `own == true` (only the route pipeline can take over `own == false`). If the end call is forgotten because of a handler panic or an early return, core does not catch it (the caller with `own` ends it with `defer s.Finish(err)`). A `*Request` whose `conn` context has no App connection info (a synthesized request on the dedicated port) is replaced inside the session with a copy that carries the connection info (the caller's request is not changed. The `HTTPConnection` injection uses this copy). If the App is not built yet, `NewExtSession` builds it.
- **Dispatch**: core does not recover panics from `ExtProtocol.ServeHTTP` (it is outside the ServerError layer). `BuildProtocol` is called on every recompilation, so write it to be idempotent. Attaching a new protocol after Build panics, but looking up a type that is already attached is allowed.

core-side specification (DoD of P11-11):

- **Dispatch**: In the stack assembled by `App.assemble`, the dispatch layer goes inside `Instrumentation.Wrap` (P12-01, the outermost layer) and outside the ServerError layer (`Wrap(dispatchProtocols(serverError(...)))`). If there are no protocols, no layer is added (the allocs/op of hello do not change). It goes inside Wrap so that the telemetry server span also covers gRPC (§9.12).
- **Build**: `BuildProtocol` is called in the order the protocols were attached (grpcx builds the descriptors and codec here). At the time of `Of`, grpcx attaches one ExtInputs to the App (`AttachExtInputs`), and its `Prepare` (graphql.md §8.5.2, the first call in Build) makes the `In` of each code-first method an entry. Then core compiles and checks the entries the same way as REST (`depgraph.Check` and `ExtSpec.Check`).
- **gRPC checks** (Build errors returned by grpcx's `ExtSpec.Check`): A path / query / body / form / file parameter appears somewhere in the dependency graph (except the top-level `Owned` fields), or `*Request`, `*Response`, `*WebSocket`, or `*BackgroundTasks` is injected. Allowed are header and cookie (read from request headers), `HTTPConnection`, `SecurityScopes`, and `depends` / `security` (same as G-1 in GraphQL). The message includes how to fix it (add `pb:"N"` or `pb:"-"`, or use `HTTPConnection`).
- **Resolution**: The order of `Solve` / `SolveInto` (sub-dependencies → header / cookie and injection → validation errors from the caller) is the same as FastAPI's "sub-dependencies → own parameters". Sub-dependencies run even when there are validation errors (the same as REST). gRPC uses one session per call (`own == true`) and calls `SolveInto` once.
- **Cleanup**: The meaning of `EndFunction` / `End` is the same as api.md §5.2.3 (the rule for replacing `err`, the ctx from `WithoutCancel`, panic handling, tracked goroutines, and `Shutdown` waits). Both are called even when `Solve` returns an error (for the cleanup of dependencies that ran). Duplicate calls are ignored.
- **lifespan**: The lifespan dependencies collected by `App.Startup` include the entries of the ExtInputs attached to the App (api.md §5.2.4).
- This assumes the bridge in graphql.md §8.5.2 (P10-11) is built first. If P11-11 goes ahead of P10-11, the basic part of the bridge is built in P11-11, and P10-11 uses it (the same form either way).
- Rejected options: (1) An extension point in the public API (exposing `fastapi.Protocol` and `fastapi.Endpoint` to users too). Users do not need it, and it adds public API commitments. (2) A wrapper approach (`uvicorn.Run(grpcx.Handler(app))`). Passing `App` directly leaves a trap where gRPC gets REST's 404, and it also breaks the centralization of Build and lifespan (the DI bridge is needed either way).

### 9.3 Public API

Everything is in package `grpcx` (`github.com/shibuiwilliam/fastapi-go/grpcx`). grpcx imports the root `fastapi`, and uses only the bridge in `core` (the `//fastapi:internal` identifiers in `core/export_ext.go`) (same as graphql. Not subject to the depguard `facade-only` rule. layout.md §3.4). It may also use parts such as `internal/srverr` and `internal/depgraph` (arguments of `ExtSpec.Check`).

#### 9.3.1 Server

```go
// Server is the gRPC server of an App. It implements grpc.ServiceRegistrar and reflection.ServiceInfoProvider.
type Server struct{ /* unexported */ }

// Of returns the gRPC server of app. The first call attaches to the App a server with opts applied
// (core's UseExtProtocol). Passing opts on the second and later calls panics. Calling it for the first time after the App's Build panics.
func Of(app *fastapi.App, opts ...ServerOption) *Server

func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any)        // standard mode (protoc-generated code)
func (s *Server) GetServiceInfo() map[string]grpc.ServiceInfo              // used by reflection
func (s *Server) Mount(svcs ...*Service)                                   // code-first
func (s *Server) Health() *health.Server                                   // non-nil only when Health(true)
func (s *Server) ProtoFiles() ([]ProtoFile, error)                         // code-first .proto (builds)
func (s *Server) NativeServer(opts ...grpc.ServerOption) (*grpc.Server, error) // dedicated port (§9.10)

// ProtoFile is one generated .proto file.
type ProtoFile struct {
	Path    string // "items/v1/items.proto"
	Content string
}
```

- `*Server` does not implement `ExtProtocol` directly (it is wrapped in an unexported type and passed to `UseExtProtocol`. Do not add `ServeHTTP` or `BuildProtocol` to the public methods of `Server`).
- Calling `RegisterService` or `Mount` after the App's Build panics (REST routes can be added later, but gRPC is limited to before Build for the consistency of descriptors and reflection).
- Registering the same service name twice is a Build error (grpc-go stops the process with `log.Fatalf`).

#### 9.3.2 Standard mode (protoc-generated code)

```go
app := fastapi.New()
pb.RegisterGreeterServer(grpcx.Of(app), &greeter{}) // One line, the same as grpc-go
healthpb.RegisterHealthServer(grpcx.Of(app), myHealth) // any generated code works
uvicorn.Main(app)
```

- `RegisterService` checks `desc.HandlerType` the same way as grpc-go (it panics if `impl` does not implement the interface that `HandlerType` points to. The condition is the same as `Fatalf` in grpc-go's `RegisterService`).
- The `MethodHandler` of the generated code is called through grpcx's `dec` (`proto.Unmarshal`) and the interceptor chain (§9.12). For streams, grpcx's `grpc.ServerStream` implementation is passed (the `grpc.GenericServerStream` of the generated code wraps it).
- The handler's ctx gets `metadata.NewIncomingContext`, `peer.NewContext`, `grpc.NewContextWithServerTransportStream` (`grpc.SetHeader` / `SendHeader` / `SetTrailer` / `grpc.Method` work), and the deadline.
- There is no DI or validation (the handler receives protoc types). Error mapping (§9.8), instrumentation, and interceptors are the same.
- **The `grpcx.Register(app, pb.RegisterGreeterServer, impl)` in CLAUDE.md §9 is not adopted**: Go cannot unify `impl` (`*greeter`) with `S` (`GreeterServer`), so users would have to write the type argument as `grpcx.Register[pb.GreeterServer](app, …)` (§9.1.2). The form that passes `Of(app)` is familiar to grpc-go users, and the types are also checked (G-2).

#### 9.3.3 Code-first

```go
// Service is a code-first gRPC service (fullName is "package.Service". The package is required).
func NewService(fullName string, opts ...ServiceOption) *Service

func Unary[In, Out any](svc *Service, method string,
	h func(ctx context.Context, in In) (Out, error), opts ...MethodOption)
func ServerStream[In, Out any](svc *Service, method string,
	h func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...MethodOption)
func ClientStream[In, Req, Out any](svc *Service, method string,
	h func(ctx context.Context, in In, reqs iter.Seq2[Req, error]) (Out, error), opts ...MethodOption)
func BidiStream[In, Req, Res any](svc *Service, method string,
	h func(ctx context.Context, in In, stream *Stream[Req, Res]) error, opts ...MethodOption)

// Stream is a bidi stream. Recv and Send may be called at the same time from separate goroutines
// (two Sends or two Recvs are not allowed. Same as grpc.ServerStream).
type Stream[Req, Res any] struct{ /* unexported */ }
func (s *Stream[Req, Res]) Recv() (Req, error)          // the end is io.EOF. Validation errors are *fastapi.RequestValidationError
func (s *Stream[Req, Res]) All() iter.Seq2[Req, error]  // repeated Recv (ends at io.EOF). Can be ranged over only once
func (s *Stream[Req, Res]) Send(m Res) error            // if response validation fails, returns an error without sending
```

```go
svc := grpcx.NewService("items.v1.ItemService")
grpcx.Unary(svc, "GetItem", getItem)          // func(ctx, GetItemIn) (*Item, error). The same function as REST
grpcx.ServerStream(svc, "ListItems", listItems) // func(ctx, ListIn) (iter.Seq2[*Item, error], error). The same shape as REST's JSON Lines
grpcx.ClientStream(svc, "ImportItems", importItems)
grpcx.BidiStream(svc, "Chat", chat)
grpcx.Of(app).Mount(svc)
```

- `Out` / `Req` / `Res` are structs or pointers to structs (messages). If an unnamed `struct{}` is used for unary `Out`, it becomes `google.protobuf.Empty` (the same rule as REST's "no body"). If a pointer `Out` is nil, the result is `Internal` (handled the same as REST's `ResponseValidationError`).
- The handler shape of `ServerStream` is the same as REST streams (`iter.Seq2[T, error]` in api.md §6), so the same function can be registered for both. `yield(_, err)` in the sequence ends the stream with the status of that `err`.
- The `In` of `ClientStream` / `BidiStream` cannot have message fields (`pb` tags) (messages come from the stream. §9.4). Most are `struct{}`, or a struct with only dependencies and metadata.
- Method names must be proto identifiers (`[A-Za-z_][A-Za-z0-9_]*`). Violations, duplicates within the same service, and nil handlers panic at registration.

#### 9.3.4 Options

As with core's `RouteOption`, these are interfaces sealed with unexported methods (api.md §8.1).

```go
type ServerOption interface{ applyServer(*serverConfig) }
type ServiceOption interface{ applyService(*serviceConfig) }
type MethodOption interface{ applyMethod(*methodConfig) }
type Option interface{ ServiceOption; MethodOption } // usable for both services and methods
```

| Option | Type | Meaning |
|---|---|---|
| `Reflection(bool)` | `ServerOption` | Registers server reflection (`grpc.reflection.v1` and `v1alpha`) (§9.11). Default false |
| `Health(bool)` | `ServerOption` | Registers `grpc.health.v1.Health` (`health.NewServer()`). Default false |
| `ProtoURL(string)` | `ServerOption` | REST routes that serve `.proto` (`{url}` and `{url}/{file:path}`). Default `""` (disabled) |
| `UnaryInterceptors(...grpc.UnaryServerInterceptor)` / `StreamInterceptors(...grpc.StreamServerInterceptor)` | `ServerOption` | User interceptors (the ones passed first are outer. Same as grpc-go's `ChainUnaryInterceptor`) |
| `MaxRecvMsgSize(int)` / `MaxSendMsgSize(int)` | `ServerOption` | Limit for one message. Defaults are the same as grpc-go: 4 MiB / `math.MaxInt32` |
| `SamePort(bool)` | `ServerOption` | Serve on the same port (default true). If false, `MatchRequest` is always false (dedicated port only) |
| `Logger(*slog.Logger)` | `ServerOption` | Logs one record per call (P11-08. §9.12). Default nil (no output) |
| `Dependencies(...fastapi.Dependency)` | `Option` | Dependencies used only for side effects (same as `fastapi.Dependencies`). Concatenated in the order service → method |
| `ParallelDependencies(bool)` | `Option` | Parallel resolution of dependencies (api.md §5.2.6). The method wins |
| `Description(string)` | `Option` | Comment in `.proto` |
| `Deprecated(bool)` | `Option` | `option deprecated = true;` |
| `RequestName(string)` | `MethodOption` | Name of the request message for unary / server-stream (default `<Method>Request`. §9.5.5) |
| `FileOption(name, value string)` | `ServiceOption` | String option of the generated file (such as `go_package`). If the value differs from another service in the same package, it is a Build error |

- `fastapi.Dependencies(...)` attached to an App or `APIRouter` is **not inherited** by gRPC methods (if it mixed in dependencies that read REST query parameters, it would be a Build error. Pass it explicitly with `grpcx.Dependencies`). Providers are the ones registered on the App (`fastapi.Provide(app, …)`). Providers of `APIRouter` are not used (services do not belong to a router).

#### 9.3.5 Extension point for error mapping

```go
// ErrorHandler uses h to convert errors returned by gRPC methods that match E into other errors
// (the gRPC version of fastapi.ExceptionHandler). Errors returned by h go through the mapping in §9.8 (*status.Status
// is returned as is). Matching is the same as fastapi.ExceptionHandler (the error chain from the outside, in registration order, and the same E
// registered again replaces it at that position). When E is error, it is used only for errors that match none of the rows in table 9.8.1
// (the "last resort", same as fastapi.ExceptionHandler[error]).
func ErrorHandler[E error](s *Server, h func(ctx context.Context, err E) error)

// CodeFromHTTPStatus is the mapping in table 9.8.2 (HTTPException status → code).
func CodeFromHTTPStatus(status int) codes.Code
```

#### 9.3.6 Test helpers (`grpcx/grpcxtest`)

```go
// NewClient serves app with h2c on a free port on 127.0.0.1 (custom transport), runs Startup,
// and returns a connected *grpc.ClientConn. Connection, server, and Shutdown are closed with t.Cleanup.
func NewClient(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn
// NewNativeClient does the same with NativeServer.
func NewNativeClient(t testing.TB, app *fastapi.App, srvOpts []grpc.ServerOption, opts ...grpc.DialOption) *grpc.ClientConn
```

This corresponds to `fastapitest`. The HTTP/2 settings use the same values as uvicorn (such as `MaxConcurrentStreams` 250).

#### 9.3.7 Division of definition errors (CLAUDE.md §3, item 7)

| When | Target |
|---|---|
| Panic at registration (calls to `NewService` / `Unary` etc., `Of`, `Mount`) | Syntax of service and method names, duplicate method names within the same service, nil handlers, **syntax** of `pb` tags (not a number, out of range, unknown option, the number of separators (vertical bars) differs from the number of UnionN members). All `pb` tags of reachable types are read at registration. Second opts for `Of`, registration after Build |
| Build error (collected into `*fastapi.BuildError`) | Missing `pb` tags, duplicate numbers or proto names, unsupported Go types, mismatch between options and types (such as `zigzag` attached to a string), message name collisions, a generated file that fails `protodesc` validation, a full name that collides with linked generated code, duplicate service names, violations of `In` rules (§9.4), dependency graph problems (§9.2.3), mismatched `FileOption` |

### 9.4 Input struct (In) rules (gRPC)

As in REST, `In` is a struct (value type) (api.md §3). In gRPC, each field is handled as follows (the upper row takes priority).

| Field | Handling in gRPC |
|---|---|
| `pb:"N"` (even if there are other source tags) | A field of the request message (§9.5). grpcx decodes and fills it, and validates it with constraint tags. REST source tags (`path` / `query` / `header` / `cookie` / `body` / `form`) are ignored in gRPC |
| `pb:"*"` | The type of this field (a struct) itself becomes the request message (corresponds to `body: "*"` in google.api.http). If `In` has other `pb` fields, it is a Build error |
| `pb:"-"` | Not used in gRPC (stays at zero value). Attach it to fields that are only for REST |
| `metadata:"key"` | grpcx fills it from the metadata (table below) |
| `depends` / `security` | Same DI as REST (core bridge. §9.2.3) |
| `header` / `cookie` (without `pb`) | The core binder reads them from request headers (= metadata). Same rules and errors as REST (loc is `("header", name)`). `-bin` headers stay as base64 strings |
| `path` / `query` / `body` / `form` / `file` (without `pb`) | Build error ("add `pb:"N"` or `pb:"-"`") |
| Injected types `fastapi.HTTPConnection` / `fastapi.SecurityScopes` | Injected (`HTTPConnection` is the `*Request` of the gRPC HTTP/2 request. On the dedicated port it is a synthesized one. §9.10) |
| Injected types `*fastapi.Request` / `*fastapi.Response` / `*fastapi.WebSocket` / `*fastapi.BackgroundTasks` | Build error (same as G-1 in GraphQL. Reading the body of `*Request` breaks the gRPC stream. Use `grpc.SetHeader` for response headers. Processing after the response is written in a provider that uses the App's task infrastructure) |
| Field without tags | Does nothing, as in REST (embedded structs without tags are expanded) |

- Attaching `pb` (other than `-`) and any of `metadata`, `depends`, or `security` to one field, or attaching `pb` and an injected type together, is a Build error. Combining `metadata` with REST source tags is also a Build error (using `header` lets both read it).
- The `In` of a provider (dependency) follows the same rules (it has no `pb` and no `metadata`). `header` / `cookie` / injected types / `depends` can be used. So security schemes such as `security.OAuth2PasswordBearer` work as they are, reading the `Authorization` metadata from `HTTPConnection`.
- **Method kinds and `In`**: The `pb` fields of the `In` of unary and server-stream become the request message (if there are none, `google.protobuf.Empty`). If the `In` of client-stream and bidi has `pb` fields, it is a Build error (`pb:"-"` is allowed).

**`metadata` tag** (P11-06)

| Item | Rule |
|---|---|
| Key | Lowercase ASCII `[0-9a-z_.-]+`, or `:authority`. Keys starting with `grpc-` (reserved) and keys containing uppercase letters are Build errors. `:authority`, `user-agent`, and `content-type` can be read (they are in the incoming metadata, as in grpc-go) |
| Type | `string` (first value), `[]string` (all values), `[]byte` (for `-bin` keys, the bytes decoded from base64. Otherwise the bytes as they are). Other scalars use lax conversion from a string in `schema` (same as header. `SetFromString`). `*T` / `Opt[T]` are optional |
| Required | Same as header (required unless it is a pointer or has `default`. api.md §4.2) |
| Constraint tags | Usable |
| Errors | loc is `("metadata", key)`. type and msg are the same as header (`missing`, `int_parsing`, etc.) |

### 9.5 Mapping of Go types to protobuf (P11-03)

What is generated is a **proto3** descriptor (`syntax = "proto3"`). Fields that need presence use proto3 `optional` (a synthetic oneof).

#### 9.5.1 Syntax of the `pb` tag

```
pb:"<number>[,<option>]..."                      message field
pb:"<number1>|<number2>[|...][,<option>]..."     UnionN field (oneof). One number per member, in order of the type arguments
pb:"*"                                           only In. The field's type becomes the request message
pb:"-"                                           not included in the message
```

| Option | Target | Meaning |
|---|---|---|
| `name=<identifier>` | All | proto field name (default is the snake_case of the Go field name. `ItemID` → `item_id`. Same function as snake_case in reflectx) |
| `zigzag` | Signed integers | `sint32` / `sint64` |
| `fixed` | Integers | `fixed32` / `fixed64` / `sfixed32` / `sfixed64` |
| `wrapper` | Scalars of `*T` / `Opt[T]` | `google.protobuf.XxxValue` (the default is proto3 `optional T`) |
| `oneof=<identifier>` | UnionN | Name of the oneof (default is the proto name of the field) |

- Numbers are 1 to 536870911, excluding 19000 to 19999 (reserved). Violations panic at registration.
- **All exported fields** of structs included in a message (request messages, responses, stream elements, nested types) **must have a `pb` tag** (no automatic numbering. CLAUDE.md §9). The exceptions are `_` (model configuration), unexported fields, embedded structs without tags (they are expanded and their fields are counted), and the DI, metadata, and injected-type fields of `In`. A missing tag is a Build error ("add `pb:"N"` or `pb:"-"`").
- Numbers and proto names are unique within one message after embedded structs are expanded.

#### 9.5.2 Scalars

| Go | proto | Range check on decode |
|---|---|---|
| `bool` | `bool` | — |
| `int`, `int64` | `int64` (`zigzag` → `sint64`, `fixed` → `sfixed64`) | On 32-bit platforms, out-of-range `int` values use `less_than_equal` / `greater_than_equal` of D-027 D1 |
| `int32` | `int32` (`sint32` / `sfixed32`) | — |
| `int8`, `int16` | `int32` | D-027 D1 |
| `uint`, `uint64` | `uint64` (`fixed` → `fixed64`) | 32-bit `uint` uses D-027 D1 |
| `uint32` | `uint32` (`fixed32`) | — |
| `uint8`, `uint16` | `uint32` | D-027 D1 |
| `float32` | `float` | NaN / Inf are accepted (D-046) |
| `float64` | `double` | — |
| `string` | `string` | Invalid UTF-8 is a decode failure (§9.6.2) |
| `[]byte` | `bytes` | — |
| Named base type (`type Count int`) | Same as the base type | Same |
| Types of `encoding.TextUnmarshaler` (KindText), `schema.UUID`, `schema.Email`, `schema.HTTPURL` / `AnyURL`, `url.URL`, `netip.Addr` / `Prefix`, `schema.Date`, `schema.TimeOfDay` | `string` (same text form as JSON. `MarshalText` / schema format) | Parse failures give the same errors as REST (such as `uuid_parsing`) |
| `time.Time` | `google.protobuf.Timestamp` | naive (`schema.NaiveLocation`) sends wall-clock time as UTC. Received values are UTC. Out-of-range values and invalid nanos are `datetime_type` |
| `time.Duration` | `google.protobuf.Duration` | Values that do not fit in `time.Duration` use D-027 D1 |
| `any`, `json.RawMessage` | `google.protobuf.Value` | Received numbers are always `float64` (a constraint of `Value`). Otherwise the Go values are the same as REST's `any` (`map[string]any`, `[]any`, `string`, `bool`, nil) |
| `map[string]any` | `google.protobuf.Struct` | — |
| `[]any` | `google.protobuf.ListValue` | — |

#### 9.5.3 Presence, required, and default values

In proto3 there is no required, and a scalar without presence means "missing = zero value". The differences from REST are as follows (recorded in `docs/compat.md`).

| Go declaration | proto | When missing | `required` tag | `default` tag |
|---|---|---|---|---|
| `T` (scalar, no `default`) | `T` (no presence) | Zero value (not `missing`. Constraints are checked against the zero value) | No effect (as in REST, it has no meaning for non-pointer types) | — |
| `T` (scalar, with `default`) | `optional T` | Default value | — | Applied when missing |
| `*T` / `Opt[T]` (scalar) | `optional T` (`XxxValue` if `wrapper`) | nil / unset | Missing gives `missing` | Applied when missing |
| struct `S` (not a pointer) | `S` (a message always has presence) | Zero-value `S` (`missing` in REST) | No effect | Applied when missing (JSON default value) |
| `*S` / `Opt[S]` | `S` | nil / unset | Missing gives `missing` | Applied when missing |
| `[]T`, map, `schema.Set` | `repeated` / `map` | Empty (in REST, a non-pointer list is `missing`) | No effect | Build error (repeated has no presence, so empty and missing cannot be told apart. Remove the default or use `pb:"-"`) |
| `*[]T`, `Opt[[]T]`, `*map[K]V` | `repeated` / `map` | nil / unset (a received empty list is also nil / unset) | No effect | Build error (same as above) |
| `UnionN` (not a pointer) | oneof | `missing` (because `UnionN` has no valid zero value) | — | Applied when missing |
| `*UnionN` / `Opt[UnionN]` | oneof | nil / unset | Missing gives `missing` | Applied when missing |

- A null `Opt[T]` cannot be expressed in protobuf (null and unset are both "missing"). When sending, neither null nor unset is written.
- Default values use the values converted by `schema`, as in REST (text for scalars, JSON for composite types. The P11-12 auxiliary API in §9.15).
- **Sending**: Scalars without presence do not write zero values. `optional` is written if it has a value (even zero). Non-pointer structs are always written (even if empty). nil and unset are not written.

#### 9.5.4 repeated, map, set, and arrays

| Go | proto | Notes |
|---|---|---|
| `[]T` (`T` is not `byte`) | `repeated T` | Numbers, bool, and enum are sent packed. Receiving accepts both packed and unpacked (required by the specification) |
| `[N]T` | `repeated T` | If there are fewer than N elements, `missing` for each missing index (loc is `…<field>.<index>`. As with REST fixed-length arrays, it is not `too_short`). If there are more, `too_long`. If no element arrives at all (the field is entirely absent), nothing is reported and the value stays zero. The element count is counted per occurrence of one message (occurrences that are merged count as one) |
| `schema.Set[T]` | `repeated T` | Duplicates are handled the same as REST's set |
| `map[K]V` | `map<K, V>` | K is an integer, bool, or string (proto map key types). If `V` is repeated or a map, it is a Build error (the message guides the user to wrap it in a named struct). Sending is in ascending key order (deterministic. Same as `proto.MarshalOptions{Deterministic: true}`). For duplicate keys on receive, the last one wins |
| `[]*S` (elements are pointers) | `repeated S` | Received elements are never nil. A nil element when sending is `Internal` (handled the same as "nil element" in protobuf-go) |
| Slice of scalars whose elements are `*T` / `Opt[T]` | Build error | Elements of repeated have no presence |

#### 9.5.5 Message names, packages, and files

| Target | Name |
|---|---|
| unary / server-stream request | `<Method>Request` (changed with `RequestName`). If `In` has no `pb` fields, `google.protobuf.Empty`. With `pb:"*"`, the name of that field's type |
| Named struct (`Out`, stream elements, nested types) | The Go type name (`Item`). For generics, the type argument names are concatenated (`Page[Item]` → `PageItem`). If the type implements `ProtoMessageName() string` with a value receiver, that name is used (`grpcx.MessageNamer`) |
| Unnamed struct | If it is a field type, a nested message inside the parent (PascalCase of the field's proto name). For `Out`, `<Method>Response`. For stream elements, `<Method>Request` / `<Method>Response` |
| Unnamed `struct{}` (both `Out` and `In`) | `google.protobuf.Empty` |
| Collision (different Go types get the same name) | Build error (shows both types and guides the user to `ProtoMessageName`) |

- **Packages and files**: The package is everything before the last element of the service's full name (`items.v1.ItemService` → `items.v1`). **One file is created per proto package**, and it contains all services in that package and all messages and enums they reach. If services in different packages use the same Go type, each package gets a message with a different full name (`a.v1.Item` and `b.v1.Item`, both correct). The file name is `<package with / as separator>/<last non-version element>.proto` (`items.v1` → `items/v1/items.proto`. The buf convention).
- Order (deterministic): services in `Mount` order, methods in registration order, messages and enums in the order they are first reached (request then response in method order, depth-first in field declaration order), and fields in Go declaration order (not number order).
- `json_name` is set to the JSON member name in REST (`Field.Name` in `schema`: the json tag, or snake_case if there is none. For `In` fields, it is the alias of the parameter). The keys of the proto3 JSON mapping are then the same as REST's JSON (for future Connect or transcoding).
- If a full name collides with linked generated code (`protoregistry.GlobalFiles`), it is a Build error.

#### 9.5.6 oneof (`schema.UnionN`)

- ``Pet schema.Union2[Cat, Dog] `pb:"7|8"` `` → `oneof pet { Cat cat = 7; Dog dog = 8; }`.
- Member field names: For named types, the snake_case of the type name (`Cat` → `cat`). For unnamed types, the kind name (`bool_value`, `int64_value`, `uint64_value`, `double_value`, `string_value`, `bytes_value`). If they collide within the same message, it is a Build error (the message guides the user to name the type).
- A UnionN with a repeated or map member (`[]T`, map) is a Build error (a oneof cannot contain repeated fields. Wrap it in a named struct). A member of type `any` is also a Build error.
- The discriminator (`discriminator` tag) is not emitted to proto (the type is determined by which oneof field is set). If the value of the received member's discriminator field is not a value of that member's `enum`, it is a validation error (`literal_error`, same as REST).
- Synthetic oneofs (proto3 `optional`) are declared **after real oneofs** (a requirement of `protodesc`. §9.1.2).

#### 9.5.7 enum

| Go | proto |
|---|---|
| Named **integer** type that implements `schema.Enum` | proto `enum`. The number is the Go value. The name is `<UPPER_SNAKE of the type name>_<UPPER_SNAKE of String()>` (if there is no `fmt.Stringer`, `<type name>_<value>`). If there is no 0, it is a Build error (the message guides the user to add something like `StatusUnspecified = 0`). Values that do not fit in int32 are also Build errors |
| Named **string** type that implements `schema.Enum` | `string` (values are validated by membership in the enum) |
| `enum:"a,b"` tag (Literal) | Base scalar (values are validated by the Literal) |

- proto3 enums are open (they can receive unknown numbers). An unknown number is a validation error (same type and msg as REST's `enum`).

#### 9.5.8 Well-known types

| Go | proto | import |
|---|---|---|
| `time.Time` / `*time.Time` | `google.protobuf.Timestamp` | `google/protobuf/timestamp.proto` |
| `time.Duration` / `*time.Duration` | `google.protobuf.Duration` | `google/protobuf/duration.proto` |
| Unnamed `struct{}` (request and response) | `google.protobuf.Empty` | `google/protobuf/empty.proto` |
| `*T` / `Opt[T]` + `wrapper` (`bool`, `int32`, `int64`, `uint32`, `uint64`, `float`, `double`, `string`, `bytes`) | `google.protobuf.BoolValue` and others | `google/protobuf/wrappers.proto` |
| `any` / `map[string]any` / `[]any` | `Value` / `Struct` / `ListValue` | `google/protobuf/struct.proto` |

The WKT files import `types/known/*pb` from protobuf-go so that they are registered in `GlobalFiles`, and the resolver looks them up from there.

#### 9.5.9 Unsupported types (Build error)

`complex64` / `complex128`, `chan`, `func`, interfaces other than `any`, `unsafe.Pointer`, `uintptr`, map values whose elements are slices or maps, scalars of `[]*T` / `[]Opt[T]`, UnionN with repeated or map members, UnionN with `any` members, and arrays of arrays other than `[N]byte`. A message must also be a type that `schema.Compile` accepts (it returns the same error first).

#### 9.5.10 Descriptor generation and validation

- Go types are read from the `*schema.Type` compiled with `schema.Compile` / `schema.CompileField` (constraint tags, embedded expansion, json names, Union members, and Enum are used as they are). `pb` tags are read by looking up the original `reflect.StructField` with `Field.Index`.
- Builds a `descriptorpb.FileDescriptorProto`, validates it with `protodesc.NewFile(fd, resolver)` (the resolver is the App's `protoregistry.Files`, followed by `GlobalFiles`), and registers it in the `*protoregistry.Files` of each App. **It is not registered in a global registry** (each App is independent, for test isolation).
- `deprecated` tag → `FieldOptions.deprecated`. `description` / `title` tags → comments in `.proto` (no `SourceCodeInfo` is built. An optional improvement in P11-07).
- **DoD (P11-03)**: The descriptor of a model that includes types for every row of §9.5 passes `protodesc.NewFile`. The `.proto` golden (`grpcx/internal/protogen/testdata/*.proto`) matches. The descriptor compiled with `protoc --descriptor_set_out` (if it is on the development machine. Skipped if not) and the generated descriptor are `proto.Equal` (differences in default values such as `json_name` are normalized).

#### 9.5.11 Output of `.proto` text

protobuf-go has no `.proto` printer, so grpcx writes it from `FileDescriptorProto` (using only the standard library and protobuf-go).

```proto
// Code generated by fastapi-go grpcx. DO NOT EDIT.
syntax = "proto3";

package items.v1;

import "google/protobuf/timestamp.proto";

option go_package = "example.com/items/itemsv1";

service ItemService {
  rpc GetItem(GetItemRequest) returns (Item);
  rpc ListItems(ListItemsRequest) returns (stream Item);
}

message GetItemRequest {
  int64 item_id = 1;
}

// An item in the store.
message Item {
  string name = 1;
  double price = 2;
  optional double tax = 3;
  repeated string tags = 4;
  map<string, int64> attrs = 5;
  google.protobuf.Timestamp created_at = 6;
  oneof pet {
    Cat cat = 7;
    Dog dog = 8;
  }
  Status status = 9;
}

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_ACTIVE = 1;
}
```

- The format follows buf format (two-space indentation, sorted imports, and `[json_name = "item_id"]` only when `json_name` differs from the default (lowerCamel)). The same input always gives the same bytes.
- `fastapi-go proto` (P12-02) and `ProtoURL` use this output.

### 9.6 Codec (P11-04)

#### 9.6.1 Approach

**Read and write structs directly with protowire (`google.golang.org/protobuf/encoding/protowire`), using a plan compiled for each type.**

- Rejected: dynamicpb (read into `dynamicpb.Message`, then copy into the struct). Double conversion of values and per-field retention through maps make allocations and time roughly double. It is used only as the counterpart for reflection, interoperability tests, and fuzzing.
- Plans are built at Build from `*schema.Type` and the generated descriptor. They may be cached per `reflect.Type` across Apps (they are pure functions of the type. Same idea as the cache in `schema`). The hot path uses only `reflect.Value.Field(i)` and precomputed indexes, and does not look at tags or names (CLAUDE.md §12, "reflection"). Speeding up with `unsafe` offsets is left to the decision in P13-02.
- Reading and writing the contents of Opt and UnionN uses the auxiliary API of `schema` (P11-12), because grpcx cannot call the unexported sealed interfaces.

#### 9.6.2 Decoding

1. **Reading the wire**: Read the tag and look up the field's decoder by number. A field whose wire type differs from its declaration is treated as an unknown field (same as protobuf-go). Unknown fields are skipped. If the model has `extra:"forbid"`, `extra_forbidden` is recorded (loc is the field number as a string). Because `extra_forbidden` is found outside the walk, it is listed **together, before other errors** (in the order read). The nesting depth is up to 10000 (same as the protobuf-go default. It can be changed with `Limits.MaxDepth`).
   - If the same message or the same singular field appears twice, it is **merged** (for scalars the last one wins, repeated fields are concatenated, messages are merged recursively, and for oneofs the same member is merged while a different member replaces. Same as protobuf). **The default value (`default`) is applied only to new values**. The second occurrence merges into the value created by the first, and the default is not applied again (applying it again would overwrite the first value with the default). Exception: when a singular field of `google.protobuf.Value` / `Struct` / `ListValue` appears twice, it is **replaced** (protobuf merges. It is hard to decide what merging means for `any` / `map[string]any`. Recorded in `docs/compat.md`).
   - Map values are new for each occurrence, and for the same key the last one wins (replacement).
2. **Classification of failures**:
   - **Wire failures** (truncated, invalid varint, length exceeded, invalid UTF-8 in a proto3 string, too deep) **stop decoding at once** with `codes.Internal`. The message is `grpc: failed to unmarshal the received message: <cause>` (the same code and prefix as the `recvAndDecompress` failure in grpc-go. Matches standard mode).
   - **Value conversion failures** (out of range for fixed-length integers, out of range for Timestamp or Duration, parse failures of text types, the length of fixed-length arrays) are recorded as validation errors for each location (the path of field, index, or key), and decoding continues.
3. **Validation walk** (once, after decoding): Walk the fields in declaration order. (a) If there was a conversion failure, report it and skip that field. (b) For a struct, recurse into it, and if there are no errors inside it, run that struct's `Validate`. (c) For repeated fields, go through the elements in order (element constraints → inside the element → the element's `Validate`), then the repeated field's own constraints (such as `min_length`) and `Validate`. (d) For a map, do the same for values in key order. (e) For a scalar, the constraints (`CheckValue` of `schema`: constraint tags, Literal, and membership in Enum) → `Validate`. After all the fields of the message, if there are no errors, run the message's `Validate` (same as pydantic's after validator: "once everything inside has passed").
4. **loc**: The first element is `"message"` (corresponds to `"body"` in REST), followed by the proto field name, the repeated index (int), and the map key (string). Errors in a Union member insert the oneof member name.
5. DI runs even if there are validation errors (§9.7).
6. **Limit on the number of errors** (R-13. REST's 422 has no limit, but there is no reason for a gRPC request to return every error one by one): At most **`MaxErrors` (default 100)** errors are reported, and the total number of loc elements across all errors is at most `MaxLocElements` (default 32768). Reason: if every element of a 4 MiB packed `[]int8` is out of range, that is 2 million errors. If every level of a 10000-level recursive message has an error, the amount grows in proportion to the square of the loc length.
   - Truncation is done **silently** (no marker is appended to the errors. `len(errs) == MaxErrors` is the signal that there may be more). The input is invalid, so the request is rejected whichever errors are returned.
   - Conversion errors record **the first `MaxErrors` in the order they appear on the wire** (after that, neither recording nor the conversion call is done). The walk sorts those and the constraint errors in declaration order and stops when it reaches `MaxErrors`. If the count is within the limit, all errors are output in declaration order. If the limit is exceeded, which `MaxErrors` are kept is not necessarily the first in declaration order (conversion errors are chosen in wire order). If the total loc count reaches `MaxLocElements`, there are fewer than `MaxErrors` errors (when there are only errors deep inside extremely deep nesting).
   - Decoding itself continues to the end (for DI. §9.7).
   - Can be changed with `Message.WithLimits(Limits)` (grpcx links it to `MaxRecvMsgSize`. P11-05).
7. **Memory guard** (`ErrExpansion`): Estimate the memory of the Go values created during decoding (elements of lists, maps, pointers, and sets; parts of `Value` / `Struct` / `ListValue`; recorded positions, errors, and counts of fixed-length arrays). Stop with `*DecodeError` (cause `ErrExpansion`) when the amount exceeds `MemoryFloor` (default 4 MiB, the same as the default receive limit in grpc-go) + `MaxExpansion` (default 64) x the number of input bytes. This prevents a 4 MiB request from becoming GBs for inputs in which a single 2-byte message (one empty message) expands to tens or hundreds of bytes of values. Strings and bytes are not counted because they have the same length as the input. The estimation constants (`Value` 48, the map header of `Struct` 48 and 264 for the first entry, etc.) are matched to measurements by `runtime.MemStats` (for each shape with 50000 elements). The depth limit for recursion is not held per type (a non-recursive type is never deeper than its declared nesting, and the depth of a recursive type is stopped by `MaxDepth` and the estimate above).
8. **How positions and counts are kept**: The position of a conversion error is kept as the node number of a path trie (the walk can look it up with one map reference at each node. Building path strings would make the cost square in the depth). The element count of a fixed-length array is looked up by the **number of the message occurrence (instance)** and the array field (not by the address of the value. Addresses change when slices grow, or when map values or temporary values of oneof members are copied, and they can be reused after GC). Instance numbers are attached only to messages of types that have default values or fixed-length arrays (and types that contain them).

- **The type and msg are the same as REST** (the error catalog of `schema`). `input` is the Go value (gRPC does not send it, so it is for logs and `ErrorHandler`).
- For types with no `Validate` and no constraints at all, the walk is skipped (the plan carries a mark).

#### 9.6.3 Encoding

- Written by the rules in §9.5.3. Nested messages (with length) are written in **one pass** (one byte is reserved at the front for the length, and only if the content turns out to be 128 bytes or more after writing is the content moved back to make room. Not the two steps of protobuf-go's `Size` → `MarshalAppend`. 0 allocations for the `Item` equivalent of `BenchmarkCodec`). It appends to a buffer held by the caller (`Append(dst, v)`).
- **Response validation**: As with REST's response model, the walk in item 3 of §9.6.2 is also run on the response before it is sent. An error is `Internal` as `*fastapi.ResponseValidationError` (§9.8).
- A nil pointer `Out` and a nil repeated element are `Internal` (handled the same as `ResponseValidationError`).

#### 9.6.4 DoD and performance

- Interoperability with `proto.Marshal`: Randomly create dynamicpb messages of the generated descriptor (building the equivalent of `protorand` by hand), and check that `proto.Marshal` → grpcx decode → grpcx encode → `proto.Unmarshal` gives `proto.Equal`. Also the reverse direction.
- Fuzzing: `FuzzDecode` (never panics on any byte sequence. The result is a wire failure or a validation error), `FuzzRoundTrip`.
- Benchmark: `BenchmarkCodec` (a model equivalent to `Item`. Uses protoc-generated code + `proto.Marshal` as the baseline, and the target is grpcx within 2 times that. Results go in `docs/benchmarks.md`).

### 9.7 Execution model (DI, validation, cleanup)

The "invoker" (`grpcx/internal/invoke`) runs in the same order on both transports.

| Step | unary | server-stream | client-stream | bidi |
|---|---|---|---|---|
| 1. Start logging and recover panics (the server span is the outer `Wrap`. §9.12) | ○ | ○ | ○ | ○ |
| 2. Read and decode the request message (a wire failure ends with `Internal`) | 1 message | 1 message | — (the handler reads) | — |
| 3. User interceptor (for unary, `req` is `*In`. For streams, grpcx's `ServerStream`) | ○ | ○ | ○ | ○ |
| 4. Validation (§9.6.2, item 3) and `metadata` binding → `inputErrs` | ○ | ○ | metadata only | metadata only |
| 5. `NewExtSession` → `ExtSession.SolveInto` (into the `*In` decoded in step 2: run dependencies, header / cookie, injection. Errors are "dependencies → header / cookie → `inputErrs` from step 4") | ○ | ○ | ○ | ○ |
| 6. Handler | `h(ctx, in)` | `h(ctx, in)` returns a sequence | `h(ctx, in, reqs)` | `h(ctx, in, stream)` |
| 7. Response validation and encoding | 1 message | — | 1 message | — |
| 8. `ExtSession.EndFunction(err)` (function-scope cleanup) | Before sending | Right after the sequence is returned, before the first send (same as REST streams) | Before sending | After the handler returns |
| 9. Send | 1 message | Pull the sequence to the end, and validate, encode, and send each element | 1 message | `Send` inside the handler |
| 10. Status (trailer) | ○ | ○ | ○ | ○ |
| 11. `ExtSession.End(err)` (request-scope cleanup. In a tracked goroutine) | ○ | ○ | ○ | ○ |

- **ctx**: The ctx of handlers and providers is the request's ctx (it ends with client cancellation and deadline. §9.8.5). The ctx for cleanup is `WithoutCancel`, as in REST.
- **Receiving streams** (`reqs`, `Stream.All` / `Recv`): Each message is decoded and validated one at a time. A wire failure returns `(zero, status error)` and the stream ends from then on. A validation error returns `(zero, *fastapi.RequestValidationError)` and moves on to the next receive (the handler decides whether to continue. Returning it as is gives `InvalidArgument`). The status message of a validation error includes which message number it is.
- **Server-stream sequences**: A validation failure of a sequence element ends with `Internal`. If sending fails because the client disconnected, the sequence is stopped (`yield` returns false) and no status is written. A `err` from the sequence ends with the mapping in §9.8.
- **What the interceptor sees**: For unary, `req` is `*In` before validation and DI (only the `pb` fields are filled in). As in grpc-go, decode failures do not reach the interceptor. Validation and DI failures and handler errors are returned to the interceptor as raw errors (such as `*fastapi.HTTPException`), and the mapping (§9.8) is done outside the chain.
- **lifespan dependencies**: `App.Startup` also starts the ones for gRPC methods (§9.2.3).
- **Omission**: Methods whose `In` has no dependencies, header / cookie, injected types, or `Dependencies` are not registered in the bridge, and steps 5, 8, and 11 are skipped (if there are `inputErrs`, they are turned into `*RequestValidationError` as they are. The decision is made at Build from `params.DependantOf(In)`. Same as the fast path in GraphQL).
- **Performance**: In P11-05, `BenchmarkGRPCUnary` (standard mode and code-first, custom and native, with no dependencies and with 3 levels of dependencies) is added, and the results are recorded in `docs/benchmarks.md`. The guideline is "code-first is within +20% of standard mode for the same message".

### 9.8 Mapping of errors and status (P11-06)

#### 9.8.1 Order of mapping

Errors returned by a handler (or by validation, DI, or a sequence) are matched in order from the top row. Matching follows the error chain from the outside, as `errors.As` does.

| Order | Error | status |
|---|---|---|
| 1 | Has `GRPCStatus() *status.Status` (such as `status.Error`) | As is |
| 2 | Matches `grpcx.ErrorHandler[E]` (except when `E` is `error`) | The error returned by the handler is mapped with this table (starting from 1. However, the same handler is not matched again). A panic of the handler itself is `Internal` |
| 3 | `*fastapi.HTTPException` | code from table 9.8.2. For the message, if `Detail` is a string, use it. If nil, use the status phrase (`Not Found`). Otherwise, the JSON from `fastapi.JSONableEncoder`. `Headers` go into the trailer metadata with lowercase keys (`WWW-Authenticate` → `www-authenticate`. Reserved keys are dropped) |
| 4 | `fastapi.ValidationException` (`*RequestValidationError`) | `InvalidArgument` + `google.rpc.BadRequest` (§9.8.3) |
| 5 | `*fastapi.ResponseValidationError` | `Internal`, message `Internal Server Error`. The error is reported (below) |
| 6 | `context.DeadlineExceeded` | `DeadlineExceeded` |
| 7 | `context.Canceled`, `fastapi.ErrClientDisconnect` | `Canceled` (if the client has gone, nothing is written) |
| 8 | Message limit exceeded (an internal grpcx error) | `ResourceExhausted` (the same wording as `rpc_util.go` in grpc-go. Receive: `grpc: received message larger than max (N vs. M)`. After decompression: `grpc: message after decompression larger than max (N vs. M)`. Send: `trying to send message larger than max (N vs. M)` (`stream.go`. No prefix)) |
| 9 | panic (`*srverr.PanicError`) | `Internal`, message `Internal Server Error`. Reported |
| 10 | Otherwise | If there is `ErrorHandler[error]`, the error it returns is mapped with 1 to 9 (the "last resort", same as core's `ExceptionHandler[error]`). If not, `Unknown`, with message `err.Error()` (same as `status.FromError` in grpc-go). Both are reported |

- **Reporting**: Items 5, 9, and 10 are passed to `srverr.Report(ctx, err)`, as in REST's ServerError layer (uvicorn logs it, and tests fail). If there is no Reporter, it is written to slog.
- Sending `err.Error()` in item 10 follows the convention of grpc-go and connect-go. It differs from REST, which does not show details in the body of a 500. To hide it, rewrite it with `ErrorHandler[error]` (for example, return `status.Error(codes.Internal, "internal error")`. G-5).
- **Trailers-only response**: When response headers have not been sent yet (there is no message and no `SendHeader`), the status is sent in one HTTP/2 HEADERS frame (Trailers-Only. The `grpc-status` and the metadata of the trailer are put in the first header, and the handler ends without writing a body). After it is sent, a normal trailer is used.

#### 9.8.2 HTTP status to gRPC code (`CodeFromHTTPStatus`)

This is based on the reverse of the HTTP mapping of google.rpc.Code (`google/rpc/code.proto`, AIP-193). The gRPC `doc/http-grpc-status-mapping.md` (`HTTPStatusConvTab` in grpc-go. 400 → `Internal`, 404 → `Unimplemented`) is the mapping of "HTTP errors returned by a proxy". It does not fit application exceptions, so it is not used.

| HTTP | code | HTTP | code |
|---|---|---|---|
| 400 | `InvalidArgument` | 416 | `OutOfRange` |
| 401 | `Unauthenticated` | 422 | `InvalidArgument` |
| 403 | `PermissionDenied` | 429 | `ResourceExhausted` |
| 404 | `NotFound` | 499 | `Canceled` |
| 405 | `Unimplemented` | 500 | `Internal` |
| 408 | `DeadlineExceeded` | 501 | `Unimplemented` |
| 409 | `AlreadyExists` | 502 | `Unavailable` |
| 410 | `NotFound` | 503 | `Unavailable` |
| 412 | `FailedPrecondition` | 504 | `DeadlineExceeded` |
| 413 | `ResourceExhausted` | Other 4xx | `FailedPrecondition` |
| 415 | `InvalidArgument` | Other 5xx | `Internal` |
| | | 1xx to 3xx | `Unknown` |

409 can map to both `AlreadyExists` and `Aborted`. The choice is "already exists", which is common in REST CRUD. When `Aborted` is needed, return `status.Error(codes.Aborted, …)`.

#### 9.8.3 Validation error → `InvalidArgument` + `google.rpc.BadRequest`

- Attach one `google.rpc.BadRequest` to `details`, and make each `ErrorDetail` one `FieldViolation` (in the order of `Errors()`).
  - `field`: the loc converted to an AIP-193 field path. The leading `"message"` is dropped (`item.price`, `items[0].price`, `attrs["color"]`). Other sources are kept (`metadata.x-token`, `header.authorization`).
  - `description`: the pydantic `msg` (the same string as REST's 422).
  - `reason`: UPPER_SNAKE of `type` (`greater_than_equal` → `GREATER_THAN_EQUAL`).
- Status message: `validation error: ` followed by `<field>: <msg>` joined with `; ` (the first 10. If there are more, `; and N more`).
- `grpc-status-details-bin` is the `google.rpc.Status` proto (code, message, details) encoded in base64 without padding (same as grpc-go).

#### 9.8.4 Metadata and headers

| Direction | Rule |
|---|---|
| Receive | Same as `NewServerHandlerTransport` in grpc-go: request headers are put in with lowercase keys, except reserved ones (pseudo-headers starting with `:`, `content-type`, `user-agent`, `grpc-message-type`, `grpc-encoding`, `grpc-message`, `grpc-status`, `grpc-timeout`, and `te`. The exact set is the same as `isReservedHeader` in grpc-go). `content-type`, `:authority` (`r.Host`), and `user-agent` are included. Not all `grpc-*` keys are removed: `grpc-previous-rpc-attempts` and `grpc-retry-pushback-ms` pass through (same as grpc-go). Keys ending in `-bin` are decoded from base64 (with or without padding). If invalid, `Internal` (`malformed binary metadata`) |
| Send header | Values from `grpc.SetHeader` / `SendHeader`. Sent at the first message or at the status. `SetHeader` after sending is an error (same as grpc-go) |
| Send trailer | Values from `grpc.SetTrailer` and `HTTPException.Headers`. `-bin` is base64 (no padding) |
| Reserved | If a user tries to send a reserved key (the same set as the receive row), it is dropped (same as grpc-go). In addition, grpcx also drops `grpc-status-details-bin` (it writes the status details itself, so it must not collide. grpc-go does not reserve this key) |

`header` / `cookie` parameters (DI) read HTTP headers as they are, so header names are matched without regard to case, values are read as latin-1, and `-bin` values stay as base64 strings (same rules as REST).

#### 9.8.5 Deadline and cancellation

- `grpc-timeout` (`\d{1,8}[HMSmun]`) becomes `context.WithTimeout`. If invalid, `Internal` (`malformed grpc-timeout: …`).
- A client RST_STREAM or disconnect makes net/http cancel the request's ctx. If the handler returns the ctx error, the result is `Canceled` / `DeadlineExceeded` (items 6 and 7 of table 9.8.1).
- If the handler has not returned after the deadline has passed, the stream is closed without writing a status (the client sees `DeadlineExceeded` at its own deadline). On the custom transport of the same port, **only the case where it is blocked on a write** is implemented (§9.10.1. `http.ResponseController.SetWriteDeadline(deadline)` is applied only between `Send` / `SendHeader`, and a RST_STREAM makes `Send` return `DeadlineExceeded`). If the handler keeps computing without looking at ctx, it cannot be cut off (a known difference).
- Graceful shutdown: Running RPCs are waited for until uvicorn's shutdown (`TimeoutGracefulShutdown`), and after that the ctx is canceled. A long stream may watch `uvicorn.ShuttingDown(ctx)` and end itself (the ctx is the request's ctx, so it can be obtained).

### 9.9 Custom transport (same port. P11-02)

#### 9.9.1 Dispatch (`MatchRequest`)

- `Content-Type` is `application/grpc`, or starts with `application/grpc+` or `application/grpc;` (grpc-go's `grpcutil.ContentSubtype`). With `SamePort(false)`, it is always false.
- Among matching requests: if not POST, 405 (`Allow: POST`, body `invalid gRPC request method "GET"`). If not HTTP/2, 505 (`gRPC requires HTTP/2`). If the `ResponseWriter` is not an `http.Flusher` (it may follow `Unwrap`), 500 (`gRPC requires a ResponseWriter supporting http.Flusher`). All are plain text, the same as grpc-go. If the subtype is other than `proto` (such as `+json`), the status is `Unimplemented` (M6 supports only proto).
- gRPC-Web (P11-10): Dispatches `application/grpc-web`, `application/grpc-web+proto`, `application/grpc-web-text`, and `application/grpc-web-text+proto` (`GRPCWeb(true)` is the default. After `-text`, only `+`, `;`, or the end is allowed. Case is not significant. Has no effect with `SamePort(false)`). `application/grpc-websocket` and the like are not gRPC-Web. They are not dispatched and go to the REST side, which returns 404. With `GRPCWeb(false)`, gRPC-Web content types also go to the REST side and return 404. For matching requests, the 405 for non-POST and the `Unimplemented` for non-`proto` are the same as gRPC. Because it is also served over HTTP/1.1, the 505 check does not apply to gRPC-Web. A `ResponseWriter` that is not an `http.Flusher` (such as HTTP/1.1 behind a wrapper) does not get a 500. In that case the response is written out together at the end.

#### 9.9.2 Method resolution

Looked up by `/<service>/<method>` in `r.URL.Path` (split at the last `/`). If it does not start with `/`, or has no `/` at all, `Unimplemented` (`malformed method name: "<path>"`). If there is no service, `Unimplemented` (`unknown service <service>`). If there is no method, `Unimplemented` (`unknown method <method> for service <service>`). The wording is the same as `handleStream` in `server.go` of grpc-go v1.84.1. The table is an immutable map created at Build.

#### 9.9.3 Frames

- A 1-byte compression flag, a 4-byte big-endian length, and the body. If the length exceeds `MaxRecvMsgSize`, `ResourceExhausted` is returned without reading the body.
- The body is read from `r.Body` on the same goroutine (no reading goroutine and channel are created as in grpc-go's `ServeHTTP`. This is the main cause of the difference in §9.1.2). For unary and server-stream, after reading one message, EOF is checked. The wording is the same `Internal` as `serverStream.RecvMsg` in `stream.go` of grpc-go v1.84.1: for zero messages, `cardinality violation: received no request message from non-client-streaming RPC`. For two or more, `cardinality violation: received multiple request messages for non-client-streaming RPC`. If the body ends in the middle of a frame, `Internal` (`unexpected EOF`).
- Response: HTTP 200. `Content-Type` is the one from the request (returned as is, same as grpc-go). Declares `Trailer: Grpc-Status, Grpc-Message, Grpc-Status-Details-Bin`, and writes each message. Streams call `Flush` for each message. Unary flushes once with the final status.

#### 9.9.4 Compression

- Receive: `grpc-encoding` is `identity` or `gzip` (`compress/gzip`). Anything else is `Unimplemented` (`grpc: Decompressor is not installed for grpc-encoding "br"`) with `grpc-accept-encoding: gzip`. If the compression flag is set but `grpc-encoding` is missing or `identity`, `Internal` (`grpc: compressed flag set with identity or empty encoding`). `MaxRecvMsgSize` also applies to the size after decompression (compression bomb).
- Send: As in grpc-go's default, the response uses the same compression as the request (gzip if the request is gzip). `grpc-accept-encoding: gzip` is added.
- `grpc.SetSendCompressor` / `ClientSupportedCompressors` require grpc-go's internal types, so they do not work (they return an error. `docs/compat.md`).

#### 9.9.5 Limits and resources

- `MaxRecvMsgSize` (default 4 MiB) and `MaxSendMsgSize` (default `math.MaxInt32`) are per message. The App's `MaxBodySize` does not apply (§9.2.2).
- The number of concurrent streams, ping, and flow control are HTTP/2 settings of uvicorn (net/http) (api.md §2.5, "HTTP/2 settings"). `LimitConcurrency` also counts gRPC streams.
- One call creates 0 additional goroutines (only 1 when there is a request-scope cleanup, as in REST).

#### 9.9.6 Interface with grpc-go's API

- Puts a value that implements `grpc.ServerTransportStream` into the ctx (`Method`, `SetHeader`, `SendHeader`, `SetTrailer`). The `grpc.ServerStream` implementation uses a different type (the return values of `SetTrailer` differ. Confirmed in the spike).
- `peer.Peer`: `Addr` is `r.RemoteAddr` (the TCP peer, not the client after uvicorn's proxy headers. Same as grpc-go). `LocalAddr` is `http.LocalAddrContextKey`. With TLS, `AuthInfo` is `credentials.TLSInfo` (same as `ServeHTTP` in grpc-go).
- Of the grpc-go APIs used, `NewContextWithServerTransportStream`, `ServerTransportStream`, `ForceServerCodecV2`, and `reflection.NewServerV1` / `ServerOptions` are EXPERIMENTAL (proposed R-yy).

### 9.10 Dedicated port (grpc-go native. P11-02)

```go
gs, err := grpcx.Of(app).NativeServer(grpc.KeepaliveParams(kp)) // Builds the App
lis, _ := net.Listen("tcp", ":50051")
go gs.Serve(lis)        // After the App's Startup (for uvicorn.Server, after waiting for WaitStarted(ctx))
// To stop, call gs.GracefulStop()
```

- `NativeServer` builds the App (returning any error as is), creates the server with `grpc.NewServer(<opts made from grpcx's limits>..., <user opts>..., grpc.ForceServerCodecV2(codec))` in this order (later settings win), registers all services, and returns it. Each call returns a new `*grpc.Server`.
- Services in standard mode are also registered with a `ServiceDesc` wrapped by grpcx's invoker (so that instrumentation, interceptors, and error mapping are the same as on the same port). Code-first methods use a dynamic `ServiceDesc`.
- **Codec**: The codec handles grpcx's receive values (which hold raw bytes) and send values (already encoded) itself. Everything else (`proto.Message`) is delegated to grpc-go's `proto` codec (`encoding.GetCodecV2("proto")`). The name is `proto`. If a user passes a different `ForceServerCodec` / `ForceServerCodecV2`, code-first does not work. Since `grpc.ServerOption` cannot be inspected, this is not detected. It is prohibited in the godoc instead (because grpcx's codec is added last, grpcx's normally wins).
- grpcx options such as `MaxRecvMsgSize` are mapped to grpc-go's `ServerOption` (`grpc.MaxRecvMsgSize` and others) and placed before the user's opts (if the user passes the same option, the user wins).
- **Connection passed to DI**: a `*http.Request` synthesized from the metadata (`Method` POST, `URL.Path` is the full method name, `Proto` `HTTP/2.0`, `Header` is the metadata (`-bin` is converted back to base64), `Host` is `:authority`, `RemoteAddr` is the peer, `TLS` is the `State` of `credentials.TLSInfo`, the body is `http.NoBody`, and the ctx is the RPC's ctx). `NewExtSession` puts the App's connection info in (§9.2.3, item (E)).
- lifespan is handled by the side that serves the App (uvicorn). When a deployment uses only gRPC and a dedicated port, the user calls `app.Startup` / `app.Shutdown` (an example goes in the godoc. A helper like `grpcx.ServeNative` is not made in M6. §9.15 followup).
- grpc-go features such as `grpc.SetSendCompressor`, `StatsHandler` (otelgrpc), and enforced keepalive can be used here.

#### 9.10.1 Implementation notes (P11-02. Differences from the design, and decisions not in the design)

The implementation is `grpcx/` (`server.go`, `serve.go`, `native.go`, `options.go`, `bridge.go`), `grpcx/internal/transport/` (frames, compression, metadata, `Call`), and `grpcx/grpcxtest/`. Only the standard mode is covered. The extensions for interceptors, DI, code-first, and error mapping (P11-05 to P11-08) are not included (the part added in P11-06 is in §9.10.3).

- **`Of`** passes an unexported `protocol` (in `bridge.go`, the only file that imports core) to `core.UseExtProtocol`. `*Server` does not implement `ExtProtocol`. `RequiresHTTP2` takes the value of `SamePort` (an App with `SamePort(false)` does not require HTTP/2). Attaching `ExtInputs` (`AttachExtInputs`) is added in code-first P11-05.
- **Registration and Build**: `RegisterService` checks `HandlerType` (it panics under the same conditions as grpc-go). After Build (`BuildProtocol`), it panics. A duplicate service name is a Build error (the message contains `registered twice`). The method table is built at Build and replaced with `atomic.Pointer` (recompiling produces the same content).
- **Unimplemented**: A `/<service>/<method>` that is not in the table returns `Unimplemented` as Trailers-Only (the wording in §9.9.2).
- **`Call` (`internal/transport`)**: One per call. `Accept` checks POST, HTTP/2, the content subtype (only `proto`; others get `Unimplemented`), `grpc-timeout` (`Internal` if invalid), metadata (`Internal` if the base64 of `-bin` is invalid), and `grpc-encoding` (anything other than `identity` / `gzip` gets `Unimplemented` + `grpc-accept-encoding: gzip`). It then builds the ctx (metadata, peer, `grpc.ServerTransportStream`, deadline). `*Call` is the `grpc.ServerTransportStream`, and `*Stream` is the `grpc.ServerStream` (a separate type because the return value of `SetTrailer` differs).
- **Response shape**: Headers are sent when headers are set or when the first message is sent (`Content-Type` echoes the request's value. It declares `Trailer: Grpc-Status, Grpc-Message, Grpc-Status-Details-Bin`, and user trailers are added with `http.TrailerPrefix`). With no message, no headers, and no `SetHeader` value, the response is Trailers-Only (one HEADERS frame, no `Flush`). When there is a `SetHeader` value, the headers are sent separately and the response ends with trailers, as in grpc-go. `grpc-message` uses the same percent-encoding as grpc-go. A unary call does not `Flush` until the end; a stream calls `Flush` for each message.
- **Deadline and cancellation (moved from P11-06)**: `grpc-timeout` becomes `context.WithTimeout`. When the ctx ends, `context.AfterFunc` calls `r.Body.Close()`. The body of an HTTP/2 request in net/http does not watch the ctx, so this wakes a handler that waits in `Recv` (`Recv` returns the ctx error as a `DeadlineExceeded` / `Canceled` status). Closing the stream without writing a status, when a handler does not watch the ctx and does not return (§9.8.5), is not implemented. (In the design of one goroutine per call, there is no way to detach a handler without leaving it running. If the handler returns, its result is written as the status.) The exception is when a write is blocked: if the client does not read and the flow-control window runs out, `Send` never returns. So only while `Send` (and `SendHeader`) writes and `Flush`es, `http.ResponseController.SetWriteDeadline(the grpc-timeout deadline)` is set, and it is removed after the write. When the deadline is reached, net/http closes the stream with RST_STREAM (`INTERNAL_ERROR`), the blocked write fails, and `Send` returns `DeadlineExceeded`. (In this case the request ctx becomes `Canceled`, but if the deadline has passed, it reports `DeadlineExceeded`.) An idle stream or a stream that writes normally is not affected, because the deadline is removed by then. **Known differences**: (1) A write outside `Send`, that is, the period in which net/http flushes the rest of the body after the handler returns (a unary client that does not read a response larger than the window), cannot be stopped by the deadline. The status trailer is sent after that, so the connection timeout or shutdown handles it. (2) If a handler does not watch the ctx and does not return, it cannot be detached unless it writes. When a client sends RST_STREAM at its own deadline, the server ctx can become `Canceled`. This races with the server's own timer. The grpc-go native transport behaves the same way.
- **Cardinality**: For unary and server-stream requests, `Stream.Single` / `Call.RecvSingle` check with the wording in §9.9.3. (To check whether a second message exists, they read the body up to EOF, so a client must half-close even for unary calls. The grpc-go client does this.)
- **`panic`**: recovers it and returns `Internal` (`Internal Server Error`), and reports it with `srverr.Report` (or slog if there is none). `http.ErrAbortHandler` is not recovered.
- **Error mapping (provisional. Replaced with the table in §9.8 in P11-06. §9.10.3)**: An error that has a `status` is passed through as is. `context.DeadlineExceeded` / `Canceled` map to the corresponding code. Anything else becomes `Unknown` + `err.Error()` (the same as grpc-go. RPC-5). `HTTPException`, validation errors, and `ErrorHandler` are P11-06.
- **`NativeServer`**: After `App.Build`, the registered descriptors are registered as they are with `grpc.NewServer(MaxRecvMsgSize, MaxSendMsgSize, the user's opts...)`. The delegation of the codec (`ForceServerCodecV2`) was added in code-first P11-05 (§9.10.2). Wrapping at the invoker (instrumentation, interceptors, and mapping, to match the same port. §9.10) is P11-06 and P11-08. In the standard-mode dedicated port, panics are not recovered (grpc-go behavior).
- **Performance** (`BenchmarkUnary`, 32 bytes, including the grpc-go client, 18 cores, `-benchtime 2s`): same port 45 µs / 198 allocs, dedicated port 18 µs / 143 allocs (about 2.5 times. The same trend as the spike in §9.1.2). Ping-pong is 57 µs and 50 µs.
- **Tests**: `interop_test.go` ports the 14 cases of the grpc-go interop (`interop/test_utils.go`) (empty_unary, large_unary, client_streaming, server_streaming, ping_pong, empty_stream, timeout_on_sleeping_server, cancel_after_begin, cancel_after_first_response, custom_metadata, status_code_and_message, special_status_message, unimplemented_service, unimplemented_method) and runs them on two transports. (The `interop` package pulls in `x/oauth2`, so it is not imported. It uses the generated code in `interop/grpc_testing` instead.) `wire_test.go` talks directly with the net/http h2c client and checks Trailers-Only, 405, 505, compression, decompression bombs, panic, and deadline. Fuzzing covers the frame parser and the round trips of `grpc-timeout` and `grpc-message`.

#### 9.10.2 Implementation notes (P11-05. Code-first methods. Differences from the design, and decisions not in the design)

The implementation is `grpcx/service.go` (`Service`, `NewService`, `Mount`, options), `methods.go` (`Unary` / `ServerStream` / `ClientStream` / `BidiStream` and the four kinds of execution), `stream.go` (`Stream`, and the values for receiving and sending), `compile.go` (compilation at Build), `invoke.go` (the call frame and the provisional error mapping), `codec.go` (the codec for the dedicated port), and `bridge_codefirst.go` (the DI bridge. The second file that imports core).

- **Code-first also uses `grpc.ServiceDesc`**: Compilation turns each service into a dynamic `grpc.ServiceDesc` (`HandlerType` is `(*any)(nil)`, `Metadata` is the `.proto` path, and `impl` is an empty value). It is placed in the same table (`callTable`) and the same `RegisterService` as standard-mode services. `serveUnary` / `serveStream` on the same port and `NativeServer` both run on the same path as standard mode. The only differences are `method.codeFirst` (which puts the call environment into the context on the same port) and the codec for the dedicated port.
- **Passing messages**: `internal/transport` gets `Unmarshaler` (`UnmarshalWire([]byte) error`) and `Marshaler` (`AppendWire([]byte) ([]byte, error)`). `Call.Recv` and `Call.Send` accept these instead of `proto.Message`. The receiving value `receiver` is decoded with the wire plan (`Decode`). **A decode failure and a validation error are kept in the value, and `nil` is returned** (the grpc-go native transport wraps codec errors in `Internal`, so the handler maps them the same way on both transports: `*wire.DecodeError` → `Internal` (`grpc: failed to unmarshal the received message: …`), and `wire.ErrExpansion` → `ResourceExhausted`). The sending value `encoded` is a byte slice that the handler has already validated and encoded (so that response validation errors can be mapped). The codec for the dedicated port writes `*encoded` as is.
- **Codec for the dedicated port**: `NativeServer` adds `grpc.ForceServerCodecV2(codec)` at the end, and only when there are code-first services. Its name is `proto`. The codec handles `transport.Unmarshaler` / `Marshaler`, and delegates everything else to `encoding.GetCodecV2("proto")`.
- **DI (scaffolding)**: `Mount` first attaches the ExtInputs to the App with `core.NewExtInputs` + `AttachExtInputs` (`Owned` is the fields that have a `pb` tag. This includes `pb:"-"` and `pb:"*"`). `ExtSpec.Prepare` makes an entry for the `In` of each **method that needs the engine**, as decided by compilation (the `Dependencies` option, or an `In` after `Without(Owned)` that has dependencies, header, cookie, injected types, or path/query/body). `ExtSpec.Check` makes it a Build error to inject `*Request` / `*Response` / `*WebSocket` / `*BackgroundTasks`, and to have a path / query / body / form / file without `pb` (the rules for the `metadata` tag are in P11-06). A method that does not need the engine does not create a session (the omission in §9.7).
- **Call frame `frame`**: One per call. The sequence is `open` (`NewExtSession`, own) → `solve` (`SolveInto`. If there is no session, only validation errors) → the handler → `endFunction` (function scope, before the response is sent) → `scheduleEnd` (request scope. On the same port, `End` is called through `callEnv.runAfter` after the status is written. On the dedicated port, `End` is called when the handler returns, which is before the response is flushed. grpc-go's native transport has no point at which the handler can run later. This is a known difference). **D-098**: Each call has `defer f.guard(&err)`. Even after a panic (`Internal` + report), a return in the middle, or an error from `SolveInto`, it ends with `Finish` if `End` has not been reserved. The test `TestCodeFirstSessionEndsWhateverHappens` (a panic, a failure in a later dependency, a server-stream that the client discards, and a bidi where the handler returns in the middle) confirmed that the count of opened sessions matches the count of closed ones.
- **Connection**: On the same port, dependencies see a real `*http.Request` (`callEnv`, via `ctx.Value`). The dedicated port uses `synthRequest` (as in the table in §9.10. `-bin` is base64, `:authority` is `Host`, and TLS is `credentials.TLSInfo`).
- **Interceptor**: On the dedicated port, a unary interceptor enters the chain through the `interceptor` argument of `MethodDesc.Handler`. It gets `*In` as `req` (only the `pb` fields are filled), and it receives the raw error from the handler (the mapping is outside the chain). grpc-go calls a stream interceptor outside `StreamDesc.Handler`. Interceptors on the same port are P11-06.
- **Provisional mapping** (`statusError` in `invoke.go`. P11-06 replaces it with the table in §9.8): An error that has a status (even if wrapped) is passed through as is. `ValidationException` becomes `InvalidArgument` (the message is `validation error: <field>: <msg>; …`. There are no `BadRequest` details). `*ResponseValidationError` is reported as `Internal Server Error`. `context.DeadlineExceeded` / `Canceled` map to their codes. Anything else becomes `Unknown` + `err.Error()`. There is no mapping for `HTTPException` and no `ErrorHandler`. The status message for a stream validation error does not say which message number it is (P11-06).
- **`Stream.All`**: The rule that it can be ranged over only once is not enforced (it works by repeated `Recv`, and after EOF it keeps returning EOF).
- **Order of execution**: Response validation and encoding happen before `EndFunction` (steps 7 → 8 in table 9.7). The server-stream sequence is pulled after `EndFunction`.
- **Performance** (`BenchmarkGRPCUnary`, 32 bytes, 18 cores, including the grpc-go client): same port 30 µs / 197 allocs (standard mode 27 µs / 197 allocs), dedicated port 12.7 µs / 140 allocs (standard mode 12.8 µs / 143 allocs). With a three-level dependency, +5 to 6 µs / +23 to 41 allocs. Code-first stays within +20% of standard mode. Recording in `docs/benchmarks.md` is done by the orchestrator.
- **`examples/grpc-code-first`** is not created in this task (the P11-05 row in the table in §9.14. followup).

#### 9.10.3 Implementation notes (P11-06. DI, metadata, error mapping, interceptors. Differences from the design, and decisions not in the design)

The implementation is `grpcx/errmap.go` (the mapping table, `ErrorHandler`, `CodeFromHTTPStatus`, BadRequest), `wrap.go` (the wrapper outside the invoker), and `metadata.go` (the `metadata` tag). The provisional `statusError` in `invoke.go` was removed.

- **Wrapper (`wrap.go`)**: Build wraps the `ServiceDesc` of every service (standard mode and code-first) with `wrapDesc`, and **both transports use the wrapped table** (both the `callTable` on the same port and the `RegisterService` of `NativeServer`). The wrapper does three things: (1) recovers panics (`Internal Server Error`, reported. `http.ErrAbortHandler` is re-panicked on the same port so that net/http handles it. On the dedicated port it is swallowed so the process does not crash, and it becomes `Internal`), (2) runs the server interceptors (`UnaryInterceptors` / `StreamInterceptors`. As in the grpc-go chain, the ones passed first are the outer ones), and (3) applies the mapping in table 9.8.1 **outside** the chain. For this reason, interceptors see the raw errors of the method (such as `*fastapi.HTTPException`). When a user on the dedicated port passes `grpc.UnaryInterceptor` / `grpc.StreamInterceptor`, a unary call sees the raw error outside grpcx's interceptors, but **a stream sees the status after mapping, because it is outside the wrapper** (grpc-go calls stream interceptors outside `StreamDesc.Handler`. A known difference).
- **`ErrorHandler`**: `Server` keeps a table of handlers in registration order (registering the same `E` replaces the earlier one). Matching starts from the outside of the chain, and at each link it does type assertions in registration order. The return value of the handler is mapped again from the first row of the table (the same handler is not asked again. The depth is up to 8). **Returning `nil` declines** (the next handler or table row answers). A panic in a handler becomes `Internal`. `E = error` is the last resort (row 10 of the table). It reports the original error first, and it does not report twice when mapping its return value. **Registration after Build panics** (the same as `RegisterService`. The design document did not decide when).
- **`HTTPException`**: The message and code follow the table. `Headers` is sent with `grpc.SetTrailer(ctx, …)` (lowercase keys. Reserved keys and `grpc-status-details-bin` are dropped). So in a response with only trailers, they end up in the headers. A `security` failure (`401` + `WWW-Authenticate: Bearer`) also gets `www-authenticate` (as in the design document. This conflicts with the request that WWW-Authenticate is not sent, so it needs confirmation).
- **Validation errors**: An input validation error is a `*inputError` (it embeds `*fastapi.RequestValidationError`, and can be extracted with `errors.As`). It holds the descriptor of the request message and, for streams, the message number. The descriptor is needed because only the descriptor can tell whether a loc string is a "field name" or a "map key" (`attrs["color"].price`). The `field` in BadRequest is as in §9.8.3. `reason` is `strings.ToUpper(type)`. The message lists the first 10 errors. Beyond 10, it adds `; and N more`. When the decoder limit (`wire.MaxErrors` = 100) has been reached, it adds `; and N or more` (there may be more). For the message number in a stream, the text is `validation error in message N: …` (for receiving in client-stream and bidi, `Stream.Recv` / `All`).
- **Stream receive failures**: A wire failure (not protobuf, or a dropped connection) is **latched** in `recvState`. After that, `Recv` returns the same error and does not read further. `All` and the client-stream sequence end after that error (a finding from the P11-05 review. Validation errors are not latched).
- **`metadata` tag**: `internal/reflectx` treats `metadata` as an argument tag, like `arg` and `pb` (constraint tags can be attached. For REST, providers, and struct dependencies, it gives `ArgFieldsError`). grpcx builds the binding plan from the types that Build compiled with `schema.CompileField`. Values are read from `metadata.FromIncomingContext(ctx)` (including `:authority`). For `string` and scalars, the first value is used (`SetFromString`). For `[]T`, all values are used (`SetFromStrings`). For `[]byte`, the string's bytes are used (for `-bin`, grpc-go has already decoded it). The default value is set with `SetFromStringUnchecked` (`default:"null"` does nothing). Required works the same as for header. The loc of an error is `("metadata", key)`. Build errors: keys with uppercase letters or invalid characters, keys that start with `grpc-`, empty keys, `pb` (other than `-`), REST source tags, `depends` / `security`, and combination with injected types, types such as map or interface, and duplicate keys. For binding order, "message validation errors → metadata errors" is passed to `SolveInto` as `inputErrs` (engine header and cookie errors come first). Client-stream and bidi also bind only metadata.
- **`ParallelDependencies`**: `core.ExtEntry.Parallel` was added (`extDepRoute` removes `Sequential` and sets `ParallelDependencies`). A method's setting overrides the service's.
- **Connection**: The `*http.Request` seen by dependencies on the same port is now `env.r.WithContext(ctx)` (the RPC ctx, which has the `grpc-timeout` deadline, the metadata, and the peer). It is now the same as `synthRequest` on the dedicated port (a finding from the P11-05 review).
- **`wire.Limits`**: `Message.WithLimits(Limits{MemoryFloor: MaxRecvMsgSize})` is applied to the plans for `In` and `Req` (`MaxRecvMsgSize(0)` means the default of 4 MiB).
- **`*Server.NativeServer`**: It registers the wrapped table. The godoc says that on the dedicated port, request-scope cleanup runs asynchronously in `ExtSession.End` (a goroutine with tracking). So work that must finish before the response (such as a commit) belongs in function scope.
- **Known differences and remaining work**: On the dedicated port, a user's stream interceptor sees the status after mapping. Reporting to `RequestObserver` and `Logger` are P11-08. `examples/grpc-errors` is not created (followup).

### 9.11 Reflection, health, and `.proto` delivery (P11-07)

- **reflection** (`Reflection(true)`): Registers `reflection.NewServerV1(reflection.ServerOptions{Services: s, DescriptorResolver: resolver})` for v1 and v1alpha (`asV1Alpha` is unexported, so `reflection.NewServer` is used). The resolver checks the App's `*protoregistry.Files` (code-first) first, and then `protoregistry.GlobalFiles` (standard mode and WKT), in that order (confirmed in the spike). `Services` is `s.GetServiceInfo()` (the names and methods of all services. The file name is in `Metadata`).
- **health** (`Health(true)`): Registers `health.NewServer()`, and after Build sets `""` and all services to `SERVING`. It does not switch to `NOT_SERVING` automatically at shutdown (there is no way to coordinate with the uvicorn lame duck. Set it manually with `s.Health().SetServingStatus`. See the followup in §9.15).
- **`ProtoURL(url)`**: Adds two REST routes to the App (with `AddRoute`, `IncludeInSchema(false)`, and the names `grpc_proto_index` / `grpc_proto_file`). `GET {url}` returns `{"files": ["items/v1/items.proto", ...]}` (JSON). `GET {url}/{file:path}` returns the body with `text/plain; charset=utf-8` (404 if the file does not exist).
- **CLI**: `(*Server).ProtoFiles()` is used by `fastapi-go proto` in P12-02 (it uses the mechanism that exports through a hidden flag).
- **DoD**: Go tests cover, with a reflection client (`grpc_reflection_v1`), listing, fetching files, and fetching WKT dependencies, and cover health Check and Watch. The grpcurl scenarios (`list`, `describe`, and a unary call with `-d`) run with a script in `scripts/`, and are skipped if grpcurl is not installed (`go run github.com/fullstorydev/grpcurl/cmd/grpcurl@<version>` is also allowed, but do not add it to go.mod).

### 9.12 Interceptors, telemetry, and logging (P11-08)

The core instrumentation from P12-01 (D-092) has two parts (`core/instrument.go`). One is `Instrumentation`, where `Wrap` creates the server span and metrics at the outermost layer of the stack. The other is `RequestObserver`, which goes into the request context (`Operation`, `RouteSelected`, `ValidationFailed`, `Exception`, `Data`). gRPC uses them as follows, from the outside in:

1. **Server span** (`Wrap` in telemetry. Same port only): Routing is inside `Wrap` (§9.2.3), so gRPC requests also pass through `Wrap`. For `POST` with `Content-Type: application/grpc*` (including gRPC-Web), telemetry **switches to the rpc conventions**. The rpc conventions in the semconv (schema 1.44.0) fixed by P12-01 use new names. The span name is `<package>.<Service>/<Method>` (`rpc.method`. Until `RouteSelected` is called, it is `grpc`). The attributes are `rpc.system.name=grpc`, `rpc.method`, `rpc.response.status_code` (names such as `OK` and `NOT_FOUND`), `error.type` (on failure), `server.address`, `server.port`, `network.peer.address`, and `network.peer.port`. The metric is `rpc.server.call.duration` (s). The old names (`rpc.system`, `rpc.service`, `rpc.grpc.status_code`, and `rpc.server.duration` (ms)) are not used. The code is read from the response's `Grpc-Status` (in the trailer, or in the headers of a Trailers-Only response). Only `UNKNOWN`, `DEADLINE_EXCEEDED`, `UNIMPLEMENTED`, `INTERNAL`, `UNAVAILABLE`, and `DATA_LOSS` set the span to Error. **telemetry does not import grpc** (it decides only from strings. The `telemetry` rule in depguard). It does not use HTTP `http.route`. Instead, grpcx tells the method with `RouteSelected("/pkg.Service/Method", false)` (a method that the server does not have is not reported: `rpc.method=_OTHER` plus `rpc.method_original`). For details, see `docs/design/telemetry.md` §3. Metadata, messages, and `authorization` appear in neither attributes nor logs.
2. **Log** (`Logger(l)`): One record per call (`INFO`. If the code is not `OK`, `WARN`. `Unknown` / `Internal` / `DataLoss` are `ERROR`). The message is `gRPC call`. The attributes are `service`, `method`, `code` (the name of the code, such as `NotFound`, from grpc-go's `Code.String()`), `duration`, and `peer`. Only when `l` has Debug enabled, a failed call also gets `error` (the error before mapping. It may contain details that are not sent to the client). Metadata and messages are not logged. It logs on both the same port and the dedicated port (on the same port, a method that does not exist is also logged as `Unimplemented`. The dedicated port is not logged, because grpc-go answers by itself). It is off by default (the uvicorn access log outputs the HTTP line).
3. **Panic recovery** (`Internal`, reported. The stack is also passed to `RequestObserver.Exception`). grpc-go crashes the process on a panic, but grpcx recovers it (the same as REST. `docs/compat.md`).
4. (Decoding)
5. **User interceptors** (`UnaryInterceptors` / `StreamInterceptors`. They are grpc-go types, so go-grpc-middleware and similar libraries work as they are).
6. Validation, DI, and the handler. grpcx reports operation spans to the `RequestObserver` in the context (`fastapi.RequestObserverFromContext(ctx)`. If there is none, it does nothing and allocates nothing. `observe.go`). The spans are the same as the REST pipeline: `TelemetryOperationDependencies` (opens the session, binds metadata, validates, and resolves dependencies), `TelemetryOperationEndpoint` (the handler. For function, the handler's symbol), and `TelemetryOperationSerialization` (response validation and encoding. For server-stream there is one for the whole sequence, not one per element. Bidi has no serialization). For the error at the end of an operation: if it is a status error (one that has `GRPCStatus`), it is nil (it is an answer, not a failure). Otherwise it is passed as is (telemetry judges that `*HTTPException` and validation errors are answers). A panic is passed as a panic error. `RouteSelected` is called by each method's wrapper (wrap.go). For standard-mode services (generated by protoc), only the route and exceptions are reported, and no operation span is output. A validation error (`*RequestValidationError`) is passed to `ValidationFailed` once, at the entrance of the mapping (depth 0), including the case where ErrorHandler answers. Items 5, 9, and 10 in table 9.8.1, and panics, are passed to `Exception` (a panic includes its stack).

- The mapping (§9.8) is done outside item 5 and inside item 2 (the log records the final code).
- **The dedicated port** has no `Wrap` (it has no HTTP layer). For instrumentation, the user passes grpc-go's `StatsHandler` (such as otelgrpc) with `NativeServer(grpc.StatsHandler(...))` (a dependency of the user. grpcx does not import otel). The operation span and `RouteSelected` are not output, because there is no `RequestObserver` (`Logger` is output on the dedicated port too).
- `StatsHandler` cannot be used on the same port (it is a feature of the grpc-go transport).

### 9.13 Unified handler (REST, gRPC, and GraphQL. P11-09)

As decided in D-032, no shared name tag is added. Instead, each transport's tags are placed in one struct. In the typical case, two tags are enough.

```go
type GetItemIn struct {
	ItemID int         `path:"item_id" pb:"1" ge:"1"` // GraphQL argument name is itemId (derived)
	User   CurrentUser `depends:""`                  // All three are the same DI. CurrentUser is built from Authorization
}

type Item struct {
	Name  string   `json:"name" pb:"1"`
	Price float64  `json:"price" pb:"2" gt:"0"`
	Tags  []string `json:"tags" pb:"3"`
	Cost  float64  `json:"cost" pb:"-"` // REST and GraphQL only
}

func getItem(ctx context.Context, in GetItemIn) (*Item, error) {
	it, ok := store.Get(in.ItemID)
	if !ok {
		return nil, &fastapi.HTTPException{StatusCode: 404, Detail: "Item not found"} // NotFound in gRPC
	}
	return it, nil
}

func main() {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.Provide(app, currentUser)

	fastapi.Get(app, "/items/{item_id}", getItem)         // GET /items/3
	svc := grpcx.NewService("items.v1.ItemService")
	grpcx.Unary(svc, "GetItem", getItem)                   // /items.v1.ItemService/GetItem
	grpcx.Of(app, grpcx.Reflection(true)).Mount(svc)
	gql := graphql.NewSchema()
	graphql.Query(gql, "item", getItem)                    // { item(itemId: 3) { name } }
	graphql.Mount(app, "/graphql", gql)

	uvicorn.Main(app) // REST, GraphQL, and gRPC on the same port (h2c is enabled automatically)
}
```

- Constraints on the unified handler (a proposed update to api.md §1.5. Aligned with G-1 for GraphQL. RPC-4): `Out` is a pointer to a struct (REST documents it as `T`, gRPC uses it as the message, and GraphQL uses it as nullable). The only injected types allowed for `In` (and for providers) are `HTTPConnection` and `SecurityScopes`. An `In` that contains `*Request`, `*Response`, `*WebSocket`, or `*BackgroundTasks` is a Build error for gRPC and GraphQL (it can be used in REST-only handlers).
- The same `HTTPException` becomes a 404 JSON response in REST and `NotFound` in gRPC. A validation error becomes a 422 `detail` in REST and `InvalidArgument` + `BadRequest` in gRPC (`field: item_id`, and `description` is the same pydantic msg).
- The e2e test of `examples/unified` (DoD of P11-09) compares normal results, 404, validation errors, and authentication errors (401 / `Unauthenticated` + `www-authenticate`) across the three transports.

### 9.14 Package and file layout (follows layout.md §3)

| Path | Kind | Contents | Task |
|---|---|---|---|
| `core/export_ext.go` (added to the P10-11 bridge) | core (`//fastapi:internal`) | `ExtProtocol`, `UseExtProtocol`, `AttachExtInputs`, `ExtSpec.Owned`, `ExtSession.EndFunction` / `End`, sessions outside the root | P11-11 |
| `core/app_stack.go`, `core/app.go` | core | The routing layer (inside `Wrap`), `(*App).RequiresHTTP2` (public. The target in `tools/facadegen/api.txt` is a method, so the list does not change, and it appears in `surface.txt`) | P11-11 |
| `internal/params`, `internal/depgraph` (added) | internal | Excluding fields from binding by `Owned` per field (a generalization of `BindOptions.SkipArgs` / `Route.RootArgs` from P10-11) | P11-11 |
| `schema/access.go`, `schema/check.go` | Public (unstable helper API) | Reading and writing Opt / UnionN, `CheckValue`, `CallHook`, converted default values | P11-12 |
| `grpcx/doc.go`, `server.go`, `options.go` | Public | `Server`, `Of`, options, and an unexported type that implements `ExtProtocol` | P11-02 |
| `grpcx/service.go`, `methods.go`, `stream.go` | Public | `Service`, `NewService`, `Unary` and others, `Stream` | P11-03, P11-05 |
| `grpcx/errors.go` | Public | `ErrorHandler`, `CodeFromHTTPStatus`, mapping | P11-06 |
| `grpcx/native.go` | Public | `NativeServer`, the delegating codec, synthetic requests | P11-02 |
| `grpcx/reflection.go`, `health.go`, `protourl.go` | Public | §9.11 | P11-07 |
| `grpcx/grpcxtest/` | Public | `NewClient`, `NewNativeClient` | P11-02 |
| `grpcx/internal/transport/` | internal (only code under `grpcx/` can import it) | Frames, compression, headers and trailers, timeout, metadata conversion, the implementation of `ServerTransportStream` / `ServerStream`, gRPC-Web (P11-10) | P11-02, P11-10 |
| `grpcx/internal/protogen/` | internal | Parsing of `pb` tags, type mapping, naming, building and validating `FileDescriptorProto`, printing `.proto` | P11-03 |
| `grpcx/internal/wire/` | internal | Codec (plan compilation, decoding, validation walk, encoding), fuzzing | P11-04 |
| `grpcx/internal/invoke/` | internal | The invoker (§9.7), the interceptor chain, calls to the bridge (`ExtSpec`, `Check`, sessions), operation spans and logs, and execution of error mapping | P11-05, P11-06, P11-08 |
| `examples/grpc-standard` (+ generated code in `greeterpb/`) | Example | Standard mode, same port | P11-02 |
| `examples/grpc-dedicated-port` | Example | `NativeServer` | P11-02 |
| `examples/grpc-code-first` | Example | The four kinds of methods, `.proto` golden | P11-05 |
| `examples/grpc-errors` | Example | `HTTPException`, validation, `ErrorHandler`, metadata, security | P11-06 |
| `examples/grpc-reflection` | Example | reflection, health, `ProtoURL` | P11-07 |
| `examples/unified` | Example | §9.13 | P11-09 |

- Imports of grpcx: the root `fastapi`, `schema`, `core` (only the bridge identifiers), and `internal/{depgraph, reflectx, srverr}`. Other `core/…` packages, such as `core/datastructures`, are not used. `telemetry` is not imported (and the reverse is also not true).
- The generated code in `examples/grpc-standard/greeterpb` is committed (protoc-gen-go v1.36.12, protoc-gen-go-grpc v1.6.2. The steps to regenerate are written in the `//go:generate` comment in `doc.go`. The generator tools are not added to go.mod).
- In the `Examples` column of the public docs (GR-01 to GR-07 in public-docs.md): GR-01 → `grpc-standard` and `grpc-code-first`, GR-02 → `grpc-code-first`, GR-03 → `grpc-standard` and `grpc-dedicated-port`, GR-04 → `grpc-code-first`, GR-05 → `grpc-errors`, GR-06 → `grpc-reflection`, GR-07 → `unified`.

### 9.15 Proposed changes to task split (`docs/plan/tasks-P11.md`. The orchestrator applies them)

**Tasks to add**

- **P11-11** Extend the core bridge for gRPC — deps: P11-01, P10-11 — agent: `impl` (risk class R2: the concurrency foundation and the public API `RequiresHTTP2`)
  - Content: Implement (A) to (E) in §9.2.3 and `(*App).RequiresHTTP2` (`core/export_ext.go`. The routing layer is inside `Instrumentation.Wrap`). Include the ExtInputs attached to the App in the collection of lifespan dependencies. Add a section "Points of contact with extension packages" to api.md §9 (the bridge is an internal API, so only the key points and `RequiresHTTP2`). If this starts before P10-11, the basic part of the bridge is also created here.
  - DoD: With a test protocol and ExtInputs in external tests of `core`, check: routing (before middleware, inside `Wrap`, and root_path removal), aggregation of Build errors, `RequiresHTTP2` (h2c is enabled by uvicorn's `HTTP2Requirer`), that `Owned` fields are not bound, DI (Override generations, cache, lifespan, `max_concurrency`, and the order and replacement of the two cleanup stages), and a context without connection info (the dedicated port). The allocs/op of hello on an App without a protocol does not change.
- **P11-12** Helper API in schema (for gRPC) — deps: P11-01 — agent: `impl`
  - Content: Reading and writing Opt and UnionN through reflect (getting state, setting values), `(*Type).CheckValue` (constraint tags, Literal, and Enum membership. No recursion and no `Validate`), `(*Type).CallHook` (only the `Validate` of that type), and getting converted default values. As with `ValidateValue`, each one is documented in godoc as an "unstable API".
  - DoD: With the same input as the existing `Decoder`, the error type, msg, and ctx match (part of the REST golden is re-checked from Go values).

**Tasks to revise**

| Task | Revision |
|---|---|
| P11-02 | Change the content to "its own transport (§9.9. Does not use grpc-go's `ServeHTTP`), `grpcx.Of`, standard mode with `grpc.ServiceRegistrar`, routing by `ExtProtocol`, `NativeServer` (§9.10), `grpcxtest`, deadline (§9.8.5), `examples/grpc-standard`, `grpc-dedicated-port`". Add **P11-11** to deps (because `Of` uses `UseProtocol`). Add to DoD: "the grpc-go interop cases (`DoEmptyUnaryCall`, `DoLargeUnaryCall`, `DoClientStreaming`, `DoServerStreaming`, `DoPingPong`, `DoEmptyStream`, `DoTimeoutOnSleepingServer`, `DoCancelAfterBegin`, `DoCancelAfterFirstResponse`, `DoCustomMetadata`, `DoStatusCodeAndMessage`, `DoSpecialStatusMessage`, `DoUnimplementedMethod`, `DoUnimplementedService` in `interop/test_utils.go`) pass on both transports". `google.golang.org/grpc/interop` pulls in `golang.org/x/oauth2` and similar, so it is not imported. Instead, the behavior is ported using the generated code in `interop/grpc_testing`. |
| P11-03 | State everything in §9.5 in the content (tag grammar, presence, oneof declaration order, naming, files per package, `json_name`, and printing of `.proto`). The `.proto` golden of `examples/grpc-code-first` is P11-05 |
| P11-04 | Add **P11-12** to deps. State §9.6 in the content (classification of wire failures and validation errors, the order of the validation walk, and response validation) |
| P11-05 | Add **P11-02** to deps (integration tests need a transport). Make the content follow the signatures (§9.3.3) and the order in §9.7. `examples/grpc-code-first` |
| P11-06 | Add **P11-11** to deps. Move "reflect the deadline in ctx" to P11-02. Content: the `metadata` tag, the rules for header / cookie / injected types (§9.4. `ExtSpec.Check`), DI through the bridge, `ErrorHandler`, mapping (§9.8), `BadRequest`, and user interceptors. `examples/grpc-errors` |
| P11-07 | Add **P11-02** to deps (grpcurl needs the delivery). Content: §9.11. `examples/grpc-reflection` |
| P11-08 | Content follows §9.12: telemetry's `Wrap` switches to the rpc conventions for gRPC (by Content-Type) (it does not import grpc, and reads `Grpc-Status` from the trailer). grpcx reports operation spans, `ValidationFailed`, and `Exception` through `RequestObserver`. The `Logger` option. DoD: With the in-memory exporter, check span names, attributes, and codes, operation spans, and metrics (on the same port). deps stay P11-06 and P12-01 |
| P11-10 | Change agent to `impl`, and deps to P11-05 and P11-06. Change the content to "Implement gRPC-Web (§9.16). Connect is deferred". DoD: With a gRPC-Web client (either an own implementation in the test, or a development-only script that uses the gRPC-Web transport of `@connectrpc/connect-web`), check unary, server-stream, errors, and CORS |

**followup (after M6)**: `grpcx.ServeNative` (lifespan and signals for a deployment that has only the dedicated port), linking health with the uvicorn lame duck, `SourceCodeInfo` (comments in reflection), codec speedup using `unsafe` offsets (P13-02), a JSON codec (`application/grpc+json` and Connect), and services that belong to an `APIRouter` (providers on a router).

### 9.16 gRPC-Web / Connect (P11-10)

Conclusion: gRPC-Web was implemented (same port only, enabled by default). Connect was deferred. The table below is the evaluation made at design time. The implementation results are written in the list after the table.

| | gRPC-Web | Connect |
|---|---|---|
| Wire | The same frames as gRPC. The trailer is the last frame of the body (flag 0x80, and its content is an HTTP/1-style header block). `-text` encodes the body as base64 | For unary, the raw body without an envelope (`application/proto` / `application/json`). Errors are a JSON body with an HTTP status. `GET` is also allowed. Streams use envelopes of `application/connect+proto` / `application/connect+json`, and a JSON end message |
| HTTP | HTTP/1.1 and HTTP/2 | HTTP/1.1 and HTTP/2 |
| Method kinds | unary and server-stream (browsers cannot send client-stream or bidi) | unary and server-stream (HTTP/1.1), all kinds (HTTP/2) |
| Implementation cost (on top of our own transport) | Small: Content-Type check, framing the trailer, base64 for `-text`, allowing HTTP/1.1, CORS | Large: JSON encoding requires implementing the proto3 JSON mapping (lowerCamel names, int64 as strings, enum names, Timestamp in RFC 3339, bytes in base64, and so on) for code-first types. Binary alone would be small, but the value of Connect without JSON is low |
| Overlap with existing options | The only standard way to call gRPC services from a browser | Calling from a browser or curl with JSON is already covered by REST |

**Decision (implemented in P11-10)**: Implement gRPC-Web (binary and text, unary and server-stream. Same port only). Defer Connect (re-evaluate after the JSON mapping). The reasons for deferring Connect are the "Implementation cost" and "Overlap with existing options" rows in the table.

- **Routing and enabling**: It can be switched off with `grpcx.GRPCWeb(on bool)` (default true). Content types and routing are in §9.9.1. gRPC on the same port is already handled before the middleware, so it is not turned off for browser POST requests (RPC-6).
- **Response shape**: The HTTP status is always 200. The status is always a trailer frame at the end of the body (flag `0x80`, lines of `name: value`. These are `grpc-status`, `grpc-message` (percent-encoded), `grpc-status-details-bin`, and trailing metadata (keys sorted)). The same holds even if no message is sent, and the Trailers-Only header form is not used. The response `Content-Type` is the request's. So that telemetry can read the status, `Grpc-Status` is also copied to the HTTP trailer (`http.TrailerPrefix`) (browsers ignore it).
- **Text version (`-text`)**: The response is a concatenation of base64 fragments. On each flush, the pending data is written out completely with padding (the last fragment, which holds the trailer, also has padding). The client decodes each fragment separately, not the whole thing with one `atob`. The base64 of a request accepts a concatenation of padded fragments and CR / LF, and returns the part that can be decoded first. Invalid base64, or base64 cut off in the middle, is `Internal`.
- **HTTP/1.1 and HTTP/2 (h2c)**: Served on both. On HTTP/1.1, client-stream and bidi methods return `Unimplemented` (they are not refused on HTTP/2. gRPC-Web browser clients cannot send client streams, so in practice only one-message requests occur. HTTP/2 behavior has no dedicated test). On HTTP/1.1, full duplex is not used. This is because once the response starts being written, net/http discards the unread body.
- **Read deadline (HTTP/1.1)**: The `grpc-timeout` (or the earlier of the request ctx deadline) is also set as the connection's read deadline, and a client that stops the body midway is cut off with `DeadlineExceeded`. The deadline is never extended beyond `http.Server.ReadTimeout` (it is capped by `ReadTimeout`. `Accept` in `internal/transport/call.go`).
- **Excluding metadata (common to all transports)**: Hop-by-hop headers (including those listed in `Connection`) are dropped from input metadata. Hop-by-hop headers and `content-length` are dropped from output metadata. Even in a plain gRPC response, these names are ignored.
- **Middleware**: gRPC-Web also answers before the App's middleware, as gRPC does (including authentication. §9.2.2). `grpcx.WebMiddleware(mws ...fastapi.Middleware)` (a `ServerOption`) applies only to gRPC-Web requests, and the first one is the outermost. Passing nil panics. A panic inside them is not recovered by grpcx.
- **CORS**: In production, a POST does not pass through the App's middleware, so pass `middleware.CORS(...)` to `WebMiddleware`. A preflight (OPTIONS, without Content-Type) goes to the REST side, so the App's CORS answers it. For this reason, CORS must be set on both the App and `WebMiddleware`. An example configuration is in the godoc of `WebMiddleware` in `grpcx/options.go` (allowed headers `content-type`, `x-grpc-web`, `x-user-agent`, and `grpc-timeout`; exposed headers `grpc-status`, `grpc-message`, and `grpc-status-details-bin`).
- **Verification**: The gRPC-Web client in the tests (4 content types × HTTP/1.1 and h2c) checks unary, server-stream, errors (NotFound, Unimplemented, DeadlineExceeded, panic, and the message size limit), metadata, code-first validation errors, CORS, gRPC and REST coexisting, `GRPCWeb(false)`, `SamePort(false)`, the scope of `WebMiddleware`, and flushing of server-stream. `FuzzBase64Reader` is provided for reading base64.

### 9.17 Compatibility and differences from grpc-go (proposed entries for `docs/compat.md`)

| Item | grpcx | Reference |
|---|---|---|
| Unsupported content subtype (such as `application/grpc+json`) | `Unimplemented` (`grpc: unsupported content-subtype "json" (only proto is served)`. On the same port, only `proto`) | grpc-go falls back to proto for a subtype with no registered codec (on the dedicated port, grpc-go's behavior is kept) |
| Panic in a handler | Returns `Internal` and reports it (the process does not crash) | grpc-go does not recover it |
| Other errors | `Unknown` + `err.Error()` (unlike REST's 500, details are sent) | Same as grpc-go |
| Decoding failure | `Internal` (`grpc: failed to unmarshal the received message: …`) | Same as grpc-go (connect-go uses `InvalidArgument`) |
| `grpc.SetSendCompressor` / `ClientSupportedCompressors` | Does not work on the same port | Needs grpc-go's internal types |
| `grpc.StatsHandler`, keepalive enforcement, channelz | Cannot be used on the same port (usable on the dedicated port) | A feature of grpc-go's transport |
| `peer.Addr` | The TCP peer (does not reflect proxy headers) | Same as grpc-go's `ServeHTTP` |
| Duplicate service name | Build error | grpc-go uses `log.Fatalf` |
| Missing proto3 field | REST's "required" (`missing`) applies only to fields with presence (§9.5.3) | Differs from REST |
| Null in `Opt[T]` | Cannot be represented (same as unset) | Differs from REST |
| Numbers in `any` | Received always as `float64` | Differs from REST |
| App's `MaxBodySize` and middleware (**including authentication, CORS, and TrustedHost**) | Does not apply to gRPC. **A service registered with `Of` on an App that has global authentication is exposed without authentication** (warning in §9.2.2. Also written in the godoc) | Differs from REST (§9.2.2) |
| Messages of 4 GiB or more | Sending returns `ResourceExhausted` regardless of `MaxSendMsgSize` (the frame length is 32 bits) | grpc-go also returns `ResourceExhausted` (`grpc: message too large (N bytes)`, `encode` in rpc_util.go) |
| `Dependencies(...)` on an App or router | Not inherited by gRPC | Differs from REST |

### 9.18 Risks (proposed additions to `docs/plan/risks.md`)

| Proposed ID | Risk | Impact | Mitigation |
|---|---|---|---|
| R-xx | grpc-go's `go` directive gets ahead of this project's minimum version (`go 1.26` from v1.85 on). The same thing happens when the otel of telemetry (the OTLP exporter) is updated and its go.mod requires a newer grpc-go | There is a period when security fixes cannot be taken in. The `go` directive in go.mod is raised unexpectedly by an otel update | Keep grpc at patch versions of 1.84. When updating otel, check the `go` directive and the grpc version after `go mod tidy` (adding a check to `make verify` is safest). Update this when this project moves to `go 1.26`. Users can choose a newer grpc-go in their own go.mod (MVS) |
| R-yy | Some grpc-go APIs used by grpcx are EXPERIMENTAL (`NewContextWithServerTransportStream`, `ServerTransportStream`, `ForceServerCodecV2`, `reflection.NewServerV1`, `mem`) | An update to grpc-go may break compilation | Pin the version. Update it in a dedicated task, together with the interop tests |
| R-zz | net/http's HTTP/2 is slower than grpc-go's native transport (about 1.3 to 2.4 times for unary) | The performance target for gRPC on the same port | Provide the dedicated port (`NativeServer`). Measure in P13-01 and record in `docs/benchmarks.md`. Update R-03 to "faster than `ServeHTTP` with our own transport, and on par with grpc-go on the dedicated port" |

### 9.19 Proposed decision log entries and items to confirm

#### 9.19.1 Proposed additions to the decision log (`docs/plan/decisions.md`)

| ID | Content | Rationale |
|---|---|---|
| D-008 (updated) | gRPC uses grpc-go v1.84.1 and protobuf-go v1.36.12. On the same port, it is served by our own transport on top of net/http (grpc-go's `ServeHTTP` is not used). The dedicated port is served by grpc-go's native transport (`NativeServer`). In standard mode, `*grpcx.Server` implements `grpc.ServiceRegistrar`. In code-first mode, proto3 descriptors are built dynamically from Go types and `pb:"N"`, and are read and written with our own protowire codec. For details, see `docs/design/grpc.md` §9 | The spike confirmed that our own transport is faster than `ServeHTTP`, can reuse DI with a real `*http.Request`, and that the native transport is faster still (§9.1.2). Decided (the provisional status is removed) |
| D-xxx | grpcx's DI uses the same core bridge as GraphQL (`core/export_ext.go`, D-094, graphql.md §8.5.2). For gRPC it adds (A) routing before the middleware (`ExtProtocol`. Inside `Instrumentation.Wrap`), (B) ExtInputs attached to the App, (C) `ExtSpec.Owned`, (D) two-stage cleanup (`EndFunction` / `End`), and (E) sessions outside the root. The only addition to the public API is `(*App).RequiresHTTP2` (after approval of RPC-1. Requires G-4 in graphql.md) | Each transport does not have its own mechanism. gRPC on the same port works with `uvicorn.Main(app)` alone |
| D-xxx | The mapping from HTTP status to gRPC code is the inverse of the google.rpc.Code mapping (table 9.8.2). Validation errors are `InvalidArgument` + `google.rpc.BadRequest` (`reason` is the UPPER_SNAKE form of the type). Other errors are `Unknown` + `err.Error()` (after approval of RPC-5) | gRPC's `http-grpc-status-mapping` is for proxies and does not fit application exceptions. This follows the conventions of grpc-go and connect-go |
| D-xxx | Add `google.golang.org/genproto/googleapis/rpc` to grpcx's dependencies (depguard, the table in CLAUDE.md §12) (after approval of RPC-3) | `errdetails`. This is a module that grpc-go already requires, so no new module is added |
| D-xxx | Evaluation for P11-10: implement gRPC-Web, and defer Connect | §9.16 |

#### 9.19.2 Items to confirm (need the user's confirmation)

The ID is `RPC-` to distinguish it from G-1 to G-5 in graphql.md §8.

| ID | Item | Recommendation | Affected sections |
|---|---|---|---|
| RPC-1 | DI sharing: use the same core bridge marked `//fastapi:internal` as GraphQL, and add (A) to (E) for gRPC. The only addition to the public API is `(*App).RequiresHTTP2() bool` (`HTTP2Requirer` in uvicorn). It depends on G-4 in graphql.md (allowing `//fastapi:internal` only in `core/export*.go`). If G-4 is rejected, decide the alternative (a public extension point) together with GraphQL | This approach | §9.2.3, P11-11 |
| RPC-2 | Shape of grpcx's public API: `grpcx.Of(app, opts...)` returns a `grpc.ServiceRegistrar`. In standard mode, `pb.RegisterXServer(grpcx.Of(app), impl)`. (The form `grpcx.Register(app, pb.RegisterXServer, impl)` in CLAUDE.md §9 cannot be type-inferred, so it is not adopted.) Code-first uses `NewService` / `Unary` / `ServerStream` (`iter.Seq2`) / `ClientStream` (receives with `iter.Seq2`) / `BidiStream` (`*Stream[Req, Res]`), and `(*Server).Mount`. The dedicated port is `(*Server).NativeServer` | This approach | §9.3, §9.10 |
| RPC-3 | Dependencies: pin grpc-go to v1.84.1 (v1.85 and later require `go 1.26`. Currently v1.83.1 is an indirect dependency through telemetry). Allow `genproto/googleapis/rpc`. Place grpcx in the same module as the root | This approach | §9.1.1 |
| RPC-4 | Rules for injected types in gRPC (replace the provisional rule in api.md §1.5, "HTTP-specific injected types are a Build error". As with G-1 for GraphQL, allow `HTTPConnection` and `SecurityScopes`, and forbid `*Request`, `*Response`, `*WebSocket`, and `*BackgroundTasks`). `Dependencies(...)` on an App or router is not inherited | This approach | §9.4, §9.13 |
| RPC-5 | Unhandled errors become `Unknown` + `err.Error()` (details are sent, as in grpc-go. REST's 500 hides the details) | Match grpc-go (what hides details is `ErrorHandler[error]`) | §9.8.1 |
| RPC-6 | Set the gRPC-Web default (`GRPCWeb(on bool)`) to true. gRPC on the same port is already handled before the middleware, so it is not turned off for browser POST requests (it can be turned off with `GRPCWeb(false)`). Implemented in P11-10 | Keep the default true (implemented) | §9.16, §9.2.1 |

---

## Appendix A. Initial design (verbatim from the original CLAUDE.md §9. Moved in PH-09)

> This appendix is kept as history. Where it differs from §9.0 to §9.19, the main text is correct (in particular, `grpcx.Register(app, …)` and `grpcx.Mount(app, svc)` were replaced in §9.3).

- **Standard mode**: Register a service generated by protoc with `grpcx.Register(app, pb.RegisterGreeterServer, impl)`.
  - Served on the **same port** as REST (HTTP/2. Routed by `Content-Type: application/grpc*`).
  - When performance is needed, delivery on a dedicated port can also be chosen.
  - uvicorn detects an app that includes gRPC and enables h2c automatically.
- **Code-first** (FastAPI style): Generates protobuf descriptors dynamically from Go structs.
  - Field numbers must be **explicit** with the `pb:"1"` tag (to keep compatibility, they are not auto-numbered).
  - Supports unary / server-stream (`iter.Seq2`) / client-stream / bidi.
  ```go
  svc := grpcx.NewService("items.v1.ItemService")
  grpcx.Unary(svc, "GetItem", getItem) // func(ctx, GetItemIn) (*Item, error)
  grpcx.Mount(app, svc)
  ```
- **Common foundation**
  - The `metadata:"x-token"` tag can be used (equivalent to header).
  - DI, constraint tags, and telemetry are shared with REST.
  - Errors are mapped to gRPC status: HTTPException → the standard HTTP↔gRPC code mapping. Validation errors → `InvalidArgument` + `google.rpc.BadRequest`.
  - Provides server reflection (grpcurl support), a health service, and `.proto` export.
- **Unified handler**: The same `func(ctx, In) (Out, error)` can be registered with REST (`fastapi.Get`), gRPC (`grpcx.Unary`), and GraphQL (`graphql.Query`). Tags coexist in one struct (for example, `` `path:"item_id" pb:"1" arg:"id"` ``).

## Appendix B. Key points of the spike (P11-01)

The code is in the session's scratchpad and is not in the repository. Only the key points needed to reproduce it are kept.

- **Skeleton of our own transport**: A type that implements `grpc.ServiceRegistrar` puts `MethodDesc` / `StreamDesc` into a map keyed by `"/"+ServiceName+"/"+MethodName` in `RegisterService`. `ServeHTTP` reads the 5-byte frame header. For unary, it calls `md.Handler(srv, ctx, dec, nil)` (`dec` is `proto.Unmarshal`). For streams, it calls `sd.Handler(srv, stream)`. The response is written after declaring `Content-Type: application/grpc` and `Trailer: Grpc-Status, Grpc-Message`, and finally `Grpc-Status` is set. The ctx gets `metadata.NewIncomingContext` and `grpc.NewContextWithServerTransportStream`. `grpc.ServerStream` has `SetTrailer(metadata.MD)` (no return value), while `grpc.ServerTransportStream` has `SetTrailer(metadata.MD) error`, so the two types are split.
- **Benchmarks** (`BenchmarkUnary`, `b.RunParallel`, 1 and 8 connections, grpc-go's `interop/grpc_testing.TestService.UnaryCall`, 32-byte response): the numbers in §9.1.2. `BenchmarkBidiPingPong` (round trips on one stream) took 75 µs with native, 70 µs with `ServeHTTP`, and 65 µs with our own transport.
- **Descriptors**: When adding `Proto3Optional: true` and the synthetic oneof `_tax` to a `FileDescriptorProto`, declare the real oneof `pet` first. `protodesc.NewFile(fd, protoregistry.GlobalFiles)` can resolve `google/protobuf/timestamp.proto` if `timestamppb` is imported.
- **Native and dynamic services**: The `codec` in `grpc.NewServer(grpc.ForceServerCodecV2(codec))` handles `*raw` (for receiving. Keeps `data.Materialize()`) and `*out` (for sending. Encoded bytes) itself, and delegates everything else to `encoding.GetCodecV2("proto")`. It can be registered with `ServiceDesc{HandlerType: (*any)(nil), Metadata: "<file>"}`.
- **Type inference**: Passing `testpb.RegisterTestServiceServer` and `&greeter{}` to `func Register[S any](app *App, register func(grpc.ServiceRegistrar, S), impl S)` does not compile (`does not match inferred type`). `testpb.RegisterTestServiceServer(Of(app), &greeter{})` compiles.
