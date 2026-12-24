package grpcx

import (
	"google.golang.org/grpc/encoding"
	"google.golang.org/grpc/mem"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
)

// codec is the codec of grpc-go's own transport (NativeServer) when there are code-first
// services (docs/design/grpc.md §9.10): the receiving value of a code-first method
// (transport.Unmarshaler) decodes the bytes itself and a response that is encoded already is
// written as it is. Every other message (the generated services, reflection, health) is left to
// grpc-go's proto codec. The name is "proto", which is what the clients send.
type codec struct{ proto encoding.CodecV2 }

func newCodec() codec { return codec{proto: encoding.GetCodecV2("proto")} }

func (codec) Name() string { return "proto" }

func (c codec) Marshal(v any) (mem.BufferSlice, error) {
	switch m := v.(type) {
	case *encoded:
		return mem.BufferSlice{mem.SliceBuffer(m.b)}, nil
	case transport.Marshaler:
		b, err := m.AppendWire(nil)
		if err != nil {
			return nil, err
		}
		return mem.BufferSlice{mem.SliceBuffer(b)}, nil
	}
	return c.proto.Marshal(v)
}

func (c codec) Unmarshal(data mem.BufferSlice, v any) error {
	if u, ok := v.(transport.Unmarshaler); ok {
		return u.UnmarshalWire(data.Materialize())
	}
	return c.proto.Unmarshal(data, v)
}
