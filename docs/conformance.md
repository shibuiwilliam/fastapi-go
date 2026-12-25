# Server conformance and load testing

Records the results of checking the server in `uvicorn/` (`uvicorn.Run`) for protocol conformance (h2spec), resistance to slow and high-volume connections (such as slowloris), and graceful shutdown under load. Benchmarks are in [`benchmarks.md`](benchmarks.md), and the differences in compatibility are in [`compat.md`](compat.md).

Related: P8-12 in PLAN (this document).

## 1. Execution environment

| Item | Value |
|---|---|
| Date run | 2026-12-24 |
| CPU / OS | Apple M5 Max (18 cores), macOS 27.2 (Darwin 27.2.0, arm64) |
| Go | go1.26.2 darwin/arm64 |
| Target | Working tree (up to P8-11. Includes changes not yet committed) |
| h2spec | `summerwind/h2spec:latest`, h2spec 2.6.0 (docker. The image is linux/amd64, so it runs under emulation on an arm64 host) |
| docker | Docker Desktop 29.9.3 |
| Sockets for load tests | The listener created by the test. Its backlog is limited by the kernel's `kern.ipc.somaxconn` = 128 |

The absolute values (such as response times) are from the development machine. What was checked here is properties such as "is cut off", "does not accept", and "completes". These are not performance claims.

## 2. How to reproduce

```sh
# Load, slowloris, and shutdown (no docker needed. About 15 seconds, about 30 seconds with -race)
go test -race -count=1 -run 'TestConformance' -v ./uvicorn/

# h2spec (requires docker. About 45 seconds)
./scripts/h2spec.sh        # = go test -tags conformance -run '^TestH2Spec$' ./uvicorn/
```

- `-short` makes `TestConformance*` skip (they open hundreds of sockets and take several seconds). h2spec is behind the build tag `conformance` and does not run with a plain `go test`. If docker is missing or not running, it skips.
- The raw output of h2spec is saved to `H2SPEC_OUT` (default `.harness/h2spec`) as `<name>.<mode>.txt`.
- Test locations: `uvicorn/conformance_test.go` (in-process), `uvicorn/conformance_process_unix_test.go` (sends a real SIGTERM to a process. Unix only), and `uvicorn/h2spec_conformance_test.go` (h2spec).

## 3. h2spec (HTTP/2 conformance)

`uvicorn.Run` was started with `Config{HTTP2: true}`, and h2spec was run from a container through `host.docker.internal`.

| Mode | Command (key points) | Result |
|---|---|---|
| h2c (prior knowledge, plaintext) | `docker run --rm summerwind/h2spec -h host.docker.internal -p <port> -o 5` | 141 of 146 cases passed, 5 failed |
| TLS (ALPN h2, self-signed CA) | Same as above with `-t -k` | 142 of 146 cases passed, 4 failed |

### Known failures and their causes

**All failures come from the standard library (the HTTP/2 implementation of `net/http`).** To confirm this, the same h2spec was run against a plain `http.Server` that does not go through `uvicorn/` (only `http.Protocols` enabled for h2c), and the same 5 cases (h2c) failed. No cause was found in the settings or code of `uvicorn/`.

| h2spec item | Mode | Actual behavior | Cause and handling |
|---|---|---|---|
| 3.5/2 Sends invalid connection preface | h2c only | Closes the connection without sending GOAWAY | In plaintext, a connection that does not start with the preface is read as HTTP/1. With TLS, the protocol is decided by ALPN, so it passes |
| 4.2/3 Sends a large size HEADERS frame that exceeds the SETTINGS_MAX_FRAME_SIZE | Both | Returns a response (does not return FRAME_SIZE_ERROR) | `http2MaxReadFrameSize` is set to `net/http`'s default of 1 MiB, and SETTINGS advertises 1 MiB. h2spec assumes 16 KiB. This is a design decision to allow large frames (`uvicorn/http2.go`), and it is not a protocol violation (it is within the advertised limit) |
| 6.5.3/1 Sends multiple values of SETTINGS_INITIAL_WINDOW_SIZE | Both | Closes the connection (does not return a SETTINGS ACK) | `net/http` behavior. Same with plain `net/http` |
| 8.1.2.2/1 …connection-specific header field | Both | Processes the request and returns 200 (does not return PROTOCOL_ERROR) | `net/http` behavior. Same with plain `net/http` |
| 8.1.2.2/2 …TE header field with any value other than "trailers" | TLS always, h2c varies between runs | Same as above | `net/http` behavior. Same with plain `net/http`. In h2c it succeeds on some runs, which appears to be timing-dependent |

The test (`TestH2Spec`) records the failures in this table and lets them pass, and it fails if there is even one failure that is not in the table. `h2specKnownFailures` matches the table. **When a Go release fixes the behavior, remove it from the table.** In this run, all other items (h2c 141 and TLS 142; HPACK, flow control, stream states, GOAWAY, PING, PRIORITY, and HTTP message exchange) passed.

## 4. slowloris and high-volume connections

All of these run in-process (`startRun`) with real sockets. Numbers are from one run (`go test`, no race). The allowed values are set well stricter than the thresholds.

