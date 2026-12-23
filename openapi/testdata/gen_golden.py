"""Generate the *.golden.json files of this directory with the reference FastAPI.

For every <name>.in.json the script feeds the dict to FastAPI's
openapi.models.OpenAPI and serializes it exactly like fastapi.openapi.utils.get_openapi
does (jsonable_encoder(..., by_alias=True, exclude_none=True)) followed by the
JSONResponse encoding (json.dumps(separators=(",", ":"), ensure_ascii=False)).

Usage (development only, needs uv and a clone of the reference sources in .ref/):

    uv run --no-project --with pydantic --with typing_extensions --with annotated-doc \
        --with typing-inspection --with anyio --with opentelemetry-api --with email-validator \
        python3 -I openapi/testdata/gen_golden.py [REPO_ROOT]

FastAPI is imported from REPO_ROOT/.ref (read only); nothing outside the
repository is executed. The goldens in this directory were generated with
pydantic 2.14.4.
"""

import glob
import json
import os
import sys
import types

root = sys.argv[1] if len(sys.argv) > 1 else os.getcwd()
sys.path[:0] = [os.path.join(root, ".ref", "fastapi"), os.path.join(root, ".ref", "starlette")]
# starlette/_version.py is generated at build time and absent from the clone.
v = types.ModuleType("starlette._version")
v.__version__ = "1.10.0"
sys.modules["starlette._version"] = v

from fastapi.encoders import jsonable_encoder  # noqa: E402
from fastapi.openapi.models import OpenAPI  # noqa: E402

here = os.path.join(root, "openapi", "testdata")
for path in sorted(glob.glob(os.path.join(here, "*.in.json"))):
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
    out = jsonable_encoder(OpenAPI(**data), by_alias=True, exclude_none=True)
    text = json.dumps(out, separators=(",", ":"), ensure_ascii=False, allow_nan=False)
    dst = path[: -len(".in.json")] + ".golden.json"
    with open(dst, "w", encoding="utf-8") as f:
        f.write(text)
    print("wrote", os.path.relpath(dst, root))
