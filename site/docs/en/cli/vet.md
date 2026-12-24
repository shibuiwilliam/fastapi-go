# Checking Your Code with vet

`fastapi-go vet` reads your source and reports mistakes in struct tags and route paths before you run the program. It finds a misspelled `maxlength` tag, a `min_length` on a number, and a path parameter that the path does not have.

In FastAPI Go, struct tags are strings, so the compiler cannot check them, and a tag that the framework does not know is ignored. `fastapi-go vet` fills that gap.

## Why a separate check { #why-a-separate-check }

Your program has three layers of protection against a wrong tag:

1. **The compiler** checks the Go code, and cannot see inside a tag.
2. **`App.Build()`** runs when the app starts, and refuses to start when a definition is wrong. This check always runs, and it uses the rules of the server.
3. **`fastapi-go vet`** applies the same rules to the source, without running the program, and points at the line of the tag. You can run it in an editor task, in a pre-commit hook, and in CI, where you may not want to start the app.

The standard `go vet` and `gopls` check the syntax of a tag. They do not know what `maxlength` should have been.

## Install it { #install-it }

The analyzer is a module of its own, because it depends on `golang.org/x/tools`, and the core of FastAPI Go uses only the standard library. Install it with a fixed version:

```sh
go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
```

This works after the repository is public and tagged, as `go get` does (see [Installation](../install.md)).

The analyzer has its own version, which is not tied to the version of the `fastapi-go` command. Pin it in your CI and in the instructions for your team, as you pin any tool that you install with `go install`. Do not use `@latest` in CI: a new release can add a check, and a build that passed yesterday would fail today.

## Run it { #run-it }

Run it through the CLI. It checks `./...` unless you name packages:

```sh
fastapi-go vet
fastapi-go vet ./internal/api/...
```

The command looks for the program `fastapi-go-vet` next to the `fastapi-go` executable, and then on your `PATH`, and runs it with your arguments. Its exit code is the exit code of the analyzer. If the program is not found, the command prints how to install it and exits with `1`:

```text
Error: fastapi-go-vet not found: install it with

	go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@latest  # pin a version (@vX.Y.Z) in CI
```

You can also run the analyzer on its own, or as a tool of the standard `go vet`:

```sh
fastapi-go-vet ./...
go vet -vettool=$(which fastapi-go-vet) ./...
```

The first form exits with a non-zero code when it finds something. The second form also runs the checks of `go vet`, and prints the file names relative to the package.

Only packages that import FastAPI Go (the root package or any package under it) are checked, and the framework's own packages are not.

## What it reports { #what-it-reports }

Here is the output for a handler whose input struct has several mistakes (with the paths shortened):

```text
main.go:12:17: unknown tag "maxlength"; did you mean "max_length"? (unknown tags are ignored, so a misspelled constraint would be lost)
main.go:13:17: unknown tag "gte"; did you mean "gt"? (unknown tags are ignored, so a misspelled constraint would be lost)
main.go:14:17: min_length: "x" is not a non-negative integer
main.go:15:17: min_length does not apply to float64
main.go:28:2: path parameter "itemid" (ItemIn.ItemID) has no {itemid} placeholder in "/items/{item_id}" (placeholders: item_id)
```

Each line is `file:line:column: message`. For a tag, the position is the tag of the field, and for a path, it is the call that registers the route. `vet` lists every problem that it finds. The program that has these mistakes does not start either, because `App.Build()` rejects the definitions, and it prints them in this form:

```text
ERROR:    Build failed with 3 error(s):
  - fastapi: GET /items/{item_id}: ItemIn.Q: unknown tag "maxlength"; did you mean "max_length"? ...
```

The difference is when you find out: `vet` tells you from the source, and the build tells you when you start the program.

The checks, by kind:

| Kind | What it finds |
|---|---|
| Misspelled tags | A key that is close to a known tag and is not one: `maxlength`, `gte`, `quer`, `descripton`, `item_gt`. Keys that other libraries use (`db`, `validate`, `xml`, and the like) are not reported. |
| Source tags | Two sources on one field (`query:"a" header:"a"`), an unknown option (`query:"b,embed"`, `depends:"nocach"`), a bad `scope=` or `max_concurrency=` value. |
| Bad values | A `gt` that is not a number, a negative length, a `pattern` that does not compile, a boolean tag that is not a boolean, `examples` that is not a JSON array, `required` together with `default`, an empty or duplicated `enum`. |
| Constraint and type | `min_length`, `max_length`, and `pattern` on something other than a string, slice, or map; `gt`, `ge`, `lt`, `le`, and `multiple_of` on a string, a boolean, or a slice; `min_length` greater than `max_length`; `enum` together with another constraint; an `enum` member that does not fit the type. |
| `enum` on a text source | An `enum` on an integer, float, or boolean read from the path, query, header, cookie, or form, where the value is text and never matches. |
| Path parameters | A `path` field whose name is not in the registered path; a `query`, `form`, `file`, or `body` field with the same name as a `{...}` placeholder; a `path` field that is a pointer, an `Opt`, has a `default`, or is a struct. |
| `pb` tags | A field number outside `1` to `536870911` or in the reserved range `19000` to `19999`, a value that is not a number, a number used twice in one struct, a struct where only some fields have a `pb` tag, and a gRPC input or output struct that has none. |

The rules are the ones that the server uses. A test in the analyzer's module compares about ninety combinations of tags and types with the runtime, so that the two stay the same when the runtime changes.

### Path checks and their limits { #path-checks-and-their-limits }

The path check applies to calls such as `fastapi.Get(app, "/items/{item_id}", handler)` whose path is a constant. The input struct comes from the type of the handler. A `path` field takes its name from the tag, and from the Go field name in snake case when the tag has no name (`ItemID` becomes `item_id`).

The check "this `path` field has no placeholder" applies when you register on the `*App` itself. A router (`*APIRouter`) can add a prefix with its own placeholders, which the analyzer does not see, so it does not report it there. A path that has a placeholder with no field is not a mistake, because FastAPI accepts it too.

### What it does not report { #what-it-does-not-report }

The analyzer reports only what it is sure of. It does not check that a `default` value fits the type, the values of `format`, discriminated unions, `path` fields inside a dependency, or a full path that a router prefix builds. Types that it cannot classify, such as types of the standard library (except `time.Time` and `time.Duration`), interfaces, and types with an `UnmarshalText` method, are skipped. The checks at startup cover what `vet` leaves out.

/// note
The `pb` checks are the newest ones. They follow the rule of code-first gRPC that every field has an explicit number, and they report nothing on the examples of the repository. If one of them is wrong for a type that you use, report it as a bug.
///

## Use it in CI and editors { #use-it-in-ci-and-editors }

In CI, run it after the tests, with the version pinned:

```sh
go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
fastapi-go vet ./...
```

A project made with `fastapi-go new` lists `fastapi-go vet` in its README next to `go test ./...`. To check on save, use an editor task or a file watcher that runs the command, as [Editor Support](../editor-support.md) explains.

## Differences from FastAPI { #differences-from-fastapi }

FastAPI has no counterpart. In FastAPI the constraints are arguments, such as `Query(max_length=5)`, so Python rejects a misspelled name with a `TypeError` when the module is imported. In FastAPI Go the constraints are struct tags, and Go ignores a tag that it does not know, so the framework checks the tags itself, at startup and in this analyzer.

See also: [Intentional differences](../compatibility/differences.md).
