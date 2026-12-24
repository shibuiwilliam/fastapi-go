# Deployment Concepts

Whatever way you deploy an app, the same few questions come up: who ends TLS, how the program starts and restarts, how many processes serve requests, and what runs before the first request. This page explains each concept for a FastAPI Go app. A Go server changes some of the answers, mostly because one process uses every core.

## Security: HTTPS { #security-https }

Browsers and clients expect HTTPS, and the app is usually not the one that handles it. Two layouts are common:

- **A proxy ends TLS.** A reverse proxy or a load balancer holds the certificate, talks HTTPS to the client, and forwards plain HTTP to your server. The server learns the original scheme and client address from `X-Forwarded-Proto` and `X-Forwarded-For`. This is the usual choice, because the proxy also renews certificates and spreads the load. Read [Behind a Proxy](../advanced/behind-a-proxy.md) for the headers and for which proxies to trust.
- **The server ends TLS.** Give the server a certificate and key with `--ssl-certfile` and `--ssl-keyfile`. The standard library does the rest. This is simple for a single machine or an internal service. See [HTTPS](https.md).

The server does not get certificates for you. It reads the files once at startup, and it has no built-in ACME client, because the core of FastAPI Go uses only the standard library.

## Program and process { #program-and-process }

Your program is one executable file. When you start it, the system creates a process, and the server inside it runs every request in its own goroutine. The Go runtime spreads the goroutines over all the cores of the machine, so a handler that waits for a database does not block the others, and handlers that compute run in parallel.

This is the main difference from a Python server. A Python process runs Python code on one core at a time, so the usual advice is to start one process per core. A Go process does not need that for speed. See [Server Workers](server-workers.md).

## Running on startup and restarts { #running-on-startup-and-restarts }

A server must start when the machine boots, and it must start again after a crash. Do not rely on a person to do it. Let a process manager do both: systemd on a Linux machine, the restart policy of a container runtime, or the controller of an orchestrator.

The server helps with three things:

- **Signals.** `SIGTERM` and `SIGINT` start a graceful shutdown. A process manager that stops the program with `SIGTERM` gets a clean stop. See [Graceful Shutdown](graceful-shutdown.md).
- **Exit codes.** `0` is a graceful shutdown, which includes the end of `--limit-max-requests`. `2` is a usage error, such as an unknown flag. `3` is a startup failure: the lifespan failed or the port could not be bound. `1` is any other error. A manager should not restart a program that exits with 2 or 3 in a loop.
- **Panics.** A panic in a handler becomes a `500` response, and the process keeps running. A crash of the whole process is rare, and the manager brings it back.

A systemd unit for the binary of [Run a Server Manually](manually.md) can look like this:

```text
[Unit]
Description=My FastAPI Go app
After=network.target

[Service]
ExecStart=/opt/app/app --host 127.0.0.1 --port 8000 --timeout-graceful-shutdown 30
User=app
Restart=always
RestartSec=2
RestartPreventExitStatus=2 3
TimeoutStopSec=40

[Install]
WantedBy=multi-user.target
```

`Restart=always` also restarts the program after it exits with 0, which is what you need with `--limit-max-requests`. `TimeoutStopSec` is longer than the graceful timeout, so that the server finishes before systemd sends `SIGKILL`.

## Replication: processes and memory { #replication-processes-and-memory }

Running more than one copy of the program is called replication. There are two kinds, and they have different reasons:

- **More processes on one machine** (`--workers`). Each process has its own memory and its own copy of the app. In Python this is how you use more than one core. In Go, one process already uses them all, so you add processes only for isolation: a rolling restart that never drops the listener, a crash that takes down a part of the capacity, or a limit on how long a process lives. See [Server Workers](server-workers.md).
- **More machines or containers** behind a load balancer. This is how you add capacity beyond one machine and survive the loss of one.

Every process holds its own copy of the data that the app loads at startup, so the memory use grows with the number of processes. Start with one process per machine or container, and add replicas at the level of the container or the machine.

## Previous steps before starting { #previous-steps-before-starting }

Some work must run once before the app serves its first request, such as a database migration. Keep it out of the lifespan when you run more than one process, because **every process runs the lifespan**. With `--workers 4`, the startup code runs four times, and so do four replicas. Run the one-time steps in a separate command or an init container, and let the lifespan do only what each process needs for itself, such as opening a connection pool. See [Lifespan](../advanced/lifespan.md).

## Resource use { #resource-use }

- **CPU.** The Go runtime starts as many threads as it has cores to run on. Since Go 1.25, on Linux the default also respects the CPU limit of the container (the cgroup limit), and FastAPI Go requires Go 1.25. You can still set `GOMAXPROCS` yourself.
- **Memory.** A goroutine is small, so many open connections cost little. Set `GOMEMLIMIT` to a value a little below the memory limit of the container, so that the garbage collector works harder before the process is killed for running out of memory.
- **Connections.** Each connection is a file descriptor. A busy server may need a higher limit of open files than the default, for example `ulimit -n` or `LimitNOFILE` in a systemd unit.
- **Limits you can set.** `--limit-concurrency` answers `503` to requests above a number. `--timeout-keep-alive` and the header timeout bound idle connections. See [Limits and Timeouts](limits-and-timeouts.md).

## Settings that do not belong in production { #settings-that-do-not-belong-in-production }

Several settings are for development, and they expose information or cost resources. Check that these are off on a server that other people can reach:

| Setting | What it does | In production |
|---|---|---|
| `fastapi.Debug(true)`, `FASTAPI_GO_DEBUG=1` | Answers an unhandled error with a page that shows the panic and the stack, and logs the route list. | Off. `fastapi-go dev` turns it on, and `fastapi-go run` takes the variable away. |
| `--reload` | Rebuilds and restarts the program when a file changes. | Off. It needs the Go toolchain and the source on the server. |
| `graphql.GraphiQL(true)` | Serves the GraphiQL page. The default is on. | `graphql.GraphiQL(false)`. |
| `graphql.Introspection(true)` | Lets any client read the whole schema. The default is on. | `graphql.Introspection(false)` for a public API. |
| `grpcx.Reflection(true)` and `grpcx.ProtoURL(...)` | Let a client list the services and read the `.proto` files. They are off by default. | Keep them off for a public service. |
| `/docs`, `/redoc`, and `/openapi.json` | The interactive docs and the schema. | Turn them off when the API is private. See [Conditional OpenAPI](../how-to/conditional-openapi.md). |
| `--forwarded-allow-ips '*'` | Trusts the forwarded headers of every client. | Only the addresses of your proxies. |
| No `--timeout-graceful-shutdown` | Waits for ever for requests to finish at shutdown. | Set a number of seconds. |
| `--log-level trace` | Logs every connection and every response chunk. | `info` or `warning`. |

## Differences from FastAPI { #differences-from-fastapi }

* **One process uses every core.** FastAPI deployments start one worker per core. A Go server does not need that, so the answer to "how many workers" is usually 1.
* **No process manager inside the server.** `--workers` makes the program a small supervisor, but it is not a replacement for systemd or an orchestrator. It does not start the program on boot.
* **The lifespan runs once per process.** This is the same as in FastAPI. It matters more when you copy a Python setup with several workers.
* **The server does not manage certificates.** FastAPI users often put a proxy in front for the same reason. FastAPI Go has no ACME client in the core.

See also: [Compatibility differences](../compatibility/differences.md).
