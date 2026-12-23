#!/usr/bin/env python3
"""Generate lax_golden.json: what real pydantic does with strings.

Every case is TypeAdapter(T).validate_python(s) (Python mode, lax: how FastAPI
validates path / query / header / cookie / form values, decision D-025), recorded
as the value or as the list of errors (type, loc, msg, input, ctx), for T in the
types below and strings s from the corpora below (hand-written boundary cases
plus a seeded random corpus). The Go test (lax_golden_test.go) replays them.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5 are the
versions FastAPI's uv.lock pins, Python 3.13 is fixed because the ipaddress
module of the interpreter is part of what is recorded):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_lax_golden.py > lax_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the
same bytes. Fixed-width Go integers are modelled with the bounds of decision
D-027 D1 (Annotated[int, Field(ge=MIN, le=MAX)]), time.Duration with timedelta
bounds. A float32 is validated as a float, which accepts NaN and Inf, and a finite
value beyond the float32 range gets the error of the bounded model (float32_case).
See the type table in main().
"""
import base64
import gzip
import io
import math
import datetime as dt
import decimal
import enum
import json
import random
import sys
import typing
import uuid as uuidlib
from typing import Annotated, Literal, Optional

import pydantic
import pydantic_core
from pydantic import Field, TypeAdapter, ValidationError

