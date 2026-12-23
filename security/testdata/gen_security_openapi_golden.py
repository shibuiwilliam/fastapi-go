#!/usr/bin/env python3
"""Generate security/testdata/security_openapi_golden.json.gz: the whole openapi.json that
real FastAPI builds for apps that use security (P6-05).

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && PYTHONHASHSEED=0 uv run --frozen python -I ../../security/testdata/gen_security_openapi_golden.py ../../security/testdata/security_openapi_golden.json.gz

Every case is a small FastAPI 0.168.4 app; the shapes come from docs_src/security/*
(tutorial001, tutorial005's scopes, tutorial006) and tests/test_security_*.py,
test_top_level_security_scheme_in_openapi.py, test_webhooks_security.py. The script records
json.dumps(app.openapi()) with the separators and ensure_ascii of Starlette's JSONResponse (what
GET /openapi.json answers), so a byte comparison also checks the order of every key.

gen_security_golden.py compares the answers of the schemes and the parts of the document;
this file is for the document as a whole: security of every operation, the order of
components.securitySchemes, the scopes of nested dependencies, the dependencies of the app, of
a router and of a route, webhooks, and two schemes of one class in one app.

The Go test (openapi_golden_test.go) declares the same apps, by case name, with typed
handlers and compares App.OpenAPIJSON with the recorded bytes. Every route has one method.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import gzip
import io
import json
import sys
from typing import Annotated, Any

sys.dont_write_bytecode = True

from fastapi import APIRouter, Depends, FastAPI, Security  # noqa: E402
from fastapi.security import (  # noqa: E402
    APIKeyCookie,
    APIKeyHeader,
    APIKeyQuery,
    HTTPBasic,
    HTTPBasicCredentials,
    HTTPBearer,
    HTTPDigest,
    OAuth2,
    OAuth2AuthorizationCodeBearer,
    OAuth2PasswordBearer,
    OAuth2PasswordRequestForm,
    OpenIdConnect,
    SecurityScopes,
)
from pydantic import BaseModel  # noqa: E402


# ---- docs_src/security/tutorial001.py -----------------------------------------------


def tutorial001() -> FastAPI:
    oauth2_scheme = OAuth2PasswordBearer(tokenUrl="token")
    app = FastAPI()

    @app.get("/items/")
    async def read_items(token: Annotated[str, Depends(oauth2_scheme)]):
        return {"token": token}

    return app


# ---- docs_src/security/tutorial005.py: OAuth2 with scopes -----------------------------


class Token(BaseModel):
    access_token: str
    token_type: str


class User(BaseModel):
    username: str
    email: str | None = None
    full_name: str | None = None
    disabled: bool | None = None


def tutorial005_scopes() -> FastAPI:
    oauth2_scheme = OAuth2PasswordBearer(
        tokenUrl="token",
        scopes={"me": "Read information about the current user.", "items": "Read items."},
    )
    app = FastAPI()

    async def get_current_user(
        security_scopes: SecurityScopes, token: Annotated[str, Depends(oauth2_scheme)]
    ):
        return User(username=token)

    async def get_current_active_user(
        current_user: Annotated[User, Security(get_current_user, scopes=["me"])],
    ):
        return current_user

    @app.post("/token")
    async def login_for_access_token(
        form_data: Annotated[OAuth2PasswordRequestForm, Depends()],
    ) -> Token:
        return Token(access_token=form_data.username, token_type="bearer")

    @app.get("/users/me/")
    async def read_users_me(
        current_user: Annotated[User, Depends(get_current_active_user)],
    ) -> User:
        return current_user

    @app.get("/users/me/items/")
    async def read_own_items(
        current_user: Annotated[User, Security(get_current_active_user, scopes=["items"])],
    ):
        return [{"item_id": "Foo", "owner": current_user.username}]

    @app.get("/status/")
    async def read_system_status(current_user: Annotated[User, Depends(get_current_user)]):
        return {"status": "ok"}

    return app


# ---- docs_src/security/tutorial006.py: HTTP Basic -------------------------------------


def tutorial006() -> FastAPI:
    security = HTTPBasic()
    app = FastAPI()

    @app.get("/users/me")
    def read_current_user(credentials: Annotated[HTTPBasicCredentials, Depends(security)]):
        return {"username": credentials.username, "password": credentials.password}

    return app


# ---- every class in one app (tests/test_security_*.py) --------------------------------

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


def all_classes() -> FastAPI:
    app = FastAPI()
    schemes = {
        "/apikey-header": APIKeyHeader(name="X-API-Key"),
        "/apikey-query": APIKeyQuery(name="api_key", scheme_name="MyQuery", description="A query key"),
        "/apikey-cookie": APIKeyCookie(name="session", auto_error=False, scheme_name="OptionalCookie"),
        "/bearer": HTTPBearer(bearerFormat="JWT", description="A bearer token"),
        "/basic": HTTPBasic(realm="Simple", description="Basic auth"),
        "/digest": HTTPDigest(scheme_name="MyDigest"),
        "/oauth2": OAuth2(flows=ALL_FLOWS, description="All the flows"),
        "/oauth2-password": OAuth2PasswordBearer(
            tokenUrl="token", scopes={"me": "Read me"}, scheme_name="MyPWB"
        ),
        "/oauth2-code": OAuth2AuthorizationCodeBearer(
            authorizationUrl="https://example.com/auth",
            tokenUrl="https://example.com/token",
            refreshUrl="https://example.com/refresh",
            scopes={"x": "X"},
            auto_error=False,
            description="Auth code",
        ),
        "/oidc": OpenIdConnect(
            openIdConnectUrl="https://example.com/.well-known/openid-configuration",
            description="OIDC",
        ),
    }
    for path, scheme in schemes.items():
        name = path[1:].replace("-", "_")

        def make(scheme=scheme, name=name):
            def endpoint(creds: Annotated[Any, Depends(scheme)]):
                return {"ok": True}

            endpoint.__name__ = name
            return endpoint

        app.get(path)(make())
    return app


# ---- tests/test_security_oauth2_authorization_code_bearer_scopes_openapi.py ------------


def authcode_scopes() -> FastAPI:
    oauth2_scheme = OAuth2AuthorizationCodeBearer(
        authorizationUrl="authorize",
        tokenUrl="token",
        auto_error=True,
        scopes={"read": "Read access", "write": "Write access"},
    )

    async def get_token(token: Annotated[str, Depends(oauth2_scheme)]) -> str:
        return token

    app = FastAPI(dependencies=[Depends(get_token)])

    @app.get("/")
    async def root():
        return {"message": "Hello World"}

    @app.get(
        "/with-oauth2-scheme",
        dependencies=[Security(oauth2_scheme, scopes=["read", "write"])],
    )
    async def read_with_oauth2_scheme():
        return {"message": "Admin Access"}

    @app.get("/with-get-token", dependencies=[Security(get_token, scopes=["read", "write"])])
    async def read_with_get_token():
        return {"message": "Admin Access"}

    router = APIRouter(dependencies=[Security(oauth2_scheme, scopes=["read"])])

    @router.get("/items/")
    async def read_items(token: str | None = Depends(oauth2_scheme)):
        return {"token": token}

    @router.post("/items/")
    async def create_item(token: str | None = Security(oauth2_scheme, scopes=["read", "write"])):
        return {"token": token}

    app.include_router(router)
    return app


# ---- tests/test_top_level_security_scheme_in_openapi.py -------------------------------


def top_level() -> FastAPI:
    app = FastAPI()
    bearer_scheme = HTTPBearer()

    @app.get("/", dependencies=[Depends(bearer_scheme)])
    async def get_root():
        return {"message": "Hello, World!"}

    return app


# ---- tests/test_webhooks_security.py --------------------------------------------------


class Subscription(BaseModel):
    username: str
    monthly_fee: float


def webhooks() -> FastAPI:
    app = FastAPI()
    bearer_scheme = HTTPBearer()

    @app.webhooks.post("new-subscription")
    def new_subscription(body: Subscription, token: Annotated[str, Security(bearer_scheme)]):
        """When a user subscribes."""

    @app.get("/ping")
    def ping(token: Annotated[str, Security(bearer_scheme)]):
        return {}

    return app


# ---- two schemes of one class (P6-07) and the same scheme in several places ------------


def two_bearers() -> FastAPI:
    admin = HTTPBearer(scheme_name="Admin", bearerFormat="JWT")
    user = HTTPBearer(scheme_name="User")
    app = FastAPI()

    @app.get("/admin")
    def admin_area(creds: Annotated[Any, Security(admin)]):
        return {}

    @app.get("/user")
    def user_area(creds: Annotated[Any, Security(user)]):
        return {}

    @app.get("/both")
    def both(a: Annotated[Any, Security(admin)], u: Annotated[Any, Security(user)]):
        return {}

    @app.get("/public")
    def public():
        return {}

    return app


def bearer_and_digest() -> FastAPI:
    bearer = HTTPBearer()
    digest = HTTPDigest()
    app = FastAPI()

    @app.get("/b")
    def b(creds: Annotated[Any, Depends(bearer)]):
        return {}

    @app.get("/d")
    def d(creds: Annotated[Any, Depends(digest)]):
        return {}

    return app


# One scheme under three kinds of scopes, in the order FastAPI merges them: the app, the
# include_router call, the router, the route and the parameters.
def merged_scopes() -> FastAPI:
    scheme = OAuth2PasswordBearer(
        tokenUrl="token", scopes={"a": "A", "b": "B", "c": "C", "d": "D"}
    )
    other = APIKeyHeader(name="X-Other", scheme_name="Other")
    app = FastAPI(dependencies=[Security(scheme, scopes=["a"])])
    router = APIRouter(dependencies=[Security(other, scopes=["router"])])

    def child(token: Annotated[str, Security(scheme, scopes=["b"])]):
        return token

    @router.get("/x", dependencies=[Security(scheme, scopes=["c", "a"])])
    def x(t: Annotated[str, Security(child, scopes=["d"])]):
        return {}

    @router.get("/y")
    def y():
        return {}

    app.include_router(router, prefix="/r", dependencies=[Security(scheme, scopes=["b"])])

    @app.get("/z")
    def z(t: Annotated[str, Depends(child)]):
        return {}

    return app


cases = {
    "tutorial001": tutorial001,
    "tutorial005_scopes": tutorial005_scopes,
    "tutorial006": tutorial006,
    "all_classes": all_classes,
    "authcode_scopes": authcode_scopes,
    "top_level": top_level,
    "webhooks": webhooks,
    "two_bearers": two_bearers,
    "bearer_and_digest": bearer_and_digest,
    "merged_scopes": merged_scopes,
}


def dump(obj: Any) -> str:
    return json.dumps(obj, ensure_ascii=False, allow_nan=False, indent=None, separators=(",", ":"))


def main(out_path: str) -> None:
    import fastapi

    out = [{"name": name, "openapi": dump(fn().openapi())} for name, fn in cases.items()]
    data = dump({"fastapi": fastapi.__version__, "cases": out}).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(out)} cases -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "security_openapi_golden.json.gz")
