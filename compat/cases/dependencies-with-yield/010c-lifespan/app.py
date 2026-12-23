"""tutorial010b's lifespan-scoped dependency, with an event log: the client is created once, when
the application starts (before the first request), shared by every request and used by a
request-scoped dependency of another endpoint; its closing happens at shutdown, after the last
request, and is not observable here.

GET /log answers the events recorded since the previous GET /log: "client:start" (once, at
startup), "request:start"/"request:exit" of a request-scoped dependency that uses the client,
"handler" and "send".
"""

from typing import Annotated

from fastapi import Depends, FastAPI

LOG: list[str] = []
CREATED: list[int] = []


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


class Client:
    def __init__(self, number: int):
        self.number = number


async def client():
    CREATED.append(1)
    LOG.append("client:start")
    try:
        yield Client(len(CREATED))
    finally:
        LOG.append("client:close")


ClientDep = Annotated[Client, Depends(client, scope="lifespan")]


async def per_request(c: ClientDep):
    LOG.append("request:start")
    try:
        yield f"request-of-client-{c.number}"
    finally:
        LOG.append("request:exit")


@app.get("/client")
async def read_client(c: ClientDep):
    LOG.append("handler")
    return {"client": c.number}


@app.get("/per-request")
async def read_per_request(r: Annotated[str, Depends(per_request)], c: ClientDep):
    LOG.append("handler")
    return {"request": r, "client": c.number}
