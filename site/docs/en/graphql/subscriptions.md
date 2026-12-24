# Subscriptions

A subscription is a query that stays open. The server sends a new result every time something happens, until the client leaves. In FastAPI Go a subscription resolver returns a Go iterator, and the same schema serves it over WebSocket and over Server-Sent Events.

## Write a subscription { #write-a-subscription }

`graphql.Subscription` registers a field of the root type `Subscription`. The function starts the subscription and returns an `iter.Seq2[Out, error]`, a Go iterator that yields the events:

{* examples/graphql/full.go region[full-subscription] hl[3,5,6] *}

The result type has to be written out as `iter.Seq2[Book, error]`. A function type such as `func(func(Book, error) bool)` is the same iterator, but Go cannot infer the type parameters from it.

Two kinds of `error` have different meanings:

- The `error` that the function returns means that the subscription could not start. The operation fails, as a query would.
- An `error` that the iterator yields ends the stream. The client gets one error message, and then nothing more.

The example's `watch` method is the iterator. It registers a channel, yields every book that a mutation adds, and stops when the client leaves (`ctx.Done()`) or when the consumer stops (`yield` returns `false`):

{* examples/graphql/full.go region[full-watch] hl[15,16,18,19] *}

/// warning | The iterator must watch the context
The framework cancels the context of the operation when the client sends `complete`, disconnects, or the server shuts down. Your iterator has to return when `ctx` ends and when `yield` returns `false`. An iterator that blocks forever keeps its goroutine, and the dependencies of the operation (a database session, for example), alive.
///

Each event runs the selection set of the subscription again, like a new query, in parallel as in a query. The fields of the event can use a DataLoader, and each event has its own batches. The dependencies are resolved once for the whole subscription, and the cleanup runs when the subscription ends.

## Over a WebSocket { #over-a-websocket }

The WebSocket route is on the same path as the HTTP routes, and it speaks the `graphql-transport-ws` protocol. The client must offer that subprotocol. A client that does not is accepted and closed at once with the code `4406`. The older `graphql-ws` subprotocol (the one of `subscriptions-transport-ws`) is not supported.

The test of the example shows an exchange of messages. It sends `connection_init`, subscribes, adds a book with a mutation, and reads the event:

{* examples/graphql/full_test.go region[test-subscription] hl[3,4,8,12,15] *}

The messages on the wire are these (the client sends the lines marked `->`):

```text
-> {"type":"connection_init"}
<- {"type":"connection_ack"}
-> {"id":"1","type":"subscribe","payload":{"query":"subscription { bookAdded { id title } }"}}
<- {"id":"1","type":"next","payload":{"data":{"bookAdded":{"id":5,"title":"Dawn"}}}}
-> {"id":"1","type":"complete"}
```

- A `query` or a `mutation` also works over a WebSocket. It sends one `next` and then `complete`.
- If the query is not valid, the server sends an `error` message with the list of errors, and nothing after it.
- The client ends an operation with `complete`. The server sends no more events for that id, and it cancels the operation.
- Operations with different ids run at the same time on one connection.
- `ping` is answered with `pong`.

The server closes the connection for these protocol errors:

| Code | Reason |
|---|---|
| `4400` | A message that is not valid, or a message that only a server sends. |
| `4401` | A `subscribe` before `connection_ack`. |
| `4403` | `Forbidden`: `OnConnect` returned an error. |
| `4406` | The subprotocol `graphql-transport-ws` was not offered. |
| `4408` | No `connection_init` within `ConnectionInitTimeout` (3 seconds by default). |
| `4409` | A `subscribe` with an id that is already in use. |
| `4429` | A second `connection_init`. |
| `1009` | A message larger than the limit. |

In the test client, `c.WebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols("graphql-transport-ws"))` opens such a connection. See [Testing WebSockets](../advanced/testing-websockets.md).

## Over Server-Sent Events { #over-server-sent-events }

A client that cannot use WebSockets can send the operation with `POST` (or `GET`, for an `EventSource`) and the header `Accept: text/event-stream`. The server answers with a stream, in the "distinct connections mode" of the graphql-sse protocol. One request is one operation:

```sh
curl -N -X POST localhost:8000/graphql \
     -H 'Content-Type: application/json' \
     -H 'Accept: text/event-stream' \
     -d '{"query": "subscription { bookAdded { id title } }"}'
```

Every result is a `next` event. When the operation is over, there is a final `complete` event:

```text
event: next
data: {"data":{"bookAdded":{"id":5,"title":"Dawn"}}}

event: complete
data: 
```

The response has the status `200` and the content type `text/event-stream`. A comment line goes out every 15 seconds, so that proxies keep the connection open. When the client disconnects, the operation is cancelled.

Once the stream has started, every problem is reported inside it. A query with a validation error, a subscription that fails to start, and a failing iterator each get one `next` event with the errors, followed by `complete`. A `400`, `406`, or `415` can only come before the stream starts, for a request that cannot be read. A batch is not supported over SSE.

