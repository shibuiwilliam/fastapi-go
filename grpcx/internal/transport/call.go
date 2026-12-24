package transport

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Config is the limits of a Call. A message is limited on its own: the size of the whole
// request or response is not (docs/design/grpc.md §9.9.5).
type Config struct {
	// MaxRecvMsgSize is the largest message that may be received, after decompression.
	MaxRecvMsgSize int
	// MaxSendMsgSize is the largest message that may be sent, after compression.
	MaxSendMsgSize int
}

// Call is one RPC on an HTTP/2 request. It reads the request body and writes the response
// directly, on the goroutine of the http.Handler. A Call may be used from two goroutines at
// once the way a grpc.ServerStream may: one that receives and one that sends. Everything that
// sets headers and the status is safe for any goroutine.
//
// Call implements grpc.ServerTransportStream. It does not implement grpc.ServerStream (the
// signature of SetTrailer differs); Stream is that.
type Call struct {
	w   http.ResponseWriter
	r   *http.Request
	rc  *http.ResponseController
	cfg Config

	// body is what Recv reads: the request body, decoded from base64 for gRPC-Web text.
	body io.Reader
	// web is set for a gRPC-Web call (web.go).
	web *webState
	// readDeadlineSet: Accept set a read deadline on an HTTP/1.1 connection.
	readDeadlineSet bool

	ctx    context.Context
	cancel context.CancelFunc
	stop   func() bool // stops the closer that wakes up a blocked read

	method      string
	contentType string
	recvEnc     string // "" for identity, else "gzip"
	flushEach   bool

	// Receiving: only the goroutine that receives touches these.
	hdr  [headerLen]byte
	rbuf []byte // the received (compressed) bytes, reused between messages
	dbuf []byte // the decompressed message

	// Sending: wmu serializes the writes of the body and the writing of the headers.
	wmu      sync.Mutex
	sbuf     []byte
	zbuf     []byte
	bodySent bool // a message was written
	done     bool // the status was written

	// mu guards the header state and the metadata. It is taken inside wmu.
	mu         sync.Mutex
	headerSent bool
	header     metadata.MD
	trailer    metadata.MD
}

