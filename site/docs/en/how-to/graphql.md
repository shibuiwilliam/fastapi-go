# GraphQL

FastAPI's how-to page on GraphQL shows how to add GraphQL to an app with an external library. FastAPI Go ships GraphQL in its own `graphql` package, so you do not need an external library. This page points you to the guide and shows what is different from the FastAPI page.

## Use the built-in package { #use-the-built-in-package }

The `graphql` package builds on the same foundations as the REST part of the framework:

- **Code first.** You write Go types, and the GraphQL schema is generated from them. There is no schema file to keep in step with the code.
- **The same models and validation.** The structs and the constraint tags that you use for REST are used for GraphQL arguments and results.
- **The same dependency injection.** Resolvers get the providers, the overrides, and the cleanup of the REST routes.
- **Standard transports.** It covers GraphQL over HTTP, subscriptions over WebSocket and over server-sent events, a GraphiQL page, and an export of the schema in SDL.

Start with the [GraphQL chapter](../graphql/index.md). To serve the same handlers over REST, gRPC, and GraphQL, read [GraphQL next to REST](../graphql/with-rest.md).

/// warning
Introspection and GraphiQL are for development. Turn them off in production, and read [Limits](../graphql/limits.md) before you expose a schema to the internet.
///

## Mounting another GraphQL server { #mounting-another-graphql-server }

You can still use a GraphQL server from another library. FastAPI Go serves any `http.Handler`, so you can mount that server at a path of the app with `app.Mount`. See [Mounting Other HTTP Handlers](../advanced/wsgi.md) and [Sub Applications - Mounts](../advanced/sub-applications.md). The server that you mount does its own parsing and validation, and it does not use the dependency injection or the validation of FastAPI Go.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Alternative.** FastAPI documents the use of an external library for GraphQL (Strawberry). FastAPI Go has a package of its own that shares the models, the dependency injection, and the validation with the REST routes. The guide has a table that maps Strawberry's names to the Go API.
* **Different details.** The key order of a response, the wording of some errors, and the HTTP status codes follow the GraphQL over HTTP specification and graphql-js, not Strawberry. The [Intentional differences](../compatibility/differences.md) page lists them.

See also: [GraphQL](../graphql/index.md).
