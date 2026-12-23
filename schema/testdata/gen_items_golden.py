#!/usr/bin/env python3
"""Generate items_golden.json.gz: what real pydantic does with constraints on the
elements of a list, a tuple and a dict (P1-15, the `items_` tags).

Two kinds of cases are recorded, as in gen_constraint_golden.py and
gen_jsonschema_golden.py:

  inputs / results  TypeAdapter(T).validate_python(json.loads(text.encode()),
                    from_attributes=True) for every spec and every text of its
                    corpus (how FastAPI validates a request body field, D-025). The
                    result is the value or the errors(include_url=False) list.
  schema            IgFields.model_json_schema(ref_template=...), in validation
                    mode, of a model that has one field per spec.

Every spec mirrors one field of the Go struct IgFields (items_golden_test.go), one to
one: the name is the json tag, the annotation is what the Go type and tags mean to
pydantic. `items_ge:"1"` on []int is List[Annotated[int, Field(ge=1)]], with the range
of the Go integer merged in like gen_constraint_golden.IB does.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_items_golden.py > items_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same bytes.
"""
import datetime as dt
import gzip
import io
import json
import os
import random
import sys
from typing import Annotated, Dict, List, Literal, Optional, Tuple

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pydantic
import pydantic_core
from pydantic import BaseModel, Field, TypeAdapter

import gen_constraint_golden as cg
import gen_decode_golden as dg

SEED = 20261226
rnd = random.Random(SEED)
IB = cg.IB
I64, I8, U16 = cg.I64, cg.I8, (0, 2 ** 16 - 1)
REF = "#/components/schemas/{model}"

# ---------------------------------------------------------------------------
# corpora

INT_ELEMS = ["1", "2", "3", "5", "10", "0", "-1", "100", "101", "105", "7", "2.0", "1.5", '"3"', '"x"', "null", "true",
             "[]", "{}", "9223372036854775808", "127", "128", "-129", "300", "65535", "65536"]
STR_ELEMS = ['"a"', '"ab"', '"abc"', '"abcd"', '"abcde"', '"b"', '"x"', '"y"', '"z"', '""', '"ABC"', '"a1"', '"1"', "1",
             "null", "true", "[]", '"日本語"', '"😀😀"', '"é"']
FLOAT_ELEMS = ["0.5", "1", "1.5", "0", "-0.5", "2", "2.5", "0.25", "1e3", '"1.5"', '"x"', "null", "true", "[]",
               "0.0001", "3.0"]
LIT_ELEMS = ['"a"', '"b"', '"c"', '"A"', '""', "1", "null", "true", "[]", '"ab"']
LITINT_ELEMS = ["1", "2", "3", "0", "1.0", "2.0", "1.5", '"1"', "true", "null", "-1"]
TIME_ELEMS = ['"2020-01-01T00:00:00Z"', '"2019-12-31T23:59:59Z"', '"2020-01-01T00:00:01Z"', '"2021-06-01"', "1577836800",
              "1577836801", "1577836799", '"x"', "null", "1577836800000"]
BYTES_ELEMS = ['"a"', '"ab"', '"abc"', '""', "1", "null", "[]", '"日"']
LISTI_ELEMS = ["[]", "[1]", "[1,2]", "[1,2,3]", '["x"]', "null", "1", "{}", "[null]", "[[]]"]
DICTI_ELEMS = ["{}", '{"a":1}', '{"a":1,"b":2}', '{"a":1,"b":2,"c":3}', "[]", "null", '{"a":"x"}', '{"a":null}']
OPTI_ELEMS = INT_ELEMS


def lists(pool, n=120, maxlen=6):
    out = ["[]", "null", "1", '"abc"', "{}", '"[1]"']
    for k in range(0, 5):
        out.append("[" + ",".join(rnd.choice(pool) for _ in range(k)) + "]")
    for _ in range(n):
        k = rnd.randint(0, maxlen)
        out.append("[" + ",".join(rnd.choice(pool) for _ in range(k)) + "]")
    # every element alone, as the first, the last and the only one
    for e in pool:
        out.append("[" + e + "]")
        out.append("[" + pool[0] + "," + e + "]")
    return out


def dicts(pool, n=100):
    keys = ["a", "b", "c", "d", "1", "x", ""]
    out = ["{}", "null", "[]", '"x"', "1"]
    for e in pool:
        out.append('{"a":%s}' % e)
        out.append('{"a":%s,"b":%s}' % (pool[0], e))
    for _ in range(n):
        k = rnd.randint(0, 5)
        out.append("{" + ",".join('"%s":%s' % (rnd.choice(keys), rnd.choice(pool)) for _ in range(k)) + "}")
    return out


def tuples(pool, n=100):
    out = ["[]", "null", "[1]", "[1,2]", "[1,2,3]", "[1,2,3,4]", "{}", '"abc"']
    for _ in range(n):
        k = rnd.choice([2, 3, 3, 3, 4])
        out.append("[" + ",".join(rnd.choice(pool) for _ in range(k)) + "]")
    for e in pool:
        out.append("[1,%s,3]" % e)
        out.append("[%s,2,3]" % e)
    return out


# ---------------------------------------------------------------------------
# specs: name -> (annotation, corpus)

