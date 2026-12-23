#!/usr/bin/env python3
"""Generate testdata/mount_golden.json: what real Starlette does with Mount, Host and url_path_for.

Prerequisite: ``make ref`` (the pinned Starlette checkout in .ref/starlette).
Development only (outside the core dependency policy). Run from the repository root:

    uv run --python 3.13 --no-project --with anyio --with typing-extensions \
        python -I testdata/gen_mount_golden.py > testdata/mount_golden.json

The Starlette code is taken from the pinned reference commit in .ref/starlette, not from
a wheel: the generator copies .ref/starlette/starlette to a temporary directory and adds
the _version.py that the release build would generate (the same method as
internal/routing/testdata/starlette/gen_golden.py).

A scenario is a declarative tree of routes, mounts and hosts, a list of requests and a
list of url_path_for calls. mount_golden_test.go builds the same tree with FastAPI Go
(a mount with routes becomes a sub-application) and compares what each request got
(status, Location, Allow and the JSON echo of the endpoint) and what each url_path_for
answered. The ASGI calls are made directly, without a client, so that nothing is
followed: a redirect is recorded as it is. The output is sorted and compact, so that
regenerating gives the same bytes.

Nodes:

  {"t": "route", "path", "name", "methods", "url_for": [{"name", "params"}]}
  {"t": "mount", "path", "name" (or null), "routes": [...]}     a Router below the mount
  {"t": "mount", "path", "name", "asgi": "label"}               a plain ASGI app
  {"t": "host",  "host", "name", "routes": [...]} / "asgi": "label"
"""
import asyncio
import json
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
REF = os.path.join(ROOT, ".ref", "starlette")


def _use_pinned_starlette():
    if not os.path.isdir(os.path.join(REF, "starlette")):
        sys.exit("missing .ref/starlette: run `make ref` first")
    tmp = tempfile.mkdtemp(prefix="starlette-ref-")
    shutil.copytree(os.path.join(REF, "starlette"), os.path.join(tmp, "starlette"))
    with open(os.path.join(tmp, "starlette", "_version.py"), "w") as f:
        f.write("__version__ = 'ref'\n")
    sys.path.insert(0, tmp)
    return subprocess.check_output(["git", "-C", REF, "rev-parse", "HEAD"], text=True).strip()


COMMIT = _use_pinned_starlette()

from starlette.applications import Starlette  # noqa: E402
from starlette.responses import JSONResponse  # noqa: E402
from starlette.routing import Host, Mount, NoMatchFound, Route  # noqa: E402


def route(path, name, methods=("GET",), url_for=None):
    n = {"t": "route", "path": path, "name": name, "methods": list(methods)}
    if url_for:
        n["url_for"] = [{"name": u[0], "params": u[1] if len(u) > 1 else {}} for u in url_for]
    return n


def mount(path, name=None, routes=None, asgi=None):
    n = {"t": "mount", "path": path, "name": name}
    if routes is not None:
        n["routes"] = routes
    else:
        n["asgi"] = asgi or "asgi"
    return n


def host(h, name=None, routes=None, asgi=None):
    n = {"t": "host", "host": h, "name": name}
    if routes is not None:
        n["routes"] = routes
    else:
        n["asgi"] = asgi or "asgi"
    return n


def req(path, method="GET", host="testserver", root_path="", scheme="http"):
    return {"method": method, "path": path, "host": host, "root_path": root_path, "scheme": scheme}


def url(name, **params):
    return {"name": name, "params": params}


# ---------------------------------------------------------------- scenarios

SCENARIOS = []


def scenario(name, routes, requests=(), urls=()):
    SCENARIOS.append({"name": name, "routes": routes, "requests": list(requests), "urls": list(urls)})


