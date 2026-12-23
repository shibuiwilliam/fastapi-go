#!/usr/bin/env python3
"""Generate testdata/golden.json by running the reference parsers.

Prerequisite: ``make ref`` (the pinned Starlette checkout in .ref/starlette).
Run from this directory (needs uv):

    uv run --no-project --with python-multipart==0.0.37 --with anyio \
        --with typing-extensions python gen_golden.py > golden.json

python-multipart 0.0.37 is the version pinned in compat/python/uv.lock. The
Starlette code is taken from the pinned reference commit in .ref/starlette
(a82d635), NOT from the starlette==1.10.0 wheel in uv.lock: the wheel predates
the "Duplicate Content-Disposition header" check that the reference commit
(and its tests) has, so the wheel gives a different golden for mp_dup_cd. The
generator copies .ref/starlette/starlette to a temporary directory and adds the
_version.py that the release build would generate.

Optional arguments: ``gen_golden.py [N_MUTATED [SEED]]``. The committed file
uses the defaults (600 mutated cases, seed 20251223). Larger corpora for ad hoc
differential runs (``MULTIPART_GOLDEN=big.json go test -run TestGolden``) are
produced with e.g. ``gen_golden.py 30000 7``.

The cases are the hand-written ones below plus a seeded random mutation
corpus. Every case records the Python result for the whole body written in one
chunk and, for bodies up to 20000 bytes, for one-byte chunks ("chunk1_differs"
appears if the two disagree). The output is {"meta": ..., "cases": [...]};
meta records the reference versions.
"""
import asyncio
import base64
import importlib.metadata
import json
import logging
import os
import random
import shutil
import subprocess
import sys
import tempfile

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".."))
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

from starlette.datastructures import Headers, UploadFile  # noqa: E402
from starlette.formparsers import FormParser, MultiPartException, MultiPartParser  # noqa: E402

logging.disable(logging.CRITICAL)

B = "a7f7ac8d4e2e437c877bb7b8d7cc549c"


def part(name, value=None, filename=None, ctype=None, extra=()):
    h = f'Content-Disposition: form-data; name="{name}"'
    if filename is not None:
        h += f'; filename="{filename}"'
    h += "\r\n"
    if ctype:
        h += f"Content-Type: {ctype}\r\n"
    for e in extra:
        h += e + "\r\n"
    return (f"--{B}\r\n" + h + "\r\n").encode() + (value or b"") + b"\r\n"


END = f"--{B}--\r\n".encode()
MP = f"multipart/form-data; boundary={B}"
UE = "application/x-www-form-urlencoded"


def case(name, ct, body, **limits):
    if isinstance(body, str):
        body = body.encode("latin-1")
    return {"name": name, "content_type": ct, "body": body, "limits": limits}


