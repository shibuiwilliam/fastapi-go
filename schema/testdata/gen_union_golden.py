#!/usr/bin/env python3
"""Generate the union golden files: what real pydantic does with unions (P1-18).

Three files are written next to this script (all gzip, modification time 0, level
9, so regenerating gives the same bytes):

  union_golden.json.gz            decoding: smart / left_to_right / tagged unions
  union_golden_jsonschema.json.gz JSON Schema (and the FastAPI OpenAPI documents)
  union_golden_encode.json.gz     serialization

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5 and
FastAPI 0.168.4 are the versions compat/python/uv.lock pins; Python 3.13 is fixed
because the ipaddress module of the interpreter is part of what is recorded):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 --with fastapi==0.168.4 python -I gen_union_golden.py

Everything is deterministic (no random input). The Go test is union_golden_test.go;
every Python model here has a Go twin of the same name (ug...) there. The design
under test is docs/design/union.md.

DECODING. A case is TypeAdapter(T).validate_python(json.loads(text), from_attributes=True),
which is how FastAPI validates a request body field (decision D-025), recorded as
the value or as the errors (type, loc, msg, input, ctx). A union result is recorded
with the index of the member that was chosen: {"member": i, "v": <value>}. pydantic
does not say which member produced a value, so every spec is run twice: once as
written (the errors and the value) and once with every member wrapped in an
AfterValidator that boxes the value with its index (the "tagged" variant). The two
runs must agree on success and on the value; the generator stops otherwise. A
member index counts the members without None (a None member is the nullable
wrapper of the Go twin, *UnionN). Specs marked "json" are also run with
validate_json (the strict JSON mode; FastAPI itself never uses it).

The member labels in the errors' loc (int, str, list[int], function-after[...])
are pydantic's get_name(); decisions D-053 and union.md 5.5 say what the Go side
must reproduce. Specs with "unsupported" have no Go twin (union.md 9): they are
recorded for reference.

JSON SCHEMA / OPENAPI. TypeAdapter(T).json_schema(mode=..., ref_template="#/components/schemas/{model}")
for each type, GenerateJsonSchema.generate_definitions for the FastAPI path, and
the openapi.json of small FastAPI applications.

SERIALIZATION. dump_json, jsonable_encoder (fastapi.encoders) and
dump_python(mode="json") of a value, with the options understood by both sides
(exclude_none, exclude_defaults, exclude).
"""
import base64
import datetime as dt
import enum
import gzip
import io
import ipaddress
import json
import os
import sys
import uuid as uuidlib
from functools import partial
from typing import Annotated, Any, Dict, Generic, List, Literal, Optional, Tuple, TypeVar, Union

import pydantic
import pydantic_core
from pydantic import (AfterValidator, BaseModel, ConfigDict, Discriminator, Field, Tag, TypeAdapter,
                      ValidationError, create_model, model_validator)
from pydantic import IPvAnyAddress, IPvAnyNetwork, AnyUrl

HERE = os.path.dirname(os.path.abspath(__file__))
REF = "#/components/schemas/{model}"


# ---------------------------------------------------------------------------
# the member index box and the value / error encoding


class Tagged:
    """A value boxed with the index of the union member that produced it."""
    __slots__ = ("i", "v")

    def __init__(self, i, v):
        self.i = i
        self.v = v


def _box(i, v):
    return Tagged(i, v)


def enc(v, strip=False):
    """The golden's tagged form of a value. strip=True drops the Tagged boxes (to
    compare a tagged run with a plain one)."""
    if isinstance(v, Tagged):
        if strip:
            return enc(v.v, strip)
        return {"member": v.i, "v": enc(v.v)}
    if isinstance(v, enum.Enum):
        return {"enum": enc(v.value, strip)}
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
        return {"model": {name: enc(getattr(v, name), strip) for name in type(v).model_fields}}
    if isinstance(v, (list, tuple)):
        return {"list": [enc(x, strip) for x in v]}
    if isinstance(v, dict):
        return {"dict": [[enc(k, strip), enc(x, strip)] for k, x in v.items()]}
    if v is None:
        return {"none": True}
    return {"repr": repr(v)}


def jsonable(x):
    import math
    if isinstance(x, float) and not math.isfinite(x):
        return "<float:%s>" % repr(x)
    if isinstance(x, (str, int, float, bool)) or x is None:
        return x
    if isinstance(x, (list, tuple)):
        return [jsonable(i) for i in x]
    if isinstance(x, dict):
        return {k: jsonable(v) for k, v in x.items()}
    return repr(x)


def errors_of(e):
    errs = []
    for d in e.errors(include_url=False):
        r = {"type": d["type"], "loc": list(d["loc"]), "msg": d["msg"], "input": jsonable(d["input"])}
        if "ctx" in d:
            r["ctx"] = jsonable(d["ctx"])
        errs.append(r)
    return errs


def run(ta, text, json_mode=False, strip=False):
    try:
        if json_mode:
            v = ta.validate_json(text)
        else:
            v = ta.validate_python(json.loads(text), from_attributes=True)
        return {"v": enc(v, strip)}
    except ValidationError as e:
        return {"e": errors_of(e)}


# ---------------------------------------------------------------------------
# building unions with and without the member index boxes


def U(tag, *members, mode=None, disc=None):
    """Union[members] as pydantic reads it. With tag=True every member (None
    excepted) is wrapped in an AfterValidator that boxes the value with its index
    (function-after keeps the exactness and the fields-set count of its schema)."""
    ms = []
    i = 0
    for m in members:
        if m is None:
            ms.append(type(None))
            continue
        ms.append(Annotated[m, AfterValidator(partial(_box, i))] if tag else m)
        i += 1
    u = Union[tuple(ms)]
    meta = {}
    if mode:
        meta["union_mode"] = mode
    if disc:
        meta["discriminator"] = disc
    return Annotated[u, Field(**meta)] if meta else u


def M(model_name, /, **fields):
    """A model of the given name; a field is an annotation (required) or (annotation, default)."""
    spec = {k: (v if isinstance(v, tuple) else (v, ...)) for k, v in fields.items()}
    return create_model(model_name, **spec)


def Validate(self):  # the name shows in the label: function-after[Validate(), ugValM]
    return self


def ValidateStr(v):
    return v


ValidateStr.__name__ = "Validate"


