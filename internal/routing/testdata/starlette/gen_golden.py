#!/usr/bin/env python3
"""Generate golden.json by running the real Starlette routing code.

Prerequisite: ``make ref`` (the pinned Starlette checkout in .ref/starlette).
Run from this directory (needs uv):

    uv run --no-project --with anyio --with typing-extensions \
        python -I gen_golden.py > golden.json

The Starlette code is taken from the pinned reference commit in .ref/starlette,
not from a wheel: the generator copies .ref/starlette/starlette to a temporary
directory and adds the _version.py that the release build would generate (the
same method as internal/multipart/testdata/gen_golden.py).

Optional arguments: ``gen_golden.py [N_RANDOM_PATTERNS [SEED]]``. The committed
file uses the defaults (450 random patterns, seed 20261223). Larger corpora for
ad hoc differential runs (``ROUTING_GOLDEN=big.json go test -run
TestStarletteGolden ./internal/routing/``) are produced with e.g.
``gen_golden.py 20000 7``.

What is recorded (everything comes from calling Starlette, nothing is derived
by hand):

* compile:  compile_path(p) -> (path_format, convertor names and types) or the
            exception (type and message).
* match:    Route(p).path_regex.match(path) -> raw group values and the values
            after Convertor.convert, or the exception convert raised.
* urlpath:  Route(p, name="r").url_path_for("r", **params).
* replace:  replace_params(path_format, convertors, params).
* mount:    Mount(p).matches(scope) with an optional root_path.
* host:     Host(p).matches(scope) for a Host header.
* table:    a Router-like loop over Route / WebSocketRoute / Mount objects
            (the loop in Router.app: first FULL wins, else the first PARTIAL).

The patterns are hand-written ones, every path pattern quoted in Starlette's
tests/test_routing.py, and a seeded random corpus drawn from a grammar of
literals, {name}, {name:str|path|int|float|uuid} with in-segment separators.
For each pattern the paths are the values a client would send plus seeded
mutations (extra / empty segments, newline, %2F, non-ASCII, huge integers,
exponent floats, upper-case UUIDs ...). The output is JSON, written with
sorted, compact separators so that regeneration is byte-stable.
"""
import json
import os
import random
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import uuid as uuidlib

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", ".."))
REF = os.path.join(ROOT, ".ref", "starlette")


def _use_pinned_starlette():
    if not os.path.isdir(os.path.join(REF, "starlette")):
        sys.exit("missing .ref/starlette: run `make ref` first")
    tmp = tempfile.mkdtemp(prefix="starlette-ref-")
    shutil.copytree(os.path.join(REF, "starlette"), os.path.join(tmp, "starlette"))
    with open(os.path.join(tmp, "starlette", "_version.py"), "w") as f:
        f.write("__version__ = 'ref'\n")
    sys.path.insert(0, tmp)
    return subprocess.check_output(["git", "-C", REF, "rev-parse", "HEAD"], text=True).strip()


STARLETTE_COMMIT = _use_pinned_starlette()

from starlette import convertors  # noqa: E402
from starlette.routing import (  # noqa: E402
    PARAM_REGEX,
    Match,
    Mount,
    Host,
    NoMatchFound,
    Route,
    WebSocketRoute,
    compile_path,
    replace_params,
)
from starlette._utils import get_route_path  # noqa: E402

N_RANDOM = int(sys.argv[1]) if len(sys.argv) > 1 else 450
SEED = int(sys.argv[2]) if len(sys.argv) > 2 else 20261223

CONV_KEY = {type(v).__name__: k for k, v in convertors.CONVERTOR_TYPES.items()}


async def _endpoint(request):  # pragma: no cover - never called
    pass


class _ASGI:
    async def __call__(self, scope, receive, send):  # pragma: no cover
        pass


def exc_str(e):
    return f"{type(e).__name__}: {e}"


# ---------------------------------------------------------------- value coding


def enc_conv(v):
    """Encode a converted path parameter as [kind, text]."""
    if isinstance(v, bool):
        return ["bool", str(v)]
    if isinstance(v, int):
        return ["int", str(v)]
    if isinstance(v, float):
        return ["float", struct.pack(">d", v).hex()]
    if isinstance(v, uuidlib.UUID):
        return ["uuid", str(v)]
    if isinstance(v, str):
        return ["str", v]
    raise TypeError(type(v))