| Test | Condition | Result |
|---|---|---|
| `TestConformanceSlowlorisFlood` | 300 connections each send one byte of headers every 50 ms (a speed that takes about 1 minute to finish). `ReadHeaderTimeout` 400 ms. At the same time, 4 other clients repeat GET on new connections | All 300 connections were disconnected at about 400 ms. 596 healthy requests, 0 failed, worst 1.7 ms |
| `TestConformanceHeldConnections` (idle) | 500 connections held without sending anything, `ReadHeaderTimeout` 500 ms | All 500 connections were released at about 500 ms. 761 healthy requests, worst 2 ms |
| `TestConformanceHeldConnections` (held) | 500 connections held, `ReadHeaderTimeout` disabled (-1). 8 clients repeat GET for 1 second | 2993 healthy requests, 0 failed, worst 4.3 ms. Held connections remain usable after 1 second (they are not cut off on their own) |
| `TestConformanceSlowBodyDoesNotBlockOthers` | 100 connections send part of the body and then stop (the test waits more than twice the 200 ms `ReadHeaderTimeout`) | After headers are complete, timeouts do not apply (a slow body is a separate issue). The other 20 requests all returned 200 |
| `TestConformanceLimitConcurrencyWithHeldConnections` | `LimitConcurrency` 8. With 200 idle connections and 100 partial-header connections held, 8 requests are kept inside the handler | Idle and partial-header connections do not use up the limit (all 8 enter the handler). The 20 requests from the 9th onward all got 503. When the handler finishes, the server returns to 200 |
| `TestConformanceTLSHandshakeStall` | 50 connections to the TLS port send no ClientHello, plus connections that stop partway through ClientHello. `ReadHeaderTimeout` 300 ms | All were disconnected at about 300 ms. HTTPS requests after that succeed |

- **There is no limit on the number of concurrent connections as such.** The only limit that works is `LimitConcurrency` (requests in progress; those beyond the limit get 503), which serves the same purpose as uvicorn's `--limit-concurrency` (the difference in how they are counted is in `compat.md`). uvicorn has no connection limit either, and this implementation does not add one. Holding 500 connections did not affect other requests. Larger scales (tens of thousands of connections) are determined by the file descriptor limit (`ulimit -n`) and `ReadHeaderTimeout`. If needed, limit connections with a proxy in front.
- The listener created by the test has its backlog capped at macOS `somaxconn` (128), so the test connections retry when the accept queue overflows. When `uvicorn.Run` creates its own listener, use `Config.Backlog` (default 2048). The actual value is limited by the OS maximum (not verified here).

## 5. Graceful shutdown (under load)

### In-process (sends SIGTERM through `Config.Signals`)

`TestConformanceGracefulShutdownUnderLoad`: While 64 clients keep sending requests that take 100 ms each (after 300 requests have reached the handler), SIGTERM is sent. This was checked in four modes: h1, h2c, TLS+h1, and TLS+h2.

Properties checked:
1. Every request that reached the handler gets a **complete 200 response** (0 cases of mid-stream disconnects, resets, or empty responses).
2. New connections made after shutdown starts are refused (connection error) or closed without a response. With TLS, the handshake does not complete.
3. `Run` returns nil and returns in about 140 ms (the remaining time of requests in progress). It does not wait for `TimeoutGracefulShutdown` (10 seconds) to expire. No `Cancel` appears in the log.
4. After it returns, the port refuses connections.

Result (all four modes): about 320 requests completed. The 64 clients (the number of client workers) ended with connection errors after their connections were closed. `Run` returned in 136 to 143 ms.

### Real process (runs the test binary as a program that calls `Main`, and sends a real SIGTERM)

- `TestConformanceProcessSIGTERMUnderLoad`: While 48 clients keep sending 300 ms requests, SIGTERM is sent. 288 requests completed, **0 responses were broken midway**, and the process exited in about 540 ms, killed by SIGTERM (as uvicorn does, it re-sends SIGTERM after shutdown). The log contains `Shutting down` and `Finished server process [`, and no `Cancel`. After exit, the port refuses connections.
- `TestConformanceProcessGracefulTimeoutUnderLoad`: 50 requests that never finish are held, and SIGTERM is sent with `--timeout-graceful-shutdown 1`. The process had not exited at 500 ms. It exited **1.004 seconds after SIGTERM**, and the log contains `ERROR:    Cancel 50 running task(s), timeout graceful shutdown exceeded`.

### Cutoff and lame duck

- `TestConformanceGracefulShutdownTimeoutUnderLoad`: 100 requests that never finish, `TimeoutGracefulShutdown` 500 ms. `Run` returned 501 ms after SIGTERM. The request contexts of all 100 requests were cancelled, and the log contains `Cancel 100 running task(s)…`.
- `TestConformanceLameDuckUnderLoad`: For `TimeoutLameDuck` 500 ms, 16 clients keep sending requests in sequence. All 466 requests that reached the handler got complete responses (processing continued while connections were re-established with `Connection: close`). After the period, 16 connections to the closed listener were refused.

## 6. Defects in the main code

No defects in `uvicorn/` were found in this scope. The TLS handshake stall case was given a dedicated test because of a concern that connections might remain indefinitely if `http.Server` honored only `ReadTimeout` and `WriteTimeout`. However, `ReadHeaderTimeout` alone disconnected them after about 300 ms (the current Go `net/http` behavior).

## 7. Not done and future work

- Autobahn (WebSocket) is outside the scope of this task (P9 series).
- Holding tens of thousands of connections, connections beyond `ulimit -n`, and load over IPv6 or UDS are not verified.
- The HTTP/2 items of h2spec should be re-run when the Go release is upgraded, and the table of known failures updated.
- The h2spec image is amd64 and the host is arm64, so it runs under emulation. No effect has been seen, but false failures from time-limited items are possible (none occurred this time).
