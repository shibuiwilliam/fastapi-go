# OpenAPI Generation

This page explains how FastAPI Go builds the OpenAPI document, which rules make it comparable with the output of FastAPI, and where the documentation pages come from. Read it before you change the generator or the `openapi` package.

## How the document is built { #how-the-document-is-built }

`(*App).OpenAPI()` is the counterpart of FastAPI's `app.openapi()`. The generator is in `core/openapi*.go`, and the document model and the serializer are in the `openapi` package. When the app serves the document, which is the default, `Build()` generates it once. A schema that cannot be generated is a `Build()` error, so you learn about it at startup. When you call `OpenAPIURL("")`, the document is generated on the first call of `OpenAPI()`. The result is immutable and shared. Adding a route later makes the next `Build()` generate it again.

The generator works in two stages:

1. For each route, it builds the dependency graph without the overrides, because FastAPI does not reflect `dependency_overrides` in the document. It adds the schemas of the parameters, the body, the response model, the extra responses, and the stream items to a `schema.SchemaGenerator`.
2. It takes the definitions from the generator, and then it assembles the paths and the operations in the same order in which FastAPI inserts the keys. The assembly builds an ordered raw tree, and `openapi.DocumentFromMap` turns that tree into the document.

```mermaid
flowchart LR
    R["Routes and their dependency graphs, without overrides"] --> G["Add the schemas to the SchemaGenerator"]
    G --> D["Definitions: components, sorted, -Input and -Output"]
    D --> O["Operations: operationId, summary, parameters, responses"]
    O --> N["Remove the null keys"]
    N --> J["JSON with the key order of FastAPI"]
```

An operation takes its name from the handler function. The generator turns the function name into snake case, so `readItem` becomes `read_item`. The summary is `Read Item`, and the operation ID is `read_item_items__item_id__get`: the name and the path (without the convertors), with each non-word character replaced by `_`, followed by the method. An anonymous function has no name. Register it with `fastapi.Name`, or `Build()` fails.

A document can be replaced as a whole. `SetOpenAPIFunc` sets a function that returns the document, and `GenerateOpenAPI()` runs the built-in generator, which is the counterpart of FastAPI's `get_openapi`. The function is called once for each build.

## Matching FastAPI's output { #matching-fastapis-output }

The OpenAPI JSON must be comparable with the JSON of FastAPI, so the generator reproduces these rules:

- **Key order.** The top level is `openapi`, `info`, and so on, with `paths`, `webhooks`, and `components` in this order. Inside an object, the keys follow the declaration order of FastAPI's models. A schema follows the key order of Pydantic, with `default` last.
- **No nulls.** A key whose value is null is removed, recursively, from objects. An array keeps its nulls.
- **Sorted components.** The definitions in `components` are sorted by name.
- **Names and summaries.** The operation ID and the summary come from the rules above. An operation ID that appears twice produces a warning at build time and not an error.
- **Parameters.** They come in the order path, query, header, cookie. The parameters of the dependencies follow those of the route itself.
- **The 422 response.** The generator adds it, with the `HTTPValidationError` definition, only when the route has parameters or a body and the route declares no `422`, `4XX`, or `default`.
- **Input and output schemas.** A model gets the suffix `-Input` or `-Output` only when it is used in both modes and the two schemas differ.
- **Floats.** The numeric keywords that FastAPI declares as float, such as `minimum`, are written the way Python writes them, for example `1.0`.

Go maps have no order, so the generator sorts the keys of a map that a user passes in. When you need an order, pass an `*openapi.Map[any]` or a `*schema.Object`. Inside the generator, a path item that has a parameters list is passed as a raw ordered map and not as the typed model, because the typed model writes the keys in another order.

The comparison with FastAPI happens in the `compat/` golden tests, which run the real FastAPI and compare the output. See [Compatibility tests](../testing/compat.md).

## Documentation pages { #documentation-pages }

`New` sets up four routes, as FastAPI does: `/openapi.json`, `/docs` (Swagger UI), `/docs/oauth2-redirect`, and `/redoc` (ReDoc). You turn them off with the options `OpenAPIURL("")`, `DocsURL("")`, and `RedocURL("")`. The routes answer GET and HEAD.

- The routes are not in the router of the app. The dispatcher puts them before the routes of the app, so they win over a user route with the same path. They do not appear in `App.Routes()`, but you can find them by name with `URLPathFor`.
- The root path comes only from the server: the `--root-path` option, the mount prefix, or the test client. The code does not read `X-Forwarded-Prefix`. It adds the root path to `servers` and to the URLs in the HTML.
- The HTML matches FastAPI byte for byte, except for the escaping of the title and the URLs, which FastAPI does not do. The parameters of Swagger UI that are in a Go map come after the default ones in sorted order.
- The bytes of the JSON are built once for each build and each root path, and the cache keeps the 32 most recently used root paths. `OpenAPIJSON()` returns a copy.
- The page `/docs/oauth2-redirect` is a fixed asset of Swagger UI. Its source and license are in the [`NOTICE` file](https://github.com/shibuiwilliam/fastapi-go/blob/main/NOTICE).

## Known differences { #known-differences }

A few parts of the generator do not match FastAPI. For example, the order of the methods of one route follows the order of registration, and `include_in_schema` is not supported on a model field. The [intentional differences](../../compatibility/differences.md) page lists them. When you add a difference, record it there.

## Where the rules live { #where-the-rules-live }

- [OpenAPI generation, and the documentation UI and its cache](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 8.3 and 8.4.
- [Compatibility policy for OpenAPI](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese), section 10.
- [Naming of definitions](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/schema-naming.md) (Japanese).