def enc_value(v):
    """Encode a url_path_for argument as {"t": type, "v": text}."""
    if v is None:
        return {"t": "none"}
    if isinstance(v, bool):
        return {"t": "bool", "v": "1" if v else "0"}
    if isinstance(v, int):
        return {"t": "int", "v": str(v)}
    if isinstance(v, float):
        return {"t": "float", "v": struct.pack(">d", v).hex()}
    if isinstance(v, uuidlib.UUID):
        return {"t": "uuid", "v": str(v)}
    if isinstance(v, str):
        return {"t": "str", "v": v}
    raise TypeError(type(v))


def raw_and_conv(regex, convs, s):
    """Return None for no match, else {"raw": [...], "conv": [...]}.

    A convert() exception becomes ["err", "<Type>: <msg>"] in conv.
    """
    m = regex.match(s)
    if m is None:
        return None
    raw = []
    conv = []
    for k, v in m.groupdict().items():
        raw.append(v)
        try:
            conv.append(enc_conv(convs[k].convert(v)))
        except Exception as e:  # noqa: BLE001
            conv.append(["err", exc_str(e)])
    return {"raw": raw, "conv": conv}


# --------------------------------------------------------------- compile cases


def compile_case(p):
    try:
        regex, fmt, convs = compile_path(p)
    except Exception as e:  # noqa: BLE001
        return {"p": p, "err": exc_str(e)}, None
    return (
        {
            "p": p,
            "fmt": fmt,
            "conv": [[k, CONV_KEY.get(type(v).__name__, "?")] for k, v in convs.items()],
        },
        (regex, fmt, convs),
    )


# ------------------------------------------------------------ pattern grammar

NAMES = ["a", "b", "c", "d", "id", "name", "x_1", "path"]
STATIC = ["users", "api", "v1", "items", "files", "a", "static", "x", "é", "a.b", "user-name", "%20", "aa", "-", "_", "(", "~"]
GLUE = ["a", "aa", "-", "--", ".", "x", "_", "ab", "~", "(", ")", "%", ":", "é", "-a-", "\\", "}", "{", "..", "-x-", "xx", "0", "1"]
TYPES = [None, None, None, "str", "str", "path", "path", "int", "int", "float", "uuid"]
BAD_TOKENS = ["{a:}", "{1a}", "{a-b}", "{a:int:x}", "{ a }", "{}", "{:int}", "{a:in t}", "{é}", "{a:Int}", "{a:STR}", "{a:foo}", "{a:int }"]


def rand_param(rng, used, allow_bad=True):
    r = rng.random()
    if allow_bad and r < 0.015:
        return rng.choice(BAD_TOKENS)
    if used and rng.random() < 0.025:
        name = rng.choice(used)  # duplicated parameter name
    else:
        free = [n for n in NAMES if n not in used]
        name = rng.choice(free) if free else rng.choice(NAMES)
    used.append(name)
    t = rng.choice(TYPES)
    if allow_bad and rng.random() < 0.015:
        t = rng.choice(["foo", "Str", "int2", "regex", "STR"])
    return "{%s}" % name if t is None else "{%s:%s}" % (name, t)


def rand_segment(rng, used):
    style = rng.choice(
        ["lit", "param", "param", "param", "lit_p", "p_lit", "p_lit_p", "p_lit_p", "p_lit_p_lit_p", "pp", "lit_p_lit", "ppp"]
    )
    P = lambda: rand_param(rng, used)  # noqa: E731
    G = lambda: rng.choice(GLUE)  # noqa: E731
    if style == "lit":
        return rng.choice(STATIC)
    if style == "param":
        return P()
    if style == "lit_p":
        return G() + P()
    if style == "p_lit":
        return P() + G()
    if style == "p_lit_p":
        return P() + G() + P()
    if style == "p_lit_p_lit_p":
        return P() + G() + P() + G() + P()
    if style == "pp":
        return P() + P()
    if style == "ppp":
        return P() + P() + P()
    return G() + P() + G()


