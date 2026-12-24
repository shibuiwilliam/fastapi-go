package grpcx_test

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	_ "google.golang.org/grpc/encoding/gzip" // the client compressor "gzip"
	testpb "google.golang.org/grpc/interop/grpc_testing"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// This is grpc-go's interoperability test suite (interop/test_utils.go, v1.84.1): the server of
// the TestService and the client cases that the project lists for P11-02, ported to run
// against both transports of grpcx. The package interop itself is not imported: it pulls
// golang.org/x/oauth2 and the ORCA packages in. The generated code of the TestService
// (interop/grpc_testing) is the same that grpc-go's own tests use.

const (
	initialMetadataKey  = "x-grpc-test-echo-initial"
	trailingMetadataKey = "x-grpc-test-echo-trailing-bin"

	largeReqSize  = 271828
	largeRespSize = 314159
)

var (
	reqSizes  = []int{27182, 8, 1828, 45904}
	respSizes = []int{31415, 9, 2653, 58979}

	initialMetadataValue  = "test_initial_metadata_value"
	trailingMetadataValue = "\x0a\x0b\x0a\x0b\x0a\x0b"
	customMetadata        = metadata.Pairs(
		initialMetadataKey, initialMetadataValue,
		trailingMetadataKey, trailingMetadataValue,
	)
	testMetadata = metadata.MD{"key1": []string{"value1"}, "key2": []string{"value2"}}
)

func newPayload(t testpb.PayloadType, size int) (*testpb.Payload, error) {
	if size < 0 {
		return nil, fmt.Errorf("requested a response with invalid length %d", size)
	}
	if t != testpb.PayloadType_COMPRESSABLE {
		return nil, fmt.Errorf("unsupported payload type: %d", t)
	}
	return &testpb.Payload{Type: t, Body: make([]byte, size)}, nil
}

// testServer is the TestService of grpc-go's interop server.
type testServer struct {
	testpb.UnimplementedTestServiceServer
}

func (s *testServer) EmptyCall(context.Context, *testpb.Empty) (*testpb.Empty, error) {
	return new(testpb.Empty), nil
}

func (s *testServer) UnaryCall(ctx context.Context, in *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
	st := in.GetResponseStatus()
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if initialMetadata, ok := md[initialMetadataKey]; ok {
			_ = grpc.SendHeader(ctx, metadata.Pairs(initialMetadataKey, initialMetadata[0]))
		}
		if trailingMetadata, ok := md[trailingMetadataKey]; ok {
			_ = grpc.SetTrailer(ctx, metadata.Pairs(trailingMetadataKey, trailingMetadata[0]))
		}
	}
	if st != nil && st.Code != 0 {
		return nil, status.Error(codes.Code(st.Code), st.Message)
	}
	pl, err := newPayload(in.GetResponseType(), int(in.GetResponseSize()))
	if err != nil {
		return nil, err
	}
	return &testpb.SimpleResponse{Payload: pl}, nil
}

func (s *testServer) StreamingOutputCall(args *testpb.StreamingOutputCallRequest, stream testpb.TestService_StreamingOutputCallServer) error {
	for _, c := range args.GetResponseParameters() {
		if us := c.GetIntervalUs(); us > 0 {
			time.Sleep(time.Duration(us) * time.Microsecond)
		}
		pl, err := newPayload(args.GetResponseType(), int(c.GetSize()))
		if err != nil {
			return err
		}
		if err := stream.Send(&testpb.StreamingOutputCallResponse{Payload: pl}); err != nil {
			return err
		}
	}
	return nil
}

func (s *testServer) StreamingInputCall(stream testpb.TestService_StreamingInputCallServer) error {
	var sum int
	for {
		in, err := stream.Recv()
		if err == io.EOF {
			return stream.SendAndClose(&testpb.StreamingInputCallResponse{AggregatedPayloadSize: int32(sum)})
		}
		if err != nil {
			return err
		}
		sum += len(in.GetPayload().GetBody())
	}
}

