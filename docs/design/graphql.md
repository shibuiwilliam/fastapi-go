# GraphQL design (`graphql/`)

This document rewrites the initial design, which was moved from original `CLAUDE.md` §8 in PH-09 (2026-12-23), into a design detailed enough to implement in P10-01 (2026-12-24). The body of the initial design is kept verbatim in appendix B. `CLAUDE.md` §8 keeps only the key points.

- **Status**: design decided (P10-01). However, G-1 to G-5 in §8.11.1 await the user's confirmation, and this document is written with the recommended option for each item. The decision log has the update to D-007 and the new proposal in §8.11.2.
- **When to read**: the P10 (GraphQL) tasks. For the sections each owner role reads, see the table in §8.10.1. For designs involving the unified handler (the same function is registered for REST, GraphQL, and gRPC), also read [`api.md`](api.md) §1.5. The DI bridge (§8.5) assumes [`api.md`](api.md) §5.2.1 to §5.2.6 and [`layout.md`](layout.md) §2.4 and §3.5.
- Section numbers keep the §8 of the original `CLAUDE.md`, and details are placed under §8.N. A "§N" in the body (where N is not 8) is a section number of `api.md` (including places where "api.md" is omitted).
- Authority: the semantics of GraphQL follow the GraphQL specification (September 2025 edition) and the behavior of the reference implementation graphql-js v16. HTTP follows GraphQL over HTTP (the handling of editions is in §8.6.2). WebSocket follows `PROTOCOL.md` of graphql-ws (graphql-transport-ws). SSE follows `PROTOCOL.md` of graphql-sse (distinct connections mode). The FastAPI compatibility target is only the official documentation's `how-to/graphql.md` (the Strawberry example, `docs_src/graphql_/tutorial001.py` and its tests) (§8.9).

---

## 8. GraphQL design (`graphql/`)

### 8.0 Conclusions (summary)

