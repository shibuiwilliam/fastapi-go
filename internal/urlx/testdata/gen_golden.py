"""Generates golden.json for internal/urlx/golden_test.go from the real Python code.

Run from the repository root (stdlib only; the CPython of compat/python, 3.13):

    cd compat/python && uv run --frozen --offline python -I ../../internal/urlx/testdata/gen_golden.py

The cases are random concatenations of nasty fragments (fixed seed, so the file is
stable). Expected values come from:

  * cookies: starlette.requests.cookie_parser, extracted from .ref/starlette so
    that the exact reference source runs (it needs only http.cookies._unquote);
  * query strings: urllib.parse.parse_qsl(s, keep_blank_values=True) and
    unquote / unquote_plus (errors="replace", the defaults Starlette relies on);
  * URLs: urllib.parse.urlsplit / urlunsplit, which is what starlette.datastructures.URL
    uses for components and geturl().
"""

import ast
import json
import os
import random
import sys
from http import cookies as http_cookies
from urllib.parse import parse_qsl, unquote, unquote_plus, urlsplit, urlunsplit

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", ".."))
REQUESTS = os.path.join(ROOT, ".ref", "starlette", "starlette", "requests.py")


def load_cookie_parser():
    src = open(REQUESTS, encoding="utf-8").read()
    tree = ast.parse(src)
    for node in tree.body:
        if isinstance(node, ast.FunctionDef) and node.name == "cookie_parser":
            code = ast.get_source_segment(src, node)
            ns = {"http_cookies": http_cookies}
            exec(code, ns)  # noqa: S102 - the reference function, nothing else
            return ns["cookie_parser"]
    raise SystemExit("cookie_parser not found in " + REQUESTS)


cookie_parser = load_cookie_parser()
rng = random.Random(20261224)

COOKIE_FRAGS = ["a", "b", "sid", "=", "=", ";", ";", " ", "  ", "\t", '"', '"', "\\", "\\012", "\\101", "\\777", "\\\"", "0", "1", "7",
                "é", "%", ",", "\x0b", "\x1c", " ", " ", "E=mc2", "x y", "=="]
QSL_FRAGS = ["a", "b", "k", "=", "=", "&", "&", "%", "4", "1", "+", " ", "é", "%e3%81%82", "%E3%81", "%ff", "%zz", "%2", "%41", "%00", ";",
             "x=1", "😀", "%f0%9f%98%80", "%c3", "%c3%a9", "?", "#", "\x00"]
URL_FRAGS = ["http", "https", "ws", "HTTP", "Mailto", ":", ":", "//", "//", "/", "/", "a", "b.com", "@", "user", "pw", "[::1]", "[", "]",
             "1", ":80", "?", "q=1", "#", "f", " ", "\t", "\n", "\\", "%2F", "%", "é", "..", "./", "x:y", "99999", "+", "-", "."]


def pick(frags, lo, hi):
    return "".join(rng.choice(frags) for _ in range(rng.randint(lo, hi)))


def cookie_case(s):
    items = cookie_parser(s)  # dict: insertion order of first key, last value
    return {"in": s, "out": [[k, v] for k, v in items.items()]}


def qsl_case(s):
    return {
        "in": s,
        "qsl": [[k, v] for k, v in parse_qsl(s, keep_blank_values=True)],
        "unquote": unquote(s),
        "unquote_plus": unquote_plus(s),
    }


def url_case(s):
    try:
        p = urlsplit(s)
    except ValueError as e:
        return {"in": s, "error": str(e)}
    return {
        "in": s,
        "scheme": p.scheme,
        "netloc": p.netloc,
        "path": p.path,
        "query": p.query,
        "fragment": p.fragment,
        "geturl": urlunsplit(p),
    }


def main():
    cookies = [cookie_case(pick(COOKIE_FRAGS, 0, 12)) for _ in range(3000)]
    qsl = [qsl_case(pick(QSL_FRAGS, 0, 14)) for _ in range(3000)]
    urls = [url_case(pick(URL_FRAGS, 0, 12)) for _ in range(4000)]
    out = {"python": sys.version.split()[0], "cookies": cookies, "qsl": qsl, "urls": urls}
    path = os.path.join(os.path.dirname(__file__), "golden.json")
    with open(path, "w", encoding="utf-8") as f:
        json.dump(out, f, ensure_ascii=False, separators=(",", ":"))
        f.write("\n")
    print("wrote", path, len(cookies), len(qsl), len(urls))


main()
