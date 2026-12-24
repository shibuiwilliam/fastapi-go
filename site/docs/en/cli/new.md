# Creating a Project

`fastapi-go new` creates a small, working project: a module, an app with two routes, a test, and a README. Use it to start a new API without copying the files of the [Quick Start](../quickstart.md) by hand.

## Make a project { #make-a-project }

Give the command the name of the directory to create:

```sh
fastapi-go new my-api
```

```text
Created my-api (module my-api)

Next steps:
  cd my-api
  fastapi-go dev
```

The directory has these files:

```text
my-api/
├── .gitignore
├── README.md
├── go.mod
├── main.go
└── main_test.go
```

* **`go.mod`** names the module and requires FastAPI Go.
* **`main.go`** has an app with two routes, `GET /` and `GET /items/{item_id}`, with a response model for each, and a `main` function that calls `uvicorn.Main`. The app is built by a function named `newApp`, so that the tests and `main` use the same one. The code is the same shape as the one on the [Quick Start](../quickstart.md).
* **`main_test.go`** tests the two routes with the `fastapitest` package. Run it with `go test ./...`.
* **`README.md`** lists the commands: `fastapi-go dev`, `go test ./...`, `fastapi-go vet`, `fastapi-go run`, and `fastapi-go openapi -o openapi.json`.
* **`.gitignore`** ignores the built binary, test binaries, and `.env`.

The title of the app comes from the name: `my-api` becomes `My Api`, and `my-app` becomes `My App`.

At the end, the command runs `go mod tidy` in the new directory to fetch the dependencies and write `go.sum`. If that fails, for example when you are offline, the command prints a warning and still exits with code `0`. Run `go mod tidy` yourself when you are online. Use `--no-tidy` to skip the step.

## Use the current directory { #use-the-current-directory }

`fastapi-go new .` creates the project in the current directory, and names it after the directory. The directory must be empty. If it is not, the command stops with `Error: the directory . is not empty` and the code `1`, and it does not overwrite anything. The same rule applies to a named directory that already exists and has files in it.

## Options { #options }

```sh
fastapi-go new NAME [--module PATH] [--version V] [--replace PATH] [--no-tidy]
```

| Option | Meaning |
|---|---|
| `--module PATH` | The module path to write to `go.mod`. The default is `NAME`. Use a full path such as `example.com/team/my-api` for a module that you publish. |
| `--version V` | The version of FastAPI Go to require: `vX.Y.Z`, with or without a pre-release part, a pseudo-version, or `latest`. The default is the version of the command, or the latest version when the command does not know its own. |
| `--replace PATH` | Use a local copy of FastAPI Go, with a `replace` directive. Give a directory of your machine. It is for working on the framework itself. |
| `--no-tidy` | Do not run `go mod tidy`. |

With `latest`, the command writes no `require` line and lets `go mod tidy` pick the version.

The name and the options are checked before anything is created, and a mistake gives the exit code `2`:

* The name is the last element of the path. It starts with a letter or digit, and has letters, digits, `.`, `_`, and `-`. `fastapi-go new "bad name"` is refused.
* The module path follows the rules of `go mod init`: no spaces, quotes, or line breaks, and no empty elements between `/`.
* The version must look like a version.

These checks matter because the values are written to `go.mod`. A value that holds a line break could add a directive of its own to the file.

## The version of FastAPI Go { #the-version-of-fastapi-go }

A command that you installed with `go install ...@vX.Y.Z` requires the same `vX.Y.Z` in new projects. Pass `--version` to choose another one. A command that was built from a checkout of the repository has a pseudo-version, which only works when that commit is available to `go mod tidy`.

## Differences from FastAPI { #differences-from-fastapi }

* **A starter, not a full template.** FastAPI's [project generation page](https://fastapi.tiangolo.com/project-generation/) points to a template repository with a database, a frontend, and a deployment setup. `fastapi-go new` makes a project the size of the Quick Start, and it has no database or frontend. Add what you need.
* **It writes a Go module.** The result is built with `go build` and tested with `go test`. There is no virtual environment to create.
* **A `fastapi new` command exists in FastAPI too.** It belongs to an optional package of fastapi-cli. This command does the same kind of work for Go projects.

See also: [Intentional differences](../compatibility/differences.md).
