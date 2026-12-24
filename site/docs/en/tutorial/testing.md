# Testing

You can test your FastAPI Go app with the standard `testing` package and the package `fastapitest`, which sends requests to your app inside the test process. This page shows how to write the tests, how to keep them next to the app, and how to test an app with headers, bodies, and errors.

There is nothing to install: `go test` runs the tests, and `fastapitest` is part of the module.

## Use the test client { #use-the-test-client }

`fastapitest.New(t, app)` creates a client for the app. It does not start a server and does not open a network port. It calls the app directly, with the request that a real server would give it, and it returns the complete response.

Here is the app, which answers `GET /` with a message:

{* examples/testing/main.go region[message,tutorial001] *}

To test it:

1. Create a test function. Its name starts with `Test`, and it takes a `*testing.T`. This is the convention of `go test`.
2. Create the client with `fastapitest.New(t, app)`.
3. Send a request with a method of the client, such as `c.Get("/")`.
4. Check the response with the `Assert` methods, or read the status, the headers, and the body from it.

{* examples/testing/client_test.go region[test-read-main] hl[3,4] *}

`AssertStatus` and `AssertJSON` fail the test when the check does not hold, and they return the response, so you can chain them. `AssertJSON` compares the JSON values, so the order of the keys and the form of a number do not matter. You can give it a JSON string, or any Go value, which is marshaled first.

A test function is a plain function. The client waits for the response, so there is no `await` and no async setup. If you know async tests from Python, see [Async Tests](../advanced/async-tests.md).

### What the response has { #what-the-response-has }

The methods `Get`, `Post`, `Put`, `Patch`, `Delete`, `Head`, and `Options` return a `*fastapitest.Response`. These are the parts you use most:

