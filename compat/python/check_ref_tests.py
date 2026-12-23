"""Run FastAPI's own tutorial tests against the FastAPI that generates the goldens.

Development only. The golden files are the answers of the FastAPI installed in this
environment (compat/python/uv.lock), not of the checkout in .ref/fastapi. This
script runs .ref/fastapi/tests/test_tutorial for every tutorial page that has a case
under compat/cases, so a golden is only trusted when the reference tests of the same
pages pass with the installed FastAPI (the versions agree).

    cd compat/python && uv run --frozen --group ref-tests python -I check_ref_tests.py
"""

from __future__ import annotations

import json
import os
import sys
import tempfile
from pathlib import Path

sys.dont_write_bytecode = True

COMPAT = Path(__file__).resolve().parent.parent
REF_FASTAPI = Path(os.environ.get("FASTAPI_REF") or COMPAT.parent / ".ref" / "fastapi")

# docs_src package -> directory of tests/test_tutorial, where the names differ.
TEST_DIRS = {
    "app_testing": "test_testing",
    "path_operation_configuration": "test_path_operation_configurations",
    "dependency_testing": "test_testing_dependencies",
}


def pages() -> list[str]:
    found: set[str] = set()
    for scenario in (COMPAT / "cases").rglob("scenario.json"):
        source = json.loads(scenario.read_text(encoding="utf-8")).get("source")
        if source:
            found.add(source.split("/", 1)[0])
    return sorted(found)


def main() -> int:
    import pytest

    tests = REF_FASTAPI / "tests" / "test_tutorial"
    if not tests.is_dir():
        print(f"{tests} not found: run `make ref` (or set FASTAPI_REF)", file=sys.stderr)
        return 2
    sys.path.insert(0, str(REF_FASTAPI))
    dirs = []
    for page in pages():
        d = tests / TEST_DIRS.get(page, f"test_{page}")
        if not d.is_dir():
            print(f"no tests for {page}: {d} not found", file=sys.stderr)
            return 2
        dirs.append(str(d))
    print(f"{len(dirs)} tutorial pages: {', '.join(Path(d).name for d in dirs)}")
    # Some tutorial tests work in the current directory (they copy ./docs_src/templates and
    # create ./static): run them in a scratch directory that sees docs_src, so that the
    # reference checkout is not written to.
    with tempfile.TemporaryDirectory() as scratch:
        os.symlink(REF_FASTAPI / "docs_src", Path(scratch) / "docs_src")
        os.chdir(scratch)
        return int(
            pytest.main(["-q", "-p", "no:cacheprovider", "--rootdir", str(REF_FASTAPI), *dirs])
        )


if __name__ == "__main__":
    raise SystemExit(main())
