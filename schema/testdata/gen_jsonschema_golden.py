#!/usr/bin/env python3
"""Generate jsonschema_golden.json.gz: what real pydantic generates as JSON Schema
(P1-07).

Two kinds of cases are recorded:

  cases  TypeAdapter(T).json_schema(mode=m, ref_template="#/components/schemas/{model}"),
         for m in validation and serialization. This is GenerateJsonSchema.generate(), the
         path of pydantic's own model_json_schema(): the root schema with "$defs", every
         dict sorted. The Go test compares the bytes of the compact JSON text.
  defs   GenerateJsonSchema(ref_template=...).generate_definitions(inputs), the path of
         FastAPI (_compat/v2.py:get_definitions): one generator for many (type, mode)
         inputs, one shared "$defs" with the -Input / -Output split, the same-name
         collision rules and the occurrence index. The roots are returned unsorted by
         pydantic; the Go test compares them after sorting both, and compares the
         definitions byte for byte.

FastAPI replaces GenerateJsonSchema.bytes_schema (fa:_compat/v2.py); the
"fastapi_bytes" cases are generated with that subclass.

Every spec mirrors one Go type of jsonschema_fixtures_test.go, one to one: the class
name is the Go type name, the field name is the json tag, the annotation is what the Go
type and its tags mean to pydantic.

Run from this directory (needs uv; pydantic 2.14.4):

    uv run --python 3.13 --no-project --with pydantic==2.14.4 python -I gen_jsonschema_golden.py > jsonschema_golden.json.gz

The output is gzip (modification time 0, level 9), so regenerating gives the same bytes.
"""
import datetime as dt
import gzip
import io
import json
import sys
from enum import Enum, IntEnum
from typing import Annotated, Any, Dict, Generic, List, Optional, Tuple, TypeVar, Literal
from ipaddress import IPv4Address  # noqa: F401  (documentation only)

import pydantic
import pydantic_core
from pydantic import AnyUrl, BaseModel, ConfigDict, Field, TypeAdapter, create_model
from pydantic import IPvAnyAddress, IPvAnyNetwork
from pydantic.json_schema import GenerateJsonSchema
from pydantic_core import core_schema
from uuid import UUID

REF = "#/components/schemas/{model}"


# ---------------------------------------------------------------------------
# fixtures


class JsInner(BaseModel):
    x: int


class JsColor(str, Enum):
    red = "red"
    green = "green"


class JsPriority(IntEnum):
    low = 1
    mid = 2
    high = 3


class JsRatio(float, Enum):
    half = 0.5
    one = 1.5


class JsScalars(BaseModel):
    flag: bool
    count: int
    ratio: float
    name: str
    data: bytes
    when: dt.datetime
    span: dt.timedelta
    uid: UUID
    ip: IPvAnyAddress
    net: IPvAnyNetwork
    link: AnyUrl
    anything: Any


class JsDefaults(BaseModel):
    a: Optional[int] = None
    b: Optional[str] = None
    c: int = 5
    d: str = "x"
    e: float = 1
    f: float = 1.5
    g: bool = False
    h: List[int] = [1, 2]
    i: Dict[str, int] = {"a": 1}
    j: Optional[int]
    k: dt.datetime = dt.datetime(2020, 1, 2, 3, 4, 5, tzinfo=dt.timezone.utc)
    l: dt.timedelta = dt.timedelta(seconds=90)
    m: JsColor = JsColor.red
    n: Optional[JsColor] = None
    o: JsInner = JsInner(x=1)
    p: Optional[JsInner] = None
    q: float = 2.0
    r: Optional[int] = 7
    s: List[JsInner] = []
    t: UUID = UUID("12345678-1234-5678-1234-567812345678")
    u: str = ""
    v: JsPriority = JsPriority.mid
    w: dt.timedelta = dt.timedelta(days=1)
    x: dt.timedelta = dt.timedelta(milliseconds=1500)


class JsConstrained(BaseModel):
    a: int = Field(ge=1, le=10)
    b: int = Field(gt=0, lt=100, multiple_of=5)
    c: float = Field(ge=0.5, lt=2.5)
    d: str = Field(min_length=1, max_length=10, pattern=r"^[a-z]+$")
    e: List[int] = Field(min_length=1, max_length=3)
    f: Dict[str, int] = Field(min_length=1, max_length=2)
    g: Optional[int] = Field(None, ge=1)
    h: bytes = Field(min_length=1, max_length=4)
    i: AnyUrl = Field(max_length=100)
    j: float = Field(ge=0)
    k: int = Field(ge=0)
    l: dt.datetime = Field(ge=dt.datetime(2020, 1, 1, tzinfo=dt.timezone.utc))
    m: dt.timedelta = Field(gt=dt.timedelta(seconds=1))
    n: float = Field(gt=0, le=1.5, multiple_of=0.5)
    o: Optional[List[int]] = Field(None, min_length=1)
    p: Optional[str] = Field(None, max_length=5)
    q: int = Field(gt=-5, le=5)
    r: int = Field(ge=1, default=3)


