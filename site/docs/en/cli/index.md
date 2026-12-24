# FastAPI Go CLI

The `fastapi-go` command builds and runs your program for development and production, writes the OpenAPI document, the GraphQL schema, and the `.proto` files, checks your struct tags, and creates new projects. It is the counterpart of the `fastapi` command of FastAPI.

The command is a convenience. Everything it does can be done with `go build`, `go run`, and the flags of the `uvicorn` package, and a deployed app never needs it.

## Install it { #install-it }

Install the command with `go install`. Pin a version, so that the same command runs on every machine and in CI:

```sh
go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go@vX.Y.Z
```

The command works after the repository is public and tagged, as `go get` does (see [Installation](../install.md)). Check that it runs:

```sh
fastapi-go version
```

The command needs the Go toolchain on the machine, because `dev`, `run`, `openapi`, `sdl`, and `proto` run `go build` for you.

## The commands { #the-commands }

```sh
fastapi-go --help
```

```text
Usage: fastapi-go COMMAND [ARGS]...

FastAPI Go development CLI.

Commands:
  dev      Build the program and run it for development: debug on, reload on a change, 127.0.0.1.
  run      Build the program and run it for production: no reload, 0.0.0.0.
  openapi  Write the OpenAPI document of the app.
  proto    Write the .proto files of the app's gRPC services.
  sdl      Write the GraphQL schema of the app in SDL.
  vet      Check struct tags, path parameters and pb tags (runs fastapi-go-vet).
  new      Make a new project.
  version  Print the version.

The commands act on the main package of the Go module in the current directory;
the optional PKG argument is a package for go build (default ".").
Run 'fastapi-go help COMMAND' for the options of a command.
```

| Command | What it does | Page |
|---|---|---|
| `fastapi-go dev` | Builds the program and runs it for development. | [Dev and Run](dev-and-run.md) |
| `fastapi-go run` | Builds the program and runs it for production. | [Dev and Run](dev-and-run.md) |
| `fastapi-go openapi`, `sdl`, `proto` | Writes the schema of the app without starting a server. | [Exporting OpenAPI, Proto, and SDL](export.md) |
| `fastapi-go vet` | Checks the tags and the paths in your source. | [Checking Your Code with vet](vet.md) |
| `fastapi-go new` | Creates a project. | [Creating a Project](new.md) |

Use `fastapi-go help COMMAND` to see the options of a command.

## What the command expects { #what-the-command-expects }

The commands work on the **main package** of the Go module in the current directory. The optional `PKG` argument is a package for `go build`, and it defaults to `.`. For example, `fastapi-go dev ./cmd/api` builds and runs the program in `cmd/api`.

The program must hand its app to `uvicorn.Main`. The command passes the server options to the program as flags, and `uvicorn.Main` is what reads them:

{* examples/quickstart/main.go region[main] title["main.go"] *}

A program that calls `uvicorn.Run` with its own `Config` does not read these flags. `--host`, `--port`, and the export commands have no effect on it.

The exit code is `0` for success, `2` for a mistake in how you called the command, and `1` for any other failure. For `dev` and `run`, it is the exit code of your program.

## Environment variables { #environment-variables }

The commands set, read, and remove a few environment variables for the program that they start:

| Variable | Who uses it | What it does |
|---|---|---|
| `FASTAPI_ENV` | `dev` sets it to `development`. | Your code can read it. An existing value is kept. `run` does not set it. |
| `FASTAPI_GO_DEBUG` | `dev` sets it to `1`. `run` removes it. | Turns on debug mode of the app, when the code does not call `fastapi.Debug`. |
| `FASTAPI_GO_EXPORT` | `openapi`, `sdl`, and `proto` set it to `1`. `dev` and `run` remove it. | Allows the hidden export flag. See [Exporting OpenAPI, Proto, and SDL](export.md#the-hidden-flag). |

/// danger | Debug mode is for your own machine
`fastapi-go dev` turns on debug mode. An unhandled error then answers with a page that shows the panic value, file paths, and source code, and the app logs its routes when it starts. `fastapi-go dev --host 0.0.0.0` makes these pages visible to everyone who can reach the machine, so the command prints a warning. Read [Dev and Run](dev-and-run.md#debug-mode) before you change the host.

`FASTAPI_GO_DEBUG=1` has the same effect on a program that you start yourself. Do not set it in a production environment. `fastapi-go run` takes it out of the environment of the program, but `./app` and a container do not.
///

## Differences from FastAPI { #differences-from-fastapi }

The comparison below is with the `fastapi` command of [fastapi-cli](https://github.com/fastapi/fastapi-cli), whose options and behavior are described in the FastAPI documentation.

* **A package, not a Python file.** `fastapi dev main.py` takes a file and looks for an object named `app` in it. `fastapi-go dev` takes a Go package and starts its `main` function, so there is no app to discover and no `--entrypoint`, `--app`, or `[tool.fastapi]` setting in `pyproject.toml`. Choose the program with `PKG`.
* **It builds the program first.** The command runs `go build` into a temporary directory and starts the result. A compile error is printed and the command exits with code `1`. With reload, a build that fails keeps the old program running.
* **The same defaults for the server.** `dev` listens on `127.0.0.1` and reloads, `run` listens on `0.0.0.0` and does not reload, and both use port `8000`. `--host`, `--port`, `--root-path`, `--proxy-headers` and `--no-proxy-headers`, and `--forwarded-allow-ips` are the same options. `run` has `--workers`, and `dev` has `--reload-dir`, as in fastapi-cli.
* **`dev` also turns on debug mode.** `fastapi dev` sets `FASTAPI_ENV=development` and reloads, and it does not change the debug setting of the app. `fastapi-go dev` sets `FASTAPI_ENV` too, and adds `FASTAPI_GO_DEBUG=1`. Use `--no-debug` to keep it off.
* **Other server options go after `--`.** fastapi-cli exposes only some of the options of uvicorn. `fastapi-go dev -- --log-level debug` passes everything after `--` to your program, which accepts every flag of [the `uvicorn` package](../deployment/server-settings.md).
* **No cloud commands.** `fastapi cloud` and `fastapi login` are not part of this command.
* **More commands.** `openapi`, `sdl`, `proto`, and `vet` have no counterpart in fastapi-cli. `new` is the counterpart of the project templates of FastAPI, and of `fastapi new`, which fastapi-cli offers when the optional `fastapi_new` package is installed.

See also: [Intentional differences](../compatibility/differences.md).
