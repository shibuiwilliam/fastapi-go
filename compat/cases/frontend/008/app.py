"""Specification app of compat case frontend/008: dependencies on the app, the router and the include


The directory is a copy of a fixture of compat/cases/frontend with the modification time
fixed, so that last-modified and etag are the same on every run (the Go side does the
same in examples/frontend/main_test.go).
"""

import os
import shutil
import tempfile
from pathlib import Path

from fastapi import APIRouter, Depends, FastAPI, HTTPException, Response

MTIME = 1700000000  # keep in sync with examples/frontend/main_test.go


def fixture(name: str) -> str:
    src = Path(__file__).resolve().parent.parent / name
    dst = Path(tempfile.mkdtemp(prefix="compat-frontend-")) / name
    shutil.copytree(src, dst)
    for path in [dst, *dst.rglob("*")]:
        os.utime(path, (MTIME, MTIME))
    return str(dst)

def stamp(response: Response):
    response.headers["x-stamp"] = "app"


def guard(token: str):
    if token != "ok":
        raise HTTPException(status_code=401, detail="bad token")


def mark(response: Response):
    response.headers["x-mark"] = "include"


app = FastAPI(dependencies=[Depends(stamp)])
private = APIRouter(dependencies=[Depends(guard)])
private.frontend("/", directory=fixture("site"), fallback="index.html")
public = APIRouter()
public.frontend("/", directory=fixture("site"), fallback="index.html")
app.include_router(private, prefix="/private", dependencies=[Depends(mark)])
app.include_router(public, prefix="/public")
