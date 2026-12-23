#!/usr/bin/env python3
"""Generate constraint_golden.json.gz: what real pydantic does with constrained
fields (P1-05) and with model_validator(mode="after") hooks (P1-06).

Every case is TypeAdapter(T).validate_python(json.loads(text.encode()), from_attributes=True),
which is how FastAPI validates a request body field (decision D-025). The result
is the value or the errors(include_url=False) list, as in gen_decode_golden.py.
The Go test (constraint_golden_test.go) replays every case through the decoder and,
for a string input, through (*Type).SetFromString as well.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_constraint_golden.py > constraint_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same bytes.

Each spec mirrors one field of the Go struct cgFields (constraint_golden_test.go),
one to one: the name is the json tag, the annotation is what the Go type and tags
mean to pydantic. A fixed-width Go integer is Annotated[int, Field(ge=lo, le=hi)]
with the user's bounds merged into it the way the Go decoder does (the tighter
bound wins, decision D-027 D1: the range of the type is part of the constraints).
"""
import datetime as dt
import gzip
import io
import json
import math
import os
import random
import sys
from typing import Annotated, Any, Dict, List, Optional

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pydantic
import pydantic_core
from pydantic import (AfterValidator, AnyUrl, BaseModel, Field, TypeAdapter, ValidationError,
                      model_validator)
from pydantic_core import PydanticCustomError

import gen_decode_golden as dg  # enc, run, jt, loads, usable; its main() is not run

def jsonable(x):
    """dg.jsonable, but a timedelta is its total_seconds() (a float): that is what
    FastAPI's jsonable_encoder makes of the timedelta pydantic reports as the input
    of a failing duration constraint."""
    if isinstance(x, dt.timedelta):
        return x.total_seconds()
    if isinstance(x, float) and not math.isfinite(x):
        return "<float:%s>" % repr(x)
    if isinstance(x, (str, int, float, bool)) or x is None:
        return x
    if isinstance(x, (list, tuple)):
        return [jsonable(i) for i in x]
    if isinstance(x, dict):
        return {k: jsonable(v) for k, v in x.items()}
    return repr(x)


dg.jsonable = jsonable

SEED = 20261225
rnd = random.Random(SEED)
jt = dg.jt

# ---------------------------------------------------------------------------
# types


def IB(lo, hi, **kw):
    """int with the range of a Go integer type and the user's constraints; the
    tighter of the type's and the user's bound wins (the bound that is looser can
    never be reached by a value the Go type can hold)."""
    kw = dict(kw)
    if "ge" in kw:
        lo = max(lo, kw.pop("ge"))
    if "le" in kw:
        hi = min(hi, kw.pop("le"))
    return Annotated[int, Field(ge=lo, le=hi, **kw)]


I64 = (-2 ** 63, 2 ** 63 - 1)
I32 = (-2 ** 31, 2 ** 31 - 1)
I8 = (-2 ** 7, 2 ** 7 - 1)
U64 = (0, 2 ** 64 - 1)
U8 = (0, 2 ** 8 - 1)
B8 = IB(*I8)
B32 = IB(*I32)

F32MAX = 3.4028234663852886e38
DMAX = dt.timedelta(microseconds=9223372036854775)
DMIN = dt.timedelta(microseconds=-9223372036854775)


def Dur(**kw):
    """time.Duration: timedelta bounds merged with the user's (seconds)."""
    kw = {k: dt.timedelta(seconds=v) for k, v in kw.items()}
    ge, le = DMIN, DMAX
    if "ge" in kw:
        ge = max(ge, kw.pop("ge"))
    if "le" in kw:
        le = min(le, kw.pop("le"))
    return Annotated[dt.timedelta, Field(ge=ge, le=le, **kw)]


class Elem(BaseModel):
    n: B8


