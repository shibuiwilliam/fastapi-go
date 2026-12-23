# Regenerates response_file_golden_test.go and response_file_mime.go from the
# reference implementation (.ref/starlette/starlette/responses.py) and CPython's
# mimetypes module.
#
# Usage (from the core/responses directory, next to the generated files):
#   cd core/responses && python3 -I testdata/gen_file_golden.py response_file_golden_test.go response_file_mime.go
#   gofmt -w response_file_golden_test.go response_file_mime.go
#
# starlette itself cannot be imported without its dependencies, so the pieces
# under test (FileResponse._parse_range_header, _parse_ranges,
# set_stat_headers and the two range exceptions) are extracted from the
# reference source with ast and executed unchanged. The checked-in files were
# produced with CPython 3.11.
import __future__
import ast
import hashlib
import mimetypes
import os
import random
import sys
from email.utils import formatdate
from urllib.parse import quote

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))
SRC = os.path.join(REPO, ".ref", "starlette", "starlette", "responses.py")

tree = ast.parse(open(SRC, encoding="utf-8").read())
ns = {"hashlib": hashlib, "formatdate": formatdate, "quote": quote, "ranges": None}
want_funcs = {"_parse_range_header", "_parse_ranges", "set_stat_headers"}
for node in tree.body:
    if isinstance(node, ast.ClassDef) and node.name in ("MalformedRangeHeader", "RangeNotSatisfiable"):
        exec(compile(ast.Module([node], []), SRC, "exec"), ns)
fr = next(n for n in tree.body if isinstance(n, ast.ClassDef) and n.name == "FileResponse")
body = [
    n for n in fr.body
    if (isinstance(n, ast.FunctionDef) and n.name in want_funcs)
    or (isinstance(n, ast.Assign) and n.targets[0].id == "max_ranges")
]
fr.bases = []
fr.body = body
fr.decorator_list = []
ast.fix_missing_locations(tree)
exec(compile(ast.Module([fr], []), SRC, "exec", flags=__future__.annotations.compiler_flag), ns)
FileResponse = ns["FileResponse"]
Malformed = ns["MalformedRangeHeader"]
NotSatisfiable = ns["RangeNotSatisfiable"]


def lit(s):
    """Go string literal for a latin-1 str (each char is one byte)."""
    o = []
    for ch in s:
        c = ord(ch)
        assert c < 256, s
        if ch == '"':
            o.append('\\"')
        elif ch == "\\":
            o.append("\\\\")
        elif 0x20 <= c < 0x7F:
            o.append(ch)
        else:
            o.append("\\x%02x" % c)
    return '"' + "".join(o) + '"'


def ulit(s):
    """Go string literal for a unicode str (UTF-8)."""
    o = []
    for ch in s:
        c = ord(ch)
        if ch == '"':
            o.append('\\"')
        elif ch == "\\":
            o.append("\\\\")
        elif 0x20 <= c < 0x7F:
            o.append(ch)
        elif c < 0x10000:
            o.append("\\u%04x" % c)
        else:
            o.append("\\U%08x" % c)
    return '"' + "".join(o) + '"'


def parse(header, size):
    try:
        rs = FileResponse._parse_range_header(header, size)
    except Malformed as e:
        return "malformed", e.content, []
    except NotSatisfiable:
        return "unsatisfiable", "", []
    if not rs:
        return "ignored", "", []
    return "ok", "", rs


