"""Generate the golden files for the FastAPI Go differential tests.

Development only (CLAUDE.md section 12: outside the core dependency policy).
Run it through `make compat`, or by hand:

    cd compat/python && uv run --frozen python -I gen.py [--case NAME ...]

For every compat/cases/<case>/ it loads the specification app, replays
scenario.json with Starlette's TestClient and writes

    compat/testdata/golden/<case>/responses.json
    compat/testdata/golden/<case>/openapi.json

The specification app is the module variable "app" of either

  - compat/cases/<case>/app.py, or
  - the FastAPI tutorial file named by "source" in scenario.json, for example
    "path_params/tutorial001" for .ref/fastapi/docs_src/path_params/tutorial001.py
    (imported as docs_src.path_params.tutorial001 so that relative imports in
    multi-file tutorials work). The tutorial sources are read from the
    reference checkout (`make ref`; FASTAPI_REF overrides the location) and are
    never copied into this repository.

Some tutorial apps read and write files in the working directory (log.txt of the
background tasks, large-video-file.mp4 of the custom response page), so the generator
changes into a temporary directory that holds large-video-file.mp4 with the bytes and the
mtime that examples/custom-response/main_test.go gives its file (VIDEO and VIDEO_MTIME
below), which makes last-modified and etag of the FileResponse cases reproducible.

The record format and the header/body normalization mirror compat/golden
(entry.go): lower-cased header names, volatile headers dropped, bodies stored
as json / text / base64 / empty. A request header value may be a list, which
sends the header once per element (repeated headers).

The goldens are the answers of the FastAPI installed here. check_ref_tests.py runs
FastAPI's own tests/test_tutorial for the same pages against it, to show that this
FastAPI behaves like the .ref checkout:

    uv run --frozen --group ref-tests python -I check_ref_tests.py
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import importlib.util
import json
import os
import sys
import tempfile
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

sys.dont_write_bytecode = True

COMPAT = Path(__file__).resolve().parent.parent
REF_FASTAPI = Path(os.environ.get("FASTAPI_REF") or COMPAT.parent / ".ref" / "fastapi")
CASES = COMPAT / "cases"
GOLDEN = COMPAT / "testdata" / "golden"

# Keep in sync with volatileHeaders in compat/golden/entry.go.
VOLATILE_HEADERS = {"date", "server", "connection", "keep-alive", "transfer-encoding"}
# The file the tutorials of custom_response stream and send (keep in sync with
# examples/custom-response/main_test.go).
VIDEO = b"0123456789abcdef" * 200
VIDEO_MTIME = 1700000000
# "freeze_time" in a scenario: the tutorial module's "datetime" answers this time for now(), so that the
# JWTs of the security tutorials (exp = now + 30 minutes) are the same on every run. It is in the far
# future so that PyJWT, which reads the real clock when it verifies "exp", still accepts them. Keep in
# sync with frozenNow in examples/security-oauth2-jwt and examples/security-oauth2-scopes.
FROZEN_NOW = datetime(2100, 1, 1, tzinfo=UTC)
REQUEST_KEYS = {"name", "method", "path", "headers", "json", "text", "skip", "unordered", "unordered_paths", "body_parts"}


def load_source(source: str) -> Any:
    """Import docs_src/<source>.py of the reference checkout and return its app."""
    if not (REF_FASTAPI / "docs_src").is_dir():
        raise SystemExit(f"{REF_FASTAPI}/docs_src not found: run `make ref` (or set FASTAPI_REF)")
    if str(REF_FASTAPI) not in sys.path:
        sys.path.insert(0, str(REF_FASTAPI))
    module = importlib.import_module("docs_src." + source.replace("/", "."))
    if not hasattr(module, "app"):
        raise SystemExit(f"docs_src/{source}.py must define a module variable 'app'")
    return module.app


def load_app(case: Path, scenario: dict[str, Any]) -> Any:
    if "source" in scenario:
        if (case / "app.py").exists():
            raise SystemExit(f"{case.name}: both app.py and \"source\" are present")
        return load_source(scenario["source"])
    spec = importlib.util.spec_from_file_location(
        "compat_case_" + case_name(case).replace("-", "_").replace("/", "_"), case / "app.py"
    )
    if spec is None or spec.loader is None:
        raise SystemExit(f"{case}: cannot load app.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    if not hasattr(module, "app"):
        raise SystemExit(f"{case}/app.py must define a module variable 'app'")
    return module.app


def freeze_time(source: str, when: str) -> None:
    """Make datetime.now() of the tutorial module <source> return `when` (ISO 8601, must be FROZEN_NOW)."""
    if datetime.fromisoformat(when) != FROZEN_NOW:
        raise SystemExit(f"freeze_time must be {FROZEN_NOW.isoformat()}, got {when!r}")
    module = sys.modules["docs_src." + source.replace("/", ".")]

    class FrozenDatetime(datetime):
        @classmethod
        def now(cls, tz=None):  # type: ignore[override]
            return FROZEN_NOW if tz is None else FROZEN_NOW.astimezone(tz)

    if not hasattr(module, "datetime"):
        raise SystemExit(f"{source}: freeze_time needs a module variable 'datetime'")
    module.datetime = FrozenDatetime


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


def body_from_parts(parts: list[dict[str, Any]]) -> bytes:
    """Concatenate "body_parts" like compat/golden.BodyBytes."""
    out = b""
    for i, part in enumerate(parts):
        if sum(k in part for k in ("text", "base64", "repeat")) != 1 or set(part) - {"text", "base64", "repeat"}:
            raise SystemExit(f"body part {i}: want exactly one of text, base64, repeat")
        if "text" in part:
            out += part["text"].encode()
        elif "base64" in part:
            out += base64.b64decode(part["base64"], validate=True)
        else:
            out += part["repeat"]["text"].encode() * part["repeat"]["count"]
    return out


def run_request(client: Any, req: dict[str, Any]) -> dict[str, Any]:
    unknown = set(req) - REQUEST_KEYS
    if unknown:
        raise SystemExit(f"request {req.get('name')!r}: unknown keys {sorted(unknown)}")
    # httpx takes a list of pairs, which allows a header to be repeated.
    pairs: list[tuple[str, str]] = []
    for name, value in (req.get("headers") or {}).items():
        for v in value if isinstance(value, list) else [value]:
            pairs.append((name, v))
    kwargs: dict[str, Any] = {"headers": pairs}
    if "json" in req:
        # Send the exact JSON text the Go side sends (compact, key order kept).
        kwargs["content"] = json.dumps(req["json"], separators=(",", ":"), ensure_ascii=False).encode()
        if not any(n.lower() == "content-type" for n, _ in pairs):
            kwargs["headers"] = [("Content-Type", "application/json"), *pairs]
    elif "body_parts" in req:
        kwargs["content"] = body_from_parts(req["body_parts"])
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


def case_name(case: Path) -> str:
    """Slash-separated path of the case below compat/cases (e.g. "body/001")."""
    return case.relative_to(CASES).as_posix()


def generate(case: Path) -> None:
    from starlette.testclient import TestClient

    scenario = json.loads((case / "scenario.json").read_text(encoding="utf-8"))
    names = [r["name"] for r in scenario["requests"]]
    if len(set(names)) != len(names):
        raise SystemExit(f"{case_name(case)}: request names must be unique")
    app = load_app(case, scenario)
    if "freeze_time" in scenario:
        if "source" not in scenario:
            raise SystemExit(f"{case_name(case)}: freeze_time needs a \"source\" tutorial")
        freeze_time(scenario["source"], scenario["freeze_time"])
    # The context manager runs the lifespan; redirects are not followed so
    # that 307s (redirect_slashes) are recorded as they are.
    with TestClient(app, raise_server_exceptions=False, follow_redirects=False) as client:
        entries = [run_request(client, r) for r in scenario["requests"]]
        # The bytes of the OpenAPI document as FastAPI serves them.
        wire = client.get(scenario.get("openapi_path", "/openapi.json"))
        if wire.status_code != 200:
            raise SystemExit(f"{case_name(case)}: GET openapi url answered {wire.status_code}")
        openapi_sha256 = hashlib.sha256(wire.content).hexdigest()
    out = GOLDEN / case_name(case)
    dump(out / "responses.json", entries)
    dump(out / "openapi.json", app.openapi())
    (out / "openapi.sha256").write_text(openapi_sha256 + "\n", encoding="utf-8")
    print(f"{case_name(case)}: {len(entries)} responses + openapi.json -> {out.relative_to(COMPAT.parent)}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("--case", action="append", help="case name (default: all)")
    args = parser.parse_args()
    # A case is any directory below compat/cases that holds a scenario.json
    # (cases may be nested: <page>/<tutorial>).
    cases = sorted(p.parent for p in CASES.rglob("scenario.json"))
    if args.case:
        known = {case_name(p) for p in cases}
        missing = set(args.case) - known
        if missing:
            raise SystemExit(f"unknown case(s): {sorted(missing)}; known: {sorted(known)}")
        cases = [p for p in cases if case_name(p) in args.case]
    with tempfile.TemporaryDirectory() as tmp:
        video = Path(tmp) / "large-video-file.mp4"
        video.write_bytes(VIDEO)
        os.utime(video, (VIDEO_MTIME, VIDEO_MTIME))
        os.chdir(tmp)
        for case in cases:
            generate(case)


if __name__ == "__main__":
    main()
