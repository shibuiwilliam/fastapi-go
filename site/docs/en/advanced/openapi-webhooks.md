# OpenAPI Webhooks

Some APIs call their users. When something happens, such as a new subscription, the API sends a request to a URL that the user registered. This page shows how to document those requests, which are called webhooks, in the OpenAPI document, so that your users know what to expect and can write the receiving side.

/// info | Documentation only
A webhook is a request that your code sends, and the user's server receives. FastAPI Go does not send it and does not serve it. The document describes it, and your code sends it, for example with `net/http`.
///

## Webhooks and paths { #webhooks-and-paths }

A normal route describes a request that a client sends to your API, so it has a path. A webhook describes a request that your API sends, so the path of the user's server is not yours to know. OpenAPI 3.1 therefore has a separate object, `webhooks`, where each entry is named after the event and not after a URL.

## Declare a webhook { #declare-a-webhook }

The app has a router for them, which you get with `app.Webhooks()`. You register a webhook with the same functions as a route, on that router. The "path" that you give is the name of the webhook. It is the name of the event, and it does not need a slash.

The body of the request that your API sends is a `Subscription`:

{* examples/openapi-webhooks/main.go region[subscription] *}

The webhook and a normal route, in one app:

{* examples/openapi-webhooks/main.go region[tutorial001] hl[3:9] *}

The handler of a webhook never runs, because nothing sends a request to it. It gives the route its input and its result type, so the handler body can be `return nil, nil`. The `Description` is the text that the reader of the document sees.

The second route, `/users/`, is a normal one and answers as usual:

{* compat/testdata/golden/openapi-webhooks/001/responses.json case[read-users] show[response] *}

A request to the name of the webhook gets a `404`, because the route does not exist for clients:

{* compat/testdata/golden/openapi-webhooks/001/responses.json case[webhook-not-served] show[response] *}

## Check the documentation { #check-the-documentation }

The document has a key `webhooks` next to `paths`, and tools that read OpenAPI 3.1 can show the webhook with its body schema:

{* compat/testdata/golden/openapi-webhooks/001/openapi.json path[$.webhooks] *}

/// tip | The operationId
The `operationId` of a webhook is derived from its name and its path, like for every route, and for a name without a slash it looks odd, as in `new_subscriptionnew_subscription_post`. FastAPI makes the same value. If a client generator needs a clean name, set it with `fastapi.OperationID` on the webhook.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A router with the registration functions.** FastAPI uses the decorator `@app.webhooks.post("new-subscription")`. FastAPI Go calls `fastapi.Post(app.Webhooks(), "new-subscription", handler, ...)`, the same function as for a route, on the router that `app.Webhooks()` returns.
* **No docstring.** FastAPI reads the description from the docstring. FastAPI Go takes it from `fastapi.Description`.
* **The documents match.** The OpenAPI document of the example, with its keys in order, is the same as FastAPI's, and so are the responses.

See also: [OpenAPI Callbacks](openapi-callbacks.md) and [Compatibility differences](../compatibility/differences.md).
