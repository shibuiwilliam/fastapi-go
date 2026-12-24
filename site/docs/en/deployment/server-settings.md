# Server Settings and Options

The `uvicorn` package is the server of FastAPI Go. It takes the same command-line options as uvicorn, and the same settings as a `uvicorn.Config` struct. This page lists every option, what it does here, and which uvicorn options a Go server does not need.

## Where the settings come from { #where-the-settings-come-from }

A program that ends with `uvicorn.Main(app)` reads its settings from three places. The first one that has a value wins:

1. The command-line flag, for example `--port 9000`.
2. The environment variable `UVICORN_<NAME>`. The name comes from the parameter of the option, not from the flag: `--reload-dir` is `UVICORN_RELOAD_DIRS`, `--header` is `UVICORN_HEADERS`, and `--access-log` is `UVICORN_ACCESS_LOG`. An empty variable counts as unset, and a variable that takes several values is split on white space.
3. The default.

Two more variables are read when the server starts: `WEB_CONCURRENCY` is the default of `--workers`, and `FORWARDED_ALLOW_IPS` is the default of `--forwarded-allow-ips`.

`uvicorn.Main` is for programs that run as a command. A program that builds its own configuration fills a `uvicorn.Config` and calls `uvicorn.Run(app, cfg)`. `uvicorn.ParseFlags(args)` gives you a `Config` from a command line, so that you can change a field and then call `Run`. `uvicorn.Server` (`uvicorn.NewServer`) runs the server inside a larger program, with your own context for the shutdown. See [Run a Server Manually](manually.md).

To print the options of your program, run it with `--help`:

```sh
go run . --help
```

The output has the layout of uvicorn's, because the option table is the same. Three descriptions in it still carry uvicorn's text, which is wrong for Go: `--reload-include` and `--reload-exclude` mention `*.py` and watchfiles, and `--ssl-ciphers` mentions OpenSSL's defaults. The table below has the Go behavior.

## How a value is written { #how-a-value-is-written }

The parser follows click, the library that uvicorn uses: `--port 9000` and `--port=9000` both work, a toggle has a `--flag` and a `--no-flag` form, and a repeatable option such as `--header` collects every value. An unknown flag is an error with the exit code 2, and a positional argument is an error too, because there is no `APP` to name. The messages are worded as click words them.

Every flag takes **seconds** as a number, but the fields of `uvicorn.Config` take a `time.Duration`. For the durations where 0 is a real value, the zero `Duration` stands for the default, and any negative `Duration` means 0 seconds. For example `TimeoutKeepAlive: -1` closes a connection right after its response. `TimeoutGracefulShutdown: 0` waits for ever, and `TimeoutGracefulShutdown: -1` does not wait.

The fields that default to true in uvicorn are written in the negative in `Config`, after the `--no-...` flag: `NoAccessLog`, `NoProxyHeaders`, `NoServerHeader`, `NoDateHeader`, and `NoWSPerMessageDeflate`. So the zero `Config{}` is a valid configuration with uvicorn's defaults.

## Options { #options }

In each table, the first column is uvicorn's flag, which the Go server accepts as it is.

### Sockets { #sockets }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--host` | `Host` | `127.0.0.1` | A `:` in the host selects IPv6. A host name such as `localhost` listens on every address that it resolves to. |
| `--port` | `Port` | `8000` | `--port 0` picks a free port and logs it. In `Config`, that is `EphemeralPort`, because `Port: 0` means the default. |
| `--uds` | `UDS` | none | A Unix socket. A stale socket file is replaced, the file gets mode 0666, and it is removed when the server stops. |
| `--fd` | `FD` (`*int`) | none | Serve an inherited socket, for example `--fd 0` under supervisord. It is a pointer because 0 is a valid descriptor. |
| `--backlog` | `Backlog` | `2048` | The kernel caps it at its own limit. |

The order is the listener you pass in `Config.Listener`, then `--fd`, then `--uds`, then the Go-only `SystemdActivation`, then `--host` and `--port`. For `Listener`, `--fd`, `--uds`, and `--host`/`--port`, a higher one wins without an error, as in uvicorn. `SystemdActivation` is different: combining it with `--uds` or `--fd` is a `ConfigError` at startup.

### Protocols { #protocols }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--http2` | `HTTP2` | off | HTTP/2 over TLS (ALPN `h2`) and in cleartext (prior knowledge, h2c). uvicorn also needs `--http zttp`, which a Go server does not. See [HTTPS](https.md). |
| `--ws` | `WS` | `auto` | `auto` serves WebSockets. `none` turns the upgrade off: the app sees an ordinary request. The other names (`websockets`, `websockets-sansio`, `wsproto`) are accepted and mean the Go implementation. |
| `--lifespan` | `Lifespan` | `auto` | `auto` runs the lifespan when the app has one. `on` fails at startup if it has none. `off` runs nothing. See [Lifespan](../advanced/lifespan.md). |
| `--h11-max-incomplete-event-size` | `H11MaxIncompleteEventSize` | 1 MiB | The most bytes of request line and headers. It is `http.Server.MaxHeaderBytes`. A request over the limit gets `431`, where uvicorn's h11 answers `400`. |
| `--env-file` | `EnvFile` | none | A dotenv file that is loaded into the environment before the server starts. A variable that is already set is kept. The flag needs the file to exist. A `UVICORN_*` line in the file does not affect the options, because they are parsed first. |

