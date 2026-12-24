# Code-First Services

In code-first mode, you declare a gRPC service with Go structs and functions. FastAPI Go generates the protobuf descriptors from your types, so you do not write a `.proto` file or run `protoc`. This page shows how to declare the messages and the methods, how the `pb` tag works, and which Go types become which protobuf types.

## Declare the messages { #declare-the-messages }

A message is a struct. Each field that belongs to the message has a `pb:"N"` tag, and `N` is the field number:

{* examples/grpc-code-first/main.go region[imports,messages] hl[16,21,25,29] title["main.go"] *}

The input struct of a method (`SquareIn`, `CountIn`) is the request message. The output struct (`Result`) is the response message. The `json` tags are what REST would send for the same struct. In gRPC, a `json` tag only sets the name of the field in the JSON mapping of protobuf (the `json_name` of the descriptor, which the generated `.proto` shows as `[json_name = "..."]` when it is not the lowerCamel form of the field name). It does not change the wire format, so you can leave the tags out when the struct is only for gRPC.

/// warning | Field numbers are always explicit
FastAPI Go never numbers the fields for you. The number is part of the wire format, and a number that changes with the order of the fields would break every client. Write the number yourself, and do not reuse or change it once a client depends on it.
///

Every exported field of a message struct needs a `pb` tag. A field that you leave without one is a definition error that `Build` reports. Use `pb:"-"` for a field that must stay out of the message, such as a field that only REST needs.

## Declare the methods { #declare-the-methods }

A method is a function with the same shape as a REST handler, `func(ctx context.Context, in In) (Out, error)`:

{* examples/grpc-code-first/main.go region[unary] title["main.go"] *}

`Out` is a struct or a pointer to a struct. A handler that returns a nil pointer causes `Internal`, as a REST handler that returns an invalid response does.

Create a service with `grpcx.NewService`, add the methods with `grpcx.Unary` (and the streaming functions on the [Streaming](streaming.md) page), and register the service with `Mount`:

{* examples/grpc-code-first/main.go region[app,main] hl[3,4,8,12] title["main.go"] *}

The full name of the service, `calc.v1.Calculator`, has the protobuf package (`calc.v1`) and the service name. The package is required. On the wire, the path of a method is `/calc.v1.Calculator/Square`.

The options `grpcx.Description` and `grpcx.Deprecated` set the comment and the `deprecated` option of the service or the method in the generated `.proto` file.

/// info | When errors are reported
A syntax error in a `pb` tag, a method name that is not a protobuf identifier, a name used twice in a service, and a `nil` handler make the registration function panic, because they are local mistakes. All other definition errors are reported together by `App.Build`, which `uvicorn.Main` runs before it listens. Examples are a field without a `pb` tag, a field number used twice, and a Go type that has no protobuf equivalent.
///

## Call the service { #call-the-service }

Run the example:

```sh
go run ./examples/grpc-code-first --port 8000
```

Any gRPC client works. This example does not turn reflection on, so give `grpcurl` the `.proto` file that the types describe. The next section shows that file. Call `Square`:

```sh
grpcurl -plaintext -proto examples/grpc-code-first/testdata/calc.proto \
    -d '{"n": 7}' localhost:8000 calc.v1.Calculator/Square
```

```json
{
  "value": "49"
}
```

The value is the string `"49"` because protobuf's JSON mapping writes a 64-bit integer as a string. [Reflection and Health](reflection-and-health.md) shows how to let tools such as `grpcurl` learn the service from the server without a `.proto` file.

## The generated .proto file { #the-generated-proto-file }

FastAPI Go builds a proto3 file for each protobuf package. This is the file for the example. A test of the example keeps it up to date:

{* examples/grpc-code-first/testdata/calc.proto title["calc.proto"] *}

The request message of a unary or server-streaming method is named `<Method>Request` (`SquareRequest`). Change the name with the `grpcx.RequestName` option. A message that is a named struct keeps the name of its Go type (`Result`). The field names are the snake_case form of the Go field names (`ItemID` becomes `item_id`).