| Part | What it is |
|---|---|
| `StatusCode` | The status code. |
| `Header` | The headers, as an `http.Header`. |
| `Body` and `Text()` | The body, as bytes and as a string. A body with `gzip` or `deflate` is decoded. |
| `JSON(&v)` | Decodes the body into `v`. |
| `AssertStatus`, `AssertHeader`, `AssertText`, `AssertJSON` | Fail the test when the check does not hold. |
| `ServerErrors` | The errors that no handler answered. See [Errors in the app](#errors-in-the-app). |

The client reports a problem with `t.Fatalf`, so no method returns an error that you must check.

## Send data to the app { #send-data-to-the-app }

You pass what the request needs as options after the path:

| To send | Use |
|---|---|
| A path parameter or a query string | Write it in the path, `c.Get("/items/foo?q=bar")`, or use `fastapitest.Query("q", "bar")`. |
| A JSON body | `fastapitest.JSON(v)`. It marshals any value, such as a struct or a map. |
| Form fields | `fastapitest.Form("name", "value")`. Add `fastapitest.File(...)` for a multipart form. |
| A raw body | `fastapitest.Body(content, contentType)`. |
| Headers | `fastapitest.Header("X-Token", "value")`. |
| Cookies | `fastapitest.Cookie("name", "value")`. |
| Basic credentials | `fastapitest.BasicAuth("user", "password")`. |

`fastapitest.Query` replaces the query string of the path, so write the whole query in one of the two ways. `Header` and `Cookie` can also be given to `fastapitest.New`, and then they are the defaults of every request of that client.

The client behaves like `httpx`, which Starlette's `TestClient` is built on: the base URL is `http://testserver`, cookies are kept in a jar, and redirects are followed unless you pass `fastapitest.FollowRedirects(false)`.

## Separate the tests { #separate-the-tests }

In a real project, you keep the tests in files next to the code that they test. A Go test file ends with `_test.go`, and it is in the same package as the app. The compiler leaves it out of your program:

```text
.
├── go.mod
├── main.go
└── main_test.go
```

The app is in `main.go`, and the test calls a function that returns it. The example has such a function:

{* examples/testing/main.go region[app-a] *}

The test is the same as before, with the function in place of the app:

{* examples/testing/client_test.go region[test-app-a] hl[3] *}

Keep the app in a function that returns a new `*fastapi.App` each time. Then every test has its own app and its own data, and the tests can run in parallel with `t.Parallel()`. A test in the package `main` does not run `main`, so the call to `uvicorn.Main` happens only when you run the program.

## Test a bigger app { #test-a-bigger-app }

Now the same ideas with an app that has more routes. The route `GET /items/{item_id}` and the route `POST /items/` both need an `X-Token` header. The first returns an error for a wrong token or a missing item, and the second returns an error for a wrong token or an item that exists.

The model and the token:

{* examples/testing/main.go region[item] *}

The app:

{* examples/testing/main.go region[app-b] *}

The handlers return `fastapi.NewHTTPException(...)` for the error cases, and the app answers them with the status and a JSON `detail`. For a missing token, the app answers `422`, because the header is required:

{* compat/testdata/golden/testing/app-b/responses.json case[no-token] show[response] *}

### Test the read route { #test-the-read-route }

Three cases of the read route have the same shape: a path, a token, a status, and a body. A table test with subtests keeps them short. Each subtest runs in parallel, so it calls `c.WithT(t)` to get a view of the client that reports to the subtest. Without it, a failure in a subtest would call the `t` of the parent test, which breaks the test runner. [Async Tests](../advanced/async-tests.md#share-a-client-with-subtests) explains more.

{* examples/testing/client_test.go region[test-read-item] hl[3,18,19:21] *}

### Test the create route { #test-the-create-route }

To send a body, pass `fastapitest.JSON`. The test below sends a struct and decodes the answer into another one with `resp.JSON(&got)`:

{* examples/testing/client_test.go region[test-create-item] hl[7,11] *}

The body does not have to be a struct. A map works too, and it is handy when the test wants to send a body that your Go type could not express:

{* examples/testing/client_test.go region[test-create-existing-item] hl[6,7] *}

Each test creates its own app with `appB()`, so the item that one test creates is not visible to another.

When you do not know how to send something, look at the options above. If you know the `httpx` option for it, the `fastapitest` option has the same meaning. For `Client` and its options, see the [package documentation](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/fastapitest).

## The lifespan { #the-lifespan }

When your app has a [lifespan](../advanced/lifespan.md), `fastapitest.New` runs its startup, and the end of the test runs its shutdown. This app fills a store at startup and clears it at shutdown:

{* examples/testing/main.go region[items-app] hl[4,6,7] *}

The test does not call `Startup`. The items exist when the first request arrives:

{* examples/testing/client_test.go region[test-lifespan] hl[3] *}

To turn the lifespan off, or to share it between clients, see [Testing the Lifespan](../advanced/testing-lifespan.md).

## Errors in the app { #errors-in-the-app }

The handler of the store above returns a plain error for an unknown item, as the FastAPI example raises a `KeyError`. No exception handler answers it, and a real client gets a `500`:

{* compat/testdata/golden/testing/004/responses.json case[missing] show[response] *}

In a test, that is almost always a bug, so the client fails the test when an app error is not answered by a handler. This is the default, and it is the same as `raise_server_exceptions=True` of Starlette's `TestClient`. To test the answer that the client would get, pass `fastapitest.RaiseServerExceptions(false)`. The `500` is returned, and the errors are in `resp.ServerErrors`:

{* examples/testing/client_test.go region[test-server-error] hl[3,5] *}

An `HTTPException` is not a server error. It is the normal way to return `404` or `400`, and the client returns it as any other response.

## Replace dependencies, test WebSockets { #replace-dependencies-test-websockets }

Two more topics have their own pages:

* To replace a database, a user lookup, or a call to another service in a test, override the dependency. See [Testing Dependencies with Overrides](../advanced/testing-dependencies.md).
* To test a WebSocket route, use `c.WebSocketConnect(path)` of the same client. See [Testing WebSockets](../advanced/testing-websockets.md).

## Run the tests { #run-the-tests }

Run the tests of your module with `go test`:

```sh
go test ./...
```

Add `-v` to list each test, `-run` with a name or a pattern to run some of them, and `-race` to run the race detector:

```sh
go test -race -v -run 'TestReadItem' ./...
```

Use `-race` in your CI. Tests that call `t.Parallel()` and an app that serves many requests can have a data race that a single request does not show.

## Recap { #recap }

* Create a client with `fastapitest.New(t, app)`, and send requests with `c.Get`, `c.Post`, and the other methods.
* Check the answer with `AssertStatus`, `AssertJSON`, and the other `Assert` methods, or read `StatusCode`, `Header`, `Body`, and `JSON(&v)`.
* Send data with the options `Header`, `Cookie`, `Query`, `JSON`, `Form`, `File`, and `Body`.
* Build a new app for each test. Use `t.Parallel()` and `c.WithT(t)` in subtests.
* The client runs the lifespan, and it fails the test on an error that no handler answered.
* Run `go test -race ./...`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A function in the package, not a pytest file.** FastAPI uses `TestClient(app)` from Starlette and `pytest`, with `httpx` installed. FastAPI Go uses `fastapitest.New(t, app)` and `go test`, with nothing to install.
* **Assertions are methods.** In Python you write `assert response.status_code == 200`. `fastapitest` has `AssertStatus`, `AssertHeader`, `AssertText`, and `AssertJSON`, and you can also read the fields and write the checks yourself.
* **Failures go through `t`.** The client calls `t.Fatalf`, so call it on the goroutine of the test, or use `c.WithT(t)` in a subtest. There is no error value to check.
* **The lifespan runs by default.** Starlette's `TestClient` runs the lifespan only inside `with TestClient(app) as client`. `fastapitest.New` always runs it, and shuts it down with `t.Cleanup`.
* **Server errors fail the test.** This is the behavior of `raise_server_exceptions=True` in Starlette, and `RaiseServerExceptions(false)` turns it off.
* **JSON bodies are Go values.** `fastapitest.JSON` marshals a struct or a map. There is no need for `jsonable_encoder` in the test.
* **Only the apps are compared.** The compatibility tests of this project compare the apps of this page with FastAPI's answers. The test code is Go, and it is not compared.

See also: [Async Tests](../advanced/async-tests.md), [Testing WebSockets](../advanced/testing-websockets.md), and [Compatibility differences](../compatibility/differences.md).
