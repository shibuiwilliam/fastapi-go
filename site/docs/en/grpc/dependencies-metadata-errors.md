# Dependencies, Metadata, and Errors

A code-first gRPC method uses the same dependency system, the same validation, and the same error types as a REST handler. This page shows which fields of the input struct work in gRPC, how to read the metadata of a call, how to authenticate the caller, and how the errors that your code returns become gRPC statuses.

## The input struct in gRPC { #the-input-struct-in-grpc }

The input struct of a method is the same kind of struct as for REST. Each field is handled by its tag:

| Field | What it does in gRPC |
|---|---|
| `pb:"N"` | Part of the request message. A REST tag on the same field (`query`, `path`, and so on) is ignored in gRPC. |
| `pb:"*"` | The type of the field is the whole request message. |
| `pb:"-"` | Not used in gRPC. Use it for a field that only REST needs. |
| `metadata:"key"` | Read from the metadata of the call. See below. |
| `depends:""`, `security:""` | A dependency, solved by the same engine as REST. |
| `header:"..."`, `cookie:"..."` | Read from the headers of the HTTP/2 request, which are the metadata of the call. |
| `fastapi.HTTPConnection`, `fastapi.SecurityScopes` | Injected, as in REST. |
| `*fastapi.Request`, `*fastapi.Response`, `*fastapi.WebSocket`, `*fastapi.BackgroundTasks` | A `Build` error. |
| `path`, `query`, `body`, `form`, `file` without `pb` | A `Build` error. Add a `pb` tag, or `pb:"-"`. |

A field can have only one of `pb`, `metadata`, `depends`, or `security`. A mix is a `Build` error, and the message says how to fix it.

The injected types that are not available are the ones that read or write the HTTP body, or that need a REST response. To set a response header of a gRPC call, use `grpc.SetHeader(ctx, md)`. To send metadata at the end of the call, use `grpc.SetTrailer(ctx, md)`.

## Dependencies { #dependencies }

A dependency is a provider that you registered on the app with `fastapi.Provide` and its relatives. A gRPC method asks for it with a `depends:""` field, and the provider can have a cleanup. [Dependencies](../tutorial/dependencies/index.md) explains the system. The example below is the provider of a database session and the provider of the current user, which the three protocols of [Unified Handlers](unified-handlers.md) share:

{* examples/unified/main.go region[dependencies] title["main.go"] *}

Three rules differ from REST:

* **Providers come from the app.** A provider that you registered on an `APIRouter` is not visible to a gRPC method, because a service does not belong to a router.
* **Dependencies are not inherited.** The `fastapi.Dependencies(...)` of the app and of a router do not run for a gRPC method. A REST dependency can read a query parameter, which a gRPC call does not have. To run a dependency for its side effect before a method, pass `grpcx.Dependencies(...)` to `grpcx.NewService` (for all methods of the service) or to the method.
* **Parallel resolution is explicit.** The option `grpcx.ParallelDependencies(true)` on a service or a method solves the independent dependencies concurrently, as the option of the same name does for a route.

The order of the work is the one of REST. The request message is decoded and validated, then the dependencies run (even if the validation found errors), then the handler. The errors are reported in this order: errors of the dependencies, errors of `header` and `cookie` fields, and then the errors of the message and of the `metadata` fields.

