# Compatibility

FastAPI Go answers the same request as FastAPI with the same status code, the same JSON, the same important headers, and the same OpenAPI document. This chapter says how closely it does that, how that is checked, and where it does not.

The chapter has three pages. This page explains the terms. The [Compatibility Matrix](matrix.md) gives a status to every page of the official FastAPI documentation. [Intentional Differences](differences.md) lists what behaves differently and why.

## What is matched { #what-is-matched }

FastAPI Go follows the behavior of FastAPI, not its documentation. When the two disagree, the source code and the tests of FastAPI decide. The versions that it follows are:

| Project | Version |
|---|---|
| FastAPI | 0.168.4 |
| Starlette | 1.10 |
| uvicorn | 0.54 or later |
| Pydantic | 2.14.4 (pydantic-core 2.50.5) |

What a client can observe is matched in this order of priority:

1. The HTTP status code.
2. The JSON of the response, in particular the body of a `422` response.
3. The headers.
4. The OpenAPI document.
5. The format of the log.

Some behaviors are matched exactly, because clients depend on them:

- The `detail` list of a `422` response: `type`, `loc`, `msg`, `input`, and `ctx`. The `type` and `msg` strings are the ones of Pydantic v2.
- The JSON body of `404` and `405` responses, the `Allow` header of a `405` response, and the `413` response (plain text when `Content-Length` is over the limit, JSON when the body grows over the limit while it is read).
- The `307` redirect of `redirect_slashes`.
- The status code and the `WWW-Authenticate` header of every security scheme.

The OpenAPI document matches FastAPI byte for byte in the cases that are tested. This includes the order of the keys, the removal of `null` values, the sorting of the components, and the rules that derive `operationId` and `summary`.

## How it is checked { #how-it-is-checked }

Compatibility is checked in two steps.

1. **Go tests.** The expected values of the unit tests and the integration tests come from the source and the tests of the reference implementation.
2. **Differential tests.** A Python FastAPI app and a FastAPI Go app are built from the same specification. The Python app produces golden files: the status, the headers, the body, and `openapi.json` of each request. The Go app must produce the same output. The examples in this documentation use these golden files, so the responses that you read here are checked output.

A [difference](differences.md) is written down when the two outputs cannot be the same, with the reason. You can read how a golden file is made in [Compatibility tests](../contributing/testing/compat.md).

## Status { #status }

Every page of the official FastAPI documentation has a status here. The status says how closely FastAPI Go matches FastAPI for that page.

| Status | Meaning |
|---|---|
| Compatible | The page's examples behave the same: the same status codes, JSON, headers, and OpenAPI. |
| Compatible with approximations | Same behavior, except for small differences that the page lists. |
| Partially supported | Part of the page is not supported yet. |
| Alternative | Go solves the same problem in a different way. The page shows how. |
| Not supported | Intentionally not supported. The page says why. |
| Not verified yet | Not checked against FastAPI yet. |

The status describes behavior. It does not say how much a page explains.

Most pages are Compatible. The pages with the status Alternative are the ones about a Python-only tool or concept: SQL databases with SQLModel, templates with Jinja2, WSGI, custom request and route classes, Python types, dataclasses, async tests, testing the lifespan, GraphQL with Strawberry, and the general how-to page. Each of them shows the Go way to reach the same goal. The only page that is Not supported is the guide to migrate from Pydantic v1 to Pydantic v2, because Pydantic v1 is not a goal of this project.

Every page of the tutorial, the advanced guide, and the how-to guides ends with a section "Differences from FastAPI". It starts with the line that links the FastAPI page and its status. The rest of the section lists what is written differently in Go and what behaves differently.

## Beyond the matrix { #beyond-the-matrix }

The matrix covers the 99 pages of the tutorial, the advanced user guide, and the how-to section of the FastAPI documentation. Other parts of FastAPI Go have no page to compare with, for example the `fastapi-go` command, GraphQL, gRPC, and the telemetry package. [Intentional Differences](differences.md) lists what is different from the closest tool, such as the `fastapi` command, Strawberry, or the OpenTelemetry integration of FastAPI.

If you know FastAPI and you want to port an app, start with [Migrating from FastAPI](../migration/index.md).

## Report a difference { #report-a-difference }

A difference that is not on the [list](differences.md) is a bug, or a gap in the list. Open an issue with the request, the response of FastAPI, and the response of FastAPI Go. [Help FastAPI Go](../about/help.md) says where to ask.
