#!/usr/bin/env python3
"""Generate types_golden.json.gz: what real pydantic does with the value types of P1-22
(set, date, time, EmailStr, HttpUrl, AnyUrl), in three parts as in gen_items_golden.py.

  inputs / results  TypeAdapter(T).validate_python(json.loads(text.encode()),
                    from_attributes=True) for every spec and every text of its corpus
                    (how FastAPI validates a request body field, D-025). The result is
                    the value (see enc below) or the errors(include_url=False) list.
  dumps             what model_dump_json() writes for a model of these types.
  schema            TgFields.model_json_schema(ref_template=...), validation mode.

Every spec mirrors one field of the Go struct TgFields (types_golden_test.go): the name is
the json tag, the annotation is what the Go type and tags mean to pydantic.

The value of a result is written by enc: a date and a time as their isoformat() text, a
set as the sorted list of its members (Python's order of a set is not defined), a URL and an
email as the text pydantic normalizes them to; everything else as gen_decode_golden.enc.

Run from this directory (needs uv; pydantic 2.14.4 / pydantic-core 2.50.5 and, for EmailStr,
email-validator):

    uv run --python 3.13 --no-project --with pydantic[email]==2.14.4 python -I gen_types_golden.py > types_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same bytes.
"""
import datetime as dt
import gzip
import io
import json
import os
import random
import sys
from typing import Annotated, Dict, List, Literal, Optional, Set

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import pydantic
import pydantic_core
from pydantic import AnyUrl, BaseModel, EmailStr, Field, HttpUrl, TypeAdapter

import gen_constraint_golden as cg
import gen_decode_golden as dg

SEED = 20261228
rnd = random.Random(SEED)
IB = cg.IB
I64 = cg.I64
REF = "#/components/schemas/{model}"

_enc = dg.enc


def enc(v):
    if isinstance(v, (set, frozenset)):
        return {"set": sorted((enc(x) for x in v), key=lambda e: json.dumps(e, sort_keys=True, ensure_ascii=False))}
    if isinstance(v, dt.datetime):
        return _enc(v)
    if isinstance(v, (dt.date, dt.time)):
        return {"iso": v.isoformat()}
    if isinstance(v, pydantic_core.Url) or type(v).__name__ in ("HttpUrl", "AnyUrl"):
        return {"url": str(v)}
    return _enc(v)


dg.enc = enc

# ---------------------------------------------------------------------------
# corpora