SEED = 20261223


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
    if isinstance(v, dt.date):
        return {"date": [v.year, v.month, v.day]}
    if isinstance(v, dt.time):
        off = v.utcoffset()
        return {"time": [v.hour, v.minute, v.second, v.microsecond],
                "tz": None if off is None else int(off.total_seconds())}
    if isinstance(v, dt.timedelta):
        return {"timedelta_us": v // dt.timedelta(microseconds=1)}
    if isinstance(v, uuidlib.UUID):
        return {"uuid": str(v)}
    if isinstance(v, decimal.Decimal):
        return {"decimal": str(v)}
    if isinstance(v, (list, tuple)):
        return {"list": [enc(x) for x in v]}
    if v is None:
        return {"none": True}
    return {"repr": repr(v)}


def jsonable(x):
    if isinstance(x, (str, int, float, bool)) or x is None:
        return x
    if isinstance(x, (list, tuple)):
        return [jsonable(i) for i in x]
    if isinstance(x, dict):
        return {k: jsonable(v) for k, v in x.items()}
    return repr(x)


def run(ta, s):
    try:
        return {"v": enc(ta.validate_python(s))}
    except ValidationError as e:
        errs = []
        for d in e.errors(include_url=False):
            r = {"type": d["type"], "loc": list(d["loc"]), "msg": d["msg"], "input": jsonable(d["input"])}
            if "ctx" in d:
                r["ctx"] = jsonable(d["ctx"])
            errs.append(r)
        return {"e": errs}


# ---------------------------------------------------------------------------
# corpora

rnd = random.Random(SEED)


def rand_str(alphabet, lo, hi):
    return "".join(rnd.choice(alphabet) for _ in range(rnd.randint(lo, hi)))


BOOL = []
for w in ["0", "1", "t", "f", "y", "n", "yes", "no", "on", "off", "true", "false", "2", "-1", "01", "00", "10",
          "tru", "truee", "ye", "of", "nope", "null", "none", "None", "NULL", "", " ", "1.0", "0.0", "True",
          "False", "TRUE", "FALSE", "tRuE", "fAlSe", "YES", "No", "oN", "OfF", "T", "F", "Y", "N", "yEs", "nO"]:
    BOOL.append(w)
for w in ["true", "false", "yes", "no", "on", "off", "1", "0"]:
    BOOL += [" " + w, w + " ", "\t" + w, w + "\n", " " + w]
BOOL += [rand_str("01tfynTFYNoOeEsSaAlLrRuUpP ", 0, 6) for _ in range(150)]

INT = ["0", "1", "-1", "+1", "-0", "+0", "00", "007", "-007", "+007", "1_000", "1__0", "_1", "1_", "-1_0",
       "+1_0", "-_1", "1.0", "1.00", "1.", "1.5", "1.10", "-1.0", "+1.0", "01.0", "00.0", "0.0", "-0.0",
       "1_000.0", "1.0_0", "1e3", "1E3", "0x10", "0b1", "0o7", "1 000", " 1", "1 ", "\t1\n", " 1 ",
       " 1", "　1　", "​1", "١٢٣", "１２３", "", "  ", " ", "-", "+", "--1", "+-1", "-+1", "++1",
       "inf", "nan", "Infinity", "-inf", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
       "-9223372036854775809", "18446744073709551615", "18446744073709551616", "99999999999999999999", "255",
       "256", "-128", "-129", "127", "128", "-1", "32767", "32768", "-32768", "-32769", "65535", "65536",
       "2147483647", "2147483648", "-2147483648", "-2147483649", "4294967295", "4294967296", "٣", "1e",
       "1.5e3", "1,5", "1/2", "true", "True", "None", "null", "0_0", "0_1", "00_1", "0_", "1_0.0", "1_0.00",
       "1._0", "1.0_", ".0", "-.0", "1\x00", "١.٠", "0_000", "_000", "-0_0", "0__0", "00.0_0", "1_0_0",
       "10_", "-10_", "1_2_3.0", "+0.0", "-00.0", "1.000000000000000000000", "1.0000000000000000000001",
       "123456789012345678901234567890", "-123456789012345678901234567890", "1 2", "1 2", "- 1",
       "+ 1", "1-", "1+", "0.", "-0.", "+0.", "00.", "0_.0"]
INT_BIG = ["9" * 4299, "9" * 4300, "9" * 4301, "-" + "9" * 4300, "-" + "9" * 4301, "+" + "9" * 4300,
           "+" + "9" * 4301, "0" + "9" * 4300, "0" * 4301 + "1", "1_" + "9" * 4299, "9" * 4301 + "x",
           "9" * 4301 + ".0", "9" * 4300 + ".5", "9" * 4300 + "_1", "9" * 5000, " " + "9" * 4301,
           "9" * 4301 + " ", "x" + "9" * 4301, "1" + "0" * 4299 + "_0", "-0" + "9" * 4300, "9" * 4300 + ".0",
           "0.0" + "0" * 4300, "-" + "9" * 4299 + "_9", "9" * 4300 + "e1"]
INT += [rand_str("0123456789+-_. \t", 0, 9) for _ in range(500)]
INT += [rand_str("0123456789", 1, 25) for _ in range(150)]
INT += [rand_str("0123456789_", 1, 8) for _ in range(150)]
INT += [rand_str("01.+-_", 1, 7) for _ in range(150)]

FLOAT = ["0", "1", "-1", "1.5", ".5", "5.", "1e3", "1E3", "1e+3", "1e-3", "1e", "e5", ".", "", "-", "+", "+.5",
         "-.5e1", "1_0", "1_000.5", "1__0", "_1", "1_", " 1.5 ", "\t1\n", "1_0 ", " 1_0", "inf", "-inf", "+inf",
         "Infinity", "-INFINITY", "nan", "NaN", "-nan", "+nan", "infinit", "in", "0x1p3", "0x10", "1,5", "1e400",
         "-1e400", "1e-400", "3.4028234663852886e38", "3.4028235e38", "3.4028236e38", "-3.4028235e38",
         "-3.4028234663852886e38", "-3.4028234663852887e38", "1.7976931348623157e308",
         "1.7976931348623159e308", "4.9e-324", "2.2250738585072014e-308", "0.1", "0.30000000000000004",
         "123456789012345678901234567890", "١", "1.5.5", "1e5.5", "--1", "+-1", "0e0", "00.5", "007", "1_0e1_0",
         "1e1_0", "1.0_5", "1._5", "١٫٥", "infinity ", "nan_", "i_nf", "1e+", "1e-", "-0", "-0.0", "+0", "1.", "-.",
         "+.", "1e5e5", "e", "E", "1 e5", "1e 5", "1.5f", "1.5d", "0.0000001", "1e-7", "1e21", "12345678901234567890",
         "1_0.0_1", "-1_0", "+1_0", " 1.5 ", "inf_", "-_inf", "nan ", " nan", "NAN", "INF", "Inf", "-Inf",
         "1.0e", "1.0e+", "1.0E-5", "3.4028235e+38", "3.4028235E38", "0_0", "0_.5", "1_.5", "1._", ".5_"]
FLOAT += [rand_str("0123456789+-_.eE \t", 0, 9) for _ in range(500)]
FLOAT += [rand_str("0123456789", 1, 25) + "." + rand_str("0123456789", 0, 20) for _ in range(100)]
FLOAT += [rand_str("0123456789", 1, 4) + "e" + rand_str("+-", 0, 1) + rand_str("0123456789", 1, 4) for _ in range(100)]
FLOAT += [rand_str("iInNfFtTyYaA+-_ ", 0, 9) for _ in range(100)]

STR = ["", "abc", " a ", "ü", "日本語", "a\x00b", "\n", "'"]

HEX = "0123456789abcdef"


def rand_uuid_forms():
    out = []
    for _ in range(60):
        u = uuidlib.UUID(int=rnd.getrandbits(128))
        h = u.hex
        hy = str(u)
        for f in (h, hy, "{" + hy + "}", "urn:uuid:" + hy, h.upper(), hy.upper(), "{" + hy.upper() + "}",
                  "URN:UUID:" + hy, "urn:uuid:" + h, "{" + h + "}"):
            out.append(f)
    return out


UUID = ["", "x", "-", "{", "}", "{}", "{x}", "urn:uuid:", "urn:uuid:x", "00000000-0000-0000-0000-000000000000",
        "ffffffff-ffff-ffff-ffff-ffffffffffff", "FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF",
        "12345678-1234-5678-1234-56781234567", "12345678-1234-5678-1234-5678123456789",
        "12345678-1234-5678-1234-56781234567g", "12345678-123-45678-1234-567812345678",
        "12345678123456781234567812345678", "1234567812345678123456781234567", "123456781234567812345678123456789",
        "1234567812345678123456781234567g", "12345678-1234-5678-1234", "12345678-1234-5678-1234-5678-12345678",
        "12345678_1234_5678_1234_567812345678", " 12345678-1234-5678-1234-567812345678",
        "12345678-1234-5678-1234-567812345678 ", "{12345678-1234-5678-1234-567812345678",
        "12345678-1234-5678-1234-567812345678}", "{12345678-1234-5678-1234-567812345678}x",
        "[12345678-1234-5678-1234-567812345678]", "urn:uuid:12345678-1234-5678-1234-56781234567",
        "urn:uuid:1234567812345678123456781234567", "urn:uuid:12345678-1234-5678-1234-567812345678x",
        "urn:uuid:12345678-1234-5678-1234-567812345678",
        "urn:UUID:12345678-1234-5678-1234-567812345678", "ŁŁŁŁŁŁŁŁ-1234-5678-1234-567812345678",
        "12345678-1234-5678-1234-56781234567Ł", "ａ" * 32, "é" * 36, "1234567é-1234-5678-1234-567812345678",
        "-" * 36, "-" * 4, "-" * 5, "a-" * 22, "-" * 45, "-" * 46, "x" * 45, "x" * 46, "0" * 46, "0" * 44, "0" * 33,
        "0" * 31, "{" + "0" * 36 + "}", "{" + "0" * 35 + "}", "{" + "0" * 37 + "}", "{" + "0" * 32 + "}",
        "urn:uuid:" + "0" * 32, "urn:uuid:" + "0" * 36, "0000000-00000-0000-0000-000000000000",
        "00000000-0000-0000-0000-00000000000-", "00000000-0000-0000-0000-0000000000-0",
        "00000000-0000-0000--000000000000", "00000000--000-0000-0000-000000000000",
        "{00000000-0000-0000-0000-000000000000}", "{00000000-0000-0000-0000-00000000000g}",
        "{0000000g-0000-0000-0000-000000000000}", "0000000g-0000-0000-0000-000000000000",
        "urn:uuid:0000000g-0000-0000-0000-000000000000", "urn:uuid:00000000-0000-0000-0000-00000000000g"]
UUID += rand_uuid_forms()
_base = [str(uuidlib.UUID(int=rnd.getrandbits(128))) for _ in range(40)]
for b in _base:
    for _ in range(6):
        s = list(b)
        op = rnd.randint(0, 3)
        i = rnd.randrange(len(s))
        if op == 0:
            del s[i]
        elif op == 1:
            s.insert(i, rnd.choice("g-x{}:Ł "))
        elif op == 2:
            s[i] = rnd.choice("g-x{}:Ł ")
        else:
            s = s + ["-"] if rnd.random() < 0.5 else ["{"] + s
        UUID.append("".join(s))
UUID += [rand_str("0123456789abcdefABCDEF-{}", 28, 40) for _ in range(150)]
UUID += [rand_str("0123456789abcdef-", 0, 20) for _ in range(60)]


def pad(n, w):
    return str(n).zfill(w)


def rand_date():
    y = rnd.choice([rnd.randint(0, 9999), rnd.randint(1900, 2100), 2000, 2024, 1970, 1, 9999, 0])
    m = rnd.choice([rnd.randint(1, 12), rnd.randint(0, 13)])
    d = rnd.choice([rnd.randint(1, 28), rnd.randint(1, 31), rnd.randint(0, 32), 29, 30, 31])
    return "%s-%s-%s" % (pad(y, 4), pad(m, 2), pad(d, 2))


def rand_time():
    h = rnd.choice([rnd.randint(0, 23), rnd.randint(0, 24), rnd.randint(0, 99)])
    mi = rnd.choice([rnd.randint(0, 59), rnd.randint(0, 61)])
    s = ""
    if rnd.random() < 0.7:
        s = ":" + pad(rnd.choice([rnd.randint(0, 59), rnd.randint(0, 61)]), 2)
        if rnd.random() < 0.5:
            s += rnd.choice([".", ",", ".", "·"]) + rand_str("0123456789", 0, 9)
    return "%s:%s%s" % (pad(h, 2), pad(mi, 2), s)


def rand_tz():
    r = rnd.random()
    if r < 0.3:
        return ""
    if r < 0.5:
        return rnd.choice(["Z", "z"])
    sign = rnd.choice(["+", "-", "−", "–", "~"])
    h = rnd.choice([pad(rnd.randint(0, 23), 2), pad(rnd.randint(0, 30), 2)])
    m = rnd.choice([pad(rnd.randint(0, 59), 2), pad(rnd.randint(0, 99), 2)])
    return sign + h + rnd.choice([":", "", ":", ""]) + m if rnd.random() < 0.85 else sign + h


DATETIME = ["2032-04-23T10:20:30", "2032-04-23t10:20:30z", "2032-04-23_10:20", "2032-04-23 10:20:30.123456789",
            "2032-04-23T10:20:30,5", "2032-04-23T10:20:30+0530", "2032-04-23T10:20:30−05:00",
            "2032-04-23T10:20:30-05:00", "2032-04-23T10:20:30+05:30", "2032-04-23T10:20:30Z", "2032-04-23",
            "1700000000", "1700000000.5", "1700000000.123456789", "20000000001", "20000000000", "-20000000000",
            "-20000000001", "253402300799", "253402300800", "-62167219200", "-62167219201", "253402300799999",
            "253402300800000", "-62167219200000", "-62167219200001", "9223372036854775807",
            "-9223372036854775808", "9223372036854775808", "0", "-1", "+1", "1.5", ".5", "-.5", "+.5", "1.",
            "1e3", "1.5e3", "1.e3", "1E3", "inf", "nan", "-1.5", "+1.5", "1_000", "1_000.5", "1.5 ", " 1.5",
            " 1700000000", "1700000000 ", "0.0", "00", "007", "1.5.5", "1.5x", "99999999999999999999",
            "99999999999999999999.5", "1700000000.1234567", "1700000000.999999", "1700000000.9999999",
            "20000000000.5", "20000000001.5", "20000000001.1234", "T10:20", "10:20", "2032-04-23T25:00",
            "2032-04-23T10:61", "2032-04-23T10:20+05", "2032-04-23T10:20+24:00", "2032-04-23T", "2032-04-23T10",
            "2032-04-23T10:20:30.", "2032-13-01T00:00", "2032-00-01T00:00", "2032-04-00T00:00",
            "2032-04-31T00:00", "2032-02-30", "2032-02-29", "2031-02-29", "1900-02-29", "2000-02-29",
            "2032/04/23T10:20", "2032-04-23X10:20", "2032-04-2310:20", "abc", "", " ", "1e3", "0000-01-01T00:00",
            "0000-01-01", "0001-01-01T00:00", "9999-12-31T23:59:59.999999", "9999-12-31T23:59:60",
            "2032-4-23", "32-04-23", "2032-04-23T10:20:30+05:30:15", "2032-04-23T10:20:30 +05:30",
            "2032-04-23T10:20:30+5:30", "2032-04-23T10:20:30+05:3", "2032-04-23T10:20:30+0530x",
            "2032-04-23T10:20:30+23:59", "2032-04-23T10:20:30-23:59", "2032-04-23T10:20:30+24:00",
            "2032-04-23T10:20:30+00:60", "2032-04-23T10:20:30−", "2032-04-23T10:20:30−−",
            "2032-04-23T10:20:30−\x88\x92", "2032-04-23T10:20:3", "2032-04-23T10:2", "2032-04-23T1:20",
            "2032-04-23T10:20:", "2032-04-23T10:20:30.1234567", "2032-04-23T10:20:30.9999999",
            "2032-04-23T10:20:60", "2032-04-23T24:00", "2032-04-23T23:59:59", "2032-04-23T00:00:00",
            "2032-04-23 00:00:00Z", "2032-04-23T00:00:00+05:00", "2032-04-23T00:00:00.000000",
            "2032-04-23T00:00:00.000001", "2032-04-23T00:00Z", "2032-04-23 10:20", "２０３２-04-23",
            "2032-04-23T１０:20", "2032-04-23T10:20:30.١"]
DATETIME += [rand_date() + rnd.choice("T t_ ") + rand_time() + rand_tz() for _ in range(700)]
DATETIME += [rand_date() for _ in range(80)]
DATETIME += [str(rnd.randint(-70000000000, 300000000000)) for _ in range(80)]
DATETIME += [str(rnd.randint(-70000000000000, 300000000000000)) for _ in range(40)]
DATETIME += ["%d.%s" % (rnd.randint(-100000, 300000000000), rand_str("0123456789", 0, 9)) for _ in range(60)]
DATETIME += [rand_str("0123456789-:T +.Zz_,", 0, 22) for _ in range(150)]

TIME = ["10:20", "10:20:30", "10:20:30.123456", "10:20:30.1234567", "10:20:30,5", "10:20:30Z", "10:20:30z",
        "10:20:30+05:30", "10:20:30+0530", "10:20:30-05:00", "10:20:30−05:00", "1:20", "10:2", "abc", "",
        "24:00", "23:60", "23:59:60", "23:59:59", "00:00", "00:00:00", "10:20:30.", "10:20:30+05", "10:20:30+24:00",
        "3600", "3600.5", "0", "-1", "10", "10:", "10:20:", ":10:20", "10-20", "10 20", "T10:20", "10:20T",
        "10:20:30 ", " 10:20:30", "10:20:30.5Z", "10:20:30.5+01:00", "10:20:30+1:00", "10:20:30+01:0",
        "10:20:30+01:00:00", "2032-04-23T10:20:30", "10:20:30.1234567890123", "10:20:3", "1020", "102030",
        "10:20:30+00:00", "10:20:30-00:00", "10:20:30+23:59", "10:20:30+00:60", "10:20:30−", "１０:20"]
TIME += [rand_time() + rand_tz() for _ in range(400)]
TIME += [rand_str("0123456789:.,+-Zz ", 0, 14) for _ in range(150)]

DURATION = ["P1D", "P1DT1H", "PT1H", "PT1M", "PT1S", "PT1.5S", "P1Y", "P1M", "P1W", "P1Y2M3W4DT5H6M7S",
            "P1Y2M3W4DT5H6M7.5S", "P0D", "PT0S", "P", "PT", "P1", "P1X", "PT1", "P1H", "PT1D", "P1DT", "P1DT1H1H",
            "P1DT1H1M", "PT1H1H", "PTT1H", "PT1T", "P1.5D", "P1.5DT1H", "P1DT1.5H1M", "PT1.5H1M", "PT1,5S", "P1,5D",
            "p1d", "P1d", "PT1h", "-P1D", "+P1D", "--P1D", "-PT1S", "P-1D", "PT-1S", "1 day", "1 days", "1d", "1D",
            "2 days, 01:02:03", "2 days 01:02:03", "2d 01:02:03", "2d01:02:03", "2 days,01:02:03",
            "1 day, 24:00:00", "1 day 00:00:00", "1 day,", "1 day ", " 1 day", "1  day", "1 dayz", "1 daysz",
            "1 dys", "1 d", "1da", "1dax", "1 DAYS", "1 DAY", "1 Day", "01:02:03", "1:02:03", "01:02", "1:02",
            "100:00:00", "1000:00:00", "9999999999:00:00", "99999999999:00:00", "24000000000:00:00",
            "23999999999:00:00", "01:02:03.5", "01:02:03.123456", "01:02:03.1234567", "01:02:03.12345678901234",
            "01:02:03,5", "01:02:60", "01:60:00", "01:02:03.", "01:02:0", "-01:02:03", "+01:02:03", "-1 day",
            "-1 day, 01:02:03", "3600", "3600.5", "abc", "", "-", "+", "1", "10", "100", "1000", "10000",
            "1e3", "999999999 days", "1000000000 days", "999999999d", "1000000000d", "P999999999D",
            "P1000000000D", "P2739726Y", "P2739727Y", "PT999999999999H", "P4294967295D", "P4294967296D",
            "PT4294967295S", "PT4294967296S", "PT86400S", "PT86399S", "PT1000000000H", "P1D2H", "PT2H1D",
            "P1M1Y", "PT1M1H", "P1Y1Y", "0:00:00", "00:00:00", "0 days", "0d", "-0d", "1 day, 1:2:3", "1:2:3",
            "1 day, 1:02", "1 day, 01", "1 day, 01:02:03:04", "P1DT1H.5S", "PT.5S", "P.5D", "PT1.S", "PT1.5.5S",
            "P1Y2M", "P1.5Y", "P0.5M", "P0.5W", "PT0.5M", "PT0.5H", "PT0.000001S", "PT0.0000001S", "PT0.0000005S",
            "PT0.9999999S", "P0.99999999D", "-P1000Y", "-P3000Y", "-9999999 days", "-106751 days, 23:47:16.854775", "-106752 days, 0:12:43.145225", "106751 days, 23:47:16.854775", "106751 days, 23:47:16.854776", "٣", "P١D", "1 day, ١:00:00", " 1 day"]
DURATION += ["P%dDT%dH%dM%dS" % (rnd.randint(0, 999), rnd.randint(0, 99), rnd.randint(0, 99), rnd.randint(0, 99))
             for _ in range(60)]
DURATION += [rnd.choice(["", "-", "+"]) + "P" + "".join(
    "%s%s" % (rand_str("0123456789", 1, 3) + rnd.choice(["", "", ".5", ",25"]), rnd.choice("YMWDHMSTXd"))
    for _ in range(rnd.randint(0, 5))) for _ in range(300)]
DURATION += ["%s%d day%s, %s:%s:%s" % (rnd.choice(["", "-"]), rnd.randint(0, 99999), rnd.choice(["", "s"]),
                                       pad(rnd.randint(0, 25), 2), pad(rnd.randint(0, 61), 2),
                                       pad(rnd.randint(0, 61), 2) + rnd.choice(["", ".25", ".123456789"]))
             for _ in range(80)]
DURATION += [rand_str("0123456789:.,-+ dayDAYsPTWMYHS", 0, 16) for _ in range(250)]

WORDS = ["red", "green", "blue", "Red", "RED", "", "r", "red ", " red", "1", "2", "3", "0", "300", "1.0", "1.5",
         "2.5", "3.0", "3.5", "4", "-1", "1e0", "nan", "inf", "a", "b", "c", "true", "false", "True", "False",
         "none", "None", "1_0", "01", "+1", " 1", "1 ", "x", "it's", 'say "hi"', "a\\b"]

IP = ["127.0.0.1", "0.0.0.0", "255.255.255.255", "256.0.0.1", "1.2.3", "1.2.3.4.5", "1.2.3.04", "01.2.3.4",
      "1.2.3.4 ", " 1.2.3.4", "1.2.3.-4", "1.2.3.4/24", "::1", "::", "::ffff:1.2.3.4", "::ffff:1.2.3.04",
      "2001:db8::1", "2001:DB8::1", "2001:db8:0:0:0:0:0:1", "2001:db8::1::2", "1:2:3:4:5:6:7:8",
      "1:2:3:4:5:6:7:8:9", "1:2:3:4:5:6:7", "fe80::1%eth0", "fe80::1%", "fe80::1%0", "fe80::1%%", "[::1]",
      "::g", "g::", ":::", "1::2::3", "12345::", "0:0:0:0:0:0:0:0", "::1.2.3.4", "::1.2.3", "1.2.3.4::",
      "", "abc", "1", "1.2", "١.٢.٣.٤", "1.2.3.4\n", "0x7f.0.0.1", "127.1", "2130706433", "a.b.c.d",
      "1.2.3.256", "1.2.3.1000", "1.2.3.0001", "00.0.0.0", "0.0.0.00", "::ffff:0:0", "64:ff9b::1.2.3.4",
      "1:2:3:4:5:6:1.2.3.4", "1:2:3:4:5:6:7:1.2.3.4", "::1%eth0%x", "fe80::1%eth 0", "fe80::1%e\x00"]
IP += [".".join(str(rnd.randint(0, 300)) for _ in range(4)) for _ in range(100)]
IP += [rand_str("0123456789abcdefABCDEF:.%", 0, 24) for _ in range(250)]

NET = ["10.0.0.0/8", "10.0.0.1/8", "10.0.0.0/33", "10.0.0.0/0", "10.0.0.0/32", "10.0.0.1", "0.0.0.0/0",
       "::/0", "::1/128", "::1/129", "2001:db8::/32", "2001:db8::1/32", "2001:db8::", "10.0.0.0/255.0.0.0",
       "10.0.0.0/0.255.255.255", "10.0.0.0/", "/8", "10.0.0.0/08", "10.0.0.0/+8", "10.0.0.0/ 8", "10.0.0.0/8/8",
       "10.0.0.0/a", "", "abc", "192.168.1.0/24", "192.168.1.1/24", "192.168.1.0/255.255.255.0",
       "fe80::/10", "fe80::1%eth0/64", "1.2.3/24"]
NET += [".".join(str(rnd.randint(0, 255)) for _ in range(4)) + "/" + str(rnd.randint(0, 34)) for _ in range(100)]

DECIMAL = ["0", "1", "-1", "+1", "1.5", ".5", "5.", "1e3", "1E-3", "1e+3", "1e", "e5", ".", "", "-", "+", "1_000",
           "1__0", "_1", "1_", " 1 ", "\t1\n", "inf", "-inf", "Infinity", "nan", "NaN", "sNaN", "-nan", "NaN123",
           "nan_", "1e400", "1e-400", "123456789012345678901234567890.123456789", "0x10", "1,5", "١٢٣", "1.5.5",
           "0e5", "-0", "00", "007", "1_0.0_1", "1e1_0", "1.e3", "+.5e-2", "1 000", "--1", "Inf", "infinity"]
DECIMAL += [rand_str("0123456789+-_.eE \t", 0, 9) for _ in range(300)]

URL = ["", "http://example.com", "https://example.com/a?b=c#d", "example.com", "http:/example.com", "ftp://x",
       "//example.com", "/path", "http://", "http://:80", "http://example.com:99999", "http://[::1]/",
       "mailto:a@b.c", "file:///etc/passwd", "a:b", "1:2", "HTTP://EXAMPLE.COM", "http://exa mple.com",
       "http://example.com/a b", "http://ex%41mple.com", "http://256.256.256.256", "javascript:alert(1)"]

# the enums, literals and ranges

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


Bounded = lambda lo, hi: Annotated[int, Field(ge=lo, le=hi)]

F32MAX = 3.4028234663852886e38
DMAX = dt.timedelta(microseconds=9223372036854775)
DMIN = dt.timedelta(microseconds=-9223372036854775)

TYPES = {
    # name: (annotation, corpus)
    "bool": (bool, "bool"),
    "int64": (Bounded(-2 ** 63, 2 ** 63 - 1), "int+big"),
    "int32": (Bounded(-2 ** 31, 2 ** 31 - 1), "int"),
    "int16": (Bounded(-2 ** 15, 2 ** 15 - 1), "int"),
    "int8": (Bounded(-2 ** 7, 2 ** 7 - 1), "int"),
    "uint64": (Bounded(0, 2 ** 64 - 1), "int+big"),
    "uint32": (Bounded(0, 2 ** 32 - 1), "int"),
    "uint16": (Bounded(0, 2 ** 16 - 1), "int"),
    "uint8": (Bounded(0, 2 ** 8 - 1), "int"),
    "float64": (float, "float"),
    "float32": (float, "float"),  # see float32_case: only finite values beyond the range fail
    "string": (str, "str"),
    "bytes": (bytes, "str"),
    "datetime": (dt.datetime, "datetime"),
    "date": (dt.date, "datetime"),
    "time": (dt.time, "time"),
    "duration": (Annotated[dt.timedelta, Field(ge=DMIN, le=DMAX)], "duration"),
    "timedelta": (dt.timedelta, "duration"),
    "uuid": (uuidlib.UUID, "uuid"),
    "decimal": (decimal.Decimal, "decimal"),
    "enum_str": (StrEnum_, "words"),
    "enum_int": (IntEnum_, "words+int"),
    "enum_float": (FloatEnum_, "words+float"),
    "lit_str": (Literal["red", "green", "it's"], "words"),
    "lit_str1": (Literal["a"], "words"),
    "lit_int": (Literal[1, 2, 300], "words+int"),
    "lit_bool": (Literal[True], "bool"),
    "opt_int": (Optional[Bounded(-2 ** 63, 2 ** 63 - 1)], "int"),
    "opt_str": (Optional[str], "str"),
    "ip": (pydantic.IPvAnyAddress, "ip"),
    "net": (pydantic.IPvAnyNetwork, "net"),
    "url": (pydantic.AnyUrl, "url"),
}
# list inputs (query / header multi values): (annotation, corpus of lists)
LISTS = {
    "list_int": (typing.List[Bounded(-2 ** 31, 2 ** 31 - 1)], "int"),
    "list_str": (typing.List[str], "str"),
    "list_bool": (typing.List[bool], "bool"),
    "tuple3_int": (typing.Tuple[Bounded(-2 ** 31, 2 ** 31 - 1), Bounded(-2 ** 31, 2 ** 31 - 1),
                                Bounded(-2 ** 31, 2 ** 31 - 1)], "int"),
    "list_opt_int": (typing.List[Optional[Bounded(-2 ** 31, 2 ** 31 - 1)]], "int"),
}


def corpus(name):
    if name == "int+big":
        return INT + INT_BIG
    if name == "words+int":
        return WORDS + INT[:60]
    if name == "words+float":
        return WORDS + FLOAT[:60]
    return {"bool": BOOL, "int": INT, "float": FLOAT, "str": STR, "datetime": DATETIME, "time": TIME,
            "duration": DURATION, "uuid": UUID, "decimal": DECIMAL, "words": WORDS, "ip": IP, "net": NET,
            "url": URL}[name]


def list_inputs(name):
    base = corpus(name)
    r = random.Random(SEED + 1)
    out = ["abc", "", [], [base[0]], [base[1], base[2]], [base[1], base[2], base[3]], [base[3], base[1], base[2], base[4]]]
    for _ in range(120):
        n = r.randint(1, 5)
        out.append([r.choice(base) for _ in range(n)])
    return out


# message rendering: PydanticKnownError(type, ctx).message() for crafted contexts
RENDER = [
    ("too_short", {"field_type": "List", "min_length": 1, "actual_length": 0}),
    ("too_short", {"field_type": "List", "min_length": 2, "actual_length": 1}),
    ("too_short", {"field_type": "Dictionary", "min_length": 0, "actual_length": 0}),
    ("too_long", {"field_type": "Set", "max_length": 1, "actual_length": None}),
    ("too_long", {"field_type": "Tuple", "max_length": 3, "actual_length": 5}),
    ("too_long", {"field_type": "List", "max_length": 2, "actual_length": None}),
    ("string_too_short", {"min_length": 1}),
    ("string_too_short", {"min_length": 5}),
    ("string_too_long", {"max_length": 1}),
    ("string_too_long", {"max_length": 0}),
    ("bytes_too_short", {"min_length": 1}),
    ("bytes_too_long", {"max_length": 7}),
    ("greater_than", {"gt": 0}),
    ("greater_than", {"gt": 0.0}),
    ("greater_than", {"gt": 0.5}),
    ("greater_than_equal", {"ge": 1.0}),
    ("greater_than_equal", {"ge": -3.4028234663852886e38}),
    ("less_than", {"lt": 1e20}),
    ("less_than", {"lt": 1e-7}),
    ("less_than_equal", {"le": 9223372036854775807}),
    ("less_than_equal", {"le": "2020-01-01"}),
    ("less_than_equal", {"le": 0.1}),
    ("multiple_of", {"multiple_of": 3}),
    ("multiple_of", {"multiple_of": 0.5}),
    ("string_pattern_mismatch", {"pattern": "^\\d+$"}),
    ("literal_error", {"expected": "'a' or 'b'"}),
    ("enum", {"expected": "1, 2 or 3"}),
    ("uuid_parsing", {"error": "invalid length: found 1"}),
    ("uuid_version", {"expected_version": 4}),
    ("datetime_parsing", {"error": "input is too short"}),
    ("decimal_max_digits", {"max_digits": 1}),
    ("decimal_max_digits", {"max_digits": 3}),
    ("decimal_max_places", {"decimal_places": 1}),
    ("decimal_whole_digits", {"whole_digits": 2}),
    ("url_too_long", {"max_length": 2083}),
    ("url_scheme", {"expected_schemes": "'http' or 'https'"}),
    ("union_tag_invalid", {"discriminator": "'kind'", "tag": "x", "expected_tags": "'a', 'b'"}),
    ("timezone_offset", {"tz_expected": 3600, "tz_actual": 0}),
    ("model_type", {"class_name": "Item"}),
    ("json_invalid", {"error": "expected value at line 1 column 1"}),
    ("missing", None),
    ("model_attributes_type", None),
    ("list_type", None),
    ("dict_type", None),
    ("none_required", None),
    ("extra_forbidden", None),
    ("bytes_invalid_encoding", {"encoding": "base64", "encoding_error": "bad"}),
]
CUSTOM = [
    ("bad {x}", {"x": 5}),
    ("bad {x}", {"x": "five"}),
    ("{a} and {b}", {"a": 1.5, "b": True}),
    ("{a} and {b}", {"a": None, "b": [1, 2]}),
    ("no placeholders", None),
    ("{missing}", {"x": 1}),
    ("{x}{x}", {"x": 1e20}),
    ("{x}", {"x": 1.0}),
    ("{x}", {"x": 10 ** 20}),
]

# str(ValidationError): (annotation, input)
STR_ERRORS = [
    ("int", int, "x"),
    ("List[int]", typing.List[int], ["1", "x", "yy"]),
    ("Dict[str, int]", typing.Dict[str, int], {"a.b": "x", "c": 1}),
    ("Tuple[int,int,int]", typing.Tuple[int, int, int], ["1", "2", "3", "4"]),
    ("long input", int, "x" * 80),
    ("unicode input", int, "é" * 40 + "z" * 40),
    ("float", float, "1,5"),
    ("bool", bool, "maybe"),
    ("Literal", Literal["a", "b"], "c"),
    ("UUID", uuidlib.UUID, "zz"),
    ("quote", int, "it's"),
    ("both quotes", int, "it's \"x\""),
    ("newline", int, "a\nb\\"),
    ("control", int, "a\x00\x7f\u200b\u00e9"),
    ("List[str]", typing.List[str], "abc"),
]


# `pattern` (decision D-027 D4): which strings the Rust regex engine matches
PATTERNS = [r"\d", r"^\d+$", r"^\w+$", r"\w", r"^\s+$", r"\s", r"^\S+$", r"^\D+$", r"^\W+$", r"^[\d_]+$",
            r"^[\w.-]+$", r"^[\s,]+$", r"[^\d]", r"^\\d$", r"^[\\d]$", r"^a\db$", r"(\d)(\w)", r"^\p{L}+$",
            r"^[a-z\d]+$", r"^\x41$"]
PATTERN_INPUTS = ["", "123", "\u0663\u0664", "\uff11\uff12\uff13", "abc", "ABC", "\u00e9", "\u65e5\u672c\u8a9e", "a b", "a\u00a0b",
                  "a\u3000b", "a\u2003b", "a\u0085b", "a\u2028b", "a\u200bb", "a_b", "x-y", "a.b", "\u00aa", "\u00b7", "\u0300",
                  "\u2167", "\u24d0", "\u0e51\u0e52", "\u00b2", "\u00bd", "foo", "a foo b", "foo\u00e9", "\u00e9foo", " ", "\t", "\n",
                  "\u200c", "\u203f", "\u2160", "1_2", "a1", "A", "\\d", "\\", "x\u0301"]


def pattern_cases():
    out = {"patterns": PATTERNS, "inputs": PATTERN_INPUTS, "matches": []}
    for pat in PATTERNS:
        ta = TypeAdapter(Annotated[str, Field(pattern=pat)])
        row = []
        for s in PATTERN_INPUTS:
            try:
                ta.validate_python(s)
                row.append(True)
            except ValidationError:
                row.append(False)
        out["matches"].append(row)
    return out


def render_cases():
    out = []
    for typ, ctx in RENDER:
        try:
            msg = pydantic_core.PydanticKnownError(typ, ctx).message()
        except Exception as e:  # pragma: no cover
            raise SystemExit("render %s %r: %s" % (typ, ctx, e))
        out.append({"type": typ, "ctx": ctx, "msg": msg})
    # value_error / assertion_error take an exception object
    for typ in ("value_error", "assertion_error"):
        for err in (ValueError("boom"), AssertionError("bad thing"), None):
            msg = pydantic_core.PydanticKnownError(typ, {"error": err}).message()
            out.append({"type": typ, "error": None if err is None else str(err), "msg": msg})
    return out


def custom_cases():
    out = []
    for tmpl, ctx in CUSTOM:
        out.append({"template": tmpl, "ctx": ctx, "msg": pydantic_core.PydanticCustomError("t", tmpl, ctx).message()})
    return out


def str_error_cases():
    out = []
    for name, ann, value in STR_ERRORS:
        try:
            TypeAdapter(ann).validate_python(value)
        except ValidationError as e:
            out.append({"name": name, "input": value, "str": str(e), "errors": [
                {"type": d["type"], "loc": list(d["loc"]), "msg": d["msg"], "input": jsonable(d["input"]),
                 **({"ctx": jsonable(d["ctx"])} if "ctx" in d else {})} for d in e.errors(include_url=False)]})
    return out


def float32_case(name, ta, bounded, s):
    """A Go float32 takes any float (NaN and Inf included) except a finite value
    beyond +-MaxFloat32, which is the error of the bounded model."""
    r = run(ta, s)
    if "v" in r and r["v"].get("float") is not None:
        f = float(r["v"]["float"])
        if math.isfinite(f) and abs(f) > F32MAX:
            return run(bounded, s)
    return r


def datetime_dump_cases(ta, inputs):
    """What pydantic writes for a validated datetime: dump_json (the model_dump_json
    path, AppendJSON) and isoformat (what jsonable_encoder gives, AppendJSONable)."""
    out = []
    for s in inputs:
        try:
            v = ta.validate_python(s)
        except ValidationError:
            continue
        out.append({"in": s, "dump": ta.dump_json(v).decode(), "iso": v.isoformat(),
                    "tz": None if v.utcoffset() is None else int(v.utcoffset().total_seconds())})
    return out


def main():
    corp = {}
    types = {}
    for name, (ann, cname) in TYPES.items():
        ta = TypeAdapter(ann)
        inputs = corpus(cname)
        # dedupe, keep order
        seen = set()
        ins = []
        for s in inputs:
            if s not in seen:
                seen.add(s)
                ins.append(s)
        corp[name] = ins
        if name == "float32":
            bounded = TypeAdapter(Annotated[float, Field(ge=-F32MAX, le=F32MAX)])
            types[name] = [float32_case(name, ta, bounded, s) for s in ins]
        else:
            types[name] = [run(ta, s) for s in ins]
    for name, (ann, cname) in LISTS.items():
        ta = TypeAdapter(ann)
        ins = list_inputs(cname)
        corp[name] = ins
        types[name] = [run(ta, s) for s in ins]
    out = {
        "meta": {
            "generator": "schema/testdata/gen_lax_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
            "mode": "TypeAdapter(T).validate_python(input) (lax)",
        },
        "inputs": corp,
        "results": types,
        "render": render_cases(),
        "custom": custom_cases(),
        "str_errors": str_error_cases(),
        "pattern": pattern_cases(),
        "datetime_dump": datetime_dump_cases(TypeAdapter(dt.datetime), corp["datetime"][:400]),
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
