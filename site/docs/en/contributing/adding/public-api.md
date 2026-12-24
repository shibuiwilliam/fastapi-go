# Adding Public API

This page explains how to add a name to the public API: how to name it, where to write it, how to put it into the root package `fastapi`, and what the compatibility promise says about it.

## Naming and shape { #naming-and-shape }

A new public name follows these rules. They come from the existing API, so a new name looks like the old ones. The reasons are in the [API design](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese).

| Rule | Examples |
|---|---|
| Write acronyms the Go way, also in names that come from FastAPI, Pydantic, or uvicorn. A string that appears in JSON keeps the FastAPI spelling. | `OpenIDConnect`, `HTTPURL`. The JSON value is still `openIdConnect`. |
| Use the FastAPI or Starlette name. Change it only when it collides with a Go type, function, or method. | `WebSocketRoute` (the type `WebSocket` exists), `CookieMap` (`(*http.Request).Cookies` exists), `ApplyPatch` (`Patch` registers a route). |
| Name a constructor `New` or `NewX`. A constructor may panic only for a wiring mistake at start-up. Offer a variant that returns an `error` next to it. | `staticfiles.New` and `staticfiles.Open`, `settings.Must` and `settings.Load`. |
| Name an option after the setting. Add `With` only when the name collides with a type or function of the same package, when the ecosystem expects it, or to match the options next to it. | `WithFrontendFallback` (the type `FrontendFallback` exists), `telemetry.WithTracerProvider`. |
| An on/off option takes a `bool`. An option without an argument is only for a preset or a mode that nobody turns off. | `Deprecated(true)`, `CookieSecure(true)`. Presets: `SafeLimits()`, `fastapitest.NoLifespan()`. |
| Use a sealed interface for options that several levels accept (the app, a router, a route). Use a function type over an unexported config for options of one level. Do not return an unnamed interface. | Sealed interfaces: the options of routes, `core/di`, `graphql`, `grpcx`, `fastapitest`, and `settings`. Function types: `middleware` and `telemetry`. |
| In DI declarations, give a concept that exists on both the provider and the use site a `Provide...` and a `Dep...` name. Give nothing a prefix when only one side has it. | `ProvideScope` and `DepScope`. `UseCache` has only a use site. `Concurrent` has only a provider. |
| Put the type parameters in this order: `In, Out` for handler registration, and the supplied type `T` first for DI. | `Get[In, Out]`, `Provide[T, In]`, `Override[T, In]`. |
| A function that waits for I/O takes `ctx` first. Name a function that reads a value from a context `XFromContext(ctx)`, and one that reads it from a request `XOf(r)`. | `RequestObserverFromContext`, `middleware.SessionOf`. |
| Name an error type `...Error` and a sentinel `Err...`. Start the message with the package name. Make errors work with `errors.As` and `errors.Is`. | `fastapitest.WebSocketDenialError`. |
| Name a middleware constructor after the Starlette class without `Middleware`. Keep the suffix only when it would collide with a type. | `CORS`, `GZip`, `TrustedHost`. `SessionMiddleware` keeps it because `Session` is a type. |

If your name does not fit a rule, say why under "Decisions" in the pull request. The maintainers decide whether it is an exception.

## Where the code goes { #where-the-code-goes }

The root package `fastapi` has no code of its own. It has one hand-written file, `doc.go`, and four files that a tool generates. You write the code in an implementation package, and the tool re-exports it. Do not add a hand-written Go file or a test to the root package; `make facade-check` fails when you do.

| What you add | Where it goes |
|---|---|
| The app, routers, options, route registration, the request and WebSocket methods | `core` |
| Response classes, and writing JSON lines and server-sent events | `core/responses` |
| An exception type | `core/exceptions` |
| A DI declaration, such as a new option | `core/di` |
| The dependency graph and providers | `internal/depgraph` |
| Binding of parameters, bodies, and forms | `internal/params` |
| A value type such as a URL or headers | `core/datastructures` |

The packages `security`, `openapi`, `middleware`, `schema`, `settings`, `uvicorn`, `staticfiles`, `templating`, `fastapitest`, `graphql`, `grpcx`, and `telemetry` are public packages themselves. Write the new name there with its godoc. It does not go into the facade. The layers and the import rules are in [Repository Layout](../repository-layout.md).

## Steps { #steps }

These steps are for a new name in the root package.