# starlette/tests/test_routing.py: the Router with mounted users, a static ASGI app
# and plain routes; test_url_path_for, test_mount_urls.
scenario(
    "router",
    [
        route("/", "homepage"),
        mount(
            "/users",
            "users",
            [
                route("/", "users"),
                route("/me", "user_me"),
                route("/{username}", "user"),
                route("/{username}:disable", "disable_user", ["PUT"]),
                route("/nomatch", "user_no_match"),
            ],
        ),
        mount("/static", None, asgi="static"),
        route("/func", "func_homepage"),
        route("/func", "contact", ["POST"]),
        route("/int/{param:int}", "int-convertor"),
        route("/path/{param:path}", "path-convertor"),
    ],
    [
        req("/"),
        req("/users"),
        req("/users/"),
        req("/users/me"),
        req("/users/tomchristie"),
        req("/users/tomchristie:disable", "PUT"),
        req("/users/tomchristie:disable"),
        req("/users/nomatch"),
        req("/users/a/b"),
        req("/users/", "POST"),
        req("/usersa"),
        req("/static"),
        req("/static/"),
        req("/static/foo/bar.png"),
        req("/static/foo/bar.png", "DELETE"),
        req("/staticx"),
        req("/func"),
        req("/func", "POST"),
        req("/func", "PUT"),
        req("/int/12"),
        req("/path/a/b/c"),
        req("/nope"),
        req("/users/me/"),
        req("/func/"),
    ],
    [
        url("homepage"),
        url("users:user", username="tomchristie"),
        url("users:users"),
        url("users:user", username="tom/christie"),
        url("users:user", username=""),
        url("users", path="/a"),
        url("users", path="a/b"),
        url("users", path="/a", foo="bar"),
        url("users"),
        url("user", username="tom"),
        url("broken"),
        url("broken", key="value", key2="value2"),
        url("users:broken", key="value"),
        url("int-convertor", param="12"),
        url("int-convertor", param="-1"),
        url("path-convertor", param="a/b"),
        url("static", path="x"),
        url("homepage", extra="1"),
    ],
)

# test_reverse_mount_urls and test_url_path_for_mount_keeps_missing_params.
scenario(
    "reverse_mount",
    [
        mount("/{subpath}/users", "users", [route("/{username}", "user")]),
        mount("/{tenant}", None, [route("/users", "tenant_users")]),
        mount("/plain", "plain", asgi="plain"),
    ],
    [
        req("/test/users/tom"),
        req("/test/users"),
        req("/test/users/"),
        req("/acme/users"),
        req("/plain"),
        req("/plain/x"),
    ],
    [
        url("users:user", subpath="test", username="tom"),
        url("users", subpath="test", path="/tom"),
        url("users", subpath="test", path="/tom", foo="bar"),
        url("users", subpath="test"),
        url("users:user", username="tom"),
        url("tenant_users"),
        url("tenant_users", tenant="acme"),
        url("plain", path="a"),
        url("plain"),
        url("plain:x"),
    ],
)

# test_url_for_with_double_mount, and nested mounts with redirect_slashes.
scenario(
    "nested",
    [
        mount(
            "/a",
            "a",
            [
                mount(
                    "/b",
                    "b",
                    [route("/c", "c"), route("/d/", "d")],
                ),
                mount("/static", "static", asgi="static"),
            ],
        ),
    ],
    [
        req("/a/b/c"),
        req("/a/b/c/"),
        req("/a/b/d"),
        req("/a/b/d/"),
        req("/a/b"),
        req("/a/b/"),
        req("/a"),
        req("/a/"),
        req("/a/static/123"),
        req("/a/static"),
        req("/a/zzz"),
        req("/a/b/c", "POST"),
    ],
    [
        url("a:b:c"),
        url("a:b:d"),
        url("a:static", path="123"),
        url("a:static", path="/123"),
        url("a:b", path="x"),
        url("a"),
        url("b:c"),
        url("a:b:c", x="y"),
    ],
)

# test_mount_at_root, and the order of routes (first FULL wins, else the first PARTIAL).
scenario(
    "root_mount_order",
    [
        route("/x", "x_get"),
        route("/y/z", "y_post", ["POST"]),
        mount("/y", "y", asgi="y"),
        mount("/", "root", asgi="root"),
    ],
    [
        req("/"),
        req("/x"),
        req("/x", "POST"),
        req("/x/"),
        req("/y/z"),
        req("/y/z", "POST"),
        req("/y"),
        req("/other/deep"),
    ],
    [
        url("root", path="a/b"),
        url("root", path="/a/b"),
        url("x_get"),
        url("y", path="q"),
    ],
)

# test_host_routing, test_host_routing_rejects_invalid_hosts / _ignores_port, test_host_reverse_urls.
HOSTS = [
    host("www.example.org", None, [route("/", "homepage"), route("/users", "users")]),
    host("api.example.org", "api", [route("/users", "users")]),
    host("port.example.org:3600", "port", [route("/", "homepage")]),
]
scenario(
    "hosts",
    HOSTS,
    [
        req("/users", host="api.example.org", scheme="https"),
        req("/", host="api.example.org", scheme="https"),
        req("/users", host="www.example.org", scheme="https"),
        req("/", host="www.example.org", scheme="https"),
        req("/users", host="port.example.org:3600", scheme="https"),
        req("/", host="port.example.org:3600", scheme="https"),
        req("/", host="port.example.org"),
        req("/", host="port.example.org:5600"),
        req("/users", host="api.example.org:evil"),
        req("/users", host="[:::]"),
        req("/users", host="api.example.org:000080"),
        req("/users", host="api.example.org:65536"),
        req("/users", host="api.example.org:100000"),
        req("/users", host="API.Example.ORG"),
        req("/users", host=""),
        req("/users", host="other.example.org"),
        req("/users/", host="api.example.org"),
        req("/users", host="api.example.org", method="POST"),
        req("/users", host="www.example.org", method="POST"),
    ],
    [
        url("homepage"),
        url("users"),
        url("api:users"),
        url("port:homepage"),
        url("api", path="whatever", foo="bar"),
        url("api", path="/x"),
        url("api:nothing"),
    ],
)