### WebSockets { #websockets }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--ws-max-size` | `WSMaxSize` | `16777216` | The largest message in bytes. A larger one closes the connection with code 1009. |
| `--ws-max-queue` | `WSMaxQueue` | `32` | The message queue length. |
| `--ws-ping-interval` | `WSPingInterval` | `20.0` | Seconds between pings. In `Config`, a negative value turns pings off. |
| `--ws-ping-timeout` | `WSPingTimeout` | `20.0` | Seconds to wait for the pong. A client that does not answer is closed with 1011. |
| `--ws-per-message-deflate` | `NoWSPerMessageDeflate` | `True` | The flag is a boolean (`--ws-per-message-deflate false`). The field is the negative. |

A route can override these values for its own connection. See [WebSockets](../advanced/websockets.md).

### Limits and timeouts { #limits-and-timeouts }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--limit-concurrency` | `LimitConcurrency` | unlimited | Requests in flight above this number get `503`. `0` is unlimited. |
| `--limit-max-requests` | `LimitMaxRequests` | unlimited | Shut down gracefully after this many responses. `Main` exits with 0. |
| `--limit-max-requests-jitter` | `LimitMaxRequestsJitter` | `0` | A random 0 to this number is added to the limit, once per server. |
| `--limit-connection-max-age` | `LimitConnectionMaxAge` | unlimited | Close a connection after the response to the first request that arrives once it is this old. |
| `--timeout-keep-alive` | `TimeoutKeepAlive` | `5` | Seconds that an idle keep-alive connection stays open. |
| `--timeout-graceful-shutdown` | `TimeoutGracefulShutdown` | wait for ever | Seconds to wait for requests in flight. See [Graceful Shutdown](graceful-shutdown.md). |
| `--timeout-lame-duck` | `TimeoutLameDuck` | `0` | Seconds to keep accepting connections at shutdown while each one closes after its next response. |
| `--timeout-worker-healthcheck` | `TimeoutWorkerHealthcheck` | `5` | Seconds a worker may take to answer the supervisor. See [Server Workers](server-workers.md). |

The details, and the one limit that only Go has (`ReadHeaderTimeout`), are on [Limits and Timeouts](limits-and-timeouts.md).

### Logging { #logging }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--log-level` | `LogLevel` | `info` | `critical`, `error`, `warning`, `info`, `debug`, or `trace`. |
| `--log-config` | `LogConfig` | uvicorn's layout | A JSON file only. YAML and ini files are an error. |
| `--access-log` / `--no-access-log` | `NoAccessLog` | on | |
| `--use-colors` / `--no-use-colors` | `UseColors` (`*bool`) | colors when stdout is a terminal | `nil` means automatic. The environment variable `NO_COLOR` is not read, as in uvicorn. |

See [Logging](logging.md).

### Proxies and headers { #proxies-and-headers }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--proxy-headers` / `--no-proxy-headers` | `NoProxyHeaders` | on | Read `X-Forwarded-For` and `X-Forwarded-Proto` from the trusted proxies. |
| `--forwarded-allow-ips` | `ForwardedAllowIPs` | `127.0.0.1,::1` | Addresses, networks, or literals such as a Unix socket path. Only the text `*` trusts everything. |
| `--root-path` | `RootPath` | empty | The prefix of an app that a proxy serves below a path. |
| `--server-header` / `--no-server-header` | `NoServerHeader` | on | The header is `Server: fastapi-go`, where uvicorn sends `server: uvicorn`. |
| `--date-header` / `--no-date-header` | `NoDateHeader` | on | |
| `--header` | `Headers` (`[][2]string`) | none | `Name:Value`, repeatable. The value is not stripped. A name that is not an HTTP token, or a value with a CR, LF, or NUL, is a startup error. A header that the handler sets itself wins. |

See [Behind a Proxy](../advanced/behind-a-proxy.md) for what these do to the app.