GE1 = IB(*I64, ge=1)
SPECS = {
    # list[Annotated[int, Field(ge=1)]]
    "l_ge": (List[GE1], lists(INT_ELEMS)),
    # []int8 items_gt:"0": the range of int8 is part of the element's constraints
    "l_gt8": (List[IB(*I8, gt=0)], lists(INT_ELEMS)),
    # []string items_enum:"a,b"
    "l_lit": (List[Literal["a", "b"]], lists(LIT_ELEMS)),
    "l_litint": (List[Literal[1, 2]], lists(LITINT_ELEMS)),
    "l_minlen": (List[Annotated[str, Field(min_length=3)]], lists(STR_ELEMS)),
    "l_pat": (List[Annotated[str, Field(pattern="^[a-z]+$")]], lists(STR_ELEMS)),
    "l_strlen": (List[Annotated[str, Field(min_length=2, max_length=4, pattern="^[a-z0-9]+$")]], lists(STR_ELEMS)),
    # the length of the list and of its elements
    "l_both": (Annotated[List[GE1], Field(min_length=1, max_length=3)], lists(INT_ELEMS, maxlen=5)),
    # []*int items_gt:"0": the pointer is looked through
    "l_ptr": (List[Optional[IB(*I64, gt=0)]], lists(OPTI_ELEMS)),
    "l_float": (List[Annotated[float, Field(gt=0, multiple_of=0.5)]], lists(FLOAT_ELEMS)),
    "l_mult": (List[IB(*I64, multiple_of=5, le=100)], lists(INT_ELEMS)),
    "l_u16": (List[IB(*U16, le=200)], lists(INT_ELEMS)),
    "l_time": (List[Annotated[dt.datetime, Field(gt=1577836800)]], lists(TIME_ELEMS, n=40)),
    "l_bytes": (List[Annotated[bytes, Field(min_length=2)]], lists(BYTES_ELEMS, n=40)),
    # [][]int items_min_length:"1": the elements are lists
    "ll_len": (List[Annotated[List[IB(*I64)], Field(min_length=1)]], lists(LISTI_ELEMS)),
    "lm_len": (List[Annotated[Dict[str, IB(*I64)], Field(max_length=1)]], lists(DICTI_ELEMS)),
    # *[]int items_ge:"1"
    "p_list": (Optional[List[GE1]], lists(INT_ELEMS)),
    # map[string]int items_gt:"0": the constraint is on the values
    "m_gt": (Dict[str, IB(*I64, gt=0)], dicts(INT_ELEMS)),
    "m_str": (Dict[str, Annotated[str, Field(min_length=2, max_length=4)]], dicts(STR_ELEMS)),
    "m_lit": (Dict[str, Literal["x", "y"]], dicts(['"x"', '"y"', '"z"', "1", "null", '""'])),
    "m_len": (Annotated[Dict[str, IB(*I64, ge=1)], Field(min_length=1, max_length=2)], dicts(INT_ELEMS)),
    # [3]int items_ge:"1": a tuple of three
    "a_ge": (Tuple[GE1, GE1, GE1], tuples(INT_ELEMS)),
}


def P(**kw):
    """int with constraints and no range: pydantic's int has none, and neither has the
    default JSON Schema of a Go integer (WithIntegerRanges is off)."""
    return Annotated[int, Field(**kw)]


class IgFields(BaseModel):
    # the model of the JSON Schema case: one field per spec, in the order of the Go
    # struct (no docstring: it would be the description)
    l_ge: List[P(ge=1)]
    l_gt8: List[P(gt=0)]
    l_lit: List[Literal["a", "b"]]
    l_litint: List[Literal[1, 2]]
    l_minlen: List[Annotated[str, Field(min_length=3)]]
    l_pat: List[Annotated[str, Field(pattern="^[a-z]+$")]]
    l_strlen: List[Annotated[str, Field(min_length=2, max_length=4, pattern="^[a-z0-9]+$")]]
    l_both: Annotated[List[P(ge=1)], Field(min_length=1, max_length=3)]
    l_ptr: List[Optional[P(gt=0)]]
    l_float: List[Annotated[float, Field(gt=0, multiple_of=0.5)]]
    l_mult: List[P(multiple_of=5, le=100)]
    l_u16: List[P(le=200)]
    l_time: List[Annotated[dt.datetime, Field(gt=1577836800)]]
    l_bytes: List[Annotated[bytes, Field(min_length=2)]]
    ll_len: List[Annotated[List[int], Field(min_length=1)]]
    lm_len: List[Annotated[Dict[str, int], Field(max_length=1)]]
    p_list: Optional[List[P(ge=1)]] = None
    m_gt: Dict[str, P(gt=0)]
    m_str: Dict[str, Annotated[str, Field(min_length=2, max_length=4)]]
    m_lit: Dict[str, Literal["x", "y"]]
    m_len: Annotated[Dict[str, P(ge=1)], Field(min_length=1, max_length=2)]
    a_ge: Tuple[P(ge=1), P(ge=1), P(ge=1)]


def main():
    assert list(IgFields.model_fields) == list(SPECS), "IgFields and SPECS are out of step"
    inputs, results = {}, {}
    for name, (ann, corpus) in SPECS.items():
        ta = TypeAdapter(ann)
        seen, ins, res = set(), [], []
        for text in corpus:
            if text in seen or not dg.usable(text):
                continue
            seen.add(text)
            ins.append(text)
            res.append(dg.run(ta, dg.loads(text)))
        inputs[name] = ins
        results[name] = res
    schema = IgFields.model_json_schema(ref_template=REF, mode="validation")
    out = {
        "meta": {
            "generator": "schema/testdata/gen_items_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
            "mode": "TypeAdapter(T).validate_python(json.loads(text.encode()), from_attributes=True)",
        },
        "inputs": inputs,
        "results": results,
        "schema": json.dumps(schema, ensure_ascii=False, separators=(",", ":")),
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
