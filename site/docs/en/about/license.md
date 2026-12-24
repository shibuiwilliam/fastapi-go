# License

FastAPI Go is free software under the Apache License 2.0. This page summarizes the license and the notices for the projects that FastAPI Go learns from or depends on. The files in the repository are the authority.

## The license of FastAPI Go { #the-license-of-fastapi-go }

The code and the documentation of FastAPI Go are licensed under the [Apache License 2.0](https://github.com/shibuiwilliam/fastapi-go/blob/main/LICENSE). You can use, change, and distribute them, in open and in closed products, under the terms of that license. The license has a patent grant, and it asks you to keep the copyright notice and to state your changes.

When you send a contribution, section 5 of the license applies: it is offered under the same terms, with no additional terms. The project asks for no contributor license agreement.

The copyright holders are "FastAPI Go contributors". FastAPI Go is an independent project, and it is not affiliated with FastAPI, Starlette, Pydantic, or uvicorn.

## The notices { #the-notices }

The file [NOTICE](https://github.com/shibuiwilliam/fastapi-go/blob/main/NOTICE) lists the other projects that FastAPI Go owes something to. It has three kinds of entry.

### Behavior that was ported, not code { #behavior-that-was-ported }

FastAPI Go follows the design and the behavior of these projects. It does not copy their code. The tests check the behavior against the versions in the table.

| Project | Version | License | What FastAPI Go follows |
|---|---|---|---|
| [FastAPI](https://github.com/fastapi/fastapi) | 0.168.4 | MIT | The root package, `openapi`, and `security` |
| [Starlette](https://github.com/Kludex/starlette) | 1.10.x | BSD 3-Clause | Routing, requests, responses, middleware, `staticfiles`, and `templating` |
| [uvicorn](https://github.com/Kludex/uvicorn) | 0.54 or later | BSD 3-Clause | The server, its options, its life cycle, the log format, and the proxy headers |
| [Pydantic](https://github.com/pydantic/pydantic) | 2.14.4 | MIT | The error types and messages, and the JSON Schema that `schema` produces |
| [graphql-js](https://github.com/graphql/graphql-js) | the 16 series | MIT | The format of the GraphQL schema output, and the error messages |

### An asset that is copied { #an-asset-that-is-copied }

One file is copied without change: the page that Swagger UI uses to finish an OAuth2 sign-in. It is served at `/docs/oauth2-redirect` and is available as `fastapi.SwaggerUIOAuth2RedirectHTML`. It comes from [Swagger UI](https://github.com/swagger-api/swagger-ui) 4.14.0, which is licensed under the Apache License 2.0 and is copyrighted by SmartBear Software Inc. The page is fixed and has no user input.

FastAPI Go does not include Swagger UI or ReDoc themselves. By default, the documentation pages load them from a CDN, and you can change the address. See [Custom Docs UI Static Assets](../how-to/custom-docs-ui-assets.md).

### Dependencies { #dependencies }

The core packages use only the Go standard library. The extension packages use these libraries, which `go.mod` records with their versions. No code of them is copied.

| Library | License | Used by |
|---|---|---|
| [grpc-go](https://github.com/grpc/grpc-go) | Apache 2.0 | `grpcx` |
| [protobuf-go](https://github.com/protocolbuffers/protobuf-go) | BSD 3-Clause | `grpcx` |
| [go-genproto](https://github.com/googleapis/go-genproto) | Apache 2.0 | `grpcx`, through grpc-go |
| [gqlparser](https://github.com/vektah/gqlparser) | MIT | `graphql` |
| [levenshtein](https://github.com/agnivade/levenshtein) | MIT | `graphql`, through gqlparser |

The telemetry package also uses the OpenTelemetry libraries for Go. Their exact list is in `go.mod`. If you build a program from FastAPI Go, the licenses of the libraries that your build links apply to your program as well. Check them with the tool that you use for license compliance.

## The licenses of this site { #the-licenses-of-this-site }

The text of this documentation is part of the repository, and it is under the Apache License 2.0 like the code. The documentation site is built with MkDocs and the Material theme, which are separate projects with their own licenses.
