"""Golden generator for the form and file handling of the request pipeline (P5-01).

Run from compat/python (the environment has fastapi 0.168.4, starlette 1.10.0 and
python-multipart):

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_form_golden.py ../../core/testdata/form_golden.json.gz

It builds FastAPI apps with the endpoints of the tutorials (request-forms,
request-files, request-forms-and-files, request-form-models), endpoints that report
what an UploadFile looks like (filename, content type, size, headers, whether it
spilled to disk), and apps with form_limits at every level. Every request is sent as
raw bytes (multipart bodies are assembled by hand, so malformed ones are possible)
and the status and JSON answer are recorded. core/form_golden_test.go declares the
same endpoints with typed handlers and replays the requests through App.ServeHTTP.
"""
from __future__ import annotations

import base64
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import APIRouter, FastAPI, File, Form, Request, UploadFile  # noqa: E402
from pydantic import BaseModel, ConfigDict, Field  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

BOUNDARY = "XfBoundary7MA4YWxk"
MIB = 1024 * 1024

# ---------------------------------------------------------------------------
# multipart assembly


def part(name, content=b"", *, filename=None, ctype=None, headers=None, raw_disposition=None):
    if isinstance(content, str):
        content = content.encode()
    return {"name": name, "content": content, "filename": filename, "ctype": ctype, "headers": headers or [],
            "raw_disposition": raw_disposition}


def text(name, value):
    return part(name, value)


def file(name, filename, content=b"", ctype="application/octet-stream"):
    return part(name, content, filename=filename, ctype=ctype)


def mp(parts, boundary=BOUNDARY, *, preamble=b"", epilogue=b"", close=True):
    out = preamble
    for p in parts:
        out += b"--" + boundary.encode() + b"\r\n"
        if p["raw_disposition"] is not None:
            disp = p["raw_disposition"]
        else:
            disp = b'form-data; name="' + p["name"].encode() + b'"'
            if p["filename"] is not None:
                disp += b'; filename="' + (p["filename"].encode() if isinstance(p["filename"], str) else p["filename"]) + b'"'
        out += b"Content-Disposition: " + disp + b"\r\n"
        if p["ctype"] is not None:
            out += b"Content-Type: " + p["ctype"].encode() + b"\r\n"
        for k, v in p["headers"]:
            out += k.encode() + b": " + (v.encode() if isinstance(v, str) else v) + b"\r\n"
        out += b"\r\n" + p["content"] + b"\r\n"
    if close:
        out += b"--" + boundary.encode() + b"--\r\n"
    return out + epilogue


def MP(parts, **kw):
    return ("multipart/form-data; boundary=" + kw.get("boundary", BOUNDARY), mp(parts, **kw))


# ---------------------------------------------------------------------------
# the apps

app = FastAPI()


def meta(f: UploadFile, data: bytes | None = None):
    return {
        "filename": f.filename,
        "content_type": f.content_type,
        "size": f.size,
        "headers": dict(f.headers.items()),
        "rolled": f.file._rolled,
    }


class LoginForm(BaseModel):
    username: str
    password: str


class ForbidForm(BaseModel):
    model_config = ConfigDict(extra="forbid")
    username: str
    password: str


class AliasForm(BaseModel):
    user_name: str = Field(alias="userName")
    age: int = 18
    tags: list[str] = []


class Profile(BaseModel):
    name: str


class Preferences(BaseModel):
    tags: list[str] = []


class OptProfile(BaseModel):
    name: str
    age: int


@app.post("/login/")
async def login(username: Annotated[str, Form()], password: Annotated[str, Form()]):
    return {"username": username, "password": password}


@app.post("/preferences/")
async def preferences(subscribe: Annotated[bool, Form()] = False):
    return {"subscribe": subscribe}


@app.post("/files/")
async def create_file(file: Annotated[bytes, File()]):
    return {"file_size": len(file), "head": file[:8].decode("latin-1")}


@app.post("/uploadfile/")
async def create_upload_file(file: UploadFile):
    data = await file.read()
    return {**meta(file), "length": len(data), "head": data[:8].decode("latin-1"), "tail": data[-8:].decode("latin-1")}


@app.post("/files-optional/")
async def files_optional(file: Annotated[bytes | None, File()] = None):
    if not file:
        return {"message": "No file sent"}
    return {"file_size": len(file)}


@app.post("/uploadfile-optional/")
async def uploadfile_optional(file: UploadFile | None = None):
    if not file:
        return {"message": "No upload file sent"}
    return {"filename": file.filename}


@app.post("/multi-files/")
async def create_files(files: Annotated[list[bytes], File()]):
    return {"file_sizes": [len(file) for file in files]}


@app.post("/multi-uploadfiles/")
async def create_upload_files(files: list[UploadFile]):
    return {"filenames": [file.filename for file in files], "metas": [meta(f) for f in files]}


@app.post("/forms-and-files/")
async def forms_and_files(
    file: Annotated[bytes, File()],
    fileb: Annotated[UploadFile, File()],
    token: Annotated[str, Form()],
):
    return {"file_size": len(file), "token": token, "fileb_content_type": fileb.content_type}


