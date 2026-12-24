# Unified Handlers

A handler in FastAPI Go is `func(ctx context.Context, in In) (Out, error)`. The same function can serve a REST route, a gRPC method, and a GraphQL field. This page shows how one set of structs and functions answers on all three protocols, with the same validation, dependencies, and errors.

## One struct, three kinds of tags { #one-struct-three-kinds-of-tags }

Each protocol reads its own tags from the structs. They do not conflict, so one struct can carry all of them. This is the response struct of the example. The `json` tags are for REST, the `pb` tags give the field numbers of the gRPC message, and GraphQL derives the object type from the field names. The constraint tag `gt:"0"` validates the response in every protocol:

{* examples/unified/main.go region[models] hl[2:6,8,14:17] title["main.go"] *}

* The field `Cost` has `pb:"-"`, so it is part of the REST and GraphQL responses but not of the gRPC message.
* The type `Supplier` has no `pb` tags. It is reachable in GraphQL only, as a field of `Item`, so gRPC does not need it.
* There is no tag that is common to the three protocols. Each protocol derives its names in its own way, so the typical field needs two tags.

## One handler, three registrations { #one-handler-three-registrations }

The input of a handler declares a field once, and each protocol reads it through its own tag. The path parameter of the REST route is field 1 of the gRPC request message and the argument of the GraphQL field:

{* examples/unified/main.go region[get-item] hl[2,3,4] title["main.go"] *}

| Protocol | The field `ItemID` is |
|---|---|
| REST | the path parameter `item_id`, from the `path` tag |
| gRPC | field number 1 of the request message, named `item_id`, from the `pb` tag |
| GraphQL | the argument `itemId`, the field name in lower camel case |

The constraint `ge:"1"` and the two dependencies are shared. The handler returns an `HTTPException` for a missing item, and it does not know which protocol called it.

Register the providers once, on the app:

{* examples/unified/main.go region[provide] title["main.go"] *}

Then register the handler for each protocol:

{* examples/unified/main.go region[register-rest] title["main.go"] *}

{* examples/unified/main.go region[register-grpc] title["main.go"] *}

{* examples/unified/main.go region[register-graphql] title["main.go"] *}

`getItem` is passed to `fastapi.Get`, to `grpcx.Unary`, and to `graphql.Query`. The same holds for the other handlers of the example: the list is a REST route, a unary method, and a query. Creating an item is a `POST` route, a unary method, and a mutation. The streaming handler is a JSON Lines route, a server-streaming method, and a subscription.

The registration order of REST routes still matters, as it does without gRPC. In the example, `/items/stream` comes before `/items/{item_id}`.

Serve the app. One port answers all three protocols, and `uvicorn` turns on HTTP/2 because the app serves gRPC:

{* examples/unified/main.go region[main] title["main.go"] *}

```sh
go run ./examples/unified --port 8000
```

Ask for the same item three times. The token `alice-token` is a bearer token that the example accepts:

```sh
curl -H 'Authorization: Bearer alice-token' localhost:8000/items/1
```

```json
{"id":1,"name":"Plumbus","price":9.99,"tags":["home"],"supplier_id":1,"cost":5.0}
```

```sh
curl -X POST localhost:8000/graphql -H 'Authorization: Bearer alice-token' \
    -H 'Content-Type: application/json' -d '{"query": "{ item(itemId: 1) { name } }"}'
```

```json
{"data":{"item":{"name":"Plumbus"}}}
```

```sh
grpcurl -plaintext -H 'authorization: Bearer alice-token' -d '{"item_id": 1}' \
    localhost:8000 items.v1.ItemService/GetItem
```

```json
{
  "id": "1",
  "name": "Plumbus",
  "price": 9.99,
  "tags": [
    "home"
  ],
  "supplier_id": "1"
}
```

The example turns reflection on, so `grpcurl` needs no `.proto` file. The gRPC answer has no `cost`, because that field is `pb:"-"`. The key is `supplier_id` because the `json` tag of the field sets the JSON name of the field in the protobuf descriptor, so `grpcurl` shows the same key as REST.

## The same errors { #the-same-errors }

Because the engine is shared, the same failure gives the equivalent answer in each protocol. The detail of an `HTTPException` becomes the message, and its status selects the code:

| Failure | REST | gRPC | GraphQL |
|---|---|---|---|
| The item does not exist | `404`, `{"detail":"Item not found"}` | `NotFound`, `Item not found` | error `Item not found`, `extensions.code` is `NOT_FOUND` |
| `item_id` is `0` | `422`, a `detail` list with `loc` `["path","item_id"]` | `InvalidArgument`, with a `BadRequest` that names the field `item_id` | error with `extensions.code` `BAD_USER_INPUT` |
| The token is wrong | `401` and the header `WWW-Authenticate: Bearer` | `Unauthenticated`, and the trailer `www-authenticate` | error with `extensions.code` `UNAUTHENTICATED` |
| The user may not write | `403`, `{"detail":"Not enough permissions"}` | `PermissionDenied`, `Not enough permissions` | error with `extensions.code` `FORBIDDEN` |

