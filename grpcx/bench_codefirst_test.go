package grpcx_test

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

type benchReq struct {
	N int64 `pb:"1"`
}

type benchRes struct {
	Body string `json:"body" pb:"1"`
}

type benchA struct{}
type benchB struct{}
type benchC struct{}

type benchDepsReq struct {
	N int64  `pb:"1"`
	C benchC `depends:""`
}

// BenchmarkGRPCUnary is a unary call of a code-first method with a response of 32 bytes: with
// nothing to inject, with three levels of dependencies, and with two interceptors of the server
// (docs/design/grpc.md §9.7; compare BenchmarkUnary, the same call of a service that protoc
// generated, which is the reference of "within 20 percent"). The client is part of the cost.
func BenchmarkGRPCUnary(b *testing.B) {
	body := strings.Repeat("x", 32)
	for _, tr := range transports {
		for _, v := range []struct {
			deps, interceptors bool
		}{{false, false}, {true, false}, {false, true}} {
			deps := v.deps
			name := tr.name + "/code-first"
			if deps {
				name += "/3-level-dependencies"
			}
			var sopts []grpcx.ServerOption
			if v.interceptors {
				name += "/2-interceptors"
				pass := func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
					return h(ctx, req)
				}
				sopts = append(sopts, grpcx.UnaryInterceptors(pass, pass))
			}
			b.Run(name, func(b *testing.B) {
				app := fastapi.New()
				svc := grpcx.NewService("bench.v1.Items")
				if deps {
					fastapi.Provide(app, func(context.Context, struct{}) (benchA, error) { return benchA{}, nil })
					fastapi.Provide(app, func(_ context.Context, in struct {
						A benchA `depends:""`
					}) (benchB, error) {
						return benchB{}, nil
					})
					fastapi.Provide(app, func(_ context.Context, in struct {
						B benchB `depends:""`
					}) (benchC, error) {
						return benchC{}, nil
					})
					grpcx.Unary(svc, "Get", func(context.Context, benchDepsReq) (*benchRes, error) { return &benchRes{Body: body}, nil })
				} else {
					grpcx.Unary(svc, "Get", func(context.Context, benchReq) (*benchRes, error) { return &benchRes{Body: body}, nil })
				}
				grpcx.Of(app, sopts...).Mount(svc)
				conn := tr.dial(b, app)
				in := wrapperspb.Int64(1)
				ctx := context.Background()
				b.ReportAllocs()
				b.ResetTimer()
				b.RunParallel(func(pb *testing.PB) {
					var out wrapperspb.StringValue
					for pb.Next() {
						if err := conn.Invoke(ctx, "/bench.v1.Items/Get", in, &out, grpc.StaticMethod()); err != nil {
							b.Error(err)
							return
						}
					}
				})
			})
		}
	}
}
