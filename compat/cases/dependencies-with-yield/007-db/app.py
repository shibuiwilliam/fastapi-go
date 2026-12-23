"""tutorial007 (get_db with try/finally) and tutorial010 (a context manager in the dependency),
completed with endpoints that show when the code after the yield runs.

The tutorial files have no app (DBSession is not defined), so this app declares one.
GET /log answers the events recorded since the previous GET /log: "<name>:open" and
"<name>:close" of a session, "handler" and "send" (the response starts).
"""

from typing import Annotated

from fastapi import Depends, FastAPI, HTTPException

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


class DBSession:
    def __init__(self, name: str):
        self.name = name
        LOG.append(f"{name}:open")

    def close(self):
        LOG.append(f"{self.name}:close")


async def get_db():  # tutorial007
    db = DBSession("db")
    try:
        yield db
    finally:
        db.close()


class MySuperContextManager:  # tutorial010
    def __init__(self):
        self.db = DBSession("cm")

    def __enter__(self):
        return self.db

    def __exit__(self, exc_type, exc_value, traceback):
        self.db.close()


async def get_db_cm():  # tutorial010
    with MySuperContextManager() as db:
        yield db


DB = Annotated[DBSession, Depends(get_db)]
CMDB = Annotated[DBSession, Depends(get_db_cm)]


@app.get("/items/")
async def read_items(db: DB):
    LOG.append("handler")
    return {"db": db.name}


@app.get("/context-manager/")
async def read_context_manager(db: CMDB):
    LOG.append("handler")
    return {"db": db.name}


@app.get("/items/{item_id}")
async def read_item(item_id: str, db: DB):
    LOG.append("handler")
    if item_id == "missing":
        raise HTTPException(status_code=404, detail="Item not found")
    return {"item_id": item_id, "db": db.name}


@app.get("/boom/")
async def boom(db: DB):
    LOG.append("handler")
    raise RuntimeError("boom")


@app.get("/validated/")
async def validated(db: DB, n: int):
    LOG.append("handler")
    return {"n": n}


@app.get("/twice/")
async def twice(a: DB, b: DB):
    LOG.append("handler")
    return {"same": a is b}


@app.get("/twice-nocache/")
async def twice_nocache(a: DB, b: Annotated[DBSession, Depends(get_db, use_cache=False)]):
    LOG.append("handler")
    return {"same": a is b}


@app.get("/both/")
async def both(db: DB, cm: CMDB):
    LOG.append("handler")
    return {"db": db.name, "cm": cm.name}
