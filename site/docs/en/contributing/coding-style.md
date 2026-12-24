# Coding Style

This page lists the rules that reviewers apply to Go code. Reading it first saves you a round of review. The linter checks some of the rules, and the rest are checked by people.

## Go version and features { #go-version-and-features }

The project supports the latest two releases of Go. `go.mod` says `go 1.25.0`, and CI runs Go 1.25 and Go 1.26. Do not use a feature that needs a newer Go than 1.25.

You can use these features of Go 1.25:

- the `iter` package and range-over-func loops,
- generic type aliases,
- the `omitzero` JSON tag option,
- `http.Protocols`, for HTTP/2 over cleartext,
- `sync.WaitGroup.Go`,
- the `testing/synctest` package,
- `b.Loop()` in benchmarks.

Do not use `encoding/json/v2`. It is still an experiment that is behind a `GOEXPERIMENT` flag. Code reaches JSON through the package `internal/jsonx`, which hides the codec, so the project can change it in one place.

## Formatting and lint { #formatting-and-lint }

Format the code with `gofmt` and `goimports`. Run `make fmt` to format everything, and `make fmt-check` to check without writing. `go vet` and `golangci-lint` check the rest. The configuration is [`.golangci.yml`](https://github.com/shibuiwilliam/fastapi-go/blob/main/.golangci.yml) in the repository, so your editor and CI use the same rules. Run `make lint` before you push.

## Naming { #naming }

- Write acronyms in the Go way: `HTTP`, `JSON`, `URL`, `ID`, as in `HTTPException` and `OpenIDConnect`.
- Use the name that FastAPI or Starlette uses, as long as it does not break a Go convention: `APIRouter`, `HTTPException`, `JSONResponse`, `UploadFile`. Change it only when Go forces you to. For example, `WebSocketRoute` is the name because `WebSocket` is already a type.
- Use `http.StatusXxx` for status codes.
- A constructor is `New` or `NewX`. It panics only for a mistake in the wiring at startup, and a version that returns an `error` sits next to it, like `regexp.Compile` and `regexp.MustCompile`.
- An option function is named after the setting itself. Use the prefix `With` only when the name would clash with a type or function of the same package, when the Go ecosystem uses `With` for that kind of option, or when it matches its sibling options.
- A setting that you turn on or off takes a `bool`: `CookieSecure(true)`. An option without an argument is for a preset or a mode that nobody turns off.
- In type parameters, a handler is `[In, Out]`, the order of its signature. For dependency injection, the type that is provided comes first: `Provide[T, In]`.
- An error type ends in `Error`, and a sentinel error starts with `Err`. An error message starts with the name of its package, such as `fastapi:` or `uvicorn:`.
- A function that waits for I/O takes `ctx` as its first argument. Reading from a context is `XFromContext(ctx)`, and reading from an `*http.Request` is `XOf(r)`.
- A middleware constructor has the name of the Starlette class without `Middleware`: `CORS`, `GZip`, `TrustedHost`.

The full rules, with examples and exceptions, are in the [naming rules for the public API](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 14.

## Errors and panics { #errors-and-panics }

Return errors as values.

- A handler and a provider return an `error`.
- Panic only for a mistake that you can find locally at registration time, such as an invalid tag. This is the idea behind `regexp.MustCompile`.
- A mistake that spans several definitions, such as a missing provider, a cycle, or a scope violation, is collected by `App.Build()` and returned as one `error`.
- A panic while a request is handled is caught by the server error layer, and the client gets a 500 response.

## Context { #context }

A function that does I/O takes a `context.Context` as its first argument, and it stops when the context is cancelled.

## Global state { #global-state }

Do not keep mutable global state. Providers and handlers belong to an `App`, so tests do not affect each other. The exception is a registry that is explicitly protected, such as the registry of path convertors.

## Reflection and hot paths { #reflection-and-hot-paths }

Use reflection only when the program analyzes types and compiles plans at startup, in `internal/reflectx` and `schema`. A request is handled by the compiled plan and does not reflect. Put a benchmark on every hot path, and watch the allocations per operation (`allocs/op`). [Benchmarks](testing/benchmarks.md) explains how.

## Concurrency { #concurrency }

- Every goroutine has an owner and a way to stop, and it receives a context.
- Do not leave a goroutine behind. Tests check for leaks with small helpers in the repository.
- Write tests that involve timers with `testing/synctest`, so that they are fast and do not depend on the clock.
- The race detector is required. Tests run with `-race`.

[Concurrency](architecture/concurrency.md) explains the design, and [Fuzzing, Race Detection, and synctest](testing/fuzz-race-synctest.md) explains the tests.

## Tests { #tests }

- Write table-driven tests, and call `t.Parallel()` when it is safe.
- Keep golden files in `testdata/`, and update them with the `-update` flag.
- Write a fuzz test for every parser: routing, multipart, JSON, WebSocket frames, `Range` headers, cookies, and GraphQL.

[Testing](testing/index.md) has the details.

## Documentation comments { #documentation-comments }

Every public name has a doc comment, and the linter checks that it exists. These rules apply to the code in `core/...` too, because the page of the root package on pkg.go.dev links to it.

- The first sentence starts with the name, and it names the FastAPI or Starlette API that corresponds to it. If there is none, say that FastAPI has no counterpart. For example, `Get registers a GET operation (FastAPI: @app.get)`.
- The first sentence is also what the API reference of this site shows in its index. `make docs-ref` copies it. Run the command after you change a doc comment.
- Write the comment of a method so that it makes sense alone. A reader comes from the root package to see one method, and does not read the comment of the type first.
- Do not write words such as "this package" or "in core", because the same text appears in the root package too.
- Refer to a type of the same package as `[Request]`, and to a type of another implementation package as `[responses.JSONResponse]`. In an example, write `fastapi.` as a user would.
- Do not write a task number, a decision number, or the name of a project guide in a doc comment. They mean nothing to the user. A link to a file under `docs/design/` is fine.
- A function that only passes data between the framework's packages is documented with a first sentence that says so, and carries a `//fastapi:internal` line. [Adding Public API](adding/public-api.md) explains it.

## Language { #language }

Write code, comments, doc comments, and commit messages in English. The internal documents of the project are in Japanese, and the documentation site is in English. Japanese pages are added to it later.

## Licensing of code { #licensing-of-code }

FastAPI, Starlette, uvicorn, and Pydantic are licensed under the MIT or BSD-3 license. Do not copy their code word for word. Read how they behave, and write your own code that behaves the same way. If the project must take over an asset, such as the OAuth2 redirect page of Swagger UI, a maintainer records its source and its license in the [`NOTICE`](https://github.com/shibuiwilliam/fastapi-go/blob/main/NOTICE) file.

## Where the rules live { #where-the-rules-live }

- [Coding rules, section 12](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese)
- [Naming rules for the public API, section 14](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Documentation comment rules for `core/...`, section 4.3](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/layout.md) (Japanese)