def rand_pattern(rng):
    used = []
    nseg = rng.choice([1, 1, 2, 2, 3, 4])
    segs = [rand_segment(rng, used) for _ in range(nseg)]
    p = "/" + "/".join(segs)
    if rng.random() < 0.2:
        p += "/"
    return p


HAND_PATTERNS = [
    "/", "/users", "/users/", "/users/{id}", "/users/{id:int}", "/users/me", "/users/{name:str}/items/{item:int}",
    "/{a}", "/{a}/{b}", "/{a:int}", "/{a:float}", "/{a:uuid}", "/{a:path}", "/{a:path}/", "/files/{p:path}",
    "/files/{p:path}/info", "/{a:path}/x/{b:path}", "/{a:path}{b:path}", "/{a:path}-{b:path}", "/{a:path}/{b:path}",
    "/{a}--{b}", "/{a}-{b}", "/{a}aa{b}", "/{a}.{b}", "/{a}.{b}.{c}", "/{a}-{b}-{c}", "/{a}-{b}/{c}", "/{a}{b}",
    "/{a}{b}{c}", "/{a:int}{b}", "/{a}{b:int}", "/{a:int}{b:int}", "/{a:int}-{b:int}", "/{a:int}.{b:int}",
    "/{a:float}.{b:int}", "/{a:float}-{b:float}", "/{a:uuid}-{b:int}", "/{a:uuid}.json", "/{a:uuid}{b}",
    "/{id}.json", "/{id:int}.json", "/{a}/{b}.{c}", "/x-{a}", "/{a}-x", "/x{a}x", "/a{a}a{b}a", "/aa{a}aa{b}",
    "/{a:path}aa{b}", "/{a}aa{b:path}", "/{a}{b:path}", "/{a:path}{b}", "/{a:path}x{b:path}x{c}",
    "/{a:path}.{b:path}.{c:path}", "/{a}/{b:path}/{c}", "/a/{b:path}", "/a/{b:path}/", "/{a}-{b:path}",
    "/{a}-{b}{c:path}", "/{a}.{b}.{c:path}", "/path-with-parentheses({param:int})", "/({a})", "/({a}-{b})",
    "/{a}%2F{b}", "/{a}\\{b}", "//{a}", "/{a}//{b}", "/a//b", "/{a}/", "/{a}{{b}}", "/{{a}}", "/{a:int}/{a2:int}",
    "/{a:str}", "/{a:path}{b:path}{c:path}", "/{a}-{b}-{c}-{d}", "/é/{a}", "/{a}é{b}", "/v{a:int}", "/v{a:int}.{b:int}",
    "/{a:float}{b:path}", "/{a:uuid}/{b:uuid}",
    "/{a:foo}", "/{a:Str}", "/{a}/{a}", "/{a:int}/{a:str}", "/{a}/{b}/{a}/{b}", "/{a:}", "/{1a}", "/{a-b}", "/{}", "/{a:int:x}",
    "", "x", "{a}", "/{a:in t}",
]

HOST_PATTERNS = [
    "example.com", "EXAMPLE.com", "{sub}.example.com", "{sub:int}.example.com", "{sub:path}.example.com",
    "{a}.{b}.example.com", "{a}-{b}.example.com", "api.example.com:8000", "{sub}.example.com:8000", "[::1]",
    "[::1]:8000", "{a}", "{a:str}", "{a:uuid}.x", "{a:float}.x", "x{a}x", "{a}.{b}", "{a}{b}", "{a:path}", "{a:path}.com",
    "xn--caf-dma.com", "ſ.example.com", "k.example.com", "é.com", "İ.com",
    "{a}.{a}", "{a:foo}.com",
]

