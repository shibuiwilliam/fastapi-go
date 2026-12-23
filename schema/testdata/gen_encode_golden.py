#!/usr/bin/env python3
"""Generate testdata/encode_golden.json: the reference results of the serializer.

Each case is a (type, value, options) triple that exists twice: here, as pydantic
models and Python values, and in schema/encode_golden_test.go, as Go types and
values with the same name. This file records what the reference implementation
produces for it, in the two ways FastAPI serializes a value:

  "dump_json"  TypeAdapter(annotation).dump_json(value, **options)
               (serialize_response with a response model, the fast path)
  "jsonable"   json.dumps(jsonable_encoder(value, **options), ensure_ascii=False,
               separators=(",", ":"), allow_nan=False)
               (a handler returning an arbitrary value, JSONResponse rendering)

  "py_json"    json.dumps(TypeAdapter(annotation).dump_python(value, mode="json", **options),
               ensure_ascii=False, separators=(",", ":"), allow_nan=False)
               (serialize_response with a response model AND an explicit response_class:
               field.serialize, then the response class renders with json.dumps)

A result is the JSON text, or {"error": "<exception type>"}.

Prerequisite: ``make ref`` (the pinned FastAPI checkout in .ref/fastapi).
Run from this directory (needs uv):

    uv run --no-project --with pydantic==2.14.4 --with starlette==1.10.0 \
        --with annotated-doc --with opentelemetry-api \
        python -I gen_encode_golden.py > encode_golden.json

pydantic 2.14.4 / pydantic-core 2.50.5 are the versions pinned in
compat/python/uv.lock. fastapi.encoders is taken from the pinned reference
commit in .ref/fastapi: the generator copies .ref/fastapi/fastapi to a
temporary directory (the checkout is not installed and must not be written to).

Everything is deterministic; there is no random input. Options understood by
both sides: include / exclude (dotted JSON field paths, "*" for every element),
exclude_none, exclude_unset, exclude_defaults, by_alias.
"""
import datetime as dt
import enum
import importlib.metadata
import ipaddress
import json
import os
import shutil
import subprocess
import sys
import tempfile
import uuid
from typing import Any, Optional

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
REF = os.path.join(ROOT, ".ref", "fastapi")


def _use_pinned_fastapi():
    if not os.path.isdir(os.path.join(REF, "fastapi")):
        sys.exit("missing .ref/fastapi: run `make ref` first")
    tmp = tempfile.mkdtemp(prefix="fastapi-ref-")
    shutil.copytree(
        os.path.join(REF, "fastapi"), os.path.join(tmp, "fastapi"),
        ignore=shutil.ignore_patterns("__pycache__"),
    )
    sys.path.insert(0, tmp)
    return subprocess.check_output(["git", "-C", REF, "rev-parse", "HEAD"], text=True).strip()


FASTAPI_COMMIT = _use_pinned_fastapi()

from fastapi.encoders import jsonable_encoder  # noqa: E402
from pydantic import BaseModel, ConfigDict, Field, TypeAdapter  # noqa: E402
from pydantic import IPvAnyAddress, IPvAnyNetwork  # noqa: E402

UTC = dt.timezone.utc


def tz(hours=0, minutes=0):
    return dt.timezone(dt.timedelta(hours=hours, minutes=minutes))


# ---------------------------------------------------------------------------
# The type palette. Go twins live in encode_golden_test.go (g-prefixed names).
# ---------------------------------------------------------------------------


class Item(BaseModel):
    name: str
    price: float
    tags: list[str] = []


class Order(BaseModel):
    id: int
    items: list[Item]
    main: Item
    meta: dict[str, Item] = {}
    note: Optional[str] = None  # Go: Opt[string]; unset == not passed


class Alias(BaseModel):
    model_config = ConfigDict(populate_by_name=True)
    user_name: str = Field(alias="userName")
    age: int
    no_tag: str


class Scalars(BaseModel):
    b: bool
    i: int
    i8: int
    u8: int
    u64: int
    i64: int
    f: float
    s: str


