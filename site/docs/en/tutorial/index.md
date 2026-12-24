# Tutorial - User Guide

This tutorial shows how to use FastAPI Go with most of its features, one step at a time. Each page builds on the earlier ones, but each topic stands on its own, so you can jump to the one you need. You can also come back to it as a reference.

## Run the code { #run-the-code }

Every code block in the tutorial is included from a program in the `examples/` directory of the repository. The programs are compiled and tested together with the framework, so the code you read is code that runs.

To run an example, go to the root of the repository and run the directory of the page:

```sh
go run ./examples/first-steps
```

The server prints its log lines in uvicorn's format. Once it is ready, it prints where it listens:

```text
INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)
```

The examples start the server with `uvicorn.Main`, so the command-line flags of uvicorn work. To use another port, run `go run ./examples/first-steps --port 8001`. To list all the flags, add `--help`. Press `CTRL+C` to stop the server.

/// tip
It is worth typing the code yourself, or copying it into your own module and changing it. Your editor completes the field names and checks the types as you write, which is a large part of the benefit of declaring everything with types.
///

## Use the code in your own module { #use-in-your-module }

To try an example in your own project, create a module as described in the [Quick Start](../quickstart.md#create-the-module), and save the code as `main.go`. The root package of the framework is imported as `fastapi`:

```text
fastapi "github.com/shibuiwilliam/fastapi-go"
```

See [Installation](../install.md) for the requirements.

## Some pages show several variants { #variants }

A page that builds an app step by step shows several variants of it. In the source file, each variant is a function that builds the app, usually named `tutorial001`, `tutorial002`, and so on. The numbers are those of the matching FastAPI example files, so you can compare a variant with the FastAPI page that it corresponds to. A map named `tutorials` holds the functions by number, and `main` serves one of them. To run another variant, change the number that `main` looks up.

FastAPI shows many examples twice: once with `Annotated` and once without it. Go has only one way to declare a parameter, so you find one variant for both.

## The output comes from real answers { #real-output }

Each example directory has a test that replays recorded requests against the app. The answers of the real FastAPI to the same requests are recorded in files under `compat/`, and the test compares the status code, the headers, the JSON body (key order included), and the OpenAPI document with them. The JSON that this tutorial shows is taken from those recorded answers.

## Next { #next }

Start with [First Steps](first-steps.md). When you have finished the tutorial, the [Advanced User Guide](../advanced/index.md) covers the less common features.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Installing.** FastAPI is installed with `pip install "fastapi[standard]"`, and its server is a separate package. FastAPI Go is one module that you add with `go get`. The `uvicorn` package is part of it, so you install no extras and no server.
* **Running.** `fastapi dev` becomes `go run`. `fastapi-go dev` rebuilds and restarts the program on every change (see [Dev and Run](../cli/dev-and-run.md)).
* **The code.** The examples are Go programs in `examples/`, and each page uses one directory. FastAPI's `tutorial001.py` to `tutorialNNN.py` files become functions in that program.

See also: [Compatibility differences](../compatibility/differences.md), [Learn](../learn/index.md).