HOST_HEADERS = [
    "example.com", "EXAMPLE.COM", "Example.Com:80", "example.com:8000", "example.com:abc", "example.com:", "example.com:99999",
    "api.example.com", "API.example.com:8000", "a.b.example.com", ".example.com", "..example.com", "a..example.com",
    "1.example.com", "123.example.com", "0x1.example.com", "a-b.example.com", "a-b-c.example.com", "abc-.example.com",
    "[::1]", "[::1]:8000", "[::1]:abc", "[::2]", "[v1.x]", "::1", "[::1", "", " ", "example.com ", " example.com",
    "exa mple.com", "example.com/", "example.com/x", "user@example.com", "example.com#", "example.com?x", "a%2Eb.example.com",
    "a.b", "a", "ab", "x.x", "xax", "xx", "xyzx", "x-x", "550e8400-e29b-41d4-a716-446655440000.x",
    "550E8400-E29B-41D4-A716-446655440000.x", "550e8400e29b41d4a716446655440000.x", "1.5.x", "1.x", "15.x", ".5.x",
    "s.example.com", "S.example.com", "\u212a.example.com", "K.example.com", "k.example.com", "é.com", "xn--caf-dma.com",
    "İ.com", "i.com", "i̇.com", "a.com\n", "a\n.com",
]

WORD_VALUES = ["x", "abc", "a-b", "aa", "a.b", "-", "--", "a--b", "1", "a b", "é", ".", "..", "a\nb", "%2F", "a%20b", "xaa", "aax", "aaxaa", "a-", "-a", "ab", "aab", "x-x"]
PATH_VALUES = ["", "x", "a/b", "a/b/c", "/", "//", "a/", "/a", "x/y-z", "a\nb", "a/x/b", "a-b", "a--b", "aa", "xaaxaa", ".", "..", "é/é", "a//b", "a/b/", "%2F"]
INT_VALUES = ["0", "7", "123", "007", "99999999999999999999", "1" * 30, "9" * 4300, "9" * 4301, "-1", "1.5", "a", "", "١٢٣", "1_0", "+1", " 1", "1 "]
FLOAT_VALUES = ["1.5", "0.0", "10", "3.", "0.5.5", ".5", "1e3", "99999999999999999999.5", "1" + "0" * 400 + ".0", "inf", "nan", "1_0", "1.5e3", "00.100", "0.1234567890123456789", "1.", "1..5", "٣.٥"]
UUID_VALUES = [
    "550e8400-e29b-41d4-a716-446655440000", "550E8400-E29B-41D4-A716-446655440000", "550e8400e29b41d4a716446655440000",
    "550e8400-e29b41d4-a716-446655440000", "{550e8400-e29b-41d4-a716-446655440000}", "urn:uuid:550e8400-e29b-41d4-a716-446655440000",
    "550e8400-e29b-41d4-a716-44665544000", "550e8400-e29b-41d4-a716-4466554400000", "550e8400-e29b-41d4-a716-44665544000g", "",
    "00000000-0000-0000-0000-000000000000", "ffffffff-ffff-ffff-ffff-ffffffffffff", "550e8400-e29b-41d4-a716-446655440000-1",
    "550e8400-e29b-41d4-a716-446655440000.json", "550e8400-e29b-41d4-a716-446655440000x",
]


def tokenize(p):
    toks = []
    idx = 0
    for m in PARAM_REGEX.finditer(p):
        if m.start() > idx:
            toks.append(("lit", p[idx : m.start()]))
        toks.append(("param", m.group(1), m.group(2)[1:] if m.group(2) else "str"))
        idx = m.end()
    if idx < len(p):
        toks.append(("lit", p[idx:]))
    return toks


def is_big(v):
    return len(v) > 100


def values_for(rng, ctype, lits, single=False):
    # Huge values only for single-parameter patterns: adjacent numeric
    # parameters backtrack in O(n^k) on a digit string.
    if ctype == "int":
        base = INT_VALUES
    elif ctype == "float":
        base = FLOAT_VALUES
    elif ctype == "uuid":
        base = UUID_VALUES
    elif ctype == "path":
        base = PATH_VALUES
    else:
        base = WORD_VALUES
    out = [v for v in base if single or not is_big(v)]
    if ctype in ("str", "path"):
        for l in lits:
            out += [l, "x" + l + "y", l + l, "1" + l + "2", l + "x"]
    return out


def first_good(ctype):
    return {"int": "42", "float": "1.5", "uuid": UUID_VALUES[0], "path": "a/b", "str": "abc"}.get(ctype, "abc")


