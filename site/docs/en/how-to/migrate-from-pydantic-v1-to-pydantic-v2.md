# Migrate from Pydantic v1 to Pydantic v2

The FastAPI page of this name explains how to move an app from Pydantic v1 to Pydantic v2. FastAPI Go does not use Pydantic, and it does not support Pydantic v1, so there is nothing to migrate. This page says why, and points to the pages that help if you are porting an app.

## Why there is nothing to migrate { #why-there-is-nothing-to-migrate }

A model in FastAPI Go is a Go struct. Its tags and its types say how the data is read, validated, and written, and the framework compiles them when the app is built. No Pydantic code runs, and no Python is involved. Compatibility with Pydantic v1 is a stated non-goal of the project, and so is compatibility with Python code.

The framework does follow Pydantic v2 where a client can see it. The `422` responses use the `type` values and the `msg` texts of Pydantic v2, such as `missing` and `int_parsing`, so a client that already handles the errors of a v2 app handles the errors of FastAPI Go too. The JSON Schema in the OpenAPI document follows Pydantic v2 as well.

## If you are porting an app { #if-you-are-porting-an-app }

If your Python app still uses Pydantic v1, the move to Go is a rewrite of the models anyway, and you write the new models for the v2 behavior. Take the error format that your clients receive into account: if a client parses the error messages or types of v1, it has to change, whether you move to Pydantic v2 or to FastAPI Go.

These pages help with the rewrite:

- [Body - Fields](../tutorial/body-fields.md) shows how the constraints of a model are written as tags.
- [Body](../tutorial/body.md) shows a model as a struct.
- [Python to Go Cheat Sheet](../learn/python-to-go.md) maps Python idioms to Go ones.
- [Coming from FastAPI](../migration/index.md) is the guide for porting an app, and [Pitfalls](../migration/pitfalls.md) lists the places where a port goes wrong.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Not supported.** FastAPI Go has no Pydantic, so there is no migration between Pydantic versions. Models are Go structs with tags, and the behavior follows Pydantic v2 for errors and JSON Schema. If you are coming from FastAPI, [Coming from FastAPI](../migration/index.md) is the page to read.

See also: [Intentional differences](../compatibility/differences.md).
