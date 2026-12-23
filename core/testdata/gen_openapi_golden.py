#!/usr/bin/env python3
"""Generate core/testdata/openapi_golden.json.gz: the OpenAPI document real FastAPI builds.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && PYTHONHASHSEED=0 uv run --frozen python -I ../../core/testdata/gen_openapi_golden.py ../../core/testdata/openapi_golden.json.gz

Every case is a small FastAPI 0.168.4 app. The script records json.dumps(app.openapi()) with
the separators and ensure_ascii of Starlette's JSONResponse (what GET /openapi.json answers),
so a byte comparison also checks the order of every key. A case that has a root_path also
records what GET /openapi.json answers with that root_path (the servers rule of
FastAPI.setup).

The Go test (openapi_golden_test.go) declares the same apps, by case name, with typed
handlers and compares App.OpenAPIJSON with the recorded bytes. Every route of a case has one
method only: FastAPI keeps the methods in a set, so the order of several methods is not
defined.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import gzip
import io
import json
import sys
import warnings
from enum import Enum
from collections.abc import AsyncIterable
from typing import Annotated, Any, Literal

sys.dont_write_bytecode = True

from fastapi import (  # noqa: E402
    APIRouter,
    WebSocket,
    Body,
    Cookie,
    Depends,
    FastAPI,
    File,
    Form,
    Header,
    Path,
    Query,
    Response,
    UploadFile,
)
from fastapi.responses import FileResponse, HTMLResponse, JSONResponse, PlainTextResponse, RedirectResponse, StreamingResponse
from fastapi.sse import EventSourceResponse, ServerSentEvent  # noqa: E402
from pydantic import BaseModel, ConfigDict, Field  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

warnings.simplefilter("ignore")


# ---- models -----------------------------------------------------------------


class Item(BaseModel):
    name: str
    description: str | None = None
    price: float
    tax: float | None = None


class User(BaseModel):
    username: str
    full_name: str | None = None


class Message(BaseModel):
    message: str


class Image(BaseModel):
    url: str
    name: str


class Offer(BaseModel):
    name: str
    description: str | None = None
    price: float
    items: list[Item]


class FieldItem(BaseModel):
    name: str
    description: str | None = Field(default=None, title="The description of the item", max_length=300)
    price: float = Field(gt=0, description="The price must be greater than zero")
    tax: float | None = None


class ItemD(BaseModel):
    name: str
    tax: float = 10.5
    tags: list[str] = []


class Strict(BaseModel):
    model_config = ConfigDict(extra="forbid")

    limit: int = Field(100, gt=0, le=100)
    offset: int = Field(0, ge=0)
    tags: list[str] = []


class Documented(BaseModel):
    """A documented model.

    Only the first paragraph... \f this is cut"""

    name: str


class ModelName(str, Enum):
    alexnet = "alexnet"
    resnet = "resnet"
    lenet = "lenet"


class Choice(str, Enum):
    a = "a"
    b = "b"


class Page(BaseModel):
    items: list[Item]
    total: int


class QueryModel(BaseModel):
    q: str | None = None
    limit: int = Field(100, gt=0, le=100)
    tags: list[str] = []


class HeaderModel(BaseModel):
    host: str
    save_data: bool
    if_modified_since: str | None = None
    x_tag: list[str] = []


class CookieModel(BaseModel):
    session_id: str
    fatebook_tracker: str | None = None
    googall_tracker: str | None = None


class FormModel(BaseModel):
    username: str
    password: str


class Invoice(BaseModel):
    id: str
    title: str | None = None
    customer: str
    total: float


class InvoiceEvent(BaseModel):
    description: str
    paid: bool


class InvoiceEventReceived(BaseModel):
    ok: bool


class Subscription(BaseModel):
    username: str
    monthly_fee: float
    start_date: str


class Tree(BaseModel):
    name: str
    children: list["Tree"] = []


# ---- the cases ------------------------------------------------------------------

cases: dict[str, Any] = {}


def case(fn):
    cases[fn.__name__] = fn
    return fn


@case
def basic():
    app = FastAPI()

    @app.get("/")
    async def root():
        return {"message": "Hello World"}

    @app.post("/items/")
    async def create_item(item: Item) -> Item:
        return item

    return app


@case
def info():
    app = FastAPI(
        title="ChimichangApp",
        summary="Deadpool's favorite app. Nuff said.",
        description="ChimichangApp API helps you do awesome stuff. :rocket:",
        version="0.0.1",
        terms_of_service="http://example.com/terms/",
        contact={"name": "Deadpoolio the Amazing", "url": "http://x-force.example.com/contact/", "email": "dp@x-force.example.com"},
        license_info={"name": "Apache 2.0", "url": "https://www.apache.org/licenses/LICENSE-2.0.html"},
        openapi_tags=[
            {"name": "users", "description": "Operations with users. The **login** logic is also here."},
            {"name": "items", "description": "Manage items. So _fancy_ they have their own docs.",
             "externalDocs": {"description": "Items external docs", "url": "https://fastapi.tiangolo.com/"}},
        ],
        openapi_external_docs={"description": "More docs", "url": "https://example.com/docs"},
        servers=[
            {"url": "https://stag.example.com", "description": "Staging environment"},
            {"url": "https://prod.example.com", "description": "Production environment"},
        ],
    )

    @app.get("/users/", tags=["users"])
    async def read_users():
        return [{"name": "Harry"}]

    @app.get("/items/", tags=["items"])
    async def read_items():
        return [{"name": "Wand"}]

    return app


@case
def path_params():
    app = FastAPI()

    @app.get("/items/{item_id}")
    async def read_item(item_id: int):
        return {}

    @app.get("/files/{file_path:path}")
    async def read_file(file_path: str):
        return {}

    @app.get("/models/{model_name}")
    async def get_model(model_name: ModelName):
        return {}

    @app.get("/validated/{item_id}")
    async def read_validated(
        item_id: Annotated[int, Path(title="The ID of the item to get", description="An id", ge=1, le=1000)],
    ):
        return {}

    @app.get("/floats/{size}")
    async def read_float(size: Annotated[float, Path(gt=0, lt=10.5)]):
        return {}

    @app.get("/users/{user_id}/items/{item_id}")
    async def read_user_item(user_id: int, item_id: str, q: str | None = None, short: bool = False):
        return {}

    return app


@case
def query_params():
    app = FastAPI()

    @app.get("/items/")
    async def read_items(skip: int = 0, limit: int = 10):
        return {}

    @app.get("/optional/")
    async def read_optional(q: str | None = None, needy: str = Query(), flag: bool = False):
        return {}

    @app.get("/validated/")
    async def read_validated(
        q: Annotated[
            str | None,
            Query(
                alias="item-query",
                title="Query string",
                description="Query string for the items to search in the database that have a good match",
                min_length=3,
                max_length=50,
                pattern="^fixedquery$",
                deprecated=True,
            ),
        ] = None,
        hidden_query: Annotated[str | None, Query(include_in_schema=False)] = None,
    ):
        return {}

    @app.get("/lists/")
    async def read_lists(
        required_list: Annotated[list[str], Query(min_length=1)],
        q: Annotated[list[str] | None, Query()] = None,
        ids: Annotated[list[int], Query()] = [],
    ):
        return {}

    @app.get("/numbers/")
    async def read_numbers(
        a: Annotated[int, Query(ge=1, le=10)] = 5,
        b: Annotated[float, Query(gt=0.5, lt=9.5, multiple_of=0.5)] = 1.0,
        c: Annotated[int | None, Query(gt=0)] = None,
        examples: Annotated[str, Query(examples=["foo", "bar"])] = "x",
        choice: Choice = Choice.a,
        tag: Annotated[str, Query(max_length=5)] = "abc",
        mode: Literal["fast", "slow"] = "fast",
        when: Annotated[str | None, Query(json_schema_extra={"format": "date-time"})] = None,
    ):
        return {}

    return app


@case
def header_cookie_params():
    app = FastAPI()

    @app.get("/headers/")
    async def read_headers(
        required_header: Annotated[str, Header()],
        user_agent: Annotated[str | None, Header()] = None,
        x_token: Annotated[list[str] | None, Header()] = None,
        strange_header: Annotated[str | None, Header(convert_underscores=False)] = None,
        explicit: Annotated[str, Header(alias="X-Explicit", description="explicit alias")] = "d",
    ):
        return {}

    @app.get("/cookies/")
    async def read_cookies(
        needed: Annotated[str, Cookie(title="Needed cookie")],
        ads_id: Annotated[str | None, Cookie()] = None,
        session: Annotated[int, Cookie(ge=0)] = 0,
    ):
        return {}

    return app


@case
def param_models():
    app = FastAPI()

    @app.get("/query/")
    async def read_query(q: Annotated[QueryModel, Query()]):
        return {}

    @app.get("/header/")
    async def read_header(h: Annotated[HeaderModel, Header()]):
        return {}

    @app.get("/cookie/")
    async def read_cookie(c: Annotated[CookieModel, Cookie()]):
        return {}

    @app.get("/strict/")
    async def read_strict(s: Annotated[Strict, Query()]):
        return {}

    @app.get("/optional/")
    async def read_optional(q: Annotated[QueryModel | None, Query()] = None, extra: str = "x"):
        return {}

    return app


@case
def body_single():
    app = FastAPI()

    @app.post("/items/", response_model=Item)
    async def create_item(item: Item):
        return item

    @app.put("/items/{item_id}")
    async def update_item(item_id: int, item: Item, q: str | None = None):
        return {}

    @app.post("/optional/")
    async def optional_body(item: Item | None = None):
        return {}

    @app.post("/list/")
    async def list_body(images: list[Image]):
        return {}

    @app.post("/weights/")
    async def dict_body(weights: dict[str, float]):
        return {}

    @app.post("/scalar/")
    async def scalar_body(ids: Annotated[list[int], Body(min_length=1)]):
        return {}

    @app.post("/offers/")
    async def create_offer(offer: Offer):
        return offer

    @app.post("/fields/")
    async def create_field_item(item: FieldItem):
        return item

    @app.post("/trees/")
    async def create_tree(tree: Tree):
        return tree

    @app.post("/documented/")
    async def create_documented(doc: Documented):
        return doc

    return app


@case
def body_multiple():
    app = FastAPI()

    @app.put("/items/{item_id}")
    async def update_item(item_id: int, item: Item, user: User):
        return {}

    @app.put("/singular/{item_id}")
    async def update_singular(item_id: int, item: Item, user: User, importance: Annotated[int, Body()]):
        return {}

    @app.put("/embed/{item_id}")
    async def update_embed(item_id: int, item: Annotated[Item, Body(embed=True)]):
        return {}

    @app.put("/optional/{item_id}")
    async def update_optional(
        item_id: int, item: Item | None = None, user: User | None = None, q: str | None = None
    ):
        return {}

    @app.put("/mixed/{item_id}")
    async def update_mixed(
        item: Item,
        importance: Annotated[int, Body(gt=0, description="how important", title="Importance")],
        note: Annotated[str | None, Body()] = None,
    ):
        return {}

    return app


@case
def forms_files():
    app = FastAPI()

    @app.post("/login/")
    async def login(username: Annotated[str, Form()], password: Annotated[str, Form()]):
        return {}

    @app.post("/form-model/")
    async def form_model(data: Annotated[FormModel, Form()]):
        return {}

    @app.post("/files/")
    async def create_file(file: Annotated[bytes, File()]):
        return {}

    @app.post("/files-many/")
    async def create_files(files: Annotated[list[bytes], File(description="Multiple files as bytes")]):
        return {}

    @app.post("/uploadfile/")
    async def create_upload_file(file: UploadFile):
        return {}

    @app.post("/uploadfile-described/")
    async def create_upload_file_described(
        file: Annotated[UploadFile, File(description="A file read as UploadFile")]
    ):
        return {}

    @app.post("/uploadfiles/")
    async def create_upload_files(files: list[UploadFile]):
        return {}

    @app.post("/optional-file/")
    async def optional_file(file: UploadFile | None = None):
        return {}

    @app.post("/form-and-file/")
    async def form_and_file(
        file: Annotated[bytes, File()], fileb: Annotated[UploadFile, File()], token: Annotated[str, Form()]
    ):
        return {}

    @app.post("/form-defaults/")
    async def form_defaults(
        name: Annotated[str, Form(min_length=2)] = "xx", tags: Annotated[list[str], Form()] = []
    ):
        return {}

    return app


@case
def responses():
    app = FastAPI()

    @app.get("/items/", response_model=list[Item])
    async def read_items():
        return []

    @app.get("/items/{item_id}", response_model=Item)
    async def read_item(item_id: int):
        return {}

    @app.get("/typed/")
    async def read_typed() -> Page:
        return Page(items=[], total=0)

    @app.get("/scalars/")
    async def read_scalar() -> int:
        return 1

    @app.get("/dict/")
    async def read_dict() -> dict[str, int]:
        return {}

    @app.get("/none/", response_model=None)
    async def read_none():
        return {}

    @app.post("/created/", status_code=201)
    async def created():
        return {}

    @app.delete("/deleted/{item_id}", status_code=204)
    async def deleted(item_id: int):
        return None

    @app.get("/described/", response_model=Message, response_description="The message")
    async def described():
        return {}

    @app.get("/not-modified/", status_code=304)
    async def not_modified():
        return None

    @app.get("/range/", status_code=206)
    async def partial():
        return {}

    return app


@case
def responses_extra():
    app = FastAPI()

    @app.get(
        "/items/{item_id}",
        response_model=Item,
        responses={
            404: {"model": Message, "description": "The item was not found"},
            403: {"description": "Forbidden"},
            "4XX": {"model": Message},
            "default": {"description": "Anything else"},
            200: {"description": "Item requested by ID", "content": {"image/png": {}}},
        },
    )
    async def read_item(item_id: str):
        return {}

    @app.get("/plain/", responses={404: {"model": Message}, 500: {"model": list[Message]}})
    async def read_plain():
        return {}

    @app.get("/override-422/{item_id}", responses={422: {"description": "My validation error"}})
    async def override_422(item_id: int):
        return {}

    @app.get("/range-422/{item_id}", responses={"4XX": {"description": "Client error"}})
    async def range_422(item_id: int):
        return {}

    @app.get("/status-text/", responses={301: {"description": ""}, 418: {}, 413: {}, 422: {}, 299: {}})
    async def status_text():
        return {}

    @app.get(
        "/extra-content/",
        responses={
            200: {"content": {"application/json": {"example": {"id": "bar"}}}},
            201: {"headers": {"X-Rate": {"schema": {"type": "integer"}}}, "description": "Created"},
        },
    )
    async def extra_content():
        return {}

    return app


@case
def operation_config():
    app = FastAPI()

    @app.post(
        "/items/",
        response_model=Item,
        tags=["items", "write"],
        summary="Create an item",
        description="Create an item with all the information:\n\n- **name**\n- **price**\n\f\nthis part is cut",
        response_description="The created item",
        operation_id="create-it",
        deprecated=True,
    )
    async def create_item(item: Item):
        return item

    @app.get("/plain/", tags=["items"])
    async def read_plain_items():
        return []

    @app.get("/internal/", include_in_schema=False)
    async def internal():
        return {}

    @app.get("/same/{item_id}")
    async def same_path_get(item_id: int):
        return {}

    @app.put("/same/{item_id}")
    async def same_path_put(item_id: int):
        return {}

    return app


@case
def routers():
    app = FastAPI(responses={500: {"description": "App error"}})

    users = APIRouter(prefix="/users", tags=["users"], responses={404: {"description": "Not found"}})

    @users.get("/")
    async def read_users():
        return []

    @users.get("/{username}", tags=["detail"], responses={404: {"model": Message}})
    async def read_user(username: str):
        return {}

    items = APIRouter(deprecated=True)

    @items.post("/", response_model=Item)
    async def create_item(item: Item):
        return item

    hidden = APIRouter()

    @hidden.get("/hidden/")
    async def read_hidden():
        return {}

    admin = APIRouter()

    @admin.get("/")
    async def admin_root():
        return {}

    @admin.post("/", include_in_schema=False)
    async def admin_hidden():
        return {}

    app.include_router(users)
    app.include_router(items, prefix="/items", tags=["items"], responses={418: {"description": "Teapot"}})
    app.include_router(hidden, include_in_schema=False)
    app.include_router(admin, prefix="/admin", tags=["admin"], responses={500: {"description": "Inner error"}})

    return app


def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100):
    return {"q": q, "skip": skip, "limit": limit}


def verify_token(x_token: Annotated[str, Header()]):
    return x_token


def another_commons(q: Annotated[str, Query(description="required here")], page: int = 1):
    return q


class CommonQueryParams:
    def __init__(self, q: str | None = None, skip: int = 0, limit: int = 100):
        self.q = q
        self.skip = skip
        self.limit = limit


def sub_dependency(token: Annotated[str, Header()], commons: Annotated[dict, Depends(common_parameters)]):
    return token


@case
def dependencies():
    app = FastAPI()

    @app.get("/items/")
    async def read_items(commons: Annotated[dict, Depends(common_parameters)]):
        return commons

    @app.get("/users/")
    async def read_users(commons: Annotated[dict, Depends(common_parameters)], extra: int = 1):
        return commons

    @app.get("/classes/")
    async def read_classes(commons: Annotated[CommonQueryParams, Depends()]):
        return {}

    @app.get("/with-dependencies/", dependencies=[Depends(verify_token)])
    async def with_dependencies():
        return {}

    @app.get("/nested/")
    async def nested(token: Annotated[str, Depends(sub_dependency)]):
        return token

    @app.get("/duplicate/")
    async def duplicate(
        a: Annotated[dict, Depends(common_parameters)], b: Annotated[str, Depends(another_commons)]
    ):
        return {}

    @app.get("/duplicate-reversed/")
    async def duplicate_reversed(
        b: Annotated[str, Depends(another_commons)], a: Annotated[dict, Depends(common_parameters)]
    ):
        return {}

    @app.get("/twice/")
    async def twice(
        a: Annotated[dict, Depends(common_parameters)],
        b: Annotated[dict, Depends(common_parameters, use_cache=False)],
    ):
        return {}

    return app


@case
def app_dependencies():
    app = FastAPI(dependencies=[Depends(verify_token)])

    @app.get("/items/")
    async def read_items(q: str | None = None):
        return {}

    @app.get("/plain/")
    async def read_plain():
        return {}

    return app


def invoice_callback_router():
    router = APIRouter()

    @router.post("{$callback_url}/invoices/{$request.body.id}")
    def invoice_notification(body: InvoiceEvent):
        pass

    return router


@case
def callbacks():
    invoices_callback_router = APIRouter()

    @invoices_callback_router.post("{$callback_url}/invoices/{$request.body.id}", response_model=InvoiceEventReceived)
    def invoice_notification(body: InvoiceEvent):
        pass

    @invoices_callback_router.get("{$callback_url}/status/{$request.body.id}", include_in_schema=False)
    def hidden_status():
        pass

    app = FastAPI()

    @app.post("/invoices/", callbacks=invoices_callback_router.routes)
    def create_invoice(invoice: Invoice, callback_url: str | None = None):
        return {"msg": "Invoice received"}

    @app.get("/plain/")
    def plain():
        return {}

    return app


@case
def webhooks():
    app = FastAPI()

    @app.webhooks.post("new-subscription")
    def new_subscription(body: Subscription):
        """
        When a new user subscribes to your service we'll send you a POST request with this
        data to the URL that you register for the event in the admin dashboard.
        """

    @app.webhooks.get("ping", tags=["health"], summary="Ping")
    def ping(token: Annotated[str, Header()]):
        pass

    @app.get("/users/")
    def read_users():
        return ["Rick", "Morty"]

    return app


@case
def openapi_extra():
    app = FastAPI()

    @app.get(
        "/items/",
        openapi_extra={
            "x-aperture-labs-portal": "blue",
            "tags": ["extra"],
            "responses": {"200": {"description": "Overwritten"}, "X-custom": {"description": "c"}},
        },
    )
    async def read_items():
        return []

    @app.post(
        "/yaml/",
        openapi_extra={
            "requestBody": {
                "content": {"application/x-yaml": {"schema": {"required": ["name", "tags"], "type": "object"}}},
                "required": True,
            }
        },
    )
    async def yaml_items():
        return {}

    @app.post(
        "/merge/",
        tags=["a"],
        openapi_extra={"tags": ["b"], "parameters": [{"in": "query", "name": "x", "schema": {"type": "string"}}]},
    )
    async def merge(q: str | None = None, item: Item | None = None):
        return {}

    return app


@case
def response_classes():
    app = FastAPI()

    @app.get("/html/", response_class=HTMLResponse)
    async def html():
        return "<p>x</p>"

    @app.get("/text/", response_class=PlainTextResponse)
    async def text():
        return "x"

    @app.get("/raw/", response_class=Response)
    async def raw():
        return Response(content="x")

    @app.get("/json/", response_class=JSONResponse, response_model=Item)
    async def json_response():
        return {}

    @app.get("/html-model/", response_class=HTMLResponse, response_model=Item)
    async def html_model():
        return {}

    return app


@case
def streams():
    app = FastAPI()

    @app.get("/jsonl/")
    async def jsonl() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/jsonl-untyped/")
    async def jsonl_untyped():
        yield {"a": 1}

    @app.get("/sse/", response_class=EventSourceResponse)
    async def sse() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/sse-untyped/", response_class=EventSourceResponse)
    async def sse_untyped():
        yield "x"

    @app.get("/sse-events/", response_class=EventSourceResponse)
    async def sse_events() -> AsyncIterable[ServerSentEvent]:
        yield ServerSentEvent(data="x")

    @app.get("/raw-stream/", response_class=StreamingResponse)
    async def raw_stream():
        yield b"x"

    @app.post("/sse-post/", response_class=EventSourceResponse)
    async def sse_post(item: Item) -> AsyncIterable[Message]:
        yield Message(message="x")

    return app


@case
def get_with_body():
    app = FastAPI()

    @app.get("/get-body/")
    async def get_body(item: Item):
        return {}

    @app.delete("/delete-body/")
    async def delete_body(item: Item):
        return {}

    @app.head("/head-body/")
    async def head_body(item: Item):
        return {}

    @app.options("/options-body/")
    async def options_body(item: Item):
        return {}

    @app.trace("/trace-body/")
    async def trace_body(item: Item):
        return {}

    @app.patch("/patch-body/")
    async def patch_body(item: Item):
        return {}

    return app


@case
def unique_id():
    def custom_generate_unique_id(route):
        return f"{route.tags[0]}-{route.name}"

    app = FastAPI(generate_unique_id_function=custom_generate_unique_id)

    @app.post("/items/", response_model=Item, tags=["items"])
    async def create_item(item: Item):
        return item

    @app.get("/items/", tags=["items"], response_model=list[Item])
    async def get_items():
        return []

    @app.post("/users/", tags=["users"], response_model=User)
    async def create_user(user: User, other: Item):
        return user

    return app


@case
def separate_true():
    app = FastAPI()

    @app.post("/items/", response_model=ItemD)
    async def create_item(item: ItemD):
        return item

    @app.get("/items/", response_model=list[ItemD])
    async def read_items():
        return []

    return app


@case
def separate_false():
    app = FastAPI(separate_input_output_schemas=False)

    @app.post("/items/", response_model=ItemD)
    async def create_item(item: ItemD):
        return item

    @app.get("/items/", response_model=list[ItemD])
    async def read_items():
        return []

    return app


@case
def same_param_twice():
    app = FastAPI()

    @app.get("/items/{item_id}")
    async def read_item(
        item_id: int,
        dup: Annotated[dict, Depends(common_parameters)],
        other: Annotated[str, Depends(another_commons)],
    ):
        return {}

    return app


@case
def hidden_params_only():
    app = FastAPI()

    @app.get("/hidden/")
    async def hidden(q: Annotated[str | None, Query(include_in_schema=False)] = None):
        return {}

    @app.get("/none/")
    async def none():
        return {}

    return app


@case
def paths_merge():
    app = FastAPI()

    @app.get("/a/{x}")
    async def get_a(x: int):
        return {}

    @app.post("/a/{x}")
    async def post_a(x: int, item: Item):
        return {}

    @app.get("/a/{y}")
    async def get_a_other(y: str):
        return {}

    return app


# ---- cases added by the review of P4-02 ---------------------------------------------


class ValidationError(BaseModel):
    reason: str


class HTTPValidationError(BaseModel):
    code: int


class Other(BaseModel):
    code: int | None = None


@case
def validation_names():
    app = FastAPI()

    @app.post("/a/{item_id}", response_model=ValidationError)
    async def a(item_id: int, body: HTTPValidationError):
        return {}

    return app


@case
def form_models():
    app = FastAPI()

    @app.post("/opt/")
    async def opt(data: Annotated[FormModel | None, Form()] = None):
        pass

    @app.post("/multi/")
    async def multi(data: Annotated[FormModel, Form()], token: Annotated[str, Form()]):
        pass

    @app.post("/multi-opt/")
    async def multi_opt(token: Annotated[str, Form()], data: Annotated[FormModel | None, Form()] = None):
        pass

    @app.post("/strict-opt/")
    async def strict_opt(data: Annotated[Strict | None, Form()] = None):
        pass

    @app.post("/twice/")
    async def twice(a: Annotated[FormModel, Form()], b: Annotated[Other, Form()]):
        pass

    @app.post("/req-null/")
    async def req_null(data: Annotated[FormModel | None, Form()]):
        pass

    return app


@case
def callback_body_only():
    cb = APIRouter()

    @cb.post("{$callback_url}/events")
    def notify(body: InvoiceEvent):
        pass

    app = FastAPI()

    @app.post("/subscribe/", callbacks=cb.routes)
    def subscribe():
        return {}

    return app


def body_dep_a(item: Annotated[Item, Body(embed=True)]):
    return item


def body_dep_b(item: Annotated[Item, Body(embed=True)]):
    return item


@case
def body_dup_names():
    app = FastAPI()

    @app.post("/dup/")
    async def dup(
        a: Annotated[Item, Depends(body_dep_a)],
        b: Annotated[Item, Depends(body_dep_b)],
        user: User,
    ):
        return {}

    return app


@case
def default_responses():
    app = FastAPI()

    @app.get("/x/", responses={"default": {}, "1XX": {}, "5XX": {"description": "Server"}, "2XX": {}, 303: {}})
    async def x():
        return {}

    return app


@case
def websocket_route():
    app = FastAPI()

    @app.websocket("/ws")
    async def ws(websocket: WebSocket):
        await websocket.accept()

    @app.get("/http/")
    async def http_route():
        return {}

    return app


@case
def hidden_router():
    app = FastAPI()
    hidden = APIRouter(include_in_schema=False)

    @hidden.get("/hidden/")
    async def read_hidden(q: str | None = None):
        return {}

    shown = APIRouter()

    @shown.get("/shown/")
    async def read_shown():
        return {}

    app.include_router(hidden)
    app.include_router(shown, prefix="/s")
    app.include_router(shown, prefix="/t", include_in_schema=False)
    return app


@case
def response_class_files():
    app = FastAPI()

    @app.get("/redirect/", response_class=RedirectResponse)
    async def redirect():
        return "/x"

    @app.get("/redirect-302/", response_class=RedirectResponse, status_code=302)
    async def redirect_302():
        return "/x"

    @app.get("/file/", response_class=FileResponse)
    async def file():
        return "/tmp/x"

    @app.get("/file-206/", response_class=FileResponse, status_code=206)
    async def file_206():
        return "/tmp/x"

    return app


@case
def openapi_examples():
    app = FastAPI()
    ex = {
        "normal": {"summary": "A normal example", "description": "A **normal** item.", "value": "foo"},
        "other": {"summary": "Other", "value": "bar"},
    }
    item_ex = {
        "normal": {"summary": "A normal example", "value": {"name": "Foo", "price": 35.4}},
        "invalid": {"summary": "Invalid", "description": "rejected", "value": {"name": "Baz", "price": "x"}},
    }

    @app.put("/items/{item_id}")
    async def update_item(
        *,
        item_id: Annotated[int, Path(openapi_examples={"one": {"value": 1}, "two": {"value": 2}})],
        q: Annotated[str | None, Query(openapi_examples=ex)] = None,
        x_token: Annotated[str | None, Header(openapi_examples=ex)] = None,
        session: Annotated[str | None, Cookie(openapi_examples=ex)] = None,
        item: Annotated[Item, Body(openapi_examples=item_ex)],
    ):
        return {}

    @app.put("/embedded/")
    async def embedded(
        item: Annotated[Item, Body(openapi_examples=item_ex)],
        user: Annotated[User, Body(openapi_examples=item_ex)],
    ):
        return {}

    return app


class BuItem(BaseModel):
    name: str | None = None
    description: str | None = None
    price: float | None = None
    tax: float = 10.5
    tags: list[str] = []


class BuBasket(BaseModel):
    owner: BuItem | None = None
    items: list[BuItem] = []
    label: str | None = None


@case
def body_updates():
    """docs_src/body_updates/tutorial002, with a model that holds models and exclude_unset."""
    app = FastAPI()

    @app.get("/items/{item_id}", response_model=BuItem)
    async def read_item(item_id: str):
        return {}

    @app.put("/items/{item_id}", response_model=BuItem)
    async def put_item(item_id: str, item: BuItem):
        return {}

    @app.patch("/items/{item_id}")
    async def update_item(item_id: str, item: BuItem) -> BuItem:
        return item

    @app.post("/baskets/", response_model=BuBasket, response_model_exclude_unset=True)
    async def create_basket(basket: BuBasket):
        return basket

    @app.patch("/baskets/{basket_id}")
    async def update_basket(basket_id: int, basket: BuBasket | None = None) -> BuBasket:
        return basket

    return app


# ---- special responses and streams (P4-03) -----------------------------------------


class JsonApiResponse(JSONResponse):
    media_type = "application/vnd.api+json"


class PDFResponse(Response):
    media_type = "application/pdf"


class Error(BaseModel):
    status: str
    title: str


class JsonApiError(BaseModel):
    errors: list[Error]


@case
def special_responses():
    app = FastAPI()

    @app.get("/model-none/", response_model=None)
    async def model_none() -> Item:
        return Item(name="a", price=1.0)

    @app.get("/direct-json/")
    async def direct_json() -> JSONResponse:
        return JSONResponse({})

    @app.get("/direct-html/")
    async def direct_html() -> HTMLResponse:
        return HTMLResponse("x")

    @app.get("/direct-response/")
    async def direct_response() -> Response:
        return Response()

    @app.get("/direct-stream/")
    async def direct_stream() -> StreamingResponse:
        return StreamingResponse(iter([b"x"]))

    @app.get("/direct-file/")
    async def direct_file() -> FileResponse:
        return FileResponse("/tmp/x")

    @app.get("/direct-html-class/", response_class=HTMLResponse)
    async def direct_html_class() -> HTMLResponse:
        return HTMLResponse("x")

    @app.get("/direct-with-extra/", responses={404: {"model": Message}})
    async def direct_with_extra() -> JSONResponse:
        return JSONResponse({})

    @app.get("/html-extra/", response_class=HTMLResponse, responses={404: {"model": Message}})
    async def html_extra():
        return "x"

    @app.head("/head/")
    async def head_plain():
        return None

    @app.head("/head-model/", response_model=Item)
    async def head_model():
        return {}

    @app.head("/head-204/", status_code=204)
    async def head_204() -> None:
        return None

    @app.delete("/nc-204/", status_code=204, response_class=Response)
    async def nc_204() -> None:
        return None

    @app.get("/nc-304/", status_code=304, responses={200: {"model": Item}})
    async def nc_304() -> None:
        return None

    @app.get("/nc-205/", status_code=205)
    async def nc_205() -> None:
        return None

    @app.post("/nc-204-extra/", status_code=204, responses={500: {"model": Message}, "4XX": {"description": "Client"}})
    async def nc_204_extra() -> None:
        return None

    @app.get("/vnd/", response_class=JsonApiResponse, response_model=Item,
             responses={500: {"description": "Error", "model": JsonApiError}})
    async def vnd():
        return {}

    @app.get("/vnd-204/", status_code=204, response_class=JsonApiResponse,
             responses={500: {"description": "Error", "model": JsonApiError}})
    async def vnd_204():
        pass

    @app.get("/classless/", response_class=Response, responses={500: {"description": "Error", "model": JsonApiError}})
    async def classless():
        pass

    @app.get("/pdf/", response_class=PDFResponse)
    async def pdf():
        return b""

    @app.get("/pdf-extra/", response_class=PDFResponse, responses={
        200: {"description": "The PDF", "content": {"application/pdf": {"schema": {"type": "string", "format": "binary"}}}}})
    async def pdf_extra():
        return b""

    @app.get("/image/", response_class=Response, responses={200: {"content": {"image/png": {}}, "description": "Return the image."}})
    async def image():
        return Response(b"", media_type="image/png")

    @app.get("/image-model/", response_model=Item,
             responses={200: {"content": {"image/png": {}}, "description": "Return the JSON item or an image."}})
    async def image_model():
        return {}

    @app.get("/binary/", response_class=Response, responses={
        200: {"content": {"application/octet-stream": {"schema": {"type": "string", "contentMediaType": "application/octet-stream"}}}}})
    async def binary():
        return Response(b"")

    @app.get("/model-content/", responses={404: {"model": Message, "content": {"text/plain": {"example": "x"}}}})
    async def model_content():
        return {}

    @app.get("/model-content-schema/", responses={404: {"model": Message, "content": {"application/json": {"schema": {"title": "T"}}}}})
    async def model_content_schema():
        return {}

    @app.get("/override-200/", response_model=Message, responses={200: {"model": Item, "description": "Overridden"}})
    async def override_200():
        return {}

    @app.get("/default-model/", responses={"default": {"model": Message}, "5XX": {"model": Message}})
    async def default_model():
        return {}

    @app.get("/default-422/{item_id}", responses={"default": {"description": "Anything"}})
    async def default_422(item_id: int):
        return {}

    return app


@case
def default_class_html():
    app = FastAPI(default_response_class=HTMLResponse)

    @app.get("/a/", response_model=Item)
    async def a():
        return {}

    @app.get("/b/", response_class=JSONResponse, response_model=Item)
    async def b():
        return {}

    router = APIRouter(default_response_class=PlainTextResponse)

    @router.get("/c/")
    async def c():
        return "x"

    app.include_router(router, prefix="/r")
    return app


@case
def default_class_sse():
    app = FastAPI(default_response_class=EventSourceResponse)

    @app.get("/stream/")
    async def stream() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    router = APIRouter(default_response_class=EventSourceResponse)

    @router.get("/stream/")
    async def router_stream() -> AsyncIterable[Message]:
        yield Message(message="x")

    app.include_router(router, prefix="/r")
    return app


SSE_ITEM = {
    "type": "object",
    "properties": {
        "data": {"type": "string"},
        "event": {"type": "string"},
        "id": {"type": "string"},
        "retry": {"type": "integer", "minimum": 0},
    },
}


@case
def stream_variants():
    app = FastAPI()

    @app.get("/jsonl-list/")
    async def jsonl_list() -> AsyncIterable[list[Item]]:
        yield []

    @app.get("/jsonl-int/")
    async def jsonl_int() -> AsyncIterable[int]:
        yield 1

    @app.get("/jsonl-str/")
    async def jsonl_str() -> AsyncIterable[str]:
        yield "x"

    @app.post("/jsonl-201/", status_code=201)
    async def jsonl_201() -> AsyncIterable[dict[str, str]]:
        yield {"message": "created"}

    @app.post("/sse-201/", response_class=EventSourceResponse, status_code=201)
    async def sse_201() -> AsyncIterable[dict[str, str]]:
        yield {"message": "created"}

    @app.get("/sse-int/", response_class=EventSourceResponse)
    async def sse_int() -> AsyncIterable[int]:
        yield 1

    @app.get("/sse-list/", response_class=EventSourceResponse)
    async def sse_list() -> AsyncIterable[list[Message]]:
        yield []

    @app.post("/raw-201/", response_class=StreamingResponse, status_code=201)
    async def raw_201() -> AsyncIterable[str]:
        yield "accepted"

    @app.get("/jsonl-204/", status_code=204)
    async def jsonl_204() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/sse-204/", response_class=EventSourceResponse, status_code=204)
    async def sse_204() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/jsonl-model/", response_model=Message)
    async def jsonl_model():
        yield {"message": "x"}

    @app.get("/jsonl-extra/", responses={404: {"model": Message}, 200: {"description": "My stream"}})
    async def jsonl_extra() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/sse-extra/", response_class=EventSourceResponse, responses={
        202: {"description": "Accepted", "content": {"text/event-stream": {"itemSchema": SSE_ITEM}}},
        404: {"model": Message},
    })
    async def sse_extra() -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    @app.get("/sse-params/{item_id}", response_class=EventSourceResponse)
    async def sse_params(item_id: int, q: str | None = None) -> AsyncIterable[Item]:
        yield Item(name="a", price=1.0)

    return app


# ---- recording ------------------------------------------------------------------

ROOT_PATH_CASES = {"info": "/api/v1", "basic": "/proxy/", "path_params": ""}


@case
def tuples():
    """tests/test_tuples.py: tuples of fixed length (prefixItems) in a model, a body and a form."""
    app = FastAPI()

    class ItemGroup(BaseModel):
        items: list[tuple[str, str]]

    class Coordinate(BaseModel):
        x: float
        y: float

    @app.post("/model-with-tuple/")
    def post_model_with_tuple(item_group: ItemGroup):
        return item_group

    @app.post("/tuple-of-models/")
    def post_tuple_of_models(square: tuple[Coordinate, Coordinate]):
        return square

    @app.post("/tuple-form/")
    def hello(values: tuple[int, int] = Form()):
        return values

    return app


@case
def duplicate_models():
    """tests/test_duplicate_models_openapi.py: a model used at several depths is defined once."""
    app = FastAPI()

    class Model(BaseModel):
        pass

    class Model2(BaseModel):
        a: Model

    class Model3(BaseModel):
        c: Model
        d: Model2

    @app.get("/", response_model=Model3)
    def f():
        return {"c": {}, "d": {"a": {}}}

    return app


@case
def servers():
    """tests/test_openapi_servers.py: the servers of the document."""
    app = FastAPI(
        servers=[
            {"url": "/", "description": "Default, relative server"},
            {"url": "http://staging.localhost.tiangolo.com:8000", "description": "Staging but actually localhost still"},
            {"url": "https://prod.example.com"},
        ]
    )

    @app.get("/foo")
    def foo():
        return {"message": "Hello World"}

    return app


@case
def no_schema_split():
    """tests/test_no_schema_split.py: an enum default and nested models with defaults."""
    class MessageEventType(str, Enum):
        alpha = "alpha"
        beta = "beta"

    class MessageEvent(BaseModel):
        event_type: MessageEventType = Field(default=MessageEventType.alpha)
        output: str

    class MessageOutput(BaseModel):
        body: str = ""
        events: list[MessageEvent] = []

    class Message(BaseModel):
        input: str
        output: MessageOutput

    app = FastAPI(title="Minimal FastAPI App", version="1.0.0")

    @app.post("/messages", response_model=Message)
    async def create_message(input_message: str) -> Message:
        return Message(input=input_message, output=MessageOutput(body=f"Processed: {input_message}"))

    return app


@case
def custom_schema_fields():
    """tests/test_custom_schema_fields.py: json_schema_extra on a model and WithJsonSchema on a field.

    The field of the test is Annotated[str | None, WithJsonSchema({"type": ["string", "null"]})] = None; a Go
    *T whose T provides its own schema is anyOf [T, null] (pydantic replaces the whole nullable schema),
    so this case uses the required form."""
    from pydantic import WithJsonSchema

    class Item(BaseModel):
        name: str
        description: Annotated[str, WithJsonSchema({"type": "string", "format": "custom"})]
        model_config = {"json_schema_extra": {"x-something-internal": {"level": 4}}}

    app = FastAPI()

    @app.get("/foo", response_model=Item)
    def foo():
        return {"name": "Foo item"}

    return app


@case
def union_bodies():
    """tests/test_union_body.py and test_union_body_discriminator.py: a smart union and a discriminated union as the body."""
    from pydantic import Tag

    app = FastAPI()

    class Item(BaseModel):
        name: str | None = None

    class OtherItem(BaseModel):
        price: int

    @app.post("/items/")
    def save_union_body(item: OtherItem | Item):
        return {"item": item}

    class FirstItem(BaseModel):
        value: Literal["first"]
        price: int

    class SecondItem(BaseModel):
        value: Literal["other"]
        price: float

    Tagged = Annotated[
        Annotated[FirstItem, Tag("first")] | Annotated[SecondItem, Tag("other")],
        Field(discriminator="value"),
    ]

    @app.post("/discriminated/")
    def save_union_body_discriminator(item: Tagged, q: Annotated[str, Field(description="Query string")]) -> dict[str, Any]:
        return {"item": item}

    return app


@case
def schema_extra_examples():
    """tests/test_schema_extra_examples.py: examples on a body, a path, a query, a header and a cookie parameter."""
    app = FastAPI()

    class Item(BaseModel):
        data: str

        model_config = ConfigDict(json_schema_extra={"example": {"data": "Data in schema_extra"}})

    @app.post("/schema_extra/")
    def schema_extra(item: Item):
        return item

    @app.post("/examples/")
    def examples(
        item: Item = Body(examples=[{"data": "Data in Body examples, example1"}, {"data": "Data in Body examples, example2"}]),
    ):
        return item

    @app.get("/path_examples/{item_id}")
    def path_examples(item_id: str = Path(examples=["item_1", "item_2"])):
        return item_id

    @app.get("/query_examples/")
    def query_examples(data: str | None = Query(default=None, examples=["query1", "query2"])):
        return data

    @app.get("/header_examples/")
    def header_examples(
        data: str | None = Header(default=None, examples=["header1", "header2"]),
    ):
        return data

    @app.get("/cookie_examples/")
    def cookie_examples(data: str | None = Cookie(default=None, examples=["cookie1", "cookie2"])):
        return data

    return app


@case
def include_router_levels():
    """tests/test_include_router_defaults_overrides.py: tags, dependencies, responses, response classes,
    callbacks and deprecated merged over six levels (app, includes, routers, routes).

    The app is the one of FastAPI's test module, loaded as it is (not copied): pytest and inline_snapshot are
    only used by its test functions, so stand-ins are enough to import it."""
    import importlib.util
    import types
    from pathlib import Path

    ref = Path(__file__).resolve().parent.parent.parent / ".ref" / "fastapi" / "tests"
    path = ref / "test_include_router_defaults_overrides.py"
    pytest_stub = types.ModuleType("pytest")
    pytest_stub.mark = types.SimpleNamespace(parametrize=lambda *a, **k: (lambda f: f))
    snapshot_stub = types.ModuleType("inline_snapshot")
    snapshot_stub.snapshot = lambda x=None: x
    saved = {name: sys.modules.get(name) for name in ("pytest", "inline_snapshot")}
    sys.modules["pytest"], sys.modules["inline_snapshot"] = pytest_stub, snapshot_stub
    try:
        spec = importlib.util.spec_from_file_location("include_router_levels_app", path)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
    finally:
        for name, mod in saved.items():
            if mod is None:
                sys.modules.pop(name, None)
            else:
                sys.modules[name] = mod
    return module.app


def _uid_models():
    """The Item and Message models of tests/test_generate_unique_id_function.py."""

    class Item(BaseModel):
        name: str
        price: float

    class Message(BaseModel):
        title: str
        description: str

    return Item, Message


def _uid(prefix):
    return lambda route: f"{prefix}_{route.name}"


def _uid_post(target, path, Item, Message, **kwargs):
    def deco(fn):
        return target.post(path, response_model=list[Item], responses={404: {"model": list[Message]}}, **kwargs)(fn)

    return deco


@case
def unique_id_router():
    """tests/test_generate_unique_id_function.py: a router overrides the app's function."""
    Item, Message = _uid_models()
    app = FastAPI(generate_unique_id_function=_uid("foo"))
    router = APIRouter(generate_unique_id_function=_uid("bar"))

    @_uid_post(app, "/", Item, Message)
    def post_root(item1: Item, item2: Item):
        pass

    @_uid_post(router, "/router", Item, Message)
    def post_router(item1: Item, item2: Item):
        pass

    app.include_router(router)
    return app