The messages of the validation errors are the same text in every protocol: `Input should be greater than or equal to 1`. The REST answer for `GET /items/0` is:

```json
{"detail":[{"type":"greater_than_equal","loc":["path","item_id"],"msg":"Input should be greater than or equal to 1","input":"0","ctx":{"ge":1}}]}
```

and the gRPC answer, for `{"item_id": 0}`, is:

```text
ERROR:
  Code: InvalidArgument
  Message: validation error: item_id: Input should be greater than or equal to 1
  Details:
  1)	{
    	  "@type": "type.googleapis.com/google.rpc.BadRequest",
    	  "fieldViolations": [
    	    {
    	      "field": "item_id",
    	      "description": "Input should be greater than or equal to 1",
    	      "reason": "GREATER_THAN_EQUAL"
    	    }
    	  ]
    	}
```

For a missing item, GraphQL answers with the message of the exception, the path of the field, and the code:

```json
{"errors":[{"message":"Item not found","locations":[{"line":1,"column":3}],"path":["item"],"extensions":{"code":"NOT_FOUND","status":404}}],"data":{"item":null}}
```

## Dependencies shared by all protocols { #dependencies-shared-by-all-protocols }

The providers do not know the protocol. The provider of the database session opens one for each request, call, or operation, and its cleanup closes it. The provider of the current user reads the token from the `Authorization` header of a REST request or a GraphQL request, and from the `authorization` metadata of a gRPC call. When the token is missing, the security scheme answers `Not authenticated`, in the form of each protocol:

{* examples/unified/main.go region[dependencies] title["main.go"] *}

A handler asks for them with `depends` fields, like `DB` and `User` in `GetItemIn`. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md) for the rules of gRPC.

## The request body { #the-request-body }

A REST body, a gRPC request message, and a GraphQL input object can be one struct. The field with `pb:"*"` says that its type is the whole request message of gRPC. The REST body and the GraphQL input read the same struct, by their own rules:

{* examples/unified/main.go region[create-item] hl[4] title["main.go"] *}

`NewItem` has constraint tags (`min_length`, `max_length`, `gt`, `ge`), and the same validator checks them in the three protocols.

## What does not carry over { #what-does-not-carry-over }

A function that works on all three protocols follows these rules:

* **`Out` is a pointer to a struct.** REST documents it as the struct. gRPC sends a message, and GraphQL gives a nullable object.
* **Only `HTTPConnection` and `SecurityScopes` are injected.** A handler with `*fastapi.Request`, `*fastapi.Response`, `*fastapi.WebSocket`, or `*fastapi.BackgroundTasks` in its input is a `Build` error when you register it for gRPC or GraphQL. It is fine on a REST route only.
* **The middleware does not run for gRPC.** CORS, `TrustedHost`, `AuthenticationMiddleware`, `MaxBodySize`, and the like apply to REST. GraphQL is served by a route of the app, so they apply to its HTTP requests. For gRPC, they do not. The `Dependencies(...)` of the app and the routers do not run for gRPC either. Authenticate through a provider (a security scheme), as this example does, or through an interceptor. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#authenticate-the-caller).
* **Every public field needs a protocol tag where it matters.** A `pb` tag for gRPC, a `path`, `query`, or `body` tag for REST. A `path`, `query`, or `body` field without `pb` in a gRPC input is a `Build` error, and `pb:"-"` is how you leave it out.
* **Streaming handlers need `iter.Seq2`.** The same sequence works for the JSON Lines route, the server stream, and the subscription.

/// warning | Authentication on the REST routes is not authentication on gRPC
In this example, the security scheme is a provider that the handlers ask for. That is why `getItem` rejects a call without a token on every protocol. If you protected the REST routes only with middleware or with an app-wide `Dependencies(...)`, the gRPC methods would not be protected.
///

## Differences from REST { #differences-from-rest }

* **Missing fields are not errors in gRPC.** proto3 cannot tell a missing scalar from a zero. See [Code-First Services](code-first.md#presence-required-fields-and-defaults).
* **Validation errors have a different shape.** REST answers with the `detail` list. gRPC answers with a `BadRequest` and a message. GraphQL puts the errors in `extensions.detail`. The type and the message of each error are the same.
* **Unknown errors show their text in gRPC.** A REST `500` says nothing, and a gRPC `Unknown` carries the text of the error until you register a last resort handler. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#errors-that-nothing-maps).

See also: [GraphQL with REST](../graphql/with-rest.md), [Code-First Services](code-first.md), and [Serving gRPC](serving.md).
