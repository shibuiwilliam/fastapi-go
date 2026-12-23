#!/usr/bin/env python3
"""Generate core/testdata/bind_golden.json.gz: what real FastAPI does with request input.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_bind_golden.py ../../core/testdata/bind_golden.json.gz

It builds FastAPI 0.168.4 apps from a declarative table of endpoints (path, query,
header, cookie, form, file and JSON body parameters, param models, embedding,
strict_content_type), replays many requests with Starlette's TestClient, and
records for each request what the app saw (method, raw path, query string, headers,
body, path parameters) and what it answered (status and JSON). The Go test
(bind_golden_test.go) rebuilds every endpoint as an input struct with
reflect.StructOf, replays the recorded requests through bindInput and compares the
422 "detail", the 400 body or the bound values.

The table is the single source of truth for both sides: bind_golden_test.go reads
the "fields" of every endpoint from the golden file. The output is gzip with
modification time 0, so regenerating gives the same bytes.
"""
from __future__ import annotations

import base64
import gzip
import io
import json
import sys
from typing import Any

sys.dont_write_bytecode = True

from fastapi import Body, Cookie, FastAPI, File, Form, Header, Path, Query, UploadFile  # noqa: E402
from pydantic import BaseModel, ConfigDict, Field  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402
from typing import Annotated, Optional  # noqa: E402,F401

SCALARS = {"int", "float", "str", "bool"}
FILE_TYPES = {"upload": "UploadFile", "bytes": "bytes", "uploads": "list[UploadFile]", "bytes_list": "list[bytes]"}
PARAM_CLASS = {"query": "Query", "header": "Header", "cookie": "Cookie", "path": "Path", "form": "Form", "file": "File", "body": "Body"}

endpoints: list[dict[str, Any]] = []


# ---------------------------------------------------------------------------
# table DSL


def field(name, source, typ, *, nullable=False, required=None, default=None, has_default=False,
          alias=None, cons=None, embed=False, derived=False):
    """One parameter. alias: an explicit alias (Query(alias=...)); derived: a header
    whose external name is the kebab-case of name (no alias)."""
    if required is None:
        required = not nullable and not has_default
    ext = alias or (name.replace("_", "-") if source == "header" else name)
    return {"name": name, "source": source, "type": typ, "nullable": nullable, "required": required,
            "default": default, "has_default": has_default, "alias": alias, "external": ext,
            "cons": cons or {}, "embed": embed}


def model_field(name, source, members, *, extra="ignore", optional=False, required=None, embed=False):
    return {"name": name, "source": source, "model": {"extra": extra, "members": members}, "optional": optional,
            "required": (not optional) if required is None else required, "embed": embed,
            "type": None, "nullable": optional, "default": None, "has_default": False, "alias": None,
            "external": "", "cons": {}}


def member(name, typ, *, nullable=False, required=None, default=None, has_default=False, alias=None, cons=None,
           source="body"):
    f = field(name, source, typ, nullable=nullable, required=required, default=default, has_default=has_default,
              alias=alias, cons=cons)
    # a member of a model has no explicit external name unless alias is given; the Go side
    # derives snake_case (kebab-case for a header model)
    f["external"] = alias or (name.replace("_", "-") if source == "header" else name)
    f["derived"] = alias is None
    return f


def endpoint(eid, method, path, fields, requests, *, strict=True, doc=""):
    endpoints.append({"id": eid, "method": method, "path": path, "fields": fields, "requests": requests,
                      "strict": strict, "doc": doc})


UNSET = object()


def req(name, *, path=None, query="", headers=None, cookie=None, json_body=UNSET, text=None, raw=None,
        content_type=None, form=None, path_params=None, multipart=None):
    return {"multipart": multipart, "name": name, "path": path, "query": query, "headers": headers or [], "cookie": cookie,
            "json": None if json_body is UNSET else json_body, "has_json": json_body is not UNSET, "text": text, "raw": raw,
            "content_type": content_type, "form": form, "path_params": path_params}


# ---------------------------------------------------------------------------
# python side: build the apps


def py_ann(f) -> str:
    t = f["type"]
    if f["source"] == "file":
        base = FILE_TYPES[t]
    else:
        base = t
    return f"{base} | None" if f["nullable"] else base


def py_lit(v):
    return repr(v)


def build_model_class(ns, cname, model, cfg_extra):
    lines = [f"class {cname}(BaseModel):", f"    model_config = ConfigDict(extra={cfg_extra!r})"]
    for m in model["members"]:
        ann = py_ann(m)
        kw = []
        if m["alias"]:
            kw.append(f"alias={m['alias']!r}")
        for k, v in m["cons"].items():
            kw.append(f"{k}={v!r}")
        first = "..." if m["required"] else repr(m["default"] if m["has_default"] else None)
        args = ", ".join([first] + kw)
        lines.append(f"    {m['name']}: {ann} = Field({args})")
    exec("\n".join(lines), ns)
    return ns[cname]


