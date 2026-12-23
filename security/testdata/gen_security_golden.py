#!/usr/bin/env python3
"""Generate security/testdata/security_golden.json.gz: what real FastAPI does in the security base.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../security/testdata/gen_security_golden.py ../../security/testdata/security_golden.json.gz

It records, from FastAPI 0.168.4:

  * the Unicode code points that str.strip() removes (get_authorization_scheme_param strips
    its parameter), and get_authorization_scheme_param over a table of header values;
  * the answers of one app whose endpoints use HTTPBearer and APIKeyHeader in every
    configuration the foundation needs (default, auto_error=False, scheme_name / description /
    bearerFormat, and a subclass whose make_not_authenticated_error returns 403, the
    how-to/authentication-error-status-code page) to requests that differ in the
    Authorization / X-API-Key header: status, every header except date and server (in
    order) and the body;
  * the securitySchemes of that app's openapi.json, as compact JSON text (so the Go test can
    compare the byte order of the members) and the `security` of every operation.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import Depends, FastAPI, HTTPException  # noqa: E402
from fastapi.security import (  # noqa: E402
    APIKeyHeader,
    HTTPAuthorizationCredentials,
    HTTPBearer,
)
from fastapi.security.utils import get_authorization_scheme_param  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

PARAM_CASES: list[str | None] = [
    None,
    "",
    " ",
    "  ",
    "Bearer",
    "Bearer ",
    "Bearer  ",
    "Bearer token",
    "bearer token",
    "BEARER token",
    "Bearer  token",
    "Bearer token ",
    "Bearer  token  ",
    "Bearer token extra",
    "Bearer  token  extra  ",
    " Bearer token",
    " token",
    "  token",
    "token",
    "Bearer\ttoken",
    "Bearer\t token",
    "Bearer \ttoken\t",
    "Bearer  token ",
    "Bearer 　token　",
    "Bearer \x1ctoken\x1f",
    "Bearer \x85token\x85",
    "Bearer ​token​",
    "Bearer  token ",
    "Bearer token",
    "Basic dXNlcjpwYXNz",
    "Digest username=\"u\", realm=\"r\"",
    "Bearer a b c d",
    "Bearer \n",
    "Bearer \r\nx",
    "B",
    " ",
    "\t",
    "日本語 パラメータ",
    "Bearer ünï",
]


class HTTPBearer403(HTTPBearer):
    def make_not_authenticated_error(self) -> HTTPException:
        return HTTPException(status_code=403, detail="Not authenticated")


class APIKeyHeader403(APIKeyHeader):
    def make_not_authenticated_error(self) -> HTTPException:
        return HTTPException(status_code=403, detail="Not authenticated")


def make() -> FastAPI:
    app = FastAPI()

    schemes = {
        "/bearer": HTTPBearer(),
        "/bearer-noerror": HTTPBearer(auto_error=False),
        "/bearer-described": HTTPBearer(
            bearerFormat="JWT", scheme_name="MyBearer", description="A bearer token"
        ),
        "/bearer-403": HTTPBearer403(scheme_name="Bearer403"),
    }
    for path, scheme in schemes.items():
        def make_endpoint(scheme=scheme):
            def endpoint(
                creds: Annotated[HTTPAuthorizationCredentials | None, Depends(scheme)],
            ):
                if creds is None:
                    return {"credentials": None}
                return {"scheme": creds.scheme, "credentials": creds.credentials}

            return endpoint

        app.get(path)(make_endpoint())

    keys = {
        "/apikey": APIKeyHeader(name="X-API-Key"),
        "/apikey-noerror": APIKeyHeader(name="X-API-Key", auto_error=False, scheme_name="OptionalKey"),
        "/apikey-described": APIKeyHeader(
            name="X-Token", scheme_name="MyKey", description="An API key"
        ),
        "/apikey-403": APIKeyHeader403(name="X-API-Key", scheme_name="Key403"),
    }
    for path, scheme in keys.items():
        def make_key_endpoint(scheme=scheme):
            def endpoint(key: Annotated[str | None, Depends(scheme)]):
                return {"key": key}

            return endpoint

        app.get(path)(make_key_endpoint())

    return app


AUTH_VALUES: list[str | None] = [
    None,
    "",
    "Bearer",
    "Bearer ",
    "Bearer  ",
    "Bearer token",
    "bearer token",
    "BEARER token",
    "BeArEr token",
    "Bearer  token  ",
    "Bearer a b c",
    "Basic dXNlcjpwYXNz",
    "Token abc",
    "token",
    " Bearer token",
    "Bearer\ttoken",
    "Bearer é",  # sent as UTF-8 bytes by httpx? (see run(): latin-1 only)
]

KEY_VALUES: list[str | None] = [None, "", "abc", " abc ", "a b", "0"]


def run(client: TestClient, path: str, headers: dict[str, str]) -> dict[str, Any]:
    resp = client.get(path, headers=headers)
    out_headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        out_headers.append([k, v.decode("latin-1")])
    return {
        "path": path,
        "req_headers": headers,
        "status": resp.status_code,
        "headers": out_headers,
        "body": resp.content.decode("utf-8"),
    }


def main(out_path: str) -> None:
    import fastapi

    app = make()
    client = TestClient(app, raise_server_exceptions=False, follow_redirects=False)

    results: list[dict[str, Any]] = []
    for path in ("/bearer", "/bearer-noerror", "/bearer-described", "/bearer-403"):
        for value in AUTH_VALUES:
            if value is not None and any(ord(c) > 255 for c in value):
                continue
            if value == "Bearer é":
                continue  # a non-ASCII header value: out of scope here
            headers = {} if value is None else {"Authorization": value}
            results.append(run(client, path, headers))
    for path in ("/apikey", "/apikey-noerror", "/apikey-403"):
        for value in KEY_VALUES:
            headers = {} if value is None else {"X-API-Key": value}
            results.append(run(client, path, headers))
    for value in KEY_VALUES:
        headers = {} if value is None else {"X-Token": value}
        results.append(run(client, "/apikey-described", headers))
    # The wrong header name is a missing key.
    results.append(run(client, "/apikey", {"X-Token": "abc"}))
    # Authorization is not the API key header.
    results.append(run(client, "/apikey", {"Authorization": "Bearer abc"}))

    spec = app.openapi()
    schemes = {
        name: json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
        for name, obj in spec["components"]["securitySchemes"].items()
    }
    operations = {
        path: item["get"].get("security")
        for path, item in spec["paths"].items()
    }

    whitespace = [i for i in range(0x110000) if chr(i).isspace()]
    strip = [i for i in range(0x110000) if ("x" + chr(i)).strip() == "x"]
    param = []
    for case in PARAM_CASES:
        scheme, p = get_authorization_scheme_param(case)
        param.append({"in": case, "scheme": scheme, "param": p})

    doc = {
        "fastapi": fastapi.__version__,
        "strip_chars": strip,
        "isspace": whitespace,
        "scheme_param": param,
        "results": results,
        "schemes": schemes,
        "scheme_order": list(spec["components"]["securitySchemes"].keys()),
        "operations": operations,
    }
    data = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(results)} requests -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "security_golden.json.gz")
