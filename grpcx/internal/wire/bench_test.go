package wire_test

import (
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/apipb"
	"google.golang.org/protobuf/types/known/typepb"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
)

// The benchmark model is wire compatible with google.protobuf.Method (apipb), a
// message that protoc generated code exists for: proto.Marshal and proto.Unmarshal
// on it are the baseline of docs/design/grpc.md section 9.6.4.

// Syntax is the enum of Method.
type Syntax int32

// EnumValues implements schema.Enum.
func (Syntax) EnumValues() []any { return []any{Syntax(0), Syntax(1), Syntax(2)} }

// Any mirrors google.protobuf.Any.
type Any struct {
	TypeURL string `pb:"1,name=type_url"`
	Value   []byte `pb:"2"`
}

// Option mirrors google.protobuf.Option.
type Option struct {
	Name  string `pb:"1"`
	Value *Any   `pb:"2"`
}

// Method mirrors google.protobuf.Method.
type Method struct {
	Name              string   `pb:"1"`
	RequestTypeURL    string   `pb:"2,name=request_type_url"`
	RequestStreaming  bool     `pb:"3"`
	ResponseTypeURL   string   `pb:"4,name=response_type_url"`
	ResponseStreaming bool     `pb:"5"`
	Options           []Option `pb:"6"`
	Syntax            Syntax   `pb:"7"`
}

func benchMethod() *apipb.Method {
	m := &apipb.Method{
		Name: "GetItem", RequestTypeUrl: "type.googleapis.com/shop.v1.GetItemRequest", RequestStreaming: false,
		ResponseTypeUrl: "type.googleapis.com/shop.v1.Item", ResponseStreaming: true, Syntax: typepb.Syntax_SYNTAX_PROTO3,
	}
	for i := 0; i < 6; i++ {
		m.Options = append(m.Options, &typepb.Option{Name: "option.number." + string(rune('a'+i)), Value: &anypb.Any{TypeUrl: "type.googleapis.com/google.protobuf.Int32Value", Value: []byte{8, byte(i)}}})
	}
	return m
}

func benchCodec(b *testing.B) (*env, reflect.Type) { return benchCodecT(b) }

func benchBytes(t testing.TB) []byte {
	data, err := proto.Marshal(benchMethod())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func benchCodecT(b testing.TB) (*env, reflect.Type) {
	e := build(b, protogen.ServiceDef{FullName: "bench.v1.Bench", Methods: []protogen.MethodDef{{Name: "Get", Out: reflect.TypeFor[Method]()}}})
	return e, reflect.TypeFor[Method]()
}

// BenchmarkCodec compares the codec with proto.Marshal / proto.Unmarshal of the
// generated apipb.Method (the baseline) and of a dynamicpb message.
func BenchmarkCodec(b *testing.B) {
	e, typ := benchCodec(b)
	m, err := e.comp.Model(typ, e.desc(typ))
	if err != nil {
		b.Fatal(err)
	}
	gen := benchMethod()
	data, err := proto.Marshal(gen)
	if err != nil {
		b.Fatal(err)
	}
	var goVal Method
	if errs, err := m.Decode(data, reflect.ValueOf(&goVal).Elem()); err != nil || len(errs) > 0 {
		b.Fatal(errs, err)
	}
	b.Run("Decode/codec", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var v Method
			if _, err := m.Decode(data, reflect.ValueOf(&v).Elem()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Decode/protoc", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var v apipb.Method
			if err := proto.Unmarshal(data, &v); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Decode/dynamicpb", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		md := e.desc(typ)
		for b.Loop() {
			if err := proto.Unmarshal(data, dynamicpb.NewMessage(md)); err != nil {
				b.Fatal(err)
			}
		}
	})
	v := reflect.ValueOf(&goVal).Elem()
	buf := make([]byte, 0, 1024)
	b.Run("Encode/codec", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var err error
			if buf, err = m.Append(buf[:0], v); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Encode/protoc", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		opts := proto.MarshalOptions{}
		for b.Loop() {
			var err error
			if buf, err = opts.MarshalAppend(buf[:0], gen); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Encode/protoc-deterministic", func(b *testing.B) {
		b.ReportAllocs()
		opts := proto.MarshalOptions{Deterministic: true}
		for b.Loop() {
			var err error
			if buf, err = opts.MarshalAppend(buf[:0], gen); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkCodecKitchen is a message with every kind of field; there is no
// generated counterpart, so only dynamicpb is next to it.
func BenchmarkCodecKitchen(b *testing.B) {
	e := kitchenEnv(b)
	m := model[Kitchen](e)
	md := e.desc(reflect.TypeFor[Kitchen]())
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(kitchenGen(3).message(md, 0))
	if err != nil {
		b.Fatal(err)
	}
	var k Kitchen
	if _, err := m.Decode(data, reflect.ValueOf(&k).Elem()); err != nil {
		b.Fatal(err)
	}
	b.Run("Decode/codec", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var v Kitchen
			if _, err := m.Decode(data, reflect.ValueOf(&v).Elem()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Decode/dynamicpb", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			if err := proto.Unmarshal(data, dynamicpb.NewMessage(md)); err != nil {
				b.Fatal(err)
			}
		}
	})
	buf := make([]byte, 0, 4096)
	v := reflect.ValueOf(&k).Elem()
	b.Run("Encode/codec", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var err error
			if buf, err = m.Append(buf[:0], v); err != nil {
				b.Fatal(err)
			}
		}
	})
	dm := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(data, dm); err != nil {
		b.Fatal(err)
	}
	b.Run("Encode/dynamicpb", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for b.Loop() {
			var err error
			if buf, err = (proto.MarshalOptions{}).MarshalAppend(buf[:0], dm); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkCheck is the validation walk of a response.
func BenchmarkCheck(b *testing.B) {
	e := testEnv(b)
	m := model[Ordered](e)
	v := reflect.ValueOf(&Ordered{A: 1, Items: []Hooked{{1, 2}, {1, 3}}, B: 2, Name: "abc", Tags: []string{"ok", "yes"}, Sum: &Hooked{1, 2}})
	v.Elem().FieldByName("Pet").Addr().Interface().(interface{ Set1(Cat) }).Set1(Cat{})
	b.ReportAllocs()
	for b.Loop() {
		if errs := m.Check(v, nil); len(errs) != 0 {
			b.Fatal(errs)
		}
	}
}
