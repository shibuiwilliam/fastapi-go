# CLI design (`cmd/fastapi-go`, P12-02)

- Status: implemented (P12-02, 2026-12-24). The findings of the independent review were fixed in P12-07 (the marker for the hidden flag in §4.5, `FASTAPI_GO_DEBUG` for `run`, validation in `new`, the path escape in `proto -o`, and others). The proposed additions to the decision log are in §9.
- Scope: the `fastapi-go` command (`dev`, `run`, `openapi`, `proto`, `sdl`, `vet`, `new`), the export mechanism on the app side (`(*App).Export` and the hidden flag), and the mapping table to fastapi-cli.
- The public documentation (`site/docs/*/cli/` in P14-16) uses this document as the source of facts.

## 1. Overview

```text
fastapi-go dev [PKG]      go build → start in development mode (debug, 127.0.0.1, rebuild and restart on changes)
fastapi-go run [PKG]      go build → start in production mode (0.0.0.0, no reload)
fastapi-go openapi [PKG]  start the app with --fastapi-go-export=openapi → format stdout into a file or stdout
fastapi-go sdl     [PKG]  same as openapi, for sdl
fastapi-go proto   [PKG]  same as openapi, for proto (receives JSON {path, source} and expands it into files)
fastapi-go vet [ARGS]     calls fastapi-go-vet (D-093)
fastapi-go new NAME       creates a skeleton with text/template + embed
```

- The target is a **main package** inside a Go module. `PKG` is the package argument for `go build` (default `.`), relative to the current directory. `main` must call `uvicorn.Main(app)`. In a main that passes its own `Config` to `uvicorn.Run`, the `dev`/`run` flags have no effect and export cannot be used.
- Dependencies are the standard library only (CLAUDE.md §12). Reloading uses `uvicorn.Reload` (polling with the standard library), and building uses `uvicorn.GoBuild`.
- Exit codes: 0 success, 2 usage error (same as click), 1 other failure. For `run` and `dev`, the program's exit code is used (128+n if it dies from signal n. A startup failure of `uvicorn.Main` gives 3).

## 2. `dev` and `run`

### 2.1 Processing

1. `go build -o <temporary directory>/app PKG`. On failure, print the compiler output prefixed with `Error:` and exit with code 1. `dev` also does not start unless the first build succeeds. For failures after startup, see §2.3.
2. Banner (stderr): the package, `Server started at http://host:port`, `Documentation at …/docs`, and for `dev`, a hint that production should use `fastapi-go run`.
3. `run`, and `dev --no-reload`: start the built program as a child process, connect stdout and stderr, and wait for it to exit. When SIGINT, SIGTERM, or SIGHUP is received, forward it to the child **only once**. The child is placed in **its own process group** (Unix). If a Ctrl+C from the terminal reaches both the parent and the child, uvicorn interprets the second SIGINT as a forced kill.
4. `dev` (with reload): `uvicorn.Reload(cfg, ReloadTarget{Build: GoBuild(PKG), Path: <first build>, Args: uvicorn flags})`. The parent (this CLI) binds the socket and holds it. The child receives it as a worker through `uvicorn.Main` (P8-11). Connections are not refused during restarts. Unix only (`Reload` on Windows returns `*ConfigError`). With `--no-reload`, it also works on Windows.

The arguments passed to the child are uvicorn flags (`--host`, `--port`, `--root-path`, `--proxy-headers`, `--forwarded-allow-ips`, `--workers`, and everything after `--`). The `--reload-dir` of `dev` is used only by the reloader (the parent) and is not passed to the child.

### 2.2 Environment variables

