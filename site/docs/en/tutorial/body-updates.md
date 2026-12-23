# Body - Updates

An update is a request that changes data that the server has already stored. This page shows how to replace an item with `PUT`, and how to change only some of its fields with `PATCH`.

The examples keep the items in memory, in a map with the keys `foo`, `bar`, and `baz`. Each app has its own map, and the handlers lock it, because requests run at the same time.

## The model { #the-model }

Every field of the item is optional, so a client can send any part of it. The fields use `fastapi.Opt[T]`, which tells apart three states: the client did not send the field, the client sent `null`, and the client sent a value. [Go Types for FastAPI Developers](../learn/go-types.md#opt) introduces it.

{* examples/body-updates/main.go region[item-model] *}

The tags `default:"10.5"` and `default:"[]"` give the value that the field holds when the client leaves it out. A field with a default is still unset in that case, so a partial update does not write the default over the stored value.

The input of the handlers has the item id from the path and the item from the body:

{* examples/body-updates/main.go region[update-in] *}

## Replace with PUT { #update-replacing-with-put }

`PUT` replaces the stored item with the item in the body. Register it with `fastapi.Put`:

{* examples/body-updates/main.go region[tutorial001] hl[5:10] *}

The app responds with the item that it stored. The body can have only some of the fields, and the others get their defaults:

{* compat/testdata/golden/body-updates/001/responses.json case[put-foo] *}

### Warning about replacing { #warning-about-replacing }

A replacement drops what the body leaves out. The item `bar` has a description and the tax `20.2`. After a `PUT` with an empty object, the description is gone, and the tax is the default again:

{* compat/testdata/golden/body-updates/001/responses.json case[put-empty] *}

If you replace an item, send all of its fields. If you only want to change some of them, use `PATCH`.

## Partial updates with PATCH { #partial-updates-with-patch }

`PATCH` updates only the data that the client sends. Register it with `fastapi.Patch`. The handler reads the stored item, and applies the new item over it with `fastapi.ApplyPatch`:

{* examples/body-updates/main.go region[tutorial002] hl[14] *}

`fastapi.ApplyPatch(&stored, in.Item)` copies the `Opt` fields that the client set over `stored`, and keeps the others. A field that the client sent as `null` is set to `null`. A field that the client did not send keeps its stored value:

{* compat/testdata/golden/body-updates/002/responses.json case[patch-name] *}

The next request sends `null` for two fields, so the update clears them:

{* compat/testdata/golden/body-updates/002/responses.json case[patch-null] *}

An empty object changes nothing:

{* compat/testdata/golden/body-updates/002/responses.json case[patch-empty] *}

### A field with a default { #a-field-with-a-default }

`tax` has the default `10.5`, which is not `null`. So the field does not accept `null`, and the request is a validation error:

{* compat/testdata/golden/body-updates/002/responses.json case[patch-tax-null] show[response] *}

### Which fields were set { #which-fields-were-set }

`fastapi.FieldsSet(v)` returns the names of the `Opt` fields of a struct that are set, in the order of the declaration. Use it when you need the list.

/// note | Only Opt fields are tracked
`fastapi.ApplyPatch` and `fastapi.FieldsSet` track the fields of type `fastapi.Opt[T]`. A plain field or a pointer is always written to the output, and the patch never copies it.
///

### Mind the lock { #mind-the-lock }

`fastapi.ApplyPatch` does not lock. When the stored item is shared between requests, as in the example, hold a lock around the read, the patch, and the write back, so that two requests do not overwrite each other. The patch is shallow: a slice, a map, or a pointer in the item is shared with the source, so a value that is patched in must not be changed afterwards by its other owner.

### An item that does not exist { #an-item-that-does-not-exist }

The tutorial does not check that the item exists. A request for an id that is not in the map returns an error that is not an `HTTPException`, so the response is `500`:

{* compat/testdata/golden/body-updates/002/responses.json case[patch-missing-item] show[response] *}

In your own code, return `fastapi.NewHTTPException(404, ...)` for this case, as [Handling Errors](handling-errors.md) shows.

### Partial updates recap { #partial-updates-recap }

To update an item partially:

- Declare the fields of the body as `fastapi.Opt[T]`, with a default when a missing field needs one.
- Read the stored item.
- Call `fastapi.ApplyPatch` to copy the fields that the client set.
- Store and return the result.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **`Opt[T]`, not `exclude_unset`.** FastAPI tells which fields the client sent with `item.model_dump(exclude_unset=True)`. FastAPI Go uses `fastapi.Opt[T]` fields, and `fastapi.ApplyPatch` copies the set ones. Python's `model_copy(update=...)` is the same operation.
* **No `model_fields_set`.** `fastapi.FieldsSet(v)` is the Go name for the set of fields that the client sent.
* **The patch function is `ApplyPatch`.** The name `fastapi.Patch` registers a `PATCH` route, so the function that applies a patch is `fastapi.ApplyPatch`.
* **Locks are yours.** Python's tutorial updates a dictionary in one task. In Go, handlers run at the same time, so you lock shared data.
* **A missing item is a `500`.** Like the Python tutorial, which fails with a `KeyError`, the example returns an error that is not an `HTTPException`.

See also: [Compatibility differences](../compatibility/differences.md), [JSON Compatible Encoder](encoder.md), and [Go Types for FastAPI Developers](../learn/go-types.md).
