# Limits and Timeouts

A server that faces the internet has to decide how long it waits for a slow client, how much it accepts, and when it says no. This page lists the limits and timeouts of the server, what each one protects, and where it differs from uvicorn.

## Slow clients { #slow-clients }

### Header timeout { #header-timeout }

A client that opens a connection and sends the request headers very slowly, one byte at a time, ties up the connection for as long as it likes. Many such clients can use up the connections of a server. The attack is called slowloris.

uvicorn has no timeout for reading the headers and waits for ever. FastAPI Go sets `ReadHeaderTimeout`: **10 seconds** by default. The clock starts when the server accepts a connection, or when the first byte of the next request arrives on a connection that is kept alive. A client that has not finished its headers by then is cut off. A negative value turns the timeout off.

There is no command-line flag for it. Set it in the configuration of a program that calls `uvicorn.Run`. The example sets `ReadHeaderTimeout` to 5 seconds, together with the shutdown times:

{* examples/uvicorn-config/main.go region[config] *}

This is an intentional difference from uvicorn. We tested it with real sockets: 300 connections that each sent a header byte every 50 ms were all closed at the timeout (400 ms in the test), while other clients kept getting answers, with no failures. 500 connections that sent nothing were all released at the timeout, and a TLS handshake that stalls is cut off by the same timeout.

The header timeout covers the headers. It does not cover a slow request **body**. A client that sends the body slowly keeps a goroutine busy for that request, but it does not block other requests: in our test, 100 connections that stopped in the middle of a body did not slow down the others. Bound a slow body in the handler, with a deadline on its context, or at your proxy.

### Keep-alive { #keep-alive }

`--timeout-keep-alive` (default 5 seconds) closes a connection that is idle after a response. The time counts from the end of the response. `--timeout-keep-alive 0` turns keep-alive off, and the server answers with `Connection: close`.

Behind a load balancer, set it **longer** than the balancer's idle timeout. Then the balancer is the one that closes an idle connection, and it never sends a request on a connection that the server is closing.

### Connection lifetime { #connection-lifetime }

`--limit-connection-max-age N` closes a connection after the response to the first request that arrives once the connection is N seconds old, minus a random 10%. Clients then reconnect, which helps a balancer spread the load. An idle connection is not closed because of its age. Over HTTP/1.1 that response has `Connection: close`. Over HTTP/2 it also has `Connection: close`, and the server sends a GOAWAY after the streams on the connection finish. uvicorn announces the GOAWAY before the response too, and the Go server cannot.

## Size limits { #size-limits }

- **Headers.** `--h11-max-incomplete-event-size` sets the most bytes of the request line and headers. The default is 1 MiB, and the standard library adds 4 KiB of slack. A request over the limit gets `431`, where uvicorn's h11 answers `400`.
- **Body.** There is no limit by default, as in FastAPI. Set a limit with the app (`fastapi.MaxBodySize`, or `fastapi.SafeLimits()` for a set of safe defaults), or let the proxy do it. See [Request Body Limits](../advanced/request-body-limits.md).
- **WebSocket messages.** `--ws-max-size` is 16 MiB by default. A larger message closes the connection with 1009.

## Rejecting work { #rejecting-work }

### Concurrency limit { #concurrency-limit }

`--limit-concurrency N` answers `503 Service Unavailable` to a request that arrives while N requests are in flight. The body is the text `Service Unavailable`, with `Connection: close` over HTTP/1.1, and the handler is not called. The server logs `Exceeded concurrency limit.` for each one. A request is counted from the start of its handler until the handler returns, and for HTTP/2 each stream counts as one. Idle connections and connections that have not sent the headers yet are not counted. We tested this with 200 idle connections and 100 half-sent requests held open: 8 requests were served at a limit of 8, and the next 20 got `503`.

Use it to protect the server and its dependencies from overload, and set the limit from a load test, not by guess. With `0`, or without the option, there is no limit.

/// note
A request that asks for a WebSocket upgrade is counted and can be refused with `503`, like any other request. uvicorn lets such a request through, but then any client can avoid the limit with two headers.
///

### Recycling the process { #recycling-the-process }

`--limit-max-requests N` makes the server shut down gracefully after N responses and exit with 0. Together with `--limit-max-requests-jitter J`, the limit is N plus a random number from 0 to J, chosen once per server, so that several workers do not restart at the same moment. A supervisor must start the process again: [Server Workers](server-workers.md) does it for a worker, and for a single process use `Restart=always` or the restart policy of your platform.

A request that is in flight when the limit is reached finishes before the server stops.

## Connections { #connections }

The server does not limit the number of connections. Each connection is a goroutine and a file descriptor, and holding 500 idle or slow connections did not slow down other requests in our tests. Larger numbers (tens of thousands) are bounded by the open-files limit of the process (`ulimit -n`) and by the header timeout above. If you need a cap, set it at the proxy or the balancer.

`--backlog` is the length of the queue of connections that the kernel has accepted and the server has not yet picked up. The default is 2048, and the kernel caps it at its own limit (`somaxconn`).

## Summary { #summary }

| Setting | Default | Protects against |
|---|---|---|
| `ReadHeaderTimeout` (no flag) | 10 s | Slow header senders and stalled TLS handshakes |
| `--timeout-keep-alive` | 5 s | Idle connections |
| `--h11-max-incomplete-event-size` | 1 MiB | Huge headers |
| `--limit-concurrency` | none | Overload |
| `--limit-connection-max-age` | none | Long-lived connections that pin a balancer |
| `--limit-max-requests` | none | Slow leaks in a process |
| `--timeout-graceful-shutdown` | wait for ever | A shutdown that never finishes. See [Graceful Shutdown](graceful-shutdown.md). |
| `--ws-max-size`, `--ws-ping-timeout` | 16 MiB, 20 s | Large messages, dead peers |

## Differences from FastAPI { #differences-from-fastapi }

* **A header timeout by default.** uvicorn has none. `ReadHeaderTimeout` is 10 seconds in FastAPI Go, and it is an intentional difference.
* **The concurrency limit counts requests.** uvicorn counts connections, idle ones included, and it counts the connection of the request itself, so a limit of N serves at most N-1. FastAPI Go counts requests in flight, and a limit of N serves N. In uvicorn `--limit-concurrency 0` would refuse everything, and here `0` is unlimited.
* **Header size errors are `431`.** uvicorn's h11 answers `400`.
* **A bad request gets the plain `net/http` answer.** A malformed request is answered `400 Bad Request` by the standard library, where uvicorn logs `Invalid HTTP request received.`.
* **The request count of `--limit-max-requests`.** The server counts a response when the handler returns while the client is still connected. uvicorn counts when the last body chunk is sent.

See also: [Compatibility differences](../compatibility/differences.md).
