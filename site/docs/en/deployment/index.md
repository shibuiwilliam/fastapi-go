# Deployment

Deploying means making your app available to its users: you put the program on a machine, start it, and keep it running. A FastAPI Go app helps here, because the whole program is a single executable file that contains its own server. This section explains the choices and the settings that matter.

## What deployment means { #what-deployment-means }

Deployment has a few parts, and each one has a page:

1. **Build the program.** `go build` makes one executable for the machine you choose, and you can build it on a different machine. See [Run a Server Manually](manually.md).
2. **Start it and keep it running.** A process manager restarts it after a crash and starts it when the machine boots. See [Deployment Concepts](concepts.md).
3. **Make it reachable.** Users connect to a proxy or a load balancer, which ends HTTPS and forwards the requests, or to the server itself. See [HTTPS](https.md) and [Behind a Proxy](../advanced/behind-a-proxy.md).
4. **Scale and replace it.** You run more copies, and you stop old ones without losing requests. See [Server Workers](server-workers.md) and [Graceful Shutdown](graceful-shutdown.md).
5. **Watch it.** The server writes logs in uvicorn's format. See [Logging](logging.md).

## Strategies { #strategies }

You have three common ways to run the binary, and you can change from one to another because the program does not change:

- **On a machine you manage.** Copy the binary, and let systemd run it. Put a proxy in front for HTTPS. Start with [Run a Server Manually](manually.md).
- **In a container.** Build an image that holds only the binary, and let a platform such as Kubernetes or a container service run and replicate it. See [Docker](docker.md).
- **On a platform that runs your code or image.** The platform provides the proxy, the restarts, and the scaling. See [Cloud Providers](cloud.md).

## The pages { #the-pages }

| Page | What it answers |
|---|---|
| [Versions](versions.md) | Which versions to use, and how to upgrade. |
| [HTTPS](https.md) | TLS in the server or in a proxy, and HTTP/2. |
| [Run a Server Manually](manually.md) | Build the binary and start the server. |
| [Deployment Concepts](concepts.md) | Startup, restarts, replication, previous steps, and the settings that do not belong in production. |
| [Cloud Providers](cloud.md) | What a platform needs from your program. |
| [Server Workers](server-workers.md) | When to use `--workers`, and how the supervisor works. |
| [Docker](docker.md) | A small container image and how it stops. |
| [Server Settings and Options](server-settings.md) | Every option of the server, and the uvicorn options that Go does not need. |
| [Logging](logging.md) | The log format and `--log-config`. |
| [Limits and Timeouts](limits-and-timeouts.md) | Protection against slow and too many clients. |
| [Graceful Shutdown](graceful-shutdown.md) | What happens on `SIGTERM`, and how to bound it. |

## A short checklist { #a-short-checklist }

Before an app faces real users, check these points:

- The server listens on the address you mean: `--host 0.0.0.0` in a container, and `127.0.0.1` behind a proxy on the same machine.
- TLS is ended somewhere, and the server trusts the forwarded headers of that proxy only.
- `--timeout-graceful-shutdown` is set, and it is shorter than the stop timeout of your platform.
- Debug mode, `--reload`, and development tools such as GraphiQL are off. See [the list](concepts.md#settings-that-do-not-belong-in-production).
- The program restarts after a crash, and one-time work such as a migration does not run in every process.