func (s *testServer) FullDuplexCall(stream testpb.TestService_FullDuplexCallServer) error {
	if md, ok := metadata.FromIncomingContext(stream.Context()); ok {
		if initialMetadata, ok := md[initialMetadataKey]; ok {
			_ = stream.SendHeader(metadata.Pairs(initialMetadataKey, initialMetadata[0]))
		}
		if trailingMetadata, ok := md[trailingMetadataKey]; ok {
			stream.SetTrailer(metadata.Pairs(trailingMetadataKey, trailingMetadata[0]))
		}
	}
	for {
		in, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if st := in.GetResponseStatus(); st != nil && st.Code != 0 {
			return status.Error(codes.Code(st.Code), st.Message)
		}
		for _, c := range in.GetResponseParameters() {
			if us := c.GetIntervalUs(); us > 0 {
				time.Sleep(time.Duration(us) * time.Microsecond)
			}
			pl, err := newPayload(in.GetResponseType(), int(c.GetSize()))
			if err != nil {
				return err
			}
			if err := stream.Send(&testpb.StreamingOutputCallResponse{Payload: pl}); err != nil {
				return err
			}
		}
	}
}

func (s *testServer) HalfDuplexCall(stream testpb.TestService_HalfDuplexCallServer) error {
	var msgs []*testpb.StreamingOutputCallRequest
	for {
		in, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		msgs = append(msgs, in)
	}
	for _, m := range msgs {
		for _, c := range m.GetResponseParameters() {
			pl, err := newPayload(m.GetResponseType(), int(c.GetSize()))
			if err != nil {
				return err
			}
			if err := stream.Send(&testpb.StreamingOutputCallResponse{Payload: pl}); err != nil {
				return err
			}
		}
	}
	return nil
}

// interopCase is a client case; ctx has a generous timeout of the whole test.
type interopCase struct {
	name string
	run  func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption)
}

