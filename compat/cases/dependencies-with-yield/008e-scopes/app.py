"""tutorial008e: get_username with scope="function" (the code after the yield runs before the
response is sent) and the default scope "request" (after it), and what each does with errors,
streaming responses and background tasks.

GET /log answers the events recorded since the previous GET /log: "username:start",
"username:exit", "handler", "send" (the response starts), "chunk:<c>" and "task".
"""

from typing import Annotated

from fastapi import BackgroundTasks, Depends, FastAPI, HTTPException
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


def get_username():
    LOG.append("username:start")
    try:
        yield "Rick"
    finally:
        LOG.append("username:exit")


def get_other():
    LOG.append("other:start")
    try:
        yield "Morty"
    finally:
        LOG.append("other:exit")


def failing_exit():
    LOG.append("failing:start")
    try:
        yield "x"
    finally:
        LOG.append("failing:exit")
        raise HTTPException(status_code=400, detail="exit failed")


def boom_exit():
    LOG.append("boom:start")
    try:
        yield "x"
    finally:
        LOG.append("boom:exit")
        raise RuntimeError("exit boom")


def stream():
    for ch in "ab":
        LOG.append(f"chunk:{ch}")
        yield ch


def task():
    LOG.append("task")


@app.get("/users/me")
def get_user_me(username: Annotated[str, Depends(get_username, scope="function")]):
    LOG.append("handler")
    return username


@app.get("/users/me/request")
def get_user_me_request(username: Annotated[str, Depends(get_username)]):
    LOG.append("handler")
    return username


@app.get("/users/me/request-explicit")
def get_user_me_request_explicit(username: Annotated[str, Depends(get_username, scope="request")]):
    LOG.append("handler")
    return username


@app.get("/users/me/mixed")
def get_user_me_mixed(
    username: Annotated[str, Depends(get_username, scope="function")],
    other: Annotated[str, Depends(get_other)],
):
    LOG.append("handler")
    return {"username": username, "other": other}


@app.get("/users/me/both-scopes")
def get_user_me_both_scopes(
    function_scoped: Annotated[str, Depends(get_username, scope="function")],
    request_scoped: Annotated[str, Depends(get_username)],
):
    LOG.append("handler")
    return [function_scoped, request_scoped]


@app.get("/users/me/error")
def get_user_me_error(username: Annotated[str, Depends(get_username, scope="function")]):
    LOG.append("handler")
    raise HTTPException(status_code=404, detail="function scope error")


@app.get("/users/me/request-error")
def get_user_me_request_error(username: Annotated[str, Depends(get_username)]):
    LOG.append("handler")
    raise HTTPException(status_code=404, detail="request scope error")


@app.get("/users/me/stream")
def get_user_me_stream(username: Annotated[str, Depends(get_username, scope="function")]):
    LOG.append("handler")
    return StreamingResponse(stream())


@app.get("/users/me/stream-request")
def get_user_me_stream_request(username: Annotated[str, Depends(get_username)]):
    LOG.append("handler")
    return StreamingResponse(stream())


@app.get("/users/me/background")
def get_user_me_background(background_tasks: BackgroundTasks, username: Annotated[str, Depends(get_username)]):
    LOG.append("handler")
    background_tasks.add_task(task)
    return username


@app.get("/users/me/background-function")
def get_user_me_background_function(
    background_tasks: BackgroundTasks, username: Annotated[str, Depends(get_username, scope="function")]
):
    LOG.append("handler")
    background_tasks.add_task(task)
    return username


@app.get("/users/me/invalid")
def get_user_me_invalid(username: Annotated[str, Depends(get_username, scope="function")], n: int):
    LOG.append("handler")
    return n


@app.get("/exit-raises/function")
def exit_raises_function(x: Annotated[str, Depends(failing_exit, scope="function")]):
    LOG.append("handler")
    return x


@app.get("/exit-raises/request")
def exit_raises_request(x: Annotated[str, Depends(failing_exit)]):
    LOG.append("handler")
    return x


@app.get("/exit-raises/function-after-handler-error")
def exit_raises_function_after_error(x: Annotated[str, Depends(failing_exit, scope="function")]):
    LOG.append("handler")
    raise HTTPException(status_code=404, detail="handler failed")


@app.get("/exit-raises/request-after-handler-error")
def exit_raises_request_after_error(x: Annotated[str, Depends(failing_exit)]):
    LOG.append("handler")
    raise HTTPException(status_code=404, detail="handler failed")


@app.get("/exit-raises/runtime-error-function")
def exit_boom_function(x: Annotated[str, Depends(boom_exit, scope="function")]):
    LOG.append("handler")
    return x


@app.get("/exit-raises/runtime-error-request")
def exit_boom_request(x: Annotated[str, Depends(boom_exit)]):
    LOG.append("handler")
    return x


@app.get("/exit-raises/both")
def exit_raises_both(a: Annotated[str, Depends(boom_exit, scope="function")], b: Annotated[str, Depends(failing_exit, scope="function")]):
    LOG.append("handler")
    return [a, b]
