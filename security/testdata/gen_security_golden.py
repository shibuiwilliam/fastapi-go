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

P6-02..04 add the rest of the schemes (APIKeyQuery / APIKeyCookie, HTTPBasic, HTTPDigest, OAuth2,
OAuth2PasswordBearer, OAuth2AuthorizationCodeBearer, OpenIdConnect), the OAuth2 password request
forms, the scopes that reach `security`, and a table of base64 Authorization values for HTTPBasic:
see make_more(), more_results() and openapi_pieces(). Requests of those are replayed as ASGI
calls (method, query string, raw header bytes, body), because Starlette's TestClient re-encodes
header values and normalizes the query string.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import Depends, FastAPI, HTTPException, Security  # noqa: E402
from fastapi.security import (  # noqa: E402
    APIKeyCookie,
    APIKeyHeader,
    APIKeyQuery,
    HTTPAuthorizationCredentials,
    HTTPBasic,
    HTTPBasicCredentials,
    HTTPBearer,
    HTTPDigest,
    OAuth2,
    OAuth2AuthorizationCodeBearer,
    OAuth2PasswordBearer,
    OAuth2PasswordRequestForm,
    OAuth2PasswordRequestFormStrict,
    OpenIdConnect,
    SecurityScopes,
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

    make_more(app)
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

# Header values that are not ASCII. httpx cannot encode them from str, so they are sent
# as bytes; Starlette decodes every header value as latin-1 (so U+00A0 is stripped by
# get_authorization_scheme_param, and UTF-8 text arrives as mojibake).
RAW_AUTH: list[bytes] = [
    b"Bearer tok\xa0",
    b"Bearer \xa0tok",
    b"Bearer\xa0tok",
    b"\xa0Bearer tok",
    b"Bearer \xe9",
    b"Bearer \xc3\xa9",
    "Bearer 日本語".encode(),
    b"Bearer \xa0",
    b"Bearer \x85tok\x85",
]
RAW_KEY: list[bytes] = [b"\xc3\xa9", b"\xe9", b"\xa0", b" \xa0x\xa0 "]


# ---------------------------------------------------------------------------------------------
# P6-02..P6-04: the other schemes
# ---------------------------------------------------------------------------------------------

PASSWORD_SCOPES = {"read:users": "Read the users", "write:users": "Create users"}
ALL_FLOWS = {
    "implicit": {
        "authorizationUrl": "https://example.com/auth",
        "refreshUrl": "https://example.com/refresh",
        "scopes": {"a": "A"},
    },
    "password": {"tokenUrl": "token", "scopes": PASSWORD_SCOPES},
    "clientCredentials": {"tokenUrl": "https://example.com/cc", "scopes": {}},
    "authorizationCode": {
        "authorizationUrl": "https://example.com/auth",
        "tokenUrl": "https://example.com/token",
        "scopes": {"b": "B", "a": "A"},
    },
}


class HTTPBasic403(HTTPBasic):
    def make_not_authenticated_error(self) -> HTTPException:
        return HTTPException(status_code=403, detail="Not authenticated")


class OAuth2PasswordBearer403(OAuth2PasswordBearer):
    def make_not_authenticated_error(self) -> HTTPException:
        return HTTPException(status_code=403, detail="Not authenticated")


def make_more(app: FastAPI) -> None:
    """Add the endpoints of the remaining schemes. Every scheme has its own scheme_name unless
    it is the only one of its class, because components.securitySchemes is keyed by name."""
    # kind "str": the scheme gives a str (or None); the endpoint answers {"value": ...}.
    # normalize: auto_error=False endpoints answer None for "" because the Go zero value
    # cannot tell the two apart.
    str_schemes = {
        "/apikey-query": (APIKeyQuery(name="api_key"), False),
        "/apikey-query-noerror": (
            APIKeyQuery(name="api_key", auto_error=False, scheme_name="OptionalQuery"),
            True,
        ),
        "/apikey-query-described": (
            APIKeyQuery(name="token", scheme_name="MyQuery", description="A query key"),
            False,
        ),
        "/apikey-cookie": (APIKeyCookie(name="session"), False),
        "/apikey-cookie-noerror": (
            APIKeyCookie(name="session", auto_error=False, scheme_name="OptionalCookie"),
            True,
        ),
        "/apikey-cookie-described": (
            APIKeyCookie(name="sid", scheme_name="MyCookie", description="A session"),
            False,
        ),
        "/oauth2": (
            OAuth2(flows={"password": {"tokenUrl": "token", "scopes": PASSWORD_SCOPES}}),
            False,
        ),
        "/oauth2-noerror": (
            OAuth2(
                flows=ALL_FLOWS,
                auto_error=False,
                scheme_name="OptionalOAuth2",
                description="All the flows",
            ),
            True,
        ),
        "/oauth2-noflows": (OAuth2(scheme_name="NoFlows"), False),
        "/pwbearer": (OAuth2PasswordBearer(tokenUrl="token"), False),
        "/pwbearer-noerror": (
            OAuth2PasswordBearer(tokenUrl="token", auto_error=False, scheme_name="OptionalPWB"),
            True,
        ),
        "/pwbearer-described": (
            OAuth2PasswordBearer(
                tokenUrl="https://example.com/token",
                refreshUrl="https://example.com/refresh",
                scopes={"me": "Read me", "items": "Read items"},
                description="The password flow",
                scheme_name="MyPWB",
            ),
            False,
        ),
        "/pwbearer-403": (
            OAuth2PasswordBearer403(tokenUrl="token", scheme_name="PWB403"),
            False,
        ),
        "/acbearer": (
            OAuth2AuthorizationCodeBearer(
                authorizationUrl="https://example.com/auth", tokenUrl="https://example.com/token"
            ),
            False,
        ),
        "/acbearer-noerror": (
            OAuth2AuthorizationCodeBearer(
                authorizationUrl="https://example.com/auth",
                tokenUrl="https://example.com/token",
                refreshUrl="https://example.com/refresh",
                scopes={"x": "X"},
                auto_error=False,
                scheme_name="OptionalACB",
                description="Auth code",
            ),
            True,
        ),
        "/oidc": (
            OpenIdConnect(openIdConnectUrl="https://example.com/.well-known/openid-configuration"),
            False,
        ),
        "/oidc-noerror": (
            OpenIdConnect(
                openIdConnectUrl="https://example.com/.well-known/openid-configuration",
                auto_error=False,
                scheme_name="OptionalOIDC",
                description="OIDC",
            ),
            True,
        ),
    }
    for path, (scheme, normalize) in str_schemes.items():
        def make_endpoint(scheme=scheme, normalize=normalize):
            def endpoint(value: Annotated[str | None, Depends(scheme)]):
                return {"value": (value or None) if normalize else value}

            return endpoint

        app.get(path)(make_endpoint())

    # kind "basic": {"basic": {"username", "password"}} or {"basic": None}.
    basics = {
        "/basic": HTTPBasic(),
        "/basic-realm": HTTPBasic(realm="Simple", scheme_name="BasicRealm"),
        "/basic-noerror": HTTPBasic(auto_error=False, scheme_name="OptionalBasic"),
        "/basic-described": HTTPBasic(
            realm="my realm", scheme_name="MyBasic", description="Basic auth"
        ),
        "/basic-403": HTTPBasic403(scheme_name="Basic403"),
    }
    for path, scheme in basics.items():
        def make_basic(scheme=scheme):
            def endpoint(creds: Annotated[HTTPBasicCredentials | None, Depends(scheme)]):
                if creds is None:
                    return {"basic": None}
                return {"basic": {"username": creds.username, "password": creds.password}}

            return endpoint

        app.get(path)(make_basic())

    # kind "creds": the HTTPDigest endpoints answer like the HTTPBearer ones.
    digests = {
        "/digest": HTTPDigest(),
        "/digest-noerror": HTTPDigest(auto_error=False, scheme_name="OptionalDigest"),
        "/digest-described": HTTPDigest(scheme_name="MyDigest", description="Digest auth"),
    }
    for path, scheme in digests.items():
        def make_digest(scheme=scheme):
            def endpoint(creds: Annotated[HTTPAuthorizationCredentials | None, Depends(scheme)]):
                if creds is None:
                    return {"credentials": None}
                return {"scheme": creds.scheme, "credentials": creds.credentials}

            return endpoint

        app.get(path)(make_digest())

    # The OAuth2 password request forms (class dependencies, as the tutorial uses them).
    def form_dict(form):
        return {
            "grant_type": form.grant_type,
            "username": form.username,
            "password": form.password,
            "scopes": form.scopes,
            "client_id": form.client_id,
            "client_secret": form.client_secret,
        }

    @app.post("/login")
    def login(form: Annotated[OAuth2PasswordRequestForm, Depends()]):
        return form_dict(form)

    @app.post("/login-strict")
    def login_strict(form: Annotated[OAuth2PasswordRequestFormStrict, Depends()]):
        return form_dict(form)

    # Scopes: the OAuth2 scopes that reach the operation's security, and SecurityScopes.
    scoped = OAuth2PasswordBearer(
        tokenUrl="token",
        scopes={"me": "Read information about the current user.", "items": "Read items."},
        scheme_name="Scoped",
    )

    def get_user(sec: SecurityScopes, token: Annotated[str, Security(scoped, scopes=["me"])]):
        return {"scopes": sec.scopes, "scope_str": sec.scope_str, "token": token}

    @app.get("/scoped")
    def scoped_endpoint(user: Annotated[dict, Security(get_user, scopes=["items"])]):
        return user

    @app.get("/scoped-direct")
    def scoped_direct(
        token: Annotated[str, Security(scoped, scopes=["me", "items", "me"])],
    ):
        return {"value": token}


# Where an endpoint takes its input, by path: which header, query parameter or cookie.
AUTH_STR_PATHS = [
    "/pwbearer", "/pwbearer-noerror", "/pwbearer-described", "/pwbearer-403",
    "/acbearer", "/acbearer-noerror",
    "/oauth2", "/oauth2-noerror", "/oauth2-noflows",
    "/oidc", "/oidc-noerror",
    "/scoped-direct",
]
AUTH_STR_VALUES: list[str | None] = AUTH_VALUES + [
    "Bearer\tx",
    "bearer",
    "Bearer   ",
    "Bearer a\tb",
    "BEARER  tok  ",
    "Bearer tok",
]
RAW_AUTH_STR: list[bytes] = RAW_AUTH + [b"BEARER \xa0\xa0", b"Bearer\xa0"]

DIGEST_VALUES: list[str | None] = [
    None, "", "Digest", "Digest ", "Digest  ", "Digest secret", "digest secret", "DIGEST secret",
    "Digest username=\"u\", realm=\"r\", nonce=\"n\"", "Digest  a  ", " Digest x",
    "Bearer secret", "Basic dXNlcjpwYXNz", "Digestx secret", "Digest\tsecret", "Digeſt x",
]

BASIC_VALUES: list[str | None] = [
    None, "", "Basic", "Basic ", "Basic  ", "basic dXNlcjpwYXNz", "Basic dXNlcjpwYXNz",
    "BASIC dXNlcjpwYXNz", "BaSiC dXNlcjpwYXNz", "Basic  dXNlcjpwYXNz  ", "Basic\tdXNlcjpwYXNz",
    " Basic dXNlcjpwYXNz", "Bearer dXNlcjpwYXNz", "Digest dXNlcjpwYXNz", "dXNlcjpwYXNz",
    "Basic dXNlcjpwYXNz=", "Basic dXNlcjpwYXNz==", "Basic dXNlcjpwYXNz\n",
    "Basic dXNlcjpwYXNz extra", "Basic user:pass", "Basic !!!!", "Basic ====", "Basic =",
    "Basic dXNlcjo=",          # "user:"
    "Basic OnBhc3M=",          # ":pass"
    "Basic Og==",              # ":"
    "Basic dXNlcg==",          # "user" (no colon)
    "Basic YTpiOmM=",          # "a:b:c"
    "Basic dXNlcjpwYTpzcw==",  # "user:pa:ss"
    "Basic dXNlcjpwYXNz\x7f",
    "Basıc dXNlcjpwYXNz", "BASIC İ x", "Baſic dXNlcjpwYXNz",
    "Basic " + "44Om44O844K2OnB3",   # utf-8 "ユーザ:pw" -> not ASCII
    "Basic w6k6cA==",                # utf-8 "é:p"
    "Basic 6TpwYXNz",                # latin-1 "é:pass"
    "Basic am9objpzZWNyZXQ=",
    "Basic YQ==", "Basic YQ=", "Basic YQ", "Basic Y", "Basic YWJj=", "Basic YW Jj",
    "Basic YQ==YQ==", "Basic Y=Q=", "Basic YQ===", "Basic YQ==junk", "Basic =YQ==",
    "Basic YQ=a", "Basic YQ= =", "Basic YQ-_", "Basic @@@@", "Basic YWJjZA", "Basic YWJjZGU=",
    "Basic Zm9vOmJhcg", "Basic Zm9vOmJhcg=", "Basic Zm9vOmJhcg==", "Basic Zm9vOmJhcg===",
    "Basic Zm9v\r\nOmJhcg==", "Basic Zm9v OmJhcg==", "Basic Zm9v*OmJhcg==", "Basic Zm9v-OmJhcg==",
    "Basic Zm9v_OmJhcg==", "Basic Zm9vOmJhcg==\x00", "Basic \x00Zm9vOmJhcg==",
    "Basic dGVzdDp0ZXN0 ", "Basic  dGVzdDp0ZXN0",
    "Basic MTIzOjQ1Ng==", "Basic OjpjOg==",
]
RAW_BASIC: list[bytes] = [
    b"Basic \xe9", b"Basic dXNl\xa0cjpwYXNz", b"Basic\xa0dXNlcjpwYXNz", b"Basic dXNlcjpwYXNz\xa0",
    b"Basic \xa0dXNlcjpwYXNz", b"\xa0Basic dXNlcjpwYXNz", b"Basic dXNlcjpwYXNz\xc3\xa9",
    b"Basic dXNlcjpw\xffYXNz", b"Basic\xa0", b"Basic \x1cdXNlcjpwYXNz\x1f",
]


# (alphabet, longest string): a pad, a character that is not in the alphabet and two data
# characters reach every branch of binascii.a2b_base64's non-strict mode; the second table has
# no skipped character but is long enough for two groups with pads between them.
B64_TABLES = [("AQ=*", 7), ("AQ=", 10)]


def b64_table(alphabet: str, max_len: int) -> dict[str, Any]:
    """b64decode of every string over the alphabet up to max_len characters (by length, then
    in the order of the alphabet): the bytes as hex, or "-" when it raises."""
    import itertools
    from base64 import b64decode

    out: list[str] = []
    for n in range(max_len + 1):
        for chars in itertools.product(alphabet, repeat=n):
            try:
                out.append(b64decode("".join(chars)).hex())
            except Exception:
                out.append("-")
    return {"alphabet": alphabet, "max_len": max_len, "out": out}


def basic_fuzz_values(n: int) -> list[str]:
    """Seeded mutations of base64 values: the cases that make Python's lenient b64decode differ
    from a strict decoder."""
    import base64
    import random

    rng = random.Random(20240601)
    alphabet = b"abcxyz019:: !-_~\x7f\x80\xff"
    out: list[str] = []
    for _ in range(n):
        raw = bytes(rng.choice(alphabet) for _ in range(rng.randrange(0, 12)))
        text = base64.b64encode(raw).decode()
        for _ in range(rng.randrange(0, 4)):
            op = rng.randrange(8)
            pos = rng.randrange(0, len(text) + 1)
            if op == 0:
                text = text.rstrip("=")
            elif op == 1:
                text = text + "=" * rng.randrange(1, 4)
            elif op == 2:
                text = text[:pos] + rng.choice(" \t\n\r") + text[pos:]
            elif op == 3:
                text = text[:pos] + rng.choice("-_*!@.") + text[pos:]
            elif op == 4:
                text = text[:pos] + "=" + text[pos:]
            elif op == 5 and text:
                text = text[: max(pos - 1, 0)] + text[pos:]
            elif op == 6:
                text = text[:pos] + rng.choice("AQgw0/+") + text[pos:]
            else:
                text = text[:pos] + text[pos:][::-1]
        out.append("Basic " + text)
    return out


KEY_QUERIES = [
    "", "api_key=abc", "api_key=", "api_key", "api_key=a&api_key=b", "api_key=a&api_key=",
    "api_key=&api_key=b", "api_key=a%20b", "api_key=a+b", "API_KEY=abc", "other=1",
    "api_key=%E3%81%82", "api_key=%FF", "api_key=a;b", "%61pi_key=x", "api_key=%00",
    "api_key=0", "api_key=abc&other=1", "other=1&api_key=abc", "api_key==", "api_key=a=b",
    "token=abc", "api_key=%20", "&&api_key=x&&", "api_key=abc#frag",
]
TOKEN_QUERIES = ["token=abc", "token=", "api_key=abc"]

KEY_COOKIES: list[bytes | None] = [
    None, b"", b"session=abc", b"session=", b"session", b"session=a=b", b'session="q"',
    b'session="a b"', b"x=1; session=abc", b"session=abc; session=def", b"Session=abc",
    b"session = abc", b" session=abc ", b"session=abc;", b"session=a%20b", b'session="a\\"b"',
    b"session=\\101", b"other=1", b"session=a; session=", b"session==", b";session=abc",
    b"session=\xe9", b"a=b;;session=x", b"session=a,b", b"session=a b", b'session="unterminated',
    b"session=0", b"sess=abc; session=ok", b"session=abc;session=def", b'session=""',
    b"session=\xc3\xa9", b'session="\\042"',
]
SID_COOKIES: list[bytes | None] = [None, b"sid=abc", b"sid=", b"session=abc"]

FORM_CASES: list[dict[str, Any]] = [
    {"body": b""},
    {"body": b"", "ct": "application/x-www-form-urlencoded"},
    {"body": b"{}", "ct": "application/json"},
    {"body": b'{"username":"u","password":"p"}', "ct": "application/json"},
    {"body": b"username=johndoe"},
    {"body": b"password=secret"},
    {"body": b"username=johndoe&password=secret"},
    {"body": b"username=johndoe&password=secret&grant_type=password"},
    {"body": b"username=johndoe&password=secret&grant_type=Password"},
    {"body": b"username=johndoe&password=secret&grant_type=passwordx"},
    {"body": b"username=johndoe&password=secret&grant_type=xpassword"},
    {"body": b"username=johndoe&password=secret&grant_type=incorrect"},
    {"body": b"username=johndoe&password=secret&grant_type=password%0A"},
    {"body": b"username=johndoe&password=secret&grant_type=%0Apassword"},
    {"body": b"username=johndoe&password=secret&grant_type="},
    {"body": b"username=johndoe&password=secret&grant_type=password&grant_type=other"},
    {"body": b"username=johndoe&password=secret&grant_type=other&grant_type=password"},
    {"body": b"username=johndoe&password=secret&grant_type=password&scope=me+items"},
    {"body": b"username=johndoe&password=secret&grant_type=password&scope=%20me%20%20items%09read%20"},
    {"body": b"username=johndoe&password=secret&grant_type=password&scope="},
    {"body": b"username=johndoe&password=secret&grant_type=password&scope=+"},
    {"body": b"username=johndoe&password=secret&grant_type=password&scope=a%C2%A0b%E3%80%80c"},
    {"body": b"username=johndoe&password=secret&grant_type=password&client_id=cid&client_secret=cs"},
    {"body": b"username=johndoe&password=secret&grant_type=password&client_id=&client_secret="},
    {"body": b"username=&password=secret&grant_type=password"},
    {"body": b"username=johndoe&password=&grant_type=password"},
    {"body": b"username=a&username=b&password=p1&password=p2&grant_type=password"},
    {"body": b"username=%E3%81%82&password=%E3%81%84&grant_type=password"},
    {"body": b"username=a+b&password=c%3Dd&grant_type=password"},
    {"body": b"username=u&password=p&grant_type=password&extra=1"},
    {"body": b"username=u&password=p&Grant_Type=password"},
    {"body": b"username=u&password=p&grant_type=password&scope=a&scope=b"},
    {"body": b"grant_type=password"},
    {"body": b"grant_type=incorrect"},
    {"body": b"grant_type=password&username=u"},
    {
        "body": (
            b"--B\r\nContent-Disposition: form-data; name=\"username\"\r\n\r\njohndoe\r\n"
            b"--B\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\nsecret\r\n"
            b"--B\r\nContent-Disposition: form-data; name=\"grant_type\"\r\n\r\npassword\r\n"
            b"--B--\r\n"
        ),
        "ct": "multipart/form-data; boundary=B",
    },
    {
        "body": (
            b"--B\r\nContent-Disposition: form-data; name=\"username\"\r\n\r\njohndoe\r\n"
            b"--B--\r\n"
        ),
        "ct": "multipart/form-data; boundary=B",
    },
    {"body": b"username=u&password=p", "ct": "text/plain"},
]

SCOPED_AUTH = [None, "Bearer tok", "Bearer", "Basic x", "bearer  t "]


def call(app: FastAPI, method: str, path: str, query: str, headers: list[tuple[str, bytes]], body: bytes = b"") -> dict[str, Any]:
    """Call the ASGI app with the request as a server such as uvicorn would pass it."""
    import asyncio

    scope = {
        "type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": method,
        "scheme": "http", "path": path, "raw_path": path.encode(), "root_path": "",
        "query_string": query.encode(), "server": ("testserver", 80),
        "client": ("testclient", 50000),
        "headers": [(k.lower().encode(), v) for k, v in headers],
    }
    sent: list[dict[str, Any]] = []
    messages = [{"type": "http.request", "body": body, "more_body": False}]

    async def receive():
        if messages:
            return messages.pop(0)
        return {"type": "http.disconnect"}

    async def send(message):
        sent.append(message)

    asyncio.run(app(scope, receive, send))
    start = next(m for m in sent if m["type"] == "http.response.start")
    out_body = b"".join(m.get("body", b"") for m in sent if m["type"] == "http.response.body")
    shown = {k: v.decode("latin-1") for k, v in headers}
    rec = record(path, shown, True, start["status"], start["headers"], out_body)
    rec["method"] = method
    rec["query"] = query
    if body:
        rec["body_b64"] = __import__("base64").b64encode(body).decode()
    return rec


def more_results(app: FastAPI) -> list[dict[str, Any]]:
    results: list[dict[str, Any]] = []

    def auth(path: str, value: str | bytes | None) -> None:
        headers: list[tuple[str, bytes]] = []
        if value is not None:
            headers = [("Authorization", value if isinstance(value, bytes) else value.encode("latin-1"))]
        results.append(call(app, "GET", path, "", headers))

    for path in AUTH_STR_PATHS:
        for value in AUTH_STR_VALUES:
            if value is not None and any(ord(c) > 255 for c in value):
                continue
            if value == "Bearer é":
                continue
            auth(path, value)
        for raw in RAW_AUTH_STR:
            auth(path, raw)
    for path in ("/digest", "/digest-noerror", "/digest-described"):
        for value in DIGEST_VALUES:
            if value is not None and any(ord(c) > 255 for c in value):
                continue
            auth(path, value)
    for path in ("/basic", "/basic-realm", "/basic-noerror", "/basic-described", "/basic-403"):
        for value in BASIC_VALUES:
            if value is not None and any(ord(c) > 255 for c in value):
                continue
            auth(path, value)
    for path in ("/basic", "/basic-noerror"):
        for raw in RAW_BASIC:
            auth(path, raw)
        for value in basic_fuzz_values(300):
            auth(path, value)
    # The Authorization header of the other schemes is not an API key, and vice versa.
    auth("/apikey-query", "Bearer abc")

    for path in ("/apikey-query", "/apikey-query-noerror"):
        for q in KEY_QUERIES:
            results.append(call(app, "GET", path, q, []))
    for q in TOKEN_QUERIES:
        results.append(call(app, "GET", "/apikey-query-described", q, []))
    for path in ("/apikey-cookie", "/apikey-cookie-noerror"):
        for c in KEY_COOKIES:
            results.append(call(app, "GET", path, "", [] if c is None else [("Cookie", c)]))
    for c in SID_COOKIES:
        results.append(call(app, "GET", "/apikey-cookie-described", "", [] if c is None else [("Cookie", c)]))
    # A cookie is not a header and a header is not a cookie.
    results.append(call(app, "GET", "/apikey-cookie", "", [("session", b"abc")]))
    results.append(call(app, "GET", "/apikey-query", "", [("api_key", b"abc")]))
    results.append(call(app, "GET", "/apikey-cookie", "session=abc", []))

    for path in ("/login", "/login-strict"):
        for case in FORM_CASES:
            ct = case.get("ct", "application/x-www-form-urlencoded") if case["body"] else case.get("ct")
            headers = [] if ct is None else [("Content-Type", ct.encode())]
            results.append(call(app, "POST", path, "", headers, case["body"]))
        # A GET is a 405.
        results.append(call(app, "GET", path, "", []))

    for value in SCOPED_AUTH:
        for path in ("/scoped", "/scoped-direct"):
            auth(path, value)
    return results


def openapi_pieces(spec: dict[str, Any]) -> dict[str, str]:
    """Parts of the OpenAPI document as compact JSON text (member order included)."""
    def js(v: Any) -> str:
        return json.dumps(v, ensure_ascii=False, separators=(",", ":"))

    out: dict[str, str] = {}
    for path in ("/login", "/login-strict"):
        post = spec["paths"][path]["post"]
        out[f"{path}.requestBody"] = js(post["requestBody"])
        out[f"{path}.responses"] = js(post["responses"])
        out[f"{path}.operationId"] = js(post["operationId"])
    for name, schema in spec["components"]["schemas"].items():
        if name.startswith("Body_"):
            out[f"schemas.{name}"] = js(schema)
    return out



def record(path, shown, raw, status, raw_headers, body):
    out_headers = []
    for k, v in raw_headers:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        out_headers.append([k, v.decode("latin-1")])
    return {
        "path": path,
        "req_headers": shown,
        "raw": raw,
        "status": status,
        "headers": out_headers,
        "body": body.decode("utf-8"),
    }


def run(client: TestClient, path: str, headers: dict[str, str]) -> dict[str, Any]:
    resp = client.get(path, headers=headers)
    return record(path, headers, False, resp.status_code, resp.headers.raw, resp.content)


def run_raw(app: FastAPI, path: str, headers: dict[str, bytes]) -> dict[str, Any]:
    """Call the ASGI app with the header bytes as a server such as uvicorn would pass
    them. Starlette's TestClient cannot be used: it re-encodes every header value as
    UTF-8 (so a byte 0xA0 would arrive as 0xC2 0xA0)."""
    import asyncio

    scope = {
        "type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": "GET",
        "scheme": "http", "path": path, "raw_path": path.encode(), "root_path": "",
        "query_string": b"", "server": ("testserver", 80), "client": ("testclient", 50000),
        "headers": [(k.lower().encode(), v) for k, v in headers.items()],
    }
    sent: list[dict[str, Any]] = []

    async def receive():
        return {"type": "http.request", "body": b"", "more_body": False}

    async def send(message):
        sent.append(message)

    asyncio.run(app(scope, receive, send))
    start = next(m for m in sent if m["type"] == "http.response.start")
    body = b"".join(m.get("body", b"") for m in sent if m["type"] == "http.response.body")
    shown = {k: v.decode("latin-1") for k, v in headers.items()}
    return record(path, shown, True, start["status"], start["headers"], body)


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
    for raw_value in RAW_AUTH:
        for path in ("/bearer", "/bearer-noerror"):
            results.append(run_raw(app, path, {"Authorization": raw_value}))
    for raw_value in RAW_KEY:
        results.append(run_raw(app, "/apikey", {"X-API-Key": raw_value}))
    # The wrong header name is a missing key.
    results.append(run(client, "/apikey", {"X-Token": "abc"}))
    # Authorization is not the API key header.
    results.append(run(client, "/apikey", {"Authorization": "Bearer abc"}))

    results.extend(more_results(app))

    spec = app.openapi()
    schemes = {
        name: json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
        for name, obj in spec["components"]["securitySchemes"].items()
    }
    operations = {
        path: (item.get("get") or item["post"]).get("security")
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
        "openapi_pieces": openapi_pieces(spec),
        "b64": [b64_table(a, n) for a, n in B64_TABLES],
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