# the models and enums of the specs (Go twins: schema/union_golden_test.go)
ugA = M("ugA", x=int)
ugB = M("ugB", x=str)
ugItem = M("ugItem", name=str, price=float)
ugCat = M("ugCat", pet_type=Literal["cat"], meows=int)
ugDog = M("ugDog", pet_type=Literal["dog"], barks=float)
ugBird = M("ugBird", pet_type=Literal["bird", "parrot"], wings=int)
ugMCat, ugMDog, ugMBird = ugCat, ugDog, ugBird  # Go: the same fields with discriminator:"" marks
ugV1 = M("ugV1", version=Literal[1], a=str)
ugV2 = M("ugV2", version=Literal[2, 3], b=str)
ugPos = M("ugPos", x=Annotated[int, Field(gt=0)])
ugNeg = M("ugNeg", x=Annotated[int, Field(lt=0)])
ugEx = create_model("ugEx", __config__=ConfigDict(extra="forbid"), x=(int, ...))
ugValM = create_model("ugValM", __validators__={"Validate": model_validator(mode="after")(Validate)}, x=(int, ...))
ugF1 = M("ugF1", a=(int, 0))
ugF2 = M("ugF2", a=(int, 0), b=(int, 0))
ugIn = M("ugIn", a=(int, 0), b=(int, 0))
ugD = M("ugD", inner=Dict[str, int], z=(int, 0))
ugC = M("ugC", inner=ugIn)
ugInA = M("ugInA", a=int)
ugLM = M("ugLM", items=List[ugInA])
ugLD = M("ugLD", items=List[Dict[str, int]])


class ugColor(str, enum.Enum):
    red = "red"
    green = "green"


class ugPrio(enum.IntEnum):
    one = 1
    two = 2
    big = 300


class ugRatio(float, enum.Enum):
    a = 1.5
    b = 2.5


# ---------------------------------------------------------------------------
# the decoding specs

SPECS = []
BASIC = [1, "1", 1.0, 1.5, True, False, 0, -3, "abc", "", "1.5", "true", None, [], [1], ["a"], {}, {"x": 1}]
J = lambda vals: [json.dumps(v, ensure_ascii=False) for v in vals]


def spec(name, mk, inputs, *, json_mode=False, members=None, unsupported=None, note=None):
    assert not any(s["name"] == name for s in SPECS), name
    SPECS.append(dict(name=name, mk=mk, inputs=inputs, json_mode=json_mode, members=members,
                      unsupported=unsupported, note=note))


def W(model_name, /, **fields):
    return M(model_name, **fields)


# --- scalars in smart mode (union.md A.1, 5.1) -------------------------------
for nm, ms in [("int_str", (int, str)), ("str_int", (str, int)), ("int_float", (int, float)),
               ("float_int", (float, int)), ("bool_int", (bool, int)), ("int_bool", (int, bool)),
               ("bool_str", (bool, str)), ("float_str", (float, str)), ("str_float", (str, float)),
               ("bytes_str", (bytes, str)), ("str_bytes", (str, bytes)), ("int_float_str", (int, float, str)),
               ("bool_int_str", (bool, int, str)), ("float_bool", (float, bool))]:
    spec(nm, (lambda ms: lambda tag: U(tag, *ms))(ms), J(BASIC), json_mode=True, members=len(ms))

DATES = ["2020-01-02T03:04:05Z", "2020-01-02", "2020-01-02T03:04:05", 1700000000, "1700000000", "x"]
spec("datetime_str", lambda tag: U(tag, dt.datetime, str), J(BASIC + DATES), json_mode=True, members=2)
spec("str_datetime", lambda tag: U(tag, str, dt.datetime), J(BASIC + DATES), json_mode=True, members=2)
UUIDS = ["12345678-1234-5678-1234-567812345678", "12345678123456781234567812345678",
         "urn:uuid:12345678-1234-5678-1234-567812345678", "{12345678-1234-5678-1234-567812345678}", "1234"]
spec("uuid_str", lambda tag: U(tag, uuidlib.UUID, str), J(BASIC + UUIDS), json_mode=True, members=2)
spec("str_uuid", lambda tag: U(tag, str, uuidlib.UUID), J(BASIC + UUIDS), json_mode=True, members=2)
spec("uuid_int", lambda tag: U(tag, uuidlib.UUID, int), J(BASIC + UUIDS), json_mode=True, members=2)
COLORS = ["red", "green", "blue", "RED", "Red ", 1, None, ["red"]]
spec("enum_str", lambda tag: U(tag, ugColor, str), J(COLORS + BASIC), json_mode=True, members=2)
spec("str_enum", lambda tag: U(tag, str, ugColor), J(COLORS + BASIC), json_mode=True, members=2)
PRIOS = [1, 2, 300, 3, "1", "2", 1.0, 2.0, 1.5, True, "x", None, 0, -1, "300", [1]]
spec("prio_int", lambda tag: U(tag, ugPrio, int), J(PRIOS), json_mode=True, members=2)
spec("int_prio", lambda tag: U(tag, int, ugPrio), J(PRIOS), json_mode=True, members=2)
spec("prio_str", lambda tag: U(tag, ugPrio, str), J(PRIOS), json_mode=True, members=2)
RATIOS = [1.5, 2.5, 3.0, 1, 2, "1.5", "2.5", "x", None, True]
spec("ratio_float", lambda tag: U(tag, ugRatio, float), J(RATIOS), json_mode=True, members=2)
spec("float_ratio", lambda tag: U(tag, float, ugRatio), J(RATIOS), json_mode=True, members=2)
IPS = ["1.2.3.4", "::1", "10.0.0.1/8", "x", 1, None, "1.2.3.256", "fe80::1%eth0", ""]
spec("ip_str", lambda tag: U(tag, IPvAnyAddress, str), J(IPS), json_mode=True, members=2)
spec("str_ip", lambda tag: U(tag, str, IPvAnyAddress), J(IPS), json_mode=True, members=2)
spec("ip_int", lambda tag: U(tag, IPvAnyAddress, int), J(IPS), json_mode=True, members=2)
NETS = ["10.0.0.0/8", "10.0.0.1/8", "::/0", "x", 1, None, "10.0.0.0/33", "1.2.3.4"]
spec("net_str", lambda tag: U(tag, IPvAnyNetwork, str), J(NETS), json_mode=True, members=2)
spec("net_ip", lambda tag: U(tag, IPvAnyNetwork, IPvAnyAddress), J(NETS), json_mode=True, members=2)
URLS = ["http://example.com", "https://example.com/a?b=c#d", "example.com", "x", 1, None, "mailto:a@b.c", ""]
spec("url_str", lambda tag: U(tag, AnyUrl, str), J(URLS), json_mode=True, members=2)
spec("str_url", lambda tag: U(tag, str, AnyUrl), J(URLS), json_mode=True, members=2)
DURS = [1.5, 1, "PT1S", "P1D", "1.5", "00:00:01", "x", None, True, "1 day", 0, -1]
spec("dur_float", lambda tag: U(tag, dt.timedelta, float), J(DURS), json_mode=True, members=2)
spec("float_dur", lambda tag: U(tag, float, dt.timedelta), J(DURS), json_mode=True, members=2)
spec("dur_str", lambda tag: U(tag, dt.timedelta, str), J(DURS), json_mode=True, members=2)

