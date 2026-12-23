"""Sub-dependencies with parameters from every source (query, header, cookie, path, body) and
the order of their errors: a dependency's own 422 errors and the errors of its sub-dependencies
come before those of the path operation, the body is read first, and a dependency that raises
HTTPException stops the request before the dependencies after it are solved.
"""

from typing import Annotated

from fastapi import Cookie, Depends, FastAPI, Header, HTTPException
from pydantic import BaseModel

app = FastAPI()


class Item(BaseModel):
    name: str
    price: float


async def dep_q(q: int):
    return q


async def dep_token(x_token: Annotated[str, Header()], q: Annotated[int, Depends(dep_q)]):
    if x_token != "good":
        raise HTTPException(status_code=400, detail="bad token")
    return f"{x_token}:{q}"


async def dep_session(session: Annotated[str, Cookie()], page: int = 1):
    return f"{session}:{page}"


@app.post("/items/{item_id}")
async def create_item(
    item_id: int,
    item: Item,
    token: Annotated[str, Depends(dep_token)],
    session: Annotated[str, Depends(dep_session)],
    limit: int = 10,
):
    return {"item_id": item_id, "item": item, "token": token, "session": session, "limit": limit}