class Temporal(BaseModel):
    at: dt.datetime
    dur: dt.timedelta


class Pointers(BaseModel):
    item: Optional[Item] = None
    n: Optional[int] = None
    tags: Optional[list[str]] = None


class Nones(BaseModel):
    d: dict[str, Optional[int]]
    l: list[Optional[int]]
    p: Optional[int] = None
    o: Optional[int] = None  # Go: Opt[int]


class Color(str, enum.Enum):
    red = "red"
    green = "green"


class Prio(enum.IntEnum):
    low = 1
    high = 10


class Enums(BaseModel):
    c: Color
    p: Prio
    cs: list[Color]


class Ids(BaseModel):
    id: uuid.UUID
    ip: IPvAnyAddress
    net: IPvAnyNetwork


class WithBytes(BaseModel):
    b: bytes


class Anys(BaseModel):
    a: Any
    m: dict[str, Any]
    l: list[Any]


class Base(BaseModel):
    id: int
    created: str


class Emb(Base):
    extra: str


class Defaults(BaseModel):
    n: int = 5
    s: str = "x"
    f: float = 1.5
    b: bool = False
    tags: list[str] = ["a"]
    opt: Optional[str] = None
    req: int


class Tree(BaseModel):
    name: str
    kids: list["Tree"] = []


Tree.model_rebuild()


def item(name="a", price=1.5, tags=None):
    # tags is always passed: Go has no "fields set" bookkeeping except Opt[T], so
    # a Python field that is left unset has no Go twin.
    return Item(name=name, price=price, tags=tags if tags is not None else [])


ORDER = Order(
    id=1,
    items=[item("a", 1.5, tags=["x"]), item("b", 2)],
    main=item("m", 3),
    meta={"k": item("k", 4)},
)

CASES = []


def case(name, annotation, value, options=None):
    """Record a case. `options` is a list of option dicts (default: one empty)."""
    CASES.append((name, annotation, value, options or [{}]))


# floats ---------------------------------------------------------------------
FLOATS = [
    1.0, 0.5, 100.0, 1e15, 1e16, 1.5e16, 1e21, 1e22, 1e100, 1.2345678901234568e17,
    0.1 + 0.2, 1e-4, 1e-5, 1.5e-5, 9.5e-5, 1e-6, 1.2345e-6, 1e-7, 5e-324,
    1.7976931348623157e308, -0.0, -1.5, -1e-6, -1e-5, -1e16, 3.14159, 2.0**53, 4.35,
    0.07, 123456.789, 1234567.0, 0.000123,
]
case("floats", list[float], FLOATS)
case("float_nan", list[float], [float("nan")])
case("float_inf", list[float], [1.0, float("inf")])
case("float_neg_inf", list[float], [float("-inf")])
case("ints", list[int], [0, -1, 2**63 - 1, -(2**63), 42])
case("uints", list[int], [0, 2**64 - 1, 2**63])
case("strings", list[str], [
    "", "plain", "a\x00b\x01c\x1fd\x7fe", "tab\there\nnewline\rcr\bbs\fff", '"quoted" \\ back',
    "</script> & <b>", "é日本語😀", "  ", "�",
])
case("bools", list[bool], [True, False])

# models: Item / Order ---------------------------------------------------------
OPT_SWEEP = [
    {}, {"exclude_none": True}, {"exclude_unset": True}, {"exclude_defaults": True},
    {"by_alias": False},
]
case("item", Item, item("a", 1.5, tags=["x", "y"]), OPT_SWEEP)
case("item_default_tags", Item, item("a", 1.5), OPT_SWEEP)  # tags == the default []
case("items_list", list[Item], [item("a", 1.5), item("b", 2.5, tags=["t"])],
     [{}, {"exclude_defaults": True}, {"exclude": ["price"]}, {"include": ["name"]}])
