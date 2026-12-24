// Command grpc-code-first declares a gRPC service with Go types and functions, without a
// .proto file or protoc (docs/design/grpc.md 9.3, the code-first mode). FastAPI has no
// counterpart.
//
//	go run ./examples/grpc-code-first --port 8000
//
// The input struct of a method has the `pb:"N"` fields that are the request message; the
// field numbers are always written out, because a number that changes with the order of
// the fields would break every client. The output struct is the response message. The
// constraint tags (ge, le, ...) validate both. The four kinds of gRPC methods are here:
// unary, server-streaming, client-streaming and bidirectional.
//
//	grpcurl -plaintext -d '{"n": 7}' localhost:8000 calc.v1.Calculator/Square
//
// The .proto that the types describe is in testdata/calc.proto, kept up to date by the test
// (go test -update).
//
//docs:start imports
package main

import (
	"context"
	"errors"
	"io"
	"iter"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// The messages. The json tags are what REST would send for the same struct; gRPC needs only
// the pb tags.
//
//docs:start messages
type (
	// SquareIn is the request of Square: one field, number 1.
	SquareIn struct {
		N int64 `pb:"1"`
	}
	// CountIn is the request of Count. The constraint is checked before the handler runs: a
	// request that breaks it is InvalidArgument.
	CountIn struct {
		To int64 `pb:"1" ge:"0" le:"1000"`
	}
	// Number is one message of a stream of numbers.
	Number struct {
		N int64 `json:"n" pb:"1" ge:"0"`
	}
	// Result is a number that the server answers.
	Result struct {
		Value int64 `json:"value" pb:"1"`
	}
)

//docs:end messages

// square is a unary method: one request, one response.
//
//docs:start unary
func square(_ context.Context, in SquareIn) (*Result, error) {
	return &Result{Value: in.N * in.N}, nil
}

//docs:end unary

// count is a server-streaming method: one request, and a sequence of responses. It is the
// shape of a streaming REST route (a handler that returns an iter.Seq2), so the same
// function could be registered as a route too.
//
//docs:start server-stream
func count(ctx context.Context, in CountIn) (iter.Seq2[*Result, error], error) {
	return func(yield func(*Result, error) bool) {
		for i := int64(1); i <= in.To; i++ {
			if ctx.Err() != nil || !yield(&Result{Value: i}, nil) {
				return
			}
		}
	}, nil
}

//docs:end server-stream

// sum is a client-streaming method: the handler reads the request messages from a sequence
// and returns one response. A message that breaks its constraints arrives as an error in the
// sequence; this handler skips it (returning the error instead would end the call with
// InvalidArgument).
//
//docs:start client-stream
func sum(_ context.Context, _ struct{}, reqs iter.Seq2[Number, error]) (*Result, error) {
	var total int64
	for n, err := range reqs {
		if err != nil {
			continue
		}
		total += n.N
	}
	return &Result{Value: total}, nil
}

//docs:end client-stream

// running is a bidirectional method: the handler reads and writes the stream until it
// returns, and what it returns is the status of the call.
//
//docs:start bidi-stream
func running(_ context.Context, _ struct{}, st *grpcx.Stream[Number, Result]) error {
	var total int64
	for {
		n, err := st.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		total += n.N
		if err := st.Send(Result{Value: total}); err != nil {
			return err
		}
	}
}

//docs:end bidi-stream

// newApp declares the service. A definition error (a field without a pb tag, a number used
// twice) is reported by App.Build, which uvicorn runs before it listens.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	svc := grpcx.NewService("calc.v1.Calculator", grpcx.Description("Arithmetic over gRPC."))
	grpcx.Unary(svc, "Square", square, grpcx.Description("The square of a number."))
	grpcx.ServerStream(svc, "Count", count, grpcx.Description("Counts from 1 to a number."))
	grpcx.ClientStream(svc, "Sum", sum, grpcx.Description("The sum of the numbers that are sent."))
	grpcx.BidiStream(svc, "Running", running, grpcx.Description("The running total, message by message."))
	grpcx.Of(app).Mount(svc)
	return app
}

//docs:end app

//docs:start main
func main() {
	uvicorn.Main(newApp())
}

//docs:end main
