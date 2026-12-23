#!/usr/bin/env python3
"""Generate core/testdata/middleware_golden.json.gz: what real FastAPI does with middleware.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_middleware_golden.py ../../core/testdata/middleware_golden.json.gz

It builds FastAPI 0.168.4 apps that share one set of endpoints and differ in their middleware
(docs/en/docs/tutorial/middleware.md, advanced/middleware.md, advanced/advanced-middleware.md
and starlette tests/middleware/test_base.py):

  none      no middleware
  timing    the tutorial's add_process_time_header (the value of X-Process-Time is replaced by
            "<float>" in the record)
  order     three @app.middleware("http") functions added one after the other (the last added
            is the outermost) that log, add a header and wrap the response
  asgi      pure ASGI middleware (the kind of any third-party middleware) around and between
            BaseHTTPMiddleware ones
  behave    one @app.middleware("http") function that does what the x-mw request header says:
            skip, swap, status, header, mutate, body, body-twice, json, stream-read, catch,
            raise-http, raise-runtime, nocall
  mounted   an app with "behave" that mounts a sub-application which has middleware of its own
  limited   "behave" with max_body_size=5 (the body limit under BaseHTTPMiddleware)

Requests are replayed with Starlette's TestClient (raise_server_exceptions=False). For each
request the record has the status, every header except date and server (in order), the body and
LOG: the events of the request in order ("A:in", "handler", "A:out", "task", "dep:exit" ...).

The Go test (middleware_golden_test.go) declares the same endpoints and middleware, by path and
by app name, and compares status, headers, body and log.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import base64
import gzip
import io
import json
import re
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import BackgroundTasks, Depends, FastAPI, HTTPException, Request  # noqa: E402
from fastapi.responses import JSONResponse, PlainTextResponse, Response, StreamingResponse  # noqa: E402
from pydantic import BaseModel  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

LOG: list[str] = []


class Item(BaseModel):
    name: str


def log(event: str) -> None:
    LOG.append(event)


def dep():
    log("dep:start")
    try:
        yield "x"
    finally:
        log("dep:exit")


def endpoints(app: FastAPI) -> None:
    @app.get("/ok")
    def ok():
        log("handler")
        return {"ok": True}

    @app.post("/echo")
    async def echo(request: Request):
        log("handler")
        body = await request.body()
        return PlainTextResponse(body)

    @app.post("/items")
    def create_item(item: Item):
        log("handler")
        return item

    @app.get("/items/{item_id}")
    def read_item(item_id: int):
        log("handler")
        return {"item_id": item_id}

    @app.get("/stream")
    async def stream():
        log("handler")

        async def gen():
            for part in (b"a", b"bb", b"ccc"):
                yield part

        return StreamingResponse(gen(), media_type="text/plain")

    @app.get("/http-exc")
    def http_exc():
        log("handler")
        raise HTTPException(status_code=418, detail="teapot", headers={"X-Err": "1"})

    @app.get("/boom")
    def boom():
        log("handler")
        raise RuntimeError("boom")

    @app.get("/cookies")
    def cookies():
        log("handler")
        r = JSONResponse({"c": 1})
        r.set_cookie("a", "1")
        r.set_cookie("b", "2")
        return r

    @app.get("/created", status_code=201)
    def created():
        log("handler")
        return {"made": True}

    @app.get("/nocontent", status_code=204)
    def nocontent():
        log("handler")

    @app.get("/bg")
    def bg(tasks: BackgroundTasks):
        log("handler")
        tasks.add_task(lambda: log("task"))
        return {"bg": True}

    @app.get("/yield")
    def with_yield(d: Annotated[str, Depends(dep)]):
        log("handler")
        return {"d": d}


# ---------------------------------------------------------------------------
# middleware


def traced(name: str):
    """A BaseHTTPMiddleware function: logs, appends its name to x-trace and wraps."""

    async def mw(request: Request, call_next):
        log(f"{name}:in")
        response = await call_next(request)
        response.headers.append("x-trace", name)
        log(f"{name}:out")
        return response

    return mw


class ASGIMark:
    """Pure ASGI middleware: logs and adds a header to the response start."""

    def __init__(self, app, name: str):
        self.app = app
        self.name = name

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return
        log(f"{self.name}:in")

        async def send_wrapper(message):
            if message["type"] == "http.response.start":
                headers = list(message.get("headers", []))
                headers.append((b"x-asgi", self.name.encode()))
                message = {**message, "headers": headers}
            await send(message)

        await self.app(scope, receive, send_wrapper)
        log(f"{self.name}:out")


def behave(name: str = "mw"):
    async def mw(request: Request, call_next):
        log(f"{name}:in")
        mode = request.headers.get("x-mw", "")
        if mode == "skip":
            return JSONResponse({"skipped": True}, status_code=403, headers={"x-skipped": "1"})
        if mode == "raise-http":
            raise HTTPException(status_code=401, detail="from middleware")
        if mode == "raise-runtime":
            raise RuntimeError("from middleware")
        extra: dict[str, str] = {}
        if mode == "body":
            body = await request.body()
            extra["x-body-len"] = str(len(body))
        elif mode == "body-twice":
            first = await request.body()
            second = await request.body()
            extra["x-body-len"] = f"{len(first)},{len(second)}"
        elif mode == "json":
            data = await request.json()
            extra["x-json-type"] = type(data).__name__
        elif mode == "stream-read":
            n = 0
            async for chunk in request.stream():
                n += len(chunk)
            extra["x-stream-len"] = str(n)
        try:
            response = await call_next(request)
        except Exception as exc:
            if mode == "catch":
                log(f"{name}:caught")
                return JSONResponse({"caught": type(exc).__name__}, status_code=502)
            raise
        if mode == "swap":
            log(f"{name}:swap")
            return PlainTextResponse("swapped", status_code=202)
        if mode == "status":
            response.status_code = 299
        if mode == "header":
            response.headers["x-added"] = "1"
            response.headers.append("x-multi", "a")
            response.headers.append("x-multi", "b")
            if "x-removed" in response.headers:
                del response.headers["x-removed"]
            response.headers["content-type"] = "text/x-changed"
        if mode == "mutate":
            original = response.body_iterator

            async def upper():
                async for chunk in original:
                    yield chunk.upper()

            response.body_iterator = upper()
        for k, v in extra.items():
            response.headers[k] = v
        log(f"{name}:out")
        return response

    return mw


def timing(app: FastAPI) -> None:
    import time

    @app.middleware("http")
    async def add_process_time_header(request: Request, call_next):
        start_time = time.perf_counter()
        response = await call_next(request)
        process_time = time.perf_counter() - start_time
        response.headers["X-Process-Time"] = str(process_time)
        return response


def app_none() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    return app


def app_timing() -> FastAPI:
    app = FastAPI()
    timing(app)
    endpoints(app)
    return app


def app_order() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    from starlette.middleware.base import BaseHTTPMiddleware

    app.add_middleware(BaseHTTPMiddleware, dispatch=traced("A"))
    app.add_middleware(BaseHTTPMiddleware, dispatch=traced("B"))
    app.add_middleware(BaseHTTPMiddleware, dispatch=traced("C"))
    return app


def app_asgi() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    from starlette.middleware.base import BaseHTTPMiddleware

    app.add_middleware(ASGIMark, name="P")
    app.add_middleware(BaseHTTPMiddleware, dispatch=traced("M"))
    app.add_middleware(ASGIMark, name="Q")
    return app


def app_behave() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    app.middleware("http")(behave())
    return app


def app_mounted() -> FastAPI:
    app = FastAPI()
    endpoints(app)
    child = FastAPI()
    endpoints(child)
    child.middleware("http")(traced("child"))
    app.mount("/sub", child)
    app.middleware("http")(traced("parent"))
    return app


def app_limited() -> FastAPI:
    app = FastAPI(max_body_size=5)
    endpoints(app)
    app.middleware("http")(behave())
    return app


APPS = {
    "none": app_none,
    "timing": app_timing,
    "order": app_order,
    "asgi": app_asgi,
    "behave": app_behave,
    "mounted": app_mounted,
    "limited": app_limited,
}

requests: list[dict[str, Any]] = []


def case(app: str, method: str, url: str, *, headers: dict[str, str] | None = None,
         json_body: Any = None, raw: bytes | None = None) -> None:
    requests.append({
        "app": app, "method": method, "url": url, "headers": headers or {},
        "json": json_body, "raw": raw,
    })


BASIC = [
    ("GET", "/ok"),
    ("GET", "/items/3"),
    ("GET", "/items/foo"),
    ("GET", "/stream"),
    ("GET", "/http-exc"),
    ("GET", "/boom"),
    ("GET", "/cookies"),
    ("GET", "/created"),
    ("GET", "/nocontent"),
    ("GET", "/bg"),
    ("GET", "/yield"),
    ("GET", "/missing"),
    ("POST", "/ok"),
    ("HEAD", "/ok"),
]


def plan_requests() -> None:
    for app in ("none", "timing", "order", "asgi", "behave"):
        for method, url in BASIC:
            case(app, method, url)
        case(app, "POST", "/echo", raw=b"hello world", headers={"content-type": "application/octet-stream"})
        case(app, "POST", "/items", json_body={"name": "a"})
        case(app, "POST", "/items", json_body={"name": 1})
    for mode in ("skip", "swap", "status", "header", "mutate", "body", "body-twice", "json",
                 "stream-read", "catch", "raise-http", "raise-runtime"):
        h = {"x-mw": mode}
        for method, url in (("GET", "/ok"), ("GET", "/stream"), ("GET", "/boom"), ("GET", "/http-exc"),
                            ("GET", "/cookies"), ("GET", "/bg"), ("GET", "/yield"), ("GET", "/missing")):
            case("behave", method, url, headers=h)
        case("behave", "POST", "/echo", raw=b'{"a": 1}', headers={**h, "content-type": "application/json"})
        case("behave", "POST", "/items", json_body={"name": "z"}, headers=h)
        case("behave", "POST", "/items", json_body={"name": 5}, headers=h)
    for method, url in (("GET", "/ok"), ("GET", "/stream"), ("GET", "/boom"), ("GET", "/missing"),
                        ("GET", "/ok"), ("GET", "/sub/ok"), ("GET", "/sub/boom"), ("GET", "/sub/missing"),
                        ("GET", "/sub/stream"), ("GET", "/sub/http-exc"), ("GET", "/sub/yield")):
        case("mounted", method, url)
    # the body limit (max_body_size=5) seen through BaseHTTPMiddleware
    for mode in ("", "body", "json", "stream-read", "skip"):
        h = {"x-mw": mode} if mode else {}
        for body in (b"12345", b"123456", b""):
            case("limited", "POST", "/echo", raw=body, headers={**h, "content-type": "application/octet-stream"})
        case("limited", "GET", "/ok", headers=h)


def mask(name: str, value: str) -> str:
    if name.lower() == "x-process-time" and re.fullmatch(r"[0-9.e+-]+", value):
        return "<float>"
    return value


def run(clients: dict[str, TestClient], r: dict[str, Any]) -> dict[str, Any]:
    client = clients[r["app"]]
    kw: dict[str, Any] = {"headers": r["headers"]}
    if r["json"] is not None:
        kw["json"] = r["json"]
    elif r["raw"] is not None:
        kw["content"] = r["raw"]
    del LOG[:]
    resp = client.request(r["method"], r["url"], **kw)
    headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        headers.append([k, mask(k, v.decode("latin-1"))])
    out = {
        "app": r["app"], "method": r["method"], "url": r["url"], "req_headers": r["headers"],
        "status": resp.status_code, "headers": headers, "log": list(LOG),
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
    main(sys.argv[1] if len(sys.argv) > 1 else "middleware_golden.json.gz")
