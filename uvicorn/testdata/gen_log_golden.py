"""Generates log_golden.json: what the real uvicorn logging prints.

Each case configures uvicorn's logging the way uvicorn.Config.__init__ does (the
default LOGGING_CONFIG, or a JSON file given as --log-config, then --log-level,
--no-access-log and --use-colors), makes the log calls that the server makes,
and records what reaches stdout and stderr. log_test.go replays the same calls
through the Go logger and compares the bytes.

Run (from this directory, with the reference checkout on PYTHONPATH):

    PYTHONPATH=../../.ref/uvicorn uv run --python 3.13 --no-project \
        --with click --with h11 python gen_log_golden.py > log_golden.json

The cases run in child processes so that no logging state leaks between them.
"""
import http
import io
import json
import logging
import os
import subprocess
import sys
import tempfile

# A fixed clock for %(asctime)s: 2026-12-23 10:11:12.345 UTC.
FIXED_NS = 1_798_020_672_345_000_000

LOW = [
    {"logger": "uvicorn.error", "level": 5, "msg": "trace %s", "args": ["t"]},
    {"logger": "uvicorn.error", "level": 10, "msg": "debug %s", "args": ["d"]},
    {"logger": "uvicorn.error", "level": 20, "msg": "info %s", "args": ["i"]},
    {"logger": "uvicorn.error", "level": 30, "msg": "warning %s", "args": ["w"]},
    {"logger": "uvicorn.error", "level": 40, "msg": "error %s", "args": ["e"]},
    {"logger": "uvicorn.error", "level": 50, "msg": "critical %s", "args": ["c"]},
]

SERVER = [
    {"logger": "uvicorn.error", "level": 20, "msg": "Started server process [%d]", "args": [4242],
     "color_message": "Started server process [\x1b[36m%d\x1b[0m]"},
    {"logger": "uvicorn.error", "level": 20, "msg": "Uvicorn running on %s://%s:%d (Press CTRL+C to quit)",
     "args": ["http", "127.0.0.1", 8000],
     "color_message": "Uvicorn running on \x1b[1m%s://%s:%d\x1b[0m (Press CTRL+C to quit)"},
    {"logger": "uvicorn.error", "level": 30, "msg": "Exceeded concurrency limit.", "args": []},
    {"logger": "uvicorn.error", "level": 40, "msg": "Exception in ASGI application\nboom", "args": []},
]

ACCESS = [
    {"logger": "uvicorn.access", "level": 20, "access": ["127.0.0.1:5000", "GET", "/", "1.1", 200]},
    {"logger": "uvicorn.access", "level": 20, "access": ["127.0.0.1:5001", "POST", "/items?q=1&r=%22x", "1.1", 201]},
    {"logger": "uvicorn.access", "level": 20, "access": ["[::1]:5002", "GET", "/old", "1.0", 301]},
    {"logger": "uvicorn.access", "level": 20, "access": ["", "GET", "/missing", "1.1", 404]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/boom", "2", 500]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/early", "1.1", 103]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/odd", "1.1", 599]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/teapot", "1.1", 418]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/big", "1.1", 413]},
    {"logger": "uvicorn.access", "level": 20, "access": ["10.0.0.1:80", "GET", "/unp", "1.1", 422]},
]


def custom(handlers, formatters, loggers, root=None, extra=None):
    cfg = {"version": 1, "formatters": formatters, "handlers": handlers, "loggers": loggers}
    if root is not None:
        cfg["root"] = root
    if extra:
        cfg.update(extra)
    return cfg


STREAM_ERR = {"class": "logging.StreamHandler", "stream": "ext://sys.stderr"}
STREAM_OUT = {"class": "logging.StreamHandler", "stream": "ext://sys.stdout"}

