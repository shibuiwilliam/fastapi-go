"""The Python app that examples/advanced-types ports.

FastAPI's page "Advanced Python Types" (docs/en/docs/advanced/advanced-python-types.md) has no
docs_src: it explains Union / Optional. This app declares what the page talks about, as a
FastAPI app, so that the Go types that replace them (pointers, Opt[T], Union2, Enum, a type
with UnmarshalText) have an answer of the real FastAPI to be compared with.
"""

import re
from enum import Enum
from typing import Annotated

from fastapi import FastAPI
from pydantic import BaseModel, BeforeValidator

app = FastAPI()


class Color(str, Enum):
    red = "red"
    green = "green"


def check_slug(value):
    if isinstance(value, str) and re.fullmatch(r"[a-z0-9]+(-[a-z0-9]+)*", value):
        return value
    raise ValueError("invalid slug")


Slug = Annotated[str, BeforeValidator(check_slug)]


class Profile(BaseModel):
    name: str | None  # required, but may be null: "Optional[str]" is not optional
    nickname: str | None = None  # optional
    age: int | str  # a union
    color: Color = Color.red  # an enum
    slug: Slug  # a type with its own parser


class ProfilePatch(BaseModel):
    nickname: str | None = None
    age: int | None = None


@app.post("/profiles/")
async def create_profile(profile: Profile) -> Profile:
    return profile


@app.patch("/profiles/{profile_id}")
async def patch_profile(profile_id: int, patch: ProfilePatch):
    return {
        "profile_id": profile_id,
        "fields_set": [f for f in ProfilePatch.model_fields if f in patch.model_fields_set],
        "nickname": patch.nickname,
        "age": patch.age,
    }
