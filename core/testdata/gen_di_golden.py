#!/usr/bin/env python3
"""Generate core/testdata/di_golden.json.gz: what real FastAPI does with dependencies.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_di_golden.py ../../core/testdata/di_golden.json.gz

It builds two FastAPI 0.168.4 apps (one with app-level dependencies) whose endpoints use
dependencies in every way of docs_src/dependencies (function and class dependencies,
sub-dependencies, `dependencies=[...]`, use_cache, Security scopes, injected Request /
Response / BackgroundTasks, dependencies with body, header, path and cookie parameters),
plus the cases that pin FastAPI's solver: parameter errors of a shared dependency are
reported for every use, a dependency with errors is not called while its siblings are,
an exception of a dependency stops the request at once, the body is read before any
dependency runs, `use_cache=False` fills the cache only when the key is free, and
dependency_overrides. Requests are replayed with Starlette's TestClient. For each request
it records the status, every header except date and server (in order), the body and the
LOG: the names of the dependencies that ran (and of the background tasks), in order.

The Go test (di_golden_test.go) registers the same endpoints, by path, with typed
providers and compares status, headers, body and log.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
from __future__ import annotations

import base64
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import (  # noqa: E402
    APIRouter,
    BackgroundTasks,
    Cookie,
    Depends,
    FastAPI,
    Header,
    HTTPException,
    Request,
    Response,
    Security,
)
from fastapi.security import SecurityScopes  # noqa: E402
from pydantic import BaseModel  # noqa: E402
from starlette.requests import HTTPConnection  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

LOG: list[str] = []


class Item(BaseModel):
    name: str
    price: float


class Other(BaseModel):
    n: int


# ---- dependencies ------------------------------------------------------------


def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100):
    LOG.append("common")
    return {"q": q, "skip": skip, "limit": limit}


class CommonQueryParams:
    def __init__(self, q: str | None = None, skip: int = 0, limit: int = 100):
        LOG.append("class")
        self.q = q
        self.skip = skip
        self.limit = limit


def query_extractor(q: str | None = None):
    LOG.append("query_extractor")
    return q


def query_or_cookie_extractor(
    q: Annotated[str | None, Depends(query_extractor)],
    last_query: Annotated[str | None, Cookie()] = None,
):
    LOG.append("query_or_cookie")
    if not q:
        return last_query
    return q


def verify_token(x_token: Annotated[str, Header()]):
    LOG.append("verify_token")
    if x_token != "fake-super-secret-token":
        raise HTTPException(status_code=400, detail="X-Token header invalid")


def verify_key(x_key: Annotated[str, Header()]):
    LOG.append("verify_key")
    if x_key != "fake-super-secret-key":
        raise HTTPException(status_code=400, detail="X-Key header invalid")
    return x_key


def counter():
    LOG.append("counter")
    return len(LOG)


def dep_a():
    LOG.append("a")
    return "A"


def dep_b(a: Annotated[str, Depends(dep_a)]):
    LOG.append("b")
    return a + "B"


def dep_c():
    LOG.append("c")
    return "C"


def l3(q3: int):
    LOG.append("l3")
    return q3


def l2(q2: int, v: Annotated[int, Depends(l3)]):
    LOG.append("l2")
    return q2 + v


def l1(q1: int, v: Annotated[int, Depends(l2)]):
    LOG.append("l1")
    return q1 + v


def need_x(x: int):
    LOG.append("need_x")
    return x


def outer(v: Annotated[int, Depends(need_x)], y: int):
    LOG.append("outer")
    return v + y


def plain_ok():
    LOG.append("plain_ok")
    return 1


def plain_ok2():
    LOG.append("plain_ok2")
    return 2


def raise_404():
    LOG.append("raise_404")
    raise HTTPException(status_code=404, detail="dep not found", headers={"X-Dep": "yes"})


def raise_401():
    LOG.append("raise_401")
    raise HTTPException(status_code=401, detail="unauthorized")


def sub_raises(a: Annotated[int, Depends(raise_404)]):
    LOG.append("sub_raises")
    return a


def boom():
    LOG.append("boom")
    raise RuntimeError("boom")


def dep_body(item: Item):
    LOG.append("dep_body")
    return item.name


def dep_path(pid: int):
    LOG.append("dep_path")
    return pid * 2


def dep_cookie(session: Annotated[str | None, Cookie()] = None):
    LOG.append("dep_cookie")
    return session


def dep_special(request: Request, response: Response, background_tasks: BackgroundTasks):
    LOG.append("dep_special")
    response.headers["x-from-dep"] = "1"
    response.status_code = 202
    background_tasks.add_task(LOG.append, "bg-dep")
    return request.url.path


def dep_special2(response: Response, background_tasks: BackgroundTasks):
    LOG.append("dep_special2")
    response.headers["x-from-dep2"] = "2"
    background_tasks.add_task(LOG.append, "bg-dep2")
    return "two"


def dep_conn(conn: HTTPConnection):
    LOG.append("dep_conn")
    return conn.url.path


def sc2(sc: SecurityScopes):
    LOG.append("sc2")
    return list(sc.scopes)


def sc1(sc: SecurityScopes, l2v: Annotated[list, Security(sc2, scopes=["b"])]):
    LOG.append("sc1")
    return {"own": list(sc.scopes), "l2": l2v, "scope_str": sc.scope_str}


def const():
    return "const"


class Svc:
    def __init__(self, c: Annotated[dict, Depends(common_parameters)], flag: bool = False):
        LOG.append("svc")
        if flag:
            raise HTTPException(status_code=409, detail="svc conflict")
        self.c = c


# ---- overrides ---------------------------------------------------------------


def ov_common(q: str | None = None, skip: int = 5, limit: int = 7):
    LOG.append("ov_common")
    return {"q": q, "skip": skip, "limit": limit}


def ov_query_extractor(q2: str | None = None):
    LOG.append("ov_query_extractor")
    return q2


def ov_noop():
    LOG.append("ov_noop")


def ov_sc2(sc: SecurityScopes):
    LOG.append("ov_sc2")
    return ["ov"] + list(sc.scopes)


def ov_a(c: Annotated[str, Depends(dep_c)]):
    LOG.append("ov_a")
    return "ov-" + c


def ov_counter():
    LOG.append("ov_counter")
    return 100 + len(LOG)


def ov_need_x(x: int = 9):
    LOG.append("ov_need_x")
    return x


OVERRIDES: dict[str, dict[Any, Any]] = {
    "common": {common_parameters: ov_common},
    "sub": {query_extractor: ov_query_extractor},
    "deco": {verify_token: ov_noop},
    "scopes": {sc2: ov_sc2},
    "with_dep": {dep_a: ov_a},
    "counter": {counter: ov_counter},
    "need_x": {need_x: ov_need_x},
}

# ---- the apps ---------------------------------------------------------------


def app_level():
    LOG.append("app")


def router_level():
    LOG.append("router")


def include_level():
    LOG.append("include")


def route_level():
    LOG.append("route")


def build(app: FastAPI) -> None:
    @app.get("/d/items")
    def read_items(commons: Annotated[dict, Depends(common_parameters)]):
        return commons

    @app.get("/d/users")
    def read_users(commons: Annotated[dict, Depends(common_parameters)]):
        return commons

    @app.get("/d/class")
    def read_class(commons: Annotated[CommonQueryParams, Depends()]):
        return {"q": commons.q, "skip": commons.skip, "limit": commons.limit}

    @app.get("/d/sub")
    def read_query(query_or_default: Annotated[str | None, Depends(query_or_cookie_extractor)]):
        return {"q_or_cookie": query_or_default}

    @app.get("/d/deco", dependencies=[Depends(verify_token), Depends(verify_key)])
    def read_deco():
        return [{"item": "Foo"}, {"item": "Bar"}]

    # ---- the cache
    @app.get("/d/cache")
    def cache(a: Annotated[int, Depends(counter)], b: Annotated[int, Depends(counter)]):
        return {"a": a, "b": b}

    @app.get("/d/nocache1")
    def nocache1(
        a: Annotated[int, Depends(counter)],
        b: Annotated[int, Depends(counter, use_cache=False)],
        c: Annotated[int, Depends(counter)],
    ):
        return {"a": a, "b": b, "c": c}

    @app.get("/d/nocache2")
    def nocache2(
        b: Annotated[int, Depends(counter, use_cache=False)],
        a: Annotated[int, Depends(counter)],
        c: Annotated[int, Depends(counter)],
    ):
        return {"a": a, "b": b, "c": c}

    @app.get("/d/shared")
    def shared(a: Annotated[str, Depends(dep_a)], b: Annotated[str, Depends(dep_b)]):
        return {"a": a, "b": b}

    @app.get("/d/shared_rev")
    def shared_rev(b: Annotated[str, Depends(dep_b)], a: Annotated[str, Depends(dep_a)]):
        return {"a": a, "b": b}

    @app.get("/d/deco_cache", dependencies=[Depends(counter)])
    def deco_cache(a: Annotated[int, Depends(counter)]):
        return {"a": a}

    # ---- levels and errors
    @app.get("/d/levels")
    def levels(q0: int, v: Annotated[int, Depends(l1)]):
        return {"sum": q0 + v}

    @app.get("/d/dup")
    def dup(a: Annotated[int, Depends(need_x)], b: Annotated[int, Depends(need_x)]):
        return {"a": a, "b": b}

    @app.get("/d/dup_deep")
    def dup_deep(a: Annotated[int, Depends(need_x)], o: Annotated[int, Depends(outer)]):
        return {"a": a, "o": o}

    @app.get("/d/sibling")
    def sibling(a: Annotated[int, Depends(need_x)], b: Annotated[int, Depends(plain_ok)]):
        return {"a": a, "b": b}

    @app.get("/d/err_http")
    def err_http(
        a: Annotated[int, Depends(plain_ok)],
        b: Annotated[int, Depends(raise_404)],
        c: Annotated[int, Depends(plain_ok2)],
    ):
        return {"a": a, "b": b, "c": c}

    @app.get("/d/err_after_422")
    def err_after_422(x: Annotated[int, Depends(need_x)], b: Annotated[int, Depends(raise_404)]):
        return {"x": x, "b": b}

    @app.get("/d/err_before_422")
    def err_before_422(b: Annotated[int, Depends(raise_404)], x: Annotated[int, Depends(need_x)]):
        return {"x": x, "b": b}

    @app.get("/d/err_sub")
    def err_sub(s: Annotated[int, Depends(sub_raises)]):
        return {"s": s}

    @app.get("/d/err_boom")
    def err_boom(a: Annotated[int, Depends(plain_ok)], b: Annotated[None, Depends(boom)]):
        return {"a": a}

    @app.get("/d/err_deco", dependencies=[Depends(raise_404)])
    def err_deco(x: int):
        return {"x": x}

    # ---- parameters in dependencies
    @app.post("/d/body_dep")
    def body_dep(name: Annotated[str, Depends(dep_body)], other: Other):
        return {"name": name, "n": other.n}

    @app.post("/d/body_only")
    def body_only(name: Annotated[str, Depends(dep_body)]):
        return {"name": name}

    @app.post("/d/body_before", dependencies=[Depends(raise_401)])
    def body_before(item: Item):
        return item

    @app.get("/d/path/{pid}")
    def path_dep(pid: int, v: Annotated[int, Depends(dep_path)]):
        return {"pid": pid, "v": v}

    @app.get("/d/cookie")
    def cookie_dep(c: Annotated[str | None, Depends(dep_cookie)], q: str = "x"):
        return {"c": c, "q": q}

    # ---- injected values
    @app.get("/d/special")
    def special(
        p: Annotated[str, Depends(dep_special)],
        p2: Annotated[str, Depends(dep_special2)],
        request: Request,
        response: Response,
        background_tasks: BackgroundTasks,
    ):
        response.headers["x-from-handler"] = "1"
        background_tasks.add_task(LOG.append, "bg-handler")
        return {"path": p, "two": p2, "handler_path": request.url.path}

    @app.get("/d/conn")
    def conn(p: Annotated[str, Depends(dep_conn)]):
        return {"path": p}

    # ---- security scopes
    @app.get("/d/scopes")
    def scopes(l1v: Annotated[dict, Security(sc1, scopes=["a"])]):
        return l1v

    @app.get("/d/scopes_multi")
    def scopes_multi(
        x: Annotated[list, Security(sc2, scopes=["x"])],
        y: Annotated[list, Security(sc2, scopes=["y"])],
        z: Annotated[list, Security(sc2, scopes=["x"])],
    ):
        return {"x": x, "y": y, "z": z}

    @app.get("/d/scopes_none")
    def scopes_none(a: Annotated[list, Depends(sc2)]):
        return {"a": a}

    @app.get("/d/scopes_dec", dependencies=[Security(sc2, scopes=["d"])])
    def scopes_dec():
        return {"ok": True}

    @app.get("/d/scopes_twice")
    def scopes_twice(
        a: Annotated[list, Security(sc2, scopes=["a", "b"])],
        b: Annotated[list, Security(sc2, scopes=["b", "a"])],
    ):
        return {"a": a, "b": b}

    # ---- misc
    @app.get("/d/const")
    def read_const(c: Annotated[str, Depends(const)]):
        return {"c": c}

    @app.get("/d/svc")
    def read_svc(s: Annotated[Svc, Depends()]):
        return {"c": s.c}


def build_global(gapp: FastAPI) -> None:
    r = APIRouter(prefix="/r", dependencies=[Depends(router_level)])

    @r.get("/x", dependencies=[Depends(route_level)])
    def rx():
        return {"ok": True}

    gapp.include_router(r, dependencies=[Depends(include_level)])

    @gapp.get("/plain")
    def plain():
        return {"ok": True}


# ---- the requests ------------------------------------------------------------

requests: list[dict[str, Any]] = []


def case(
    method: str,
    url: str,
    *,
    app: str = "main",
    json_body: Any = None,
    raw: bytes | None = None,
    headers: dict[str, str] | None = None,
    overrides: str | None = None,
) -> None:
    requests.append(
        {
            "method": method,
            "url": url,
            "app": app,
            "json": json_body,
            "raw": raw,
            "headers": headers or {},
            "overrides": overrides,
        }
    )


def plan_requests() -> None:
    # function dependencies (tutorial001)
    case("GET", "/d/items")
    case("GET", "/d/items?q=foo&skip=1&limit=2")
    case("GET", "/d/items?skip=abc&limit=x")
    case("GET", "/d/users?q=bar")

    # class dependencies (tutorial002)
    case("GET", "/d/class")
    case("GET", "/d/class?q=z&skip=3&limit=4")
    case("GET", "/d/class?skip=x")
    case("GET", "/d/svc")
    case("GET", "/d/svc?q=1&flag=true")
    case("GET", "/d/svc?flag=maybe")

    # sub-dependencies (tutorial005)
    case("GET", "/d/sub")
    case("GET", "/d/sub?q=query")
    case("GET", "/d/sub", headers={"cookie": "last_query=cookie-value"})
    case("GET", "/d/sub?q=query", headers={"cookie": "last_query=cookie-value"})

    # dependencies=[...] in the decorator (tutorial006)
    case("GET", "/d/deco")
    case("GET", "/d/deco", headers={"x-token": "fake-super-secret-token"})
    case("GET", "/d/deco", headers={"x-token": "bad", "x-key": "fake-super-secret-key"})
    case("GET", "/d/deco", headers={"x-token": "fake-super-secret-token", "x-key": "bad"})
    case("GET", "/d/deco", headers={"x-token": "fake-super-secret-token", "x-key": "fake-super-secret-key"})

    # the cache
    case("GET", "/d/cache")
    case("GET", "/d/nocache1")
    case("GET", "/d/nocache2")
    case("GET", "/d/shared")
    case("GET", "/d/shared_rev")
    case("GET", "/d/deco_cache")

    # three levels, errors of every use
    case("GET", "/d/levels")
    case("GET", "/d/levels?q0=1&q1=2&q2=3&q3=4")
    case("GET", "/d/levels?q0=1&q1=2&q2=x&q3=4")
    case("GET", "/d/levels?q0=a&q3=b")
    case("GET", "/d/dup")
    case("GET", "/d/dup?x=1")
    case("GET", "/d/dup?x=a")
    case("GET", "/d/dup_deep")
    case("GET", "/d/dup_deep?x=1")
    case("GET", "/d/dup_deep?x=1&y=2")
    case("GET", "/d/dup_deep?y=2")
    case("GET", "/d/sibling")
    case("GET", "/d/sibling?x=3")

    # an exception of a dependency stops the request
    case("GET", "/d/err_http")
    case("GET", "/d/err_after_422")
    case("GET", "/d/err_after_422?x=1")
    case("GET", "/d/err_before_422")
    case("GET", "/d/err_sub")
    case("GET", "/d/err_boom")
    case("GET", "/d/err_deco")
    case("GET", "/d/err_deco?x=1")

    # body, path and cookie parameters of dependencies
    case("POST", "/d/body_dep", json_body={"item": {"name": "a", "price": 1.5}, "other": {"n": 3}})
    case("POST", "/d/body_dep", json_body={"item": {"name": "a"}, "other": {"n": "x"}})
    case("POST", "/d/body_dep", json_body={})
    case("POST", "/d/body_dep")
    case("POST", "/d/body_only", json_body={"name": "a", "price": 2})
    case("POST", "/d/body_only", json_body={"name": 1})
    case("POST", "/d/body_only", json_body={"item": {"name": "a", "price": 2}})
    case("POST", "/d/body_only")
    case("POST", "/d/body_before", json_body={"name": "a", "price": 2})
    case("POST", "/d/body_before", raw=b"{not json", headers={"content-type": "application/json"})
    case("POST", "/d/body_before", raw=b"\xc3\x28", headers={"content-type": "application/json"})
    case("GET", "/d/path/3")
    case("GET", "/d/path/x")
    case("GET", "/d/cookie")
    case("GET", "/d/cookie?q=y", headers={"cookie": "session=abc"})

    # injected values
    case("GET", "/d/special")
    case("GET", "/d/conn")

    # security scopes
    case("GET", "/d/scopes")
    case("GET", "/d/scopes_multi")
    case("GET", "/d/scopes_none")
    case("GET", "/d/scopes_dec")
    case("GET", "/d/scopes_twice")

    case("GET", "/d/const")

    # dependency_overrides
    case("GET", "/d/items", overrides="common")
    case("GET", "/d/items?q=a&skip=2&limit=3", overrides="common")
    case("GET", "/d/class?skip=x", overrides="common")
    case("GET", "/d/svc?q=1", overrides="common")
    case("GET", "/d/sub?q=ignored&q2=used", overrides="sub")
    case("GET", "/d/sub?q=ignored", overrides="sub")
    case("GET", "/d/deco", overrides="deco")
    case("GET", "/d/deco", headers={"x-key": "fake-super-secret-key"}, overrides="deco")
    case("GET", "/d/scopes", overrides="scopes")
    case("GET", "/d/scopes_multi", overrides="scopes")
    case("GET", "/d/shared", overrides="with_dep")
    case("GET", "/d/shared_rev", overrides="with_dep")
    case("GET", "/d/cache", overrides="counter")
    case("GET", "/d/nocache1", overrides="counter")
    case("GET", "/d/dup", overrides="need_x")
    case("GET", "/d/dup?x=2", overrides="need_x")
    case("GET", "/d/levels?q0=1&q1=1&q2=1", overrides="need_x")

    # app-level, router-level, include-level and route-level dependencies
    case("GET", "/r/x", app="global")
    case("GET", "/plain", app="global")


def run(clients: dict[str, tuple[FastAPI, TestClient]], r: dict[str, Any]) -> dict[str, Any]:
    app, client = clients[r["app"]]
    kw: dict[str, Any] = {"headers": r["headers"]}
    if r["json"] is not None:
        kw["json"] = r["json"]
    elif r["raw"] is not None:
        kw["content"] = r["raw"]
    if r["overrides"]:
        app.dependency_overrides = dict(OVERRIDES[r["overrides"]])
    LOG.clear()
    try:
        resp = client.request(r["method"], r["url"], **kw)
    finally:
        app.dependency_overrides = {}
    headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        headers.append([k, v.decode("latin-1")])
    out = {
        "method": r["method"],
        "url": r["url"],
        "app": r["app"],
        "overrides": r["overrides"],
        "req_headers": r["headers"],
        "status": resp.status_code,
        "headers": headers,
        "log": list(LOG),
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
    app = FastAPI()
    build(app)
    gapp = FastAPI(dependencies=[Depends(app_level)])
    build_global(gapp)
    plan_requests()
    clients = {
        "main": (app, TestClient(app, raise_server_exceptions=False, follow_redirects=False)),
        "global": (gapp, TestClient(gapp, raise_server_exceptions=False, follow_redirects=False)),
    }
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
    main(sys.argv[1] if len(sys.argv) > 1 else "di_golden.json.gz")
