#!/usr/bin/env python3
"""Write the openapi.json of the security tutorial apps (docs_src/security/tutorial00N.py of
FastAPI 0.168.4) as compact JSON text, for the examples that port them.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../security/testdata/gen_security_examples_golden.py ../../.ref/fastapi ../..

The first argument is the FastAPI source tree (the one `make ref` clones, which holds docs_src),
the second the repository root. It writes examples/security-*/testdata/openapi*.json. The text is
what json.dumps gives for app.openapi(), so the member order of the document is FastAPI's.
"""
import importlib
import json
import sys
from pathlib import Path

sys.dont_write_bytecode = True

EXAMPLES = {
    "tutorial001": "security-first-steps/testdata/openapi.json",
    "tutorial002": "security-get-current-user/testdata/openapi.json",
    "tutorial003": "security-simple-oauth2/testdata/openapi.json",
    "tutorial006": "security-http-basic-auth/testdata/openapi-006.json",
    "tutorial007": "security-http-basic-auth/testdata/openapi-007.json",
}


def main(ref: str, root: str) -> None:
    sys.path.insert(0, ref)
    for name, target in EXAMPLES.items():
        mod = importlib.import_module(f"docs_src.security.{name}")
        text = json.dumps(mod.app.openapi(), ensure_ascii=False, separators=(",", ":"))
        out = Path(root) / "examples" / target
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(text + "\n", encoding="utf-8")
        print(f"{name} -> {out}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
