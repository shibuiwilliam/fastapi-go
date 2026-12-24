# Streaming

gRPC has four kinds of methods: the client sends one message or many, and the server answers with one message or many. This page shows how to write each kind in code-first mode, and what happens to errors, validation, and cleanup in a stream.

## The four kinds { #the-four-kinds }

The kind of a method decides the shape of the handler. The input struct `In` holds the dependencies and the `metadata` fields, and the messages come from the request or from the stream:

| Kind | Register with | Handler |
|---|---|---|
| Unary | `grpcx.Unary` | `func(ctx, In) (Out, error)` |
| Server stream | `grpcx.ServerStream` | `func(ctx, In) (iter.Seq2[Out, error], error)` |
| Client stream | `grpcx.ClientStream` | `func(ctx, In, reqs iter.Seq2[Req, error]) (Out, error)` |
| Bidirectional stream | `grpcx.BidiStream` | `func(ctx, In, stream *grpcx.Stream[Req, Res]) error` |

All four are registered on the same service, and the example registers one of each:

{* examples/grpc-code-first/main.go region[app] hl[4:7] title["main.go"] *}

The `pb` fields of `In` are the request message of a unary or a server-streaming method. In a client-streaming or bidirectional method, the messages come from the stream, so `In` must not have `pb` fields (a `pb:"-"` field is fine). A definition that breaks this rule is a `Build` error. Most of these methods use `struct{}` or a struct with only dependencies.

## Server stream { #server-stream }

A server-streaming method gets one request and returns a sequence of responses, an `iter.Seq2[Out, error]`. FastAPI Go reads the sequence, validates each element, and sends it as one message:

{* examples/grpc-code-first/main.go region[server-stream] hl[2,4] title["main.go"] *}

The `yield` function returns `false` when a send fails, for example because the client went away. Stop the sequence then. Check `ctx.Err()` as well, because a long sequence that never sends would not notice the cancellation.

The shape is the same as that of a streaming REST route, so one function can be registered with both `fastapi.Get` and `grpcx.ServerStream`. The [Unified Handlers](unified-handlers.md) example does that for `streamItems`:

{* examples/unified/main.go region[stream-items] title["main.go"] *}

An error in the sequence, `yield(nil, err)`, ends the stream with the status that the error maps to. The error of the handler itself, before it returns the sequence, answers the call as for a unary method. See [Dependencies, Metadata, and Errors](dependencies-metadata-errors.md#how-an-error-becomes-a-status). A response that breaks its constraints ends the stream with `Internal`.

Call the method. The client reads the messages as the server sends them:

```sh
grpcurl -plaintext -proto examples/grpc-code-first/testdata/calc.proto \
    -d '{"to": 3}' localhost:8000 calc.v1.Calculator/Count
```

```json
{
  "value": "1"
}
{
  "value": "2"
}
{
  "value": "3"
}
```

## Client stream { #client-stream }

A client-streaming method reads the request messages from a sequence, `reqs`, and returns one response when it is done:

{* examples/grpc-code-first/main.go region[client-stream] hl[3:5] title["main.go"] *}

The sequence ends when the client closes its side. Each element is decoded and validated when you read it. A message that breaks its constraints arrives as `(zero, err)`, where `err` is a validation error. The handler can skip the message and go on, as this one does, or return the error, which answers the call with `InvalidArgument`. A failure of the transport, such as a broken connection, ends the sequence after its error.

In the example, `Number` has `ge:"0"`, so the message `-2` is skipped:

```sh
printf '{"n":1}\n{"n":-2}\n{"n":3}\n' | grpcurl -plaintext \
    -proto examples/grpc-code-first/testdata/calc.proto \
    -d @ localhost:8000 calc.v1.Calculator/Sum
```

```json
{
  "value": "4"
}
```

## Bidirectional stream { #bidirectional-stream }

A bidirectional method reads and writes a `*grpcx.Stream[Req, Res]` until it returns. What the handler returns is the status of the call; a `nil` is `OK`:

{* examples/grpc-code-first/main.go region[bidi-stream] hl[4,5,6,12] title["main.go"] *}

* `Recv()` returns the next request message. At the end of the client's messages, it returns `io.EOF`. A message that breaks its constraints is returned as a validation error, and the next call to `Recv` goes on with the next message.
* `All()` is the same as a loop of `Recv` calls. It is an `iter.Seq2[Req, error]`, and it stops at `io.EOF`.
* `Send(m)` validates the response and sends it. A response that is not valid is not sent, and `Send` returns the error.

The two directions are independent. You can call `Recv` and `Send` from different goroutines at the same time. Two goroutines must not call `Send` at once, and two must not call `Recv` at once, which is the rule of grpc-go's `grpc.ServerStream`. If you start a goroutine to read, make sure that it ends when the handler returns, for example by passing it the context.

Each response arrives while the client is still sending:

```sh
printf '{"n":1}\n{"n":2}\n{"n":3}\n' | grpcurl -plaintext \
    -proto examples/grpc-code-first/testdata/calc.proto \
    -d @ localhost:8000 calc.v1.Calculator/Running
```

```json
{
  "value": "1"
}
{
  "value": "3"
}
{
  "value": "6"
}
```

## Validation errors in a stream { #validation-errors-in-a-stream }

When a message of a stream breaks its constraints, the validation error says which message it is. The text of the status is `validation error in message 2: ...`, with the number of the message in the stream. The error carries the `google.rpc.BadRequest` with the field names, as for a unary method.

A failure of the wire, such as a message that is not valid protobuf or a lost connection, stays failed. Every later `Recv` returns the same error, and `All` and `reqs` end after it. Only validation errors let you go on with the next message.

## Dependencies and cleanup { #dependencies-and-cleanup }

The providers of a streaming method are solved once, before the handler starts, as for a unary method. A method whose `In` has providers uses the same dependency system as REST. The cleanups run in the same two steps as for a route:

* **Function-scoped cleanups** run after a server-streaming handler has returned the sequence, before the first message is sent, as they do for a streaming REST response. For a bidirectional method, they run when the handler returns.
* **Request-scoped cleanups** run after the status of the call is sent.

See [Dependencies with yield](../tutorial/dependencies/dependencies-with-yield.md#when-the-cleanup-runs) for the two scopes.

## Differences from grpc-go { #differences-from-grpc-go }

* **Iterators instead of stream objects.** A grpc-go handler of a server stream receives a `Send` method, and a client-streaming handler calls `Recv` in a loop. FastAPI Go handlers use `iter.Seq2` for these two kinds, and `*grpcx.Stream` only for the bidirectional kind.
* **Cardinality is checked.** A unary or server-streaming call that arrives with no request message, or with more than one, fails with `Internal` and the text `cardinality violation`, as in grpc-go. The client must close its side after the single message, which grpc-go's client does.
* **Validation errors do not end the stream.** In grpc-go, you decode the messages yourself. Here, a message that breaks its constraints is an error in the sequence, and the handler decides to go on.

See also: [Code-First Services](code-first.md) and [Serving gRPC](serving.md#deadlines-and-cancellation).
