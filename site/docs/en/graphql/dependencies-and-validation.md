# Dependencies and Validation

A resolver uses the same dependency injection and the same validation as a REST handler. The providers that you registered for your routes work in GraphQL as they are, and a constraint tag on an argument is checked by the same code that checks a REST parameter. This page shows how a resolver asks for dependencies, how the errors look, and where GraphQL differs from REST.

## Ask for a dependency { #ask-for-a-dependency }

Declare a field with the `depends` tag in the input struct of the resolver, the way you do in a REST handler. The field's type tells the framework which provider to run:

{* examples/graphql/full.go region[full-add-book] hl[4,5] *}

`CurrentUser` and `*Session` are values that providers return. The providers are registered on the App with `fastapi.Provide`, or with `fastapi.ProvideWithCleanup` for one that needs a cleanup (the session), and the REST routes of the same App can use them too.

Here is the provider of the session. It opens a session, and it returns a cleanup function that closes it:

{* examples/graphql/full.go region[full-session] *}

And this is the user of the request, read from a header:

{* examples/graphql/full.go region[full-current-user] *}

A provider is not special in GraphQL. The framework follows the types, runs the providers in the order of the graph, and passes the results. Overrides, lifespan dependencies, and `ProvideMaxConcurrency` apply as they do in REST.

## What an operation is { #what-an-operation-is }

For a provider, one GraphQL **operation** is one request. Its providers run once for the whole operation, and the result is shared by every resolver in it. In the example, `{ books { title author { name } } }` has many resolvers, and the session is opened once and closed once.

With a batch (`graphql.Batching`), each operation of the batch has its own session. Over a WebSocket, a subscription is an operation that keeps its session open until it ends.

The cleanup runs after the operation, in the reverse order of when the dependencies were resolved, so a dependency is cleaned up after the ones that used it:

| Transport | Function scope | Request scope |
|---|---|---|
| A query or a mutation over HTTP | Before the response is written | After the response is written |
| A WebSocket operation | After the result is made, before `next` | After `complete` is sent |
| A server-sent events operation | After the last event, before `complete` | After `complete` is sent |

If a cleanup with function scope fails during an HTTP request, the answer is the REST answer (for example a `500` with a JSON `detail`), not a GraphQL response.

## What a resolver can ask for { #what-a-resolver-can-ask-for }

The input struct of a resolver can have:

- `depends` and `security` fields, for providers and security schemes.
- `header` and `cookie` fields. They are read from the HTTP request (the handshake request, for a WebSocket), and they are validated like REST parameters.
- A `fastapi.HTTPConnection`. It is the `*fastapi.Request` for HTTP and the `*fastapi.WebSocket` for a WebSocket.
- `fastapi.SecurityScopes`.

Neither a resolver nor a provider that it uses can ask for a `*fastapi.Request`, a `*fastapi.WebSocket`, a `*fastapi.Response`, or `*fastapi.BackgroundTasks`, because they belong to one transport. Use `fastapi.HTTPConnection` instead. A provider also cannot have `query`, `body`, `form`, or `file` parameters, or an `arg` tag. It can have `path`, `header`, and `cookie` parameters.

These mistakes are found when the App is built, together with the other problems, such as a provider that is missing. The error names the resolver (`graphql field Query.me`) and the field that caused it, for example `*fastapi.Request is not available in GraphQL; use fastapi.HTTPConnection`.

`graphql.Dependencies(...)` is a field option that adds dependencies for their side effects only, such as an authorization check. They run before the resolver, every time, and give it no value.

## Validation { #validation }

The constraint tags on arguments and on the fields of input objects are the REST tags. A value that breaks one never reaches your resolver. It is an error of the field, with the code `BAD_USER_INPUT`:

```graphql
{ books(first: 500) { id } }
```

The `first` argument has `le:"100"`, so the answer is:

```json
{
  "errors": [
    {
      "message": "args.first: Input should be less than or equal to 100",
      "locations": [{"line": 1, "column": 3}],
      "path": ["books"],
      "extensions": {
        "code": "BAD_USER_INPUT",
        "detail": [
          {
            "type": "less_than_equal",
            "loc": ["args", "first"],
            "msg": "Input should be less than or equal to 100",
            "input": 500,
            "ctx": {"le": 100}
          }
        ]
      }
    }
  ],
  "data": null
}
```

- `extensions.detail` is the `detail` list of a REST `422`. It has the same `type`, `loc`, `msg`, `input`, and `ctx` keys, in the same order, with the same texts. A client can reuse the code that reads REST validation errors.
- The `loc` starts with `args` for an argument, and with `header`, `cookie`, or `path` for the other sources. The names inside are the GraphQL names (`authorId`), and list positions are numbers.
- The `message` is the first problem. When there are more, it ends with `(and N more errors)`. All of them are in `detail`.
- The resolver is not called. The field is `null`, and a non-null field passes the `null` to its parent. Here the whole `data` is `null`, because the field is `[Book!]!`.

An input object reports all the broken fields at once:

```graphql
mutation { addBook(input: {title: "", price: -1, authorId: 0}) { id } }
```

The `detail` list has three entries, with the `loc` values `["args", "input", "title"]`, `["args", "input", "price"]`, and `["args", "input", "authorId"]`, and the `message` ends with `(and 2 more errors)`.

GraphQL checks the types of the values first. A value of the wrong GraphQL type (a string for an `Int`) is a request error, and the resolver and its dependencies do not run. After the types are right, the constraint tags run.

A `Validate()` method on an input type runs too, as in REST. A custom scalar with a bad format, such as a `DateTime` that is not a date, is an error of the field with `BAD_USER_INPUT` (also when it came in a variable).

## Errors from providers { #errors-from-providers }

When a provider returns an error, only the fields that used its value fail. In REST the same error stops the request, but a GraphQL operation reports the problem at the position of each field and goes on with the others. Another field that needs the same provider fails with the same error, and the provider does not run again.

An `HTTPException` from a provider, or from a security scheme, is converted like the one of a resolver. In the example, the provider of `CurrentUser` returns `fastapi.NewHTTPException(401, "Not authenticated")`, so a mutation without the `X-User` header gets:

```json
{
  "errors": [
    {
      "message": "Not authenticated",
      "locations": [{"line": 1, "column": 12}],
      "path": ["addBook"],
      "extensions": {"code": "UNAUTHENTICATED", "status": 401}
    }
  ],
  "data": null
}
```

The HTTP status is `200`. To make the transport answer with `401` itself, put the check in the routes of the mount with `graphql.RouteOptions(fastapi.Dependencies(...))`. The answer is then a REST answer, not a GraphQL one. The option does not apply to a WebSocket. See [Subscriptions](subscriptions.md#authenticate-the-connection).

## Differences from REST { #differences-from-rest }

- A resolver cannot take the `*fastapi.Request` or the other transport types. Use `fastapi.HTTPConnection`.
- A failure of a dependency is the error of a field, not of the whole request.
- The `422` response is not used. The same information is in `extensions.detail`, with the HTTP status `200`.
- A provider cannot ask for a `*fastapi.Response` or `*fastapi.BackgroundTasks`. Use the cleanup of the provider for work that must happen after the operation.
- Resolvers of one operation, and the providers that they share, can run at the same time. See [Resolvers](resolvers.md#how-resolvers-run).
