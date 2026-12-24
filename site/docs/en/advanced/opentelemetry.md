# OpenTelemetry

When your API is running, you want to know how much traffic it gets, which requests are slow, and where errors happen. This page shows how an app records traces, metrics, and logs with OpenTelemetry, and how to send them to a monitoring service.

OpenTelemetry is a set of standards and tools for collecting this data, which is called telemetry:

* **Traces** record single requests and the operations that handled them. Each timed operation is a span.
* **Metrics** are measurements that you summarize over time, such as response times and the number of requests in progress.
* **Logs** are records of events, such as a validation failure or an unhandled error.

The core of FastAPI Go knows nothing about OpenTelemetry. It has a small interface, `fastapi.Instrumentation`, and the `telemetry` package implements it with the OpenTelemetry SDK ([pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/telemetry)). You turn it on with the `fastapi.Telemetry` option. An app without that option pays nothing for telemetry, and a program that does not import `telemetry` does not depend on OpenTelemetry.

## What it records { #what-it-records }

For every HTTP request, an app that has telemetry records:

* **A server span** named `GET /items/{item_id}`, the method and the route pattern, with the attributes of the OpenTelemetry HTTP conventions: `url.path`, `url.scheme`, `http.request.method`, `http.route`, `http.response.status_code`, `server.address`, and others. The parent comes from the `traceparent` and `baggage` headers of the request.
* **Operation spans** below it: `fastapi.dependencies`, `fastapi.endpoint`, `fastapi.serialization`, and one `fastapi.background_task` for each [background task](../tutorial/background-tasks.md). Each has the attribute `code.function.name`.
* **Two metrics**: the histogram `http.server.request.duration`, in seconds, and the counter `http.server.active_requests`.
* **Two kinds of logs**: a warning, `fastapi.validation.failed`, when the request fails validation, and an error, `http.server.request.exception`, when a handler fails with an error that nothing handles.

A WebSocket connection has a span named `WS {route}` and the exception log `fastapi.websocket.exception`. The HTTP metrics cover HTTP only. A normal close of a WebSocket (the codes `1000` and `1001`) does not produce an error log.

A status `5xx`, a panic, a client that disconnects, and a response that never starts mark the server span as an error. An `HTTPException` below `500` and a validation error do not, because the app answered the client as it should.

## Turn it on { #turn-it-on }

An app is a normal app, with one more option. The route is:

{* examples/opentelemetry/main.go region[item,read-item] title["main.go"] *}

And the app gets `fastapi.Telemetry(telemetry.New())`:

{* examples/opentelemetry/main.go region[tutorial001,main] hl[2] title["main.go"] *}

`telemetry.New()` uses the global OpenTelemetry providers. It records a signal only if the provider of that signal is configured. If your program, or a telemetry library that you use, sets up a tracer provider before the app starts, the app uses it, and you get traces. If nothing is configured, the app does not observe the requests at all, and the cost is one check.

/// info | Technical details
The check is made for each request, because a library can set a global provider after the app was created. For a signal whose provider you gave with an option, the check passes at once.
///

You can already see a trace in a test. The `examples/opentelemetry` tests set a provider with an in-memory exporter and look at the spans of a request.

## Send the data to a monitoring service { #send-the-data-to-a-monitoring-service }

To send telemetry to a service, give the app an OTLP URL. OTLP is the OpenTelemetry protocol for sending telemetry, and a monitoring service or a collector accepts it. Use the base URL of the service for **HTTP with protobuf**, and set these environment variables, with your own URL:

```sh
export FASTAPI_OTEL_AUTO_CONFIGURE=true
export OTEL_SERVICE_NAME=my-api
export OTEL_EXPORTER_OTLP_ENDPOINT=https://collector.example.com
```

* `FASTAPI_OTEL_AUTO_CONFIGURE=true` turns on the automatic setup. Without it, the app uses the providers that already exist, and adds no exporter.
* `OTEL_SERVICE_NAME` names your app in the monitoring service.
* `OTEL_EXPORTER_OTLP_ENDPOINT` is the base URL. Traces go to `/v1/traces` under it, metrics to `/v1/metrics`, and logs to `/v1/logs`. A signal can have a URL of its own, in `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`, or `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`.