func clientPayload(t testing.TB, size int) *testpb.Payload {
	t.Helper()
	pl, err := newPayload(testpb.PayloadType_COMPRESSABLE, size)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func sameError(a, b error) bool { return a != nil && b != nil && a.Error() == b.Error() }

var interopCases = []interopCase{
	{"empty_unary", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		reply, err := testpb.NewTestServiceClient(cc).EmptyCall(ctx, &testpb.Empty{}, args...)
		if err != nil {
			t.Fatalf("EmptyCall: %v", err)
		}
		if !proto.Equal(&testpb.Empty{}, reply) {
			t.Fatalf("EmptyCall = %v", reply)
		}
	}},
	{"large_unary", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		req := &testpb.SimpleRequest{
			ResponseType: testpb.PayloadType_COMPRESSABLE,
			ResponseSize: int32(largeRespSize),
			Payload:      clientPayload(t, largeReqSize),
		}
		reply, err := testpb.NewTestServiceClient(cc).UnaryCall(ctx, req, args...)
		if err != nil {
			t.Fatalf("UnaryCall: %v", err)
		}
		if typ, n := reply.GetPayload().GetType(), len(reply.GetPayload().GetBody()); typ != testpb.PayloadType_COMPRESSABLE || n != largeRespSize {
			t.Fatalf("reply of type %d, length %d; want %d, %d", typ, n, testpb.PayloadType_COMPRESSABLE, largeRespSize)
		}
	}},
	{"client_streaming", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		stream, err := testpb.NewTestServiceClient(cc).StreamingInputCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		var sum int
		for _, s := range reqSizes {
			if err := stream.Send(&testpb.StreamingInputCallRequest{Payload: clientPayload(t, s)}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			sum += s
		}
		reply, err := stream.CloseAndRecv()
		if err != nil {
			t.Fatalf("CloseAndRecv: %v", err)
		}
		if reply.GetAggregatedPayloadSize() != int32(sum) {
			t.Fatalf("AggregatedPayloadSize = %d, want %d", reply.GetAggregatedPayloadSize(), sum)
		}
	}},
	{"server_streaming", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		params := make([]*testpb.ResponseParameters, len(respSizes))
		for i, s := range respSizes {
			params[i] = &testpb.ResponseParameters{Size: int32(s)}
		}
		stream, err := testpb.NewTestServiceClient(cc).StreamingOutputCall(ctx, &testpb.StreamingOutputCallRequest{
			ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseParameters: params,
		}, args...)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		for {
			reply, err := stream.Recv()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("Recv: %v", err)
			}
			if got := len(reply.GetPayload().GetBody()); n >= len(respSizes) || got != respSizes[n] {
				t.Fatalf("reply %d has %d bytes", n, got)
			}
			n++
		}
		if n != len(respSizes) {
			t.Fatalf("got %d replies, want %d", n, len(respSizes))
		}
	}},
	{"ping_pong", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		stream, err := testpb.NewTestServiceClient(cc).FullDuplexCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		for i := range reqSizes {
			req := &testpb.StreamingOutputCallRequest{
				ResponseType:       testpb.PayloadType_COMPRESSABLE,
				ResponseParameters: []*testpb.ResponseParameters{{Size: int32(respSizes[i])}},
				Payload:            clientPayload(t, reqSizes[i]),
			}
			if err := stream.Send(req); err != nil {
				t.Fatalf("Send: %v", err)
			}
			reply, err := stream.Recv()
			if err != nil {
				t.Fatalf("Recv: %v", err)
			}
			if got := len(reply.GetPayload().GetBody()); got != respSizes[i] {
				t.Fatalf("reply %d has %d bytes, want %d", i, got, respSizes[i])
			}
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); err != io.EOF {
			t.Fatalf("after CloseSend, Recv = %v, want io.EOF", err)
		}
	}},
	{"empty_stream", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		stream, err := testpb.NewTestServiceClient(cc).FullDuplexCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); err != io.EOF {
			t.Fatalf("Recv = %v, want io.EOF", err)
		}
	}},
	{"timeout_on_sleeping_server", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		ctx, cancel := context.WithTimeout(ctx, time.Millisecond)
		defer cancel()
		stream, err := testpb.NewTestServiceClient(cc).FullDuplexCall(ctx, args...)
		if err != nil {
			if status.Code(err) == codes.DeadlineExceeded {
				return
			}
			t.Fatal(err)
		}
		req := &testpb.StreamingOutputCallRequest{ResponseType: testpb.PayloadType_COMPRESSABLE, Payload: clientPayload(t, 27182)}
		if err := stream.Send(req); err != nil && err != io.EOF {
			t.Fatalf("Send: %v", err)
		}
		if _, err := stream.Recv(); status.Code(err) != codes.DeadlineExceeded {
			t.Fatalf("Recv = %v, want DeadlineExceeded", err)
		}
	}},
	{"cancel_after_begin", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		ctx, cancel := context.WithCancel(metadata.NewOutgoingContext(ctx, testMetadata))
		stream, err := testpb.NewTestServiceClient(cc).StreamingInputCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		cancel()
		if _, err := stream.CloseAndRecv(); status.Code(err) != codes.Canceled {
			t.Fatalf("CloseAndRecv = %v, want Canceled", err)
		}
	}},
	{"cancel_after_first_response", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		ctx, cancel := context.WithCancel(ctx)
		stream, err := testpb.NewTestServiceClient(cc).FullDuplexCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		req := &testpb.StreamingOutputCallRequest{
			ResponseType:       testpb.PayloadType_COMPRESSABLE,
			ResponseParameters: []*testpb.ResponseParameters{{Size: 31415}},
			Payload:            clientPayload(t, 27182),
		}
		if err := stream.Send(req); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if _, err := stream.Recv(); err != nil {
			t.Fatalf("Recv: %v", err)
		}
		cancel()
		if _, err := stream.Recv(); status.Code(err) != codes.Canceled {
			t.Fatalf("Recv after cancel = %v, want Canceled", err)
		}
	}},
	{"custom_metadata", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		validate := func(header, trailer metadata.MD) {
			t.Helper()
			if got := header[initialMetadataKey]; len(got) != 1 || got[0] != initialMetadataValue {
				t.Fatalf("header %s = %q, want one %q", initialMetadataKey, got, initialMetadataValue)
			}
			if got := trailer[trailingMetadataKey]; len(got) != 1 || got[0] != trailingMetadataValue {
				t.Fatalf("trailer %s = %q, want one %q", trailingMetadataKey, got, trailingMetadataValue)
			}
		}
		tc := testpb.NewTestServiceClient(cc)
		pl := clientPayload(t, 1)
		ctx = metadata.NewOutgoingContext(ctx, customMetadata)
		var header, trailer metadata.MD
		reply, err := tc.UnaryCall(ctx, &testpb.SimpleRequest{
			ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseSize: 1, Payload: pl,
		}, append(args, grpc.Header(&header), grpc.Trailer(&trailer))...)
		if err != nil {
			t.Fatalf("UnaryCall: %v", err)
		}
		if len(reply.GetPayload().GetBody()) != 1 {
			t.Fatalf("reply = %v", reply)
		}
		validate(header, trailer)

		stream, err := tc.FullDuplexCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.Send(&testpb.StreamingOutputCallRequest{
			ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseParameters: []*testpb.ResponseParameters{{Size: 1}}, Payload: pl,
		}); err != nil {
			t.Fatal(err)
		}
		streamHeader, err := stream.Header()
		if err != nil {
			t.Fatalf("Header: %v", err)
		}
		if _, err := stream.Recv(); err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); err != io.EOF {
			t.Fatalf("Recv = %v, want io.EOF", err)
		}
		validate(streamHeader, stream.Trailer())
	}},
	{"status_code_and_message", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		const code int32 = 2
		const msg = "test status message"
		want := status.Error(codes.Code(code), msg)
		echo := &testpb.EchoStatus{Code: code, Message: msg}
		tc := testpb.NewTestServiceClient(cc)
		if _, err := tc.UnaryCall(ctx, &testpb.SimpleRequest{ResponseStatus: echo}, args...); !sameError(err, want) {
			t.Fatalf("UnaryCall = %v, want %v", err, want)
		}
		stream, err := tc.FullDuplexCall(ctx, args...)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.Send(&testpb.StreamingOutputCallRequest{ResponseStatus: echo}); err != nil {
			t.Fatal(err)
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Recv(); !sameError(err, want) {
			t.Fatalf("Recv = %v, want %v", err, want)
		}
	}},
	{"special_status_message", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		const code int32 = 2
		const msg = "\t\ntest with whitespace\r\nand Unicode BMP ☺ and non-BMP \U0001F608\t\n"
		want := status.Error(codes.Code(code), msg)
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err := testpb.NewTestServiceClient(cc).UnaryCall(ctx, &testpb.SimpleRequest{
			ResponseStatus: &testpb.EchoStatus{Code: code, Message: msg},
		}, args...)
		if !sameError(err, want) {
			t.Fatalf("UnaryCall = %v, want %v", err, want)
		}
	}},
	{"unimplemented_service", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		_, err := testpb.NewUnimplementedServiceClient(cc).UnimplementedCall(ctx, &testpb.Empty{}, args...)
		if status.Code(err) != codes.Unimplemented {
			t.Fatalf("UnimplementedCall = %v, want Unimplemented", err)
		}
	}},
	{"unimplemented_method", func(t *testing.T, ctx context.Context, cc *grpc.ClientConn, args ...grpc.CallOption) {
		var req, reply proto.Message
		err := cc.Invoke(ctx, "/grpc.testing.TestService/UnimplementedCall", req, reply, args...)
		if status.Code(err) != codes.Unimplemented {
			t.Fatalf("Invoke = %v, want Unimplemented", err)
		}
	}},
}

func TestInterop(t *testing.T) {
	for _, tr := range transports {
		for _, ic := range interopCases {
			t.Run(tr.name+"/"+ic.name, func(t *testing.T) {
				leakCheck(t)
				app := newApp(t)
				testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
				cc := tr.dial(t, app)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				ic.run(t, ctx, cc)
			})
		}
	}
}

// The grpc-go unary and streaming clients also ask for gzip: the same cases pass compressed.
func TestInteropCompressed(t *testing.T) {
	for _, tr := range transports {
		for _, name := range []string{"large_unary", "client_streaming", "server_streaming", "ping_pong", "custom_metadata"} {
			var ic interopCase
			for _, c := range interopCases {
				if c.name == name {
					ic = c
				}
			}
			t.Run(tr.name+"/"+name, func(t *testing.T) {
				leakCheck(t)
				app := newApp(t)
				testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
				cc := tr.dial(t, app)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				ic.run(t, ctx, cc, grpc.UseCompressor("gzip"))
			})
		}
	}
}