@case
def unique_id_include():
    """An include_router(generate_unique_id_function=) overrides the router's."""
    Item, Message = _uid_models()
    app = FastAPI(generate_unique_id_function=_uid("foo"))
    router = APIRouter(generate_unique_id_function=_uid("bar"))

    @_uid_post(app, "/", Item, Message)
    def post_root(item1: Item, item2: Item):
        pass

    @_uid_post(router, "/router", Item, Message)
    def post_router(item1: Item, item2: Item):
        pass

    app.include_router(router, generate_unique_id_function=_uid("baz"))
    return app


@case
def unique_id_subrouter():
    """The include of a router that includes a sub router with its own function."""
    Item, Message = _uid_models()
    app = FastAPI(generate_unique_id_function=_uid("foo"))
    router = APIRouter()
    sub_router = APIRouter(generate_unique_id_function=_uid("bar"))

    @_uid_post(app, "/", Item, Message)
    def post_root(item1: Item, item2: Item):
        pass

    @_uid_post(router, "/router", Item, Message)
    def post_router(item1: Item, item2: Item):
        pass

    @_uid_post(sub_router, "/subrouter", Item, Message)
    def post_subrouter(item1: Item, item2: Item):
        pass

    router.include_router(sub_router)
    app.include_router(router, generate_unique_id_function=_uid("baz"))
    return app