If the service needs credentials, set `OTEL_EXPORTER_OTLP_HEADERS` to the headers that it asks for. Then run the app, send a request, and look for `my-api` in the service. After the next export, you see a trace with a `GET /items/{item_id}` span, and the metrics.

/// danger | Keep the credentials in the environment
`OTEL_EXPORTER_OTLP_HEADERS` often holds an API key. Set it in the environment of the process, from your secret store, and do not write it into the code or into a file that is committed.
///

The automatic setup runs when the app starts (in `Startup`), and it follows these rules:

* It adds an OTLP exporter for each signal that is **enabled** and has a URL in the environment. `OTEL_SDK_DISABLED=true` turns it off. `FASTAPI_OTEL_AUTO_CONFIGURE` is compared with `true` without regard to case, and the option `telemetry.AutoConfigure(true)` or `(false)` wins over the variable.
* It supports `OTEL_TRACES_EXPORTER`, `OTEL_METRICS_EXPORTER`, and `OTEL_LOGS_EXPORTER` with the values `otlp` (the default) and `none`, and only the `http/protobuf` protocol. Another value is logged as a warning, and that signal is not set up. The app still starts.
* If there is no global provider for a signal, it creates an SDK provider with the exporter and registers it as the global one.
* If you gave a **tracer provider**, or one is already configured, it adds a span processor with the exporter to it, when the provider can take one.
* It does **not** change a **meter provider** or a **logger provider** that is already configured. The Go SDK cannot add a metric reader or a log processor to an existing provider. In that case the app logs a warning, and you configure the export of that provider yourself.

If another library already exports to the same destination, leave `FASTAPI_OTEL_AUTO_CONFIGURE` unset or set it to `false`, so that the data is not sent twice.

### Flush and stop { #flush-and-stop }

When the app shuts down, it flushes what the automatic setup added, so that the last spans, metrics, and logs leave before the process ends. With `uvicorn.Main`, the shutdown runs before the program exits, so you need nothing more.

If you stop and start servers yourself, for example with `uvicorn.Run`, which returns, or in a program that serves several apps, call `Close` on the `*telemetry.Instrumentation` when the process ends. `Close(ctx)` stops the exporters and the providers that the automatic setup created. It never shuts down a provider that you gave, or an exporter that you added yourself, and it is safe to call more than once. FastAPI does the same at exit, with `atexit`.

## Configure providers and exporters { #configure-providers-and-exporters }

A provider supplies the objects that record traces, metrics, or logs, and its configuration decides how the data is processed and exported. Instead of the global providers, you can pass your own to `telemetry.New` with `telemetry.WithTracerProvider`, `telemetry.WithMeterProvider`, and `telemetry.WithLoggerProvider`.

This example gives the app a tracer provider that prints every span in the terminal. The exporter is a small type that writes the spans of a batch:

{* examples/opentelemetry/main.go region[console-exporter] title["main.go"] *}

The app passes a provider that batches spans and sends them to that exporter. The batch processor sends the spans in the background, so the lifespan shuts the provider down when the app stops, which flushes the last batch:

{* examples/opentelemetry/main.go region[tutorial002] hl[2,4,7:9] title["main.go"] *}

A request to `/items/5` prints the spans of the request. The operation spans come first, because they end before the server span does:

```text
fastapi.dependencies trace_id=bd136bf7ef343c83d841aef52427fee9 span_id=49b719c9e4cdfe60 kind=internal
    code.function.name=main.readItem
fastapi.endpoint trace_id=bd136bf7ef343c83d841aef52427fee9 span_id=cd1152b783cf4bc2 kind=internal
    code.function.name=main.readItem
fastapi.serialization trace_id=bd136bf7ef343c83d841aef52427fee9 span_id=8de08ebd997d77da kind=internal
    code.function.name=main.readItem
GET /items/{item_id} trace_id=bd136bf7ef343c83d841aef52427fee9 span_id=a98c625ad2c9179a kind=server
    url.scheme=http
    http.request.method=GET
    network.protocol.version=1.1
    server.address=example.com
    server.port=80
    url.path=/items/5
    http.route=/items/{item_id}
    http.response.status_code=200
```

The IDs differ from run to run. All the spans share one `trace_id`, and the server span is the parent of the others.

