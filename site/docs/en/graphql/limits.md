# Query Limits and Production Settings

A REST route does a fixed amount of work. A GraphQL query does not: the client decides how deep it goes, how many fields it asks for, and how large the lists are. A small query text can ask for a huge amount of work, so a public GraphQL API needs limits. This page shows the limits, what `graphql.SafeLimits()` sets, and the other settings that you change before you deploy.

/// danger | The defaults are not safe for the internet
Like Strawberry and graphql-js, the defaults have **no limits** on the size, depth, or cost of a query, and they leave introspection, GraphiQL, and WebSocket sizes at their development settings. This is on purpose, so that the behavior matches the packages that people know. For a public API, set the options of the [checklist](#production-checklist).
///

## SafeLimits { #safelimits }

`graphql.SafeLimits()` sets a group of limits that suit a public API. It is an option of the mount, in the same spirit as `fastapi.SafeLimits()` for the request body:

{* examples/graphql/full.go region[full-app] hl[5] *}

| Limit | Default | `SafeLimits()` |
|---|---|---|
| `graphql.MaxTokens(n)` | no limit | 15000 |
| `graphql.MaxDepth(n)` | no limit | 12 |
| `graphql.MaxComplexity(n)` | no limit | 5000 |
| `graphql.DefaultListSize(n)` | 1 | 10 |
| `graphql.MaxOperationsPerConnection(n)` | no limit | 32 |
| `graphql.WebSocketMaxMessageSize(n)` | the limit of the server (16 MiB) | 1 MiB |

An option that you write after `SafeLimits()` replaces its value, and one that you write before it is replaced by it. The numbers are a starting point. Measure the queries that your clients really send, and adjust.

A query that breaks a limit is refused before any resolver runs, so it opens no database session and starts no work. It is a request error with the code `GRAPHQL_VALIDATION_FAILED` (`GRAPHQL_PARSE_FAILED` for the token limit), and the answer has no `data`.

## Tokens { #tokens }

`graphql.MaxTokens(n)` refuses a document that has more than `n` tokens, before it is parsed into a tree. It bounds the work that a hostile query text can cause in the parser.

## Depth { #depth }

`graphql.MaxDepth(n)` refuses a query that nests deeper than `n` levels. A root field is level 1, fragments are expanded, and `__typename` is not counted. With a `MaxDepth(3)`, a type that refers to itself (`node { next { next { id } } }`) is refused when it goes too deep:

```json
{
  "errors": [
    {
      "message": "Query depth 4 exceeds the maximum allowed depth of 3.",
      "extensions": {"code": "GRAPHQL_VALIDATION_FAILED"}
    }
  ]
}
```

## Complexity { #complexity }

Depth does not tell the whole story: a query with one level can ask for the same expensive field a hundred times. `graphql.MaxComplexity(n)` gives each query a cost and refuses one that costs more than `n`:

- A field costs 1, or the value that you give with the `graphql.Cost(n)` option of its resolver.
- The cost of a list field is its own cost plus the cost of its children multiplied by the size of the list.
- The size of the list is the value of the argument that you name with `graphql.ListSizeArg("first")`, after variables are applied. If the argument is missing, the default value of the argument is used if it is an integer, and then `graphql.DefaultListSize` (1 by default, 10 with `SafeLimits()`).
- Fragments are expanded, and `@skip` and `@include` are evaluated with the variables.
- The numbers saturate. A huge `first` value, repeated through several levels, cannot wrap around to a small number.

In the bookshop example, `books(first: 100) { title author { name } }` costs `1 + 100 × (1 + (1 + 1)) = 301`. Twenty of them in one query, with aliases, cost 6020, more than the limit of 5000:

```json
{
  "errors": [
    {
      "message": "Query complexity 6020 exceeds the maximum allowed complexity of 5000.",
      "extensions": {"code": "GRAPHQL_VALIDATION_FAILED"}
    }
  ]
}
```

A list field that has no `ListSizeArg` counts as `DefaultListSize` items. With the default of 1, such a list is cheap on paper whatever it returns. So give the list fields a `first` or `limit` argument and a `ListSizeArg`, and set `DefaultListSize` for the rest.

Introspection fields are not part of the depth and the cost, except that a root `__schema` or `__type` adds the number of types in the schema to the cost, when `MaxComplexity` is set. See [GraphiQL and SDL](graphiql-and-sdl.md).

## The answer to a refused query { #the-answer-to-a-refused-query }

The HTTP status follows the version of GraphQL over HTTP from 2024. A client that sends `Accept: application/graphql-response+json` gets `400` for a request that could not be executed. A client that accepts only `application/json`, which includes `curl` and most older clients, gets `200` with the same `errors`. A request that ran, even one in which every field failed, is always `200`.

## Parallelism { #parallelism }

Resolvers of one operation run at the same time. `graphql.MaxParallelism(n)` limits how many run resolver code at once in one operation (64 by default). A resolver that waits for its children or for a DataLoader gives its place back, so the number counts the code that runs, not the goroutines that exist. `MaxParallelism(1)` runs one resolver at a time, and a loader still batches.

The limit does not set the order in which resolvers start. The data and the errors in the result are the same for any setting. Only the order of the side effects of the resolvers and the providers differs.

The number of tasks of a query is not bounded by `MaxParallelism`, which limits only how many run code at once. A list of items that have resolvers makes one task for each item that the resolver returns. `MaxComplexity` bounds that number only when the estimate of each list matches the real size of the list. A list field without a `ListSizeArg` is counted as `DefaultListSize` items (10 with `SafeLimits()`), so a resolver that returns a million items for it makes a million tasks, and the query still passes the limit. Give every list field that a client can enlarge a `first` or `limit` argument with a `ListSizeArg`, and also limit the size of the list in the resolver.

## Batching { #batching }

`graphql.Batching(n)` lets a client send an array of up to `n` operations in one `POST`. It is off by default, and `SafeLimits()` does not turn it on.

/// warning | The limits apply to each operation of a batch
Every operation of a batch is checked against `MaxDepth`, `MaxComplexity`, and `MaxParallelism` on its own. A batch of `n` operations can therefore cost `n` times the complexity limit, and it can run `n` times the parallelism, in one request. The sessions of all operations are opened before any of them runs. Keep `n` small, or leave batching off.
///

## Sizes of requests { #sizes-of-requests }

The GraphQL limits count tokens and cost. The size of the request body is a limit of the route. Pass options for the routes with `graphql.RouteOptions`:

- `fastapi.SafeLimits()` on the App sets limits for the size of the body, the number of files, and the form fields. See [Request Body Limits](../advanced/request-body-limits.md).
- `graphql.RouteOptions(fastapi.MaxBodySize(n))` limits the body of a GraphQL request only.
- An upload (`multipart/form-data`) is read with the limits of the form. A `map` that sends one file part to two places is refused with `400`, because the file can be read once.
- `graphql.UploadCSRFPrevention` is on by default. A multipart request must carry a header that makes a browser send a preflight request: `GraphQL-Require-Preflight`, `Apollo-Require-Preflight`, or `X-Apollo-Operation-Name`. Otherwise the answer is `400`. A JSON `POST` needs no header.

## Caches { #caches }

A parsed and checked query is cached, for each mount. `graphql.DocumentCacheSize(n)` is the number of documents (1000 by default, and a negative number turns the cache off). A query longer than 64 KiB is not cached, and the cache also has a limit on memory. Equal queries that arrive at the same time are parsed once.

`graphql.APQ(cache)` turns on Apollo's automatic persisted queries. A client sends the SHA-256 of the query, and the server asks for the text once. Over `GET`, the hash alone is enough, so a CDN can cache the response. `graphql.NewAPQMemoryCache(n)` is a cache of at most `n` entries. An entry is not stored for a query longer than 64 KiB.

## Errors and logs { #errors-and-logs }

`graphql.MaskErrors` is on unless the App is in debug mode. The message of an error that is not a `*graphql.Error` or an `HTTPException` is replaced with `Internal Server Error`, and the real error goes to the server's logs. Leave it as it is in production. See [Resolvers](resolvers.md#errors).

For a view into slow operations, turn on `graphql.TraceFields(true)` for a short time. It makes a span for each resolver call, which costs a span for every item of a list. See [GraphQL with REST](with-rest.md#telemetry).

## Production checklist { #production-checklist }

| Setting | Why |
|---|---|
| `graphql.Introspection(false)` | Stops `__schema` and `__type`, and turns GraphiQL and the SDL route off. Names can still leak through the "Did you mean" suggestions of validation errors. |
| `graphql.GraphiQL(false)` | Not needed when introspection is off, but explicit. |
| `graphql.SafeLimits()` | Limits on tokens, depth, complexity, and WebSocket connections. |
| `fastapi.SafeLimits()` | Limits on the size of a body and a form. |
| `graphql.ListSizeArg` on lists, and a `le` on the argument | Keeps the cost of a list honest. |
| `graphql.OnConnect` | Authenticates a WebSocket. `RouteOptions` do not guard it. |
| `graphql.WebSocketAllowedOrigins(...)` | Lists your pages. Never use `"*"` with cookie authentication. |
| `graphql.WebSocketTransport(false)` | When the schema has no subscriptions. |
| `graphql.Batching` left off, or a small `n` | The limits are per operation. |
| `graphql.MaskErrors` at the default | Hides the text of internal errors. |

One schema can be mounted at several paths with different options, so you can have a public mount with all of the above and an internal mount with introspection and GraphiQL on, for your own tools.
