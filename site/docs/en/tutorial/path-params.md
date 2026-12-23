# Path Parameters

A path can contain variables, written in curly braces. The client sends their values in the URL, and your handler reads them from the input struct. This page shows how to declare them, how their types are converted and validated, and how to restrict them to a list of values.

## Declare a path parameter { #declare-a-path-parameter }

Put the name in braces in the path, and add a field to the input struct with the `path` tag. The name in the tag must match the name in the path:

{* examples/path-params/main.go region[types,tutorial001] *}

The value of `item_id` in the URL is passed to the handler in `in.ItemID`. If you open `http://127.0.0.1:8000/items/foo`, you get this response:

{* compat/testdata/golden/path-params/001/responses.json case[string] *}

The first lines of the example hold small result structs. Their `json` tags set the keys of the JSON that the handlers return.

This first variant declares the field as `any`, to mirror a parameter with no type. The value stays a string, so `/items/3` returns `"item_id":"3"`. In your own code, declare the type you need, as the next section does.

/// note
A path parameter is always required, because the path cannot match without it. A pointer type or a `default` tag on a `path` field is rejected when you register the route. A mismatch between the braces in the path and the `path` fields is reported when the app is built, before it serves a request.
///

## Path parameters with types { #path-parameters-with-types }

Declare the type of the field. Here `ItemID` is an `int`:

{* examples/path-params/main.go region[tutorial002] *}

The editor can now check the handler: `in.ItemID` is an `int` inside the function.

## Data conversion { #data-conversion }

If you run the example and open `http://127.0.0.1:8000/items/3`, the response is:

{* compat/testdata/golden/path-params/002/responses.json case[int] *}

The value that the handler receives is the integer `3`, not the string `"3"`. FastAPI Go converts the text in the URL to the type of the field.

## Data validation { #data-validation }

If the text cannot be converted, the client gets an error. Open `http://127.0.0.1:8000/items/foo`:

{* compat/testdata/golden/path-params/002/responses.json case[not-int] *}

The status is `422`. The body says that `item_id` in the path is not an integer, and it shows the input that it received. The same happens with `http://127.0.0.1:8000/items/4.2`, because `4.2` is a float, not an integer.

/// tip
The error names the place (`loc`), the kind of error (`type`), a message, and the input. The `schema` package checks the data, and its error messages are those of FastAPI, so a client that handles FastAPI's `422` responses works with these too.
///

## Documentation { #documentation }

The OpenAPI schema knows the type. This is the parameter of the route:

{* compat/testdata/golden/path-params/002/openapi.json path[$.paths./items/{item_id}.get.parameters] *}

The interactive docs at `/docs` and `/redoc` show the parameter with its type, and Swagger UI lets you try values. See [First Steps](first-steps.md) for the docs pages.

## The order of routes matters { #order-matters }

Routes are matched in the order in which you register them. Suppose you have `/users/me`, for the current user, and `/users/{user_id}`, for any user. Register the fixed path first:

{* examples/path-params/main.go region[tutorial003] *}

{* compat/testdata/golden/path-params/003/responses.json case[me] *}

{* compat/testdata/golden/path-params/003/responses.json case[other] *}

If `/users/{user_id}` came first, it would also match `/users/me`, and the handler would receive `"me"` as the `user_id`.

You cannot register two routes for the same method and path to get both: the first one answers. In this app, a `GET` request to `/users` returns the first list:

{* examples/path-params/main.go region[tutorial003b] *}

{* compat/testdata/golden/path-params/003b/responses.json case[users] *}

## Predefined values { #predefined-values }

To limit a path parameter to a fixed set of values, declare the allowed values.

### Create the type { #create-the-type }

Go has no enum type. A named string type with constants for its members does the same job. Give the type an `EnumValues` method that lists the members, which implements the `schema.Enum` interface:

{* examples/path-params/main.go region[model-name] *}

The `EnumValues` method makes the type a named schema in the OpenAPI document, and any other value is a validation error.

/// tip
For a field that is not worth a named type, the `enum` tag lists the allowed values. For example, `enum:"alexnet,resnet,lenet"`.
///

### Declare a path parameter { #declare-an-enum-path-parameter }

Use the type for the field:

{* examples/path-params/main.go region[tutorial005] *}

### Check the docs { #check-the-docs }

The OpenAPI schema lists the possible values, so the interactive docs show them to the client:

{* compat/testdata/golden/path-params/005/openapi.json path[$.components.schemas.ModelName] *}

### Work with the members { #work-with-the-members }

`in.ModelName` has the type `ModelName`, so you compare it with the constants, here in a `switch`. The handler returns the member in its result, and it is written as its string value:

{* compat/testdata/golden/path-params/005/responses.json case[lenet] *}

A value that is not a member, such as `foo`, returns a `422` that lists the allowed values. The comparison is case-sensitive, so `AlexNet` fails too:

{* compat/testdata/golden/path-params/005/responses.json case[invalid] show[response] *}

## Path parameters that contain paths { #path-parameters-containing-paths }

Suppose a route has the path `/files/{file_path}`, and `file_path` holds a path such as `home/johndoe/myfile.txt`. The slashes would end the parameter. A converter after the name makes the parameter match the rest of the path, slashes included:

{* examples/path-params/main.go region[tutorial004] *}

The converter is `:path` in `{file_path:path}`. A request to `/files/home/johndoe/myfile.txt` returns the whole path:

{* compat/testdata/golden/path-params/004/responses.json case[file] *}

If the path of the file starts with a slash, the URL has two slashes after `files`, as in `/files//home/johndoe/myfile.txt`, and the value keeps its leading slash:

{* compat/testdata/golden/path-params/004/responses.json case[absolute] *}

In the OpenAPI schema, the route is written as `/files/{file_path}`, without the converter.

## Recap { #recap }

- Put the name in braces in the path, and declare a field with the `path` tag.
- The Go type of the field decides the conversion and the validation, and the errors are the same as FastAPI's.
- The OpenAPI schema and the interactive docs show the parameter and its type.
- Register fixed paths before paths with a variable that could match them.
- Use a named type with `EnumValues`, or the `enum` tag, for a fixed set of values.
- Use the `:path` converter for a value that contains slashes.

Next: [Query Parameters](query-params.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The tag declares the parameter.** FastAPI treats a function parameter with the name of a path variable as the path parameter. FastAPI Go reads the field tagged `path:"item_id"`, and the field's Go type is the type.
* **Integers are 64 bits.** Go's `int` has 64 bits, so a path value such as `12345678901234567890` is a validation error (`422`), where Python accepts it as a number.
* **Enums are named types.** A Python `Enum` class becomes a named string type with an `EnumValues` method (`schema.Enum`), or the `enum` tag.
* **No untyped parameter.** Every Go field has a type. A field of type `any` mirrors FastAPI's parameter without a type annotation, and the value is a string.
* **Order and converters are the same.** Routes match in the order of registration, and `{file_path:path}` works as in FastAPI.

See also: [Compatibility differences](../compatibility/differences.md).