@app.post("/model/login/")
async def model_login(data: Annotated[LoginForm, Form()]):
    return data


@app.post("/model/forbid/")
async def model_forbid(data: Annotated[ForbidForm, Form()]):
    return data


@app.post("/model/alias/")
async def model_alias(data: Annotated[AliasForm, Form()]):
    return data


@app.post("/model/profiles/")
async def model_profiles(
    profile: Annotated[Profile, Form()],
    preferences: Annotated[Preferences, Form()],
    token: Annotated[str, Form()],
):
    return {"profile": profile, "preferences": preferences, "token": token}


@app.post("/model/profile-avatar/")
async def model_profile_avatar(profile: Annotated[Profile, Form()], avatar: UploadFile):
    return {"profile": profile, "filename": avatar.filename}


@app.post("/model/optional/")
async def model_optional(token: Annotated[str, Form()], profile: Annotated[OptProfile | None, Form()] = None):
    return {"token": token, "profile": profile}


@app.post("/request-form/")
async def request_form(request: Request):
    form = await request.form()
    out = []
    for k, v in form.multi_items():
        if isinstance(v, str):
            out.append([k, v])
        else:
            data = await v.read()
            out.append([k, {**meta(v), "length": len(data)}])
    return out


@app.post("/request-form-limited/")
async def request_form_limited(request: Request):
    form = await request.form(max_fields=2, max_files=1, max_part_size=10)
    return [[k, v if isinstance(v, str) else v.filename] for k, v in form.multi_items()]


@app.post("/mixed/")
async def mixed(a: Annotated[str | None, Form()] = None, fs: list[UploadFile] | None = None):
    return {"a": a, "fs": None if fs is None else [f.filename for f in fs]}


@app.post("/json-or-form/")
async def json_or_form(a: Annotated[str, Form()]):
    return {"a": a}


# --- form_limits at every level

limits_app = FastAPI(form_limits={"max_fields": 3})


def lim_handler(a: Annotated[str | None, Form()] = None, fs: list[UploadFile] | None = None):
    return {"a": a, "fs": None if fs is None else [f.filename for f in fs]}


def lim_route(router, path, **kw):
    router.add_api_route(path, lim_handler, methods=["POST"], **kw)


lim_route(limits_app, "/app")
lim_route(limits_app, "/route-part", form_limits={"max_part_size": 5})
lim_route(limits_app, "/route-fields", form_limits={"max_fields": 1})
lim_route(limits_app, "/route-zero-files", form_limits={"max_files": 0})

r1 = APIRouter(prefix="/r1", form_limits={"max_files": 1, "max_part_size": 8})
lim_route(r1, "/x")
lim_route(r1, "/y", form_limits={"max_part_size": 3})
limits_app.include_router(r1)

r2 = APIRouter(prefix="/r2", form_limits={"max_fields": 2, "max_files": 5})
lim_route(r2, "/x")
limits_app.include_router(r2, form_limits={"max_fields": 1})

r4 = APIRouter(prefix="/r4")
lim_route(r4, "/x")
limits_app.include_router(r4, form_limits={"max_files": 1})

r3 = APIRouter(prefix="/r3", form_limits={"max_files": 2})
lim_route(r3, "/x")
inner = APIRouter(prefix="/inner", form_limits={"max_part_size": 4})
lim_route(inner, "/x")
r3.include_router(inner, form_limits={"max_fields": 2})
limits_app.include_router(r3)

# --- the default limits, tightened by an app that sets none of the others
tiny = FastAPI(form_limits={"max_part_size": 1})
lim_route(tiny, "/x")

APPS = {"main": app, "limits": limits_app, "tiny": tiny}

# ---------------------------------------------------------------------------
# the requests

requests: list[dict[str, Any]] = []


def add(app_id, name, method, path, content_type, body, headers=None, chunks=None):
    """chunks: sizes of the http.request ASGI messages the body is delivered in (the
    TestClient sends one message; uvicorn sends one per read, at most 64 KiB)."""
    requests.append({"app": app_id, "name": name, "method": method, "path": path,
                     "headers": ([["content-type", content_type]] if content_type else []) + (headers or []),
                     "body": body, "chunks": chunks})


def post_mp(path, name, parts, app_id="main", **kw):
    ct, body = MP(parts, **kw)
    add(app_id, name, "POST", path, ct, body)


def urlenc(path, name, body, app_id="main", ct="application/x-www-form-urlencoded"):
    add(app_id, name, "POST", path, ct, body.encode() if isinstance(body, str) else body)


