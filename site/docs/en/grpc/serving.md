# Serving gRPC

A gRPC service can share the port of your REST routes, or it can run on a port of its own with grpc-go's server. This page explains how a request reaches the service in each case, what HTTP/2 needs, which limits apply, and how logs and telemetry work.

## Serve gRPC on the same port { #the-same-port }

By default, `grpcx.Of(app)` serves gRPC on the port of the app. You do not configure anything else, and you serve the app as usual:

{* examples/unified/main.go region[main] title["main.go"] *}

When the app receives a request, it first looks at the `Content-Type`. A request whose type is `application/grpc`, or starts with `application/grpc+` or `application/grpc;`, goes to the gRPC transport of `grpcx`. So does a gRPC-Web request, whose type is `application/grpc-web`, `application/grpc-web+proto`, `application/grpc-web-text`, or `application/grpc-web-text+proto` (see [gRPC-Web](#grpc-web)). All other requests go to the REST router. The gRPC and gRPC-Web requests are answered **before the middleware of the app runs**. The transport that answers them is part of `grpcx`, built on `net/http`. It does not use grpc-go's server.

/// danger | Middleware and dependencies do not apply to gRPC
Because gRPC is answered before the middleware, the middleware does not protect the services, and the `Dependencies(...)` of the app and the routers do not run for them. That includes authentication, CORS, `TrustedHost`, `MaxBodySize`, the `ProxyHeaders` middleware, and sessions. The calls of a browser with gRPC-Web are the same: only the middleware that you give to [`grpcx.WebMiddleware`](#grpc-web) reaches them. Authenticate with a gRPC interceptor or inside the service. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#authenticate-the-caller).
///

The layers of `uvicorn` around the app still apply to gRPC, because they are outside the app: the access log, the default headers, `LimitConcurrency`, the `Connection: close` of a server that is shutting down, and the proxy-header handling, which is on by default. With the proxy headers, a request from a trusted peer (`ForwardedAllowIPs`) carries the client address of `X-Forwarded-For`, so a dependency that reads `HTTPConnection.Client` sees that address, as in a REST route. `peer.Addr` stays the address of the TCP peer. The access log shows a gRPC call as `"POST /items.v1.ItemService/GetItem HTTP/2" 200 OK`. The gRPC status is in the trailers and comes after the HTTP status, so the access log cannot show it. Use the `Logger` option, described below.

A request that matches by `Content-Type` and is not valid gRPC is answered in plain text, as grpc-go does. A method other than `POST` gets `405` with `Allow: POST`, and a plain `application/grpc` request over HTTP/1.1 gets `505` with the text `gRPC requires HTTP/2`. (gRPC-Web works over HTTP/1.1.)

## HTTP/2 { #http2 }

gRPC needs HTTP/2, and `uvicorn` turns it on for you. An app that serves gRPC says that it requires HTTP/2, through the method `RequiresHTTP2` of the app. The server asks after `Build`, and it enables HTTP/2 on the same listener as HTTP/1.1:

* On a **TLS** listener, `h2` is added to the ALPN protocols.
* On a **cleartext** listener, the server accepts HTTP/2 with prior knowledge (h2c). `grpcurl -plaintext` and the plaintext channels of the gRPC libraries connect this way. The `Upgrade: h2c` mechanism of HTTP/1.1 is not supported.

If you wrap the app in a handler of your own, the server finds the marker only when your handler has an `Unwrap() http.Handler` method. Without it, the marker is hidden, and you must pass `Config.HTTP2` (the `--http2` flag) yourself. If you serve the app with your own `http.Server`, turn on HTTP/2 on that server.

## Serve gRPC on a dedicated port { #a-dedicated-port }

Sometimes the transport of `grpcx` is not what you want. You may need what grpc-go's own server has, such as keepalive settings, transport credentials, a `grpc.StatsHandler`, or `grpc.SetSendCompressor`. Then serve the same services with `NativeServer`. It returns a `*grpc.Server` of grpc-go that serves the services that you registered on the app.

First, turn off gRPC on the port of the app with `grpcx.SamePort(false)`. The app then answers `application/grpc` requests as it answers any other request, and it does not require HTTP/2:

{* examples/grpc-dedicated-port/main.go region[app] hl[4] title["main.go"] *}

Then serve the app with `uvicorn` and the gRPC server on a listener of your own. The REST server runs the lifespan of the app when it starts. The dependencies of a code-first method may use what the startup built, so start the gRPC server after `WaitStarted`:

{* examples/grpc-dedicated-port/main.go region[serve] hl[6,11,16,27] title["main.go"] *}

`NativeServer` builds the app and returns its error. Every call returns a new `*grpc.Server`. Stop it with `GracefulStop`. The `main` function of the example listens for gRPC on `:50051`, reads the flags of `uvicorn` for the REST server, and stops both when it receives an interrupt:

{* examples/grpc-dedicated-port/main.go region[main] hl[9,12,16] title["main.go"] *}

/// danger | The dedicated port is plaintext, and it is not protected by the app
The example listens on `:50051`, which means every network interface, and without TLS. The `--ssl-*` options of `uvicorn` apply to the REST listener only, and the middleware of the app does not reach this server. The only transport security of the dedicated port is what you pass to `NativeServer`, for example `grpc.Creds(credentials.NewTLS(cfg))`. Authenticate the callers with an interceptor or inside the service, and bind the listener to an address that only your clients can reach (such as `localhost:50051`) when you do not use TLS.
///

Call the dedicated port as before:

```sh
grpcurl -plaintext -proto examples/grpc-standard/greeterpb/greeter.proto \
    -d '{"name": "Ada"}' localhost:50051 greeter.v1.Greeter/SayHello
```

The options that you pass to `NativeServer` come after the size limits of `grpcx.Of`, so an option of yours wins. Do not pass `grpc.ForceServerCodec` or `grpc.ForceServerCodecV2`. Code-first services need the codec that `grpcx` adds last, and a codec of yours can break them.

The services behave the same on both transports. The decoding, validation, dependencies, error mapping, interceptors, and panic recovery are the same code. These points differ:

| | Same port | Dedicated port |
|---|---|---|
| Transport | `grpcx`, on `net/http` | grpc-go's `*grpc.Server` |
| Started by | `uvicorn` | you, with `Serve(lis)` |
| `grpc.ServerOption` (keepalive, credentials, `StatsHandler`) | not available | available |
| `grpc.SetSendCompressor` | does not work | works |
| Server span and metrics of the telemetry package | yes | no; use a `StatsHandler` |
| Request that dependencies see | the real `*http.Request` | a request that is made from the metadata and the peer |
| Request-scoped cleanups | after the status is sent | as soon as the method returns, asynchronously |

A panic in a method is recovered on both transports, and the call is answered `Internal` with the message `Internal Server Error`. On a dedicated port, a panic with `http.ErrAbortHandler` is answered `Internal` as well, so that it cannot stop the process.

/// warning | Put work that must finish before the response in a function-scoped cleanup
On a dedicated port, grpc-go's transport gives the handler no moment after the response. FastAPI Go runs the request-scoped cleanups of a code-first method as soon as the method returns, on a goroutine that the app tracks. The client may see the response before they are done. Work that must be finished first, such as committing a transaction, belongs in a function-scoped cleanup, which runs before the response is written on both transports.
///

## gRPC-Web { #grpc-web }

A browser cannot speak gRPC, because it cannot read HTTP trailers and cannot control HTTP/2 frames. It speaks gRPC-Web instead, and the same port serves it. The content types are `application/grpc-web`, `application/grpc-web+proto`, `application/grpc-web-text`, and `application/grpc-web-text+proto`. The services, the limits, the interceptors, and the dependencies are the same as for gRPC. FastAPI has no counterpart.

* **Methods.** Unary and server-streaming methods work over HTTP/1.1 and HTTP/2. Over HTTP/1.1, a client-streaming or bidirectional method is answered `Unimplemented`, because HTTP/1.1 cannot carry a full-duplex call.
* **Status.** The status and the trailing metadata are in the last frame of the body, because a browser cannot read trailers. The HTTP status is always `200`.
* **Text variant.** With `-text`, the body is base64. A streamed response is a sequence of padded base64 pieces, one for each message that the server flushes. A client decodes it piece by piece, not with one `atob` for the whole body.
* **Connect is not served.** Only the gRPC-Web protocol is.
* **Only `proto`.** A sub-type such as `+json` is answered `Unimplemented`. A type such as `application/grpc-websocket` is not gRPC-Web, and the REST side answers it.

It is on by default. `grpcx.GRPCWeb(false)` turns it off, and then a gRPC-Web request is an ordinary request, answered by the REST routes (`404` unless a route takes it). It has no effect with `grpcx.SamePort(false)`.

/// danger | The middleware of the app does not reach gRPC-Web calls
A gRPC-Web call is answered before the middleware of the app, as a gRPC call is. Authentication and CORS middleware that you add with `app.AddMiddleware` do not run for the call. Only the middleware that you give to `grpcx.WebMiddleware(mws ...)` does, and only for gRPC-Web requests. Authenticate in an interceptor or inside the service, as for gRPC.
///

`grpcx.WebMiddleware` takes `func(http.Handler) http.Handler` middleware, in the same form as `app.AddMiddleware`. The first one is the outermost, and calling the option again adds inner ones. A middleware may answer instead of calling the next handler. Its answer is an HTTP response, not a gRPC status. A middleware that panics is not recovered by `grpcx`.

### CORS for a browser { #grpc-web-cors }

A browser needs CORS to call another origin. Set it in two places:

* The **preflight** request is an `OPTIONS` request without a gRPC content type. It is not a gRPC-Web request, so it goes to the REST side, and the CORS middleware of the app answers it. Add the middleware with `app.AddMiddleware`.
* The **call** itself is a `POST` that `grpcx` answers. The CORS headers must be added by the middleware that you pass to `grpcx.WebMiddleware`.

Give the same CORS middleware to both. Its settings must allow these names:

* `CORSAllowOrigins`: the origin of your web app.
* `CORSAllowMethods`: `POST`.
* `CORSAllowHeaders`: `content-type`, `x-grpc-web`, `x-user-agent`, and `grpc-timeout`.
* `CORSExposeHeaders`: `grpc-status`, `grpc-message`, and `grpc-status-details-bin`. Without them, the browser hides the status from your client code.

See [CORS](../tutorial/cors.md) for the middleware.

## Limits { #limits }

* **Message size.** A received message may be at most 4 MiB, after decompression. A larger message fails with `ResourceExhausted`. Change the limit with `grpcx.MaxRecvMsgSize(n)` in the options of `grpcx.Of`. The limit for sent messages is `grpcx.MaxSendMsgSize(n)`, which is large by default (`math.MaxInt32`).
* **The limit is per message.** It does not limit how many messages a client-streaming or bidirectional call carries. The `MaxBodySize` of the app does not apply to gRPC. Limit a long stream in your handler, and with deadlines.
* **Decompression bombs.** A compressed message is also limited after it is decompressed. FastAPI Go also stops a message whose decoded form would need far more memory than the message has bytes, and answers `ResourceExhausted`.
* **Many errors.** A request with many invalid values reports at most 100 validation errors.
* **Concurrency.** The number of concurrent streams per connection, the pings, and the flow control are the HTTP/2 settings of `uvicorn`. `LimitConcurrency` counts gRPC streams too.

## Compression { #compression }

The server accepts `identity` and `gzip` as the `grpc-encoding` of a request. Any other encoding is answered with `Unimplemented` and the header `grpc-accept-encoding: gzip`. A response uses the compression of the request. `grpc.SetSendCompressor` and the other compressor settings of grpc-go need internal types of grpc-go's transport, so they do not work on the same port. They work on a dedicated port.

## Deadlines and cancellation { #deadlines-and-cancellation }

The `grpc-timeout` header of the client becomes the deadline of the `context.Context` that your handler and your providers receive. A client that cancels the call or goes away cancels the context too. A handler that returns the error of the context answers `Canceled` or `DeadlineExceeded`. Pass the context to the code that waits, such as a database query, and check it in long loops.

A handler that ignores its context cannot be cut off, and it keeps running after the deadline. The server frees a handler that is blocked in `Send` because the client does not read, once the deadline is over.

## Shut down { #shut-down }

When the server shuts down gracefully, calls in progress get time until `TimeoutGracefulShutdown`, and then their context is canceled. A long stream can end earlier by itself. `uvicorn.ShuttingDown(ctx)` returns a channel that is closed when the shutdown starts, for the context of a request. See [Graceful Shutdown](../deployment/graceful-shutdown.md).

The health service does not change to `NOT_SERVING` by itself when the server shuts down. See [Reflection and Health](reflection-and-health.md#health).

## Logs and telemetry { #logs-and-telemetry }

Pass `grpcx.Logger(l)` with an `*slog.Logger` to write one record for each call. The message is `gRPC call`, and the attributes are `service`, `method`, `code`, `duration`, and `peer`. The level is `Info` for `OK`, `Error` for `Unknown`, `Internal`, and `DataLoss`, and `Warn` for the other codes. If the logger has the `Debug` level enabled, a failed call also has an `error` attribute with the error as the method returned it. That text can contain what the client is not told, so it is written only at the `Debug` level. The metadata of the call (including `authorization`) and the messages are never logged. Both transports write the records. By default, nothing is logged.

The telemetry package covers gRPC calls on the same port, with the new semantic conventions for RPC. See [OpenTelemetry](../advanced/opentelemetry.md) for how to turn telemetry on.

* The span is named `<package>.<Service>/<Method>`, for example `items.v1.ItemService/GetItem`.
* The attributes include `rpc.system.name` (`grpc`), `rpc.method`, `rpc.response.status_code` (a name such as `NOT_FOUND`), and `error.type` when the call fails.
* The metric is `rpc.server.call.duration`, in seconds.
* Code-first methods also report the same operation spans as REST routes: the dependencies, the handler, and the serialization.
* The metadata and the messages are never recorded.

On a dedicated port the telemetry server has no hook. Pass grpc-go's `StatsHandler` (for example from `otelgrpc`) to `NativeServer`.

## Differences from grpc-go { #differences-from-grpc-go }

* **Panics are recovered.** The call is answered `Internal` with `Internal Server Error`, and the panic is reported.
* **`grpc.SetSendCompressor` and `ClientSupportedCompressors`** do not work on the same port.
* **`grpc.StatsHandler`, the enforcement of keepalive, and channelz** are not available on the same port. They work on a dedicated port.
* **`peer.Addr`** is the address of the TCP peer. It does not follow the proxy headers. (The `Client` that a dependency sees does, on the same port.)
* **Unsupported content sub-types.** On the same port, only `proto` is served. `application/grpc+json` gets `Unimplemented`.
* **A service name used twice** is a `Build` error. grpc-go stops the process.
* **The services are registered before `Build`.** `grpcx.Of`, `RegisterService`, and `Mount` panic on an app that has been built.

See also: [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md) and [Server Settings](../deployment/server-settings.md).
