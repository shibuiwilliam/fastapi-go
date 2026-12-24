# GraphQL

FastAPI's how-to page on GraphQL shows how to add GraphQL to an app with an external library. FastAPI Go plans to ship GraphQL in its own `graphql` package. This page tells you where the work stands and where the guide will be.

/// warning | Planned, not available yet
The `graphql` package is designed and not implemented. The schema builder is in progress, and there is no server, resolver registration, executor, or `graphql.Mount` yet, so there is no GraphQL API to run. This page does not show code for that reason. The design is in [docs/design/graphql.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/graphql.md) (Japanese).
///

## What the design promises { #what-the-design-promises }

The design describes GraphQL that is built on the same foundations as the REST part of the framework:

- **Code first.** You write Go types, and the GraphQL schema is generated from them. There is no schema file to keep in step with the code.
- **The same models and validation.** The structs and the constraint tags that you use for REST are used for GraphQL arguments and results.
- **The same dependency injection.** Resolvers get the providers, the overrides, and the cleanup of the REST routes.
- **Standard transports.** The design covers GraphQL over HTTP, subscriptions over WebSocket and over server-sent events, a GraphiQL page, and an export of the schema in SDL.

When the package exists, the [GraphQL chapter](../graphql/index.md) of this site will be the guide to it. It is a stub now.

## Until then { #until-then }

FastAPI Go serves any `http.Handler`, so you do not have to wait. You can mount a GraphQL server from another library at a path of the app, with `app.Mount`, which takes any `http.Handler`. See [Mounting Other HTTP Handlers](../advanced/wsgi.md) and [Sub Applications - Mounts](../advanced/sub-applications.md). The server that you mount does its own parsing and validation, and it does not use the dependency injection or the validation of FastAPI Go.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Alternative.** FastAPI documents the use of an external library for GraphQL. FastAPI Go plans a package of its own that shares the models, the dependency injection, and the validation with the REST routes. It is not implemented yet.
* **Nothing to compare yet.** There is no GraphQL behavior that this site can compare with FastAPI's.

See also: [GraphQL](../graphql/index.md) and [Intentional differences](../compatibility/differences.md).