class Model(BaseModel):
    a: IB(*I32, ge=1, le=10)
    b: Annotated[str, Field(min_length=2, max_length=5)]
    c: Annotated[List[B8], Field(max_length=2)] = []
    d: Optional[Annotated[float, Field(gt=0)]] = None
    e: Annotated[Dict[str, B8], Field(min_length=1)] = {}
    f: Annotated[str, Field(min_length=1)] = ""
    g: Annotated[List[Elem], Field(min_length=1, max_length=2)] = [Elem(n=1)]


# hooks (P1-06): the Go types are in constraint_golden_test.go


class HkPlain(BaseModel):
    a: B32
    b: B32

    @model_validator(mode="after")
    def _chk(self):
        if self.a == self.b:
            raise ValueError("a must differ from b")
        return self


class HkCustom(BaseModel):
    a: B32
    b: B32

    @model_validator(mode="after")
    def _chk(self):
        if self.a == self.b:
            raise PydanticCustomError("not_different", "{a} equals {b} ({what})", {"a": self.a, "b": self.b, "what": "x"})
        if self.a > self.b:
            raise PydanticCustomError("boom", "it blew up")
        return self


class HkNested(BaseModel):
    a: B32
    b: B32

    @model_validator(mode="after")
    def _chk(self):
        if self.a == self.b:
            raise ValidationError.from_exception_data("HkNested", [
                {"type": "greater_than", "loc": ("a",), "input": self.a, "ctx": {"gt": 3}},
                {"type": "missing", "loc": ("z", "y"), "input": {"q": 1}},
            ])
        return self


class HkWrap(BaseModel):
    x: B32
    items: List[HkPlain]
    one: Optional[HkPlain] = None
    by: Dict[str, HkPlain] = {}


class HkMixed(BaseModel):
    a: IB(*I32, ge=1)
    b: B32

    @model_validator(mode="after")
    def _chk(self):
        if self.a > self.b:
            raise ValueError("a must not exceed b")
        return self


def _even(v):
    if v % 2:
        raise ValueError("not even")
    return v


HkEvenGe = Annotated[IB(*I32, ge=2), AfterValidator(_even)]
HkEvenAny = Annotated[B32, AfterValidator(_even)]


class HkScalars(BaseModel):
    even: HkEvenGe
    evens: List[HkEvenAny] = []


# ---------------------------------------------------------------------------
# corpora

GEN = ["null", "true", "false", '"x"', '""', '" "', "[]", "{}", '"1"', '" 5 "', '"1e3"', '"nan"', '"inf"', '"-inf"',
       "1e400", "-1e400", "1e-400", "9223372036854775807", "9223372036854775808", "18446744073709551615",
       "18446744073709551616", "-9223372036854775808", "-9223372036854775809", "1" + "0" * 30, "-1" + "0" * 30,
       '"1' + "0" * 30 + '"', '"-1' + "0" * 30 + '"', '"+1"', '"1_0"', '"01"', '"1.0"', '"1.5"', '"0x1"']


def fmt(x):
    if isinstance(x, float):
        r = repr(x)
        return r
    return str(x)


def numbers(points, deltas=(-2, -1, -0.5, -1e-9, 0, 1e-9, 0.5, 1, 2), floats=True):
    """JSON texts of numbers near the points, as numbers and as strings."""
    out = []
    for p in points:
        for d in deltas:
            v = p + d
            if not floats and v != int(v):
                continue
            if abs(v) < 1e15 and v == int(v):
                v = int(v)
            out.append(fmt(v))
            out.append(jt(fmt(v)))
            if isinstance(v, int):
                out.append(fmt(float(v)))
    return out


def rand_numbers(n, lo, hi, floats):
    out = []
    for _ in range(n):
        if floats and rnd.random() < 0.5:
            v = round(rnd.uniform(lo, hi), rnd.randint(0, 6))
        else:
            v = rnd.randint(int(lo), int(hi))
        out.append(fmt(v))
        if rnd.random() < 0.3:
            out.append(jt(fmt(v)))
    return out