# --- containers (A.1, A.2) ---------------------------------------------------
LISTS = [[], [1], ["1"], [1, "a"], ["a", 1], [1.5], [True], [None], [[1]], "x", 1, None, {}, {"a": 1}, [1, 2, 3], ["a", "b"]]
spec("list_int_list_str", lambda tag: U(tag, List[int], List[str]), J(LISTS), json_mode=True, members=2)
spec("list_str_list_int", lambda tag: U(tag, List[str], List[int]), J(LISTS), json_mode=True, members=2)
spec("tuple2_list", lambda tag: U(tag, Tuple[int, int], List[int]), J(LISTS + [[1, 2, 3], [1, "2"], ["1", "2"]]),
     json_mode=True, members=2)
spec("list_tuple2", lambda tag: U(tag, List[int], Tuple[int, int]), J(LISTS + [[1, 2, 3], [1, "2"]]),
     json_mode=True, members=2)
DICTS = [{}, {"a": 1}, {"a": "x"}, {"a": 1, "b": "x"}, {"1": 1}, [], [1], ["a"], "x", 1, None, {"a": None}, {"a": [1]}]
spec("dict_list", lambda tag: U(tag, Dict[str, int], List[int]), J(DICTS), json_mode=True, members=2)
spec("dict_int_dict_str", lambda tag: U(tag, Dict[str, int], Dict[str, str]), J(DICTS), json_mode=True, members=2)
spec("list_list_opt", lambda tag: U(tag, List[Optional[int]], List[str]), J(LISTS), json_mode=True, members=2)
spec("list_or_scalar", lambda tag: U(tag, List[int], int), J(BASIC + LISTS), json_mode=True, members=2)

# --- null in a union: the nullable wrapper, no "none" label (A.2) -----------------
NULLS = [1, "1", "abc", None, [], [1], 1.5, True, {}]
spec("opt_int_str", lambda tag: Optional[U(tag, int, str)], J(NULLS), json_mode=True, members=2)
spec("none_str_int", lambda tag: U(tag, None, str, int), J(NULLS), json_mode=True, members=2)
spec("int_none_str", lambda tag: U(tag, int, None, str), J(NULLS), json_mode=True, members=2)
spec("opt_int_list", lambda tag: Optional[U(tag, int, List[int])], J(NULLS + ["x", [1, 2]]), json_mode=True, members=2)
spec("opt_ab", lambda tag: Optional[U(tag, ugA, ugB)], J([{"x": 1}, {"x": "1"}, None, [], "x", {}]), members=2)

# --- nested unions are flattened by typing (union.md 4.3 check 3) ---------------
spec("flat3", lambda tag: U(tag, int, str, bytes) if tag else Union[Union[int, str], bytes], J(BASIC), members=3)
spec("flat3_right", lambda tag: U(tag, int, str, bytes) if tag else Union[int, Union[str, bytes]], J(BASIC),
     members=3)
spec("flat4_opt", lambda tag: U(tag, int, None, str, bytes) if tag else Union[Union[int, str], Optional[bytes]],
     J(BASIC), members=3)

# --- unions inside containers (the position in the loc, the nested label) -------
spec("list_of_union", lambda tag: List[U(tag, int, str)],
     J([[1, "a", "2", 1.5, True, None, []], [], [1, 2], "x", None, [[1]]]))
spec("dict_of_union", lambda tag: Dict[str, U(tag, int, str)],
     J([{"a": 1, "b": "x"}, {"a": None}, {"a": 1.5}, {}, [], {"a": [1]}]))
spec("list_union_or_dict", lambda tag: U(tag, List[U(tag, int, str)], Dict[str, int]),
     J([[1, "a"], [None], [[1]], {"a": 1}, {"a": "x"}, "x", None, 1, [1.5]]), members=2)
spec("tuple_of_union", lambda tag: Tuple[U(tag, int, str), U(tag, int, str)],
     J([[1, 1], ["1", "1"], [1.5, None], [1], [1, 2, 3], "x"]))

# --- models (A.1 A.2): the member that wins, the field counts -------------------
MODELS = [{"x": 1}, {"x": "1"}, {"x": 1.5}, {"x": True}, {"x": None}, {"x": [1]}, {"y": 1}, {},
          {"x": 1, "y": 2}, [], "x", 1, None, [{"x": 1}], {"x": "abc"}, {"x": 1.0}]
spec("ab", lambda tag: U(tag, ugA, ugB), J(MODELS), members=2)
spec("ba", lambda tag: U(tag, ugB, ugA), J(MODELS), members=2)
spec("a_list_a", lambda tag: U(tag, ugA, List[ugA]), J(MODELS + [[{"x": "q"}, 2], [{"x": 1}, {"x": "z"}], [{"x": 1}]]),
     members=2)
spec("item_list_item", lambda tag: U(tag, ugItem, List[ugItem]),
     J([{"name": "a"}, {"name": "a", "price": 1}, [{"name": "a", "price": 1}], [{"name": "a"}], [], "x", None,
        {"name": "a", "price": "x"}, [{"name": 1, "price": "x"}]]), members=2)
spec("a_dict", lambda tag: U(tag, ugA, Dict[str, int]), J(MODELS + [{"x": 1, "y": 2}]), members=2)
spec("dict_a", lambda tag: U(tag, Dict[str, int], ugA), J(MODELS + [{"x": 1, "y": 2}]), members=2)
spec("a_dictany", lambda tag: U(tag, ugA, Dict[str, Any]), J(MODELS + [{"x": {"y": 1}}]), members=2)
spec("dictany_a", lambda tag: U(tag, Dict[str, Any], ugA), J(MODELS + [{"x": {"y": 1}}]), members=2)
spec("a_str", lambda tag: U(tag, ugA, str), J(MODELS), members=2)
spec("int_a", lambda tag: U(tag, int, ugA), J(MODELS + [2]), members=2)
spec("cat_dog_smart", lambda tag: U(tag, ugCat, ugDog),
     J([{"pet_type": "cat", "meows": 1}, {"pet_type": "dog", "barks": 1.5}, {"pet_type": "cat"}, {"pet_type": "dog"},
        {"pet_type": "bird"}, {"meows": 1}, {"pet_type": "cat", "meows": "x"}, {}, [], "x", None,
        {"pet_type": "cat", "meows": 1, "barks": 2}, {"pet_type": 1}, {"pet_type": None, "barks": 1}]), members=2)
spec("pos_neg", lambda tag: U(tag, ugPos, ugNeg), J([{"x": 5}, {"x": -5}, {"x": 0}, {"x": "7"}, {"x": "-7"},
                                                      {"x": "a"}, {}, None, {"x": 1.5}]), members=2)