CASES = [
    {"name": "default plain", "calls": LOW + SERVER + ACCESS},
    {"name": "default colors on", "use_colors": True, "calls": LOW + SERVER + ACCESS},
    {"name": "default colors off explicit", "use_colors": False, "calls": LOW + SERVER + ACCESS},
    {"name": "default auto on a tty", "tty": True, "calls": LOW + SERVER + ACCESS},
    {"name": "default auto not a tty", "tty": False, "calls": LOW + SERVER + ACCESS},
    {"name": "level trace", "log_level": "trace", "calls": LOW + ACCESS},
    {"name": "level debug", "log_level": "debug", "calls": LOW + ACCESS},
    {"name": "level warning", "log_level": "warning", "calls": LOW + ACCESS},
    {"name": "level error", "log_level": "error", "calls": LOW + ACCESS},
    {"name": "level critical", "log_level": "critical", "calls": LOW + ACCESS},
    {"name": "no access log", "access_log": False, "calls": LOW[2:4] + ACCESS},
    {"name": "no access log colors", "access_log": False, "use_colors": True, "calls": LOW[2:4] + ACCESS},
    # ---- --log-config JSON files
    {"name": "json: the default config as a file ignores --use-colors", "use_colors": True,
     "log_config": {
         "version": 1, "disable_existing_loggers": False,
         "formatters": {
             "default": {"()": "uvicorn.logging.DefaultFormatter", "fmt": "%(levelprefix)s %(message)s", "use_colors": None},
             "access": {"()": "uvicorn.logging.AccessFormatter",
                        "fmt": '%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s'},
         },
         "handlers": {"default": {"formatter": "default", **STREAM_ERR}, "access": {"formatter": "access", **STREAM_OUT}},
         "loggers": {
             "uvicorn": {"handlers": ["default"], "level": "INFO", "propagate": False},
             "uvicorn.error": {"level": "INFO"},
             "uvicorn.access": {"handlers": ["access"], "level": "INFO", "propagate": False},
         }},
     "calls": LOW + SERVER + ACCESS},
    {"name": "json: file with use_colors true in the formatters",
     "log_config": {
         "version": 1,
         "formatters": {
             "default": {"()": "uvicorn.logging.DefaultFormatter", "fmt": "%(levelprefix)s %(message)s", "use_colors": True},
             "access": {"()": "uvicorn.logging.AccessFormatter", "use_colors": True,
                        "fmt": '%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s'},
         },
         "handlers": {"default": {"formatter": "default", **STREAM_ERR}, "access": {"formatter": "access", **STREAM_OUT}},
         "loggers": {
             "uvicorn": {"handlers": ["default"], "level": "DEBUG", "propagate": False},
             "uvicorn.access": {"handlers": ["access"], "level": "INFO", "propagate": False},
         }},
     "calls": LOW + SERVER + ACCESS},
    {"name": "json: plain Formatter with asctime on one stream",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "%(asctime)s %(levelname)-8s %(name)s: %(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": "DEBUG", "propagate": False}}),
     "calls": LOW + SERVER + ACCESS},
    {"name": "json: datefmt",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "[%(asctime)s] %(levelno)d %(message)s", "datefmt": "%d/%b/%Y:%H:%M:%S"}},
         {"uvicorn": {"handlers": ["console"], "level": "INFO", "propagate": False}}),
     "calls": LOW[2:] + ACCESS[:2]},
    {"name": "json: root handler only, uvicorn.error is disabled by default",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(name)s|%(levelname)s|%(message)s"}},
         {}, root={"level": "INFO", "handlers": ["console"]}),
     "calls": LOW + ACCESS[:2]},
    {"name": "json: root handler only, existing loggers kept, uvicorn loggers inherit",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(name)s|%(levelname)s|%(message)s"}},
         {}, root={"level": "INFO", "handlers": ["console"]},
         extra={"disable_existing_loggers": False}),
     "calls": LOW + ACCESS[:2]},
    {"name": "json: root without a level is WARNING",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(levelname)s|%(message)s"}},
         {}, root={"handlers": ["console"]}, extra={"disable_existing_loggers": False}),
     "calls": LOW + ACCESS[:2]},
    {"name": "json: no handler anywhere uses the last resort",
     "log_config": {"version": 1, "disable_existing_loggers": False},
     "calls": LOW + ACCESS[:2]},
    {"name": "json: naming uvicorn keeps uvicorn.error enabled",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "%(name)s|%(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": "INFO"}}),
     "calls": LOW[2:4] + ACCESS[:1]},
    {"name": "json: naming only uvicorn.access disables uvicorn.error",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "%(name)s|%(message)s"}},
         {"uvicorn.access": {"handlers": ["console"], "level": "INFO", "propagate": False}}),
     "calls": LOW[2:4] + ACCESS[:1]},
    {"name": "json: handler level filters",
     "log_config": custom(
         {"quiet": {"formatter": "std", "level": "ERROR", **STREAM_ERR},
          "loud": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(levelname)s %(message)s"}},
         {"uvicorn": {"handlers": ["quiet", "loud"], "level": "DEBUG", "propagate": False}}),
     "calls": LOW},
    {"name": "json: propagate to uvicorn from the access logger",
     "log_config": custom(
         {"a": {"formatter": "std", **STREAM_ERR}, "b": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(name)s %(message)s"}},
         {"uvicorn": {"handlers": ["a"], "level": "INFO", "propagate": False},
          "uvicorn.access": {"handlers": ["b"], "level": "INFO", "propagate": True}}),
     "calls": LOW[2:3] + ACCESS[:2]},
    {"name": "json: access formatter on a propagated access record",
     "log_config": custom(
         {"console": {"formatter": "acc", **STREAM_ERR}},
         {"acc": {"()": "uvicorn.logging.AccessFormatter", "use_colors": False,
                  "fmt": '%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s'}},
         {"uvicorn": {"handlers": ["console"], "level": "INFO", "propagate": False}}),
     "calls": ACCESS[:2]},
    {"name": "json: plain formatter sees the access message",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_OUT}},
         {"std": {"format": "%(levelname)s %(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": "INFO", "propagate": False}}),
     "calls": ACCESS[:4]},
    {"name": "json: log level flag overrides the file and no-access-log empties the access handlers",
     "log_level": "error", "access_log": False,
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "%(levelname)s %(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": "DEBUG", "propagate": False}}),
     "calls": LOW + ACCESS[:2]},
    {"name": "json: format width flags",
     "log_config": custom(
         {"console": {"formatter": "std", **STREAM_ERR}},
         {"std": {"format": "%(levelname)-10s|%(levelname)10s|%(levelno)03d|%(name)-15s|%% %(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": "DEBUG", "propagate": False}}),
     "calls": LOW[1:4]},
    {"name": "json: level given as a number",
     "log_config": custom(
         {"console": {"formatter": "std", "level": 30, **STREAM_ERR}},
         {"std": {"format": "%(levelname)s %(message)s"}},
         {"uvicorn": {"handlers": ["console"], "level": 10, "propagate": False}}),
     "calls": LOW},
]