The application or the library that creates a provider owns its shutdown. The app shuts down only the components that the automatic setup added.

/// warning
OpenTelemetry uses global providers by default, so an independent telemetry setup for a mounted sub-application is not guaranteed. A mounted app that has no `Telemetry` option is observed by the parent, and its routes are reported with the mount prefix. A mounted app that has its own `Telemetry` option does not record the same request twice.
///

## Trace the operations { #trace-the-operations }

By default, a request trace has spans for resolving the dependencies (and reading and validating the input), for running the handler, for serializing the response, and for each background task. The background task spans stay in the trace of the request, and they run after the response was sent, so they are not part of the measured response time.

The `fastapi.dependencies` span includes the time to read the body, because the app reads and checks the input in one step.

To record the HTTP request span only, turn the operation spans off:

{* examples/opentelemetry/main.go region[tutorial003] hl[2] title["main.go"] *}

## Choose what to record { #choose-what-to-record }

`telemetry.New` takes these options. All the switches are on by default:

| Option | Meaning |
|---|---|
| `telemetry.Tracing(bool)` | The server spans. |
| `telemetry.Metrics(bool)` | The HTTP request metrics. |
| `telemetry.Logs(bool)` | The validation and exception logs. |
| `telemetry.OperationSpans(bool)` | The spans below the server span. |
| `telemetry.Exclude(func(r *http.Request) bool)` | Skip the requests for which the function returns true. A mounted app does not observe them either. |
| `telemetry.AutoConfigure(bool)` | The automatic setup. The default comes from `FASTAPI_OTEL_AUTO_CONFIGURE`. |
| `telemetry.WithTracerProvider`, `WithMeterProvider`, `WithLoggerProvider` | Use these providers and not the global ones. |
| `telemetry.WithPropagator` | Read the parent of a request with this propagator. The default is the global one, or W3C trace context and baggage when none is set. |
| `telemetry.GraphQLDocument(bool)` | Add the text of GraphQL queries to the spans. Off by default. See [GraphQL and gRPC](#graphql-and-grpc). |

For example, this app records metrics and logs but no traces, and skips the health checks:

{* examples/opentelemetry/main.go region[health] hl[3:4] title["main.go"] *}

The unknown HTTP methods are collected as `_OTHER` in the metrics and the spans, with the original in `http.request.method_original`. The list of the known methods can be changed with `OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS`, as in the OpenTelemetry SDKs.

## What can leak { #what-can-leak }

Telemetry leaves your process, so decide what you send. These are the places that can hold sensitive data.

### The query string { #the-query-string }

The span attribute `url.query` holds the query string of the request, and the values of a few parameters are replaced with `REDACTED`: `X-Amz-Signature`, `X-Amz-Credential`, `X-Amz-Security-Token`, `sig`, and `X-Goog-Signature`. The set is the same as in FastAPI, and the names are compared **with case**.

/// danger | Other secrets in the query are recorded
`access_token`, `api_key`, `token`, `password`, and any other name are **not** redacted. A secret in the query string goes to your monitoring service in clear text, and into every log of the proxies on the way. Send secrets in a header, or in the body. If a route must take one in the query, use `telemetry.Exclude` to keep its requests out of telemetry.
///

### Error logs { #error-logs }

The exception logs hold the message of the error and its stack, and these can contain sensitive data, such as a value from an input or a query. Use a log processor of your provider to filter or redact the logs, or turn the logs off with `telemetry.Logs(false)`.

The validation warning has the route and the number of errors only. It never carries the invalid input.

### `TelemetryData` { #telemetrydata }

`telemetry.GetTelemetryData(ctx)` returns the `*fastapi.TelemetryData` of the request that is being handled: the request, the body, the parsed input values, and the validation errors, as far as the request has come. It is made for a **synchronous** span or log processor, for example a processor that adds a field of the input to the log record that it receives, through the context of the record.

* The data is **not** added to the exported spans or logs. If you export any of it, you apply your own capture and redaction rules first.
* Treat it as read-only. It holds the request and its body, so it can hold passwords and tokens.
* It returns `nil` outside an observed request, and after the request has finished, also for a context that you kept.
* Read it from the goroutine that calls your processor, in the same call. It is not safe to read from another goroutine.

## GraphQL and gRPC { #graphql-and-grpc }

The same `Telemetry` option covers the GraphQL and gRPC routes of the app.

**GraphQL.** For a schema that you mounted with `graphql.Mount`, each operation is a span below the server span of the request (`POST /graphql`), named from the operation, for example `query GetItem`, or `query` alone for an anonymous one. It follows the OpenTelemetry conventions for GraphQL:

| Span | Attributes |
|---|---|
| The operation | `graphql.operation.type`, and `graphql.operation.name` when it has a name. On a failure, `error.type`. |
| `fastapi.graphql.parse` and `fastapi.graphql.validate` | Only for a document that was not in the cache. |
| A resolver (with `graphql.TraceFields(true)`) | `graphql.field.coordinate` (for example `Query.item`), `graphql.field.name`, `graphql.field.type`, `graphql.field.path`. |

The text of the query, `graphql.document`, is **not** recorded by default. A query holds the literals that the client wrote, and it can carry personal data. Set `telemetry.GraphQLDocument(true)` only when you know that the queries are safe to export. The values of the variables are never recorded. A subscription is one span for the whole operation, and a batch has one span for each operation. See [GraphQL with REST](../graphql/with-rest.md) for how it fits in.

**gRPC.** A call on the same port is recorded with the **current** OpenTelemetry conventions for RPC, and not the older ones. The span is named `pkg.Service/Method`, and it has these attributes: `rpc.system.name` (`grpc`), `rpc.method`, `rpc.response.status_code` (the name of the status, such as `NOT_FOUND`), `error.type` (only for a failure), `server.address`, `server.port`, `network.peer.address`, and `network.peer.port`. The metric is the histogram `rpc.server.call.duration`, in seconds. The `http.*` and `url.*` attributes are not used for these calls.

/// warning | Dashboards that use the old RPC names
The older names, `rpc.system`, `rpc.service`, `rpc.grpc.status_code`, and `rpc.server.duration` (in milliseconds), are not produced. A dashboard or an alert that uses them does not see these calls. Metadata (including `authorization`) and the messages are never recorded.
///

A gRPC status such as `INTERNAL`, `UNAVAILABLE`, or `UNKNOWN` marks the span as an error. A status that tells the client that it made a mistake, such as `NOT_FOUND`, does not. See [Serving gRPC](../grpc/serving.md) for the transport.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An interface in the core, an implementation in a package.** In FastAPI, telemetry is built into the framework. In FastAPI Go you import `telemetry` and pass `fastapi.Telemetry(telemetry.New(...))`, which keeps OpenTelemetry out of programs that do not want it. Importing `telemetry` adds the OpenTelemetry SDK, and through the OTLP exporters, gRPC and protobuf, to your build.
* **The options are functions.** The `telemetry` dictionary of FastAPI is a list of options: `Tracing`, `Metrics`, `Logs`, `OperationSpans`, `Exclude`, `AutoConfigure`, and `WithTracerProvider`, `WithMeterProvider`, `WithLoggerProvider`. `Exclude` takes the `*http.Request`, not the ASGI scope.
* **The server span ends when the handler returns.** FastAPI ends it at the last message of the response body. The `fastapi.dependencies` span includes the time to read the body.
* **Go names in the attributes.** `code.function.name` is a Go function symbol such as `main.readItem`, `error.type` is the package path and the type name of the error, and `exception.stacktrace` is a Go stack.
* **The automatic setup cannot change an existing meter or logger provider.** The Go SDK has no way to add a metric reader or a log processor to a provider that exists. The setup creates the provider when none is set, and otherwise logs a warning and leaves it alone. Tracer providers can get a span processor.
* **`Close` replaces `atexit`.** Call it yourself when you do not use `uvicorn.Main`.
* **The propagator.** The default is the global propagator, or W3C trace context and baggage if it has no fields. `OTEL_PROPAGATORS` is not read.
* **A WebSocket that is rejected at the handshake** gets `http.response.status_code=403` on its span. FastAPI does not set it.
* **GraphQL and gRPC.** FastAPI has no GraphQL or gRPC support. The spans and metrics above are specific to FastAPI Go.

See also: [Intentional differences](../compatibility/differences.md).
