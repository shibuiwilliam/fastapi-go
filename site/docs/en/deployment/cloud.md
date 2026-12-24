# Deploy FastAPI Go on Cloud Providers

You can deploy a FastAPI Go app on almost any cloud provider, because it needs very little from the platform. This page lists what it needs, so that you can check a platform against it. It does not recommend a provider.

## What the app needs { #what-the-app-needs }

The app is one of two things, and most platforms accept at least one of them:

- **A static executable.** `CGO_ENABLED=0 go build` gives a file that has no dependency on the machine, apart from the kernel. A virtual machine or a platform that runs a binary needs nothing else installed. See [Run a Server Manually](manually.md).
- **A container image.** A multi-stage build gives an image that holds the executable. See [Docker](docker.md).

The program is a server that listens on a port. That is all the platform has to know.

## What to check on a platform { #what-to-check-on-a-platform }

- **The port and the address.** The server listens on `127.0.0.1:8000` by default. Set `--host 0.0.0.0` and the port that the platform expects. Every option can also be set with an environment variable named `UVICORN_<NAME>`, for example `UVICORN_HOST` and `UVICORN_PORT`, which suits platforms that configure a service through variables. If the platform gives the port in a variable of another name, such as `PORT`, copy it into `UVICORN_PORT` in the platform's configuration, or read it in your `main` and set the `Port` field of a `uvicorn.Config`.
- **HTTPS.** Most platforms end TLS in front of your program. Then give the server the addresses of that proxy in `--forwarded-allow-ips`, so that it reads the forwarded headers. See [Behind a Proxy](../advanced/behind-a-proxy.md) and [HTTPS](https.md).
- **Stopping.** Platforms send `SIGTERM`, wait for a period, and then send `SIGKILL`. Set `--timeout-graceful-shutdown` below that period, and consider `--timeout-lame-duck` so that the router stops sending traffic first. See [Graceful Shutdown](graceful-shutdown.md).
- **Health checks.** Add a route that answers quickly, and point the platform's health check at it.
- **Logs.** The server writes to standard error and standard output, which is where platforms collect logs. See [Logging](logging.md).
- **Scaling.** Run more copies of the program, one process per container or instance, and let the platform balance them. One process uses all of its cores. See [Server Workers](server-workers.md).
- **Configuration and secrets.** Read them from environment variables. See [Settings and Environment Variables](../advanced/settings.md).
- **One-time work.** Run migrations in a separate step, not in the lifespan of every copy. See [Deployment Concepts](concepts.md#previous-steps-before-starting).