### TLS { #tls }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--ssl-certfile` | `SSLCertfile` | none | A PEM certificate chain, leaf first. It may hold the key too. |
| `--ssl-keyfile` | `SSLKeyfile` | none | The PEM private key. |
| `--ssl-keyfile-password` | `SSLKeyfilePassword` | none | For an encrypted key (PKCS#8 with PBES2, or the traditional PEM encryption). |
| `--ssl-version` | `SSLVersion` | `17` | Python's `ssl.PROTOCOL_*` number. `2` and `17` mean TLS 1.2 or later. |
| `--ssl-cert-reqs` | `SSLCertReqs` | `0` | `0` no client certificate, `1` optional, `2` required. |
| `--ssl-ca-certs` | `SSLCACerts` | none | The CAs that client certificates are checked against. The system CAs are not used. |
| `--ssl-ciphers` | `SSLCiphers` | Go's list | An OpenSSL cipher string, mapped to the TLS 1.2 suites that Go has. |

A `--ssl-*` option without a certificate or key file is an error. See [HTTPS](https.md).

### Reload and workers { #reload-and-workers }

| Option | `Config` field | Default | Notes |
|---|---|---|---|
| `--reload` | `Reload` | off | Rebuild and restart when a file changes. For development, Unix only. |
| `--reload-dir` | `ReloadDirs` | the working directory | Repeatable. |
| `--reload-include` | `ReloadIncludes` | `*.go`, `go.mod`, `go.sum`, `go.work` | uvicorn watches `*.py`. |
| `--reload-exclude` | `ReloadExcludes` | `.*`, `*_test.go`, `.sw.*`, `~*` | uvicorn excludes `.*`, `.py[cod]`, `.sw.*`, `~*`. |
| `--reload-delay` | `ReloadDelay` | `0.25` | Seconds between checks. The minimum is 10 ms. |
| `--workers` | `Workers` | `1` | From `WEB_CONCURRENCY` when it is set. `0` means 1. Ignored with `--reload`, with a warning. Unix only. |

See [Server Workers](server-workers.md) for `--workers`, and [Dev and Run](../cli/dev-and-run.md) for the development server.

### Information { #information }

`--version` prints `Running uvicorn 0.54 with Go <version> on <OS>`, and `--help` prints the options. Both exit with 0.

## Options that a Go server does not need { #options-that-a-go-server-does-not-need }

These options exist for a Python process. The command line accepts them, so that a uvicorn command line keeps working, but they have no field in `Config` and no effect.

| Option | Why a Go server does not need it |
|---|---|
| `--loop` | There is no event loop to choose. The Go runtime schedules goroutines. The value is not checked. |
| `--http` | The server is built on `net/http`, so there is no `h11` or `httptools` to select. The value is not checked. HTTP/2 is `--http2`, without `zttp`. |
| `--interface` | A Go server serves an `http.Handler`. `auto` and `asgi3` are accepted. `--interface wsgi` is refused, because there is no WSGI. See [WSGI](../advanced/wsgi.md). |
| `--app-dir` | There is no import path to extend. |
| `--factory` | The program builds its own app in `main`. |
| `--reset-contextvars` | Go has no context variables. Each request has its own `context.Context`. |
| `APP` (the positional argument) | `uvicorn.Main(app)` gets the handler directly. A positional argument is an error, and so is `UVICORN_APP`, which is never read. |

## Settings that only a program can make { #settings-that-only-a-program-can-make }

Some fields have no flag. A program sets them in a `uvicorn.Config`, as in this example, which also sets two of the options that have a flag:

{* examples/uvicorn-config/main.go region[config] *}

The fields without a flag:

- `ReadHeaderTimeout`: how long a client may take to send the request headers. The default is 10 seconds. See [Limits and Timeouts](limits-and-timeouts.md).
- `Listener`: a `net.Listener` to serve instead of one that the server makes.
- `SystemdActivation`: serve the socket that systemd passes to the process. With the command line, `--fd 3` does the same.
- `Signals`: a channel that replaces the process signals, for tests.
- `LogWriter` and `AccessLogWriter`: where the server log and the access log go. They are stderr and stdout by default.
- `TLSConfigFactory`: build the `*tls.Config` yourself.
- `TimeoutNotify` and `CallbackNotify`: a heartbeat function that the server calls every `TimeoutNotify`.

## Differences from FastAPI { #differences-from-fastapi }

* **The server is a package, not a program.** FastAPI is started with `uvicorn main:app` or `fastapi run`. A FastAPI Go program calls `uvicorn.Main(app)` in `main` and takes the same flags, or you run it with `fastapi-go run`. There is no `APP` argument.
* **Python-only options are accepted and ignored.** `--loop`, `--http`, `--app-dir`, `--factory`, and `--reset-contextvars` do nothing. `--interface wsgi` is an error.
* **Values are checked early.** The server validates ranges such as `--port` and refuses a `--ssl-*` option without a certificate, where uvicorn ignores it and serves cleartext. The exit code of these errors is 2.
* **Different defaults.** The `Server` header is `fastapi-go`, `ReadHeaderTimeout` is 10 seconds, and the reload filters match Go files.
* **No `watchfiles`.** The reloader polls file times with the standard library, and it rebuilds the program.

See also: [Compatibility differences](../compatibility/differences.md).
