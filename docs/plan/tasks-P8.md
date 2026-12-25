# P8 uvicorn server (M4)

The index is [`PLAN.md`](../../PLAN.md). The format and operating rules are in `CLAUDE.md` §13. Only the orchestrator edits this file.

- [x] **P8-01** Config and the API used from a program — deps: P2-14 — agent: `impl` (2026-12-23 done. Config has all options, default values, and validation. Unimplemented options return a "not implemented" error from Run (P8-02 and later). --help matches the real uvicorn. Reviewed.)
  - Content: Give `uvicorn.Config` all options, set the default values the same as uvicorn, and validate them. Provide `Run`, `NewServer`, and `Server.Serve(ctx)`.
  - DoD: The table of default values matches §1 of `docs/reference/uvicorn.md`.
- [x] **P8-02** CLI flags and environment variables — deps: P8-01 — agent: `impl` (2026-12-23 done. Most of it was already in P8-01. Audited against the real uvicorn and click, and the differences fixed. Flag names are checked in both directions against the golden of the real --help.)
  - Content:
    - `uvicorn.Main(handler)`: align the flag names with uvicorn.
    - Environment variables: `UVICORN_<PARAM>`, `WEB_CONCURRENCY`, and `FORWARDED_ALLOW_IPS`.
    - `--env-file` and `--version`.
    - Precedence: CLI, then environment variables, then default values.
  - DoD: Tests that cover all flags pass.
- [x] **P8-03** Listener — deps: P8-01 — agent: `impl` (2026-12-23 done. uds, fd, systemd, IPv6, backlog. The review is planned for all of P8 together. Reviewed.)
  - Content: host and port (IPv6, port 0), uds (0666, removed at exit), fd, backlog (ListenConfig), and systemd socket activation (an extension).
  - DoD: Tests that confirm startup and shutdown for each method pass.
- [x] **P8-04** Lifecycle — deps: P8-03, P7-10 — agent: `impl` (2026-12-23 done. Waiting for review. Reviewed (approved). Findings fixed.)
  - Content:
    - lifespan runs before bind (auto, on, or off).
    - Write a startup log. If startup fails, exit with code 3.
    - Signal handling: a second SIGINT forces termination. After exit, re-send the signal.
    - Perform graceful shutdown in this order.
      1. lame duck
      2. stop accepting
      3. close idle connections
      4. wait for in-flight requests, hijacked WebSockets, and background tasks to complete
      5. cancel ctx on timeout
      6. run the lifespan shutdown
  - DoD: Scenario tests (synctest and process tests) pass.
