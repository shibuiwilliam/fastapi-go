#!/usr/bin/env python3
"""Generate core/testdata/di_lifespan_golden.json: what real FastAPI does with lifespan
dependencies, dependency overrides and security scopes.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_di_lifespan_golden.py ../../core/testdata/di_lifespan_golden.json

The scenarios are the apps of FastAPI's own tests, so that the expectations come from the
reference implementation and not from this repository:

  lifespan_nested          tests/test_dependency_lifespan.py::test_nested_lifespan_dependencies
  lifespan_router          ...::test_including_fastapi_router_initializes_lifespan_dependency_once
  lifespan_failure_order   ...::test_startup_failure_unwinds_without_requests (with a route)
  lifespan_failure_chain   the same with a dependency that needs the one that opened
  lifespan_overrides       ...::test_overrides_are_resolved_at_startup
  lifespan_requires        ...::test_lifespan_dependency_requires_active_lifespan
  lifespan_order           the order of the exit stack of nested lifespan dependencies
  dep_overrides            tests/test_dependency_overrides.py (every case)
  sec_overrides            tests/test_dependency_security_overrides.py
  testing_dependencies     docs_src/dependency_testing/tutorial001.py
  scopes_once              tests/test_security_scopes.py
  scopes_sub               tests/test_security_scopes_sub_dependency.py
  scopes_dont_propagate    tests/test_security_scopes_dont_propagate.py

Each scenario is a list of steps replayed with Starlette's TestClient: "startup" and
"shutdown" enter and leave the client as a context manager (the lifespan), "get" sends a
request (with the named dependency_overrides set for that request only). Every step
records the status, the body (JSON when it is JSON) and the EVENTS the dependencies and
lifespans logged during the step, in order.

The Go test (di_lifespan_golden_test.go) builds the same apps with typed providers and
compares status, body and events. Startup of independent lifespan dependencies is
concurrent in FastAPI Go, so for those scenarios it compares what is deterministic: the
set of events and the order of a dependency before the one that needs it; the shutdown
order is the same as FastAPI's.
"""
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import APIRouter, Depends, FastAPI, Security  # noqa: E402
from fastapi.security import SecurityScopes  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

EVENTS: list[str] = []


def ev(s: str) -> None:
    EVENTS.append(s)


def take() -> list[str]:
    out = list(EVENTS)
    EVENTS.clear()
    return out


# ---- lifespan -----------------------------------------------------------------


def app_lifespan_nested() -> FastAPI:
    app = FastAPI()
    router = APIRouter()

    def connection():
        ev("open db")
        yield {"count": 0}
        ev("close db")

    Connection = Annotated[dict, Depends(connection, scope="lifespan")]

    def count(value: int, conn: Connection):
        conn["count"] += value
        return conn["count"]

    @router.get("/{value}")
    def read_count(total: Annotated[int, Depends(count)]):
        return total

    v1 = APIRouter()
    v1.include_router(router, prefix="/a")
    v1.include_router(router, prefix="/b")
    api = APIRouter()
    api.include_router(v1, prefix="/v1")
    app.include_router(api, prefix="/api")
    return app


def app_lifespan_router() -> FastAPI:
    from contextlib import asynccontextmanager

    @asynccontextmanager
    async def lifespan(app: FastAPI):
        ev("child startup")
        yield
        ev("child shutdown")

    def resource():
        ev("open")
        yield "ready"
        ev("close")

    child = FastAPI(lifespan=lifespan)

    @child.get("/")
    def read(value: Annotated[str, Depends(resource, scope="lifespan")]):
        return value

    parent = FastAPI()
    parent.include_router(
        child.router, dependencies=[Depends(resource, scope="lifespan")]
    )
    return parent


def app_lifespan_failure_order() -> FastAPI:
    async def resource():
        ev("open")
        try:
            yield
        finally:
            ev("closed")

    def prepare():
        ev("include")

    def fail():
        raise RuntimeError("startup failed")

    app = FastAPI(dependencies=[Depends(resource, scope="lifespan")])
    router = APIRouter(dependencies=[Depends(fail, scope="lifespan")])
    parent = APIRouter()

    @router.get("/")
    def read():
        return "ok"

    parent.include_router(router, dependencies=[Depends(prepare, scope="lifespan")])
    app.include_router(parent)
    return app