// Accept starts a Call for an HTTP request that is a gRPC request (its Content-Type starts
// with application/grpc). It does what has to be decided before a method is looked up: it
// refuses what is not HTTP/2 POST (a plain-text HTTP error, as grpc-go's ServeHTTP does),
// reads grpc-timeout, the metadata and grpc-encoding, and builds the context. A request that
// can not be served as gRPC after all is answered here (a Trailers-Only status) and Accept
// returns nil; otherwise the caller must Finish the Call and Close it.
func Accept(w http.ResponseWriter, r *http.Request, cfg Config) *Call {
	ct := r.Header.Get("Content-Type")
	web := IsWebContentType(ct)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, fmt.Sprintf("invalid gRPC request method %q", r.Method), http.StatusMethodNotAllowed)
		return nil
	}
	// gRPC-Web is served over HTTP/1.1 too, and does not need a response that flushes.
	if !web && r.ProtoMajor != 2 {
		http.Error(w, "gRPC requires HTTP/2", http.StatusHTTPVersionNotSupported)
		return nil
	}
	if !web && !canFlush(w) {
		http.Error(w, "gRPC requires a ResponseWriter supporting http.Flusher", http.StatusInternalServerError)
		return nil
	}
	c := &Call{
		w:           w,
		r:           r,
		body:        r.Body,
		rc:          http.NewResponseController(w),
		cfg:         cfg,
		method:      r.URL.Path,
		contentType: ct,
	}
	if web {
		c.web = &webState{text: isWebText(ct)}
		if c.web.text {
			c.body = newBase64Reader(r.Body)
		}
	}
	// A client may send and receive at the same time on one HTTP/2 stream (the default of
	// HTTP/2). Over HTTP/1.1 (gRPC-Web only) the request is read before the first write, and
	// net/http then discards what is left of the body.
	if r.ProtoMajor >= 2 {
		_ = c.rc.EnableFullDuplex()
	}

	refuse := func(st *status.Status, accept bool) *Call {
		if accept {
			w.Header().Set("Grpc-Accept-Encoding", AcceptEncoding)
		}
		c.writeTrailersOnly(st)
		return nil
	}

	sub := contentSubtype(c.contentType)
	if web {
		sub = webSubtype(c.contentType)
	}
	if sub != "" && sub != "proto" {
		return refuse(status.Newf(codes.Unimplemented, "grpc: unsupported content-subtype %q (only proto is served)", sub), false)
	}
	ctx := r.Context()
	var cancel context.CancelFunc
	if v := r.Header.Get("Grpc-Timeout"); v != "" {
		d, err := ParseTimeout(v)
		if err != nil {
			return refuse(status.Newf(codes.Internal, "malformed grpc-timeout: %v", err), false)
		}
		ctx, cancel = context.WithTimeout(ctx, d)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	md, err := MetadataFromRequest(r)
	if err != nil {
		cancel()
		return refuse(status.New(codes.Internal, err.Error()), false)
	}
	switch enc := r.Header.Get("Grpc-Encoding"); enc {
	case "", encodingIdentity:
	case encodingGzip:
		c.recvEnc = encodingGzip
	default:
		cancel()
		return refuse(status.Newf(codes.Unimplemented, "grpc: Decompressor is not installed for grpc-encoding %q", enc), true)
	}

	if c.web != nil && r.ProtoMajor < 2 {
		// Over HTTP/1.1 closing the body does not wake a Read that waits (the connection is
		// not multiplexed), so the deadline of the call is also the read deadline of the
		// connection. It is not put back: net/http clears it when the next request starts, and
		// the discarding of the unread body after the handler needs it (it must not wait for a
		// client that stalled).
		if dl, ok := ctx.Deadline(); ok {
			// The deadline is the client's choice: it must not extend the ReadTimeout of the
			// server, which it replaces on the connection. (ReadHeaderTimeout is about the
			// headers, which are read.)
			if srv, _ := r.Context().Value(http.ServerContextKey).(*http.Server); srv != nil && srv.ReadTimeout > 0 {
				dl = earlier(dl, time.Now().Add(srv.ReadTimeout))
			}
			if c.rc.SetReadDeadline(dl) == nil {
				c.readDeadlineSet = true
			}
		}
	}
	ctx = metadata.NewIncomingContext(ctx, md)
	ctx = peer.NewContext(ctx, peerOf(r))
	ctx = grpc.NewContextWithServerTransportStream(ctx, c)
	c.ctx, c.cancel = ctx, cancel
	// The request body does not look at the context: a handler that waits in Recv would sleep
	// through its deadline. Closing the body wakes it up (the HTTP/2 server allows it from
	// another goroutine). The closer ends with the call (Close).
	//
	// Not over HTTP/1.1 with a deadline: there the read deadline above wakes the Read, and
	// net/http's Body.Close of a request waits to discard what is left of the body, which
	// would hold the body's lock and the handler with it until the client sends more.
	if !c.readDeadlineSet {
		c.stop = context.AfterFunc(ctx, func() { _ = r.Body.Close() })
	}
	return c
}

// earlier returns the earlier of two times.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// canFlush reports whether w can flush, the way http.ResponseController looks for it: w itself
// or a writer that it wraps (Unwrap).
func canFlush(w http.ResponseWriter) bool {
	for {
		switch v := w.(type) {
		case http.Flusher:
			return true
		case interface{ FlushError() error }:
			return true
		case interface{ Unwrap() http.ResponseWriter }:
			w = v.Unwrap()
		default:
			return false
		}
	}
}

// contentSubtype returns the part of a gRPC content type after "+" or ";" in lower case.
func contentSubtype(ct string) string {
	ct = strings.ToLower(ct)
	rest, ok := strings.CutPrefix(ct, "application/grpc")
	if !ok || rest == "" {
		return ""
	}
	if rest[0] != '+' && rest[0] != ';' {
		return ""
	}
	return rest[1:]
}

// peerOf describes the connection the way grpc-go's ServeHTTP does: the TCP peer, the local
// address, and the TLS state.
func peerOf(r *http.Request) *peer.Peer {
	p := &peer.Peer{Addr: strAddr(r.RemoteAddr)}
	if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		p.LocalAddr = la
	}
	if r.TLS != nil {
		p.AuthInfo = credentials.TLSInfo{State: *r.TLS, CommonAuthInfo: credentials.CommonAuthInfo{SecurityLevel: credentials.PrivacyAndIntegrity}}
	}
	return p
}

// strAddr is the net.Addr of RemoteAddr, which net/http documents as "IP:port".
type strAddr string

func (a strAddr) Network() string {
	if a != "" {
		return "tcp"
	}
	return ""
}
func (a strAddr) String() string { return string(a) }

