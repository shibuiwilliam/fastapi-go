package wire_test

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
)

// The interoperability tests: proto.Marshal and proto.Unmarshal (through dynamicpb on
// the descriptors protogen generated) are the independent peer of the codec.

func str(s string) func(*rand.Rand) protoreflect.Value {
	return func(*rand.Rand) protoreflect.Value { return protoreflect.ValueOfString(s) }
}

func pick(opts ...string) func(*rand.Rand) protoreflect.Value {
	return func(r *rand.Rand) protoreflect.Value { return protoreflect.ValueOfString(opts[r.Intn(len(opts))]) }
}

func uuid(r *rand.Rand) protoreflect.Value {
	return protoreflect.ValueOfString(fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", r.Uint32(), r.Intn(1<<16), r.Intn(1<<16), r.Intn(1<<16), r.Int63n(1<<47)))
}

// kitchenGen is the generator of valid Kitchen messages.
func kitchenGen(seed int64) *gen {
	return &gen{
		r: rand.New(rand.NewSource(seed)),
		special: map[protoreflect.FullName]func(*rand.Rand) protoreflect.Value{
			"kitchen.v1.WellKnown.uuid":    uuid,
			"kitchen.v1.WellKnown.email":   pick("a@example.com", "b.c@example.org"),
			"kitchen.v1.WellKnown.url":     pick("https://example.com/x", "http://example.org/"),
			"kitchen.v1.WellKnown.addr":    pick("10.0.0.1", "::1", "192.168.1.200"),
			"kitchen.v1.WellKnown.prefix":  pick("10.0.0.0/8", "fe80::/10"),
			"kitchen.v1.WellKnown.u":       pick("https://example.com/p?q=1", "ftp://host/file"),
			"kitchen.v1.WellKnown.date":    pick("2024-01-02", "1999-12-31"),
			"kitchen.v1.WellKnown.tod":     pick("10:11:12", "00:00:01"),
			"kitchen.v1.WellKnown.any_url": pick("foo://bar", "https://example.com/"),
			"kitchen.v1.WellKnown.color":   pick("red", "green"),
			"kitchen.v1.Containers.colors": pick("red", "green"),
			"kitchen.v1.Unions.color":      pick("red", "green"),
		},
		always: map[protoreflect.FullName]bool{
			"kitchen.v1.Kitchen.well_known": true, "kitchen.v1.Kitchen.unions": true, "kitchen.v1.Kitchen.presence": true, "kitchen.v1.Kitchen.containers": true, "kitchen.v1.Presence.defaulted": true, "kitchen.v1.Presence.def_str": true,
			"kitchen.v1.WellKnown.color": true, "kitchen.v1.WellKnown.at": true, "kitchen.v1.Containers.fixed": true,
			"kitchen.v1.Unions.pet": true, "kitchen.v1.Unions.prims": true,
			"kitchen.v1.Unions.choice": true, "kitchen.v1.Unions.z": true,
		},
		exact:  map[protoreflect.FullName]int{"kitchen.v1.Containers.fixed": 3},
		unique: map[protoreflect.FullName]bool{"kitchen.v1.Containers.set": true},
		ranges: map[protoreflect.FullName][2]int64{
			"kitchen.v1.Scalars.i8": {-128, 127}, "kitchen.v1.Scalars.i16": {-32768, 32767},
			"kitchen.v1.Scalars.u8": {0, 255}, "kitchen.v1.Scalars.u16": {0, 65535}, "kitchen.v1.Scalars.fu": {0, 255},
		},
		maxDepth: 4,
	}
}

// normalize clears the singular messages that carry nothing and the null Values that
// are fields (Go has no way to tell them from absent).
func normalize(m protoreflect.Message) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				v.Map().Range(func(_ protoreflect.MapKey, mv protoreflect.Value) bool { normalize(mv.Message()); return true })
			}
		case fd.IsList():
			if fd.Message() != nil {
				for i := 0; i < v.List().Len(); i++ {
					normalize(v.List().Get(i).Message())
				}
			}
		case fd.Message() != nil:
			child := v.Message()
			normalize(child)
			empty := true
			child.Range(func(protoreflect.FieldDescriptor, protoreflect.Value) bool { empty = false; return false })
			if !empty && fd.Message().FullName() == "google.protobuf.Value" {
				if nf := fd.Message().Fields().ByName("null_value"); child.Has(nf) {
					empty = true
				}
			}
			if empty {
				m.Clear(fd)
			}
		}
		return true
	})
}

