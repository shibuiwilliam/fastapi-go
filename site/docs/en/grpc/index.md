# gRPC

FastAPI Go can serve gRPC from the same app and the same port as your REST routes. This chapter shows how to register a service, how a request reaches it, and how the dependencies, validation, and errors that you know from REST work in a gRPC method.

FastAPI has no gRPC support, so this chapter has no counterpart in the FastAPI documentation. The package is `grpcx` ([pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/grpcx)).

/// danger | Authentication and middleware do not apply to gRPC
A gRPC request is answered before the middleware of the app runs. Authentication middleware, CORS, `TrustedHost`, `MaxBodySize`, the `ProxyHeaders` middleware, and the `Dependencies(...)` of the app and of its routers apply to REST routes only. They do not apply to the services that you register with `grpcx.Of`, even though the services are on the same port. (The proxy-header handling of `uvicorn` is a different layer, outside the app. See [Serving gRPC](serving.md#the-same-port).)

A browser call with gRPC-Web is the same: it is answered before the middleware of the app, and only the middleware that you give to [`grpcx.WebMiddleware`](serving.md#grpc-web) reaches it.

If you register a service on an app that protects its routes with a global authentication, **the service is served without authentication**. Authenticate in a gRPC interceptor, or inside the service. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#authenticate-the-caller).
///

## What you get { #what-you-get }

* **Two ways to write a service.** Register a service that `protoc` generated (standard mode), or declare the service with Go functions and structs and let FastAPI Go generate the protobuf descriptors (code-first mode).
* **One port.** `uvicorn.Main(app)` answers REST, GraphQL, and gRPC on the same port. It turns on HTTP/2 by itself when the app serves gRPC.
* **The same engine as REST.** A code-first method has an input struct, constraint tags, providers with cleanup, and security schemes, as a REST handler does.
* **Errors become statuses.** A `*fastapi.HTTPException` maps to a gRPC status code, and a validation error becomes `InvalidArgument` with a `google.rpc.BadRequest` that names each field.
* **Tools.** Server reflection, the standard health service, and the `.proto` files that your Go types describe.

## Two modes { #two-modes }

| | Standard mode | Code-first mode |
|---|---|---|
| You write | a `.proto` file, and the generated code from `protoc` | Go structs with `pb` tags, and handler functions |
| Registration | `pb.RegisterGreeterServer(grpcx.Of(app), impl)` | `grpcx.Of(app).Mount(svc)` |
| Handler signature | the generated interface of grpc-go | `func(ctx context.Context, in In) (Out, error)` |
| Validation and dependencies | not provided; the handler gets the generated message | provided; the same as a REST handler |
| `.proto` file | the source of truth | generated from your types |

Use standard mode when you already have a `.proto` and generated code, or when other teams own the contract. Use code-first mode when the Go types should be the single source of truth, as they are for REST and GraphQL.

## Standard mode { #standard-mode }

In standard mode, you start from a `.proto` file. This one defines the `Greeter` service of the example:

{* examples/grpc-standard/greeterpb/greeter.proto lang[proto] title["greeterpb/greeter.proto"] *}

You generate the Go code with `protoc`, `protoc-gen-go`, and `protoc-gen-go-grpc`, as for any grpc-go project. The generated files `greeter.pb.go` and `greeter_grpc.pb.go` are in `examples/grpc-standard/greeterpb`. The tools are not dependencies of your module.

The service implementation knows nothing about FastAPI Go. It is the code that you write for grpc-go:

{* examples/grpc-standard/main.go region[service] title["main.go"] *}

To register it, pass `grpcx.Of(app)` to the generated register function. `grpcx.Of(app)` is a `grpc.ServiceRegistrar`, so the line is the same as the one that you write for a `*grpc.Server`. The example also has a REST route on the same app:

{* examples/grpc-standard/main.go region[app,main] hl[3,5,9] title["main.go"] *}

Run the example, and call the service with [grpcurl](https://github.com/fullstorydev/grpcurl). This server does not have reflection turned on, so give `grpcurl` the `.proto` file:

```sh
go run ./examples/grpc-standard --port 8000
```

```sh
grpcurl -plaintext -proto examples/grpc-standard/greeterpb/greeter.proto \
    -d '{"name": "Ada"}' localhost:8000 greeter.v1.Greeter/SayHello
```

```json
{
  "message": "Hello, Ada!"
}
```

The REST route of the same app answers on the same port: `curl http://localhost:8000/` returns `{"message":"Hello World"}`.

## Code-first mode { #code-first-mode }

In code-first mode, the structs and the functions are the service. The `pb:"N"` tag gives the field number, and FastAPI Go builds the descriptors and the `.proto` file from the types. [Code-First Services](code-first.md) shows it step by step, and [Streaming](streaming.md) covers the four kinds of methods.

## One port for everything { #one-port-for-everything }

The app is an `http.Handler`, and `uvicorn.Main` serves it. The requests whose `Content-Type` is `application/grpc` (or one of the gRPC-Web types, see [gRPC-Web](serving.md#grpc-web)) go to the gRPC transport, and all other requests go to the REST router (and to GraphQL, if you mounted it):

{* examples/unified/main.go region[main] title["main.go"] *}

You can also serve gRPC on a port of its own, with grpc-go's server. [Serving gRPC](serving.md) shows both, and what the limits are.

## Before you go to production { #before-you-go-to-production }

* **Authenticate in the service.** Middleware does not protect gRPC. See the warning at the top of this page.
* **Secure the dedicated port.** A gRPC server that you start with `NativeServer` listens on the listener that you give it, in plaintext unless you pass `grpc.Creds(...)`. The TLS options of `uvicorn` and the middleware of the app do not reach it. See [Serving gRPC](serving.md#a-dedicated-port).
* **Hide the text of unknown errors.** An error that no rule maps becomes `Unknown` with the text of the error, which is what grpc-go does. A REST route answers `500` and says nothing. Register a last resort handler to hide the text. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#errors-that-nothing-maps).
* **Protect the browser calls.** gRPC-Web is on by default, and the middleware of the app does not reach it. Give your authentication and CORS middleware to `grpcx.WebMiddleware`, or turn gRPC-Web off with `grpcx.GRPCWeb(false)`. See [gRPC-Web](serving.md#grpc-web).
* **Turn reflection off.** Reflection and the `.proto` routes tell every client the full shape of your API (the `.proto` routes are plain REST routes, so the middleware of the app can protect them, but reflection is not). Enable them in development, and decide on purpose for production. See [Reflection and Health](reflection-and-health.md).
* **Set the message size limit.** The default limit of a received message is 4 MiB, per message. See [Serving gRPC](serving.md#limits).

## What is next { #what-is-next }

* [Code-First Services](code-first.md): `pb` tags, field numbers, types, and presence.
* [Serving gRPC](serving.md): the same port, a dedicated port, HTTP/2, limits, and telemetry.
* [Streaming](streaming.md): server, client, and bidirectional streams.
* [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md): providers, the `metadata` tag, and how errors map to statuses.
* [Reflection and Health](reflection-and-health.md): reflection, the health service, and `.proto` export.
* [Unified Handlers](unified-handlers.md): one handler for REST, gRPC, and GraphQL.

/// note
gRPC-Web, which lets a browser call a service, is served on the same port, over HTTP/1.1 and HTTP/2, for unary and server-streaming methods. It is on by default, and `grpcx.GRPCWeb(false)` turns it off. The browser needs CORS, and the middleware for the call goes to `grpcx.WebMiddleware`. See [gRPC-Web](serving.md#grpc-web).
///

## Differences from grpc-go { #differences-from-grpc-go }

* **A panic does not stop the process.** grpc-go lets a panic in a handler end the program. FastAPI Go recovers it, answers `Internal` with the text `Internal Server Error`, and reports the panic.
* **Only the binary `proto` content type on the same port.** A request with `application/grpc+json` gets `Unimplemented`. grpc-go falls back to the proto codec for a sub-type that it does not know. On a dedicated port the behavior is grpc-go's own.
* **Some grpc-go features need the dedicated port.** `grpc.StatsHandler`, the keepalive enforcement, `grpc.SetSendCompressor`, and channelz are features of grpc-go's transport. See [Serving gRPC](serving.md#differences-from-grpc-go).
* **Server only.** `grpcx` serves gRPC. It does not provide a client. Use grpc-go's client, or generate one from the `.proto` file.

See also: [Unified Handlers](unified-handlers.md) and [GraphQL with REST](../graphql/with-rest.md).
