package wsproto

import (
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
)

// permessage-deflate (RFC 7692) on top of the stdlib compress/flate.
//
// # Window bits
//
// compress/flate fixes the LZ77 window at 32 KiB (15 window bits) for both
// compression and decompression. The negotiation therefore handles the four
// extension parameters like this:
//
//   - client_max_window_bits (offered with or without a value): accepted and
//     never echoed. The client then uses at most the offered window, and the
//     32 KiB window of the decompressor is large enough for any value from 8
//     to 15. RFC 7692 section 7.1.2.2 allows the response to omit it.
//   - server_max_window_bits=N with N < 15: the compressor cannot shrink its
//     window, but RFC 7692 does not require compressing every message. A
//     message of at most 2^N bytes, compressed without context takeover, only
//     contains back references that point into itself, so every distance is
//     below 2^N and the peer's N bit window suffices. The server accepts the
//     offer, answers with "server_no_context_takeover" and
//     "server_max_window_bits=N", compresses messages of at most 2^N bytes
//     and sends larger messages uncompressed (RSV1 clear), which is always
//     legal. Values outside 8..15 decline the offer.
//   - server_max_window_bits=15 or absent: no restriction; nothing echoed.
//
// Declining an offer means trying the next one, and refusing the extension
// when none is acceptable; it never fails the handshake.

// DeflateOptions configures [DeflateNegotiator].
type DeflateOptions struct {
	// Level is the compress/flate level (flate.BestSpeed ... flate.BestCompression,
	// flate.HuffmanOnly, flate.DefaultCompression). 0 selects flate.DefaultCompression.
	// Any other value is a configuration error: [DeflateNegotiator] panics
	// (a programming error found when the server is configured, like
	// regexp.MustCompile), it is not reported per connection.
	Level int
	// ServerNoContextTakeover makes the server reset its compression context
	// after every message and tells the client so, even if it did not ask. It
	// saves about 1 MiB of memory per connection.
	ServerNoContextTakeover bool
	// ClientNoContextTakeover asks the client to reset its compression
	// context after every message (and resets the server's decompression
	// context), even if it did not ask.
	ClientNoContextTakeover bool
	// Threshold is the smallest message (in bytes) that is compressed; smaller
	// ones are sent as they are. 0 compresses everything, like the websockets
	// library uvicorn uses.
	Threshold int
}

const (
	deflateName = "permessage-deflate"

	// deflateWindow is the size of the sliding window carried between
	// messages when context takeover is on.
	deflateWindow = 1 << 15

	// maxRetained is the largest buffer a connection keeps between messages.
	maxRetained = 64 << 10
)

// deflateTail is the 00 00 ff ff of an empty stored block that every
// compressed message ends with before it is stripped (RFC 7692 section 7.2.1).
var deflateTail = [4]byte{0x00, 0x00, 0xff, 0xff}

// DeflateNegotiator returns an [Options].Negotiate function that accepts the
// first acceptable permessage-deflate offer (RFC 7692), the equivalent of
// uvicorn's ws_per_message_deflate=True. It panics if o.Level is invalid. See
// the comment at the top of deflate.go for how the window-bits parameters
// are handled; the resulting differences from uvicorn are listed in the
// package documentation.
func DeflateNegotiator(o DeflateOptions) func(offers []string) (Extension, string, error) {
	if o.Level == 0 {
		o.Level = flate.DefaultCompression
	}
	if o.Level < flate.HuffmanOnly || o.Level > flate.BestCompression {
		panic(fmt.Sprintf("wsproto: invalid deflate level %d", o.Level))
	}
	return func(offers []string) (Extension, string, error) {
		for _, v := range offers {
			for _, offer := range splitQuoted(v, ',') {
				if ext, hdr, ok := acceptDeflate(offer, o); ok {
					return ext, hdr, nil
				}
			}
		}
		return nil, "", nil
	}
}

