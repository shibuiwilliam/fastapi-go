# Reflection and Health

Three features help tools and operators to work with a gRPC service: server reflection, which lets a client learn the service from the server, the standard health service, and the `.proto` files that describe your services. This page shows how to turn each one on, and what to decide before production.

## Turn the features on { #turn-the-features-on }

You turn each feature on with an option of `grpcx.Of`. This example uses all three, on a code-first service:

{* examples/grpc-reflection/main.go region[imports,app] hl[12] title["main.go"] *}

* `grpcx.Reflection(true)` registers the reflection services `grpc.reflection.v1` and `grpc.reflection.v1alpha`.
* `grpcx.Health(true)` registers the `grpc.health.v1.Health` service.
* `grpcx.ProtoURL("/protos")` serves the `.proto` files over HTTP, on the REST port of the app.

All three are off by default. Run the example:

```sh
go run ./examples/grpc-reflection --port 8000
```

/// danger | Reflection and the .proto files tell clients the shape of your API
Reflection answers to any client that can reach the port, and the middleware of the app does not protect gRPC, so reflection has no authentication unless you add an interceptor. The `.proto` route shows the same information over HTTP. It is a plain REST route that `ProtoURL` adds with `AddRoute`, so the middleware of the app (authentication middleware, CORS, `TrustedHost`) does apply to it. The `Dependencies(...)` of the app do not, because a plain `http.Handler` route takes none. Both are useful in development. For production, turn them off unless you want them public, or reach them only on a network that you control. The options are off by default, so you decide when you add them.
///

## Reflection { #reflection }

With reflection on, tools such as `grpcurl` and Postman list the services and read the message types from the server, so you do not need the `.proto` file:

```sh
grpcurl -plaintext localhost:8000 list
```

```text
grpc.health.v1.Health
grpc.reflection.v1.ServerReflection
grpc.reflection.v1alpha.ServerReflection
hello.v1.Greeter
```

```sh
grpcurl -plaintext localhost:8000 describe hello.v1.Greeter
```

```text
hello.v1.Greeter is a service:
service Greeter {
  rpc SayHello ( .hello.v1.SayHelloRequest ) returns ( .hello.v1.HelloReply );
}
```

With the types known, `grpcurl` builds the request from JSON:

```sh
grpcurl -plaintext -d '{"name": "Ada"}' localhost:8000 hello.v1.Greeter/SayHello
```

```json
{
  "message": "Hello, Ada!"
}
```

Reflection works with a service that shares its handlers with REST and GraphQL as well. The last line of this registration, from [Unified Handlers](unified-handlers.md), turns it on:

{* examples/unified/main.go region[register-grpc] hl[7] title["main.go"] *}

The descriptors come from two places. The files that FastAPI Go generated for your code-first services come first, and the files that are linked into your binary come next. They are the services that `protoc` generated, and the well-known types such as `google/protobuf/timestamp.proto`. The descriptors of an app are its own, so two apps in one process, as in tests, do not see each other's services.

The descriptors do not carry comments. The comments that you gave with `grpcx.Description` appear only in the `.proto` text (see below), and `grpcurl describe` does not show them. A descriptor that `protoc` compiled does not keep the comments of its `.proto` file either.

## Health { #health }

The health service is the standard `grpc.health.v1.Health` of grpc-go, with `Check`, `Watch`, and `List`. When the server starts, the empty name, which stands for the server as a whole, and every registered service are `SERVING`:

```sh
grpcurl -plaintext localhost:8000 grpc.health.v1.Health/Check
```

```json
{
  "status": "SERVING"
}
```

Pass the name of a service in the request to ask about one service. Load balancers and orchestrators use this call to decide where to send traffic.

To change a status, use the `*grpcx.HealthServer` that `Server.Health()` returns. `Health()` returns `nil` when you did not pass `grpcx.Health(true)`. The main function of the example keeps that in a comment:

{* examples/grpc-reflection/main.go region[main] hl[3,4] title["main.go"] *}

* `SetServingStatus(name, status)` sets the status of one service. Use `NOT_SERVING` to ask load balancers to drain the service.
* `Shutdown()` sets all services to `NOT_SERVING`, and later `SetServingStatus` calls have no effect. `Resume()` sets all services back to `SERVING` and accepts `SetServingStatus` again.

/// warning | The status does not change when the server shuts down
FastAPI Go does not set `NOT_SERVING` for you when the server starts to shut down, because there is no hook between the health service and the shutdown of `uvicorn`. Call `Health().Shutdown()` yourself when your deployment relies on the health status to drain traffic. [Graceful Shutdown](../deployment/graceful-shutdown.md) explains the shutdown sequence.
///

## Export the .proto files { #export-the-proto-files }

For code-first services, the `.proto` file is an output. Clients in other languages generate their code from it. There are three ways to get the files.

**Over HTTP.** With `grpcx.ProtoURL("/protos")`, the app has two more routes. They are normal REST routes, and they are not in the OpenAPI document. `GET /protos` lists the files, and `GET /protos/{path}` returns one file as `text/plain`, or `404` for a file that is not listed:

```sh
curl http://localhost:8000/protos
```

```json
{"files":["hello/v1/hello.proto"]}
```

```sh
curl http://localhost:8000/protos/hello/v1/hello.proto
```

```proto
// Code generated by fastapi-go grpcx. DO NOT EDIT.
syntax = "proto3";

package hello.v1;

// Says hello.
service Greeter {
  // Greets one person.
  rpc SayHello(SayHelloRequest) returns (HelloReply);
}

message SayHelloRequest {
  string name = 1;
}

message HelloReply {
  string message = 1;
}
```

**With the command line.** `fastapi-go proto` runs your program in a special mode, and writes the files. It does not need `ProtoURL`, and it does not start the server. For example, `fastapi-go proto -o proto/` writes the files into the `proto/` directory, in their package paths. See [Exporting OpenAPI, Proto, and SDL](../cli/export.md).

**From Go.** `(*grpcx.Server).ProtoFiles()` returns the files as a slice of `grpcx.ProtoFile`, each with a `Path` and a `Source`. It builds the app first. A test can compare the result with a golden file, as the code-first example does, to notice a change of the wire format.

The file for a package holds all the services of the package and every message and enum that they reach. The file path follows the buf convention (`items.v1` becomes `items/v1/items.proto`).

For services that `protoc` generated, `ProtoFiles` rebuilds the file from the descriptor that is linked into the binary. It has no comments, and a file that is not proto3 is left out. The files that your files import are included, except the well-known types, and the reflection and health services are left out.

## Differences from grpc-go { #differences-from-grpc-go }

* **Reflection is an option of the server.** In grpc-go, you call `reflection.Register(server)`. Here, `grpcx.Reflection(true)` registers it and looks up the descriptors per app, so code-first services are found without registering anything globally.
* **The health service is initialized for you.** Every registered service starts as `SERVING`. With grpc-go's `health.Server`, you set the status of each service yourself.
* **Export is built in.** grpc-go has no counterpart for generating the `.proto` files from your code, since in grpc-go the `.proto` file comes first.

See also: [Code-First Services](code-first.md#the-generated-proto-file) and [Unified Handlers](unified-handlers.md).