class JsMeta(BaseModel):
    a: int = Field(title="Custom A", description="the a", examples=[1, 2])
    b: str = Field("x", description="b desc", deprecated=True)
    c: str = Field(json_schema_extra={"format": "password"})
    d: JsInner = Field(description="inner")
    e: Optional[JsInner] = None
    f: List[JsInner]
    g: JsInner = Field(title="Custom")
    h: Dict[str, int] = Field(examples=[{"b": 1, "a": 2}])
    i: Optional[int] = Field(None, description="optional i")
    j: JsInner = Field(title="JsInner")


class JsDoc(BaseModel):
    """A documented model."""

    model_config = ConfigDict(title="Doc Title", extra="forbid",
                              json_schema_extra={"examples": [{"b": 1, "a": 2}]})
    a: int
    b: int = 1


class JsAllow(BaseModel):
    model_config = ConfigDict(extra="allow")
    a: int


class JsIgnore(BaseModel):
    model_config = ConfigDict(extra="ignore")
    a: int


class JsEmpty(BaseModel):
    pass


class JsContainers(BaseModel):
    a: List[str]
    b: List[JsInner]
    c: Dict[str, JsInner]
    d: Dict[str, Any]
    e: Dict[int, str]
    f: Dict[JsColor, int]
    g: Dict[UUID, int]
    h: Tuple[int, int, int]
    i: Tuple[JsInner, JsInner]
    j: List[List[int]]
    k: List[Optional[int]]
    l: Dict[str, List[int]]
    m: List[Any]
    n: Optional[List[int]] = None
    o: Dict[str, Optional[int]]
    p: Tuple[()]
    q: Dict[float, int]
    r: Dict[bool, int]


class JsOuter(BaseModel):
    a: JsInner
    b: JsInner
    c: Optional[JsInner] = None


class JsNode(BaseModel):
    value: int
    children: List["JsNode"] = []
    parent: Optional["JsNode"] = None


class JsMutB(BaseModel):
    a: Optional["JsMutA"] = None
    n: int


class JsMutA(BaseModel):
    b: JsMutB
    c: List["JsMutA"] = []


class JsEnums(BaseModel):
    color: JsColor
    prio: JsPriority
    ratio: JsRatio
    opt: Optional[JsColor] = None
    many: List[JsColor]
    by: Dict[str, JsPriority]


class JsLiterals(BaseModel):
    one: Literal["a"]
    two: Literal["a", "b"]
    num: Literal[1, 2]
    one_num: Literal[3]
    flag: Literal[True]
    opt: Optional[Literal["x", "y"]] = None
    fl: Literal[0.5, 1.5]
    dflt: Literal["u", "v"] = "u"


T = TypeVar("T")
A = TypeVar("A")
B = TypeVar("B")


class JsPage(BaseModel, Generic[T]):
    items: List[T]
    total: int


class JsPair(BaseModel, Generic[A, B]):
    first: A
    second: B


class JsGenericUser(BaseModel):
    a: JsPage[int]
    b: JsPage[str]
    c: JsPage[JsInner]
    d: JsPair[str, JsInner]


class JsSecret(str):
    """JSONSchemaExtender: adds keywords to the generated schema."""

    @classmethod
    def __get_pydantic_core_schema__(cls, source, handler):
        return core_schema.no_info_after_validator_function(cls, handler(str))

    @classmethod
    def __get_pydantic_json_schema__(cls, cs, handler):
        js = handler(cs)
        js.update({"format": "password", "writeOnly": True})
        return js


class JsReplaced(str):
    """JSONSchemaer: replaces the schema."""

    @classmethod
    def __get_pydantic_core_schema__(cls, source, handler):
        return core_schema.no_info_after_validator_function(cls, handler(str))

    @classmethod
    def __get_pydantic_json_schema__(cls, cs, handler):
        return {"type": "object", "properties": {"z": {"type": "integer"}, "a": {"type": "string"}},
                "required": ["z"], "examples": [{"b": 1, "a": 2}]}


class JsModal(str):
    """JSONSchemaer whose schema depends on the mode."""

    @classmethod
    def __get_pydantic_core_schema__(cls, source, handler):
        return core_schema.no_info_after_validator_function(cls, handler(str))

    @classmethod
    def __get_pydantic_json_schema__(cls, cs, handler):
        if handler.mode == "validation":
            return {"type": "string"}
        return {"type": "integer"}