def build_endpoint(app, ep, ns):
    parts = []
    body_names = []
    for f in ep["fields"]:
        if "model" in f:
            cname = f"M_{ep['id']}_{f['name']}"
            model = build_model_class(ns, cname, f["model"], f["model"]["extra"])
            cls = PARAM_CLASS[f["source"]]
            if f["source"] == "body":
                kw = "embed=True" if f["embed"] else ""
                ann = cname + (" | None" if f["optional"] else "")
                param = f"Body({kw})"
            else:
                ann = cname + (" | None" if f["optional"] else "")
                param = f"{cls}()"
            default = "" if f["required"] else " = None"
            parts.append(f"{f['name']}: Annotated[{ann}, {param}]{default}")
            continue
        cls = PARAM_CLASS[f["source"]]
        kw = []
        if f["alias"]:
            kw.append(f"alias={f['alias']!r}")
        if f["embed"]:
            kw.append("embed=True")
        for k, v in f["cons"].items():
            kw.append(f"{k}={v!r}")
        param = f"{cls}({', '.join(kw)})"
        default = ""
        if f["has_default"]:
            default = f" = {py_lit(f['default'])}"
        elif not f["required"]:
            default = " = None"
        parts.append(f"{f['name']}: Annotated[{py_ann(f)}, {param}]{default}")
    def value_expr(f):
        n = f["name"]
        one = lambda v: f"{{'filename': {v}.filename, 'size': {v}.size, 'content_type': {v}.content_type}}"  # noqa: E731
        if f.get("source") == "file" and f.get("type") == "upload":
            return f"(None if {n} is None else {one(n)})"
        if f.get("source") == "file" and f.get("type") == "uploads":
            return f"(None if {n} is None else [{one('x')} for x in {n}])"
        if "model" not in f:
            return f["name"]
        members = ", ".join(f"{m['name']!r}: {f['name']}.{m['name']}" for m in f["model"]["members"])
        return f"(None if {f['name']} is None else {{{members}}})"

    ret = "{" + ", ".join(f"{f['name']!r}: {value_expr(f)}" for f in ep["fields"]) + "}"
    src = f"async def handler(*, {', '.join(parts)}):\n    return {ret}\n" if parts else f"async def handler():\n    return {ret}\n"
    exec(src, ns)
    handler = ns.pop("handler")
    handler.__name__ = "handler_" + ep["id"]
    app.add_api_route(ep["path"], handler, methods=[ep["method"]])


class Capture:
    """ASGI wrapper that remembers what the app saw."""

    def __init__(self, app):
        self.app = app
        self.last = None
        self.body = b""

    async def __call__(self, scope, receive, send):
        if scope["type"] == "http":
            self.last = scope
            self.body = b""

            async def tee():
                msg = await receive()
                if msg["type"] == "http.request":
                    self.body += msg.get("body", b"")
                return msg

            await self.app(scope, tee, send)
            return
        await self.app(scope, receive, send)


def b2s(b):
    return b.decode("latin-1")


def run_request(client, cap, ep, r):
    path = r["path"] or ep["path"]
    url = path + (("?" + r["query"]) if r["query"] else "")
    headers = list(r["headers"])
    if r["cookie"] is not None:
        headers.append(["cookie", r["cookie"]])
    content = None
    if r["has_json"]:
        content = json.dumps(r["json"], separators=(",", ":"), ensure_ascii=False).encode()
        ct = r["content_type"] if r["content_type"] is not None else "application/json"
        if ct != "":
            headers.append(["content-type", ct])
    elif r["text"] is not None:
        content = r["text"].encode()
        if r["content_type"]:
            headers.append(["content-type", r["content_type"]])
    elif r["raw"] is not None:
        content = base64.b64decode(r["raw"])
        if r["content_type"]:
            headers.append(["content-type", r["content_type"]])
    elif r["form"] is not None:
        content = r["form"].encode()
        headers.append(["content-type", r["content_type"] or "application/x-www-form-urlencoded"])
    cap.last = None
    files = None
    if r["multipart"] is not None:
        files = []
        for item in r["multipart"]:
            if item[1] == "text":
                files.append((item[0], (None, item[2])))
            else:  # ["name", "file", filename, content, content_type]
                files.append((item[0], (item[2], item[3].encode("latin-1"), item[4])))
    cap.body = b""
    if files is not None:
        resp = client.request(ep["method"], url, headers=[(k, v) for k, v in headers], files=files)
        content = cap.body
    else:
        resp = client.request(ep["method"], url, headers=[(k, v) for k, v in headers], content=content)
    scope = cap.last
    sent = {
        "method": scope["method"],
        "path": b2s(scope["raw_path"]) if scope.get("raw_path") else scope["path"],
        "query": b2s(scope["query_string"]),
        "headers": [[b2s(k), b2s(v)] for k, v in scope["headers"]],
        "body": base64.b64encode(content).decode() if content is not None else None,
        "path_params": dict(scope.get("path_params") or {}),
    }
    try:
        out = resp.json()
    except ValueError:
        out = {"__text__": resp.text}
    return {"name": r["name"], "sent": sent, "status": resp.status_code, "json": out}


# ---------------------------------------------------------------------------
# the table

