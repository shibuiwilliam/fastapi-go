"""FastAPI side of the FastAPI Go load comparison (development only).

One app serves all six scenarios of bench/scenarios.tsv. The Go side
(bench/go) serves exactly the same routes with the same behaviour; keep both in
sync, and run `scripts/bench-compare verify` after a change to either.

Every endpoint and dependency is `async def`: that is the fastest way to write
FastAPI for handlers that do no blocking I/O (a plain `def` would be moved to a
thread pool on every request, which is slower and not what the comparison is
about). The response types are declared as models, so the response goes through
the response_model validation and serialisation, as the Go side does.

Environment: BENCH_STATIC_DIR is the directory that /static serves.
"""

import os
from collections.abc import AsyncIterable
from dataclasses import dataclass
from typing import Annotated

from fastapi import Depends, FastAPI, Path, Query
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel, Field

app = FastAPI(openapi_url=None, docs_url=None, redoc_url=None)


# 1. hello ------------------------------------------------------------------
class Hello(BaseModel):
    message: str


@app.get("/")
async def hello() -> Hello:
    return Hello(message="hello")


# 2. path and query validation ----------------------------------------------
class ItemOut(BaseModel):
    item_id: int
    q: str
    limit: int


@app.get("/items/{item_id}")
async def read_item(
    item_id: Annotated[int, Path(ge=1)],
    q: Annotated[str, Query(min_length=3, max_length=50)],
    limit: Annotated[int, Query(ge=1, le=100)] = 10,
) -> ItemOut:
    return ItemOut(item_id=item_id, q=q, limit=limit)


# 3. nested body -------------------------------------------------------------
class Address(BaseModel):
    street: str = Field(min_length=1, max_length=100)
    city: str = Field(min_length=1, max_length=50)
    zip: str = Field(pattern=r"^\d{5}$")


class Customer(BaseModel):
    name: str = Field(min_length=1, max_length=50)
    email: str = Field(min_length=3, max_length=100)
    address: Address
    tags: list[str] = []


class LineItem(BaseModel):
    sku: str = Field(min_length=1, max_length=20)
    quantity: int = Field(ge=1, le=1000)
    price: float = Field(gt=0)


class Order(BaseModel):
    customer: Customer
    items: list[LineItem] = Field(min_length=1, max_length=100)
    note: str | None = None


class OrderOut(BaseModel):
    id: int
    customer: Customer
    items: list[LineItem]
    note: str | None = None
    item_count: int
    total: float


@app.post("/orders", status_code=201)
async def create_order(order: Order) -> OrderOut:
    total = 0.0
    count = 0
    for line in order.items:
        total += line.price * line.quantity
        count += line.quantity
    return OrderOut(
        id=1, customer=order.customer, items=order.items, note=order.note, item_count=count, total=total
    )


# 4. three levels of dependencies (no yield) ---------------------------------
@dataclass
class Tenant:
    name: str


@dataclass
class Repo:
    name: str


@dataclass
class Service:
    name: str


class DiOut(BaseModel):
    tenant: str
    repo: str
    service: str


async def get_tenant(tenant: Annotated[str, Query(max_length=20)] = "default") -> Tenant:
    return Tenant(tenant)


async def get_repo(tenant: Annotated[Tenant, Depends(get_tenant)]) -> Repo:
    return Repo("repo-" + tenant.name)


async def get_service(repo: Annotated[Repo, Depends(get_repo)]) -> Service:
    return Service("svc-" + repo.name)


@app.get("/di")
async def di(service: Annotated[Service, Depends(get_service)], tenant: Annotated[Tenant, Depends(get_tenant)]) -> DiOut:
    return DiOut(tenant=tenant.name, repo=service.name.removeprefix("svc-"), service=service.name)


# 5. JSON Lines stream -------------------------------------------------------
class Row(BaseModel):
    id: int
    name: str
    price: float
    tags: list[str]


@app.get("/jsonl")
async def jsonl() -> AsyncIterable[Row]:
    for i in range(1000):
        yield Row(id=i, name=f"row {i}", price=i + 0.25, tags=["a", "b"])


# 6. static file -------------------------------------------------------------
app.mount("/static", StaticFiles(directory=os.environ.get("BENCH_STATIC_DIR", "static")), name="static")