def int_corpus(points, lo, hi):
    return numbers(points, floats=True) + GEN + rand_numbers(60, lo, hi, False) + \
        ["0", "1", "-1", "2", "4", "5", "10", "-10", "100", "127", "128", "255", "256", "-128", "-129", "1000", "-1000",
         "2147483647", "2147483648", "-2147483648", "-2147483649", "4294967296"]


BIGS = ["9223372036854775806", "9223372036854775807", "9223372036854775808", "9223372036854775809",
        "18446744073709551614", "18446744073709551615", "18446744073709551616", "18446744073709551617",
        "-9223372036854775808", "-9223372036854775809", "100000000000000000000", "100000000000000000001",
        "-100000000000000000000", "-100000000000000000001", "99999999999999999999", "36893488147419103232",
        "36893488147419103231", "55340232221128654848", "0", "1", "-1"]


def big_corpus():
    out = list(BIGS) + [jt(b) for b in BIGS] + GEN
    return out + ["1e19", "1.8446744073709552e19", "9.223372036854776e18", "-1e20"]


def order_dur_corpus():
    pts = [-30, -25, -21, -20, -19, -16, -15, -14, -10, -5, -1, 0, 1, 5, 10, 14, 15, 16, 19, 20, 21, 25, 30]
    out = []
    for p in pts:
        out += [str(p), jt(str(p)), str(p + 0.5), jt("PT%dS" % abs(p) if p >= 0 else "-PT%dS" % abs(p))]
    return out + GEN[:12]


