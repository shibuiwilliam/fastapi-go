package wsproto

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
	"unicode/utf8"
)

type eventKind uint8

const (
	evMessage eventKind = iota + 1 // a complete data message
	evPing
	evPong
	evClose
)

// event is one unit produced by the decoder.
type event struct {
	kind   eventKind
	op     Opcode // evMessage: OpText or OpBinary
	rsv    byte   // evMessage: RSV bits of the first frame
	data   []byte // message or control payload
	code   int    // evClose
	reason string // evClose
}

// decoder turns a byte stream into messages and control events, enforcing
// the receiving rules of RFC 6455. It has no goroutines and no knowledge of
// the connection, which keeps it fuzzable.
type decoder struct {
	br      *bufio.Reader
	server  bool  // frames from the peer must be masked
	maxSize int64 // maximum assembled message size; < 0 means unlimited
	rsvMask byte  // RSV bits an extension may set on the first data frame

	frag    bool
	fragOp  Opcode
	fragRSV byte
	buf     []byte
	v       utf8Validator
}

func newFrameDecoder(br *bufio.Reader, server bool, maxSize int64, rsvMask byte) *decoder {
	return &decoder{br: br, server: server, maxSize: maxSize, rsvMask: rsvMask}
}

// readChunk is the largest single allocation step while reading a payload,
// so a header that claims a huge length cannot force a huge allocation.
const readChunk = 1 << 20

// next returns the next event. Protocol violations are *CloseError values
// with the status code to fail the connection with; I/O errors are returned
// as they are (io.EOF only on a clean end between frames).
func (d *decoder) next() (event, error) {
	for {
		var h frameHeader
		if err := readHeader(d.br, &h); err != nil {
			return event{}, err
		}
		if h.masked != d.server {
			if d.server {
				return event{}, protoErr(CloseProtocolError, "client frames must be masked")
			}
			return event{}, protoErr(CloseProtocolError, "server frames must not be masked")
		}
		if h.op&0x8 != 0 {
			ev, err := d.control(&h)
			if err != nil {
				return event{}, err
			}
			return ev, nil
		}
		ev, done, err := d.data(&h)
		if err != nil {
			return event{}, err
		}
		if done {
			return ev, nil
		}
	}
}

func (d *decoder) control(h *frameHeader) (event, error) {
	switch h.op {
	case OpClose, OpPing, OpPong:
	default:
		return event{}, protoErr(CloseProtocolError, fmt.Sprintf("reserved control opcode 0x%x", byte(h.op)))
	}
	if !h.fin {
		return event{}, protoErr(CloseProtocolError, "fragmented control frame")
	}
	if h.length > maxControlPayload {
		return event{}, protoErr(CloseProtocolError, "control frame payload too long")
	}
	if h.rsv != 0 {
		return event{}, protoErr(CloseProtocolError, "reserved bits set on control frame")
	}
	p, err := d.readPayload(nil, h, false)
	if err != nil {
		return event{}, err
	}
	switch h.op {
	case OpPing:
		return event{kind: evPing, data: p}, nil
	case OpPong:
		return event{kind: evPong, data: p}, nil
	}
	switch {
	case len(p) == 0:
		return event{kind: evClose, code: CloseNoStatus}, nil
	case len(p) == 1:
		return event{}, protoErr(CloseProtocolError, "close frame with 1 byte payload")
	}
	code := int(p[0])<<8 | int(p[1])
	if !validCloseCode(code) {
		return event{}, protoErr(CloseProtocolError, fmt.Sprintf("invalid close code %d", code))
	}
	if !utf8.Valid(p[2:]) {
		return event{}, protoErr(CloseInvalidPayload, "close reason is not valid UTF-8")
	}
	return event{kind: evClose, code: code, reason: string(p[2:])}, nil
}

// data handles a data frame; done reports that a message is complete.
func (d *decoder) data(h *frameHeader) (ev event, done bool, err error) {
	switch h.op {
	case OpContinuation:
		if !d.frag {
			return ev, false, protoErr(CloseProtocolError, "continuation frame without a message to continue")
		}
		if h.rsv != 0 {
			return ev, false, protoErr(CloseProtocolError, "reserved bits set on continuation frame")
		}
	case OpText, OpBinary:
		if d.frag {
			return ev, false, protoErr(CloseProtocolError, "new data frame inside a fragmented message")
		}
		if h.rsv&^d.rsvMask != 0 {
			return ev, false, protoErr(CloseProtocolError, "reserved bits set without a negotiated extension")
		}
		d.frag, d.fragOp, d.fragRSV = true, h.op, h.rsv
		d.buf = nil
		d.v = utf8Validator{}
	default:
		return ev, false, protoErr(CloseProtocolError, fmt.Sprintf("reserved data opcode 0x%x", byte(h.op)))
	}
	if h.length > uint64(math.MaxInt) ||
		d.maxSize >= 0 && uint64(len(d.buf))+h.length > uint64(d.maxSize) {
		return ev, false, d.tooBig()
	}
	validate := d.fragOp == OpText && d.fragRSV == 0
	d.buf, err = d.readPayload(d.buf, h, validate)
	if err != nil {
		return ev, false, err
	}
	if !h.fin {
		return ev, false, nil
	}
	if validate && !d.v.complete() {
		return ev, false, protoErr(CloseInvalidPayload, "text message is not valid UTF-8")
	}
	ev = event{kind: evMessage, op: d.fragOp, rsv: d.fragRSV, data: d.buf}
	d.frag, d.buf = false, nil
	return ev, true, nil
}

func (d *decoder) tooBig() error {
	return protoErr(CloseMessageTooBig, fmt.Sprintf("Message exceeds the maximum size (%d bytes)", d.maxSize))
}

// readPayload appends the (unmasked) payload of h to dst, in chunks.
func (d *decoder) readPayload(dst []byte, h *frameHeader, validate bool) ([]byte, error) {
	remaining := h.length
	pos := 0
	for remaining > 0 {
		n := int(min(remaining, readChunk))
		dst = slices.Grow(dst, n)
		chunk := dst[len(dst) : len(dst)+n]
		if validate {
			// Take what has arrived rather than waiting for the whole chunk, so that
			// an invalid UTF-8 sequence fails the connection as soon as its bytes are
			// here (RFC 6455 section 8.1 "fail fast"; Autobahn 6.4.3 and 6.4.4).
			got, err := d.br.Read(chunk)
			if got == 0 {
				if err == nil || err == io.EOF {
					err = io.ErrUnexpectedEOF
				}
				return nil, err
			}
			chunk, n = chunk[:got], got
		} else if err := readFull(d.br, chunk); err != nil {
			return nil, err
		}
		if h.masked {
			pos = maskBytes(h.key, pos, chunk)
		}
		if validate && !d.v.write(chunk) {
			return nil, protoErr(CloseInvalidPayload, "text message is not valid UTF-8")
		}
		dst = dst[:len(dst)+n]
		remaining -= uint64(n)
	}
	return dst, nil
}
