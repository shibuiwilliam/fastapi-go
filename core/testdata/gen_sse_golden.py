#!/usr/bin/env python3
"""Generate core/testdata/sse_golden.json.gz: what real FastAPI sends for Server-Sent Events.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_sse_golden.py ../../core/testdata/sse_golden.json.gz

Like gen_stream_golden.py, the app is called as an ASGI application and every message it
sends is recorded (status, headers, the non-empty chunks of the body as base64, whether the
response ended, the exception that left the application). The apps are the five tutorials of
docs_src/server_sent_events (imported from .ref/fastapi, make ref) and an app of edge cases:
typed, dict and ServerSentEvent items, every field, raw_data, multi-line data and comments,
NaN, a POST route, an included router, a generator that fails and a slow one for the
keep-alive (with the private _PING_INTERVAL patched to 50 ms; the number of pings depends on
the timing, so the Go test squashes them).

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
from __future__ import annotations

import asyncio
import base64
import gzip
import io
import json
import math
import os
import sys
from collections.abc import AsyncIterable, Iterable
from pathlib import Path
from typing import Any

sys.dont_write_bytecode = True

ROOT = Path(__file__).resolve().parents[2]
REF = Path(os.environ.get("FASTAPI_REF") or ROOT / ".ref" / "fastapi")
sys.path.insert(0, str(REF))

import fastapi.routing  # noqa: E402
from fastapi import APIRouter, Depends, FastAPI, Response  # noqa: E402
from fastapi.sse import EventSourceResponse, ServerSentEvent  # noqa: E402
from pydantic import BaseModel  # noqa: E402

from docs_src.server_sent_events import tutorial001, tutorial002, tutorial003, tutorial004, tutorial005  # noqa: E402

fastapi.routing._PING_INTERVAL = 0.05


class Item(BaseModel):
    name: str
    description: str | None = None


ITEMS = [
    Item(name="Plumbus", description="A multi-purpose household device."),
    Item(name="Café ☕", description=None),
    Item(name="Portal \"Gun\"\n", description="line1\nline2"),
]

app = FastAPI()


@app.get("/typed", response_class=EventSourceResponse)
async def typed() -> AsyncIterable[Item]:
    for item in ITEMS:
        yield item


@app.get("/typed-sync", response_class=EventSourceResponse)
def typed_sync() -> Iterable[Item]:
    yield from ITEMS


@app.get("/untyped", response_class=EventSourceResponse)
async def untyped():
    for item in ITEMS:
        yield item
    yield {"a": 1, "b": [1, 2.5, None], "u": "é"}
    yield [1, 2]
    yield "text"
    yield 3
    yield None
    yield {"x": math.nan, "small": 1e-5}


@app.get("/typed-options", response_class=EventSourceResponse, response_model_exclude_none=True)
async def typed_options() -> AsyncIterable[Item]:
    for item in ITEMS:
        yield item


@app.get("/events", response_class=EventSourceResponse)
async def events():
    yield ServerSentEvent(data="hello", event="greeting", id="1")
    yield ServerSentEvent(data={"key": "value"}, event="json-data", id="2")
    yield ServerSentEvent(comment="just a comment")
    yield ServerSentEvent(data="retry-test", retry=5000)
    yield ServerSentEvent(data=ITEMS[1], event="model")
    yield ServerSentEvent(data=[1, 2.5, "é"])
    yield ServerSentEvent(data=0)
    yield ServerSentEvent(data=False)
    yield ServerSentEvent(data="")
    yield ServerSentEvent(retry=0)
    yield ServerSentEvent(id="")
    yield ServerSentEvent(id="", data="x")
    yield ServerSentEvent(event="e", comment="c1\nc2\r\nc3")
    yield ServerSentEvent()
    yield ServerSentEvent(data={"nan": math.nan})


@app.get("/raw", response_class=EventSourceResponse)
async def raw():
    yield ServerSentEvent(raw_data="plain text without quotes")
    yield ServerSentEvent(raw_data="<div>html</div>", event="html")
    yield ServerSentEvent(raw_data="multi\nline\r\nraw\rdata\n")
    yield ServerSentEvent(raw_data="A\u2028B\vC")
    yield ServerSentEvent(raw_data="")
    yield ServerSentEvent(raw_data="", id="7", event="e")
    yield ServerSentEvent(raw_data="\n")


@app.get("/mixed", response_class=EventSourceResponse)
async def mixed():
    yield ITEMS[0]
    yield ServerSentEvent(data="custom-event", event="special")
    yield {"k": "v"}


@app.post("/post", response_class=EventSourceResponse)
async def post() -> AsyncIterable[Item]:
    for item in ITEMS:
        yield item


def set_headers(response: Response) -> None:
    response.headers["X-Mine"] = "1"
    response.status_code = 206


@app.get("/injected", response_class=EventSourceResponse)
async def injected(_: None = Depends(set_headers)) -> AsyncIterable[Item]:
    yield ITEMS[0]


@app.get("/status", response_class=EventSourceResponse, status_code=202)
async def status() -> AsyncIterable[Item]:
    yield ITEMS[0]


@app.get("/empty", response_class=EventSourceResponse)
async def empty():
    return
    yield  # pragma: no cover


@app.get("/fail-after-two", response_class=EventSourceResponse)
async def fail_after_two():
    yield {"n": 1}
    yield {"n": 2}
    raise RuntimeError("boom")


@app.get("/invalid-second", response_class=EventSourceResponse)
async def invalid_second() -> AsyncIterable[Item]:
    yield ITEMS[0]
    yield {"description": "no name"}  # type: ignore[misc]
    yield ITEMS[1]


@app.get("/slow", response_class=EventSourceResponse)
async def slow():
    yield {"n": 1}
    await asyncio.sleep(0.3)
    yield {"n": 2}


router = APIRouter()


@router.get("/events", response_class=EventSourceResponse)
async def router_events():
    yield {"msg": "hello"}
    yield {"msg": "world"}


app.include_router(router, prefix="/api")

APPS = {
    "app": app,
    "t001": tutorial001.app,
    "t002": tutorial002.app,
    "t003": tutorial003.app,
    "t004": tutorial004.app,
    "t005": tutorial005.app,
}

# (app, method, path, headers, json body)
REQUESTS: list[tuple[Any, ...]] = [
    ("t001", "GET", "/items/stream"),
    ("t001", "GET", "/items/stream-no-async"),
    ("t001", "GET", "/items/stream-no-annotation"),
    ("t001", "GET", "/items/stream-no-async-no-annotation"),
    ("t002", "GET", "/items/stream"),
    ("t003", "GET", "/logs/stream"),
    ("t004", "GET", "/items/stream"),
    ("t004", "GET", "/items/stream", {"Last-Event-ID": "0"}),
    ("t004", "GET", "/items/stream", {"Last-Event-ID": "2"}),
    ("t004", "GET", "/items/stream", {"Last-Event-ID": "x"}),
    ("t005", "POST", "/chat/stream", {}, {"text": "hello big world"}),
    ("t005", "POST", "/chat/stream", {}, {"text": ""}),
    ("t005", "POST", "/chat/stream", {}, {}),
    ("t005", "GET", "/chat/stream"),
    ("app", "GET", "/typed"),
    ("app", "GET", "/typed-sync"),
    ("app", "GET", "/untyped"),
    ("app", "GET", "/typed-options"),
    ("app", "GET", "/events"),
    ("app", "GET", "/raw"),
    ("app", "GET", "/mixed"),
    ("app", "POST", "/post"),
    ("app", "GET", "/post"),
    ("app", "GET", "/injected"),
    ("app", "GET", "/status"),
    ("app", "GET", "/empty"),
    ("app", "GET", "/fail-after-two"),
    ("app", "GET", "/invalid-second"),
    ("app", "GET", "/slow"),
    ("app", "GET", "/api/events"),
]

VOLATILE = {"date", "server"}


async def call(asgi_app: Any, method: str, path: str, headers: dict[str, str], body: bytes | None) -> dict[str, Any]:
    scope = {
        "type": "http",
        "asgi": {"version": "3.0", "spec_version": "2.3"},
        "http_version": "1.1",
        "method": method,
        "scheme": "http",
        "path": path,
        "raw_path": path.encode(),
        "query_string": b"",
        "root_path": "",
        "headers": [(b"host", b"testserver")] + [(k.lower().encode(), v.encode()) for k, v in headers.items()] + ([(b"content-type", b"application/json")] if body is not None else []),
        "server": ("testserver", 80),
        "client": ("testclient", 50000),
        "state": {},
    }
    sent_request = False

    async def receive() -> dict[str, Any]:
        nonlocal sent_request
        if not sent_request:
            sent_request = True
            return {"type": "http.request", "body": body or b"", "more_body": False}
        await asyncio.Event().wait()  # the client stays connected
        raise AssertionError("unreachable")

    status = 0
    headers: list[list[str]] = []
    chunks: list[str] = []
    done = False

    async def send(message: dict[str, Any]) -> None:
        nonlocal status, headers, done
        if message["type"] == "http.response.start":
            status = message["status"]
            headers = [
                [k.decode("latin-1").lower(), v.decode("latin-1")]
                for k, v in message["headers"]
                if k.decode("latin-1").lower() not in VOLATILE
            ]
        elif message["type"] == "http.response.body":
            body = message.get("body", b"")
            if body:
                chunks.append(base64.b64encode(body).decode("ascii"))
            if not message.get("more_body", False):
                done = True

    exc = None
    try:
        await asgi_app(scope, receive, send)
    except Exception as e:  # noqa: BLE001
        exc = type(e).__name__
    return {
        "path": path,
        "status": status,
        "headers": headers,
        "chunks": chunks,
        "complete": done,
        "exception": exc,
    }


async def main_async() -> list[dict[str, Any]]:
    out = []
    for which, method, path, *rest in REQUESTS:
        headers = rest[0] if rest else {}
        body = json.dumps(rest[1]).encode() if len(rest) > 1 else None
        rec = await call(APPS[which], method, path, headers, body)
        rec["app"] = which
        rec["method"] = method
        rec["req_headers"] = headers
        rec["req_json"] = rest[1] if len(rest) > 1 else None
        out.append(rec)
    return out


def main() -> None:
    out_path = Path(sys.argv[1])
    records = asyncio.run(main_async())
    data = json.dumps({"cases": records}, indent=1, ensure_ascii=True).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0) as gz:
        gz.write(data)
    out_path.write_bytes(buf.getvalue())
    print(f"{len(records)} cases -> {out_path}")


if __name__ == "__main__":
    main()
