# Stream JSON Lines

Sometimes you have a long sequence of items to send, and you do not want the client to wait until you have all of them. This page shows how to send the items as JSON Lines, so that the client gets the first item while you still produce the next ones.

## What a stream is { #what-a-stream-is }

When an app streams data, it starts to send items to the client without waiting for the whole sequence. The client receives the first item and works on it, and the app is still producing the second. The sequence can even be infinite, for example a feed of log lines.

## JSON Lines { #json-lines }

A common format for this is JSON Lines. The app sends one JSON value on each line, and a new line character ends each value. The response has the media type `application/jsonl`, not `application/json`.

It is like a JSON array, but without the brackets and the commas. This is what makes it fit a stream: the client can parse a line as soon as the line is complete, and it does not need the end of the body.

A line cannot contain a literal new line character, but a JSON string can contain the escaped form `\n`. The encoder takes care of it, so you do not have to.

Use JSON Lines to stream the output of a model, logs, telemetry, or any data that you can write as JSON items. To stream bytes, such as a video, see [Stream Data](../advanced/stream-data.md).

## Stream items { #stream-items }

Here is the item type of the examples. The field `description` is a `*string`, so it can be `null`. The tag `required:""` makes it a required key, as in a Python model with `description: str | None` and no default:

{* examples/stream-json-lines/main.go region[item] *}

The data that the handler streams:

{* examples/stream-json-lines/main.go region[items] *}

To stream, return an `iter.Seq[Item]`, a function that calls `yield` for each item. Here `slices.Values` makes the sequence from the slice:

{* examples/stream-json-lines/main.go region[typed] hl[1,2] *}

Register the handler as any other:

{* examples/stream-json-lines/main.go region[register] *}

You do not need a response class. A handler that returns an `iter.Seq`, an `iter.Seq2[T, error]`, or a receive channel `<-chan T` is a JSON Lines stream. The client gets the status `200`, the media type `application/jsonl`, and one line for each item:

{* compat/testdata/golden/stream-json-lines/001/responses.json case[stream] *}

To see the lines come in one by one, use a client that does not buffer the body, for example `curl` with the option `-N`:

```sh
curl -N http://127.0.0.1:8000/items/stream
```

### What the type does { #what-the-type-does }

The type `Item` of the sequence does three things for every item:

* It **validates** the item, with the same rules as a response model.
* It **serializes** the item as compact JSON.
* It **documents** the response in OpenAPI. The media type has an `itemSchema`, which is the schema of one line:

{* compat/testdata/golden/stream-json-lines/001/openapi.json path[$.paths./items/stream.get.responses] *}

The handler runs, and returns the sequence. The sequence itself runs afterwards, in its own goroutine, and the framework writes each line as soon as the sequence yields it. The sequence ends when it returns, and the framework ends the response. A client that disconnects makes `yield` return `false`, and the sequence must return then, as the example does. [Stream Data](../advanced/stream-data.md#stop-when-the-client-leaves) explains this in detail.

/// warning | Do not depend on how the chunks are cut
The bytes of the body are always the lines that you yield, in order. How the bytes are split into the chunks of the HTTP transfer is not fixed. If the sequence waits for I/O or a timer between items, each item is sent when it is ready. If the sequence yields many items without waiting, the framework writes some of them together. Read the body line by line, as a JSON Lines client does, and do not assume that one chunk holds one line. In a test, read the lines, not the chunks. See [Async Tests](../advanced/async-tests.md#streams-and-long-requests).
///

## Stream without a type { #stream-without-a-type }

If you do not know the type of the items, or you do not need to check them, return an `iter.Seq[any]`. The framework converts each item with the encoder of [JSON Compatible Encoder](encoder.md) and writes it as a line:

{* examples/stream-json-lines/main.go region[untyped] hl[1] *}

{* examples/stream-json-lines/main.go region[register-untyped] *}

The items are not validated, and the OpenAPI document has an empty `itemSchema`. There is one more difference that a client can see. The lines of an untyped stream are written the way Python's `json.dumps` writes them, with a space after the comma and after the colon:

{* compat/testdata/golden/stream-json-lines/001/responses.json case[stream-no-annotation] *}

## Errors in a stream { #errors-in-a-stream }

The framework sends the status and the headers before it reads the first item. A failure in the stream therefore cannot become a `500`: the `200` has gone out already. This is true for all of these failures:

* An `iter.Seq2[T, error]` yields an error.
* An item does not match the type `T`.
* The sequence panics.

In each case the framework reports the error, as it does for any server error, and it aborts the connection. The client has the lines that came before, and then a read error, because the response never gets its proper end.

The sequence of this handler yields one item and then an error:

{* examples/stream-json-lines/main_test.go region[seq2] hl[1,4] *}

The test in the example reads the response by lines. It gets the first line, and then sees that the stream did not end normally:

{* examples/stream-json-lines/main_test.go region[seq2-read] hl[2,7] *}

Check the items before you stream, if you can. A failure after the first line cannot send a status to the client.

## Recap { #recap }

* Return an `iter.Seq[T]`, an `iter.Seq2[T, error]`, or a `<-chan T` from a handler, and the response is `application/jsonl` with one line for each item.
* The type `T` validates, serializes, and documents the items. Use `iter.Seq[any]` when you have no type.
* Each line is flushed when the sequence has nothing ready. Read the body by lines, not by chunks.
* A failure in the stream aborts the connection. It does not change the status.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Sequences instead of generators.** FastAPI uses `yield` in the path operation function, with the return type `AsyncIterable[Item]` or `Iterable[Item]`. FastAPI Go returns an `iter.Seq[Item]`, and the handler is a normal function that returns it.
* **No async and sync split.** FastAPI has examples for `async def` and for `def`, with and without a return annotation. In Go there is one handler for each pair, and the type of the sequence plays the role of the annotation.
* **No annotation means `any`.** A generator without a return annotation is an `iter.Seq[any]` here. Its lines use the format of `json.dumps`, as FastAPI writes them. FastAPI also writes the compact format for `AsyncIterable[Any]`, but Go cannot see if you wrote the annotation, so `iter.Seq[any]` always uses the `json.dumps` format.
* **Same bytes, other chunks.** FastAPI sends each yielded item as one HTTP chunk. FastAPI Go can send items that the sequence yields without waiting in one chunk. The body is the same. A client that reads lines does not see the difference.
* **Changes to the injected response.** FastAPI loses a change that the generator makes to the injected `Response`. FastAPI Go keeps the changes that you make before the handler returns the sequence.

See also: [Server-Sent Events (SSE)](server-sent-events.md), [Stream Data](../advanced/stream-data.md), and [Compatibility differences](../compatibility/differences.md).
