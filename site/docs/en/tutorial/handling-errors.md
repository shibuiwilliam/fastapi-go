# Handling Errors

Sometimes your API must tell the client that something is wrong: the client is not allowed to do something, the item does not exist, or the request is not valid. This page shows how to return an error with a status code, how to add headers to it, and how to replace the handlers that turn an error into a response.

## Return an HTTPException { #return-an-httpexception }

A handler has the signature `func(ctx context.Context, in In) (Out, error)`. To answer with an error status, return an error that carries the status. `fastapi.NewHTTPException` builds one from a status code and a detail:

{* examples/handling-errors/main.go region[read-item] hl[6] *}

You return the error, and the handler stops there. The client gets the status and a JSON body with the `detail`:

{* compat/testdata/golden/handling-errors/001/responses.json case[not-found] *}

The `detail` can be any value that can be converted to JSON, not only a string. When the detail is `nil`, the response uses the standard phrase of the status, such as `Not Found`.

A request for an item that exists is answered as usual:

{* compat/testdata/golden/handling-errors/001/responses.json case[found] show[response] *}

The router uses the same error for the routes that do not exist and the methods that are not allowed. The `Allow` header lists the methods of the path:

{* compat/testdata/golden/handling-errors/001/responses.json case[method-not-allowed] headers[content-type,allow] *}

## Add custom headers { #add-custom-headers }

Some errors need headers, for example `WWW-Authenticate` in security. Write the error as a struct literal, and set `Headers`:

{* examples/handling-errors/main.go region[tutorial002] hl[8:12] *}

{* compat/testdata/golden/handling-errors/002/responses.json case[not-found] headers[content-type,x-error] *}

## Install custom exception handlers { #install-custom-exception-handlers }

You can define your own error type, and tell the app how to answer it. Any type that implements `error` works:

{* examples/handling-errors/main.go region[unicorn] *}

Register a handler with `fastapi.ExceptionHandler`. The type of the `err` parameter of the handler selects which errors it receives:

{* examples/handling-errors/main.go region[tutorial003] hl[3:7,12] *}

The handler receives the request and the error, and returns the response. In this example, a route returns a `*UnicornException` for the name `yolo`, and the handler answers with status `418`:

{* compat/testdata/golden/handling-errors/003/responses.json case[yolo] *}

The app looks for a handler in the order in which you registered them, and uses the first one that matches the error. It also looks inside errors that wrap another error, so an error that you wrap with `fmt.Errorf("...: %w", err)` still finds the handler of the inner error.

To answer an error for one status code only, use `fastapi.StatusExceptionHandler(app, 404, h)`. It is also the way to change only the `404` or `405` answers of the router.

## Override the default handlers { #override-the-default-exception-handlers }

FastAPI Go has default handlers for `*fastapi.HTTPException` and for `*fastapi.RequestValidationError`. You replace a default handler when you register a handler for the same type.

### Override the request validation error { #override-request-validation-exceptions }

When a request has invalid data, FastAPI Go creates a `*fastapi.RequestValidationError`, and the default handler answers with status `422`. To change the answer, register a handler for that type:

{* examples/handling-errors/main.go region[tutorial004] hl[6:12] *}

`err.Errors()` returns the list of the errors, each with its location `Loc` and its message `Msg`. The helper `pyTuple` of the example prints a location the way the FastAPI tutorial does:

{* examples/handling-errors/main.go region[py-tuple] *}

An invalid path value now gets a plain text answer with status `400`:

{* compat/testdata/golden/handling-errors/004/responses.json case[not-int] *}

### Override the HTTPException handler { #override-the-httpexception-handler }

The first handler of the same example replaces the default handler for `*fastapi.HTTPException`. It answers with plain text. The route of this example returns an `HTTPException` with status `418` for the item `3`:

{* examples/handling-errors/main.go region[read-int-item] hl[5] *}

{* compat/testdata/golden/handling-errors/004/responses.json case[418] *}

This handler also answers the `404` and `405` errors of the router, because they are `HTTPException` errors too:

{* compat/testdata/golden/handling-errors/004/responses.json case[not-found] *}

### Use the body of the request validation error { #use-the-requestvalidationerror-body }

A `*fastapi.RequestValidationError` has the field `Body`, which is the body that the client sent. It is the parsed JSON, or the text of the body when it is not valid JSON. You can log it, or send it back to the client while a developer debugs the API:

{* examples/handling-errors/main.go region[item-model] *}

{* examples/handling-errors/main.go region[tutorial005] hl[6:9,13] *}

The handler builds an ordered object, so the key `detail` comes before `body` in the answer. The function `schema.AppendJSONable` converts the value in the same way as the encoder in [JSON Compatible Encoder](encoder.md).

Now send an invalid body:

{* compat/testdata/golden/handling-errors/005/responses.json case[size-text] *}

## Reuse the default handlers { #reuse-the-default-exception-handlers }

You can run your own code and then call the default handler. The functions `fastapi.HTTPExceptionHandler` and `fastapi.RequestValidationExceptionHandler` are the default handlers:

{* examples/handling-errors/main.go region[tutorial006] hl[4,5,8,9] *}

The answers are the same as the default answers, and each error is also logged:

{* compat/testdata/golden/handling-errors/006/responses.json case[not-int] show[response] *}

## Errors without a handler { #errors-without-a-handler }

If a handler or a provider returns an error that no handler matches, or if the code panics, the outermost layer of the app answers with status `500`. To change that answer, register a handler for the type `error` with `fastapi.ExceptionHandler`. It is the handler for server errors, and the app calls it last.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Return, do not raise.** FastAPI uses `raise HTTPException(status_code=404, detail="Item not found")`. FastAPI Go uses `return nil, fastapi.NewHTTPException(404, "Item not found")`. To add headers, write the struct literal `&fastapi.HTTPException{...}`.
* **Handlers are generic.** FastAPI uses `@app.exception_handler(UnicornException)`. FastAPI Go uses `fastapi.ExceptionHandler(app, h)`, and the type of the handler's `err` parameter selects the errors.
* **One `HTTPException` type.** FastAPI has its own `HTTPException` and Starlette's. A handler for FastAPI's class does not answer the `404` and `405` of the router, but one for Starlette's class does. FastAPI Go has one type, and `ExceptionHandler` with `*fastapi.HTTPException` answers the errors of the router too. Use `StatusExceptionHandler` to change only the `404` or `405`.
* **Matching order.** FastAPI looks at the class of the error and its parents, and the most specific class wins. FastAPI Go uses the first registered handler that matches the error or one of the errors that it wraps. Register a handler for a specific type before a handler for a broad interface.
* **Bodies for 204 and 304.** A custom handler can return a body with `204` or `304`, but Go's `net/http` does not send it.

See also: [Compatibility differences](../compatibility/differences.md), [Request Body](body.md), and [Path Operation Configuration](path-operation-configuration.md).
