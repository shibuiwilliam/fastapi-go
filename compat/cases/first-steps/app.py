"""Specification app for the "First Steps" tutorial page.

Same endpoint as .ref/fastapi/docs_src/first_steps/tutorial001.py. The Go port
is examples/first-steps.
"""

from fastapi import FastAPI

app = FastAPI()


@app.get("/")
async def root():
    return {"message": "Hello World"}
