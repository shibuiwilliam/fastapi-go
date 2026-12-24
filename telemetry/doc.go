// Package telemetry integrates OpenTelemetry traces, metrics and logs with an App
// (FastAPI: fastapi.telemetry, FastAPI(telemetry={...}); docs/design/telemetry.md). It is
// an extension package: the core of the framework has only the fastapi.Instrumentation
// interface and does not import OpenTelemetry, and this package, which does, implements it.
//
//	tel := telemetry.New() // the global OpenTelemetry providers
//	app := fastapi.New(fastapi.Telemetry(tel))
//
// For every HTTP request and WebSocket connection the App records
//
//   - a server span named "{METHOD} {http.route}" ("WS {route}" for a WebSocket) with the
//     attributes of the OpenTelemetry HTTP semantic conventions; the values of the query
//     parameters that carry signatures are replaced by REDACTED;
//   - operation spans below it: fastapi.dependencies, fastapi.endpoint,
//     fastapi.serialization and one fastapi.background_task for each background task (they
//     run after the response, in the same trace);
//   - the metrics http.server.request.duration and http.server.active_requests (HTTP only);
//   - logs: fastapi.validation.failed (a warning with the number of errors and the route,
//     never the invalid input) and http.server.request.exception /
//     fastapi.websocket.exception (an error with the exception, its message and its stack).
//
// The providers are the global ones unless WithTracerProvider, WithMeterProvider and
// WithLoggerProvider give others. A signal whose provider is not configured is not
// recorded, and a request for which no signal is recorded is not observed at all. Tracing,
// Metrics, Logs and OperationSpans turn parts off; Exclude skips requests (a health check).
//
// With FASTAPI_OTEL_AUTO_CONFIGURE=true (or AutoConfigure(true)) the App adds OTLP
// http/protobuf exporters, configured with the OTEL_EXPORTER_OTLP_* environment variables,
// when it starts, and flushes them when it stops. Call Close when the process ends to stop
// them.
//
// GetTelemetryData gives a synchronous log or span processor the data of the request that
// is being handled: the request, the body, the parsed input and the validation errors.
//
// Differences from FastAPI are listed in docs/design/telemetry.md and docs/compat.md: the
// server span ends when the handler returns, code.function.name and error.type are Go
// names, and the Go SDK cannot add a metric reader or a log processor to a provider that
// exists, so the automatic setup creates the meter and logger provider itself or leaves the
// provider alone.
package telemetry
