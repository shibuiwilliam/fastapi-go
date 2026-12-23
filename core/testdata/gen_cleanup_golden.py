#!/usr/bin/env python3
"""Generate core/testdata/cleanup_golden.json.gz: what real FastAPI does with dependencies with yield.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_cleanup_golden.py ../../core/testdata/cleanup_golden.json.gz

It builds one FastAPI 0.168.4 app whose endpoints cover docs/en/docs/tutorial/dependencies/
dependencies-with-yield.md and tests/test_dependency_contextmanager.py, test_dependency_yield_scope.py,
test_dependency_yield_except_httpexception.py and test_dependency_after_yield_*.py: a yield
dependency in each scope, sub-dependencies (the exit order), the exception that reaches the code
after the yield (the handler's HTTPException, an arbitrary exception, a 422, a response validation
error, a dependency that failed), an exit that raises a new exception (before and after the
response is sent), an exit that swallows the exception, background tasks and streaming bodies.

Requests are replayed with Starlette's TestClient (raise_server_exceptions=False) around an ASGI
wrapper that records "send" when the response starts, so that the log tells whether an exit ran
before or after the response was sent. The LOG of a request has one entry for each event, in
order: "<dep>:start", "<dep>:exit(<exception class name or None>)", "handler", "send",
"task:<name>", "chunk:<n>".

The Go test (cleanup_golden_test.go) declares the same endpoints, by path, with providers that
return a Cleanup, and compares status, headers, body and log.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import asyncio
import gzip
import io
import json
import os
import sys
import tempfile
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import BackgroundTasks, Depends, FastAPI, HTTPException  # noqa: E402
from pydantic import BaseModel  # noqa: E402
from starlette.responses import FileResponse, StreamingResponse  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

LOG: list[str] = []


class Boom(Exception):
    pass


class Item(BaseModel):
    name: str


def mk(name: str, *, replace: str | None = None, when: str = "err", swallow: bool = False):
    """A dependency with yield. On exit it logs the exception it got; `replace` ("http400" or
    "boom") raises a new exception when `when` ("err", "ok" or "always") applies; `swallow`
    catches the exception without raising again."""

    def new() -> Exception:
        if replace == "http400":
            return HTTPException(status_code=400, detail=f"{name} replaced")
        return Boom(f"{name} replaced")

    def dep():
        LOG.append(f"{name}:start")
        try:
            yield name
        except BaseException as e:
            LOG.append(f"{name}:exit({type(e).__name__})")
            if replace and when in ("err", "always"):
                raise new()
            if swallow:
                return
            raise
        else:
            LOG.append(f"{name}:exit(None)")
            if replace and when in ("ok", "always"):
                raise new()

    dep.__name__ = name
    return dep


a, b, c, x, y, z, f = (mk(n) for n in ("a", "b", "c", "x", "y", "z", "f"))


def dep_a():
    LOG.append("A:start")
    try:
        yield "A"
    except BaseException as e:
        LOG.append(f"A:exit({type(e).__name__})")
        raise
    else:
        LOG.append("A:exit(None)")


def dep_b(va: Annotated[str, Depends(dep_a)]):
    LOG.append("B:start")
    try:
        yield va + "B"
    except BaseException as e:
        LOG.append(f"B:exit({type(e).__name__})")
        raise
    else:
        LOG.append("B:exit(None)")


def dep_c(vb: Annotated[str, Depends(dep_b)]):
    LOG.append("C:start")
    try:
        yield vb + "C"
    except BaseException as e:
        LOG.append(f"C:exit({type(e).__name__})")
        raise
    else:
        LOG.append("C:exit(None)")


def plain():
    LOG.append("plain")
    return "plain"


def failing():
    LOG.append("failing:start")
    raise HTTPException(status_code=403, detail="failing")
    yield  # pragma: no cover


def q_dep(q: int):
    LOG.append("q_dep:start")
    try:
        yield q
    except BaseException as e:
        LOG.append(f"q_dep:exit({type(e).__name__})")
        raise
    else:
        LOG.append("q_dep:exit(None)")


# replace=...: the exit raises a new exception.
conv = mk("conv", replace="http400", when="err")  # a Boom becomes an HTTPException (tutorial008b)
to_boom = mk("to_boom", replace="boom", when="err")  # an HTTPException becomes a plain exception
ok_http = mk("ok_http", replace="http400", when="ok")  # the exit fails after a success
ok_boom = mk("ok_boom", replace="boom", when="ok")
swallow = mk("swallow", swallow=True)
observe = mk("observe")


def build(app: FastAPI) -> None:
    A = Annotated[str, Depends(a)]
    AF = Annotated[str, Depends(a, scope="function")]

    @app.get("/y/basic")
    def basic(d: A):
        LOG.append("handler")
        return {"d": d}

    @app.get("/y/fn_scope")
    def fn_scope(d: AF):
        LOG.append("handler")
        return {"d": d}

    @app.get("/y/both")
    def both(da: A, db: Annotated[str, Depends(b, scope="function")]):
        LOG.append("handler")
        return {"a": da, "b": db}

    @app.get("/y/chain")
    def chain(v: Annotated[str, Depends(dep_c)]):
        LOG.append("handler")
        return {"v": v}

    @app.get("/y/chain_fn")
    def chain_fn(v: Annotated[str, Depends(dep_c, scope="function")]):
        LOG.append("handler")
        return {"v": v}

    @app.get("/y/siblings")
    def siblings(vx: Annotated[str, Depends(x)], vy: Annotated[str, Depends(y)], vz: Annotated[str, Depends(z)]):
        LOG.append("handler")
        return {"x": vx, "y": vy, "z": vz}

    @app.get("/y/plain_mix")
    def plain_mix(p: Annotated[str, Depends(plain)], d: A):
        LOG.append("handler")
        return {"p": p, "d": d}

    @app.get("/y/cache")
    def cache(d1: A, d2: A):
        LOG.append("handler")
        return {"d1": d1, "d2": d2}

    @app.get("/y/nocache")
    def nocache(d1: A, d2: Annotated[str, Depends(a, use_cache=False)]):
        LOG.append("handler")
        return {"d1": d1, "d2": d2}

    @app.get("/y/decorator", dependencies=[Depends(a), Depends(b)])
    def decorator():
        LOG.append("handler")
        return {"ok": True}

    # The exception that reaches the code after the yield.
    @app.get("/y/err_http")
    def err_http(da: A, df: Annotated[str, Depends(f, scope="function")]):
        LOG.append("handler")
        raise HTTPException(status_code=404, detail="not here")

    @app.get("/y/err_boom")
    def err_boom(da: A, df: Annotated[str, Depends(f, scope="function")]):
        LOG.append("handler")
        raise Boom("boom")

    @app.get("/y/err_422")
    def err_422(da: A, v: int):
        LOG.append("handler")
        return {"v": v}

    @app.get("/y/err_dep_fails")
    def err_dep_fails(da: A, dfail: Annotated[str, Depends(failing)], db: Annotated[str, Depends(b)]):
        LOG.append("handler")
        return {"ok": True}

    @app.get("/y/err_dep_422")
    def err_dep_422(da: A, q: Annotated[int, Depends(q_dep)]):
        LOG.append("handler")
        return {"q": q}

    @app.get("/y/err_response", response_model=Item)
    def err_response(da: A):
        LOG.append("handler")
        return {"nope": 1}

    @app.get("/y/err_response_fn", response_model=Item)
    def err_response_fn(da: AF):
        LOG.append("handler")
        return {"nope": 1}

    # An exit that raises a new exception.
    @app.get("/y/replace_http")
    def replace_http(d: Annotated[str, Depends(conv)]):
        LOG.append("handler")
        raise Boom("boom")

    @app.get("/y/replace_plain")
    def replace_plain(d: Annotated[str, Depends(to_boom)]):
        LOG.append("handler")
        raise HTTPException(status_code=404, detail="not here")

    @app.get("/y/replace_chain")
    def replace_chain(do: Annotated[str, Depends(observe)], di: Annotated[str, Depends(conv)]):
        LOG.append("handler")
        raise Boom("boom")

    @app.get("/y/replace_ok_fn")
    def replace_ok_fn(da: A, d: Annotated[str, Depends(ok_http, scope="function")]):
        LOG.append("handler")
        return {"ok": True}

    @app.get("/y/replace_ok_req")
    def replace_ok_req(da: A, d: Annotated[str, Depends(ok_http)]):
        LOG.append("handler")
        return {"ok": True}

    @app.get("/y/boom_ok_fn")
    def boom_ok_fn(da: A, d: Annotated[str, Depends(ok_boom, scope="function")]):
        LOG.append("handler")
        return {"ok": True}

    @app.get("/y/boom_ok_req")
    def boom_ok_req(da: A, d: Annotated[str, Depends(ok_boom)]):
        LOG.append("handler")
        return {"ok": True}

    # An exit that does not raise again.
    @app.get("/y/swallow_boom")
    def swallow_boom(d: Annotated[str, Depends(swallow)]):
        LOG.append("handler")
        raise Boom("boom")

    @app.get("/y/swallow_http")
    def swallow_http(d: Annotated[str, Depends(swallow)]):
        LOG.append("handler")
        raise HTTPException(status_code=404, detail="not here")

    # Background tasks.
    def task(name: str, fail: bool = False) -> None:
        LOG.append(f"task:{name}")
        if fail:
            raise Boom(name)

    @app.get("/y/bg")
    def bg(tasks: BackgroundTasks, da: A, df: Annotated[str, Depends(f, scope="function")]):
        LOG.append("handler")
        tasks.add_task(task, "t1")
        tasks.add_task(task, "t2")
        return {"ok": True}

    @app.get("/y/bg_fail")
    def bg_fail(tasks: BackgroundTasks, da: A):
        LOG.append("handler")
        tasks.add_task(task, "t1", True)
        tasks.add_task(task, "t2")
        return {"ok": True}

    @app.get("/y/bg_err")
    def bg_err(tasks: BackgroundTasks, da: A):
        LOG.append("handler")
        tasks.add_task(task, "t1")
        raise HTTPException(status_code=404, detail="not here")

    # Streaming.
    def chunks():
        for n in (1, 2):
            LOG.append(f"chunk:{n}")
            yield f"c{n};".encode()

    @app.get("/y/stream_req")
    def stream_req(da: A):
        LOG.append("handler")
        return StreamingResponse(chunks(), media_type="text/plain")

    @app.get("/y/stream_fn")
    def stream_fn(da: AF):
        LOG.append("handler")
        return StreamingResponse(chunks(), media_type="text/plain")

    # Added by the review of P3-04 (the requests above are unchanged).

    # An exception in the middle of a streamed body.
    def chunks_then_fail():
        LOG.append("chunk:1")
        yield b"c1;"
        LOG.append("chunk:fail")
        raise Boom("stream")

    @app.get("/y/stream_err")
    def stream_err(da: A):
        LOG.append("handler")
        return StreamingResponse(chunks_then_fail(), media_type="text/plain")

    # A file.
    @app.get("/y/file_req")
    def file_req(da: A):
        LOG.append("handler")
        return FileResponse(FILE_PATH, media_type="text/plain")

    @app.get("/y/file_fn")
    def file_fn(da: AF):
        LOG.append("handler")
        return FileResponse(FILE_PATH, media_type="text/plain")

    # The same dependency in both scopes is two uses of it.
    @app.get("/y/two_scopes")
    def two_scopes(dr: A, df: AF):
        LOG.append("handler")
        return {"r": dr, "f": df}

    # An exit raises and the ones outside it still run and see the new exception.
    @app.get("/y/boom_fn_chain")
    def boom_fn_chain(
        do: Annotated[str, Depends(observe, scope="function")],
        di: Annotated[str, Depends(ok_boom, scope="function")],
    ):
        LOG.append("handler")
        return {"ok": True}


FILE_PATH = os.path.join(tempfile.mkdtemp(), "golden.txt")
with open(FILE_PATH, "w") as _fh:
    _fh.write("file-content")

requests: list[dict[str, Any]] = []


def case(url: str) -> None:
    requests.append({"method": "GET", "url": url})


def plan_requests() -> None:
    for path in (
        "basic", "fn_scope", "both", "chain", "chain_fn", "siblings", "plain_mix", "cache", "nocache", "decorator",
    ):
        case(f"/y/{path}")
    case("/y/err_http")
    case("/y/err_boom")
    case("/y/err_422?v=1")
    case("/y/err_422?v=x")
    case("/y/err_422")
    case("/y/err_dep_fails")
    case("/y/err_dep_422?q=1")
    case("/y/err_dep_422?q=x")
    case("/y/err_response")
    case("/y/err_response_fn")
    for path in (
        "replace_http", "replace_plain", "replace_chain", "replace_ok_fn", "replace_ok_req", "boom_ok_fn",
        "boom_ok_req", "swallow_boom", "swallow_http", "bg", "bg_fail", "bg_err", "stream_req", "stream_fn",
    ):
        case(f"/y/{path}")
    for path in ("stream_err", "file_req", "file_fn", "two_scopes", "boom_fn_chain"):
        case(f"/y/{path}")
    requests.append({"method": "GET", "url": "/y/basic", "send_fails": True})
    requests.append({"method": "GET", "url": "/y/fn_scope", "send_fails": True})
    requests.append({"method": "GET", "url": "/y/bg", "send_fails": True})


class SendLogger:
    """Logs "send" when the response starts, whoever sends it (a route, a handler for an
    exception, the server-error layer)."""

    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        async def snd(message):
            if message["type"] == "http.response.start":
                LOG.append("send")
            await send(message)

        await self.app(scope, receive, snd)


def run_send_fails(app: FastAPI, r: dict[str, Any]) -> dict[str, Any]:
    """The client is gone: sending the body fails (what the server sees as a closed
    connection). Called as an ASGI app, without TestClient."""
    LOG.clear()
    sent: list[dict[str, Any]] = []

    async def receive():
        return {"type": "http.request", "body": b"", "more_body": False}

    async def send(message):
        if message["type"] == "http.response.start":
            LOG.append("send")
            sent.append(message)
            return
        raise OSError("client disconnected")

    scope = {
        "type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": r["method"],
        "path": r["url"], "raw_path": r["url"].encode(), "query_string": b"", "root_path": "",
        "scheme": "http", "headers": [], "client": ("testclient", 50000), "server": ("testserver", 80),
    }
    error = ""
    try:
        asyncio.run(app(scope, receive, send))
    except BaseException as e:  # noqa: BLE001
        error = type(e).__name__
    return {
        "method": r["method"], "url": r["url"], "send_fails": True,
        "status": sent[0]["status"] if sent else 0, "headers": [], "body": "", "log": list(LOG), "error": error,
    }


def run(client: TestClient, r: dict[str, Any], app: FastAPI | None = None) -> dict[str, Any]:
    if r.get("send_fails"):
        return run_send_fails(app, r)
    LOG.clear()
    resp = client.request(r["method"], r["url"])
    headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        headers.append([k, v.decode("latin-1")])
    return {
        "method": r["method"],
        "url": r["url"],
        "status": resp.status_code,
        "headers": headers,
        "body": resp.content.decode("utf-8"),
        "log": list(LOG),
    }


def main(out_path: str) -> None:
    app = FastAPI()
    build(app)
    plan_requests()
    client = TestClient(SendLogger(app), raise_server_exceptions=False, follow_redirects=False)
    results = [run(client, r, app) for r in requests]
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
    main(sys.argv[1] if len(sys.argv) > 1 else "cleanup_golden.json.gz")