def order_time_corpus():
    pts = [1499999999, 1500000000, 1500000001, 1509999999, 1510000000, 1510000001, 1589999999, 1590000000,
           1590000001, 1599999999, 1600000000, 1600000001, 0, 2000000000]
    out = []
    for p in pts:
        out += [str(p), str(p + 0.5), jt(dt.datetime.fromtimestamp(p, dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")),
                jt(dt.datetime.fromtimestamp(p, dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S"))]
    return out + GEN[:12]


def float_corpus(points, lo, hi):
    return numbers(points) + GEN + rand_numbers(80, lo, hi, True) + \
        ["0", "0.0", "-0.0", "1", "0.1", "0.2", "0.3", "0.30000000001", "0.3000001", "0.7", "0.25", "0.75", "1e-10",
         "3.4028235e38", "3.5e38", "-3.5e38", "1e39", "-1e39", "1e308", "5", "10", "10.5", "100.5", "100.4999"]


STRS = ["", "a", "ab", "abc", "abcd", "abcde", "abcdef", "ABC", "aBc", "123", "12", "1234", "12345", "٣٣", "٣", "日本語",
        "日本", "😀", "😀😀😀", "😀😀😀😀😀", "a b", " ", "  ", "banana", "b-n", "bxn", "b\nn", "x\n", "\n", "a b",
        "é", "éé", "é", "a" * 1000, "1" * 100, "_", "a_b", "ａｂｃ", "１２３", "a1", "1a", "A1b2", "0", "00"]


def str_corpus():
    out = [jt(s) for s in STRS] + GEN + ["0", "1", "1.5", "[]", '["a"]', "{}"]
    alpha = "ab1٣日😀 _\n-é"
    for _ in range(80):
        out.append(jt("".join(rnd.choice(alpha) for _ in range(rnd.randint(0, 8)))))
    return out


TIMES = ["2020-01-01T00:00:00Z", "2020-01-01T00:00:00", "2020-01-01T00:00:00+00:00", "2020-01-01T00:00:01Z",
         "2019-12-31T23:59:59Z", "2019-12-31T23:59:59.999999Z", "2020-01-01T00:00:00.000001Z", "2020-01-01T00:00:00.5Z",
         "2020-01-01", "2019-12-31", "2020-01-02", "2020-01-01T01:00:00+01:00", "2020-01-01T00:00:00-01:00",
         "2019-12-31T23:00:00-01:00", "2019-12-31T23:00:00+01:00", "2020-01-01 00:00:00", "2020-01-01T00:00:00Z ",
         "2020-01-01T12:00:00", "2021-01-01T00:00:00Z", "2019-01-01T00:00:00", "1970-01-01T00:00:00Z",
         "0001-01-01T00:00:00Z", "9999-12-31T23:59:59.999999Z", "2020-09-13T12:26:40Z", "2020-09-13T12:26:39.9Z",
         "2020-09-13T12:26:40.1Z", "2020-09-13T12:26:40", "2020-09-13", "2020-02-30", "x", "", "2020-01-01T25:00:00Z",
         "1577836800", "1577836800.5", "1577836799", "1577836801", "1577836800000", "1577836799999",
         "1577836800001", "1600000000", "1599999999", "1600000000.5", "1600000000.4", "1500000000", "1499999999",
         "20000000000", "20000000001", "-1", "0", "1e3", "1e10"]


def time_corpus():
    out = [jt(s) for s in TIMES] + GEN
    for s in ["1577836800", "1577836800.5", "1577836799", "1577836801", "1600000000", "1599999999", "1500000000",
              "1499999999", "1577836800000", "1577836799999", "1577836800001", "0", "-1", "1e10", "1e9", "2e10",
              "20000000001", "1600000000.5", "1600000000.4999999", "1500000000.5"]:
        out.append(s)
    for _ in range(60):
        ts = rnd.randint(1400000000, 1700000000) + rnd.choice([0, 0, 0.5, 0.25])
        out.append(fmt(ts))
        out.append(jt(dt.datetime.fromtimestamp(ts, dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")
                      + rnd.choice(["", "Z", "+01:00", "-05:30"])))
    return out


DURS = ["PT5S", "PT6S", "PT4S", "PT4.999999S", "PT5.000001S", "PT5.5S", "PT10S", "PT15S", "PT3S", "-PT3S", "-PT10S",
        "PT0S", "P1D", "P1DT1H", "PT1H", "PT3600S", "PT3601S", "PT3599.999999S", "PT1.5S", "PT1.4S", "PT1.6S", "PT0.5S",
        "PT-5S", "P-1D", "1 day", "1 day, 0:00:05", "00:00:05", "00:00:10", "0:00:06", "-1 day, 23:59:55", "P1W",
        "P1Y", "PT1M", "PT90S", "PT25S", "x", "", "5", "5.5", "10", "-10", "-5", "1.5", "1.4999", "3600", "3601",
        "3600.0", "3600.000001", "0", "1e3", "1"]


def dur_corpus():
    out = [jt(s) for s in DURS] + GEN
    for s in ["5", "6", "4", "10", "15", "-5", "-10", "0", "1", "1.5", "1.4999999", "1.5000001", "3600", "3601", "3599",
              "5.000001", "4.999999", "5.0", "3600.5", "86400", "1e3", "True", "25", "0.5", "-0.5", "2.5", "7.5"]:
        out.append(s)
    return out


URLS = ["http://example.com", "http://example.com/", "http://example.com/abc", "http://example.com/abcdefghij",
        "http://example.com/abcdefghijk", "http://example.com/abcdefghijkl", "https://example.com/a/b/c/d/e",
        "http://a.co/12345678901234567", "http://a.co/123456789012345678", "http://a.co/1234567890123456789",
        "http://a.co/12345678901234567890", "ftp://x.org/f", "http://a.co/x?y=1&z=2#frag", "http://a.co:8080/x",
        "https://user:pw@example.com/p", "example.com", "", "x", "http://", "mailto:a@b.c", "http://a.co/é",
        "http://a.co", "ws://a.co/12345678901234567890123", "http://localhost:3000/api/v1", "file:///tmp/x"]


def url_corpus():
    return [jt(s) for s in URLS] + GEN[:12] + ["1", "[]"]


def bytes_corpus():
    out = [jt(s) for s in ["", "a", "ab", "abc", "abcd", "é", "éé", "日", "日本", "😀", "x" * 50, "abc\n"]] + GEN[:12]
    return out + ["1", "[]", "[1,2]"]


ELEMS = ["1", "2", "-1", "127", "128", "300", "-129", '"x"', "null", "1.5", '"3"', "true", "[]", "{}", "0"]


def list_corpus(elems, lo=0, hi=7, n=120):
    out = ["[]", "null", "1", '"abc"', "{}", '"[1]"']
    for k in range(0, 6):
        out.append("[" + ",".join(rnd.choice(elems) for _ in range(k)) + "]")
    for _ in range(n):
        k = rnd.randint(lo, hi)
        out.append("[" + ",".join(rnd.choice(elems) for _ in range(k)) + "]")
    return out


ELEM_OK = ["1", "2", "3", "0", "-1", "127", "-128", '"4"', "5", "6", "7"]


def list_corpus_mixed(elems):
    out = list_corpus(elems)
    # valid lists of every length
    for k in range(0, 7):
        out.append("[" + ",".join(rnd.choice(ELEM_OK) for _ in range(k)) + "]")
        out.append("[" + ",".join(["1"] * k) + "]")
    return out


def dict_corpus(vals, n=120):
    keys = ["a", "b", "c", "d", "1", "2", "01", "001", "x", "", "-1", "1.5"]
    out = ["{}", "null", "[]", '"x"', "1", '{"a":1}', '{"a":1,"b":2}', '{"a":1,"b":2,"c":3}', '{"1":1,"01":2,"001":3}']
    for _ in range(n):
        k = rnd.randint(0, 5)
        out.append("{" + ",".join('"%s":%s' % (rnd.choice(keys), rnd.choice(vals)) for _ in range(k)) + "}")
    return out


ELEM_MODELS = ['{"n":1}', '{"n":300}', "{}", "1", "null", '{"n":"x"}', '{"n":2}', '{"n":-5}', '{"n":1,"extra":1}', "[]"]

MODEL_TXT = []
for _ in range(260):
    doc = {}
    if rnd.random() < 0.9:
        doc["a"] = rnd.choice([1, 5, 10, 11, 0, -3, "7", "x", None, 2.0, 2.5, 2 ** 40])
    if rnd.random() < 0.9:
        doc["b"] = rnd.choice(["ab", "abcde", "abcdef", "a", "", "xyz", 5, None])
    if rnd.random() < 0.6:
        doc["c"] = [rnd.choice([1, 2, 300, "x", None, 5]) for _ in range(rnd.randint(0, 4))]
    if rnd.random() < 0.5:
        doc["d"] = rnd.choice([1.5, 0, -1, None, "2", "x", 0.0001])
    if rnd.random() < 0.5:
        doc["e"] = {rnd.choice(["a", "b", "c"]): rnd.choice([1, 300, "x", None]) for _ in range(rnd.randint(0, 3))}
    if rnd.random() < 0.4:
        doc["f"] = rnd.choice(["", "x", 5, None])
    if rnd.random() < 0.5:
        doc["g"] = [json.loads(rnd.choice(ELEM_MODELS)) for _ in range(rnd.randint(0, 4))]
    MODEL_TXT.append(jt(doc))
MODEL_TXT += ["{}", '{"a":1,"b":"ab"}', '{"a":1,"b":"ab","c":[],"d":null,"e":{},"f":"","g":[]}',
              '{"a":1,"b":"ab","c":[1,2,3]}', '{"a":1,"b":"ab","c":[300,2,3]}', '{"a":1,"b":"ab","e":{"a":300,"b":2,"c":3}}',
              '{"a":1,"b":"ab","g":[{"n":1},{"n":2},{"n":3}]}', "[]", "null", '"x"']


def hook_corpus(extra=()):
    out = ["{}", "[]", "null", '{"a":1,"b":2}', '{"a":1,"b":1}', '{"a":2,"b":1}', '{"a":0,"b":0}', '{"a":-5,"b":-5}',
           '{"a":"x","b":"x"}', '{"a":1}', '{"a":1,"b":"y"}', '{"a":3,"b":3,"extra":1}'] + list(extra)
    for _ in range(80):
        out.append(jt({k: rnd.choice([0, 1, 2, 3, -1, "1", "x", None, 2.5, 3.0])
                       for k in rnd.sample(["a", "b"], rnd.randint(1, 2))}))
    return out


def wrap_corpus():
    ok = {"a": 1, "b": 2}
    bad = {"a": 1, "b": 1}
    docs = []
    for _ in range(100):
        d = {}
        if rnd.random() < 0.9:
            d["x"] = rnd.choice([1, 2, "x", None])
        if rnd.random() < 0.9:
            d["items"] = [rnd.choice([ok, bad, {"a": 1}, {"a": "x", "b": "y"}, 5, None]) for _ in range(rnd.randint(0, 4))]
        if rnd.random() < 0.5:
            d["one"] = rnd.choice([ok, bad, None, {}, 3])
        if rnd.random() < 0.5:
            d["by"] = {rnd.choice(["k", "m", "n"]): rnd.choice([ok, bad, {}, 1]) for _ in range(rnd.randint(0, 3))}
        docs.append(jt(d))
    return docs + ["{}", '{"x":1,"items":[]}', '{"x":1,"items":[{"a":1,"b":1}]}',
                   '{"x":1,"items":[{"a":1,"b":2},{"a":3,"b":3}],"one":{"a":4,"b":4},"by":{"k":{"a":5,"b":5}}}']


def scalars_corpus():
    out = ['{"even":2}', '{"even":3}', '{"even":1}', '{"even":0}', '{"even":4,"evens":[2,4,6]}',
           '{"even":4,"evens":[2,3,5]}', '{"even":"4"}', '{"even":"3"}', '{"even":1,"evens":[1,3]}', "{}", "[]",
           '{"even":2,"evens":[1,"x",2]}', '{"even":2.0}', '{"even":3.0}', '{"even":2147483647}', '{"even":-2}',
           '{"even":2,"evens":null}']
    return out


# ---------------------------------------------------------------------------
# specs: name -> (annotation, corpus, kind of special handling)


def S(ann, corpus, special=None):
    return (ann, corpus, special)


SPECS = {
    # integers
    "i_ge": S(IB(*I64, ge=1), int_corpus([1], -5, 20)),
    "i_gt": S(IB(*I32, gt=0), int_corpus([0], -5, 20)),
    "i_lele": S(IB(*I64, lt=100, le=50), int_corpus([50, 100], 0, 150)),
    "i_mult": S(IB(*I64, multiple_of=5), int_corpus([0, 5, 10], -20, 40)),
    "i_order": S(IB(*I64, multiple_of=4, le=100, lt=96, ge=-40, gt=-44),
                 int_corpus([-44, -40, 96, 100, 104], -60, 120) + ["8", "-4", "-36", "92", "96", "97", "100", "-39"]),
    "i8_ge": S(IB(*I8, ge=1), int_corpus([1, 127, -128], -140, 140)),
    "i8_le": S(IB(*I8, le=100, multiple_of=2), int_corpus([100, 127, -128], -140, 140)),
    "u8_gt": S(IB(*U8, gt=5), int_corpus([5, 255, 0], -5, 270)),
    "u8_neg": S(IB(*U8, ge=-3), int_corpus([0, -3, 255], -10, 270)),
    "u64_le": S(IB(*U64, le=1000), int_corpus([1000, 0], -5, 1100)),
    "u64_mult": S(IB(*U64, multiple_of=7), int_corpus([0, 7, 14], -10, 50) + ["18446744073709551615", "18446744073709551614", "18446744073709551616",
                                                                           "9223372036854775808", "126"]),
    "u64_max": S(IB(*U64, le=2 ** 64 - 1), big_corpus()),
    "u64_hi": S(IB(*U64, ge=2 ** 63), big_corpus()),
    "i_huge": S(IB(*I64, le=10 ** 20, ge=-10 ** 20), big_corpus()),
    "u64_hugemult": S(IB(*U64, multiple_of=2 ** 64), big_corpus()),
    "i_whole": S(IB(*I64, ge=1.0, le=10.0), int_corpus([1, 10], -5, 20)),
    "i_big": S(IB(*I64, multiple_of=3, ge=-9), int_corpus([-9, 0], -20, 20) + ["9223372036854775807", "-9223372036854775808",
                                                                          "9223372036854775806", "1" + "0" * 30, "-1" + "0" * 30, "3" + "0" * 30,
                                                                          "-3" + "0" * 30, '"1' + "0" * 30 + '"']),
    "p_ge": S(Optional[IB(*I32, ge=1)], int_corpus([1], -5, 20)),
    "o_le": S(Optional[IB(*I32, le=5)], int_corpus([5], -5, 20)),
    # floats
    "f_gt": S(Annotated[float, Field(gt=0)], float_corpus([0], -5, 5)),
    "f_ge_lt": S(Annotated[float, Field(ge=0.5, lt=100)], float_corpus([0.5, 100], -5, 110)),
    "f_mult": S(Annotated[float, Field(multiple_of=0.1)], float_corpus([0, 0.1, 0.3], -1, 3)),
    "f_mult5": S(Annotated[float, Field(multiple_of=5)], float_corpus([0, 5, 10], -10, 30)),
    "f_le_i": S(Annotated[float, Field(le=10)], float_corpus([10], -5, 20)),
    "f_all": S(Annotated[float, Field(multiple_of=0.25, le=100.5, lt=100.5, ge=-1, gt=-1)],
               float_corpus([-1, 100.5, 0.25], -3, 110)),
    "f32_le": S(Annotated[float, Field(le=100)], float_corpus([100], -5, 110), "f32"),
    "f32_gt": S(Annotated[float, Field(gt=-5.5)], float_corpus([-5.5], -10, 10), "f32"),
    # strings
    "s_len": S(Annotated[str, Field(min_length=2, max_length=4)], str_corpus()),
    "s_min1": S(Annotated[str, Field(min_length=1)], str_corpus()),
    "s_pat": S(Annotated[str, Field(pattern="^[a-z]+$")], str_corpus()),
    "s_patw": S(Annotated[str, Field(pattern=r"^\w+$")], str_corpus()),
    "s_patd": S(Annotated[str, Field(pattern=r"^\d{2,3}$")], str_corpus()),
    "s_search": S(Annotated[str, Field(pattern="b.n")], str_corpus()),
    "s_all": S(Annotated[str, Field(min_length=2, max_length=5, pattern="^[a-z0-9]+$")], str_corpus()),
    "s_ptr": S(Optional[Annotated[str, Field(max_length=3)]], str_corpus()),
    # bytes, times, urls
    "b_len": S(Annotated[bytes, Field(min_length=2, max_length=3)], bytes_corpus()),
    "t_gt": S(Annotated[dt.datetime, Field(gt=1577836800)], time_corpus()),
    "t_range": S(Annotated[dt.datetime, Field(ge=1500000000, lt=1600000000.5)], time_corpus()),
    "t_ms": S(Annotated[dt.datetime, Field(le=1577836800000)], time_corpus()),
    "d_gt": S(Dur(gt=5), dur_corpus(), "dur"),
    "d_mult": S(Dur(multiple_of=5), dur_corpus(), "dur"),
    "d_range": S(Dur(ge=1.5, le=3600), dur_corpus(), "dur"),
    "d_order": S(Dur(multiple_of=5, le=20, lt=15, ge=-20, gt=-15), order_dur_corpus(), "dur"),
    "t_lele": S(Annotated[dt.datetime, Field(le=1600000000, lt=1590000000)], order_time_corpus()),
    "t_gege": S(Annotated[dt.datetime, Field(ge=1500000000, gt=1510000000)], order_time_corpus()),
    "t_order": S(Annotated[dt.datetime, Field(le=1600000000, lt=1590000000, ge=1500000000, gt=1510000000)], order_time_corpus()),
    "u_max": S(Annotated[AnyUrl, Field(max_length=30)], url_corpus(), "url"),
    # collections
    "l_len": S(Annotated[List[B8], Field(min_length=2, max_length=3)], list_corpus_mixed(ELEMS)),
    "l_min": S(Annotated[List[B8], Field(min_length=2)], list_corpus_mixed(ELEMS)),
    "l_max1": S(Annotated[List[str], Field(max_length=1)], list_corpus(['"a"', '"b"', "1", "null", '"1"'], 0, 4, 40)),
    "l_elems": S(Annotated[List[Elem], Field(max_length=2)], list_corpus(ELEM_MODELS, 0, 4, 80)),
    "m_len": S(Annotated[Dict[str, B8], Field(min_length=1, max_length=2)], dict_corpus(ELEMS)),
    "m_int": S(Annotated[Dict[B32, B8], Field(max_length=2)], dict_corpus(ELEMS)),
    # a model with several constrained fields
    "model": S(Model, MODEL_TXT),
    # hooks
    "hk_plain": S(HkPlain, hook_corpus()),
    "hk_custom": S(HkCustom, hook_corpus()),
    "hk_nested": S(HkNested, hook_corpus()),
    "hk_wrap": S(HkWrap, wrap_corpus()),
    "hk_mixed": S(HkMixed, hook_corpus(['{"a":0,"b":-1}', '{"a":5,"b":2}'])),
    "hk_scalars": S(HkScalars, scalars_corpus()),
}


# ---------------------------------------------------------------------------


def f32_bounded(ann_kwargs):
    return TypeAdapter(Annotated[float, Field(**ann_kwargs)])


def float_of(v):
    """float(v) as the lax float validator would read it, or None."""
    if isinstance(v, bool):
        return float(v)
    if isinstance(v, (int, float)):
        try:
            return float(v)
        except OverflowError:
            return None
    if isinstance(v, str):
        try:
            return float(v.strip().replace("_", "")) if v.strip() else None
        except ValueError:
            return None
    return None


def main():
    inputs, results = {}, {}
    plain_dur = TypeAdapter(Annotated[dt.timedelta, Field(ge=DMIN, le=DMAX)])
    for name, (ann, corpus, special) in SPECS.items():
        ta = TypeAdapter(ann)
        seen, ins, res = set(), [], []
        for text in corpus:
            if text in seen or not dg.usable(text):
                continue
            seen.add(text)
            v = dg.loads(text)
            if special == "dur":
                r0 = dg.run(plain_dur, v)
                if any(e["type"] in ("less_than_equal", "greater_than_equal") for e in r0.get("e", [])):
                    continue
            if special == "f32":
                f = float_of(v)
                if f is not None and math.isfinite(f) and abs(f) > F32MAX:
                    # the same constraints with the range of float32 merged in
                    kw = {"f32_le": dict(le=min(100, F32MAX), ge=-F32MAX),
                          "f32_gt": dict(gt=-5.5, le=F32MAX, ge=-F32MAX)}[name]
                    bounded = f32_bounded(kw)
                    r = dg.run(bounded, v)
                else:
                    r = dg.run(ta, v)
            else:
                r = dg.run(ta, v)
            if special == "url" and "v" in r:
                r = {"v": r["v"]}
            seen.add(text)
            ins.append(text)
            res.append(r)
        inputs[name] = ins
        results[name] = res
    out = {
        "meta": {
            "generator": "schema/testdata/gen_constraint_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
            "mode": "TypeAdapter(T).validate_python(json.loads(text.encode()), from_attributes=True)",
        },
        "inputs": inputs,
        "results": results,
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
