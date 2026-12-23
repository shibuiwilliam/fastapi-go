#!/usr/bin/env python3
"""Generate settings_golden.json: what real pydantic and Starlette do.

Three groups of cases, replayed by golden_test.go:

  constraints  TypeAdapter(Annotated[T, Field(...)]).validate_python(s) for a
               string s (how Load feeds a variable to a field), recorded as ok or
               as the error (type, msg, ctx). Covers multiple_of, le, lt, ge, gt,
               min_length, max_length and pattern, and the order they are checked.
  json         TypeAdapter(T).validate_python(json.loads(s)) for containers
               (pydantic-settings parses a complex variable as JSON and validates
               the result in Python mode): which JSON scalars a str, int, float or
               bool element accepts.
  dotenv       starlette.config.Config._read_file on a text, recorded as the
               dict.

Run from this directory (needs uv; the versions are those of FastAPI's lock, the
same as ../../schema/testdata/gen_lax_golden.py):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_golden.py > settings_golden.json

The output is deterministic (fixed seed, sorted keys), so regenerating gives the
same bytes.
"""
import datetime as dt
import importlib.util
import json
import os
import random
import sys
import tempfile
from typing import Annotated

from pydantic import Field, TypeAdapter, ValidationError

SEED = 20261223
HERE = os.path.dirname(os.path.abspath(__file__))
STARLETTE_CONFIG = os.path.join(HERE, "..", "..", ".ref", "starlette", "starlette", "config.py")


def number(s):
    try:
        return int(s)
    except ValueError:
        return float(s)


PY_TYPES = {
    "time.Duration": dt.timedelta, "time.Time": dt.datetime, "map[string]int": dict[str, int],
    "int": int, "float64": float, "string": str,
    "[]int": list[int], "[]string": list[str], "[]float64": list[float], "[]bool": list[bool],
    "bool": bool, "map[string]int": dict[str, int], "map[string]string": dict[str, str],
}


def outcome(adapter, value):
    try:
        adapter.validate_python(value)
        return {"ok": True}
    except ValidationError as e:
        # e.json() renders ctx as JSON (a datetime bound as 2020-01-01T00:00:00Z,
        # a float bound as 0.0), which is what FastAPI sends.
        return {"ok": False, "errors": [
            {"type": d["type"], "msg": d["msg"], "ctx": d.get("ctx", {})}
            for d in json.loads(e.json(include_url=False))
        ]}


def constraint_case(go, tags, inp):
    kw = {}
    for k, v in tags.items():
        if go == "time.Duration" and k in ("gt", "ge", "lt", "le"):
            kw[k] = dt.timedelta(seconds=number(v))  # the tag is in seconds
        elif go == "time.Time" and k in ("gt", "ge", "lt", "le"):
            kw[k] = dt.datetime.fromtimestamp(number(v), tz=dt.timezone.utc)  # Unix seconds
        else:
            kw[k] = v if k == "pattern" else number(v) if k in ("gt", "ge", "lt", "le", "multiple_of") else int(v)
    t = Annotated[PY_TYPES[go], Field(**kw)]
    value = inp
    if go.startswith("[]"):
        value = inp  # list of str items
    r = outcome(TypeAdapter(t), value)
    r.update({"go": go, "tags": tags, "input": inp})
    return r


