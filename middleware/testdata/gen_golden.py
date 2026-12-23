#!/usr/bin/env python3
"""Generate middleware/testdata/middleware_golden.json.gz: what real Starlette does.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../middleware/testdata/gen_golden.py ../../middleware/testdata/middleware_golden.json.gz

It runs Starlette's CORSMiddleware, GZipMiddleware, TrustedHostMiddleware and
HTTPSRedirectMiddleware (FastAPI's fastapi.middleware.* are re-exports of them) as ASGI
applications, with a scope built by hand (so that the headers are exactly the bytes given,
a Host that no server would deliver included) around a small downstream application that
sends what a table says. For every case it records what the middleware sent:

    app_called   whether the downstream application ran
    status       the status of http.response.start (0 if there was none)
    headers      the headers of that message, in order, names lower-cased
    body_b64     the body: the messages joined; for a gzip response (the middleware added
                 Content-Encoding) decompressed incrementally, message by message
    compressed   whether the middleware compressed the response
    gzip_eof     the gzip stream was complete at the end (compressed only)
    n_msgs       the number of body messages the middleware sent

A compressed response's Content-Length is replaced by "<gzip>" (the compressed bytes depend
on the zlib build; the Go test compares the decompressed body, the presence of the header and
the other headers). The Go test (middleware_golden_test.go) rebuilds the same request and the
same downstream application from the record, by value, and compares.

Header values are Latin-1 strings (one character per byte), as ASGI hands them over.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import base64
import gzip
import itertools
import json
import sys
import zlib

sys.dont_write_bytecode = True

import asyncio  # noqa: E402
import os  # noqa: E402

# The reference commit of this project (CLAUDE.md section 2) is a little ahead of the 1.10.0
# wheel: TrustedHostMiddleware refuses a port above 65535 and URL(scope=...) skips a server
# without a port. The source in .ref (read-only, `make ref`) is the authority, so it goes first.
# (FASTAPI_GO_REF names the .ref directory when the script runs outside the main work tree.)
_REF = os.path.join(
    os.environ.get("FASTAPI_GO_REF", os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".ref")), "starlette"
)
if os.path.isdir(os.path.join(_REF, "starlette")):
    sys.path.insert(0, _REF)
    import types  # noqa: E402

    # starlette/_version.py is written by the build; the source tree has none.
    _v = types.ModuleType("starlette._version")
    _v.__version__ = "1.10.0+a82d635"
    sys.modules["starlette._version"] = _v

import starlette  # noqa: E402
from starlette.middleware.cors import CORSMiddleware  # noqa: E402
from starlette.middleware.gzip import GZipMiddleware  # noqa: E402
from starlette.middleware.httpsredirect import HTTPSRedirectMiddleware  # noqa: E402
from starlette.middleware.trustedhost import TrustedHostMiddleware  # noqa: E402

import inspect  # noqa: E402

assert "is_valid_port" in inspect.getsource(TrustedHostMiddleware), "need .ref/starlette (make ref) or FASTAPI_GO_REF"

CASES: list[dict] = []
ERRORS: list[dict] = []

b64 = lambda b: base64.b64encode(b).decode()  # noqa: E731


def lat(s: str) -> bytes:
    return s.encode("latin-1")


def make_scope(req: dict) -> dict:
    ws = req.get("ws", False)
    scope = {
        "type": "websocket" if ws else "http",
        "asgi": {"version": "3.0"},
        "http_version": "1.1",
        "scheme": req.get("scheme", "ws" if ws else "http"),
        "path": req.get("path", "/"),
        "root_path": "",
        "query_string": lat(req.get("query", "")),
        "headers": [(lat(k).lower(), lat(v)) for k, v in req.get("headers", [])],
        "client": ("127.0.0.1", 5000),
        "server": tuple(req["server"]) if req.get("server") else None,
    }
    if not ws:
        scope["method"] = req.get("method", "GET")
    if scope["server"] is None:
        del scope["server"]
    return scope


def make_down(spec: dict, called: list):
    async def app(scope, receive, send):
        called.append(1)
        if scope["type"] != "http" or spec.get("nothing"):
            return
        await send(
            {
                "type": "http.response.start",
                "status": spec["status"],
                "headers": [(lat(k).lower(), lat(v)) for k, v in spec["headers"]],
            }
        )
        for m in spec["messages"]:
            await send({"type": "http.response.body", "body": base64.b64decode(m["body_b64"]), "more_body": m["more"]})

    return app


def run(app, scope):
    msgs: list[dict] = []

    async def receive():
        return {"type": "http.request", "body": b"", "more_body": False}

    async def send(message):
        msgs.append(message)

    asyncio.run(app(scope, receive, send))
    return msgs


def record(msgs: list[dict], called: list, down: dict) -> dict:
    res = {"app_called": bool(called), "status": 0, "headers": [], "body_b64": "", "compressed": False, "n_msgs": 0}
    starts = [m for m in msgs if m["type"].endswith("http.response.start")]
    bodies = [m for m in msgs if m["type"].endswith("http.response.body")]
    assert len(starts) <= 1, msgs
    if not starts:
        assert not bodies, msgs
        return res
    res["status"] = starts[0]["status"]
    headers = [[k.decode("latin-1"), v.decode("latin-1")] for k, v in starts[0]["headers"]]
    names = [k for k, _ in headers]
    down_had_encoding = any(k.lower() == "content-encoding" for k, _ in down.get("headers", []))
    compressed = "content-encoding" in names and not down_had_encoding
    # No middleware here adds any other Content-Encoding.
    if compressed:
        assert dict(headers)["content-encoding"] == "gzip", headers
        dec = zlib.decompressobj(16 + zlib.MAX_WBITS)
        out = b"".join(dec.decompress(m.get("body", b"")) for m in bodies)
        res["gzip_eof"] = dec.eof
        headers = [[k, "<gzip>" if k == "content-length" else v] for k, v in headers]
    else:
        out = b"".join(m.get("body", b"") for m in bodies)
    res["headers"] = headers
    res["body_b64"] = b64(out)
    res["compressed"] = compressed
    res["n_msgs"] = len(bodies)
    return res


def add(mw: str, name: str, cfg: dict, req: dict, down: dict | None = None) -> None:
    down = down or {"status": 200, "headers": [], "messages": [{"body_b64": b64(b"OK"), "more": False}]}
    called: list = []
    inner = make_down(down, called)
    if mw == "cors":
        app = CORSMiddleware(inner, **cfg)
    elif mw == "gzip":
        kw = dict(cfg)
        if "exclude_content_types" in kw:
            kw["exclude_content_types"] = tuple(kw["exclude_content_types"])
        app = GZipMiddleware(inner, **kw)
    elif mw == "trustedhost":
        app = TrustedHostMiddleware(inner, **cfg)
    elif mw == "https":
        app = HTTPSRedirectMiddleware(inner)
    else:
        raise AssertionError(mw)
    msgs = run(app, make_scope(req))
    CASES.append(
        {"id": f"{mw}/{name}#{len(CASES)}", "mw": mw, "config": cfg, "req": req, "down": down, "res": record(msgs, called, down)}
    )


def text_down(body: bytes, status: int = 200, headers: list | None = None, ctype: str | None = "text/plain; charset=utf-8",
              length: bool = True) -> dict:
    hs = list(headers or [])
    if length:
        hs.append(["content-length", str(len(body))])
    if ctype is not None:
        hs.append(["content-type", ctype])
    return {"status": status, "headers": hs, "messages": [{"body_b64": b64(body), "more": False}]}


def stream_down(chunks: list, ctype: str | None = "text/plain; charset=utf-8", headers: list | None = None, status: int = 200) -> dict:
    """chunks: list of (bytes, more_body)."""
    hs = list(headers or [])
    if ctype is not None:
        hs.append(["content-type", ctype])
    return {"status": status, "headers": hs, "messages": [{"body_b64": b64(b), "more": m} for b, m in chunks]}


# ---------------------------------------------------------------------------------------------
# CORS

CORS_CONFIGS = {
    "default": {},
    "allow_all": dict(allow_origins=["*"], allow_headers=["*"], allow_methods=["*"], expose_headers=["X-Status"], allow_credentials=True),
    "allow_all_no_credentials": dict(allow_origins=["*"], allow_headers=["*"], allow_methods=["*"], expose_headers=["X-Status", "X-Other"]),
    "specific": dict(allow_origins=["https://example.org"], allow_headers=["X-Example", "Content-Type"]),
    "specific_credentials": dict(
        allow_origins=["https://example.org", "https://another.org"],
        allow_methods=["GET", "POST"],
        allow_headers=["x-b", "X-A", "Authorization"],
        allow_credentials=True,
        expose_headers=["X-One"],
        max_age=3600,
    ),
    "regex": dict(allow_headers=["X-Example", "Content-Type"], allow_origin_regex=r"https://.*\.example\.org", allow_credentials=True),
    "regex_and_origins": dict(allow_origins=["https://example.org"], allow_origin_regex=r"https://.*\.example.org|null"),
    "regex_alternation": dict(allow_origin_regex=r"https://a|https://ab"),
    "wildcard_credentials_post": dict(allow_origins=["*"], allow_methods=["POST"], allow_credentials=True),
    "private_allowed": dict(allow_origins=["*"], allow_methods=["*"], allow_private_network=True),
    "private_denied": dict(allow_origins=["*"], allow_methods=["*"], allow_private_network=False),
    "methods_order": dict(allow_origins=["https://example.org"], allow_methods=["POST", "GET", "PUT", "get"], max_age=0),
    "star_in_list": dict(allow_origins=["https://example.org", "*"], allow_methods=["GET", "*"], allow_headers=["x-a", "*"]),
    "null_origin": dict(allow_origins=["null"]),
}


def cors_cases() -> None:
    ok = text_down(b"Homepage")
    for cname, cfg in CORS_CONFIGS.items():
        def A(name, req, down=None, cfg=cfg, cname=cname):
            add("cors", f"{cname}/{name}", cfg, req, down)

        # Simple requests
        origins = [None, "https://example.org", "https://another.org", "https://sub.example.org", "https://sub.example.org.hacker.com",
                   "http://sub.example.org", "null", "https://example.org/", "", "HTTPS://EXAMPLE.ORG", "https://a", "https://ab", "https://abc"]
        for o in origins:
            hs = [["Origin", o]] if o is not None else []
            A(f"simple/{o}", {"method": "GET", "headers": hs}, ok)
        A("simple/post", {"method": "POST", "headers": [["Origin", "https://example.org"]]}, ok)
        A("simple/duplicate_origin", {"headers": [["Origin", "https://example.org"], ["Origin", "https://another.org"]]}, ok)
        A("simple/vary1", {"headers": [["Origin", "https://example.org"]]}, text_down(b"v", headers=[["vary", "Accept-Encoding"]]))
        A("simple/vary2", {"headers": [["Origin", "https://example.org"]]},
          text_down(b"v", headers=[["vary", "Accept-Encoding"], ["vary", "Accept-Language"]]))
        A("simple/vary_none_origin", {"headers": []}, text_down(b"v", headers=[["vary", "Accept-Encoding"]]))
        A("simple/preset_acao", {"headers": [["Origin", "https://example.org"]]},
          text_down(b"v", headers=[["access-control-allow-origin", "https://app.set"], ["access-control-allow-credentials", "false"],
                                   ["access-control-expose-headers", "X-App"]]))
        A("simple/404", {"headers": [["Origin", "https://example.org"]]}, text_down(b"Not Found", status=404))
        A("simple/empty", {"headers": [["Origin", "https://example.org"]]}, {"status": 204, "headers": [], "messages": [{"body_b64": "", "more": False}]})
        A("simple/stream", {"headers": [["Origin", "https://example.org"]]},
          stream_down([(b"a", True), (b"b", True), (b"", False)]))
        A("simple/options_no_acrm", {"method": "OPTIONS", "headers": [["Origin", "https://example.org"]]}, ok)
        A("simple/options_acrm_no_origin", {"method": "OPTIONS", "headers": [["Access-Control-Request-Method", "GET"]]}, ok)
        A("simple/websocket", {"ws": True, "headers": [["Origin", "https://example.org"]]}, ok)

        # Preflight: the base request, then one dimension at a time.
        def P(name, origin="https://example.org", method="GET", rh=None, pn=None, extra=None):
            hs = []
            if origin is not None:
                hs.append(["Origin", origin])
            if method is not None:
                hs.append(["Access-Control-Request-Method", method])
            if rh is not None:
                hs.append(["Access-Control-Request-Headers", rh])
            if pn is not None:
                hs.append(["Access-Control-Request-Private-Network", pn])
            hs += extra or []
            A(f"preflight/{name}", {"method": "OPTIONS", "headers": hs}, ok)

        P("base")
        for o in [None, "https://another.org", "https://sub.example.org", "null", "", "https://sub.example.org.hacker.com", "https://a", "https://ab"]:
            P(f"origin={o}", origin=o)
        for m in ["POST", "PUT", "DELETE", "QUERY", "HEAD", "OPTIONS", "PATCH", "get", "CUSTOM", "", "GET "]:
            P(f"method={m}", method=m)
        for rh in ["X-Example", "x-example, content-type", "X-Nope", "", " ", "X-Example,,Content-Type", " x-example ", "x-a, X-B",
                   "x-a,x-b", "X-Example, X-Nope", "ACCEPT", "authorization", "*", "x-a\xa0", "\x85x-a"]:
            P(f"headers={rh!r}", rh=rh)
        for pn in ["true", "", "false"]:
            P(f"pn={pn}", pn=pn)
        P("combo_all_bad", origin="https://nope.org", method="CUSTOM", rh="X-Nope", pn="true")
        P("combo_method_headers", method="CUSTOM", rh="X-Nope")
        P("combo_origin_headers_pn", origin="https://nope.org", rh="X-Nope", pn="true")
        P("empty_acrm_value", method="")
        P("duplicate_origin", extra=[["Origin", "https://another.org"]])
        P("duplicate_rh", rh="X-Example", extra=[["Access-Control-Request-Headers", "X-Nope"]])
        P("big_request_headers", rh=", ".join(f"x-h{i}" for i in range(500)))
        # The downstream application is not called for a preflight; its answer is not used.
        P("downstream_not_called")


# ---------------------------------------------------------------------------------------------
# GZip

GZIP_CONFIGS = {
    "default": {},
    "min0": dict(minimum_size=0),
    "min1000_level5": dict(minimum_size=1000, compresslevel=5),
    "level1": dict(compresslevel=1),
    "level0": dict(compresslevel=0),
    "exclude_zip": dict(exclude_content_types=["application/zip"]),
    "exclude_none": dict(exclude_content_types=[]),
    "exclude_normalized": dict(exclude_content_types=["Application/ZIP; charset=utf-8", "image/*", "TEXT/event-stream"]),
}

ACCEPTS = [None, "gzip", "identity", "gzip, text", "br", "GZIP", "x-gzip", "gzip;q=0", "deflate, gzip;q=1.0, *;q=0", ""]


def gzip_cases() -> None:
    X = lambda n: b"x" * n  # noqa: E731
    for cname, cfg in GZIP_CONFIGS.items():
        def A(name, accept, down, cfg=cfg, cname=cname, method="GET"):
            hs = [["Accept-Encoding", accept]] if accept is not None else []
            add("gzip", f"{cname}/{name}/{accept}", cfg, {"method": method, "headers": hs}, down)

        for accept in ACCEPTS:
            for n in [0, 1, 2, 499, 500, 501, 1000, 4000]:
                A(f"single{n}", accept, text_down(X(n)))
            A("single4000_nolength", accept, text_down(X(4000), length=False))
            A("single_vary", accept, text_down(X(4000), headers=[["vary", "Accept-Language"], ["vary", "Cookie"]]))
            A("small_vary", accept, text_down(b"OK", headers=[["vary", "Accept-Language"]]))
            A("json", accept, text_down(b'{"a":"' + X(3000) + b'"}', ctype="application/json"))
            A("no_ctype", accept, text_down(X(4000), ctype=None))
            A("stream10x400", accept, stream_down([(X(400), True)] * 9 + [(X(400), True), (b"", False)]))
            A("stream_last_data", accept, stream_down([(X(400), True), (X(400), False)]))
            A("stream_tiny", accept, stream_down([(b"a", True), (b"", False)]))
            A("stream_tiny2", accept, stream_down([(b"a", True), (b"b", False)]))
            A("stream_big_tail", accept, stream_down([(X(4000), True), (b"tail", False)]))
            A("stream_empty_first", accept, stream_down([(b"", True), (b"data", False)]))
            A("stream_with_length", accept, {"status": 200, "headers": [["content-length", "4000"], ["content-type", "text/plain"]],
                                             "messages": [{"body_b64": b64(X(2000)), "more": True}, {"body_b64": b64(X(2000)), "more": False}]})
            A("empty_body", accept, text_down(b"", status=200))
            A("status204", accept, {"status": 204, "headers": [], "messages": [{"body_b64": "", "more": False}]})
            A("status304", accept, {"status": 304, "headers": [["etag", "x"]], "messages": [{"body_b64": "", "more": False}]})
            A("status404", accept, text_down(X(4000), status=404))
            A("status500", accept, text_down(X(4000), status=500))
            A("status206", accept, text_down(X(2000), status=206, headers=[["content-range", "bytes 0-1999/4000"]]))
            A("encoding_text", accept, stream_down([(X(400), True)] * 10 + [(b"", False)], headers=[["content-encoding", "text"]]))
            A("encoding_identity", accept, text_down(X(4000), headers=[["content-encoding", "identity"]]))
            A("encoding_empty", accept, text_down(X(4000), headers=[["content-encoding", ""]]))
            A("encoding_gzip_already", accept, text_down(X(4000), headers=[["content-encoding", "gzip"]]))
            A("head", accept, text_down(X(4000)), method="HEAD")
            for ct in ["image/png", "image/svg+xml", "image/gif", "image/webp", "image/avif", "image/jpeg", "image/bmp", "application/zip",
                       "application/gzip", "application/x-gzip", "application/grpc", "application/grpc+proto", "application/grpc-web",
                       "audio/mpeg", "audio/x-wav", "font/woff", "font/woff2", "font/ttf", "video/mp4", "text/event-stream",
                       "Text/Event-Stream; charset=utf-8", "text/event-stream ; x=1", " image/png ", "IMAGE/PNG", "application/json",
                       "text/html; charset=utf-8", "", "image", "audio", "application/octet-stream"]:
                A(f"ctype={ct}", accept, text_down(X(4000), ctype=ct))
            A("sse_stream", accept, stream_down([(X(400), True)] * 10 + [(b"", False)], ctype="text/event-stream"))
        # Two Accept-Encoding headers: the first one counts.
        add("gzip", f"{cname}/two_accept", cfg, {"headers": [["Accept-Encoding", "identity"], ["Accept-Encoding", "gzip"]]}, text_down(X(4000)))
        add("gzip", f"{cname}/two_accept2", cfg, {"headers": [["Accept-Encoding", "gzip"], ["Accept-Encoding", "identity"]]}, text_down(X(4000)))
        add("gzip", f"{cname}/websocket", cfg, {"ws": True, "headers": [["Accept-Encoding", "gzip"]]}, text_down(X(4000)))


# ---------------------------------------------------------------------------------------------
# TrustedHost

HOSTS = [
    "testserver", "subdomain.testserver", "invalidhost", "[::1]", "[::1]:8000", "[v1.foo]", "[:::]", "[::ffff:999.999.999.999]",
    "[2001:db8::1]", "[::1", "[::1]evil.example.com", "[::1]@attacker", "[::1].", "[::1]:evil", "[::1]:", "api_service", "api_service:000080",
    "api_service:65535", "api_service:65536", "api_service:100000", "api_service:8000", "api_service/evil", "api_service?evil",
    "api_service#evil", "api_service@attacker", "api service", "[::1]:65536", "", "example.com", "EXAMPLE.COM", "Example.com", "example.COM",
    "www.example.com", "WWW.Example.COM", "sub.example.com", "a.b.example.com", ".example.com", "example.com.", "example.com:80",
    "example.com:0", "example.com:00000", "example.com:8080", "www.example.com:8080", "sub.example.com:8080", "*.example.com", "*",
    "exam ple.com", "example.com ", " example.com", "example.com\t", "ex\x00ample.com", "ex\nample.com", "ex\xe4mple.com",
    "\xe2\x84\xaa.example.com", "e\xc5\xbfx.com", "example.com\\evil", "user@example.com", "example.com:80:80", "[::1]:80:80", "[fe80::1%25eth0]",
    "[fe80::1%eth0]", "[::]", "[::ffff:1.2.3.4]", "[::ffff:01.2.3.4]", "[1:2:3:4:5:6:7:8]", "[1:2:3:4:5:6:7:8:9]", "[V1.foo]", "[v1.foo]:80",
    "[vA.b~c]", "[v.foo]", "[v1.]", "[]", "[]:80", "1.2.3.4", "1.2.3.4:80", "localhost", "localhost:8000", "xn--n3h.example.com",
    "a_b.example.com", "~.example.com", "%41.example.com", "!$&'()*+,;=-.example.com", "testserver.", "*.testserver", "testserver:80",
    "testserver:443", "testserver:123",
]

TH_CONFIGS = {
    "default": None,  # Go: []string{"*"}; TrustedHost panics for a nil or empty list
    "all": {"allowed_hosts": ["*"]},
    "all_mixed": {"allowed_hosts": ["example.com", "*"]},
    "testserver": {"allowed_hosts": ["testserver", "*.testserver"]},
    "ipv6": {"allowed_hosts": ["[::1]", "[v1.foo]", "api_service", "*.example.com"]},
    "www": {"allowed_hosts": ["www.example.com"]},
    "www_noredirect": {"allowed_hosts": ["www.example.com"], "www_redirect": False},
    "case": {"allowed_hosts": ["Example.com"]},
    "tutorial": {"allowed_hosts": ["example.com", "*.example.com"]},
    "wildcard_only": {"allowed_hosts": ["*.example.com"]},
    "empty": {"allowed_hosts": []},  # Starlette denies everything; Go panics (docs/compat.md)
    "www_and_wild": {"allowed_hosts": ["www.example.com", "*.org"]},
    "with_port": {"allowed_hosts": ["example.com:80", "localhost"]},
}


def trusted_host_cases() -> None:
    for cname, cfg in TH_CONFIGS.items():
        kw = {} if cfg is None else cfg
        for host in HOSTS:
            for ws in (False, True):
                add("trustedhost", f"{cname}/{host!r}/ws={ws}", kw,
                    {"ws": ws, "scheme": "wss" if ws else "http", "path": "/", "headers": [["Host", host]], "server": ["127.0.0.1", 8000]})
        # The request line of the redirect: path, query, scheme, port, case.
        for scheme, host in [("http", "example.com"), ("https", "example.com"), ("http", "Example.COM:8080"), ("https", "EXAMPLE.com:443")]:
            add("trustedhost", f"{cname}/redirect/{scheme}/{host}", kw,
                {"scheme": scheme, "path": "/a b/c", "query": "x=1&y=%C3%A9", "headers": [["Host", host]], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/redirect_unicode_path", kw,
            {"path": "/é/あ", "query": "q=\xc3\xa9", "headers": [["Host", "example.com"]], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/redirect_post", kw,
            {"method": "POST", "path": "/p", "headers": [["Host", "example.com"]], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/no_host", kw, {"path": "/", "headers": [], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/two_hosts", kw,
            {"path": "/", "headers": [["Host", "evil.com"], ["Host", "example.com"]], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/two_hosts_b", kw,
            {"path": "/", "headers": [["Host", "example.com"], ["Host", "evil.com"]], "server": ["127.0.0.1", 8000]})
        add("trustedhost", f"{cname}/forwarded_host_ignored", kw,
            {"path": "/", "headers": [["Host", "evil.com"], ["X-Forwarded-Host", "example.com"]], "server": ["127.0.0.1", 8000]})


def trusted_host_errors() -> None:
    for patterns in [["a*.example.com"], ["*example.com"], ["ex*ample"], ["*.*"], ["**"], ["example.*"], ["*.example.com", "*foo"], ["*."], ["*"], ["*.a"]]:
        try:
            TrustedHostMiddleware(lambda *a: None, allowed_hosts=patterns)
            raised = False
        except AssertionError:
            raised = True
        ERRORS.append({"mw": "trustedhost", "allowed_hosts": patterns, "raises": raised})


# ---------------------------------------------------------------------------------------------
# HTTPSRedirect

HR_HOSTS = [
    "testserver", "testserver:80", "testserver:443", "testserver:123", "testserver:000080", "testserver:65536", "testserver:0443", "[:::]",
    "[::1]", "[::1]:80", "[::1]:443", "[::1]:8000", "Example.COM:80", "EXAMPLE.com", "EXAMPLE.com:8080", "example.com:", "a b", "", "1.2.3.4:80",
    "[fe80::1]:443", "[v1.foo]", "[v1.foo]:80", "[::ffff:1.2.3.4]:80", "testserver:100000", "api_service:80",
]


def https_cases() -> None:
    servers = [None, ["127.0.0.1", 8000], ["127.0.0.1", 80], ["127.0.0.1", 443], ["::1", 8000], ["::1", 80]]
    for scheme, ws in [("http", False), ("https", False), ("ws", True), ("wss", True)]:
        for host in HR_HOSTS + [None]:
            for server in servers:
                hs = [["Host", host]] if host is not None else []
                add("https", f"{scheme}/{host!r}/{server}", {},
                    {"ws": ws, "scheme": scheme, "path": "/a/b", "query": "x=1", "headers": hs, "server": server})
    for path, query in [("/", ""), ("/a b", ""), ("/%", "q=%zz"), ("/?#\\", "a=b#c"), ("//double", ""), ("/é", ""), ("", ""), ("/a/b/", "x=1&x=2")]:
        for server in (None, ["127.0.0.1", 8000]):
            for host in ("testserver", None):
                hs = [["Host", host]] if host is not None else []
                add("https", f"path/{path!r}/{query!r}/{host}/{server}", {}, {"path": path, "query": query, "headers": hs, "server": server})
    add("https", "post", {}, {"method": "POST", "path": "/p", "headers": [["Host", "testserver"]], "server": None})
    add("https", "two_hosts", {}, {"headers": [["Host", "a.com"], ["Host", "b.com"]], "server": None})
    add("https", "forwarded_proto_ignored", {}, {"headers": [["Host", "a.com"], ["X-Forwarded-Proto", "https"]], "server": None})


def empty_response_cases() -> None:
    """A handler that writes nothing (net/http's implicit 200; Starlette's start message plus an
    empty body), and one that only flushes (a first body message with more_body)."""
    implicit = {"status": 200, "headers": [], "messages": [{"body_b64": "", "more": False}], "implicit": True}
    flush_only = stream_down([(b"", True), (b"", False)])
    for cname, cfg in CORS_CONFIGS.items():
        for name, req, down in [
            ("implicit_empty", {"headers": [["Origin", "https://example.org"]]}, implicit),
            ("implicit_empty_no_origin", {"headers": []}, implicit),
            ("flush_only", {"headers": [["Origin", "https://example.org"]]}, flush_only),
        ]:
            add("cors", f"{cname}/simple/{name}", cfg, req, down)
    for cname, cfg in GZIP_CONFIGS.items():
        for accept in ACCEPTS:
            hs = [["Accept-Encoding", accept]] if accept is not None else []
            add("gzip", f"{cname}/implicit_empty/{accept}", cfg, {"headers": hs}, implicit)
            add("gzip", f"{cname}/flush_only/{accept}", cfg, {"headers": hs}, flush_only)


def main() -> None:
    cors_cases()
    gzip_cases()
    trusted_host_cases()
    trusted_host_errors()
    https_cases()
    empty_response_cases()
    doc = {"starlette": starlette.__version__, "cases": CASES, "errors": ERRORS}
    data = json.dumps(doc, separators=(",", ":"), ensure_ascii=True).encode()
    out = sys.argv[1]
    with open(out, "wb") as f:
        with gzip.GzipFile(filename="", mode="wb", fileobj=f, mtime=0, compresslevel=9) as gz:
            gz.write(data)
    print(f"{len(CASES)} cases, {len(ERRORS)} constructor checks -> {out}", file=sys.stderr)


if __name__ == "__main__":
    main()
