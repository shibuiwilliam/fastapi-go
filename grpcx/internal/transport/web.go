package transport

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// gRPC-Web (PROTOCOL-WEB.md, docs/design/grpc.md §9.16) is the gRPC framing over HTTP/1.1 or
// HTTP/2 for clients that can not read HTTP trailers (browsers). It differs from gRPC in four
// places, all of them here and in the few branches of Call that look at c.web:
//
//   - the status and the trailing metadata are a frame at the end of the body, with the flag
//     0x80 and "name: value\r\n" lines, because a browser does not see HTTP trailers;
//   - the -text variants carry the whole body (both directions) as base64;
//   - HTTP/1.1 is served (unary and server-streaming methods only), with or without a
//     flushing ResponseWriter;
//   - the response's Content-Type is the request's.

// webTrailerFlag is the flag byte of the frame that carries the trailers.
const webTrailerFlag = 0x80

// webBase is the media type of gRPC-Web; "-text" may follow it, then the "+subtype".
const webBase = "application/grpc-web"

// IsWebContentType reports whether ct is a gRPC-Web content type: application/grpc-web or
// application/grpc-web-text, followed by nothing, by "+subtype", or by ";parameters". The
// comparison ignores case.
func IsWebContentType(ct string) bool {
	_, ok := webRest(ct)
	return ok
}

// webRest returns what follows the media type of a gRPC-Web content type, and whether ct is
// one. The "-text" is part of the media type.
func webRest(ct string) (rest string, ok bool) {
	if len(ct) < len(webBase) || !strings.EqualFold(ct[:len(webBase)], webBase) {
		return "", false
	}
	rest = ct[len(webBase):]
	if len(rest) >= len("-text") && strings.EqualFold(rest[:len("-text")], "-text") {
		rest = rest[len("-text"):]
	}
	if rest == "" || rest[0] == '+' || rest[0] == ';' {
		return rest, true
	}
	return "", false
}

// isWebText reports whether ct (a gRPC-Web content type) is the base64 variant.
func isWebText(ct string) bool {
	rest := ct[len(webBase):]
	return len(rest) >= len("-text") && strings.EqualFold(rest[:len("-text")], "-text")
}

// webSubtype is the "+subtype" of a gRPC-Web content type in lower case ("" if there is none).
func webSubtype(ct string) string {
	rest, _ := webRest(ct)
	if rest == "" || rest[0] != '+' {
		return ""
	}
	sub, _, _ := strings.Cut(rest[1:], ";")
	return strings.ToLower(sub)
}

// webState is what a Call keeps of the gRPC-Web variant it speaks. Its fields belong to the
// holder of wmu (the writes).
type webState struct {
	text  bool    // base64 in both directions
	carry [2]byte // the bytes that wait for a third one to make 4 characters (until a flush)
	ncar  int
	buf   []byte // scratch for encoding
}

// write sends p, base64 encoded for the text variant. Between flushes the encoded characters go
// out only in whole groups of 4 (the 1 or 2 bytes that do not fill a group wait for the next
// write); a flush writes them with padding (finish), so that what a client has read after a
// flush ends on a group boundary and holds every frame sent so far. The pieces between flushes
// are padded base64 texts that follow one another, which clients (and base64Reader) accept.
func (s *webState) write(w io.Writer, p []byte) error {
	if !s.text {
		_, err := w.Write(p)
		return err
	}
	src := s.buf[:0]
	src = append(src, s.carry[:s.ncar]...)
	src = append(src, p...)
	k := len(src) / 3 * 3
	s.ncar = copy(s.carry[:], src[k:])
	if k == 0 {
		s.buf = src[:0]
		return nil
	}
	out := make([]byte, 0, base64.StdEncoding.EncodedLen(k))
	out = base64.StdEncoding.AppendEncode(out, src[:k])
	s.buf = src[:0]
	_, err := w.Write(out)
	return err
}

// finish writes the bytes that wait in carry, with the padding. A flush and the end of the
// response call it.
func (s *webState) finish(w io.Writer) error {
	if !s.text || s.ncar == 0 {
		return nil
	}
	out := base64.StdEncoding.AppendEncode(nil, s.carry[:s.ncar])
	s.ncar = 0
	_, err := w.Write(out)
	return err
}

// write is where Call sends bytes of the body.
func (c *Call) write(p []byte) error {
	if c.web != nil {
		return c.web.write(c.w, p)
	}
	_, err := c.w.Write(p)
	return err
}