def app_lifespan_failure_chain() -> FastAPI:
    async def resource():
        ev("open")
        try:
            yield "r"
        finally:
            ev("closed")

    def fail(r: Annotated[str, Depends(resource, scope="lifespan")]):
        ev("fail")
        raise RuntimeError("startup failed")

    app = FastAPI()

    @app.get("/")
    def read(v: Annotated[None, Depends(fail, scope="lifespan")]):
        return "ok"

    return app


def app_lifespan_overrides() -> tuple[FastAPI, dict[str, Any]]:
    def unused():
        ev("original dependency ran")  # pragma: no cover

    def parent(value: Annotated[str, Depends(unused, scope="lifespan")]):
        return value  # pragma: no cover

    def resource():
        ev("overridden resource ran")  # pragma: no cover

    async def replacement():
        ev("override")
        return "value"

    def override(value: Annotated[str, Depends(resource, scope="lifespan")]):
        return value

    app = FastAPI()
    app.dependency_overrides[parent] = override
    app.dependency_overrides[resource] = replacement

    @app.get("/")
    def read(value: Annotated[str, Depends(parent)]):
        return value

    return app, {}


def app_lifespan_requires() -> FastAPI:
    app = FastAPI()
    child = FastAPI()

    def value():
        ev("build")
        return "value"

    @app.get("/")
    @child.get("/")
    def read(v: Annotated[str, Depends(value, scope="lifespan")]):
        return v

    app.mount("/child", child)
    return app


def app_lifespan_order() -> FastAPI:
    def a():
        ev("open A")
        yield "A"
        ev("close A")

    def b(x: Annotated[str, Depends(a, scope="lifespan")]):
        ev("open B")
        yield "B"
        ev("close B")

    def c():
        ev("open C")
        yield "C"
        ev("close C")

    def d(
        y: Annotated[str, Depends(c, scope="lifespan")],
        x: Annotated[str, Depends(b, scope="lifespan")],
    ):
        ev("open D")
        yield "D"
        ev("close D")

    app = FastAPI()

    @app.get("/x")
    def read(v: Annotated[str, Depends(d, scope="lifespan")]):
        return v

    return app


# ---- overrides ----------------------------------------------------------------


def app_dep_overrides() -> tuple[FastAPI, dict[str, dict[Any, Any]]]:
    app = FastAPI()
    router = APIRouter()

    async def common_parameters(q: str, skip: int = 0, limit: int = 100):
        return {"q": q, "skip": skip, "limit": limit}

    @app.get("/main-depends/")
    async def main_depends(commons: dict = Depends(common_parameters)):
        return {"in": "main-depends", "params": commons}

    @app.get("/decorator-depends/", dependencies=[Depends(common_parameters)])
    async def decorator_depends():
        return {"in": "decorator-depends"}

    @router.get("/router-depends/")
    async def router_depends(commons: dict = Depends(common_parameters)):
        return {"in": "router-depends", "params": commons}

    @router.get("/router-decorator-depends/", dependencies=[Depends(common_parameters)])
    async def router_decorator_depends():
        return {"in": "router-decorator-depends"}

    app.include_router(router)

    async def overrider_dependency_simple(q: str | None = None):
        return {"q": q, "skip": 5, "limit": 10}

    async def overrider_sub_dependency(k: str):
        return {"k": k}

    async def overrider_dependency_with_sub(
        msg: dict = Depends(overrider_sub_dependency),
    ):
        return msg

    return app, {
        "simple": {common_parameters: overrider_dependency_simple},
        "with_sub": {common_parameters: overrider_dependency_with_sub},
    }