spec("a_ex", lambda tag: U(tag, ugA, ugEx), J([{"x": 1}, {"x": 1, "y": 2}, {"x": "q"}, {}, None, [], {"y": 1}]), members=2)
spec("ex_a", lambda tag: U(tag, ugEx, ugA), J([{"x": 1}, {"x": 1, "y": 2}, {"x": "q"}, {}, None, [], {"y": 1}]), members=2)
spec("valm_a", lambda tag: U(tag, ugValM, ugA), J([{"x": 1}, {"x": "1"}, {"x": "q"}, {}, None, []]), members=2)

# field counts: "fields set" (also of nested models) decides between members (A.1)
FS = [{"inner": {"a": 1, "b": 2}}, {"inner": {}}, {"inner": {"a": 1}}, {"inner": {"x": 1}}, {"inner": {"a": 1}, "z": 5},
      {"inner": {"a": "x"}}, {"inner": 1}, {"inner": None}, {}, {"z": 1}, [], None, {"inner": {"a": 1, "b": 2}, "z": 3}]
spec("fs_d_c", lambda tag: U(tag, ugD, ugC), J(FS), members=2)
spec("fs_c_d", lambda tag: U(tag, ugC, ugD), J(FS), members=2)
F12 = [{"a": 1}, {"a": 1, "b": 2}, {"b": 2}, {}, {"a": "x"}, {"a": 1, "b": "x"}, {"c": 1}, None, [], {"a": 0, "b": 0}]
spec("fs_f1_f2", lambda tag: U(tag, ugF1, ugF2), J(F12), members=2)
spec("fs_f2_f1", lambda tag: U(tag, ugF2, ugF1), J(F12), members=2)
LMD = [{"items": [{"a": 1}, {"a": 2}]}, {"items": []}, {"items": [{"a": 1}]}, {"items": [{"x": 1}]},
       {"items": [{"a": "x"}]}, {"items": {}}, {"items": None}, {}, {"items": [1]}, {"items": [{"a": 1, "b": 2}]}]
spec("fs_lm_ld", lambda tag: U(tag, ugLM, ugLD), J(LMD), members=2)
spec("fs_ld_lm", lambda tag: U(tag, ugLD, ugLM), J(LMD), members=2)
# a union inside the member of a union: the inner union adds its fields-set count
ugN1 = lambda tag: M("ugN1", u=U(tag, ugF1, ugF2))
ugN2 = lambda tag: M("ugN2", u=Dict[str, int])
NU = [{"u": {"a": 1, "b": 2}}, {"u": {"a": 1}}, {"u": {"b": 2}}, {"u": {}}, {"u": {"a": "x"}}, {"u": 1}, {}, None,
      {"u": {"c": 1}}]
spec("nested_union_in_model", lambda tag: U(tag, ugN1(tag), ugN2(tag)), J(NU), members=2)
spec("nested_union_in_model_rev", lambda tag: U(tag, ugN2(tag), ugN1(tag)), J(NU), members=2)

# --- left_to_right (A.2): the first member that succeeds ----------------------
L2R = BASIC + [[1, 2], "2", 2.0]
spec("l2r_int_str", lambda tag: W("ugL2R_int_str", v=U(tag, int, str, mode="left_to_right")),
     J([{"v": x} for x in L2R] + [{}, []]), members=2)
spec("l2r_str_int", lambda tag: W("ugL2R_str_int", v=U(tag, str, int, mode="left_to_right")),
     J([{"v": x} for x in L2R]), members=2)
spec("l2r_float_int", lambda tag: W("ugL2R_float_int", v=U(tag, float, int, mode="left_to_right")),
     J([{"v": x} for x in L2R]), members=2)
spec("l2r_bool_int", lambda tag: W("ugL2R_bool_int", v=U(tag, bool, int, mode="left_to_right")),
     J([{"v": x} for x in L2R]), members=2)
spec("l2r_int_list", lambda tag: W("ugL2R_int_list", v=U(tag, int, List[int], mode="left_to_right")),
     J([{"v": x} for x in ["x", 1, [1], ["1"], [1, "a"], None, "1", {}]]), members=2)
spec("l2r_ab", lambda tag: W("ugL2R_ab", v=U(tag, ugA, ugB, mode="left_to_right")),
     J([{"v": x} for x in MODELS]), members=2)
spec("l2r_ba", lambda tag: W("ugL2R_ba", v=U(tag, ugB, ugA, mode="left_to_right")),
     J([{"v": x} for x in MODELS]), members=2)
spec("l2r_opt", lambda tag: W("ugL2R_opt", v=(Optional[U(tag, int, str, mode="left_to_right")], None)),
     J([{"v": x} for x in [1, "1", None, "abc", []]] + [{}]), members=2)
spec("smart_explicit", lambda tag: W("ugSmart", v=U(tag, int, str, mode="smart")),
     J([{"v": x} for x in L2R]), members=2)

# --- tagged unions (A.2): the tag, the loc, the three errors ------------------
PET = [{"pet_type": "cat", "meows": 1}, {"pet_type": "dog", "barks": 1.5}, {"pet_type": "dog", "barks": 1},
       {"pet_type": "cat", "meows": "x"}, {"pet_type": "cat"}, {"pet_type": "dog"}, {"pet_type": "dog", "barks": "x"},
       {"pet_type": "cat", "meows": 1, "extra": True}, {"pet_type": "bird"}, {"pet_type": "CAT", "meows": 1},
       {"pet_type": "cat ", "meows": 1}, {"pet_type": ""}, {"meows": 1}, {}, "x", None, [], 1, 1.5, True,
       {"pet_type": 1}, {"pet_type": 1.5}, {"pet_type": True}, {"pet_type": False}, {"pet_type": None},
       {"pet_type": [1, 2]}, {"pet_type": {"a": 1}}, {"pet_type": []}, {"pet_type": {}}, {"pet_type": "bird", "meows": 1},
       {"pet_type": "cat", "meows": None}, {"pet_type": "cat", "meows": 1.5}, {"pet_type": "cat", "meows": "1"},
       [{"pet_type": "cat", "meows": 1}], {"PET_TYPE": "cat"}, {"pet_type": "cat", "meows": 1, "pet_type2": "x"}]
spec("disc_pet", lambda tag: U(tag, ugCat, ugDog, disc="pet_type"), J(PET), json_mode=True, members=2)
spec("disc_pet_rev", lambda tag: U(tag, ugDog, ugCat, disc="pet_type"), J(PET), members=2)
spec("disc_pet_opt", lambda tag: Optional[U(tag, ugCat, ugDog, disc="pet_type")], J(PET), members=2)
spec("disc_pet_list", lambda tag: List[U(tag, ugCat, ugDog, disc="pet_type")],
     J([[{"pet_type": "dog", "barks": 1}, {"pet_type": "cat"}], [], [{"pet_type": "bird"}], [{"meows": 1}], [1], ["x"],
        [None], [{"pet_type": "cat", "meows": 1}, {"pet_type": "dog", "barks": 2}], "x", None, {}]))
