# OpenAPI Callbacks

Your API can call another API during the request of a client. For example, a user of your API asks it to create an invoice, and later your API sends a notification to a URL that the user gave. This page shows how to document such a request, the callback, in the OpenAPI document, so that the other developers know what your API will send.

/// info | Documentation only
A callback describes a request that your own code sends to somebody else's API. FastAPI Go does not send it, and it does not serve it. The option documents it in the OpenAPI document and the interactive docs, and nothing else.
///

## The flow { #the-flow }

An API of invoices works like this:

1. A user of your API (an external developer) sends a `POST` request to `/invoices/`. The body is an invoice, and the query parameter `callback_url` is a URL of the user's own API.
2. Your API sends the invoice to the client, collects the money, and then sends a notification to the `callback_url` of the user, as a `POST` request. The body of the notification is an event, and the user's API answers with a small confirmation.

The code for steps 1 and 2 is yours to write. The callback documents the request of step 2.

## The models { #the-models }

The route takes an invoice. The callback sends an event and gets a confirmation back:

{* examples/openapi-callbacks/main.go region[models] *}

## Declare the callback { #declare-the-callback }

A callback has the shape of a route: a method, a path, a body, and a response. FastAPI Go reuses the route machinery for it. You create a router, you register a route on it that describes the request, and you pass the router to the option `fastapi.Callbacks`.

Create the router with the route that documents the callback:

{* examples/openapi-callbacks/main.go region[callback-router] hl[3,5,7,9,10] *}

Three things are special here:

- The path is not a path of your API. It is a template that tells the reader where the request goes, written in the placeholder style of FastAPI's own documentation. `{$callback_url}` stands for the value of the query parameter `callback_url`, and `{$request.body.id}` is the field `id` in the body of the original request. The OpenAPI specification writes such values as [runtime expressions](https://spec.openapis.org/oas/v3.1.0#key-expression), for example `$request.query.callback_url`, so a validating tool may not accept the placeholder form.
- The body of the route, `InvoiceEvent`, is the body that your API sends. The response model, `InvoiceEventReceived`, is what you expect to get back.
- The handler never runs. It only gives the route its parameters and its result type. It can return `nil, nil`.

The name of the route, `invoice_notification`, is the name of the callback in the document.

## Add the callback to the route { #add-the-callback-to-the-route }

Now pass the router with `fastapi.Callbacks` to the route that triggers it. The route itself is an ordinary one. The query parameter has the type `*fastapi.HTTPURL`, so a client that sends something that is not an `http` or `https` URL gets a `422`:

{* examples/openapi-callbacks/main.go region[tutorial001] hl[5,10,11] *}

The router is not included in the app, so its route does not exist for clients. A request to the callback path answers `404`, like any unknown path:

{* compat/testdata/golden/openapi-callbacks/001/responses.json case[callback-route-not-served] show[response] *}

A request to the real route works as usual:

{* compat/testdata/golden/openapi-callbacks/001/responses.json case[callback-url] *}

## Check the documentation { #check-the-documentation }

The operation of `POST /invoices/` has a `callbacks` object. The key is the name of the callback, then the runtime expression, then the operation that describes the request. The operation has its own body, response, and `operationId`:

{* compat/testdata/golden/openapi-callbacks/001/openapi.json path[$.paths./invoices/.post.callbacks] *}

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A router as the argument.** FastAPI reads `callbacks=invoices_callback_router.routes`, the list of routes of a throwaway `APIRouter`. FastAPI Go reads `fastapi.Callbacks(router)` with the router itself. The router is never included in an app.
* **A type, not a keyword.** The callback body and the response model come from the handler input and from `fastapi.ResponseModel[T]()`.
* **The documents match.** The OpenAPI document of the example, with its keys in order, is the same as FastAPI's, and the responses are too.

See also: [OpenAPI Webhooks](openapi-webhooks.md) and [Compatibility differences](../compatibility/differences.md).