INT_VALUES = ["", "0", "1", "-1", "5", "10", "11", "abc", "1.0", "1.5", "-0", " 3", "+4", "1_0", "0x10", "true", "1e3", "٣", "٣٣"]
FLOAT_VALUES = ["", "0", "1", "1.5", "-2.25", ".5", "1e3", "1_0.5", "abc", "1,5", "0x1", "true", " 2.5 "]
STR_VALUES = ["", "a", "ab", "abc", "abcd", "abcde", "hello world", "ü", "0", "null", "A1"]
BOOL_VALUES = ["", "true", "false", "True", "TRUE", "1", "0", "yes", "no", "on", "off", "t", "f", "y", "n", "maybe", "2", "null"]
ASCII_STR_VALUES = ["", "a", "ab", "abc", "abcd", "abcde", "hello world", "0", "null", "A1"]
VALUES = {"int": INT_VALUES, "float": FLOAT_VALUES, "str": STR_VALUES, "bool": BOOL_VALUES}
ASCII_VALUES = {"int": [v for v in INT_VALUES if v.isascii()], "float": FLOAT_VALUES, "str": ASCII_STR_VALUES,
                "bool": BOOL_VALUES}
LIST_CASES = {
    "int": [[], ["1"], ["1", "2"], ["1", "x"], ["x", "y"], ["", "3"], ["3", "3", "3"]],
    "str": [[], ["a"], ["a", "b"], ["", "b"], ["a", "a", "a"], ["abc", "d"]],
    "float": [[], ["1.5"], ["1", "x"]],
    "bool": [[], ["true"], ["true", "x"]],
}


def urlenc(pairs):
    from urllib.parse import quote_plus
    return "&".join(f"{quote_plus(k)}={quote_plus(v)}" for k, v in pairs)


def values_request(name, f, values, eid=None):
    """A request that sends `values` (a list of strings; empty = not sent) for field f."""
    src = f["source"]
    ext = f["external"]
    if src == "query":
        return req(name, query=urlenc([(ext, v) for v in values]))
    if src == "header":
        return req(name, headers=[[ext, v] for v in values])
    if src == "cookie":
        return req(name, cookie="; ".join(f"{ext}={v}" for v in values) if values else None)
    if src == "form" or src == "file":
        return req(name, form=urlenc([(ext, v) for v in values]))
    if src == "path":
        return req(name, path=f"/{eid}/" + (values[0] if values else "x"))
    raise ValueError(src)


def single_field_endpoints():
    n = 0
    sources = ["query", "header", "cookie", "form", "path"]
    types = ["int", "float", "str", "bool", "list[int]", "list[str]", "list[float]", "list[bool]"]
    for src in sources:
        for typ in types:
            is_list = typ.startswith("list[")
            if src == "cookie" and is_list:
                continue
            if src == "path" and is_list:
                continue
            base = typ[5:-1] if is_list else typ
            variants = []
            nm = "p"
            if src == "header":
                nm = "x_p"
            variants.append(("required", dict()))
            if src != "path":
                variants.append(("optional", dict(nullable=True)))
                variants.append(("required_nullable", dict(nullable=True, required=True)))
                if is_list:
                    variants.append(("default_empty", dict(has_default=True, default=[])))
                    variants.append(("default_list", dict(has_default=True, default=[7] if base == "int" else [7.5] if base == "float" else
                                                         [True] if base == "bool" else ["x"])))
                else:
                    dflt = {"int": 5, "float": 2.5, "str": "dflt", "bool": True}[base]
                    variants.append(("default", dict(has_default=True, default=dflt)))
                variants.append(("alias", dict(alias="Alias-P" if src == "header" else "alias_p")))
            # constraints
            cons = None
            if is_list:
                cons = {"min_length": 1, "max_length": 2}
            elif base == "int":
                cons = {"ge": 1, "le": 10}
            elif base == "float":
                cons = {"gt": 0, "lt": 5}
            elif base == "str":
                cons = {"min_length": 2, "max_length": 4}
            if cons:
                variants.append(("constrained", dict(cons=cons)))
            if base == "str" and not is_list:
                variants.append(("pattern", dict(cons={"pattern": "^a"})))
            if base == "int" and not is_list:
                variants.append(("multiple_of", dict(cons={"multiple_of": 5})))
            for vname, kw in variants:
                n += 1
                eid = f"s{n:03d}"
                f = field(nm, src, typ, **kw)
                if src == "path":
                    path = f"/{eid}/{{" + f["external"] + "}"
                else:
                    path = f"/{eid}"
                reqs = []
                if is_list:
                    cases = LIST_CASES[base]
                    for i, vs in enumerate(cases):
                        reqs.append(values_request(f"{src}-{typ}-{vname}-{i}", f, vs, eid))
                else:
                    vals = (ASCII_VALUES if src in ("header", "cookie", "path") else VALUES)[base]
                    if src == "path":
                        vals = [v for v in vals if v and "/" not in v and v.strip() == v]
                    else:
                        reqs.append(values_request(f"{src}-{typ}-{vname}-absent", f, []))
                    for i, v in enumerate(vals):
                        reqs.append(values_request(f"{src}-{typ}-{vname}-{i}", f, [v], eid))
                    if src in ("query", "form") and base in ("int", "str"):
                        reqs.append(values_request(f"{src}-{typ}-{vname}-two", f, ["1", "2"] if base == "int" else ["a", "b"]))
                        reqs.append(values_request(f"{src}-{typ}-{vname}-bad-last", f, ["1", "x"]))
                    if src == "header" and base in ("int", "str"):
                        reqs.append(values_request(f"{src}-{typ}-{vname}-two", f, ["1", "2"] if base == "int" else ["a", "b"]))
                    if src == "header":
                        # header names are case-insensitive
                        up = dict(f)
                        reqs.append(req(f"{src}-{typ}-{vname}-upper", headers=[[f["external"].upper(), "3"]]))
                endpoint(eid, "GET", path, [f], reqs)