spec("disc_pet_dict", lambda tag: Dict[str, U(tag, ugCat, ugDog, disc="pet_type")],
     J([{"a": {"pet_type": "dog", "barks": 1}, "b": {"pet_type": "cat"}}, {}, {"a": {"pet_type": "x"}}, {"a": 1},
        [], None]))
spec("disc_three", lambda tag: U(tag, ugCat, ugDog, ugBird, disc="pet_type"),
     J([{"pet_type": "bird", "wings": 2}, {"pet_type": "parrot", "wings": 2}, {"pet_type": "parrot", "wings": "x"},
        {"pet_type": "cat", "meows": 1}, {"pet_type": "owl"}, {"pet_type": "parrot"}, {}, None]), members=3)
# the discriminator on the use site (a field of a model)
spec("disc_site", lambda tag: W("ugSitePet", v=U(tag, ugCat, ugDog, disc="pet_type")),
     J([{"v": p} for p in PET[:12] + PET[12:20]] + [{}, [], None, {"v": {"pet_type": [1]}}]), members=2)
spec("disc_site_opt", lambda tag: W("ugSiteOpt", v=(Optional[U(tag, ugCat, ugDog, disc="pet_type")], None)),
     J([{"v": p} for p in [None, {"pet_type": "cat", "meows": 1}, {"pet_type": "x"}, {}, "x", {"pet_type": "cat"}]] + [{}]),
     members=2)
spec("disc_nested_model", lambda tag: W("ugHolder", owner=W("ugOwner", pet=U(tag, ugCat, ugDog, disc="pet_type"),
                                                            n=(int, 0))),
     J([{"owner": {"pet": {"pet_type": "cat", "meows": "x"}}}, {"owner": {"pet": {"pet_type": "dog", "barks": 1}, "n": 3}},
        {"owner": {"pet": {"pet_type": "x"}}}, {"owner": {"pet": 1}}, {"owner": {}}, {"owner": {"pet": None}}, {}]))
INTV = [{"version": 1, "a": "x"}, {"version": 2, "b": "y"}, {"version": 3, "b": "y"}, {"version": 1, "a": 1},
        {"version": 3, "b": 1}, {"version": 1.0, "a": "x"}, {"version": 2.0, "b": "y"}, {"version": True, "a": "x"},
        {"version": "1"}, {"version": "1", "a": "x"}, {"version": 4}, {"version": 0}, {"version": -1},
        {"version": 1.5}, {"version": None}, {"version": False}, {"version": 1}, {"version": 2}, {}, 1, None,
        {"version": 3.0, "b": "q"}, {"version": [1]}]
spec("disc_int", lambda tag: U(tag, ugV1, ugV2, disc="version"), J(INTV), json_mode=True, members=2)
spec("disc_int_rev", lambda tag: U(tag, ugV2, ugV1, disc="version"), J(INTV), members=2)

# --- the nested-union label: the loc has the label of the union (5.5) ----------
spec("defaults", lambda tag: W("ugDefU", v=(U(tag, int, str), Tagged(0, 1) if tag else 1),
                               w=(Optional[U(tag, int, str)], None)),
     J([{}, {"v": "2"}, {"v": 2}, {"w": None}, {"w": "x"}, {"w": 1}, {"v": None}, {"w": []}, {"v": [1]},
        {"v": "x", "w": "y"}]), members=2)

# --- labels (5.5): Union[X, partner] with null, every member kind ------------
ugShort = Annotated[str, AfterValidator(ValidateStr)]  # named str with a Validate hook
LABELS = [
    ("bool", bool, str), ("int", int, str), ("float", float, str), ("str", str, bool), ("bytes", bytes, str),
    ("datetime", dt.datetime, str), ("timedelta", dt.timedelta, str), ("uuid", uuidlib.UUID, str),
    ("url", AnyUrl, str), ("ip", IPvAnyAddress, str), ("net", IPvAnyNetwork, str),
    ("enum_str", ugColor, str), ("enum_int", ugPrio, str), ("enum_float", ugRatio, str),
    ("list_int", List[int], str), ("list_opt_int", List[Optional[int]], str), ("list_str", List[str], int),
    ("tuple_str2", Tuple[str, str], int), ("tuple_int3", Tuple[int, int, int], str),
    ("dict_str_int", Dict[str, int], str), ("dict_int_list_str", Dict[int, List[str]], str),
    ("list_list_int", List[List[int]], str), ("list_dict", List[Dict[str, int]], str),
    ("model", ugA, str), ("model_ex", ugEx, str), ("model_validate", ugValM, str),
    ("list_model", List[ugA], str), ("dict_model", Dict[str, ugA], str),
    ("str_validate", ugShort, int), ("pos_model", ugPos, str),
]
for nm, member, partner in LABELS:
    extra = [{}, {"x": 1}] if nm.startswith(("model", "list_model", "dict_model", "pos_model")) else []
    spec("label_" + nm, (lambda member, partner: lambda tag: U(tag, member, partner))(member, partner),
         J([None] + extra), members=2)
# member labels inside a nested union (union[...] / nullable[...])
spec("label_list_union", lambda tag: U(tag, List[U(tag, int, str)], bool), J([None, [None], ["a"], [[1]]]), members=2)
spec("label_list_nullable_union", lambda tag: U(tag, List[Optional[U(tag, int, str)]], bool),
     J([None, [None, 1, []], [[]]]), members=2)

# --- scalars of Go's own kinds that pydantic has no twin for are not here ------

# --- unsupported by the Go design (union.md 9): recorded for reference ----------
NO_DISC = "union.md 9 #1: callable discriminator and Tag"
spec("x_callable_disc",
     lambda tag: Annotated[Union[Annotated[ugCat, Tag("cat")], Annotated[ugDog, Tag("dog")]],
                           Discriminator(lambda v: v.get("pet_type") if isinstance(v, dict) else None)],
     J(PET[:6] + [{"pet_type": "bird"}, {}, "x", None]), unsupported=NO_DISC)
spec("x_callable_disc_custom_error",
     lambda tag: Annotated[Union[Annotated[ugCat, Tag("cat")], Annotated[ugDog, Tag("dog")]],
                           Discriminator(lambda v: v.get("pet_type") if isinstance(v, dict) else None,
                                         custom_error_type="bad_pet", custom_error_message="no such pet",
                                         custom_error_context={"k": 1})],
     J(PET[:3] + [{"pet_type": "bird"}, {}, "x", None]), unsupported="union.md 9 #1, #2")
