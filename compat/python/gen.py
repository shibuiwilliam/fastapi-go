"""Generate the golden files for the FastAPI Go differential tests.

Development only (CLAUDE.md section 12: outside the core dependency policy).
Run it through `make compat`, or by hand:

    cd compat/python && uv run --frozen python -I gen.py [--case NAME ...]

For every compat/cases/<case>/ it imports app.py (module variable "app"),
replays scenario.json with Starlette's TestClient and writes

    compat/testdata/golden/<case>/responses.json
    compat/testdata/golden/<case>/openapi.json

The record format and the header/body normalization mirror compat/golden
(entry.go): lower-cased header names, volatile headers dropped, bodies stored
as json / text / base64 / empty.
"""

from __future__ import annotations

import argparse
import base64
import importlib.util
import json
import sys
from pathlib import Path
from typing import Any

sys.dont_write_bytecode = True

COMPAT = Path(__file__).resolve().parent.parent
CASES = COMPAT / "cases"
GOLDEN = COMPAT / "testdata" / "golden"

# Keep in sync with volatileHeaders in compat/golden/entry.go.
VOLATILE_HEADERS = {"date", "server", "connection", "keep-alive", "transfer-encoding"}
REQUEST_KEYS = {"name", "method", "path", "headers", "json", "text"}


def load_app(case: Path) -> Any:
    spec = importlib.util.spec_from_file_location(
        "compat_case_" + case.name.replace("-", "_"), case / "app.py"
    )
    if spec is None or spec.loader is None:
        raise SystemExit(f"{case}: cannot load app.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    if not hasattr(module, "app"):
        raise SystemExit(f"{case}/app.py must define a module variable 'app'")
    return module.app


def normalize_headers(response: Any) -> dict[str, list[str]]:
    out: dict[str, list[str]] = {}
    for key, value in response.headers.multi_items():
        name = key.lower()
        if name in VOLATILE_HEADERS:
            continue
        out.setdefault(name, []).append(value)
    return dict(sorted(out.items()))


def media_type(content_type: str) -> str:
    return content_type.split(";", 1)[0].strip().lower()


def classify_body(content_type: str, data: bytes) -> dict[str, Any]:
    if not data:
        return {"type": "empty"}
    mt = media_type(content_type)
    if mt == "application/json" or mt.endswith("+json"):
        try:
            return {"type": "json", "value": json.loads(data)}
        except ValueError:
            pass
    try:
        return {"type": "text", "value": data.decode("utf-8")}
    except UnicodeDecodeError:
        return {"type": "base64", "value": base64.b64encode(data).decode("ascii")}


def run_request(client: Any, req: dict[str, Any]) -> dict[str, Any]:
    unknown = set(req) - REQUEST_KEYS
    if unknown:
        raise SystemExit(f"request {req.get('name')!r}: unknown keys {sorted(unknown)}")
    kwargs: dict[str, Any] = {"headers": req.get("headers") or {}}
    if "json" in req:
        # Send the exact JSON text the Go side sends (compact, key order kept).
        kwargs["content"] = json.dumps(req["json"], separators=(",", ":"), ensure_ascii=False).encode()
        kwargs["headers"] = {"Content-Type": "application/json", **kwargs["headers"]}
    elif "text" in req:
        kwargs["content"] = req["text"].encode()
    response = client.request(req["method"], req["path"], **kwargs)
    return {
        "name": req["name"],
        "status": response.status_code,
        "headers": normalize_headers(response),
        "body": classify_body(response.headers.get("content-type", ""), response.content),
    }


def dump(path: Path, value: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def generate(case: Path) -> None:
    from starlette.testclient import TestClient

    scenario = json.loads((case / "scenario.json").read_text(encoding="utf-8"))
    names = [r["name"] for r in scenario["requests"]]
    if len(set(names)) != len(names):
        raise SystemExit(f"{case.name}: request names must be unique")
    app = load_app(case)
    # The context manager runs the lifespan; redirects are not followed so
    # that 307s (redirect_slashes) are recorded as they are.
    with TestClient(app, raise_server_exceptions=False, follow_redirects=False) as client:
        entries = [run_request(client, r) for r in scenario["requests"]]
    out = GOLDEN / case.name
    dump(out / "responses.json", entries)
    dump(out / "openapi.json", app.openapi())
    print(f"{case.name}: {len(entries)} responses + openapi.json -> {out.relative_to(COMPAT.parent)}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("--case", action="append", help="case name (default: all)")
    args = parser.parse_args()
    cases = sorted(p for p in CASES.iterdir() if (p / "scenario.json").is_file())
    if args.case:
        known = {p.name for p in cases}
        missing = set(args.case) - known
        if missing:
            raise SystemExit(f"unknown case(s): {sorted(missing)}; known: {sorted(known)}")
        cases = [p for p in cases if p.name in args.case]
    for case in cases:
        generate(case)


if __name__ == "__main__":
    main()