def multi_endpoints():
    # error aggregation and order: path, query, header, cookie
    f1 = field("item_id", "path", "int", cons={"ge": 1})
    f2 = field("q", "query", "int")
    f3 = field("x_token", "header", "int")
    f4 = field("session", "cookie", "int")
    f5 = field("limit", "query", "int", has_default=True, default=10, cons={"le": 100})
    reqs = [
        req("all-ok", path="/m1/3", query="q=1&limit=5", headers=[["x-token", "7"]], cookie="session=9"),
        req("all-bad", path="/m1/0", query="q=a&limit=500", headers=[["x-token", "b"]], cookie="session=c"),
        req("all-missing", path="/m1/3"),
        req("some", path="/m1/x", query="q=2", headers=[["x-token", "7"]]),
    ]
    endpoint("m001", "GET", "/m1/{item_id}", [f1, f2, f3, f4, f5], reqs)

    # a path parameter is always required, even when it is empty ({p:path})
    fp = field("rest", "path", "str")
    endpoint("m002", "GET", "/m2/{rest:path}", [fp], [req("empty", path="/m2/"), req("some", path="/m2/a/b")])

    # no parameters at all
    endpoint("m003", "GET", "/m3", [], [req("plain", query="x=1")])

    # header underscore conversion: explicit alias with underscore is NOT converted
    fh = field("user_agent_x", "header", "str", alias="user_agent_x")
    endpoint("m004", "GET", "/m4", [fh], [
        req("underscore", headers=[["user_agent_x", "u"]]),
        req("dash", headers=[["user-agent-x", "d"]]),
        req("none"),
    ])
    # same query key twice for a list and a scalar field
    fa = field("a", "query", "list[int]")
    fb = field("b", "query", "int")
    endpoint("m005", "GET", "/m5", [fa, fb], [
        req("interleaved", query="a=1&b=2&a=3&b=4"),
        req("bad", query="a=x&b=y&a=z"),
    ])
    # optional list of ints where only some elements are bad
    fl = field("l", "query", "list[int]", nullable=True)
    endpoint("m006", "GET", "/m6", [fl], [req("mixed", query="l=1&l=x&l=3&l=y"), req("none"), req("empty", query="l=")])


def model_endpoints():
    n = 0

    def mk(src, extra, optional=False, with_alias=False, derived_header=False):
        members = [
            member("limit", "int", has_default=True, default=100, cons={"gt": 0, "le": 100}, source=src),
            member("name", "str", source=src),
            member("tag", "str", nullable=True, source=src),
            member("ids", "list[int]", has_default=True, default=[], source=src) if src != "cookie" else
            member("flag", "bool", has_default=True, default=False, source=src),
        ]
        if with_alias:
            members.append(member("alias_name", "str", nullable=True, alias="Alias-Name" if src == "header" else "aliasName", source=src))
        return model_field("data", src, members, extra=extra, optional=optional)

    cases = {
        "query": [
            ("ok", "name=a&limit=5&ids=1&ids=2"),
            ("defaults", "name=a"),
            ("missing", ""),
            ("bad", "name=a&limit=0&ids=x&ids=2"),
            ("empty-name", "name="),
            ("extra", "name=a&other=1&other=2&z=9"),
            ("extra-only", "other=1"),
            ("extra-order", "name=a&z=1&a=2&z=3&b=4"),
            ("alias", "name=a&aliasName=z"),
            ("two-limit", "name=a&limit=3&limit=4"),
        ],
        "header": [
            ("ok", [["name", "a"], ["limit", "5"], ["ids", "1"], ["ids", "2"]]),
            ("defaults", [["name", "a"]]),
            ("missing", []),
            ("bad", [["name", "a"], ["limit", "0"], ["ids", "x"]]),
            ("extra", [["name", "a"], ["x-other", "1"]]),
            ("alias", [["name", "a"], ["Alias-Name", "z"]]),
            ("upper", [["NAME", "a"], ["LIMIT", "7"]]),
        ],
        "cookie": [
            ("ok", "name=a; limit=5; flag=true"),
            ("defaults", "name=a"),
            ("missing", None),
            ("bad", "name=a; limit=0; flag=maybe"),
            ("extra", "name=a; other=1; zz=2"),
            ("alias", "name=a; aliasName=z"),
        ],
        "form": [
            ("ok", "name=a&limit=5&ids=1&ids=2"),
            ("defaults", "name=a"),
            ("missing", ""),
            ("bad", "name=a&limit=0&ids=x&ids=2"),
            ("empty-name", "name=&limit="),
            ("extra", "name=a&other=1&other=2"),
            ("alias", "name=a&aliasName=z"),
        ],
    }
    for src, cs in cases.items():
        for extra in ("ignore", "forbid", "allow"):
            for optional in (False, True):
                for with_alias in (False, True):
                    n += 1
                    eid = f"d{n:03d}"
                    f = mk(src, extra, optional, with_alias)
                    reqs = []
                    for cname, c in cs:
                        r = req(f"{src}-{extra}-{optional}-{with_alias}-{cname}")
                        if src in ("query",):
                            r["query"] = c
                        elif src == "header":
                            r["headers"] = c
                        elif src == "cookie":
                            r["cookie"] = c
                        else:
                            r["form"] = c
                        reqs.append(r)
                    method = "POST" if src == "form" else "GET"
                    endpoint(eid, method, f"/{eid}", [f], reqs)

    # a header model whose members have derived (underscore) names
    members = [
        member("save_data", "bool", source="header"),
        member("if_modified_since", "str", nullable=True, source="header"),
        member("x_tag", "list[str]", has_default=True, default=[], source="header"),
    ]
    f = model_field("data", "header", members, extra="ignore")
    endpoint("d900", "GET", "/d900", [f], [
        req("ok", headers=[["save-data", "true"], ["if-modified-since", "y"], ["x-tag", "one"], ["x-tag", "two"]]),
        req("missing"),
        req("underscore-names", headers=[["save_data", "true"]]),
        req("bad", headers=[["save-data", "maybe"]]),
    ])
    # a model next to ordinary parameters (the model does not count the others as extras)
    members = [member("a", "int", source="query")]
    f = model_field("data", "query", members, extra="forbid")
    g = field("b", "query", "int", has_default=True, default=0)
    endpoint("d901", "GET", "/d901", [f, g], [
        req("sibling", query="a=1&b=2"),
        req("extra", query="a=1&b=2&c=3"),
        req("missing", query="b=2"),
    ])
    # two models of the same source
    m1 = model_field("one", "query", [member("a", "int", source="query")], extra="forbid")
    m2 = model_field("two", "query", [member("b", "int", source="query")], extra="forbid")
    endpoint("d902", "GET", "/d902", [m1, m2], [req("ok", query="a=1&b=2"), req("both-forbid", query="a=1&b=2&c=3"), req("missing")])


