# Advanced User Guide

The [Tutorial - User Guide](../tutorial/index.md) is enough to build most APIs. This section adds features that you need less often, or only for some applications. Each page stands on its own, so you can read them in any order, and skip the ones that you do not need.

The examples follow the same rules as in the tutorial. Every Go block is included from a program in the `examples/` directory, and the programs are compiled and tested with the framework. See [Run the code](../tutorial/index.md#run-the-code) if you have not run one yet.

## Read the tutorial first { #read-the-tutorial-first }

The pages here use the ideas of the tutorial without explaining them again: input structs and their tags, response models, providers, and the options of the registration functions. If a term is new to you, look it up in the [Glossary](../about/glossary.md) or read the matching tutorial page first.

## Responses { #responses }

The tutorial shows how to return data. These pages show how to control the response itself:

- [Stream Data](stream-data.md): send a body in chunks.
- [Additional Status Codes](additional-status-codes.md): answer with a status that the route did not declare.
- [Return a Response Directly](response-directly.md): skip the response model.
- [Custom Response](custom-response.md): HTML, plain text, redirects, streams, and files.
- [Response Cookies](response-cookies.md), [Response Headers](response-headers.md), and [Response - Change Status Code](response-change-status-code.md): set them on the response that the framework builds.
- [JSON with Bytes as Base64](json-base64-bytes.md): send binary data in JSON.
- [Strict Content-Type Checking](strict-content-type.md): when a body is read as JSON.

## The OpenAPI document { #the-openapi-document }

FastAPI Go builds an OpenAPI 3.1 document from your code. These pages shape it:

- [Path Operation Advanced Configuration](path-operation-advanced-configuration.md): the `operationId`, hidden routes, and extra keys.
- [Additional Responses in OpenAPI](additional-responses.md): document responses that the handler returns by hand.
- [OpenAPI Callbacks](openapi-callbacks.md) and [OpenAPI Webhooks](openapi-webhooks.md): document the requests that your API sends.
- [Generating SDKs](generate-clients.md): prepare the document for client generators.

## Types { #types }

[Advanced Types in Go](advanced-python-types.md) and [Plain Structs Instead of Dataclasses](dataclasses.md) show how the types that Python code uses for unions, optional values, and data classes look in Go.

## Application features { #application-features }

The other pages of this section cover the larger parts of an application: advanced dependencies, security, middleware, lifespan events, settings, sub-applications, running behind a proxy, templates, WebSockets, using the request directly, request body limits, mounting any `http.Handler`, and testing. Open the section in the navigation to see them.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}
