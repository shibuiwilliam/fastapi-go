#!/usr/bin/env python3
"""Generate core/testdata/exception_golden.json.gz: what real FastAPI does with exceptions.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_exception_golden.py ../../core/testdata/exception_golden.json.gz

It builds several FastAPI 0.168.4 apps that share one set of endpoints and differ in
their exception handlers (none, the docs' handling-errors tutorials, status handlers,
a server-error handler, delegation to the default handlers, debug mode) and replays
requests with Starlette's TestClient (raise_server_exceptions=False). For each request
it records the status, every header except date and server (in order) and the body.
For the debug app the body is recorded too, but the Go test compares only its structure
(a Python traceback is not a Go one).

The Go test (exception_golden_test.go) registers the same endpoints, by path, and the
same handlers, by app name, and compares status, headers and body.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
from __future__ import annotations

import base64
import gzip
import io
import json
import sys
from typing import Any

sys.dont_write_bytecode = True

from fastapi import Depends, FastAPI, HTTPException, Request  # noqa: E402
from fastapi.exception_handlers import (  # noqa: E402
    http_exception_handler,
    request_validation_exception_handler,
)
from fastapi.exceptions import RequestValidationError  # noqa: E402
from fastapi.encoders import jsonable_encoder  # noqa: E402
from fastapi.responses import JSONResponse, PlainTextResponse  # noqa: E402
from pydantic import BaseModel  # noqa: E402
from starlette.exceptions import HTTPException as StarletteHTTPException  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402


class UnicornException(Exception):
    def __init__(self, name: str):
        self.name = name


class Item(BaseModel):
    title: str
    size: int


class Wrong(BaseModel):
    title: str


items = {"foo": "The Foo Wrestlers"}


def endpoints(app: FastAPI) -> None:
    @app.get("/ok")
    def ok():
        return {"ok": True}

    @app.get("/http/detail")
    def http_detail():
        raise HTTPException(status_code=404, detail="Item not found")

    @app.get("/http/none")
    def http_none():
        raise HTTPException(status_code=404)

    @app.get("/http/headers")
    def http_headers():
        raise HTTPException(
            status_code=404, detail="Item not found", headers={"X-Error": "Some custom header"}
        )

    @app.get("/http/www")
    def http_www():
        raise HTTPException(
            status_code=401, detail="Not authenticated", headers={"WWW-Authenticate": "Bearer"}
        )

    @app.get("/http/dict")
    def http_dict():
        raise HTTPException(status_code=400, detail={"a": 1, "b": ["x", None], "c": {"d": 1.5}})

    @app.get("/http/list")
    def http_list():
        raise HTTPException(status_code=400, detail=["x", "y"])

    @app.get("/http/empty")
    def http_empty():
        raise HTTPException(status_code=400, detail="")

    @app.get("/http/teapot")
    def http_teapot():
        raise HTTPException(status_code=418)

    @app.get("/http/unprocessable")
    def http_unprocessable():
        raise HTTPException(status_code=422)

    @app.get("/http/too_large")
    def http_too_large():
        raise HTTPException(status_code=413)

    @app.get("/http/uri_too_long")
    def http_uri_too_long():
        raise HTTPException(status_code=414)

    @app.get("/http/range")
    def http_range():
        raise HTTPException(status_code=416)

    @app.get("/http/unknown")
    def http_unknown():
        raise HTTPException(status_code=499)

    @app.get("/http/500")
    def http_500():
        raise HTTPException(status_code=500, detail="boom")

    @app.get("/http/204")
    def http_204():
        raise HTTPException(status_code=204)

    @app.get("/http/204_detail")
    def http_204_detail():
        raise HTTPException(status_code=204, detail="I should just disappear!")

    @app.get("/http/304")
    def http_304():
        raise HTTPException(status_code=304, headers={"X-A": "b"})

    @app.get("/starlette/detail")
    def starlette_detail():
        raise StarletteHTTPException(status_code=404, detail="Item not found")

    @app.get("/starlette/headers")
    def starlette_headers():
        raise StarletteHTTPException(status_code=404, detail="x", headers={"X-Error": "h"})

    @app.get("/items/{item_id}")
    def read_item(item_id: int):
        if item_id == 3:
            raise HTTPException(status_code=418, detail="Nope! I don't like 3.")
        return {"item_id": item_id}

    @app.get("/item-names/{name}")
    def read_item_name(name: str):
        if name not in items:
            raise HTTPException(status_code=404, detail="Item not found")
        return {"item": items[name]}

    @app.post("/items/")
    def create_item(item: Item):
        return item

    @app.get("/unicorns/{name}")
    def read_unicorn(name: str):
        if name == "yolo":
            raise UnicornException(name=name)
        return {"unicorn_name": name}

    @app.get("/boom")
    def boom():
        raise RuntimeError("Oops!")

    def forbidden():
        raise HTTPException(status_code=403, detail="Forbidden by dependency")

    @app.get("/dep", dependencies=[Depends(forbidden)])
    def with_dep():
        return {"unreachable": True}

    @app.get("/invalid_response", response_model=Wrong)
    def invalid_response():
        return {"title": 1}

    @app.get("/nested/{item_id}/{n}")
    def nested(item_id: int, n: int, q: int):
        return {}


def add_unicorn_handler(app: FastAPI) -> None:
    @app.exception_handler(UnicornException)
    async def unicorn_exception_handler(request: Request, exc: UnicornException):
        return JSONResponse(
            status_code=418,
            content={"message": f"Oops! {exc.name} did something. There goes a rainbow..."},
        )


def make_default() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    return app


def make_unicorn() -> FastAPI:
    app = FastAPI()
    add_unicorn_handler(app)
    endpoints(app)
    return app


def make_plain() -> FastAPI:
    # handling_errors/tutorial004
    app = FastAPI()

    @app.exception_handler(StarletteHTTPException)
    async def http_exc(request, exc):
        return PlainTextResponse(str(exc.detail), status_code=exc.status_code)

    @app.exception_handler(RequestValidationError)
    async def validation_exc(request, exc: RequestValidationError):
        message = "Validation errors:"
        for error in exc.errors():
            message += f"\nField: {error['loc']}, Error: {error['msg']}"
        return PlainTextResponse(message, status_code=400)

    endpoints(app)
    return app


def make_body() -> FastAPI:
    # handling_errors/tutorial005: the invalid body is in the response
    app = FastAPI()

    @app.exception_handler(RequestValidationError)
    async def validation_exc(request: Request, exc: RequestValidationError):
        return JSONResponse(
            status_code=422,
            content=jsonable_encoder({"detail": exc.errors(), "body": exc.body}),
        )

    endpoints(app)
    return app


def make_status() -> FastAPI:
    # status handlers go before type handlers
    app = FastAPI()

    @app.exception_handler(404)
    async def not_found(request, exc):
        return JSONResponse({"handler": "status-404", "detail": exc.detail}, status_code=404)

    @app.exception_handler(405)
    async def not_allowed(request, exc):
        return JSONResponse(
            {"handler": "status-405", "allow": exc.headers.get("allow")}, status_code=405
        )

    @app.exception_handler(StarletteHTTPException)
    async def other(request, exc):
        return JSONResponse({"handler": "type", "status": exc.status_code}, status_code=exc.status_code)

    endpoints(app)
    return app


def make_server() -> FastAPI:
    # test_exception_handlers.py: handlers for HTTPException, RequestValidationError and Exception
    app = FastAPI(
        exception_handlers={
            StarletteHTTPException: lambda request, exc: JSONResponse({"exception": "http-exception"}),
            RequestValidationError: lambda request, exc: JSONResponse({"exception": "request-validation"}),
            Exception: lambda request, exc: JSONResponse(
                status_code=500, content={"exception": "server-error"}
            ),
        }
    )
    endpoints(app)
    return app


def make_delegate() -> FastAPI:
    # handling_errors/tutorial006
    app = FastAPI()

    @app.exception_handler(StarletteHTTPException)
    async def custom_http_exception_handler(request, exc):
        return await http_exception_handler(request, exc)

    @app.exception_handler(RequestValidationError)
    async def validation_exception_handler(request, exc):
        return await request_validation_exception_handler(request, exc)

    endpoints(app)
    return app


def make_debug() -> FastAPI:
    app = FastAPI(debug=True)
    endpoints(app)
    return app


APPS = {
    "default": make_default,
    "unicorn": make_unicorn,
    "plain": make_plain,
    "body": make_body,
    "status": make_status,
    "server": make_server,
    "delegate": make_delegate,
    "debug": make_debug,
}

requests: list[dict[str, Any]] = []


def case(app, method, url, *, headers=None, json_body=None, raw=None):
    requests.append(
        {"app": app, "method": method, "url": url, "headers": headers or {}, "json": json_body, "raw": raw}
    )


HTTP_PATHS = [
    "/http/detail", "/http/none", "/http/headers", "/http/www", "/http/dict", "/http/list",
    "/http/empty", "/http/teapot", "/http/unprocessable", "/http/too_large", "/http/uri_too_long",
    "/http/range", "/http/unknown", "/http/500", "/http/204", "/http/204_detail", "/http/304",
    "/starlette/detail", "/starlette/headers",
]

COMMON = [
    ("GET", "/ok"),
    ("GET", "/items/3"),
    ("GET", "/items/1"),
    ("GET", "/items/foo"),
    ("GET", "/items/foo?x=1"),
    ("GET", "/item-names/foo"),
    ("GET", "/item-names/bar"),
    ("GET", "/unicorns/yolo"),
    ("GET", "/unicorns/other"),
    ("GET", "/boom"),
    ("GET", "/dep"),
    ("GET", "/invalid_response"),
    ("GET", "/nested/a/b"),
    ("GET", "/nested/1/2?q=x"),
    ("GET", "/missing"),
    ("GET", "/items/1/extra"),
    ("POST", "/ok"),
    ("DELETE", "/items/1"),
    ("GET", "/ok/"),
    ("GET", "/items"),
    ("HEAD", "/http/detail"),
]


def plan_requests() -> None:
    for app in APPS:
        if app == "debug":
            continue
        for path in HTTP_PATHS:
            case(app, "GET", path)
        for method, url in COMMON:
            case(app, method, url)
        case(app, "POST", "/items/", json_body={"title": "towel", "size": "XL"})
        case(app, "POST", "/items/", json_body={"title": "towel", "size": 1})
        case(app, "POST", "/items/", json_body={"size": 1})
        case(app, "POST", "/items/", json_body=[1, 2])
        case(app, "POST", "/items/", raw=b"{not json", headers={"content-type": "application/json"})
        case(app, "POST", "/items/", raw=b"", headers={"content-type": "application/json"})
        case(app, "POST", "/items/", raw=b"plain", headers={"content-type": "text/plain"})
        case(app, "POST", "/items/", raw=b'{"title": "x", "size": 1', headers={"content-type": "application/json"})
    # debug mode: Python tracebacks differ, the Go test compares the structure
    for accept in ("text/html", "application/json", None):
        h = {"accept": accept} if accept else {}
        case("debug", "GET", "/boom", headers=h)
    case("debug", "GET", "/http/detail")
    case("debug", "GET", "/items/foo")
    case("debug", "GET", "/missing")


def run(clients: dict[str, TestClient], r: dict[str, Any]) -> dict[str, Any]:
    client = clients[r["app"]]
    kw: dict[str, Any] = {"headers": r["headers"]}
    if r["json"] is not None:
        kw["json"] = r["json"]
    elif r["raw"] is not None:
        kw["content"] = r["raw"]
    resp = client.request(r["method"], r["url"], **kw)
    headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        headers.append([k, v.decode("latin-1")])
    out = {
        "app": r["app"], "method": r["method"], "url": r["url"], "req_headers": r["headers"],
        "status": resp.status_code, "headers": headers,
    }
    if r["json"] is not None:
        out["req_json"] = r["json"]
    if r["raw"] is not None:
        out["req_raw"] = base64.b64encode(r["raw"]).decode()
    try:
        out["body"] = resp.content.decode("utf-8")
    except UnicodeDecodeError:
        out["body_b64"] = base64.b64encode(resp.content).decode()
    return out


def main(out_path: str) -> None:
    clients = {
        name: TestClient(make(), raise_server_exceptions=False, follow_redirects=False)
        for name, make in APPS.items()
    }
    plan_requests()
    results = [run(clients, r) for r in requests]
    import fastapi

    doc = {"fastapi": fastapi.__version__, "results": results}
    data = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(results)} requests -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "exception_golden.json.gz")