The file is useful for clients in other languages. [Reflection and Health](reflection-and-health.md#export-the-proto-files) shows how to get it from a running app or with the `fastapi-go proto` command.

## The pb tag { #the-pb-tag }

The value of the tag is a field number, followed by options that are separated by commas:

| Tag | Meaning |
|---|---|
| `pb:"3"` | The field has number 3. |
| `pb:"3,name=item_id"` | The field has number 3 and the proto name `item_id`. The default is the snake_case form of the Go name. |
| `pb:"3,zigzag"` | A signed integer is written as `sint32` or `sint64`. |
| `pb:"3,fixed"` | An integer is written as `fixed32`, `fixed64`, `sfixed32`, or `sfixed64`. |
| `pb:"3,wrapper"` | A pointer or `fastapi.Opt[T]` of a scalar is written as the well-known wrapper type (`google.protobuf.StringValue` and so on) instead of a proto3 `optional` field. |
| `pb:"3,oneof=pet"` | The name of the `oneof` of a union field. The default is the name of the field. |
| `pb:"*"` | Only in an input struct. The type of this field is the whole request message. |
| `pb:"-"` | The field is not part of the message. |

A field of type `fastapi.Union2` to `fastapi.Union8` is a `oneof`. Give it one number for each member, in the order of the type arguments, separated by a vertical bar: the tag `pb:"7|8"` on a `fastapi.Union2[Cat, Dog]` field makes a `oneof` with `Cat cat = 7` and `Dog dog = 8`.

A number is from 1 to 536870911, and the range 19000 to 19999 is reserved by protobuf. A number must be unique in a message after FastAPI Go has expanded the embedded structs. The options `zigzag` and `fixed` exclude each other.

## Go types and protobuf types { #go-types-and-protobuf-types }

| Go type | Protobuf type |
|---|---|
| `bool`, `string`, `[]byte` | `bool`, `string`, `bytes` |
| `int`, `int64`, `int32` | `int64`, `int64`, `int32` |
| `int8`, `int16` | `int32`, with a range check |
| `uint`, `uint64`, `uint32` | `uint64`, `uint64`, `uint32` |
| `uint8`, `uint16` | `uint32`, with a range check |
| `float32`, `float64` | `float`, `double` |
| a named type of a scalar (`type Count int`) | the type of the underlying type |
| `[]T`, `[N]T`, `fastapi.Set[T]` | `repeated T` |
| `map[K]V` | `map<K, V>`, where `K` is an integer, a `bool`, or a `string` |
| a struct, a pointer to a struct | a message |
| `time.Time` | `google.protobuf.Timestamp` |
| `time.Duration` | `google.protobuf.Duration` |
| `any`, `map[string]any`, `[]any` | `google.protobuf.Value`, `Struct`, `ListValue` |
| `schema.UUID`, `schema.Email`, the URL types, `netip.Addr`, and other text types | `string`, in the same text form as JSON |
| an integer type that implements `schema.Enum` | an `enum`; the value 0 is required |
| a string type that implements `schema.Enum` | `string`, checked against the members |
| `fastapi.Union2` to `fastapi.Union8` | a `oneof` |

The following types have no protobuf equivalent, and `Build` reports them: `complex64`, `complex128`, channels, functions, interfaces other than `any`, a map whose value is a slice or a map, a slice of pointers to scalars, and a union whose member is a slice, a map, or `any`.

## Presence, required fields, and defaults { #presence-required-fields-and-defaults }

proto3 has no required fields, and a scalar that is not `optional` has no way to tell "not sent" from "zero". This changes how some REST rules work in gRPC:

| Go declaration | Not sent by the client |
|---|---|
| `Name string` | The zero value `""`. It is never a `missing` error, and constraints are checked against the zero value. The `required` tag has no effect. |
| `Name string` with a `default` tag | The default value. The field is a proto3 `optional` field. |
| `Name *string` or `fastapi.Opt[string]` | `nil`, or unset. It is a proto3 `optional` field. With the `required` tag, a missing field is a `missing` error. |
| `Item Item` (a struct) | The zero struct. In REST it would be a `missing` error. |
| `Item *Item` or `fastapi.Opt[Item]` | `nil`, or unset. With the `required` tag, a missing field is a `missing` error. |
| `Tags []string` | An empty list. A `default` tag on a repeated field or a map is a definition error. |

Use a pointer or `fastapi.Opt[T]` when you must tell a missing scalar from its zero value. `Opt[T]` cannot carry a `null`, because protobuf cannot write one: `null` and "not sent" are the same. When the server sends a message, it leaves out a scalar that is zero and has no presence, writes an `optional` field whenever it has a value (even zero), and always writes a struct that is not a pointer.

## Validation { #validation }

The constraint tags on the fields of a message (`ge`, `le`, `min_length`, `pattern`, and the others from [Body - Fields](../tutorial/body-fields.md)) validate the request before the handler runs. The same tags validate the response before it is sent. A request that breaks a constraint is answered with `InvalidArgument`, and a response that breaks one is answered with `Internal`. [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#validation-errors) shows the answer. In the example, `CountIn` has `ge:"0" le:"1000"`:

```sh
grpcurl -plaintext -proto examples/grpc-code-first/testdata/calc.proto \
    -d '{"to": 5000}' localhost:8000 calc.v1.Calculator/Count
```

```text
ERROR:
  Code: InvalidArgument
  Message: validation error: to: Input should be less than or equal to 1000
```

The messages are the ones that REST puts in the `msg` of a `422` response. The location of an error in a message starts with `message` and then the field names, the index of a list element, and the key of a map entry.

If a client sends a field that your struct does not know, FastAPI Go skips it, as protobuf does.

## Share the types with REST and GraphQL { #share-the-types-with-rest-and-graphql }

The `pb` tag is one more tag next to the tags of the other protocols, so one struct can be a REST body, a protobuf message, and a GraphQL type. This is the response struct of the [Unified Handlers](unified-handlers.md) example. The field `Cost` is for REST and GraphQL only:

{* examples/unified/main.go region[models] hl[2:6,8,14:17] title["main.go"] *}

## Differences from grpc-go and from REST { #differences-from-grpc-go-and-from-rest }

* **No `.proto` file is the source of truth.** The Go types are. The `.proto` file is an output that you export for clients in other languages.
* **Missing fields are not errors.** proto3 has no way to tell a missing scalar from a zero. See the table above. In REST, a field without a default that the client leaves out is a `missing` error.
* **A decoding failure is `Internal`.** A message that is not valid protobuf (a cut-off message, a bad `varint`, a string with invalid UTF-8) is answered with `Internal` and the text `grpc: failed to unmarshal the received message`, as grpc-go does. A value that decodes but breaks a constraint is `InvalidArgument`.
* **A number is a number.** A received `any` that holds a number is always a `float64`, because `google.protobuf.Value` has no other number type.

See also: [Struct Tags](../reference/struct-tags.md) and [Streaming](streaming.md).
