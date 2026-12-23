"""tutorial008: dependency_a, dependency_b(dep_a) and dependency_c(dep_b), each with a yield,
logging when it starts and how it exits ("ok" or "error": the request raised), plus endpoints
that share, repeat or fail them.

GET /log answers the events recorded since the previous GET /log.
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


def logged(name: str, value: str):
    """The body of a dependency with yield: start, yield, and an exit that records how it ended."""
    LOG.append(f"{name}:start")
    try:
        yield value
    except BaseException:
        LOG.append(f"{name}:exit(error)")
        raise
    else:
        LOG.append(f"{name}:exit(ok)")


async def dependency_a():
    for v in logged("A", "A"):
        yield v


async def dependency_b(dep_a: Annotated[str, Depends(dependency_a)]):
    for v in logged("B", dep_a + "B"):
        yield v


async def dependency_c(dep_b: Annotated[str, Depends(dependency_b)]):
    for v in logged("C", dep_b + "C"):
        yield v


async def failing_b(dep_a: Annotated[str, Depends(dependency_a)]):
    LOG.append("failing_b:start")
    raise HTTPException(status_code=403, detail="failing_b")
    yield  # pragma: no cover


def plain():
    LOG.append("plain")
    return "plain"


@app.get("/chain")
async def read_chain(c: Annotated[str, Depends(dependency_c)]):
    LOG.append("handler")
    return {"c": c}


@app.get("/chain/error")
async def read_chain_error(c: Annotated[str, Depends(dependency_c)]):
    LOG.append("handler")
    raise HTTPException(status_code=418, detail="I'm a teapot")


@app.get("/chain/shared")
async def read_chain_shared(c: Annotated[str, Depends(dependency_c)], b: Annotated[str, Depends(dependency_b)]):
    LOG.append("handler")
    return {"c": c, "b": b}


@app.get("/chain/shared-reversed")
async def read_chain_shared_reversed(b: Annotated[str, Depends(dependency_b)], c: Annotated[str, Depends(dependency_c)]):
    LOG.append("handler")
    return {"b": b, "c": c}


@app.get("/chain/nocache")
async def read_chain_nocache(
    c: Annotated[str, Depends(dependency_c)],
    b: Annotated[str, Depends(dependency_b, use_cache=False)],
):
    LOG.append("handler")
    return {"c": c, "b": b}


@app.get("/chain/fails-before-yield")
async def read_chain_fails(b: Annotated[str, Depends(failing_b)]):
    LOG.append("handler")
    return {"b": b}


@app.get("/chain/invalid")
async def read_chain_invalid(c: Annotated[str, Depends(dependency_c)], n: int):
    LOG.append("handler")
    return {"c": c, "n": n}


@app.get("/chain/plain")
async def read_chain_plain(c: Annotated[str, Depends(dependency_c)], p: Annotated[str, Depends(plain)]):
    LOG.append("handler")
    return {"c": c, "p": p}
