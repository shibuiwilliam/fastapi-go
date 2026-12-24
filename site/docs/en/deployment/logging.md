# Server Logging

The server logs what it does and every request it answers. The format is uvicorn's, so tools and habits that read uvicorn logs keep working. This page shows the output, the options, and how to change the format with a configuration file.

## What the server writes { #what-the-server-writes }

The server has two logs, and they go to different streams, as in uvicorn:

- **The server log** goes to standard error. It has the startup and shutdown messages, warnings, and errors.
- **The access log** goes to standard output. It has one line per request.

```text
INFO:     Started server process [4121]
INFO:     Waiting for application startup.
INFO:     Application startup complete.
INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)
```

```text
INFO:     127.0.0.1:54344 - "GET / HTTP/1.1" 200 OK
INFO:     127.0.0.1:54346 - "GET /nope HTTP/1.1" 404 Not Found
```

A line starts with the level and a colon, padded to 9 characters, and then the message. An access line has the client address and port, the request line in quotes, and the status code with its reason phrase. The server writes it when the response starts, not when it ends. The reason phrase is Python's for the status code, so for example `422` is `Unprocessable Content`.

The request line shows the path that the client sent, with the root path in front when `--root-path` is set, and the query string. A `"` in it is written as `%22`.

### Levels and colors { #levels-and-colors }

`--log-level` takes `critical`, `error`, `warning`, `info` (the default), `debug`, or `trace`. It sets the level of the server log and of the access log. `trace` adds a line for every connection that opens and closes, and the scope and each chunk of every response, so use it to debug and not in production.

`--no-access-log` turns the access log off. When the access log is on and the server is busy, it is a cost to count: see [Writes are synchronous](#writes-are-synchronous).

The server colors the levels and the status codes when standard output is a terminal. `--use-colors` and `--no-use-colors` force it on or off. The environment variable `NO_COLOR` is not read, as in uvicorn.

### Log lines are escaped { #log-lines-are-escaped }

A client controls parts of what the server logs: the request line, the client address that a proxy reports, and the text of a panic. The server writes control characters in that text as escapes (`\n`, `\xNN`, and so on), so one request cannot forge a second log line. Escape sequences of a terminal (`ESC`) are escaped in every message. A multi-line message that the server writes itself, such as a stack trace, keeps its lines.

## A configuration file { #a-configuration-file }

`--log-config` takes a JSON file that has the shape of Python's `logging.config.dictConfig`, which is what uvicorn's own default configuration is. This example writes the access log to a file with a timestamp, and the server log to standard error with a timestamp too:

```json
{
  "version": 1,
  "disable_existing_loggers": false,
  "formatters": {
    "default": {
      "()": "uvicorn.logging.DefaultFormatter",
      "fmt": "%(asctime)s %(levelprefix)s %(message)s",
      "datefmt": "%Y-%m-%dT%H:%M:%S"
    },
    "access": {
      "()": "uvicorn.logging.AccessFormatter",
      "fmt": "%(asctime)s %(client_addr)s \"%(request_line)s\" %(status_code)s",
      "datefmt": "%Y-%m-%dT%H:%M:%S"
    }
  },
  "handlers": {
    "default": {"class": "logging.StreamHandler", "formatter": "default", "stream": "ext://sys.stderr"},
    "access": {"class": "logging.FileHandler", "formatter": "access", "filename": "access.log"}
  },
  "loggers": {
    "uvicorn": {"handlers": ["default"], "level": "INFO", "propagate": false},
    "uvicorn.access": {"handlers": ["access"], "level": "INFO", "propagate": false}
  }
}
```

```sh
./app --log-config log.json
```

The file `access.log` then has lines such as:

```text
2026-12-24T15:14:27 127.0.0.1:54795 "GET /x HTTP/1.1" 404 Not Found
```

The loggers that the server uses are `uvicorn` (the parent), `uvicorn.error` (the server log, which propagates to `uvicorn`), `uvicorn.access`, and `uvicorn.asgi` (the trace). Handlers and formatters are the same ones that uvicorn's configuration uses.

### What the configuration supports { #what-the-configuration-supports }

The server does not run Python, so it understands a subset of `dictConfig`, and it checks the file at startup, before it listens. A file with an error stops the server with a message that names `--log-config`.

| Part | Supported |
|---|---|
| File format | JSON only. A `.yaml`, `.yml`, or `.ini` file is an error. |
| `version` | Required, and it must be 1. `incremental` and non-empty `filters` are errors. `disable_existing_loggers` applies to `uvicorn.error` only, as in Python. |
| `formatters` | `format` or `fmt` with `%(name)s` fields, `datefmt`, and `style` `%`. The fields are `asctime`, `levelname`, `levelno`, `levelprefix`, `message`, `msg`, `name`, `process`, `processName`, `client_addr`, `request_line`, and `status_code`. The classes are `logging.Formatter` and `uvicorn.logging.DefaultFormatter`, `AccessFormatter`, and `ColourizedFormatter`, through `class` or `"()"`. |
| `handlers` | `logging.StreamHandler` with the stream `ext://sys.stderr` or `ext://sys.stdout`, `logging.FileHandler` (opened for appending), and `logging.NullHandler`, with `level` and `formatter`. |
| `loggers` and `root` | `level`, `handlers`, and `propagate`, for the four `uvicorn` loggers. Other names are accepted and ignored: the server does not route your own application's logs. |

The fields `client_addr`, `request_line`, and `status_code` have a value only with `uvicorn.logging.AccessFormatter`. A plain `logging.Formatter` that uses them prints them empty.

`--log-level`, when you pass it, overrides the levels of the loggers in the file. `--no-access-log` empties the handlers of `uvicorn.access`. `--use-colors` applies only to the built-in default configuration.

## Where the logs go in a program { #where-the-logs-go-in-a-program }

A program that calls `uvicorn.Run` can set `LogWriter` and `AccessLogWriter` in the `uvicorn.Config` to any `io.Writer`, for example a buffered writer or a file. These are what `ext://sys.stderr` and `ext://sys.stdout` in a configuration file stand for. uvicorn has no such option, because Python code can replace `sys.stdout`.

### Writes are synchronous { #writes-are-synchronous }

The server writes each line in the goroutine of the request, and it takes a lock for each destination, so that lines never mix. A slow writer makes requests slower. If the access log goes to a slow destination, give it a buffered or asynchronous writer, or turn the access log off with `--no-access-log` and log in a middleware or in your proxy instead.

## Logs of your own app { #logs-of-your-own-app }

The server's logs are about the server. Your app writes its own logs with `log/slog`, or any logger you like, and decides where they go. For request traces and metrics across services, see [OpenTelemetry](../advanced/opentelemetry.md).

## Differences from FastAPI { #differences-from-fastapi }

* **The same format, from the same names.** The lines, the levels, the two streams, the `--log-config` keys, and the formatter class names follow uvicorn. We compared the output with a real uvicorn for 36 cases.
* **JSON only.** `--log-config` does not read YAML or ini files. Convert the file to JSON.
* **A subset of `dictConfig`.** Filters, incremental configuration, and arbitrary `"()"` factories are not supported, and a mistake is found at startup instead of when the first line is written.
* **Your own loggers are not configured.** Python's `dictConfig` configures every logger of the process. Here only the `uvicorn` loggers are used.
* **Writers can be replaced.** `LogWriter` and `AccessLogWriter` have no uvicorn counterpart.
* **Escaped text.** Control characters in the request line and in client-controlled text are escaped. uvicorn does not escape them.

See also: [Compatibility differences](../compatibility/differences.md).
