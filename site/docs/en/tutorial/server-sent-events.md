# Server-Sent Events (SSE)

Sometimes the server has news for the client, and the client should not have to ask for it again and again. This page shows how to push events to the client with Server-Sent Events, the format that browsers read natively with the `EventSource` API.

SSE is similar to [Stream JSON Lines](stream-json-lines.md). The difference is the format: SSE uses the media type `text/event-stream`, and it has fields for the name, the ID, and the reconnection time of an event.

## What Server-Sent Events are { #what-server-sent-events-are }

SSE is a standard for sending data from the server to the client over a plain HTTP response. Each event is a short block of text lines, and a blank line ends it. A line is a field, such as `data`, `event`, `id`, or `retry`, with its value.

An event with only data looks like this:

```text
data: {"name":"Portal Gun","price":999.99}

data: {"name":"Plumbus","price":32.99}

```

SSE is common for live notifications, the chat output of a model, logs, and other cases where the server pushes updates. To stream bytes, such as a video, see [Stream Data](../advanced/stream-data.md).

## Stream events { #stream-events }

To stream SSE, return an `iter.Seq[T]` from the handler, and select the response class `fastapi.EventSourceResponse` for the route. Here is the item type of the examples:

{* examples/server-sent-events/main.go region[item] *}

The response class is a value that you pass to the registration function. The example makes it once and uses it for every route:

{* examples/server-sent-events/main.go region[sse-class] *}

The handler returns the sequence, and the route names the class:

{* examples/server-sent-events/main.go region[typed] hl[1,2] *}

{* examples/server-sent-events/main.go region[register] hl[1] *}

Each item that the sequence yields is one event. The item is validated against `Item`, serialized as JSON, and sent in the `data` field. The `Content-Type` has the charset, and two more headers tell the client and the proxies not to cache or buffer the stream:

{* compat/testdata/golden/server-sent-events/001/responses.json case[stream] headers[content-type,cache-control,x-accel-buffering] *}

