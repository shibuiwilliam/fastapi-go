# Schema

The GraphQL schema comes from your Go types. You do not write SDL, and you do not repeat the types: the structs that the REST routes use are the object types, and the fields of an input struct are the arguments. This page shows how the types, names, and nullability are derived.

## Object types { #object-types }

A Go struct that a resolver returns is an object type. The fields come from the exported struct fields, in the order of the struct:

{* examples/graphql/full.go region[full-types] hl[1:11] *}

`Author` and `Book` become the types `Author` and `Book`. Three rules decide what is in the schema:

- A field named `AuthorID` with the tag `json:"-"` is not in the schema. A field that is hidden from a REST response is hidden from GraphQL too.
- An unexported field is not in the schema.
- A type is in the schema only when a field can reach it. `Author` is there because `Book.author` returns it.

GraphQL has no maps of arbitrary keys. A `map` or an `any` field becomes the scalar `JSON`, and it can be `null`.

## Field names { #field-names }

The name of a field is the name that the REST layer uses (the `json` tag, or the field name in snake case), converted to camel case: `item_id` becomes `itemId`, and `my_URL` becomes `myUrl`. A name that is already in camel case stays as it is.

Use the `graphql` tag to choose a name yourself:

| Tag | Effect |
|---|---|
| `graphql:"fullName"` | Use this name, as it is written. |
| `graphql:"-"` | Leave the field out of GraphQL only. |
| `graphql:",deprecated=Use name instead"` | Mark the field as deprecated, with a reason. |

`graphql.AutoCamelCase(false)` turns the conversion off for the whole schema (the setting is a schema option: `graphql.NewSchema(graphql.AutoCamelCase(false))`). The names then are the REST names as they are.

The names of the root fields, and of the fields that you add with a resolver, are never converted. You write them in the registration call, and they are used as they are (`graphql.Query(s, "bookById", ...)` is the field `bookById`).

## Descriptions and deprecations { #descriptions-and-deprecations }

The tags `description` and `deprecated` give a field its description and its deprecation, as they do in the OpenAPI schema of a REST model:

| Where | Description | Deprecation |
|---|---|---|
| A type | A blank field `_ struct{}` with the tag `description:"..."`, or the `graphql.Description` option of `graphql.Object` | none |
| A field | The `description` tag | `deprecated:""`, or `graphql:",deprecated=reason"` |
| A resolver or a root field | The `graphql.Description` option | The `graphql.Deprecated("reason")` option |
| An argument | The `description` tag | `deprecated:""`, on an optional argument only |

A required argument cannot be deprecated. The specification does not allow it, and the schema build reports it.

## Input types { #input-types }

A struct that you use as an argument is an input object. In the example, `NewBook` is the argument of a mutation:

{* examples/graphql/full.go region[full-types] hl[13:19] *}

The schema calls it `NewBookInput`: the name of the Go type and the suffix `Input`. The constraint tags (`min_length`, `gt`, `ge`) are the ones of the REST bodies. They are checked when the field runs, and they are not part of the SDL. See [Dependencies and Validation](dependencies-and-validation.md).

If a resolver also returns the same struct, the output type is `NewBook` and the input type is `NewBookInput`, so the two never collide. Use `graphql.Input[T]` or `graphql.TypeName` when you want another name.

## Types { #types }

| Go type | GraphQL type |
|---|---|
| `bool` | `Boolean` |
| `int`, `int64`, `uint`, and the other integers | `Int` |
| `float32`, `float64` | `Float` |
| `string` | `String` |
| `graphql.ID` | `ID` |
| `time.Time`, `schema.Date`, `schema.TimeOfDay`, `time.Duration` | `DateTime`, `Date`, `Time`, `Duration` |
| `schema.UUID`, `netip.Addr`, `netip.Prefix` | `UUID`, `IPAddress`, `IPNetwork` |
| `url.URL`, `schema.HTTPURL`, `schema.AnyURL` | `URL` |
| `any`, `json.RawMessage`, `map[K]V` | `JSON` (nullable) |
| A named struct | An object type |
| A type that implements `schema.Enum` | An enum |
| A type with `MarshalText` and `UnmarshalText` | A scalar named after the Go type |
| `struct{}` without a name | `Void` (always `null`) |
| `[]byte`, an unregistered interface, `error`, a function, a channel | A schema build error |

The scalars `DateTime`, `Date`, `Time`, `Duration`, `UUID`, `IPAddress`, `IPNetwork`, `URL`, and `JSON` appear in the SDL only when a field uses them. They are written with the same encoder as the REST responses, so the same value gives the same JSON in both.