def constraints():
    cases = []
    floats = ["0", "0.1", "0.2", "0.3", "0.30000000000000004", "0.25", "-0.3", "-0.1", "1", "1.5", "7", "-7",
              "1e-9", "1.0000000005", "2e-9", "0.0000000011", "123456789.1", "1e10", "1e16", "nan", "inf", "-inf",
              " 0.3", "1_0", "0.299999999"]
    for m in ["0.1", "0.5", "2", "3", "1e-9", "1e10", "0.3", "1.5"]:
        for x in floats:
            cases.append(constraint_case("float64", {"multiple_of": m}, x))
    ints = ["0", "1", "-1", "2", "-2", "3", "6", "7", "-7", "9", "100", "9223372036854775807", "-9223372036854775808", "1.0", "1.5", "x"]
    for m in ["2", "3", "7"]:
        for x in ints:
            cases.append(constraint_case("int", {"multiple_of": m}, x))
    bounds = [("ge", "1"), ("gt", "1"), ("le", "10"), ("lt", "10"), ("ge", "-1.5"), ("gt", "0.5"), ("le", "2.5"), ("lt", "-0.5")]
    xs = ["-2", "-1", "0", "1", "2", "3", "10", "11", "1.0", "x"]
    for tag, b in bounds:
        for x in xs:
            if "." not in b:  # pydantic: 'ge' must be coercible to an integer
                cases.append(constraint_case("int", {tag: b}, x))
        for x in xs + ["nan", "inf", "-inf", "-1.5", "0.5", "2.5", "-0.5"]:
            cases.append(constraint_case("float64", {tag: b}, x))
    # several constraints: the first violation in pydantic's order is the one reported
    for tags in [
        {"multiple_of": "3", "le": "5"}, {"multiple_of": "3", "ge": "100"}, {"le": "5", "ge": "10"},
        {"lt": "5", "gt": "10"}, {"ge": "3", "gt": "3"}, {"le": "3", "lt": "3"}, {"ge": "1", "le": "5", "multiple_of": "2"},
    ]:
        for x in ["-1", "0", "1", "3", "4", "5", "6", "7", "10", "11", "99", "102"]:
            cases.append(constraint_case("int", tags, x))
            cases.append(constraint_case("float64", tags, x))
    strings = ["", "a", "ab", "abc", "abcd", "abcde", "é", "éé", "ééééé", "\U0001F600", "\U0001F600\U0001F600\U0001F600",
               "ABC", "abc\n", "a b", "123", "xyz9", "日本語"]
    for tags in [
        {"min_length": "2"}, {"max_length": "3"}, {"min_length": "2", "max_length": "4"}, {"min_length": "0"},
        {"pattern": "^[a-z]+$"}, {"pattern": "^[a-z]{3}$"}, {"pattern": "[0-9]"}, {"pattern": "^\\p{L}+$"},
        {"min_length": "2", "pattern": "^[a-z]+$"}, {"max_length": "2", "pattern": "^[a-z]+$"},
    ]:
        for s in strings:
            cases.append(constraint_case("string", tags, s))
    # pydantic checks max_length before the items and min_length after them
    lists = [[], ["1"], ["1", "2"], ["1", "2", "3"], ["1", "2", "3", "4"], ["x"], ["1", "x", "3"], ["x", "y"],
             ["x", "y", "z"], ["1", "x", "3", "4"]]
    for tags in [{"min_length": "1"}, {"max_length": "2"}, {"min_length": "2", "max_length": "3"}, {"min_length": "3"}]:
        for l in lists:
            cases.append(constraint_case("[]int", tags, l))
    durations = ["PT0S", "PT1S", "PT59S", "PT1M", "PT61S", "PT1H", "-PT1S", "1 day, 00:00:00", "P1DT1H", "00:01:00", "60", "59.5", "x"]
    for tags in [{"ge": "60"}, {"gt": "60"}, {"le": "60"}, {"lt": "60"}, {"ge": "60", "lt": "3600"}, {"gt": "0.5"}, {"le": "86400"}]:
        for x in durations:
            cases.append(constraint_case("time.Duration", tags, x))
    times = ["2019-12-31T23:59:59Z", "2020-01-01T00:00:00Z", "2020-01-01T00:00:01Z", "2020-01-01T01:00:00+01:00",
             "2020-01-01T00:00:00+00:00", "2021-06-01T12:00:00Z", "1577836800", "1577836801", "x", "2020-01-01 00:00:00Z"]
    for tags in [{"gt": "1577836800"}, {"ge": "1577836800"}, {"lt": "1577836800"}, {"le": "1577836800"}, {"ge": "1577836800", "lt": "1609459200"}]:
        for x in times:
            cases.append(constraint_case("time.Time", tags, x))
    # a dict: max_length first (the items are dropped), min_length after the items
    for tags in [{"max_length": "1"}, {"min_length": "2"}, {"min_length": "1", "max_length": "2"}]:
        for text in ["{}", '{"a": 1}', '{"a": 1, "b": 2}', '{"a": 1, "b": 2, "c": 3}', '{"a": "x"}', '{"a": 1, "b": "x", "c": 3}']:
            cases.append(constraint_case("map[string]int", tags, json.loads(text)))
    return cases


