#!/usr/bin/env python3
"""Generate bytes_golden.json.gz: what real pydantic does with bytes fields whose model
is configured with val_json_bytes / ser_json_bytes (P5-10; FastAPI "JSON with Bytes as
Base64"), in three parts.

  decode   TypeAdapter(Model).validate_python(json.loads(text.encode()),
           from_attributes=True) for the models and the JSON texts below, recorded
           as in gen_decode_golden.py (the value or the errors(include_url=False)).
  encode   Model(...).model_dump_json() for values given as hex strings: the JSON
           text, or an error (utf8 mode on bytes that are not UTF-8).
  schema   the JSON Schema of every model in both modes, with pydantic's own generator
           and with FastAPI's (fastapi/_compat/v2.py: GenerateJsonSchema.bytes_schema).

Every model mirrors one Go struct of bytes_golden_test.go, one to one. The error
messages of bytes_invalid_encoding come from the Rust base64 and hex crates, so the
corpora try every kind of mistake: bad symbols, bad padding, bad length, trailing bits,
non-ASCII text, whitespace.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_bytes_golden.py > bytes_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same bytes.
"""
import gzip
import io
import json
import os
import random
import sys
from typing import Annotated, Dict, List, Optional

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pydantic
import pydantic_core
from pydantic import BaseModel, Field, TypeAdapter
from pydantic.json_schema import GenerateJsonSchema

import gen_decode_golden as dg

SEED = 20261227
rnd = random.Random(SEED)
REF = "#/components/schemas/{model}"


def make(name, **config):
    """A model with the members of BytesModel in the Go test and the given config."""
    ns = {
        "__annotations__": {
            "data": bytes,
            "opt": Optional[bytes],
            "items": List[bytes],
            "by": Dict[str, bytes],
            "small": Annotated[bytes, Field(min_length=2, max_length=4)],
        },
        "opt": None,
        "model_config": config,
    }
    return type(name, (BaseModel,), ns)


class BmField64(BaseModel):
    # the model of the field-level tag: one bytes member, both directions base64
    data: bytes
    model_config = {"val_json_bytes": "base64", "ser_json_bytes": "base64"}


MODELS = {
    "plain": make("BmPlain"),
    "val64": make("BmVal64", val_json_bytes="base64"),
    "ser64": make("BmSer64", ser_json_bytes="base64"),
    "both64": make("BmBoth64", val_json_bytes="base64", ser_json_bytes="base64"),
    "hex": make("BmHex", val_json_bytes="hex", ser_json_bytes="hex"),
    "valhex": make("BmValHex", val_json_bytes="hex"),
    "serhex": make("BmSerHex", ser_json_bytes="hex"),
    "mixed": make("BmMixed", val_json_bytes="base64", ser_json_bytes="hex"),
    "field64": BmField64,
}

# ---------------------------------------------------------------------------
# corpora