// Context is the context of the RPC: it carries the metadata, the peer, the
// grpc.ServerTransportStream, and the deadline of grpc-timeout, and it ends when the client
// goes away, the deadline passes, or the Call is closed.
func (c *Call) Context() context.Context { return c.ctx }

// Method is the full method name, "/package.Service/Method".
func (c *Call) Method() string { return c.method }

// FlushEachMessage makes Send flush after every message (streams that send more than one).
func (c *Call) FlushEachMessage(on bool) { c.flushEach = on }

// Close ends the context and the closer of the body. It is called when the handler returns,
// after Finish.
func (c *Call) Close() {
	if c.stop != nil {
		c.stop()
	}
	c.cancel()
}

// Unmarshaler is a receiving value that reads the wire bytes itself (the code-first services
// of grpcx decode with their own codec). Recv passes it the bytes of the message, which are
// only valid during the call. Its error fails the call with Internal; a value that has more to
// say (validation errors, a status) records it and returns nil.
type Unmarshaler interface{ UnmarshalWire(payload []byte) error }

// Marshaler is a value to send that writes the wire bytes itself: AppendWire appends the
// message to dst and returns the extended slice.
type Marshaler interface {
	AppendWire(dst []byte) ([]byte, error)
}

// Recv reads the next message into m, which must be a proto.Message or an Unmarshaler. It returns io.EOF at the
// end of the request. Other failures are status errors: the ones of the framing and decoding,
// and the one of the context when it ended (the deadline, the cancellation).
func (c *Call) Recv(m any) error {
	u, raw := m.(Unmarshaler)
	pm, ok := m.(proto.Message)
	if !raw && !ok {
		return status.Errorf(codes.Internal, "grpc: failed to unmarshal the received message: message is %T, want proto.Message", m)
	}
	compressed, payload, err := ReadFrame(c.body, &c.hdr, c.rbuf, c.cfg.MaxRecvMsgSize)
	if cap(payload) > cap(c.rbuf) {
		c.rbuf = payload[:0]
	}
	if err != nil {
		return c.recvError(err)
	}
	if compressed {
		if c.recvEnc == "" {
			return status.Error(codes.Internal, "grpc: compressed flag set with identity or empty encoding")
		}
		payload, err = gunzipLimited(c.dbuf, payload, c.cfg.MaxRecvMsgSize)
		if err != nil {
			return err
		}
		if cap(payload) > cap(c.dbuf) {
			c.dbuf = payload[:0]
		}
	}
	if raw {
		if err := u.UnmarshalWire(payload); err != nil {
			return status.Errorf(codes.Internal, "grpc: failed to unmarshal the received message: %v", err)
		}
		return nil
	}
	if err := proto.Unmarshal(payload, pm); err != nil {
		return status.Errorf(codes.Internal, "grpc: failed to unmarshal the received message: %v", err)
	}
	return nil
}

