# About HTTPS

HTTPS is HTTP inside TLS, and it keeps the traffic private. You can serve it from a proxy in front of your app, or from the server itself. This page covers both, the TLS options of the server, and HTTP/2.

## Let a proxy do it { #let-a-proxy-do-it }

Most deployments end TLS in a reverse proxy or a load balancer. The proxy holds the certificate, renews it, and sends plain HTTP to the app over a private network. Then the app needs no TLS options. It needs two things:

- To know that the client used HTTPS, so that its redirects and URLs say `https`. The proxy tells it in `X-Forwarded-Proto`, and the server reads the header from the proxies in `--forwarded-allow-ips`.
- To know the client address, from `X-Forwarded-For`.

Both are in [Behind a Proxy](../advanced/behind-a-proxy.md). The server does not get certificates itself. It has no ACME client, so it cannot talk to a service such as Let's Encrypt. A proxy or a tool next to it does that.

## Let the server do it { #let-the-server-do-it }

For one machine, an internal service, or a test, give the server a certificate and a key. Both are PEM files. The certificate file holds the chain, with the certificate of the server first:

```sh
./app --ssl-certfile cert.pem --ssl-keyfile key.pem
```

The startup log says `https`:

```text
INFO:     Uvicorn running on https://127.0.0.1:8000 (Press CTRL+C to quit)
```

For a test on your machine, make a self-signed certificate with OpenSSL. A browser warns about it, because no authority signed it:

```sh
openssl req -x509 -newkey rsa:2048 -nodes -keyout key.pem -out cert.pem -days 30 \
  -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1"
```

The key may be in the same file as the certificate, and then `--ssl-certfile` alone is enough. `--ssl-keyfile` without `--ssl-certfile` is an error.

### The options { #the-options }

| Option | What it does |
|---|---|
| `--ssl-certfile`, `--ssl-keyfile` | The certificate chain and the private key, as PEM files. |
| `--ssl-keyfile-password` | The password of an encrypted key. The server reads a PKCS#8 key (`ENCRYPTED PRIVATE KEY`, with PBES2 and PBKDF2, and AES-CBC or 3DES-CBC) and a key with the traditional PEM encryption. It does not read scrypt keys or the old PKCS#12 algorithms, and it says so. A key that needs a password, without one, is an error: the server does not ask on the terminal. |
| `--ssl-version` | The TLS version, as Python's `ssl.PROTOCOL_*` number, because the option is uvicorn's. The default `17`, and `2`, allow TLS 1.2 and later. `5` is exactly TLS 1.2. `3` and `4` (TLS 1.0 and 1.1) are accepted and logged as a warning, and they are not safe. `16` is an error. |
| `--ssl-cert-reqs` | `0` asks for no client certificate (the default), `1` checks one when the client sends it, `2` requires it. |
| `--ssl-ca-certs` | The CA bundle that client certificates are checked against. Without it, no client certificate is trusted, and the system CAs are not used. |
| `--ssl-ciphers` | An OpenSSL cipher string. See below. |

Client certificates (mutual TLS) need both `--ssl-cert-reqs 2` and `--ssl-ca-certs ca.pem`.

/// warning | A TLS option without a certificate is an error
uvicorn ignores `--ssl-cert-reqs`, `--ssl-ca-certs`, and the other options when no certificate file is given, and it serves plain HTTP. That would publish an API that you meant to protect with client certificates. The Go server refuses to start in that case.
///

### Cipher suites { #cipher-suites }

`--ssl-ciphers` takes the OpenSSL syntax (`ECDHE+AESGCM`, `HIGH:!aNULL`, and so on) and maps it to the TLS 1.2 suites that the Go standard library implements. A suite that Go does not implement (DHE, CCM, ARIA, Camellia, PSK, RC4, 3DES) is ignored with a warning, and an unknown name is ignored with a warning, as OpenSSL ignores it. If nothing is left, the server does not start. Go chooses the order itself, and it does not let you configure the TLS 1.3 suites. When you do not set the option, you get Go's default list, which leaves out the suites that the Go team considers insecure.

### Certificates are read once { #certificates-are-read-once }

