# GraphiQL and SDL

Three features let a developer, or a tool, learn what a GraphQL API offers: GraphiQL, an interactive page for writing queries, introspection, the part of the protocol that answers questions about the schema, and the SDL, the schema as text. All three are useful in development and all three show your whole schema, so this page also shows how to turn them off.

## GraphiQL { #graphiql }

GraphiQL is on by default. Open the path of the mount in a browser (`http://localhost:8000/graphql` in the example) and you get the page, with a documentation explorer and an editor that completes field names from the schema.

The server returns the page when a `GET` has no `query` and the `Accept` header asks for `text/html`. Any other `GET` is a query, as before. The page itself contains nothing from the request. It works out the URL of the server from the address in the browser, so it works behind a proxy and under a path prefix. For subscriptions it uses a WebSocket on the same path, and the query and mutation tabs use HTTP.

`graphql.GraphiQL(false)` turns the page off. The mount then answers such a `GET` with `400` (`Missing query`), or with `404` if you turned off queries over `GET` with `graphql.AllowGET(false)`.

/// danger | Turn GraphiQL off in production
GraphiQL is a tool for developers. It is on by default, as in Strawberry, so that the first query takes no setup. A public API should not serve it. Turning introspection off (below) turns the page off too, unless you pass `graphql.GraphiQL(true)`.
///

### Where the page loads from { #where-the-page-loads-from }

The page loads GraphiQL 3.9.0 and React 18.3.1 from the jsdelivr CDN. The addresses contain the exact versions, and every file has a Subresource Integrity hash, so the browser refuses a file that was changed.

- If your site cannot load from a CDN, host the files yourself and give the addresses to `graphql.GraphiQLAssets(jsURL, cssURL)`. The addresses must be `http(s)` or relative paths. Any other scheme (`javascript:`, `data:`) is replaced with a value that loads nothing.
- The files that you name are loaded **without** an integrity hash, because their content is not known to the server. Serve them from a place that you trust.
- React and ReactDOM are still loaded from the CDN. `GraphiQLAssets` replaces only the GraphiQL script and style sheet.
- The page is answered with `X-Frame-Options: DENY` and `Content-Security-Policy: frame-ancestors 'none'`, so it cannot be put in a frame. No other policy is added.

If your site sets a strict `Content-Security-Policy` for every page (`script-src 'self'`, for example), GraphiQL shows "GraphiQL could not be loaded". The page needs scripts and styles from `cdn.jsdelivr.net`, an inline script, and the inline styles that GraphiQL writes. Take the path of the GraphQL mount out of that policy, or host the files and give the path a policy of its own.

GraphiQL 3.x does not support the graphql-sse protocol. If you turn the WebSocket transport off, the page can run queries and mutations, but not subscriptions.

## Introspection { #introspection }

Introspection is the part of GraphQL in which a client asks for the schema with the fields `__schema` and `__type`. Tools such as GraphiQL, code generators, and editors use it. It is on by default.

`graphql.Introspection(false)` turns it off. A query that asks for `__schema` or `__type` is then a request error, with the same wording as graphql-js:

```json
{
  "errors": [
    {
      "message": "GraphQL introspection has been disabled, but the requested query contained the field \"__schema\".",
      "locations": [{"line": 1, "column": 3}],
      "extensions": {"code": "GRAPHQL_VALIDATION_FAILED"}
    }
  ]
}
```

`__typename` still works, because clients rely on it. Turning introspection off also turns off the GraphiQL page and the SDL route, unless you turn them on explicitly.

/// warning | Introspection off does not hide every name
When a query has a field that does not exist, the error suggests names that are close: `Cannot query field "bookz" on type "Query". Did you mean "books"?`. A client can use these suggestions to find the names of fields and types one at a time, even with introspection off. Turning introspection off removes the convenient way to read the schema. It does not make the schema secret. Do not rely on it to hide a field: check access in the resolver.
///

While introspection is on, the fields `__schema` and `__type` are outside `MaxDepth`, so a query can ask for the whole schema. If you set `MaxComplexity`, every root introspection field costs as much as the number of types in the schema, so repeating it with aliases is stopped by the limit. Without `MaxComplexity`, nothing is counted. See [Query Limits and Production Settings](limits.md).

## The SDL { #the-sdl }

SDL (Schema Definition Language) is the text form of the schema. Tools use it for code generation and for reviews of a change to the schema. The format is the one that `printSchema` of graphql-js writes: two-space indentation, one blank line between types, and descriptions in `"""` blocks. This is the SDL of the bookshop example:

```graphql
type Query {
  books(first: Int! = 10): [Book!]!
  book(id: Int!): Book
}

type Book {
  id: Int!
  title: String!
  price: Float!
  author: Author
}

type Author {
  id: Int!
  name: String!
}

type Mutation {
  addBook(input: NewBookInput!): Book!
}

input NewBookInput {
  title: String!
  price: Float!
  authorId: Int!
}

type Subscription {
  bookAdded: Book!
}
```

The order is fixed. The types that `Query` reaches come first, found by a depth-first walk from `Query` (the type `Query` itself is the first). The types that only `Mutation` reaches follow, then those that only `Subscription` reaches. Fields keep the order of the struct, and the resolvers that you added follow, in the order of registration.

There are three ways to get it:

| How | Use |
|---|---|
| `(*graphql.Schema).SDL()` | From code or a test. It builds the schema and returns the text and an error. |
| `graphql.SDLEndpoint(true)` | A route, `GET <path>/schema.graphql`, that answers `text/plain`. |
| `fastapi-go sdl` | A command that writes the SDL of your app without starting a server. |

The example turns the route on in its mount:

{* examples/graphql/full.go region[full-app] hl[6] *}

```sh
curl localhost:8000/graphql/schema.graphql
```

The route is off by default. It is not in the OpenAPI document, its name is `graphql_sdl`, and it takes the `graphql.RouteOptions`, so you can require a login with `fastapi.Dependencies(...)`. It answers `404` while introspection is off, because the SDL shows the same information.

### The command { #the-command }

`fastapi-go sdl` starts your program in an export mode, writes the SDL to standard output, or to a file with `-o`, and exits. It needs no open port, and `--schema` picks one mount when the program has several. The design is in the [CLI design notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/cli.md) (Japanese).

The export works while introspection is off and the route is off, so a pipeline can export a schema from an application that a client cannot introspect. To keep this from becoming a way around `graphql.Introspection(false)`, the program refuses the export flag unless the command set a marker in its environment. Starting the binary with the flag, for example with `docker run IMAGE --fastapi-go-export=sdl`, writes no schema to standard output (it prints an error on standard error), starts no server, and exits with status 2. Whoever controls the environment of the process, or has the binary itself, can still export: the marker keeps the flag from being a way around `Introspection(false)` through the command line alone, and it is not a defense against someone with that much control over the process.

The SDL describes types, fields, and arguments. It does not carry the constraint tags (`ge`, `max_length`), so write a `description` tag if a client needs to know a limit.

## What to turn off for production { #what-to-turn-off-for-production }

For a public API, the combination is:

- `graphql.Introspection(false)`. It also turns GraphiQL and the SDL route off.
- `graphql.SafeLimits()`, and `fastapi.SafeLimits()` for the size of a body.
- `graphql.MaskErrors` at its default, so that the text of internal errors does not leave the server.

The reasons are in [Query Limits and Production Settings](limits.md). Use the same schema for an internal mount with introspection on, if your tools need it: one schema can be mounted at several paths with different options.
