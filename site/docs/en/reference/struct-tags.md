# Struct Tags

Struct tags are how you tell FastAPI Go where a value comes from, how to check it, and what to say about it in OpenAPI. This page lists every tag that the framework reads, with its value, the places where it works, and the FastAPI argument it replaces. For a gentle introduction, start with the [tutorial](../tutorial/query-params-str-validations.md).

## How tags are read { #how-tags-are-read }

A tag is the usual Go struct tag: `key:"value"`, with the value in double quotes and several tags separated by a space.

- **A mistake is a definition error.** A tag that is not well formed, a key that appears twice, an option that does not exist, a value that does not fit (`ge:"abc"`), and a tag that does not fit the field type are all errors. `(*fastapi.App).Build` reports all of them together, one line each, before the app serves a request. See [Errors](errors.md#build-and-definition-errors).
- **Misspelled keys are caught.** A key that the framework does not know is ignored, because other libraries use struct tags too (`yaml`, `db`, `validate`, and so on). But a key that is close to one of the tags on this page, such as `maxlength` or `gte`, is an error with a suggestion, so a constraint is never lost silently.
- **Boolean tags** (`deprecated`, `hidden`, `required`) are true when the value is `""` or `"true"`, and false for `"false"`. Any other value is an error. Write `deprecated:""`.
- **A source tag on an unexported field** is an error, because the framework cannot set the field.

A field of an input struct has at most one source tag. The other tags describe that field.

## Source tags { #source-tags }

A source tag says where the value of the field comes from. These tags go on the fields of an input struct: the `In` type of a handler, of a provider, and of a struct dependency.

| Tag | Source | Field type | Name when omitted | FastAPI |
|---|---|---|---|---|
| `path:"name"` | The path of the request. | A scalar. | snake_case of the field name. | `Path()` |
| `query:"name"` | The query string. | A scalar, a slice (the key repeated), or a struct (a query parameter model). | snake_case. | `Query()` |
| `header:"name"` | A request header. | A scalar, a slice, or a struct (a header parameter model). | kebab-case (`XToken` is `x-token`). | `Header()` |
| `cookie:"name"` | A cookie. | A scalar, or a struct (a cookie parameter model). | snake_case. | `Cookie()` |
| `body:"name,embed"` | The JSON body, or the raw body for `[]byte` and `string`. | Any type. | snake_case. | `Body()` |
| `form:"name"` | A form field, urlencoded or multipart. | A scalar, a slice, or a struct (a form model). | snake_case. | `Form()` |
| `file:"name,optional"` | A file of a multipart form. | `*fastapi.UploadFile`, `[]*fastapi.UploadFile`, `[]byte`, or `[][]byte`. | snake_case. | `File()`, `UploadFile` |
| `depends:"options"` | Another dependency, by its type. | Any type that a provider supplies. | Not used. | `Depends()` |
| `security:"scopes,options"` | A security scheme, by its type. | Any type that a security scheme supplies. | Not used. | `Security()` |

The rules that go with the table:

- **The name is the name on the wire.** It is the key in the query string, the header name (matched without regard to case), the cookie name, the form field, or the JSON key when several body fields are embedded. It is also the name in the `loc` of an error and in OpenAPI. This is what FastAPI calls the alias, so there is no separate `alias` tag.
- **An empty name on `query`, `header`, `cookie`, and `form` with a struct field** makes the struct a parameter model. The name of a member is its `json` tag name, or else its snake_case field name. In a header model the derived name is kebab-case, and a name you set with a `json` tag is used as it is.
- **`header:"x_token"`** keeps the underscore. FastAPI's `convert_underscores=False` is written by naming the header yourself.
- **`path` is always required.** A pointer, an `Opt`, or a `default` on a path field is an error.
- **`body`.** One body field that is not embedded reads the whole body. Several body fields, or the option `embed`, read a JSON object whose keys are the names of the fields.
- **`file` is required by default**, like `file: UploadFile` in FastAPI. The option `optional` makes it optional.
- **A field with no source tag** receives no request value. Two kinds of field are filled in anyway: the injected types listed below, and an embedded struct without a tag, whose fields count as fields of the parent.

The injected types need no tag. The framework fills them by type:

| Field type | What it is | FastAPI |
|---|---|---|
| `*fastapi.Request` | The request. | `Request` |
| `*fastapi.WebSocket` | The WebSocket connection. | `WebSocket` |
| `fastapi.HTTPConnection` | The request or the WebSocket, through one interface. | `HTTPConnection` |
| `*fastapi.Response` | A temporary response. Its status, headers, and cookies go into the final response. | `Response` |
| `*fastapi.BackgroundTasks` | The tasks to run after the response. | `BackgroundTasks` |
| `fastapi.SecurityScopes` | The scopes that the route asks for. | `SecurityScopes` |

Here is the path, query, and numeric rules together on one route:

{* examples/path-params-numeric-validations/main.go region[tutorial006] hl[4,5,6] *}

An optional query parameter is a pointer, and a parameter with a default is not:

{* examples/query-params/main.go region[tutorial006] hl[10,11,12,13] *}

A header with an underscore in its name, which the framework does not convert to a hyphen:

{* examples/header-params/main.go region[convert-underscores] hl[6] *}

A cookie, a form field, and a body that is embedded under its name:

{* examples/cookie-params/main.go region[route] hl[6] *}

{* examples/request-forms/main.go region[tutorial001] hl[4,5] *}

{* examples/body-multiple-params/main.go region[tutorial005] hl[9] *}

Files, with a required file, then an optional one:

{* examples/request-files/main.go region[upload-file] hl[2] *}

{* examples/request-files/main.go region[tutorial001-02] hl[4,12] *}

### Options of `depends` and `security` { #dependency-options }

The value of `depends` is a list of options separated by commas. The value of `security` is a list of scopes separated by spaces, optionally followed by a comma and the same options. An empty value, `depends:""`, means no options.

| Option | Meaning | Default | FastAPI |
|---|---|---|---|
| `nocache` | Run the provider again for this use instead of sharing the value that the request already has. | The value is shared within the request. | `Depends(use_cache=False)` |
| `scope=function` | The cleanup of the dependency runs before the response is sent. | The scope set with `fastapi.ProvideScope`; otherwise `request` for a provider that returns a cleanup, and no scope for the others. | `Depends(scope="function")` |
| `scope=request` | The cleanup runs after the response is sent. | The same. | `Depends(scope="request")` |
| `scope=lifespan` | The dependency lives for the whole life of the app. It cannot be combined with `nocache` or with `max_concurrency=` on the declaration (give the provider `fastapi.ProvideMaxConcurrency` instead), and a security scheme cannot have this scope, because it reads the request. | The same. | `Depends(scope="lifespan")` |
| `max_concurrency=N` | At most `N` executions at the same time through this declaration. All the routes that use the same input struct share one limit. `N` is an integer of at least 1. | No limit. | `Depends(max_concurrency=N)` |

An option may be given only once, and an unknown option is an error. The options of the tag have counterparts for the route options `fastapi.Dependencies` (`fastapi.UseCache`, `fastapi.DepScope`, and `fastapi.DepMaxConcurrency`) and for providers (`fastapi.ProvideScope` and `fastapi.ProvideMaxConcurrency`). The security scopes of `security:"me items"` are the scopes `me` and `items`; `security:"me,nocache"` has the scope `me` and the option `nocache`.

Constraint, `default`, `required`, and documentation tags are not allowed on a `depends` or `security` field.

{* examples/dependencies-with-yield/events.go region[twice-nocache] hl[4] *}

{* examples/dependencies-with-yield/events.go region[scope-routes] hl[3] *}

{* examples/security-oauth2-scopes/main.go region[read-own-items] hl[2] *}

## Defaults and required fields { #defaults-and-required-fields }

Whether a field is required follows from its Go type and from the two tags `default` and `required`.

| Tag | Value | Meaning | FastAPI |
|---|---|---|---|
| `default:"value"` | The value as text, in the same form that a client would send it. A slice, a map, or a struct takes JSON. `default:"null"` is null for a pointer. | The value that is used when the client sends nothing. It is checked when the app is built. | `= value` |
| `required:""` | Boolean. | Makes a pointer or an `Opt[T]` field required. It may be null. | `Query(...)` on an optional type |

| Go type | `default` | `required` | Required? |
|---|---|---|---|
| `T` (not a pointer, a slice included) | none | | Yes. |
| `T` | set | | No. The default is used. |
| `*T` | none | none | No. The value is `nil`. |
| `*T` | none | set | Yes. The client may send null. |
| `*T` | set | | No. |
| `schema.Opt[T]` | none | none | No. Unset, null, or a value. |
| `schema.Opt[T]` | set, not null | | No. Unset keeps the default, and null is an error. |

A `required` tag on a field that is not a pointer or an `Opt` is an error, because that field is already required unless it has a default. A path field cannot have a default. The two tags cannot be combined on one field.

A default of a form or query parameter is checked at build time: `default:"abc"` on an `int` is a definition error, and so is a list default that is not a JSON array.

{* examples/query-params-str-validations/main.go region[tutorial005] hl[4] *}

{* examples/query-params-str-validations/main.go region[tutorial006c] hl[4] *}

{* examples/query-params-str-validations/main.go region[tutorial012] hl[4] *}

## Constraint tags { #constraint-tags }

Constraint tags check the value. They work on every field that is read from a request (parameters, form fields, and the members of a body model), and on the fields of settings, GraphQL arguments, and gRPC messages. A violation is a 422 error in the format of [Errors](errors.md#validation-errors-422), and the constraint is added to the JSON Schema.

| Tag | Value | Types | Error type | JSON Schema | FastAPI |
|---|---|---|---|---|---|
| `gt:"n"` | A number. | Integers, floats, `time.Time` (a Unix timestamp), `time.Duration` (seconds). | `greater_than` | `exclusiveMinimum` | `gt=` |
| `ge:"n"` | A number. | The same. | `greater_than_equal` | `minimum` | `ge=` |
| `lt:"n"` | A number. | The same. | `less_than` | `exclusiveMaximum` | `lt=` |
| `le:"n"` | A number. | The same. | `less_than_equal` | `maximum` | `le=` |
| `multiple_of:"n"` | A number greater than 0. | Integers, floats, and `time.Duration`. | `multiple_of` | `multipleOf` | `multiple_of=` |
| `min_length:"n"` | An integer of at least 0. | Strings (counted in characters), `[]byte`, slices, maps, and `fastapi.Set`. | `string_too_short`, `bytes_too_short`, or `too_short` | `minLength`, `minItems`, or `minProperties` | `min_length=` |
| `max_length:"n"` | An integer of at least 0. | The same, and the URL types `fastapi.HTTPURL` and `fastapi.AnyURL`. | `string_too_long`, `bytes_too_long`, or `too_long` | `maxLength`, `maxItems`, or `maxProperties` | `max_length=` |
| `pattern:"re"` | A regular expression. | Strings. | `string_pattern_mismatch` | `pattern` | `pattern=` |
| `enum:"a,b"` | The allowed values, separated by commas. | Strings, integers, floats, booleans. | `literal_error` | `enum`, or `const` for one value | `Literal["a", "b"]` |

Some details:

- The bound of an integer field must be an integer. `ge:"1.5"` on an `int` is a definition error. A bound outside the range of the type is reported with the range of the type.
- `pattern` uses the RE2 syntax of Go, and is not anchored: `^` and `$` are yours to write. A pattern that does not compile is a definition error. The classes `\d`, `\w`, and `\s` match Unicode characters, as they do in Python. The error and OpenAPI show the pattern as you wrote it.
- `enum` takes a comma between values. To put a comma or a backslash in a value, write `\,` or `\\`. On a parameter that arrives as text (path, query, header, cookie, form), an `enum` on a number never matches, because the text `"1"` is not the number `1`. That is a definition error, and pydantic behaves the same way: `Literal[1]` rejects `"1"`. Give the field a string type, or a named type that implements `schema.Enum`.
- A named type can be an enumeration too: implement `schema.Enum`, and the values go to `$defs` in OpenAPI as an enum.
- `min_length` and `max_length` on a string count Unicode characters, not bytes. On `[]byte` they count bytes.
- `enum` cannot be combined with another constraint tag on the same field, and a field of a type that already implements `schema.Enum` cannot have the tag.
- `min_length` greater than `max_length` is a definition error.
- A constraint that does not fit the type, such as `min_length` on an `int`, is a definition error.
- A file parameter cannot have a `default` (make it optional with a pointer or with `optional`). A `file` field of type `*fastapi.UploadFile` or `[]*fastapi.UploadFile` cannot have constraint tags either.
- A constraint, `default`, or documentation tag on a field with no source tag is a definition error, because it would have no effect. The members of a model have no source tag by design, and for them these tags are the usual way to write rules.

### Constraints on the items { #constraints-on-the-items }

Add the prefix `items_` to a constraint tag to apply it to the elements of a slice or an array, or to the values of a map, instead of the whole.

| Tag | Applies to |
|---|---|
| `items_gt`, `items_ge`, `items_lt`, `items_le`, `items_multiple_of` | Numeric elements. |
| `items_min_length`, `items_max_length`, `items_pattern` | String elements. |
| `items_enum` | The allowed values of an element. |

`items_ge:"1"` on a `[]int` is `list[Annotated[int, Field(ge=1)]]` in FastAPI. The `loc` of an error ends with the index of the element (or the key of a map value). Only one level exists: `items_items_gt` is an error. For a constraint on an element of an element, give the inner type a name and a `Validate` method. The tag goes in the schema under `items` (under `additionalProperties` for a map). It can be combined with `min_length` and `max_length` of the list itself, and it works on repeated query parameters.

{* examples/query-params-str-validations/main.go region[tutorial004] hl[4] *}

{* examples/query-param-models/main.go region[forbid-filter-params] hl[3,4,5] *}

## Documentation tags { #documentation-tags }

These tags change what OpenAPI says about a field. They do not change how a request is checked.

| Tag | Value | Meaning | FastAPI |
|---|---|---|---|
| `title:"text"` | Text. | The `title` in the schema. | `title=` |
| `description:"text"` | Text. | The `description` in the schema. | `description=` |
| `examples:"[...]"` | A JSON array. | The `examples` of the schema. | `examples=` |
| `deprecated:""` | Boolean. | Marks the field or parameter as deprecated. | `deprecated=True` |
| `hidden:""` | Boolean. | Leaves the parameter, or the whole parameter model, out of OpenAPI. The parameter is still read and checked. | `include_in_schema=False` |
| `format:"name"` | Text. | The `format` in the schema, for example `password`. On a `[]byte` field, `base64` and `hex` instead choose how the bytes are written in JSON. | `json_schema_extra={"format": ...}` |

`hidden` is read on path, query, header, and cookie parameters. On the field of a parameter model (a field with the tag `query:""`, `header:""`, or `cookie:""`), it hides the whole model. On a member inside a model it has no effect, and it is not an error. It does not hide a member of a body model either.

Named examples (`openapi_examples` in FastAPI) have no tag. Use the route options `fastapi.ParameterExamples` and `fastapi.BodyExamples`. See [Options](options.md#route-options).

{* examples/query-params-str-validations/main.go region[tutorial008] hl[4] *}

{* examples/query-params-str-validations/main.go region[tutorial014] hl[4] *}

{* examples/schema-extra-example/main.go region[tutorial002] hl[3,4,5,6] *}

## Names and the `json` tag { #names-and-the-json-tag }

The members of a body model, of a response model, and of a parameter model take their names from the `json` tag, like `encoding/json`. Without it, the name is the snake_case name of the field.

| Tag | Meaning |
|---|---|
| `json:"name"` | The name of the member in JSON, and in the `loc` of an error. This is the alias of a Pydantic field. |
| `json:"-"` | The field is not part of the model. |
| `json:",omitempty"`, `json:",omitzero"` | Leave the value out of the response when it is empty, or when it is the zero value. `omitzero` works with `schema.Opt[T]`, so an unset field can be left out. |
| `json:",string"` | Write a number or a boolean as a JSON string. |

## Model settings { #model-settings }

Settings for a whole model are written on a field named `_` (the blank identifier). It has no value, so it does not change the JSON. A model can have one of each key.

| Key | Value | Meaning | FastAPI |
|---|---|---|---|
| `extra:"forbid"` | `forbid`, `allow`, or `ignore`. | What to do with keys that the model does not declare. `forbid` is an error with the type `extra_forbidden`. | `model_config["extra"]` |
| `title:"text"` | Text. | The title of the model schema. | `model_config["title"]` |
| `description:"text"` | Text. | The description of the model schema. | The docstring |
| `examples:"[...]"` | A JSON array. | The examples of the model schema. | `model_config["json_schema_extra"]` |
| `val_json_bytes:"mode"` | `utf8`, `base64`, or `hex`. | How `[]byte` members are read from JSON. | `model_config["val_json_bytes"]` |
| `ser_json_bytes:"mode"` | `utf8`, `base64`, or `hex`. | How `[]byte` members are written to JSON. | `model_config["ser_json_bytes"]` |

{* examples/query-param-models/main.go region[forbid-filter-params] hl[2] *}

{* examples/json-base64-bytes/main.go region[data-input-output] hl[2] *}

## Union tags { #union-tags }

A field of type `fastapi.Union2` to `fastapi.Union8` holds one of several types. Two tags control how the framework chooses.

| Tag | Value | Meaning | FastAPI |
|---|---|---|---|
| `discriminator:"field"` | The JSON name of the field that tells the members apart. | Choose the member by that field. | `Field(discriminator="pet_type")` |
| `discriminator:""` | Empty. | On the tag field of a member struct: marks it as the discriminator. It needs an `enum` tag with the value of that member. | `Literal["cat"]` field |
| `discriminator:"-"` | A dash. | Ignore the marks on the members and choose in smart mode. | |
| `union_mode:"mode"` | `smart` or `left_to_right`. | `smart` is the default: the member that fits best wins. `left_to_right` takes the first member that validates. | `Field(union_mode=...)` |

A constraint tag on a union field is an error. A `discriminator` with a field name cannot be combined with `union_mode`, because a tagged union has no matching mode. A union in a `form:""` field with a `discriminator` tag becomes a form model that is chosen by that field.

The field of a union that is named by the tag `discriminator:"pet_type"`:

{* examples/union-types/main.go region[discriminator] hl[2] *}

The members of a union that are marked with `discriminator:""`, so that a union in a list needs no tag on its field:

{* examples/union-types/main.go region[member-mark] hl[3,7] *}

## Tags of other packages { #tags-of-other-packages }

The packages for GraphQL, gRPC, and settings read more tags. They live next to the tags above, on the same struct fields.

| Tag | Package | Value | Meaning |
|---|---|---|---|
| `arg:"name"` | `graphql` | The GraphQL argument name. | The field is an argument of a query, a mutation, or a subscription. Constraint tags work on it. `arg:"-"` keeps a field that only REST uses out of the arguments. A field with a `path`, `query`, `body`, `form`, or `file` tag becomes an argument without an `arg` tag, named by the name in its source tag; `arg` only renames it. A `header` or `cookie` field is read from the HTTP request, so an `arg` other than `-` on it is an error. In REST, a field with a source tag and an `arg` tag works as the source tag, and a field with only an `arg` tag is an error in a REST route. |
| `graphql:"name,deprecated=reason,union=Name"` | `graphql` | A name and options, or `-`. `deprecated` alone (no reason) is accepted too. | The name of the field in the GraphQL schema, a deprecation reason, and the name of the union type. `graphql:"-"` hides the field. The name is converted to camelCase unless `graphql.AutoCamelCase(false)` is set, and a name given in the tag is never converted. |
| `pb:"N,options"` | `grpcx` | A field number from 1 to 536870911 (not 19000 to 19999), then options. | The field is part of the protobuf message. Every public field of a message needs a `pb` tag. `pb:"-"` keeps a field out of the message, and `pb:"*"` makes the type of the field the request message. |
| `metadata:"key"` | `grpcx` | A lower-case metadata key (letters, digits, `-`, `_`, and `.`), or `:authority`. A key that starts with `grpc-` is reserved. | The field is read from the gRPC metadata, as a header is in REST. Constraint tags work on it. It cannot be combined with a REST source tag or with a `pb` tag (use `header` to read the same value in both). |
| `env:"NAME1,NAME2"` | `settings` | Environment variable names, or `-`. | The variables to read. The first one that is set wins. `env:"-"` reads no variable. Without the tag, the name is the upper snake_case field name. |

The options of `pb` are written after the number, separated by commas:

| Option | On | Meaning |
|---|---|---|
| `name=ident` | Any field. | The proto field name. The default is the snake_case Go name. |
| `zigzag` | Signed integers. | `sint32` or `sint64`. |
| `fixed` | Integers. | `fixed32`, `fixed64`, `sfixed32`, or `sfixed64`. `zigzag` and `fixed` exclude each other. |
| `wrapper` | `*T` or `Opt[T]` scalars. | A `google.protobuf` wrapper type, in place of proto3 `optional`. |
| `oneof=ident` | Union fields. | The name of the `oneof`. |

A union field has one number for each member, separated by a bar: `pb:"7|8"` for a `schema.Union2`. The members of a message must have different numbers, and a number given twice is an error.

{* examples/unified/main.go region[models] hl[2:6,8] *}

{* examples/grpc-errors/main.go region[metadata] hl[5] *}

{* examples/graphql/full.go region[full-books] hl[4] *}

{* examples/conditional-openapi/main.go region[settings] hl[2] *}

See [GraphQL](graphql.md), [gRPC](grpcx.md), and [Settings](settings.md) for the packages.

## FastAPI arguments without a tag { #fastapi-arguments-without-a-tag }

| FastAPI argument | In FastAPI Go |
|---|---|
| `alias=` | The name in the source tag (`query:"item-query"`), or the `json` tag for a model member. |
| `validation_alias=`, `serialization_alias=` | No counterpart. One name serves both directions. |
| `convert_underscores=False` | Write the header name with the underscore: `header:"x_token"`. |
| `include_in_schema=False` | `hidden:""`. |
| `example=`, `examples=` | `examples:"[...]"`. |
| `openapi_examples=` | `fastapi.ParameterExamples` and `fastapi.BodyExamples`. |
| `embed=True` | The option `embed` of `body`. |
| `discriminator=` | `discriminator:"field"`. |
| `regex=` | Deprecated in FastAPI, and not provided. Use `pattern`. |
| `strict=`, `allow_inf_nan=`, `max_digits=`, `decimal_places=`, `default_factory=` | No tag. A named type with a `Validate` method covers custom rules. |
| `json_schema_extra=`, `alias_priority=`, `validate_default=`, `fail_fast=` | No tag. The JSON Schema of a type can be extended with `schema.JSONSchemaExtender`. |
| `Depends(use_cache=False)` | `depends:"nocache"`. |

## Differences from FastAPI { #differences-from-fastapi }

* **Tags in place of functions.** FastAPI declares a parameter with `Query(ge=1)` as a default value or in `Annotated`. FastAPI Go puts the same words in the struct tag: `` `query:"q" ge:"1"` ``. The tag keys are the FastAPI argument names, so the rules carry over.
* **Pointers decide optional.** A field that accepts `None` in Python is a pointer (`*string`) in Go. A field with a `default` tag is optional without being a pointer.
* **The name is part of the source tag.** The alias of FastAPI is the name in `query:"name"`, so there is no `alias` tag.
* **Mistakes surface at build time.** A bad tag does not fail on the first request. `Build` reports all of them at once.
* **No tag for some `Field()` arguments.** `strict`, `allow_inf_nan`, `max_digits`, `decimal_places`, and `default_factory` have no tag.

See also: [Intentional differences](../compatibility/differences.md).
