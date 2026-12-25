<!-- uvicorn implementation research notes
     Reference implementation: fastapi 0.168.4 @7cc661e (2026-12-22) / starlette @a82d635 (2026-12-19) / uvicorn @2a9369d (2026-12-19)
     Sources are under .ref/ (fetched with make ref). Created on 2026-12-23 by reading the source. Always recheck against the original source when implementing. -->

# uvicorn inventory for a Go server layer (source as of Dec 2026, HEAD 2a9369d, after 0.54.0)

I read all of `uvicorn/uvicorn/*.py` plus `docs/settings.md`, `server-behavior.md`, `concepts/http2.md` and `deployment/index.md`. I did not modify any files. Paths below are relative to `.ref/uvicorn/uvicorn/`.

## 0. Architecture
`main.run` builds a `Config`. Then one of three things happens:
- `Server.run()` runs a single process on asyncio.
- `ChangeReload(...).run()` runs the reloader.
- `Multiprocess(...).run()` runs workers.

`Server` calls `loop.create_server(factory)`. The factory creates `http_protocol_class(config, server_state, app_state)`. Every protocol object implements `connection_made / data_received / connection_lost / retire(within) / shutdown()`.

**Shared `ServerState`** (`server.py`) holds:
- `total_requests`
- `connections` (a set of protocol objects: HTTP + WS + sniffing)
- `tasks` (one ASGI task per HTTP request or WS session)
- `default_headers`
- `lame_duck`

**App wrapping order** (`config.py:Config.load`): app → `WSGIMiddleware` (only if `interface=wsgi`) → `MessageLoggerMiddleware` (only if the effective level is ≤ TRACE) → `ProxyHeadersMiddleware` (if `proxy_headers`; this is the outermost layer).

**Exit code `STARTUP_FAILURE = 3`** is used for: import failure, factory `TypeError`, bind error, lifespan startup failure, and "not started" in single-process mode.

## 1. Config and CLI surface (`config.py:Config.__init__`, `main.py:main`)

**Environment variables:**
- Click is configured with `auto_envvar_prefix="UVICORN"`. Every option is readable from `UVICORN_<PARAM_NAME>`. The name comes from the parameter, not the flag: `UVICORN_RELOAD_DIRS`, `UVICORN_RELOAD_INCLUDES`, `UVICORN_HEADERS`. Multi-value env vars are split on whitespace. The app comes from `UVICORN_APP`. CLI flags and kwargs take precedence over env.
- Extra fallbacks: `WEB_CONCURRENCY` (used for workers when unset) and `FORWARDED_ALLOW_IPS`.
- `--env-file` loads a dotenv file into `os.environ` after CLI parsing. It is meant for the app; it cannot set `UVICORN_*`.

**App loading**
| Option | CLI | Default | Notes |
|---|---|---|---|
| app | positional `APP` | – | `"module:attr.sub"` (`importer.py:import_from_string`). Three distinct errors: bad format, module not found, attribute missing. Each logs and exits 3. Programmatic use may pass an object, but reload/workers require an import string (otherwise exit 3). |
| factory | `--factory` | False | Calls attr with no arguments; a `TypeError` exits 3. |
| app_dir | `--app-dir` | `""` | `sys.path.insert(0, app_dir)` |
| interface | `--interface auto\|asgi3\|wsgi` | auto | auto always means asgi3 (no ASGI2 detection any more). wsgi wraps with `a2wsgi` if installed, else a deprecated built-in shim, and disables WS. |
| reset_contextvars | `--reset-contextvars` | False | Each request task runs in a fresh `contextvars.Context`. |
| env_file | `--env-file` | None | python-dotenv |

**Socket binding**
| Option | CLI | Default | Notes |
|---|---|---|---|
| host | `--host` | 127.0.0.1 | A `:` in the host means AF_INET6. Logged as `http://[::]:port`. |
| port | `--port` | 8000 | 0 means ephemeral; the real port is logged. |
| uds | `--uds` | None | Socket file is chmod 0666. In single-process mode an existing file's mode is preserved. The file is removed on exit. |
| fd | `--fd` | None | `socket.fromfd`. Used with supervisord (`--fd 0`). |
| backlog | `--backlog` | 2048 | Passed to `listen()`. |

**Implementations**
| Option | CLI | Default | Notes |
|---|---|---|---|
| loop | `--loop` | auto | `none\|auto\|asyncio\|uvloop\|zuvloop\|<module:fn>`. Auto order: zuvloop > uvloop > asyncio. |
| http | `--http` | auto | `h11\|httptools\|zttp\|<import>`. **Auto order: zttp > httptools > h11** (`protocols/http/auto.py`). |
| http2 | `--http2` | False | Requires `http="zttp"`, otherwise `ValueError`. Selects `AutoZttpProtocol`. |
| ws | `--ws` | auto | `none\|websockets\|websockets-sansio\|wsproto`. Auto: sansio if `websockets` is importable, else wsproto, else None. `websockets` is the legacy implementation and emits a deprecation warning. |
| lifespan | `--lifespan auto\|on\|off` | auto | |