def mutate(rng, s):
    k = rng.randrange(12)
    if k == 0:
        return s + "/"
    if k == 1:
        return s + "/extra"
    if k == 2:
        return s[:-1]
    if k == 3:
        return s.rstrip("/")
    if k == 4:
        i = rng.randrange(len(s) + 1)
        return s[:i] + "\n" + s[i:]
    if k == 5 and s:
        i = rng.randrange(len(s))
        return s[:i] + "/" + s[i + 1 :]
    if k == 6:
        return s.upper()
    if k == 7:
        return s.replace("/", "//", 1)
    if k == 8:
        return "/x" + s
    if k == 9:
        return s.replace("/", "%2F", 1)
    if k == 10:
        return s + "é"
    return s[: rng.randrange(len(s) + 1)]


def gen_paths(rng, p, n_combo=5, n_mut=6, n_rand=4):
    toks = tokenize(p)
    lits = sorted({t[1] for t in toks if t[0] == "lit" and t[1] not in ("/",)})
    nparams = sum(1 for t in toks if t[0] == "param")
    paths = []

    def build(choose):
        out = []
        for t in toks:
            out.append(t[1] if t[0] == "lit" else choose(t))
        return "".join(out)

    canon = build(lambda t: first_good(t[2]))
    paths.append(canon)
    for _ in range(n_combo):
        paths.append(build(lambda t: rng.choice(values_for(rng, t[2], lits, nparams == 1))))
    for _ in range(n_mut):
        paths.append(mutate(rng, canon))
    if not any(t[0] == "param" for t in toks):
        paths += [p, p + "/", p.rstrip("/"), p.upper()]
    alpha = sorted(set("".join(lits)) | set("a-./0x\n1"))
    # Dense random strings over the pattern's own alphabet: these are the cases
    # that exercise backtracking between adjacent parameters.
    for _ in range(n_rand * 3 if nparams >= 2 else n_rand):
        n = rng.randrange(0, 11)
        paths.append(("/" if rng.random() < 0.7 else "") + "".join(rng.choice(alpha) for _ in range(n)))
    seen = set()
    out = []
    for s in paths:
        if s not in seen:
            seen.add(s)
            out.append(s)
    return out


# --------------------------------------------------------------------- match


def match_case(p, rc, paths):
    regex, _fmt, convs = rc
    return {"p": p, "cases": [[s, raw_and_conv(regex, convs, s)] for s in paths]}


# ------------------------------------------------------------------- url path

POOL_VALUES = [
    "", "a", "abc", "a/b", "a b", "é", "\\x", "/x", "12", " 12 ", "1_0", "-1", "1.5", "nan", "inf", "-0", "0x10", "٣", "1e3",
    0, 7, 42, -3, 10**30, 2**70, True, False, 0.0, 1.5, -1.5, 1e-7, 1e16, 1e22, 123456789.123456789, 0.1 + 0.2,
    float("nan"), float("inf"), float("-inf"), 2.0**70, 5e-324, None,
    uuidlib.UUID("550e8400-e29b-41d4-a716-446655440000"), "550e8400-e29b-41d4-a716-446655440000", "not-a-uuid",
]


def good_value(ctype):
    return {
        "int": 5, "float": 1.5, "uuid": uuidlib.UUID("550e8400-e29b-41d4-a716-446655440000"), "path": "a/b", "str": "abc",
    }.get(ctype, "abc")


def urlpath_case(rng, p, convs):
    names = list(convs.keys())
    types = {k: CONV_KEY.get(type(v).__name__, "str") for k, v in convs.items()}
    sets = [{n: good_value(types[n]) for n in names}]
    for _ in range(2):
        sets.append({n: rng.choice(POOL_VALUES) for n in names})
    if names:
        sets.append({n: good_value(types[n]) for n in names[1:]})  # one missing
        sets.append({n: good_value(types[n]) for n in names} | {"zz": "x"})  # one extra
        sets.append({})
        sets.append({"zz": "x"})
        if len(names) > 1:
            sets.append({n: good_value(types[n]) for n in names[:-1]} | {"zz": 1})
    else:
        sets.append({"a": "x"})
    # Specific stress for the leading two parameters.
    if names:
        sets.append({n: "/".join(["a", "b"]) if i == 0 else good_value(types[n]) for i, n in enumerate(names)})
        sets.append({n: "" if i == 0 else good_value(types[n]) for i, n in enumerate(names)})
        sets.append({n: "\\x/" if i == 0 else good_value(types[n]) for i, n in enumerate(names)})
        sets.append({n: "/" if i == 0 else good_value(types[n]) for i, n in enumerate(names)})
    r = Route(p, _endpoint, name="r")
    cases = []
    seen = set()
    for params in sets:
        key = json.dumps({k: enc_value(v) for k, v in params.items()}, sort_keys=True)
        if key in seen:
            continue
        seen.add(key)
        try:
            url = r.url_path_for("r", **params)
            res = {"ok": str(url)}
        except NoMatchFound:
            res = {"nomatch": True}
        except Exception as e:  # noqa: BLE001
            res = {"err": exc_str(e)}
        cases.append([{k: enc_value(v) for k, v in params.items()}, res])
    return {"p": p, "cases": cases}