// acceptDeflate evaluates one offer. It reports false when the offer is for
// another extension or has to be declined (RFC 7692 section 5).
func acceptDeflate(offer string, o DeflateOptions) (*deflateExt, string, bool) {
	params := splitQuoted(offer, ';')
	if len(params) == 0 || !strings.EqualFold(strings.TrimSpace(params[0]), deflateName) {
		return nil, "", false
	}
	var serverNCT, clientNCT, seenServerBits, seenClientBits bool
	serverBits := 15
	for _, raw := range params[1:] {
		key, val, hasVal, ok := splitParam(raw)
		if !ok {
			return nil, "", false
		}
		switch key {
		case "server_no_context_takeover":
			if serverNCT || hasVal {
				return nil, "", false
			}
			serverNCT = true
		case "client_no_context_takeover":
			if clientNCT || hasVal {
				return nil, "", false
			}
			clientNCT = true
		case "server_max_window_bits":
			bits, valid := parseWindowBits(val)
			if seenServerBits || !hasVal || !valid {
				return nil, "", false
			}
			seenServerBits, serverBits = true, bits
		case "client_max_window_bits":
			if seenClientBits {
				return nil, "", false
			}
			seenClientBits = true
			if hasVal {
				if _, valid := parseWindowBits(val); !valid {
					return nil, "", false
				}
			}
		default:
			return nil, "", false
		}
	}

	p := deflateParams{level: o.Level, threshold: o.Threshold}
	hdr := []string{deflateName}
	if serverNCT || o.ServerNoContextTakeover || serverBits < 15 {
		p.sendNoTakeover = true
		hdr = append(hdr, "server_no_context_takeover")
	}
	if clientNCT || o.ClientNoContextTakeover {
		p.recvNoTakeover = true
		hdr = append(hdr, "client_no_context_takeover")
	}
	if serverBits < 15 {
		p.sendMaxLen = 1 << serverBits
		hdr = append(hdr, fmt.Sprintf("server_max_window_bits=%d", serverBits))
	}
	return newDeflateExt(p), strings.Join(hdr, "; "), true
}

// parseWindowBits parses a window bits value: a decimal integer from 8 to 15
// without leading zeros.
func parseWindowBits(s string) (int, bool) {
	if s == "" || len(s) > 2 || s[0] == '0' {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, n >= 8 && n <= 15
}

// splitParam splits "key" or "key=value" (value possibly a quoted string).
// ok is false for syntactically broken parameters.
func splitParam(s string) (key, val string, hasVal, ok bool) {
	s = strings.TrimSpace(s)
	key, val, hasVal = strings.Cut(s, "=")
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return "", "", false, false
	}
	if !hasVal {
		return key, "", false, true
	}
	val = strings.TrimSpace(val)
	if strings.HasPrefix(val, `"`) {
		uq, ok := unquote(val)
		if !ok {
			return "", "", false, false
		}
		val = uq
	}
	return key, val, true, true
}

// unquote decodes an HTTP quoted-string.
func unquote(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' {
			i++
			if i >= len(s)-1 {
				return "", false
			}
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

// splitQuoted splits s at sep outside of quoted strings. Empty and
// all-space elements are dropped.
func splitQuoted(s string, sep byte) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case c == sep && !quoted:
			if p := s[start:i]; strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
			start = i + 1
		}
	}
	if p := s[min(start, len(s)):]; strings.TrimSpace(p) != "" {
		out = append(out, p)
	}
	return out
}

// deflateParams are the negotiated settings of one endpoint.
type deflateParams struct {
	level     int
	threshold int
	// sendNoTakeover resets the compression context after every message.
	sendNoTakeover bool
	// sendMaxLen, when > 0, is the largest message that is compressed; larger
	// ones go out uncompressed. It requires sendNoTakeover.
	sendMaxLen int
	// recvNoTakeover resets the decompression context for every message.
	recvNoTakeover bool
}

// deflateExt implements [Extension] and io.Closer for permessage-deflate.
// Encode and Decode are independent and each is serialized by its own mutex;
// the Conn calls Encode under its write lock, which keeps the compression
// context in wire order.
type deflateExt struct {
	p deflateParams

	emu       sync.Mutex // guards the fields below until dmu
	enc       *deflater  // persistent compressor when context takeover is on
	out       []byte     // result buffer when the compressor is pooled
	encClosed bool

	dmu       sync.Mutex // guards the fields below
	window    []byte     // last 32 KiB of output, when context takeover is on
	decClosed bool
}