# test_subdomain_routing / reverse urls, test_host_routing_is_case_insensitive.
scenario(
    "subdomains",
    [
        host("{subdomain}.example.org", "subdomains", asgi="sub"),
        host("{x}.Case.org", "case", asgi="case"),
    ],
    [
        req("/", host="foo.example.org", scheme="https"),
        req("/deep/path", host="foo.example.org"),
        req("/", host="Sub.example.ORG"),
        req("/", host="a.b.example.org"),
        req("/", host="example.org"),
        req("/", host="Sub.CASE.org"),
    ],
    [
        url("subdomains", subdomain="foo", path="/homepage"),
        url("subdomains", subdomain="foo", path="homepage"),
        url("subdomains", subdomain="foo"),
        url("subdomains", path="/x"),
        url("subdomains:x", subdomain="foo"),
        url("case", x="v", path="/p"),
    ],
)

# test_host_routing_ip_literals.
scenario(
    "ip_literals",
    [
        host("[::1]", None, asgi="loopback"),
        host("[2001:db8::1]", None, asgi="documentation"),
        host("[v1.foo]", None, asgi="future"),
    ],
    [
        req("/", host="[::1]"),
        req("/", host="[::1]:8000"),
        req("/", host="[2001:db8::1]"),
        req("/", host="[v1.foo]"),
        req("/", host="[::2]"),
        req("/", host="::1"),
    ],
    [],
)

# Hosts that hold mounts and routes (url_path_for passes the host through).
scenario(
    "host_mount",
    [
        host(
            "api.example.org",
            "api",
            [mount("/v1", "v1", [route("/items/{id}", "item"), route("/ws", "ws")])],
        ),
        host("{tenant}.example.org", None, [route("/me", "me")]),
    ],
    [
        req("/v1/items/5", host="api.example.org"),
        req("/v1/items", host="api.example.org"),
        req("/v1", host="api.example.org"),
        req("/v1/", host="api.example.org"),
        req("/me", host="acme.example.org"),
        req("/me/", host="acme.example.org"),
        req("/v1/items/5", host="acme.example.org"),
    ],
    [
        url("api:v1:item", id="5"),
        url("api:v1:item"),
        url("me", tenant="acme"),
        url("me"),
        url("api", path="/p"),
    ],
)

# test_paths_with_root_path.
scenario(
    "root_path",
    [
        route("/path", "path"),
        route("/root-queue/path", "queue_path", ["POST"]),
        mount("/asgipath", None, asgi="asgipath"),
        mount("/sub", "mount", [route("/path", "subpath")]),
    ],
    [
        req("/root/path", root_path="/root", host="www.example.org", scheme="https"),
        req("/root/asgipath/", root_path="/root"),
        req("/root/sub/path", root_path="/root"),
        req("/root/root-queue/path", "POST", root_path="/root"),
        req("/root/asgipath", root_path="/root"),
        req("/root", root_path="/root"),
        req("/root/", root_path="/root"),
        req("/path", root_path="/root"),
        req("/rootx/path", root_path="/root"),
        req("/root/sub", root_path="/root"),
        req("/root/sub/", root_path="/root"),
    ],
    [],
)

# test_url_for_with_root_path and ..._ending_with_slash: request.url_for inside mounts.
ECHO_URLS = [url("index"), url("mount:submount"), url("mount:submount", x="1"), url("nothing")]
for_echo = [(u["name"], u["params"]) for u in ECHO_URLS]
scenario(
    "url_for",
    [
        route("/", "index", url_for=for_echo),
        mount("/submount", "mount", [route("/", "submount", url_for=for_echo)]),
        mount("/anon", None, [route("/leaf", "leaf", url_for=for_echo)]),
    ],
    [
        req("/sub_path/", root_path="/sub_path", host="www.example.org", scheme="https"),
        req("/sub_path/submount/", root_path="/sub_path", host="www.example.org", scheme="https"),
        req("/sub_path/submount", root_path="/sub_path", host="www.example.org", scheme="https"),
        req("/sub_path/anon/leaf", root_path="/sub_path", host="www.example.org", scheme="https"),
        req("/sub_path/", root_path="/sub_path/", host="www.example.org", scheme="https"),
        req("/sub_path//", root_path="/sub_path/", host="www.example.org", scheme="https"),
        req("/", host="www.example.org"),
        req("/submount/", host="www.example.org"),
        req("/anon/leaf", host="testserver:8000"),
    ],
    [],
)