**Protocol limits**
| Option | CLI | Default | Notes |
|---|---|---|---|
| ws_max_size | `--ws-max-size` | 16 MiB | |
| ws_max_queue | `--ws-max-queue` | 32 | Only the legacy `websockets` implementation uses it. |
| ws_ping_interval / ws_ping_timeout | `--ws-ping-interval/--ws-ping-timeout` | 20.0 / 20.0 | None disables (programmatic only). |
| ws_per_message_deflate | `--ws-per-message-deflate BOOL` | True | |
| h11_max_incomplete_event_size | same flag | None (h11's 16 KiB) | h11 only; buffers incomplete events such as headers. |
| limit_concurrency | `--limit-concurrency` | None | 503 gate, see §3. |
| limit_max_requests | `--limit-max-requests` | None | Process exits gracefully after N requests. |
| limit_max_requests_jitter | `--limit-max-requests-jitter` | 0 | `randint(0, jitter)` added once per `Server` instance (`Server.limit_max_requests`, a cached_property). |
| limit_connection_max_age | `--limit-connection-max-age` | None | Per-connection deadline = `now + age*uniform(0.9,1)`. Once it passes, the next response closes the connection (HTTP/1.1) or sends GOAWAY (HTTP/2). Idle connections are not closed for age. |

**Timeouts**
| Option | CLI | Default | Notes |
|---|---|---|---|
| timeout_keep_alive | `--timeout-keep-alive` | 5 | Idle time between requests. |
| timeout_graceful_shutdown | `--timeout-graceful-shutdown` | None | None means wait forever. |
| timeout_lame_duck | `--timeout-lame-duck` | 0 | New; see §2. |
| timeout_worker_healthcheck | `--timeout-worker-healthcheck` | 5 | Pipe ping timeout and readiness wait on SIGHUP. |
| timeout_notify + callback_notify | programmatic only | 30 / None | Heartbeat for gunicorn. |

**Logging**
| Option | CLI | Default | Notes |
|---|---|---|---|
| log_config | `--log-config` | `LOGGING_CONFIG` dict | `.json`, `.yaml`/`.yml` go to dictConfig; anything else goes to `fileConfig`. None means "don't configure". |
| log_level | `--log-level` | None (effectively info) | `critical\|error\|warning\|info\|debug\|trace`. Sets `uvicorn.error`, `uvicorn.access`, `uvicorn.asgi`. |
| access_log | `--access-log/--no-access-log` | True | False strips the handlers from `uvicorn.access`. |
| use_colors | `--use-colors/--no-use-colors` | None (isatty) | Only applied when `log_config` is a dict. |

**Proxy and headers**
| Option | CLI | Default | Notes |
|---|---|---|---|
| proxy_headers | `--proxy-headers/--no-...` | True | |
| forwarded_allow_ips | `--forwarded-allow-ips` | `$FORWARDED_ALLOW_IPS` or `"127.0.0.1,::1"` | `*` means trust all. |
| root_path | `--root-path` | "" | |
| server_header | `--server-header/--no-...` | True | Adds `server: uvicorn` unless a custom `server` header is given. |
| date_header | `--date-header/--no-...` | True | |
| headers | `--header Name:Value` (repeatable) | [] | Split at the first `:`. **The value is not stripped.** Names are lowercased and latin-1 encoded. |

**TLS:** `--ssl-keyfile`, `--ssl-certfile`, `--ssl-keyfile-password`, `--ssl-version` (int, default `PROTOCOL_TLS_SERVER`), `--ssl-cert-reqs` (int, 0=none, 1=optional, 2=required), `--ssl-ca-certs`, `--ssl-ciphers`.
- Programmatic `ssl_context_factory(config, default_factory) -> SSLContext` is called inside each worker and must be picklable.
- ALPN is set from the protocol class's `alpn_protocols`. Only `AutoZttpProtocol` defines it: `["h2","http/1.1"]`.

**Reload and workers**
- `--reload`, `--reload-dir` (repeatable, must exist), `--reload-include`, `--reload-exclude`, `--reload-delay` (0.25).
- Reload only works if the app is a string. Include/exclude patterns that name directories are added to the watched or excluded directories. Nested directories are deduplicated. If nothing is left, cwd is watched (`config.py:resolve_reload_patterns`).
- `--workers`: None → `WEB_CONCURRENCY` → 1. Ignored with `--reload` (a warning is logged).
- `--version` prints `Running uvicorn X with CPython Y on Z`.

**Go mapping:** use flag/cobra with a `UVICORN_`-style env prefix. The `module:attr`, factory, loop and interface options mostly disappear. Keep: socket options, limits, timeouts, proxy, headers, TLS (build a `tls.Config`; expose a `func(*Config, func() *tls.Config) *tls.Config` hook), and exit code 3.

## 2. Server lifecycle (`server.py`)

**Startup** (`Server.serve` → `capture_signals` → `_serve`):
1. `config.load()`, which sets up protocol classes, SSL, headers, lifespan, app and middleware.
2. Log `Started server process [pid]`.
3. **`lifespan.startup()` runs before the listener is created** (in single-process mode). If it fails: exit 3.
4. Create the listener. Four cases:
   - Sockets were passed in (workers, reload, gunicorn): `create_server(sock=)`.
   - `fd`: `socket.fromfd`.
   - `uds`: `create_unix_server` + chmod.
   - host:port: `create_server(..., backlog)`. On `OSError`: log, `lifespan.shutdown()`, exit 3.
5. Log `Uvicorn running on http://h:p (Press CTRL+C to quit)` and set `started=True`.

**Main loop** (`main_loop` / `on_tick`):
- Ticks every 0.1 s.
- Every 10th tick (1 s) it rebuilds `default_headers = [("date", formatdate GMT)] + encoded_headers`, where `encoded_headers` is `server` + custom headers. It also calls `callback_notify` every `timeout_notify` seconds.
- It exits when `should_exit` is set or `total_requests >= limit_max_requests(+jitter)`, logging `Maximum request limit of %d exceeded. Terminating process.`

**Signals** (`capture_signals` / `handle_exit`):
- Handles SIGINT and SIGTERM (plus SIGBREAK on Windows), via `signal.signal`, main thread only.
- The first signal sets `should_exit`. A **second SIGINT** (only SIGINT, not SIGTERM) sets `force_exit`.
- After `serve` returns, the original handlers are restored and the captured signals are **re-raised LIFO**. So SIGTERM ends the process with the default action (status 143). SIGINT becomes `KeyboardInterrupt`, which `run()` swallows, giving exit 0.

**Shutdown order** (`Server.shutdown`):
1. Log `Shutting down`.
2. **Lame duck** (if `timeout_lame_duck > 0`):
   - Set `server_state.lame_duck=True`. New connections get `deadline=now`, so each serves one request and then closes.
   - Call `retire(within=lame/2)` on every connection.
   - Keep accepting and keep ticking the Date header for the full period, or until `force_exit`.
3. `server.close()` on all listeners; close the passed sockets.
4. Call `connection.shutdown()` on every connection:
   - HTTP/1.1 idle: close now.
   - HTTP/1.1 in flight: `keep_alive=False`, so the connection closes after the response.
   - HTTP/2: refuse new streams with 503; send GOAWAY and close once drained.
   - WebSocket: send close frame 1012 (or HTTP 500 if the handshake isn't done) and close immediately.
5. Sleep 0.1 s.
6. Under `asyncio.timeout(timeout_graceful_shutdown)`:
   - Wait until `connections` is empty (`Waiting for connections to close. (CTRL+C to force quit)`).
   - Then wait until `tasks` is empty (`Waiting for background tasks to complete.`).
   - Then `wait_closed()`.
   - All waits poll every 0.1 s and are aborted by `force_exit`.
7. On timeout: log `Cancel N running task(s), timeout graceful shutdown exceeded` and cancel the tasks.
8. If not `force_exit`: `lifespan.shutdown()`.
9. Log `Finished server process`.

**`main.run` epilogue:** remove the UDS file. If the server never started (single process), `sys.exit(3)`.

**Go mapping:**
- `signal.Notify(SIGINT, SIGTERM)`. A second SIGINT calls `srv.Close()` and cancels the base context.
- `http.Server.Shutdown(ctx)` with `context.WithTimeout(graceful)` covers stop-listening + close idle + wait for active.
- On timeout, call `Close()` and cancel the per-request contexts set via `BaseContext`. That is the equivalent of task cancellation.
- `Shutdown` **does not track hijacked (WebSocket) connections or goroutines that outlive the handler**. You need your own registry/WaitGroup for "connections" and "tasks", plus `RegisterOnShutdown` to send 1012 to WebSockets.
- Lame duck:
  - HTTP/1.1: set `Connection: close` on responses (or `SetKeepAlivesEnabled(false)`) while still accepting.
  - HTTP/2: x/net/http2 treats a handler-set `Connection: close` as "send GOAWAY and close when idle" (verify on your Go version). The random GOAWAY within lame/2 for idle HTTP/2 connections has no public API; it needs custom work or just `Shutdown`.
- Date header: net/http adds `Date` itself; suppress with `w.Header()["Date"]=nil`.
- To re-raise the signal after shutdown: `signal.Reset` then `syscall.Kill(os.Getpid(), sig)`.
- `limit_max_requests`: an atomic counter plus a ticker that triggers shutdown.
- Lifespan-before-bind ordering is trivial to reproduce.

## 3. HTTP/1.1 semantics (h11_impl, httptools_impl, zttp_impl)

**Connection handling**
- `connection_made` adds the protocol to `connections`. If in lame duck, it sets `deadline=now`.
- **The keep-alive timer is armed only after a response completes** (`on_response_complete` → `call_later(timeout_keep_alive, close)`). It is cancelled on any `data_received` and on each new Request event.
- **There is no timeout before the first request and no header-read timeout.** The only exception is AutoZttp's sniff timer.

**Scope** (built by every implementation):
- `type="http"`, `asgi={"version":"3.0","spec_version":"2.3"}`
- `http_version` "1.0"/"1.1"
- `server`: local `(host,port)` or `(path, None)` for UDS
- `client`: peer `(host,port)` or None for UDS
- `scheme` http/https
- `method`, `root_path`
- `path = root_path + unquote(path)`
- `raw_path = root_path_bytes + raw path`, without the query
- `query_string` as raw bytes
- `headers`: list of (lowercased name, raw value). httptools also rstrips trailing whitespace from values.
- `state = lifespan_state.copy()` (shallow)
- No `extensions` key on HTTP/1.1.

**Upgrade (checked before the concurrency limit)**
- Condition: `Connection` tokens include `upgrade`, `Upgrade` is `websocket`, and a WS implementation is available.
- Handoff: remove the connection from `connections`, re-serialize the request line and headers to bytes, `transport.set_protocol(ws)`, `ws.data_received(bytes)`.
- Any other Upgrade value (including `h2c`), or no WS library: warning `Unsupported upgrade request.` and the request is served as plain HTTP.
- **`limit_concurrency` is not applied to WebSockets.**

**limit_concurrency**
- Triggers when `len(connections) >= N or len(tasks) >= N`. Both counts include idle keep-alive and WS connections.
- The app is replaced by `flow_control.py:service_unavailable`: 503, `content-type: text/plain; charset=utf-8`, `content-length: 19`, `connection: close`, body `Service Unavailable`. Warning logged: `Exceeded concurrency limit.`
- The request is not queued.

**Request body and flow control** (`flow_control.py`)
- Body chunks are appended to `cycle.body`. Above `HIGH_WATER_LIMIT` = 64 KiB, `pause_reading()`.
- `receive()` resumes reading, waits for the event, and returns `{"type":"http.request","body":<all buffered>,"more_body":bool}`.
- Once the response is complete or the client disconnects, `receive()` returns `http.disconnect` immediately.
- Unread body after the response is discarded. zttp waits for end-of-body before resetting its parser.
- Write side: transport `pause_writing`/`resume_writing` makes `send()` await `drain()`.

**Expect: 100-continue:** `100 Continue` is written lazily on the first `receive()`, and only if the response hasn't started.

**send()**
- The first message must be `http.response.start`, else `RuntimeError`.
- `headers = default_headers + app headers` with **no dedupe**: an app-supplied `server` or `date` header is duplicated.
- `connection: close` is appended when keep_alive is False (client close, HTTP/1.0, lame duck, max-age, shutdown) and isn't already present.
- **The access log line is written at response start.**
- Framing:
  - Content-Length is strictly enforced: `Response content longer/shorter than Content-Length` raises `RuntimeError`.
  - If there is neither CL nor TE and the response isn't HEAD/204/304 (zttp also excludes <200), uvicorn adds `transfer-encoding: chunked`.
  - TE wins over CL. zttp drops the CL header; httptools passes both through. zttp strips TE on 1xx/204.
  - HEAD: body bytes are dropped; headers, including CL, pass through.
  - Reason phrases come from `HTTPStatus`; unknown codes get an empty phrase.
  - Header names are emitted lowercase. httptools validates header name and value characters (`HEADER_RE`/`HEADER_VALUE_RE`).
  - HTTP/1.1 does not support trailers, early hints or pathsend. Unknown message types raise `RuntimeError`.
- After the final body message: close if `!keep_alive` (or h11 `MUST_CLOSE` / zttp `should_close()`). Then `on_response_complete`: `total_requests++`, arm keep-alive, resume reading, run the next pipelined request.
- `send()` after a disconnect is a **silent no-op** for HTTP.

**App outcome** (`RequestResponseCycle.run_asgi`):
- Exception before start: logs `Exception in ASGI application` and sends 500 (`text/plain`, `Internal Server Error`, `connection: close`).
- Exception after start: closes the transport.
- Non-None return: error log + close.
- Returned without starting: 500.
- Returned without completing: close.

**Invalid request:** warning `Invalid HTTP request received.`, then 400 `text/plain` with `connection: close` and the same text as body, then close. httptools adds default headers; h11 and zttp don't. zttp also returns 400 for a non-ASCII target.

**Pipelining:** strictly serial.
- h11: the `PAUSED` event pauses reading.
- httptools: a deque of pending cycles plus `pause_reading`.
- zttp: `start_next_cycle` after the response is done and the body is fully read.

**Keep-alive decision**
- h11: decided by the library, plus an exact match on `(connection, close)`.
- httptools: `http_version != "1.0" and should_keep_alive()`. HTTP/1.0 is never kept alive.
- zttp: `should_close()`.

**HTTP/2: `auto_zttp_impl.py:AutoZttpProtocol` + `zttp_h2_impl.py:ZttpH2Protocol`** (experimental, `--http zttp --http2`)

*Negotiation:*
- TLS: chosen from the ALPN result (`h2` → H2, else H1).
- Cleartext: bytes are buffered until they either diverge from the 24-byte preface `PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n` or match it (prior-knowledge h2c). While sniffing, the connection counts in `connections` and has a keep-alive-length close timer.
- **`Upgrade: h2c` is not supported** (served as HTTP/1.1).
- **WebSockets over HTTP/2 (RFC 8441) are not supported.**
- SETTINGS are zttp defaults, not configurable. `initiate_connection()` sends the server preface.

*Streams:*
- Each stream gets its own cycle and task, stored in `cycles[stream_id]`.
- Scope has `http_version="2"` and `extensions={"http.response.early_hint":{}, "http.response.trailers":{}}`.
- A non-ASCII `:path` gets `RST_STREAM(PROTOCOL_ERROR)`.

*Responses:*
- Strips `connection, keep-alive, proxy-connection, transfer-encoding, upgrade`. Keeps `te` only if its value is `trailers`. Content-Length is enforced.
- Early hints: `http.response.early_hint {"links":[...]}` becomes a 103 with one `link` header per entry.
- Trailers: `start{"trailers":True}`, then `http.response.trailers{headers, more_trailers}`. Trailers are only emitted if the request had `TE: trailers`. Pseudo-headers in trailers raise an error.
- No 100-continue and no server push.

*Errors and stream lifecycle:*
- App error after start: `abort_stream()` sends RST_STREAM on that stream only. Before start: 500 (no `connection: close`).
- Client RST_STREAM: the cycle is marked disconnected.
- Client GOAWAY: `shutdown_requested`, so new streams get 503 and the connection closes once drained.
- `total_requests` is incremented when the app task finishes.

*Keep-alive, max-age, lame duck:*
- Keep-alive is armed when no streams are active (even while bytes still wait for flow-control credit). On expiry: GOAWAY + close.
- Max-age or lame duck: GOAWAY(last_stream_id=2^31-1, NO_ERROR) on the next request. `retire()` also schedules a GOAWAY at a random time within `within`.
- An invalid frame logs `Invalid HTTP/2 frame received: %s`, flushes, and closes.

**Go mapping:**
- Free in net/http: pipelining (serial), 100-continue (sent on first `Body.Read`, same lazy semantics), HEAD body suppression, automatic chunked encoding, `ErrContentLength` on overrun, 400 on malformed requests (different body text and no log hook), header limits via `MaxHeaderBytes` (the analogue of `h11_max_incomplete_event_size`).
- Map `timeout_keep_alive` to `IdleTimeout`. Also set `ReadHeaderTimeout`; it is stricter than uvicorn, which has none.
- Build manually:
  - the 503 gate: count connections via a `ConnState` hook (New/Hijacked/Closed) plus an atomic in-flight counter in a wrapper handler;
  - default `server` and custom headers;
  - the "shorter than Content-Length" error surfaced to the handler;
  - the 500-on-panic/no-response behaviour (wrap with `recover`);
  - max-age (stash the connection's birth time via `ConnContext` and set `Connection: close` when it is past the deadline);
  - the access log at header-write time (wrap `ResponseWriter.WriteHeader`).
- HTTP/2:
  - TLS h2 via ALPN is automatic with `ServeTLS` (`NextProtos` h2, http/1.1).
  - Prior-knowledge-only h2c: Go 1.24+ `Server.Protocols.SetUnencryptedHTTP2(true)`. This matches uvicorn exactly. `x/net/http2/h2c` additionally accepts `Upgrade`.
  - Early hints: `WriteHeader(103)` (Go ≥1.19).
  - Trailers: `Trailer` / `http.TrailerPrefix`. Go also does these on HTTP/1.1, where uvicorn doesn't.
  - Stream concurrency and settings: `http2.Server{MaxConcurrentStreams,...}`. HTTP/2 GOAWAY on `Shutdown` comes for free.
- `server.client` for UDS: `RemoteAddr` is `"@"` or empty, so map it to nil.

## 4. WebSockets

**Common behaviour** (sansio = default `websockets_sansio_impl.py`, `wsproto_impl.py`, legacy `websockets_impl.py`)

*Scope:* `type="websocket"`, `spec_version "2.4"`, `http_version "1.1"`, `scheme` ws/wss, plus server, client, root_path, path, raw_path, query_string and headers. `subprotocols` is split from `Sec-WebSocket-Protocol` on commas. Also `state` (copy) and `extensions={"websocket.http.response":{}}`.

*Handshake:*
- The app receives `websocket.connect`. The 101 response is deferred until the app sends `websocket.accept{subprotocol, headers}`.
- The 101 includes default headers (date, server, custom) plus the accept headers plus `Sec-WebSocket-Protocol`. Sansio deletes the library's own Date header to avoid a duplicate.
- Logged on `uvicorn.error`: `'%s - "WebSocket %s" [accepted]'` (or `403` / `<status>`).

*Rejection:*
- `websocket.close` before accept: HTTP 403, and the app gets disconnect 1006.
- Denial-response extension: `websocket.http.response.start` (status must be 100–599) then `...body` chunks.
  - Sansio buffers the whole body and defaults `Date`, `Connection: close`, `Content-Length`, `Content-Type: text/plain; charset=utf-8`.
  - wsproto streams it via RejectConnection/RejectData.
  - The app gets disconnect 1006.
- App raises or returns before accept: HTTP 500 (`ASGI callable returned without completing handshake.`).
- Unparseable handshake (sansio): 400 `Failed to open a WebSocket connection: invalid request.` (or 414/431 from websockets ≥17).

*Messages:*
- A text or binary frame becomes `websocket.receive{text|bytes}` once the message is complete.
- **Read backpressure:** after each complete message, reading is paused until the app's `receive()` drains the queue. In practice the queue depth is about 1; `ws_max_queue` is unused except by the legacy implementation.
- Write backpressure: a `writable` event driven by `pause_writing`/`resume_writing`.
- `send()` after a disconnect raises `ClientDisconnected` (an `OSError` subclass). This differs from HTTP, where it is silent.

*Ping/pong:*
- After accept, the server pings every `ws_ping_interval − last_RTT` with a random 4-byte payload.
- No matching pong within `ws_ping_timeout`: close 1011 `keepalive ping timeout`.
- Client pings are answered automatically. Stale or unsolicited pongs are ignored.

*Close codes:*
- App `websocket.close{code=1000, reason}`: sends a close frame and enqueues a disconnect with the same code, resumes reading, then waits up to `close_timeout=10s` for the peer's echo before closing the transport. Messages arriving after that are discarded.
- Client close: disconnect with the client's code and reason, echo the close, close the transport.
- Connection lost: 1005 if the handshake completed (and it wasn't a denial), else 1006.
- Server shutdown: close frame 1012 to the client and disconnect 1012 to the app.
- Too big (`ws_max_size`): 1009. Sansio checks per frame/message via `ServerProtocol(max_size)`. wsproto counts accumulated UTF-8 bytes (`WebsocketBuffer`) and uses the reason `Message exceeds the maximum size (N bytes)`.
- Invalid UTF-8 (sansio): 1007.

*permessage-deflate (when enabled):*
- Sansio: `ServerPerMessageDeflateFactory(server_max_window_bits=12, client_max_window_bits=12, compress_settings={"memLevel":5})`.
- wsproto: `PerMessageDeflate()` with defaults.
- Legacy: library defaults.

*Differences between the implementations:*
- Legacy: uses the deprecated `websockets.legacy` server via a `process_request` hook; honours `ws_max_queue`; `--no-date-header` has no effect.
- Sansio: the default; explicit timers.
- wsproto: streams denial bodies.
- `retire()` is a no-op for all three, so a WebSocket stays open through lame duck.

**Go mapping:**
- The handshake happens after the handler decides, so "denial response" simply means writing a normal HTTP response instead of upgrading.
- Use `github.com/coder/websocket` (compression, `SetReadLimit`, ping, close codes) or `gorilla/websocket` (`EnableCompression`, `SetReadLimit`, ping/pong handlers).
- Implement manually:
  - the ping/RTT/1011 keepalive loop (or use the library's);
  - the 10 s close-echo wait;
  - 1012 on shutdown, via a registry of hijacked connections plus `RegisterOnShutdown`;
  - adding default headers to the 101 response (pass `responseHeader`).
- WebSockets are not counted by `Shutdown`. Track them via `ConnState(StateHijacked)` or your own set.

## 5. Lifespan (`lifespan/on.py`, `off.py`)

**`LifespanOn.startup`:**
- Spawns `main()`, which calls `app({"type":"lifespan","asgi":{"version":"3.0","spec_version":"2.0"},"state":self.state}, receive, send)`.
- Enqueues `lifespan.startup` and waits for `startup_event`.
- `startup.complete` → `Application startup complete.`
- `startup.failed{message}` → logs the message, `Application startup failed. Exiting.`, exit 3.
- If the app *returns* without sending anything, the `finally` block sets the events and startup counts as a success.

**Exceptions in the lifespan app:**
- `auto`: logged at INFO as `ASGI 'lifespan' protocol appears unsupported.` and the server keeps serving. Shutdown is then skipped (`error_occurred`).
- `on`: error with traceback; startup fails (exit 3).

**Shutdown:** `lifespan.shutdown` → wait → `shutdown.complete` / `shutdown.failed` (error log). State transitions are asserted.

**`off`:** no-op, `state={}`.

**State:** a single dict shared with the app at startup. Every request and WS scope gets `state.copy()` (shallow), so mutating a value object is shared, while rebinding a key is per-request. With multiple workers, each process has its own lifespan and state.

**Go mapping:** run startup hooks before `Listen`/`Serve`; run shutdown hooks after `Shutdown` returns (and skip them on force exit). Pass a shared state map into each request context, shallow-copied per request if you want to match.

## 6. Middleware

**`proxy_headers.py:ProxyHeadersMiddleware`** (http and websocket scopes):
- Trust check on `scope.client[0]`:
  - `*` trusts everything.
  - Otherwise entries are parsed as IPs (compared as `ipaddress` objects), networks (entries containing `/`) or literals (anything unparsable, e.g. `unix:`).
  - Lookups are LRU-cached (4096 entries; hosts longer than 253 chars are not cached).
  - **A UDS client is None, so it is never trusted unless `*`.** Literals matter mainly while walking the XFF chain, e.g. nginx's `unix:` entries.
- `X-Forwarded-Proto`:
  - The last header occurrence wins; the value is stripped.
  - It is applied only if it is exactly one of `http|https|ws|wss` (a comma list is ignored).
  - For websocket scopes, http/https map to ws/wss.
- `X-Forwarded-For`:
  - All occurrences are joined in order and split on commas.
  - With `*`: the first entry is used.
  - Otherwise the list is walked right to left and the first untrusted entry is used. If every entry is trusted, the first one is used.
  - Entry parsing: `[v6]:port`, `v4:port` (exactly one colon), or bare (port 0). `scope.client=(host,port)` is set only if the host is non-empty.
- Not handled: `Forwarded`, `X-Forwarded-Host`, `X-Forwarded-Port`, `X-Forwarded-Prefix`. `server` is never touched.

**`message_logger.py`:** logger `uvicorn.asgi` at TRACE.
- Logs `"<host:port> - ASGI [n] Started scope=..."`, then `Receive {...}` and `Send {...}`, then `Completed` or `Raised exception`.
- body/bytes/text/headers are replaced with `<N bytes>`, `<N chars>` or `<...>`.

**`wsgi.py`:** deprecated. Prefers `a2wsgi`. The fallback runs a 10-thread pool, buffers the full body and builds the environ. Irrelevant for Go.

**Go mapping:** a ~100-line `net/netip` middleware that rewrites `r.RemoteAddr` and the scheme in the context. A TRACE request/response tracer can be done as a ResponseWriter wrapper.

## 7. Supervisors

**Reload** (`supervisors/basereload.py`, `statreload.py`, `watchfilesreload.py`; `ChangeReload` = WatchFiles if importable, else StatReload):
- The parent `config.bind_socket()`s once (SO_REUSEADDR, `set_inheritable`).
- It handles SIGINT/SIGTERM by setting `should_exit`.
- It spawns a child through `multiprocessing` "spawn" (`_subprocess.py:get_subprocess`). The socket is pickled via `allow_connection_pickling` (fd duplication). The child reopens stdin, re-runs `configure_logging()` and calls `Server.run(sockets)`.
- Loop: `pause(reload_delay)` → `should_restart()`. On changes it logs `WatchFiles detected changes in 'a.py'. Reloading...`, sends `terminate()` (SIGTERM; CTRL_C on Windows), `join()`s and respawns.
- Exit: terminate, join, close the sockets, log `Stopping reloader process`.
- StatReload: polls the mtime of `*.py` under `reload_dirs` (rglob) on every iteration. It ignores include/exclude, and new files are only recorded (no restart).
- WatchFiles: `watch(*dirs, stop_event, yield_on_timeout, ignore_permission_denied)` plus `FileFilter`:
  - includes = `["*.py"]` minus excludes, plus `reload_includes`;
  - excludes = `[".*", ".py[cod]", ".sw.*", "~*"]` minus includes, plus `reload_excludes`; directories among the excludes become `exclude_dirs`;
  - matching uses `Path.match` semantics.

**Multiprocess** (`supervisors/multiprocess.py`):
- The parent binds the socket and spawns N `Process` objects. Each child has a `Pipe` and a daemon thread `always_pong` that answers each `b"ping"` with `server.started`.
- All workers `accept()` on **the same inherited listening socket**; SO_REUSEPORT is not used.
- Every 0.5 s the parent handles queued signals and runs `keep_subprocess_alive`. If a child is not alive, or doesn't pong within `timeout_worker_healthcheck`, it is SIGKILLed and joined:
  - exit code 3 → log `failed to start` and stop the parent;
  - otherwise log `Child process [pid] died` and respawn.
  - This also implements the restart after `limit_max_requests`, since the worker exits 0 and is respawned.
- Signals:
  - INT, TERM, BREAK: exit.
  - **HUP**: `restart_all`, a rolling restart. For each worker in turn: start a replacement and `wait_until_ready(timeout_worker_healthcheck)`, polling `is_ready` (the pong value `started==True`). When ready, SIGTERM and join the old worker. If the replacement isn't ready, kill it and abort the restart, keeping the old worker.
  - **TTIN**: one more worker. **TTOU**: one fewer (minimum 1; the last worker is terminated).
  - QUIT, USR1, USR2, WINCH are captured and ignored (debug log).
- Shutdown: SIGTERM to every worker, then an unbounded join. Each worker does its own graceful shutdown.

**Go mapping:** Go uses all cores in one process, so workers are optional. For parity:
- Bind in the parent and pass the fd via `exec.Cmd.ExtraFiles`; the child uses `net.FileListener(os.NewFile(3, ""))`. Alternatively use SO_REUSEPORT via `ListenConfig.Control`.
- Health ping over a pipe or socketpair.
- SIGHUP rolling restart, TTIN/TTOU, and "exit 3 stops the supervisor" all have to be built.
- Reload: use fsnotify (with polling as fallback) and the same include/exclude glob filter. For a compiled Go app, "reload" means rebuild + re-exec (like air), keeping the listener fd in the parent.
- `--fd` / systemd socket activation: `net.FileListener`.

## 8. Logging (`logging.py`, `config.py:LOGGING_CONFIG`)

**Loggers and handlers:**
- `uvicorn`: handler `default` → **stderr**, INFO, propagate=False.
- `uvicorn.error`: INFO, propagates to `uvicorn`. Despite the name, it carries all server messages.
- `uvicorn.access`: handler `access` → **stdout**, INFO, propagate=False.
- `uvicorn.asgi`: the message tracer.
- TRACE = level 5, named "TRACE".

**Formats:**
- Default: `"%(levelprefix)s %(message)s"`, where `levelprefix` is `LEVEL:` padded to 9 characters (`INFO:     `).
- Access: `'%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s'`, which renders as `INFO:     127.0.0.1:5000 - "GET /p?q=1 HTTP/1.1" 200 OK`.
  - The path is `raw_path` (including root_path) + `?query`, with `"` escaped as `%22`.
  - The status is printed with its reason phrase.

**Colors** (`use_colors` None → `sys.stdout.isatty()`):
- Levels: TRACE blue, DEBUG cyan, INFO green, WARNING yellow, ERROR red, CRITICAL bright_red.
- Status: 1xx bright_white, 2xx green, 3xx yellow, 4xx red, 5xx bright_red. The request line is bold.
- An `extra={"color_message":...}` alternative is used when colors are on (bold address, cyan PIDs).

**Other behaviour:**
- Protocols log access only if `access_logger.hasHandlers()`.
- Per-connection TRACE messages: `HTTP connection made/lost`, `Upgrading to WebSocket`, `WebSocket connection made/lost`, `WebSocket keepalive ping timeout`.

**Go mapping:** `slog` with a custom handler reproducing the 9-character level prefix, the two streams, `isatty` (`golang.org/x/term`), a TRACE level (slog level −8), and JSON/YAML log config if desired.

## 9. `workers.py` (gunicorn worker)

Deprecated in favour of the `uvicorn-worker` package.
- `UvicornWorker` builds a `Config` from gunicorn's config: keepalive → `timeout_keep_alive`, timeout → `timeout_notify`, `callback_notify=self.notify`, `max_requests`, `forwarded_allow_ips`, SSL options, backlog. It uses gunicorn's log handlers.
- Signals: resets gunicorn's signals to default, keeps USR1 for log reopen, and registers QUIT via a loop handler that calls `handle_exit`.
- Exits with `WORKER_BOOT_ERROR` if the server didn't start.
- `UvicornH11Worker` forces asyncio + h11.
- Go: not applicable. The equivalents are `--fd` support and behaving well under external supervisors.

## 10. New components
- **zttp** (`zttp_impl.py`): an experimental sans-IO HTTP/1.1 parser with a Zig core and Python bindings, written by the uvicorn maintainer. It is **selected first by `--http auto` when installed**. It requires explicit framing, so uvicorn adds chunked encoding, drops CL when TE is present, and drops TE on 1xx/204. A non-ASCII target gets 400.
- **zttp HTTP/2** (`zttp_h2_impl.py`, `auto_zttp_impl.py`): ALPN plus prior-knowledge h2c dispatch, per-stream tasks, early hints, trailers (requires `TE: trailers`), GOAWAY-based shutdown, max-age and lame duck. Not supported: Upgrade h2c, RFC 8441 WebSockets, push, 100-continue.
- **zuvloop** (`loops/zuvloop.py`): a libuv-based asyncio loop written in Zig, CPython ≥3.14, preferred by `--loop auto`. Irrelevant to Go.
- **websockets_sansio_impl**: the default WS implementation (see §4).
- **Recently added options:** `--timeout-lame-duck`, `--limit-connection-max-age`, `--limit-max-requests-jitter`, `--timeout-worker-healthcheck`, SIGHUP rolling restart, `--reset-contextvars`, `ssl_context_factory`, `--http2`. `FORWARDED_ALLOW_IPS` now defaults to include `::1`.

**Behaviours to decide on deliberately:**
- uvicorn has no header or first-byte timeout (slowloris exposure).
- Response headers are not deduplicated (default headers plus app headers).
- The access log is written at response start.
- The concurrency limit counts idle connections and skips WebSockets.
- With `--uds`, proxy headers are trusted only under `*`.
- HTTP/1.0 is never kept alive with httptools.