def app_sec_overrides() -> tuple[FastAPI, dict[str, dict[Any, Any]]]:
    app = FastAPI()

    def get_user(required_scopes: SecurityScopes):
        return "john", required_scopes.scopes

    def get_user_override(required_scopes: SecurityScopes):
        return "alice", required_scopes.scopes

    def get_data():
        return [1, 2, 3]

    def get_data_override():
        return [3, 4, 5]

    @app.get("/user")
    def read_user(
        user_data: tuple[str, list[str]] = Security(get_user, scopes=["foo", "bar"]),
        data: list[int] = Depends(get_data),
    ):
        return {"user": user_data[0], "scopes": user_data[1], "data": data}

    return app, {
        "data": {get_data: get_data_override},
        "security": {get_user: get_user_override},
    }


def app_testing_dependencies() -> tuple[FastAPI, dict[str, dict[Any, Any]]]:
    app = FastAPI()

    async def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100):
        return {"q": q, "skip": skip, "limit": limit}

    @app.get("/items/")
    async def read_items(commons: Annotated[dict, Depends(common_parameters)]):
        return {"message": "Hello Items!", "params": commons}

    @app.get("/users/")
    async def read_users(commons: Annotated[dict, Depends(common_parameters)]):
        return {"message": "Hello Users!", "params": commons}

    async def override_dependency(q: str | None = None):
        return {"q": q, "skip": 5, "limit": 10}

    return app, {"override": {common_parameters: override_dependency}}


# ---- security scopes ----------------------------------------------------------


def app_scopes_once() -> FastAPI:
    def get_db():
        ev("get_db")
        return "db"

    def get_user(db: Annotated[str, Depends(get_db)]):
        ev("get_user")
        return "user"

    app = FastAPI()

    @app.get("/")
    def endpoint(
        db: Annotated[str, Depends(get_db)],
        user: Annotated[str, Security(get_user, scopes=["read"])],
    ):
        return {"db": db}

    return app


def app_scopes_sub() -> FastAPI:
    counts = {"db": 0, "cur": 0, "me": 0, "items": 0}

    def get_db_session():
        counts["db"] += 1
        ev("get_db_session")
        return f"db_session_{counts['db']}"

    def get_current_user(
        security_scopes: SecurityScopes,
        db_session: Annotated[str, Depends(get_db_session)],
    ):
        counts["cur"] += 1
        ev("get_current_user")
        return {
            "user": f"user_{counts['cur']}",
            "scopes": security_scopes.scopes,
            "db_session": db_session,
        }

    def get_user_me(
        current_user: Annotated[dict, Security(get_current_user, scopes=["me"])],
    ):
        counts["me"] += 1
        ev("get_user_me")
        return {"user_me": f"user_me_{counts['me']}", "current_user": current_user}

    def get_user_items(user_me: Annotated[dict, Depends(get_user_me)]):
        counts["items"] += 1
        ev("get_user_items")
        return {"user_items": f"user_items_{counts['items']}", "user_me": user_me}

    app = FastAPI()

    @app.get("/")
    def path_operation(
        user_me: Annotated[dict, Depends(get_user_me)],
        user_items: Annotated[dict, Security(get_user_items, scopes=["items"])],
    ):
        return {"user_me": user_me, "user_items": user_items}

    return app


def app_scopes_dont_propagate() -> FastAPI:
    async def security1(scopes: SecurityScopes):
        return scopes.scopes

    async def security2(scopes: SecurityScopes):
        return scopes.scopes

    async def dep3(
        dep1: Annotated[list[str], Security(security1, scopes=["scope1"])],
        dep2: Annotated[list[str], Security(security2, scopes=["scope2"])],
    ):
        return {"dep1": dep1, "dep2": dep2}

    app = FastAPI()

    @app.get("/scopes")
    def get_scopes(dep3: Annotated[dict[str, Any], Security(dep3, scopes=["scope3"])]):
        return dep3

    return app


# ---- running ------------------------------------------------------------------


def body_of(resp) -> Any:
    try:
        return resp.json()
    except ValueError:
        return resp.text


