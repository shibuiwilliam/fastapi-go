"""The app of examples/testing-database with the test database in place (see 001/app.py).

FastAPI's page "Testing a Database" (docs/en/docs/how-to/testing-database.md) only points to the
SQLModel tutorial and has no docs_src. This is the shape that tutorial tests: a get_session
dependency over a database, and endpoints that use it. Here the database is SQLite in memory
(a stand-in for the production database) that already holds one hero, "Prod Hero".
This file is the same app with the dependency overridden by a fresh, empty test database,
which is what the page's test fixtures do.
"""

import sqlite3
from collections.abc import Iterator

from fastapi import Depends, FastAPI, HTTPException, Query
from pydantic import BaseModel


class HeroCreate(BaseModel):
    name: str
    age: int | None = None
    secret_name: str


class HeroPublic(BaseModel):
    id: int
    name: str
    age: int | None = None


def make_engine() -> sqlite3.Connection:
    conn = sqlite3.connect(":memory:", check_same_thread=False)
    conn.execute(
        "CREATE TABLE hero (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, age INTEGER, secret_name TEXT NOT NULL)"
    )
    return conn


engine = make_engine()
engine.execute("INSERT INTO hero (name, age, secret_name) VALUES ('Prod Hero', 99, 'Prod Secret')")

app = FastAPI()


def get_session() -> Iterator[sqlite3.Connection]:
    yield engine


@app.post("/heroes/", response_model=HeroPublic)
def create_hero(hero: HeroCreate, session: sqlite3.Connection = Depends(get_session)):
    cur = session.execute(
        "INSERT INTO hero (name, age, secret_name) VALUES (?, ?, ?)",
        (hero.name, hero.age, hero.secret_name),
    )
    session.commit()
    return {"id": cur.lastrowid, "name": hero.name, "age": hero.age}


@app.get("/heroes/", response_model=list[HeroPublic])
def read_heroes(
    session: sqlite3.Connection = Depends(get_session),
    offset: int = 0,
    limit: int = Query(default=100, le=100),
):
    rows = session.execute(
        "SELECT id, name, age FROM hero ORDER BY id LIMIT ? OFFSET ?", (limit, offset)
    ).fetchall()
    return [{"id": r[0], "name": r[1], "age": r[2]} for r in rows]


@app.get("/heroes/{hero_id}", response_model=HeroPublic)
def read_hero(hero_id: int, session: sqlite3.Connection = Depends(get_session)):
    row = session.execute("SELECT id, name, age FROM hero WHERE id = ?", (hero_id,)).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Hero not found")
    return {"id": row[0], "name": row[1], "age": row[2]}


# What the test fixtures of the page do: a fresh database for the test, and
# app.dependency_overrides[get_session] = get_session_override.
test_engine = make_engine()


def get_session_override() -> Iterator[sqlite3.Connection]:
    yield test_engine


app.dependency_overrides[get_session] = get_session_override
