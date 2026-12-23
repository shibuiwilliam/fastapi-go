"""tutorial010b with the HTTP client replaced by one that does not use the network (the
page's own test does the same with MockTransport): the client is created once, at startup,
and shared by all requests. The third GitHub call answers 404, which raise_for_status turns
into an error (500); the others answer 200.
"""

import importlib
import os
import sys
from pathlib import Path

REF = Path(os.environ.get("FASTAPI_REF") or Path(__file__).resolve().parents[4] / ".ref" / "fastapi")
sys.path.insert(0, str(REF))

import httpx2  # noqa: E402

example = importlib.import_module(
    "docs_src.dependencies.tutorial010b" + ("_non_an" if Path(__file__).resolve().parent.name.endswith("-non-an") else "")
)
CALLS: list[str] = []


def github_response(request):
    assert request.method == "GET"
    assert str(request.url) == "https://api.github.com/repos/fastapi/fastapi/releases/latest"
    CALLS.append("call")
    if len(CALLS) == 3:
        return httpx2.Response(404, json={"message": "Not Found"})
    return httpx2.Response(200, json={"tag_name": "1.2.3"})


def make_client(*, base_url):
    return httpx2.AsyncClient(base_url=base_url, transport=httpx2.MockTransport(github_response))


example.AsyncClient = make_client
app = example.app
