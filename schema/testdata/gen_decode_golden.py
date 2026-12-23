#!/usr/bin/env python3
"""Generate decode_golden.json.gz: what real pydantic does with JSON bodies.

Every case is TypeAdapter(T).validate_python(json.loads(text.encode()), from_attributes=True),
which is exactly how FastAPI validates a request body field (decision D-025:
Python mode, lax, from_attributes=True; fastapi/_compat/v2.py ModelField.validate).
The result is recorded as the value or as the list of errors (type, loc, msg,
input, ctx) that errors(include_url=False) gives. The Go test (decode_golden_test.go)
replays every case through schema's decoder.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5 are the
versions FastAPI's uv.lock pins):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_decode_golden.py > decode_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same
bytes. The corpora are hand-written boundary cases plus seeded random JSON, built
from the corpora of gen_lax_golden.py (imported from this directory).

Fixed-width Go integers are modelled with the bounds of decision D-027 D1
(Annotated[int, Field(ge=MIN, le=MAX)]), time.Duration with timedelta bounds.
The Python models below mirror the Go structs of decode_golden_test.go
one to one (field names are the json tag names).
"""
import base64
import datetime as dt
import enum
import gzip
import io
import json
import math
import os
import random
import sys
import typing
import uuid as uuidlib
from typing import Annotated, Any, Dict, List, Literal, Optional, Tuple

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pydantic
import pydantic_core
from pydantic import BaseModel, ConfigDict, Field, TypeAdapter, ValidationError

import gen_lax_golden as lax  # corpora only; its main() is not run

SEED = 20261224
rnd = random.Random(SEED)


# ---------------------------------------------------------------------------
# value and error encoding


