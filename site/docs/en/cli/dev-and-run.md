# Dev and Run

`fastapi-go dev` runs your program while you write it, and rebuilds and restarts it when you change a Go file. `fastapi-go run` builds it and starts it the way a server would. They are the counterparts of `fastapi dev` and `fastapi run`.

Both commands act on the main package in the current directory, and that package must call `uvicorn.Main` with your app. See [what the command expects](index.md#what-the-command-expects).

## Develop with `dev` { #develop-with-dev }

Start the development server in the directory of your module:

```sh
fastapi-go dev
```

The command builds the program, starts it, and watches your source files:

```text
fastapi-go dev: building .

 FastAPI Go  Starting development server

   package  .
    server  Server started at http://127.0.0.1:8000
    server  Documentation at http://127.0.0.1:8000/docs
       tip  Running in development mode, for production use: fastapi-go run

INFO:     Will watch for changes in these directories: ['/home/user/code/demo-app']
INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)
INFO:     Started reloader process [10392] using StatReload
INFO:     Started server process [10776]
INFO:     Waiting for application startup.
```

The lines that start with `INFO:` come from the `uvicorn` package, in the format of uvicorn. Press `Ctrl+C` to stop the server. The command exits with code `0` after a graceful shutdown.

`dev` does five things:

1. It runs `go build` for the package. If the build fails, it prints the compiler's output and exits with code `1`, and it does not start.
2. It sets `FASTAPI_ENV=development`, unless the variable is already set.
3. It sets `FASTAPI_GO_DEBUG=1`, which turns on [debug mode](#debug-mode) unless your code decides otherwise.
4. It listens on `127.0.0.1`, port `8000`.
5. It watches your source files. When one changes, it builds the program again and restarts it.

### Reload { #reload }

The command watches `*.go`, `go.mod`, `go.sum`, and `go.work`, except `*_test.go`. It checks the files at an interval (it polls with `stat`, as the `StatReload` of uvicorn does), so it does not depend on the file system of the platform, and it adds no dependency. The current directory is watched. Use `--reload-dir` to watch other directories, for example a module that you replaced with a local copy. The option can be repeated.

The parent process (the command) opens the listening socket and keeps it. The server that it restarts receives the socket. Connections that arrive while the new build starts are not refused.

A build that fails does not stop the app. The running program stays, the compiler's output goes to the log, and the next change builds again:

```text
WARNING:  StatReload detected changes in 'main.go'. Reloading...
ERROR:    Build failed, keeping the running version:
go build failed: exit status 1
# demo-app
./main.go:44:10: undefined: fastapi.Gett
```

Reload works on Unix systems only. On Windows, use `fastapi-go dev --no-reload`.

### Debug mode { #debug-mode }

In debug mode an unhandled error or panic is answered with a traceback page instead of a plain `500`, and a request to an app that failed to build is answered with the list of definition errors. When the app starts, it logs a reminder and its route table:

```text
2026/12/24 16:11:05 INFO fastapi: debug mode is on: tracebacks are shown to clients, use it for development and never in production
6 route(s):
  GET,HEAD  /openapi.json          openapi
  GET,HEAD  /docs                  swagger_ui_html
  GET,HEAD  /docs/oauth2-redirect  swagger_ui_redirect
  GET,HEAD  /redoc                 redoc_html
  GET       /                      root
  GET       /items/{item_id}       read_item
```

The page shows the panic value, file paths, and source code. It does not show header values or the query string. See [Debugging](../tutorial/debugging.md) for the page itself.

/// danger | Do not expose debug pages
Anyone who can reach the server can read the traceback pages. The default host of `dev` is `127.0.0.1`, so only your machine can. If you pass a host that is not a loopback address, such as `--host 0.0.0.0` to reach the server from another machine or a container, the command prints a warning before it starts:

```text
Warning: debug pages are exposed on a non-loopback address (0.0.0.0): anyone who can reach it sees tracebacks and the route list. Use --host 127.0.0.1 or --no-debug.
```

Use `--no-debug` together with a public host, or do not use `dev` there. The warning is not printed when you pass `--no-debug`, or when `FASTAPI_GO_DEBUG=0` is in your environment.
///

How `dev` decides:

* `--debug` and `--no-debug` set the variable for the program. They override a value in your shell.
* Without them, `dev` sets `FASTAPI_GO_DEBUG=1` only if the variable is not already set, so `FASTAPI_GO_DEBUG=0 fastapi-go dev` runs without debug mode.
* `fastapi.Debug(true)` and `fastapi.Debug(false)` in your code always win over the variable. The variable only decides the default.

The variable is read when the app is created, and it accepts `1`, `true`, `t`, `yes`, `y`, and `on` as true.

### Options of `dev` { #options-of-dev }

| Option | Default | Meaning |
|---|---|---|
| `--host TEXT` | `127.0.0.1` | The host to bind to. |
| `--port INTEGER` | `8000` | The port to bind to. |
| `--reload` / `--no-reload` | reload | Rebuild and restart when a file changes. |
| `--reload-dir PATH` | the current directory | A directory to watch. Repeat it for several. |
| `--root-path TEXT` | none | The root path of an app behind a proxy. See [Behind a Proxy](../advanced/behind-a-proxy.md). |
| `--proxy-headers` / `--no-proxy-headers` | the server's default (on) | Trust `X-Forwarded-*` headers from `--forwarded-allow-ips`. |
| `--forwarded-allow-ips TEXT` | the server's default | The proxies to trust. |
| `--debug` / `--no-debug` | debug | Turn debug mode on or off for the program. |

Everything after `--` goes to your program, which reads it as flags of the `uvicorn` package:

```sh
fastapi-go dev -- --reload-delay 1 --log-level debug
```

`--reload-dir` is used by the command only, and it is not passed on to the program. `--workers` is not an option of `dev`, because workers and reload cannot be used together.

## Run with `run` { #run-with-run }

Use `run` to start the program the way a server does:

```sh
fastapi-go run
```

```text
fastapi-go run: building .

 FastAPI Go  Starting production server

   package  .
    server  Server started at http://0.0.0.0:8000
    server  Documentation at http://0.0.0.0:8000/docs

INFO:     Started server process [16018]
INFO:     Waiting for application startup.
INFO:     Application startup complete.
INFO:     Uvicorn running on http://0.0.0.0:8000 (Press CTRL+C to quit)
```

It builds the program, listens on `0.0.0.0`, does not reload, and does not turn on debug mode. The server is reachable from other machines, so run it behind a proxy or a firewall, as you would any server.

`run` removes `FASTAPI_GO_DEBUG` from the environment of the program. A `FASTAPI_GO_DEBUG=1` that is left in your shell therefore cannot turn on the traceback pages. A call to `fastapi.Debug(true)` in your code is your own decision, and it still applies.

| Option | Default | Meaning |
|---|---|---|
| `--host TEXT` | `0.0.0.0` | The host to bind to. |
| `--port INTEGER` | `8000` | The port to bind to. |
| `--workers INTEGER` | one process | The number of worker processes. See [Server Workers](../deployment/server-workers.md). |
| `--root-path TEXT` | none | The root path of an app behind a proxy. |
| `--proxy-headers` / `--no-proxy-headers` | the server's default (on) | Trust `X-Forwarded-*` headers from `--forwarded-allow-ips`. |
| `--forwarded-allow-ips TEXT` | the server's default | The proxies to trust. |

```sh
fastapi-go run --workers 4 -- --timeout-graceful-shutdown 30
```

`run` has no `--reload`. If you try it, the command answers with an error.

### Signals and exit codes { #signals-and-exit-codes }

`run` (and `dev --no-reload`) starts your program as a child process, with the same input and output. The child is in a process group of its own. When you press `Ctrl+C`, the terminal sends the signal to the command only, and the command passes `SIGINT`, `SIGTERM`, or `SIGHUP` on to the child **once**. The server treats a second `SIGINT` as a request to stop at once, so the command makes sure that it receives one.

The exit code of the command is the exit code of the program. A program that a signal ended gives `128` plus the number of the signal. A server that cannot start, for example because the port is taken, exits with code `3`.

/// warning | An orphaned program after a hard kill
If something kills the command itself with `SIGKILL`, as the out-of-memory killer does, the program that it started can keep running. On Linux, `run` and `dev --no-reload` stop the program together with the command. Other platforms have no such mechanism, and neither does `dev` with reload on, on any platform. A normal stop with `Ctrl+C`, `SIGTERM`, or `SIGHUP` does not leave anything behind.
///

### Production { #production }

`run` is for trying the production settings, and for small setups. On a server, build the binary yourself and start that, so the machine does not need the Go toolchain and the source. See [Running a Server Manually](../deployment/manually.md) and [Docker](../deployment/docker.md).

## Differences from FastAPI { #differences-from-fastapi }

* **Debug mode follows `dev`.** `fastapi dev` leaves the debug setting of the app alone. `fastapi-go dev` turns it on through `FASTAPI_GO_DEBUG`, and warns when the host is not a loopback address.
* **`run` never inherits `FASTAPI_GO_DEBUG`.** The variable has no FastAPI counterpart, and the command removes it so that a development setting in your shell cannot reach production.
* **Reload rebuilds.** `fastapi dev` restarts the server process, which imports your code again. `fastapi-go dev` compiles the program again, so a reload takes as long as `go build` does.
* **No `--entrypoint` or `--app`.** The program starts in its own `main`.

See also: [Intentional differences](../compatibility/differences.md).