# --- range cases -----------------------------------------------------------
curated = [
    "bytes=0-100", "bytes=0-100, 200-300", "bytes=100-200, 0-50", "bytes=0-100, 50-200",
    "bytes=5-5", "bytes=5-4", "bytes=100-0", "bytes=", "bytes: 0-1000", "items=0-100",
    "bytes=-100", "bytes=-1000", "bytes=-0", "bytes=100, 0-50", "bytes= - , 0-50",
    "bytes=abc-def, 0-50", "bytes=0-", "bytes=0-9999999999999999999999999",
    "bytes=99999999999999999999999-", "bytes=--5", "bytes=5--3", "bytes=+1-+3",
    "bytes=1_0-1_5", "bytes=_1-5", "bytes=1_-5", "bytes=1__0-20", "bytes=0x1-5",
    "BYTES=0-5", " bytes =0-5", "\tbytes\t=\t0-5", "bytes=0-5,", "bytes=,0-5", "bytes=0-5,,6-7",
    "bytes=0-1,2-3", "bytes=0-1,1-3", "bytes=3-4,0-1,2-2", "bytes=10-20,15-25,30-40,5-12",
    "bytes=525-525", "bytes=526-", "bytes=527-", "bytes=0-525", "bytes=0-526", "bytes=0-527",
    "bytes=\x85 1 \xa0-\x85 5", "bytes=1\x1f-5", "bytes=²-5".encode("latin-1").decode("latin-1"),
    "bytes=1-2-3", "bytes=1 - 2", "bytes=1-\t2", "bytes==1-2", "bytes=0-5=7", "=0-5", "0-5", "",
    "bytes=" + ",".join("%d-%d" % (i, i) for i in range(0, 200, 2)),
    "bytes=" + ",".join("%d-%d" % (i, i) for i in range(0, 202, 2)),
    "bytes=" + "9" * 4300 + "-", "bytes=" + "9" * 4301 + "-", "bytes=0-" + "9" * 4301,
    "bytes=-" + "9" * 4301, "bytes=0-" + "0" * 5000 + "5",
    "bytes=0-5 6", "bytes=- 5", "bytes=-\t5\t", "bytes=0 -5", "bytes=\xff-5",
]
rng = random.Random(20261223)
alphabet = ["0", "1", "2", "5", "9", "10", "100", "525", "526", "-", "-", ",", ",", " ", "_", "+", "a", "\t"]
for _ in range(600):
    s = "bytes=" + "".join(rng.choice(alphabet) for _ in range(rng.randint(1, 14)))
    curated.append(s)
for _ in range(500):
    parts = []
    for _ in range(rng.randint(1, 5)):
        a = rng.choice(["", str(rng.randint(0, 600)), str(rng.randint(0, 12))])
        b = rng.choice(["", str(rng.randint(0, 600)), str(rng.randint(0, 12)), "x"])
        parts.append(rng.choice(["", " ", "\t"]) + a + rng.choice(["-", "-", " - "]) + b)
    curated.append("bytes=" + rng.choice([",", ", "]).join(parts))
sizes = [0, 1, 10, 526]

out = ["// Code generated by testdata/gen_file_golden.py from the Starlette reference and CPython 3.11; DO NOT EDIT.\n",
       "package responses\n"]
out.append("// rangeGolden is the result of FileResponse._parse_range_header(header, size).")
out.append("type rangeGolden struct {")
out.append("\theader string")
out.append("\tsize   int64")
out.append("\tkind   string // ok, ignored, malformed, unsatisfiable")
out.append("\tmsg    string")
out.append("\tranges [][2]int64")
out.append("}\n")
out.append("var pyRangeGolden = []rangeGolden{")
seen = set()
for h in curated:
    for size in sizes:
        if (h, size) in seen:
            continue
        seen.add((h, size))
        kind, msg, rs = parse(h, size)
        rl = ", ".join("{%d, %d}" % (a, b) for a, b in rs)
        out.append("\t{%s, %d, %s, %s, [][2]int64{%s}}," % (lit(h), size, lit(kind), lit(msg), rl))
out.append("}\n")

# --- stat headers -----------------------------------------------------------
class Stat:
    pass


class Holder:
    def __init__(self):
        self.headers = {}


out.append("// statGolden is FileResponse.set_stat_headers for an st_mtime of sec + nsec * 1e-9.")
out.append("type statGolden struct {")
out.append("\tsec, nsec, size int64")
out.append("\tetag, lastModified string")
out.append("}\n")
out.append("var pyStatGolden = []statGolden{")
stat_cases = [
    (0, 0, 0), (0, 0, 10), (1700000000, 0, 14000), (1700000000, 123456789, 14000),
    (1700000000, 500000000, 1), (1700000000, 1, 1), (1, 1, 1), (1700000000, 999999999, 2 ** 40),
    (1234567890, 100000000, 526), (1234567890, 10, 526), (2000000000, 987654321, 0),
    (4102444800, 5, 7), (253402300798, 999999999, 3), (1700000000, 330000000, 42),
    (9999999999, 0, 1), (10 ** 10 + 7, 7000, 99), (-1, 0, 5), (31536000, 250000000, 5),
]
r2 = random.Random(7)
for _ in range(40):
    stat_cases.append((r2.randint(0, 4000000000), r2.randint(0, 999999999), r2.randint(0, 10 ** 12)))
