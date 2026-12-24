# Resolvers

A resolver is the function that computes the value of a field. In FastAPI Go it has the shape of a REST handler, `func(ctx context.Context, in In) (Out, error)`, and you register it with a package function. This page shows queries, mutations, arguments, field resolvers, and errors.

## Queries { #queries }

`graphql.Query` adds a field to the root type `Query`. The name is the first argument after the schema, and it is used as it is:

{* examples/graphql/full.go region[full-books] hl[3:6,15] *}

- `In` is an input struct. Its fields are the arguments of the field (here `first`), and the fields tagged `depends` are dependencies (here the session). See [Dependencies and Validation](dependencies-and-validation.md). A field that takes nothing uses `struct{}`.
- `Out` is the type of the field. `[]Book` becomes `[Book!]!`. See [Schema](schema.md#nullability) for the other types.
- The `error` is what the client sees as an error of this field. See [Errors](#errors).
- `graphql.ListSizeArg("first")` tells the complexity limit that `first` is the size of the list. See [Query Limits and Production Settings](limits.md).

The resolver can return a pointer when the field is nullable. The `book` field of the example returns a `*Book`, so its type is `Book`, not `Book!`:

{* examples/graphql/full.go region[full-book] *}

## Arguments { #arguments }

The fields of the input struct that have a tag are the arguments. The tags are the ones of the REST input structs:

| Field | Argument |
|---|---|
| `arg:"first"` with no source tag | An argument named `first`. REST ignores this tag. |
| `path:"item_id"`, `query:"limit"`, `body:"input"`, `form`, `file` | An argument. The name is the tag's name in camel case (`itemId`), unless an `arg` tag gives another. |
| `arg:"-"` | Not an argument. The field keeps its zero value in GraphQL. |
| `header`, `cookie` | Not an argument. Read from the HTTP request, as in REST. |
| `depends`, `security` | A dependency. See the next page. |
| No tag | Ignored. |

Because REST does not read the `arg` tag, an `arg` field with no source tag in the input struct of a REST route is a build error. The field would silently stay at its zero value. If a REST route and a resolver share one struct, give the field both tags: `query:"first" arg:"first"`.

The rules for the values are the rules of REST:

- A value type is required (`Int!`). A pointer is optional.
- The `default` tag gives a default. The argument is then optional, and the default is in the SDL (`first: Int! = 10`).
- The constraint tags (`ge`, `le`, `min_length`, `pattern`, and the others) are checked, and a violation is an error of the field. See [Dependencies and Validation](dependencies-and-validation.md#validation).
- `schema.Opt[T]` separates a value that was not sent from `null`. Use it in the input of a partial update.
- A struct argument is an input object (`NewBookInput`). `body:"item"` gives `item: ItemInput!`, and `file:"doc"` gives `doc: Upload`. The type in the schema is nullable, because a Go `*fastapi.UploadFile` cannot say "not null", but the file is required unless you write `file:"doc,optional"`: a missing file, or an explicit `null`, is a `BAD_USER_INPUT` error of the field.

A struct that is a parameter model (`query:""` with no name) is not supported in a resolver. Write the arguments one by one.

## Mutations { #mutations }

`graphql.Mutation` is the same as `Query`, for the root type `Mutation`:

{* examples/graphql/full.go region[full-add-book] hl[3:5] *}

The input object `NewBook` carries the constraint tags, and the `CurrentUser` dependency stops a client that is not logged in. [Dependencies and Validation](dependencies-and-validation.md) shows both answers.

Mutations at the root of an operation run one after the other, in the order of the document. The next one starts when the previous one, with its children, has finished. If a non-null root field fails, the remaining fields do not run.

## Field resolvers { #field-resolvers }

A struct that a query returns has the fields of the struct. A **field resolver** adds a field that runs code. `graphql.Field[Book]` adds `author` to the type `Book`. Its function gets the parent value, always as a pointer, and an input struct:

{* examples/graphql/full.go region[full-author-field] hl[2] *}

The field `Book.author` is `Author` in the SDL. The loader gives it the author with one batched call for the whole list. See [DataLoader](dataloader.md).

There are three ways to add a field:

| Function | The resolver |
|---|---|
| `graphql.Field[Src](s, name, fn)` | A function `func(ctx, src *Src, in In) (Out, error)`. |
| `graphql.Method(s, name, (*Src).Method)` | A method that takes only a context: `func (s *Src) Owner(ctx context.Context) (*User, error)`. |
| `graphql.MethodArgs(s, name, (*Src).Method)` | A method that takes a context and an input struct. |

The methods of a type are never exposed on their own. A method such as `Delete(ctx) (int, error)` would otherwise become a query by accident, so you register each one that you want.

A resolver that has the name of a field of the struct is a build error, because the schema cannot tell which one you mean. Hide the field with `graphql:"-"` to keep the resolver.

A resolver gets the field options of `graphql.Description`, `graphql.Deprecated`, `graphql.Cost`, `graphql.ListSizeArg`, and `graphql.Dependencies`. The last one adds dependencies that run before the resolver and give it nothing, for checks such as authorization. It is the counterpart of `dependencies=[...]` on a FastAPI route.

## Information about the field { #information-about-the-field }

`graphql.InfoFromContext(ctx)` returns a `*graphql.ResolveInfo` inside a resolver. It has the field name, the alias, the parent type, the return type, the response path, and the operation name and type. `SelectedFields()` lists the sub-fields that the query asked for, with fragments and `@skip` and `@include` applied. A resolver can use it to read only what is requested from a database.

A provider gets a context without this information, so that a value that it caches does not depend on the field that asked first.

## Errors { #errors }

A resolver returns an `error`. What the client sees depends on the kind of error:

| The resolver returns | `message` | `extensions` |
|---|---|---|
| A `*graphql.Error` (also wrapped) | Its `Message` | Its `Extensions` |
| A `*fastapi.HTTPException` | The `detail` if it is a string, or the status phrase | `code` from the status (below), and `status` |
| A validation error of an argument, a header, or a cookie | The first problem, and the number of the others | `BAD_USER_INPUT`, and `detail` |
| Any other error, or a panic | `Internal Server Error` | `INTERNAL_SERVER_ERROR` |

The `code` of an `HTTPException` is `BAD_USER_INPUT` for 400 and 422, `UNAUTHENTICATED` for 401, `FORBIDDEN` for 403, `NOT_FOUND` for 404, `BAD_REQUEST` for another 4xx, and `INTERNAL_SERVER_ERROR` for 5xx.

Return a `*graphql.Error` when the client should be able to recognize the error. The last line of the `book` resolver above does it for a book that is not there. The answer has the error next to a `null` at the place of the field. The HTTP status stays `200`, because a GraphQL operation that ran is a success for the transport:

```json
{
  "errors": [
    {
      "message": "book not found",
      "locations": [{"line": 1, "column": 3}],
      "path": ["book"],
      "extensions": {"code": "NOT_FOUND"}
    }
  ],
  "data": {"book": null}
}
```

The other errors are not shown to the client: the message is replaced by `Internal Server Error`, and the real error is reported to the server, as a `500` in a REST route is. `graphql.MaskErrors(false)` turns this off, and so does an App in debug mode. `graphql.WithErrorPresenter(fn)` lets you convert your own errors. Your function runs first for every error of a field. If it returns a `*graphql.Error`, the client gets that. If it returns `nil`, the error goes through the default conversion described above, so you only handle the errors that you care about.

Exception handlers of the App (`fastapi.ExceptionHandler`) do not apply to the errors of fields, because they answer with an HTTP response and a field has none.

A field that fails becomes `null`. If its type is non-null, the `null` moves up to the parent field, and so on, until a nullable field or the root. The `errors` list is in the order of the positions in the result, so it is the same for every run.

## How resolvers run { #how-resolvers-run }

The fields of one level run at the same time, each in its own goroutine, up to `graphql.MaxParallelism` resolvers at once (64 by default). A panic in a resolver is recovered and becomes the error of that field.

/// warning | Resolvers of one operation can run at the same time
A shared value that two resolvers use, and a provider's value that the cache hands to several resolvers, must be safe for concurrent use. Use a mutex, or set `graphql.MaxParallelism(1)` so that only one resolver runs at a time. The results of an operation are the same either way. What changes is the order of the side effects.
///

If a list holds a type that has a resolver, there is a task for every element of the list. Bound the lists, with a `first` argument and a `ListSizeArg`, or with the complexity limit. See [Query Limits and Production Settings](limits.md).