/// warning | Int is 32 bits
GraphQL's `Int` is a signed 32-bit number, so a Go `int64` that does not fit is an error at that position (`Int cannot represent non 32-bit signed integer value: 3000000000`). For a large identifier, use `graphql.ID` or a `string`. A value of NaN or infinity in a `Float` is an error too.
///

## Nullability { #nullability }

In an output type, a pointer, a `schema.Opt[T]`, an interface, and a map are nullable. Every other type is non-null:

| Go type | GraphQL type |
|---|---|
| `string` | `String!` |
| `*string` | `String` |
| `[]Book` | `[Book!]!` |
| `[]*Book` | `[Book]!` |
| `*[]Book` | `[Book!]` |
| `[][]int` | `[[Int!]!]!` |

A `nil` slice is written as `[]`, because the field is `[T!]!`. Use `*[]T` when you want `null`.

If a resolver returns `nil` where the type is non-null, that position is an error (`Cannot return null for non-nullable field Book.title.`), and the `null` moves up to the parent. If the parent is non-null too, it moves further up, as the GraphQL specification says.

For arguments, a value type is required (`T!`), and a pointer is optional. A `default` tag makes the argument optional with a default value. `schema.Opt[T]` tells apart a value that was not sent, a `null`, and a value, which is what a partial update needs. See [Resolvers](resolvers.md#arguments).

## Enums, scalars, unions, and interfaces { #enums-scalars-unions-and-interfaces }

A type that implements `schema.Enum` (the `EnumValues()` method) is a GraphQL enum. The names of the values are the values of `EnumValues()`, so the JSON of a REST response and the enum value of GraphQL are the same word. If a value is not a valid GraphQL name, give the type a method `GraphQLEnumNames() []string` with the same order and length.

Use the registration functions when the default is not what you want, or when a type is not reachable from a field:

| Function | Use |
|---|---|
| `graphql.Object[T]`, `graphql.Input[T]` | Change the name or the description of a type, or add a type that no field reaches. |
| `graphql.Enum[T]` | Change the name or the description of an enum. |
| `graphql.Scalar[T](s, name)` | Name a type that implements `encoding.TextMarshaler` and `encoding.TextUnmarshaler` as a scalar. |
| `graphql.Union[U]` with `graphql.Member[T]()` | Make a Go interface `U` a union of the member types. |
| `graphql.Interface[I, F]` with `graphql.Member[T]()` | Make a Go interface `I` a GraphQL interface. `F` is the struct that has its fields. |

The members of a union or an interface are always registered with `graphql.Member`. Go interfaces are satisfied without a declaration, so the package does not search for the implementations. At run time, the dynamic type of the value picks the member. A value of a type that is not a member is an error at that position.

A `schema.Union2[A, B]` output, which a REST model can use, is also a union, with a name made of the member names (`AB`). Every member must be a named struct. An input cannot be a union, because GraphQL has none.

A generic type is named as Strawberry names it: the type arguments come first and the type name is last (`Page[Book]` becomes `BookPage`). Set the name with `graphql.TypeName` if the result is not what you want.

## The SDL of the example { #the-sdl-of-the-example }

The schema of the bookshop example is this. The route `GET /graphql/schema.graphql` serves it (see [GraphiQL and SDL](graphiql-and-sdl.md)):

```graphql
type Query {
  books(first: Int! = 10): [Book!]!
  book(id: Int!): Book
}

type Book {
  id: Int!
  title: String!
  price: Float!
  author: Author
}

type Author {
  id: Int!
  name: String!
}

type Mutation {
  addBook(input: NewBookInput!): Book!
}

input NewBookInput {
  title: String!
  price: Float!
  authorId: Int!
}

type Subscription {
  bookAdded: Book!
}
```

`Book.author` is not a field of the struct. It was added with a field resolver, which [Resolvers](resolvers.md#field-resolvers) shows. The field `AuthorID` is not in the schema, because of its `json:"-"` tag.

## When the schema is built { #when-the-schema-is-built }

The schema is built and checked when the App is built, which happens at start-up, the first request, in a test client, or when you export the schema. All the definition errors come back together: a type that has no mapping, a duplicate or an invalid name, a union member that is not a struct, a missing `Query`, a resolver that has the name of a struct field, and a provider that is missing.

The schema is frozen when it is built. Registering a field after that panics (`graphql: schema is already built`), because it is a mistake that is found at the place where it is made. You can register fields after `graphql.Mount`, as long as it is before the build.