ugBlack = M("ugBlack", pet_type=Literal["cat"], color=Literal["black"], lives=int)
ugWhite = M("ugWhite", pet_type=Literal["cat"], color=Literal["white"], fluff=int)
spec("x_nested_disc",
     lambda tag: Annotated[Union[Annotated[Union[ugBlack, ugWhite], Field(discriminator="color")], ugDog],
                           Field(discriminator="pet_type")],
     J([{"pet_type": "cat", "color": "black", "lives": 9}, {"pet_type": "cat", "color": "white", "fluff": 1},
        {"pet_type": "cat", "color": "red"}, {"pet_type": "cat"}, {"pet_type": "dog", "barks": 1},
        {"pet_type": "bird"}, {}, "x"]), unsupported="union.md 4.3 check 3: a union member is not a union")
spec("x_literal_member", lambda tag: Union[Literal["a", "b"], int],
     J(["a", "b", "c", 1, "1", None, 1.0, True, []]), unsupported="a Literal is not a type: enum tags are on fields")
spec("x_literal_member_str", lambda tag: Union[Literal["a"], str], J(["a", "b", 1, None]),
     unsupported="a Literal is not a type")
spec("x_constrained_int", lambda tag: Union[Annotated[int, Field(gt=0)], str],
     J([1, 0, -1, "1", "x", None, 1.5, True, []]), unsupported="union.md 9 #3: no constraint on a member")
spec("x_constrained_str", lambda tag: Union[Annotated[str, Field(max_length=2)], int],
     J(["a", "abc", 1, "1", None, 1.5, []]), unsupported="union.md 9 #3")
spec("x_constrained_float", lambda tag: Union[Annotated[float, Field(ge=0.5)], bool], J([1, 0.1, 0, "1", None, True, "x"]),
     unsupported="union.md 9 #3")
spec("x_constrained_list", lambda tag: Union[Annotated[List[int], Field(max_length=2)], str],
     J([[1], [1, 2, 3], "x", 1, None]), unsupported="union.md 9 #3")
spec("x_constrained_mixed", lambda tag: Union[Annotated[int, Field(gt=10)], Annotated[int, Field(lt=0)]],
     J([11, -1, 5, "x", None]), unsupported="union.md 9 #3")
spec("x_set_member", lambda tag: Union[set[int], List[str]], J([[1], ["a"], [1, 1], "x", None]),
     unsupported="no set kind")
spec("x_any_member", lambda tag: Union[int, Any], J([1, "x", None]), unsupported="union.md 4.3 check 2: no any member")
spec("x_dup_member", lambda tag: Union[int, int, str], J([1, "x"]), unsupported="union.md 4.3 check 4")
spec("x_nested_union_nullable", lambda tag: Union[int, Optional[str]], J([1, "x", None, []]),
     unsupported="a nullable member (check 1); the Go twin is opt_int_str")


# ---------------------------------------------------------------------------
# generating the decoding golden


def decode_golden():
    out = {}
    stats = {"cases": 0, "json_cases": 0, "json_differs": 0}
    for s in SPECS:
        ta = TypeAdapter(s["mk"](False))
        tta = TypeAdapter(s["mk"](True)) if not s["unsupported"] else None
        results, jresults = [], []
        for text in s["inputs"]:
            r = run(ta, text)
            if tta is not None:
                tr = run(tta, text)
                # the tagged run must agree with the plain one
                assert ("v" in r) == ("v" in tr), (s["name"], text, r, tr)
                if "v" in r:
                    assert enc_strip(r["v"]) == enc_strip(tr["v"]), (s["name"], text, r, tr)
                    r["v"] = tr["v"]
                # the errors of the tagged run are not recorded: their labels read function-after[...]
            results.append(r)
            stats["cases"] += 1
            if s["json_mode"]:
                jr = run(ta, text, json_mode=True)
                if tta is not None:
                    jt = run(tta, text, json_mode=True)
                    assert ("v" in jr) == ("v" in jt), (s["name"], text, jr, jt, "json")
                    if "v" in jr:
                        assert enc_strip(jr["v"]) == enc_strip(jt["v"]), (s["name"], text, jr, jt, "json")
                        jr["v"] = jt["v"]
                jresults.append(jr)
                stats["json_cases"] += 1
                if jr != r:
                    stats["json_differs"] += 1
        tags = None
        for r in results:
            for e in r.get("e", []):
                if e["type"] == "union_tag_invalid" and tags is None:
                    tags = e["ctx"]["expected_tags"]
        mode = "tagged" if s["name"].startswith("disc_") else "left_to_right" if s["name"].startswith("l2r_") else "smart"
        assert (mode == "tagged") == (tags is not None) or s["unsupported"], (s["name"], mode, tags)
        entry = {"inputs": s["inputs"], "results": results, "members": s["members"], "mode": mode,
                 "expected_tags": tags, "unsupported": s["unsupported"], "note": s["note"]}
        if s["json_mode"]:
            entry["json_results"] = jresults
        out[s["name"]] = entry
    return out, stats


def enc_strip(x):
    """Drop the member boxes from an already encoded value."""
    if isinstance(x, dict):
        if set(x) == {"member", "v"}:
            return enc_strip(x["v"])
        return {k: enc_strip(v) for k, v in x.items()}
    if isinstance(x, list):
        return [enc_strip(v) for v in x]
    return x


# ---------------------------------------------------------------------------
# definition errors (union.md 4.3): what pydantic raises when the schema is built


def compile_errors():
    cases = []

    def case(name, build, phrase):
        try:
            build()
        except Exception as e:
            msg = str(e).split("\n")[0]
            assert phrase in msg, (name, phrase, msg)
            cases.append({"name": name, "exception": type(e).__name__, "msg": msg, "phrase": phrase})
            return
        raise SystemExit("compile error case %s did not raise" % name)

    nolit = M("ugNoLit", pet_type=str, z=int)
    nofield = M("ugNoField", z=int)
    dupa = M("ugDupA", pet_type=Literal["cat"], z=int)
    dupb = M("ugDupB", pet_type=Literal["cat", "dog"], z=int)
    case("disc_not_literal", lambda: TypeAdapter(Annotated[Union[ugCat, nolit], Field(discriminator="pet_type")]),
         "needs field 'pet_type' to be of type `Literal`")
    case("disc_missing_field", lambda: TypeAdapter(Annotated[Union[ugCat, nofield], Field(discriminator="pet_type")]),
         "needs a discriminator field for key 'pet_type'")
    case("disc_duplicate_tag", lambda: TypeAdapter(Annotated[Union[dupa, dupb], Field(discriminator="pet_type")]),
         "Value 'cat' for discriminator 'pet_type' mapped to multiple choices")
    case("disc_not_a_model", lambda: TypeAdapter(Annotated[Union[int, ugCat], Field(discriminator="pet_type")]),
         "is not a valid discriminated union variant")
    return cases


# ---------------------------------------------------------------------------
# JSON Schema


ugJsItem = M("ugJsItem", name=str)
T = TypeVar("T")


class ugPage(BaseModel, Generic[T]):
    items: List[T]