case("order", Order, ORDER, OPT_SWEEP + [
    {"include": ["id", "main.name"]},
    {"include": ["items.*.name"]},
    {"include": ["items.0.name"]},
    {"exclude": ["items.*.price"]},
    {"exclude": ["items.1"]},
    {"exclude": ["meta.k.price"]},
    {"include": ["meta.k.name"]},
    {"include": ["main"], "exclude": ["main.price"]},
    {"include": ["main.name"], "exclude": ["main"]},
    {"include": ["main.name"], "exclude": ["main.name"]},
    {"include": ["zzz"]},
    {"exclude": ["id", "note"]},
    {"exclude_none": True, "exclude": ["items"]},
])
case("order_note_none", Order, Order(id=1, items=[], main=item("m", 3), meta={}, note=None), OPT_SWEEP)
case("order_note_set", Order, Order(id=1, items=[], main=item("m", 3), meta={}, note="hi"), OPT_SWEEP)
case("order_note_unset", Order, Order(id=2, items=[item("only", 1)], main=item("m", 3), meta={}),
     [{"exclude_unset": True}, {"exclude_defaults": True}, {"exclude_unset": True, "exclude_none": True}])
case("alias", Alias, Alias(userName="bob", age=3, no_tag="t"), [{}, {"by_alias": False}])
case("scalars", Scalars, Scalars(b=True, i=-7, i8=-128, u8=255, u64=2**64 - 1, i64=-(2**63), f=2, s="s"))
case("scalars_zero", Scalars, Scalars(b=False, i=0, i8=0, u8=0, u64=0, i64=0, f=0.0, s=""))
case("defaults_set", Defaults, Defaults(n=5, s="x", f=1.5, b=False, tags=["a"], opt=None, req=1),
     [{}, {"exclude_defaults": True}, {"exclude_unset": True}])
case("defaults_changed", Defaults, Defaults(n=6, s="y", f=2.5, b=True, tags=[], opt="o", req=2),
     [{}, {"exclude_defaults": True}])
case("embedded", Emb, Emb(id=1, created="c", extra="e"), [{}, {"exclude": ["created"]}])
case("tree", Tree, Tree(name="root", kids=[Tree(name="a", kids=[Tree(name="a1")]), Tree(name="b")]),
     [{}, {"exclude_defaults": True}, {"exclude": ["kids.*.kids"]}])

# temporal ---------------------------------------------------------------------
T1 = dt.datetime(2020, 1, 2, 3, 4, 5, tzinfo=UTC)
T2 = dt.datetime(2020, 1, 2, 3, 4, 5, 123456, tzinfo=UTC)
T3 = dt.datetime(2020, 1, 2, 3, 4, 5, tzinfo=tz(9))
T4 = dt.datetime(2020, 1, 2, 3, 4, 5, 500000, tzinfo=tz(-5, -30))
T5 = dt.datetime(1, 1, 1, tzinfo=UTC)
T6 = dt.datetime(9999, 12, 31, 23, 59, 59, 999999, tzinfo=UTC)
DURS = {
    "90s": dt.timedelta(seconds=90), "1d": dt.timedelta(days=1), "400d": dt.timedelta(days=400),
    "neg1s": dt.timedelta(seconds=-1), "zero": dt.timedelta(0),
    "1500us": dt.timedelta(microseconds=1500), "1h1us": dt.timedelta(hours=1, microseconds=1),
    "neg23h": dt.timedelta(days=-1, seconds=3600),
    "mixed": dt.timedelta(days=1, hours=2, minutes=3, seconds=4, microseconds=5),
    "neg1ms": dt.timedelta(milliseconds=-1), "1h": dt.timedelta(hours=1), "1m": dt.timedelta(minutes=1),
    "365d": dt.timedelta(days=365), "730d": dt.timedelta(days=730),
    "1d12h": dt.timedelta(days=1, hours=12), "59s": dt.timedelta(seconds=59),
    "1d1s": dt.timedelta(days=1, seconds=1), "0.5s": dt.timedelta(milliseconds=500),
    "1.5s": dt.timedelta(seconds=1.5), "neg1d12h": -dt.timedelta(days=1, hours=12),
}
for key, t in {"utc": T1, "utc_micro": T2, "plus9": T3, "minus530_half": T4, "year1": T5, "year9999": T6}.items():
    case("temporal_" + key, Temporal, Temporal(at=t, dur=dt.timedelta(seconds=90)))
