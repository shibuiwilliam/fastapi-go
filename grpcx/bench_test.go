package grpcx_test

import (
	"context"
	"testing"

	testpb "google.golang.org/grpc/interop/grpc_testing"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// BenchmarkUnary measures a unary call of 32 bytes through a grpc-go client, on the same-port
// transport and on the dedicated-port one (docs/design/grpc.md §9.1.2 is the reference: the
// same-port transport should stay faster than grpc-go's ServeHTTP and within about 1.3 to 2.4
// times of the native server). The client is part of the cost.
func BenchmarkUnary(b *testing.B) {
	for _, tr := range transports {
		b.Run(tr.name, func(b *testing.B) {
			app := newApp(b)
			testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
			conn := tr.dial(b, app)
			tc := testpb.NewTestServiceClient(conn)
			req := &testpb.SimpleRequest{ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseSize: 32}
			ctx := context.Background()
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if _, err := tc.UnaryCall(ctx, req); err != nil {
						b.Error(err)
						return
					}
				}
			})
		})
	}
}

// BenchmarkPingPong is a bidirectional stream with one message in flight.
func BenchmarkPingPong(b *testing.B) {
	for _, tr := range transports {
		b.Run(tr.name, func(b *testing.B) {
			app := newApp(b)
			testpb.RegisterTestServiceServer(grpcx.Of(app), &testServer{})
			conn := tr.dial(b, app)
			st, err := testpb.NewTestServiceClient(conn).FullDuplexCall(context.Background())
			if err != nil {
				b.Fatal(err)
			}
			req := &testpb.StreamingOutputCallRequest{
				ResponseType: testpb.PayloadType_COMPRESSABLE, ResponseParameters: []*testpb.ResponseParameters{{Size: 32}},
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := st.Send(req); err != nil {
					b.Fatal(err)
				}
				if _, err := st.Recv(); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			_ = st.CloseSend()
		})
	}
}
