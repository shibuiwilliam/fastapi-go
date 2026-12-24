package grpcx_test

import (
	"context"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// The metadata tag (docs/design/grpc.md §9.4): a field is filled in from the metadata of the
// call, with the rules of a header parameter and the location ("metadata", key).

type mdIn struct {
	UserID string   `metadata:"x-user-id"`
	Tags   []string `metadata:"x-tag"`
	Age    int      `metadata:"x-age" ge:"18"`
	Opt    *int     `metadata:"x-opt"`
	Bin    []byte   `metadata:"x-trace-bin"`
	Mode   string   `metadata:"x-mode" default:"fast"`
	Host   string   `metadata:":authority"`
}

func newMDWorld(t testing.TB) *fastapi.App {
	t.Helper()
	app := fastapi.New()
	svc := grpcx.NewService("md.v1.Meta")
	grpcx.Unary(svc, "Read", func(_ context.Context, in mdIn) (*cfItem, error) {
		opt := "nil"
		if in.Opt != nil {
			opt = fmt.Sprint(*in.Opt)
		}
		return &cfItem{Name: fmt.Sprintf("%s|%s|%d|%s|%x|%s|%t", in.UserID, strings.Join(in.Tags, ","), in.Age, opt, in.Bin, in.Mode, in.Host != "")}, nil
	})
	// a client stream and a bidi stream bind the metadata only (the messages come from the stream)
	type streamIn struct {
		UserID string `metadata:"x-user-id"`
	}
	grpcx.ClientStream(svc, "Count", func(_ context.Context, in streamIn, reqs iter.Seq2[*cfNum, error]) (*cfItem, error) {
		n := 0
		for _, err := range reqs {
			if err != nil {
				return nil, err
			}
			n++
		}
		return &cfItem{Name: fmt.Sprint(in.UserID, ":", n)}, nil
	})
	grpcx.BidiStream(svc, "Who", func(_ context.Context, in streamIn, st *grpcx.Stream[*cfItem, *cfItem]) error {
		for _, err := range st.All() {
			if err != nil {
				return err
			}
		}
		return st.Send(&cfItem{Name: in.UserID})
	})
	grpcx.Of(app).Mount(svc)
	return app
}

func mdCall(conn *grpc.ClientConn, pairs ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, pairs...)
	var out wrapperspb.StringValue
	err := conn.Invoke(ctx, "/md.v1.Meta/Read", &emptypb.Empty{}, &out)
	return out.GetValue(), err
}

func TestMetadataTagFillsTheFields(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newMDWorld(t))
		got, err := mdCall(conn, "x-user-id", "u1", "x-tag", "a", "x-tag", "b", "x-age", " 20 ", "x-opt", "7", "x-trace-bin", "\x01\xff")
		if err != nil {
			t.Fatal(err)
		}
		// the first value of a string, all the values of a slice, lax conversion of numbers,
		// the decoded bytes of a -bin key, the default, and :authority
		if want := "u1|a,b|20|7|01ff|fast|true"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		got, err = mdCall(conn, "x-user-id", "u1", "x-user-id", "second", "x-tag", "z", "x-age", "18", "x-trace-bin", "", "x-mode", "slow")
		if err != nil {
			t.Fatal(err)
		}
		if want := "u1|z|18|nil||slow|true"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestMetadataTagErrors(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newMDWorld(t))
		_, err := mdCall(conn, "x-age", "abc", "x-opt", "x")
		st := wantCode(t, err, codes.InvalidArgument)
		got := badRequest(t, st)
		want := []violation{
			{"metadata.x-user-id", "MISSING", "Field required"},
			{"metadata.x-tag", "MISSING", "Field required"},
			{"metadata.x-age", "INT_PARSING", "Input should be a valid integer, unable to parse string as an integer"},
			{"metadata.x-opt", "INT_PARSING", "Input should be a valid integer, unable to parse string as an integer"},
			{"metadata.x-trace-bin", "MISSING", "Field required"},
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("violations:\n got %v\nwant %v", got, want)
		}
		// a constraint tag works
		_, err = mdCall(conn, "x-user-id", "u", "x-tag", "t", "x-trace-bin", "b", "x-age", "17")
		got = badRequest(t, wantCode(t, err, codes.InvalidArgument))
		if len(got) != 1 || got[0].field != "metadata.x-age" || got[0].reason != "GREATER_THAN_EQUAL" {
			t.Errorf("violations = %v", got)
		}
	})
}