The cleanups of a provider follow the two scopes of REST. A function-scoped cleanup runs before the response is sent, and a request-scoped cleanup runs after the status is sent (on a dedicated port, see [Serving gRPC](serving.md#a-dedicated-port)). Lifespan dependencies start with the app, as for REST.

## Metadata { #metadata }

The metadata of a gRPC call is its headers. A field with the `metadata` tag reads one entry, the way a `header` field reads a REST header. The tag takes the key:

{* examples/grpc-errors/main.go region[metadata] hl[5] title["main.go"] *}

The field is required: it has no pointer type and no default, so a call without `x-tenant` fails validation. A constraint tag works as on any other field. The rules:

| | Rule |
|---|---|
| Key | Lowercase ASCII letters, digits, `_`, `.`, and `-`, or `:authority`. A key that starts with `grpc-`, and a key with an uppercase letter, are `Build` errors. `:authority`, `user-agent`, and `content-type` can be read. |
| Types | `string` reads the first value. `[]string` reads all values. `[]byte` reads the bytes, and for a key that ends with `-bin`, the bytes after base64 decoding. Other scalars are converted from the text, as a header is. A pointer or `fastapi.Opt[T]` makes the field optional. |
| Errors | The location of an error is `("metadata", key)`. The `type` and the message are those of a header (`missing`, `string_too_short`, `int_parsing`, and so on). |

A call without the metadata is answered with `InvalidArgument`, and the `google.rpc.BadRequest` names the field `metadata.x-tenant`:

```text
ERROR:
  Code: InvalidArgument
  Message: validation error: metadata.x-tenant: Field required
```

With a value that is too short, the message is `validation error: metadata.x-tenant: String should have at least 3 characters`. With `-H 'x-tenant: acme'`, the method answers `tenant acme`.

## Authenticate the caller { #authenticate-the-caller }

/// danger | Middleware does not authenticate gRPC calls
`AuthenticationMiddleware`, the dependencies of the app and the routers, and every other HTTP middleware are skipped for gRPC. A service that you register on an app with a global authentication is served **without authentication**. Check the caller yourself, in one of the two ways below.
///

**In the service.** A security scheme is a dependency, and it reads the `authorization` metadata of the call as it would read the header. The scheme of this example is `OAuth2PasswordBearer`. A missing token answers `Unauthenticated` with the message `Not authenticated`, and the `www-authenticate: Bearer` trailer. The method can then decide on its own, with a `403`, which maps to `PermissionDenied`:

{* examples/grpc-errors/main.go region[provide-security] title["main.go"] *}

{* examples/grpc-errors/main.go region[security] hl[4,8:10] title["main.go"] *}

/// danger | The token check of the example is a stand-in
The example compares the token with `!=` and a constant, to keep the page short. Do not do this with a real secret. Verify a real token with a constant-time comparison (`crypto/subtle`), or with the library of your token format, and never keep the secret in the source.
///

Only a method whose input struct declares a `security` field is protected this way. A method without one is open. To protect every method of a service, pass `grpcx.Dependencies(...)` to `grpcx.NewService`, with a provider that checks the caller. To protect every method of the server, use an interceptor.

**In an interceptor.** To check every method of the server, add a grpc-go interceptor with the options `grpcx.UnaryInterceptors(...)` and `grpcx.StreamInterceptors(...)` of `grpcx.Of`. They are grpc-go's types, so libraries such as `go-grpc-middleware` work. An interceptor works for both modes (standard and code-first) and both transports. The metadata of the call is on the context (`metadata.FromIncomingContext(ctx)`). The interceptors run after the request message is read and before it is validated and before the dependencies run. For a code-first unary method, `req` is the `*In` of the method with only the request fields filled in. The one you pass first is the outermost. The error that comes back from the method is the error as the method returned it (a `*fastapi.HTTPException` is still one), because the mapping to a status happens outside the interceptors. There is one exception, for a stream method on a dedicated port. See the last point of [Differences from grpc-go and from REST](#differences-from-grpc-go-and-from-rest).

/// warning | An interceptor runs for the health and reflection services too
The interceptors wrap every service of the server, including `grpc.health.v1.Health` and the reflection services. An interceptor that rejects calls without a token also rejects the health check of your load balancer and the `grpcurl list` of a developer. Let them through by the method name, before the check. The interceptor gets it in `info.FullMethod` (the field is in `*grpc.UnaryServerInfo` and in `*grpc.StreamServerInfo`). Call the next handler without a check when `info.FullMethod` starts with `/grpc.health.v1.Health/`, or with `/grpc.reflection.` for the two reflection services.

Allow reflection only when you want it to be public. The stream interceptor needs the same check, because `Health/Watch` and the reflection method are streams.
///

Do not log the `authorization` metadata. The `grpcx.Logger` option never writes the metadata of a call.

## How an error becomes a status { #how-an-error-becomes-a-status }

A method returns an `error`, as a REST handler does. `grpcx` turns it into a gRPC status with one table. The rules are tried from the top, and the error chain (`errors.As` style) is followed from the outer error to the inner:

| Order | Error | Status |
|---|---|---|
| 1 | an error with a `GRPCStatus()` method, such as `status.Error` | that status, as it is |
| 2 | an error that an `ErrorHandler[E]` handles | the status of what the handler returns |
| 3 | `*fastapi.HTTPException` | the code of its HTTP status, and its detail as the message |
| 4 | a validation error | `InvalidArgument`, with a `google.rpc.BadRequest` |
| 5 | a response that is not valid | `Internal`, with the message `Internal Server Error`; reported |
| 6 | `context.DeadlineExceeded` | `DeadlineExceeded` |
| 7 | `context.Canceled`, `fastapi.ErrClientDisconnect` | `Canceled` |
| 8 | a message larger than the limit | `ResourceExhausted` |
| 9 | a panic | `Internal`, with the message `Internal Server Error`; reported |
| 10 | anything else | `ErrorHandler[error]` if you have one; otherwise `Unknown` with the text of the error; reported |

The examples in this section come from one service, which `examples/grpc-errors` defines. Its messages are a reply with one string, a request with a constraint (ids start at 1), and an error type of the application:

{* examples/grpc-errors/main.go region[imports,messages] hl[22] title["main.go"] *}

### HTTPException { #httpexception }

The error that a REST route raises works in gRPC. The status code of the exception selects the gRPC code, and the detail is the message. A `nil` detail gives the standard phrase of the status, and a detail that is not a string is written as JSON:

{* examples/grpc-errors/main.go region[http-exception] hl[5] title["main.go"] *}

```text
ERROR:
  Code: NotFound
  Message: Order not found
```

The mapping from the HTTP status to the code, which `grpcx.CodeFromHTTPStatus` returns:

| HTTP status | gRPC code |
|---|---|
| 400, 415, 422 | `InvalidArgument` |
| 401 | `Unauthenticated` |
| 403 | `PermissionDenied` |
| 404, 410 | `NotFound` |
| 405, 501 | `Unimplemented` |
| 408, 504 | `DeadlineExceeded` |
| 409 | `AlreadyExists` |
| 412 | `FailedPrecondition` |
| 413, 429 | `ResourceExhausted` |
| 416 | `OutOfRange` |
| 499 | `Canceled` |
| 500 | `Internal` |
| 502, 503 | `Unavailable` |
| any other 4xx | `FailedPrecondition` |
| any other 5xx | `Internal` |
| 1xx to 3xx | `Unknown` |

409 could be `AlreadyExists` or `Aborted`. FastAPI Go picks `AlreadyExists`, the common case of a REST create call. If you need `Aborted`, return `status.Error(codes.Aborted, "...")`.

The `Headers` of the exception are sent as **trailers**, with lowercase keys. Some headers are dropped, because they have no meaning in a gRPC reply or because gRPC owns them:

* the keys that gRPC reserves (a key that starts with `:`, `content-type`, `user-agent`, `te`, `grpc-status`, `grpc-message`, `grpc-message-type`, `grpc-encoding`, and `grpc-timeout`), and `grpc-status-details-bin`, which the status writes itself;
* the HTTP framing and hop-by-hop headers: `connection`, `content-length`, `content-encoding`, `date`, `expect`, `host`, `http2-settings`, `keep-alive`, `trailer`, `transfer-encoding`, `upgrade`, and every key that starts with `proxy-`;
* `set-cookie`.

A handler that you share with REST can set `Set-Cookie` on its `HTTPException`, and the cookie reaches a browser but never a gRPC client. A header that is not valid gRPC metadata (a key with a character that is not allowed, or a value with a CR or LF or a byte that is not printable ASCII) is dropped as well. The call goes on with the valid headers, and the problem is reported on the server without the value.

In a response that has no messages, the trailers are in the first headers of the call, which clients still report as trailers:

{* examples/grpc-errors/main.go region[trailers] hl[3:6] title["main.go"] *}

The status is `ResourceExhausted` with the message `Slow down`, and the client reads the trailer `retry-after: 30`. This is how `www-authenticate` reaches a client for a `401` of a security scheme.

### Validation errors { #validation-errors }

A request that breaks a constraint, and a missing `metadata` value, is answered with `InvalidArgument` and a `google.rpc.BadRequest` in the details of the status. Each error is one field violation:

* `field` is the location of the error as a field path. It leaves out the first element `message`, and writes list indexes and map keys in brackets: `item.price`, `items[0].price`, `attrs["color"]`. A location from another source keeps its source: `metadata.x-token`.
* `description` is the message of the REST `422` response, such as `Input should be greater than or equal to 1`.
* `reason` is the error type in upper case, such as `GREATER_THAN_EQUAL`.

The message of the status is `validation error: ` followed by the first 10 violations, each as `<field>: <message>`, separated by semicolons. When there are more, the message ends with `; and N more`. The decoder stops after 100 errors, so for a message with that many, the end is `; and N or more`, because the request may have had still more. The details never contain the values that the client sent.

```text
ERROR:
  Code: InvalidArgument
  Message: validation error: id: Input should be greater than or equal to 1
  Details:
  1)	{
    	  "@type": "type.googleapis.com/google.rpc.BadRequest",
    	  "fieldViolations": [
    	    {
    	      "field": "id",
    	      "description": "Input should be greater than or equal to 1",
    	      "reason": "GREATER_THAN_EQUAL"
    	    }
    	  ]
    	}
```

The details are in the standard `grpc-status-details-bin` trailer, so gRPC libraries decode them into `errdetails.BadRequest`.

### Your own errors { #your-own-errors }

An error type of your application is mapped with `grpcx.ErrorHandler`, the gRPC version of `fastapi.ExceptionHandler`. The type parameter selects the errors that the handler receives, and the handler returns the error that becomes the status. Return `status.Error(...)` to choose the code yourself. The method returns the error of the application:

{* examples/grpc-errors/main.go region[app-error] title["main.go"] *}

The app maps it in the registration, with the first handler below. The other handler is the last resort of the next section. The same function registers the methods and serves the app:

{* examples/grpc-errors/main.go region[app,main] hl[7:9,11:13] title["main.go"] *}

The error that your handler returns goes through the table again from the top, without asking the same handler a second time, so it can also return a `*fastapi.HTTPException`. Returning `nil` declines the error: the next handler, or the table, answers it. Handlers match in the order of registration, and registering the same type again replaces the handler in its place. Register the handlers before the app is built.

### Errors that nothing maps { #errors-that-nothing-maps }

/// danger | Unknown errors show their text to the client
An error that no rule matches is answered with `Unknown` and `err.Error()` as the message. This is what grpc-go does, and it differs from a REST route, whose `500` response says nothing. An error such as `dial tcp 10.0.0.5:5432: connection refused`, or one that wraps an SQL statement, reaches the caller as it is.

Return a `status.Error` or a `*fastapi.HTTPException` for what the client may be told, and hide the rest with a last resort handler.
///

The handler for the type `error` is the last resort. It is asked only for the errors that no other rule answers. The error is reported (logged) before the handler runs, so the text is still in your log:

{* examples/grpc-errors/main.go region[unknown-error] title["main.go"] *}

The second handler in the registration is the last resort:

{* examples/grpc-errors/main.go region[error-handlers] hl[6:8] title["main.go"] *}

With it registered, the call is answered like this, and the text of the error stays on the server:

```text
ERROR:
  Code: Internal
  Message: internal error
```

A panic is handled by the table, not by the handler. This method panics:

{* examples/grpc-errors/main.go region[panic] title["main.go"] *}

The call is answered with `Internal` and the message `Internal Server Error`, and the panic is reported with its stack. The client learns nothing of the panic. This holds on both transports and in both modes.

## Differences from grpc-go and from REST { #differences-from-grpc-go-and-from-rest }

* **Unknown errors disclose their text.** This is grpc-go's behavior, and not REST's. Register the last resort handler to hide it.
* **`HTTPException` is a gRPC error too.** grpc-go has no such type. FastAPI Go maps it with the table above, so a function that you share with REST works in both.
* **Validation errors have details.** The `BadRequest` names each field. grpc-go has no validation.
* **Panics are recovered.** grpc-go lets a panic stop the process.
* **A decoding failure is not a validation error.** A message that is not valid protobuf is `Internal`, as in grpc-go, and not `InvalidArgument`.
* **Interceptors see the raw error, with one exception.** The interceptors of `grpcx.UnaryInterceptors` and `grpcx.StreamInterceptors` see the error as the method returned it. In a stream method on a dedicated port, an interceptor that you pass as a `grpc.StreamInterceptor` to `NativeServer` sees the status after the mapping, because grpc-go calls it outside the handler.

See also: [Handling Errors](../tutorial/handling-errors.md) and [Unified Handlers](unified-handlers.md).
