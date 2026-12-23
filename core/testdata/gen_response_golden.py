#!/usr/bin/env python3
"""Generate core/testdata/response_golden.json.gz: what real FastAPI does with handler results.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_response_golden.py ../../core/testdata/response_golden.json.gz

It builds one FastAPI 0.168.4 app with many endpoints (response_model with include /
exclude / exclude_unset / exclude_defaults / exclude_none, data filtering through a
parent model, status codes, an injected Response with headers and cookies, Response
objects returned directly, response classes, 204 / 304 bodies, HTTPException, invalid
responses, BackgroundTasks) and replays requests with Starlette's TestClient. For each
request it records the status, every header except date and server (in order) and the
body.

The Go test (pipeline_golden_test.go) registers the same endpoints, by path, with typed
handlers and compares status, headers and body. A response_model that the handler's
result does not satisfy makes FastAPI raise ResponseValidationError; the app turns it
into a 500 whose JSON carries the errors (key "response_validation_error"), which the
Go test compares with the errors of its own response validation.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
from __future__ import annotations

import base64
import gzip
import io
import json
import sys
from typing import Any

sys.dont_write_bytecode = True

from fastapi import BackgroundTasks, FastAPI, HTTPException, Response  # noqa: E402
from fastapi.encoders import jsonable_encoder  # noqa: E402
from fastapi.exceptions import ResponseValidationError  # noqa: E402
from fastapi.responses import HTMLResponse, JSONResponse, PlainTextResponse, RedirectResponse  # noqa: E402
from pydantic import BaseModel, Field  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402


class User(BaseModel):
    name: str
    surname: str


class DBUser(User):
    password_hash: str


class Thing(BaseModel):
    name: str
    price: float


class Product(BaseModel):
    name: str
    description: str | None = None
    price: float
    tax: float = 10.5
    tags: list[str] = []


class Shop(BaseModel):
    name: str
    owner: User
    products: list[Product]


class BuItem(BaseModel):
    """The model of the "Body - Updates" tutorial (docs_src/body_updates)."""

    name: str | None = None
    description: str | None = None
    price: float | None = None
    tax: float = 10.5
    tags: list[str] = []


class BuWide(BuItem):
    extra: str = "e"


class BuChecked(BaseModel):
    name: str | None = None
    price: float | None = Field(None, gt=0)
    tax: float = 10.5
    tags: list[str] = []


class BuBasket(BaseModel):
    """A model that holds models, for exclude_unset in nested models and lists."""

    owner: BuItem | None = None
    items: list[BuItem] = []
    label: str | None = None


class JsonApiResponse(JSONResponse):
    media_type = "application/vnd.api+json"


class Body(BaseModel):
    n: int
    label: str


LOG: list[str] = []

# The recorded requests. Each is (method, url, headers, body); body is bytes, a json value
# wrapped in {"json": ...}, or None.
requests: list[dict[str, Any]] = []


def case(method, url, *, headers=None, json_body=None, raw=None):
    requests.append({"method": method, "url": url, "headers": headers or {}, "json": json_body, "raw": raw})


def build(app: FastAPI) -> None:
    # ---- response_model ---------------------------------------------------------

    @app.get("/m/same", response_model=User)
    def m_same():
        return User(name="John", surname="Doe")

    @app.get("/m/dict", response_model=User)
    def m_dict():
        return {"name": "John", "surname": "Doe", "password_hash": "secret"}

    @app.get("/m/invalid_dict", response_model=User)
    def m_invalid_dict():
        return {"name": "John"}

    @app.get("/m/submodel", response_model=User)
    def m_submodel():
        return DBUser(name="John", surname="Doe", password_hash="secret")

    @app.get("/m/invalid_model", response_model=User)
    def m_invalid_model():
        return Thing(name="Foo", price=42.0)

    @app.get("/m/no_model_dict")
    def m_no_model_dict():
        return {"name": "John", "surname": "Doe"}

    @app.get("/m/none_model", response_model=None)
    def m_none_model() -> User:
        return DBUser(name="John", surname="Doe", password_hash="secret")  # type: ignore

    @app.get("/m/list", response_model=list[User])
    def m_list():
        return [
            {"name": "A", "surname": "B", "password_hash": "x"},
            {"name": "C", "surname": "D", "password_hash": "y"},
        ]

    @app.get("/m/list_typed", response_model=list[User])
    def m_list_typed():
        return [User(name="A", surname="B")]

    @app.get("/m/list_empty", response_model=list[User])
    def m_list_empty():
        return []

    @app.get("/m/list_invalid", response_model=list[User])
    def m_list_invalid():
        return [{"name": "A", "surname": "B"}, {"name": "C"}, {"surname": "E"}]

    @app.get("/m/dict_of", response_model=dict[str, User])
    def m_dict_of():
        return {"a": User(name="A", surname="B"), "b": User(name="C", surname="D")}

    @app.get("/m/nested", response_model=Shop)
    def m_nested():
        return Shop(
            name="Corner",
            owner=User(name="O", surname="W"),
            products=[Product(name="x", price=1.5), Product(name="y", price=2.0, tags=["a", "b"], description="d")],
        )

    @app.get("/m/scalar_int", response_model=int)
    def m_scalar_int():
        return 5

    @app.get("/m/scalar_str", response_model=str)
    def m_scalar_str():
        return "hello"

    @app.get("/m/scalar_float", response_model=float)
    def m_scalar_float():
        return 1.5

    @app.get("/m/coerce", response_model=Product)
    def m_coerce():
        return {"name": "x", "price": "3.5"}

    @app.get("/m/coerce_invalid", response_model=Product)
    def m_coerce_invalid():
        return {"name": "x", "price": "abc"}

    @app.get("/m/include", response_model=Product, response_model_include={"name", "price"})
    def m_include():
        return Product(name="x", price=1.5)

    @app.get("/m/exclude", response_model=Product, response_model_exclude={"tax", "tags"})
    def m_exclude():
        return Product(name="x", price=1.5)

    @app.get("/m/nested_include", response_model=Shop, response_model_include={"name": True, "owner": {"name"}})
    def m_nested_include():
        return Shop(name="Corner", owner=User(name="O", surname="W"), products=[])

    @app.get(
        "/m/nested_exclude",
        response_model=Shop,
        response_model_exclude={"owner": {"surname"}, "products": {"__all__": {"tags", "tax"}}},
    )
    def m_nested_exclude():
        return Shop(
            name="Corner",
            owner=User(name="O", surname="W"),
            products=[Product(name="x", price=1.5), Product(name="y", price=2.0)],
        )

    @app.get("/m/exclude_unset", response_model=Product, response_model_exclude_unset=True)
    def m_exclude_unset():
        return {"name": "x", "price": 5}

    @app.get("/m/exclude_unset_all", response_model=Product, response_model_exclude_unset=True)
    def m_exclude_unset_all():
        return {"name": "x", "price": 5, "tax": 10.5, "tags": [], "description": None}

    @app.get("/m/exclude_defaults", response_model=Product, response_model_exclude_defaults=True)
    def m_exclude_defaults():
        return {"name": "x", "price": 5, "tax": 10.5, "description": None, "tags": []}

    @app.get("/m/exclude_defaults_partial", response_model=Product, response_model_exclude_defaults=True)
    def m_exclude_defaults_partial():
        return {"name": "x", "price": 5, "tax": 11.0, "description": "d", "tags": ["t"]}

    @app.get("/m/exclude_none", response_model=Product, response_model_exclude_none=True)
    def m_exclude_none():
        return Product(name="x", price=1.0, description=None)

    @app.get("/m/exclude_none_no_model", response_model_exclude_none=True)
    def m_exclude_none_no_model():
        return {"a": None, "b": 1}

    @app.get("/m/include_no_model", response_model_include={"a"})
    def m_include_no_model():
        return {"a": 1, "b": 2}

    @app.get("/m/float_default", response_model=Product)
    def m_float_default():
        return Product(name="x", price=0.00001)

    @app.get("/m/float_class", response_model=Product, response_class=JSONResponse)
    def m_float_class():
        return Product(name="x", price=0.00001)

    @app.get("/m/float_no_model")
    def m_float_no_model():
        return {"x": 0.00001, "y": 1e22, "z": 2.0}

    @app.get("/m/unicode")
    def m_unicode():
        return {"name": "héllo 日本", "html": "<b>&</b>"}

    # ---- body updates (docs_src/body_updates, response_model_exclude_unset) -----------
    bu_items: dict[str, dict] = {
        "foo": {"name": "Foo", "price": 50.2},
        "bar": {"name": "Bar", "description": "The bartenders", "price": 62, "tax": 20.2},
        "baz": {"name": "Baz", "description": None, "price": 50.2, "tax": 10.5, "tags": []},
    }

    @app.get("/bu/items/{item_id}", response_model=BuItem)
    def bu_read(item_id: str):
        return bu_items[item_id]

    @app.get("/bu/unset/{item_id}", response_model=BuItem, response_model_exclude_unset=True)
    def bu_read_unset(item_id: str):
        return BuItem(**bu_items[item_id])

    @app.put("/bu/items/{item_id}", response_model=BuItem)
    def bu_put(item_id: str, item: BuItem):
        update_item_encoded = jsonable_encoder(item)
        bu_items[item_id] = update_item_encoded
        return update_item_encoded

    @app.patch("/bu/items/{item_id}")
    def bu_patch(item_id: str, item: BuItem) -> BuItem:
        stored_item_model = BuItem(**bu_items[item_id])
        update_data = item.model_dump(exclude_unset=True)
        updated_item = stored_item_model.model_copy(update=update_data)
        bu_items[item_id] = jsonable_encoder(updated_item)
        return updated_item

    @app.patch("/bu/patch_unset/{item_id}", response_model=BuItem, response_model_exclude_unset=True)
    def bu_patch_unset(item_id: str, item: BuItem):
        stored_item_model = BuItem(**bu_items[item_id])
        updated_item = stored_item_model.model_copy(update=item.model_dump(exclude_unset=True))
        bu_items[item_id] = jsonable_encoder(updated_item)
        return updated_item

    @app.post("/bu/echo", response_model=BuItem)
    def bu_echo(item: BuItem):
        return item

    @app.post("/bu/echo_unset", response_model=BuItem, response_model_exclude_unset=True)
    def bu_echo_unset(item: BuItem):
        return item

    @app.post("/bu/echo_unset_none", response_model=BuItem, response_model_exclude_unset=True,
              response_model_exclude_none=True)
    def bu_echo_unset_none(item: BuItem):
        return item

    @app.post("/bu/echo_unset_defaults", response_model=BuItem, response_model_exclude_unset=True,
              response_model_exclude_defaults=True)
    def bu_echo_unset_defaults(item: BuItem):
        return item

    @app.post("/bu/echo_defaults", response_model=BuItem, response_model_exclude_defaults=True)
    def bu_echo_defaults(item: BuItem):
        return item

    @app.post("/bu/echo_none", response_model=BuItem, response_model_exclude_none=True)
    def bu_echo_none(item: BuItem):
        return item

    @app.post("/bu/basket", response_model=BuBasket)
    def bu_basket(basket: BuBasket):
        return basket

    @app.post("/bu/basket_unset", response_model=BuBasket, response_model_exclude_unset=True)
    def bu_basket_unset(basket: BuBasket):
        return basket

    @app.post("/bu/basket_unset_none", response_model=BuBasket, response_model_exclude_unset=True,
              response_model_exclude_none=True)
    def bu_basket_unset_none(basket: BuBasket):
        return basket

    @app.post("/bu/basket_defaults", response_model=BuBasket, response_model_exclude_defaults=True)
    def bu_basket_defaults(basket: BuBasket):
        return basket

    @app.post("/bu/items_unset", response_model=list[BuItem], response_model_exclude_unset=True)
    def bu_items_unset(items: list[BuItem]):
        return items

    # values built in the program, not read from a request: tax and tags have their defaults
    @app.get("/bu/built", response_model=BuItem)
    def bu_built():
        return BuItem(name="x")

    @app.get("/bu/built_unset", response_model=BuItem, response_model_exclude_unset=True)
    def bu_built_unset():
        return BuItem(name="x")

    @app.get("/bu/built_defaults", response_model=BuItem, response_model_exclude_defaults=True)
    def bu_built_defaults():
        return BuItem(name="x")

    @app.get("/bu/built_none", response_model=BuItem, response_model_exclude_none=True)
    def bu_built_none():
        return BuItem(name="x")

    @app.get("/bu/built_unset_none", response_model=BuItem, response_model_exclude_unset=True,
             response_model_exclude_none=True)
    def bu_built_unset_none():
        return BuItem(name="x", description=None)

    @app.get("/bu/built_set_default", response_model=BuItem, response_model_exclude_unset=True)
    def bu_built_set_default():
        return BuItem(name="x", tax=10.5)

    @app.get("/bu/built_set_default_defaults", response_model=BuItem, response_model_exclude_defaults=True)
    def bu_built_set_default_defaults():
        return BuItem(name="x", tax=10.5, tags=["t"])

    @app.get("/bu/built_empty", response_model=BuItem)
    def bu_built_empty():
        return BuItem()

    @app.get("/bu/built_empty_unset", response_model=BuItem, response_model_exclude_unset=True)
    def bu_built_empty_unset():
        return BuItem()

    @app.get("/bu/built_wide", response_model=BuItem)
    def bu_built_wide():
        return BuWide(name="x")

    @app.get("/bu/built_wide_unset", response_model=BuItem, response_model_exclude_unset=True)
    def bu_built_wide_unset():
        return BuWide(name="x")

    @app.get("/bu/built_checked", response_model=BuChecked)
    def bu_built_checked():
        return BuChecked(name="x")

    @app.get("/bu/built_checked_unset", response_model=BuChecked, response_model_exclude_unset=True)
    def bu_built_checked_unset():
        return BuChecked(name="x", price=2)

    @app.get("/bu/built_basket", response_model=BuBasket)
    def bu_built_basket():
        return BuBasket(owner=BuItem(name="n"), items=[BuItem(), BuItem(price=1)])

    @app.get("/bu/built_basket_unset", response_model=BuBasket, response_model_exclude_unset=True)
    def bu_built_basket_unset():
        return BuBasket(owner=BuItem(name="n"), items=[BuItem(), BuItem(price=1)])

    @app.get("/bu/built_basket_defaults", response_model=BuBasket, response_model_exclude_defaults=True)
    def bu_built_basket_defaults():
        return BuBasket(owner=BuItem(name="n"), items=[BuItem(), BuItem(price=1)])

    @app.get("/bu/dict_unset", response_model=BuItem, response_model_exclude_unset=True)
    def bu_dict_unset():
        return {"name": "x", "tax": 3}

    @app.get("/bu/dict_all", response_model=BuItem)
    def bu_dict_all():
        return {"name": "x"}

    @app.get("/bu/dict_unset_null", response_model=BuItem, response_model_exclude_unset=True)
    def bu_dict_unset_null():
        return {"name": None, "description": "d"}

    @app.get("/bu/dict_list_unset", response_model=list[BuItem], response_model_exclude_unset=True)
    def bu_dict_list_unset():
        return [{"name": "a"}, {}, {"tags": [], "price": 1}]

    # ---- status code ------------------------------------------------------------

    @app.get("/s/201", status_code=201)
    def s_201():
        return {"a": 1}

    @app.get("/s/201_model", status_code=201, response_model=User)
    def s_201_model():
        return User(name="A", surname="B")

    @app.get("/s/change", status_code=201)
    def s_change(response: Response):
        response.status_code = 202
        return {"a": 1}

    @app.get("/s/change_none")
    def s_change_none(response: Response):
        response.status_code = 418
        return {"a": 1}

    @app.get("/s/204", status_code=204)
    def s_204() -> None:
        return None

    @app.get("/s/204_dict", status_code=204, response_model=None)
    def s_204_dict():
        return {"a": 1}

    @app.get("/s/304", status_code=304, response_model=None)
    def s_304():
        return {"a": 1}

    @app.get("/s/override_to_204")
    def s_override_to_204(response: Response):
        response.status_code = 204
        return {"a": 1}

    @app.get("/s/404", status_code=404)
    def s_404():
        return {"a": 1}

    @app.get("/s/299", status_code=299)
    def s_299():
        return {"a": 1}

    @app.get("/s/204_class", status_code=204, response_class=JsonApiResponse)
    async def s_204_class():
        pass

    @app.get("/s/204_header", status_code=204, response_model=None)
    def s_204_header(response: Response):
        response.headers["X-Token"] = "t"
        return None

    # ---- injected Response: headers and cookies ---------------------------------

    @app.get("/r/headers")
    def r_headers(response: Response):
        response.headers["X-Token"] = "abc"
        response.headers.append("X-Multi", "1")
        response.headers.append("X-Multi", "2")
        return {"a": 1}

    @app.get("/r/cookies")
    def r_cookies(response: Response):
        response.set_cookie(key="fakesession", value="fake-cookie-session-value")
        response.set_cookie(key="second", value="two", path="/x", httponly=True, max_age=60)
        return {"message": "Come to the dark side, we have cookies"}

    @app.get("/r/header_model", response_model=User)
    def r_header_model(response: Response):
        response.headers["X-Model"] = "yes"
        return {"name": "A", "surname": "B"}

    @app.get("/r/header_html", response_class=HTMLResponse)
    def r_header_html(response: Response):
        response.headers["X-Html"] = "1"
        return "<p>hi</p>"

    @app.get("/r/header_204", status_code=204)
    def r_header_204(response: Response):
        response.headers["X-Gone"] = "1"

    @app.get("/r/direct_json")
    def r_direct_json(response: Response):
        response.headers["X-Injected"] = "no"
        response.status_code = 200
        return JSONResponse(content={"a": 1}, status_code=202, headers={"X-Direct": "1"})

    @app.get("/r/direct_response")
    def r_direct_response():
        return Response(content="plain", media_type="text/plain")

    @app.get("/r/direct_html")
    def r_direct_html():
        return HTMLResponse("<b>x</b>", status_code=203)

    @app.get("/r/direct_redirect")
    def r_direct_redirect():
        return RedirectResponse("/target")

    @app.get("/r/direct_cookie")
    def r_direct_cookie():
        r = JSONResponse({"a": 1})
        r.set_cookie("k", "v")
        return r

    @app.get("/r/direct_204")
    def r_direct_204():
        return Response(status_code=204)

    @app.get("/r/direct_model", response_model=User)
    def r_direct_model():
        return JSONResponse({"anything": "goes"})

    @app.get("/r/direct_status", status_code=201)
    def r_direct_status():
        return JSONResponse({"a": 1})

    @app.get("/r/direct_empty")
    def r_direct_empty():
        return Response()

    # ---- response classes -------------------------------------------------------

    @app.get("/c/html", response_class=HTMLResponse)
    def c_html():
        return "<h1>hi</h1>"

    @app.get("/c/plain", response_class=PlainTextResponse)
    def c_plain():
        return "hello"

    @app.get("/c/html_status", response_class=HTMLResponse, status_code=201)
    def c_html_status():
        return "<i>made</i>"

    @app.get("/c/html_non_str", response_class=HTMLResponse)
    def c_html_non_str():
        return {"a": 1}

    @app.get("/c/custom", response_class=JsonApiResponse)
    def c_custom():
        return {"a": 1}

    @app.get("/c/custom_model", response_class=JsonApiResponse, response_model=User)
    def c_custom_model():
        return {"name": "A", "surname": "B", "x": 1}

    @app.get("/c/unicode_plain", response_class=PlainTextResponse)
    def c_unicode_plain():
        return "héllo"

    # ---- errors -----------------------------------------------------------------

    @app.get("/e/http")
    def e_http():
        raise HTTPException(status_code=404, detail="Item not found")

    @app.get("/e/http_headers")
    def e_http_headers():
        raise HTTPException(status_code=401, detail="Nope", headers={"WWW-Authenticate": "Bearer"})

    @app.get("/e/http_dict")
    def e_http_dict():
        raise HTTPException(status_code=400, detail={"code": 1, "msg": "x"})

    @app.get("/e/http_none")
    def e_http_none():
        raise HTTPException(status_code=418)

    @app.get("/e/http_model", response_model=User)
    def e_http_model():
        raise HTTPException(status_code=403, detail="Forbidden here")

    @app.get("/e/boom")
    def e_boom():
        raise RuntimeError("boom")

    @app.get("/e/validation")
    def e_validation(x: int):
        return {"x": x}

    @app.post("/e/validation_body")
    def e_validation_body(b: Body):
        return b

    @app.post("/e/order")
    def e_order(q: int, b: Body):
        return {"q": q, "b": b}

    # ---- background tasks -------------------------------------------------------

    @app.post("/bg/add")
    def bg_add(x: int, background_tasks: BackgroundTasks):
        background_tasks.add_task(LOG.append, f"a{x}")
        background_tasks.add_task(LOG.append, f"b{x}")
        return {"added": x}

    @app.get("/bg/log")
    def bg_log():
        return list(LOG)

    @app.post("/bg/direct")
    def bg_direct(background_tasks: BackgroundTasks):
        background_tasks.add_task(LOG.append, "direct")
        return JSONResponse({"direct": True})

    @app.post("/bg/own")
    def bg_own(background_tasks: BackgroundTasks):
        from starlette.background import BackgroundTask

        background_tasks.add_task(LOG.append, "injected")
        return JSONResponse({"own": True}, background=BackgroundTask(LOG.append, "own"))

    @app.post("/bg/204", status_code=204)
    def bg_204(background_tasks: BackgroundTasks):
        background_tasks.add_task(LOG.append, "after204")

    @app.exception_handler(ResponseValidationError)
    async def response_validation_handler(request, exc):
        return JSONResponse(
            status_code=500,
            content={"response_validation_error": jsonable_encoder(exc.errors())},
        )


def plan_requests() -> None:
    for p in [
        "/m/same", "/m/dict", "/m/invalid_dict", "/m/submodel", "/m/invalid_model", "/m/no_model_dict",
        "/m/none_model", "/m/list", "/m/list_typed", "/m/list_empty", "/m/list_invalid", "/m/dict_of",
        "/m/nested", "/m/scalar_int", "/m/scalar_str", "/m/scalar_float", "/m/coerce", "/m/coerce_invalid",
        "/m/include", "/m/exclude", "/m/nested_include", "/m/nested_exclude", "/m/exclude_unset",
        "/m/exclude_unset_all", "/m/exclude_defaults", "/m/exclude_defaults_partial", "/m/exclude_none",
        "/m/exclude_none_no_model", "/m/include_no_model", "/m/float_default", "/m/float_class",
        "/m/float_no_model", "/m/unicode",
        "/s/201", "/s/201_model", "/s/change", "/s/change_none", "/s/204", "/s/204_dict", "/s/304",
        "/s/override_to_204", "/s/404", "/s/299", "/s/204_class", "/s/204_header",
        "/r/headers", "/r/cookies", "/r/header_model", "/r/header_html", "/r/header_204",
        "/r/direct_json", "/r/direct_response", "/r/direct_html", "/r/direct_redirect", "/r/direct_cookie",
        "/r/direct_204", "/r/direct_model", "/r/direct_status", "/r/direct_empty",
        "/c/html", "/c/plain", "/c/html_status", "/c/html_non_str", "/c/custom", "/c/custom_model",
        "/c/unicode_plain",
        "/e/http", "/e/http_headers", "/e/http_dict", "/e/http_none", "/e/http_model", "/e/boom",
    ]:
        case("GET", p)

    # body updates: PUT replaces, PATCH changes what was sent (the requests run in order)
    for item_id in ["foo", "bar", "baz"]:
        case("GET", f"/bu/items/{item_id}")
        case("GET", f"/bu/unset/{item_id}")
    case("PUT", "/bu/items/bar", json_body={"name": "Barz", "price": 3, "description": None})
    case("GET", "/bu/items/bar")
    case("PUT", "/bu/items/foo", json_body={})
    case("PUT", "/bu/items/foo", json_body={"price": "x", "tax": None, "tags": [1]})
    case("PUT", "/bu/items/foo", json_body={"name": 5, "description": 6, "tax": "t"})
    case("PUT", "/bu/items/foo", json_body=[])
    case("PUT", "/bu/items/foo", raw=b"", headers={"content-type": "application/json"})
    case("GET", "/bu/items/foo")
    for item_id, body in [
        ("foo", {"name": "Fooz", "description": "Item description", "price": 3, "tax": 10.5, "tags": ["tag1", "tag2"]}),
        ("bar", {"name": "Barz"}),
        ("baz", {"description": None}),
        ("baz", {}),
        ("bar", {"tags": []}),
        ("bar", {"price": None, "tax": 1}),
        ("bar", {"tax": None}),
        ("bar", {"price": "abc", "name": 5, "tags": [1]}),
    ]:
        case("PATCH", f"/bu/items/{item_id}", json_body=body)
        case("GET", f"/bu/items/{item_id}")
        case("GET", f"/bu/unset/{item_id}")
    case("PATCH", "/bu/patch_unset/foo", json_body={"name": "A"})
    case("PATCH", "/bu/patch_unset/foo", json_body={"description": None, "tax": 2})
    case("PATCH", "/bu/patch_unset/baz", json_body={})
    for body in [
        {}, {"name": None}, {"name": "x", "tax": 10.5, "tags": []}, {"name": "x", "description": None, "price": None},
        {"tax": 11, "tags": ["a"], "price": 0}, {"description": "", "price": 0.0},
    ]:
        for path in ["echo", "echo_unset", "echo_unset_none", "echo_unset_defaults", "echo_defaults", "echo_none"]:
            case("POST", f"/bu/{path}", json_body=body)
    for body in [
        {}, {"owner": None}, {"owner": {"name": "A"}}, {"owner": {}, "items": []},
        {"owner": {"name": None, "tax": 10.5}, "items": [{"name": "B", "tax": 3}, {}, {"description": None}], "label": None},
        {"items": [{"price": 1}], "label": "L"},
        {"owner": {"price": "x"}, "items": [{"name": 1}, {"tax": None}]},
        {"owner": 5, "items": {}},
    ]:
        for path in ["basket", "basket_unset", "basket_unset_none", "basket_defaults"]:
            case("POST", f"/bu/{path}", json_body=body)
    case("POST", "/bu/items_unset", json_body=[{"name": "a"}, {}, {"tags": [], "price": 1}, {"tax": None}])
    case("POST", "/bu/items_unset", json_body=[])
    for p in ["built", "built_unset", "built_defaults", "built_none", "built_unset_none", "built_set_default",
              "built_set_default_defaults", "built_empty", "built_empty_unset", "built_wide", "built_wide_unset",
              "built_checked", "built_checked_unset", "built_basket",
              "built_basket_unset", "built_basket_defaults"]:
        case("GET", f"/bu/{p}")
    for p in ["dict_unset", "dict_all", "dict_unset_null", "dict_list_unset"]:
        case("GET", f"/bu/{p}")

    # method not allowed: API routes do not answer HEAD
    case("HEAD", "/m/same")
    case("POST", "/m/same")

    # validation and parsing errors
    case("GET", "/e/validation")
    case("GET", "/e/validation?x=abc")
    case("GET", "/e/validation?x=3")
    case("POST", "/e/validation_body", json_body={"n": 1, "label": "a"})
    case("POST", "/e/validation_body", json_body={"n": "x", "label": 1})
    case("POST", "/e/validation_body", raw=b"{not json", headers={"content-type": "application/json"})
    case("POST", "/e/validation_body", raw=b"\xc3\x28", headers={"content-type": "application/json"})
    case("POST", "/e/validation_body", raw=b"", headers={"content-type": "application/json"})
    case("POST", "/e/validation_body", raw=b"plain", headers={"content-type": "text/plain"})
    case("POST", "/e/order?q=abc", raw=b"{not json", headers={"content-type": "application/json"})
    case("POST", "/e/order?q=abc", json_body={"n": "x"})
    case("POST", "/e/order?q=1", json_body={"n": 1, "label": "l"})

    # background tasks: the log is read last
    case("POST", "/bg/add?x=1")
    case("POST", "/bg/add?x=2")
    case("POST", "/bg/add?x=bad")
    case("POST", "/bg/direct")
    case("POST", "/bg/own")
    case("POST", "/bg/204")
    case("GET", "/bg/log")


def run(client: TestClient, r: dict[str, Any]) -> dict[str, Any]:
    kw: dict[str, Any] = {"headers": r["headers"]}
    if r["json"] is not None:
        kw["json"] = r["json"]
    elif r["raw"] is not None:
        kw["content"] = r["raw"]
    resp = client.request(r["method"], r["url"], **kw)
    headers = []
    for k, v in resp.headers.raw:
        k = k.decode("latin-1")
        if k in ("date", "server"):
            continue
        headers.append([k, v.decode("latin-1")])
    out = {"method": r["method"], "url": r["url"], "req_headers": r["headers"], "status": resp.status_code,
           "headers": headers}
    if r["json"] is not None:
        out["req_json"] = r["json"]
    if r["raw"] is not None:
        out["req_raw"] = base64.b64encode(r["raw"]).decode()
    try:
        out["body"] = resp.content.decode("utf-8")
    except UnicodeDecodeError:
        out["body_b64"] = base64.b64encode(resp.content).decode()
    return out


def main(out_path: str) -> None:
    app = FastAPI()
    build(app)
    plan_requests()
    client = TestClient(app, raise_server_exceptions=False, follow_redirects=False)
    results = [run(client, r) for r in requests]
    import fastapi

    doc = {"fastapi": fastapi.__version__, "results": results}
    data = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(results)} requests -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "response_golden.json.gz")