func TestInteropKitchenRandom(t *testing.T) {
	e := kitchenEnv(t)
	m := model[Kitchen](e)
	md := e.desc(reflect.TypeFor[Kitchen]())
	opts := proto.MarshalOptions{Deterministic: true}
	for seed := int64(0); seed < 400; seed++ {
		g := kitchenGen(seed)
		m1 := g.message(md, 0)
		b1, err := opts.Marshal(m1)
		if err != nil {
			t.Fatalf("seed %d: proto.Marshal: %v", seed, err)
		}

		// proto.Marshal -> codec decode
		_, v1 := newOf[Kitchen]()
		errs, err := m.Decode(b1, v1)
		if err != nil || len(errs) > 0 {
			t.Fatalf("seed %d: Decode: errs=%v err=%v\nbytes=% x", seed, errs, err, b1)
		}

		// codec encode -> proto.Unmarshal
		b2, err := m.Append(nil, v1)
		if err != nil {
			t.Fatalf("seed %d: Append: %v", seed, err)
		}
		m2 := dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(b2, m2); err != nil {
			t.Fatalf("seed %d: proto.Unmarshal of the codec output: %v\n% x", seed, err, b2)
		}
		raw2 := proto.Clone(m2)
		normalize(m1)
		normalize(m2)
		if !proto.Equal(m1, m2) {
			t.Fatalf("seed %d: the message changed in the round trip through the codec: %s", seed, firstDiff(m1, m2, ""))
		}

		// proto.Marshal of what the codec wrote -> codec decode: the same Go value
		b3, err := opts.Marshal(raw2)
		if err != nil {
			t.Fatal(err)
		}
		_, v3 := newOf[Kitchen]()
		if errs, err := m.Decode(b3, v3); err != nil || len(errs) > 0 {
			t.Fatalf("seed %d: Decode of the second round: errs=%v err=%v", seed, errs, err)
		}
		if !reflect.DeepEqual(v1.Interface(), v3.Interface()) {
			t.Fatalf("seed %d: the Go value changed\n first %+v\nsecond %+v", seed, v1.Interface(), v3.Interface())
		}
	}
}

// The bytes of the codec and of proto.Marshal (deterministic) are the same for a
// message that has no oneof (protobuf-go writes the fields of a oneof, and the
// synthetic oneof of a proto3 optional field, after the others; generated code and
// this codec write all fields by number).
func TestEncodeBytesEqualProtoMarshal(t *testing.T) {
	e := kitchenEnv(t)
	opts := proto.MarshalOptions{Deterministic: true}
	check := func(t *testing.T, m *wire.Message, typ reflect.Type) {
		md := e.desc(typ)
		for seed := int64(1000); seed < 1100; seed++ {
			m1 := kitchenGen(seed).message(md, 0)
			b1, _ := opts.Marshal(m1)
			v := reflect.New(typ).Elem()
			if errs, err := m.Decode(b1, v); err != nil || len(errs) > 0 {
				t.Fatal(errs, err)
			}
			b2, err := m.Append(nil, v)
			if err != nil {
				t.Fatal(err)
			}
			m2 := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(b2, m2); err != nil {
				t.Fatal(err)
			}
			want, _ := opts.Marshal(m2)
			if string(b2) != string(want) {
				t.Fatalf("seed %d: bytes differ from proto.Marshal of the same message\n codec % x\n proto % x", seed, b2, want)
			}
		}
	}
	t.Run("Scalars", func(t *testing.T) { check(t, model[Scalars](e), reflect.TypeFor[Scalars]()) })
	t.Run("Containers", func(t *testing.T) { check(t, model[Containers](e), reflect.TypeFor[Containers]()) })
	t.Run("WellKnown", func(t *testing.T) { check(t, model[WellKnown](e), reflect.TypeFor[WellKnown]()) })
	t.Run("Tree", func(t *testing.T) { check(t, model[Tree](e), reflect.TypeFor[Tree]()) })
}

// firstDiff names the first field in which two messages differ (a failure report
// that a human can read).
func firstDiff(a, b protoreflect.Message, path string) string {
	fields := a.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		p := path + "." + string(fd.Name())
		ha, hb := a.Has(fd), b.Has(fd)
		if ha != hb {
			return fmt.Sprintf("%s: present in the first=%v, in the second=%v", p, ha, hb)
		}
		if !ha {
			continue
		}
		va, vb := a.Get(fd), b.Get(fd)
		switch {
		case fd.IsList() || fd.IsMap():
			if d := diffContainer(fd, va, vb); d != "" {
				return p + ": " + d
			}
		case fd.Message() != nil:
			if d := firstDiff(va.Message(), vb.Message(), p); d != "" {
				return d
			}
		default:
			if !va.Equal(vb) {
				return fmt.Sprintf("%s: %v != %v", p, va, vb)
			}
		}
	}
	return ""
}

func trunc(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

func renderValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) string {
	if fd.Message() != nil {
		return trunc(fmt.Sprint(v.Message().Interface()))
	}
	return fmt.Sprint(v)
}

func diffContainer(fd protoreflect.FieldDescriptor, a, b protoreflect.Value) string {
	if fd.IsMap() {
		la, lb := a.Map(), b.Map()
		if la.Len() != lb.Len() {
			return fmt.Sprintf("map length %d != %d", la.Len(), lb.Len())
		}
		out := ""
		la.Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
			w := lb.Get(k)
			if !lb.Has(k) || (fd.MapValue().Message() != nil && !proto.Equal(v.Message().Interface(), w.Message().Interface())) ||
				(fd.MapValue().Message() == nil && !v.Equal(w)) {
				out = fmt.Sprintf("key %v: %s != %s", k, renderValue(fd.MapValue(), v), renderValue(fd.MapValue(), w))
				return false
			}
			return true
		})
		return out
	}
	la, lb := a.List(), b.List()
	if la.Len() != lb.Len() {
		return fmt.Sprintf("length %d != %d", la.Len(), lb.Len())
	}
	for i := 0; i < la.Len(); i++ {
		x, y := la.Get(i), lb.Get(i)
		if (fd.Message() != nil && !proto.Equal(x.Message().Interface(), y.Message().Interface())) || (fd.Message() == nil && !x.Equal(y)) {
			return fmt.Sprintf("[%d]: %s != %s", i, renderValue(fd, x), renderValue(fd, y))
		}
	}
	return ""
}