def replay(app: FastAPI, overrides: dict[str, dict[Any, Any]], steps: list[dict[str, Any]]) -> list[dict[str, Any]]:
    client = TestClient(app, raise_server_exceptions=False, follow_redirects=False)
    out: list[dict[str, Any]] = []
    entered = False
    base = dict(app.dependency_overrides)
    for step in steps:
        rec: dict[str, Any] = {"op": step["op"]}
        if step["op"] == "startup":
            take()
            try:
                client.__enter__()
                entered = True
            except Exception as exc:  # noqa: BLE001
                rec["error"] = f"{type(exc).__name__}: {exc}"
                try:
                    client.__exit__(None, None, None)
                except Exception:  # noqa: BLE001
                    pass
        elif step["op"] == "shutdown":
            take()
            if entered:
                client.__exit__(None, None, None)
                entered = False
        else:
            rec["url"] = step["url"]
            rec["overrides"] = step.get("overrides")
            if step.get("overrides"):
                app.dependency_overrides = dict(overrides[step["overrides"]])
            take()
            try:
                resp = client.get(step["url"])
            finally:
                app.dependency_overrides = dict(base)
            rec["status"] = resp.status_code
            rec["body"] = body_of(resp)
        rec["events"] = take()
        out.append(rec)
    return out


def get(url: str, overrides: str | None = None) -> dict[str, Any]:
    return {"op": "get", "url": url, "overrides": overrides}


START = {"op": "startup"}
STOP = {"op": "shutdown"}


def scenarios() -> list[dict[str, Any]]:
    out: list[dict[str, Any]] = []

    def add(name: str, app: FastAPI, steps: list[dict[str, Any]], overrides: dict[str, dict[Any, Any]] | None = None) -> None:
        out.append({"name": name, "steps": replay(app, overrides or {}, steps)})

    add(
        "lifespan_nested",
        app_lifespan_nested(),
        [START, get("/api/v1/a/2"), get("/api/v1/b/3"), get("/api/v1/a/1"), STOP],
    )
    add("lifespan_router", app_lifespan_router(), [START, get("/"), STOP])
    add("lifespan_failure_order", app_lifespan_failure_order(), [START, STOP])
    add("lifespan_failure_chain", app_lifespan_failure_chain(), [START, STOP])
    app, ov = app_lifespan_overrides()
    add("lifespan_overrides", app, [START, get("/"), STOP], ov)
    add(
        "lifespan_requires",
        app_lifespan_requires(),
        [get("/"), START, get("/"), get("/child/"), STOP, get("/")],
    )
    add("lifespan_order", app_lifespan_order(), [START, get("/x"), STOP])

    app, ov = app_dep_overrides()
    steps = []
    for name in (None, "simple", "with_sub"):
        for route in ("main-depends", "decorator-depends", "router-depends", "router-decorator-depends"):
            for q in ("", "?q=foo", "?q=foo&skip=100&limit=200", "?k=bar"):
                steps.append(get(f"/{route}/{q}", name))
    add("dep_overrides", app, steps, ov)

    app, ov = app_sec_overrides()
    add("sec_overrides", app, [get("/user"), get("/user", "data"), get("/user", "security")], ov)

    app, ov = app_testing_dependencies()
    steps = []
    for name in ("override", None):
        for url in ("/items/", "/items/?q=foo", "/items/?q=foo&skip=100&limit=200", "/users/", "/users/?q=foo", "/users/?q=foo&skip=100&limit=200"):
            steps.append(get(url, name))
    add("testing_dependencies", app, steps, ov)

    add("scopes_once", app_scopes_once(), [get("/")])
    add("scopes_sub", app_scopes_sub(), [get("/")])
    add("scopes_dont_propagate", app_scopes_dont_propagate(), [get("/scopes")])
    return out


def main(out_path: str) -> None:
    import fastapi

    doc = {"fastapi": fastapi.__version__, "scenarios": scenarios()}
    with open(out_path, "w", encoding="utf-8") as fh:
        json.dump(doc, fh, ensure_ascii=False, indent=1)
        fh.write("\n")
    print(f"{len(doc['scenarios'])} scenarios -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1])
