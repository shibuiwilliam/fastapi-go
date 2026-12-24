# Concurrency

This page lists the places where FastAPI Go starts goroutines, what owns each one, and how each one ends. Read it before you add a goroutine, a lock, or shared state.

## Deterministic by default { #deterministic-by-default }

The default order of execution, of errors, and of cleanup is the same as in FastAPI, which is the declaration order. Parallel work is opt-in, or it is automatic only where the benefit is clear and the observable result does not change. When a feature runs work in parallel, the result must still follow the sequential order. The [parallel resolution of dependencies](dependency-injection.md#parallel-resolution) is the model: the response, the order of the 422 errors, the reported error, and the order of cleanup are the same as in a sequential run.

## Request-level parallelism { #request-level-parallelism }

`net/http` runs each connection in its own goroutine, and with HTTP/2 each stream. One process uses all the cores. There is no split between sync and async handlers, and no threadpool that limits blocking calls.

This changes what the worker option of the server means. In uvicorn, `--workers` is the way to use many cores. In FastAPI Go it is for process isolation and for recycling long-running processes. See [Server workers](../../deployment/server-workers.md).

```mermaid
flowchart TB
    CN["Connection or stream goroutine, owned by net/http"] --> HD["Handler and pipeline"]
    HD -->|"parallel dependencies, opt-in"| BR["Branch goroutines"]
    HD -->|"streaming response"| PR["Producer goroutine"]
    HD -->|"after the response"| RG["App task registry"]
    RG --> BT["Background tasks and request-scope cleanup"]
    ST["Startup"] -->|"lifespan dependencies"| LD["Lifespan goroutines"]
    BR -. "ends when every branch has finished" .-> HD
    PR -. "ends when the context is cancelled" .-> CN
    BT -. "ends when done, or when graceful shutdown cancels the context" .-> RG
    LD -. "ends before Startup returns" .-> ST
```

Every goroutine has an owner and a way to end. A solid arrow shows who starts a goroutine, and a dotted arrow shows how it ends.

## Dependencies, lifespan, and limits { #dependencies-lifespan-and-limits }

Three features of the dependency system use goroutines or block on a wait:

- The opt-in parallel resolution runs sibling dependencies in branches. The call returns only after every branch has finished.
- The lifespan dependencies start in parallel when they do not depend on each other. `Startup` returns after all of them have finished or failed.
- The concurrency limit of a dependency is a semaphore. The wait for a slot respects the context.

[Dependency injection internals](dependency-injection.md) has the details and the rules of each feature.

## Background tasks and shutdown { #background-tasks-and-shutdown }

The tasks of a response run in a goroutine after the response is sent. The tasks of one response run one after another, in the order you added them, as in FastAPI. The app tracks the goroutine in its task registry. The request-scope cleanup of the dependencies runs in the same goroutine, after the last task, or in its own tracked goroutine when the response has no tasks and a dependency has a cleanup. `BackgroundWorkers(n)` limits how many responses run their tasks at the same time. The default is no limit, as in FastAPI.

A graceful shutdown waits for these goroutines. When the graceful timeout of the server passes, the context of the tasks is cancelled, and the code waits one more second for them to return. A task that does not return cannot be stopped in Go, so the code logs it and stops waiting. A forced exit, which is a second interrupt signal, cancels the tasks at once. The stop functions of the lifespan are not cut by the graceful timeout, because uvicorn does the same. See [Graceful shutdown](../../deployment/graceful-shutdown.md).

## Streaming { #streaming }

A streaming response, such as JSON Lines or Server-Sent Events, has a producer goroutine. The producer sends items through a channel with a buffer of one, so a slow client slows the producer down, and the producer cannot run ahead without limit. The keepalive of Server-Sent Events uses a ticker. When the client disconnects, the context is cancelled, and the producer stops.

The writer batches the flushes. It flushes when its buffer is full, when the producer has nothing ready, and before the end or an error. The bytes on the wire are the same as in FastAPI. Only the boundaries of the chunks differ, because FastAPI sends one chunk for each ASGI message. A client cannot observe this. The [intentional differences](../../compatibility/differences.md) page records it.

## GraphQL and gRPC { #graphql-and-grpc }

The GraphQL executor resolves the sibling fields of a query in parallel, with a limit, and runs the fields of a mutation one after another, as the specification says. A data loader with a batch window removes the N+1 queries. gRPC uses one goroutine for each stream, and it shares the port with the REST routes by multiplexing HTTP/2.

## Rules for contributors { #rules-for-contributors }

- Give every goroutine an owner and a way to end. Pass it a context. Write down in the code who waits for it.
- A built app is immutable. Do not add a field that a request writes to the app.
- Do not share request state between requests. State that belongs to a request lives in the request and its context.
- Share a cache only through `sync.Map` or `atomic` values.
- Run the tests with `-race`. CI requires it.
- Test timers with `testing/synctest`, and check for leaked goroutines with the leak helper of the package that you change. There is no shared one; each package has its own. See [Fuzzing, race detection, and synctest](../testing/fuzz-race-synctest.md).

## Where the rules live { #where-the-rules-live }

- [Goroutine policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese), section 7.
- [Parallel resolution of dependencies](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 5.2.6.
- [Design principles](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese), section 7.
