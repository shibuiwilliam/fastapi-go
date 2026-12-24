# Stream Data

Sometimes you do not have the whole body when the request arrives, or the body is too big to keep in memory. This page shows how to stream raw text and bytes, such as a long text or an image, so that the client receives the first chunk while you still produce the next ones. For JSON items and events, see [Stream JSON Lines](../tutorial/stream-json-lines.md) and [Server-Sent Events](../tutorial/server-sent-events.md).

## Stream text and bytes { #stream-text-and-bytes }

A handler streams a body when it returns an `iter.Seq` and the route uses the class `fastapi.StreamingResponse`. Each value that the sequence yields is one chunk, and it can be a `string` or a `[]byte`.

This handler yields the lines of a text one by one:

{* examples/stream-data/main.go region[text-stream] hl[1,3:5] *}

The class is chosen with `fastapi.ResponseClass`, as in [Custom Response](custom-response.md). The example registers the same handler under four paths, only to cover the variants of the FastAPI page. In your code, one registration is enough:

{* examples/stream-data/main.go region[stream-class] hl[1] *}

The response has the status `200` and the lines as the body. The chunks are written as they are, so the framework adds no line breaks between them:

{* compat/testdata/golden/stream-data/001/responses.json case[stream] show[response] *}

The same works for bytes. The handler yields a `[]byte` for each line, and the body is the same:

{* examples/stream-data/main.go region[bytes-stream] hl[1,4] *}

/// tip | Reusing a buffer
FastAPI Go copies each `[]byte` when the sequence yields it, so the sequence may reuse one buffer for all the chunks.
///

A raw stream has no media type, so the response has no `Content-Type` header. The OpenAPI document does not describe the content either:

{* compat/testdata/golden/stream-data/001/openapi.json path[$.paths./story/stream.get.responses] *}

## Stop when the client leaves { #stop-when-the-client-leaves }

The sequence runs in its own goroutine, and the response writes each chunk as soon as the sequence yields it. It flushes when the sequence has no next item ready (it is waiting for I/O, a timer or another goroutine), when 16 KiB are waiting, and before the stream ends, so a sequence that waits between items is delivered item by item, and a fast one in a few large writes. A slow client therefore slows the sequence down, and the framework never collects the whole body in memory.

When the client disconnects, the function `yield` returns `false`. The sequence must return then, as the loops above do with `if !yield(line) { return }`. A sequence that ignores the `false` is a bug, as with every `iter.Seq`.

Two other kinds of source work as well:

- An `iter.Seq2[T, error]` can end the stream with an error. The framework has already sent the status and the headers when it reads the first chunk, so the error cannot become a `500`. The framework reports it and aborts the connection, and the client sees a body that did not end properly.
- A channel, `<-chan T`, is a source too. The goroutine that sends on the channel has to watch `r.Context()` and stop when it is done, or it blocks forever after the client has left.

/// info | Changes to the injected response
The sequence runs after the handler has returned. A header or a status that you set on the injected `*fastapi.Response` therefore counts only when you set it before the handler returns, not from inside the sequence.
///

## Stream with a media type { #stream-with-a-media-type }

The class `fastapi.StreamingResponse` has no media type. To stream a file such as an image and to tell the client what it is, write a class of your own. It embeds `fastapi.StreamingResponse` and implements `ResponseClass` to give the media type:

{* examples/stream-data/main.go region[png-class] *}

A handler yields the bytes of the image in chunks, and the route names the new class:

{* examples/stream-data/main.go region[image-stream] hl[1,12,13] *}

The `Content-Type` of the response is now `image/png`, and the OpenAPI document shows it:

{* compat/testdata/golden/stream-data/002/openapi.json path[$.paths./image/stream.get.responses] *}

/// note
The example takes the bytes of the image from a variable. A real route would read them from a file or from a database, in chunks. [Custom Response](custom-response.md#stream-a-file-like-object) shows `fastapi.StreamReader`, which turns an `io.Reader` into a stream and closes it at the end. If the file is on disk and the client should be able to ask for a part of it, use `fastapi.FileResponse`, which supports `Range` requests.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No async and sync split.** FastAPI has a variant for `async def` generators and one for plain generators, with and without a return annotation. In Go there is only the `iter.Seq`, and its type tells the framework what the chunks are, so the variants of the Python page are one handler here.
* **Generators are `iter.Seq`.** `yield` is the function that the sequence calls, and `if !yield(...) { return }` is how the sequence learns that the client has gone.
* **Custom class is a method.** FastAPI subclasses `StreamingResponse` and sets `media_type`. FastAPI Go embeds the struct and implements `ResponseClass`, which returns the media type.
* **The responses match.** The status, the headers, and the body of the requests on this page, and the OpenAPI documents, are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md).
