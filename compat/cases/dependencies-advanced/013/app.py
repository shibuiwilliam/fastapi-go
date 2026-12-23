"""docs_src/dependencies/tutorial013.py without SQLModel and PostgreSQL: a fake Session that
logs when it is opened, read and closed replaces sqlmodel.Session, and the stream does not sleep.

The session is closed by the exit code of get_session, after the streaming response finished (tutorial013).
GET /log answers the events recorded since the previous GET /log: "session:open", "session:get(<id>)",
"session:close", "handler", "send" (the response starts) and "chunk:<c>".
"""

from typing import Annotated

from fastapi import Depends, FastAPI, HTTPException
from fastapi.responses import StreamingResponse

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


USERS = {1: "Rick", 2: "Morty"}


class Session:
    """Stands in for sqlmodel.Session: used as a context manager, close() is idempotent."""

    def __init__(self):
        self.closed = False
        LOG.append("session:open")

    def get(self, user_id: int):
        LOG.append(f"session:get({user_id})")
        return USERS.get(user_id)

    def close(self):
        if not self.closed:
            self.closed = True
            LOG.append("session:close")

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()


def get_session():
    with Session() as session:
        yield session


def get_user(user_id: int, session: Annotated[Session, Depends(get_session)]):
    user = session.get(user_id)
    if not user:
        raise HTTPException(status_code=403, detail="Not authorized")



def generate_stream(query: str):
    for ch in query:
        LOG.append(f"chunk:{ch}")
        yield ch


@app.get("/generate", dependencies=[Depends(get_user)])
def generate(query: str):
    LOG.append("handler")
    return StreamingResponse(content=generate_stream(query))