def body_endpoints():
    item_members = [
        member("name", "str", cons={"min_length": 1}),
        member("price", "float", cons={"gt": 0}),
        member("tax", "float", nullable=True),
        member("tags", "list[str]", has_default=True, default=[]),
    ]
    item = model_field("item", "body", item_members, extra="ignore")
    opt_item = model_field("item", "body", item_members, extra="ignore", optional=True)
    forbid_item = model_field("item", "body", item_members, extra="forbid")

    ok = {"name": "Foo", "price": 1.5}
    json_cases = [
        ("ok", ok),
        ("full", {"name": "Foo", "price": 1.5, "tax": 0.5, "tags": ["a", "b"]}),
        ("missing", {}),
        ("types", {"name": 1, "price": "x", "tax": "y", "tags": "z"}),
        ("null-fields", {"name": None, "price": None, "tags": None}),
        ("constraints", {"name": "", "price": 0}),
        ("extra", {"name": "Foo", "price": 1, "zzz": [1, 2]}),
        ("list", [1, 2]),
        ("string", "hello"),
        ("number", 5),
        ("null", None),
        ("bool", True),
        ("nested-bad-tags", {"name": "a", "price": 1, "tags": ["a", 2, None]}),
    ]
    raw_cases = [
        ("empty", ""),
        ("invalid-open", "{"),
        ("invalid-trailing", '{"name": "a",}'),
        ("invalid-garbage", "xyz"),
        ("invalid-nan", '{"name": "a", "price": NaN}'),
        ("invalid-trunc", '{"name": "a'),
        ("whitespace", "   "),
        ("invalid-unicode-pos", '{"name": "é", "price": }'),
    ]

    def json_reqs(prefix, cases, content_types=True):
        reqs = [req(f"{prefix}-json-{n}", json_body=v) for n, v in cases]
        for n, t in raw_cases:
            reqs.append(req(f"{prefix}-raw-{n}", text=t, content_type="application/json"))
        reqs.append(req(f"{prefix}-bad-utf8", raw=base64.b64encode(b'{"name": "\xff\xfe"}').decode(), content_type="application/json"))
        reqs.append(req(f"{prefix}-no-body-json-ct", content_type="application/json"))
        reqs.append(req(f"{prefix}-no-body", ))
        if content_types:
            for n, ct in [("plus-json", "application/vnd.api+json"), ("charset", "application/json; charset=utf-8"),
                          ("upper", "APPLICATION/JSON"), ("spaces", "  application/json  ;x=y"),
                          ("text-plain", "text/plain"), ("form", "application/x-www-form-urlencoded"),
                          ("no-slash", "json"), ("two-slash", "application/json/x"), ("app-empty-sub", "application/"),
                          ("text-json", "text/json"), ("app-json-x", "application/jsonx"), ("app-plus", "application/+json"),
                          ("app-x-json", "application/x-json"),
                          ("empty-ct", ""), ("none-ct", None)]:
                reqs.append(req(f"{prefix}-ct-{n}", text=json.dumps(ok), content_type=ct if ct is not None else None))
                if ct == "":
                    pass
            reqs.append(req(f"{prefix}-ct-empty-header", text=json.dumps(ok), headers=[["content-type", ""]]))
        return reqs

    endpoint("b001", "POST", "/b001", [item], json_reqs("single-model", json_cases))
    endpoint("b002", "POST", "/b002", [opt_item], json_reqs("optional-model", json_cases))
    endpoint("b003", "POST", "/b003", [forbid_item], json_reqs("forbid-model", json_cases, False))
    endpoint("b004", "POST", "/b004", [item], json_reqs("single-model-lax", json_cases), strict=False)
    endpoint("b005", "POST", "/b005", [opt_item], json_reqs("optional-model-lax", json_cases), strict=False)

    # scalar and list bodies
    scalar_cases = [("ok", 5), ("str", "5"), ("float", 5.5), ("bad", "x"), ("null", None), ("list", [1]), ("obj", {"a": 1}), ("bool", True)]
    endpoint("b010", "POST", "/b010", [field("n", "body", "int")], json_reqs("scalar-int", scalar_cases, False))
    endpoint("b011", "POST", "/b011", [field("n", "body", "int", nullable=True)], json_reqs("scalar-optional", scalar_cases, False))
    endpoint("b012", "POST", "/b012", [field("n", "body", "int", has_default=True, default=3)], json_reqs("scalar-default", scalar_cases, False))
    list_cases = [("ok", [1, 2]), ("empty", []), ("bad", [1, "x", None]), ("not-list", 1), ("null", None), ("obj", {"a": 1})]
    endpoint("b013", "POST", "/b013", [field("ns", "body", "list[int]")], json_reqs("list-int", list_cases, False))
    endpoint("b014", "POST", "/b014", [field("s", "body", "str", cons={"min_length": 2})],
             json_reqs("scalar-str", [("ok", "ab"), ("short", "a"), ("int", 5), ("null", None)], False))

    # multiple body parameters: always embedded
    multi = [field("a", "body", "int"), field("b", "body", "str", nullable=True), field("c", "body", "list[int]", has_default=True, default=[1])]
    multi_cases = [
        ("ok", {"a": 1, "b": "x", "c": [2]}), ("only-a", {"a": 1}), ("missing", {}), ("bad", {"a": "x", "b": 5, "c": "z"}),
        ("not-object-list", [1]), ("not-object-null", None), ("not-object-str", "x"), ("not-object-int", 5),
        ("null-field", {"a": None, "b": None, "c": None}), ("extra", {"a": 1, "q": 2}),
    ]
    endpoint("b020", "POST", "/b020", multi, json_reqs("multi", multi_cases, False))
    # a single body parameter with embed
    endpoint("b021", "POST", "/b021", [field("a", "body", "int", embed=True)], json_reqs("embed-single", [("ok", {"a": 1}), ("bare", 1), ("missing", {}), ("null", None)], False))
    # body model + scalar
    endpoint("b022", "POST", "/b022", [item, field("importance", "body", "int", has_default=True, default=1)],
             json_reqs("model-and-scalar", [("ok", {"item": ok, "importance": 3}), ("only-item", {"item": ok}), ("flat", ok), ("missing", {}),
                                            ("bad", {"item": {"name": 1}, "importance": "x"})], False))
    # body with query and path parameters together (errors: path, query, then body)
    endpoint("b023", "POST", "/b023/{pid}", [field("pid", "path", "int", cons={"ge": 1}), field("q", "query", "int", has_default=True, default=0), item],
             [req("ok", path="/b023/3", json_body=ok), req("all-bad", path="/b023/0", query="q=x", json_body={"name": ""}),
              req("bad-json", path="/b023/3", text="{", content_type="application/json"),
              req("bad-json-and-path", path="/b023/0", query="q=x", text="{", content_type="application/json")])
    # a raw (non json) content type with a bytes-typed body
    endpoint("b030", "POST", "/b030", [field("raw", "body", "str")], [
        req("json-str", json_body="hello"), req("text-plain", text="hello", content_type="text/plain"),
        req("octet", raw=base64.b64encode(b"\x00\x01abc").decode(), content_type="application/octet-stream"),
        req("no-ct", text="hello"), req("empty", content_type="text/plain")])
    endpoint("b031", "POST", "/b031", [field("raw", "body", "str")], [
        req("text-plain", text="hello", content_type="text/plain"), req("no-ct", text="\"x\""), req("no-ct-bad", text="{")], strict=False)
    # GET with a body is still read
    endpoint("b032", "GET", "/b032", [item], [req("json", json_body=ok), req("none")])


