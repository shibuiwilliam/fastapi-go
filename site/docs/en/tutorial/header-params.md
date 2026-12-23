# Header Parameters

You read a request header with a field that has the `header` tag. It works like a query, path, or cookie parameter, with the same types and the same validation tags.

## Declare a header parameter { #declare-a-header-parameter }

Put the `header` tag on a field of the input struct. The value of the tag is the name of the header:

{* examples/header-params/main.go region[user-agent] hl[6] *}

`UserAgent` is a pointer, so the header is optional. A client that sends the header gets its value back:

{* compat/testdata/golden/header-params/001/responses.json case[custom] *}

Header names are not case sensitive, so `User-Agent` and `user-agent` are the same header.

If you leave the name out (`header:""`), FastAPI Go builds it from the field name. It splits the name into words and joins them with hyphens, so `UserAgent` becomes `user-agent`. When you write the name, as in this example, it is used as you write it.

## Underscores in names { #underscores-in-names }

When you want an underscore in the header name, write the whole name in the tag. A name in the tag is used as it is, and no underscore is converted:

{* examples/header-params/main.go region[convert-underscores] hl[6] *}

Only the header with the underscore matches. The header with the hyphen does not:

{* compat/testdata/golden/header-params/002/responses.json case[underscore] *}

{* compat/testdata/golden/header-params/002/responses.json case[hyphen] *}

## Duplicate headers { #duplicate-headers }

A client can send the same header more than once. To receive all the values, declare a slice:

{* examples/header-params/main.go region[list] hl[6] *}

The values arrive in the order that the client sent them:

{* compat/testdata/golden/header-params/003/responses.json case[two] *}

A single header whose value has a comma is not split. The value `foo, bar` arrives as one item:

{* compat/testdata/golden/header-params/003/responses.json case[comma] show[response] *}

## The schema { #the-schema }

The header appears in the OpenAPI document with `in` set to `header`. The title is the name with each word in capitals:

{* compat/testdata/golden/header-params/001/openapi.json path[$.paths./items/.get.parameters] *}

## Recap { #recap }

- Use the `header` tag on a field to read a header.
- Header names are matched without regard to case.
- Write the full name in the tag when it has an underscore.
- Use a slice to receive a header that the client sends more than once.

The next page, [Cookie Parameter Models](cookie-param-models.md), groups cookies into a struct.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **A tag, not `Header()`.** FastAPI declares `user_agent: Annotated[str | None, Header()] = None`. FastAPI Go declares `UserAgent *string` with `header:"user-agent"`.
- **Underscores are converted only in derived names.** FastAPI turns `user_agent` into `user-agent`. FastAPI Go does this for a name that it builds from the field name. A name that you write in the tag is used as it is, so `convert_underscores=False` is `header:"strange_header"`.
- **Duplicates are a slice.** `list[str] | None` is `*[]string`.
- **Order of headers.** `net/http` does not keep the order in which headers arrive. `(*fastapi.Request).Headers` lists `Host` first and the other names in ascending order.

See also: [Compatibility differences](../compatibility/differences.md), [Cookie Parameters](cookie-params.md).