The files are read when the server starts. A renewed certificate takes effect when the server restarts. With `--workers` above 1, a `SIGHUP` to the supervisor does a rolling restart of the workers, which read the new files, so no request is lost. See [Server Workers](server-workers.md#signals).

Start errors are reported before the server listens: an unreadable file, a key that does not match the certificate, an empty CA file, or a cipher list that selects nothing is a `ConfigError` that names the option.

## HTTP/2 { #http2 }

The server speaks HTTP/1.1 only, until you turn HTTP/2 on, and that is also true with TLS. This is uvicorn's behavior as well. Turn it on with `--http2`, or with `HTTP2: true` in `uvicorn.Config`:

```sh
./app --ssl-certfile cert.pem --ssl-keyfile key.pem --http2
```

- **With TLS**, the server offers `h2` and `http/1.1` by ALPN, and the client picks.
- **Without TLS**, the server accepts HTTP/2 with prior knowledge (h2c): a client that starts with the HTTP/2 connection preface gets HTTP/2, and any other client gets HTTP/1.1 on the same port. `Upgrade: h2c` is not supported.
- A TLS configuration that forbids HTTP/2 (a cipher list without `ECDHE` and AES-128-GCM, or a version below TLS 1.2) makes `--http2` log a warning and serve HTTP/1.1.
- An app that needs HTTP/2, such as one that serves gRPC on the same port, turns it on by itself. See [gRPC](../grpc/serving.md).
- The stream limits are fixed: 250 concurrent streams per connection, frames up to 1 MiB, a ping after 30 seconds of silence, and 15 seconds to answer it. WebSockets run over HTTP/1.1 connections.

HTTP/2 depends on the HTTP/2 code of the Go standard library. Its security fixes (for example against Rapid Reset and CONTINUATION floods) arrive with Go patch releases. The `go 1.25` line of `go.mod` is the oldest version that can build the module, not the version to deploy with. Build with the newest 1.25.x or 1.26.x.

### How well it follows the protocol { #how-well-it-follows-the-protocol }

We ran the h2spec suite (146 cases) against the server. In cleartext, 141 pass and 5 fail. With TLS, 142 pass and 4 fail. Every failure comes from the HTTP/2 implementation of `net/http`: a plain `http.Server` fails the same five cases in the cleartext run, without this package. These are the known ones:

| h2spec case | What the server does |
|---|---|
| 3.5 invalid connection preface (cleartext only) | Closes the connection without a GOAWAY, because on a cleartext port a connection that does not start with the preface is read as HTTP/1.1. |
| 4.2 a HEADERS frame larger than `SETTINGS_MAX_FRAME_SIZE` | Answers the request. The server announces a 1 MiB frame size, and h2spec assumes 16 KiB. It is within what the server announced. |
| 6.5.3 several values of `SETTINGS_INITIAL_WINDOW_SIZE` | Closes the connection without acknowledging the settings. |
| 8.1.2.2 a connection-specific header field | Handles the request and answers 200, where the protocol asks for a stream error. |
| 8.1.2.2 a `TE` header with a value other than `trailers` | The same. It fails with TLS every time and only some of the times without. |

All other cases pass: HPACK, flow control, stream states, GOAWAY, PING, PRIORITY, and the HTTP message exchange. The numbers are from one run on one machine, and we run the suite again when we change the Go version.

## Differences from FastAPI { #differences-from-fastapi }

* **HTTP/2 is off by default, also with TLS.** This is the same as uvicorn. Turning it on is `--http2`, and it does not need a second option such as `--http zttp`. Cleartext HTTP/2 (h2c) is available too, and uvicorn offers it only with that implementation.
* **TLS options without a certificate are an error.** uvicorn ignores them and serves plain HTTP.
* **A password-protected key is never asked for.** OpenSSL prompts on the terminal. The Go server fails unless `--ssl-keyfile-password` is given.
* **Fewer cipher suites.** `--ssl-ciphers` can choose only among the TLS 1.2 suites that Go implements. Without the option you get Go's list, which differs from Python's default.
* **No certificate reload on `SIGHUP` for a single process.** Restart the process, or use workers and a rolling restart.

See also: [Compatibility differences](../compatibility/differences.md).