# ---------------------------------------------------------------- building


def echo_route(node):
    async def endpoint(request):
        body = {
            "kind": "route",
            "name": node["name"],
            "path": request.scope["path"],
            "root_path": request.scope["root_path"],
            "path_params": {k: str(v) for k, v in request.path_params.items()},
        }
        if node.get("url_for"):
            urls = {}
            for q in node["url_for"]:
                key = q["name"] + json.dumps(q["params"], sort_keys=True)
                try:
                    urls[key] = str(request.url_for(q["name"], **q["params"]))
                except NoMatchFound as e:
                    urls[key] = "NoMatchFound: " + str(e)
                except AssertionError:
                    urls[key] = "AssertionError"
            body["urls"] = urls
        return JSONResponse(body)

    return endpoint


def echo_asgi(label):
    async def app(scope, receive, send):
        body = {
            "kind": "asgi",
            "label": label,
            "path": scope["path"],
            "root_path": scope["root_path"],
            # what request.base_url uses: set by the first mount, else the root path
            "app_root_path": scope.get("app_root_path", scope["root_path"]),
            "path_params": {k: str(v) for k, v in scope.get("path_params", {}).items()},
        }
        await JSONResponse(body)(scope, receive, send)

    return app


def build(nodes):
    out = []
    for n in nodes:
        if n["t"] == "route":
            out.append(Route(n["path"], echo_route(n), name=n["name"], methods=n["methods"]))
        elif n["t"] == "mount":
            if "asgi" in n:
                out.append(Mount(n["path"], app=echo_asgi(n["asgi"]), name=n["name"]))
            else:
                out.append(Mount(n["path"], routes=build(n["routes"]), name=n["name"]))
        elif n["t"] == "host":
            if "asgi" in n:
                out.append(Host(n["host"], app=echo_asgi(n["asgi"]), name=n["name"]))
            else:
                from starlette.routing import Router

                out.append(Host(n["host"], app=Router(routes=build(n["routes"])), name=n["name"]))
    return out


async def call(app, r):
    host_header = [(b"host", r["host"].encode())] if r["host"] else []
    scope = {
        "type": "http",
        "asgi": {"version": "3.0"},
        "http_version": "1.1",
        "method": r["method"],
        "scheme": r["scheme"],
        "path": r["path"],
        "raw_path": r["path"].encode(),
        "root_path": r["root_path"],
        "query_string": b"",
        "headers": host_header,
        "server": ("testserver", 80),
        "client": ("testclient", 50000),
    }
    msgs = []

    async def receive():
        return {"type": "http.request", "body": b"", "more_body": False}

    async def send(m):
        msgs.append(m)

    try:
        await app(scope, receive, send)
    except Exception as e:  # pragma: no cover
        return {"exception": f"{type(e).__name__}: {e}"}
    start = next(m for m in msgs if m["type"] == "http.response.start")
    headers = {k.decode().lower(): v.decode() for k, v in start["headers"]}
    body = b"".join(m.get("body", b"") for m in msgs if m["type"] == "http.response.body")
    res = {"status": start["status"]}
    for k in ("location", "allow"):
        if k in headers:
            res[k] = headers[k]
    if headers.get("content-type", "").startswith("application/json"):
        res["json"] = json.loads(body)
    return res


def url_result(app, q):
    try:
        p = app.url_path_for(q["name"], **q["params"])
    except NoMatchFound as e:
        return {"nomatch": str(e)}
    except AssertionError:
        return {"assertion": True}
    return {
        "path": str(p),
        "host": p.host,
        "protocol": p.protocol,
        "abs": str(p.make_absolute_url("https://whatever/base/")),
        "abs_http": str(p.make_absolute_url("http://x.test")),
    }


def main():
    out = {"starlette_commit": COMMIT, "scenarios": []}
    for sc in SCENARIOS:
        app = Starlette(routes=build(sc["routes"]))
        entry = dict(sc)
        entry["request_results"] = [asyncio.run(call(app, r)) for r in sc["requests"]]
        entry["url_results"] = [url_result(app, q) for q in sc["urls"]]
        out["scenarios"].append(entry)
    json.dump(out, sys.stdout, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    sys.stdout.write("\n")


main()