| Command | What is set | Reason |
|---|---|---|
| `dev` | `FASTAPI_ENV=development` (**kept if already set**) | fastapi-cli sets this for `dev`. It is used by `check_dir="auto"` in `Frontend` |
| `dev` | `FASTAPI_GO_DEBUG=1` (**kept if already set**. `--debug`/`--no-debug` override it) | `core.New` reads it as the default for debug (§5). The traceback page, the route list, and the build-failure page are enabled automatically in development |
| `run` | **Remove `FASTAPI_GO_DEBUG` from the child's environment** | So that a `FASTAPI_GO_DEBUG=1` left in the developer's shell does not enable the traceback page in production `run`. fastapi-cli's `run` also does not change `FASTAPI_ENV`. `Debug(true)` in the program's code is an explicit choice by the user, so it is not affected |
| `dev` / `run` | **Remove `FASTAPI_GO_EXPORT` from the child's environment** | The marker for the hidden flag (§4.5). So that the schema is not printed with `-- --fastapi-go-export=…` |

Before starting, `dev` prints `Warning: debug pages are exposed on a non-loopback address (HOST): …` to stderr when debug is enabled and `--host` is not a loopback address (`127.0.0.0/8`, `::1`, `localhost`). It does not print this with `--no-debug` or with `FASTAPI_GO_DEBUG=0` in the environment.

### 2.3 Build failures during reload

As specified for `uvicorn.Reload`, when a build fails, the **running program is kept**, and the compiler output is written to the log (`go build failed: …`). It is rebuilt on the next change.

### 2.4 Mapping to fastapi-cli

The original source of `fastapi-cli` is not in `.ref/` (`fastapi/cli.py` only delegates to `fastapi_cli.cli.main`). The table is based on FastAPI's public documentation (`fastapi-cli.md`, deployment/) and on memory of fastapi-cli's `--help`. **Rows marked "(unverified)" have not been checked against the actual fastapi-cli (`--help` or source).** They could not be checked on the web at the time of P12-07. Before the public documentation (P14-16) reuses them, check them against fastapi-cli's public documentation or source and correct them.