@case
def unique_id_route():
    """A route's own function wins over its router's and the app's."""
    Item, Message = _uid_models()
    app = FastAPI(generate_unique_id_function=_uid("foo"))
    router = APIRouter(generate_unique_id_function=_uid("bar"))

    @_uid_post(app, "/", Item, Message, generate_unique_id_function=_uid("baz"))
    def post_root(item1: Item, item2: Item):
        pass

    @_uid_post(router, "/router", Item, Message, generate_unique_id_function=_uid("baz"))
    def post_router(item1: Item, item2: Item):
        pass

    @_uid_post(router, "/router2", Item, Message)
    def post_router2(item1: Item, item2: Item):
        pass

    app.include_router(router)
    return app


@case
def unique_id_callback():
    """The functions of a callback router and of a route that has callbacks."""
    Item, Message = _uid_models()
    app = FastAPI(generate_unique_id_function=_uid("foo"))
    callback_router = APIRouter(generate_unique_id_function=_uid("bar"))

    @_uid_post(callback_router, "/post-callback", Item, Message, generate_unique_id_function=_uid("baz"))
    def post_callback(item1: Item, item2: Item):
        pass

    @_uid_post(app, "/", Item, Message, generate_unique_id_function=_uid("baz"), callbacks=callback_router.routes)
    def post_root(item1: Item, item2: Item):
        pass

    @_uid_post(app, "/tocallback", Item, Message, callbacks=callback_router.routes)
    def post_with_callback(item1: Item, item2: Item):
        pass

    return app


def dump(obj: Any) -> str:
    return json.dumps(obj, ensure_ascii=False, allow_nan=False, indent=None, separators=(",", ":"))


def main(out_path: str) -> None:
    import fastapi

    out = []
    for name, fn in cases.items():
        app = fn()
        entry: dict[str, Any] = {"name": name, "openapi": dump(app.openapi())}
        root = ROOT_PATH_CASES.get(name)
        if root is not None:
            client = TestClient(app, root_path=root)
            resp = client.get("/openapi.json")
            entry["root_path"] = root
            entry["root_path_openapi"] = resp.text
        out.append(entry)
    data = dump({"fastapi": fastapi.__version__, "cases": out}).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(out)} cases -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "openapi_golden.json.gz")
