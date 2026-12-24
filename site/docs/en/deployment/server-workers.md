# Server Workers: Multiple Processes

A worker is a copy of your server in its own process. In a Python deployment, you start one worker per core to use all of them. A Go process already uses every core, so most apps run well with one worker. This page explains what `--workers` does, when to use it, and how to operate it.

## How many workers { #how-many-workers }

Start with **one process**. The server runs each request in its own goroutine, and the Go runtime runs the goroutines on all the cores of the machine. You do not add processes to get more CPU.

More than one process helps in a few cases:

- **Rolling restarts without a gap.** With more than one worker, `SIGHUP` replaces the workers one at a time while the others keep serving.
- **Isolation.** A worker that runs out of memory or leaks is restarted without taking the whole service with it. With `--limit-max-requests` each worker retires after a number of requests and a fresh one takes its place.

If you run in containers, the usual answer is still one process per container and more containers. See [Docker](docker.md). The measure that decides is your own load test on your own app, so measure before you add workers.

## Start the workers { #start-the-workers }

Pass `--workers` to the program, or set `WEB_CONCURRENCY`:

```sh
./app --workers 4
```

```sh
WEB_CONCURRENCY=4 ./app
```

The flag wins over the variable. `--workers 0` means 1. With 1 there is no supervisor, and the process serves the requests itself. In a `uvicorn.Config`, the field is `Workers`.

When you ask for more than one worker, the process you started becomes a **supervisor**. It does not serve requests:

1. It binds the listening socket once.
2. It starts each worker by running the same program again, with the same arguments and environment. It passes the socket and a pipe for health checks to the worker.
3. The workers all accept connections on the one socket. The operating system hands each connection to one of them.
4. It keeps the workers alive, and it handles the signals below.

The log shows the supervisor first, and then each worker starting its own lifespan:

```text
INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)
INFO:     Started parent process [51200]
INFO:     Started server process [51310]
INFO:     Waiting for application startup.
INFO:     Application startup complete.
INFO:     Started server process [51311]
INFO:     Waiting for application startup.
INFO:     Application startup complete.
```

/// warning | The lifespan runs in every worker
Every worker runs the startup and shutdown of your lifespan, so one-time work such as a migration runs once per worker. Do it before you start the program. See [Deployment Concepts](concepts.md#previous-steps-before-starting).
///

### What the program must do { #what-the-program-must-do }

The workers are the program itself, started again. So:

- `main` must call `uvicorn.Main` or `uvicorn.Run`. That call is where a process finds out that it is a worker (an environment variable tells it) and serves the inherited socket.
- Do the slow initialization of your own inside the lifespan, not before `Run`. A worker answers the supervisor's health check only after `Run` or `Main` is called. If your `main` takes longer than `--timeout-worker-healthcheck` (5 seconds by default) before that, the supervisor kills the worker as unresponsive.
- `--workers` does not work with a `Config.Listener` that your program made, because a listener cannot be passed to another process. It does not work with `uvicorn.Server`, either: use `Run` or `Main`.
- Unix only. On Windows, `--workers` above 1 is a configuration error.

## Signals { #signals }

Send the signals to the **supervisor** process:

| Signal | What happens |
|---|---|
| `SIGTERM`, `SIGINT` | Stop. The supervisor sends `SIGTERM` to every worker, and each one shuts down gracefully. A second `SIGINT` or `SIGTERM` makes the supervisor send `SIGINT` to the workers to force them. |
| `SIGHUP` | Rolling restart. For each worker in turn, the supervisor starts a replacement, waits until it is ready, and then retires the old one. If a replacement does not become ready, the supervisor keeps the old worker and stops the restart. |
| `SIGTTIN` | Start one more worker. |
| `SIGTTOU` | Stop one worker. The count never goes below 1. |

A worker that was told to stop and does not finish is killed with `SIGKILL` after the graceful timeout plus 5 seconds. When `--timeout-graceful-shutdown` is not set, the limit is 30 seconds plus 5.

Every restart starts a new process, so it reads the files again. A rolling restart with `SIGHUP` is therefore how you load a renewed TLS certificate, since each worker reads the certificate files when it starts. A single process has to be restarted for that.

## Failures and restarts { #failures-and-restarts }

- A worker that dies is started again. If one keeps dying within a short time, the supervisor waits longer each time, from 500 ms up to 30 seconds, and it forgets the history after the worker has lived 60 seconds. A worker that exits with 0, as it does after `--limit-max-requests`, is replaced at once.
- A worker that does not answer the health check within `--timeout-worker-healthcheck` is killed and replaced.
- A worker that exits with the code 3 (startup failure) stops the supervisor, which also exits with 3.
- When the supervisor itself disappears, even by `SIGKILL`, the workers notice that the health-check pipe has closed and shut down gracefully.

### A new binary needs a new supervisor { #a-new-binary-needs-a-new-supervisor }

A worker is a fresh run of the supervisor's own executable. On Linux the supervisor runs it through `/proc/self/exe`, so replacing the file on disk does not change the version of the workers it starts: they are always the same version as the supervisor. **To deploy a new version, restart the supervisor.** `SIGHUP` restarts workers of the old version.

On other systems, the supervisor runs the file at the path it was started with. It checks the file on each start and logs a warning when the file changed, because the new worker may then be a newer version than the supervisor.

## No gunicorn { #no-gunicorn }

FastAPI deployments sometimes put gunicorn in front of uvicorn to manage the workers. Here the supervisor is part of the server, with the same signals and the same restart rules. There is nothing to install, and no gunicorn worker class. Use systemd or an orchestrator to keep the supervisor itself running. See [Deployment Concepts](concepts.md#running-on-startup-and-restarts).

## Differences from FastAPI { #differences-from-fastapi }

* **You rarely need it.** FastAPI documents one worker per core because Python runs on one core per process. A Go process uses all of them.
* **The workers run your program again.** uvicorn spawns workers that import the app by its name. A Go server has no import string, so it runs the program itself again with the same arguments. `main` must reach `Run` or `Main`.
* **A worker that fails to start stops the supervisor with 3.** uvicorn's supervisor exits with 0 in that case.
* **Restarts back off.** uvicorn restarts a crashing worker every 0.5 seconds without a limit. The Go supervisor waits longer after repeated failures.
* **A stuck shutdown is forced.** uvicorn waits for ever for a worker. The supervisor sends `SIGKILL` after the graceful timeout plus 5 seconds, and it does the same for a worker whose supervisor has gone.
* **Unix only.** There is no `--workers` on Windows.

See also: [Compatibility differences](../compatibility/differences.md).
