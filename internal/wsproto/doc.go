// Package wsproto implements the server side of the WebSocket protocol
// (RFC 6455) over HTTP/1.1, with a hook for per-message extensions such as
// permessage-deflate (RFC 7692).
//
// It is the transport beneath fastapi.WebSocket (Starlette's WebSocket) and
// uvicorn's WebSocket support; it replaces what uvicorn gets from the
// "websockets" or "wsproto" libraries. HTTP/2 WebSockets (RFC 8441) are not
// supported, matching uvicorn.
//
// # Overview
//
// [Upgrade] validates the handshake request, takes over the connection with
// [http.Hijacker], writes the 101 response and returns a [Conn]. The handshake
// can be refused by simply not calling Upgrade and writing a normal HTTP
// response instead (uvicorn's "denial response"); when validation inside
// Upgrade fails it writes the error response itself and returns a
// [*HandshakeError].
//
// A [Conn] owns one reader goroutine that is started by [NewConn]. The reader
// assembles messages, validates them (UTF-8, size, protocol rules), answers
// pings, matches pongs and runs the close handshake. Complete messages are
// handed to [Conn.ReadMessage] through a queue of [Options.MaxQueue]
// messages; when the queue is full the reader pauses (backpressure), as
// uvicorn does. If [Options.PingInterval] is set a second goroutine sends
// keepalive pings. Both goroutines end when the transport is closed, which
// happens when the peer closes, when [Conn.Close] or [Conn.CloseNow] is called,
// or when an I/O or protocol error occurs. The owner of a Conn must make sure
// one of those happens, otherwise the goroutines (and the socket) stay alive.
//
// # Concurrency
//
// ReadMessage is meant to be called from one goroutine at a time. WriteMessage,
// Ping and Close may be called concurrently from any number of goroutines;
// frames are serialized by an internal lock that waits with the caller's
// context. Cancelling the context of ReadMessage does not affect the
// connection. Cancelling the context of a write that is already on the wire
// does: a half-written frame cannot be resumed, so the connection is failed
// and later calls return [ErrClosed].
//
// # Backpressure and its limits
//
// The reader pauses when [Options.MaxQueue] complete messages are waiting for
// ReadMessage, as uvicorn does after each message. While it is paused it
// also does not read pings or pongs, so a slow consumer delays pong replies
// (and the keepalive pong the peer sends to this side), exactly like uvicorn.
// Applications that must stay responsive have to keep calling ReadMessage.
//
// The reader writes pongs and the close echo itself, synchronously, under the
// same write lock as WriteMessage. During heavy simultaneous traffic in both
// directions with a peer that stops reading, the reader can therefore stall
// for up to [Options.CloseTimeout] (control frames are written with that
// deadline) before the connection is failed. Moving control replies to a
// dedicated writer goroutine is a possible follow-up.
//
// # Close codes
//
// A transport that disappears without a close handshake is reported as
// status 1006 ([CloseAbnormal], with [CloseError].Err set), which is what RFC
// 6455 prescribes. uvicorn's websockets implementation reports 1005 in the
// ASGI "websocket.disconnect" message when the handshake had completed and the
// connection was not a denial response; mapping CloseError to ASGI-style
// disconnect codes is the responsibility of the layer above (fastapi.WebSocket).
// Likewise, 1012 on server shutdown is sent by that layer through [Conn.Close].
//
// # Text validation on write
//
// The package does not validate outgoing data: text messages passed to
// [Conn.WriteMessage] and close reasons passed to [Conn.Close] must be valid
// UTF-8, which is the caller's responsibility (a peer will fail the
// connection with 1007 otherwise).
//
// # Extensions
//
// RFC 7692 style extensions plug in through [Extension]. The decoder allows
// the RSV bits returned by [Extension.RSVMask] on the first frame of a data
// message and passes the reassembled payload to [Extension.Decode]; outgoing
// messages go through [Extension.Encode], which the Conn calls with its write
// lock held so that stateful extensions see messages in wire order. An
// extension that implements io.Closer is closed when the transport is closed.
// Without an extension any RSV bit is a protocol error (1002).
//
// # permessage-deflate
//
// [DeflateNegotiator] provides permessage-deflate (RFC 7692) as the
// [Options].Negotiate hook; it corresponds to uvicorn's ws_per_message_deflate
// (on by default there). Messages are compressed one by one with RSV1 on the
// first frame, the 00 00 ff ff tail is removed and added back, and the
// decompression context is carried between messages unless the peer asked
// for no_context_takeover. Decompression is streamed and stops as soon as the
// output exceeds [Options.MaxMessageSize], failing with 1009, so a small
// "zip bomb" cannot allocate more than the limit. (The compressed form must
// also fit in MaxMessageSize, because the frame layer checks it first.)
//
// The standard library's compress/flate has a fixed 32 KiB window, which
// shapes the negotiation: client_max_window_bits is accepted and not echoed;
// server_max_window_bits=N (8 to 15) is honoured by compressing only
// messages of at most 2^N bytes, without context takeover, and sending larger
// ones uncompressed; invalid parameters decline the offer. uvicorn's default
// "sansio" implementation additionally pins both window sizes to 12 and uses
// memLevel 5, which this package does not reproduce (its "legacy" and
// "wsproto" implementations use the defaults of their libraries). Compressors
// with context takeover cost roughly 1 MiB per connection;
// ServerNoContextTakeover trades compression ratio and CPU for memory, and
// compressors are pooled.
//
// Compression happens with the connection's write lock held. Writing one very
// large message therefore delays other writers, pong replies and the close
// frame until it is compressed. A context that ends during compression does
// not abort it; the frame is then not sent, and the connection is failed only
// if a context-takeover compressor already advanced (see [Conn.WriteMessage]).
package wsproto