def js_cases():
    """name -> annotation (a root type for TypeAdapter)."""
    disc = Annotated[Union[ugCat, ugDog], Field(discriminator="pet_type")]
    disc_int = Annotated[Union[ugV1, ugV2], Field(discriminator="version")]
    disc_three = Annotated[Union[ugCat, ugDog, ugBird], Field(discriminator="pet_type")]
    models = {}
    models["ugJsFields"] = M(
        "ugJsFields",
        a=Union[int, str], b=(Union[int, str], 1), c=(Optional[Union[int, str]], None),
        d=Union[ugJsItem, List[ugJsItem]], e=disc, f=(Optional[disc], None),
        h=Union[ugCat, ugDog], j=Union[int, Optional[str]], l=Union[ugJsItem, None, ugCat],
        m=Union[List[int], List[str]], n=Union[int, float, str], o=Union[dt.datetime, uuidlib.UUID],
        p=Union[ugColor, int], q=Union[Dict[str, int], List[int]], r=disc_int, s=disc_three,
        u=Union[bool, int], v=(Union[int, str], "x"), w=Union[bytes, str],
        x=Annotated[Union[int, str], Field(description="d", title="X title", examples=[1, "a"])],
        y=(Annotated[Union[int, str], Field(deprecated=True)], 1),
        z=Annotated[Union[int, str], Field(union_mode="left_to_right")],
    )
    models["ugJsLists"] = M("ugJsLists", g=List[disc], t=Dict[str, disc], k=(Optional[List[disc]], None))
    models["ugJsOwner"] = M("ugJsOwner", pet=disc, spare=(Optional[disc], None))
    models["ugJsNested"] = M("ugJsNested", pets=List[disc], owner=models["ugJsOwner"])
    models["ugJsDefaultModel"] = M("ugJsDefaultModel", pet=(Union[ugCat, ugDog], ugCat(pet_type="cat", meows=1)),
                                   n=(Optional[Union[ugJsItem, int]], None))
    roots = {
        "int_str": Union[int, str], "str_int": Union[str, int], "opt_int_str": Optional[Union[int, str]],
        "item_list_item": Union[ugJsItem, List[ugJsItem]], "list_int_str": List[Union[int, str]],
        "int_float_str": Union[int, float, str], "bool_int_str": Union[bool, int, str],
        "list_int_list_str": Union[List[int], List[str]], "nested_flat": Union[Union[int, str], bytes],
        "nested_flat_null": Union[Union[int, str], Optional[bytes]], "union_dup": Union[int, int, str],
        "disc_pet": disc, "disc_int": disc_int, "disc_three": disc_three, "disc_opt": Optional[disc],
        "disc_list": List[disc], "disc_dict": Dict[str, disc],
        "smart_cat_dog": Union[ugCat, ugDog], "model_models": Union[ugA, ugB],
        "datetime_uuid": Union[dt.datetime, uuidlib.UUID], "enum_int": Union[ugColor, int],
        "dict_list": Union[Dict[str, int], List[int]], "url_str": Union[AnyUrl, str],
        "page_union": ugPage[Union[int, str]], "page_opt_union": ugPage[Optional[Union[int, str]]],
        "page_page_union": ugPage[ugPage[Union[int, str]]],
        "fields": models["ugJsFields"], "lists": models["ugJsLists"], "owner": models["ugJsOwner"], "nested": models["ugJsNested"],
        "default_model": models["ugJsDefaultModel"], "tuple_union": Tuple[Union[int, str], Union[int, str]],
        "opt_disc_list": Optional[List[disc]],
    }
    return roots


def jsonschema_golden():
    from pydantic.json_schema import GenerateJsonSchema
    cases, defs = {}, {}
    roots = js_cases()
    for name, ann in roots.items():
        cases[name] = {m: json.dumps(TypeAdapter(ann).json_schema(mode=m, ref_template=REF), ensure_ascii=False,
                                     separators=(",", ":")) for m in ("validation", "serialization")}
    # the FastAPI path: one generator for many (type, mode) inputs
    def gen(inputs):
        g = GenerateJsonSchema(ref_template=REF)
        keys = [(k, m, TypeAdapter(a).core_schema) for k, m, a in inputs]
        refmap, definitions = g.generate_definitions([(k, m, cs) for k, m, cs in keys])
        compact = lambda x: json.dumps(x, ensure_ascii=False, separators=(",", ":"))
        return {"roots": {"%s/%s" % (k, m): compact(GenerateJsonSchema().sort(refmap[(k, m)])) for k, m, _ in keys},
                "defs": compact(definitions)}
    owner = roots["owner"]
    defs["owner_modes"] = gen([("in", "validation", owner), ("out", "serialization", owner)])
    defs["disc_shared"] = gen([("a", "validation", roots["disc_pet"]), ("b", "validation", roots["disc_list"]),
                               ("c", "serialization", roots["nested"])])
    defs["union_generic"] = gen([("a", "validation", roots["page_union"]), ("b", "serialization", roots["page_opt_union"])])
    return {"cases": cases, "defs": defs}


def openapi_golden():
    from fastapi import Body, FastAPI, Query
    out = {}
    disc = Annotated[Union[ugCat, ugDog], Body(discriminator="pet_type")]

    app = FastAPI()

    @app.post("/u")
    def u(item: Union[ugA, ugB]):
        return {}

    @app.post("/d")
    def d(pet: disc):
        return {}

    @app.get("/q")
    def q(v: Union[int, str] = Query()):
        return {}

    @app.get("/ql")
    def ql(v: Union[List[int], int] = Query()):
        return {}

    @app.get("/qopt")
    def qopt(v: Optional[Union[int, str]] = Query(None)):
        return {}

    @app.get("/r", response_model=Union[ugCat, ugDog])
    def r():
        return {}

    @app.get("/rd", response_model=Annotated[Union[ugCat, ugDog], Field(discriminator="pet_type")])
    def rd():
        return {}

    @app.get("/rl", response_model=List[Union[ugA, ugB]])
    def rl():
        return []

    @app.get("/items/{item_id}", response_model=Union[ugItem, ugA])
    def items(item_id: str):
        return {}

    @app.post("/lst")
    def lst(item: Union[ugItem, List[ugItem]]):
        return {}

    out["app"] = json.dumps(app.openapi(), ensure_ascii=False, separators=(",", ":"))
    return out


# ---------------------------------------------------------------------------
# serialization