def build_requests():
    # request-forms
    urlenc("/login/", "forms-ok", "username=johndoe&password=secret")
    urlenc("/login/", "forms-missing-password", "username=johndoe")
    urlenc("/login/", "forms-empty-values", "username=&password=")
    urlenc("/login/", "forms-empty-body", "")
    urlenc("/login/", "forms-plus-and-percent", "username=a+b%26c&password=%E2%82%AC")
    urlenc("/login/", "forms-latin1-percent", "username=%FC&password=x")
    urlenc("/login/", "forms-repeat-last-wins", "username=a&username=b&password=p")
    urlenc("/login/", "forms-semicolon", "username=a;b&password=p")
    urlenc("/login/", "forms-charset-param", "username=a&password=b", ct="application/x-www-form-urlencoded; charset=utf-8")
    urlenc("/login/", "forms-wrong-content-type", "username=a&password=b", ct="text/plain")
    add("main", "forms-no-content-type", "POST", "/login/", None, b"username=a&password=b")
    add("main", "forms-json-content-type", "POST", "/login/", "application/json", b'{"username":"a","password":"b"}')
    post_mp("/login/", "forms-as-multipart", [text("username", "johndoe"), text("password", "secret")])
    post_mp("/login/", "forms-multipart-empty-value", [text("username", ""), text("password", "secret")])
    urlenc("/preferences/", "bool-true", "subscribe=true")
    urlenc("/preferences/", "bool-off", "subscribe=off")
    urlenc("/preferences/", "bool-empty", "subscribe=")
    urlenc("/preferences/", "bool-default", "")
    urlenc("/preferences/", "bool-bad", "subscribe=maybe")

    # request-files
    post_mp("/files/", "bytes-ok", [file("file", "a.bin", b"hello world")])
    post_mp("/files/", "bytes-empty-content", [file("file", "a.bin", b"")])
    post_mp("/files/", "bytes-empty-input", [file("file", "", b"")])
    post_mp("/files/", "bytes-missing", [text("other", "x")])
    post_mp("/files/", "bytes-as-text", [text("file", "plain")])
    post_mp("/files/", "bytes-two-last-wins", [file("file", "a", b"one"), file("file", "b", b"three!")])
    post_mp("/files/", "bytes-binary", [file("file", "a.bin", bytes(range(256)))])
    urlenc("/files/", "bytes-urlencoded", "file=abc")
    add("main", "bytes-no-body", "POST", "/files/", None, b"")
    post_mp("/uploadfile/", "upload-ok", [file("file", "notes.txt", b"hello world", "text/plain")])
    post_mp("/uploadfile/", "upload-no-content-type", [part("file", b"abc", filename="x.dat")])
    post_mp("/uploadfile/", "upload-extra-headers", [part("file", b"abc", filename="x.dat", ctype="text/plain",
                                                           headers=[("X-Custom", "v1"), ("Content-Language", "en")])])
    post_mp("/uploadfile/", "upload-utf8-filename", [file("file", "héllo €.txt", b"x", "text/plain")])
    post_mp("/uploadfile/", "upload-latin1-filename", [part("file", b"x", filename=b"h\xe9llo.txt", ctype="text/plain")])
    post_mp("/uploadfile/", "upload-invalid-utf8-filename", [part("file", b"x", filename=b"\xff\xfe.txt", ctype="text/plain")])
    post_mp("/uploadfile/", "upload-quote-in-filename", [part("file", b"x", filename=b'a\\"b.txt', ctype="text/plain")])
    post_mp("/uploadfile/", "upload-path-filename", [file("file", "../../etc/passwd", b"x")])
    post_mp("/uploadfile/", "upload-ie-filename", [file("file", "C:\\dir\\f.txt", b"x")])
    post_mp("/uploadfile/", "upload-empty-file", [file("file", "empty.txt", b"", "text/plain")])
    post_mp("/uploadfile/", "upload-empty-input", [file("file", "", b"")])
    post_mp("/uploadfile/", "upload-missing", [text("a", "1")])
    post_mp("/uploadfile/", "upload-as-text", [text("file", "abc")])
    post_mp("/uploadfile/", "upload-content-type-charset", [file("file", "a.txt", b"x", "text/plain; charset=latin-1")])
    post_mp("/uploadfile/", "upload-exactly-1mib", [file("file", "big.bin", b"a" * MIB)])
    post_mp("/uploadfile/", "upload-1mib-plus-1", [file("file", "big.bin", b"a" * MIB + b"Z")])
    post_mp("/uploadfile/", "upload-3mib", [file("file", "big.bin", b"head1234" + b"x" * (3 * MIB - 16) + b"tail5678")])
    post_mp("/uploadfile/", "upload-crlf-in-content", [file("file", "a.txt", b"line1\r\nline2\r\n--notboundary\r\n")])
    post_mp("/uploadfile/", "upload-boundary-lookalike", [file("file", "a.txt", b"--" + BOUNDARY.encode() + b"x")])
    post_mp("/uploadfile/", "upload-quoted-boundary", [file("file", "a.txt", b"x")], boundary="abc")
    add("main", "upload-quoted-boundary-param", "POST", "/uploadfile/", 'multipart/form-data; boundary="abc"',
        mp([file("file", "a.txt", b"x")], boundary="abc"))
    add("main", "upload-uppercase-type", "POST", "/uploadfile/", "Multipart/Form-Data; boundary=abc",
        mp([file("file", "a.txt", b"x")], boundary="abc"))
    add("main", "upload-boundary-spaces", "POST", "/uploadfile/", "multipart/form-data; boundary = abc",
        mp([file("file", "a.txt", b"x")], boundary="abc"))
    add("main", "upload-extra-param", "POST", "/uploadfile/", "multipart/form-data; charset=utf-8; boundary=abc",
        mp([file("file", "a.txt", b"x")], boundary="abc"))
    post_mp("/uploadfile/", "upload-preamble-epilogue", [file("file", "a.txt", b"x")], preamble=b"ignored\r\n", epilogue=b"trailing\r\n")
    post_mp("/uploadfile-optional/", "optional-ok", [file("file", "a.txt", b"x")])
    post_mp("/uploadfile-optional/", "optional-absent", [text("a", "1")])
    post_mp("/uploadfile-optional/", "optional-empty-input", [file("file", "", b"")])
    post_mp("/uploadfile-optional/", "optional-empty-file", [file("file", "e.txt", b"")])
    post_mp("/files-optional/", "optional-bytes-ok", [file("file", "a.txt", b"xyz")])
    post_mp("/files-optional/", "optional-bytes-absent", [])
    post_mp("/files-optional/", "optional-bytes-empty", [file("file", "a.txt", b"")])
    post_mp("/multi-files/", "multi-bytes", [file("files", "a", b"1"), file("files", "b", b"22"), file("files", "c", b"333")])
    post_mp("/multi-files/", "multi-bytes-none", [text("x", "1")])
    post_mp("/multi-files/", "multi-bytes-mixed-empty", [file("files", "", b""), file("files", "b", b"22")])
    post_mp("/multi-uploadfiles/", "multi-upload", [file("files", "a.txt", b"1", "text/plain"), file("files", "b.png", b"22", "image/png")])
    post_mp("/multi-uploadfiles/", "multi-upload-same-name", [file("files", "same.txt", b"1"), file("files", "same.txt", b"22")])
    post_mp("/multi-uploadfiles/", "multi-upload-none", [])
    post_mp("/multi-uploadfiles/", "multi-upload-text", [text("files", "abc")])
    post_mp("/multi-uploadfiles/", "multi-upload-mixed", [file("files", "a.txt", b"1"), text("files", "abc")])
    post_mp("/multi-uploadfiles/", "multi-upload-large-and-small", [file("files", "big", b"y" * (MIB + 5)), file("files", "small", b"z")])

    # request-forms-and-files
    post_mp("/forms-and-files/", "ff-ok", [file("file", "a.bin", b"abcd"), file("fileb", "b.txt", b"xy", "text/plain"), text("token", "tok")])
    post_mp("/forms-and-files/", "ff-token-first", [text("token", "tok"), file("fileb", "b.txt", b"xy", "text/plain"), file("file", "a.bin", b"abcd")])
    post_mp("/forms-and-files/", "ff-missing-all", [])
    post_mp("/forms-and-files/", "ff-missing-token", [file("file", "a.bin", b"abcd"), file("fileb", "b.txt", b"xy")])
    post_mp("/forms-and-files/", "ff-fileb-as-text", [file("file", "a.bin", b"abcd"), text("fileb", "nope"), text("token", "t")])
    post_mp("/forms-and-files/", "ff-token-as-file", [file("file", "a.bin", b"abcd"), file("fileb", "b.txt", b"xy"), file("token", "t.txt", b"tok")])
    urlenc("/forms-and-files/", "ff-urlencoded", "token=t&file=abc&fileb=def")

    # request-form-models
    urlenc("/model/login/", "model-ok", "username=a&password=b")
    urlenc("/model/login/", "model-missing", "username=a")
    urlenc("/model/login/", "model-empty", "")
    urlenc("/model/login/", "model-extra-ignored", "username=a&password=b&x=1")
    post_mp("/model/login/", "model-multipart", [text("username", "a"), text("password", "b")])
    urlenc("/model/forbid/", "forbid-ok", "username=a&password=b")
    urlenc("/model/forbid/", "forbid-extra", "username=a&password=b&x=1&y=2")
    urlenc("/model/forbid/", "forbid-missing-and-extra", "x=1")
    post_mp("/model/forbid/", "forbid-multipart-extra", [text("username", "a"), text("password", "b"), text("extra", "e")])
    urlenc("/model/alias/", "alias-ok", "userName=u&age=3&tags=a&tags=b")
    urlenc("/model/alias/", "alias-defaults", "userName=u")
    urlenc("/model/alias/", "alias-by-field-name", "user_name=u")
    urlenc("/model/alias/", "alias-bad-age", "userName=u&age=x")
    urlenc("/model/alias/", "alias-empty-age", "userName=u&age=")
    urlenc("/model/profiles/", "profiles-ok", "name=n&tags=a&tags=b&token=t")
    urlenc("/model/profiles/", "profiles-missing", "tags=a")
    post_mp("/model/profile-avatar/", "avatar-ok", [text("name", "n"), file("avatar", "me.png", b"png", "image/png")])
    post_mp("/model/profile-avatar/", "avatar-missing", [text("name", "n")])
    urlenc("/model/optional/", "opt-model-absent", "token=t")
    urlenc("/model/optional/", "opt-model-ok", "token=t&name=n&age=3")
    urlenc("/model/optional/", "opt-model-partial", "token=t&name=n")

    # Request.form() itself
    urlenc("/request-form/", "rf-urlencoded", "a=1&b=2&a=3&c=")
    post_mp("/request-form/", "rf-multipart", [text("a", "1"), file("f", "x.txt", b"hello", "text/plain"), text("a", "2"), file("f", "", b"")])
    post_mp("/request-form/", "rf-empty-multipart", [])
    add("main", "rf-json", "POST", "/request-form/", "application/json", b"{}")
    add("main", "rf-no-body", "POST", "/request-form/", None, b"")
    post_mp("/request-form/", "rf-text-with-charset", [part("t", b"caf\xe9", ctype="text/plain; charset=latin-1")])
    post_mp("/request-form/", "rf-text-invalid-utf8", [part("t", b"caf\xe9")])
    post_mp("/request-form/", "rf-utf8-name", [text("n\u00e4me", "v")])
    post_mp("/request-form/", "rf-nul-in-value", [text("n", b"a\x00b")])
    post_mp("/request-form/", "rf-large-text-ok", [text("n", b"x" * (MIB - 1))])
    post_mp("/request-form/", "rf-large-text-too-big", [text("n", b"x" * (MIB + 1))])
    urlenc("/request-form/", "rf-urlencoded-too-big", "n=" + "x" * (MIB + 1))
    post_mp("/request-form/", "rf-1000-fields", [text("n%d" % i, "v") for i in range(1000)])
    post_mp("/request-form/", "rf-1001-fields", [text("n%d" % i, "v") for i in range(1001)])
    urlenc("/request-form/", "rf-urlencoded-1000-fields", "&".join("n%d=v" % i for i in range(1000)))
    urlenc("/request-form/", "rf-urlencoded-1001-fields", "&".join("n%d=v" % i for i in range(1001)))
    post_mp("/request-form/", "rf-1000-files", [file("f", "f%d" % i, b"") for i in range(1000)])
    post_mp("/request-form/", "rf-1001-files", [file("f", "f%d" % i, b"") for i in range(1001)])
    post_mp("/request-form/", "rf-1000-files-1000-fields", [file("f", "f%d" % i, b"x") for i in range(1000)] + [text("n%d" % i, "v") for i in range(1000)])

    # Request.form() with explicit limits (max_fields=2, max_files=1, max_part_size=10)
    post_mp("/request-form-limited/", "rl-ok", [text("a", "1"), text("b", "2"), file("f", "x", b"x" * 100)])
    post_mp("/request-form-limited/", "rl-fields", [text("a", "1"), text("b", "2"), text("c", "3")])
    post_mp("/request-form-limited/", "rl-files", [file("f", "x", b"1"), file("f", "y", b"2")])
    post_mp("/request-form-limited/", "rl-part-size", [text("a", "x" * 11)])
    post_mp("/request-form-limited/", "rl-part-size-edge", [text("a", "x" * 10)])
    urlenc("/request-form-limited/", "rl-urlencoded-fields", "a=1&b=2&c=3")
    urlenc("/request-form-limited/", "rl-urlencoded-part-size", "a=" + "x" * 9)
    urlenc("/request-form-limited/", "rl-urlencoded-part-size-edge", "a=" + "x" * 8)
    urlenc("/request-form-limited/", "rl-urlencoded-name-too-long", "n" * 11 + "=1")

    # malformed multipart
    add("main", "bad-no-boundary", "POST", "/uploadfile/", "multipart/form-data", mp([file("file", "a", b"x")]))
    add("main", "bad-empty-boundary", "POST", "/uploadfile/", "multipart/form-data; boundary=", mp([file("file", "a", b"x")]))
    add("main", "bad-no-boundary-forms", "POST", "/login/", "multipart/form-data", b"username=a&password=b")
    add("main", "bad-boundary-too-long", "POST", "/uploadfile/", "multipart/form-data; boundary=" + "b" * 300,
        mp([file("file", "a", b"x")], boundary="b" * 300))
    add("main", "bad-garbage", "POST", "/uploadfile/", "multipart/form-data; boundary=abc", b"this is not multipart at all")
    add("main", "bad-empty-body", "POST", "/uploadfile/", "multipart/form-data; boundary=abc", b"")
    add("main", "bad-only-close", "POST", "/uploadfile/", "multipart/form-data; boundary=abc", b"--abc--\r\n")
    add("main", "bad-only-close-no-newline", "POST", "/uploadfile/", "multipart/form-data; boundary=abc", b"--abc--")
    add("main", "bad-truncated-in-headers", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; name="file"; file')
    add("main", "bad-truncated-in-content", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; name="file"; filename="a"\r\n\r\nhello wor')
    add("main", "bad-truncated-before-close", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; name="file"; filename="a"\r\n\r\nhello\r\n')
    add("main", "bad-truncated-close", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; name="file"; filename="a"\r\n\r\nhello\r\n--abc-')
    add("main", "bad-no-disposition", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b"--abc\r\nContent-Type: text/plain\r\n\r\nhello\r\n--abc--\r\n")
    add("main", "bad-no-name", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; filename="a"\r\n\r\nhello\r\n--abc--\r\n')
    add("main", "bad-bare-lf", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\nContent-Disposition: form-data; name="file"; filename="a"\n\nhello\n--abc--\n')
    add("main", "bad-disposition-not-form-data", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: attachment; name="file"; filename="a"\r\n\r\nhello\r\n--abc--\r\n')
    add("main", "bad-too-many-headers", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        mp([part("file", b"x", filename="a", headers=[("X-%d" % i, "v") for i in range(10)])], boundary="abc"))
    add("main", "bad-header-too-long", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        mp([part("file", b"x", filename="a", headers=[("X-Long", "v" * 5000)])], boundary="abc"))
    add("main", "bad-header-no-colon", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data; name="file"; filename="a"\r\nnocolon\r\n\r\nhello\r\n--abc--\r\n')
    add("main", "bad-after-close-data", "POST", "/uploadfile/", "multipart/form-data; boundary=abc",
        mp([file("file", "a", b"x")], boundary="abc", epilogue=b"--abc\r\nbad"))
    add("main", "bad-forms-in-file-endpoint", "POST", "/forms-and-files/", "multipart/form-data; boundary=abc", b"garbage")

    # --- the default form limits apply to a route with Form/File parameters
    post_mp("/mixed/", "mx-1000-fields", [text("a", "1")] + [text("n%d" % i, "v") for i in range(999)])
    post_mp("/mixed/", "mx-1001-fields", [text("a", "1")] + [text("n%d" % i, "v") for i in range(1000)])
    post_mp("/mixed/", "mx-1000-files", [file("fs", "f%d" % i, b"x") for i in range(1000)])
    post_mp("/mixed/", "mx-1001-files", [file("fs", "f%d" % i, b"x") for i in range(1001)])
    post_mp("/mixed/", "mx-part-edge", [text("a", "x" * MIB)])
    post_mp("/mixed/", "mx-part-too-big", [text("a", "x" * (MIB + 1))])
    urlenc("/mixed/", "mx-urlencoded-too-big", "a=" + "x" * (MIB + 1))
    urlenc("/mixed/", "mx-urlencoded-1001-fields", "&".join("n%d=v" % i for i in range(1001)))
    # a route without form parameters does not parse the body (a JSON route)
    add("main", "json-route-multipart", "POST", "/json-or-form/", "application/json", b'{"a": "x"}')

    # --- form_limits at every level
    def lim(path, name, parts=None, app_id="limits", urlbody=None):
        if urlbody is not None:
            urlenc(path, name, urlbody, app_id=app_id)
        else:
            post_mp(path, name, parts, app_id=app_id)

    fields = lambda n, extra=(): [text("a", "1")] + [text("n%d" % i, "v") for i in range(n - 1)] + list(extra)  # noqa: E731
    files = lambda n: [file("fs", "f%d" % i, b"x") for i in range(n)]  # noqa: E731
    for n in (3, 4):
        lim("/app", "app-fields-%d" % n, fields(n))
        lim("/app", "app-fields-urlencoded-%d" % n, urlbody="&".join("n%d=v" % i for i in range(n)))
    lim("/app", "app-files-many", files(50))
    lim("/app", "app-part-default", [text("a", "x" * MIB)])
    lim("/app", "app-part-over", [text("a", "x" * (MIB + 1))])
    for n in (1, 2):
        lim("/route-fields", "route-fields-%d" % n, fields(n))
    lim("/route-fields", "route-fields-files-ok", files(5))
    lim("/route-part", "route-part-5", [text("a", "xxxxx")])
    lim("/route-part", "route-part-6", [text("a", "xxxxxx")])
    lim("/route-part", "route-part-fields-inherits-app-3", fields(4))
    lim("/route-part", "route-part-urlencoded-6", urlbody="a=xxxx")
    lim("/route-part", "route-part-urlencoded-5", urlbody="a=xxx")
    for n in (0, 1):
        lim("/route-zero-files", "zero-files-%d" % n, files(n))
    lim("/route-zero-files", "zero-files-text", [text("a", "1")])
    for n in (1, 2):
        lim("/r1/x", "r1-files-%d" % n, files(n))
    lim("/r1/x", "r1-part-8", [text("a", "x" * 8)])
    lim("/r1/x", "r1-part-9", [text("a", "x" * 9)])
    lim("/r1/x", "r1-fields-inherit-app", fields(4))
    lim("/r1/y", "r1y-part-3", [text("a", "xxx")])
    lim("/r1/y", "r1y-part-4", [text("a", "xxxx")])
    lim("/r1/y", "r1y-files-2", files(2))
    for n in (1, 2, 3):
        lim("/r2/x", "r2-fields-%d" % n, fields(n))
    for n in (1, 2):
        lim("/r4/x", "r4-files-%d" % n, files(n))
    lim("/r4/x", "r4-fields-4", fields(4))
    lim("/r2/x", "r2-files-5", files(5))
    lim("/r2/x", "r2-files-6", files(6))
    for n in (2, 3):
        lim("/r3/inner/x", "r3-inner-fields-%d" % n, fields(n))
    for n in (2, 3):
        lim("/r3/inner/x", "r3-inner-files-%d" % n, files(n))
    lim("/r3/inner/x", "r3-inner-part-4", [text("a", "xxxx")])
    lim("/r3/inner/x", "r3-inner-part-5", [text("a", "xxxxx")])
    lim("/r3/x", "r3-fields-3", fields(3))
    lim("/r3/x", "r3-fields-4", fields(4))
    lim("/r3/x", "r3-part-default", [text("a", "x" * MIB)])
    lim("/x", "tiny-part-1", [text("a", "x")], app_id="tiny")
    lim("/x", "tiny-part-2", [text("a", "xx")], app_id="tiny")
    lim("/x", "tiny-fields-default", fields(5), app_id="tiny")

    # --- headers and bodies that python-multipart treats in its own way
    post_mp("/uploadfile/", "x-transfer-encoding-base64", [part("file", b"aGVsbG8=", filename="a.txt", ctype="text/plain",
                                                                   headers=[("Content-Transfer-Encoding", "base64")])])
    post_mp("/request-form/", "x-transfer-encoding-text", [part("t", b"aGVsbG8=", headers=[("Content-Transfer-Encoding", "base64")])])
    post_mp("/uploadfile/", "x-filename-star", [part("file", b"x", ctype="text/plain",
                                                       raw_disposition=b"form-data; name=\"file\"; filename*=utf-8''h%C3%A9llo.txt")])
    post_mp("/uploadfile/", "x-filename-star-and-plain", [part("file", b"x", ctype="text/plain",
                                                                 raw_disposition=b"form-data; name=\"file\"; filename=\"plain.txt\"; filename*=utf-8''star.txt")])
    post_mp("/uploadfile/", "x-filename-nul", [part("file", b"x", filename=b"a\x00b.txt", ctype="text/plain")])
    post_mp("/uploadfile/", "x-filename-empty-quoted", [part("file", b"x", raw_disposition=b'form-data; name="file"; filename=""')])
    post_mp("/uploadfile/", "x-filename-unquoted", [part("file", b"x", raw_disposition=b"form-data; name=\"file\"; filename=plain.txt")])
    post_mp("/request-form/", "x-name-unquoted", [part("t", b"v", raw_disposition=b"form-data; name=t")])
    post_mp("/request-form/", "x-name-nul", [part("t", b"v", raw_disposition=b'form-data; name="t\x00u"')])
    post_mp("/request-form/", "x-duplicate-disposition-params", [part("t", b"v", raw_disposition=b'form-data; name="a"; name="b"')])
    nested = b"--inner\r\nContent-Disposition: attachment; filename=\"i.txt\"\r\n\r\ninner data\r\n--inner--"
    post_mp("/request-form/", "x-nested-multipart-mixed", [part("files", nested, ctype="multipart/mixed; boundary=inner")])
    post_mp("/uploadfile/", "x-nested-multipart-mixed-as-file", [part("file", nested, filename="mixed", ctype="multipart/mixed; boundary=inner")])
    lf = (b'--abc\nContent-Disposition: form-data; name="a"\n\nv\n--abc--\n')
    add("main", "x-lf-only-text", "POST", "/request-form/", "multipart/form-data; boundary=abc", lf)
    crlf_then_lf = (b'--abc\r\nContent-Disposition: form-data; name="a"\r\n\r\nv\r\n--abc\nContent-Disposition: form-data; name="b"\n\nw\n--abc--\n')
    add("main", "x-mixed-crlf-lf", "POST", "/request-form/", "multipart/form-data; boundary=abc", crlf_then_lf)
    lf_headers_crlf_body = (b'--abc\r\nContent-Disposition: form-data; name="a"\n\r\nv\r\n--abc--\r\n')
    add("main", "x-lf-in-headers", "POST", "/request-form/", "multipart/form-data; boundary=abc", lf_headers_crlf_body)
    add("main", "x-boundary-with-trailing-spaces", "POST", "/request-form/", "multipart/form-data; boundary=abc",
        b'--abc  \r\nContent-Disposition: form-data; name="a"\r\n\r\nv\r\n--abc--  \r\n')
    add("main", "x-header-obs-fold", "POST", "/request-form/", "multipart/form-data; boundary=abc",
        b'--abc\r\nContent-Disposition: form-data;\r\n name="a"\r\n\r\nv\r\n--abc--\r\n')
    add("main", "x-content-disposition-lowercase-header", "POST", "/request-form/", "multipart/form-data; boundary=abc",
        b'--abc\r\ncontent-disposition: form-data; name="a"\r\nCONTENT-TYPE: text/plain\r\n\r\nv\r\n--abc--\r\n')

    # --- the body arrives in several ASGI messages
    small = mp([text("a", "1"), file("f", "x.txt", b"hello", "text/plain"), text("b", "caf\u00e9")], boundary="abc")
    for cut in range(1, len(small)):
        add("main", "chunk-split-%03d" % cut, "POST", "/request-form/", "multipart/form-data; boundary=abc", small, chunks=[cut, len(small) - cut])
    add("main", "chunk-one-byte", "POST", "/request-form/", "multipart/form-data; boundary=abc", small, chunks=[1] * len(small))
    qs = b"username=a+b%26c&password=%E2%82%AC"
    for cut in range(1, len(qs)):
        add("main", "chunk-urlencoded-%02d" % cut, "POST", "/login/", "application/x-www-form-urlencoded", qs, chunks=[cut, len(qs) - cut])
    add("main", "chunk-upload-64k", "POST", "/uploadfile/", "multipart/form-data; boundary=" + BOUNDARY,
        mp([file("file", "big.bin", bytes(range(256)) * 1200, "application/octet-stream")]), chunks=[65536] * 5 + [None])
    add("main", "chunk-upload-boundary-split", "POST", "/uploadfile/", "multipart/form-data; boundary=" + BOUNDARY,
        mp([file("file", "a.bin", b"x" * 100, "text/plain")]), chunks=[170, 3, 1, 1, 1, 1000])
    add("main", "chunk-limits-across-chunks", "POST", "/request-form-limited/", "multipart/form-data; boundary=" + BOUNDARY,
        mp([text("a", "x" * 11)]), chunks=[60, 1, 1, 1])
    add("main", "chunk-fields-across-chunks", "POST", "/request-form-limited/", "multipart/form-data; boundary=" + BOUNDARY,
        mp([text("a", "1"), text("b", "2"), text("c", "3")]), chunks=[7] * 40)
    add("main", "chunk-garbage", "POST", "/uploadfile/", "multipart/form-data; boundary=abc", b"not multipart at all", chunks=[3, 5, 12])
    add("main", "chunk-empty-messages", "POST", "/request-form/", "multipart/form-data; boundary=abc", small, chunks=[0, 10, 0, len(small) - 10, 0])


def b2s(b):
    return b.decode("latin-1")


def split_chunks(body, sizes):
    """sizes: a list of message sizes; a trailing None takes the rest, and the rest is
    appended as one more message when the sizes do not cover the body."""
    out, pos = [], 0
    for n in sizes:
        if n is None:
            n = len(body) - pos
        out.append(body[pos:pos + n])
        pos += n
    if pos < len(body):
        out.append(body[pos:])
    return out


def asgi_call(app, r):
    """Serve the request with the body in several http.request messages."""
    import asyncio

    chunks = split_chunks(r["body"], r["chunks"])
    r["chunks"] = [len(c) for c in chunks]
    msgs = [{"type": "http.request", "body": c, "more_body": i < len(chunks) - 1} for i, c in enumerate(chunks)]
    sent = []

    async def run():
        queue = list(msgs)

        async def receive():
            if queue:
                return queue.pop(0)
            await asyncio.sleep(3600)  # http.disconnect never comes in these cases

        async def send(m):
            sent.append(m)

        headers = [(k.encode("latin-1"), v.encode("latin-1")) for k, v in r["headers"]]
        headers.append((b"content-length", str(len(r["body"])).encode()))
        scope = {"type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": r["method"], "scheme": "http",
                 "path": r["path"], "raw_path": r["path"].encode(), "root_path": "", "query_string": b"", "headers": headers,
                 "client": ("testclient", 50000), "server": ("testserver", 80)}
        await asyncio.wait_for(app(scope, receive, send), 30)

    asyncio.run(run())
    status = next(m["status"] for m in sent if m["type"] == "http.response.start")
    body = b"".join(m.get("body", b"") for m in sent if m["type"] == "http.response.body")
    return status, body


def main(out_path):
    build_requests()
    clients = {k: TestClient(a, raise_server_exceptions=False, follow_redirects=False) for k, a in APPS.items()}
    out = []
    for r in requests:
        if r["chunks"] is not None:
            status, raw = asgi_call(APPS[r["app"]], r)
        else:
            resp = clients[r["app"]].request(r["method"], r["path"], headers=[(k, v) for k, v in r["headers"]], content=r["body"])
            status, raw = resp.status_code, resp.content
        try:
            body = json.loads(raw)
        except ValueError:
            body = {"__text__": raw.decode("utf-8", "replace")}
        out.append({
            "app": r["app"], "name": r["name"], "method": r["method"], "path": r["path"], "headers": r["headers"],
            "body": base64.b64encode(r["body"]).decode(), "status": status, "json": body, "chunks": r["chunks"],
        })
    import fastapi
    doc = {"fastapi": fastapi.__version__, "results": out}
    data = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(out)} requests -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "form_golden.json.gz")