def replace_case(rng, p, rc):
    _regex, fmt, convs = rc
    names = list(convs.keys())
    types = {k: CONV_KEY.get(type(v).__name__, "str") for k, v in convs.items()}
    sets = [{}, {n: good_value(types[n]) for n in names}, {"zz": "x"}]
    if names:
        sets.append({names[0]: good_value(types[names[0]])})
        sets.append({names[-1]: good_value(types[names[-1]]), "zz": 1})
        sets.append({n: rng.choice(POOL_VALUES) for n in names})
    cases = []
    for params in sets:
        enc = {k: enc_value(v) for k, v in params.items()}
        try:
            path, remaining = replace_params(fmt, convs, dict(params))
            res = {"ok": path, "rem": sorted(remaining)}
        except Exception as e:  # noqa: BLE001
            res = {"err": exc_str(e)}
        cases.append([enc, res])
    return {"p": p, "cases": cases}


# ---------------------------------------------------------------------- mount

MOUNT_PATTERNS = [
    "", "/", "/api", "/api/", "/api//", "/static", "/a/b", "/a/{b}", "/{v:int}", "/v{v:int}", "/{a}/{b:uuid}", "/{a:path}",
    "/{a}-{b}", "/x/{a:float}/y", "/é", "/a b", "api", "x/", "/a{b}", "/{a}aa{b}", "/{a:foo}", "/{a}/{a}", "/path", "/{path}",
    "/{path:int}", "/a/{path}",
]
ROOTS = ["", "", "", "/root", "/api", "/a", "/ro", "/api/", "//", "/é"]


def mount_case(rng, p):
    try:
        m = Mount(p, app=_ASGI(), name="m")
    except Exception as e:  # noqa: BLE001
        return {"p": p, "err": exc_str(e)}
    paths = gen_paths(rng, m.path + "/{path:path}", n_combo=6, n_mut=6, n_rand=4)
    for extra in ["", "/", "/x", "//", "/x/", m.path, m.path + "/", m.path + "//x", m.path + "x", m.path + "\n", m.path + "/\n"]:
        if extra not in paths:
            paths.append(extra)
    cases = []
    for s in paths:
        for root in rng.sample(ROOTS, 2):
            if root and rng.random() < 0.7:
                s2 = root + s if rng.random() < 0.8 else s
            else:
                s2 = s
            scope = {"type": "http", "path": s2, "root_path": root, "method": "GET", "headers": []}
            route_path = get_route_path(scope)
            res = None
            try:
                mt, child = m.matches(scope)
                if mt is Match.FULL:
                    # Mount.matches pops "path" from the params it returns, so
                    # read the groups from the regex (the "path" convertor is
                    # the identity: remaining_path is "/" + the raw group).
                    mm = m.path_regex.match(route_path)
                    groups = mm.groupdict()
                    remaining = "/" + groups["path"]
                    res = {
                        "raw": list(groups.values()),
                        "conv": [
                            enc_conv(m.param_convertors[k].convert(v)) for k, v in groups.items()
                        ],
                        "matched": route_path[: -len(remaining)],
                        "remaining": remaining,
                        "root": child["root_path"],
                    }
            except Exception as e:  # noqa: BLE001
                res = {"err": exc_str(e)}
            cases.append([s2, root, route_path, res])
    return {"p": p, "mpath": m.path, "fmt": m.path_format, "cases": cases}


