# Changelog

All notable changes to FastAPI Go are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project follows
[Semantic Versioning](https://semver.org/) with the v0.x rules described in the
[release guide](https://shibuiwilliam.github.io/fastapi-go/contributing/release/): a minor version
can break the API, and a patch version does not.

<!--docs:start releases-->

## Unreleased

The first release, v0.1.0, is in preparation.

### Stable track and experimental track

The root package, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`,
`settings`, `uvicorn`, the stable part of `schema`, the struct tags, and the CLI are the stable
track. `graphql`, `grpcx`, `telemetry`, and the engine API of `schema` (marked `Unstable:`) are the
experimental track and can change in v0.2.

### Breaking changes before v0.1.0

These renames were made before the first tag, so no code in a release is affected. They are listed
for people who followed `main`.

- `fastapi.Provide` and `fastapi.ProvideWithCleanup` take the type parameters `[T, In]`.
- Options that took no argument to turn something on now take a `bool`: `CookieSecure`,
  `CookieHTTPOnly`, `CookiePartitioned`, `schema.ExcludeUnset`, `schema.ExcludeDefaults`,
  `schema.ExcludeNone`, `settings.CaseSensitive`, `settings.IgnoreEmpty`, `settings.RedactInputs`.
- `MaxConcurrency` is `ProvideMaxConcurrency`. `RequestObserverFrom` is
  `RequestObserverFromContext`. `Operation` and its constants are `TelemetryOperation...`.
- `(*WebSocket).Shutdown` takes a `context.Context`. The close frame 1012 is always sent.
- `openapi.OpenIdConnect` is `openapi.OpenIDConnect`. `schema.Patch` and `PatchFrom` are
  `ApplyPatch` and `ApplyPatchFrom`. `fastapitest.WebSocketDenial` is `WebSocketDenialError`.
  `graphql.TraceFields` is `FieldSpans`.
- `ErrMultipartNotImplemented` is removed (it was never returned).

### Behavior differences

- The HTTP chunk boundaries of a streaming response are coalesced when the producer is fast. The
  bytes are identical. See [Compatibility differences](https://shibuiwilliam.github.io/fastapi-go/compatibility/differences/).

<!--docs:end releases-->