// flush flushes the response. A gRPC-Web response may be written through something that can not
// flush (HTTP/1.1 behind a wrapper): the bytes then go out when the response ends.
// A text stream writes what it holds back (with padding) first, so that the flushed bytes hold
// whole frames. Callers hold wmu.
func (c *Call) flush() error {
	if c.web != nil {
		if err := c.web.finish(c.w); err != nil {
			return err
		}
	}
	err := c.rc.Flush()
	if c.web != nil && errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

// writeWebTrailers ends a gRPC-Web response: the trailer frame (status, message, details, and
// the trailing metadata), then what is left of a base64 stream. The caller holds wmu and has
// written the response headers.
//
// The status goes in the body for a client to read. It is also set as an HTTP trailer
// (Grpc-Status only) for what looks at the response from outside, like the telemetry
// middleware; net/http sends it where the protocol allows and clients ignore it.
func (c *Call) writeWebTrailers(st *status.Status) {
	code := strconv.Itoa(int(st.Code()))
	b := make([]byte, headerLen, 128)
	b = append(b, "grpc-status: "...)
	b = append(b, code...)
	b = append(b, "\r\n"...)
	if m := st.Message(); m != "" {
		b = append(b, "grpc-message: "...)
		b = append(b, EncodeMessage(m)...)
		b = append(b, "\r\n"...)
	}
	if p := st.Proto(); p != nil && len(p.Details) > 0 {
		if raw, err := proto.Marshal(p); err == nil {
			b = append(b, "grpc-status-details-bin: "...)
			b = append(b, EncodeBinHeader(raw)...)
			b = append(b, "\r\n"...)
		}
	}
	c.mu.Lock()
	md := c.trailer.Copy()
	c.mu.Unlock()
	b = appendWebMetadata(b, md)
	putHeader(b, false, len(b)-headerLen)
	b[0] = webTrailerFlag

	c.w.Header().Set(http.TrailerPrefix+"Grpc-Status", code)
	// No write deadline here: the one of grpc-timeout may have passed, and the status of a call
	// that exceeded it (DeadlineExceeded) is exactly what has to be written. A client that
	// does not read is left to the server's own write timeout.
	if err := c.write(b); err == nil {
		_ = c.web.finish(c.w)
	}
}

// appendWebMetadata adds md to a trailer frame as lines. What gRPC reserves, what HTTP
// reserves for itself and what could not be a line (a key or a value that ValidateMetadata
// refuses: a CR LF in a value must not forge another trailer) is dropped; "-bin" values are
// base64.
func appendWebMetadata(b []byte, md metadata.MD) []byte {
	keys := make([]string, 0, len(md))
	for k := range md {
		keys = append(keys, k)
	}
	sort.Strings(keys) // the same bytes for the same metadata
	for _, k := range keys {
		if droppedOnTheWire(k) || ValidateMetadata(metadata.MD{k: md[k]}) != nil {
			continue
		}
		bin := strings.HasSuffix(k, binSuffix)
		for _, v := range md[k] {
			if bin {
				v = EncodeBinHeader([]byte(v))
			}
			b = append(b, k...)
			b = append(b, ": "...)
			b = append(b, v...)
			b = append(b, "\r\n"...)
		}
	}
	return b
}

// newBase64Reader decodes the base64 body of a gRPC-Web text request as a stream. The body is
// one base64 text or a sequence of padded pieces (a client may encode each message on its own),
// and a line break (CR, LF) is ignored. It does not wait for more input than it needs to give
// what it has decoded: a message is delivered as soon as its characters have arrived.
func newBase64Reader(src io.Reader) io.Reader { return &base64Reader{src: src} }

type base64Reader struct {
	src  io.Reader
	raw  [1024]byte
	pend [4]byte // characters of a group that is not complete
	npen int
	out  []byte // decoded and not read yet
	err  error  // what to return when out is empty
}

var errMalformedBase64 = status.Error(codes.Internal, "grpc-web: malformed base64 in the request body")

func (r *base64Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.out) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		n, err := r.src.Read(r.raw[:])
		r.consume(r.raw[:n])
		switch {
		case err == io.EOF:
			if r.err == nil && r.npen > 0 {
				r.err = io.ErrUnexpectedEOF
			} else if r.err == nil {
				r.err = io.EOF
			}
		case err != nil && r.err == nil:
			r.err = err
		}
	}
	n := copy(p, r.out)
	r.out = r.out[n:]
	if len(r.out) == 0 {
		r.out = nil
	}
	return n, nil
}

// consume decodes the characters in b (which it may modify).
func (r *base64Reader) consume(b []byte) {
	if r.err != nil {
		return
	}
	b = stripLineBreaks(b)
	// complete the group that was left
	if r.npen > 0 {
		k := copy(r.pend[r.npen:], b)
		r.npen += k
		b = b[k:]
		if r.npen < 4 {
			return
		}
		r.npen = 0
		pend := r.pend
		if !r.decode(pend[:]) {
			return
		}
	}
	k := len(b) / 4 * 4
	if !r.decode(b[:k]) {
		return
	}
	r.npen = copy(r.pend[:], b[k:])
}

// decode decodes q, a whole number of groups, onto out. Padding may end any group (the pieces of
// a stream). It reports false after a malformed input, which sets the error.
func (r *base64Reader) decode(q []byte) bool {
	var tmp [3]byte
	for len(q) > 0 {
		i := bytes.IndexByte(q, '=')
		bulk := len(q)
		if i >= 0 {
			bulk = i / 4 * 4
		}
		if bulk > 0 {
			start := len(r.out)
			r.out = append(r.out, make([]byte, base64.StdEncoding.DecodedLen(bulk))...)
			n, err := base64.StdEncoding.Decode(r.out[start:], q[:bulk])
			r.out = r.out[:start+n]
			if err != nil {
				r.err = errMalformedBase64
				return false
			}
			q = q[bulk:]
		}
		if i >= 0 { // the group with the padding
			n, err := base64.StdEncoding.Decode(tmp[:], q[:4])
			if err != nil {
				r.err = errMalformedBase64
				return false
			}
			r.out = append(r.out, tmp[:n]...)
			q = q[4:]
		}
	}
	return true
}

// stripLineBreaks removes CR and LF from b, in place.
func stripLineBreaks(b []byte) []byte {
	if !bytes.ContainsAny(b, "\r\n") {
		return b
	}
	out := b[:0]
	for _, c := range b {
		if c != '\r' && c != '\n' {
			out = append(out, c)
		}
	}
	return out
}