1. Write the code in the implementation package, with a doc comment. The first sentence starts with the name. Name the FastAPI counterpart in the comment, or say that FastAPI has none. A reader may see this comment on the root package page, so do not rely on the text around it.

2. Add the name to `tools/facadegen/api.txt`. The file has one `[file.go]` section for each generated root file. Under it come lines that start with a package directory, followed by the names. A package usually has several lines in a section, and the lines of one package follow each other.

    ```text
    [di.go]
    # Providers, overrides and security schemes.
    core Provide ProvideWithCleanup ProvideValue ProvideSecurity
    core Override OverrideValue OverrideWithCleanup ClearOverride
    ```

    A name appears once in the whole file. A type brings the constants of its `const` block.

3. Generate the facade:

    ```sh
    make generate
    ```

    This regenerates the `Union` types of `schema` first, then the four root files and `tools/facadegen/surface.txt`. Use `make generate` and not `go generate ./...`. The target runs the generators in the order that they need, and `go generate ./...` also runs the generators of some examples, which need tools (such as `protoc-gen-go`) that you may not have installed.

4. Check the facade:

    ```sh
    make facade-check
    ```

    The check fails when a generated file is out of date, when the root package has a Go file other than `doc.go` and the generated ones, when an exported name of an implementation package is neither in `api.txt` nor marked as internal (or is both), or when `surface.txt` is out of date.

5. Regenerate the API index of the reference pages:

    ```sh
    make docs-ref
    ```

    The command rewrites the region between `<!-- docsref:start -->` and `<!-- docsref:end -->` in `site/docs/en/reference/<package>.md` from the godoc. `make docs-check` fails when the region is out of date, and when a public name is missing from the reference pages (check C14). Do not edit the region by hand. Change the doc comment instead.

6. Update `examples/` and the documentation page that teaches the feature. See [Writing Documentation](../writing-docs.md).

7. Put the generated root files, `tools/facadegen/surface.txt`, and the regenerated reference pages in the same commit as the code. A reviewer reads the change to `surface.txt` as the list of API that you added.

`make verify` runs `make facade-check` and `make docs-check`, so you find a missed step before the pull request. Any `make` target that you write in a page must exist in the `Makefile` (check C20).

## Identifiers between layers { #identifiers-between-layers }

Sometimes one package of the framework needs a name from another, and users should not see it. Do not make it a public method or field of a type that the root package re-exports: the alias would show it to every user.

Write a function in the `export.go` file of the package that defines the type, and mark its doc comment with a last line `//fastapi:internal`. The facade tool does not re-export a marked name. A name must be either in `api.txt` or marked, never both and never neither. In `core`, only a file named `export.go` or `export_*.go` may carry the mark. The extension packages `graphql` and `grpcx` reach the DI engine of `core` only through such marked names, in files named `bridge.go` or `bridge_*.go`.

## Stability { #stability }

A name that you add is part of the compatibility promise as soon as it is released. The promise has two tracks.

- **Stable.** The root package, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, the stable part of `schema`, the struct tag syntax, and the command line interface. A rename needs a `Deprecated:` paragraph in the doc comment, and the old name stays for one minor version.
- **Experimental.** `graphql`, `grpcx`, `telemetry`, and the identifiers of `schema` whose doc says `Unstable:`. These can change in any minor version.

In the 0.x versions a minor version can break the API, and a patch version does not. Adding a name never breaks anything. The `core/...` and `internal/...` packages, and the names marked `//fastapi:internal`, have no promise at all. Users and the packages `security` and `middleware` import the root package, not `core/...`.

Put a change that users can see in `CHANGELOG.md`; a breaking change also gets the old and the new code. See [Releasing](../release.md).

## Review of API changes { #review-of-api-changes }

A maintainer decides about every new or changed public API. The decision goes into the decision log; see [Recording Decisions](decisions.md). Write your reasons under "Decisions" in the pull request: why the API is needed, which alternatives you considered, and how the name follows the rules above. Do not edit the API design document in a pull request. The maintainers update it when they accept the change.

## Where the rules live { #where-the-rules-live }

- [API design: naming and shape of the public API](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Layout design: the facade, layers, and where code goes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/layout.md) (Japanese)
- [The facade list](https://github.com/shibuiwilliam/fastapi-go/blob/main/tools/facadegen/api.txt)
- [Project guide for contributors](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese)