# ----------------------------------------------------------------------- host


def host_case(p):
    try:
        h = Host(p, _ASGI())
    except Exception as e:  # noqa: BLE001
        return {"p": p, "err": exc_str(e)}
    cases = []
    for hdr in HOST_HEADERS:
        try:
            raw = hdr.encode("latin-1")
        except UnicodeEncodeError:
            continue
        scope = {"type": "http", "path": "/", "method": "GET", "headers": [(b"host", raw)]}
        try:
            mt, child = h.matches(scope)
            if mt is Match.FULL:
                # Raw values: re-run the regex the way Host.matches does.
                from starlette._utils import parse_host_header

                ph = parse_host_header(hdr)
                m = h.host_regex.match(ph.host.lower())
                res = {
                    "raw": list(m.groupdict().values()),
                    "conv": [enc_conv(child["path_params"][k]) for k in m.groupdict()],
                }
            else:
                res = None
        except Exception as e:  # noqa: BLE001
            res = {"err": exc_str(e)}
        cases.append([hdr, res])
    return {"p": p, "fmt": h.host_format, "cases": cases}


# ---------------------------------------------------------------------- table

TABLE_POOL = [
    "/", "/users", "/users/", "/users/me", "/users/{id}", "/users/{id:int}", "/users/{id:uuid}", "/users/{id}/items",
    "/users/{id:int}/items/{item}", "/{a}", "/{a}/{b}", "/{a:int}", "/{a:path}", "/files/{p:path}", "/files/static",
    "/files/{p:path}/info", "/static", "/static/{p:path}", "/api/v1/items", "/api/v1/{x}", "/api/{v}/items", "/api/{v:int}/items",
    "/a{b}", "/a/{b}", "/{a}-{b}", "/{a}.{b}", "/v{n:int}/x", "/x/y/z/w/v/u/t/s/r/q/p", "/x/y/z/w/v/u/t/s/r/{q}", "/é", "/é/{a}",
    "/a%20b", "/{a}/", "/api", "/api/", "/health",
]
TABLE_MOUNTS = ["/static", "/api", "/api/v1", "", "/{v:int}", "/users/{id}", "/a/b", "/files", "/v{n:int}"]
TABLE_METHODS = [None, ["GET"], ["POST"], ["GET", "POST"], ["PUT", "DELETE"], ["GET"], ["POST"], ["HEAD"], ["delete"], ["PATCH", "GET"]]


def table_case(rng, rand_patterns):
    routes = []
    objs = []
    for _ in range(rng.randrange(2, 12)):
        r = rng.random()
        if r < 0.12:
            mp = rng.choice(TABLE_MOUNTS)
            routes.append({"k": "mount", "p": mp})
            objs.append(Mount(mp, app=_ASGI()))
            continue
        if r < 0.2:
            p = rng.choice(TABLE_POOL)
            routes.append({"k": "ws", "p": p})
            objs.append(WebSocketRoute(p, _endpoint))
            continue
        p = rng.choice(TABLE_POOL) if rng.random() < 0.75 else rng.choice(rand_patterns)
        methods = rng.choice(TABLE_METHODS)
        try:
            if methods is None:
                rt = Route(p, _ASGI())
            else:
                rt = Route(p, _endpoint, methods=methods)
        except Exception:  # noqa: BLE001
            continue
        routes.append({"k": "route", "p": p, "m": None if rt.methods is None else sorted(rt.methods)})
        objs.append(rt)
    if not objs:
        return None
    paths = []
    for r in routes:
        p = r["p"] if r["k"] != "mount" else Mount(r["p"], app=_ASGI()).path + "/{path:path}"
        # No huge values here: other routes of the set may have several
        # adjacent numeric parameters, which backtrack in O(n^k).
        cand = [c for c in gen_paths(rng, p, 3, 3, 1) if len(c) <= 200]
        paths += rng.sample(cand, min(4, len(cand)))
    paths += ["/", "", "/users", "/users/", "/api/v1/items", "/static/x", "/health/"]
    seen = []
    for s in paths:
        if s not in seen:
            seen.append(s)
    queries = []
    for s in seen:
        for _ in range(2):
            method = rng.choice(["GET", "GET", "POST", "HEAD", "DELETE", "PUT"])
            scope_type = "websocket" if rng.random() < 0.15 else "http"
            scope = {"type": scope_type, "path": s, "method": method, "root_path": "", "headers": []}
            partial = None
            found = (-1, "NONE")
            try:
                for i, rt in enumerate(objs):
                    mt, _child = rt.matches(scope)
                    if mt is Match.FULL:
                        found = (i, "FULL")
                        break
                    if mt is Match.PARTIAL and partial is None:
                        partial = i
                else:
                    if partial is not None:
                        found = (partial, "PARTIAL")
            except Exception:  # noqa: BLE001
                continue
            raw = None
            if found[0] >= 0:
                rt = objs[found[0]]
                raw = list(rt.path_regex.match(s).groupdict().values())
            queries.append([scope_type, s, method, found[0], found[1], raw])
    return {"routes": routes, "q": queries}


