#!/usr/bin/env python3
"""Generate core/testdata/openapi_separate_golden.json.gz: the OpenAPI document real FastAPI
builds for the apps that exercise separate_input_output_schemas (P4-06).

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && PYTHONHASHSEED=0 uv run --frozen python -I ../../core/testdata/gen_openapi_separate_golden.py ../../core/testdata/openapi_separate_golden.json.gz

The cases are docs_src/separate_openapi_schemas/tutorial001 and tutorial002, the app of
tests/test_openapi_separate_input_output_schemas.py (the models are named Sep... here because
the Go side needs methods on them and so cannot declare them next to other types of the same
name), and apps for the names pydantic gives to nested, recursive, generic and form models.
The record is json.dumps(app.openapi()) as GET /openapi.json answers it, so a byte comparison
also checks the order of every key.

The Go test (openapi_separate_test.go) declares the same apps, by case name, with typed
handlers. The output is gzip with modification time 0.
"""
import gzip
import io
import json
import sys
import warnings
from typing import Annotated, Any, Generic, TypeVar

sys.dont_write_bytecode = True

from fastapi import FastAPI, Form  # noqa: E402
from pydantic import BaseModel, computed_field  # noqa: E402
from pydantic.dataclasses import dataclass  # noqa: E402

warnings.simplefilter("ignore")

DEFAULTS_REQUIRED = {"json_schema_serialization_defaults_required": True}

cases: dict[str, Any] = {}


def case(fn):
    cases[fn.__name__] = fn
    return fn


# ---- docs_src/separate_openapi_schemas ------------------------------------------------


class Item(BaseModel):
    name: str
    description: str | None = None


def tutorial_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/items/")
    def create_item(item: Item):
        return item

    @app.get("/items/")
    def read_items() -> list[Item]:
        return []

    return app


@case
def tutorial001():
    return tutorial_app(True)


@case
def tutorial002():
    return tutorial_app(False)


# ---- tests/test_openapi_separate_input_output_schemas.py ---------------------------------


class SepSubItem(BaseModel):
    subname: str
    sub_description: str | None = None
    tags: list[str] = []
    model_config = DEFAULTS_REQUIRED


class SepItem(BaseModel):
    name: str
    description: str | None = None
    sub: SepSubItem | None = None
    model_config = DEFAULTS_REQUIRED


class SepWithComputedField(BaseModel):
    name: str

    @computed_field
    @property
    def computed_field(self) -> str:
        return f"computed {self.name}"


@dataclass
class SepDataclassWithComputedField:
    name: str

    @computed_field
    @property
    def computed_field(self) -> str:
        return f"computed {self.name}"


# With separate_input_output_schemas=False FastAPI still splits the models that have computed
# fields (_has_computed_fields), which Go has no equivalent of: the false form of this app
# leaves them out.
def ref_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/items/", responses={402: {"model": SepItem}})
    def create_item(item: SepItem) -> SepItem:
        return item

    @app.post("/items-list/")
    def create_item_list(item: list[SepItem]):
        return item

    @app.get("/items/")
    def read_items() -> list[SepItem]:
        return []

    if not separate:
        return app

    @app.post("/with-computed-field/")
    def create_with_computed_field(with_computed_field: SepWithComputedField) -> SepWithComputedField:
        return with_computed_field

    @app.get("/list-with-computed-field/")
    def read_list_with_computed_field() -> list[SepWithComputedField]:
        return []

    @app.post("/dataclass-with-computed-field/")
    def create_dataclass_with_computed_field(
        dataclass_with_computed_field: SepDataclassWithComputedField,
    ) -> SepDataclassWithComputedField:
        return dataclass_with_computed_field

    return app


@case
def ref_true():
    return ref_app(True)


@case
def ref_false():
    return ref_app(False)


# ---- nested models ---------------------------------------------------------------------


class Plain(BaseModel):
    label: str
    count: int = 0


class Child(BaseModel):
    name: str
    note: str | None = None
    model_config = DEFAULTS_REQUIRED


class Parent(BaseModel):
    child: Child
    kids: list[Child] = []
    plain: Plain | None = None


class Wrapper(BaseModel):
    parent: Parent
    by_name: dict[str, Child] = {}


class OnlyIn(BaseModel):
    name: str
    note: str | None = None
    model_config = DEFAULTS_REQUIRED