class JsHooks(BaseModel):
    secret: JsSecret
    replaced: JsReplaced
    opt_secret: Optional[JsSecret] = None
    secrets: List[JsSecret]
    desc: JsSecret = Field(description="d", default=JsSecret("s"))


class JsModalModel(BaseModel):
    m: JsModal
    n: int


class JsHolder(BaseModel):
    inner: JsModalModel
    other: JsInner


class JsExtended(BaseModel):
    model_config = ConfigDict(json_schema_extra={"x-note": "n", "title": "Overridden"})
    a: int


class JsReplacedModel(BaseModel):
    a: int

    @classmethod
    def __get_pydantic_json_schema__(cls, cs, handler):
        return {"type": "object", "description": "custom"}


class JsReplacedHolder(BaseModel):
    m: JsReplacedModel
    n: Optional[JsReplacedModel] = None


class JsTitles(BaseModel):
    item_id: int
    tok: str = Field(alias="x-token")
    a: str = Field(alias="itemID2fa")
    b: str = Field(alias="aliasName")
    c: str = Field(alias="3d_model")
    d: str = Field(alias="a1b2c3")
    e: str = Field(alias="x__y")
    f: str = Field(alias="_private")
    g: str = Field(alias="trailing_")
    h: str = Field(alias="user.name")
    i: str = Field(alias="o'neil")
    j: str = Field(alias="snake_case_ID")
    k: str = Field(alias="ß_straße")
    l: str = Field(alias="HTTPStatus")


class JsFloatDefault(BaseModel):
    a: float = 0
    b: float = 0.0
    c: float = 10
    d: float = 1e20
    e: float = 0.1


class JsOptModel(BaseModel):
    a: Optional[int] = None
    b: Optional[int]
    c: Optional[JsInner] = None
    d: Optional[JsInner]


class _AnonQ:
    """A model with no name: pydantic describes it in place (a typed dict schema
    without a ref), which is how the Go unnamed struct struct{ Q int } is described."""

    @classmethod
    def __get_pydantic_core_schema__(cls, source, handler):
        return core_schema.typed_dict_schema({"q": core_schema.typed_dict_field(core_schema.int_schema())})


class JsAnon(BaseModel):
    c: _AnonQ
    d: List[_AnonQ]
    e: Dict[str, _AnonQ]
    f: Optional[_AnonQ] = None


class JsEmbedded(BaseModel):
    x: int
    y: int
    z: int
    w: str


class JsIntBounds(BaseModel):
    a: int = Field(ge=1.0)
    b: int = Field(gt=2.0, le=9.0, multiple_of=2.0)
    c: float = Field(ge=1.5, le=2)
    d: int = Field(lt=10.0)


type JsTree = list[JsTree]
type JsDict = dict[str, JsDict]


class JsTreeHolder(BaseModel):
    t: JsTree
    d: JsDict
    o: Optional[JsTree] = None


# collisions (create_model gives the module the class claims)
JsDupA = create_model("JsDup", __module__="moda", x=(int, ...))
JsDupB = create_model("JsDup", __module__="modb", y=(str, ...))
JsDupUser = create_model("JsDupUser", a=(JsDupA, ...), b=(JsDupB, ...))
JsTwinA = create_model("JsTwin", x=(int, ...))
JsTwinB = create_model("JsTwin", y=(str, ...))
JsTwinUser = create_model("JsTwinUser", a=(JsTwinA, ...), b=(JsTwinB, ...))


class FastAPIGenerate(GenerateJsonSchema):
    """fa:_compat/v2.py:GenerateJsonSchema (bytes_schema)."""

    def bytes_schema(self, schema):
        json_schema = {"type": "string", "contentMediaType": "application/octet-stream"}
        self.update_with_validations(json_schema, schema, self.ValidationsMapping.bytes)
        return json_schema


class JsBytes(BaseModel):
    a: bytes
    b: bytes = Field(min_length=1)
    c: Optional[bytes] = None


# ---------------------------------------------------------------------------
# the cases