// newDeflateExt creates the extension. It allocates nothing heavy until
// the first message.
func newDeflateExt(p deflateParams) *deflateExt {
	if p.level == 0 {
		p.level = flate.DefaultCompression
	}
	return &deflateExt{p: p}
}

// keepsState reports whether an Encode that returned rsv advanced the
// compression context: only a compressed message with context takeover does.
func (e *deflateExt) keepsState(rsv byte) bool {
	return rsv != 0 && !e.p.sendNoTakeover
}

// RSVMask implements [Extension]: permessage-deflate uses RSV1.
func (e *deflateExt) RSVMask() byte { return rsv1 }

// Encode implements [Extension]. The returned payload is only valid until the
// next call to Encode (the Conn writes it before releasing its write lock).
func (e *deflateExt) Encode(op Opcode, data []byte) ([]byte, byte, error) {
	e.emu.Lock()
	defer e.emu.Unlock()
	if e.encClosed {
		return nil, 0, ErrClosed
	}
	if len(data) < e.p.threshold || e.p.sendMaxLen > 0 && len(data) > e.p.sendMaxLen {
		return data, 0, nil
	}
	if e.p.sendNoTakeover {
		d := getDeflater(e.p.level)
		defer putDeflater(e.p.level, d)
		if err := d.compress(data); err != nil {
			return nil, 0, err
		}
		if cap(e.out) > maxRetained {
			e.out = nil
		}
		e.out = append(e.out[:0], d.buf.b...)
		return e.out, rsv1, nil
	}
	if e.enc == nil {
		e.enc = getDeflater(e.p.level)
	}
	if cap(e.enc.buf.b) > maxRetained {
		e.enc.buf.b = nil
	}
	if err := e.enc.compress(data); err != nil {
		return nil, 0, err
	}
	return e.enc.buf.b, rsv1, nil
}

// Decode implements [Extension]. Decompression stops as soon as the output
// exceeds maxSize (when maxSize >= 0), so a small compressed message cannot
// expand into memory beyond the limit.
func (e *deflateExt) Decode(rsv byte, data []byte, maxSize int64) ([]byte, error) {
	if rsv != rsv1 {
		return nil, protoErr(CloseProtocolError, "reserved bits set that permessage-deflate does not use")
	}
	e.dmu.Lock()
	defer e.dmu.Unlock()
	if e.decClosed {
		return nil, ErrClosed
	}
	in := getInflater()
	defer putInflater(in)
	in.src = msgSource{data: data}
	var dict []byte
	if !e.p.recvNoTakeover {
		dict = e.window
	}
	if err := in.fr.(flate.Resetter).Reset(&in.src, dict); err != nil {
		return nil, err
	}

	out := make([]byte, 0, min(max(len(data)*3, 256), outLimit(maxSize, 1<<20)))
	for {
		if len(out) == cap(out) {
			grow := max(len(out), 512)
			if maxSize >= 0 {
				grow = int(min(int64(grow), maxSize+1-int64(len(out))))
			}
			if grow <= 0 {
				return nil, ErrMessageTooBig
			}
			out = slices.Grow(out, grow)
		}
		buf := out[len(out):cap(out)]
		if maxSize >= 0 {
			if rem := maxSize + 1 - int64(len(out)); int64(len(buf)) > rem {
				buf = buf[:rem]
			}
		}
		n, err := in.fr.Read(buf)
		out = out[:len(out)+n]
		if maxSize >= 0 && int64(len(out)) > maxSize {
			return nil, ErrMessageTooBig
		}
		if err != nil {
			// The stream ends with a sync flush, not a final block, so a
			// well-formed message ends in ErrUnexpectedEOF; a final block
			// ends in io.EOF.
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, protoErr(CloseProtocolError, "invalid compressed message")
		}
	}
	if !e.p.recvNoTakeover {
		e.window = appendWindow(e.window, out)
	}
	return out, nil
}

// outLimit bounds the initial allocation by the message limit.
func outLimit(maxSize int64, fallback int) int {
	if maxSize < 0 || maxSize >= int64(fallback) {
		return fallback
	}
	return int(maxSize) + 1
}

