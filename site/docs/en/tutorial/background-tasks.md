# Background Tasks

You can define functions that run after the response has been sent. This is useful for work that must happen because of a request, but that the client does not need to wait for.

Examples are an email that confirms an action, or a slow processing of data. A mail server can take seconds to answer. The route returns the response at once, and a background task sends the email.

## Use BackgroundTasks { #using-backgroundtasks }

Add a field of the type `*fastapi.BackgroundTasks` to the input struct of the handler. The field has no tag. The framework creates the task list of the request and fills the field:

{* examples/background-tasks/main.go region[tutorial001] hl[5] *}

## Create a task function { #create-a-task-function }

A task is a function `func(ctx context.Context) error`. It can do anything, and it can use the variables around it. In this example, the task writes a file, which stands in for sending an email:

{* examples/background-tasks/main.go region[write-notification] *}

The path of the file is a variable of the example, so that the tests can write to a temporary file:

{* examples/background-tasks/main.go region[log-path] *}

The function that you pass to the list has no parameters of its own, because the signature is fixed. Bind the arguments with a closure, as the example does with `in.Email` and the text of the message.

## Add the task { #add-the-task }

In the handler, call `AddTask` on the list:

{* examples/background-tasks/main.go region[tutorial001] hl[7:9] *}

The handler returns the response as usual. The server sends it to the client, and then it runs the task:

{* compat/testdata/golden/background-tasks/001/responses.json case[send] *}

The task has run when the test client returns the response, because the test client waits for the tasks of each request. This test checks the content of the file:

{* examples/background-tasks/main_test.go region[test-notification] *}

## Dependency injection { #dependency-injection }

You can also use `*fastapi.BackgroundTasks` in a provider, in a sub-dependency, and in the handler. The framework gives all of them the same list, so the tasks from every level run together, after the response.

In this example, the provider returns the query parameter `q`. When the request has a `q`, the provider adds a task that logs it. The handler adds a second task with the address:

{* examples/background-tasks/main.go region[write-log] *}

{* examples/background-tasks/main.go region[tutorial002] hl[4,9,15,19] *}

The tasks run in the order in which they were added. The task of the provider comes first, because the provider runs before the handler. After the response, the file `log.txt` has the line `found query: ...` and then the line `message to ...`. This test checks the order:

{* examples/background-tasks/main_test.go region[test-order] *}

Run the example, which serves this second app:

```sh
go run ./examples/background-tasks
```

Then send a request with a query parameter:

{* compat/testdata/golden/background-tasks/002/responses.json case[with-q] *}

## When the tasks run { #when-the-tasks-run }

The tasks of a request run one after the other, in the order in which you added them, on a goroutine that the app tracks. A few rules follow from that:

* The response is sent first. A slow task does not delay it.
* The context of a task is not the context of the request. The end of the request does not cancel it. The server cancels it only when the time for a graceful shutdown has run out.
* A task that returns an error is logged. The response has been sent, so the client does not see the error. The remaining tasks of that request do not run.
* The cleanup of a [dependency with cleanup](dependencies/dependencies-with-yield.md#when-the-cleanup-runs) that has the request scope runs after the tasks.
* The tasks of different requests can run at the same time. Protect a variable or a file that they share.

When the server stops, it waits for the tasks that are running or queued, and it stops the lifespan after that. A task that has a context to watch should watch it, so that the shutdown does not wait for it after the time is up. This test sends a request to a real server and shuts the app down. The task has finished when `Shutdown` returns:

{* examples/background-tasks/main_test.go region[test-shutdown] hl[13] *}

See [Graceful Shutdown](../deployment/graceful-shutdown.md#background-tasks) for the order of the steps.

## Add tasks to a response you build { #add-tasks-to-a-response-you-build }

When a handler returns a response that you build yourself, set its `Background` field to a list. `fastapi.NewBackgroundTasks` creates an empty list. The tasks of the list run after that response, in the same way. The tasks that a `*fastapi.BackgroundTasks` field collected during the request become the `Background` of a built-in response that has none. If you set `Background` yourself, the response keeps your list, and the tasks of the field do not run.

## Caveat { #caveat }

A background task runs in the same process as the app. For heavy computation that does not need to share memory with the app, or for work that must survive a restart of the server, use a job queue and workers in other processes. Such tools need more setup, such as a message broker, but they can run the work on many servers.

For small jobs that need the variables and objects of the app, such as sending an email notification, `fastapi.BackgroundTasks` is the right tool.

To bound how many task lists run at the same time, pass `fastapi.BackgroundWorkers(n)` to `fastapi.New`. By default, the number is not limited.

## Recap { #recap }

* Add a field of the type `*fastapi.BackgroundTasks` to the input struct of a handler or of a provider.
* Call `AddTask` with a function `func(ctx context.Context) error`, and bind the arguments with a closure.
* The tasks of a request run one after the other, after the response has been sent, and the server waits for them when it shuts down.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A field, not a parameter.** FastAPI reads a parameter of the type `BackgroundTasks`. FastAPI Go reads the field `*fastapi.BackgroundTasks` of the input struct, in the handler and in the providers.
* **A closure for the arguments.** FastAPI's `add_task(write_notification, email, message="some notification")` takes the function and then its arguments. `AddTask` takes one function, `func(ctx context.Context) error`, and you bind the arguments with a closure.
* **No `async` and no thread pool.** FastAPI runs an `async def` task on the event loop and a `def` task in a thread pool. A Go task is one kind of function and runs on a goroutine.
* **An independent context.** The task receives a `context.Context` that the end of the request does not cancel. The server cancels it when the graceful shutdown times out.
* **The server waits for the tasks.** `App.Shutdown` waits for the running tasks, and then it stops the lifespan. The server's graceful-shutdown timeout limits the wait.
* **Not for WebSocket routes.** In a WebSocket route, FastAPI hands over a `BackgroundTasks` whose tasks never run. FastAPI Go reports a `*fastapi.BackgroundTasks` field in a WebSocket route as an error when the app is built.
* **A limit as an option.** `fastapi.BackgroundWorkers(n)` limits how many task lists run at once. FastAPI has no such limit.
* **`BackgroundTask` of Starlette.** To attach tasks to a response that you build, set the `Background` field of the response to a list. There is no separate type for a single task.

See also: [Compatibility differences](../compatibility/differences.md), [Lifespan](../advanced/lifespan.md), and [Dependencies with yield](dependencies/dependencies-with-yield.md).
