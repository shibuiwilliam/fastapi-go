# Run a Server Manually

To serve your app, you run a program that listens on a port. In FastAPI Go that program is your own binary. This page shows how to build it, how to start it, and how it differs from running uvicorn on a Python app.

## The server is part of your program { #the-server-is-part-of-your-program }

A FastAPI app needs a separate ASGI server, such as uvicorn, to run it. A FastAPI Go app is an `http.Handler`, and the `uvicorn` package of the same module serves it. The `main` function of the first example is all it takes:

{* examples/first-steps/main.go region[main] title["main.go"] *}

`uvicorn.Main` reads uvicorn's command-line flags and the `UVICORN_*` environment variables, runs the app until it receives `SIGINT` or `SIGTERM`, shuts down gracefully, and exits the process. There is no `APP` argument, because the program already holds the app.

For a program that builds its own settings, call `uvicorn.Run(app, uvicorn.Config{...})`. It returns an `error` instead of exiting, and the fields of `Config` are the options of the command line. See [Server Settings and Options](server-settings.md).

## Build the binary { #build-the-binary }

`go build` compiles your program and its dependencies into one executable. Turn cgo off to get a static binary that does not depend on the C library of the machine, and strip the debug tables to make it smaller:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o app .
```

You can build for another machine with `GOOS` and `GOARCH`, so the machine that runs the server needs no Go toolchain:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o app .
```

The first example builds to a statically linked executable of about 10 MB this way. Copy the file to the server, and nothing else is required to run it.

## Run it { #run-it }

Start the binary and give it the options:

```sh
./app --host 0.0.0.0 --port 8000
```

The server logs a line when it is ready, and it stops gracefully when it receives `SIGTERM` or `SIGINT` (`CTRL+C`):

```text
INFO:     Started server process [1042]
INFO:     Waiting for application startup.
INFO:     Application startup complete.
INFO:     Uvicorn running on http://0.0.0.0:8000 (Press CTRL+C to quit)
```

The default host is `127.0.0.1`, the same as uvicorn. At that address only the machine itself can connect. Use `--host 0.0.0.0` to accept connections from other machines, and put a proxy in front of the server when it faces the internet. See [Deployment Concepts](concepts.md).

/// danger | Do not run the development settings in production
`--reload` rebuilds and restarts the program when a file changes, and `fastapi.Debug(true)` makes the app answer errors with a page that shows the stack. Neither belongs on a server that other people can reach. Turn off any GraphQL IDE or introspection that you do not want to expose, too. See [Deployment Concepts](concepts.md#settings-that-do-not-belong-in-production).
///

## Use `fastapi-go run` { #use-fastapi-go-run }

During development, and for a quick test of the production settings, you can let the `fastapi-go` command build and start the program:

```sh
fastapi-go run
```

It runs `go build` on the main package of the current directory, and starts the result in production mode: no reload, the host `0.0.0.0`, and the `FASTAPI_GO_DEBUG` variable removed from the environment of the program, so that a variable left in your shell does not turn on the debug pages. Options after `--` go to the program, which reads them as uvicorn's flags:

```sh
fastapi-go run --workers 4 -- --timeout-graceful-shutdown 30
```

Use `fastapi-go dev` while you write the app. It turns on debug mode, listens on `127.0.0.1`, and rebuilds and restarts the program when a Go file changes. The commands are on [Dev and Run](../cli/dev-and-run.md).

For a real server, build the binary yourself, as above, and run that. The `fastapi-go` command needs the Go toolchain on the machine, and the binary does not.

## Start it with the machine { #start-it-with-the-machine }

A process that you start in a terminal stops when the terminal closes. On a Linux server, let the init system start the binary and restart it after a crash. The [Deployment Concepts](concepts.md#running-on-startup-and-restarts) page has a unit file for systemd, and [Docker](docker.md) shows the container way.

## Differences from FastAPI { #differences-from-fastapi }

* **No separate server to install.** FastAPI needs `pip install uvicorn` and a command such as `uvicorn main:app`. In FastAPI Go the server is the `uvicorn` package in the same module, and `uvicorn.Main(app)` is in your `main`.
* **A binary, not a virtual environment.** You copy one executable to the server. There is no interpreter, `pip`, or virtual environment on the machine.
* **`fastapi-go run` builds the program.** The `fastapi run` command of FastAPI imports your app by name. `fastapi-go run` compiles your main package first, so it needs the Go toolchain.
* **The same default host.** Both servers listen on `127.0.0.1` by default. `fastapi-go run` uses `0.0.0.0`, as `fastapi run` does.

See also: [Compatibility differences](../compatibility/differences.md).