# ------------------------------------------------------------------------ main


def starlette_test_patterns():
    pats = []
    for fn in ("tests/test_routing.py", "tests/test_applications.py", "tests/test_endpoints.py", "tests/middleware/test_base.py"):
        path = os.path.join(REF, fn)
        if not os.path.exists(path):
            continue
        with open(path, encoding="utf-8") as f:
            text = f.read()
        for m in re.finditer(r'"(/[^"\n]*\{[^"\n]*)"', text):
            pats.append(m.group(1))
    return sorted(set(pats))


def main():
    rng = random.Random(SEED)
    test_patterns = starlette_test_patterns()
    patterns = []
    seen = set()
    for p in HAND_PATTERNS + test_patterns:
        if p not in seen:
            seen.add(p)
            patterns.append(p)
    n_hand = len(patterns)
    while len(patterns) < n_hand + N_RANDOM:
        p = rand_pattern(rng)
        if p not in seen:
            seen.add(p)
            patterns.append(p)

    out = {"compile": [], "match": [], "urlpath": [], "replace": [], "mount": [], "host": [], "table": []}
    ok_patterns = []
    for p in patterns:
        c, rc = compile_case(p)
        out["compile"].append(c)
        if rc is not None and p.startswith("/"):
            ok_patterns.append((p, rc))
    for p in HOST_PATTERNS:
        c, _ = compile_case(p)
        out["compile"].append(c)

    for p, rc in ok_patterns:
        paths = gen_paths(rng, p)
        out["match"].append(match_case(p, rc, paths))
        out["urlpath"].append(urlpath_case(rng, p, rc[2]))
        out["replace"].append(replace_case(rng, p, rc))
    for p in MOUNT_PATTERNS:
        out["mount"].append(mount_case(rng, p))
    for p in HOST_PATTERNS:
        out["host"].append(host_case(p))
    rand_ok = [p for p, _ in ok_patterns[n_hand // 2 :]] or ["/{a}"]
    for _ in range(min(400, max(40, N_RANDOM // 4))):
        t = table_case(rng, rand_ok)
        if t is not None:
            out["table"].append(t)

    counts = {
        "compile": len(out["compile"]),
        "compile_errors": sum(1 for c in out["compile"] if "err" in c),
        "match": sum(len(c["cases"]) for c in out["match"]),
        "match_hits": sum(1 for c in out["match"] for _, r in c["cases"] if r),
        "urlpath": sum(len(c["cases"]) for c in out["urlpath"]),
        "replace": sum(len(c["cases"]) for c in out["replace"]),
        "mount": sum(len(c["cases"]) for c in out["mount"] if "cases" in c),
        "host": sum(len(c["cases"]) for c in out["host"] if "cases" in c),
        "table_sets": len(out["table"]),
        "table_queries": sum(len(t["q"]) for t in out["table"]),
        "hand_patterns": n_hand,
        "starlette_test_patterns": len(test_patterns),
    }
    out["meta"] = {
        "starlette_commit": STARLETTE_COMMIT,
        "python": sys.version.split()[0],
        "int_max_str_digits": sys.get_int_max_str_digits() if hasattr(sys, "get_int_max_str_digits") else 0,
        "seed": SEED,
        "n_random_patterns": N_RANDOM,
        "counts": counts,
    }
    json.dump(out, sys.stdout, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