func TestMetadataInStreamingMethods(t *testing.T) {
	forEachTransport(t, func(t *testing.T, tr transportKind) {
		conn := tr.dial(t, newMDWorld(t))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		open := func(user string, desc *grpc.StreamDesc, method string) grpc.ClientStream {
			c := ctx
			if user != "" {
				c = metadata.AppendToOutgoingContext(ctx, "x-user-id", user)
			}
			cs, err := conn.NewStream(c, desc, method)
			if err != nil {
				t.Fatal(err)
			}
			return cs
		}
		cs := open("sam", &grpc.StreamDesc{ClientStreams: true}, "/md.v1.Meta/Count")
		sendInts(t, cs, 1, 2, 3)
		var out wrapperspb.StringValue
		if err := cs.RecvMsg(&out); err != nil || out.GetValue() != "sam:3" {
			t.Errorf("Count = %q, %v", out.GetValue(), err)
		}
		cs = open("kim", &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/md.v1.Meta/Who")
		_ = cs.CloseSend()
		if err := cs.RecvMsg(&out); err != nil || out.GetValue() != "kim" {
			t.Errorf("Who = %q, %v", out.GetValue(), err)
		}
		if err := cs.RecvMsg(&out); err != io.EOF {
			t.Errorf("Who second = %v", err)
		}
		// without the metadata the call fails before the handler runs
		cs = open("", &grpc.StreamDesc{ClientStreams: true}, "/md.v1.Meta/Count")
		_ = cs.CloseSend()
		err := cs.RecvMsg(&out)
		got := badRequest(t, wantCode(t, err, codes.InvalidArgument))
		if len(got) != 1 || got[0].field != "metadata.x-user-id" {
			t.Errorf("violations = %v", got)
		}
	})
}

func TestMetadataTagDefinitionErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		reg  func(svc *grpcx.Service)
		want string
	}{
		{"upper case", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"X-Upper"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "X-Upper"},
		{"reserved grpc- prefix", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"grpc-timeout"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "grpc-"},
		{"empty key", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:""`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "metadata"},
		{"with pb", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"x-a" pb:"1"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "metadata"},
		{"with header", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"x-a" header:"x-a"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "metadata"},
		{"with depends", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"x-a" depends:""`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "metadata"},
		{"same key twice", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A string `metadata:"x-a"`
				B string `metadata:"x-a"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "already read by field A"},
		{"same key in an embedded struct", func(svc *grpcx.Service) {
			type base struct {
				A string `metadata:"x-a"`
			}
			grpcx.Unary(svc, "M", func(context.Context, struct {
				base
				B string `metadata:"x-a"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "already read by field A"},
		{"unsupported type", func(svc *grpcx.Service) {
			grpcx.Unary(svc, "M", func(context.Context, struct {
				A map[string]string `metadata:"x-a"`
			}) (struct{}, error) {
				return struct{}{}, nil
			})
		}, "metadata"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := fastapi.New()
			svc := grpcx.NewService("md.v1.Bad")
			tc.reg(svc)
			grpcx.Of(app).Mount(svc)
			err := app.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Build = %v, want an error that mentions %q", err, tc.want)
			}
		})
	}
	t.Run("provider", func(t *testing.T) {
		t.Parallel()
		type tok struct{}
		app := fastapi.New()
		fastapi.Provide(app, func(_ context.Context, in struct {
			A string `metadata:"x-a"`
		}) (tok, error) {
			return tok{}, nil
		})
		svc := grpcx.NewService("md.v1.Bad")
		grpcx.Unary(svc, "M", func(context.Context, struct {
			T tok `depends:""`
		}) (struct{}, error) {
			return struct{}{}, nil
		})
		grpcx.Of(app).Mount(svc)
		if err := app.Build(); err == nil || !strings.Contains(err.Error(), "metadata") {
			t.Errorf("Build = %v, want an error about the metadata tag of a provider", err)
		}
	})
}

// A -bin value that is not base64 is Internal ("malformed binary metadata", as grpc-go), before
// the handler runs, on both transports.
func TestMetadataMalformedBinaryValue(t *testing.T) {
	leakCheck(t)
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			conn := tr.dial(t, newMDWorld(t))
			addr := strings.TrimPrefix(conn.Target(), "passthrough:///")
			addr = strings.TrimPrefix(addr, "dns:///")
			var cp http.Protocols
			cp.SetUnencryptedHTTP2(true)
			ht := &http.Transport{Protocols: &cp}
			t.Cleanup(ht.CloseIdleConnections)
			c := &http.Client{Transport: ht}
			frame := []byte{0, 0, 0, 0, 0}
			ok := wirePost(t, c, "http://"+addr, "/md.v1.Meta/Read", frame,
				"X-User-Id", "u", "X-Tag", "t", "X-Age", "20", "X-Trace-Bin", "AQ")
			if ok.grpcStatus() != "0" {
				t.Fatalf("a valid value: Grpc-Status = %q (%s)", ok.grpcStatus(), ok.grpcMessage())
			}
			r := wirePost(t, c, "http://"+addr, "/md.v1.Meta/Read", frame,
				"X-User-Id", "u", "X-Tag", "t", "X-Age", "20", "X-Trace-Bin", "!!not base64!!")
			if r.grpcStatus() != "13" || !strings.Contains(r.grpcMessage(), "malformed binary metadata") {
				t.Errorf("Grpc-Status = %q, message %q", r.grpcStatus(), r.grpcMessage())
			}
		})
	}
}
