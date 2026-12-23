#!/usr/bin/env python3
"""Generate core/testdata/stream_golden.json.gz: what real FastAPI sends for generator endpoints.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_stream_golden.py ../../core/testdata/stream_golden.json.gz

The apps are FastAPI 0.168.4 apps: the four endpoints of docs_src/stream_json_lines/tutorial001.py
(imported from .ref/fastapi, make ref) and a set of endpoints for the edge cases of JSON
Lines (typed items with response_model options, floats, non-ASCII text, NaN, an injected
Response, a status code, a failing generator, an item that fails validation) and of a raw
stream with StreamingResponse as the response class.

The requests are not replayed through TestClient, which joins the body: the app is called as
an ASGI application and every message it sends is recorded, so that the Go test can compare
what is written and flushed per item. For each request the record has the status, every
header except date and server (in order), the chunks of the body (the non-empty ones) as
base64, and the name of the exception that left the application, if any.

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
from datetime import datetime, timedelta, timezone
from decimal import Decimal
from enum import Enum
from pathlib import Path
from typing import Any
from uuid import UUID

sys.dont_write_bytecode = True

ROOT = Path(__file__).resolve().parents[2]
REF = Path(os.environ.get("FASTAPI_REF") or ROOT / ".ref" / "fastapi")
sys.path.insert(0, str(REF))

from fastapi import Depends, FastAPI, Response  # noqa: E402
from fastapi.responses import StreamingResponse  # noqa: E402
from pydantic import BaseModel  # noqa: E402

from docs_src.stream_json_lines.tutorial001 import app as tutorial_app  # noqa: E402


class Item(BaseModel):
    name: str
    description: str | None = None
    price: float = 0.0


app = FastAPI()
ITEMS = [
    Item(name="Plumbus", description="A multi-purpose household device.", price=3.5),
    Item(name="Café ☕ 😀", price=1e-5),
    Item(name="Portal \"Gun\"\n\t\\", description=None, price=1e16),
]


@app.get("/typed")
async def typed() -> AsyncIterable[Item]:
    for item in ITEMS:
        yield item


@app.get("/typed-sync")
def typed_sync() -> Iterable[Item]:
    yield from ITEMS


@app.get("/typed-from-dict")
def typed_from_dict() -> Iterable[Item]:
    # Items are validated against the item type: a dict becomes an Item.
    yield {"name": "a", "price": "2.5"}  # type: ignore[misc]
    yield {"name": "b"}  # type: ignore[misc]


@app.get(
    "/typed-options",
    response_model_exclude_none=True,
    response_model_exclude={"price"},
)
def typed_options() -> Iterable[Item]:
    yield from ITEMS


@app.get("/untyped")
def untyped():
    yield {"a": 1, "b": [1, 2.5, None, True], "c": {"d": "x"}}
    yield {"name": "Café ☕ 😀", "float": 1e-5, "big": 1e16, "int": 2**62}
    yield {"nan": math.nan, "inf": math.inf, "list": [math.nan, 1.5], "nested": {"ninf": -math.inf}}
    yield {"dec": Decimal("1.50"), "when": datetime(2024, 1, 2, 3, 4, 5, tzinfo=timezone.utc)}
    yield [1, 2, 3]
    yield "text   \x7f \x1f"
    yield None
    yield 3
    yield Item(name="model", price=2.5)
    yield {}
    yield []


class Color(str, Enum):
    red = "red"


@app.get("/nonfinite")
def nonfinite():
    # Non-finite floats become null; the other values keep jsonable_encoder's format.
    yield {"small": 1e-5, "t": datetime(2024, 1, 2, 3, 4, 5, tzinfo=timezone.utc), "x": math.nan}
    yield Item(name="nan-model", price=math.nan)
    yield [math.inf, {"deep": [math.nan, 1e-7]}]


@app.get("/jsonable-types")
def jsonable_types():
    yield {
        "bytes": b"abc",
        "color": Color.red,
        "dec": Decimal("2.5"),
        "td": timedelta(seconds=90),
        "uuid": UUID("12345678-1234-5678-1234-567812345678"),
    }


@app.get("/include", response_model_include={"name"})
def include() -> Iterable[Item]:
    yield from ITEMS


@app.get("/panic-after-one")
def panic_after_one() -> Iterable[Item]:
    yield ITEMS[0]
    raise RuntimeError("kaboom")


@app.get("/chan-typed")
def chan_typed() -> Iterable[Item]:
    yield from ITEMS


@app.get("/chan-untyped")
def chan_untyped():
    yield {"a": 1, "b": "é"}
    yield [1, 2.5]


@app.get("/empty")
def empty() -> Iterable[Item]:
    return
    yield  # pragma: no cover


@app.get("/status", status_code=202)
def status() -> Iterable[Item]:
    yield ITEMS[0]


def set_injected(response: Response) -> None:
    response.headers["X-Stream"] = "yes"
    response.set_cookie("session", "abc")
    response.status_code = 206


@app.get("/injected")
def injected(_: None = Depends(set_injected)) -> Iterable[Item]:
    # The body of a generator runs after the response has started, so a change that it
    # made to an injected Response would be lost; a dependency runs before.
    yield ITEMS[0]


@app.get("/fail-after-two")
def fail_after_two() -> Iterable[Item]:
    yield ITEMS[0]
    yield ITEMS[1]
    raise RuntimeError("boom")


@app.get("/invalid-second")
def invalid_second() -> Iterable[Item]:
    yield ITEMS[0]
    yield {"description": "no name"}  # type: ignore[misc]
    yield ITEMS[1]


@app.get("/raw", response_class=StreamingResponse)
def raw():
    yield "text chunk;"
    yield b"bytes chunk;"
    yield ""
    yield "end"


def set_raw(response: Response) -> None:
    response.headers["X-Raw"] = "1"
    response.status_code = 201


@app.get("/raw-media", response_class=StreamingResponse)
def raw_media(_: None = Depends(set_raw)):
    yield b"abc"


APPS = {"app": app, "tutorial": tutorial_app}

REQUESTS = [
    ("tutorial", "/items/stream"),
    ("tutorial", "/items/stream-no-async"),
    ("tutorial", "/items/stream-no-annotation"),
    ("tutorial", "/items/stream-no-async-no-annotation"),
    ("app", "/typed"),
    ("app", "/typed-sync"),
    ("app", "/typed-from-dict"),
    ("app", "/typed-options"),
    ("app", "/untyped"),
    ("app", "/empty"),
    ("app", "/status"),
    ("app", "/injected"),
    ("app", "/fail-after-two"),
    ("app", "/invalid-second"),
    ("app", "/raw"),
    ("app", "/raw-media"),
    ("app", "/nonfinite"),
    ("app", "/jsonable-types"),
    ("app", "/include"),
    ("app", "/panic-after-one"),
    ("app", "/chan-typed"),
    ("app", "/chan-untyped"),
    ("app", "/typed", "HEAD"),
    ("app", "/typed", "POST"),
]

VOLATILE = {"date", "server"}


async def call(asgi_app: Any, path: str, method: str = "GET") -> dict[str, Any]:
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
        "headers": [(b"host", b"testserver")],
        "server": ("testserver", 80),
        "client": ("testclient", 50000),
        "state": {},
    }
    sent_request = False

    async def receive() -> dict[str, Any]:
        nonlocal sent_request
        if not sent_request:
            sent_request = True
            return {"type": "http.request", "body": b"", "more_body": False}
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
    for which, path, *rest in REQUESTS:
        method = rest[0] if rest else "GET"
        rec = await call(APPS[which], path, method)
        rec["app"] = which
        rec["method"] = method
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