class OnlyOut(BaseModel):
    name: str
    note: str | None = None
    model_config = DEFAULTS_REQUIRED


def nested_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/wrap/")
    def wrap(wrapper: Wrapper) -> Wrapper:
        return wrapper

    @app.post("/plain/")
    def plain(item: Plain) -> Plain:
        return item

    @app.post("/only-in/")
    def only_in(item: OnlyIn):
        return {}

    @app.get("/only-out/")
    def only_out() -> OnlyOut:
        return OnlyOut(name="x")

    return app


@case
def nested_true():
    return nested_app(True)


@case
def nested_false():
    return nested_app(False)


# ---- recursive models ----------------------------------------------------------------------


class BothTree(BaseModel):
    name: str
    children: list["BothTree"] = []


class InTree(BaseModel):
    name: str
    children: list["InTree"] = []


class OutTree(BaseModel):
    name: str
    children: list["OutTree"] = []


def recursive_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/both/")
    def both(tree: BothTree) -> BothTree:
        return tree

    @app.post("/in/")
    def only_in(tree: InTree):
        return {}

    @app.get("/out/")
    def only_out() -> OutTree:
        return OutTree(name="x")

    return app


@case
def recursive_true():
    return recursive_app(True)


@case
def recursive_false():
    return recursive_app(False)


# ---- generic models --------------------------------------------------------------------------

T = TypeVar("T")


class GItem(BaseModel):
    name: str
    note: str | None = None
    model_config = DEFAULTS_REQUIRED


class GPage(BaseModel, Generic[T]):
    items: list[T]
    total: int = 0


class GBox(BaseModel, Generic[T]):
    value: T


def generic_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/page/")
    def page(page: GPage[GItem]) -> GPage[GItem]:
        return page

    @app.post("/box/")
    def box(box: GBox[int]) -> GBox[int]:
        return box

    return app


@case
def generic_true():
    return generic_app(True)


@case
def generic_false():
    return generic_app(False)


# ---- Opt and omitzero ---------------------------------------------------------------------------


class OptModel(BaseModel):
    name: str
    nick: str | None = None
    tags: list[str] = []
    level: int = 1
    other: str | None = None


class OptDefaultsRequired(BaseModel):
    name: str
    nick: str | None = None
    tags: list[str] = []
    model_config = DEFAULTS_REQUIRED


def opt_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/opt/")
    def opt(item: OptModel) -> OptModel:
        return item

    @app.post("/opt-required/")
    def opt_required(item: OptDefaultsRequired) -> OptDefaultsRequired:
        return item

    return app


@case
def opt_true():
    return opt_app(True)


@case
def opt_false():
    return opt_app(False)


# ---- Body_ and form model names ---------------------------------------------------------------------


class Login(BaseModel):
    user: str
    remember: bool = False
    model_config = DEFAULTS_REQUIRED


class Body_upload_upload__post(BaseModel):  # noqa: N801
    reason: str


# Only the separated form is recorded: without the split the two models of one name are told
# apart by their Python module paths (__main____Body_upload_upload__post), which Go has not.
def form_app(separate: bool) -> FastAPI:
    app = FastAPI(separate_input_output_schemas=separate)

    @app.post("/login/")
    def login(data: Annotated[Login, Form()]) -> Login:
        return data

    @app.post("/upload/")
    def upload(token: Annotated[str, Form()], note: Annotated[str, Form()] = "") -> Body_upload_upload__post:
        return Body_upload_upload__post(reason="x")

    return app


@case
def form_true():
    return form_app(True)


# ---- recording ------------------------------------------------------------------------------------------


def dump(obj: Any) -> str:
    return json.dumps(obj, ensure_ascii=False, allow_nan=False, indent=None, separators=(",", ":"))


def main(out_path: str) -> None:
    import fastapi

    out = [{"name": name, "openapi": dump(fn().openapi())} for name, fn in cases.items()]
    data = dump({"fastapi": fastapi.__version__, "cases": out}).encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", mtime=0, compresslevel=9) as gz:
        gz.write(data)
    with open(out_path, "wb") as fh:
        fh.write(buf.getvalue())
    print(f"{len(out)} cases -> {out_path}", file=sys.stderr)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "openapi_separate_golden.json.gz")