The sequence runs in its own goroutine, after the handler has returned. When the client disconnects, `yield` returns `false`, and the sequence must return. See [Stream Data](../advanced/stream-data.md#stop-when-the-client-leaves).

To try it with a client that does not buffer, use `curl` with the option `-N`:

```sh
curl -N http://127.0.0.1:8000/items/stream
```

The handler can also return an `iter.Seq2[T, error]` or a receive channel `<-chan T`. The route can use any HTTP method, not only `GET`.

The type of the items is part of the OpenAPI document. The `itemSchema` describes one event, and it points to `Item` for the content of `data`:

{* compat/testdata/golden/server-sent-events/001/openapi.json path[$.paths./items/stream.get.responses] *}

### Stream without a type { #stream-without-a-type }

If you do not need the type, return an `iter.Seq[any]`. The framework converts each item with the encoder of [JSON Compatible Encoder](encoder.md):

{* examples/server-sent-events/main.go region[untyped] hl[1] *}

{* examples/server-sent-events/main.go region[register-untyped] *}

The items are not validated. Their JSON is written the way Python's `json.dumps` writes it, with a space after the comma and the colon:

{* compat/testdata/golden/server-sent-events/001/responses.json case[stream-no-annotation] show[response] *}

## Set the fields of an event { #set-the-fields-of-an-event }

To set `event`, `id`, `retry`, or a comment, yield a `fastapi.ServerSentEvent` instead of plain data. The item is not validated against a type then, and the framework writes the fields that you set. Here is the item type of the example:

{* examples/server-sent-events/main.go region[priced-item] *}

The handler yields a comment first. Clients ignore comments, so a comment is a way to open the stream or to keep it alive. After it, each event has a name, an ID, and a reconnection time of `5000` milliseconds:

{* examples/server-sent-events/main.go region[server-sent-event] hl[3,7] *}

The `Data` field is always encoded as JSON. You can pass any value that can be written as JSON, such as a struct, a map, or a string. A string is quoted.

{* compat/testdata/golden/server-sent-events/002/responses.json case[stream] show[response] *}

The fields of `ServerSentEvent` are:

| Field | Sent as | Meaning |
|---|---|---|
| `Data` | `data:` | The payload, encoded as JSON. |
| `RawData` | `data:` | The payload as it is, without encoding. |
| `Event` | `event:` | The name of the event. It must be one line. |
| `ID` | `id:` | The ID of the event. It must be one line and cannot contain a NUL. |
| `Retry` | `retry:` | The reconnection time in milliseconds. It cannot be negative. `nil` leaves it out. |
| `Comment` | a line that starts with `:` | A comment. It can have several lines. |

The framework checks these rules before it writes an event. A value with a line break in `Event` or `ID` would let the value inject other fields into the stream, so it is an error. The error ends the stream like any other error in a stream. See [Errors in a stream](#errors-in-a-stream).

## Send raw data { #send-raw-data }

To send data without the JSON encoding, use `RawData` instead of `Data`. It is useful for text that you have already formatted, such as a log line, or for a marker such as `[DONE]`:

{* examples/server-sent-events/main.go region[raw-data] hl[9] *}

{* compat/testdata/golden/server-sent-events/003/responses.json case[logs] show[response] *}

/// note
`Data` and `RawData` are mutually exclusive. Set only one of them on an event. A value with several lines is sent as several `data:` lines, one for each line, so the value cannot start another event.
///

## Resume with `Last-Event-ID` { #resume-with-last-event-id }

When a browser loses the connection, it connects again and sends the ID of the last event that it received in the header `Last-Event-ID`. Read it as a header parameter, and continue from the next event:

{* examples/server-sent-events/main.go region[last-event-id] hl[2,6,13] *}

The field is a `*int`, so it is `nil` when the client sends no header. The events have the IDs `0`, `1`, and `2`, so the client that has the last event `1` receives only the event `2`:

{* compat/testdata/golden/server-sent-events/004/responses.json case[after-1] *}

A header that is not an integer is a validation error, as for any header parameter:

{* compat/testdata/golden/server-sent-events/004/responses.json case[not-a-number] *}

## SSE with POST { #sse-with-post }

SSE works with every HTTP method. This is useful for protocols that stream events as the answer to a `POST`, such as the chat endpoints of language model services. The handler reads the body as usual:

{* examples/server-sent-events/main.go region[prompt] *}

{* examples/server-sent-events/main.go region[post] hl[1,2,6,10] *}

The body is validated before the stream starts, so an invalid body gets the normal `422`. The events carry the words, and a last event tells the client that the answer is complete:

{* compat/testdata/golden/server-sent-events/005/responses.json case[chat] *}

The browser `EventSource` can only send `GET`. A client for a `POST` stream is a program, or a script that reads the response body with the `fetch` function.

## Technical details { #technical-details }

FastAPI Go follows the usual practices of SSE, and you do not have to do anything for them:

* **Keepalive.** If the stream has had no event for 15 seconds, the framework sends the comment `: ping`, and then again every 15 seconds of silence. It keeps proxies from closing a connection that looks idle. The time cannot be changed, as in FastAPI.
* **No caching.** The response has the header `Cache-Control: no-cache`.
* **No buffering.** The response has the header `X-Accel-Buffering: no`, which tells proxies such as Nginx not to buffer the stream.
* **Flush.** The framework sends an event when the sequence has nothing more ready. If the sequence yields many events without waiting, some of them are written together.

/// warning | Do not depend on how the chunks are cut
The bytes of the body are the events that you yield, in order. How they are split into the chunks of the HTTP transfer is not fixed. A client reads events by their blank lines, and a test reads lines, not chunks. See [Async Tests](../advanced/async-tests.md#streams-and-long-requests).
///

### Errors in a stream { #errors-in-a-stream }

The status and the headers are sent before the sequence runs. A failure later, such as an error from an `iter.Seq2`, an event that breaks the rules above, or a panic, cannot change the status. The framework reports the error and aborts the connection. The client has the events that came before, and then a read error. [Stream JSON Lines](stream-json-lines.md#errors-in-a-stream) shows an example.

## Recap { #recap }

* Return an `iter.Seq[T]` and select `fastapi.EventSourceResponse`, and each item is an event with the JSON of the item in `data`.
* Yield a `fastapi.ServerSentEvent` to set `Event`, `ID`, `Retry`, and `Comment`, and use `RawData` for data that is not JSON.
* Read the header `Last-Event-ID` to resume a stream.
* SSE works with `POST` and every other method.
* The framework sends a keepalive comment after 15 seconds of silence, and the headers that stop caching and buffering.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Sequences instead of generators.** FastAPI uses `yield` in the path operation function and `response_class=EventSourceResponse`. FastAPI Go returns an `iter.Seq`, and the route has `fastapi.ResponseClass[fastapi.EventSourceResponse]()`. The Python variants for `async def` and `def` are one handler here.
* **Empty values need a flag.** FastAPI sends `id=""` and `raw_data=""`, and both have a meaning: the first resets the last event ID of the client, and the second sends an empty message. A Go string cannot tell an empty value from an unset one, so FastAPI Go adds the fields `ResetID` and `EmptyData` for these two. An empty `Event` is not sent, because a client reads `event:` with no name as an event without a name. `Data` is unset when it is `nil`, a nil pointer, a nil map, or a nil slice.
* **Errors keep the earlier events.** When the stream fails, FastAPI cancels its task group, and it can lose events that were waiting. FastAPI Go delivers all the events that came before the error.
* **The sequence starts after the headers.** FastAPI starts to produce events before the response starts. FastAPI Go sends the headers first, and then runs the sequence.
* **Structs are written as models.** `Data` with a struct is written as compact JSON, as a model. FastAPI writes a dataclass in the `json.dumps` format.
* **Same bytes, other chunks.** The bytes of the response are the same as FastAPI's. FastAPI sends each event as one chunk. FastAPI Go can write events that the sequence yields without waiting in one chunk.

See also: [Stream JSON Lines](stream-json-lines.md), [Stream Data](../advanced/stream-data.md), and [Compatibility differences](../compatibility/differences.md).