// appendWindow appends out to the history and keeps the last deflateWindow
// bytes.
func appendWindow(w, out []byte) []byte {
	if len(out) >= deflateWindow {
		return append(w[:0], out[len(out)-deflateWindow:]...)
	}
	w = append(w, out...)
	if len(w) > deflateWindow {
		n := copy(w, w[len(w)-deflateWindow:])
		w = w[:n]
	}
	return w
}

// Close releases the pooled buffers. It is called by the Conn when the
// transport is closed and may be called more than once; Encode and Decode
// return ErrClosed afterwards.
func (e *deflateExt) Close() error {
	e.emu.Lock()
	if !e.encClosed {
		e.encClosed = true
		if e.enc != nil {
			// The last payload may still be on its way to the socket; the
			// pooled compressor must not share its buffer.
			e.enc.buf.b = nil
			putDeflater(e.p.level, e.enc)
			e.enc = nil
		}
		e.out = nil
	}
	e.emu.Unlock()
	e.dmu.Lock()
	e.decClosed = true
	e.window = nil
	e.dmu.Unlock()
	return nil
}

// sliceWriter is the compressor's output buffer.
type sliceWriter struct{ b []byte }

func (w *sliceWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}

// deflater is a pooled compressor with its output buffer.
type deflater struct {
	w   *flate.Writer
	buf sliceWriter
}

// compress compresses one message into d.buf (replacing its content),
// continuing the current compression context, and strips the sync-flush tail.
func (d *deflater) compress(data []byte) error {
	d.buf.b = d.buf.b[:0]
	if _, err := d.w.Write(data); err != nil {
		return err
	}
	if err := d.w.Flush(); err != nil {
		return err
	}
	if !bytes.HasSuffix(d.buf.b, deflateTail[:]) {
		return errors.New("wsproto: deflate output does not end with a sync marker")
	}
	d.buf.b = d.buf.b[:len(d.buf.b)-len(deflateTail)]
	return nil
}

// One pool per level: a flate.Writer cannot change its level.
var deflaterPools [flate.BestCompression - flate.HuffmanOnly + 1]sync.Pool

func getDeflater(level int) *deflater {
	if d, ok := deflaterPools[level-flate.HuffmanOnly].Get().(*deflater); ok {
		d.buf.b = d.buf.b[:0]
		d.w.Reset(&d.buf) // forget the previous connection's history
		return d
	}
	d := &deflater{}
	w, err := flate.NewWriter(&d.buf, level)
	if err != nil {
		panic(err) // the level was validated by DeflateNegotiator
	}
	d.w = w
	return d
}

func putDeflater(level int, d *deflater) {
	if cap(d.buf.b) > maxRetained {
		d.buf.b = nil
	}
	deflaterPools[level-flate.HuffmanOnly].Put(d)
}

// inflater is a pooled decompressor and its message source.
type inflater struct {
	fr  io.ReadCloser
	src msgSource
}

var inflaterPool sync.Pool

func getInflater() *inflater {
	if in, ok := inflaterPool.Get().(*inflater); ok {
		return in
	}
	in := &inflater{}
	in.fr = flate.NewReader(&in.src)
	return in
}

func putInflater(in *inflater) {
	in.src = msgSource{} // do not keep the message alive in the pool
	inflaterPool.Put(in)
}

// msgSource yields a compressed message followed by the 00 00 ff ff that
// the sender stripped. It implements io.ByteReader so that flate does not
// wrap it in a bufio.Reader.
type msgSource struct {
	data []byte
	tail int
}

func (s *msgSource) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(s.data) > 0 {
		n := copy(p, s.data)
		s.data = s.data[n:]
		return n, nil
	}
	if s.tail < len(deflateTail) {
		n := copy(p, deflateTail[s.tail:])
		s.tail += n
		return n, nil
	}
	return 0, io.EOF
}

func (s *msgSource) ReadByte() (byte, error) {
	if len(s.data) > 0 {
		b := s.data[0]
		s.data = s.data[1:]
		return b, nil
	}
	if s.tail < len(deflateTail) {
		b := deflateTail[s.tail]
		s.tail++
		return b, nil
	}
	return 0, io.EOF
}
