#!/usr/bin/env python3
"""Generate core/testdata/security_graph_golden.json: what FastAPI puts in `security`.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_security_graph_golden.py ../../core/testdata/security_graph_golden.json

It builds a FastAPI 0.168.4 app whose endpoints reach three security schemes through
dependency trees of every shape that decides the OpenAPI `security` of an operation (plain
and scoped uses, nested scopes, the same scheme reached by several paths, the order of
the schemes, `dependencies=[...]`, `use_cache=False`, scopes given in another order) and
records, from app.openapi(), the `security` of each operation and the securitySchemes
(their order and their JSON text).

The Go test (security_graph_golden_test.go) declares the same dependency trees with typed
providers and compares what depgraph's OpenAPISecurity returns for each route.
"""
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import APIRouter, Depends, FastAPI, Security  # noqa: E402
from fastapi.security import APIKeyHeader, HTTPBearer  # noqa: E402

s1 = HTTPBearer(scheme_name="S1")
s2 = APIKeyHeader(name="X-S2", scheme_name="S2")
s3 = HTTPBearer(scheme_name="S3", description="third", bearerFormat="JWT")


def a_x(t: Annotated[Any, Security(s1, scopes=["x"])]):
    return t


def a_none(t: Annotated[Any, Depends(s1)]):
    return t


def u_inner(t: Annotated[Any, Security(s2, scopes=["i"])]):
    return t


def u_outer(a: Annotated[Any, Security(u_inner, scopes=["o"])]):
    return a


def plain_mid(a: Annotated[Any, Depends(a_x)]):
    return a


def passthrough(a: Annotated[Any, Depends(s1)]):
    return a


def build() -> FastAPI:
    app = FastAPI()

    @app.get("/none")
    def none():
        return {}

    @app.get("/plain")
    def plain(t: Annotated[Any, Depends(s1)]):
        return {}

    @app.get("/scoped")
    def scoped(t: Annotated[Any, Security(s1, scopes=["a", "b"])]):
        return {}

    @app.get("/nested")
    def nested(u: Annotated[Any, Security(u_outer, scopes=["me"])]):
        return {}

    @app.get("/two")
    def two(a: Annotated[Any, Depends(s1)], b: Annotated[Any, Depends(s2)]):
        return {}

    @app.get("/two-reversed")
    def two_reversed(b: Annotated[Any, Depends(s2)], a: Annotated[Any, Depends(s1)]):
        return {}

    @app.get("/merge")
    def merge(
        a: Annotated[Any, Security(s1, scopes=["a"])],
        b: Annotated[Any, Security(s1, scopes=["b"])],
    ):
        return {}

    @app.get("/dup")
    def dup(a: Annotated[Any, Depends(s1)], b: Annotated[Any, Depends(a_none)]):
        return {}

    @app.get("/route-deps", dependencies=[Security(s1, scopes=["z"])])
    def route_deps(b: Annotated[Any, Depends(s2)]):
        return {}

    @app.get("/shared")
    def shared(
        x: Annotated[Any, Security(a_x, scopes=["q"])],
        y: Annotated[Any, Security(a_x, scopes=["r"])],
    ):
        return {}

    @app.get("/nocache")
    def nocache(
        a: Annotated[Any, Depends(s1, use_cache=False)],
        b: Annotated[Any, Depends(s1)],
    ):
        return {}

    @app.get("/order")
    def order(
        a: Annotated[Any, Security(s1, scopes=["b", "a"])],
        b: Annotated[Any, Security(s1, scopes=["a", "b"])],
    ):
        return {}

    @app.get("/mid")
    def mid(m: Annotated[Any, Security(plain_mid, scopes=["m"])]):
        return {}

    @app.get("/inherit")
    def inherit(p: Annotated[Any, Security(passthrough, scopes=["p"])]):
        return {}

    @app.get("/all")
    def all_(
        c: Annotated[Any, Depends(s3)],
        a: Annotated[Any, Depends(s1)],
        b: Annotated[Any, Depends(s2)],
    ):
        return {}

    return app


def build_app_deps() -> FastAPI:
    """Dependencies of the whole app: every operation gets the scheme."""
    app = FastAPI(dependencies=[Security(s1, scopes=["g"])])

    @app.get("/none")
    def none():
        return {}

    @app.get("/plain")
    def plain(b: Annotated[Any, Depends(s2)]):
        return {}

    @app.get("/same")
    def same(t: Annotated[Any, Security(s1, scopes=["a"])]):
        return {}

    @app.get("/route-deps", dependencies=[Security(s3, scopes=["z"])])
    def route_deps():
        return {}

    return app


def build_router_deps() -> FastAPI:
    """Dependencies of a router, of its include_router call and of a route, with the
    app's own: the order is app, include, router, route."""
    app = FastAPI(dependencies=[Security(s3, scopes=["app"])])
    router = APIRouter(dependencies=[Security(s2, scopes=["router"])])

    @router.get("/items")
    def items(t: Annotated[Any, Depends(s1)]):
        return {}

    @router.get("/scoped", dependencies=[Security(s1, scopes=["route"])])
    def scoped():
        return {}

    inner = APIRouter(dependencies=[Security(s1, scopes=["inner"])])

    @inner.get("/deep")
    def deep():
        return {}

    router.include_router(inner, prefix="/inner", dependencies=[Security(s2, scopes=["inc"])])
    app.include_router(router, prefix="/api", dependencies=[Security(s1, scopes=["include"])])

    @app.get("/outside")
    def outside():
        return {}

    return app


def describe(app: FastAPI) -> dict[str, Any]:
    spec = app.openapi()
    return {
        "operations": {
            path: item["get"].get("security") for path, item in spec["paths"].items()
        },
        "schemes": {
            name: json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
            for name, obj in spec["components"]["securitySchemes"].items()
        },
        "scheme_order": list(spec["components"]["securitySchemes"].keys()),
        "path_order": list(spec["paths"].keys()),
    }


def main(out_path: str) -> None:
    import fastapi

    doc = {"fastapi": fastapi.__version__, **describe(build())}
    doc["extra"] = {
        "app_deps": describe(build_app_deps()),
        "router_deps": describe(build_router_deps()),
    }
    with open(out_path, "w") as fh:
        json.dump(doc, fh, ensure_ascii=False, indent=1)
        fh.write("\n")
    print(f"{len(doc['operations'])} operations -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "security_graph_golden.json")