for key, d in DURS.items():
    case("dur_" + key, Temporal, Temporal(at=T1, dur=d))
# outside a model (jsonable_encoder: isoformat / total_seconds; dump_json: pydantic)
case("any_times", dict[str, Any], {"at": T1, "at9": T3, "micro": T2, "dur": dt.timedelta(seconds=90),
                                    "neg": dt.timedelta(seconds=-1.5), "n": None})
case("list_times", list[dt.datetime], [T1, T3, T4])
case("list_durs", list[dt.timedelta], [DURS["90s"], DURS["1d"], DURS["1500us"], DURS["neg23h"]])
case("map_time_key", dict[dt.datetime, int], {T1: 1, T3: 2})
case("map_dur_key", dict[dt.timedelta, int], {DURS["90s"]: 1})

# maps ---------------------------------------------------------------------------
case("map_str_int", dict[str, int], {"b": 2, "a": 1, "c": 3, "": 0, "é": 9, "B": 5})
case("map_int_key", dict[int, str], {2: "b", 10: "j", 1: "a", -5: "n"})
case("map_bool_key", dict[bool, int], {True: 1, False: 2})
case("map_float_key", dict[float, int], {1.0: 1, 1.5: 2, 1e16: 3, 1e-5: 4, 1e-6: 5})
case("map_enum_key", dict[Color, int], {Color.red: 1, Color.green: 2})
case("map_uuid_key", dict[uuid.UUID, int], {uuid.UUID(int=1): 1})
case("map_ip_key", dict[ipaddress.IPv4Address, int], {ipaddress.IPv4Address("1.2.3.4"): 1})
case("map_empty", dict[str, int], {})
case("map_nested", dict[str, dict[str, list[int]]], {"x": {"b": [1], "a": []}, "w": {}})
case("map_sa", dict[str, int], {"_sa_instance": 1, "ok": 2, "_s": 3})

# nones ----------------------------------------------------------------------------
NONES_OPTS = [{}, {"exclude_none": True}, {"exclude_defaults": True}, {"exclude_unset": True}]
case("nones", Nones, Nones(d={"a": 1, "b": None}, l=[1, None], p=None), NONES_OPTS)
case("nones_set", Nones, Nones(d={"a": None}, l=[None], p=3, o=4), NONES_OPTS)
case("nones_o_null", Nones, Nones(d={}, l=[], p=None, o=None), NONES_OPTS)
case("nones_nested_dict", dict[str, Any], {"a": None, "b": {"c": None, "d": 1}, "e": [{"f": None}, None]},
     [{}, {"exclude_none": True}])
case("pointers_nil", Pointers, Pointers(), [{}, {"exclude_none": True}, {"exclude_defaults": True}])
case("pointers_set", Pointers, Pointers(item=item("a", 1), n=0, tags=[]),
     [{}, {"exclude_none": True}, {"exclude_defaults": True}])

# enums, ids, bytes ----------------------------------------------------------------------
case("enums", Enums, Enums(c=Color.red, p=Prio.high, cs=[Color.green, Color.red]))
case("enum_top", Color, Color.green)
case("ids", Ids, Ids(id=uuid.UUID("12345678-1234-5678-1234-567812345678"), ip="1.2.3.4", net="10.0.0.0/8"))
case("ids_v6", Ids, Ids(id=uuid.UUID(int=0), ip="2001:db8::1", net="2001:db8::/32"))
case("bytes_ok", WithBytes, WithBytes(b=b"hi \xc3\xa9"))
case("bytes_empty", WithBytes, WithBytes(b=b""))
case("bytes_ctrl", WithBytes, WithBytes(b=b'a\x00b"c\n'))
case("bytes_bad", WithBytes, WithBytes(b=b"\xff\xfe"))
case("bytes_any", dict[str, Any], {"b": b"raw"})

