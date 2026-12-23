"""Specification app of compat case frontend/002: docs_src/frontend/tutorial002.py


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

app.frontend("/", directory=fixture("site404"), fallback="index.html")
