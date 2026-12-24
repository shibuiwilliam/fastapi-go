# Debugging

When a handler does something you do not expect, you want to stop it at a line and look at the values. This page shows how to run your app under a debugger, and how the debug mode of the app helps when an error happens.

## Run the program { #run-the-program }

A FastAPI Go app is a normal Go program. Its `main` function calls `uvicorn.Main` with the app, and that starts the server:

{* examples/debugging/main.go region[new-app] hl[4,5] *}

{* examples/debugging/main.go region[main] *}

Run it from the directory of the module. In the repository of FastAPI Go, run `go run ./examples/debugging` instead:

```sh
go run .
```

The function `main` runs only when you start the program. A test, or another package, that uses `newApp` does not run it. That is why the same app can be started in a server, a test, and a debugger.

`uvicorn.Main` reads the flags of the server from the command line. Two are useful while you debug:

```sh
go run . --port 9000 --log-level debug
```

`--port` changes the port, and `--log-level debug` makes the server log more. Run `go run . --help` to see all the flags.

## Debug with Delve { #debug-with-delve }

[Delve](https://github.com/go-delve/delve) is the debugger for Go. Editors use it too, so what you learn here applies to them. Install it once:

```sh
go install github.com/go-delve/delve/cmd/dlv@latest
```

### Start the app under Delve { #start-the-app-under-delve }

`dlv debug` builds the package without optimizations, so that the debugger can show every variable, and runs it. Give it the package of your `main`:

```sh
dlv debug .
```

To pass flags to your program, put them after `--`:

```sh
dlv debug . -- --port 9000
```

Delve opens a prompt, `(dlv)`, and the program does not run yet. Set a breakpoint in the handler, then continue. The handler of the example is a function inside `newApp`, and Go names it `main.newApp.func1`:

```text
break main.newApp.func1
continue
```

You can also give a file and a line inside the handler, such as the line `a := "a"` of the example, as in `break main.go:25`. The function name is the better choice, because it does not change when you edit the file. Now send a request from another terminal, for example `curl http://127.0.0.1:8000/`. The program stops at the breakpoint. These commands are the ones that you use most:

| Command | What it does |
|---|---|
| `next` (or `n`) | Run the next line, and do not go into a function call. |
| `step` (or `s`) | Run the next line, and go into a function call. |
| `continue` (or `c`) | Run until the next breakpoint. |
| `print b` (or `p b`) | Show the value of an expression. |
| `locals` and `args` | Show the local variables and the arguments of the function. |
| `bt` | Show the call stack. |
| `goroutines` | List the goroutines. |
| `help` | List the commands. |
| `exit` | Leave the debugger. |

When the program stops, Delve stops the whole program, so other requests wait until you continue. A client can time out while you look at the values.

### Debug a test { #debug-a-test }

`dlv test` does the same for the tests of a package. This is the best way to debug a handler, because the test sends the request for you and you do not need a second terminal. Pass the `go test` flags after `--`, with the prefix `-test.`:

```sh
dlv test . -- -test.run TestGolden
```

`TestGolden` is a test of the example in `examples/debugging`. It sends requests to the app, so a breakpoint in the handler stops it. Set a breakpoint, continue, and the test runs until it reaches the breakpoint. See [Testing](testing.md) for how to write the test.

### Attach to a running process { #attach-to-a-running-process }

To debug a program that is already running, give its process ID to `dlv attach`:

```sh
dlv attach 12345
```

Build the program without optimizations, or the debugger may not show some variables:

```sh
go build -gcflags="all=-N -l" -o app .
```

Attaching can need extra rights on your system, such as running Delve as an administrator, or a change of the ptrace setting on Linux. Do not attach a debugger to a production process unless you must: it stops the whole program while you look at it.

### Use an editor { #use-an-editor }

The Go extension for Visual Studio Code, and GoLand, run Delve for you: you click on a line to set a breakpoint, and start the program or a test from the editor. In Visual Studio Code, a launch configuration in `.vscode/launch.json` starts the app, or a test, under the debugger:

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "Debug the app",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}"
    },
    {
      "name": "Debug a test",
      "type": "go",
      "request": "launch",
      "mode": "test",
      "program": "${workspaceFolder}",
      "args": ["-test.run", "TestReadItem"]
    }
  ]
}
```

The editor starts the server, stops at your breakpoints, and shows the variables, as it does for any Go program.

## Debug mode of the app { #debug-mode-of-the-app }

A debugger is for the line that you can find. Debug mode is for the error that you do not expect. When it is on, the app helps you see what went wrong:

* **A traceback for an unhandled error.** A panic, or an error that no handler answers, gets a page with the panic and the Go stack, innermost frame first, instead of the plain `Internal Server Error`.
* **A report for an app that does not build.** If `App.Build` fails, a request to the app gets the list of definition errors, not a plain `500`. The errors are logged too.
* **The route table at startup.** `Startup` logs the routes with their methods, paths, and names. [Dev and Run](../cli/dev-and-run.md#debug-mode) shows an example.

### Turn it on { #turn-it-on }

Pass the option `fastapi.Debug(true)` when you create the app. This app has a route that panics, so that you can see the page:

{* examples/debugging/main.go region[debug-app] hl[2] *}

The default of the option comes from the environment variable `FASTAPI_GO_DEBUG`: `1`, `true`, `t`, `yes`, `y`, and `on` mean true. The command `fastapi-go dev` sets it for the program, so an app that you create with `fastapi.New()` is in debug mode while you develop, and it is not when you run it with `fastapi-go run`. The option `fastapi.Debug(...)` always wins over the variable. The test below shows both:

{* examples/debugging/debug_test.go region[test-env] hl[2,3,6] *}

### See the traceback { #see-the-traceback }

Without debug mode, the client of the route above gets only a plain `500`. The panic is logged, and nothing about it reaches the client:

{* examples/debugging/debug_test.go region[test-plain-500] hl[3,5,8] *}

With debug mode on, the same request gets the traceback. The first frame is the line that panicked, here in `main.go`. A client that sends `Accept: text/html`, as a browser does, gets an HTML page with the frames and the source lines around each one. Any other client gets plain text. The test checks both:

{* examples/debugging/debug_test.go region[test-traceback] hl[7,13] *}

The page does not show the data of the request. It has no header values, such as `Authorization` or `Cookie`, and no query string. A test makes sure of it:

{* examples/debugging/debug_test.go region[test-no-request-data] hl[4,6,7] *}

/// danger | Never use debug mode in production
The page shows the value of the panic, the paths of your files, and your source code. The value of a panic can contain data that a client must not see. Anyone who can reach the server can request it. Use debug mode on your own machine only.

`fastapi-go run` removes `FASTAPI_GO_DEBUG` from the environment of the program, so a variable that stays in your shell does not turn it on there. A program that you start yourself, for example in a container, reads the variable as it is, so do not set it in production. `fastapi.Debug(true)` in your code is always on, so do not leave it in code that you deploy. Read the rest in [Dev and Run](../cli/dev-and-run.md#debug-mode), which also shows the warning of `fastapi-go dev` for a host that is not a loopback address.
///

## Use the development commands { #use-the-development-commands }

`fastapi-go dev` is the quickest way to work on an app. It builds the package, turns debug mode on, listens on `127.0.0.1`, and builds and restarts the program when a Go file changes:

```sh
fastapi-go dev
```

The flags that matter for debugging are:

| Flag | Meaning |
|---|---|
| `--debug` / `--no-debug` | Turn debug mode on or off for the program. The default for `dev` is on. |
| `--reload` / `--no-reload` | Rebuild and restart on a change. The default is reload. |
| `--host TEXT` | The host to bind to. The default is `127.0.0.1`. |
| `--port INTEGER` | The port to bind to. The default is `8000`. |

Everything after `--` goes to your program, which reads it as flags of `uvicorn.Main`:

```sh
fastapi-go dev -- --log-level debug
```

`fastapi-go run` builds the program and starts it for production: it listens on `0.0.0.0`, it does not reload, and it removes `FASTAPI_GO_DEBUG`. Use it to see how the app behaves without debug mode:

```sh
fastapi-go run
```

/// tip | Use Delve with the program, not with `dev`
`fastapi-go dev` builds the program with a plain `go build` and restarts it when a file changes, which is not what you want while a debugger holds the process. Start the program with `dlv debug`, and turn debug mode on with `FASTAPI_GO_DEBUG=1 dlv debug .` if the app does not set it in code.
///

The options of both commands are in [Dev and Run](../cli/dev-and-run.md).

## Recap { #recap }

* The app is a Go program. Run it with `go run .`, and pass the flags of the server after the program name.
* Debug it with Delve: `dlv debug .` for the program, `dlv test .` for a test, and `dlv attach PID` for a running process. Editors run Delve for you.
* Debug mode, `fastapi.Debug(true)` or `FASTAPI_GO_DEBUG=1`, shows a traceback for an unhandled error, a report for an app that fails to build, and the routes at startup. It shows no request data.
* `fastapi-go dev` turns debug mode on. `fastapi-go run` does not. Never use debug mode in production.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No `__main__` check.** FastAPI shows `uvicorn.run(app, ...)` under `if __name__ == "__main__"`, so that importing the file does not start a server. A Go program has `main` in the package `main`, and nothing imports it, so `uvicorn.Main(app)` needs no check.
* **Delve instead of the Python debugger.** FastAPI debugs a file with the debugger of Visual Studio Code or PyCharm. For a Go program, use Delve, or the editors that run it.
* **The traceback is a Go stack.** `debug=True` in FastAPI shows the traceback of Starlette. FastAPI Go shows a page with the same structure and styles, but the frames are those of the Go stack of the panic.
* **No request data in the page.** The page does not show header values or the query string.
* **More help in debug mode.** FastAPI Go also logs the route table at startup, and it answers a request to an app that failed to build with the list of errors. FastAPI has neither.
* **`dev` turns debug mode on.** `fastapi dev` does not enable `debug` in FastAPI. `fastapi-go dev` sets `FASTAPI_GO_DEBUG=1`, and `fastapi-go run` removes it.

See also: [Dev and Run](../cli/dev-and-run.md), [Testing](testing.md), and [Compatibility differences](../compatibility/differences.md).