def form_endpoints():
    f_int = field("n", "form", "int")
    f_str = field("s", "form", "str", nullable=True)
    f_list = field("ls", "form", "list[str]")
    f_def = field("d", "form", "int", has_default=True, default=4)
    endpoint("f001", "POST", "/f001", [f_int], [
        req("ok", form="n=1"), req("missing", form=""), req("empty", form="n="), req("bad", form="n=x"), req("two", form="n=1&n=2"),
        req("json-ct", text='{"n": 1}', content_type="application/json"), req("no-body"),
        req("text-plain", text="n=1", content_type="text/plain"), req("plus", form="n=%2B1"), req("charset", form="n=1", content_type="application/x-www-form-urlencoded; charset=utf-8")])
    endpoint("f002", "POST", "/f002", [f_int, f_str, f_list, f_def], [
        req("ok", form="n=1&s=x&ls=a&ls=b&d=9"), req("missing", form=""), req("all-bad", form="n=x&d=y"), req("empty-values", form="n=&s=&ls=&d="),
        req("list-one", form="n=1&ls=a"), req("extra", form="n=1&ls=a&zzz=1")])
    # a single scalar form field is embedded: the key is needed
    endpoint("f003", "POST", "/f003", [field("s", "form", "str")], [req("ok", form="s=hi"), req("missing", form=""), req("empty", form="s=")])
    # file parameters fed by urlencoded text
    endpoint("f010", "POST", "/f010", [field("file", "file", "bytes")], [
        req("text", form="file=abc"), req("empty", form="file="), req("missing", form=""), req("json", json_body={"file": "x"})])
    endpoint("f011", "POST", "/f011", [field("file", "file", "upload")], [
        req("text", form="file=abc"), req("empty", form="file="), req("missing", form="")])
    endpoint("f012", "POST", "/f012", [field("files", "file", "uploads")], [
        req("text", form="files=a&files=b"), req("missing", form=""), req("empty", form="files=")])
    endpoint("f013", "POST", "/f013", [field("files", "file", "bytes_list")], [
        req("text", form="files=a&files=b"), req("missing", form=""), req("one", form="files=a")])
    endpoint("f014", "POST", "/f014", [field("file", "file", "bytes", nullable=True)], [
        req("text", form="file=abc"), req("missing", form=""), req("empty", form="file=")])
    endpoint("f015", "POST", "/f015", [field("file", "file", "bytes", cons={"min_length": 2}), field("note", "form", "str", nullable=True)], [
        req("short", form="file=a&note=x"), req("ok", form="file=ab"), req("missing", form="note=x")])