def enc_cases():
    from fastapi.encoders import jsonable_encoder
    ugNoneM = M("ugNoneM", a=(Optional[int], None), b=int)
    ugEncDef = M("ugEncDef", u=(Union[int, str], 1), n=(int, 0))
    ugEncOpt = M("ugEncOpt", u=(Optional[Union[int, str]], None), v=int)
    ugEncAll = M("ugEncAll", u=Union[int, str], m=Union[ugItem, List[ugItem]], o=(Optional[Union[int, str]], None))
    ugEncNest = M("ugEncNest", items=List[Union[ugA, ugB]], pet=Annotated[Union[ugCat, ugDog], Field(discriminator="pet_type")])
    ugEncTime = M("ugEncTime", t=Union[dt.datetime, str], i=Union[uuidlib.UUID, int])
    disc = Annotated[Union[ugCat, ugDog], Field(discriminator="pet_type")]
    UTC = dt.timezone.utc
    cases = []

    def case(name, ann, value, **opts):
        cases.append((name, ann, value, opts))

    case("int_int", Union[int, str], 5)
    case("int_str", Union[int, str], "x")
    case("int_str_digits", Union[int, str], "5")
    case("float_float", Union[float, int], 1.0)
    case("float_int", Union[float, int], 1)
    case("float_half", Union[float, int], 1.5)
    case("bool_bool", Union[bool, int], True)
    case("bool_int", Union[bool, int], 1)
    case("model_a", Union[ugA, ugB], ugA(x=1))
    case("model_b", Union[ugA, ugB], ugB(x="1"))
    case("opt_none", Optional[Union[int, str]], None)
    case("opt_value", Optional[Union[int, str]], "x")
    case("list_of_unions", List[Union[int, str]], [1, "a", 2])
    case("dict_of_unions", Dict[str, Union[int, str]], {"a": 1, "b": "x"})
    case("item_list", Union[ugItem, List[ugItem]], [ugItem(name="a", price=1.5), ugItem(name="b", price=2)])
    case("item_one", Union[ugItem, List[ugItem]], ugItem(name="a", price=1.5))
    case("list_int_dict", Union[List[int], Dict[str, int]], {"a": 1})
    case("list_int_list", Union[List[int], Dict[str, int]], [1, 2])
    case("none_member_model", Union[ugNoneM, int], ugNoneM(a=None, b=1))
    case("none_member_model_none", Union[ugNoneM, int], ugNoneM(a=None, b=1), exclude_none=True)
    case("none_member_model_set", Union[ugNoneM, int], ugNoneM(a=2, b=1), exclude_none=True)
    case("none_in_list", List[Union[ugNoneM, int]], [ugNoneM(a=None, b=1), 3], exclude_none=True)
    case("disc_cat", disc, ugCat(pet_type="cat", meows=3))
    case("disc_dog", disc, ugDog(pet_type="dog", barks=1.5))
    case("disc_list", List[disc], [ugCat(pet_type="cat", meows=3), ugDog(pet_type="dog", barks=2)])
    case("disc_opt", Optional[disc], None)
    case("disc_dict", Dict[str, disc], {"a": ugDog(pet_type="dog", barks=2)})
    case("model_with_union", ugEncAll,
         ugEncAll(u="x", m=[ugItem(name="a", price=1)], o=3))
    case("model_with_union_none", ugEncAll, ugEncAll(u=1, m=ugItem(name="a", price=1)))
    case("model_with_union_exclude_none", ugEncAll, ugEncAll(u=1, m=ugItem(name="a", price=1)), exclude_none=True)
    case("model_opt_exclude_none", ugEncOpt, ugEncOpt(v=1), exclude_none=True)
    case("model_opt_set_exclude_none", ugEncOpt, ugEncOpt(u="a", v=1), exclude_none=True)
    case("model_default_int", ugEncDef, ugEncDef(u=1, n=0), exclude_defaults=True)
    case("model_default_str", ugEncDef, ugEncDef(u="1", n=0), exclude_defaults=True)
    case("model_default_changed", ugEncDef, ugEncDef(u=2, n=1), exclude_defaults=True)
    case("model_default_keep", ugEncDef, ugEncDef(u=1, n=0))
    case("nested_list_pet", ugEncNest, ugEncNest(items=[ugA(x=1), ugB(x="1")], pet=ugDog(pet_type="dog", barks=1.5)))
    case("time_dt", ugEncTime, ugEncTime(t=dt.datetime(2020, 1, 2, 3, 4, 5, tzinfo=UTC),
                                         i=uuidlib.UUID("12345678-1234-5678-1234-567812345678")))
    case("time_str", ugEncTime, ugEncTime(t="x", i=7))
    case("bytes_member", Union[bytes, int], b"abc")
    case("enum_member", Union[ugColor, int], ugColor.red)
    case("enum_prio", Union[ugPrio, str], ugPrio.big)
    case("exclude_price", Union[ugItem, int], ugItem(name="a", price=1.5), exclude={"price": True})
    case("tuple2_member", Union[Tuple[int, int], str], (1, 2))
    case("ip_member", Union[IPvAnyAddress, int], ipaddress.ip_address("1.2.3.4"))
    case("float_big_exp", Union[float, str], 1e20)
    case("float_exp", Union[float, str], 1.5e-7)

    out = []
    for name, ann, value, opts in cases:
        ta = TypeAdapter(ann)
        r = {"name": name, "opts": {k: (v if not isinstance(v, dict) else sorted(
            (kk if not isinstance(vv, set) else kk) for kk, vv in v.items())) for k, v in opts.items()}}
        dump_opts = dict(opts)
        # include / exclude in pydantic's nested-dict form
        jsonable_opts = dict(opts)

        def txt(f):
            try:
                return f()
            except Exception as e:  # recorded: the Go twin must fail too
                return {"error": type(e).__name__}

        r["dump_json"] = txt(lambda: ta.dump_json(value, **dump_opts).decode())
        r["jsonable"] = txt(lambda: json.dumps(jsonable_encoder(value, **jsonable_opts), ensure_ascii=False,
                                               separators=(",", ":"), allow_nan=False))
        r["py_json"] = txt(lambda: json.dumps(ta.dump_python(value, mode="json", **dump_opts), ensure_ascii=False,
                                              separators=(",", ":"), allow_nan=False))
        out.append(r)
    return out


# ---------------------------------------------------------------------------


def write_gz(name, obj):
    raw = (json.dumps(obj, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    with open(os.path.join(HERE, name), "wb") as f:
        f.write(buf.getvalue())


def meta(kind):
    import fastapi
    return {"generator": "schema/testdata/gen_union_golden.py", "kind": kind, "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__, "fastapi": fastapi.__version__,
            "python": sys.version.split()[0]}


def main():
    specs, stats = decode_golden()
    write_gz("union_golden.json.gz", {"meta": meta("decode"), "specs": specs, "compile_errors": compile_errors()})
    write_gz("union_golden_jsonschema.json.gz",
             {"meta": meta("jsonschema"), "ref_template": REF, **jsonschema_golden(), "openapi": openapi_golden()})
    write_gz("union_golden_encode.json.gz", {"meta": meta("encode"), "cases": enc_cases()})
    print("decode: %(cases)d cases, %(json_cases)d json-mode cases (%(json_differs)d differ from python mode)" % stats,
          file=sys.stderr)


if __name__ == "__main__":
    main()