def handwritten():
    cs = []
    cs.append(case("mp_data", MP, part("some", b"data") + END))
    cs.append(case("mp_file", MP, part("test", b"<file content>", "test.txt", "text/plain") + END))
    cs.append(case("mp_file_no_ctype", MP, part("f", b"x", "f.bin") + END))
    cs.append(case("mp_mixed", MP, part("field0", b"value0") + part("file", b"<file content>", "file.txt", "text/plain") + part("field1", b"value1") + END))
    cs.append(case("mp_headers", MP, part("test2", b"<file2 content>", "test2.txt", "text/plain", ["x-custom: f2"]) + END))
    cs.append(case("mp_utf8_filename", MP, (f"--{B}\r\n").encode() + 'Content-Disposition: form-data; name="file"; filename="文書.txt"\r\nContent-Type: text/plain\r\n\r\n'.encode() + b"c\r\n" + END))
    cs.append(case("mp_latin1_filename", MP, (f"--{B}\r\n").encode() + b'Content-Disposition: form-data; name="file"; filename="caf\xe9.txt"\r\n\r\nc\r\n' + END))
    cs.append(case("mp_encoded_value", MP + "; charset=utf-8", part("value", "Transférer".encode()) + END))
    cs.append(case("mp_latin1_value", MP, part("value", b"\xe9") + END))
    cs.append(case("mp_charset_ignored", "multipart/form-data; charset=invalid; boundary=" + B, part("value", b"\xe9") + END))
    cs.append(case("mp_empty_body", MP, b""))
    cs.append(case("mp_only_newlines", MP, b"\r\n\r\n"))
    cs.append(case("mp_empty_message", MP, f"--{B}--\r\n"))
    cs.append(case("mp_empty_message_nocrlf", MP, f"--{B}--"))
    cs.append(case("mp_missing_boundary", "multipart/form-data; charset=utf-8", b'Content-Disposition: form-data; name="x"\r\n\r\nv\r\n'))
    cs.append(case("mp_boundary_257", "multipart/form-data; boundary=" + "X" * 257, f"--{'X'*257}\r\n\r\n--{'X'*257}--\r\n"))
    cs.append(case("mp_boundary_256", "multipart/form-data; boundary=" + "X" * 256, f"--{'X'*256}\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\nv\r\n--{'X'*256}--\r\n"))
    cs.append(case("mp_dup_cd", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="a.txt"\r\nContent-Disposition: form-data; name="b"; filename="b.txt"\r\n\r\nhello\r\n--boundary--\r\n'))
    cs.append(case("mp_nine_headers", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="field"\r\n' + b"".join(f"X-Extra-{i}: value\r\n".encode() for i in range(8)) + b"\r\nvalue\r\n--boundary--\r\n"))
    cs.append(case("mp_eight_headers", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="field"\r\n' + b"".join(f"X-Extra-{i}: value\r\n".encode() for i in range(7)) + b"\r\nvalue\r\n--boundary--\r\n"))
    cs.append(case("mp_header_4224", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="field"\r\nX-A: ' + b"a" * (4224 - 5) + b"\r\n\r\nv\r\n--boundary--\r\n"))
    cs.append(case("mp_header_4225", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="field"\r\nX-A: ' + b"a" * (4225 - 5) + b"\r\n\r\nv\r\n--boundary--\r\n"))
    cs.append(case("mp_missing_name", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; ="field0"\r\n\r\nvalue0\r\n'))
    cs.append(case("mp_no_cd", "multipart/form-data; boundary=boundary", b'--boundary\r\nX-A: b\r\n\r\nvalue0\r\n--boundary--\r\n'))
    cs.append(case("mp_filename_no_eq", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename\r\n\r\nvalue0\r\n--boundary--\r\n'))
    cs.append(case("mp_empty_filename", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename=""\r\n\r\n\r\n--boundary--\r\n'))
    cs.append(case("mp_unquoted", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name=a; filename=b.txt\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_escaped_quote", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a\\"b"; filename="c\\\\d.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_ie6_path", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="C:\\dir\\file.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_ie6_unc", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="\\\\srv\\share\\f.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_star_param", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename*=UTF-8\'\'x.txt; filename="y.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_semicolon_in_quotes", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a;b"; filename="x;y.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_upper_keys", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; NAME="a"; FileName="x.txt"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_dup_name_param", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; name="b"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_quoted_boundary", 'multipart/form-data; boundary="bound ary"', b'--bound ary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--bound ary--\r\n'))
    cs.append(case("mp_ct_upper", "Multipart/Form-Data; Boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_lf_only", "multipart/form-data; boundary=boundary", b'--boundary\nContent-Disposition: form-data; name="a"\n\nx\n--boundary--\n'))
    cs.append(case("mp_preamble", "multipart/form-data; boundary=boundary", b'preamble text\r\n--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_preamble_no_boundary", "multipart/form-data; boundary=boundary", b'just text, no delimiter at all\r\n'))
    cs.append(case("mp_leading_crlf", "multipart/form-data; boundary=boundary", b'\r\n\r\n--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_epilogue", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\ntrailing junk\r\n--boundary\r\nContent-Disposition: form-data; name="b"\r\n\r\ny\r\n'))
    cs.append(case("mp_padding", "multipart/form-data; boundary=boundary", b'--boundary \t\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary  \r\nContent-Disposition: form-data; name="b"\r\n\r\ny\r\n--boundary--\r\n'))
    cs.append(case("mp_padding_bad", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary  x\r\n'))
    cs.append(case("mp_bad_first_boundary", "multipart/form-data; boundary=boundary", b'--boundarX\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_no_crlf_after_boundary", "multipart/form-data; boundary=boundary", b'--boundaryX'))
    cs.append(case("mp_truncated", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary\r\nContent-Disposition: form-data; name="b"\r\n\r\ny'))
    cs.append(case("mp_truncated_file", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="f"\r\n\r\nxxxx'))
    cs.append(case("mp_empty_value_part", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\n\r\n--boundary--\r\n'))
    cs.append(case("mp_no_body_part", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\n--boundary--\r\n'))
    cs.append(case("mp_crlf_in_value", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\n\r\nx\r\n\r\n--boundary--\r\n'))
    cs.append(case("mp_boundary_like_in_data", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundaryX\r\n--boundar\r\n--boundary-x\r\n--boundary\rx\r\n--boundary\r\r\n--boundary--\r\n'))
    cs.append(case("mp_binary", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="b"\r\nContent-Type: application/octet-stream\r\n\r\n' + bytes(range(256)) * 4 + b'\r\n--boundary--\r\n'))
    cs.append(case("mp_header_lf_value", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\nX: y\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_bad_name", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_no_colon", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_empty_name", "multipart/form-data; boundary=boundary", b'--boundary\r\n: v\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_noval_space", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition:form-data; name="a"\r\nX-Empty:\r\nX-Sp:   v  \r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_tab", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition:\tform-data; name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_header_fold", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data;\r\n name="a"\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_cr_not_lf_headers", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\rx'))
    cs.append(case("mp_cr_not_lf_value", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\rX\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_non_ascii_header_value", "multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"; filename="b"\r\nX-Name: caf\xe9\xc3\xa9\r\n\r\nx\r\n--boundary--\r\n'))
    cs.append(case("mp_empty_boundary", "multipart/form-data; boundary=", b'--\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n----\r\n'))
    # non-UTF-8 (latin-1 fallback) names and values
    cs.append(case("mp_latin1_field_name", MP, f"--{B}\r\n".encode() + b'Content-Disposition: form-data; name="caf\xe9"\r\n\r\nv\r\n' + END))
    cs.append(case("mp_latin1_name_and_filename", MP, f"--{B}\r\n".encode() + b'Content-Disposition: form-data; name="\xe9\xff"; filename="\xe9.txt"\r\n\r\nv\r\n' + END))
    cs.append(case("mp_invalid_utf8_name", MP, f"--{B}\r\n".encode() + b'Content-Disposition: form-data; name="\xc3"\r\n\r\n\xc3\r\n' + END))
    cs.append(case("mp_utf8_name", MP, f"--{B}\r\n".encode() + 'Content-Disposition: form-data; name="名前"\r\n\r\nv\r\n'.encode() + END))
    cs.append(case("ue_latin1_name_pct", UE, "caf%E9=1&%C3%A9=2&%FF=3"))
    cs.append(case("ue_latin1_name_raw", UE, b"caf\xe9=1&\xc3\xa9=2"))
    # limits
    def many(n, files=False, same=False):
        s = b""
        for i in range(n):
            nm = "N" if same else f"N{i}"
            s += (f'--B\r\nContent-Disposition: form-data; name="{nm}"' + (f'; filename="F{i}"' if files else "") + ';\r\n\r\n\r\n').encode()
        return s
    cs.append(case("lim_fields_1001", "multipart/form-data; boundary=B", many(1001)))
    cs.append(case("lim_files_1001", "multipart/form-data; boundary=B", many(1001, True)))
    cs.append(case("lim_files_1001_same", "multipart/form-data; boundary=B", many(1001, True, True)))
    cs.append(case("lim_fields_2_of_1", "multipart/form-data; boundary=B", many(2), max_fields=1))
    cs.append(case("lim_fields_1_of_1", "multipart/form-data; boundary=B", many(1) + b"--B--\r\n", max_fields=1))
    cs.append(case("lim_files_2_of_1", "multipart/form-data; boundary=B", many(2, True), max_files=1))
    cs.append(case("lim_fields_zero", "multipart/form-data; boundary=B", many(1), max_fields=0))
    cs.append(case("lim_files_zero", "multipart/form-data; boundary=B", many(1, True), max_files=0))
    mixed = b""
    for i in range(1001):
        mixed += f'--B\r\nContent-Disposition: form-data; name="F{i}"; filename="F{i}";\r\n\r\n\r\n--B\r\nContent-Disposition: form-data; name="N{i}";\r\n\r\n\r\n'.encode()
    cs.append(case("lim_mixed", "multipart/form-data; boundary=B", mixed))
    big = lambda n: (f"--{B}\r\nContent-Disposition: form-data; name=\"small\"\r\n\r\nsmall content\r\n--{B}\r\nContent-Disposition: form-data; name=\"large\"\r\n\r\n").encode() + b"x" * n + f"\r\n--{B}--\r\n".encode()
    cs.append(case("lim_part_10k", MP, big(10 * 1024), max_part_size=10 * 1024))
    cs.append(case("lim_part_10k_plus1", MP, big(10 * 1024 + 1), max_part_size=10 * 1024))
    cs.append(case("lim_part_zero", MP, big(1), max_part_size=0))
    cs.append(case("lim_part_1023", MP, big(1), max_part_size=1023))
    # urlencoded
    for nm, body in [
        ("ue_basic", "some=data"), ("ue_plus", "so+me=da+ta"), ("ue_pct", "so%20me=da%20ta%2B"), ("ue_empty", ""),
        ("ue_novalue", "a&b=&c=1"), ("ue_amps", "&&a=1&&&b=2&&"), ("ue_eq_first", "=v&=w"), ("ue_two_eq", "a=b=c"),
        ("ue_utf8_pct", "n=%C3%A9%e3%81%82"), ("ue_raw_utf8", "n=é".encode("utf-8")), ("ue_bad_pct", "a=%zz%4&b=%"),
        ("ue_invalid_utf8", "a=%ff%fe%C3&b=%E3%81&c=%E3%81x&d=%F0%9F%98&e=%ED%A0%80&f=%C0%80"),
        ("ue_mixed_raw_pct", b"a=\xc3%a9%C3\xa9"), ("ue_name_only", "justname"), ("ue_dups", "a=1&a=2&a=3"),
        ("ue_semicolon", "a=1;b=2"), ("ue_pct_in_name", "a%26b=c%3Dd"), ("ue_trailing_amp", "a=1&"),
        ("ue_ctl", "a=%00%0d%0a"),
    ]:
        cs.append(case(nm, UE, body))
    cs.append(case("ue_ct_charset", UE + "; charset=utf-8", "a=1"))
    cs.append(case("ue_fields_1001", UE, "&".join(f"N{i}=" for i in range(1001))))
    cs.append(case("ue_fields_1000", UE, "&".join(f"N{i}=" for i in range(1000))))
    cs.append(case("ue_fields_2_of_1", UE, "a=1&b=2", max_fields=1))
    cs.append(case("ue_fields_zero_empty", UE, "", max_fields=0))
    cs.append(case("ue_fields_zero", UE, "a", max_fields=0))
    cs.append(case("ue_name_value_sum", UE, "x" * 6 + "=" + "y" * 5, max_part_size=10))
    cs.append(case("ue_name_value_sum_ok", UE, "x" * 5 + "=" + "y" * 5, max_part_size=10))
    cs.append(case("ue_part_10k", UE, "field=" + "x" * (10 * 1024 + 1), max_part_size=10 * 1024))
    cs.append(case("ue_many_ok_size_reset", UE, "&".join(f"k=" + "v" * 9 for _ in range(50)), max_part_size=11))
    cs.append(case("other_json", "application/json", '{"a":1}'))
    cs.append(case("other_none", "", "a=1"))
    cs.append(case("other_text", "text/plain", "a=1"))
    return cs


HEAVY = False


def mutate(rng, base):
    b = bytearray(base)
    for _ in range(rng.choice([1, 1, 2, 3]) if not HEAVY else rng.choice([2, 4, 6, 8])):
        if not b:
            break
        op = rng.choice(["flip", "del", "ins", "dup", "trunc", "swapcrlf"])
        i = rng.randrange(len(b))
        if op == "flip":
            b[i] = rng.choice(b"\r\n-: ;\"=\t\x00abXB&%+") if rng.random() < 0.8 else rng.randrange(256)
        elif op == "del":
            del b[i:i + rng.choice([1, 1, 2, 5])]
        elif op == "ins":
            b[i:i] = rng.choice([b"\r\n", b"\r", b"\n", b"--", b"--boundary", b"\r\n--boundary", b" ", b"\t", b'"', b";", b"\r\n--boundary--", b"&", b"%41", b"=", b"\xe9"])
        elif op == "dup":
            j = min(len(b), i + rng.choice([2, 8, 30, 100]))
            b[i:i] = b[i:j]
        elif op == "trunc":
            del b[i:]
        elif op == "swapcrlf":
            b = bytearray(bytes(b).replace(b"\r\n", b"\n", 1))
    return bytes(b)


def mutated(n, seed):
    rng = random.Random(seed)
    global HEAVY
    HEAVY = seed != 20251223  # extra seeds mutate harder
    bases = [
        ("multipart/form-data; boundary=boundary", b'--boundary\r\nContent-Disposition: form-data; name="a"\r\n\r\nx\r\n--boundary\r\nContent-Disposition: form-data; name="f"; filename="f.txt"\r\nContent-Type: text/plain\r\n\r\nfile\r\ncontent\r\n--boundary--\r\n'),
        ("multipart/form-data; boundary=B", b'--B\r\nContent-Disposition: form-data; name="a"\r\n\r\n\r\n--B\r\nContent-Disposition: form-data; name="b"; filename="x"\r\n\r\n--B--'),
        (UE, b"a=1&b=%C3%A9+x&c&&d=e=f&=g"),
        ("multipart/form-data; boundary=bb", b'junk\r\n--bb \t\r\nContent-Disposition: form-data; name="a"\r\n\r\n\r\n--bb  \r\nContent-Disposition: form-data; name="b"; filename="\xc3\xa9"\r\nX: y\r\n\r\nz\r\n--bb--\r\nepilogue'),
        (UE, b"x=%E3%81%82%zz&y=%ff&%41=%42"),
    ]
    out = []
    for k in range(n):
        ct, base = rng.choice(bases)
        body = mutate(rng, base)
        if ct != UE and rng.random() < 0.1:
            ct = rng.choice(["multipart/form-data; boundary=bound", "multipart/form-data; boundary=B ", 'multipart/form-data; boundary="B"; x=y', "multipart/form-data;boundary=B"])
        out.append(case(f"mut_{seed}_{k}", ct, body))
    return out


def render(items):
    out = []
    for name, v in items:
        if isinstance(v, UploadFile):
            v.file.seek(0)
            data = v.file.read()
            out.append([name, {"file": {
                "filename": v.filename, "size": v.size, "content_b64": base64.b64encode(data).decode(),
                "headers": [[k, val] for k, val in v.headers.items()], "content_type": v.content_type}}])
        else:
            out.append([name, {"value": v}])
    return out


async def run(c, chunk):
    body = c["body"]
    lim = dict(c["limits"])
    lim = {k: v for k, v in lim.items()}
    async def stream():
        if chunk is None:
            if body:
                yield body
            return
        for i in range(0, len(body), chunk):
            yield body[i:i + chunk]
    headers = Headers({"content-type": c["content_type"]}) if c["content_type"] else Headers({})
    from starlette.formparsers import parse_options_header
    ctype, _ = parse_options_header(headers.get("Content-Type"))
    try:
        if ctype == b"multipart/form-data":
            p = MultiPartParser(headers, stream(), **lim)
            fd = await p.parse()
        elif ctype == b"application/x-www-form-urlencoded":
            lim.pop("max_files", None)
            p = FormParser(headers, stream(), **lim)
            fd = await p.parse()
        else:
            return {"items": []}
        return {"items": render(fd.multi_items())}
    except MultiPartException as e:
        return {"error": e.message}
    except Exception as e:  # noqa
        return {"error_other": type(e).__name__}


def main():
    # Large-body cases (1 MiB limits, spooling) are tested directly in Go.
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 600
    seed = int(sys.argv[2]) if len(sys.argv) > 2 else 20251223
    cases = handwritten() + mutated(n, seed)
    out = []
    diffs = 0
    for c in cases:
        r = asyncio.run(run(c, None))
        r1 = asyncio.run(run(c, 1)) if len(c["body"]) <= 20000 else r
        rec = {"name": c["name"], "content_type": c["content_type"], "body_b64": base64.b64encode(c["body"]).decode(), "limits": c["limits"], "want": r}
        if r1 != r:
            rec["chunk1_differs"] = r1
            diffs += 1
        out.append(rec)
    print(f"# cases={len(out)} chunk-dependent={diffs}", file=sys.stderr)
    meta = {
        "python_multipart": importlib.metadata.version("python-multipart"),
        "starlette_commit": STARLETTE_COMMIT,
        "generator_args": {"n_mutated": n, "seed": seed},
    }
    json.dump({"meta": meta, "cases": out}, sys.stdout, ensure_ascii=False, indent=0)


if __name__ == "__main__":
    main()
