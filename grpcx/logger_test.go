package grpcx_test

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// The Logger option: one record per call (docs/design/grpc.md section 9.12).

type logSink struct {
	mu   sync.Mutex
	min  slog.Level
	recs []slog.Record
}

func (s *logSink) Enabled(_ context.Context, l slog.Level) bool { return l >= s.min }
func (s *logSink) Handle(_ context.Context, r slog.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recs = append(s.recs, r.Clone())
	return nil
}
func (s *logSink) WithAttrs([]slog.Attr) slog.Handler { return s }
func (s *logSink) WithGroup(string) slog.Handler      { return s }

// wait returns the n records that the calls made, waiting for the ones of calls that are
// still ending on the server (the client has its status before the record is written).
func (s *logSink) wait(t testing.TB, n int) []slog.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		got := append([]slog.Record(nil), s.recs...)
		s.mu.Unlock()
		if len(got) >= n || time.Now().After(deadline) {
			if len(got) != n {
				t.Fatalf("%d records, want %d: %v", len(got), n, got)
			}
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func recAttrs(r slog.Record) map[string]slog.Value {
	m := map[string]slog.Value{}
	r.Attrs(func(a slog.Attr) bool { m[a.Key] = a.Value; return true })
	return m
}

func TestLoggerOneRecordPerCall(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		sink := &logSink{min: slog.LevelInfo}
		w := newCFWorld(t, grpcx.Logger(slog.New(sink)))
		conn := tr.dial(t, w.app)
		var out wrapperspb.StringValue

		for _, tc := range []struct {
			id    int64
			code  codes.Code
			level slog.Level
		}{
			{5, codes.OK, slog.LevelInfo},
			{404, codes.NotFound, slog.LevelWarn},
			{0, codes.InvalidArgument, slog.LevelWarn}, // ge:"1"
			{500, codes.Unknown, slog.LevelError},
			{666, codes.Internal, slog.LevelError},
		} {
			_ = rpc(t, conn, "Get", wrapperspb.Int64(tc.id), &out)
			rec := sink.wait(t, 1)[0]
			sink.mu.Lock()
			sink.recs = nil
			sink.mu.Unlock()
			a := recAttrs(rec)
			if rec.Message != "gRPC call" || rec.Level != tc.level {
				t.Errorf("id %d: %q at %v, want %v", tc.id, rec.Message, rec.Level, tc.level)
			}
			if a["service"].String() != "cf.v1.Items" || a["method"].String() != "Get" {
				t.Errorf("id %d: service %v, method %v", tc.id, a["service"], a["method"])
			}
			if a["code"].String() != tc.code.String() {
				t.Errorf("id %d: code = %v, want %v", tc.id, a["code"], tc.code)
			}
			if a["duration"].Kind() != slog.KindDuration || a["duration"].Duration() <= 0 {
				t.Errorf("id %d: duration = %v", tc.id, a["duration"])
			}
			if p := a["peer"].String(); !strings.HasPrefix(p, "127.0.0.1:") && !strings.HasPrefix(p, "[::1]:") {
				t.Errorf("id %d: peer = %q", tc.id, p)
			}
			// the detail of an error is for the debug level only
			if _, ok := a["error"]; ok {
				t.Errorf("id %d: the record has the error at the info level: %v", tc.id, a)
			}
			if len(a) != 5 {
				t.Errorf("id %d: attributes = %v", tc.id, a)
			}
		}
	})
}

func TestLoggerDetailAtDebugOnly(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		sink := &logSink{min: slog.LevelDebug}
		w := newCFWorld(t, grpcx.Logger(slog.New(sink)))
		conn := tr.dial(t, w.app)
		var out wrapperspb.StringValue
		_ = rpc(t, conn, "Get", wrapperspb.Int64(500), &out)
		a := recAttrs(sink.wait(t, 1)[0])
		if a["error"].String() != "boom" {
			t.Fatalf("attributes = %v", a)
		}
	})
}

func TestLoggerStreamsAndUnknownMethods(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		sink := &logSink{min: slog.LevelInfo}
		w := newCFWorld(t, grpcx.Logger(slog.New(sink)))
		conn := tr.dial(t, w.app)
		ctx := context.Background()

		cs, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/cf.v1.Items/Count")
		if err != nil {
			t.Fatal(err)
		}
		_ = cs.SendMsg(wrapperspb.Int64(100)) // fails in the middle with DataLoss
		_ = cs.CloseSend()
		for cs.RecvMsg(&wrapperspb.Int64Value{}) == nil {
		}
		recs := sink.wait(t, 1)
		a := recAttrs(recs[0])
		if a["method"].String() != "Count" || a["code"].String() != codes.DataLoss.String() || recs[0].Level != slog.LevelError {
			t.Errorf("attributes = %v at %v", a, recs[0].Level)
		}

		// a method that does not exist: the same port answers it itself and logs it
		if tr.name == "same-port" {
			_ = rpc(t, conn, "Nope", &emptypb.Empty{}, &emptypb.Empty{})
			recs = sink.wait(t, 2)
			a = recAttrs(recs[1])
			if a["method"].String() != "Nope" || a["code"].String() != codes.Unimplemented.String() {
				t.Errorf("attributes = %v", a)
			}
		}
	})
}

// The metadata of the call and the messages are not logged.
func TestLoggerDoesNotLogMetadataOrMessages(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		sink := &logSink{min: slog.LevelDebug}
		w := newCFWorld(t, grpcx.Logger(slog.New(sink)))
		conn := tr.dial(t, w.app)
		ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer TOP-SECRET-TOKEN", "x-api-key", "TOP-SECRET-KEY")
		var out wrapperspb.StringValue
		_ = conn.Invoke(ctx, "/cf.v1.Items/Star", wrapperspb.String("TOP-SECRET-BODY"), &out)
		_ = conn.Invoke(ctx, "/cf.v1.Items/Get", wrapperspb.Int64(500), &out)
		for _, r := range sink.wait(t, 2) {
			if s := fmt.Sprint(r.Message, recAttrs(r)); strings.Contains(s, "SECRET") || strings.Contains(strings.ToLower(s), "authorization") {
				t.Errorf("the record has the data of the call: %s", s)
			}
		}
	})
}

func TestNoLoggerByDefault(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t)
		conn := tr.dial(t, w.app)
		var out wrapperspb.StringValue
		if err := rpc(t, conn, "Get", wrapperspb.Int64(5), &out); err != nil {
			t.Fatal(err)
		}
	})
}

func TestLoggerNilIsOff(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		w := newCFWorld(t, grpcx.Logger(nil))
		conn := tr.dial(t, w.app)
		var out wrapperspb.StringValue
		if err := rpc(t, conn, "Get", wrapperspb.Int64(5), &out); err != nil {
			t.Fatal(err)
		}
	})
}