B64 = [
    "", "aGVsbG8=", "aGVsbG8", "aGVsbG8==", "aGVsbG8===", "SGVsbG8sIFdvcmxkIQ==", "SGVsbG8sIFdvcmxkIQ", "AAAA", "AAA",
    "AA", "A", "AAAAA", "AAAAAA", "AAAAAAA", "+/+/", "-_-_", "+/8=", "-_8=", "/w==", "_w==", "AB==", "AQ==", "AR==",
    "QR==", "QQ==", "QQ=", "Q=", "=", "==", "===", "====", "Q===", "QQ==QQ==", "QUJD\n", " QUJD", "QUJD ", "QU JD",
    "QUJD\r\n", "é", "日本語", "QUJDé", "AAAA\u0000", "!!!!", "QUJD!", "QUJ!", "Q!==", "QQ=a", "QQ=\n", "QUJDRA",
    "QUJDREU", "QUJDREVG", "QUJDREVG=", "QUJDREVG==", "QUJDREVGR0g=", "QUJDREVGR0g", "QUJDREVGR0hJ", "A=", "AA=", "AAA=",
    "AAA==", "AAAA=", "AAAA==", "AAAA====", "AAAAA=", "AAAAAA=", "AAAAAA==", "AAAAAAA=", "AAAAAAAA", "AAAAAAAA=",
    "ab+c", "ab-c", "ab/c", "ab_c", "ab+/", "ab-_", "a+b-", "a/b_", "+", "/", "-", "_", "+=", "+==", "/=", "-=",
    "AB", "AC", "AD", "Ab", "Az", "A0", "A9", "A-", "A_", "A+", "A/", "AAB", "AAC", "AAD", "AAE", "AAH", "AAP",
    "AA\n", "AAA\n", "AAAA\n", "AAAAA\n", "\nAAAA", "AAAA\nAAAA", "AAAA AAAA", "AAAA\tAAAA", "AAAé", "AAéé",
    "éAAA", "AAAAAAAAé", "AAAAAAAAAé", "Aé", "é", "éé", "😀", "A😀", "AA😀", "AAA😀",
    "AAAA😀", "\x00", "\x7f", "A\x7f", "AAAA\x7f", "=AAA", "A=AA", "AA=A", "AAA=A", "AAAA=AAA", "AAAA==AA", "====AAAA",
    "x" * 100, "QUJD" * 20, "QUJD" * 20 + "=", "QUJD" * 20 + "QQ==", "QUJD" * 7 + "Q", "QUJD" * 8 + "!", "QUJD" * 8 + "QUJ",
    "QUJD" * 9 + "QQ", "QUJD" * 9 + "QR", "QUJD" * 8 + "A!AA", "QUJD" * 8 + "AAA!", "AAAA" * 9 + "A", "AAAA" * 9 + "!",
    "AAAA" * 9 + "=",
]
HEX = [
    "", "00", "ff", "FF", "aF", "0", "abc", "abcd", "abcde", "xy", "0x12", " 12", "12 ", "é", "1é", "gg", "g0", "0g",
    "\n", "\x00", "\x01", "'", '"', "\\", "12345678", "zz", "日本", "ab\ncd", "abcdef", "ABCDEF", "AbCdEf", "000000",
    "0123456789abcdef", "0123456789ABCDEF", "g", "G", "-1", "+1", "1.5", "1_0", "  ", "­­",
    "\u0080\u0080", "ÿÿ", "😀", "😀😀", "a😀", "\t\t", "\r\n", "\x7f\x7f", "\x1f\x1f", "  ",
    "ab" * 50, "ab" * 50 + "g", "abc" * 3, "ab\x00", "A\x00", "é1", "1é1", "\\x", "\\n",
]
OTHER = ["1", "1.5", "true", "null", "[]", "{}", "[1]", '["a"]', '{"a":"b"}', "false", "0"]


def b64_chars():
    return "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/-_=!é \n"


def rand_text(alphabet, lo=0, hi=14):
    return "".join(rnd.choice(alphabet) for _ in range(rnd.randint(lo, hi)))


