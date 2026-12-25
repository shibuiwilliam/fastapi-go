# P12 Observability, CLI, and DX (M7)

The index is [`PLAN.md`](../../PLAN.md). The format and operating rules are in `CLAUDE.md` §13. Only the orchestrator edits this file.

- [x] **P12-01** telemetry — deps: P5-07, P9-05 — agent: `impl` (2026-12-24 done. telemetry (the Instrumentation in core and the telemetry package, otel v1.46.0). Reviewed (the major finding is only recorded in compat.md. Resolved))
  - Content:
    - Put only the `Instrumentation` interface in core (zero dependencies).
    - Implement OTel in the `telemetry` package.
      - Server span: the name is `"{METHOD} {http.route}"`, attributes, and redaction of sensitive values in the URL query.
      - Operation span: dependencies, endpoint, serialization, background_task.
      - Metrics: duration histogram, active requests.
      - Logs: validation.failed, exception.
    - Automatic setup through the environment variable `FASTAPI_OTEL_AUTO_CONFIGURE`, exclude, `GetTelemetryData`.
  - DoD: The equivalent of advanced/opentelemetry passes (verified with an in-memory exporter).
- [x] **P12-02** `cmd/fastapi-go` — deps: P8-11, P4-05 — agent: `impl` (2026-12-24 done. cmd/fastapi-go (dev, run, openapi, proto, sdl, vet, new). e2e tests with real processes pass. Under review)
  - Content:
    - Subcommands: `dev` (reload, debug, 127.0.0.1), `run`, `openapi` (export), `proto`, `sdl`, `new` (scaffold generation).
    - On the app side, provide a mechanism to export through a hidden flag.
  - DoD: The e2e test of each subcommand passes. The docs contain the mapping table against fastapi-cli.
- [x] **P12-03** `fastapi-go vet` analyzer — deps: P2-05 — agent: `impl` (2026-12-24 done. cmd/fastapi-go-vet (separate module. D-093). The rules for pb are provisional (to be reviewed in P11). Built into the vet-module target of the Makefile and into CI.)
  - Content: Use go/analysis. Detect typos in tags, mismatches of path parameters, type mismatches of constraint tags, and missing `pb` tags.
  - DoD: analysistest passes.
- [x] **P12-04** Developer experience in debug mode — deps: P2-09 — agent: `impl` (2026-12-24 done. Debug route list and build failure page (the traceback was implemented in P2-09).)
  - Content: Traceback page, a route list shown at startup, and readable formatting of definition errors.
  - DoD: Checked by eye and with golden files.
- [x] **P12-05** Documentation for debugging and testing — deps: P2-13 — agent: `docs` (2026-12-25 done. examples/async-tests (parallel, WithT, stream, synctest, real server) and the page. Fact-check review done. tutorial/testing and debugging are completed in P14-09.)
  - Content: Write the Go versions of the guides for tutorial/debugging and testing, and advanced/async-tests (for example, how to use Delve).
  - DoD: The docs are published.
- [x] **P12-06** SQL database guide — deps: P3-05 — agent: `impl→docs` (2026-12-24 done. examples/sql-databases-sqlite (independent module, modernc.org/sqlite v1.59.0). Matches the golden (002) from the real FastAPI+SQLModel. The public page is P14-09.)
  - Content: Equivalent of tutorial/sql-databases. Combine database/sql with lifespan and yield dependencies. Put an independent go.mod on the examples side.
  - DoD: There is a sample and tests.
- [x] **P12-07** Fix the review findings of P12-02 — deps: P12-02 — agent: `impl` (2026-12-24 done. Fixed the CLI review findings (the marker FASTAPI_GO_EXPORT for the hidden flag, run does not inherit debug, validation in new, path escape in proto -o).)
  - Content: (1) The hidden flag `--fastapi-go-export` is processed by `uvicorn.Main` only when the CLI sets the environment variable marker (for example `FASTAPI_GO_EXPORT=1`). (So the schema is not printed for arguments to a production binary.) (2) `FASTAPI_GO_DEBUG` inherited by `run` does not enable debug (`run` removes it from the environment, or sets it explicitly to 0 in `serveEnv`). `dev --host 0.0.0.0` shows a warning. Record the differences of dev, the export flag, and `FASTAPI_GO_DEBUG` in compat.md. (3) Validate `--module` and `--version` of `new` (reject newlines, spaces, and invalid module paths). (4) Tests: `run` does not enable debug, a unit test of `serveEnv`, rejection of path escape in `proto -o`, signal forwarding and exit codes of 128+n. (5) nit: nil check order in `proc_unix.go`, the error message of `Export("openapi:x")`, `new .`, the Ctrl+C message, symbolic links in `proto -o`, and `@latest` in `vet`. (6) Mark the unverified claims in the mapping table in cli.md §2.4 as "unverified" (confirm them before P14-16 reuses them).
  - DoD: Regression tests. `go test -race -count=3 ./cmd/fastapi-go`.