// recvError turns an error of reading the body into the error that Recv returns.
func (c *Call) recvError(err error) error {
	switch err { //nolint:errorlint // ReadFrame returns these two by value
	case io.EOF:
		return io.EOF
	case io.ErrUnexpectedEOF:
		return status.Error(codes.Internal, io.ErrUnexpectedEOF.Error())
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	// The body was closed because the context ended, or the client reset the stream.
	if err := c.ctxError(); err != nil {
		return err
	}
	return status.Error(codes.Canceled, err.Error())
}

// Send writes m, which must be a proto.Message or a Marshaler, as one message: the headers go out with the
// first one. It fails with ResourceExhausted when the message is larger than MaxSendMsgSize.
func (c *Call) Send(m any) error {
	w, raw := m.(Marshaler)
	pm, ok := m.(proto.Message)
	if !raw && !ok {
		return status.Errorf(codes.Internal, "grpc: failed to marshal: message is %T, want proto.Message", m)
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.done {
		return status.Error(codes.Internal, "grpc: the RPC has finished")
	}
	buf := c.sbuf[:0]
	buf = append(buf, 0, 0, 0, 0, 0) // room for the frame header
	var err error
	if raw {
		buf, err = w.AppendWire(buf)
	} else {
		buf, err = proto.MarshalOptions{}.MarshalAppend(buf, pm)
	}
	if err != nil {
		return status.Errorf(codes.Internal, "grpc: error while marshaling: %v", err)
	}
	c.sbuf = buf[:0]
	compressed := false
	if c.recvEnc == encodingGzip {
		z, err := gzipAppend(append(c.zbuf[:0], 0, 0, 0, 0, 0), buf[headerLen:])
		if err != nil {
			return status.Errorf(codes.Internal, "grpc: error while compressing: %v", err)
		}
		c.zbuf = z[:0]
		buf, compressed = z, true
	}
	if n := int64(len(buf) - headerLen); tooLargeToSend(n, c.cfg.MaxSendMsgSize) {
		return sendLimitError(n, c.cfg.MaxSendMsgSize)
	}
	if err := c.ctxError(); err != nil {
		return err // do not write to a stream that is over
	}
	putHeader(buf, compressed, len(buf)-headerLen)
	c.writeHeaderLocked()
	c.bodySent = true
	defer c.armWriteDeadline()()
	if err := c.write(buf); err != nil {
		return c.sendError(err)
	}
	if c.flushEach {
		if err := c.flush(); err != nil {
			return c.sendError(err)
		}
	}
	return nil
}

// armWriteDeadline makes a write that blocks (a client that does not read lets the flow-control
// window run out) end with the deadline of grpc-timeout: net/http then resets the stream and the
// write fails, which is the only way to get a handler out of Send. It returns the function that
// disarms it, to be called when the write is over, so that a stream that is merely idle is not
// reset. Without a deadline, or on a ResponseWriter that has no write deadlines, it does
// nothing. Callers hold wmu.
func (c *Call) armWriteDeadline() (disarm func()) {
	dl, ok := c.ctx.Deadline()
	if !ok || c.rc.SetWriteDeadline(dl) != nil {
		return func() {}
	}
	return func() { _ = c.rc.SetWriteDeadline(time.Time{}) }
}

func (c *Call) sendError(err error) error {
	if cerr := c.ctxError(); cerr != nil {
		return cerr
	}
	return status.Error(codes.Unavailable, err.Error())
}

// ctxError is the status for a context that has ended, or nil while it has not. A context
// past its deadline is DeadlineExceeded even when it ended as Canceled: the write deadline
// resets the stream, which cancels the request context, at the moment of the deadline.
func (c *Call) ctxError() error {
	cerr := c.ctx.Err()
	if dl, ok := c.ctx.Deadline(); ok && !time.Now().Before(dl) {
		cerr = context.DeadlineExceeded
	}
	if cerr == nil {
		return nil
	}
	return status.FromContextError(cerr).Err()
}

// writeHeaderLocked writes the response headers if that did not happen yet. Callers hold wmu.
func (c *Call) writeHeaderLocked() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.headerSent {
		return
	}
	c.headerSent = true
	h := c.w.Header()
	h.Set("Content-Type", c.contentType)
	if c.web == nil {
		// Declare the trailers that Finish will set (net/http sends them after the body). A
		// gRPC-Web response has its trailers in the body.
		h.Add("Trailer", "Grpc-Status")
		h.Add("Trailer", "Grpc-Message")
		h.Add("Trailer", "Grpc-Status-Details-Bin")
	}
	if c.recvEnc != "" {
		h.Set("Grpc-Encoding", c.recvEnc)
	}
	h.Set("Grpc-Accept-Encoding", AcceptEncoding)
	AddMetadata(h, c.header, "")
	c.w.WriteHeader(http.StatusOK)
}

// errHeadersSent is what setting the headers after they were sent returns (grpc-go's
// ErrIllegalHeaderWrite).
var errHeadersSent = status.Error(codes.Internal, "transport: SendHeader called multiple times")

// SetHeader sets the response headers, to be sent with the first message or the status. It
// fails after they were sent. It is grpc.ServerTransportStream.SetHeader.
func (c *Call) SetHeader(md metadata.MD) error {
	if md.Len() == 0 {
		return nil
	}
	if err := ValidateMetadata(md); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.headerSent {
		return errHeadersSent
	}
	c.header = metadata.Join(c.header, md)
	return nil
}

// SendHeader sets md and sends the response headers now. It fails if they were sent already.
// It is grpc.ServerTransportStream.SendHeader.
func (c *Call) SendHeader(md metadata.MD) error {
	if err := c.SetHeader(md); err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.mu.Lock()
	sent, done := c.headerSent, c.done
	c.mu.Unlock()
	if sent || done {
		return errHeadersSent
	}
	c.writeHeaderLocked()
	defer c.armWriteDeadline()()
	if err := c.flush(); err != nil {
		return c.sendError(err)
	}
	return nil
}

// SetTrailer sets the trailing metadata, sent with the status. It fails after the status was
// written. It is grpc.ServerTransportStream.SetTrailer.
func (c *Call) SetTrailer(md metadata.MD) error {
	if md.Len() == 0 {
		return nil
	}
	if err := ValidateMetadata(md); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return errHeadersSent
	}
	c.trailer = metadata.Join(c.trailer, md)
	return nil
}

