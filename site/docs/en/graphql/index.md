# GraphQL

FastAPI Go has a GraphQL server in the `graphql` package. You build the schema from Go types, you write resolvers with the same shape as your REST handlers, and the resolvers use the same models, dependencies, and validation as the rest of your app. This page shows the smallest GraphQL route and maps the rest of this section.

FastAPI itself does not include GraphQL. Its [how-to page on GraphQL](https://fastapi.tiangolo.com/how-to/graphql/) shows an external library, Strawberry, mounted as a router. The `graphql` package follows the same approach (code first, mounted like a router), so that page maps onto this one. See [Strawberry and the FastAPI how-to](#strawberry-and-the-fastapi-how-to) for the table.

## Create the schema { #create-the-schema }

A Go struct is an object type. The `json` tags name the fields, the same way they name the fields of a REST response:

{* examples/graphql/main.go region[schema] *}

`graphql.Query` registers a query field. Its resolver is a function `func(ctx context.Context, in In) (Out, error)`, the shape of a REST handler. This one takes no input, so `In` is `struct{}`. `User` is the output, so the schema gets a type `User` and a field `user: User!`.

## Mount it { #mount-it }

`graphql.NewRouter` returns a `fastapi.APIRouter` that serves the schema. Include it with a prefix, the way you include any router:

{* examples/graphql/main.go region[app] *}

The router has a GET route, a POST route, and a WebSocket route at `/graphql`. The two HTTP routes are API routes: they appear in the OpenAPI document and they use the middleware and the exception handlers of your app. See [GraphQL with REST](with-rest.md).

## Run it { #run-it }

{* examples/graphql/main.go region[main] *}

The `if` at the top starts the fuller bookshop of the next pages when `GRAPHQL_EXAMPLE=full` is set. Without it, the program serves the schema above. Start the program and send a query with `curl`:

```sh
go run ./examples/graphql --port 8000

curl -X POST localhost:8000/graphql \
     -H 'Content-Type: application/json' \
     -d '{"query": "{ user { name, age } }"}'
```

{* compat/testdata/golden/graphql/001/responses.json case[query] *}

The client chooses the fields. Ask for one, and you get one:

{* compat/testdata/golden/graphql/001/responses.json case[query-one-field] *}

You can also send a query with `GET`:

{* compat/testdata/golden/graphql/001/responses.json case[get-query] *}

And you can ask for `__typename`, the name of the type of an object:

{* compat/testdata/golden/graphql/001/responses.json case[typename] *}

Open `http://localhost:8000/graphql` in a browser and you get GraphiQL, an interactive page for writing queries. See [GraphiQL and SDL](graphiql-and-sdl.md).

/// danger | Before you deploy
The defaults match Strawberry and graphql-js: introspection and GraphiQL are on, and there are no limits on the size of a query. For a public API, turn introspection and GraphiQL off, set `graphql.SafeLimits()` and `fastapi.SafeLimits()`, and authenticate WebSocket connections in `OnConnect`. See [Query Limits and Production Settings](limits.md).
///

## What the section covers { #what-the-section-covers }

The pages build on one bookshop example, `examples/graphql/full.go`, which you run with `GRAPHQL_EXAMPLE=full`:

```sh
GRAPHQL_EXAMPLE=full go run ./examples/graphql --port 8000
```

| Page | What it shows |
|---|---|
| [Schema](schema.md) | How Go types become GraphQL types, names, nullability, enums, unions, and interfaces. |
| [Resolvers](resolvers.md) | `Query`, `Mutation`, field resolvers, arguments, and errors. |
| [Dependencies and Validation](dependencies-and-validation.md) | The same providers and constraint tags as REST, and the `BAD_USER_INPUT` error. |
| [DataLoader](dataloader.md) | One batched call instead of N+1 queries. |
| [Subscriptions](subscriptions.md) | `iter.Seq2` resolvers over WebSocket and Server-Sent Events. |
| [GraphiQL and SDL](graphiql-and-sdl.md) | The browser IDE, introspection, and exporting the schema. |
| [Query Limits and Production Settings](limits.md) | Depth, complexity, token, and connection limits. |
| [GraphQL with REST](with-rest.md) | One App, shared handlers, OpenAPI, tests, and telemetry. |

## Strawberry and the FastAPI how-to { #strawberry-and-the-fastapi-how-to }

The package documentation lists the same correspondence. The names on the left are in `graphql` unless they say otherwise:

| Strawberry | FastAPI Go |
|---|---|
| `@strawberry.type class User` | A Go struct. The `json` tags name the fields. |
| `strawberry.Schema(query=Query)` | `graphql.NewSchema()` |
| `@strawberry.field` on `Query` | `graphql.Query(s, "user", fn)` |
| `@strawberry.mutation` | `graphql.Mutation` |
| `@strawberry.subscription` (an async generator) | `graphql.Subscription`, with an `iter.Seq2[T, error]` |
| `@strawberry.field` on a type (a resolver method) | `graphql.Field`, `graphql.Method`, or `graphql.MethodArgs` |
| `@strawberry.input` | A struct used as an argument, or `graphql.Input` to name it |
| `@strawberry.enum` | A type that implements `schema.Enum` |
| `strawberry.scalar` | `graphql.Scalar` |
| `strawberry.union`, `@strawberry.interface` | `graphql.Union`, `graphql.Interface`, `graphql.Member` |
| `strawberry.ID` | `graphql.ID` |
| `StrawberryConfig(auto_camel_case=...)` | `graphql.AutoCamelCase` |
| `GraphQLRouter(schema)` and `include_router` | `graphql.NewRouter(s)` with `IncludeRouter`, or `graphql.Mount(app, path, s)` |
| `graphql_ide="graphiql"` | On by default. `graphql.GraphiQL(false)` turns it off. |
| `allow_queries_via_get` | `graphql.AllowGET` |
| `strawberry export-schema` | `graphql.SDLEndpoint(true)`, `(*graphql.Schema).SDL`, or `fastapi-go sdl` |
| `strawberry.dataloader.DataLoader` | `graphql.NewLoader`, provided once for each operation |
| `permission_classes`, `Depends` in a router | `depends:""` fields and `graphql.Dependencies` |
| `MaskErrors` | `graphql.MaskErrors` |
| `QueryDepthLimiter`, `MaxTokensLimiter` | `graphql.MaxDepth`, `graphql.MaxComplexity`, `graphql.MaxTokens`, `graphql.SafeLimits` |

For the API of the package, see [pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/graphql).

## What is not included { #what-is-not-included }

- Schema-first development (generating Go from SDL) and code generation.
- `@defer` and `@stream`. A query that uses `@defer` is accepted and runs as if the directive were not there.
- Custom directives, `@oneOf` input objects, Apollo Federation, and persisted documents that restrict which queries run. Automatic persisted queries (APQ) are available.
- Input unions. GraphQL has none.
- The old `subscriptions-transport-ws` protocol and the single connection mode of graphql-sse.

## Differences from Strawberry { #differences-from-strawberry }

Because FastAPI has no GraphQL of its own, the comparison is with the Strawberry example of its how-to page and with the reference implementation of GraphQL, graphql-js. The behavior that you can see from a client differs in these places:

* **Dependency injection and validation.** Strawberry has no dependency injection of its own, and you read the request from `info.context`. Here resolvers use the same providers, `depends:""` fields, and constraint tags as REST handlers.
* **The order of keys in a response.** An error response has `errors` before `data`, as in graphql-js. Strawberry and graphql-core write `data` first.
* **Status codes.** The server follows the 2024 version of GraphQL over HTTP. A client that accepts `application/graphql-response+json` gets `400` for a request that could not be executed, and a client that accepts only `application/json` gets `200` with `errors`. The newer draft, with `422` and `294`, is not used.
* **Variable errors.** A value that fails conversion is shown as compact JSON, not in the graphql-js notation, and long values are cut the way graphql-js cuts them.
* **Custom scalars.** A badly formatted `DateTime` is an error of the field with the code `BAD_USER_INPUT`, even when it came from a variable. The specification asks for a request error. The field error can carry the same `detail` as a REST `422`.
* **`@defer`.** It is ignored, and it is not listed in introspection.
* **Order of errors.** `errors` follows the position in the result, from the first field to the last. graphql-js lists them in the order in which they happened.
* **Unknown errors are masked.** An error that is not a `*graphql.Error` or an `HTTPException` is answered as `Internal Server Error` and reported to the server. Strawberry and graphql-js send the text of the error. `graphql.MaskErrors(false)` shows it, and debug mode shows it by default.
* **Cleanup that fails.** If the cleanup of a provider with function scope fails during an HTTP request, the answer is the REST answer (for example `500`), not a GraphQL response.
* **Shared dependencies in parallel resolvers.** Resolvers of one operation can run at the same time, and the cleanups of the dependencies that they share run in the reverse order of when they finished resolving, which can change from run to run. Only `data` and `errors` are deterministic.
* **Empty lists.** A `nil` slice in the output is `[]`, and the field has the type `[T!]!`. Use a pointer to a slice to get `null`.

The differences are also recorded, with their reasons, in the [compatibility notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese).
