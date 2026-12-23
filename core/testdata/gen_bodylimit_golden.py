#!/usr/bin/env python3
"""Generate core/testdata/bodylimit_golden.json.gz: what real FastAPI does with max_body_size.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_bodylimit_golden.py ../../core/testdata/bodylimit_golden.json.gz

It builds FastAPI 0.168.4 apps for every case of docs/en/docs/advanced/request-body-limits.md
and tests/test_request_body_limits.py (limit on the app, on a route, on a router, in
include_router, nested, on a mounted sub-application, in an included router that mounts, on
a plain route of an included router, 0 and unlimited) and replays requests with Starlette's
TestClient (raise_server_exceptions=False). A request has a body as a list of chunks and a
"cl" mode: "auto" (the client declares the real length), "none" (chunked, no Content-Length)
or a number (a declared Content-Length that is not necessarily the real one: the ASGI app
cannot tell). For each request it records the status, every header except date and server
(in order), the body and the LOG of the events of the endpoint ("handler" when the endpoint
ran).

The Go test (bodylimit_golden_test.go) declares the same apps, by name, and the same
endpoints, and compares status, headers, body and log.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import base64
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import APIRouter, Body, FastAPI, File, Form, Request, UploadFile  # noqa: E402
from fastapi.responses import PlainTextResponse  # noqa: E402
from pydantic import BaseModel  # noqa: E402
from starlette.responses import JSONResponse as StarletteJSON  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

LOG: list[str] = []


class Item(BaseModel):
    name: str


def log(event: str) -> None:
    LOG.append(event)


def endpoints(target) -> None:
    """The endpoints that every app has. target is an app or a router; the limit of the
    routes is the one of the target, except where the path says otherwise."""

    @target.post("/")
    async def echo(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    @target.post("/parse")
    async def parse(data: Annotated[bytes, Body(media_type="application/octet-stream")]):
        log("handler")
        return PlainTextResponse(data)

    @target.post("/json")
    async def json_body(item: Item):
        log("handler")
        return item

    @target.post("/noread")
    async def noread():
        log("handler")
        return {"ok": True}

    @target.post("/upload")
    async def upload(file: Annotated[UploadFile, File()]):
        log("handler")
        return {"name": file.filename, "size": file.size}

    @target.post("/form")
    async def form(a: Annotated[str, Form()]):
        log("handler")
        return {"a": a}

    @target.post("/stream")
    async def stream(request: Request):
        log("handler")
        n = 0
        async for chunk in request.stream():
            n += len(chunk)
        return {"n": n}

    @target.get("/ok")
    async def ok():
        log("handler")
        return {"ok": True}


def build_basic(limit: int | None) -> FastAPI:
    app = FastAPI(max_body_size=limit)
    endpoints(app)
    return app


def build_routes() -> FastAPI:
    """The limit of the app is 10, a route sets its own."""
    app = FastAPI(max_body_size=10)

    @app.post("/small", max_body_size=5)
    async def small(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    @app.post("/big", max_body_size=20)
    async def big(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    @app.post("/zero", max_body_size=0)
    async def zero(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    @app.post("/inherit")
    async def inherit(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    return app


def build_route_only() -> FastAPI:
    """No limit on the app; the routes have one."""
    app = FastAPI()

    @app.post("/small", max_body_size=5)
    async def small(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    @app.post("/noread", max_body_size=5)
    async def noread():
        log("handler")
        return {"ok": True}

    @app.post("/free")
    async def free(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    return app


def build_nested(app_limit, parent_limit, include_limit, child_limit, route_limit) -> FastAPI:
    async def echo(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    child = APIRouter(max_body_size=child_limit)
    child.post("/", max_body_size=route_limit)(echo)
    parent = APIRouter(max_body_size=parent_limit)
    parent.include_router(child, prefix="/child", max_body_size=include_limit)
    app = FastAPI(max_body_size=app_limit)
    app.include_router(parent, prefix="/parent")
    return app


NESTED = [
    (None, None, None, None, None),
    (5, None, None, None, None),
    (5, 10, None, None, None),
    (10, 5, None, None, None),
    (5, 5, 10, None, None),
    (10, 10, 5, None, None),
    (5, 5, 5, 10, None),
    (10, 10, 10, 5, None),
    (5, 5, 5, 5, 10),
    (10, 10, 10, 10, 5),
    (10, 10, 10, 10, 0),
    (None, None, 0, None, None),
]


def build_shared() -> FastAPI:
    """One router included twice, with different defaults."""
    router = APIRouter()

    @router.post("/")
    async def echo(request: Request):
        log("handler")
        return PlainTextResponse(await request.body())

    app = FastAPI(max_body_size=10)
    app.include_router(router)
    app.include_router(router, prefix="/small", max_body_size=5)
    return app


def build_mount(parent_limit, child_limit) -> FastAPI:
    child = FastAPI(max_body_size=child_limit)
    child.post("/")(echo_endpoint)
    app = FastAPI(max_body_size=parent_limit)
    app.mount("/child", child)
    return app


async def echo_endpoint(request: Request):
    log("handler")
    return PlainTextResponse(await request.body())


def build_mount_in_router() -> FastAPI:
    mounted = FastAPI()
    mounted.post("/")(echo_endpoint)
    router = APIRouter()
    router.mount("/mounted", mounted)
    app = FastAPI()
    app.include_router(router, prefix="/nested", max_body_size=5)
    return app


def build_raw() -> FastAPI:
    """A plain Starlette route of a router that is included with a limit."""

    async def raw(request: Request):
        log("handler")
        return StarletteJSON({"raw": True})

    router = APIRouter()
    router.add_route("/raw", raw, methods=["GET", "POST"])
    app = FastAPI()
    app.include_router(router, prefix="/empty", max_body_size=0)
    app.include_router(router, prefix="/small", max_body_size=10)
    return app


def build_middleware_reads(app_limit, router_limit, route_limit) -> FastAPI:
    app = FastAPI(max_body_size=app_limit)
    router = APIRouter(max_body_size=router_limit)
    router.post("/", max_body_size=route_limit)(echo_endpoint)
    app.include_router(router)

    @app.middleware("http")
    async def read_body(request, call_next):
        log("mw:in")
        await request.body()
        return await call_next(request)

    return app


def build_mounted_middleware(read_in_parent: bool) -> FastAPI:
    parent = FastAPI(max_body_size=10 if read_in_parent else 5)
    child = FastAPI(max_body_size=5 if read_in_parent else None)
    child.post("/")(echo_endpoint)
    parent.mount("/child", child)
    reader = parent if read_in_parent else child

    @reader.middleware("http")
    async def read_body(request, call_next):
        log("mw:in")
        await request.body()
        return await call_next(request)

    return parent


class HeaderMark:
    """A pure ASGI middleware that adds a header to every response start (a CORS or request
    id middleware): the headers of the layers outside a route must stay on its 413."""

    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return

        async def send_wrapper(message):
            if message["type"] == "http.response.start":
                message = {**message, "headers": [*message.get("headers", []), (b"x-outer", b"1")]}
            await send(message)

        await self.app(scope, receive, send_wrapper)


def header_routes(target, **route_kw) -> None:
    """Routes whose responses carry headers of their own and a cookie, to see that they are
    not on the 413 that replaces them."""

    @target.post("/small", **route_kw)
    async def small(request: Request):
        log("handler")
        r = PlainTextResponse(await request.body(), headers={"x-handler": "1"})
        r.set_cookie("s", "1")
        return r

    @target.post("/noread", **route_kw)
    async def noread():
        log("handler")
        r = PlainTextResponse("ok", headers={"x-handler": "1"})
        r.set_cookie("s", "1")
        return r


def build_hdr(kind: str) -> FastAPI:
    from starlette.middleware.base import BaseHTTPMiddleware

    if kind == "app":
        app = FastAPI(max_body_size=5)
        header_routes(app)
    elif kind == "route":
        app = FastAPI()
        header_routes(app, max_body_size=5)
    elif kind == "router":
        app = FastAPI()
        router = APIRouter(max_body_size=5)
        header_routes(router)
        app.include_router(router)
    elif kind == "include":
        app = FastAPI()
        router = APIRouter()
        header_routes(router)
        app.include_router(router, max_body_size=5)
    elif kind == "mount":
        app = FastAPI()
        child = FastAPI(max_body_size=5)
        header_routes(child)
        app.mount("/child", child)
    else:  # "http": a BaseHTTPMiddleware that adds a header, and a route limit
        app = FastAPI()
        header_routes(app, max_body_size=5)

        @app.middleware("http")
        async def add_header(request, call_next):
            response = await call_next(request)
            response.headers["x-http"] = "1"
            return response

    app.add_middleware(HeaderMark)
    return app


def build_passthrough(limit) -> FastAPI:
    app = FastAPI(max_body_size=limit)
    endpoints(app)

    @app.middleware("http")
    async def pass_through(request, call_next):
        log("mw:in")
        return await call_next(request)

    return app


APPS: dict[str, Any] = {
    "none": lambda: build_basic(None),
    "limit0": lambda: build_basic(0),
    "limit5": lambda: build_basic(5),
    "routes": build_routes,
    "route_only": build_route_only,
    "shared": build_shared,
    "mount_5_none": lambda: build_mount(5, None),
    "mount_5_10": lambda: build_mount(5, 10),
    "mount_10_5": lambda: build_mount(10, 5),
    "mount_in_router": build_mount_in_router,
    "raw": build_raw,
    "mw_reads_5_none_10": lambda: build_middleware_reads(5, None, 10),
    "mw_reads_10_none_5": lambda: build_middleware_reads(10, None, 5),
    "mw_reads_10_5_10": lambda: build_middleware_reads(10, 5, 10),
    "mw_reads_10_5_none": lambda: build_middleware_reads(10, 5, None),
    "mounted_mw_parent": lambda: build_mounted_middleware(True),
    "mounted_mw_child": lambda: build_mounted_middleware(False),
    "passthrough_none": lambda: build_passthrough(None),
    "passthrough_5": lambda: build_passthrough(5),
}
for kind in ("app", "route", "router", "include", "mount", "http"):
    APPS[f"hdr_{kind}"] = (lambda kind=kind: build_hdr(kind))
for i, row in enumerate(NESTED):
    APPS[f"nested_{i}"] = (lambda row=row: build_nested(*row))

requests: list[dict[str, Any]] = []


def case(app: str, method: str, url: str, chunks: list[bytes] | None = None, cl: str = "auto",
         headers: dict[str, str] | None = None) -> None:
    requests.append({"app": app, "method": method, "url": url, "chunks": chunks or [],
                     "cl": cl, "headers": headers or {}})


OCTET = {"content-type": "application/octet-stream"}


def plan_requests() -> None:
    six, five = [b"123", b"456"], [b"123", b"45"]
    # the limit counts the bytes that are read, whatever Content-Length says
    for cl in ("none", "2", "5", "6", "auto"):
        for app in ("limit5",):
            for path in ("/", "/parse", "/noread", "/json", "/stream"):
                hdr = {"content-type": "application/json"} if path == "/json" else OCTET
                body = [b'{"name":"a"}'] if path == "/json" else six
                case(app, "POST", path, body, cl, hdr)
                case(app, "POST", path, [b"123", b"45"] if path != "/json" else [b'{"name"', b':"b"}'], cl, hdr)
    # boundary sizes
    for app in ("none", "limit0", "limit5"):
        for size in (0, 1, 4, 5, 6, 100):
            case(app, "POST", "/", [b"x" * size] if size else [], "auto", OCTET)
            case(app, "POST", "/", [b"x" * size] if size else [], "none", OCTET)
        case(app, "POST", "/noread", [b"x" * 6], "auto", OCTET)
        case(app, "POST", "/noread", [b"x" * 6], "none", OCTET)
        case(app, "POST", "/ok", [b"x" * 6], "auto", OCTET)
        case(app, "GET", "/ok", [], "auto")
        case(app, "GET", "/ok", [b"1"], "1")
        case(app, "GET", "/ok", [b"1"], "none")
    # the query and the headers are not the body
    for app in ("limit0", "limit5"):
        case(app, "POST", "/?q=" + "x" * 100, [], "auto", OCTET)
    # forms and uploads
    prefix = (b"--boundary\r\n"
              b'Content-Disposition: form-data; name="file"; filename="example.txt"\r\n'
              b"Content-Type: text/plain\r\n\r\nhello")
    suffix = b"more data\r\n--boundary--\r\n"
    mp = {"content-type": "multipart/form-data; boundary=boundary"}
    full = prefix + b"\r\n--boundary--\r\n"
    for app in ("none", "limit5", "routes"):
        for cl in ("auto", "none"):
            case(app, "POST", "/upload", [prefix, suffix], cl, mp)
            case(app, "POST", "/upload", [full], cl, mp)
    for cl in ("auto", "none"):
        case("limit5", "POST", "/form", [b"a=123456"], cl, {"content-type": "application/x-www-form-urlencoded"})
        case("limit5", "POST", "/form", [b"a=1"], cl, {"content-type": "application/x-www-form-urlencoded"})
        case("none", "POST", "/form", [b"a=123456"], cl, {"content-type": "application/x-www-form-urlencoded"})
    # the app limit and the limits of routes
    for app in ("routes",):
        for path in ("/small", "/big", "/zero", "/inherit"):
            for size in (0, 4, 5, 6, 10, 11, 20, 21):
                for cl in ("auto", "none"):
                    case(app, "POST", path, [b"x" * size] if size else [], cl, OCTET)
    for path in ("/small", "/noread", "/free"):
        for size in (0, 5, 6, 30):
            for cl in ("auto", "none"):
                case("route_only", "POST", path, [b"x" * size] if size else [], cl, OCTET)
    # nested limits
    for i in range(len(NESTED)):
        for cl in ("auto", "none"):
            case(f"nested_{i}", "POST", "/parent/child/", six, cl, OCTET)
    # the same router included twice
    for path in ("/", "/small/"):
        for cl in ("auto", "none"):
            case("shared", "POST", path, six, cl, OCTET)
            case("shared", "POST", path, five, cl, OCTET)
    # mounted apps
    for app in ("mount_5_none", "mount_5_10", "mount_10_5"):
        for cl in ("auto", "none"):
            case(app, "POST", "/child/", six, cl, OCTET)
            case(app, "POST", "/child/", five, cl, OCTET)
    for cl in ("auto", "none"):
        case("mount_in_router", "POST", "/nested/mounted/", five, cl, OCTET)
        case("mount_in_router", "POST", "/nested/mounted/", six, cl, OCTET)
    # plain routes of included routers
    for url in ("/empty/raw", "/small/raw"):
        case("raw", "GET", url, [b"x"], "1")
        case("raw", "GET", url, [], "auto")
        case("raw", "POST", url, [b"x" * 11], "auto")
    # a middleware that reads the body
    for app in ("mw_reads_5_none_10", "mw_reads_10_none_5", "mw_reads_10_5_10", "mw_reads_10_5_none"):
        for cl in ("auto", "none"):
            case(app, "POST", "/", six, cl, OCTET)
            case(app, "POST", "/", five, cl, OCTET)
    for app in ("mounted_mw_parent", "mounted_mw_child"):
        for cl in ("auto", "6", "none"):
            case(app, "POST", "/child/", six, cl, OCTET)
        case(app, "POST", "/child/", five, "auto", OCTET)
    for app in ("passthrough_none", "passthrough_5"):
        for path in ("/", "/parse"):
            for cl in ("auto", "6", "none"):
                case(app, "POST", path, six, cl, OCTET)
            case(app, "POST", path, five, "auto", OCTET)


def plan_header_requests() -> None:
    """Appended after the cases above, so that those keep their place in the output."""
    six, five = [b"123", b"456"], [b"123", b"45"]
    for kind in ("app", "route", "router", "include", "mount", "http"):
        prefix = "/child" if kind == "mount" else ""
        for path in ("/small", "/noread"):
            for cl in ("auto", "none"):
                case(f"hdr_{kind}", "POST", prefix + path, six, cl, OCTET)
                case(f"hdr_{kind}", "POST", prefix + path, five, cl, OCTET)


def run(clients: dict[str, TestClient], r: dict[str, Any]) -> dict[str, Any]:
    client = clients[r["app"]]
    headers = dict(r["headers"])
    chunks = r["chunks"]
    kw: dict[str, Any] = {}
    if r["cl"] == "auto":
        kw["content"] = b"".join(chunks)
    else:
        kw["content"] = iter(chunks)
        if r["cl"] != "none":
            headers["content-length"] = r["cl"]
    del LOG[:]
    resp = client.request(r["method"], r["url"], headers=headers, **kw)
    out_headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        out_headers.append([k, v.decode("latin-1")])
    out = {
        "app": r["app"], "method": r["method"], "url": r["url"], "req_headers": r["headers"],
        "chunks": [base64.b64encode(c).decode() for c in chunks], "cl": r["cl"],
        "status": resp.status_code, "headers": out_headers, "log": list(LOG),
    }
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
    plan_header_requests()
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
    main(sys.argv[1] if len(sys.argv) > 1 else "bodylimit_golden.json.gz")