# any ---------------------------------------------------------------------------------
case("anys", Anys, Anys(a=[1, 2.5, "x", None, True], m={"z": 1, "a": {"k": [1.0, 2]}}, l=[{"x": None}, [], {}]),
     [{}, {"exclude_none": True}])
case("any_big", list[Any], [2**63 - 1, -(2**63), 2**64 - 1, 1.0, 1e16, 1e-6])
case("any_scalars", list[Any], [None, True, False, 0, -1, 1.5, "s", [], {}])
case("any_top_none", Any, None)
case("any_top_str", Any, "s")
case("any_top_float", Any, 3.0)

# jsonable_encoder specifics (outside a model include/exclude go to the first level only)
case("dict_inc_nested", dict[str, Any], {"a": {"b": 1, "c": 2}, "d": 3}, [{"include": ["a.b"]}, {"exclude": ["a.b"]}, {"exclude": ["d"]}])
case("list_of_dicts_exc", list[dict[str, int]], [{"a": 1, "b": 2}, {"a": 3, "b": 4}],
     [{"exclude": ["a"]}, {"include": ["a"]}])
case("list_of_models_exc", list[Item], [item("a", 1), item("b", 2)], [{"exclude": ["price"]}])

# ---------------------------------------------------------------------------
# running the reference
# ---------------------------------------------------------------------------


def nest(paths):
    """Dotted paths -> pydantic's nested include/exclude structure."""
    root = {}
    for p in paths:
        segs = [("__all__" if s == "*" else (int(s) if s.isdigit() else s)) for s in p.split(".")]
        node = root
        for i, s in enumerate(segs):
            if i == len(segs) - 1:
                node[s] = True
            else:
                nxt = node.get(s)
                if not isinstance(nxt, dict):
                    nxt = {}
                    node[s] = nxt
                node = nxt
    return root


def kwargs_of(opts):
    # FastAPI passes by_alias=True (response_model_by_alias, jsonable_encoder's
    # default); TypeAdapter.dump_json alone would default to False.
    kw = {"by_alias": True}
    if "include" in opts:
        kw["include"] = nest(opts["include"])
    if "exclude" in opts:
        kw["exclude"] = nest(opts["exclude"])
    for k in ("exclude_none", "exclude_unset", "exclude_defaults", "by_alias"):
        if k in opts:
            kw[k] = opts[k]
    return kw


def run_dump_json(annotation, value, opts):
    try:
        return TypeAdapter(annotation).dump_json(value, **kwargs_of(opts)).decode()
    except Exception as e:  # noqa: BLE001
        return {"error": type(e).__name__}


def run_py_json(annotation, value, opts):
    try:
        py = TypeAdapter(annotation).dump_python(value, mode="json", **kwargs_of(opts))
        return json.dumps(py, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
    except Exception as e:  # noqa: BLE001
        return {"error": type(e).__name__}


def run_jsonable(value, opts):
    try:
        enc = jsonable_encoder(value, **kwargs_of(opts))
        return json.dumps(enc, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
    except Exception as e:  # noqa: BLE001
        return {"error": type(e).__name__}


def main():
    out = []
    for name, annotation, value, options in CASES:
        for opts in options:
            rec = {"name": name, "opts": opts}
            if name == "floats":
                rec["input"] = FLOATS
            rec["dump_json"] = run_dump_json(annotation, value, opts)
            rec["jsonable"] = run_jsonable(value, opts)
            rec["py_json"] = run_py_json(annotation, value, opts)
            out.append(rec)
    meta = {
        "fastapi": "0.168.4",
        "fastapi_commit": FASTAPI_COMMIT,
        "pydantic": importlib.metadata.version("pydantic"),
        "pydantic_core": importlib.metadata.version("pydantic_core"),
        "python": sys.version.split()[0],
    }
    json.dump({"meta": meta, "cases": out}, sys.stdout, ensure_ascii=False, indent=0)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
