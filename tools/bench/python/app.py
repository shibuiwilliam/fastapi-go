"""Reference endpoints for the FastAPI Go load comparison (development only).

The Go side must serve the same four endpoints with the same behaviour, see
tools/bench/README.md ("Endpoint spec"). Keep both in sync.
"""

from fastapi import FastAPI, Query
from pydantic import BaseModel, Field

app = FastAPI(openapi_url=None, docs_url=None, redoc_url=None)


class Item(BaseModel):
    id: int
    name: str
    price: float
    tags: list[str]
    tax: float | None = None


class ItemIn(BaseModel):
    name: str = Field(min_length=1, max_length=50)
    price: float = Field(gt=0)
    tags: list[str] = []
    tax: float | None = None


class Created(BaseModel):
    name: str
    price: float
    tags: list[str]
    tax: float | None = None
    total: float


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/items/{item_id}")
def read_item(item_id: int, q: str | None = Query(default=None, max_length=50)) -> Item:
    return Item(id=item_id, name="Foo" if q is None else q, price=12.5, tags=["a", "b", "c"], tax=0.5)


@app.get("/items")
def list_items(limit: int = Query(default=100, ge=1, le=1000)) -> list[Item]:
    return [Item(id=i, name=f"item {i}", price=i + 0.25, tags=["a", "b", "c"], tax=0.5) for i in range(limit)]


@app.post("/items", status_code=201)
def create_item(item: ItemIn) -> Created:
    total = item.price + (item.tax or 0.0)
    return Created(name=item.name, price=item.price, tags=item.tags, tax=item.tax, total=total)
