# GraphQL with REST

GraphQL in FastAPI Go is not a separate server. It is a set of routes on your App, so it shares the dependencies, the middleware, the validation, and the OpenAPI document with the REST routes next to it. This page shows how the mount works, how one handler can serve REST and GraphQL, how to test it, and how to observe it.

## Mount the schema { #mount-the-schema }

There are two ways to add a schema to an App. You have seen the first one:

- `graphql.NewRouter(s, opts...)` returns a `fastapi.APIRouter` with the schema mounted at the empty path. Include it with a prefix, as you include any router. This is what Strawberry's `GraphQLRouter` plus `include_router` does.
- `graphql.Mount(r, path, s, opts...)` mounts the schema at `path` on `r`, which is an App or a router.

{* examples/graphql/main.go region[app] *}

`graphql.Mount` is not `(*fastapi.App).Mount`. The App's `Mount` hands a path to another `http.Handler` and does not look inside it. `graphql.Mount` registers **API routes**, so the usual rules of routes apply to them: they are in the OpenAPI document, and they use the middleware, the exception handlers, and the dependency overrides of the App. The routes are:

| Route | Used for |
|---|---|
| `GET path` | Queries over `GET`, and the GraphiQL page. |
| `POST path` | JSON requests, `application/graphql`, multipart uploads, and graphql-sse. |
| `WebSocket path` | graphql-transport-ws, when `graphql.WebSocketTransport` is on (the default). |
| `GET path/schema.graphql` | The SDL, when `graphql.SDLEndpoint(true)`. It is not in OpenAPI. |

You can call `graphql.Mount` before you register the fields of the schema. The schema is built when the App is built, and the App reports every definition error of the schema and of the dependencies together. One schema can be mounted several times, with different options, for example for a public path and an internal one.

### In the OpenAPI document { #in-the-openapi-document }

The GET and POST routes appear in `/openapi.json`, with the same operation ids, summaries, and descriptions as the router of Strawberry. The golden file below was recorded from a FastAPI application that uses Strawberry, and the output of FastAPI Go is the same:

{* compat/testdata/golden/graphql/001/openapi.json path[$.paths./graphql] *}

### Options for the routes { #options-for-the-routes }

`graphql.RouteOptions(...)` passes the options of a route to the GET, POST, and SDL routes: `fastapi.Tags`, `fastapi.Dependencies`, `fastapi.MaxBodySize`, and the others. A dependency that you give this way runs before the GraphQL request is read, like the dependency of any route, and a failure answers with the REST error (a `401`, for example), not a GraphQL error.

/// danger | RouteOptions do not reach the WebSocket route
The WebSocket route takes none of the route options. A login that a dependency in `RouteOptions` requires is not required over a WebSocket. See [Subscriptions](subscriptions.md#authenticate-the-connection) for `OnConnect`, the place to authenticate a WebSocket.
///

## One set of handlers, three protocols { #one-set-of-handlers-three-protocols }

A GraphQL resolver, a REST handler, and a gRPC method have the same shape: `func(ctx context.Context, in In) (Out, error)`. So one function can serve all three, and the input and output structs, the dependencies, the constraint tags, and the errors are shared. The `unified` example does it. The models carry one tag for each protocol:

{* examples/unified/main.go region[models] hl[2,4,8] *}

The `json` tag names the field in REST and in GraphQL, `pb` gives the field number for gRPC, and the constraint tags (`gt`, `min_length`) are checked in every protocol. The input struct of a handler declares where each value comes from:

{* examples/unified/main.go region[get-item] hl[2:4] *}

`ItemID` is a path parameter in REST, field 1 of the request message in gRPC, and the argument `itemId` in GraphQL. The name of the GraphQL argument comes from the REST name (`item_id`) in camel case. Use an `arg:"..."` tag to choose another name. The providers (`*DB`, `CurrentUser`) are the same, so a REST request, a gRPC call, and a GraphQL operation each open a database session and close it with the same cleanup.

Registering the same function three times is one line for each protocol:

{* examples/unified/main.go region[register-rest,register-grpc,register-graphql] hl[4,9,16,25] *}

A few rules keep a handler portable:

- Return a pointer to a struct (`*Item`). It is nullable in GraphQL and a message in gRPC. REST documents a pointer as the plain type.
- Do not ask for a `*fastapi.Request`, `*fastapi.Response`, or `*fastapi.BackgroundTasks`. They belong to HTTP. A handler that asks for them cannot be registered as a resolver or a method, and the build says so. `fastapi.HTTPConnection` is accepted by both.
- A field that has only an `arg` tag is for GraphQL. REST does not read it, so using it in a REST route is a build error. Give a field both tags (`query:"limit" arg:"limit"`) to share it.
- A security scheme such as `OAuth2PasswordBearer` reads the `Authorization` header of a REST request and of a GraphQL request, and the metadata of a gRPC call. A missing token is a `401` in REST and the error `UNAUTHENTICATED` of the field in GraphQL.

The fields that only GraphQL has, such as `Item.supplier`, are field resolvers on the same type. See [Resolvers](resolvers.md#field-resolvers). For the gRPC half of this example, see [Unified handlers](../grpc/unified-handlers.md).

## Test it { #test-it }

The schema has no `Execute` method that you can call alone, because the resolvers need the dependencies of the App. You test through the App, with the test client, and send a `POST` to the path:

{* examples/graphql/main_test.go region[test-query] hl[3,4,5,6] *}

`fastapitest.New` builds the App, so it also reports definition errors in the schema. Use `fastapi.Override` to replace a provider in a test, as you do for a REST route. For a subscription test, see [Subscriptions](subscriptions.md#over-a-websocket).

## Telemetry { #telemetry }

If the App has `fastapi.Telemetry(...)`, a GraphQL operation is a span below the HTTP request span of `POST /graphql`. The span is named after the type and the name of the operation (`query Books`), and the parsing and the validation of a document that was not in the cache are spans below it. The design is in the [telemetry design notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/telemetry.md) (Japanese).

{* examples/graphql/full.go region[full-telemetry] *}

- `graphql.TraceFields(true)` adds a span for each call of a resolver, named after its coordinate (`Query.books`, `Book.author`). A field that only reads a struct member has no span, because it runs none of your code. A list of 1000 items that have a resolver makes 1000 spans, so turn this on to look into a slow operation, not for good.
- The text of the query is not exported, because a literal in it can hold a secret. It is only set as the attribute `graphql.document` with `telemetry.GraphQLDocument(true)`. The values of variables and arguments are not set as span attributes or written to the logs. They can still reach telemetry in two places that work as in REST: the input of a validation error is in the error data that the instrumentation receives (the logs only count the errors), and the message of a failing provider is recorded in the `exception.message` of the span, so keep secrets out of the messages of your errors.
- An error that you return as a `*graphql.Error`, or as an `HTTPException` below `500`, is an answer, not a failure, and does not mark the span. A panic, a failing provider, and a `5xx` do. A validation error of an argument is recorded as a validation failure, the same as a `422` in REST. This classification looks at the error before `graphql.WithErrorPresenter` changes it, so to make a domain error an answer, return a `*graphql.Error` from the resolver.
