#!/usr/bin/env python3
"""Generate core/testdata/docs_golden.json.gz: what real FastAPI answers on its docs routes.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && PYTHONHASHSEED=0 uv run --frozen python -I ../../core/testdata/gen_docs_golden.py ../../core/testdata/docs_golden.json.gz

Every case is a small FastAPI 0.168.4 app. For each request of a case (a path and the
root_path the server was started with, which TestClient puts in scope["root_path"]) the
script records the method, the status, the Content-Type, Content-Length, Allow and Location headers and the body text of
GET /docs, /redoc, /docs/oauth2-redirect and /openapi.json, so that a byte comparison checks
every space of the HTML that get_swagger_ui_html, get_redoc_html and
get_swagger_ui_oauth2_redirect_html write. The cases include the apps of the how-to pages
configure-swagger-ui and custom-docs-ui-assets.

The Go test (docs_golden_test.go) declares the same apps, by case name, and compares what
FastAPI Go answers. A user-given swagger_ui_parameters dict keeps its insertion order in
Python and is sorted by key in Go (a Go map has no order), so the cases give the keys that
are not in the defaults in sorted order.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import gzip
import io
import json
import sys

sys.dont_write_bytecode = True

from fastapi import FastAPI  # noqa: E402
from fastapi.openapi.docs import (  # noqa: E402
    get_redoc_html,
    get_swagger_ui_html,
    get_swagger_ui_oauth2_redirect_html,
)
from fastapi.testclient import TestClient  # noqa: E402

CASES = []


def case(requests):
    def deco(fn):
        CASES.append((fn.__name__, fn, requests))
        return fn

    return deco


STD = ["/docs", "/redoc", "/docs/oauth2-redirect", "/openapi.json"]
ROOTS = ["", "/api/v1", "/api/v1/"]


def std_requests(paths=STD, roots=ROOTS):
    return [(p, r) for r in roots for p in paths]


def add_user(app):
    @app.get("/users/{username}")
    async def read_user(username: str):
        return {"message": f"Hello {username}"}

    return app


# Methods other than GET, and the redirect of a trailing slash.
EXTRA = [
    (path, root, method)
    for root in ["", "/api/v1"]
    for path in ["/docs", "/redoc", "/docs/oauth2-redirect", "/openapi.json"]
    for method in ["HEAD", "OPTIONS", "POST"]
] + [(path + "/", root, "GET") for root in ["", "/api/v1"] for path in ["/docs", "/redoc", "/openapi.json"]]


@case(std_requests() + EXTRA)
def default():
    return add_user(FastAPI())


@case(std_requests(["/docs"], [""]))
def swagger_syntax_highlight_false():
    return add_user(FastAPI(swagger_ui_parameters={"syntaxHighlight": False}))


@case(std_requests(["/docs"], [""]))
def swagger_syntax_highlight_theme():
    return add_user(FastAPI(swagger_ui_parameters={"syntaxHighlight": {"theme": "obsidian"}}))


@case(std_requests(["/docs"], [""]))
def swagger_deep_linking_false():
    return add_user(FastAPI(swagger_ui_parameters={"deepLinking": False}))


@case(std_requests(["/docs"], ["", "/proxy"]))
def swagger_many_values():
    return add_user(
        FastAPI(
            title="My Super API",
            swagger_ui_parameters={
                "a<b>&c": "</script><script>alert(1)</script>",
                "deepLinking": False,
                "floats": [1, 2.5, 1e16, 1e-5, 0.1, -0.0, 123456789012345678, 1.0, 100.0],
                "nested": {"k": [None, True, False, {"a": 2, "z": 1}]},
                "persistAuthorization": True,
                "text": "café     \U0001d11e \x7f \x1f \t \n \" \\ ' &",
                "zzz": [],
            },
        )
    )


@case(std_requests(["/docs"], [""]))
def swagger_empty_parameters():
    return add_user(FastAPI(swagger_ui_parameters={}))


@case(std_requests(["/docs", "/docs/oauth2-redirect"], ["", "/api"]))
def swagger_init_oauth():
    return add_user(
        FastAPI(
            swagger_ui_init_oauth={
                "clientId": "my-client",
                "scopes": "read write",
                "usePkceWithAuthorizationCodeGrant": True,
                "x": "</script>",
            },
            swagger_ui_oauth2_redirect_url="/oauth-callback",
        )
    )


@case(std_requests(["/docs", "/docs/oauth2-redirect"], ["", "/api"]))
def swagger_no_oauth2_redirect():
    return add_user(FastAPI(swagger_ui_oauth2_redirect_url=None))


@case(std_requests(["/docs", "/redoc", "/documentation", "/api/openapi.json", "/openapi.json", "/docs/oauth2-redirect"], ["", "/p"]))
def custom_urls():
    return add_user(FastAPI(openapi_url="/api/openapi.json", docs_url="/documentation", redoc_url=None))


@case(std_requests(["/docs", "/redoc", "/docs/oauth2-redirect", "/openapi.json"], ["", "/p"]))
def no_openapi_url():
    return add_user(FastAPI(openapi_url=None))


@case(std_requests(["/docs", "/redoc", "/rd", "/docs/oauth2-redirect", "/openapi.json"], [""]))
def no_docs_url():
    return add_user(FastAPI(docs_url=None, redoc_url="/rd"))


# custom-docs-ui-assets (docs_src/custom_docs_ui/tutorial001.py)
@case(std_requests(["/docs", "/redoc", "/docs/oauth2-redirect", "/openapi.json"], [""]))
def custom_docs_ui_unpkg():
    app = FastAPI(docs_url=None, redoc_url=None)

    @app.get("/docs", include_in_schema=False)
    async def custom_swagger_ui_html():
        return get_swagger_ui_html(
            openapi_url=app.openapi_url,
            title=app.title + " - Swagger UI",
            oauth2_redirect_url=app.swagger_ui_oauth2_redirect_url,
            swagger_js_url="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js",
            swagger_css_url="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css",
        )

    @app.get(app.swagger_ui_oauth2_redirect_url, include_in_schema=False)
    async def swagger_ui_redirect():
        return get_swagger_ui_oauth2_redirect_html()

    @app.get("/redoc", include_in_schema=False)
    async def redoc_html():
        return get_redoc_html(
            openapi_url=app.openapi_url,
            title=app.title + " - ReDoc",
            redoc_js_url="https://unpkg.com/redoc@2/bundles/redoc.standalone.js",
        )

    return add_user(app)


# Every argument of the three functions.
@case(std_requests(["/docs", "/redoc", "/redoc-nofonts", "/docs-plain"], [""]))
def custom_all_arguments():
    app = FastAPI(docs_url=None, redoc_url=None)

    @app.get("/docs", include_in_schema=False)
    async def swagger():
        return get_swagger_ui_html(
            openapi_url="/v2/openapi.json",
            title="Custom title",
            swagger_js_url="/static/swagger-ui-bundle.js",
            swagger_css_url="/static/swagger-ui.css",
            swagger_favicon_url="/static/favicon.png",
            oauth2_redirect_url="/oauth2-redirect",
            init_oauth={"clientId": "abc"},
            swagger_ui_parameters={"docExpansion": "none", "layout": "StandaloneLayout"},
        )

    @app.get("/docs-plain", include_in_schema=False)
    async def swagger_plain():
        return get_swagger_ui_html(openapi_url="/openapi.json", title="Plain")

    @app.get("/redoc", include_in_schema=False)
    async def redoc():
        return get_redoc_html(
            openapi_url="/v2/openapi.json",
            title="Custom ReDoc",
            redoc_js_url="/static/redoc.js",
            redoc_favicon_url="/static/favicon.png",
        )

    @app.get("/redoc-nofonts", include_in_schema=False)
    async def redoc_nofonts():
        return get_redoc_html(openapi_url="/openapi.json", title="No fonts", with_google_fonts=False)

    return add_user(app)


def main(out):
    doc = {"fastapi": __import__("fastapi").__version__, "cases": []}
    for name, build, requests in CASES:
        app = build()
        record = {"name": name, "requests": []}
        for req in requests:
            path, root = req[0], req[1]
            method = req[2] if len(req) > 2 else "GET"
            # Redirects are recorded, not followed.
            client = TestClient(app, root_path=root, follow_redirects=False)
            resp = client.request(method, path)
            record["requests"].append(
                {
                    "method": method,
                    "allow": resp.headers.get("allow"),
                    "location": resp.headers.get("location"),
                    "path": path,
                    "root_path": root,
                    "status": resp.status_code,
                    "content_type": resp.headers.get("content-type"),
                    "content_length": resp.headers.get("content-length"),
                    "body": resp.text,
                }
            )
        doc["cases"].append(record)
    data = json.dumps(doc, sort_keys=True, separators=(",", ":"), ensure_ascii=True).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0) as gz:
        gz.write(data)
    with open(out, "wb") as f:
        f.write(buf.getvalue())


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: gen_docs_golden.py OUTPUT.json.gz")
    main(sys.argv[1])