| Item | Decision |
|---|---|
| Approach | Code-first (in the Strawberry style). The schema is built from Go types, and it uses the same model structs, input structs, DI, and constraint tags as REST |
| Resolver | Same as REST: `func(ctx context.Context, in In) (Out, error)`. Registration is by package function (`graphql.Query(s, "item", getItem)`). Field resolvers are registered **explicitly** with `graphql.Field[Src]` (closures) and with `graphql.Method` / `MethodArgs` (method expressions) (G-2) |
| Names | Used as is if there is a `graphql` tag (arguments use the `arg` tag). Otherwise, the REST name (the json tag, the name in the source tag, or snake_case) is converted to camelCase (`item_id` → `itemId`; G-3) |
| Nullability | Pointers, `Opt[T]`, interfaces, and maps are nullable. Everything else is Non-Null. `[]T` is `[T!]!` (nil is output as `[]`; G-3) |
| Engine | Parsing, schema validation, and query validation use `github.com/vektah/gqlparser/v2`. Variable and argument type conversion, the executor, introspection, and SDL output are implemented in-house (ADR-1 in §8.8) |
| Execution | Queries run in parallel with an upper limit (default 64 concurrent executions; count the goroutines that are running resolver code). Root mutation fields run in series. A DataLoader issues a batch "at the moment all tasks are waiting", and the time window (default 1 ms) is only a safety net |
| Errors | `errors` are sorted in order of their positions in the result, so the result is deterministic. A constraint violation gives `extensions.code = "BAD_USER_INPUT"` and an `extensions.detail` in the same form as the REST 422. Unknown errors are masked when reported |
| DI | Core has a `//fastapi:internal` bridge (`core/export_ext.go`, `ExtInputs` / `ExtSession`). Build, lifespan, override, cache, and cleanup are shared with REST (G-4). The only injectable types in input structs are `HTTPConnection` and `SecurityScopes` (G-1) |
| HTTP | `graphql.Mount(r, "/graphql", s)` registers GET and POST API routes (listed in OpenAPI, in the same form as Strawberry's `GraphQLRouter`) and a WebSocket route. Status codes follow the rules of the 2024 edition of GraphQL over HTTP (G-5) |
| Subscriptions | graphql-transport-ws (`WebSocket` from P9) and the distinct connections mode of graphql-sse (the SSE component from P5-06) |
| Default limits | Unlimited, as in Strawberry and graphql-js. `graphql.SafeLimits()` sets the depth, complexity, token count, and so on all at once (same idea as `fastapi.SafeLimits()`; D-073) |

### 8.1 Scope, non-goals, and references

**Scope**: schema construction and SDL, Query / Mutation / Subscription, field resolvers, object / input / enum / scalar / interface / union, DI and validation shared with REST, DataLoader, introspection, GraphiQL, GraphQL over HTTP (GET / POST / multipart upload / optional batching and APQ), graphql-transport-ws, graphql-sse, depth and complexity limits, SDL export, and telemetry hooks.

**Non-goals (not built in this phase. Later tasks if needed)**:

- Schema-first (generating from SDL), and code generation.
- Incremental delivery with `@defer` / `@stream`. `@defer` is in the gqlparser prelude, so validation passes, but **the directive is ignored and the operation runs normally** (§8.9).
- Generating `@oneOf` input objects, user-defined directives, Apollo Federation, and persisted documents (only trusted documents are allowed).
- The legacy protocol `subscriptions-transport-ws` (subprotocol `graphql-ws`), and the single connection mode of graphql-sse.
- Input unions (GraphQL does not have them).
- A standalone `http.Handler` that is not mounted (because DI needs the App; followup in §8.10.3).

**References**:

| Target | Location |
|---|---|
| GraphQL specification | https://spec.graphql.org/September2025/ (chapter 6 Execution, chapter 7 Response. Terms: "execution error", "request error", "response position") |
| graphql-js v16 | `src/execution/execute.js`, `values.js`, `src/type/scalars.js`, `src/validation/rules/custom/NoSchemaIntrospectionCustomRule.js` (the message wording) |
| GraphQL over HTTP | https://http-spec.graphql.org/draft/ (the current working draft), and its 2024 edition (the edition checked by the graphql-http audit) |
| graphql-transport-ws | https://github.com/enisdenjo/graphql-ws/blob/master/PROTOCOL.md |
| graphql-sse | https://github.com/enisdenjo/graphql-sse/blob/master/PROTOCOL.md |
| multipart upload | https://github.com/jaydenseric/graphql-multipart-request-spec |
| gqlparser | `github.com/vektah/gqlparser/v2` (the latest release at least 14 days old as of 2026-12-24 is v2.5.64, published 2026-10-22) |
| FastAPI | `.ref/fastapi/docs/en/docs/how-to/graphql.md`, `docs_src/graphql_/tutorial001.py`, `tests/test_tutorial/test_graphql/test_tutorial001.py` |

### 8.2 Public API

The only public package is `graphql` (`graphql/internal/...` is implementation). Types in signatures are written as `fastapi.X` (they are the same types as `core.X`, but use the names that users read; layout.md §2.2). gqlparser types are not exposed in the public API (§8.8).

#### 8.2.1 Overview

```go
type Item struct {
	_     struct{} `description:"An item in the catalog"`
	ID    graphql.ID `json:"id"`
	Name  string     `json:"name" max_length:"50"`
	Price float64    `json:"price" gt:"0"`
	Tax   *float64   `json:"tax"`
	owner int        // unexported fields are not output
}

type GetItemIn struct {
	ItemID int         `path:"item_id" ge:"1"` // REST path; GraphQL argument itemId: Int!
	User   CurrentUser `depends:""`            // same provider as REST
}

func getItem(ctx context.Context, in GetItemIn) (*Item, error) { /* ... */ }

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, getCurrentUser)
	fastapi.Get(app, "/items/{item_id}", getItem) // REST

	s := graphql.NewSchema()
	graphql.Query(s, "item", getItem) // item(itemId: Int!): Item
	graphql.Mutation(s, "createItem", createItem)
	graphql.Subscription(s, "itemAdded", func(ctx context.Context, in struct {
		Category string `arg:"category"`
	}) (iter.Seq2[*Item, error], error) { /* ... */ })
	graphql.Field[Item](s, "reviews", func(ctx context.Context, it *Item, in struct {
		First   int                                    `arg:"first" default:"10" le:"100"`
		Reviews *graphql.Loader[graphql.ID, []*Review] `depends:""`
	}) ([]*Review, error) {
		return in.Reviews.Load(ctx, it.ID)
	}, graphql.ListSizeArg("first"))
	graphql.Method(s, "owner", (*Item).Owner) // func (i *Item) Owner(ctx context.Context) (*User, error)

	graphql.Mount(app, "/graphql", s) // GET and POST (listed in OpenAPI), WebSocket, SSE, GraphiQL
	return app
}
```

Test by sending `POST /graphql` (`{"query": "{ item(itemId: 1) { name } }"}`) with `fastapitest`. There is no standalone schema execution function (`Schema.Execute`), because DI needs the App.

#### 8.2.2 Schema

```go
type Schema struct{ /* unexported */ }
func NewSchema(opts ...SchemaOption) *Schema
func (s *Schema) Build() error          // builds types, SDL, and loads gqlparser. Does not look at DI. Idempotent
func (s *Schema) SDL() (string, error)  // calls Build, then returns the SDL
type SchemaOption interface{ /* sealed */ }
func AutoCamelCase(enabled bool) SchemaOption // default true (Strawberry's auto_camel_case)
// Description(string) is also a SchemaOption (the schema's description)
```

- Registration functions accept a schema **only before it is frozen**. The first `Build` (`Schema.Build`, `SDL`, or the `Build` of a mounted App) freezes it. Later registrations panic (`graphql: schema is already built`. This is a programming error that can be found locally at registration time. CLAUDE.md §3.7).
- `Mount` does not call Build. The `Build()` of the mounted App calls `Schema.Build` through the core bridge (`Prepare` in §8.5.2), and collects its errors into the App's `*BuildError` (fail fast). So `graphql.Query` may be written after `Mount`.
- One `Schema` may be mounted on multiple Apps and paths (Build runs once, via `sync.Once`).

#### 8.2.3 Root fields

```go
func Query[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption)
func Mutation[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption)
func Subscription[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...FieldOption)
```

- `name` is used as the GraphQL field name as it is (not converted to camelCase). An invalid name, or a name starting with `__`, panics. A duplicate on the same root type is a Build error.
- `In` is a struct (value type). If there is no input, use `struct{}`. Rules are in §8.2.6.
- The mapping of `Out` is in §8.3. If `Out` is a `Responder`, `iter.Seq`, chan, or func, it is a Build error.
- The `Subscription` function **must declare** its return type as `iter.Seq2[Out, error]` (writing `func(func(*Item, error) bool)` makes type inference fail; confirmed in a spike). The `error` returned by the function itself is a failure to start the subscription (§8.4.9). An `error` yielded by the iterator is a failure of the stream.
- A schema with no Query is a Build error (GraphQL requires a Query type).

#### 8.2.4 Field resolvers

```go
func Field[Src, In, Out any](s *Schema, name string, fn func(ctx context.Context, src *Src, in In) (Out, error), opts ...FieldOption)
func Method[Src, Out any](s *Schema, name string, m func(src *Src, ctx context.Context) (Out, error), opts ...FieldOption)
func MethodArgs[Src, In, Out any](s *Schema, name string, m func(src *Src, ctx context.Context, in In) (Out, error), opts ...FieldOption)
```

- `Field[Item](s, "owner", fn)` adds `owner` to the object of type `Item` (`In` and `Out` are inferred. `Src` can also be inferred, but writing it out is easier to read).
- `Method(s, "owner", (*Item).Owner)` passes a method expression. A method with a value receiver can also be passed as `(*Item).Owner`.
- **Methods are not detected automatically** (G-2). If methods of the form `(ctx) (X, error)` were exposed automatically, a method with side effects such as `Delete(ctx) (int, error)` could become a query field.
- A pointer is always passed as `src`. If the parent value cannot have its address taken (it was returned as a value), the executor makes a copy (1 alloc).
- A resolver with the same GraphQL name as a struct field is a Build error (it is unclear which one to use. Add `graphql:"-"` to the field).
- A resolver of an embedded struct without a tag (expanded the same way as `api.md` §4.1) is also inherited by the embedding type (the pointer to the embedded value is passed as `src`).

#### 8.2.5 Type registration

```go
func Object[T any](s *Schema, opts ...TypeOption)   // changes the name and description, registers types that are not reachable
func Input[T any](s *Schema, opts ...TypeOption)    // name on the input side (default is <Name>Input)
func Enum[T any](s *Schema, opts ...TypeOption)     // name and description of a type that implements schema.Enum
func Scalar[T any](s *Schema, name string, opts ...TypeOption) // names a TextMarshaler/TextUnmarshaler type as a scalar
func Union[U any](s *Schema, opts ...AbstractOption)            // turns the Go interface U into a GraphQL union
func Interface[I, F any](s *Schema, opts ...AbstractOption)     // turns the Go interface I into a GraphQL interface. F is a struct that has the fields
func Member[T any]() AbstractOption                            // a member (object type) of a union or interface

type TypeOption interface{ /* sealed */ }
type AbstractOption interface{ /* sealed. Accepts TypeOption values and Member */ }
type NameOption interface{ TypeOption; AbstractOption }   // sealed (returned by TypeName)
func TypeName(name string) NameOption
```

- Only types that are **reachable** enter the schema (found by following `In` and `Out` from the root fields). Write `Object` / `Input` / `Enum` / `Scalar` when you want to change a name or description. Members of a union or interface must always be registered with `Member`. (Go interfaces are satisfied implicitly, so implementations are not searched. This keeps the result deterministic.)
- `Union[SearchResult](s, graphql.Member[User](), graphql.Member[Post]())`: a field that returns the Go interface `SearchResult` becomes the union `SearchResult`. The member is chosen by the dynamic type of the value at run time (whether `User` or `*User`).
- `Interface[Node, NodeFields](s, graphql.Member[User](), ...)`: the fields of the interface `Node` are the fields of the struct `NodeFields` and the resolvers added with `Field[NodeFields]`. Members must have all of those fields (embedding `NodeFields` satisfies this naturally). If they do not, the schema validation of gqlparser makes it a Build error.
- `T` in `Member[T]` must be a named struct (object). Otherwise it is a Build error.
- Registering one Go interface as both a union and an interface is a Build error.

#### 8.2.6 Input structs of resolvers

They use the same tags as the REST input structs (`api.md` §4). Their meaning in GraphQL is as follows.

| Field | `In` of root fields and field resolvers | `In` of providers (DI) |
|---|---|---|
| `arg:"name"` (no source tag) | A GraphQL argument (the name is the tag's name). Constraint tags (such as `ge` and `max_length`) may be added. REST does not read this tag, so **if it appears in the input of a REST route, provider, or struct dependency, it is a Build error** (P10-12. This prevents a value from being passed silently as zero). An argument shared with REST also has its source tag written (`query:"first" arg:"first"`) | Build error (arguments are placed only in resolver inputs) |
| `path` / `query` / `body` / `form` / `file` (with a name) | GraphQL arguments. The name is the `arg` tag if there is one; otherwise, the name in the source tag, in camelCase (`path:"item_id"` → `itemId`; the unified handler in §1.5) | Only `path` is allowed (a path parameter of a GraphQL root, when mounted on `/tenants/{tid}/graphql`). Anything else is a Build error |
| `arg:"-"` | Not an argument (a parameter only for REST; zero value in GraphQL) | - |
| param model (an unnamed struct such as `query:""`) | Build error (write the arguments individually; followup) | Build error |
| `header` / `cookie` | Read from the GraphQL HTTP request (or from the handshake for WebSocket) by the same rules as REST. A violation is an error in the same form as a 422 (§8.5.5) | Same as left |
| `depends` / `security` | Same DI as REST (§8.5) | Same as left |
| `fastapi.HTTPConnection` | Injected (`*Request` for HTTP, `*WebSocket` for WebSocket). G-1 | Same as left |
| `fastapi.SecurityScopes` | Injected | Same as left |
| `*fastapi.Request`, `*fastapi.WebSocket`, `*fastapi.Response`, `*fastapi.BackgroundTasks` | Build error (depends on the transport. G-1) | Same as left (an error wherever it is in the graph) |
| Field without a tag | Does nothing (same as REST) | Same as left |

- **`arg` and REST input parsing (P10-12)**: `internal/reflectx` does not report the error "constraint tags without a source tag are invalid" for a field without a source tag that has `arg` (other than `-`). Instead, it records the field in `Plan.ArgFields` (and `params.Dependant.ArgFields`). This field does not appear in REST binding or in OpenAPI input (it is not in `Plan.Fields`). `params.DependantOf` accepts it, so the bridge (§8.5.2) can pass the resolver's `In` through as it is (the caller binds the arguments with `RootArgs` / `SkipArgs`). Everywhere else, `(*Dependant).ArgFieldsError()` makes it a Build error: the REST API route and WebSocket route (`core/route_params.go`), provider `In`, and struct dependencies (`internal/depgraph/provider.go`). The message is `<type>.<field> (arg:"name"): the arg tag is only valid in GraphQL and gRPC inputs, ...`. Fields that also have a source tag (`query:"x" arg:"y"`), `arg:"-"`, and fields of injected types are not covered (they are normal REST fields). `cmd/fastapi-go-vet`, which detects tag typos, treats `arg` as a key of other known libraries, so this change does not alter its behavior.
- Type mapping, required status, and default values of arguments are in §8.3.3. Constraint tags (`ge`, `max_length`, `pattern`, `enum`, `items_*`) are checked by the same validator as REST, and a violation is `BAD_USER_INPUT` (§8.5.5). Duplicate argument names are a Build error.
- `body:"item"` becomes the argument `item: ItemInput!`, and `file:"doc"` becomes `doc: Upload` (nullable, because a Go `*UploadFile` cannot express non-null. Being required is enforced at run time, and both a missing value and an explicit `null` are `BAD_USER_INPUT`; §8.3.3 and §8.6.4a). `embed` has no meaning (it is ignored).
- `context.Context` is received as the first argument. Field information comes from `graphql.InfoFromContext(ctx)` (§8.2.10).

#### 8.2.7 Field options

```go
type FieldOption interface{ /* sealed */ }
type DocOption interface{ FieldOption; TypeOption; AbstractOption; SchemaOption }   // returned by Description
func Description(s string) DocOption
func Deprecated(reason string) FieldOption        // @deprecated(reason:). "" gives the default "No longer supported"
func Cost(n int) FieldOption                      // the field's own weight in complexity (default 1; §8.4.11)
func ListSizeArg(arg string) FieldOption          // argument that multiplies the complexity of children (such as first / limit)
func Dependencies(deps ...fastapi.Dependency) FieldOption // dependencies that are resolved each time this resolver is called, for side effects only (FastAPI's dependencies= of a path operation)
```

For struct fields, write the same things with tags: `description:"..."`, `deprecated:""` (the reason goes in `graphql:",deprecated=Use foo"`), `graphql:"name"`, and `graphql:"-"`.

#### 8.2.8 Errors

```go
type Error struct {
	Message    string
	Extensions map[string]any // in JSON, "code" comes first and the rest are in ascending key order
	Err        error          // the cause (not output in JSON; returned by Unwrap)
}
func (e *Error) Error() string
func (e *Error) Unwrap() error

type ErrorPresenter func(ctx context.Context, err error) *Error
```

How an `error` returned by a resolver is handled is in §8.4.8. A `*graphql.Error` (found with `errors.As`) is output as it is.

#### 8.2.9 DataLoader

```go
type Loader[K comparable, V any] struct{ /* unexported */ }
func NewLoader[K comparable, V any](fetch func(ctx context.Context, keys []K) ([]V, []error), opts ...LoaderOption) *Loader[K, V]
func (l *Loader[K, V]) Load(ctx context.Context, key K) (V, error)
func (l *Loader[K, V]) LoadMany(ctx context.Context, keys []K) ([]V, []error)
func (l *Loader[K, V]) Prime(key K, v V)
func (l *Loader[K, V]) Clear(key K)

type LoaderOption interface{ /* sealed */ }
func LoaderMaxBatch(n int) LoaderOption       // default 0 = unlimited
func LoaderWait(d time.Duration) LoaderOption // safety time window. Default 1ms
func LoaderCache(enabled bool) LoaderOption   // default true (results are remembered within the same Loader)
```

- The return values of `fetch` are a `[]V` of the same length as `keys`, and a `[]error` that is either `nil`, length 1 (the same error for all keys), or `len(keys)`. If the lengths do not match, every key gets an error (`graphql: loader fetch returned 3 values for 5 keys`).
- A Loader is created **one per operation through DI** (a provider registered with `fastapi.Provide` returns `NewLoader`. With the default cache, the same instance is used within the operation). When two Loaders of the same `K` and `V` are used, the DI keys collide, so either group them in a struct or make the key a named type (`type Email string`). If a Loader for the whole App is created with `ProvideValue` or in the lifespan, the cache remains across operations (not recommended; write it in the godoc).
- The mechanism for issuing batches is in §8.4.10.

#### 8.2.10 What can be read from the context

```go
type ResolveInfo struct {
	FieldName     string // name in the schema
	Alias         string // key in the response (FieldName if there is no alias)
	ParentType    string // "Query", "Item", and so on
	ReturnType    string // "[Review!]!", and so on
	Path          []any  // path in the response (string and int)
	OperationName string
	OperationType string // "query" / "mutation" / "subscription"
}
func (i *ResolveInfo) SelectedFields() []string // names of the fields selected directly below (fragments and @skip/@include already expanded; no duplicates; in selection order)
func InfoFromContext(ctx context.Context) *ResolveInfo        // nil outside a resolver
func InitPayloadFromContext(ctx context.Context) map[string]any // payload of connection_init in graphql-transport-ws. nil otherwise
```

The ctx that a provider receives is the operation's ctx, and `InfoFromContext` returns nil there (so that a cached value does not depend on the field of the caller; §8.5.4). `InitPayloadFromContext` can also be read from a provider (so you can write a provider that authenticates WebSocket connections with the payload).

#### 8.2.11 Mount and transport options

```go
func Mount(r fastapi.Registrar, path string, s *Schema, opts ...MountOption) // registers GET, POST, and WebSocket routes on r
func NewRouter(s *Schema, opts ...MountOption) *fastapi.APIRouter            // an APIRouter with Mount(router, "", s, ...) applied (used the same way as Strawberry's GraphQLRouter)

type MountOption interface{ /* sealed */ }
// transport
func GraphiQL(enabled bool) MountOption                 // default true
func GraphiQLAssets(jsURL, cssURL string) MountOption   // replace the CDN
func AllowGET(enabled bool) MountOption                 // queries over GET. Default true
func WebSocketTransport(enabled bool) MountOption       // graphql-transport-ws. Default true
func SSETransport(enabled bool) MountOption             // graphql-sse. Default true
func ConnectionInitTimeout(d time.Duration) MountOption // default 3s (the default of graphql-ws)
func OnConnect(fn func(ctx context.Context, conn fastapi.HTTPConnection, payload map[string]any) (ack map[string]any, err error)) MountOption
func MaxOperationsPerConnection(n int) MountOption      // default 0 = unlimited (SafeLimits sets 32)
func WebSocketAllowedOrigins(origins ...string) MountOption // allowed Origins (default is only the same Origin; the P10-09 review response in §8.6.5)
func WebSocketCheckOrigin(fn func(origin string, r *http.Request) bool) MountOption // replaces the Origin check
func WebSocketMaxMessageSize(n int64) MountOption       // limit on received messages. Default is the server limit (SafeLimits sets 1 MiB)
func WebSocketWriteTimeout(d time.Duration) MountOption // deadline for writing one message. Default 30s; 0 or less disables it
func UploadCSRFPrevention(enabled bool) MountOption     // default true (§8.6.3)
func Batching(max int) MountOption                      // default 0 = disabled
func APQ(cache APQCache) MountOption                    // default nil = disabled
func SDLEndpoint(enabled bool) MountOption              // GET <path>/schema.graphql. Default false
func RouteOptions(opts ...fastapi.RouteOption) MountOption // passed to the GET, POST, and SDL routes (Tags, Dependencies, MaxBodySize, and others). Has no effect on the WebSocket route (§8.6.1)
// execution
func Introspection(enabled bool) MountOption  // default true
func MaxDepth(n int) MountOption              // default 0 = unlimited
func MaxComplexity(n int) MountOption         // default 0 = unlimited
func DefaultListSize(n int) MountOption       // multiplier for lists whose size is unknown (no ListSizeArg, and omitted with no default value). Default 1
func MaxTokens(n int) MountOption             // default 0 = unlimited
func SafeLimits() MountOption                 // sets the values of §8.4.11 all at once (an individual setting that comes later wins)
func MaxParallelism(n int) MountOption        // default 64. 1 runs serially (§8.4.5)
func DocumentCacheSize(n int) MountOption     // default 1000
func MaskErrors(enabled bool) MountOption     // default is true unless the App is in debug mode
func WithErrorPresenter(p ErrorPresenter) MountOption
func WithTracer(t Tracer) MountOption         // P10-10 (§8.6.10)

type APQCache interface {
	Get(ctx context.Context, sha256Hex string) (query string, ok bool)
	Set(ctx context.Context, sha256Hex, query string)
}
func NewAPQMemoryCache(maxEntries int) APQCache
```

- Unlike `App.Mount`, `Mount` **registers API routes** (they appear in OpenAPI and use the router's DI, middleware, and exception handlers). The name stays `Mount`, to match the initial design and the public documentation plan (GQ-09). The godoc states the difference from `App.Mount`.
- Execution options are placed on Mount so that the same schema can be served with different limits, for example publicly and internally.

#### 8.2.12 List of public symbols

`Schema`, `NewSchema`, `SchemaOption`, `AutoCamelCase`, `Description`, `Query`, `Mutation`, `Subscription`, `Field`, `Method`, `MethodArgs`, `FieldOption`, `Deprecated`, `Cost`, `ListSizeArg`, `Dependencies`, `Object`, `Input`, `Enum`, `Scalar`, `Union`, `Interface`, `Member`, `TypeOption`, `AbstractOption`, `TypeName`, `ID`, `Error`, `ErrorPresenter`, `Loader`, `NewLoader`, `LoaderOption`, `LoaderMaxBatch`, `LoaderWait`, `LoaderCache`, `ResolveInfo`, `InfoFromContext`, `InitPayloadFromContext`, `Mount`, `NewRouter`, `MountOption` and each option in §8.2.11, `APQCache`, `NewAPQMemoryCache`, `Tracer` (P10-10). Every symbol gets a godoc (naming the corresponding Strawberry, graphql-js, or Apollo name). `ID` is `type ID string`.

### 8.3 Go types to GraphQL types

#### 8.3.1 Names

| Target | Rule |
|---|---|
| Type names of object, interface, union, and enum | `TypeName`, otherwise the Go type name (without the package). Same-named types from different packages are a Build error (the message suggests renaming with `TypeName`. `.` cannot be used in a GraphQL name) |
| Input object | `TypeName` of `Input[T]`, otherwise `<type name>Input`. A collision with a user's type name is a Build error |
| generics | Strawberry's rule: put the names of the type arguments first, and the original type name last (`Page[Item]` → `ItemPage`, `Page[[]Item]` → `ItemListPage`, `Page[*Item]` → `ItemOptionalPage`). If a type argument is a scalar, use its GraphQL name (`Edge[int]` → `IntEdge`). If the name is long, use `Object[T](s, TypeName(...))` |
| Fields of object and input object | `graphql:"name"`. If `AutoCamelCase` is on, `toCamel(base name)`; if off, the base name. The base name is the same as REST (the `json` tag name, or snake_case if there is none; the member name of `schema`) |
| Arguments | `arg:"name"` → `toCamel(name of the source tag, or snake_case if there is none)` |
| Root fields and resolvers | The `name` given at registration, as is |
| Automatic union names (when `UnionN` is used for output) | The GraphQL names of the members are joined (`Union2[User, Post]` → `UserPost`, as in Strawberry). Rename at the point of use with `graphql:",union=SearchResult"` |

- `toCamel` works like Strawberry's `to_camel_case`: split on `_`, keep the first word as it is, and from the second word on, capitalize the first letter, lowercase the rest, and join them (`item_id` → `itemId`, `my_URL` → `myUrl`, `fullName` → `fullName`). Leading, trailing, and consecutive `_` are handled as in Strawberry (an empty word stays as `_`).
- `json:"-"`, `graphql:"-"`, and unexported fields are not output (a field hidden in REST is also hidden in GraphQL).
- Name checks (`/^[_A-Za-z][_0-9A-Za-z]*$/`, not starting with `__`) and duplicates are Build errors.

#### 8.3.2 Output mapping table

Types are determined by the `Kind` of `schema.Type` (`schema/types.go`). Enumerating the fields of an object uses `internal/reflectx.ModelOf`. `schema.Compile` rejects non-empty interfaces, so it cannot be used for an object that contains an interface.

| Go type (`schema.Kind`) | GraphQL | How values are written |
|---|---|---|
| `bool` | `Boolean` | |
| `int` family, `uint` family | `Int` | A value outside the 32-bit signed range is a field error (`Int cannot represent non 32-bit signed integer value: 3000000000`). Use `graphql.ID` or `string` for large IDs |
| `float32` / `float64` | `Float` | NaN and Inf are errors (`Float cannot represent non numeric value: NaN`). The number format is the same as REST |
| `string` (including named types) | `String` | |
| `graphql.ID` | `ID` | String |
| `time.Time` (KindTime) | `DateTime` (`@specifiedBy(url: "https://scalars.graphql.org/andimarek/date-time")`) | The same format as REST (pydantic. A naive value has no offset) |
| `schema.Date` / `schema.TimeOfDay` / `time.Duration` | `Date` / `Time` / `Duration` | The same as REST |
| `schema.UUID` / `netip.Addr` / `netip.Prefix` | `UUID` / `IPAddress` / `IPNetwork` | The same as REST |
| `url.URL`, `schema.HTTPURL`, `schema.AnyURL` | `URL` | The same as REST |
| `schema.Email` | `String` | |
| KindText (`encoding.TextMarshaler` and `TextUnmarshaler`) | A scalar named after the Go type (rename with `Scalar[T]`) | `MarshalText` |
| KindEnum (`schema.Enum`) | enum (§8.3.7) | |
| `any`, `json.RawMessage`, `map[K]V` | `JSON` (nullable) | The same JSON as REST's jsonable |
| Unnamed `struct{}` | `Void` (nullable. The value is always null. Strawberry's `Void`) | |
| Named struct (pointers allowed) | object | |
| Unnamed struct | Build error (a type name is needed) | |
| `schema.UnionN` (all members are named structs) | union (automatic name; §8.3.1) | The members that are set |
| `schema.UnionN` (contains scalars) | Build error (use `JSON`) | |
| Go interface registered with `Union` / `Interface` | union / interface | The member is decided by the dynamic type |
| Unregistered Go interface, `error`, func, chan | Build error | |
| `[]byte` (KindBytes) | Build error (the representation is not unique. `Base64` in a followup) | |
| `[]T`, `[N]T`, `schema.Set[T]` | list | §8.3.5 |
| `*T`, `schema.Opt[T]` | nullable | §8.3.4 |
| `*fastapi.UploadFile` | Build error (input only) | |

- Scalars from `DateTime` onward appear in the SDL **only when they are used**. Values are written by the same `schema` encoder as REST, so the same value gives the same JSON in REST and GraphQL.
- The `JSON` scalar has `@specifiedBy(url: "https://ecma-international.org/wp-content/uploads/ECMA-404_2nd_edition_december_2017.pdf")` (as in Strawberry).

#### 8.3.3 Input (arguments and input objects)

| Go type | GraphQL | Required | Default value |
|---|---|---|---|
| `T` (value type; includes slices) | `T!` | Required | If there is a `default` tag, `T! = default value`, and optional |
| `*T` | `T` | Optional (nil if absent) | If `default` is given, `T = default value` |
| `*T` + `required` | `T` (GraphQL cannot express "required but nullable") | If omitted, `missing` (BAD_USER_INPUT) | - |
| `schema.Opt[T]` | `T` | Optional (distinguishes unset, null, and a value. Used for mutations that update partially) | If `default` is given, `T! = default value` (null is not allowed, as in REST) |
| Named struct | Input object `<Name>Input` | Same as above | |
| `*fastapi.UploadFile` / `[]*fastapi.UploadFile` | `Upload` / `[Upload!]!` | As in REST, a `*UploadFile` with a `file` tag is **required by default** (D-049. The SDL stays `Upload`; if omitted, `missing` BAD_USER_INPUT. Use `file:"doc,optional"` to make it optional). A slice is a value type, so `[Upload!]!` | - |
| Types that become `JSON` (`any`, map) | `JSON` | Same as above | |
| `schema.UnionN`, interface | Build error (GraphQL has no input unions. `@oneOf` is a followup) | | |

- Default values are interpreted by the same rules as REST (`api.md` §4.2), and are output as GraphQL literals in the SDL and in the `defaultValue` of introspection (strings are escaped the same way as graphql-js `printString`, enums are their names, lists are `[1, 2]`, and objects are `{a: 1, b: "x"}`).
- Fields of input objects follow the same rules. `extra:"forbid"` has no meaning (GraphQL validation rejects unknown fields).
- Constraint tags are not output in the SDL (use the `description` tag if you want them in the description).

#### 8.3.4 nullability

- Output: `*T`, `Opt[T]`, interface (including `any`), and map are nullable. Everything else is Non-Null. The same applies to root fields and the `Out` of resolvers (`*Item` is `Item`, and `Item` is `Item!`).
- Input: §8.3.3.
- If nil appears in a Non-Null position, it becomes an error at that position (`Cannot return null for non-nullable field Item.name.`), and it propagates to the parent (§8.4.7).

#### 8.3.5 list

- `[]T` is `[T!]!`, `*[]T` is `[T!]`, `[]*T` is `[T]!`, and `[][]T` is `[[T!]!]!`.
- In output, a nil slice is written as `[]` (a Go nil slice does not become null, so the type matches Strawberry's `list[T]`). To get null, use `*[]T`.
- The length of an input `[N]T` is checked by the same validator as REST (`too_short` / `too_long`).
- If a value that is not a list is passed where a list is expected in input, it becomes a list of one element, as the specification's input coercion says.

#### 8.3.6 interface and union (correspondence with `UnionN` in union.md)

| Way of writing | GraphQL | Use |
|---|---|---|
| Go interface + `graphql.Union[U](s, Member[A](), ...)` | union `U` | Recommended. The name is decided by the Go type, and members are easy to add |
| Go interface + `graphql.Interface[I, F](s, Member[A](), ...)` | interface `I` (fields are `F`) | A set of types that share common fields |
| `schema.UnionN[A, B]` (output) | union (automatic name `AB`) | Returns a REST model as it is in GraphQL too. The discriminator is not used in output (it is determined by which member is set) |
| `schema.UnionN` (input) | Build error | |

- If the dynamic type of the value at run time is not a member, it is an error at that position (`Abstract type "SearchResult" must resolve to an Object type at runtime for field "Query.search"; the Go type *main.Ad is not a member.`).
- The arguments and types of interface fields must match those of the members (validated by gqlparser).

#### 8.3.7 enum

- A type that implements `schema.Enum` (`EnumValues() []any`) becomes an enum. The names of the values are the values of `EnumValues()` **as they are** (they must be strings, valid as GraphQL names, and not `true`, `false`, or `null`). The REST JSON values and the GraphQL enum values are the same.
- If the values are not strings, or are invalid as names, the type must implement `GraphQLEnumNames() []string` (same order and length as `EnumValues()`). Without it, it is a Build error (the message gives guidance).
- Descriptions and deprecation of values are a followup.
- The `enum:"a,b"` tag (Literal) does not make an enum (it stays `String`, and the validator checks the values).

#### 8.3.8 Sources of descriptions, deprecation, and default values

| Target | description | deprecation |
|---|---|---|
| object and input object | The `description` tag on blank fields (`api.md` §4.3), and the `Description` option (the later one wins) | - |
| Field | `description` tag | `deprecated:""` (default reason), or `graphql:",deprecated=reason"` |
| Resolver and root field | `Description` option | `Deprecated("reason")` |
| Argument | `description` tag | `deprecated:""` (only for optional arguments. Adding it to a required argument is a Build error, a rule of the specification) |
| enum | `Enum[T](s, Description(...))` | - |

#### 8.3.9 SDL output rules (the golden basis for P10-02)

The format is the same as `printSchema` in graphql-js v16.

1. The root type names are fixed as `Query` / `Mutation` / `Subscription`, so `schema { ... }` is not output. Output `schema { query: Query ... }` with a `"""..."""` description only when the schema has a description.
2. Built-in scalars (`Int`, `Float`, `String`, `Boolean`, `ID`) and built-in directives are not output.
3. Type order: the order of first reach in a depth-first walk from `Query` → `Mutation` → `Subscription`. (For an object or interface, first its interfaces, then its fields in declaration order; for each field, its type, then the types of its arguments. For a union, the registration order of its members. For an input object, the declaration order of its fields.) Members that cannot be reached from anywhere (types registered only with `Member`) come last, in registration order.
4. Field order: the declaration order of the struct (embedded expansion is at the same position as in `encoding/json`), then the resolvers in registration order.
5. A description is `"""..."""`. If it has no line break and is 70 characters or fewer, it is one line (`"""Get an item"""`). If it has a line break or is 71 characters or more, it is multi-line with aligned indentation (graphql-js `printBlockString`; confirmed with graphql-core 3.2.7 in P10-02).
6. Deprecation is `@deprecated` (for the default reason) or `@deprecated(reason: "...")`.
7. Two-space indentation, one blank line between types, and one newline at the end.
8. Load the generated SDL with `gqlparser.LoadSchema`, and leave schema validation to gqlparser. Load errors become Build errors (the message adds the related Go types where possible).

#### 8.3.10 Build checks (all returned together by `Schema.Build`)

Types that cannot be mapped (the Build error rows in §8.3.2 and §8.3.3), invalid and duplicate names, a `Member` type that is not a struct, double registration of a union and an interface, no Query, a name collision between a resolver and a struct field, an invalid input struct (§8.2.6), an enum name that cannot be built, and failures of gqlparser schema validation. The DI checks (missing providers, cycles, scope violations, invalid sources of providers and injected types) are done by the App's Build in §8.5.3.

### 8.4 Execution model

#### 8.4.1 Stages of one request

```
The transport extracts the GraphQL request (query, operationName, variables, extensions) (§8.6)
  → APQ resolution (when enabled)
  → get the document: from the document cache (§8.4.2), or parse (gqlparser, MaxTokens) → validate (gqlparser rules + this project's rules)
  → select the operation (Must provide an operation. / Must provide operation name if query contains multiple operations. / Unknown operation named "X".)
  → transport check (a mutation over GET is 405; a subscription is only allowed on streaming transports)
  → convert variable types (§8.4.4. Failure is a request error)
  → depth and complexity (§8.4.11. After conversion, because they use the variable values)
  → execute (query: in parallel; mutation: root fields in series; subscription: §8.4.9)
  → end the DI session (§8.5.4)
  → write the response
```

Request errors up to this point (parse, validate, operation selection, variables, limits, APQ) produce a response without `data` (chapter 7 of the specification). For `extensions.code`, the Apollo convention is used: parse is `GRAPHQL_PARSE_FAILED`; validate, limits, and disabled introspection are `GRAPHQL_VALIDATION_FAILED`; operation selection is `OPERATION_RESOLUTION_FAILURE`; variables are `BAD_USER_INPUT`; APQ is `PERSISTED_QUERY_NOT_FOUND` / `PERSISTED_QUERY_NOT_SUPPORTED`.

#### 8.4.2 Document cache

- The key is the query string. The value is the document after parsing and validation, plus an execution plan per operation (the result of CollectFields on the root, and a mark for each selection set that says whether it "contains a resolver"). Validation failures are cached too (the same invalid document is not validated again and again).
- One cache per Mount (validation rules differ, for example depending on whether introspection is enabled). The limits are **both** `DocumentCacheSize` (default 1000 entries) **and** an estimate of the AST memory (default 64 MiB. Estimated from the node count. The AST of a 64 KiB query is much larger than the text itself). When a limit is exceeded, the oldest entries are dropped first (second-chance LRU: reads take only the read lock and set a "used" mark on the entry. The oldest entry with a mark is skipped once and moved to the front. Not all requests are serialized on one mutex). Queries longer than 64 KiB are not cached. Documents whose estimate exceeds the whole limit are not cached either.
- **Concurrent compilation of the same query is merged into one** (single flight. This also works for long queries that are not cached). The first caller compiles, and callers that arrive at the same time wait for its result and use it. If the compilation panics, the flight is ended, and the waiting callers compile the query themselves.
- Documents and plans are immutable and shared by all goroutines (the cached validation failure `errs` and the `MaxDepth` failure `depthEr` are returned to every request as they are, so nobody may modify them).
- **Analysis at compile time must be linear in the size of the document**. A chain of fragments that each reference the next twice (`F_i { a: t {...F_{i+1}} b: t {...F_{i+1}} }`, 30 levels, 2 KB) expands to 2^30 fields. So the depth, the complexity, and the "contains a resolver" mark are each computed once per fragment (the mark is per AST node of the selection set and per type) and reused. Do not look ahead recursively with CollectFields on a subtree for the "contains a resolver" mark (if an abstract type has a field that returns itself, the cost becomes k^depth).

#### 8.4.3 Validation rules

- Call `validator.ValidateWithRules` with a **`*rules.Rules` per Mount** that is made from gqlparser's `rules.NewDefaultRules()` plus this project's rules. Do not use gqlparser's global rule table (`validator.AddRule` and so on). It is mutable global state, and it breaks when changed concurrently.
- Rules to add:
  - **Range of Int literals**: gqlparser does not check that Int literals fit in 32 bits, so this rule checks it (`Int cannot represent non 32-bit signed integer value: 3000000000`).
  - **Disabling introspection** (`Introspection(false)`): rejects `__schema` and `__type` (same message as graphql-js's `NoSchemaIntrospectionCustomRule`: `GraphQL introspection has been disabled, but the requested query contained the field "__schema".`). `__typename` is allowed.
  - **Depth** (`MaxDepth`): see §8.4.11. Complexity needs the values of variables, so it is computed before execution, not as a rule.
- gqlparser's `MaxIntrospectionDepth` rule is part of the default rules and is always enabled.

#### 8.4.4 Argument and variable coercion, then validation

This is done in two steps.

1. **GraphQL type coercion** (CoerceVariableValues / CoerceArgumentValues in the spec. Written in-house. gqlparser's `validator.VariableValues` and `ast.Value.Value` are not used: their messages differ from graphql-js, and their value domain does not fit this project's JSON (`*jsonx.Object`, `int64` / `*big.Int`)).
   - Variables come from JSON (`jsonx.ParseOrdered`) and literals come from the AST. The same rules turn both into **canonical values**: `Int` → `int64` (32-bit range), `Float` → `float64` (integers are also accepted, must be finite), `String` → `string`, `Boolean` → `bool`, `ID` → `string` (integers become decimal strings), enum → the value from `EnumValues()`, input object → `*jsonx.Object` (keys are changed to the **REST member names**, the inverse mapping of §8.3.1), list → `[]any` (a single value becomes a one-element list), `JSON` → as is, `Upload` → `*fastapi.UploadFile` (only for multipart variables), and any other custom scalar → only checked to be a string, then passed as is.
   - A variable failure is a request error. The messages follow graphql-js (`Variable "$id" of required type "Int!" was not provided.`, `Variable "$id" of non-null type "Int!" must not be null.`, `Variable "$id" got invalid value "x"; Int cannot represent non-integer value: "x"`). For nested values the message is `... got invalid value 1 at "input.items[0]"; ...`. Values are shown as compact JSON, not with graphql-js's `inspect` (see §8.9). The scalar reason messages follow graphql-js's `scalars.js` (`String cannot represent a non string value: 1`, `Boolean cannot represent a non boolean value: 1`, `ID cannot represent value: true`, `Float cannot represent non numeric value: "x"`). For enums it is `Value "PURPLE" does not exist in "Color" enum.`. For input objects it is `Field "x" is not defined by type "ItemInput".`, `Field "name" of required type "String!" was not provided.`, and `Expected type "ItemInput" to be an object.`.
   - Errors in built-in scalar literals are already caught by validation (gqlparser and §8.4.3). So the only argument coercion failures at run time are a custom scalar given the wrong kind of value (for example a number for `DateTime`) and `Upload` literals. These become field errors at that position (BAD_USER_INPUT).
2. **Validation same as REST** (the `schema` decoder). For each argument, call `Decoder.Decode(dst, canonical value, loc)` on the type made by `schema.CompileField` (including the constraint tags). Constraint violations, `Validate()` hooks, custom scalar formats (for example a `DateTime` string that cannot be read as a date and time), and `missing` (`*T` + `required`) become the same `ErrorDetail` as in pydantic, and §8.5.5 turns them into BAD_USER_INPUT errors.
   - loc is `["args", <argument name>, ...]`. The keys (member names) of input objects in the loc returned by the decoder are mapped back to GraphQL names by following the type. List indexes are kept as they are.
   - Values that have passed GraphQL coercion already have the right type, so there are no cases where pydantic's lax conversion (such as `"1"` to 1) applies.
   - **Default values**: variable defaults (`query($n: Int = 5)`) are filled in at step 1. Defaults for arguments and input object fields (from the `default` tag, the SDL `= 10`) are not filled in at step 1. The key stays missing and the value is passed to step 2, and the decoder (and the params default handling) takes care of it. The result is the same value, and `Opt[T]`'s "has a default but is not set" (`api.md` §4.2) behaves the same as in REST.

#### 8.4.5 Parallel execution and scheduler (goroutine ownership and ctx)

- **Task**: the unit that calls a resolver once (root fields, `Field` / `Method`, including DI resolution). Fields that only read a struct field, and `__typename`, are **not tasks**. The caller completes them on the spot. A subtree of a selection set that contains no resolver (per the plan's mark) is also handled on the spot, even inside a list (no goroutine is created).
- **Creation**: if one selection set has k resolver fields, run k−1 of them in goroutines and run the last one on the caller's goroutine. For list items, if the selection set of the item type contains a resolver, create one task per item (create the tasks for **all** items **first**, then wait. If each item were waited for separately, the DataLoader could not batch).
- **Limit** (`MaxParallelism`, default 64): a semaphore per operation (a channel of capacity n, FIFO) that counts **only the intervals in which resolver code runs** (the resolver function and DI resolution). While waiting for children or for Loader results, a task returns its slot. The limit is "the number of resolver code runs at the same time", not the number of goroutines (the number of goroutines is limited by the complexity limit). `MaxParallelism(1)` runs "only one resolver code at a time". Only a resolver that waits for a Loader yields its turn to the next one (batching still works). **The order in which resolvers run does not guarantee the order of the response positions.** (The slots are FIFO, but the order in which task goroutines enter the wait queue is decided by the race at start. To keep positional order, tickets would be needed, and they do not fit well with the batch window.) Only `data` and `errors` are deterministic.
- **Ownership and exit**: the owner of a task goroutine is the execution of the selection set that created it. That execution returns only **after all the tasks it created have finished** (goroutines do not outlive the operation). The wait is done with `defer`: even if a field run on the caller's goroutine panics, the children it created are always joined before it returns.
- **Number of goroutines**: if the selection set of the list item type contains a resolver, one goroutine is created per item (items are not chunked, so that a Loader can see the keys of all items before it issues a batch). A list of 1 million items would mean 1 million goroutines, so the list size is limited by the complexity limit (`MaxComplexity` + `ListSizeArg`) or by the resolver itself (document this in the godoc). When the operation's execution function returns, all goroutines have finished, including those that issue Loader batches.
- **ctx**: a task's ctx is the operation's ctx (for HTTP, the request's ctx; for WebSocket, a ctx that is created per operation and cancelled on `complete` or on disconnect), with `ResolveInfo` added. A sibling's error does not cancel it. (GraphQL handles errors per position, and the other fields continue. Cancelling would make the results and errors depend on timing and so not be deterministic.) When the operation's ctx ends, waiting tasks (the semaphore, Loaders) stop waiting, and resolvers return after checking ctx.
- **panic**: a field that contains a resolver (the `async` kind) recovers panics **whichever goroutine it runs on** (task goroutine or caller's goroutine). It is turned into an error for that field position (§8.4.8, reported as `*srverr.PanicError`). The recovery covers not only the resolver function call but also DI `Solve` (providers), argument `Bind` (the `Validate()` hook), and bind callbacks called by `Solve`. The result is the same whether the field is first or last in the position order. The same applies to list items. Only a panic of `http.ErrAbortHandler` is passed back to the operation's goroutine and re-raised there (this aborts the response).
- **Concurrency safety note** (to be written in the godoc and the public docs): resolvers of the same operation, and their providers (including values shared through the cache), may run concurrently. As with the `ParallelDependencies` note in REST (`api.md` §5.2.6), users must synchronize any shared values or set `MaxParallelism(1)`.
- **Observed order**: the content and order of `data` and `errors` (§8.4.8) are the same whether run in parallel or serially. Only the start order of the side effects of resolvers and providers, and the order of cleanups (§8.5.4), can differ. **Even with `MaxParallelism(1)`, these two orders are not guaranteed.**

#### 8.4.6 Serial execution of mutations

- Run the fields of the root selection set one by one, in CollectFields order. Move to the next one only after the subtree of that field (which may run in parallel) is complete (the spec's "serially").
- If a Non-Null root field fails (null propagation makes `data` null), **the remaining fields are not run** (same as graphql-js's `executeFieldsSerially`). If the field is nullable, record null and the error, and continue.

#### 8.4.7 Value completion and null propagation

- Build the result as a tree (an object node is an array of fields in order, a list node is an array of items, and a leaf is a JSON fragment that has already been written). Write it out only after everything is complete.
- As in the spec's "Handling Execution Errors": an error makes its position null, and if that position is Non-Null, the null propagates to the parent position. If a list item is Non-Null, the whole list becomes null. If every position up to the root is Non-Null, `data` is null. **Each position records at most one error** (a parent that became null through propagation does not add a new error).
- Errors from subtrees discarded by propagation are kept (same as graphql-js v16, because those fields did run).

#### 8.4.8 Error shape, order, and masking

- Shape and key order: `{"message": ..., "locations": [{"line": L, "column": C}], "path": [...], "extensions": {...}}`. `locations` are the positions of the field's AST (if the same response key appears several times through aliases or fragments, all of them). `path` is the response key (alias) and indexes. A request error has no `path`.
- **Order**: collect the errors by walking the result tree in pre-order (fields in order, list items by index). This is deterministic even with parallel execution. Request errors are in validation order (the order gqlparser returns them).
- Key order in the response: `errors` (if any), then `data` (not present for a request error), then `extensions` (if any). Same as graphql-js v16.
- **Mapping of a resolver's `error`** (default `ErrorPresenter`. Replaceable with `WithErrorPresenter`. If the replacement function returns nil, the default is used):

| Error (the chain is followed with `errors.As`) | `message` | `extensions` | Reported |
|---|---|---|---|
| `*graphql.Error` | `Message` | `Extensions` | No |
| Validation errors for arguments, headers, and cookies (§8.5.5) | `<loc joined by ".">: <msg>` of the first detail. If there are several, ` (and N more errors)` is appended | `{"code": "BAD_USER_INPUT", "detail": [same shape as 422]}` | No |
| `*fastapi.HTTPException` | If `Detail` is a string, that string. If it is nil, the status phrase. Otherwise, the status phrase | `{"code": mapped code, "status": N}`. If `Detail` is not a string, `"detail": Detail` is added. The code is: 400 and 422 → `BAD_USER_INPUT`, 401 → `UNAUTHENTICATED`, 403 → `FORBIDDEN`, 404 → `NOT_FOUND`, other 4xx → `BAD_REQUEST`, 5xx → `INTERNAL_SERVER_ERROR`. `Headers` is dropped | Only 5xx |
| `fastapi.ValidationException` (422-type error returned by a provider) | Same as the validation error row | Same as left | No |
| `context.Canceled` / `DeadlineExceeded` | Same as the masking row | Same as left | No |
| Anything else, and panics | `Internal Server Error` if `MaskErrors` is enabled, otherwise `err.Error()` | `{"code": "INTERNAL_SERVER_ERROR"}` | Yes (the `srverr` Reporter, or slog if there is none. The same path as a REST 500) |

- The default of `MaskErrors` is the negation of `conn.App().Debug()`.
- Exception handlers (`fastapi.ExceptionHandler`) do not apply to GraphQL field errors (they are part of the HTTP mechanism that returns a `Responder`).
- Errors when writing output (an Int out of range, an invalid enum value `Enum "Color" cannot represent value: "purple"`, or nil for a Non-Null) are errors for that position and are not reported. They are treated as a mismatch between the schema type and the value, so `extensions.code` is `INTERNAL_SERVER_ERROR`.

#### 8.4.9 Subscriptions

- The spec's Source Stream / Response Stream: call the subscribe function (`func(ctx, In) (iter.Seq2[Out, error], error)`) once to get an iterator (**an `error` returned by the function is handled like a request error**: with graphql-transport-ws it is an `error` message, with SSE it is `complete` after `next` with errors in it).
- Run the iterator on a producer goroutine that the operation owns, and apply backpressure with a channel of capacity 1 (same as P5-05 / P5-06). For each event, execute the selection set with the event's value as the subscription field's value (in parallel, as for queries; errors are per event), and send one result.
- An `error` yielded by the iterator is a stream failure. graphql-transport-ws sends one `error` message (one item, passed through `ErrorPresenter`) and ends (it does not send `complete` afterwards, per the protocol). SSE sends `next` (errors only) and then `complete`.
- Cancellation (the client's `complete`, a disconnect, or Shutdown) cancels the operation's ctx, makes yield return false, and waits for the producer to finish. The iterator is responsible for checking ctx and returning (same as REST streams).
- There is one DI session for the whole subscription (resolvers for each event use the same cache). Cleanup happens when the subscription ends (§8.5.4).

#### 8.4.10 DataLoader batch window

Basic rule: **at the moment all tasks of the operation are either "waiting for a Loader result" or "waiting for children to finish" (quiescence), issue all the pending keys**. The time window is a safety net for when the operation does not become quiescent because of other I/O.

- The scheduler (one per operation, passed to Loaders through ctx) keeps `running` (the number of tasks that are alive and not waiting).
  - When a task is created, do `running++` before `go`. When a task ends, do `running--`. When it starts waiting for children, do `running--`. When all children have ended, do `running++`.
  - `Load`: add the key to the Loader's pending batch, return the slot, and do `running--`. When the count reaches 0, this counts as **quiescence**, and the pending batches of all Loaders registered with this scheduler are issued. Then wait for the result.
  - The side that delivers batch results increases `running` **first, by the number of waiters it is about to wake**, and only then wakes them (so that no false quiescence appears in the gap before they wake). A woken task takes its slot again.
  - Issuing uses one goroutine per batch (owned by the scheduler, counted as 1 in `running`, so that `fetch` can call `Load` on another Loader). Its ctx is the ctx of the operation of the task that first added a key.
  - **When several goroutines (fan-out inside a resolver, providers of `ParallelDependencies`) call `Load` from the same resolver's ctx**, they all share the same `*Task`. The task keeps the number of goroutines that have parked (`parked`) and the number that were announced as to be woken (`woken`). **The slot is released only at the first park (0 → 1), and taken again only at the last `Reacquire` (1 → 0).** If two `Reacquire` calls of one task wait for a slot at the same time, the one that gets the slot makes the task hold it, and the other returns at once without taking a second slot (it would wait for a token that never comes when `MaxParallelism` is 1). `running` counts the task only while "there is no park, or every parked goroutine has been announced". The count changes only at transitions of this state. (Even with n fan-out goroutines it counts as one; it does not take the count away from other tasks.) The announcement (`Task.WillWake`) may come before `Park`, and the count ends the same in any order. If a task that is already parked parks again and the operation becomes quiescent, the hook still runs. If another goroutine parks while a `Reacquire` is waiting, the slot just taken is returned immediately (a parked task holds no slot).
  - If users call `Load` from goroutines they created themselves (without the resolver's ctx), the count goes out of step, but a count below 0 is treated as 0. **Even if the count is off, the only effect is smaller batches. The results are still correct** (document this in the godoc).
  - A resolved (or discarded) entry drops its reference to `batch`. This keeps a cached entry from holding the request's ctx and scheduler through the batch (so a Loader created once for the App does not leak).
  - With a shared Loader, another operation may wait for an in-flight load of the same key. `fetch` runs with the ctx of the operation that added the key first. So if that operation ends first, the waiters receive `context.Canceled` / `DeadlineExceeded` (the key is forgotten, and the next `Load` retries it). Document this in the godoc.
  - The cache also remembers, per key, failures of the whole batch (a panic in `fetch`, a length mismatch, a single error for a batch of length 1). (graphql-js removes the keys of a failed batch from the cache. This Loader removes only on ctx end. Use `Clear` if needed.) An `errs` of length 1 whose element is nil is accepted as "no failure", whatever the number of keys. Document this in the godoc.
- `LoaderMaxBatch(n)`: when the pending keys reach n, issue the batch right away.
- `LoaderWait(d)` (default 1 ms): if the operation has not become quiescent d after the first key was added, issue the batch. In a ctx without a scheduler (outside GraphQL, such as a REST handler), only the time window and `MaxBatch` apply.
- Cache: each Loader remembers key → result (both successes and errors). Disable it with `LoaderCache(false)`. Operate it with `Prime` / `Clear`. Concurrent `Load` calls for the same key are merged into one key in one batch.
- A panic in `fetch` is recovered and reported as an error for all keys in that batch.
- Tests verify the time window with `testing/synctest`. Resolving N+1 is confirmed by counting: with `users { posts { title } }`, `fetch` is called once, with the keys of all users (P10-06 DoD).

#### 8.4.11 Depth, complexity, and token count

| Limit | Calculation | Failure message (request error, `GRAPHQL_VALIDATION_FAILED`) | Value in `SafeLimits()` |
|---|---|---|---|
| `MaxTokens(n)` | The token limit of gqlparser's parser (the `ParseQueryWithTokenLimit` family) | gqlparser's message (`exceeded token limit of N`. As a parse failure, `GRAPHQL_PARSE_FAILED`) | 15000 |
| `MaxDepth(n)` | The maximum nesting of selections after fragments are expanded (root fields count as 1. Computed once per fragment). Subtrees of `__schema` / `__type` are not counted (gqlparser's `MaxIntrospectionDepth` limits them separately). `__typename` is not counted | `Query depth D exceeds the maximum allowed depth of N.` | 12 |
| `MaxComplexity(n)` | The `Cost` of each field (default 1) plus the complexity of its children times a multiplier. For a list-typed field, the multiplier is the value of the `ListSizeArg` argument (after variables are applied). **If the argument is omitted (including a variable with no value), the multiplier is the argument's default value (if it is an integer), and if there is none, `DefaultListSize`**. For non-list types the multiplier is 1. Fragments are expanded (computed once per fragment), and `@skip` / `@include` are evaluated with variables applied. Introspection subtrees are not counted, but **for each root `__schema` / `__type` field, the complexity of the number of schema types (including the introspection types) is added** (so that repeating it with hundreds of aliases cannot make the server walk the whole schema without limit. graphql-js counts nothing, and about 1000 aliases fit in `SafeLimits`'s `MaxTokens` of 15000). When `MaxComplexity` is 0, nothing is counted. Fragment expansion and `@skip` / `@include` work the same as for other fields. **Addition and multiplication saturate** (they stop at the `int` maximum and do not wrap around to a small value. Even 2147483647 nested three levels deep in `ListSizeArg` does not pass the limit) | `Query complexity C exceeds the maximum allowed complexity of N.` | 5000 (`DefaultListSize` is 10) |
| `Batching(max)` | The number of operations in one request | `Batch size B exceeds the maximum of N.` (HTTP 400. §8.6.4) | 10 when enabled |
| `MaxOperationsPerConnection(n)` | The number of operations running at the same time on a WebSocket | A `subscribe` beyond the limit gets an `error` message (`Too many operations`) | 32 (changed from 100 in the P10-09 review. `SafeLimits` now actually sets it) |
| `WebSocketMaxMessageSize(n)` | The limit on receiving one WebSocket message (1009 if exceeded). Also applies before `connection_init` | Closes the connection with 1009 | 1 MiB (the server default is 16 MiB) |

`SafeLimits()` is opt-in, and it includes `DefaultListSize(10)`. (With the default of 1, lists without `ListSizeArg` and omitted arguments could be given an underestimated complexity.) The values may be revised based on the measurements in P10-08 / P10-10. (If they change, fix this table and the decision log.)

#### 8.4.12 Introspection

- The executor resolves `__schema`, `__type(name:)`, and `__typename`. The data is built from the in-house type model (which is ordered). gqlparser's `ast.Schema` (a map with no order) is not used.
- The order of `__schema.types` is the same as in SDL (§8.3.9, item 3), followed by the built-in scalars and the introspection types. `directives` are `include`, `skip`, `deprecated`, `specifiedBy`, and `oneOf` (`defer` is not included, §8.1). `includeDeprecated` on `fields` / `args` / `inputFields` / `enumValues` follows the spec. `isOneOf` is false for input objects and null for other kinds (confirmed to match graphql-core in P10-07). `specifiedByURL` is set only for the scalars in §8.3.2.
- Golden (P10-07 DoD): compare with the result of loading this project's SDL into graphql-core's `build_schema` (Python, in the uv environment under `compat/`, for development only) and running `get_introspection_query()`. Only the two lists `types` and `directives` are sorted by name before comparing. Everything else is compared including order.

**P10-07 implementation notes (decided details)**

- Implementation: `graphql/internal/exec/introspect.go` (building the data and the getters) and `introspect_texts.go` (generated output: a table of descriptions). The shapes of the introspection types (`__Schema`, `__Type`, `__TypeKind`, `__Field`, `__InputValue`, `__EnumValue`, `__Directive`, and `__DirectiveLocation`) are read from the prelude that gqlparser's validator uses for checking. This way the fields the executor can answer and the fields validation accepts do not differ. Each field is paired with a native getter (`fieldInfo.native`). If a field has no getter, `exec.New` returns a Build error. Getters run as they are in the goroutine that completes the parent, and they do not start a goroutine. (They are not resolvers, so they are not marked `async`.)
- The data (`iSchema` and others) is built once, on the first introspection, with `sync.Once`. After that it is only read and shared by all requests. `types` is in model order, then the built-in scalars that are **referenced** (same as graphql-js: `Int` / `Float` / `ID` are not included when no type or directive references them. `String` and `Boolean` are always included, because directive arguments use them), then the introspection types.
- `directives` are `include`, `skip`, `deprecated`, `specifiedBy`, and `oneOf`. `isOneOf` is false for input objects and null for other kinds (same as graphql-js. Confirmed to match the output of graphql-core 3.2.7).
- **Descriptions** use the wording of graphql-core 3.2.7. (gqlparser's prelude has old or misprinted wording, for example `Float` with `http://` and `subscriptionType` with `support`.) The table is generated from graphql-core by `graphql/testdata/gen_introspection.py`.
- **Intended difference (from graphql-core 3.2.7)**: `__DirectiveLocation` has `DIRECTIVE_DEFINITION` (also at the position of `@deprecated`), because gqlparser's prelude follows the newer spec. In the golden comparison, only this one point is removed from both sides (`normalize` in `introspection_test.go`).
- The complexity and depth calculations do not count fields that start with `__` (unchanged). The validation rule for `Introspection(false)` (`NoSchemaIntrospection`) is also unchanged.
- Golden: `graphql/testdata/gen_introspection.py` (`uv run --no-project --with graphql-core==3.2.7 python -I gen_introspection.py`) creates, from `shop.graphql`, `abstract.graphql`, and `resolvers.graphql`, the files `introspection_<name>.json` (the result of the standard introspection query `introspection_query.graphql` with all graphql-core options enabled) and a small set of queries `introspection_cases.json` (`__type(name:)`, `__typename`, variables for `includeDeprecated`, fragments, aliases, `@skip` / `@include`, and `isOneOf`). The Go tests do not run Python. The fuzz test is `FuzzIntrospectionSubsets` (any subset of the introspection fields).

### 8.5 DI and validation integration

#### 8.5.1 Policy

- A resolver's `In` and its providers use exactly the same things as REST: the chain of providers from the router that **owns the GraphQL root routes (the GET / POST / WebSocket routes registered by Mount)** outward, App Overrides, lifespan dependencies, and the `max_concurrency` semaphore. The solver (`core/pipeline_solve.go`) is not rewritten. A bridge is placed in core and reused.
- The "request" scope is an **operation** (one operation in one HTTP request. For a batch, each operation. For WebSocket, one `subscribe`). The cache is shared by all resolvers of that operation (`CurrentUser` is resolved only once).
- The bridge becomes a public identifier of core, so it is placed in `core/export_ext.go` with `//fastapi:internal`. The current `facadegen` check 3 forbids `//fastapi:internal` in core, so it is relaxed to allow it only in `core/export*.go` (G-4. Revision of layout.md §2.4 and §4.2).

#### 8.5.2 Core bridge (`core/export_ext.go`)

It is shaped generically, without knowledge of GraphQL, so that grpcx (P11) can use it too. Everything is `//fastapi:internal` (the root does not re-export it).

```go
// ExtEntry is one input struct that an extension solves (a GraphQL resolver's In).
type ExtEntry struct {
	Label        string          // "graphql field Query.item"; prefixes Build errors
	In           reflect.Type    // the input struct type
	Dependencies []di.Dependency // per-entry Dependencies(...) (graphql.Dependencies)
}

// ExtSpec says how core compiles and checks the entries.
type ExtSpec struct {
	// Prepare returns the entries. Core calls it once per ExtInputs, in the first Build of an
	// App that has a route with the ExtInputs attached; an error is part of the *BuildError.
	Prepare func() ([]ExtEntry, error)
	// RootArgs: the path, query, body, form and file parameters of an entry's own input are
	// arguments that the caller binds (Solve's bindArgs); the binder skips them.
	RootArgs bool
	// Check reports the extension's own definition errors in a compiled graph (GraphQL:
	// forbidden injections, query/body/form/file parameters and arg tags in providers).
	Check func(e ExtEntry, g *depgraph.Graph) []error
}

type ExtInputs struct{ /* spec, once, entries, err */ }
func NewExtInputs(spec ExtSpec) *ExtInputs

// WithExtInputs attaches x to an API route or a WebSocket route.
func WithExtInputs(x *ExtInputs) RouteOption

type ExtSession struct{ /* unexported */ }

// NewExtSession starts solving x's entries for one operation of conn (the *Request or
// *WebSocket of the route that is serving, which must have x attached). With own the caller
// ends the session (EndFunction / End / Finish); otherwise the session is registered with the
// request, whose pipeline takes over its cleanups when the handler returns, also by panic.
func NewExtSession(ctx context.Context, conn HTTPConnection, x *ExtInputs, own bool) (*ExtSession, error)

// Solve builds the input struct of entry i: its sub-dependencies (cached for the session),
// then its header and cookie parameters and injections, then bindArgs (nil when the entry has
// no arguments). errs are validation errors; err is a provider's error (the field fails).
// It is safe for concurrent use.
func (s *ExtSession) Solve(ctx context.Context, i int, bindArgs func(in reflect.Value) []schema.ErrorDetail) (in reflect.Value, errs []schema.ErrorDetail, err error)

// EndFunction runs the function-scoped cleanups (last resolved first) with err, the error in
// flight (nil on success), and returns the error that a cleanup left in place of err. For an
// owned session, before the result is written.
func (s *ExtSession) EndFunction(err error) error

// End runs the request-scoped cleanups of an owned session on a goroutine that the App tracks
// (Shutdown waits for it), so that it can be called once the result was sent. If EndFunction
// was not called, the function-scoped ones run first.
func (s *ExtSession) End(err error)

// Finish is EndFunction and then End on the calling goroutine: both scopes, each LIFO, with
// err; it returns the error that replaces err, if any. Without own it only ends the session
// for the request, which runs the cleanups as its own (function scope before the response is
// written, request scope after) when the handler returns, and returns nil. The first of the
// three calls ends the session; later calls are ignored (after the request took a session
// without own over, Finish and EndFunction return an error and End logs it).
func (s *ExtSession) Finish(err error) error
```

core-side changes (P10-11, §8.10.2):

| Location | Change |
|---|---|
| `core/options.go` and `core/dispatch_route.go` | `WithExtInputs` is accepted on both API routes and WebSocket routes (added to the options that WebSocket routes accept) |
| `core/app_build.go` and `core/di_graph.go` | For each route that has ExtInputs: call `Prepare` (once per ExtInputs), then compile each entry's graph with `depgraph.CompileGraph` using that route's provider chain, Overrides, `Limits`, and the entry's `Dependencies`. Add the problems and the results of `Check` to the `*BuildError` as `"<Label> (<route label>): ..."`. As in REST, the same problem is reported as one item |
| `internal/depgraph` | `Route.SharedSlots *SlotTable`: in the graphs of entries of the same ExtInputs, nodes with the same `NodeKey` get the same cache slot (so that the session has one cache). `Route.RootArgs`: the path / query / body / form / file of the route's nodes are not bound (`Graph.Media` is none) |
| `internal/params` | `BindOptions.SkipArgs`: skips binding of path / query / body / form / file (header, cookie, and injection are still done) |
| `core/lifespan_deps.go` | Collecting lifespan dependencies includes the graphs of ExtInputs (lifespan dependencies used only by GraphQL resolvers are also started by `Startup`) |
| Request | The plan of a route that has ExtInputs rebuilds the entry graphs for each Override generation (same as `routePlan.graphFor`). `NewExtSession` looks up the plan of the running route from `conninfo.Info.Route`. For `own == false`, the route's pipeline keeps `Request.ext *extHandoff` on the request, and a session with `own == false` registers itself there. When the handler returns (including by panic), the pipeline closes the session with `extHandoff.moveTo`, takes over the cleanups it still holds, and adds them to the route's own cleanup list (function scope before the response, request scope after). Even if `Finish` is never called, or the handler panics, the cleanups and the `max_concurrency` slots are released. After the takeover, `NewExtSession` (with `own == false`) and the end calls return errors |
| Session | The cache uses one cell per key, as `parCache` does (singleflight), and all resolvers use it concurrently. A dependency that was not run because of a validation error keeps its cell empty and is bound again on each use (Q-02. Same as REST). Cleanups are added to the session's list in the order in which they finish (mutex). The holds for `max_concurrency` and the detection of self-waiting are per session. (A `Solve` that waits for a slot is counted again when it finds that another `Solve` keeps holding a slot until cleanup, that is, when the session's holds increase. If it already holds all the slots itself, it returns an error without waiting.) A `Solve` that finishes after the session has ended (a goroutine of a cancelled operation) runs its cleanups on the spot, since there is no place to send them (its slot is also returned), and returns an error. Lifespan dependencies read the values from `Startup`. The `*Response` and `*BackgroundTasks` received by providers in a session are nil (an operation has neither a sub-response nor tasks). The ctx of `Solve` is the operation's ctx, and the same one is passed to every `Solve` (the shared cache cell holds the ctx value of the `Solve` that resolved it first). Edges within one `Solve` are solved sequentially (`Node.Runs` is not used. Parallelism is handled by the executor) |
| `tools/facadegen` | Check 3 is changed to "in core, `//fastapi:internal` is allowed only in files named `export*.go`" (G-4). It appears in `surface.txt` |

On the GraphQL side (P10-05), `Prepare` in Build builds the schema and turns the resolver inputs into a list of `ExtEntry` (root fields and field resolvers. The execution plan keeps the indexes). `Check` reports the errors in the table of §8.2.6. For a request, call `NewExtSession`, then `Solve` for each resolver, then `Finish`. A resolver whose input has no DI, no header or cookie, no injection, and no `Dependencies` binds only its arguments without calling `Solve` (a fast path. The decision is made at Build time with `params.DependantOf(In)`).

Implementation (P10-05. `graphql/bridge.go`, `graphql/present.go`):

- **Scaffolding**. `Mount` is P10-08, so `bridge` (unexported) creates `core.ExtInputs` with `newBridge(schema, bridgeConfig)`, and provides `routeOption()` (`core.WithExtInputs`, which Mount passes to the GET / POST / WebSocket routes) and `attach(app)` (`core.AttachExtInputs`, for an App without routes, same as gRPC). An operation starts with `begin(ctx, conn, own)` (calls `core.NewExtSession` and puts the session in the ctx), or for a single HTTP result with `execute(ctx, conn, req)` (`own = false`, with `Finish(nil)` deferred). `exec.Config.Inputs` is `bridge` itself (`Solve` looks up the resolver index from the session in the ctx).
- **`Prepare`** returns the result of `Schema.Build()` and **all resolvers in registration order** (`Schema.registered()`. Root fields, `Field`, `Method`, and `MethodArgs`. A resolver inherited through embedding counts as one). Even if the schema's Build has errors, entries are returned for resolvers whose input parsed successfully, so schema errors and DI errors (missing providers, cycles, scope violations, and a zero-value `fastapi.Dependency`) go into one `*BuildError`. A resolver whose input parsing fails (§8.2.6) is not put into an entry, so that core does not report the same error again. The engine (`exec.Engine`) is created only when Build succeeds.
- **`Check`** makes the following errors for the **providers** in an entry's graph (nodes other than the root): injection of `*Request`, `*WebSocket`, `*Response`, or `*BackgroundTasks`, and `query`, `body`, `form`, and `file` parameters. (`path`, `header`, and `cookie` are allowed.) The entry's own input has already been checked at registration (`analyzeIn`).
- **Error mapping** (`present`). `WithErrorPresenter` → `*graphql.Error` (a nil return falls back to the executor's default) → `fastapi.ValidationException` (includes `*RequestValidationError` and `*schema.ValidationError`. `BAD_USER_INPUT` and `extensions.detail`) → `*fastapi.HTTPException` (the table in §8.4.8. 5xx is reported) → anything else (reported except for `context.Canceled` / `DeadlineExceeded`). The default of `MaskErrors` is decided at the start of the operation by putting `conn.App().Debug()` into the ctx. (Mount receives a `Registrar` that does not know the App, so it uses a value known at request time.)
- The ctx passed to providers is the ctx that the executor passes to `Solve` (the operation's ctx, with the scheduler mark and the field context without `ResolveInfo`). `InfoFromContext` returns nil (§8.2.10).

#### 8.5.3 Build and lifespan

- `Build()` on the App checks `Schema.Build` (types and SDL) and the DI of all resolvers through the ExtInputs of the mounted routes, and returns them together as a `*BuildError`. Examples of errors (in the REST format, `fastapi: ...` text followed by `required by:`. Injection in resolvers is checked at registration, so the form is `graphql field <type>.<name>: <input type>.<field>: ...`): `fastapi: no provider for type *graphql.Loader[graphql.ID,[]*main.Review]: ...` / `required by: graphql field Item.reviews (POST /graphql) (struct.Reviews (depends ""))`, `graphql field Query.me: GetMeIn.R: *fastapi.Request is not available in GraphQL; use fastapi.HTTPConnection (...)`. When a provider has a `*Request`, it is `graphql field Query.me (POST /graphql): provider for *main.X (loadX): LoadXIn.R: *fastapi.Request is not available in GraphQL; ...`.
- The same ExtInputs is attached to three routes (GET, POST, and WebSocket), so a problem can appear once per route. The same type and the same problem are reported as one item, following the REST rule (one item, showing at most 5 routes).
- As in REST, lifespan dependencies are started once by `Startup` and shared by all operations.

#### 8.5.4 Session lifetime, scopes, and cleanup

| Transport | Session | When cleanup runs |
|---|---|---|
| One HTTP result (JSON for POST / GET) | One operation (for a batch, each operation) | `own = false`. Function-scope cleanups run before the response is written, and request-scope cleanups run in a tracked goroutine after it is written (exactly as in REST. `api.md` §5.2.3). An error returned by a function-scope cleanup is turned into the response by the exception layer, as in REST (for example a 500. Not in the GraphQL shape. §8.9) |
| One operation of graphql-transport-ws | From `subscribe` until `complete` / `error` / disconnect | `own = true`. After the operation's result is built, the function scope runs (on error, an `error` message is sent instead of `next`). The request scope runs after `complete` is sent |
| One operation of graphql-sse | The whole stream | `own = true`. After the last event, before `complete` is sent, the function scope runs. After it is sent, the request scope runs |
| Subscription (either transport) | The whole subscription | Same as the WebSocket / SSE rows above (at the end of the subscription) |

- A dependency is cleaned up after the things that needed it (cleanups run in the reverse order in which resolution finished. Even if several `Solve` calls run concurrently, a dependency finishes resolving before the things that use it, so this guarantee does not change).
- A provider's ctx is the operation's ctx (without `ResolveInfo`). The ctx of cleanups with `own = true` is `context.WithoutCancel` (same as REST. They run to the end even if the connection is lost).
- For a dependency shared by parallel resolvers, the cleanup order is "the reverse of the order in which resolution finished". With parallel runs it can change from run to run. (Even with `MaxParallelism(1)` the order in which resolvers run is not guaranteed, so it is not deterministic. Only `data` and `errors` are deterministic.) This difference from REST's parallel resolution (which aligns to the order of the edges) is recorded in §8.9.

#### 8.5.5 Mapping validation errors (BAD_USER_INPUT)

- The validation errors returned by one resolver's `Solve` (errors of sub-dependencies first, then header / cookie, and arguments last. As in REST's 422, starting from the deepest dependency) become **one error at that field's position** (table in §8.4.8). The resolver is not called. The field is null (it propagates if Non-Null).
- `extensions.detail` is written by the same encoder as the `detail` of REST's 422 (the keys and their order `type`, `loc`, `msg`, `input`, `ctx`, and the way `input` is written, are byte-for-byte the same as in REST). The first element of loc is `"args"` (arguments), `"header"`, `"cookie"`, or `"path"` (path parameters of a provider).
- Example (`item(itemId: 0)`):

```json
{"errors":[{"message":"args.itemId: Input should be greater than or equal to 1","locations":[{"line":1,"column":3}],"path":["item"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"greater_than_equal","loc":["args","itemId"],"msg":"Input should be greater than or equal to 1","input":0,"ctx":{"ge":1}}]}}],"data":{"item":null}}
```

#### 8.5.6 Provider errors and HTTPException

- An `error` returned by a provider (including a security scheme) fails only that field. (In REST it stops the whole request. In GraphQL it is per position.) Other fields that use the same dependency fail in the same way, with the error remembered by the cache cell. The dependency is not run again. (Same rule as REST's parallel resolution.)
- A 401 from a security scheme (`Not authenticated`, `WWW-Authenticate`) becomes a field error with `UNAUTHENTICATED`, and the HTTP status stays 200 (a GraphQL convention). To get an HTTP 401, place the dependency at the transport level with `RouteOptions(fastapi.Dependencies(...))` (in that case the response has the REST shape).

### 8.6 Transports

#### 8.6.1 Route layout

`Mount(r, path, s, opts...)` registers the following on `r` (the registration order is this too. The method order in the OpenAPI path item is GET → POST).

| Route | Registration | OpenAPI |
|---|---|---|
| `GET path` | `fastapi.Get(r, path, h, fastapi.Name("handle_http_get"), fastapi.ResponseDescription("The GraphiQL integrated development environment."), fastapi.Responses({"404": {Description: "Not found if GraphiQL or query via GET are not enabled."}}), WithExtInputs(x), RouteOptions...)`. `Out` is `any`, and `In` is only the injected `*fastapi.Request` | Same as Strawberry's `GraphQLRouter` (operationId `handle_http_get_graphql_get`, summary `Handle Http Get`) |
| `POST path` | `fastapi.Post(r, path, h, fastapi.Name("handle_http_post"), WithExtInputs(x), RouteOptions...)`. Same as above | Same (`handle_http_post_graphql_post`, `Successful Response`, `application/json` schema `{}`) |
| `WebSocket path` | `fastapi.WebSocketRoute(r, path, h, fastapi.Name("handle_websocket"), WithExtInputs(x))` (when `WebSocketTransport(true)`) | Not shown |
| `GET path/schema.graphql` | When `SDLEndpoint(true)`. `fastapi.IncludeInSchema(false)`, name `graphql_sdl`, `text/plain; charset=utf-8` | Not shown |

- The GET route is always registered, even with `AllowGET(false)` or `GraphiQL(false)` (to keep the OpenAPI the same as Strawberry's). A GET that does not return GraphiQL gets 404 if `AllowGET(false)` (`fastapi.NewHTTPException(404, nil)`. This matches the 404 description in OpenAPI, "Not found if GraphiQL or query via GET are not enabled."), and gets 400 (`Missing query`) if `AllowGET(true)` and there is no `query`.
- `RouteOptions` is passed only to GET, POST (and SDL). (The WebSocket route panics on any option other than `Name` and `Dependencies`.) **A login required with `RouteOptions(Dependencies(...))` does not apply to the WebSocket route** (added in the P10-09 review). WebSocket authentication is done in `OnConnect` (which checks the payload, headers, and cookies) or in a provider that reads the payload. The godoc of `Mount` and `RouteOptions` also gives the same warning. If subscriptions are not used, use `WebSocketTransport(false)`.
- The WebSocket route has two other protections: checking the **Origin** of the handshake (§8.6.5. By default only the same origin is allowed), and limits on connections and messages (§8.6.8).
- `NewRouter(s, opts...)` is `Mount(router, "", s, opts...)` applied to `fastapi.NewRouter()`. `app.IncludeRouter(graphql.NewRouter(s), fastapi.Prefix("/graphql"))` gives the same result as Strawberry's example (`app.include_router(graphql_app, prefix="/graphql")`).

#### 8.6.2 POST and GET (GraphQL over HTTP)

**Edition policy (G-5)**: GraphQL over HTTP is not yet ratified. The current working draft differs a lot from the 2024 edition. (It makes validation errors 422, and makes a response with both `data` and errors the new status 294.) 294 is not registered with IANA, and how relays and clients treat it is not settled. So **the rules of the 2024 edition (the edition that the graphql-http audit checks) are the default**. When the working draft's rules are ratified, they will be added as an option such as `HTTPStatusPolicy` (follow-up).

**How requests are read**

| Item | Rule |
|---|---|
| Content-Type of POST | `application/json` (415 if the charset is not utf-8). `multipart/form-data` is an upload (§8.6.3). Anything else, or none, is 415 (`Unsupported media type`) |
| POST body | A JSON object (`jsonx.ParseOrdered`. The limit is the route's `MaxBodySize`). `query` is a required string. `operationName` is a string or null. `variables` is an object or null. `extensions` is an object or null. Unknown keys are ignored. A batch (array) is accepted only when `Batching` is enabled |
| GET | `query`, `operationName`, `variables` (a JSON string), and `extensions` (a JSON string) from the query string. An empty string counts as "not present" |
| Invalid input | If the body is not JSON, is not an object, has no `query` or `query` is not a string, or `variables` is not an object, and so on, the response is 400 with `{"errors":[{"message":"..."}]}` (`application/json`). The messages follow graphql-http (`Missing query`, `Invalid query`, `Invalid operationName`, `Invalid variables`, `Invalid extensions`, `JSON body must be an object`) |

**Response media type (Accept)**

- If the client accepts `application/graphql-response+json` (at least as preferred as `application/json`, taking q into account), respond with it. When the Accept is `application/json`, `*/*`, `application/*`, or missing, respond with `application/json` (to serve legacy clients, and clients such as curl and TestClient that send no Accept). If the client accepts only `text/event-stream`, use graphql-sse (§8.6.6). If nothing is accepted, 406. For a GET that accepts `text/html`, has no `query`, and has GraphiQL enabled, return the GraphiQL HTML (§8.6.7).

**Status codes**

| Situation | `application/graphql-response+json` | `application/json` |
|---|---|---|
| Invalid body or parameters (table above) | 400 (body is `application/json`) | 400 |
| Unsupported Content-Type | 415 | 415 |
| Unsupported Accept | 406 | 406 |
| Mutation via GET | 405 + `Allow: POST` (`Can only perform a mutation operation from a POST request.`) | 405 |
| GET when disabled (`AllowGET(false)`) and GraphiQL is not returned | 404 (`{"detail":"Not Found"}`. The default shape of the exception layer) | 404 |
| Subscription over a transport that does not stream | 400 (`Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse).`) | 200 |
| Request error in parse, validate, operation selection, variables, limits, or APQ | 400 | 200 |
| Executed (has `data`, even if null) | 200 | 200 |
| Server failure before execution (for example a handler panic) | 500 from the ServerError layer, same as REST | 500 |

- The response body is compact JSON (HTML is not escaped). `Content-Type` is `application/graphql-response+json; charset=utf-8` or `application/json` (no charset, as in REST).
- FastAPI's tutorial001 (`{"query": "{ user { name, age } }"}` sent to `POST /graphql`) returns 200 and `{"data": {"user": {"name": "Patrick", "age": 100}}}` (`application/json`).

#### 8.6.3 multipart upload

- graphql-multipart-request-spec: `multipart/form-data` with `operations` (JSON. One operation or a batch), `map` (JSON. Maps file part names to arrays of paths such as `"variables.file"`), and the file parts. Read them with `Request.FormData()` (the route's form limits apply). Put `*fastapi.UploadFile` at each path position in `map` (an error with 400 if the position is not null), then execute as usual. Files are closed when the request ends (same as REST).
- **Each part goes in exactly one place**: if a `map` value (an array of paths) has two or more paths, it is 400 (`Invalid map: the file part "0" is mapped to 2 places; map each part to one place`). The spec allows one file to be placed in several locations. But `*UploadFile` has only one read position and cannot be used concurrently (see the note in `core/datastructures`), while list resolvers, query fields, and batch operations run in parallel. So putting the same pointer in several places would cause a data race, and each resolver would see only part of the stream. Copying the content for each location is not used either, because a small `map` could multiply the upload memory several times (amplification).
- If the schema does not use `Upload`, multipart is 415.
- **CSRF prevention** (`UploadCSRFPrevention`, default true): a browser can send multipart as a "simple request" without a preflight. So a non-empty header from `GraphQL-Require-Preflight`, `Apollo-Require-Preflight`, or `X-Apollo-Operation-Name` is required (without one it is 400 `Missing a header that triggers a CORS preflight request ...`). POST with `application/json` needs a preflight, so it is not covered.
- Invalid `operations` or `map` (not JSON, a missing or invalid path, or a file part named in `map` is missing) is 400.

#### 8.6.4 Batching and APQ (optional)

- **Batching** (`Batching(max)`): if the POST body is an array, run each element as an independent operation (with its own DI session) and return the results as an array in the same order. Execution is parallel (`MaxParallelism` applies per operation). The response is always `application/json` with 200 (an invalid element shows up in the errors of that element's result). If the number of elements exceeds `max`, it is 400. For GET and multipart, batching is only the `operations` array of multipart.
- **APQ** (Apollo's Automatic Persisted Queries. `APQ(cache)`): `extensions.persistedQuery = {"version": 1, "sha256Hash": "<hex>"}`. If `query` is present, check its SHA-256 and store it (a mismatch is the request error `provided sha does not match query`). If it is absent, look it up in the cache. If it is not found, the request error is `PersistedQueryNotFound` (`PERSISTED_QUERY_NOT_FOUND`). If APQ is disabled but only `persistedQuery` is sent, the error is `PersistedQueryNotSupported`. It also works with GET (caching GET requests is the purpose).
- Stored query strings are up to 64 KiB (the same limit as the executor's document cache). A longer one has its hash checked and is executed, but it is not registered. (The cache counts only entries, so it cannot be filled with huge strings. A request that has only the hash gets `PersistedQueryNotFound`.)
- `NewAPQMemoryCache(n)` is a bounded LRU (with a mutex). To distribute the cache, users implement `APQCache` themselves.

#### 8.6.4a P10-08 implementation notes (decided details)

Implementation: `graphql/mount.go` (options and `Mount`), `transport.go` (handlers), `transport_parse.go` (parsing, Accept, and the multipart map. Pure functions, and a fuzz target), `apq.go`, and `bridge_http.go` (starting and ending the sessions of HTTP operations).

- **Order of processing**: For GET: (1) if there is no `query`, Accept is `text/html`, and there is a GraphiQL handler, return GraphiQL (P10-07 sets `mount.graphiql`. Until then, always go on to the next step). (2) If `AllowGET(false)`, 404. (3) Accept negotiation (406. But for a browser that accepts `text/html` and has no `query`, it is 400 `Missing query` instead of 406). (4) Parse the query string (400). (5) Resolve APQ. (6) Execute (`AllowedOperations` is query only). For POST: (1) Accept (406), (2) Content-Type (415. A charset other than utf-8 is also 415), (3) body (400), (4) APQ, (5) execute.
- **`application/graphql`**: the body is the query. `operationName`, `variables`, and `extensions` are read from the query string (same as express-graphql).
- **Messages**: if the JSON is broken, `Unparsable JSON body`. Others are as in the table in §8.6.2. For batches: `The batch must not be empty` and `Too many operations in the batch (the maximum is N)`. For multipart: `Missing multipart field 'operations'` / `'map'`, `Invalid operations: <reason>`, `Invalid map: <reason>` (`must be an object`, `the value of "K" must be an array of paths`, `P does not point to a null in operations`), and `Missing file part "K" of the map`. A 406 is `{"errors":[{"message":"Not acceptable: ..."}]}`.
- **Duplicate GET parameters**: if any of `query`, `operationName`, `variables`, or `extensions` appears two or more times, it is 400 (`Duplicate parameter <name>`). Starlette's `QueryParams` (which Strawberry reads) takes the last value, and `url.Values` takes the first. Duplicates are rejected so that a proxy or WAF and the server do not read the same request in different ways. (The query string of a POST with `application/graphql` is the same.)
- **Detecting a mutation over GET and a subscription over POST**: this is done from the executor's request error (`extensions.code` is `BAD_REQUEST`, no data, and `Response.OperationType` is `mutation` or `subscription`). A mutation over GET gets 405 and `Allow: POST`. For a subscription, the message is replaced with the one in the table of §8.6.2 (so it does not depend on the executor's message). The same rewrite (`refuseOperation`) is applied to batch elements.
- **Accept**: for the quality value, use the most specific range that matches (exact match, `type/*`, `*/*`). `application/graphql-response+json` is chosen only when it is named exactly and its quality is at least that of `application/json` (it is not chosen through `*/*` or `application/*`). `text/event-stream` is a candidate only when the SSE transport (`SSETransport(true)`, the default) is enabled. If it is disabled, 406 (unless another accepted type is available).
- **Concurrency of batches**: the sessions of the operations of one HTTP request are **started one after another in the request's goroutine** (starting reads the request's lazily initialized cache: Headers, QueryParams, CookieMap, State, and URL. Calling them concurrently would race. This is a constraint from the P10-05 review). The invariant is "open all sessions, then fan out". The first call to `core.NewExtSession` warms this cache (the handler's `warmRequest` was redundant, so it was removed). Only the execution runs in parallel goroutines. If a resolver raises `http.ErrAbortHandler`, it is recovered and re-raised in the handler's goroutine.
- **Null for a required Upload**: an argument with `file:"x"` (required) gets `Upload` in the schema (nullable, because Go's `*UploadFile` cannot express non-null). So an explicit `null` passes through the executor. REST never passes nil for a required file, so `Bind` treats null the same as a missing argument: `missing` (`BAD_USER_INPUT`).
- **Size limits**: for a JSON body, the route's `MaxBodySize` (`RouteOptions(fastapi.MaxBodySize(n))`) or the App's `MaxBodySize` applies. For multipart, form limits such as `MaxFormFiles` and `MaxBodySize` apply (an excess gets the same 413 / 400 as REST). GraphQL-specific limits are `MaxTokens`, `MaxDepth`, `MaxComplexity`, and `Batching(n)`. The default is no limit (in production, use `fastapi.SafeLimits()` and `graphql.SafeLimits()`).
- **Mount options that are only recorded and have no effect in this task**: `WithTracer` is connected in P10-10 (`GraphiQL`, `GraphiQLAssets`, and `SDLEndpoint` are connected in P10-07. `WebSocketTransport`, `SSETransport`, `ConnectionInitTimeout`, `OnConnect`, and `MaxOperationsPerConnection` are already connected in P10-09. See §8.6.5, §8.6.6, §8.6.7, and §8.6.9).
- **compat**: `compat/cases/graphql/001` (Strawberry 0.345.3's GraphQLRouter, with `FastAPI` 0.168.4). The successful POST and GET responses and `openapi.json` match byte for byte. Validation errors and syntax errors are marked `skip` with the reason written down, because Strawberry puts `data: null` first and uses graphql-core's messages (without `extensions`) (see differences 2 and 3 in §8.9). Strawberry is not yet in `compat/python/pyproject.toml`, so generate with `uv run --frozen --with 'strawberry-graphql[fastapi]==0.345.3' python -I gen.py --case graphql/001`.

#### 8.6.5 graphql-transport-ws (relation to P9)

- It is received on the WebSocket route (P9-05) and read and written with the `*fastapi.WebSocket` API of P9-04. The query, headers, and cookies of the handshake are visible to DI as `HTTPConnection`. uvicorn's WebSocket settings (ping, size limits, deflate, and 1012 on shutdown) apply as they are.
- Subprotocol: if the client offers `graphql-transport-ws`, accept it with `AcceptSubprotocol("graphql-transport-ws")`. If it is not offered, accept the connection and then close it with 4406 `Subprotocol not acceptable` (same as the graphql-ws server).
- Connection goroutines: the handler's goroutine runs the receive loop. Sending uses **one dedicated goroutine** (it serializes sends on the `WebSocket`. Operations are queued in a channel of capacity 16, and they wait with ctx). One goroutine per operation (and one producer as well for a subscription). The handler owns all of them, and before it returns, it cancels all operations and waits for them to end.

| Received | Handling |
|---|---|
| `connection_init` (within `ConnectionInitTimeout`) | Calls `OnConnect` (if set), then sends `connection_ack` (with `ack` as the payload). An error from `OnConnect` gives 4403 `Forbidden`. The payload is put in the operation's ctx (`InitPayloadFromContext`) |
| No `connection_init` in time | 4408 `Connection initialisation timeout` |
| Second `connection_init` | 4429 `Too many initialisation requests` |
| `subscribe` before ack | 4401 `Unauthorized` |
| `subscribe` (id already in use) | 4409 `Subscriber for <id> already exists` |
| `subscribe` | Starts the operation. For a query or mutation, one `next` and then `complete`. For a subscription, `next` for each event, then `complete` when it ends. A request error is an `error` message (an array of errors), and nothing is sent after it |
| `complete` | Cancels that operation (no results for that id are sent afterwards) |
| `ping` | `pong` (the payload is not echoed back; it is empty) |
| `pong` | Ignored |
| Invalid JSON, unknown type, or a missing required key | 4400 `<reason>` (the reason is at most 123 bytes) |
| `complete` for an ended or unknown id | Ignored (protocol rule) |

- Mutations are also accepted over WebSocket (the protocol allows it). Operations run concurrently (per id).
- **Origin check (against Cross-Site WebSocket Hijacking. Added in the P10-09 review)**: browsers apply neither the same-origin policy nor CORS preflight to WebSocket, and they connect with cookies attached. JSON POST is guarded by preflight, multipart by `UploadCSRFPrevention`, and GET mutations by 405. So the WebSocket was the only route by which another site could run a mutation. Therefore the handshake is checked **before `Accept`** (`fastapi.AcceptConfig(WebSocketConfig{CheckOrigin})`. If it fails, 403 is returned, and there is neither `connection_ack` nor `OnConnect`. The path that closes a client that offers no subprotocol with 4406 also goes through the same check). The default is that **there is no `Origin` header (a non-browser client), or the host (and port) of `Origin` is the same as the request's `Host`** (same as the gorilla/websocket default. The scheme is not checked). `"null"` (from sandboxed or file pages) and values that cannot be parsed are rejected. To allow more origins, use `WebSocketAllowedOrigins("https://app.example", ...)` (exact match of `scheme://host[:port]`, case-insensitive. The same origin is always allowed. `"*"` allows all). To replace the check completely, use `WebSocketCheckOrigin(func(origin string, r *http.Request) bool)` (the function also decides for an empty Origin). The option written last wins. Behind a proxy that rewrites Host, the default also rejects the site's own pages, so list the origins with `WebSocketAllowedOrigins`. **This is an intentional difference from the rule in `core/websocket.go` that "by default all origins are allowed (same as uvicorn and Starlette)"**, and it is recorded in `docs/compat.md` (only for GraphQL WebSocket. The default for WebSocket on the root `fastapi` is not changed). You can also add your own rule by checking `conn.Headers().Get("origin")` in `OnConnect`.
- On server shutdown, close with the P9 rule (1012), cancel the running operations, and wait until the request-scope cleanups finish.

**P10-09 implementation notes (decided details)**: `graphql/ws.go`, `ws_message.go`, `bridge_stream.go`, `graphql/internal/exec/subscribe.go`

- **Entry point of the executor**: `Engine.Start(ctx, req)` starts queries and mutations (a `Stream` with one result) and subscriptions (a `Stream` with a source). A request error is returned as `(nil, *Response)`. `Stream.Next()` / `NextIdle(idle)` return a result (`EventResult`), the end (`EventDone`), a source failure (`EventFailed`. The response has only errors, and `Err()` gives the cause), a cancellation (`EventCanceled`), or idle (`EventIdle`, for SSE keep-alive). `Close()` waits until the producer ends (idempotent). `Execute` still rejects subscriptions as before. The subscribe function is called once in the same stages as `callResolver` (type coercion of arguments → slot → DI `Solve` → call. `prepareCall`). The task is not put into that ctx (the iterator outlives the call). For each event, the selection set runs on a **dedicated scheduler** (DataLoader batches are per event).
- **Goroutines**: per connection, the handler's goroutine (the receive loop. The sessions of operations are also opened here one at a time, because `core.NewExtSession` warms the connection's lazy cache on its first call), one write-only goroutine (a channel of capacity 16. Operations wait with ctx), and one goroutine per operation (a subscription also has one producer). Before returning, the handler cancels and joins all operations, appends a close frame (for a protocol violation) to the end of the write channel, and waits for the writer to end (if the client does not answer the close, `Abort` after 5 seconds). A panic in an operation (including `http.ErrAbortHandler`) tears down the connection, and the handler re-raises it (to the ServerError layer).
- **`complete` and ids**: a client's `complete` removes the id from the table, cancels the operation, and nothing more is sent for that id. An operation's own `complete` or `error` removes the id from the table **before sending** (so subscribing again with the same id right after receiving `complete` does not give 4409).
- **Guarantee of termination (added in the P10-09 review)**: the handler ends in finite time no matter what the client does. (1) The writing goroutine has a **deadline for each write** (`WebSocketWriteTimeout`, default 30 seconds). A client that does not read is cut off, and its operations are cancelled. (2) After the operations have ended, the shutdown path **first starts a `wsCloseWait` (5 seconds) timer**, and it puts both the enqueue of the close frame and the wait for the writer under that same deadline. When the deadline comes, `Abort` drops the connection, which makes writes fail, so the writer discards its queue. Previously the close frame was appended with a plain `c.out <- ...`. So when the queue was full (a client that does not read is subscribed to a fast source), sending an invalid message or a duplicate id (4409) left the handler and the writer waiting until TCP died.
- **Send nothing after `complete` (same as above)**: `send` checks for ctx end and for operation cancellation before enqueueing. (`select` picks randomly among ready cases, so when the queue had room, an old `next` could be queued.) On the client's `complete`, `wsOp.canceled` is set, then `cancel` is called. The writer discards a message it takes out if that message belongs to a cancelled operation (`wsOut.stale`). After subscribing again with the same id, no message from the old operation is written before messages from the new one (no old message is written after `complete` has been received). However, a message that reached the wire before `complete` arrived at the server is a protocol crossing, and the client handles it.
- **Panicking operation**: the connection is closed with a close frame 1011 `Internal Server Error`, and then the handler re-raises the panic (to the ServerError layer). A panic in `OnConnect` is handled the same way.
- **`OnConnect`**: errors are logged as `slog` warnings (the client sees only `Forbidden`). Its run time is not counted in `ConnectionInitTimeout` (the timer stops when `connection_init` is received). The map from `InitPayloadFromContext` is shared by all operations, so it is read-only.
- **Order of ending** (§8.5.4): for a query or mutation, once the result is built, the function-scope cleanup runs. On success it is `next`, then `complete`, then the request scope (`End`, in a goroutine that the App tracks). If a cleanup returns an error, an `error` message is sent instead of `next`. For a subscription, when it ends (the source ends, the client sends `complete`, or the connection drops), the cleanup runs after the producer has ended. If the source fails, that error is passed to the function-scope cleanup, and `error` is sent. The code that drives an operation uses `defer guard()`, so it calls `Finish` even on a panic (D-098).
- **Message validation** (graphql-ws's `validateMessage`): each of the following gives 4400 `Invalid message received`: not JSON; not an object; `type` is not a string; unknown `type`; `payload` of `connection_init`, `ping`, or `pong` is neither an object nor null; `id` of `subscribe` is empty or not a string; `payload` is not an object; `query` is not a string; `variables` or `extensions` is neither an object nor null; `operationName` is neither a string nor null; `id` of `complete` is empty or not a string. These are checked before the connection state (even before ack, the result is 4400, not 4401). `connection_ack`, `next`, and `error`, which a client should never send, give 4400 `Unexpected message of type <type> received`. The reason is at most 123 bytes (cut at a character boundary). Binary messages are also read as UTF-8 text.
- **`ConnectionInitTimeout`** is the whole deadline from the connection (accept) until `connection_init` is accepted (ack). Sending `ping` during that time does not extend it. A value of 0 or less disables it. It is not counted while `OnConnect` runs.
- **`OnConnect`**: `payload` is an encoding/json value (`map[string]any`. nil if there is no payload). An error gives 4403 `Forbidden` (the error content is not returned). If `ack` is not empty, it becomes the `payload` of `connection_ack`. `conn` is `*fastapi.WebSocket`. The payload can be read with `InitPayloadFromContext(ctx)` (visible in the ctx of `OnConnect` and in the ctx of all operations, and also to providers).
- **`MaxOperationsPerConnection(n)`**: when n operations are already running, a `subscribe` is refused with an `error` message for its id (`message: Too many operations on this connection (the maximum is n)`, `extensions.code: TOO_MANY_OPERATIONS`). The connection is not closed. The id is not registered. When `complete` frees a slot, it is accepted again.
- **Hand-off notes**: the `graphql-ws` (legacy subprotocol `graphql-ws`) is not handled (4406). `extensions.persistedQuery` (APQ) of `subscribe` goes through the same resolution as HTTP. The lifetime of each connection's operation ctx is tied to the connection (the handler).

#### 8.6.6 graphql-sse (relation to P5-06)

- Distinct connections mode only. Applies to a POST (JSON body) or a GET (query string) when Accept accepts `text/event-stream` (and it takes priority over the `application/json` family). For GET, subscriptions are also allowed, for EventSource (mutations stay 405).
- The response is 200 `text/event-stream; charset=utf-8`, `Cache-Control: no-cache`, `X-Accel-Buffering: no` (same as P5-06). Events are `event: next` + `data: <ExecutionResult JSON>`, and at the end `event: complete` + `data: ` (empty data, to fire the EventSource listener). The format is `fastapi.FormatSSEEvent`. If there is no event for 15 seconds, `fastapi.SSEKeepAliveComment` is sent (same interval as P5-06).
- A request error (validation and so on) is not a 400. Instead one `next` (errors only) is sent, then `complete` (a protocol rule. A 400 would make EventSource give up on the connection). Invalid input at the HTTP level (400 / 415 / 406 in §8.6.2) happens before the stream starts, so it is a normal response.
- It is implemented by returning a `fastapi.StreamingResponse` (a producer goroutine and a channel of capacity 1. On disconnect, the ctx is cancelled and it waits). The single connection mode (`PUT` reserved, `X-GraphQL-Event-Stream-Token`) is not handled (`PUT` gets 405 from the router).

**P10-09 implementation notes (decided details)**: `graphql/sse.go`

- The entry point is `mount.single` (when `chooseMedia` returns `mediaSSE`). Invalid input at the HTTP level (400 / 415 / a bad APQ body, other than Accept) stays a normal response. **Every failure after execution has started is a 200 stream**: syntax, validation, argument validation, a failure of the subscribe function, and a source failure all give `next` (errors only) followed by `complete`. A batch (an array, when `Batching` is enabled) gets 400 `A batch is not supported over graphql-sse`.
- The session is opened in the handler's goroutine (own), and `Start` (executing queries and mutations, and calling the subscribe function) also runs in the handler's goroutine. For a GET mutation, the request error from `Start` gives 405 (before the stream starts). The rest continues in `drive`, in the `Content` of `fastapi.StreamingResponse` (a producer goroutine run by the framework). The end handling is as in §8.5.4 (the function scope runs at the end of the stream, before `complete`. The request scope runs in the cleanup of `Background` or at the end of `drive`, after `complete` is sent). Even if no response is ever written, `Background` runs and ends the session (`abandon`).
- **When the response is replaced (added in the P10-09 review)**: the session is opened in the handler's goroutine, but its end was tied to the returned `StreamingResponse`'s `Content` (`drive`) or to `Background`. If a function-scope dependency cleanup of the route fails, `beforeSend` panics (`core/pipeline_cleanup.go`). The response is replaced by a 500, neither `Content` nor `Background` runs, and the request-scope cleanups and the `max_concurrency` units were not returned (D-098). The request's ctx now has `context.AfterFunc(ctx, so.abandonUndriven)` attached, so at the end of the request, **if `drive` has not started yet**, it calls `abandon`. (If it has started, `drive` ends the session. This avoids racing with `drive` on a client disconnect.) The `abandon` in `Background` is kept (it is idempotent).
- Keep-alive: if there is no event for 15 seconds (the default; tests shorten it with an unexported option), a `: ping` comment is sent (`fastapi.SSEKeepAliveComment`). A client disconnect stops the subscription by cancelling the request's ctx.

#### 8.6.7 GraphiQL

- For a GET with no `query`, where Accept accepts `text/html` and `GraphiQL(true)` is set, return the HTML. The page uses its own template (it does not copy Strawberry's template, because of licensing). GraphiQL, React, and other files are loaded from a CDN (jsdelivr). The versions are fixed after P10-07 checks that they work (complete versions, not just a major version, with SRI `integrity`), and they can be replaced with `GraphiQLAssets`.
- The fetcher is set to use HTTP on the same path, and subscriptions use `ws(s)://` on the same path (SSE if `WebSocketTransport(false)`). URLs are built so that they also work under `root_path` (`Request.BaseURL()`).
- When introspection is disabled, GraphiQL is also disabled by default (an explicit `GraphiQL(true)` is respected).

**P10-07 implementation notes (decided details)**: `graphql/graphiql.go`

- **Response to review (P10-06 + P10-07)**: the page response has `X-Frame-Options: DENY` and `Content-Security-Policy: frame-ancestors 'none'` (on the premise that GraphiQL itself is not embedded, to prevent clickjacking). No other CSP is set. The page needs scripts and styles from cdn.jsdelivr.net, its own inline script, and the inline style that GraphiQL writes. So under a strict CSP such as `script-src 'self'`, it shows "GraphiQL could not be loaded". The remedy is to exclude the GraphiQL path from that CSP, or to self-host with `GraphiQLAssets` and give that path its own CSP (a nonce or hash for the inline script, and permission for the inline style). The URL of `GraphiQLAssets` must be http(s) or a relative URL (`html/template` replaces `javascript:` and similar with `#ZgotmplZ`).

- GraphiQL **3.9.0** (the UMD `graphiql.min.js` / `graphiql.min.css`. Newer releases from 4 on are ES modules only and cannot be loaded without a bundler), and React / ReactDOM **18.3.1** (`umd/*.production.min.js`), are loaded from jsdelivr. All four files have the full version URL, SRI (`sha384-…`), and `crossorigin="anonymous"`. The hashes were computed from the actual CDN files (`GRAPHQL_CDN_CHECK=1 go test -run TestGraphiQLIntegrityMatchesTheCDN ./graphql/` fetches them again and compares). When the version changes, change the URL and the hash together, and check that it works in a browser.
- **URLs are built in the browser** (`origin + pathname` of `window.location`. Subscriptions use `ws(s)://host + pathname`). The page never writes any value that comes from the request (even if `Host` or `X-Forwarded-*` is forged, it does not reach the HTML. Under `root_path` or a proxy prefix it also works, because the URL the browser opened is used as it is). The original design (building from `Request.BaseURL()`) was dropped, because the Host header comes from the client, and because it avoids needing to handle `root_path`. The only values written are the URL from `GraphiQLAssets` (decided by the developer) and whether subscriptions are enabled (a boolean). `html/template` does the attribute escaping and rejects `javascript:`.
- `GraphiQLAssets(jsURL, cssURL)` replaces only the GraphiQL JS and CSS (if empty, the CDN is kept). A replaced file gets no `integrity` (its content is unknown). React / ReactDOM stay on the CDN and cannot be self-hosted (**open**: whether to add a React URL to `GraphiQLAssets` or use a separate option. To be designed when requested).
- `subscriptionUrl` is set only when `WebSocketTransport(true)` (the default). SSE with `WebSocketTransport(false)` cannot be used from the page, because GraphiQL 3.x's fetcher has no graphql-sse (queries and mutations work).
- It returns 200 with `text/html; charset=utf-8`, and only for a GET with no `query`, where `Accept` names `text/html` and GraphiQL is enabled (step (1) of the processing order in §8.6.4a).

#### 8.6.8 Production settings

**WebSocket (added in the P10-09 review)**: (1) **Origin**: by default, any origin other than the same origin gets 403 (§8.6.5). An API that authenticates with cookies must not loosen this (do not use `WebSocketAllowedOrigins("*")`). List the site's own origin in `WebSocketAllowedOrigins`. (2) **Authentication**: `RouteOptions(Dependencies(...))` does not apply to WebSocket. Check the payload of `connection_init` (the token), the headers, and the cookies in `OnConnect`. (3) **Limits**: `SafeLimits()` sets `MaxOperationsPerConnection(32)` and `WebSocketMaxMessageSize(1 MiB)`. (The default in GraphQL is no limit, and the server's default is 16 MiB. The latter also applies to unauthenticated clients before `connection_init`, so if `SafeLimits` is not used, set `WebSocketMaxMessageSize` explicitly. A mechanism that makes only the period before `connection_init` smaller is not provided, because the read limit of `wsproto` below is fixed per connection.) `WebSocketWriteTimeout` (default 30 seconds) cuts off clients that do not read. `ConnectionInitTimeout` (default 3 seconds) limits the time until `connection_init`.

**godoc for GraphiQL and introspection (carried over from P10-06/07)**: the URL of `GraphiQLAssets` must be http(s) or relative only (otherwise `html/template` turns it into `#ZgotmplZ`). Self-hosted files get no `integrity` (allow them in the CSP). The `GraphiQL` page sends `X-Frame-Options: DENY` and `frame-ancestors 'none'`, and under a strict site-wide CSP it shows "GraphiQL could not be loaded". `Introspection` / `SafeLimits`: `__schema` / `__type` are outside `MaxDepth`, and if `MaxComplexity` is set, they count the number of schema types once per root field (D-099). All of these are written in the godoc of `mount.go`.

Cost of introspection: fields `__schema` / `__type` are outside the depth limit, and their getters do not look at ctx. **If `MaxComplexity` is set**, each root introspection field costs the number of types (§8.4.11), so `SafeLimits()` keeps repeated aliases in check. If `MaxComplexity` is not set (or is 0), nothing is counted (same as graphql-js). For a public API, disabling introspection is the safest. The CSP and framing of the GraphiQL page are in the implementation notes of §8.6.7.

Recommended (to be written in the godoc and the public docs): `graphql.Introspection(false)` (GraphiQL and the SDL endpoint are also disabled with it), `graphql.SafeLimits()`, `fastapi.SafeLimits()` (body limits), and `MaskErrors` left at its default. The defaults are not set for production because the defaults follow Strawberry and graphql-js, and the opt-in form matches `fastapi.SafeLimits()` (D-073).

#### 8.6.9 SDL export

- `(*Schema).SDL()` (from a program), and `SDLEndpoint(true)` (`GET <path>/schema.graphql`).
- CLI (`fastapi-go sdl` in P12-02): the recommended approach was to start the app with a hidden flag and send a request in-process to the route named `graphql_sdl` (in export mode, a mechanism is needed to enable the SDL route regardless of the introspection setting). The details are decided in P12-02 (§8.10.3).
- **Decided (P12-02, P12-07)**: the recommendation above is not used. The App's exporter (`(*App).Export("sdl[:label]", w)`. Its output is `Schema.SDL()`) is called through the hidden flag `--fastapi-go-export=SPEC` of `uvicorn.Main` (D-104. `docs/design/cli.md` §4). It is not affected by `Introspection(false)` or by `SDLEndpoint(false)` (the default).
- **Threat model (a finding of the independent review of P12-02. `docs/design/cli.md` §4.5)**: this flag **bypasses** `Introspection(false)`. If it were always enabled with no marker, anyone who can start the production binary (the container's `command`/`args`, `docker run IMAGE --fastapi-go-export=sdl`, `kubectl exec`, or anything after `--` in a startup script) could get a schema that returns 404 over HTTP. The meaning of `Introspection(false)` would then depend only on control of argv. As a countermeasure, `uvicorn.Main` processes the flag only when the environment variable `FASTAPI_GO_EXPORT=1` is set (a marker. Only `fastapi-go openapi|sdl|proto` sets it for the child process, and `dev` and `run` remove it). Without it, the process exits with code 2 and empty stdout, and does not start a server. A party that can also control environment variables (a local attacker with the same permissions) cannot be prevented (since they have the executable, they can extract the type definitions).

**P10-07 implementation notes (decided details)**: `graphql/sdl_route.go`

- `SDLEndpoint(true)` registers `GET <path>/schema.graphql` (the trailing `/` of `path` is reduced to one). `fastapi.Name("graphql_sdl")`, `fastapi.IncludeInSchema(false)`, and the body is `(*Schema).SDL()` (`text/plain; charset=utf-8`). `RouteOptions` is passed (so `Dependencies` can add authentication. SDL carries the same information as introspection, so it can use the same authorization as the GraphQL route). The DI of the `Mount` route (`b.routeOption()`) is not needed, so it is not added.
- **With `Introspection(false)`, the route stays registered and returns 404** (`{"detail":"Not Found"}`). If the route were not registered, the name `graphql_sdl` would disappear, and the P12-02 CLI could not look it up in-process. P12-02 decides the mechanism for enabling it beyond the introspection setting in export mode (for example, skipping the 404 check only under the hidden flag). In this implementation the 404 check is in one place (`handleSDL`).
- `RouteOptions(fastapi.Dependencies(...))` protects the SDL route and the GraphiQL page (the GraphQL GET route). If authentication fails, the response is 401 / 403, and the body is neither SDL nor the page. HEAD is not a method of either route (FastAPI does not add HEAD to GET routes), so with or without the key, it gets 405 and no body.
- The CLI function uses the existing `(*Schema).SDL()` (`fastapi-go sdl` uses either the response of `graphql_sdl` or `SDL()`). No new public API is added at this stage.

#### 8.6.10 Telemetry hooks (P10-10. Implemented)

Observation of GraphQL is implemented, as in core (P12-01) and grpcx (P11-08), by reporting to the `fastapi.RequestObserver` in the request's context (`fastapi.RequestObserverFromContext(ctx)`). An App without `Instrumentation` has no observer, and the executor does nothing and allocates nothing. `graphql` does not import otel, and `telemetry` does not import `graphql` (depguard. telemetry does not depend on gqlparser). The two are connected by two methods that use only basic types (Go interfaces are satisfied structurally).

```go
// graphql/observe.go. If a RequestObserver also implements this, it creates spans for the operation and the fields.
type TraceObserver interface {
	GraphQLOperation(ctx context.Context, document string) (context.Context, func(opType, opName string, failure error))
	GraphQLField(ctx context.Context, coordinate, parentType, field, returnType, path string) (context.Context, func(failure error))
}
```

**Flow of reporting** (`opTracer` = one `exec.Tracer` per operation. `bridge.begin` puts it in the context only when there is an observer. Every operation (a single HTTP operation, each operation in a batch, WebSocket, and SSE) goes through `begin`):

| What | Where | To whom |
|---|---|---|
| Start of the operation's span | At the start of `Engine.Execute` / `Start` (before parsing) | `GraphQLOperation` (if the observer does not implement it, `Operation("graphql")`) |
| Compiling the document (parsing and validation. Only for requests that were not in the cache) | `Engine.compile` (the first request of the single flight) | `Operation("graphql.parse")` and `Operation("graphql.validate")` (span names `fastapi.graphql.parse` and so on. Children of the operation's span) |
| Resolver calls (only when `FieldSpans(true)`. Only for fields that have a resolver. Fields that only read a struct field get no span) | `callResolver` (the call of the resolver function. It does not include waiting for a slot or resolving dependencies) | `GraphQLField` |
| The request could not be executed (syntax, validation, variables, limits, or operation selection) | When `Execute` / `Start` returns a request error | `ValidationFailed` (`*RequestValidationError`. `type` is the error code in lowercase, `loc` is `["query"]` (for variables, `["variables"]`), and there is no `input`) |
| Field errors | `fieldError` (the one place that creates field errors. The error the resolver returned as it is, before the presenter) | Validation errors (violations of constraint tags) go to `ValidationFailed`. Answers (`*graphql.Error`, an `HTTPException` below 500, and context cancellation) do nothing. Anything else (a panic, a provider failure, an `HTTPException` of 500 or more, and `ResponseValidationError`) goes to `Exception` (a panic includes its stack), and marks the operation's span and the call's span as failed |
| End of the operation | At the end of the operation. For a subscription, `Stream.Close` (one operation = one span. No span per event) | The function returned by `GraphQLOperation` (type, name, and the first failure) |

- **The span name and attributes are decided at the end** (the operation is chosen after parsing). At the start, the temporary name is `graphql`, so child spans (parsing, validation, fields) can be children of the operation. If the request fails before the operation is selected, the name stays `graphql`, and there are no type or name attributes.
- **Classification does not look at the presenter** (`classify`). Even if `WithErrorPresenter` turns a resolver's error into a `*graphql.Error`, telemetry sees the original error as the failure. To make a domain error an answer, have the resolver return a `*graphql.Error`.
- Sensitive data: the document (the query text) is passed to the observer, but telemetry puts it in `graphql.document` only when `GraphQLDocument(true)` is set (the default does not include it). Values of variables and arguments are not put into any attribute or log. (The `input` of `ValidationFailed` goes into `TelemetryData.Errors`, as in REST, but the log has only the count.)
- Cost: for an operation with no tracer, the added work is one `context.Value` lookup per operation, a lookup per field error, and a `nil` comparison per resolver. It allocates nothing (`TestExecuteWithoutATracerAllocatesNoMoreThanBefore`). A span per field adds about 3.7 allocs per resolver call (docs/benchmarks.md 9.5).
- The first plan (a `graphql.Tracer` interface and `StartField`) was not used. Where the existing `RequestObserver` calls (`ValidationFailed`, `Exception`, `Operation`) are enough, they are used. Only the part that decides span names and attributes became `TraceObserver`.

### 8.7 Package layout and layers

```
graphql/                       Public API (imported by users). Does not expose gqlparser types
  doc.go                       Package doc (correspondence table with Strawberry)
  schema.go                    Schema, NewSchema, SchemaOption, Build, SDL            P10-02
  types.go                     Object, Input, Enum, Scalar, Union, Interface, Member, ID, TypeOption, AbstractOption, TypeName  P10-02
  register.go                  Query, Mutation, Subscription, Field, Method, MethodArgs  P10-03
  options.go                   FieldOption, Description, Deprecated, Cost, ListSizeArg, Dependencies  P10-02 / P10-03
  errors.go                    Error, ErrorPresenter, default mapping                       P10-04 / P10-05
  context.go                   ResolveInfo, InfoFromContext, InitPayloadFromContext   P10-04 / P10-09
  di.go                        Use of the core bridge (building ExtEntry, Check, Solve, Finish)  P10-05
  loader.go                    Loader, NewLoader, LoaderOption                        P10-06
  mount.go                     Mount, NewRouter, MountOption                          P10-08
  limits.go                    MaxDepth, MaxComplexity, MaxTokens, SafeLimits and others      P10-08
  apq.go                       APQCache, NewAPQMemoryCache                            P10-08
  graphiql.go                  HTML template for GraphiQL                          P10-07
  tracer.go                    Tracer, OperationInfo                                  P10-10
graphql/internal/model/        GraphQL type model (ordered), construction from Go types, names, SDL output, loading into gqlparser  P10-02
graphql/internal/exec/         Executor: document plans and cache, CollectFields, type coercion, execution, completion, null propagation, errors, scheduler, introspection, limits  P10-04 / P10-07 / P10-08
graphql/internal/transport/    HTTP (parameters, Accept, status, multipart, batches, APQ), ws (graphql-transport-ws), sse  P10-08 / P10-09
```

- Dependency direction: `graphql` → `graphql/internal/{transport → exec → model}`, `fastapi` (the root), `core` (the bridge only), `core/di`, `internal/{params, depgraph, reflectx, jsonx, srverr}`, and `schema`. `graphql/internal/exec` does not import core. It receives DI through a small interface (`exec.Inputs`: `Solve(ctx, i, bindArgs)`), so the executor can be unit-tested without core. Only `model` and `exec` import gqlparser.
- depguard: the `graphql` rule in `.golangci.yml` already allows `$gostd`, this module, and `github.com/vektah/gqlparser/v2` (no change needed). It is not subject to `facade-only`, so it may import `core` (layout.md §3.4. But only the bridge identifiers are used).
- godoc examples are placed in the external tests of `graphql` (`package graphql_test`), and import only the root `fastapi` and `graphql`.
- Golden files for tests are in `graphql/testdata/` (SDL, introspection, and execution results), and are updated with `-update`. Parsers (HTTP parameters, the multipart `map`, WebSocket messages) get fuzz tests. Timers (the Loader time window, `ConnectionInitTimeout`, SSE keep-alive) use `testing/synctest`.

### 8.8 ADR-1: Use gqlparser for parsing and validation, and write the executor in-house

- **Context**: writing GraphQL syntax parsing and validation in-house (about 27 rules in chapter 5 of the spec. OverlappingFieldsCanBeMerged in particular is hard, and has many performance traps) would be large and error-prone. Execution, on the other hand, is the center of this project's value (parallel execution, the same DI and validation as REST, deterministic errors, and the DataLoader scheduler), and existing executors do not fit this. The dependency policy (CLAUDE.md §12) allows `github.com/vektah/gqlparser/v2` only for `graphql/`.
- **Decision**: use gqlparser for the parser (`parser`, with a token limit: `ParseQueryWithTokenLimit`), the AST (`ast`), schema loading and validation (`gqlparser.LoadSchema`, with the prelude prepended), query validation (`validator.ValidateWithRules` and `rules`), and the error type (`gqlerror`, used only internally. Errors go out in our own shape). Variable and argument coercion, the executor, introspection, and SDL output are written in-house.
- **Options considered**:

| Option | Evaluation |
|---|---|
| **gqlparser + in-house executor** (chosen) | A proven implementation used by gqlgen, which includes graphql-js's validation tests. The only runtime dependency outside the standard library is `github.com/agnivade/levenshtein` (for "Did you mean" suggestions. MIT). Because it has no executor of its own, this project can design its execution model freely |
| gqlgen | Schema-first code generation. Does not fit the code-first approach with the same types as REST. Its dependencies are also large |
| graphql-go/graphql | A port of graphql-js that includes an executor. Its API builds types as runtime objects, and its execution model (parallelism, DI, error order) does not fit. If the executor is not used, there is no benefit |
| graph-gophers/graphql-go | Schema-first. Maps resolver methods by reflection. Does not fit code-first |
| Everything in-house | No dependency, but the effort for the validation rules and their compatibility tests is large. Kept as an option if gqlparser ever needs to be replaced |

- **Consequences**:
  - Add `github.com/vektah/gqlparser/v2` to `go.mod` (P10-02). The version is **the latest one that has been public for 14 days or more at the time it is added** (v2.5.64 as of 2026-12-24). `github.com/agnivade/levenshtein` comes in as indirect (depguard checks only direct imports, so this is fine). Test-only dependencies (testify, yaml) are used only by gqlparser's tests and are not part of this module's build.
  - gqlparser types are not exposed in the public API (so that it can be replaced). Only `graphql/internal/model` and `graphql/internal/exec` import it.
  - gqlparser's global rule table is not used (§8.4.3). gqlparser's `VariableValues`, `ast.Value.Value`, and `ArgumentMap` are not used (§8.4.4. They have places that panic, and their messages and value domain do not match).
  - `@defer` in gqlparser's prelude passes validation, so the executor ignores it (§8.1).
  - Update policy: as the dependency policy says, only versions that have been public for 14 days or more are used, and each update is recorded in the decision log. Changes in validation messages are detected by golden tests.
  - Add to `NOTICE` the dependency libraries (gqlparser and levenshtein, both MIT), and the specifications and implementations whose behavior was referenced (graphql-js, graphql-ws, graphql-sse, and graphql-multipart-request-spec, all MIT) (P10-02 / P10-09).

### 8.9 Compatibility (candidates for `docs/compat.md`)

FastAPI itself has no GraphQL, so the only compatibility target is the Strawberry example in `how-to/graphql.md`.

- **Reproduced**: the response of `POST /graphql` in tutorial001 (200 and `data`), and the GET and POST of `/graphql` in `/openapi.json` (operationId, summary, description, and the 404 response). Verified with golden files in `compat/` (P10-08).
- **Intentional differences** (recorded):
  1. Strawberry has no dependency injection (it reads the request through `info.context`). This project uses the same DI and constraint tags as REST.
  2. The key order of the response is `errors` → `data` (same as graphql-js v16. Strawberry and graphql-core use `data` → `errors`).
  3. GraphQL over HTTP follows the 2024 edition rules (the 422 / 294 of the current working draft are not used. G-5).
  4. In the messages for failed variable coercion, values are shown as compact JSON, not with graphql-js's `inspect`. But they are truncated the same way as graphql-js's `inspect` (strings at 100 bytes, lists and objects after the first 10 items, nesting deeper than 3 levels as `[Array]` / `[Object]`, and the whole thing cut at 512 bytes). There are at most 50 errors, and each repeats the value. Without truncation, a 1 MB variable would become a 50 MB response. Client names quoted in messages (unknown field names, enum values, path keys) are also cut at 100 bytes.
  5. A format error in a custom scalar (such as `DateTime`) is not a request error even when it is in a variable. It is a `BAD_USER_INPUT` on the field (so that pydantic's `detail` can be included. The spec requires a request error).
  6. `@defer` is ignored and the operation runs normally (it is also not listed in the `directives` of introspection).
  7. `errors` are in the pre-order of result positions (graphql-js uses the order of occurrence).
  8. Unknown errors are masked by default (Strawberry and graphql-js output `str(e)`).
  9. If a function-scope cleanup fails in an operation with one HTTP result, the exception layer produces the response (for example a 500), as in REST, and it does not take the GraphQL shape.
  10. For a dependency shared by parallel resolvers, the cleanup order is the reverse of the resolution order, and it can change from run to run.
  11. In output, a nil slice becomes `[]` (`[T!]!`).

### 8.10 Task breakdown

#### 8.10.1 Sections each task reads

| Task | Sections to read |
|---|---|
| P10-02 Schema builder | §8.2.2, §8.2.5, §8.2.7, all of §8.3, §8.7, §8.8 |
| P10-03 Resolver registration | §8.2.3, §8.2.4, §8.2.6, §8.2.7, §8.3.10 |
| P10-04 Executor | §8.4 (for §8.4.10, only the `running` accounting of the scheduler), §8.2.8, §8.2.10 |
| P10-11 (new) core bridge | §8.5.1 to §8.5.4, `api.md` §5.2.1 to §5.2.6, layout.md §2.4 |
| P10-05 DI and validation integration | all of §8.5, §8.2.6, §8.4.4, §8.4.8 |
| P10-06 DataLoader | §8.2.9, §8.4.5, §8.4.10 |
| P10-07 Introspection, GraphiQL, SDL | §8.4.12, §8.6.7, §8.6.9 |
| P10-08 HTTP transport | §8.2.11, §8.4.1 to §8.4.3, §8.4.11, §8.6.1 to §8.6.4, §8.6.8, §8.9 |
| P10-09 Subscriptions | §8.4.9, §8.5.4, §8.6.5, §8.6.6 |
| P10-10 Telemetry, samples, benchmarks | §8.6.10, §8.4.5, §8.9 |

#### 8.10.2 Inconsistencies, gaps, and proposed fixes (`docs/plan/tasks-P10.md`)

1. **There is no task for the core bridge.** P10-05 cannot be done on the graphql side alone. It needs changes in core, `internal/depgraph`, `internal/params`, and `tools/facadegen` (the table in §8.5.2). Because it is the foundation of DI concurrency, its risk class is R2. Add a new task **P10-11** (agent: `impl`, deps: P10-01, P3-09, P9-05, R2 review), and add P10-11 to the deps of P10-05. P10-11 can proceed in parallel with P10-02 to P10-04 (it touches only core).
2. **P10-08 does not have P10-05 in its deps.** Mount attaches ExtInputs to routes and runs resolvers with DI, so it must come after P10-05 (deps of P10-08: P10-04 → P10-05).
3. **P10-07 does not have P10-08 in its deps.** The GraphiQL and SDL endpoints are served from Mount's routes, so P10-07 must depend on P10-08. (Introspection execution can be written with P10-04 alone, so introspection may be included in P10-04, and P10-07 may then cover goldens for GraphiQL, SDL, and introspection.)
4. **P10-06 depends on the scheduler of P10-04.** The `running` accounting (§8.4.10) is built into the executor in P10-04, and P10-06 writes the Loaders and batch issuing. Add "scheduler accounting for Loaders (quiescence notification)" to the content of P10-04.
5. **A dependency decision is needed before P10-02.** Adding a dependency must be recorded in the decision log beforehand (the rule in CLAUDE.md §12). So the update of D-007 (§8.11.2) is recorded before P10-02 starts. Add to the content of P10-02: "add gqlparser to `go.mod` (the latest version that has been public for 14 days or more)" and "add to `NOTICE`".
6. **The DoD of P10-02** (SDL golden) is a golden the task creates itself, so its standard is weak. Adding to the DoD "the format of §8.3.9" and "round-trip through graphql-core's `print_schema(build_schema(sdl))` gives the same result (uv environment under `compat/`, for development only)" makes it stronger (optional).
7. **State the scope of the DoD of P10-04** (equivalent to the main graphql-js tests). Port the behavior (expected values, not code) of the graphql-js `src/execution/__tests__/` tests for executor, nonnull, lists, abstract, union-interface, directives, variables, mutations, and resolve. Request errors and scalar messages use graphql-js's wording.
8. **There is no place for FastAPI compatibility goldens.** Add to the DoD of P10-08: "create goldens (POST response, openapi.json) from `docs_src/graphql_/tutorial001.py` under `compat/`, and make them match" (the Strawberry version is pinned to one public for 14 days or more. For development only). The first version of the matching `examples/graphql` is made in P10-08 and grown in P10-10.
9. **In the DoD of P10-09**, state a test that checks the protocol table (§8.6.5) row by row with the client in `internal/wsproto`, so that it can be verified in an environment without a graphql-ws client (Node).
10. **`sdl` in P12-02** has no designed mechanism yet for finding the GraphQL schema inside the app (§8.6.9). Add "an in-process request to the `graphql_sdl` route" as the recommended option in the content of P12-02, and decide the design in P12-02.
11. **Document updates**: `api.md` §1.5 (reflect the G-1 result in the constraints of the unified handler: "`HTTPConnection` can be used in GraphQL"), and §2.6 (the graphql policy → refer to this document). The key points of `CLAUDE.md` §8 (no change is needed as is, but if the `graphql.Field[Item]` example is kept, it is consistent with §8.2.4). Item 7 of `architecture.md` §7 ("DataLoader batch window" → "issuing at quiescence and time window"). The 11 items of `docs/compat.md` §8.9. And in `public-docs.md` appendix A.4, change "graphql.md §8 (…)" in GQ-01 to GQ-09 to refer to the detailed sections of this document (§8.2 to §8.6). All of these are tasks for the orchestrator or for docs.

#### 8.10.3 Follow-ups (outside this phase)

Input `@oneOf` (mapping of `UnionN` inputs), a `Base64` scalar (`[]byte`), descriptions and deprecation of enum values, expansion of param models into arguments, user-defined directives, `@defer` / `@stream`, a `NonNull` field option (make `*T` Non-Null), an option for the status of the GraphQL over HTTP working draft (422 / 294), a standalone `http.Handler` that is not mounted, the equivalent of `*fastapi.Response` (a mutation sets a cookie. Strawberry's `info.context["response"]`), and the discovery mechanism of `sdl` in P12-02.

### 8.11 Decisions

#### 8.11.1 Decisions that need user confirmation

| ID | Issue | Recommendation (premise of this document) | Alternative |
|---|---|---|---|
| G-1 | Injection types usable in GraphQL input structs. `api.md` §1.5 also made `HTTPConnection` a Build error | `HTTPConnection` and `SecurityScopes` can be used (needed for a security scheme's `Authenticate(ctx, conn)` and for binding headers and cookies. Over HTTP, `*Request` is injected. Over WebSocket, `*WebSocket` is injected). `*Request`, `*WebSocket`, `*Response`, and `*BackgroundTasks` are Build errors | (a) Forbid all of them as in §1.5 (security schemes could not be used in GraphQL), (b) also allow `*Request` (it would be nil over WebSocket) |
| G-2 | Methods for field resolvers | Register explicitly with `graphql.Method(s, "owner", (*Item).Owner)`. No automatic detection | Automatically expose methods of the form `(ctx) (X, error)`, as in the initial design (a method with side effects could become a query field) |
| G-3 | Default type mapping (names and lists) | Names use REST names converted to camelCase (`full_name` → `fullName`. Disabled with `AutoCamelCase(false)`). `[]T` is `[T!]!`, and nil is `[]` | One reading of the initial design: use json tags as they are (if REST is snake_case, GraphQL is snake_case too), and `[]T` is nullable |
| G-4 | Rule change to place the DI bridge in core | Allow `//fastapi:internal` identifiers only in `core/export*.go` (relax `facadegen` check 3, and revise the layout.md rule "do not place `//fastapi:internal` in core") | (a) Put function variables in an internal package and inject them from core's init (no new public identifiers, but mutable global state that depends on init order), (b) move the solver to `internal/` (a large refactoring) |
| G-5 | Edition of the status rules for GraphQL over HTTP | 2024 edition (validation errors are 400, 200 if `data` is present, and with `application/json` request errors are also 200) | Current working draft (validation errors are 422, and 294 if there are `data` and errors) |

#### 8.11.2 Proposed additions to the decision log

- **Proposed text for updating D-007**: "Parsing of GraphQL and query and schema validation are left to `github.com/vektah/gqlparser/v2` (only inside `graphql/`. No types are exposed in the public API. The version is the latest one that has been public for 14 days or more at the time it is added. As of 2026-12-24, v2.5.64. `github.com/agnivade/levenshtein` as indirect). Variable and argument coercion, the executor, introspection, and SDL output are implemented in-house (decided. P10-01. For the ADR, see `docs/design/graphql.md` §8.8)." Rationale: use a proven implementation for the validation rules. Parallel execution, the same DI and validation as REST, deterministic errors, and the DataLoader scheduler cannot be built without writing them in-house. gqlparser's global rule table and `VariableValues` are not used.
- **D-091 (proposal)**: the public API of GraphQL is as in `docs/design/graphql.md` §8.2 (`graphql.Query` / `Mutation` / `Subscription` / `Field` / `Method` / `MethodArgs`, type registration, `Mount` registers the API routes, `NewRouter`, and the option set). It includes the results of G-1 to G-3.
- **D-092 (proposal)**: the GraphQL execution model. Queries run in parallel with a limit (default 64, counting the intervals in which resolver code runs). Root mutation fields run serially (stopped on a Non-Null failure). `errors` are in the pre-order of results. Unknown errors are masked and reported. DataLoader issues batches at quiescence, plus a 1 ms time window. The default limits are unlimited, and `graphql.SafeLimits()` is opt-in.
- **D-093 (proposal)**: the DI bridge. The core `ExtInputs` / `ExtSession` (`core/export_ext.go`, `//fastapi:internal`) share REST's solver, Build checks, lifespan, and Overrides. Each operation is a request scope. For one HTTP result, cleanups merge into the REST request. For WebSocket and SSE, cleanups run at the end of the operation. It includes the result of G-4 (revision of layout.md).
- **D-094 (proposal)**: GraphQL transports. GraphQL over HTTP follows the 2024 edition rules (G-5). graphql-transport-ws and graphql-sse in distinct connections mode. Multipart upload requires the CSRF-prevention header by default. It produces the same OpenAPI as Strawberry's `GraphQLRouter`.
- **D-095 (proposal)**: add P10-11 (core bridge, R2) to the P10-tasks, and revise the deps of P10-05, P10-07, and P10-08 as in §8.10.2.

---

## Appendix A. Changes from the initial design (Appendix B)

| Initial design | This document | Reason |
|---|---|---|
| Field names: `graphql` tag → `json` tag → lowerCamel | `graphql` tag → REST name (json tag or snake_case) converted to camelCase (G-3) | Even if the REST model is snake_case, the GraphQL convention (camelCase) is used. Same as Strawberry's `auto_camel_case` |
| Pointers and slices are nullable | Pointers are nullable. Slices are `[T!]!` (G-3) | Matches REST's rule that `[]T` is required (`api.md` §4.2) and Strawberry's `list[T]` |
| Field resolvers are methods (automatic) or `Field[Item]` | Registered explicitly with `Field[Src]`, `Method`, and `MethodArgs` (G-2) | Avoids exposing a method with side effects by mistake |
| `graphql.Mount` handles POST/GET, GraphiQL, WebSocket, and SSE | Same. In addition, it registers API routes and produces the same OpenAPI as Strawberry. `NewRouter` is added | Makes the observed results the same as the FastAPI how-to (the Strawberry example) |
| `api.md` §1.5: HTTP-specific injection types (including `HTTPConnection`) are Build errors | `HTTPConnection` and `SecurityScopes` can be used (G-1) | So that security schemes and header / cookie binding work the same as in REST |
| Built-in scalars: `graphql.ID`, DateTime, JSON, Upload | The same four, plus `Void`, `Date`, `Time`, `Duration`, `UUID`, `IPAddress`, `IPNetwork`, `URL`, and scalars of TextMarshaler types | So that the types used by the REST model can also be used as they are in GraphQL |

## Appendix B. Initial design (original CLAUDE.md §8, text moved in PH-09)

The following is the text of the initial design, moved verbatim from `CLAUDE.md` in PH-09 (the headings are the same as §8 of this document, so they are omitted). Sections §8.0 to §8.11 of this document take precedence.

- **Code-first** (Strawberry style). The schema is generated from Go types, and the same model structs as REST are shared.
  ```go
  s := graphql.NewSchema()
  graphql.Query(s, "item", func(ctx context.Context, in struct {
  	ID   int         `arg:"id" ge:"1"`
  	User CurrentUser `depends:""` // same DI as REST
  }) (*Item, error) { /* ... */ })
  graphql.Mutation(s, "createItem", createItem)
  graphql.Subscription(s, "itemAdded", func(ctx context.Context, in Args) (iter.Seq2[*Item, error], error) { /* ... */ })
  graphql.Mount(app, "/graphql", s) // POST/GET, GraphiQL, WebSocket (graphql-transport-ws), SSE
  ```
- **Type mapping**
  - Field names are decided in the order: `graphql` tag → `json` tag → lowerCamel.
  - Pointers and slices are nullable. Value types are Non-Null.
  - `enum` is an enum type. interface / union are expressed as a Go interface plus registration of implementations.
  - Built-in scalars: `graphql.ID`, DateTime, JSON, Upload.
- **Field resolvers**: defined as a method (`func (i *Item) Owner(ctx context.Context) (*User, error)`) or with `graphql.Field[Item](s, "owner", fn)`.
- **Engine**
  - Parsing and validation are left to `github.com/vektah/gqlparser/v2`. SDL is generated from the Go types and loaded.
  - **The executor is implemented in-house.** It handles parallel field resolution, null propagation, and `errors[].path/locations/extensions`.
  - A violation of a constraint tag gives `extensions.code=BAD_USER_INPUT`, with a loc attached.
- **Other features**
  - introspection
  - DataLoader (`graphql.NewLoader[K, V]`)
  - Limits on depth and complexity
  - Conformance to the GraphQL over HTTP spec
  - SDL export (endpoint and CLI)
