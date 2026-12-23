"""Specification app of compat case frontend/007: an app with path operations and two frontends


The directory is a copy of a fixture of compat/cases/frontend with the modification time
fixed, so that last-modified and etag are the same on every run (the Go side does the
same in examples/frontend/main_test.go).
"""

import os
import shutil
import tempfile
from pathlib import Path

from fastapi import FastAPI

MTIME = 1700000000  # keep in sync with examples/frontend/main_test.go


def fixture(name: str) -> str:
    src = Path(__file__).resolve().parent.parent / name
    dst = Path(tempfile.mkdtemp(prefix="compat-frontend-")) / name
    shutil.copytree(src, dst)
    for path in [dst, *dst.rglob("*")]:
        os.utime(path, (MTIME, MTIME))
    return str(dst)

app = FastAPI()


@app.get("/api/items")
def read_items():
    return [{"id": 1}]


@app.get("/api/slash/")
def read_slash():
    return {"slash": True}


@app.get("/api/things/{thing_id}")
def read_thing(thing_id: int):
    return {"thing_id": thing_id}


@app.get("/assets/dynamic")
def read_dynamic():
    return {"dynamic": True}


app.frontend("/", directory=fixture("site"), fallback="index.html")
app.frontend("/legacy", directory=fixture("site404"))
app.frontend("/legacy/v2", directory=fixture("site"), fallback=None)