for sec, nsec, size in stat_cases:
    st = Stat()
    st.st_size = size
    st.st_mtime = sec + nsec * 1e-9
    h = Holder()
    FileResponse.set_stat_headers(h, st)
    out.append("\t{%d, %d, %d, %s, %s}," % (sec, nsec, size, lit(h.headers["etag"]), lit(h.headers["last-modified"])))
out.append("}\n")

# --- mimetypes ----------------------------------------------------------------
mt = mimetypes.MimeTypes()  # built-in tables only, no system files
# Python 3.12 moved .js and .mjs to the RFC 9239 type; the reference supports
# 3.10+ and a current deployment runs a newer Python.
mt.types_map[True][".js"] = "text/javascript"
mt.types_map[True][".mjs"] = "text/javascript"
names = [
    "a.txt", "a.TXT", "a.png", "A.PNG", "a.jpg", "a.jpeg", "a.html", "a.htm", "a.css", "a.js", "a.mjs", "a.json",
    "a.xml", "a.svg", "a.svgz", "a.pdf", "a.zip", "a.tar", "a.tar.gz", "a.tgz", "a.gz", "a.tar.bz2", "a.tbz2",
    "a.csv", "a.md", "a.mp3", "a.mp4", "a.gif", "a.ico", "a.wasm", "a.unknownext", "noext", ".bashrc", ".txt",
    "dir.d/file", "dir.d/file.txt", "/abs/path/example.png", "a.b.c.png", "a.", "a.tar.gz.gz", "a.PNG.xz",
    "a.docx", "a.xlsx", "a.woff", "a.woff2", "a.webp", "a.avif", "a.csv.gz", "a.br", "a.Z", "..png",
    "x/.hidden.png", "x.y/.png",
]
out.append("// mimeGolden is mimetypes.guess_type(name)[0] (strict) of CPython 3.11, \"\" for None.")
out.append("type mimeGolden struct{ name, want string }\n")
out.append("var pyMimeGolden = []mimeGolden{")
for n in names:
    t = mt.guess_type(n)[0] or ""
    out.append("\t{%s, %s}," % (ulit(n), ulit(t)))
out.append("}\n")

# --- quote (content-disposition) ------------------------------------------------
out.append("// quoteGolden is urllib.parse.quote(name).")
out.append("type quoteGolden struct{ name, want string }\n")
out.append("var pyQuoteGolden = []quoteGolden{")
for n in ["example.png", "你好.txt", "a b.txt", 'a"b', "a/b", "a%b", "é", "a;b", "~_.-", "a+b", "x\ty", ""]:
    out.append("\t{%s, %s}," % (ulit(n), ulit(quote(n))))
out.append("}")

with open(sys.argv[1], "w", encoding="utf-8") as f:
    f.write("\n".join(out) + "\n")

# --- response_file_mime.go ---------------------------------------------------------
tm = dict(mt.types_map[True])
m = ["// Code generated by testdata/gen_file_golden.py from CPython 3.11 mimetypes (.js and .mjs as in 3.12); DO NOT EDIT.\n",
     "package responses\n",
     "// pyMimeTypes is the built-in table of mimetypes.guess_type(strict=True): extension to media type.",
     "var pyMimeTypes = map[string]string{"]
for ext in sorted(tm):
    m.append("\t%s: %s," % (ulit(ext), ulit(tm[ext])))
m.append("}\n")
m.append("// pySuffixMap is mimetypes.suffix_map.")
m.append("var pySuffixMap = map[string]string{")
for k in sorted(mt.suffix_map):
    m.append("\t%s: %s," % (ulit(k), ulit(mt.suffix_map[k])))
m.append("}\n")
m.append("// pyEncodingsMap is mimetypes.encodings_map (only the keys matter here).")
m.append("var pyEncodingsMap = map[string]bool{")
for k in sorted(mt.encodings_map):
    m.append("\t%s: true," % ulit(k))
m.append("}")
with open(sys.argv[2], "w", encoding="utf-8") as f:
    f.write("\n".join(m) + "\n")
