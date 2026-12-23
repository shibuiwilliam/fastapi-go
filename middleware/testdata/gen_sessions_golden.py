#!/usr/bin/env python3
"""Generate middleware/testdata/sessions_golden.json.gz: what real itsdangerous and Starlette do.

Development only (outside the core dependency policy). Run from the repository root:

    uv run --python 3.13 --no-project --with itsdangerous --with anyio python -I middleware/testdata/gen_sessions_golden.py middleware/testdata/sessions_golden.json.gz

It runs itsdangerous.TimestampSigner and Starlette's SessionMiddleware (the source in .ref/starlette,
the commit of CLAUDE.md section 2; FASTAPI_GO_REF names the .ref directory when the script runs
outside the main work tree). The clock is replaced by a fixed one (TimestampSigner.get_timestamp), so
that the output does not depend on the day it is generated and the cookies can be compared byte
by byte.

Three tables:

    sign    (secret, payload, timestamp) -> TimestampSigner.sign with that timestamp
    unsign  (secret, signed, now, max_age) -> the payload, or the class of the exception
    e2e     SessionMiddleware around an app that runs "ops" on request.session: the Set-Cookie and
            Vary headers and the body that Starlette answers, for a request that has (or has no)
            cookie, with every combination of the middleware's options that matters

Ops (the Go test replays them on its Session):
    ["access"]  request.session                         ["get", k]          request.session.get(k)
    ["set", k, v]  session[k] = v                       ["del", k]          del session[k]
    ["clear"]   session.clear()                         ["pop", k]          session.pop(k, None)
    ["update", [[k, v], ..]]  session.update(dict(..))   ["ior", [[k, v], ..]]  session |= dict(..)
    ["setdefault", k, v]                                ["popitem"]
    ["view"]    the body is {"session": dict(session)}  (without it the body is {"status": "ok"})

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import asyncio
import base64
import gzip
import itertools
import json
import os
import sys
import types
from importlib import metadata

sys.dont_write_bytecode = True

_REF = os.path.join(
    os.environ.get("FASTAPI_GO_REF", os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".ref")), "starlette"
)
if os.path.isdir(os.path.join(_REF, "starlette")):
    sys.path.insert(0, _REF)
    _v = types.ModuleType("starlette._version")
    _v.__version__ = "1.10.0+a82d635"
    sys.modules["starlette._version"] = _v

import itsdangerous  # noqa: E402
from itsdangerous import TimestampSigner  # noqa: E402
from starlette.middleware.sessions import SessionMiddleware  # noqa: E402
from starlette.requests import Request  # noqa: E402
from starlette.responses import JSONResponse  # noqa: E402

NOW = 1_766_500_000
CLOCK = [NOW]


class FixedSigner(TimestampSigner):
    def get_timestamp(self) -> int:
        return CLOCK[0]


def signer_for(secret: str) -> FixedSigner:
    return FixedSigner(secret)


def b64(b: bytes) -> str:
    return base64.b64encode(b).decode()


# ---------------------------------------------------------------------------
# sign / unsign

SECRETS = ["example", "s3cr3t-key-with-more-than-twenty-bytes!", "é中文", "a", "x" * 300]
PAYLOADS = [b"", b"a", b"e30=", b"eyJzb21lIjogImRhdGEifQ==", b"with space", bytes(range(0x20, 0x7F)), b"a.b.c"]
TIMESTAMPS = [0, 1, 255, 256, 65535, 65536, 1_700_000_000, NOW, 2**32 - 1, 2**32, 2**56, 2**63, 2**64 - 1]


def sign_table():
    out = []
    for secret, payload, ts in itertools.product(SECRETS[:3], PAYLOADS, TIMESTAMPS):
        s = signer_for(secret)
        CLOCK[0] = ts
        out.append({"secret": secret, "payload": payload.decode("latin-1"), "ts": ts, "signed": s.sign(payload).decode("latin-1")})
    CLOCK[0] = NOW
    for secret in SECRETS[3:]:
        s = signer_for(secret)
        out.append({"secret": secret, "payload": "e30=", "ts": NOW, "signed": s.sign(b"e30=").decode("latin-1")})
    return out


def unsign_one(secret, signed, now, max_age):
    s = signer_for(secret)
    CLOCK[0] = now
    try:
        v = s.unsign(signed.encode("latin-1"), max_age=max_age)
        return {"ok": True, "payload": v.decode("latin-1"), "err": ""}
    except Exception as e:  # BadSignature and its subclasses; a ValueError for a timestamp that is no date (Starlette answers 500)
        return {"ok": False, "payload": "", "err": type(e).__name__}
    finally:
        CLOCK[0] = NOW


def mutations(good: str):
    """Variants of a good signed value: what a client could send back."""
    p, t, sig = good.rsplit(".", 2)
    yield "good", good
    yield "no-sep", good.replace(".", "")
    yield "one-sep", p + "." + t
    yield "empty", ""
    yield "only-sep", "."
    yield "two-seps-only", ".."
    yield "sig-flip", p + "." + t + "." + ("A" if sig[0] != "A" else "B") + sig[1:]
    yield "sig-last-flip", p + "." + t + "." + sig[:-1] + ("A" if sig[-1] != "A" else "B")
    yield "sig-short", p + "." + t + "." + sig[:-4]
    yield "sig-long", good + "AAAA"
    yield "sig-empty", p + "." + t + "."
    yield "ts-empty", p + ".." + sig
    yield "ts-flip", p + "." + ("B" if t[:1] != "B" else "C") + t[1:] + "." + sig
    yield "payload-flip", ("A" if p[0] != "A" else "B") + p[1:] + "." + t + "." + sig
    yield "payload-extra-dot", p + ".x." + t + "." + sig
    yield "swapped", p + "." + sig + "." + t
    yield "padding-in-sig", p + "." + t + "." + sig + "="
    yield "junk-in-sig", p + "." + t + "." + sig[:5] + "!" + sig[5:]
    yield "plus-slash-in-sig", p + "." + t + "." + sig.replace("-", "+").replace("_", "/")
    yield "nonascii-in-sig", p + "." + t + "." + sig[:5] + "é" + sig[5:]
    yield "space-in-sig", p + "." + t + "." + sig[:5] + " " + sig[5:]
    yield "newline-in-sig", p + "." + t + "." + sig + "\n"
    yield "noncanonical-sig-tail", p + "." + t + "." + sig[:-1] + {"A": "B", "Q": "R"}.get(sig[-1], "A")


def unsign_table():
    out = []
    for secret in ("example", "k" * 40):
        for ts in (NOW, NOW - 100, NOW + 100, 0, 2**40, 2**64 - 1):
            CLOCK[0] = ts
            good = signer_for(secret).sign(b"eyJhIjogIjEifQ==").decode()
            CLOCK[0] = NOW
            for name, signed in mutations(good):
                for max_age in (None, 0, 100, 1_209_600, -1):
                    for other in (secret, "wrong-secret") if name == "good" else (secret,):
                        r = unsign_one(other, signed, NOW, max_age)
                        out.append({"secret": other, "signed": signed, "now": NOW, "max_age": max_age, "name": name, **r})
    # A timestamp field that is not a number: signed by hand (the value is not an int, or longer than 8 bytes).
    s = signer_for("example")
    for tsb in (b"", b"AA", b"AAAAAAAAA", b"AAAAAAAAAAAAAAAA", b"!!", b"A", b"AAAAA"):
        value = b"e30=" + b"." + tsb
        signed = (value + b"." + s.get_signature(value)).decode()
        for max_age in (None, 10):
            r = unsign_one("example", signed, NOW, max_age)
            out.append({"secret": "example", "signed": signed, "now": NOW, "max_age": max_age, "name": "ts-" + tsb.decode(), **r})
    # A value signed without a timestamp (a plain Signer) has no second separator.
    from itsdangerous import Signer

    plain = Signer("example").sign(b"e30=").decode()
    for max_age in (None, 10):
        r = unsign_one("example", plain, NOW, max_age)
        out.append({"secret": "example", "signed": plain, "now": NOW, "max_age": max_age, "name": "plain-signer", **r})
    return out


# ---------------------------------------------------------------------------
# e2e

CONFIGS = [
    {"secret_key": "example"},
    {"secret_key": "example", "max_age": None},
    {"secret_key": "example", "max_age": 0},
    {"secret_key": "example", "max_age": -1},
    {"secret_key": "example", "max_age": 3600, "session_cookie": "sid", "path": "/app"},
    {"secret_key": "example", "https_only": True},
    {"secret_key": "example", "https_only": True, "same_site": "none", "partitioned": True},
    {"secret_key": "example", "same_site": "strict", "domain": ".example.com"},
    {"secret_key": "a-much-longer-secret-0123456789abcdef", "same_site": "none"},
    {"secret_key": "é中文"},
]

INITIALS = {
    "none": None,
    "invalid": "invalid",
    "empty-string": "",
    "tampered": "TAMPERED",
    "wrong-secret": "WRONG",
    "valid": {"a": "1", "b": 2},
    "valid-empty": {},
    "valid-unicode": {"name": "é中文\U0001F600", "list": [1, 2.5, None, True, "x"], "obj": {"a": 1, "b": {"c": []}}},
    "expired": "EXPIRED",
    "future": "FUTURE",
}

OPS = {
    "none": [],
    "access": [["access"]],
    "get": [["get", "a"]],
    "view": [["view"]],
    "set": [["set", "k", "v"], ["view"]],
    "set-same": [["set", "a", "1"], ["view"]],
    "set-new-types": [["set", "int", 42], ["set", "float", 1.5], ["set", "neg", -7], ["set", "t", True], ["set", "n", None], ["view"]],
    "set-big": [["set", "big", 12345678901234567890], ["set", "small", 1e-7], ["view"]],
    "set-unicode": [["set", "u", "é中文\U0001F600 \"quoted\" \\ \n\t\x01\x7f"], ["view"]],
    "set-nested": [["set", "o", {"a": 1, "b": [1, {"c": 2}]}], ["view"]],
    "set-overwrite": [["set", "a", "2"], ["set", "z", 1], ["set", "a", "3"], ["view"]],
    "del": [["del", "a"], ["view"]],
    "clear": [["clear"], ["view"]],
    "clear-set": [["clear"], ["set", "x", "y"], ["view"]],
    "pop-existing": [["pop", "a"], ["view"]],
    "pop-missing": [["pop", "missing"], ["view"]],
    "update": [["update", [["c", "3"], ["a", "9"]]], ["view"]],
    "update-empty": [["update", []], ["view"]],
    "ior": [["ior", [["c", "3"]]], ["view"]],
    "setdefault-missing": [["setdefault", "s", "d"], ["view"]],
    "setdefault-existing": [["setdefault", "a", "d"], ["view"]],
    "popitem": [["popitem"], ["view"]],
    "set-then-clear": [["set", "q", 1], ["clear"], ["view"]],
}


def make_cookie_value(secret, kind, cfg):
    s = signer_for(secret)
    data = INITIALS[kind]
    if kind == "none":
        return None
    if kind in ("invalid", "empty-string"):
        return data
    if kind == "tampered":
        CLOCK[0] = NOW - 5
        good = s.sign(b64(json.dumps({"a": "1"}).encode())).decode()
        CLOCK[0] = NOW
        return "X" + good[1:] if good[0] != "X" else "Y" + good[1:]
    if kind == "wrong-secret":
        CLOCK[0] = NOW - 5
        v = signer_for(secret + "-other").sign(b64(json.dumps({"a": "1"}).encode())).decode()
        CLOCK[0] = NOW
        return v
    age = {"expired": (cfg.get("max_age", 1209600) or 0) + 5, "future": -100}.get(kind, 10)
    if kind == "expired" and cfg.get("max_age", 1209600) is None:
        age = 10**6
    CLOCK[0] = NOW - age
    if kind in ("expired", "future"):
        data = {"a": "1", "b": 2}
    v = s.sign(b64(json.dumps(data).encode())).decode()
    CLOCK[0] = NOW
    return v


def run_ops(ops, cfg, cookie_value):
    session_cookie = cfg.get("session_cookie", "session")
    headers = []
    if cookie_value is not None:
        headers.append((b"cookie", f"other=1; {session_cookie}={cookie_value}; last=2".encode("utf-8")))
    scope = {"type": "http", "method": "GET", "path": "/", "scheme": "http", "query_string": b"", "headers": headers,
             "client": ("127.0.0.1", 1), "server": ("testserver", 80), "root_path": ""}

    async def app(scope, receive, send):
        request = Request(scope)
        view = None
        for op in ops:
            name = op[0]
            if name == "access":
                request.session
            elif name == "get":
                request.session.get(op[1])
            elif name == "set":
                request.session[op[1]] = op[2]
            elif name == "del":
                if op[1] in request.session:
                    del request.session[op[1]]
            elif name == "clear":
                request.session.clear()
            elif name == "pop":
                request.session.pop(op[1], None)
            elif name == "update":
                request.session.update(dict(op[1]))
            elif name == "ior":
                session = request.session
                session |= dict(op[1])
            elif name == "setdefault":
                request.session.setdefault(op[1], op[2])
            elif name == "popitem":
                if request.session:
                    request.session.popitem()
            elif name == "view":
                view = dict(request.session)
        resp = JSONResponse({"session": view} if view is not None else {"status": "ok"})
        await resp(scope, receive, send)

    msgs = []

    async def receive():
        return {"type": "http.request", "body": b"", "more_body": False}

    async def send(m):
        msgs.append(m)

    kwargs = {k: v for k, v in cfg.items() if k != "secret_key"}
    mw = SessionMiddleware(app, cfg["secret_key"], **kwargs)
    mw.signer = FixedSigner(cfg["secret_key"])
    CLOCK[0] = NOW
    asyncio.run(mw(scope, receive, send))
    start = [m for m in msgs if m["type"] == "http.response.start"][0]
    body = b"".join(m.get("body", b"") for m in msgs if m["type"] == "http.response.body")
    hs = [(k.decode("latin-1"), v.decode("latin-1")) for k, v in start["headers"]]
    return {
        "status": start["status"],
        "set_cookie": [v for k, v in hs if k == "set-cookie"],
        "vary": [v for k, v in hs if k == "vary"],
        "body": json.loads(body),
    }


def e2e_table():
    out = []
    for cfg in CONFIGS:
        for kind in INITIALS:
            value = make_cookie_value(cfg["secret_key"], kind, cfg)
            ops_names = list(OPS) if (cfg == CONFIGS[0] or kind in ("valid", "none")) else ["none", "set", "clear", "view"]
            for name in ops_names:
                res = run_ops(OPS[name], cfg, value)
                out.append({"cfg": cfg, "initial": kind, "cookie": value, "now": NOW, "ops_name": name, "ops": OPS[name], "want": res})
    return out


def main(out):
    doc = {
        "itsdangerous": metadata.version("itsdangerous"),
        "now": NOW,
        "sign": sign_table(),
        "unsign": unsign_table(),
        "e2e": e2e_table(),
    }
    data = json.dumps(doc, ensure_ascii=True, separators=(",", ":")).encode()
    with open(out, "wb") as f:
        with gzip.GzipFile(filename="", mode="wb", fileobj=f, mtime=0, compresslevel=9) as z:
            z.write(data)
    print(f"{out}: sign={len(doc['sign'])} unsign={len(doc['unsign'])} e2e={len(doc['e2e'])} itsdangerous={doc['itsdangerous']}")


if __name__ == "__main__":
    main(sys.argv[1])