- [x] **P8-05** HTTP behavior — deps: P8-01 — agent: `impl` (2026-12-23 done. uvicorn's HTTP behavior. Review findings are fixed.)
  - Content:
    - Timeouts and size limits: keep-alive (IdleTimeout), ReadHeaderTimeout (an intentional incompatibility), and MaxHeaderBytes.
    - Default headers: server, date, and custom headers.
    - 500 for unhandled panics and when there is no response.
    - Detect a Content-Length mismatch.
  - DoD: Behavior tests pass, and compat.md records them.
- [x] **P8-06** Limits — deps: P8-04 — agent: `impl` (2026-12-23 done. Reviewed. Findings (race in the logger, and others) fixed.)
  - Content:
    - Return 503 when limit_concurrency is exceeded (body "Service Unavailable", `connection: close`).
    - limit_max_requests and jitter.
    - limit_connection_max_age (`Connection: close` for HTTP/1.1, GOAWAY for HTTP/2).
  - DoD: Tests for each limit pass.
- [x] **P8-07** TLS and HTTP/2 — deps: P8-03 — agent: `impl` (2026-12-23 done. TLS, ALPN h2, h2c, 103, and trailers. HTTP2Requirer is D-063. Waiting for review. Review findings fixed.)
  - Content:
    - Map the ssl_* options to tls.Config (cert reqs, CA, ciphers, key password).
    - Negotiate h2 with ALPN.
    - Enable h2c with prior knowledge through `--http2` (`http.Protocols`).
    - Early hints (103) and trailers.
    - Enable HTTP/2 automatically when the app requires it (gRPC).
  - DoD: Integration tests of TLS and h2c pass.
- [x] **P8-08** Logging — deps: P8-01 — agent: `impl` (2026-12-23 done. Reviewed. Findings fixed. Golden of 36 cases from the real uvicorn.)
  - Content:
    - Reproduce uvicorn's format with a slog handler.
      - 9-character level prefix, colors, TRACE level
      - Logger names `uvicorn.error` and `uvicorn.access`
      - The access log goes to stdout, and everything else to stderr
    - Write the access log when the response starts.
    - `--log-config` (JSON), `--no-access-log`, and `--use-colors`.
    - At TRACE level, trace and output messages.
  - DoD: The output format golden matches.
- [x] **P8-09** Integration of proxy headers and root_path — deps: P7-06, P8-01 — agent: `impl` (2026-12-24 done. The server uses internal/proxyheaders. Waiting for review (supervisor).)
  - Content: Align `--proxy-headers`, `--forwarded-allow-ips`, and `--root-path` with the semantics of root_path on the app side.
  - DoD: The behind-a-proxy scenario passes.
- [x] **P8-10** Multi-process supervisor — deps: P8-04 — agent: `impl` (2026-12-24 done. Unix supervisor. Under review (R2).)
  - Content:
    - The parent process binds, and starts child processes by re-executing itself and passing file descriptors with ExtraFiles.
    - Send health pings through a pipe.
    - Restart dead children. If a child exits with code 3, stop the supervisor.
    - SIGHUP for a rolling restart, and TTIN / TTOU to increase or decrease the number of workers.
  - DoD: Process-level integration tests pass.
- [x] **P8-11** Reload (for development) — deps: P8-10 — agent: `impl` (2026-12-24 done. uvicorn reload (Reload, ReloadTarget, GoBuild). Reviewed (approved), minor fixed.)
  - Content:
    - File watching: stdlib polling, include and exclude globs, and delay.
    - When a change is detected, rebuild, and restart the child process while keeping the listener.
    - Used from `fastapi-go dev`.
  - DoD: Changing a file restarts the server, and connections are not refused during that time.
- [x] **P8-12** Server conformance and load tests — deps: P8-07 — agent: `test` (2026-12-24 done. h2spec h2c 141/146, TLS 142/146 (the failures come from net/http), slowloris, graceful shutdown under load. docs/conformance.md.)
  - Content: h2spec (optional), a check for slowloris, and graceful shutdown tests under load.
  - DoD: The results are recorded.
- [x] **P8-13** uvicorn compatibility documentation — deps: P8-11 — agent: `docs` (2026-12-24 done. uvicorn compatibility (the table of all CLI options, compat.md §4.26b) and 12 deployment pages (also covers P14-13).)
  - Content: Record the table of CLI options and the incompatibilities in compat.md (for example, `--loop`, `--http`, and `--interface` are not needed in Go).
  - DoD: The docs are published.
- [x] **P8-14** Production fixes for graceful shutdown (found by the experiment in P8-13) — deps: P8-13 — agent: `impl` (2026-12-24 done. Review R2. BackgroundTasks are canceled at the graceful timeout (cause: ErrGracefulTimeout / ErrForcedExit). The exit code of PID 1 is 0, to match uvicorn. The godoc of Main, --help, and examples/uvicorn-config. Under review. Production fixes for graceful shutdown, plus review findings fixed (the lifespan stop function is not bounded by the timeout; tasks are canceled even on forced termination; matching with errors.Is). D-107 and D-108.)
  - Content:
    - **BackgroundTasks and `--timeout-graceful-shutdown`**: Today BackgroundTasks are not bounded, so a 4-second task still finishes in 4 seconds even with `--timeout-graceful-shutdown 1` (a second SIGINT cancels the task's ctx). uvicorn cancels ASGI tasks on timeout. When the timeout is reached, Go also cancels the ctx of background tasks, and does not keep waiting for tasks that do not return after cancellation (consistent with k8s's `terminationGracePeriodSeconds`).
    - **Exit code of PID 1**: When running as PID 1 (a single process in a container), after graceful shutdown the re-sent SIGTERM does not end the process, and the exit code is 2. For PID 1, call `os.Exit` with 128 plus the signal number (143 for SIGTERM. For SIGINT, if we follow uvicorn instead of 130, the value is 0 or needs confirmation. Check uvicorn's behavior in `.ref/uvicorn` and match it). Consistent with `docker run --init`.
    - The godoc of `uvicorn.Main` is out of date (it says Main fails when Workers>1 and limits are not implemented). Fix it. `--help` shows uvicorn's text (`*.py`, watchfiles, and the OpenSSL defaults). Align it with the actual Go behavior.
    - Add an example of `uvicorn.Run` with `Config` (graceful timeout, lame duck, `ReadHeaderTimeout`) to `examples/` (a `//docs:start` region). `limits-and-timeouts.md`, `graceful-shutdown.md`, and `server-settings.md` include it (site/docs/en/deployment/. Pages cannot have hand-written Go code blocks, so they include the region).
  - DoD: Regression tests (process level: on timeout, the task's ctx is canceled; an exit code equivalent to PID 1 (through an injection point such as `FASTAPI_GO_TEST_PID1`, or a real container if docker is available)). docs/compat.md §4.43 is updated.
