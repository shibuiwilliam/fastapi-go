# Generating SDKs

FastAPI Go builds an OpenAPI 3.1 document for your API, so you can generate a client library, an SDK, for it in many languages. This page shows how to prepare the document so that the generated methods have good names, and how to post-process it when the names are not enough.

You do not need a special tool in FastAPI Go for that. A generator reads the document that your app serves at `/openapi.json`, so the work on your side is to make that document good.

## Why the names matter { #why-the-names-matter }

A generator names each method of the SDK after the `operationId` of the operation. So this page is mostly about the `operationId`, and about how the models appear in the document. The examples use these models:

{* examples/generate-clients/main.go region[item,response-message,user] *}

## Models in the document { #models-in-the-document }

The model of the body of a request and the response model of a route are in `components.schemas`, and the operations refer to them. The generator makes a type for each of them, so a client has typed arguments and results. This app has two routes:

{* examples/generate-clients/main.go region[tutorial001] *}

The first route takes an `Item` and answers with a `ResponseMessage`. The second one returns a list of items. Nothing else is needed for the types. Here are the responses:

{* compat/testdata/golden/generate-clients/001/responses.json case[create-item] *}

{* compat/testdata/golden/generate-clients/001/responses.json case[get-items] show[response] *}

## The default operationId { #the-default-operationid }

Without any option, the `operationId` is made from the name of the route, its path, and its method. These are the ones of the two routes above:

{* compat/testdata/golden/generate-clients/001/openapi.json path[$.paths./items/.post.operationId] *}

{* compat/testdata/golden/generate-clients/001/openapi.json path[$.paths./items/.get.operationId] *}

A generator turns those into method names such as `getItemsItemsGet` and `createItemItemsPost`. They are unique, but they repeat the path and the method, which makes them clumsy.

## Group the operations with tags { #group-the-operations-with-tags }

Tags put the operations in groups, and many generators use the group as a class or a module, so that a client has `client.items` and `client.users`. Add the option `fastapi.Tags` to the routes. The helper `register` adds the same routes as before, plus a route for users, and each route has its tag:

{* examples/generate-clients/main.go region[register] hl[4,7,10] *}

{* examples/generate-clients/main.go region[tutorial002] *}

The tags are in the document, and the `operationId` is the same as before, because the tag is not part of it:

{* compat/testdata/golden/generate-clients/002/openapi.json path[$.paths./items/.post.tags] *}

{* compat/testdata/golden/generate-clients/002/openapi.json path[$.paths./items/.post.operationId] *}

When Hey API's `openapi-ts` 0.97.3 reads this document, it still makes the long names `getItemsItemsGet` and `createItemItemsPost`.

## A custom operationId { #a-custom-operationid }

The fix is to generate the `operationId` yourself. With the option `fastapi.GenerateUniqueID`, one function makes the id of every route that has no `fastapi.OperationID` of its own. This function joins the first tag and the name of the route:

{* examples/generate-clients/main.go region[unique-id] hl[2] *}

Pass it when you create the app:

{* examples/generate-clients/main.go region[tutorial003] hl[1] *}

Now the ids are the tag and the name:

{* compat/testdata/golden/generate-clients/003/openapi.json path[$.paths./items/.post.operationId] *}

{* compat/testdata/golden/generate-clients/003/openapi.json path[$.paths./users/.post.operationId] *}

The same generator makes `itemsGetItems`, `itemsCreateItem`, and `usersCreateUser`. With OpenAPI Generator's `typescript-fetch`, the same document gives `ItemsApi.itemsCreateItem`.

/// warning | Every route needs a tag
The function reads `rc.Tags[0]`. A route without a tag has no first element, so the index panics while the app is built, and `Build` reports it as an error. You find a route without a tag at startup, and not when the generator runs.
///

## Remove the tag from the names { #remove-the-tag-from-the-names }

The tag is now in the name twice: once in the group, and once in the `operationId`, as in `items-create_item`. A generator that groups by tag would produce `client.items.itemsCreateItem`. You can clean the document before you give it to the generator, and keep the unique ids in the app.

The function `RemoveTagPrefix` of the example reads the document, removes the prefix `<first tag>-` from the `operationId` of each operation that has a tag, and writes the document again. It keeps the order of all the members of the document, because it reads the JSON in order and writes it in order:

{* examples/generate-clients/main.go region[remove-tag-prefix] *}

The example program runs it on a file. Start the app in one terminal. It serves the app of the previous section:

```sh
go run ./examples/generate-clients --port 8000
```

In another terminal, download the document and process it:

```sh
curl -s http://127.0.0.1:8000/openapi.json -o openapi.json
go run ./examples/generate-clients remove-tag-prefix openapi.json
```

The program prints a message when it has rewritten the file:

```text
File successfully modified
```

After that, the `operationId` of the file is `create_item`, `get_items`, and `create_user`, and the generated methods are `createItem`, `getItems`, and `createUser` with Hey API's `openapi-ts`. The app itself still serves the long ids, so the interactive docs and the file that you hand to the generator can differ. Run the step in your build, before the generator.

/// tip
Run the generator in your CI after you regenerate `openapi.json`, so that a change to a route updates the client in the same pull request.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The unique-id function.** `generate_unique_id_function=` is `fastapi.GenerateUniqueID`. The function receives a `fastapi.RouteContext`, with `Name`, `Tags`, `Path`, and `Methods`.
* **A missing tag is a `Build` error.** In Python, `route.tags[0]` raises an `IndexError` when the route is created. In Go, the panic is caught and `Build` reports it, with the rest of the definition errors.
* **The post-processing step is Go.** FastAPI shows a Python script and a JavaScript script. The example has the same step in Go.
* **The documents match.** The OpenAPI documents of the three apps on this page, with their keys in order, and the responses, are the same as FastAPI's.

See also: [Path Operation Advanced Configuration](path-operation-advanced-configuration.md) and [Compatibility differences](../compatibility/differences.md).
