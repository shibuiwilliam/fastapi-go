"""In-process cost of one request through the FastAPI app (development only).

Calls the ASGI application directly, without uvicorn and without a socket, the
way `go test -bench Scenarios ./bench/go` calls App.ServeHTTP. It measures what
the framework itself costs (routing, validation, DI, serialisation), separate
from the server and the network. Prints one JSON object per scenario with the
median over the repeats of the mean time per request in microseconds.

    BENCH_STATIC_DIR=... python inproc.py [iterations] [repeats]
"""

import asyncio
import json
import os
import statistics
import sys
import time
from pathlib import Path

import uvloop

# The scenarios of bench/scenarios.tsv (the "bench" lines).
ORDER = (
    '{"customer":{"name":"Alice Example","email":"alice@example.com","address":{"street":"1 Main Street",'
    '"city":"Springfield","zip":"12345"},"tags":["vip","newsletter"]},"items":[{"sku":"A-100","quantity":2,'
    '"price":19.99},{"sku":"B-200","quantity":1,"price":5.5},{"sku":"C-300","quantity":10,"price":0.75},'
    '{"sku":"D-400","quantity":3,"price":120.0},{"sku":"E-500","quantity":1,"price":42.42}],"note":"leave at the door"}'
)
SCENARIOS = {
    "hello": ("GET", "/", b"", b"", 200),
    "validate": ("GET", "/items/42", b"q=foobar&limit=20", b"", 200),
    "nested": ("POST", "/orders", b"", ORDER.encode(), 201),
    "di": ("GET", "/di", b"tenant=acme", b"", 200),
    "jsonl": ("GET", "/jsonl", b"", b"", 200),
    "static": ("GET", "/static/blob.txt", b"", b"", 200),
}


def make_scope(method, path, query, body):
    headers = [(b"host", b"127.0.0.1")]
    if body:
        headers += [(b"content-type", b"application/json"), (b"content-length", str(len(body)).encode())]
    return {
        "type": "http",
        "asgi": {"version": "3.0", "spec_version": "2.3"},
        "http_version": "1.1",
        "method": method,
        "scheme": "http",
        "path": path,
        "raw_path": path.encode(),
        "query_string": query,
        "root_path": "",
        "headers": headers,
        "client": ("127.0.0.1", 50000),
        "server": ("127.0.0.1", 8000),
    }


async def call(app, scope, body, expect):
    sent = False
    status = 0
    done = asyncio.Event()

    async def receive():
        nonlocal sent
        if not sent:
            sent = True
            return {"type": "http.request", "body": body, "more_body": False}
        await done.wait()  # a client that never disconnects
        return {"type": "http.disconnect"}

    async def send(message):
        nonlocal status
        if message["type"] == "http.response.start":
            status = message["status"]

    await app(scope, receive, send)
    done.set()
    if status != expect:
        raise SystemExit(f"status {status}, want {expect}")


async def measure(app, name, iterations, repeats):
    method, path, query, body, expect = SCENARIOS[name]
    scope = make_scope(method, path, query, body)
    for _ in range(max(iterations // 10, 10)):  # warm-up
        await call(app, dict(scope), body, expect)
    times = []
    for _ in range(repeats):
        t0 = time.perf_counter()
        for _ in range(iterations):
            await call(app, dict(scope), body, expect)
        times.append((time.perf_counter() - t0) / iterations * 1e6)
    return statistics.median(times)


async def main():
    iterations = int(sys.argv[1]) if len(sys.argv) > 1 else 2000
    repeats = int(sys.argv[2]) if len(sys.argv) > 2 else 5
    os.environ.setdefault("BENCH_STATIC_DIR", str(Path(__file__).parent / "static"))
    from app import app

    for name in SCENARIOS:
        n = iterations if name not in ("jsonl", "static") else max(iterations // 20, 20)
        us = await measure(app, name, n, repeats)
        print(json.dumps({"scenario": name, "us_per_request": round(us, 2), "iterations": n, "repeats": repeats}))


if __name__ == "__main__":
    uvloop.install()
    asyncio.run(main())