def jt(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"), allow_nan=False)


def lists(pool, n=100, maxlen=6):
    out = ["[]", "null", "1", '"abc"', "{}", '"[1]"', '{"a":1}', "true", "1.5", '""']
    for k in range(0, 5):
        out.append("[" + ",".join(rnd.choice(pool) for _ in range(k)) + "]")
    for _ in range(n):
        k = rnd.randint(0, maxlen)
        out.append("[" + ",".join(rnd.choice(pool) for _ in range(k)) + "]")
    for e in pool:
        out.append("[" + e + "]")
        out.append("[" + pool[0] + "," + e + "," + pool[0] + "]")
        out.append("[" + e + "," + e + "]")
    return out


INTS = ["1", "2", "3", "0", "-1", "2.0", "1.0", "1.5", '"3"', '"x"', "null", "true", "false", "[]", "{}", "9223372036854775808",
        "100", '" 4 "', "1e2"]
STRS = ['"a"', '"b"', '"c"', '"A"', '""', '"abc"', "1", "null", "true", "[]", '"é"', '"a b"']
LITS = ['"a"', '"b"', '"c"', "1", "null", '""']

DATES = ["2020-01-01", "2020-1-1", "2020-02-30", "2020-02-29", "2021-02-29", "2020-01-01T00:00:00", "2020-01-01T00:00:01",
         "2020-01-01T00:00:00Z", "2020-01-01 00:00:00", "2020-01-01T00:00:00+01:00", "2020-01-01T00:00:00.5", "2020-12-31T24:00:00",
         "0000-01-01", "0001-01-01", "9999-12-31", "10000-01-01", "2020-13-01", "2020-00-10", "2020-01-00", "2020-01-32",
         "+2020-01-01", "20200101", "2020/01/01", "01-01-2020", "2020-01", "2020", "x", "", " 2020-01-01", "2020-01-01 ",
         "1970-01-01", "1969-12-31", "2020-01-01T", "2020-01-01T00:00", "2020-01-01T00:00:00 ", "٢٠٢٠-٠١-٠١", "2020-01-01\n",
         "1577836800", "1577836801", "0", "-86400", "1e3", "86400", "253402300800", "-62135596800", "-62135596801", "253402214400"]
DATE_NUMS = ["0", "1", "-1", "86400", "-86400", "86400.0", "86400.5", "1577836800", "1577836801", "1577836800.0", "1577836800.5",
             "1577836800000", "1577836799999", "20000000000", "20000000001", "1e11", "1e10", "2e10", "253402300800",
             "253402214400", "-62135596800", "-62135596801", "9223372036854775807", "1e308", "true", "false", "null", "[]", "{}",
             "315532800", "-1.5", "0.0", "-0.0"]


def date_corpus():
    out = [jt(s) for s in DATES] + DATE_NUMS
    for _ in range(40):
        y, m, d = rnd.randint(1, 9999), rnd.randint(1, 12), rnd.randint(1, 31)
        out.append(jt("%04d-%02d-%02d" % (y, m, d)))
        out.append(jt("%04d-%02d-%02dT00:00:00" % (y, m, d)))
        out.append(jt("%04d-%02d-%02dT%02d:%02d:%02d" % (y, m, d, rnd.randint(0, 2), rnd.randint(0, 1), rnd.randint(0, 1))))
    return out


TIMES = ["10:20:30", "10:20", "10:20:30.5", "10:20:30.123456", "10:20:30.1234567", "10:20:30.", "10:20:30Z", "10:20:30z",
         "10:20:30+01:00", "10:20:30-05:30", "10:20:30+0100", "10:20:30+01", "10:20:30+24:00", "10:20:30+23:59", "10:20:30+25:00",
         "10:20:30+01:60", "10:20:30 +01:00", "10:20:30 ", " 10:20:30", "24:00:00", "23:59:60", "23:59:59", "00:00:00", "25:00:00",
         "10:60:00", "1:2:3", "01:02:03", "T10:20:30", "2020-01-01T10:20:30", "2020-01-01 10:20:30", "10-20-30", "10:20:3", "10:2",
         "1020", "102030", "x", "", ":", "::", "10:", "10:20:", "10:20:30:40", "10:20:30.5.5", "10:20:30,5", "10:20:30.5Z",
         "10:20:30.5+01:00", "٢٣:٥٩:٥٩", "10:20:30\n", "12:00:00.000001", "12:00:00.0000001", "12:00:00.9999999"]
TIME_NUMS = ["0", "1", "3600", "86399", "86400", "86401", "-1", "-0.5", "3600.5", "3600.25", "0.0000005", "0.9999995", "0.999999",
             "1e3", "1e10", "4294967295", "4294967296", "1e19", "true", "false", "null", "[]", "{}", "59.999999", "86399.5",
             "86399.9999999", "1.5", "0.0"]


def time_corpus():
    out = [jt(s) for s in TIMES] + TIME_NUMS
    for _ in range(40):
        out.append(jt("%02d:%02d:%02d" % (rnd.randint(0, 25), rnd.randint(0, 61), rnd.randint(0, 61))))
        out.append(jt("%02d:%02d:%02d.%d%s" % (rnd.randint(0, 23), rnd.randint(0, 59), rnd.randint(0, 59), rnd.randint(0, 9999999),
                                              rnd.choice(["", "Z", "+01:00", "-23:59", "+00:00"]))))
    return out


EMAILS = [
    "a@example.com", "A@Example.COM", "Foo.Bar@Example.Com", "foo+tag@sub.example.org", "x@y.co", "a@b.c", "a@b", "a@b.", "a@.com",
    "a@-b.com", "a@b-.com", "a@b..com", "a..b@example.com", ".a@example.com", "a.@example.com", "@example.com", "a@", "a", "", " ",
    "a b@example.com", "a@exa mple.com", " a@example.com ", "\ta@example.com", "a@example.com\n", "a@example.com\r", "Name <a@example.com>",
    '"Name" <a@example.com>', "Name Two <a@example.com>", "<a@example.com>", "Name <a@example.com", "Name a@example.com>", "a@example.com>",
    "<a@example.com> x", "a<b@example.com", '"a b"@example.com', '"a@b"@example.com', '"a\\"b"@example.com', '"a"@example.com', '""@example.com',
    '"a', 'a"@example.com', 'a"b@example.com', "a@b@example.com", "a@@example.com", "a@example..com", "a@example.com.", "a@example.c0m",
    "a@example.123", "a@123.123.123.123", "a@[123.123.123.123]", "a@[IPv6:::1]", "a@[1.2.3]", "a@[x]", "a@[", "a@]", "a@localhost",
    "a@example.local", "a@example.test", "a@test", "a@foo.invalid", "a@x.onion", "a@x.arpa", "a@example.example", "a@xn--bcher-kva.example",
    "a@xn--", "a@ab--cd.com", "a@xn--ab.com", "a@AB--cd.com", "tést@example.com", "测试@example.com", "a@测试.com", "a@exämple.com", "a@EXÄMPLE.com",
    "\u00a0a@example.com", "a\u00a0@example.com", "a@example.com\u00a0", "a\u200b@example.com", "a@exa\u200bmple.com", "\u0301a@example.com",
    "a\u0301@example.com", "＠", "a＠example.com", "a﹫example.com", "a@example.com ", "a@Ex.Co", "INFO@example.com", "Postmaster@example.com",
    "Support+x@example.com", "WWW@example.com", "a!#$%&'*+-/=?^_`{|}~@example.com", "a(b)@example.com", "a,b@example.com", "a;b@example.com",
    "a:b@example.com", "a[b]@example.com", "a\\b@example.com", "a/b@example.com", "a@exa_mple.com", "a@exa!mple.com", "a@exa,mple.com",
    "a@example.com/", "a@example.com:80", "a@example.com?x", "a@@", "@@", "@", "..", "a@..", "a@.", "a@-", "-@-.com", "a@a-b.com", "a@a--b.com",
    "a" * 64 + "@example.com", "a" * 65 + "@example.com", "a" * 250 + "@example.com", "a@" + "b" * 63 + ".com", "a@" + "b" * 64 + ".com",
    "a@" + ".".join(["b" * 60] * 5) + ".com", "a@" + "b" * 250 + ".com", "x" * 2049, "a@" + "b" * 2050, "é@example.com", "a@é.com", "a@xn--9ca.com",
    "a@ex\x00ample.com", "a\x00@example.com", "a@example.com\x7f", "\x7fa@example.com", "a@example.com\u2028", "a\u2028@example.com",
    "a\U0001f600@example.com", "a@\U0001f600.com", "a@example.com\U0001f600", "😀", "a@1", "a@1.2", "a@a.1", "a@a.a1", "a@a.1a", "a@a.b-", "a@a.b1",
    "a b <c@example.com>", "a.b <c@example.com>", "a, b <c@example.com>", '"a, b" <c@example.com>', "é <c@example.com>", "<>", "< a@example.com >",
    "  Name  <  a@example.com  >  ", "Name<a@example.com>", "Name <a@example.com> ", "Name <a@exa mple.com>", "Name <a>", "Name <@example.com>",
    "a@ＥＸＡＭＰＬＥ.com", "a@example。com", "a@ｅｘａｍｐｌｅ．com", "a@exa｡mple.com", "ａ@example.com", "a@ＥＸＡＭＰＬＥ",
]


URLS = ["http://example.com", "http://example.com:80", "https://example.com:443/", "http://example.com:8080/a/../b/./c",
        "http://EXAMPLE.com/Path?Q=1#Frag", "http://user:pw@host/", "http://us er@host/", "http://host/a b", "http://host/%7Efoo",
        "http://host/é", "http://é.com/", "http://host/?q=a b&r=é", "http://host/#a b", "http:/example.com", "http:example.com",
        "http:\\\\example.com\\a", "  http://example.com  ", "http://exa\tmple.com", "http://[::1]/", "http://[::1]:8000/x",
        "http://[1:2:3:4:5:6:7:8]", "http://127.0.0.1/", "http://0x7f.1/", "http://1.2.3/", "http://256.1.1.1/", "http://1.2.3.4.5/",
        "http://example.com:99999/", "http://example.com:abc/", "http://exa mple.com/", "http://exa<mple.com/", "http://exa%41mple.com/",
        "http://-example.com/", "http://example-.com/", "http://a..b/", "http://./", "http://example.com./", "http://localhost/", "http:///",
        "http://", "http://@/", "http://user@/", "ftp://example.com/x", "mailto:a@b.c", "file:///tmp/x", "javascript:alert(1)",
        "data:text/plain,hi", "", " ", "x", "//example.com", "/path", "http://exam_ple.com/", "http://example.com/?", "http://example.com/#",
        "http://example.com?a=1", "http://example.com#x", "HTTP://EXAMPLE.COM", "http://example.com/a//b", "http://example.com/a/",
        "http://example.com/..", "http://example.com/%2e%2E/x", "http://example.com/%zz", "http://example.com/a%20b",
        "http://xn--bcher-kva.example/", "http://münchen.de/", "http://MÜNCHEN.de/", "http://日本語.jp/", "http://example.com/é?é#é",
        "http://[::ffff:1.2.3.4]/", "http://[1::2::3]/", "http://[::g]/", "http://[::1", "http://::1/", "http://example.com:/",
        "http://example.com:0/", "http://example.com:65535/", "http://example.com:65536/", "http://example.com:080/", "http://a/b?c=d&e=f#g",
        "http://a/'", "http://a/?'", 'http://a/"', "http://a/`", "http://a/{}", "http://a/|", "http://a/^", "http://a/<>", "http://a/?<>",
        "http://a/#<>`", "https://Example.com:8443/a b?q=1#f", "http://example.com/" + "a" * 2060, "http://example.com/" + "a" * 2064,
        "http://example.com/" + "a" * 2063, "http://example.com/" + "é" * 1030, "http://example.com/" + "é" * 1032,
        "redis://localhost:6379/0", "postgres://u:p@h:5432/db", "x://", "x:/a", "x:a", "ws://a.co", "wss://a.co:443", "s3://bucket/key",
        "foo+bar://h/p", "1x://h", "a_b://h", "http://A.com", "git+ssh://git@github.com/x.git", "//h", "tel:+123", "urn:isbn:123", "http:", "x:",
        ":", "://", "a://b c", "a://B C", "ldap://[::1]:3/dc=x", "http://a:b:c@host/", "http://a@b@host/", "http://u:@host/", "http://:p@host/",
        "http://host:80:80/", "http://[::1]x/", "http://host/a\\b", "http://host/a/b/../../../c", "http://host/./", "http://host/a/.", "http://host/a/..",
        "https://a.com/?x=1&y=2#z?w", "http://1.1.1.1.1/", "http://0300.0250.0.1/", "http://4294967295/", "http://4294967296/", "http://1e3.com/",
        "http://0x/", "http://a.0x1/", "ssh://user@host:22/path", "http://host/%E3%81%82", "http://host/あ",
        "http://ＬＯＣＡＬＨＯＳＴ/", "http://example。com/", "http://ｅｘａｍｐｌｅ．ｃｏｍ/", "http://exa｡mple.com", "http://ＥＸＡＭＰＬＥ.com/Ａ",
        "http://example.com：80/", "http://ｅｘａｍｐｌｅ.com:８０/", "ldap://h:0/x", "ldap://h:389/x", "ldap://h:/x", "x://h:0", "ws://h:0/", "http://h:0/",
        "ldap://h:65535", "ldap://h:65536", "ldap://h:00080/", "x://h:00/"]


def url_corpus():
    out = [jt(s) for s in URLS] + ["1", "null", "true", "[]", "{}", "1.5"]
    alpha = "abc.:/?#@[]%-_ é1"
    for _ in range(100):
        out.append(jt(rnd.choice(["http://", "https://", "x://", "http:", ""]) + "".join(rnd.choice(alpha) for _ in range(rnd.randint(0, 14)))))
    return out


def email_corpus():
    out = [jt(s) for s in EMAILS] + ["1", "null", "true", "[]", "{}", "1.5", '["a@example.com"]']
    alpha = "abcXYZ019.-_+@<> \"\\é[]!#"
    for _ in range(120):
        out.append(jt("".join(rnd.choice(alpha) for _ in range(rnd.randint(0, 14)))))
    for _ in range(80):
        loc = "".join(rnd.choice("abcdefXYZ0123.-_+!#é") for _ in range(rnd.randint(0, 8)))
        dom = ".".join("".join(rnd.choice("abcXY019-é") for _ in range(rnd.randint(0, 6))) for _ in range(rnd.randint(1, 3)))
        out.append(jt(loc + "@" + dom))
    return out


# ---------------------------------------------------------------------------
# specs

SPECS = {
    "s_str": (Set[str], lists(STRS)),
    "s_int": (Set[IB(*I64)], lists(INTS)),
    "s_len": (Annotated[Set[str], Field(min_length=1, max_length=2)], lists(STRS, maxlen=4)),
    "s_ge": (Set[IB(*I64, ge=1)], lists(INTS)),
    "s_lit": (Set[Literal["a", "b"]], lists(LITS)),
    "s_ptr": (Optional[Set[str]], lists(STRS)),
    "s_list": (List[Set[IB(*I64)]], lists(["[]", "[1]", "[1,1]", "[1,2]", '["x"]', "null", "1"], n=40)),
    "d": (dt.date, date_corpus()),
    "d_ptr": (Optional[dt.date], date_corpus()[:40] + ["null"]),
    "d_list": (List[dt.date], lists([jt(s) for s in DATES[:12]] + ["1577836800", "null", "true"], n=40)),
    "d_map": (Dict[str, dt.date], ["{}", '{"a":"2020-01-01"}', '{"a":"x","b":"2020-01-01"}', '{"a":null}', "[]", "null"]),
    "t": (dt.time, time_corpus()),
    "t_ptr": (Optional[dt.time], time_corpus()[:40] + ["null"]),
    "e": (EmailStr, email_corpus()),
    "e_ptr": (Optional[EmailStr], email_corpus()[:50] + ["null"]),
    "e_list": (List[EmailStr], lists([jt(x) for x in EMAILS[:14]] + ["1", "null"], n=30)),
    "u_http": (HttpUrl, url_corpus()),
    "u_any": (AnyUrl, url_corpus()),
    "u_ptr": (Optional[HttpUrl], url_corpus()[:50] + ["null"]),
    "u_list": (List[HttpUrl], lists([jt(x) for x in URLS[:10]] + ["1", "null"], n=30)),
}


class TgFields(BaseModel):
    # the model of the JSON Schema case: one field per spec, in the order of the Go struct
    s_str: Set[str]
    s_int: Set[int]
    s_len: Annotated[Set[str], Field(min_length=1, max_length=2)]
    s_ge: Set[Annotated[int, Field(ge=1)]]
    s_lit: Set[Literal["a", "b"]]
    s_ptr: Optional[Set[str]] = None
    s_list: List[Set[int]]
    d: dt.date
    d_ptr: Optional[dt.date] = None
    d_list: List[dt.date]
    d_map: Dict[str, dt.date]
    t: dt.time
    t_ptr: Optional[dt.time] = None
    e: EmailStr
    e_ptr: Optional[EmailStr] = None
    e_list: List[EmailStr]
    u_http: HttpUrl
    u_any: AnyUrl
    u_ptr: Optional[HttpUrl] = None
    u_list: List[HttpUrl]


# models that are written (model_dump_json) with these values; the Go test builds the same
DUMPS = [
    {"s_str": {"b", "a", "c"}, "s_int": {3, 1, 2, -5, 10, 100}, "s_len": {"x"}, "s_ge": {2, 1}, "s_lit": {"b", "a"},
     "s_ptr": {"z", "y"}, "s_list": [{2, 1}, set()], "d": dt.date(2020, 1, 2), "d_ptr": dt.date(1, 1, 1), "d_list": [dt.date(9999, 12, 31)],
     "d_map": {"k": dt.date(1970, 1, 1)}, "t": dt.time(10, 20, 30), "t_ptr": dt.time(10, 20, 30, 500000)},
    {"s_str": set(), "s_int": set(), "s_len": {"é", "a"}, "s_ge": {1}, "s_lit": set(), "s_ptr": None, "s_list": [], "d": dt.date(2000, 2, 29),
     "d_ptr": None, "d_list": [], "d_map": {}, "t": dt.time(0, 0, 0, 1), "t_ptr": dt.time(23, 59, 59, 999999)},
    {"s_str": {"B", "a", "A", "b", "10", "9", ""}, "s_int": {2 ** 40, -2 ** 40, 0}, "s_len": {"a"}, "s_ge": {7}, "s_lit": {"a"},
     "s_ptr": set(), "s_list": [{1}], "d": dt.date(2020, 12, 31), "d_ptr": None, "d_list": [dt.date(1, 2, 3), dt.date(4, 5, 6)],
     "d_map": {"a": dt.date(2021, 1, 1), "b": dt.date(2020, 1, 1)}, "t": dt.time(10, 20, 30, tzinfo=dt.timezone.utc),
     "t_ptr": dt.time(10, 20, 30, 123456, tzinfo=dt.timezone(dt.timedelta(hours=1)))},
    {"s_str": {"a"}, "s_int": {1}, "s_len": {"a"}, "s_ge": {1}, "s_lit": {"a"}, "s_ptr": {"a"}, "s_list": [], "d": dt.date(2020, 1, 1),
     "d_ptr": None, "d_list": [], "d_map": {}, "t": dt.time(1, 2, 3, tzinfo=dt.timezone(dt.timedelta(hours=-5, minutes=-30))),
     "t_ptr": dt.time(0, 0, tzinfo=dt.timezone(dt.timedelta(hours=14)))},
]


def compact(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"))


SET_FIELDS = ("s_str", "s_int", "s_len", "s_ge", "s_lit", "s_ptr")


def norm_dump(text):
    """The text with the members of every set in order: Python's order of a set is not
    defined, and the Go serializer sorts."""
    d = json.loads(text)
    for k in SET_FIELDS:
        if d.get(k) is not None:
            d[k] = sorted(d[k])
    d["s_list"] = [sorted(x) for x in d["s_list"]]
    return compact(d)


def main():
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
        inputs[name], results[name] = ins, res
    dumps = [norm_dump(TgFields(**{**d, "e": "x@example.com", "e_ptr": None if i % 2 else "y@example.org",
                                   "e_list": ["a@b.co"] * (i % 3), "u_http": "http://Example.com/a b",
                                   "u_any": "redis://h:6379/0", "u_ptr": None if i % 2 else "https://x.org", "u_list": ["http://a.co"] * (i % 3)}).model_dump_json()) for i, d in enumerate(DUMPS)]
    schema = TgFields.model_json_schema(ref_template=REF, mode="validation")
    out = {
        "meta": {
            "generator": "schema/testdata/gen_types_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "seed": SEED,
        },
        "inputs": inputs,
        "results": results,
        "dumps": dumps,
        "schema": compact(schema),
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