def enc(v):
    if isinstance(v, enum.Enum):
        return {"enum": enc(v.value)}
    if isinstance(v, bool):
        return {"bool": v}
    if isinstance(v, int):
        return {"int": str(v)}
    if isinstance(v, float):
        return {"float": repr(v)}
    if isinstance(v, str):
        return {"str": v}
    if isinstance(v, bytes):
        return {"bytes": base64.b64encode(v).decode()}
    if isinstance(v, dt.datetime):
        off = v.utcoffset()
        return {"datetime": [v.year, v.month, v.day, v.hour, v.minute, v.second, v.microsecond],
                "tz": None if off is None else int(off.total_seconds())}
    if isinstance(v, dt.timedelta):
        return {"timedelta_us": v // dt.timedelta(microseconds=1)}
    if isinstance(v, uuidlib.UUID):
        return {"uuid": str(v)}
    if isinstance(v, BaseModel):
        fields = {}
        opt = getattr(type(v), "OPT", ())
        for name in type(v).model_fields:
            val = getattr(v, name)
            if name in opt:
                if name not in v.model_fields_set:
                    fields[name] = {"unset": True}
                    continue
            fields[name] = enc(val)
        return {"model": fields}
    if isinstance(v, (list, tuple)):
        return {"list": [enc(x) for x in v]}
    if isinstance(v, dict):
        return {"dict": [[enc(k), enc(x)] for k, x in v.items()]}
    if v is None:
        return {"none": True}
    return {"repr": repr(v)}


def jsonable(x):
    if isinstance(x, float) and not math.isfinite(x):
        return "<float:%s>" % repr(x)
    if isinstance(x, (str, int, float, bool)) or x is None:
        return x
    if isinstance(x, (list, tuple)):
        return [jsonable(i) for i in x]
    if isinstance(x, dict):
        return {k: jsonable(v) for k, v in x.items()}
    return repr(x)


def run(ta, value):
    try:
        return {"v": enc(ta.validate_python(value, from_attributes=True))}
    except ValidationError as e:
        errs = []
        for d in e.errors(include_url=False):
            r = {"type": d["type"], "loc": list(d["loc"]), "msg": d["msg"], "input": jsonable(d["input"])}
            if "ctx" in d:
                r["ctx"] = jsonable(d["ctx"])
            errs.append(r)
        return {"e": errs}


F32MAX = 3.4028234663852886e38


def float32_case(ta, bounded, value):
    """A Go float32 takes any float (NaN and Inf included) except a finite value
    beyond +-MaxFloat32, which is the error of the bounded model (decision D-027 D1)."""
    r = run(ta, value)
    if "v" in r and r["v"].get("float") is not None:
        f = float(r["v"]["float"])
        if math.isfinite(f) and abs(f) > F32MAX:
            return run(bounded, value)
    return r


# ---------------------------------------------------------------------------
# types

Bounded = lambda lo, hi: Annotated[int, Field(ge=lo, le=hi)]
B32 = Bounded(-2 ** 31, 2 ** 31 - 1)
B64 = Bounded(-2 ** 63, 2 ** 63 - 1)
DMAX = dt.timedelta(microseconds=9223372036854775)
DMIN = dt.timedelta(microseconds=-9223372036854775)
Dur = Annotated[dt.timedelta, Field(ge=DMIN, le=DMAX)]


class StrEnum_(str, enum.Enum):
    RED = "red"
    GREEN = "green"
    QUOTE = "it's"


class IntEnum_(enum.IntEnum):
    ONE = 1
    TWO = 2
    BIG = 300
    NEG = -1


class FloatEnum_(float, enum.Enum):
    A = 1.5
    B = 2.5
    C = 3.0


class Flat(BaseModel):
    name: str
    count: B32
    note: Optional[str] = None
    ratio: float = 1.5
    flag: bool = False


class Nested(BaseModel):
    item: Flat
    items: List[Flat]
    other: Optional[Flat] = None
    tags: List[str] = []
    m: Dict[str, B32] = {}


class Forbid(BaseModel):
    model_config = ConfigDict(extra="forbid")
    a: B32
    b: Optional[B32] = None


class Patch(BaseModel):
    OPT: typing.ClassVar[tuple] = ("name", "age", "tags")
    name: Optional[str] = None
    age: Optional[B32] = None
    tags: Optional[List[str]] = None


class Node(BaseModel):
    value: B32
    children: List["Node"] = []
    next: Optional["Node"] = None


class Rich(BaseModel):
    when: dt.datetime
    span: Dur
    uid: uuidlib.UUID
    color: StrEnum_
    num: IntEnum_
    kind: Literal["red", "green", "it's"]
    level: Literal[1, 2, 300]
    blob: bytes
    data: Any


class Child(BaseModel):
    id: B32
    name: str


class Pair(BaseModel):
    left: Flat
    right: Tuple[B32, B32]
    byid: Dict[B32, Flat]


Node.model_rebuild()

TYPES = {
    # name: (annotation, corpus names)
    "bool": (bool, ["scalar"]),
    "int64": (B64, ["scalar", "int"]),
    "int32": (B32, ["scalar", "int"]),
    "int8": (Bounded(-2 ** 7, 2 ** 7 - 1), ["scalar", "int"]),
    "uint64": (Bounded(0, 2 ** 64 - 1), ["scalar", "int"]),
    "uint8": (Bounded(0, 2 ** 8 - 1), ["scalar", "int"]),
    "float64": (float, ["scalar", "float"]),
    "float32": (float, ["scalar", "float"]),
    "string": (str, ["scalar"]),
    "bytes": (bytes, ["scalar"]),
    "datetime": (dt.datetime, ["scalar", "datetime"]),
    "duration": (Dur, ["scalar", "duration"]),
    "uuid": (uuidlib.UUID, ["scalar", "uuid"]),
    "enum_str": (StrEnum_, ["scalar", "words"]),
    "enum_int": (IntEnum_, ["scalar", "words"]),
    "enum_float": (FloatEnum_, ["scalar", "words"]),
    "lit_str": (Literal["red", "green", "it's"], ["scalar", "words"]),
    "lit_int": (Literal[1, 2, 300], ["scalar", "words"]),
    "lit_bool": (Literal[True], ["scalar"]),
    "lit_float": (Literal[1.5, 2.5], ["scalar", "words"]),
    "lit_uint": (Literal[1, 2], ["scalar", "words"]),
    "ip": (pydantic.IPvAnyAddress, ["scalar", "ip"]),
    "net": (pydantic.IPvAnyNetwork, ["scalar", "net"]),
    "ptr_int": (Optional[B32], ["scalar", "int"]),
    "ptr_str": (Optional[str], ["scalar"]),
    "ptr_list": (Optional[List[B32]], ["scalar"]),
    "any": (Any, ["scalar"]),
    "list_int": (List[B32], ["scalar", "lists"]),
    "list_str": (List[str], ["scalar", "lists"]),
    "list_opt_int": (List[Optional[B32]], ["scalar", "lists"]),
    "list_list_int": (List[List[B32]], ["scalar", "lists"]),
    "tuple3_int": (Tuple[B32, B32, B32], ["scalar", "lists"]),
    "tuple2_int": (Tuple[B32, B32], ["scalar", "lists"]),
    "dict_str_int": (Dict[str, B32], ["scalar", "dicts"]),
    "dict_int_str": (Dict[B32, str], ["scalar", "dicts"]),
    "dict_str_list": (Dict[str, List[B32]], ["scalar", "dicts"]),
    "flat": (Flat, ["scalar", "flat"]),
    "nested": (Nested, ["scalar", "nested"]),
    "forbid": (Forbid, ["scalar", "forbid"]),
    "patch": (Patch, ["scalar", "patch"]),
    "node": (Node, ["scalar", "node"]),
    "rich": (Rich, ["scalar", "rich"]),
    "child": (Child, ["scalar", "child"]),
    "pair": (Pair, ["scalar", "pair"]),
    "list_flat": (List[Flat], ["scalar", "list_flat"]),
}

# ---------------------------------------------------------------------------
# corpora: JSON texts


def jt(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"), allow_nan=False)


SCALAR = [
    "null", "true", "false", "0", "1", "-1", "2", "255", "256", "-129", "127", "128", "-128", "-0", "1.0", "0.0",
    "-0.0", "1.5", "-1.5", "2.0", "3.0", "2.5", "1e3", "1E3", "1e20", "1e400", "-1e400", "1e-400", "3.4028235e38",
    "3.5e38", "1e308", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
    "-9223372036854775809", "18446744073709551615", "18446744073709551616", "99999999999999999999",
    "2147483647", "2147483648", "-2147483648", "-2147483649", "4294967296", "300", "1700000000", "1700000000.5",
    "20000000001", "253402300800", "86399", "86400", "999999999999", "0.1", "1e-7",
    '"0"', '"1"', '"2"', '""', '" "', '"abc"', '"true"', '"false"', '"yes"', '"1.0"', '"1.5"', '"1e3"',
    '" 1 "', '"red"', '"green"', '"Red"', '"a"', '"it\'s"', '"2032-04-23T10:20:30"', '"2032-04-23"',
    '"2032-04-23T10:20:30Z"', '"P1D"', '"1 day"', '"01:02:03"', '"12345678-1234-5678-1234-567812345678"',
    '"127.0.0.1"', '"::1"', '"10.0.0.0/8"', '"http://example.com"', '"é"', '"日本語"', '"a\\u0000b"',
    "1" + "0" * 400, "-1" + "0" * 400, "1" + "0" * 4299, "1" + "0" * 4300, "1" + "0" * 300 + ".5",
    "[]", "[1]", "[1,2]", "[1,2,3]", "[1,2,3,4]", '["a"]', '["1","2","3"]', '["a","b"]', '[1,"a"]', '[1,"a",3]',
    "[null]", "[[]]", "[[1]]", "[[1,2],[3]]", "[{}]", "[1,null,3]", '[1,"x",3.5,null]', "[true,false]",
    "{}", '{"a":1}', '{"a":"x"}', '{"1":"a"}', '{"a":null}', '{"name":"x"}', '{"1":"a","01":"b"}',
    '{"a":[1,2]}', '{"a":["x"]}', '{"a":1,"b":2}', '{"x":1.5}', '{"-1":"a"}', '{"a b":"c"}',
]

INTS = ["-1", "0", "1", "1.0", "1.5", "1e3", "-0.0", "1e20", "-1e20", "9223372036854775807",
        "9223372036854775808", "18446744073709551616", "-9223372036854775809", "1e19", "9.3e18", "4e9", "255", "256",
        "-129", "-128", "128", "127", "65535", "65536"]


def samples(lst, n, seed):
    r = random.Random(seed)
    seen, out = set(), []
    pool = [s for s in lst if isinstance(s, str)]
    r.shuffle(pool)
    for s in pool:
        if s in seen or len(out) >= n:
            continue
        seen.add(s)
        out.append(s)
    return out


def jstrs(lst, n, seed):
    return [jt(s) for s in samples(lst, n, seed)]


LISTS_TXT = [
    "[]", "[1]", "[1,2,3]", "[1,2,3,4]", '[1,"x",3]', '["1","2","3"]', '["x","y","z"]', '[1,2,"x"]', '[1,"x"]',
    '[1,"x",3]', '["a",2]', "[null,null]", "[1.5,2,3]", "[1.0,2.0,3.0]", "[true,1,null]", "[[1],[2,3],[]]",
    "[[1],[\"x\"],{}]", "[[]]", "[[null]]", '[{}]', '"abc"', "{}", "null", "1", "[2147483648]", "[1,2,3,4,5,6,7,8,9]",
    '[1,"a","b","c"]', '[null,"x",1]', '["x",1,2]', '[3,"x"]', '[1,2,3,"x","y"]',
]
for _ in range(80):
    n = rnd.randint(0, 5)
    pool = ["1", "2", "-3", "1.5", "1.0", "null", '"x"', '"7"', "true", "[1]", "{}", "2147483648", '"a"', "[]"]
    LISTS_TXT.append("[" + ",".join(rnd.choice(pool) for _ in range(n)) + "]")

DICTS_TXT = [
    "{}", '{"a":1}', '{"a":1,"b":2}', '{"a":"x"}', '{"a":1,"b":"x","c":null}', '{"1":"a"}', '{"1":"a","2":"b"}',
    '{"x":"a"}', '{"1":1}', '{"01":"a","1":"b"}', '{"1.0":"a"}', '{"1.5":"a"}', '{" 1 ":"a"}', '{"":"a"}',
    '{"a":[1,2]}', '{"a":[1,"x"],"b":["y"]}', '{"a":[]}', '{"a":null}', '{"a":{}}', '{"2147483648":"a"}',
    '{"-1":"a","0":"b"}', '{"a":1,"a":2}', '[]', '[["a",1]]', '"abc"', "null", "1",
    '{"a":1,"b":"x","c":"y","d":4}', '{"b":"x","a":"y"}',
]
for _ in range(60):
    n = rnd.randint(0, 4)
    keys = ["a", "b", "1", "2", "x", "-1", "1.5", "01", ""]
    vals = ["1", '"x"', "null", "[1]", "[]", "1.5", "true", "2147483648", '"1"', "{}"]
    DICTS_TXT.append("{" + ",".join('"%s":%s' % (rnd.choice(keys), rnd.choice(vals)) for _ in range(n)) + "}")


def mutate(doc, r, ops=2):
    """Random edits of a JSON value: delete a key, replace a value, add an extra key,
    swap a value for something of the wrong type, truncate a list."""
    junk = [None, True, False, 0, 1, -1, 1.5, 2 ** 40, "", "x", "1", "2032-04-23", [], [1], {}, {"a": 1}, 1e300]
    doc = json.loads(json.dumps(doc))
    for _ in range(ops):
        paths = []

        def walk(x, p):
            paths.append(p)
            if isinstance(x, dict):
                for k, v in x.items():
                    walk(v, p + [k])
            elif isinstance(x, list):
                for i, v in enumerate(x):
                    walk(v, p + [i])

        walk(doc, [])
        p = r.choice(paths)
        parent = doc
        for k in p[:-1]:
            parent = parent[k]
        op = r.choice(["del", "set", "set", "extra", "trunc"])
        if not p:
            if op == "set":
                doc = r.choice(junk)
            continue
        key = p[-1]
        if op == "del" and isinstance(parent, dict):
            del parent[key]
        elif op == "del" and isinstance(parent, list):
            parent.pop(key)
        elif op == "set":
            parent[key] = r.choice(junk)
        elif op == "extra" and isinstance(parent, dict):
            parent[r.choice(["zz", "extra", "name", "a"])] = r.choice(junk)
        elif op == "trunc" and isinstance(parent[key], list):
            parent[key] = parent[key][: r.randint(0, 2)]
    return doc


def model_corpus(valid, extra, seed, n=140):
    r = random.Random(seed)
    out = [jt(v) for v in valid] + extra
    for _ in range(n):
        out.append(jt(mutate(r.choice(valid), r, r.choice([1, 2, 3]))))
    return out


FLAT = {"name": "a", "count": 1}
FLAT_FULL = {"name": "n", "count": -5, "note": "z", "ratio": 2.5, "flag": True}
FLAT_TXT = model_corpus(
    [FLAT, FLAT_FULL, {"name": "x", "count": 7, "note": None, "ratio": 1, "flag": False}], [
        "{}", '{"name":"a"}', '{"count":1}', '{"name":1,"count":"x"}', '{"name":null,"count":null}',
        '{"name":"a","count":1,"extra":1}', '{"name":"a","count":1.5}', '{"name":"a","count":"1"}',
        '{"name":"a","count":true}', '{"name":"a","count":2147483648}', '{"name":"a","count":1,"ratio":"x"}',
        '{"name":"a","count":1,"ratio":null}', '{"name":"a","count":1,"flag":"yes"}',
        '{"name":"a","count":1,"flag":2}', '{"name":"a","count":1,"note":5}', '{"name":"a","count":1,"note":null}',
        '{"name":"a","count":1,"name":"b"}', '[]', '"x"', '1', 'null', 'true', '[{"name":"a","count":1}]',
        '{"Name":"a","count":1}', '{"name":"a","count":1,"":1}', '{"name":[],"count":{}}',
    ], 11)

NESTED_VALID = [
    {"item": FLAT, "items": []},
    {"item": FLAT, "items": [FLAT, FLAT_FULL], "other": FLAT_FULL, "tags": ["a", "b"], "m": {"k": 1, "j": 2}},
]
NESTED_TXT = model_corpus(NESTED_VALID, [
    "{}", '{"item":{},"items":[{}]}', '{"item":{"name":1},"items":[{"count":"x"},{"name":2,"count":3}]}',
    '{"item":null,"items":null}', '{"item":[],"items":{}}', '{"item":{"name":"a","count":1},"items":[1,"x",null]}',
    '{"item":{"name":"a","count":1},"items":[],"m":{"a":"x","b":1.5}}', '{"item":{"name":"a","count":1},"items":[],"tags":[1,"a",2]}',
    '{"item":{"name":"a","count":1},"items":[],"tags":"abc"}', '{"item":{"name":"a","count":1},"items":[],"other":5}',
    '{"item":{"name":"a","count":1},"items":[],"other":{}}', '{"item":{"name":"a","count":1},"items":[],"m":null}',
], 12, 220)

FORBID_TXT = model_corpus([{"a": 1}, {"a": 1, "b": 2}], [
    "{}", '{"a":1,"c":2}', '{"a":1,"c":2,"d":3}', '{"c":2,"a":1,"b":"x"}', '{"a":"x","c":{"x":1},"b":[]}', '{"z":1,"y":2}',
    '{"a":1,"A":2}', '[]', '"x"', 'null',
], 13)

PATCH_TXT = model_corpus([{}, {"name": "a"}, {"name": None, "age": 3, "tags": ["x"]}, {"tags": None}], [
    "{}", '{"name":null}', '{"age":null}', '{"tags":null}', '{"name":5}', '{"age":"x"}', '{"tags":["a",1]}',
    '{"name":"a","age":1,"tags":[]}', '{"name":null,"age":null,"tags":null}', '{"tags":"x"}', '{"extra":1}',
], 14)

NODE_VALID = [
    {"value": 1},
    {"value": 1, "children": [{"value": 2}, {"value": 3, "children": [{"value": 4}], "next": {"value": 5}}]},
    {"value": 1, "next": {"value": 2, "next": {"value": 3}}},
]
NODE_TXT = model_corpus(NODE_VALID, [
    "{}", '{"value":1,"children":[{}]}', '{"value":1,"next":{"value":"x"}}',
    '{"value":1,"children":[{"value":1,"children":[{"value":"y"}]}]}', '{"value":1,"next":5}',
    '{"value":1,"children":[null]}', '{"value":1,"next":null}',
], 15, 200)


def node_chain(n, key):
    d = {"value": 1}
    for _ in range(n - 1):
        d = {"value": 1, key: [d] if key == "children" else d}
    return jt(d)


# recursion_depth_exceeded: pydantic-core follows 255 definition references
NODE_TXT += [node_chain(n, k) for n in (200, 254, 255, 256, 257, 300) for k in ("next", "children")]
NODE_TXT.append(node_chain(256, "next").replace('"value":1}', '"value":"x"}', 1))

RICH = {"when": "2032-04-23T10:20:30", "span": "PT1H", "uid": "12345678-1234-5678-1234-567812345678",
        "color": "red", "num": 2, "kind": "green", "level": 300, "blob": "hello", "data": {"k": [1, 2.5, None]}}
RICH_TXT = model_corpus([RICH, dict(RICH, when=1700000000, span=3600, color="green", num=1.0, level=1, data=[1, "x"])], [
    "{}", '{"when":null,"span":null,"uid":null,"color":null,"num":null,"kind":null,"level":null,"blob":null}',
    '{"when":"x","span":"x","uid":"x","color":"x","num":"x","kind":"x","level":"x","blob":1,"data":1}',
    '{"when":true,"span":true,"uid":1,"color":1,"num":true,"kind":1,"level":"1","blob":[],"data":null}',
    '{"when":1.5,"span":1.5,"uid":[],"color":[],"num":2.5,"kind":[],"level":2.0,"blob":{},"data":{}}',
    '{"when":"2032-04-23","span":"1 day","uid":"urn:uuid:12345678-1234-5678-1234-567812345678","color":"it\'s","num":"300","kind":"it\'s","level":2,"blob":"","data":true}',
], 16, 200)

CHILD_TXT = model_corpus([{"id": 1, "name": "a"}], [
    "{}", '{"id":"x"}', '{"name":1}', '{"id":1,"name":"a","x":1}', '{"name":"a","id":1}',
], 17, 60)

PAIR_VALID = [{"left": FLAT, "right": [1, 2], "byid": {"1": FLAT, "2": FLAT_FULL}}]
PAIR_TXT = model_corpus(PAIR_VALID, [
    "{}", '{"left":{},"right":[],"byid":{}}', '{"left":1,"right":[1],"byid":[]}', '{"left":{"name":"a","count":1},"right":[1,2,3],"byid":{"x":1}}',
    '{"left":{"name":"a","count":1},"right":["a","b"],"byid":{"1":{},"x":{"name":1}}}',
    '{"left":{"name":"a","count":1},"right":null,"byid":{"2147483648":{"name":"a","count":1}}}',
], 18, 120)

LIST_FLAT_TXT = model_corpus([[FLAT, FLAT_FULL], []], [
    "[{}]", "[{},{}]", '[{"name":"a","count":1},{"name":1},null,[],5]', "{}", "null", '[{"name":"a","count":1}]',
], 19, 80)

NUMBERS_TXT = ["1", "1.0", "1.5", "-1", "0", "1e3", "2", "true", "false", "null", '"1"', '"1.5"', '"x"']

NUMBERS = [
    "9223372036854775807.0", "9.223372036854775807e18", "9.223372036854775808e18", "-9.223372036854775808e18",
    "-9.223372036854775809e18", "9223372036854775806.0", "4.611686018427388e18", "1.8446744073709552e19", "0.5",
    "-0.5", "1e15", "1e16", "-1e16", "123456789.123", "2e10", "20000000000", "20000000001", "19999999999.999999",
    "20000000000.5", "-20000000000", "-20000000001", "-62167219200", "-62167219201", "253402300799",
    "253402300799.999999", "253402300800", "-62167219200000", "-62167219200001", "253402300799999",
    "253402300800000", "1e18", "-1e18", "9223372036854775", "-9223372036854775", "9223372036854", "9223372036854.775807",
    "999999999999999", "86399.5", "-86399.5", "0.000001", "0.0000005", "1e-6", "-0.0000004", "1e9", "1e10", "86400000000",
    "86400000000000", "8.64e13", "8.64e15", "1e-300", "5e-324", "1.7976931348623157e308", "-1.7976931348623157e308",
    "4294967295", "4294967296", "-4294967296", "999999999", "99999999", "255.0", "256.0", "-128.0", "-129.0", "127.0", "128.0",
    "65535.0", "65536.0", "3.0e0", "2147483647.0", "2147483648.0", "-2147483648.0", "-2147483649.0",
]


def rand_value(r, depth=0):
    atoms = ["null", "true", "false", "0", "1", "-1", "2", "1.0", "1.5", "-0.0", "1e3", "300", "255", "256",
             "2147483648", "9223372036854775808", '"x"', '""', '"1"', '"red"', '"1.5"', '"2032-04-23"',
             '"12345678-1234-5678-1234-567812345678"', '"true"', "[]", "{}"]
    if depth >= 2 or r.random() < 0.55:
        return r.choice(atoms)
    if r.random() < 0.5:
        return "[" + ",".join(rand_value(r, depth + 1) for _ in range(r.randint(0, 4))) + "]"
    keys = ["a", "b", "1", "name", "count", "item", "items", "x", "value", "left", "right", "byid", "id", "when",
            "span", "uid", "color", "num", "kind", "level", "blob", "data", "note", "ratio", "flag", "tags", "m", "next",
            "children", "other", "age", "extra"]
    return "{" + ",".join('"%s":%s' % (r.choice(keys), rand_value(r, depth + 1)) for _ in range(r.randint(0, 5))) + "}"


_rr = random.Random(SEED + 99)
RANDOM = [rand_value(_rr) for _ in range(160)]

CORPORA = {
    "scalar": SCALAR + NUMBERS + RANDOM,
    "int": INTS + jstrs(lax.INT, 80, 1),
    "float": jstrs(lax.FLOAT, 80, 2),
    "datetime": jstrs(lax.DATETIME, 90, 3) + ["1700000000", "1700000000.5", "20000000001", "-1", "253402300800",
                                              "-62167219201", "1e11", "1e20", "0", "1.5e9", "true"],
    "duration": jstrs(lax.DURATION, 90, 4) + ["3600", "3600.5", "-1", "0", "1e9", "1e12", "1e20", "86400", "true",
                                              "-9223372036854", "9223372036854", "9223372036855", "1e-7"],
    "uuid": jstrs(lax.UUID, 40, 5),
    "words": jstrs(lax.WORDS, 40, 6) + ["1", "2", "300", "-1", "1.0", "2.0", "300.0", "1.5", "2.5", "3.0", "true",
                                        "false", "0", "0.5", "-1.0", "1e0", "9223372036854775808", "18446744073709551616", "3", "-1e0", "1e20"],
    "ip": jstrs(lax.IP, 60, 7) + ["0", "1", "4294967295", "4294967296", "-1", "1.5", "true", "false", "[]"],
    "net": jstrs(lax.NET, 40, 8) + ["0", "1", "[]"],
    "lists": LISTS_TXT,
    "dicts": DICTS_TXT,
    "flat": FLAT_TXT,
    "nested": NESTED_TXT,
    "forbid": FORBID_TXT,
    "patch": PATCH_TXT,
    "node": NODE_TXT,
    "rich": RICH_TXT,
    "child": CHILD_TXT,
    "pair": PAIR_TXT,
    "list_flat": LIST_FLAT_TXT,
}

# texts that Python's json.loads accepts but Go's parser rejects on purpose
# (decision D-027 D3) or reads differently (lone surrogates)
GO_DIFFERS = ("NaN", "Infinity")


def loads(text):
    """FastAPI parses the body bytes: json.loads(body_bytes) (a BOM is skipped)."""
    return json.loads(text.encode("utf-8"))


def usable(text):
    if any(w in text for w in GO_DIFFERS):
        return False
    try:
        loads(text)
    except ValueError:
        return False
    return True


# ---------------------------------------------------------------------------
# json_invalid: json.loads errors


BAD_JSON = [
    "", " ", "{", "}", "[", "]", '{"a":', '{"a" 1}', '{"a":1 "b":2}', "[1,]", '{"a":1,}', '"abc', '"a\x01"', '"\\q"',
    '"\\u12"', '"\\u12zz"', "1 2", "tru", "nul", "fals", "{1:2}", "{'a':1}", "[1 2]", "[1,,2]", "{,}", "[,]", "01",
    "-", "+1", ".5", "1.", "1e", "1e+", "--1", "0x10", "'x'", "[1]]", "}{", '{"a":1}}', '{"a":1}{', "[1]x", "x",
    "﻿[1]", "\n\n  [1,\n 2,\n x]", '{"a":\n\n}', '["é", x]', '["日本語", tru]', '{"日本":,}', "[\"\\ud83d\\ude00\", x]",
    '"\\u00e9" "x"', "// c\n1", "/* c */ 1", "[1,2,3", '{"a":[1,2', '{"a":"b', '{"a":"b"', '{"a"', '{"a":1', "nan", "NaN1",
    '{"a":1,"b"}', '{"a":1,"b":}', '{"a" :1, "b" 2}', "[1\n,\n,2]", "\t\t[", '"\t"', '"\\"', '"\\u"', "-01", "1_000", "1e5e5",
    "[1,2]\n\n\nx", '{"a":tru}', "[tru,1]", '{"a":1,\n"b":2,\n}', "[\n1,\n2,\n]", '{"é":}', "é", "[é]", '"é',
]
for _ in range(120):
    alpha = '{}[]",:0123456789.-+eEtrufalsn \\\né日'
    BAD_JSON.append("".join(rnd.choice(alpha) for _ in range(rnd.randint(0, 14))))


def json_cases():
    out = []
    for text in BAD_JSON:
        if any(w in text for w in GO_DIFFERS) or "\\ud8" in text.lower():
            continue
        try:
            loads(text)
            out.append({"text": text, "ok": True})
        except json.JSONDecodeError as e:
            out.append({"text": text, "msg": e.msg, "pos": e.pos})
    return out


# ---------------------------------------------------------------------------


def main():
    corp, results = {}, {}
    for name, (ann, cnames) in TYPES.items():
        ta = TypeAdapter(ann)
        seen, ins = set(), []
        for cn in cnames:
            for text in CORPORA[cn]:
                if text in seen or not usable(text):
                    continue
                seen.add(text)
                ins.append(text)
        corp[name] = ins
        if name == "float32":
            bounded = TypeAdapter(Annotated[float, Field(ge=-F32MAX, le=F32MAX)])
            results[name] = [float32_case(ta, bounded, loads(text)) for text in ins]
        else:
            results[name] = [run(ta, loads(text)) for text in ins]
    out = {
        "meta": {
            "generator": "schema/testdata/gen_decode_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
            "mode": "TypeAdapter(T).validate_python(json.loads(text.encode()), from_attributes=True)",
        },
        "inputs": corp,
        "results": results,
        "json_invalid": json_cases(),
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