# Configurations that Python rejects; Go must reject them too.
BAD = [
    {"name": "missing version", "log_config": {"handlers": {}}},
    {"name": "version 2", "log_config": {"version": 2}},
    {"name": "unknown handler in a logger", "log_config": {"version": 1, "loggers": {"uvicorn": {"handlers": ["nope"]}}}},
    {"name": "unknown formatter in a handler",
     "log_config": {"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "formatter": "nope"}}}},
    {"name": "bad level name", "log_config": {"version": 1, "loggers": {"uvicorn": {"level": "LOUD"}}}},
    {"name": "handler without a class", "log_config": {"version": 1, "handlers": {"h": {}}}},
    {"name": "not an object", "log_config": [1, 2]},
]


def run_case(case):
    """Runs in a child process."""
    os.environ["TZ"] = "UTC"
    import time
    time.tzset()
    time.time_ns = lambda: FIXED_NS
    time.time = lambda: FIXED_NS / 1e9

    class Out(io.StringIO):
        tty = False

        def isatty(self):
            return self.tty

    out, err = Out(), Out()
    out.tty = case.get("tty", False)
    sys.stdout, sys.stderr = out, err

    from uvicorn.config import LOGGING_CONFIG, Config

    kwargs = {}
    tmp = None
    if "log_config" in case:
        tmp = tempfile.NamedTemporaryFile("w", suffix=".json", delete=False)
        json.dump(case["log_config"], tmp)
        tmp.close()
        kwargs["log_config"] = tmp.name
    else:
        kwargs["log_config"] = LOGGING_CONFIG
    if "log_level" in case:
        kwargs["log_level"] = case["log_level"]
    if "access_log" in case:
        kwargs["access_log"] = case["access_log"]
    if "use_colors" in case:
        kwargs["use_colors"] = case["use_colors"]
    try:
        Config(app=lambda *a: None, **kwargs)
    except BaseException as exc:  # a rejected configuration
        print(json.dumps({"error": type(exc).__name__}), file=sys.__stdout__)
        return
    finally:
        if tmp:
            os.unlink(tmp.name)

    for call in case.get("calls", []):
        lg = logging.getLogger(call["logger"])
        if "access" in call:
            lg.log(call["level"], '%s - "%s %s HTTP/%s" %d', *call["access"])
        else:
            extra = {"color_message": call["color_message"]} if "color_message" in call else None
            lg.log(call["level"], call["msg"], *call["args"], extra=extra)
    print(json.dumps({"stdout": out.getvalue(), "stderr": err.getvalue()}), file=sys.__stdout__)


def child(case):
    p = subprocess.run([sys.executable, __file__, "--case", json.dumps(case)],
                       capture_output=True, text=True, check=False)
    if p.returncode != 0:
        sys.stderr.write(p.stderr)
        raise SystemExit(p.returncode)
    return json.loads(p.stdout.strip().splitlines()[-1])


def main():
    import uvicorn
    result = {
        "python": sys.version.split()[0],
        "phrases": {str(s.value): s.phrase for s in http.HTTPStatus},
        "cases": [],
        "bad": [],
    }
    for case in CASES:
        r = child(case)
        assert "error" not in r, (case["name"], r)
        result["cases"].append({**case, **r})
    for case in BAD:
        r = child(case)
        assert "error" in r, (case["name"], r)
        result["bad"].append({"name": case["name"], "log_config": case["log_config"], "python_error": r["error"]})
    json.dump(result, sys.stdout, indent=1, ensure_ascii=False, sort_keys=False)
    print()


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--case":
        run_case(json.loads(sys.argv[2]))
    else:
        main()