def T(name, value):
    return [name, "text", value]


def Fl(name, filename, content, ctype="text/plain"):
    return [name, "file", filename, content, ctype]


def multipart_endpoints():
    """multipart/form-data bodies. The Go side cannot parse them through Request.FormData
    until P5-01, so the test replays the recorded body through internal/multipart and hands the
    resulting form to the binder."""
    up = field("f", "file", "upload")
    endpoint("p001", "POST", "/p001", [up], [
        req("ok", multipart=[Fl("f", "a.txt", "hello")]),
        req("two-files-last-wins", multipart=[Fl("f", "a.txt", "one"), Fl("f", "b.txt", "three")]),
        req("missing", multipart=[T("other", "x")]),
        req("empty-input", multipart=[Fl("f", "", "")]),
        req("empty-content-with-name", multipart=[Fl("f", "e.txt", "")]),
        req("text-in-file-position", multipart=[T("f", "abc")]),
        req("empty-text", multipart=[T("f", "")]),
        req("file-then-text", multipart=[Fl("f", "a.txt", "hello"), T("f", "abc")]),
    ])
    endpoint("p002", "POST", "/p002", [field("f", "file", "upload", nullable=True)], [
        req("ok", multipart=[Fl("f", "a.txt", "hello")]),
        req("absent", multipart=[T("x", "1")]),
        req("empty-input", multipart=[Fl("f", "", "")]),
        req("text", multipart=[T("f", "abc")]),
    ])
    endpoint("p003", "POST", "/p003", [field("fs", "file", "uploads")], [
        req("two", multipart=[Fl("fs", "a.txt", "1"), Fl("fs", "b.txt", "22")]),
        req("one", multipart=[Fl("fs", "a.txt", "1")]),
        req("none", multipart=[T("x", "1")]),
        req("only-empty-input", multipart=[Fl("fs", "", "")]),
        req("empty-input-mixed", multipart=[Fl("fs", "", ""), Fl("fs", "a.txt", "1")]),
        req("text-mixed", multipart=[Fl("fs", "a.txt", "1"), T("fs", "abc")]),
        req("texts", multipart=[T("fs", "a"), T("fs", "b")]),
    ])
    endpoint("p004", "POST", "/p004", [field("fs", "file", "uploads", nullable=True)], [
        req("two", multipart=[Fl("fs", "a.txt", "1"), Fl("fs", "b.txt", "22")]),
        req("none", multipart=[T("x", "1")]),
    ])
    endpoint("p005", "POST", "/p005", [field("b", "file", "bytes")], [
        req("ok", multipart=[Fl("b", "a.txt", "hello")]),
        req("text", multipart=[T("b", "plain")]),
        req("empty-input", multipart=[Fl("b", "", "")]),
        req("empty-text", multipart=[T("b", "")]),
        req("missing", multipart=[]),
        req("two", multipart=[Fl("b", "a.txt", "one"), Fl("b", "b.txt", "two")]),
    ])
    endpoint("p006", "POST", "/p006", [field("b", "file", "bytes", cons={"min_length": 3})], [
        req("short", multipart=[Fl("b", "a.txt", "ab")]), req("ok", multipart=[Fl("b", "a.txt", "abc")])])
    endpoint("p007", "POST", "/p007", [field("bs", "file", "bytes_list")], [
        req("two", multipart=[Fl("bs", "a.txt", "1"), Fl("bs", "b.txt", "2")]),
        req("mixed-text", multipart=[Fl("bs", "a.txt", "1"), T("bs", "t")]),
        req("empty-input-mixed", multipart=[Fl("bs", "", ""), Fl("bs", "b.txt", "2")]),
        req("none", multipart=[T("x", "1")]),
    ])
    # form fields and a file in one request
    endpoint("p010", "POST", "/p010", [field("n", "form", "int"), field("f", "file", "upload"), field("note", "form", "str", nullable=True)], [
        req("ok", multipart=[T("n", "5"), Fl("f", "a.txt", "hello"), T("note", "hi")]),
        req("bad-n", multipart=[T("n", "x"), Fl("f", "a.txt", "hello")]),
        req("all-missing", multipart=[T("other", "1")]),
        req("file-in-text-position", multipart=[Fl("n", "n.txt", "5"), Fl("f", "a.txt", "hello")]),
        req("file-in-str-position", multipart=[T("n", "5"), Fl("f", "a.txt", "hello"), Fl("note", "n.txt", "x")]),
        req("order", multipart=[Fl("f", "a.txt", "hello"), T("note", "z"), T("n", "7")]),
        req("empty-n", multipart=[T("n", ""), Fl("f", "a.txt", "hello")]),
    ])
    # text fields of every type, and list fields, sent as multipart
    endpoint("p011", "POST", "/p011", [field("a", "form", "int"), field("ls", "form", "list[str]"), field("ns", "form", "list[int]", nullable=True), field("fl", "form", "float", has_default=True, default=1.5)], [
        req("ok", multipart=[T("a", "1"), T("ls", "x"), T("ls", "y"), T("ns", "3"), T("fl", "2.5")]),
        req("file-in-int", multipart=[Fl("a", "a.txt", "1"), T("ls", "x")]),
        req("file-in-list-str", multipart=[T("a", "1"), T("ls", "x"), Fl("ls", "b.txt", "y"), T("ls", "z")]),
        req("file-in-list-int", multipart=[T("a", "1"), T("ls", "x"), T("ns", "1"), Fl("ns", "n.txt", "2"), T("ns", "q")]),
        req("file-in-float", multipart=[T("a", "1"), T("ls", "x"), Fl("fl", "f.txt", "2")]),
        req("empty-input-in-list", multipart=[T("a", "1"), T("ls", "x"), Fl("ls", "", "")]),
        req("empty-input-in-int", multipart=[Fl("a", "", ""), T("ls", "x")]),
    ])
    # a bool form field and a form model next to files
    endpoint("p012", "POST", "/p012", [field("flag", "form", "bool", has_default=True, default=False), field("f", "file", "upload", nullable=True)], [
        req("file-in-bool", multipart=[Fl("flag", "f.txt", "true")]),
        req("ok", multipart=[T("flag", "true")]),
    ])
    model = model_field("m", "form", [member("name", "str", source="form"), member("ids", "list[int]", has_default=True, default=[], source="form")], extra="ignore")
    endpoint("p013", "POST", "/p013", [model, field("f", "file", "upload", nullable=True)], [
        req("ok", multipart=[T("name", "n"), T("ids", "1"), T("ids", "2"), Fl("f", "a.txt", "x")]),
        req("missing", multipart=[Fl("f", "a.txt", "x")]),
        req("bad", multipart=[T("name", "n"), T("ids", "x")]),
    ])


