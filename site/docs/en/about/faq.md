# FAQ

This page answers the questions that people ask first. Each answer is short and points to the page that has the details.

## Is FastAPI Go a port of FastAPI? Can I run my Python app? { #is-it-a-port }

FastAPI Go is a Go reimplementation of the design and the behavior of FastAPI, not a translation tool. It does not run Python code, and it does not call Python. You write the app again in Go, with Go types and struct tags. [Coming from FastAPI](../migration/index.md) shows how to do that, and [Python to Go](../learn/python-to-go.md) shows the main idioms side by side.

## Is it affiliated with FastAPI? { #is-it-affiliated }

No. FastAPI Go is an independent project. It follows the behavior of FastAPI, Starlette, Pydantic, and uvicorn, and it does not copy their code. See [License](license.md) for the notices.

## Do I need Python or Pydantic? { #do-i-need-python-or-pydantic }

No. FastAPI Go does not use Python or Pydantic. The `schema` package reimplements the validation of Pydantic v2, including the error types and messages, in Go. Pydantic v1 is not supported. The page [Migrate from Pydantic v1 to Pydantic v2](../how-to/migrate-from-pydantic-v1-to-pydantic-v2.md) says what to do instead.

## How close is the behavior to FastAPI? { #how-close-is-the-behavior }

The goal is that the same request gets the same answer. These parts match on purpose, and the tests check them against golden files that were recorded from FastAPI:

- the `detail` list of a `422` response, with `type`, `loc`, `msg`, `input`, and `ctx`,
- the JSON bodies of the `404` and `405` responses, the `413` response (plain text when `Content-Length` is over the limit, JSON when the body grows over the limit while it is read), and the `Allow` header,
- the `307` response for a path with or without the trailing slash, and
- the status code and the `WWW-Authenticate` header of each security scheme.

The OpenAPI document is generated to be comparable with the one from FastAPI. The [compatibility matrix](../compatibility/matrix.md) gives a status for every page of the FastAPI documentation, and [Intentional Differences](../compatibility/differences.md) explains each difference, with the reason.

## Is it faster than FastAPI? { #is-it-faster }

On the one machine where it was measured, FastAPI Go served more requests per second than FastAPI with uvicorn on one core, and the difference depends on the scenario. The project does not state a fixed speed-up, because the measurement ran on a busy macOS machine. [Benchmarks](benchmarks.md) has the numbers, the set-up, and the limits.

## Can I use chi, Gin, or my existing handlers and middleware? { #can-i-use-existing-handlers }

Yes, as far as they build on `net/http`. The app is an `http.Handler`. You can mount any other `http.Handler` with `app.Mount`, and you can use any middleware of the form `func(http.Handler) http.Handler`. The pages [Including Other Handlers](../advanced/wsgi.md) and [Advanced Middleware](../advanced/middleware.md) show how. [Alternatives](alternatives.md) compares FastAPI Go with the other Go tools.

## Where is `on_event`, WSGI, or the route class? { #where-are-the-missing-apis }

Some parts of FastAPI and Starlette are not reproduced, and each one has a Go counterpart:

- `on_event` and the `on_startup` and `on_shutdown` lists are deprecated in FastAPI. Use a [lifespan](../advanced/lifespan.md).
- WSGI does not exist in Go. Mount an `http.Handler` instead (see above).
- A custom `APIRoute` class has no counterpart, and the page [Custom Request and Route Behavior](../how-to/custom-request-and-route.md) shows what to use.
- The other deprecated names, such as `example=`, `regex=`, `ORJSONResponse`, and `routes=`, are not provided.

The [compatibility matrix](../compatibility/matrix.md) marks these pages as an alternative or as not supported, with the reason.

## Why are some pages of the FastAPI documentation missing? { #why-are-some-pages-missing }

This site follows the structure of the FastAPI documentation, with the same paths for the pages that FastAPI Go can match. A few FastAPI pages have no counterpart:

- The page about environment variables explains `os.getenv` and the `PATH` of a virtual environment. Settings from the environment are in [Settings](../advanced/settings.md), and the concepts of running an app are in [Deployment Concepts](../deployment/concepts.md).
- The page about FastAPI Cloud describes a commercial service that has no counterpart here.
- The pages about the people and the community of FastAPI, the newsletter, and the external links depend on the size of a community, and this project has no content for them yet.

Other pages are replaced, because the topic is different in Go. The page about Python types, for example, is [Go Types for FastAPI Developers](../learn/go-types.md), and the page about `async` and `await` is [Concurrency and Goroutines](../learn/concurrency.md).

## How does FastAPI Go use goroutines? { #how-does-it-use-goroutines }

The server runs each request in its own goroutine, so one process can use all the cores. Inside one request, the work runs in the same order as in FastAPI: dependencies are resolved one after another, in the order in which you declare them. Parallel resolution is something you turn on. [Concurrency and Goroutines](../learn/concurrency.md) explains the details.

## Are GraphQL and gRPC part of FastAPI Go? { #are-graphql-and-grpc-included }

Yes. They use the same models, the same dependencies, and the same validation as the REST routes. They are on the experimental track in the current version, which means that their API can change in a minor version. See the [GraphQL](../graphql/index.md) and [gRPC](../grpc/index.md) chapters.

## Is it ready for production? { #is-it-ready-for-production }

FastAPI Go is under development, and the first release is in preparation. Until version 1.0, a minor version can break the Go API, and each change is listed in the [release notes](../release-notes.md). The root package and the packages that mirror FastAPI, Starlette, and uvicorn are the stable track, and `graphql`, `grpcx`, and `telemetry` are experimental. Decide for yourself with that in mind, and read [History, Design and Future](history-design-future.md) for the details.

## Which version of Go do I need? { #which-version-of-go }

Go 1.25 or later. See [Installation](../install.md).

## How do I ask a question or report a problem? { #how-do-i-get-help }

Use GitHub Discussions for questions and GitHub Issues for bugs. [Help FastAPI Go](help.md) says what to include. Report a security problem privately, as described there.
