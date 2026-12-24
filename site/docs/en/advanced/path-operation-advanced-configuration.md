# Path Operation Advanced Configuration

The options on [Path Operation Configuration](../tutorial/path-operation-configuration.md) cover the usual needs. This page shows the rest: the `operationId`, routes that stay out of the OpenAPI document, a long description with a cut, and a way to add any key to an operation.

/// warning
These options change the OpenAPI document, and some of them change what generated clients look like. Use them when you know what the tools around your API expect.
///

## The operationId { #the-operationid }

Each operation in the OpenAPI document has an `operationId`. Client generators use it as the name of the method, so it has to be unique in the document. The default is made from the name of the route, its path, and its method, for example `read_items_items__get`.

To choose it for one route, use the option `fastapi.OperationID`:

{* examples/path-operation-advanced-configuration/main.go region[read-items] *}

{* examples/path-operation-advanced-configuration/main.go region[tutorial001] hl[4] *}

The value goes into the document as it is:

{* compat/testdata/golden/path-operation-advanced-configuration/001/openapi.json path[$.paths./items/.get.operationId] *}

### One rule for all the routes { #one-rule-for-all-the-routes }

If you want a rule for all the routes, give a function to the option `fastapi.GenerateUniqueID`. It receives a `fastapi.RouteContext`, the merged view of the route, with its name, path, methods, and tags. The function runs for each route that has no `fastapi.OperationID` of its own. This one uses the name of the route as the `operationId`:

{* examples/path-operation-advanced-configuration/main.go region[tutorial002] hl[2:4] *}

{* compat/testdata/golden/path-operation-advanced-configuration/002/openapi.json path[$.paths./items/.get.operationId] *}

/// warning
When you use the name of the route as the `operationId`, make sure that every route has its own name. A route name is the option `fastapi.Name`, or the name of the handler function in snake case. Two routes with the same name would have the same `operationId`, and the document would be wrong.
///

The page [Generating SDKs](generate-clients.md) uses this option to make names that a client generator likes.

## Exclude a route from OpenAPI { #exclude-a-route-from-openapi }

To serve a route and keep it out of the OpenAPI document, and so out of the interactive docs and the generated clients, use `fastapi.IncludeInSchema(false)`:

{* examples/path-operation-advanced-configuration/main.go region[tutorial003] hl[4] *}

The route still works:

{* compat/testdata/golden/path-operation-advanced-configuration/003/responses.json case[read-items] show[response] *}

And the document has no path for it:

{* compat/testdata/golden/path-operation-advanced-configuration/003/openapi.json path[$.paths] *}

The option also works on an `App`, a router, and an `IncludeRouter` call. The levels are combined with AND, so a route is in the document only if no level excluded it.

## A description with a cut { #a-description-with-a-cut }

A description can be long and can have Markdown. Go does not keep the comment of a function in the compiled program, so you give the text to `fastapi.Description`. A raw or concatenated string constant keeps the lines.

The framework cuts the description at the first form feed character, `\f`. What comes after it is not in the OpenAPI document, so it is a place for notes to the readers of the code. The model of this example is:

{* examples/path-operation-advanced-configuration/main.go region[item] *}

The description and the route:

{* examples/path-operation-advanced-configuration/main.go region[docstring] hl[7,8] *}

{* examples/path-operation-advanced-configuration/main.go region[tutorial004] hl[7] *}

The document has the text before the `\f`:

{* compat/testdata/golden/path-operation-advanced-configuration/004/openapi.json path[$.paths./items/.post.description] *}

## Add keys to an operation { #add-keys-to-an-operation }

`fastapi.OpenAPIExtra` merges any map into the OpenAPI operation of a route. Dictionaries are merged recursively, lists are concatenated, and any other value replaces what is there. A typical use is an extension that starts with `x-`:

{* examples/path-operation-advanced-configuration/main.go region[tutorial005] hl[5] *}

{* compat/testdata/golden/path-operation-advanced-configuration/005/openapi.json path[$.paths./items/.get] *}

## Describe a body that you read yourself { #describe-a-body-that-you-read-yourself }

The same option can replace the part of the document that the framework would have generated. This is useful when you read the body yourself, because there is no input field to generate a schema from.

In this example the handler takes the raw request through a field of the type `*fastapi.Request`. It reads the bytes with `BodyBytes`, and the framework does not look at the body. The option `fastapi.OpenAPIExtra` describes the body for the documentation:

{* examples/path-operation-advanced-configuration/main.go region[obj-helper] *}

{* examples/path-operation-advanced-configuration/main.go region[tutorial006] hl[3:10,11:28] *}

The helper `obj` builds an `*openapi.Map`, a map that keeps the order in which you set the keys. A plain Go map has no order, so its keys are written in sorted order. Use `*openapi.Map` when the order of the keys in the document matters to you.

The operation now has the `requestBody` that you wrote, and the interactive docs show it:

{* compat/testdata/golden/path-operation-advanced-configuration/006/openapi.json path[$.paths./items/.post.requestBody] *}

The handler gets the bytes, whatever the format is, and it can parse them as it likes. This one only reports the size of the body, and it answers with a made-up item:

{* compat/testdata/golden/path-operation-advanced-configuration/006/responses.json case[json] *}

/// tip | Other formats
A body in a format such as YAML is parsed in the same way: read the bytes, and give them to the parser of your choice. The core of FastAPI Go has no dependency for YAML, so you add a library to your application. Describe the content type in the `OpenAPIExtra` option, for example `application/x-yaml`.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Options, not decorator arguments.** `operation_id=`, `include_in_schema=`, and `openapi_extra=` are `fastapi.OperationID`, `fastapi.IncludeInSchema`, and `fastapi.OpenAPIExtra`. `generate_unique_id_function=` is `fastapi.GenerateUniqueID`, and its function receives a `fastapi.RouteContext`, whose `Name` field is the name of the route.
* **No docstring.** FastAPI reads the description from the docstring. FastAPI Go has no docstrings at run time, so you give the text to `fastapi.Description`. The cut at `\f` is the same.
* **Key order.** A Go map has no order, so the keys of a map are written sorted. Give an `*openapi.Map` to control the order. FastAPI keeps the order of the dictionary.
* **The documents match.** The OpenAPI documents of the examples on this page, with their keys in order, are the same as FastAPI's for the same routes.

See also: [Compatibility differences](../compatibility/differences.md) and [Path Operation Configuration](../tutorial/path-operation-configuration.md).
