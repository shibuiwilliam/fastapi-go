package transport

import (
	"encoding/binary"
	"io"
	"math"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// headerLen is the size of the frame header: one byte for the compression flag and four for
// the length of the message that follows, in big-endian order.
const headerLen = 5

// maxReadStep bounds how much a frame's buffer grows ahead of the bytes that have arrived, so
// that a client cannot make the server reserve a large buffer by claiming a large message.
const maxReadStep = 64 << 10

// ReadFrame reads one length-prefixed message from r into buf (grown if too small; the
// returned slice is the message and may alias buf). hdr is scratch space for the frame header.
// compressed is the frame's compression flag.
//
// The error is io.EOF when r ends before the first byte of a frame, io.ErrUnexpectedEOF when
// it ends inside one, and a status error otherwise: ResourceExhausted when the message is
// longer than maxLen (the body is not read), Internal for an unknown flag.
func ReadFrame(r io.Reader, hdr *[headerLen]byte, buf []byte, maxLen int) (compressed bool, msg []byte, err error) {
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return false, nil, err // io.EOF if nothing was read, io.ErrUnexpectedEOF if part of the header
	}
	switch hdr[0] {
	case 0:
	case 1:
		compressed = true
	default:
		return false, nil, status.Errorf(codes.Internal, "grpc: received unexpected payload format %d", hdr[0])
	}
	n := int64(binary.BigEndian.Uint32(hdr[1:]))
	if n > math.MaxInt {
		return false, nil, status.Errorf(codes.ResourceExhausted, "grpc: received message larger than max length allowed on current machine (%d vs. %d)", n, math.MaxInt)
	}
	if n > int64(maxLen) {
		return false, nil, status.Errorf(codes.ResourceExhausted, "grpc: received message larger than max (%d vs. %d)", n, maxLen)
	}
	msg, err = readN(r, buf[:0], int(n))
	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return false, nil, err
	}
	return compressed, msg, nil
}

// readN reads exactly n bytes from r, appending to buf. The buffer grows with the data that
// arrives, in steps of at most maxReadStep beyond what it already holds.
func readN(r io.Reader, buf []byte, n int) ([]byte, error) {
	if n <= cap(buf) {
		buf = buf[:n]
		_, err := io.ReadFull(r, buf)
		return buf, err
	}
	for len(buf) < n {
		step := min(n-len(buf), max(maxReadStep, len(buf))) // geometric growth keeps the copying linear
		if free := cap(buf) - len(buf); free < step {
			nb := make([]byte, len(buf), len(buf)+step)
			copy(nb, buf)
			buf = nb
		}
		m, err := io.ReadFull(r, buf[len(buf):len(buf)+step])
		buf = buf[:len(buf)+m]
		if err != nil {
			return buf, err
		}
	}
	return buf, nil
}

// putHeader writes the frame header for a message of n bytes.
func putHeader(dst []byte, compressed bool, n int) {
	if compressed {
		dst[0] = 1
	} else {
		dst[0] = 0
	}
	binary.BigEndian.PutUint32(dst[1:headerLen], uint32(n))
}

// maxFrameLen is the longest message the 4-byte length of the frame header can describe.
const maxFrameLen = math.MaxUint32

// tooLargeToSend reports whether a message of n bytes (after compression) must not be sent: it is
// longer than limit, or longer than the frame header can say. The second limit holds whatever
// limit is, or putHeader would send a length that wrapped around.
func tooLargeToSend(n int64, limit int) bool {
	return n > min(int64(limit), maxFrameLen)
}

// sendLimitError is the status of a message that tooLargeToSend refuses.
func sendLimitError(n int64, limit int) error {
	if n > maxFrameLen {
		return status.Errorf(codes.ResourceExhausted, "grpc: message too large (%d bytes)", n) // grpc-go's words
	}
	return status.Errorf(codes.ResourceExhausted, "trying to send message larger than max (%d vs. %d)", n, limit)
}
