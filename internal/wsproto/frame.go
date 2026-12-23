package wsproto

import (
	"bufio"
	"encoding/binary"
	"io"
)

// Opcode is a WebSocket frame opcode (RFC 6455 section 5.2).
type Opcode byte

// Frame opcodes.
const (
	OpContinuation Opcode = 0x0
	OpText         Opcode = 0x1
	OpBinary       Opcode = 0x2
	OpClose        Opcode = 0x8
	OpPing         Opcode = 0x9
	OpPong         Opcode = 0xa
)

// RSV bits as they appear in the first header byte.
const (
	rsv1 byte = 0x40
	rsv2 byte = 0x20
	rsv3 byte = 0x10
)

// maxControlPayload is the payload limit of control frames.
const maxControlPayload = 125

// frameHeader is a decoded frame header.
type frameHeader struct {
	fin    bool
	rsv    byte // RSV bits in their header positions (rsv1|rsv2|rsv3)
	op     Opcode
	masked bool
	length uint64
	key    [4]byte
}

// appendHeader appends the header of a frame with an n byte payload. A
// non-nil key sets the mask bit and is appended after the length.
func appendHeader(dst []byte, fin bool, rsv byte, op Opcode, n int, key *[4]byte) []byte {
	b0 := byte(op) | rsv
	if fin {
		b0 |= 0x80
	}
	var maskBit byte
	if key != nil {
		maskBit = 0x80
	}
	switch {
	case n <= 125:
		dst = append(dst, b0, maskBit|byte(n))
	case n <= 0xffff:
		dst = append(dst, b0, maskBit|126, byte(n>>8), byte(n))
	default:
		dst = append(dst, b0, maskBit|127)
		dst = binary.BigEndian.AppendUint64(dst, uint64(n))
	}
	if key != nil {
		dst = append(dst, key[:]...)
	}
	return dst
}

// readHeader reads and validates the framing of one frame header. It returns
// io.EOF only when the stream ends before the first byte; any later EOF is
// io.ErrUnexpectedEOF. Non-minimal or out-of-range length encodings are
// protocol errors.
func readHeader(br *bufio.Reader, h *frameHeader) error {
	// Peek/Discard avoid the allocations of passing scratch arrays to io.Reader.
	b, err := br.Peek(2)
	if err != nil {
		if err == io.EOF && len(b) > 0 {
			err = io.ErrUnexpectedEOF
		}
		return err // io.EOF only if nothing was read
	}
	h.fin = b[0]&0x80 != 0
	h.rsv = b[0] & 0x70
	h.op = Opcode(b[0] & 0x0f)
	h.masked = b[1]&0x80 != 0
	n := uint64(b[1] & 0x7f)
	_, _ = br.Discard(2)
	switch n {
	case 126:
		b, err := peekFull(br, 2)
		if err != nil {
			return err
		}
		n = uint64(binary.BigEndian.Uint16(b))
		_, _ = br.Discard(2)
		if n < 126 {
			return protoErr(CloseProtocolError, "non-minimal payload length encoding")
		}
	case 127:
		b, err := peekFull(br, 8)
		if err != nil {
			return err
		}
		n = binary.BigEndian.Uint64(b)
		_, _ = br.Discard(8)
		if n>>63 != 0 {
			return protoErr(CloseProtocolError, "payload length has the most significant bit set")
		}
		if n <= 0xffff {
			return protoErr(CloseProtocolError, "non-minimal payload length encoding")
		}
	}
	h.length = n
	if h.masked {
		b, err := peekFull(br, 4)
		if err != nil {
			return err
		}
		copy(h.key[:], b)
		_, _ = br.Discard(4)
	}
	return nil
}

// peekFull is Peek where any EOF inside a frame is io.ErrUnexpectedEOF.
func peekFull(br *bufio.Reader, n int) ([]byte, error) {
	b, err := br.Peek(n)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return b, err
}

// readFull is io.ReadFull where a clean EOF in the middle of a frame is
// reported as io.ErrUnexpectedEOF.
func readFull(r io.Reader, p []byte) error {
	_, err := io.ReadFull(r, p)
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// maskBytes XORs b with the masking key, where pos is the index (mod 4) of
// b[0] within the frame payload. It returns the position for the next chunk.
func maskBytes(key [4]byte, pos int, b []byte) int {
	pos &= 3
	n := len(b)
	var k [4]byte
	for i := range k {
		k[i] = key[(pos+i)&3]
	}
	k32 := binary.LittleEndian.Uint32(k[:])
	k64 := uint64(k32) | uint64(k32)<<32
	i := 0
	for ; i+8 <= n; i += 8 {
		binary.LittleEndian.PutUint64(b[i:], binary.LittleEndian.Uint64(b[i:])^k64)
	}
	for ; i < n; i++ {
		b[i] ^= k[i&3]
	}
	return (pos + n) & 3
}