def json_case(go, text):
    t = PY_TYPES[go]
    r = outcome(TypeAdapter(t), json.loads(text))
    r.update({"go": go, "input": text})
    return r


def json_cases():
    cases = []
    scalars = ['"a"', '""', '"1"', '"1.5"', '"1.0"', '"true"', '"yes"', '"0"', "5", "0", "1", "2", "-1", "1.5", "1.0", "0.0",
               "2.0", "true", "false", "null", "[1]", '{"a": 1}', "123456789012345", "1e3"]
    for go, wrap in [("[]string", "[%s]"), ("[]int", "[%s]"), ("[]float64", "[%s]"), ("[]bool", "[%s]"),
                     ("map[string]int", '{"k": %s}'), ("map[string]string", '{"k": %s}')]:
        for s in scalars:
            cases.append(json_case(go, wrap % s))
    cases.append(json_case("[]int", "[1, 2, 3]"))
    cases.append(json_case("[]string", '["a", 5, "c", null]'))
    cases.append(json_case("[]int", '[1, "x", 2.5, null]'))
    cases.append(json_case("map[string]int", '{"a": 1, "b": "x", "c": 1.5}'))
    return cases


def load_starlette_config():
    spec = importlib.util.spec_from_file_location("starlette_config", STARLETTE_CONFIG)
    mod = importlib.util.module_from_spec(spec)
    sys.modules["starlette_config"] = mod
    spec.loader.exec_module(mod)
    return mod.Config


def read_env(Config, text):
    with tempfile.TemporaryDirectory() as d:
        p = os.path.join(d, ".env")
        with open(p, "w", encoding="utf-8", newline="") as f:  # keep \r, \r\n as written
            f.write(text)
        # Config._read_file opens the file in text mode (universal newlines).
        return Config(p).file_values


def dotenv_cases():
    Config = load_starlette_config()
    texts = [
        "# Do not commit to source control\nDATABASE_URL=postgres://user:pass@localhost/dbname\nREQUEST_HOSTNAME=example.com\nSECRET_KEY=12345\nBOOL_AS_INT=0\n\n\n",
        "MESSAGE=Hello 世界\n",
        "SINGLE='say \"hi\"'\nDOUBLE=\"it's\"\nTRAILING=\"secret'\"\nUNQUOTED=abc\nQUOTE=\"\n",
        "DEBUG=true # on\n", "A=b # c\nB='x # y'\n", "A=\"a\\nb\"\nB='a\\tb'\n", "A=${B}\nB=1\n", "A=1\r\nB=2\r\n", "A=1\rB=2",
        "A=\"multi\nline\"\n", "  A = ' x '  \n", "A=\nB=''\nC=\"\"\n", "A==\n", "A=b=c=d\n", "KEY\nA=1\n", "#A=1\n A=2\n  #B=3\n",
        "A='\nB=\"", "A=''\nB=\"\"\nC=''''\n", "A=\"'\"\n",
        "A=x\x1c\nB=\x1fy\n", "A=\x85z\n", "A=\xa0z\xa0\n", "A= z \n", "A=​z\n", "\x0bA=1\x0c\n", "A=1\x1d\nB=2\n",
        "A=1 B=2\n", "A=1\x85B=2\n", "A=1\x0bB=2\n",
    ]
    frags = ["A", "B", "=", "=", " ", "\t", "\n", "\r\n", "\r", "'", '"', "#", "x", "1", "é", "export ", "\x1c", "\x1f", "\xa0", "\x85", " ", " ", "\x0b", "\x0c", "​", "\\", "$"]
    rng = random.Random(SEED)
    for _ in range(600):
        texts.append("".join(rng.choice(frags) for _ in range(rng.randint(1, 14))))
    cases = []
    for t in texts:
        vals = read_env(Config, t)
        # Differences Load documents on purpose; the Go parser must agree with
        # Starlette everywhere else, so those inputs are left out of the golden.
        if any(k == "" or k.startswith("export") and len(k) > 6 and k[6] in " \t" for k in vals):
            continue
        cases.append({"input": t, "values": vals})
    return cases


def main():
    out = {"constraints": constraints(), "json": json_cases(), "dotenv": dotenv_cases()}
    sys.stdout.write(json.dumps(out, sort_keys=True, indent=1, ensure_ascii=True) + "\n")


if __name__ == "__main__":
    main()