def jt(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"), allow_nan=False)


def docs(kind):
    """JSON documents for the model: one member at a time is varied, and random mixes."""
    base = {"data": "aGVsbG8=" if kind != "hex" else "68656c6c6f", "opt": None, "items": [], "by": {}, "small": "abc"}
    ok = {"b64": ["aGVsbG8=", "QUJD", "AAAA", "-_8=", "+/8="], "hex": ["68656c6c6f", "00ff", "ABCD", "", "aF"],
          "utf8": ["hello", "abc", "é", ""]}[kind]
    out = []

    def doc(**kw):
        d = dict(base)
        d.update(kw)
        out.append(jt(d))

    corpus = {"b64": B64, "hex": HEX, "utf8": ["hello", "é", "", "\x00", "日本"]}[kind]
    for s in corpus:
        doc(data=s)
    for s in OTHER:
        doc(data=json.loads(s))
    for s in rnd.sample(corpus, min(len(corpus), 40)):
        doc(opt=s)
        doc(items=[ok[0], s])
        doc(by={"k": s})
        doc(small=s)
    for s in rnd.sample(corpus, min(len(corpus), 25)):
        doc(items=[s, s], by={"a": s, "b": ok[1]}, small=s, data=s, opt=s)
    for _ in range(60):
        d = {}
        for k in ("data", "opt", "small"):
            if rnd.random() < 0.9:
                d[k] = rnd.choice([rnd.choice(corpus), rnd.choice(ok), None, 1, rand_text(b64_chars() if kind == "b64" else "0123456789abcdefg\n é")])
        if rnd.random() < 0.8:
            d["items"] = [rnd.choice(corpus + ok) for _ in range(rnd.randint(0, 3))]
        if rnd.random() < 0.8:
            d["by"] = {rnd.choice("abc"): rnd.choice(corpus + ok) for _ in range(rnd.randint(0, 3))}
        out.append(jt(d))
    out += ["{}", '{"data":"aGVsbG8="}', "[]", "null", '"x"', jt(base)]
    return out


def field_docs():
    out = []
    for s in B64:
        out.append(jt({"data": s}))
    for s in OTHER:
        out.append(jt({"data": json.loads(s)}))
    out += ["{}", "[]", "null"]
    return out


KINDS = {"plain": "utf8", "val64": "b64", "ser64": "utf8", "both64": "b64", "hex": "hex", "valhex": "hex",
         "serhex": "utf8", "mixed": "b64", "field64": "b64"}

# values to serialize: hex strings of the bytes
SER_VALUES = ["", "68656c6c6f", "fffe", "000102", "61" * 10, "".join("%02x" % i for i in range(256)), "c3a9", "e697a5",
              "ff", "00", "616263", "f09f9880", "c328", "80", "7f"]


def ser_cases(model):
    out = []
    fields = list(model.model_fields)
    for hx in SER_VALUES:
        for small in ("6162", "616263", "61626364"):
            d = {"data": bytes.fromhex(hx), "small": bytes.fromhex(small) if "small" in fields else None}
            kw = {"data": d["data"]}
            rec = {"data": hx}
            if "small" in fields:
                kw["small"] = d["small"]
                rec["small"] = small
                kw["opt"] = None if rnd.random() < 0.5 else bytes.fromhex(hx)
                rec["opt"] = None if kw["opt"] is None else hx
                kw["items"] = [bytes.fromhex(hx), b"x"] if rnd.random() < 0.5 else []
                rec["items"] = [x.hex() for x in kw["items"]]
                kw["by"] = {"k": bytes.fromhex(hx)} if rnd.random() < 0.5 else {}
                rec["by"] = {k: v.hex() for k, v in kw["by"].items()}
            try:
                text = model(**kw).model_dump_json()
                rec["ok"] = text
            except Exception as e:  # noqa: BLE001
                rec["err"] = type(e).__name__
            out.append(rec)
            if "small" not in fields:
                break
    return out


# the JSON Schema of FastAPI (fastapi/_compat/v2.py)
class FastAPIGenerate(GenerateJsonSchema):
    def bytes_schema(self, schema):
        json_schema = {"type": "string", "contentMediaType": "application/octet-stream"}
        bytes_mode = (self._config.ser_json_bytes if self.mode == "serialization" else self._config.val_json_bytes)
        if bytes_mode == "base64":
            json_schema["contentEncoding"] = "base64"
        self.update_with_validations(json_schema, schema, self.ValidationsMapping.bytes)
        return json_schema


def compact(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"))


def main():
    decode_in, decode_res, encode, schema = {}, {}, {}, {}
    for name, model in MODELS.items():
        ta = TypeAdapter(model)
        texts = field_docs() if name == "field64" else docs(KINDS[name])
        seen, ins, res = set(), [], []
        for text in texts:
            if text in seen or not dg.usable(text):
                continue
            seen.add(text)
            ins.append(text)
            res.append(dg.run(ta, dg.loads(text)))
        decode_in[name], decode_res[name] = ins, res
        encode[name] = ser_cases(model)
        schema[name] = {
            "pydantic": {m: compact(model.model_json_schema(mode=m, ref_template=REF)) for m in ("validation", "serialization")},
            "fastapi": {m: compact(model.model_json_schema(mode=m, ref_template=REF, schema_generator=FastAPIGenerate))
                        for m in ("validation", "serialization")},
        }
    out = {
        "meta": {
            "generator": "schema/testdata/gen_bytes_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
        },
        "inputs": decode_in,
        "results": decode_res,
        "encode": encode,
        "schema": schema,
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