| fastapi-cli | fastapi-go | Difference |
|---|---|---|
| `fastapi dev [PATH]` | `fastapi-go dev [PKG]` | A Go package, not a PATH (.py). Default `.` |
| `fastapi run [PATH]` | `fastapi-go run [PKG]` | Same as above |
| `--entrypoint module:app`, `--app`, `[tool.fastapi] entrypoint` in `pyproject.toml` | None | The entry point is `main()` of the main package. There is no need to search for an `App` (choose the main with `PKG`) |
| `--host` (dev 127.0.0.1, run 0.0.0.0) | `--host` (same defaults) | |
| `--port` (8000) | `--port` (8000) | |
| `--reload / --no-reload` (dev defaults to on, run to off) | dev: `--reload / --no-reload` (default on). run: none | `run` has no reload (`No such option`) |
| (dev) watched directory is the cwd; whether `--reload-dir` exists **(unverified)** | `--reload-dir` (can be repeated) | Added in the Go version. The files `*.go`, `go.mod`, `go.sum`, `go.work` (excluding `*_test.go`) are watched by polling with stat |
| `--workers N` (run) **(unverified)** | run: `--workers N` | The supervisor of `uvicorn.Main` (Unix). Not available in dev (mutually exclusive with reload) |
| `--root-path` | `--root-path` | Passed to `--root-path` of `uvicorn.Main` |
| `--proxy-headers / --no-proxy-headers` (default on) **(unverified)** | Same | Passed to the child only when specified (if not specified, uvicorn's default, on, applies) |
| `--forwarded-allow-ips` | Same | |
| Other uvicorn options (fastapi-cli does not have some of them) | Write them after `--` | `fastapi-go run -- --log-level debug --ssl-certfile c.pem …`. All flags of `uvicorn.Main` (use the program's `--help`, not `fastapi-go run -- --help`) |
| `FASTAPI_ENV=development` (set by dev) **(unverified)** | Same | Kept if already set |
| (dev does not enable debug) | dev sets `FASTAPI_GO_DEBUG=1` | Added in the Go version (the debug route list and traceback from P12-04). Stop it with `--no-debug` |
| `fastapi cloud`, `fastapi login`, etc. | None | Out of scope |
| Startup message (with rich decoration and emoji) | Undecorated `FastAPI Go  Starting development server` | The same information (package, URL, docs, tip) |
| uvicorn logs (`Will watch for changes in these directories`, `Started reloader process [pid] using StatReload`) | Same (emitted by `uvicorn.Reload`. `WatchFiles` is `StatReload`) | |

## 3. `new`

`fastapi-go new NAME [--module PATH] [--version V] [--replace PATH] [--no-tidy]`.

- `NAME` is a directory. It is created. If it already exists and is empty, it is used as is. If it is not empty, it is an error. The name is the last element and matches `[A-Za-z0-9][A-Za-z0-9._-]*`. The title is derived from it, for example `my-app` → `My App`. **`new .` creates the project in the current directory**, and the name is that directory's name (if the directory is not empty, the error says "not empty", exit code 1).
- **`--module` and `--version` are validated.** The values are written to `go.mod`, so if a newline, a space, or a quote got through, a directive could be injected. The module path follows the rules of `golang.org/x/mod/module.CheckPath`, except that the requirement for a `.` in the first element is dropped (so that `go mod init myapp` passes). It must be non-empty, must not start with `-`, its elements separated by `/` must be non-empty and must neither start nor end with `.`, and the characters are only ASCII letters, digits, and `-._~`. The version is `latest` (`require` is not written, and `go mod tidy` decides), or `vX.Y.Z` (with `-pre` or `+meta`), or a pseudo-version (`v0.0.0-20060102150405-abcdefabcdef` fits the pre-release form). If the value is invalid, exit with code 2 and do not create the directory.
- Generated files: `go.mod`, `main.go` (`/` and `/items/{item_id}`, `newApp()` and `uvicorn.Main`), `main_test.go` (`fastapitest`), `README.md`, and `.gitignore`. The templates are `cmd/fastapi-go/templates/*.tmpl` (`embed`).
- The version in the `require` of `go.mod` is `--version`. Without it, it is the module version of the CLI itself (when installed with `go install …@vX`). If `--replace` is given, it is `v0.0.0`. Otherwise, the version is not written and `go mod tidy` decides. `--replace` is made an absolute path and a `replace` directive is added (for development and testing).
- Finally, `go mod tidy` runs (skip it with `--no-tidy`). A failure is a warning, and the exit code is 0.

## 4. Export (`openapi`, `proto`, `sdl`)

### 4.1 Decision: exporter on App and a hidden flag

To extract the schema and services of an app from the CLI, two options were compared: (a) send a request to the `graphql_sdl` route inside the process (the recommended option in graphql.md §8.6.9), and (b) **have the App register an exporter and call it through a hidden flag of `uvicorn.Main`**. **(b) is adopted.**

| Point | (a) Internal request to a route | (b) Exporter (adopted) |
|---|---|---|
| `Introspection(false)` | 404. The GraphQL side would need a mechanism to skip the check under the hidden flag | No effect (the exporter calls `Schema.SDL()` directly) |
| `SDLEndpoint(false)` (default) | No route, so it cannot be extracted | No effect |
| gRPC `.proto` | Only apps with `ProtoURL` enabled can provide it (disabled by default) | Calls `ProtoFiles()` directly |
| Authorization (`Dependencies`) | Applies to the route's authorization | Not relevant, because it runs locally as the developer |
| Multiple mounts | Route names collide at `graphql_sdl` | Can be chosen by label (the mount path) |
| Public API | Not needed | `(*App).Export`, `(*App).ExportKinds`, `uvicorn.Exporter` |

### 4.2 Protocol

- Hidden flag `--fastapi-go-export=SPEC` (`--fastapi-go-export SPEC` also works). It is processed **only when the environment variable `FASTAPI_GO_EXPORT=1` is set** (the marker. The CLI sets it for the child) (§4.5). If the flag is passed without the marker, the program does not ignore the flag and start normally (that is, bring up the server). Instead, it prints `Error: the option '--fastapi-go-export' is only valid when the program is started by the fastapi-go CLI …` to stderr, exits with **exit code 2**, and prints nothing to stdout. When the marker is present, `uvicorn.Main` finds the flag before the option table. If `h` is a `uvicorn.Exporter` (`Export(spec string, w io.Writer) error`, which `*fastapi.App` satisfies), it calls `Export` with stdout as the writer and exits without starting the server (it does not appear in `--help`, and `ParseFlags` does not accept it). Other flags are not examined.
- Exit codes: 0 on success. 1 if `Export` fails (`Error: …` to stderr). 1 if `h` is not an `Exporter`. 2 if there is no value. 2 if the marker is absent (this is checked before the missing-value check).
- `SPEC` is `kind` or `kind:label`.
  - `openapi`: built in. It outputs the bytes of `App.OpenAPIJSON()` (the same as the body of `GET /openapi.json`. It is also output with `OpenAPIURL("")`). It takes no label (`openapi:x` gives the error "the kind "openapi" takes no label").
  - `sdl`: `graphql.Mount` registers it in the `ExtInputs` of that mount (`(*ExtInputs).AddExport`). The App builds, then walks the routes, and uses as the label the **path (including the include prefix)** of the first route that has `ExtInputs`. The output is `Schema.SDL()`.
  - `proto`: `grpcx.Of(app)` registers it with `core.AddExporter(app, "proto", "", …)`. The output is JSON `[{"path": "...", "source": "..."}]` (`ProtoFiles()`).
  - If there are several of the same kind and no label is given, it is an error (`choose one of sdl:/a, sdl:/b`). `sdl --schema /graphql` becomes `sdl:/graphql`.
- `Export` runs `Build`, but does **not** run `Startup` (no lifespan and no DB connection).

### 4.3 CLI side

- `go build`, then add `FASTAPI_GO_EXPORT=1` to the environment and run `exe --fastapi-go-export=SPEC` (`--timeout`, default 1 minute. If it is exceeded, the process is killed and the `timed out` error is returned). When stopped by SIGINT or SIGTERM (Ctrl+C), it prints `Interrupted: the … export was stopped.` and exits with code 130 (it does not print `context canceled`). It captures stdout and **passes stderr through unchanged**. If the program writes other output to stdout, the result breaks (this is noted in the README).
- `openapi`: writes the output with a newline added at the end. `--indent N` uses `json.Indent` (it keeps the key order). `-o` also creates directories.
- `sdl`: `-o`, `--schema`.
- `proto`: with `-o DIR`, it expands the files to their paths and prints `wrote …` to stderr. Paths that leave the directory (absolute paths, `..`) are rejected with `filepath.IsLocal`. **Escapes through symbolic links** (writing under `DIR/link -> outside`, and overwriting an existing file through a link) are rejected with `os.Root` (`MkdirAll` and `WriteFile` of Go 1.25). Using a link for `-o` itself is allowed, because the user specified it. **Rather than checking first and then writing, `os.Root` resolves each step** (so it is also robust against swaps between the check and the write). Without `-o`, the output is concatenated to stdout (if there are several files, `// file: PATH` is placed before each one).

### 4.4 Conventions for extension packages

In `graphql/` and `grpcx/`, only `bridge*.go` may import `core` (depguard). `grpcx/bridge_export.go` calls `core.AddExporter`. `graphql/export.go` does not import `core`, and uses only the `AddExport` method of the bridge (`bridge.x`). `core.AddExporter` and `(*ExtInputs).AddExport` are marked `//fastapi:internal` (`core/export_cli.go`).

### 4.5 Threat model: hidden flag and marker (P12-07)

- **Problem (finding of the independent review of P12-02)**: the hidden flag **bypasses** `Introspection(false)` (the GraphQL schema must not be extracted), `OpenAPIURL("")` (OpenAPI is not published), and the default disabling of `ProtoURL` (`.proto` is not published), and prints the entire schema to stdout. If the flag were always enabled without a marker, anyone who **can start** the production binary (someone who replaces the container's `command`/`args`, `docker run IMAGE --fastapi-go-export=sdl`, `kubectl exec`, someone who can write a systemd unit or a supervisor template, a startup script that passes arguments after `--`) could get a schema that cannot be extracted over HTTP. The meaning of `Introspection(false)` (the schema is not disclosed) would break just by controlling argv.
- **Countermeasure**: `uvicorn.Main` processes the flag only when the environment variable `FASTAPI_GO_EXPORT=1` is set. Only the CLI (`openapi`, `sdl`, `proto`) sets the marker for the child, and `dev` and `run` **remove** it from the child's environment (so that `-- --fastapi-go-export=…` does not print the schema even if it remains in the developer's shell). If the flag is present without the marker, it exits with code 2, does not print the schema, and does not start the server. (If the flag were silently ignored and the program started normally, automation that expects an export would start production without noticing.) The value may be `1`; it need not be a fixed non-trivial string. **It is not a secret.**
- **Remaining scope (accepted)**: anyone who can control both the environment variables and argv (anyone who can start the process as the same user) can add the marker and get the schema. Such a person has the executable itself, so they can also get the schema (the type definitions) with `strings` or a debugger. The purpose of the countermeasure is to close the path where only arguments are passed and the path reachable from HTTP. It is not to stop a local attacker who has the same privileges.
- **For the same reason**: no flag is added to the public API (`Exporter` has only `Export(spec, w)`). `uvicorn.Run` does not process it (§8). The same description is also placed in graphql.md §8.6.9.

## 5. Default for debug (`FASTAPI_GO_DEBUG`)

`core.New` decides the default for `debug` by whether `FASTAPI_GO_DEBUG` is true (`1 true t yes y on`). The `Debug(true|false)` option always wins. This does not exist in FastAPI (FastAPI's `fastapi dev` does not enable debug). So that it is not enabled by mistake in production, only `dev` sets it. **`run` removes `FASTAPI_GO_DEBUG` from the child's environment** (even if the developer's shell still has `export FASTAPI_GO_DEBUG=1`, the traceback page does not appear in production with `fastapi-go run`. P12-07). When the binary is started directly (`./app`, a container), the environment variable takes effect as is, so do not set `FASTAPI_GO_DEBUG` in the production environment. `dev` warns when it enables debug on a non-loopback address (§2.2).

## 6. `vet`

It looks for `fastapi-go-vet` (a separate module, D-093) in the same directory as the CLI executable, then in `PATH`, runs it with the arguments (default `./...`), and returns its exit code. If it is not found, it shows `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@latest  # pin a version (@vX.Y.Z) in CI` and exits with code 1. (`fastapi-go-vet` is a separate module, and its version does not match the CLI's, so the CLI version is not reused. The comment prompts pinning a version.) `--help` shows `@VERSION`.

**Installation and `replace` (D-093, D-109 f)**: `fastapi-go-vet` is a separate module that depends on `golang.org/x/tools` (`cmd/fastapi-go-vet/go.mod`). It is separated to keep the core to the standard-library-only rule (CLAUDE.md §12). Its tags are separate too: `cmd/fastapi-go-vet/vX.Y.Z`.
- Users: `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z` (pin the version in CI. With `@latest`, a build that passed yesterday can fail because of a new check).
- Working tree during development: `go.mod` refers to the root with `replace` (`../..`). `go install …@vX` rejects a module that has `replace`, so **a tag cannot be created in this form as it is**. In the working tree, install with `(cd cmd/fastapi-go-vet && go install .)`. (`go install ./cmd/fastapi-go-vet` from the root does not work, because it is a separate module.)
- Release: remove `replace`, `require` the root version, and tag the root first, then `cmd/fastapi-go-vet`. After that, confirm that `go install …@vX.Y.Z` succeeds from a temporary directory (the procedure is in P13-14).

## 7. Tests

`cmd/fastapi-go/cli_test.go`: `TestMain` builds the CLI and tests it with real processes (with `-short`, tests that use go are skipped).
- `new` → `dev` (the first response is 200, debug and `FASTAPI_ENV`, a source change triggers a rebuild and a new response, a broken change keeps the old version and logs `go build failed`, and SIGINT exits with code 0).
- `run` (the output of `openapi` matches `GET /openapi.json`), exit code 3 for a startup failure, and a first-build failure of `dev`.
- `openapi`, `sdl`, and `proto` use `cmd/fastapi-go/testdata/exportapp` (REST, GraphQL with `Introspection(false)`, and code-first gRPC). The timeout is tested with `testdata/hang`.
- `vet` uses a stub on `PATH`.
- P12-07: a hidden flag without the marker exits with code 2 and empty stdout (`uvicorn/export_test.go` and the real process of the built `exportapp`); `dev` and `run` do not pass `FASTAPI_GO_EXPORT`; `run` does not enable debug even when `FASTAPI_GO_DEBUG=1` is set (`testdata/modeapp` reports it with `GET /mode`); `dev` enables it; `--no-debug`; unit tests of `serveEnv` and `serveWarnings`; validation of `--module` and `--version` in `new` (a newline cannot inject a directive) and `new .`; path escapes of `proto -o` (`..`, absolute paths, a directory link, a file link); the exit codes of `runProgram` (`128+n`) and signal forwarding (`proc_unix_test.go`, Unix only); export during Ctrl+C (`unit_test.go`).

## 8. Compatibility and limitations

- `--entrypoint`, `--app`, `[tool.fastapi]` in `pyproject.toml`, and `fastapi cloud` of fastapi-cli are out of scope (docs/compat.md §4.66).
- **Orphaned children**: if the CLI dies from SIGKILL (including the OOM killer), the children of `run` and `dev --no-reload` (which are in their own process group) remain. On Linux, `Pdeathsig=SIGKILL` takes the children down with the parent (`runProgram` pins the goroutine that it starts to an OS thread, so the end of that thread means the end of the CLI). On platforms other than Linux, such as macOS, there is no equivalent mechanism. This is a **known limitation** (the child does not detect the death of the parent). The child of `dev` (with reload) is started by `uvicorn.Reload`, so `Pdeathsig` does not apply to it, and it can remain even on Linux (an issue on the `uvicorn.Reload` side). SIGINT, SIGTERM, and SIGHUP are forwarded, so children do not remain after normal stops.
- Windows: `dev` (with reload) is not supported. `run`, `dev --no-reload`, export, and `new` work, but they are not verified in CI.
- A main that passes its own `Config` to `uvicorn.Run` does not process the hidden flag (it is processed only at the entry of `Main`). If you wrap an `http.Handler` and pass it to `Main`, it does not implement `Export`, so `openapi` and the others fail (pass the `*fastapi.App`).

## 9. Proposed additions to the decision log

| ID | Content |
|---|---|
| D-104 | P12-02 (strengthened in P12-07: the hidden flag is processed only when the environment variable `FASTAPI_GO_EXPORT=1` is set, and otherwise exits with code 2. §4.5): export from `fastapi-go` uses the App's exporter (`(*App).Export(spec, w)`. `openapi` is built in, and extensions add `sdl` and `proto` with `AddExporter` and `(*ExtInputs).AddExport`, both marked `//fastapi:internal`), called through the hidden flag `--fastapi-go-export=SPEC` of `uvicorn.Main`. The option recommended in graphql.md §8.6.9 (an internal request to the `graphql_sdl` route) is not adopted, because it cannot extract the schema with `Introspection(false)` and `SDLEndpoint(false)` (default). gRPC is not handled that way either, because `ProtoURL` is disabled by default. The public API additions are `(*App).Export`, `(*App).ExportKinds`, and `uvicorn.Exporter`. |
| D-105 | P12-02 (strengthened in P12-07: `fastapi-go run` removes `FASTAPI_GO_DEBUG` from the child's environment, and `dev` warns on non-loopback addresses. §2.2 and §5): adds `FASTAPI_GO_DEBUG` (if true, the default of debug in `core.New` is true. The `Debug()` option takes precedence), which `fastapi-go dev` sets. FastAPI's `fastapi dev` does not enable debug, but the Go version makes the P12-04 development experience (traceback and route list) automatic in dev. |