CASES = {
    "scalars": JsScalars,
    "defaults": JsDefaults,
    "constrained": JsConstrained,
    "meta": JsMeta,
    "doc": JsDoc,
    "allow": JsAllow,
    "ignore": JsIgnore,
    "empty": JsEmpty,
    "containers": JsContainers,
    "outer": JsOuter,
    "node": JsNode,
    "mutual": JsMutA,
    "enums": JsEnums,
    "literals": JsLiterals,
    "page_int": JsPage[int],
    "page_inner": JsPage[JsInner],
    "page_list": JsPage[list[JsInner]],
    "page_opt": JsPage[Optional[int]],
    "page_page": JsPage[JsPage[int]],
    "pair": JsPair[str, JsInner],
    "pair_nested": JsPair[int, JsPair[str, int]],
    "generic_user": JsGenericUser,
    "hooks": JsHooks,
    "modal": JsModalModel,
    "extended": JsExtended,
    "replaced_model": JsReplacedHolder,
    "titles": JsTitles,
    "float_default": JsFloatDefault,
    "color": JsColor,
    "priority": JsPriority,
    "list_inner": List[JsInner],
    "dict_int": Dict[str, int],
    "opt_inner": Optional[JsInner],
    "list_opt_int": List[Optional[int]],
    "int": int,
    "str": str,
    "bytes": bytes,
    "datetime": dt.datetime,
    "any": Any,
    "tuple3": Tuple[int, int, int],
    "dict_any": Dict[str, Any],
    "opt_int": Optional[int],
    "uuid": UUID,
    "url": AnyUrl,
    "opt_model": JsOptModel,
    "anon": JsAnon,
    "embedded": JsEmbedded,
    "int_bounds": JsIntBounds,
    "tree": JsTree,
    "dict_tree": JsDict,
    "tree_holder": JsTreeHolder,
    "dup_user": JsDupUser,
    "twin_user": JsTwinUser,
}

FASTAPI_BYTES = {"bytes_model": JsBytes, "bytes_top": bytes}

DEFS = {
    "shared": [("a", "validation", JsOuter), ("b", "serialization", JsOuter)],
    "modal_split": [("in", "validation", JsModalModel), ("out", "serialization", JsModalModel)],
    "modal_nested": [("in", "validation", JsHolder), ("out", "serialization", JsHolder),
                     ("inner", "validation", JsInner)],
    "modal_one_side": [("in", "validation", JsModalModel), ("inner", "serialization", JsInner)],
    "generics_many": [("a", "validation", JsGenericUser), ("b", "serialization", JsPage[int])],
    "collision": [("a", "validation", JsDupUser)],
    "collision_modes": [("a", "validation", JsDupUser), ("b", "serialization", JsDupUser)],
    "twins": [("a", "validation", JsTwinUser)],
    "recursion": [("a", "validation", JsNode), ("b", "serialization", JsNode), ("c", "validation", JsMutA)],
    "recursive_alias": [("a", "validation", JsTreeHolder), ("b", "serialization", JsTreeHolder)],
    "fields": [("list", "validation", List[JsInner]), ("opt", "serialization", Optional[JsInner]),
               ("dict", "validation", Dict[str, JsColor]), ("int", "validation", int)],
}


def compact(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"))


def sort_value(g, v):
    return g.sort(v) if isinstance(v, dict) else v


def main():
    cases = {}
    for name, t in CASES.items():
        ta = TypeAdapter(t)
        cases[name] = {m: compact(ta.json_schema(mode=m, ref_template=REF))
                       for m in ("validation", "serialization")}
    fa = {}
    for name, t in FASTAPI_BYTES.items():
        ta = TypeAdapter(t)
        fa[name] = {m: compact(ta.json_schema(mode=m, ref_template=REF, schema_generator=FastAPIGenerate))
                    for m in ("validation", "serialization")}
    defs = {}
    for name, inputs in DEFS.items():
        g = GenerateJsonSchema(ref_template=REF)
        ins = [(key, mode, TypeAdapter(t).core_schema) for key, mode, t in inputs]
        roots, definitions = g.generate_definitions(ins)
        r = {}
        for (key, mode), schema in roots.items():
            r[key + "/" + mode] = compact(GenerateJsonSchema().sort(schema))
        defs[name] = {"roots": r, "defs": compact(definitions)}
    out = {
        "meta": {
            "generator": "schema/testdata/gen_jsonschema_golden.py",
            "pydantic": pydantic.VERSION,
            "pydantic_core": pydantic_core.__version__,
            "python": sys.version.split()[0],
            "ref_template": REF,
        },
        "cases": cases,
        "fastapi_bytes": fa,
        "defs": defs,
    }
    raw = (json.dumps(out, ensure_ascii=False, separators=(",", ":")) + "\n").encode()
    buf = io.BytesIO()
    with gzip.GzipFile(fileobj=buf, mode="wb", compresslevel=9, mtime=0) as z:
        z.write(raw)
    sys.stdout.buffer.write(buf.getvalue())


if __name__ == "__main__":
    main()