A subscription that is sent as a plain `POST` with `Accept: application/json`, which cannot stream, is answered with an error and the code `BAD_REQUEST`:

```json
{
  "errors": [
    {
      "message": "Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse).",
      "extensions": {"code": "BAD_REQUEST"}
    }
  ]
}
```

GraphiQL can run subscriptions over WebSocket only. If you turn the WebSocket transport off, the page can still run queries and mutations. See [GraphiQL and SDL](graphiql-and-sdl.md).

## Authenticate the connection { #authenticate-the-connection }

/// danger | `RouteOptions` do not guard the WebSocket
The options that you give to `graphql.RouteOptions(...)`, such as `fastapi.Dependencies(...)`, apply to the GET and POST routes and to the SDL route. They do **not** apply to the WebSocket route. A login that those dependencies require for a query over HTTP is not required for a query, a mutation, or a subscription over a WebSocket. Authenticate the connection in `graphql.OnConnect`, or turn the transport off with `graphql.WebSocketTransport(false)`.
///

`graphql.OnConnect` runs once, when the client sends `connection_init`. It gets the `payload` of the message (the place where a browser client puts a token, because the WebSocket API of a browser cannot set headers) and the connection, from which it can read the handshake headers, the cookies, and the query:

```text
OnConnect(func(ctx context.Context, conn fastapi.HTTPConnection, payload map[string]any) (ack map[string]any, err error)
```

- If it returns an error, the connection is closed with `4403 Forbidden`. The error is logged, and the client does not see it.
- A non-empty `ack` becomes the payload of `connection_ack`.
- The operations of the connection can read the same payload with `graphql.InitPayloadFromContext(ctx)`, and so can the providers that they use. A provider can therefore read the token from the payload and return a `CurrentUser`, in the same way it reads a header for HTTP.
- The time of `OnConnect` is not counted in `ConnectionInitTimeout`. A callback that never returns lasts as long as the connection.

## Check the origin { #check-the-origin }

A browser does not apply the same-origin policy or a CORS preflight to a WebSocket, and it sends the cookies of the user with the handshake. A page of another site could therefore open a connection to your server as the logged-in user and run mutations (cross-site WebSocket hijacking). The HTTP routes are protected against this in other ways: a JSON `POST` needs a preflight, an upload needs a preflight header, and a `GET` cannot run a mutation.

So the WebSocket route checks the `Origin` header of the handshake, before it accepts the connection. A handshake is accepted only if:

- it has no `Origin` header (a client that is not a browser), or
- the host and port of the `Origin` are the host of the request, or
- the `Origin` is listed in `graphql.WebSocketAllowedOrigins`.

Any other handshake is answered with `403`, and `OnConnect` is not called. The example lists its own page:

{* examples/graphql/full.go region[full-app] hl[8] *}

- `graphql.WebSocketAllowedOrigins("https://app.example.com")` adds origins, written as `scheme://host[:port]`. The same origin is always allowed. `"*"` allows every origin, and you should never use it for an API that authenticates with cookies.
- `graphql.WebSocketCheckOrigin(fn)` replaces the check with your function. It also decides about a missing `Origin`.
- Behind a proxy that rewrites the `Host` header, the default check refuses your own pages. List their origins with `graphql.WebSocketAllowedOrigins`.
- `OnConnect` can add a rule of its own with `conn.Headers().Get("origin")`.

/// note | A stricter default than the rest of the framework
The WebSocket routes that you write with `fastapi.WebSocketRoute` accept every origin, as Starlette and uvicorn do. The GraphQL route is the exception, because a GraphQL WebSocket can run mutations. See [Differences from Strawberry](index.md#differences-from-strawberry) and the [record of intentional differences](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese).
///

## Limits of a connection { #limits-of-a-connection }

An open connection costs the server memory and goroutines, so set limits for a public API:

| Option | Default | `SafeLimits()` |
|---|---|---|
| `graphql.MaxOperationsPerConnection(n)` | no limit | 32 |
| `graphql.WebSocketMaxMessageSize(n)` | the limit of the server (16 MiB with `uvicorn.Run`) | 1 MiB |
| `graphql.ConnectionInitTimeout(d)` | 3 seconds | unchanged |
| `graphql.WebSocketWriteTimeout(d)` | 30 seconds | unchanged |

A `subscribe` over the operation limit gets an `error` message for its id with the code `TOO_MANY_OPERATIONS`. The connection stays open, and the client can try again when an operation has completed. The write timeout cuts off a client that reads nothing, and cancels its operations.

The message size limit also applies before `connection_init`, when the client has not authenticated. Without `SafeLimits()`, set `graphql.WebSocketMaxMessageSize` yourself.

## Turn a transport off { #turn-a-transport-off }

`graphql.WebSocketTransport(false)` removes the WebSocket route, and `graphql.SSETransport(false)` makes a request that prefers `text/event-stream` fail with `406`. If your schema has no subscriptions, turn the WebSocket transport off: that removes the route that needs the extra care described above.
