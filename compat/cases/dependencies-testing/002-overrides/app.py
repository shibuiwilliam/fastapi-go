"""app.dependency_overrides beyond the tutorial's single override (dependency_testing/tutorial001):
an override with other parameters than the original (validated instead of them, while OpenAPI
still documents the original's), an override of a dependency with a header, of one with yield,
of a sub-dependency (its parent is not overridden) and of a dependency in dependencies=[...].

GET /log answers the events recorded since the previous GET /log ("db:open", "db:close",
"fake-db:open", "fake-db:close", "handler", "send").
"""

from typing import Annotated

from fastapi import Depends, FastAPI, Header, HTTPException

LOG: list[str] = []


class LoggingApp(FastAPI):
    async def __call__(self, scope, receive, send):
        async def logged_send(message):
            if message["type"] == "http.response.start" and scope.get("path") != "/log":
                LOG.append("send")
            await send(message)

        await super().__call__(scope, receive, logged_send)


app = LoggingApp()


@app.get("/log", include_in_schema=False)
def read_log():
    events = list(LOG)
    LOG.clear()
    return events


async def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100):
    return {"q": q, "skip": skip, "limit": limit}


async def override_common(page: int = 1):
    return {"q": "overridden", "skip": (page - 1) * 10, "limit": 10}


async def current_user(token: Annotated[str, Header()]):
    return f"user:{token}"


def fake_user():
    return "fake-user"


def get_db():
    LOG.append("db:open")
    try:
        yield "real-db"
    finally:
        LOG.append("db:close")


def fake_db():
    LOG.append("fake-db:open")
    try:
        yield "fake-db"
    finally:
        LOG.append("fake-db:close")


async def child(x: int = 1):
    return x


async def parent(c: Annotated[int, Depends(child)]):
    return c * 10


async def override_child(y: int = 2):
    return y * 100


async def verify(x_key: Annotated[str, Header()]):
    if x_key != "fake-super-secret-key":
        raise HTTPException(status_code=400, detail="X-Key header invalid")


async def allow():
    return None


@app.get("/items/")
async def read_items(commons: Annotated[dict, Depends(common_parameters)]):
    return commons


@app.get("/me")
async def read_me(user: Annotated[str, Depends(current_user)]):
    return {"user": user}


@app.get("/db")
async def read_db(db: Annotated[str, Depends(get_db)]):
    LOG.append("handler")
    return {"db": db}


@app.get("/chain")
async def read_chain(p: Annotated[int, Depends(parent)]):
    return {"p": p}


@app.get("/guarded", dependencies=[Depends(verify)])
async def read_guarded():
    return {"ok": True}


app.dependency_overrides[common_parameters] = override_common
app.dependency_overrides[current_user] = fake_user
app.dependency_overrides[get_db] = fake_db
app.dependency_overrides[child] = override_child
app.dependency_overrides[verify] = allow
