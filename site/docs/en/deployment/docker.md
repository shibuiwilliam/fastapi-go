# FastAPI Go in Containers: Docker

A Go app builds to one static executable, so its container image can be very small: the binary and nothing else. This page shows a multi-stage `Dockerfile`, the options that matter in a container, and how the container stops.

## A container image for the app { #a-container-image-for-the-app }

Build the binary in one stage, and copy only the binary into a minimal image in the next. The first stage has the Go toolchain, and the final image has no shell, no package manager, and no compiler:

```dockerfile
FROM golang:1.25 AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
EXPOSE 8000
ENTRYPOINT ["/app"]
CMD ["--host", "0.0.0.0", "--port", "8000", "--timeout-graceful-shutdown", "20"]
```

Here is what each part does:

- `golang:1.25` is the build image. The module needs Go 1.25 or later. Use the newest patch release, because the HTTP/2 security fixes come with the Go release that builds the binary.
- Copying `go.mod` and `go.sum` first, and running `go mod download`, lets Docker cache the downloaded modules. The cache is reused until a dependency changes.
- `CGO_ENABLED=0` makes the binary static, so it runs in an image without a C library. `-trimpath` and `-ldflags="-s -w"` make it smaller and independent of the build path.
- `distroless/static` is an image for static binaries, and the `nonroot` tag runs the program as an unprivileged user. Any other minimal base image, or `scratch`, works the same way, as long as the file system has what your app needs, such as CA certificates for outgoing HTTPS calls and time zone data.
- `EXPOSE 8000` only documents the port. The port is the one in `CMD`.
- `--host 0.0.0.0` is required. The default `127.0.0.1` is the container's own loopback, and the published port could not reach it.

Put the options in `CMD` and the program in `ENTRYPOINT`, so that a person can override the options with `docker run <image> --port 9000` and keep the program.

## Build and run it { #build-and-run-it }

```sh
docker build -t myapp .
docker run -d --name myapp --stop-timeout 30 -p 8000:8000 myapp
```

`--stop-timeout 30` gives the container 30 seconds to stop. That is more than the 20 seconds of `--timeout-graceful-shutdown` in the `CMD`, as [the section on signals](#the-exec-form-and-signals) requires. Without it, `docker stop` waits only 10 seconds before it kills the process.

Then open `http://127.0.0.1:8000/docs`, or send a request with `curl`.

## The exec form and signals { #the-exec-form-and-signals }

Write `ENTRYPOINT` and `CMD` in the exec form, as a JSON list, as above. The program is then the process with the id 1, and it receives the signal from `docker stop` directly. The shell form (`CMD /app --port 8000`) starts a shell that does not pass the signal on, so the server would never begin its graceful shutdown.

The server handles `SIGTERM` and `SIGINT`. `docker stop` sends `SIGTERM`, waits, and sends `SIGKILL` after the stop timeout (10 seconds by default). So:

- Set `--timeout-graceful-shutdown` to less than the stop timeout, or raise the stop timeout (`docker stop -t`, `stop_grace_period`, or `terminationGracePeriodSeconds` in Kubernetes). Otherwise the runtime kills the process before the server has finished.
- Behind a load balancer, add `--timeout-lame-duck 5` or similar. During that time the server keeps accepting connections and tells every client to close the connection after its next response, so a balancer that has not yet noticed the shutdown moves on. See [Graceful Shutdown](graceful-shutdown.md).

### The exit code { #the-exit-code }

After a graceful shutdown caused by `SIGTERM`, a server that is not process 1 ends the process with that same signal, as uvicorn does, so the exit code is 143. As process 1 of a container, the kernel does not let a signal with the default action end the process, so the server does not send it: it ends the process normally with the exit code 0. uvicorn does the same, so the codes match. These are the exit codes that we observed with Docker:

| Container | Stopped with | Exit code |
|---|---|---|
| The server is process 1 | `docker stop` (`SIGTERM`) | 0 |
| The server is process 1 | `SIGINT` | 0 |
| The server is process 1, with `--workers 2` | `docker stop` | 0 |
| `docker run --init` (an init process is 1) | `docker stop` | 143 |

The logs of all of these runs show a complete graceful shutdown, and the code is not a sign of a failure. Platforms accept 0 after a stop. If you want the exit code 143 (the shell's code for "ended by `SIGTERM`") to tell a stop from a normal exit, run the container with `--init` (`init: true` in Compose), which makes the server a child of a small init process.

## Behind a proxy { #behind-a-proxy }

In most deployments a proxy or load balancer ends TLS and forwards plain HTTP to the container. Two options matter:

- The server believes `X-Forwarded-For` and `X-Forwarded-Proto` only from the addresses in `--forwarded-allow-ips`, which are `127.0.0.1` and `::1` by default. The proxy is another container with its own address, so the default does not trust it. Give the address or the network of the proxy, for example `--forwarded-allow-ips 172.18.0.0/16`.
- When the proxy serves the app under a path prefix and removes it, add `--root-path /api/v1`.

Trust `*` only when nothing but the proxy can reach the container. See [Behind a Proxy](../advanced/behind-a-proxy.md).

## One process per container { #one-process-per-container }

Keep to **one server process per container** and let the platform replicate containers: more containers on the same machine, or across machines. A container is then simple to reason about: one process, one log stream, one health state, and the platform restarts it when it fails.

A single Go process already uses every core that the container may use, so you do not need `--workers` to use the CPU limit. See [Server Workers](server-workers.md) for the cases where more than one process helps. The supervisor works in a container, including the `distroless` image above.

## Health checks and logs { #health-checks-and-logs }

- The image above has no shell and no `curl`, so a `HEALTHCHECK` instruction that runs one cannot work. Let the platform call an HTTP route of your app (a liveness and a readiness probe in Kubernetes, a health check of the load balancer). You write that route as an ordinary handler.
- The server writes the server log to standard error and the access log to standard output, which is what container runtimes collect. See [Logging](logging.md).

## Differences from FastAPI { #differences-from-fastapi }

* **No base image with the framework.** FastAPI projects start from a Python image and install packages. A FastAPI Go image holds one binary, built in a separate stage, and the runtime image can be `distroless` or `scratch`.
* **No worker count to tune per core.** FastAPI advice for containers is one process per container with the platform doing replication. That is also the answer here, and the single process uses all its cores.
* **The exit code of a stop.** uvicorn ends itself with the signal that it received, and the Go server does the same. As process 1 of a container the signal cannot end the process, so both exit with 0 after `SIGTERM` and after `SIGINT` (we ran uvicorn in a container to check). With `--init` the server exits with 143, as it does outside a container.
* **Build the image in two stages.** The first stage compiles. There is no `--reload` and no source in the final image.

See also: [Compatibility differences](../compatibility/differences.md).