# ---------------------------------------------------------------------------


def main(out_path):
    single_field_endpoints()
    multi_endpoints()
    model_endpoints()
    body_endpoints()
    form_endpoints()
    multipart_endpoints()

    ids = [e["id"] for e in endpoints]
    assert len(set(ids)) == len(ids), "duplicate endpoint ids"

    apps = {True: FastAPI(), False: FastAPI(strict_content_type=False)}
    for strict, app in apps.items():
        ns = {"Annotated": Annotated, "Optional": Optional, "Query": Query, "Header": Header, "Cookie": Cookie,
              "Path": Path, "Body": Body, "Form": Form, "File": File, "UploadFile": UploadFile, "BaseModel": BaseModel,
              "ConfigDict": ConfigDict, "Field": Field}
        for ep in endpoints:
            if ep["strict"] == strict:
                build_endpoint(app, ep, dict(ns))
    caps = {s: Capture(a) for s, a in apps.items()}
    clients = {s: TestClient(caps[s], raise_server_exceptions=False, follow_redirects=False) for s in apps}

    out = []
    for ep in endpoints:
        results = []
        for r in ep["requests"]:
            res = run_request(clients[ep["strict"]], caps[ep["strict"]], ep, r)
            results.append(res)
        e = {k: v for k, v in ep.items() if k != "requests"}
        e["results"] = results
        out.append(e)
    import fastapi
    doc = {"fastapi": fastapi.__version__, "endpoints": out}
    data = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(out)} endpoints, {sum(len(e['results']) for e in out)} requests -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "bind_golden.json.gz")