// Finish writes the status and ends the response. Only the first call counts. With no header
// and no message sent (and no header metadata set), it is a Trailers-Only response: one HEADERS
// frame that carries the status; otherwise the status goes in the trailers.
func (c *Call) Finish(st *status.Status) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	c.done = true
	trailersOnly := !c.headerSent && !c.bodySent && c.header.Len() == 0
	c.mu.Unlock()

	if c.web != nil { // the status is the last frame of the body, even when nothing came before
		c.writeHeaderLocked()
		c.writeWebTrailers(st)
		return
	}

	if trailersOnly {
		c.writeTrailersOnly(st)
		return
	}
	c.writeHeaderLocked()
	h := c.w.Header()
	c.setStatus(h, st)
	c.mu.Lock()
	AddMetadata(h, c.trailer, http.TrailerPrefix)
	c.mu.Unlock()
}

// writeTrailersOnly answers with the status in the headers and no body.
func (c *Call) writeTrailersOnly(st *status.Status) {
	if c.web != nil {
		c.writeHeaderLocked()
		c.writeWebTrailers(st)
		return
	}
	h := c.w.Header()
	h.Set("Content-Type", c.contentType)
	c.setStatus(h, st)
	c.mu.Lock()
	AddMetadata(h, c.trailer, "")
	c.mu.Unlock()
	c.w.WriteHeader(http.StatusOK)
}

// setStatus sets Grpc-Status, Grpc-Message and Grpc-Status-Details-Bin on h.
func (c *Call) setStatus(h http.Header, st *status.Status) {
	h.Set("Grpc-Status", strconv.Itoa(int(st.Code())))
	if m := st.Message(); m != "" {
		h.Set("Grpc-Message", EncodeMessage(m))
	}
	if p := st.Proto(); p != nil && len(p.Details) > 0 {
		if b, err := proto.Marshal(p); err == nil {
			h.Set("Grpc-Status-Details-Bin", EncodeBinHeader(b))
		}
	}
}

// Stream is the grpc.ServerStream of a Call, for the generated handlers of streaming methods.
// With Single set the request is a single message (unary and server-streaming methods):
// RecvMsg checks the cardinality the way grpc-go does.
type Stream struct {
	C      *Call
	Single bool
	got    bool
}

var _ grpc.ServerStream = (*Stream)(nil)

// SetHeader implements grpc.ServerStream.
func (s *Stream) SetHeader(md metadata.MD) error { return s.C.SetHeader(md) }

// SendHeader implements grpc.ServerStream.
func (s *Stream) SendHeader(md metadata.MD) error { return s.C.SendHeader(md) }

// SetTrailer implements grpc.ServerStream (it has no result, unlike the transport stream's).
func (s *Stream) SetTrailer(md metadata.MD) { _ = s.C.SetTrailer(md) }

// Context implements grpc.ServerStream.
func (s *Stream) Context() context.Context { return s.C.ctx }

// SendMsg implements grpc.ServerStream.
func (s *Stream) SendMsg(m any) error { return s.C.Send(m) }

// RecvMsg implements grpc.ServerStream.
func (s *Stream) RecvMsg(m any) error {
	if !s.Single {
		return s.C.Recv(m)
	}
	if s.got {
		return io.EOF
	}
	if err := s.C.RecvSingle(m); err != nil {
		return err
	}
	s.got = true
	return nil
}

// RecvSingle reads the one message of a request that has exactly one (a unary or
// server-streaming method): none, or a second one, is an Internal error ("cardinality
// violation").
func (c *Call) RecvSingle(m any) error {
	err := c.Recv(m)
	if err == io.EOF {
		return status.Error(codes.Internal, "cardinality violation: received no request message from non-client-streaming RPC")
	}
	if err != nil {
		return err
	}
	// The next read has to be the end. A message after the first is not read in full.
	var scratch struct{ b [1]byte }
	if _, err := io.ReadFull(c.body, scratch.b[:]); err == io.EOF {
		return nil
	} else if err != nil {
		return c.recvError(err)
	}
	return status.Error(codes.Internal, "cardinality violation: received multiple request messages for non-client-streaming RPC")
}
