package wire_test

import (
	"fmt"
	"math"
	"math/rand"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// gen builds random dynamicpb messages from a descriptor. The descriptors say what
// the wire may hold; the knobs say what the Go types behind them accept (a text type
// needs a valid text, an int8 a small number, an array an exact length, a union
// that is not behind a pointer a member).
type gen struct {
	r *rand.Rand
	// special produces the value of a field the generic rules cannot.
	special map[protoreflect.FullName]func(r *rand.Rand) protoreflect.Value
	// always lists the fields (and oneofs) that are set every time.
	always map[protoreflect.FullName]bool
	// exact gives the length of a repeated field.
	exact map[protoreflect.FullName]int
	// ranges bounds an integer field.
	ranges map[protoreflect.FullName][2]int64
	// unique makes the elements of a repeated field distinct.
	unique map[protoreflect.FullName]bool
	// maxDepth stops the recursion of a self-referencing message.
	maxDepth int
}

func (g *gen) message(md protoreflect.MessageDescriptor, depth int) *dynamicpb.Message {
	m := dynamicpb.NewMessage(md)
	g.fill(m, depth)
	return m
}

func (g *gen) fill(m *dynamicpb.Message, depth int) {
	md := m.Descriptor()
	fields := md.Fields()
	chosen := map[protoreflect.FullName]protoreflect.FieldDescriptor{}
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if oo := fd.ContainingOneof(); oo != nil && !oo.IsSynthetic() {
			if _, ok := chosen[oo.FullName()]; !ok {
				// pick the member once per oneof, from all of its members
				ms := oo.Fields()
				pick := ms.Get(g.r.Intn(ms.Len()))
				if g.always[oo.FullName()] || g.r.Intn(10) < 7 {
					chosen[oo.FullName()] = pick
				} else {
					chosen[oo.FullName()] = nil
				}
			}
			if chosen[oo.FullName()] != fd {
				continue
			}
			g.set(m, fd, depth)
			continue
		}
		if !g.always[fd.FullName()] && g.r.Intn(10) < 3 {
			continue
		}
		if fd.Message() != nil && !fd.IsMap() && depth >= g.maxDepth && !g.always[fd.FullName()] {
			continue
		}
		g.set(m, fd, depth)
	}
}

func (g *gen) set(m *dynamicpb.Message, fd protoreflect.FieldDescriptor, depth int) {
	switch {
	case fd.IsMap():
		mp := m.Mutable(fd).Map()
		for i, n := 0, g.r.Intn(4); i < n; i++ {
			k := g.scalar(fd.MapKey(), true)
			mp.Set(k.MapKey(), g.single(fd.MapValue(), depth+1))
		}
	case fd.IsList():
		l := m.Mutable(fd).List()
		n := g.r.Intn(4)
		if e, ok := g.exact[fd.FullName()]; ok {
			n = e
		}
		for i := 0; i < n; i++ {
			v := g.single(fd, depth+1)
			if g.unique[fd.FullName()] {
				v = protoreflect.ValueOfString(fmt.Sprintf("e%03d", i)) // sorted, as a set is written
			}
			l.Append(v)
		}
	default:
		m.Set(fd, g.single(fd, depth+1))
	}
}

// single makes one value of the field's element type.
func (g *gen) single(fd protoreflect.FieldDescriptor, depth int) protoreflect.Value {
	if f, ok := g.special[fd.FullName()]; ok {
		return f(g.r)
	}
	if fd.Message() != nil {
		return protoreflect.ValueOfMessage(g.messageOf(fd.Message(), depth))
	}
	return g.scalar(fd, false)
}

func (g *gen) messageOf(md protoreflect.MessageDescriptor, depth int) protoreflect.Message {
	switch md.FullName() {
	case "google.protobuf.Timestamp":
		m := dynamicpb.NewMessage(md)
		m.Set(md.Fields().ByName("seconds"), protoreflect.ValueOfInt64(g.r.Int63n(253402300799+62135596800+1)-62135596800))
		m.Set(md.Fields().ByName("nanos"), protoreflect.ValueOfInt32(g.r.Int31n(1e9)))
		return m
	case "google.protobuf.Duration":
		m := dynamicpb.NewMessage(md)
		neg := g.r.Intn(2) == 0
		s, n := g.r.Int63n(1e9), g.r.Int31n(1e9)
		if neg {
			s, n = -s, -n
		}
		m.Set(md.Fields().ByName("seconds"), protoreflect.ValueOfInt64(s))
		m.Set(md.Fields().ByName("nanos"), protoreflect.ValueOfInt32(n))
		return m
	case "google.protobuf.Value":
		return g.value(md, 0)
	case "google.protobuf.Struct":
		return g.structValue(md, 0)
	case "google.protobuf.ListValue":
		return g.listValue(md, 0)
	}
	return g.message(md, depth)
}

// The google.protobuf.Value tree.

func valueDesc(md protoreflect.MessageDescriptor) protoreflect.MessageDescriptor {
	if md.FullName() == "google.protobuf.Value" {
		return md
	}
	return md.Fields().ByName("fields").MapValue().Message()
}

func (g *gen) value(md protoreflect.MessageDescriptor, depth int) *dynamicpb.Message {
	m := dynamicpb.NewMessage(md)
	f := md.Fields()
	kind := g.r.Intn(6)
	if depth > 2 && kind >= 4 {
		kind = g.r.Intn(4)
	}
	switch kind {
	case 0:
		m.Set(f.ByName("null_value"), protoreflect.ValueOfEnum(0))
	case 1:
		m.Set(f.ByName("number_value"), protoreflect.ValueOfFloat64(float64(g.r.Intn(2000)-1000)/4))
	case 2:
		m.Set(f.ByName("string_value"), protoreflect.ValueOfString(g.str()))
	case 3:
		m.Set(f.ByName("bool_value"), protoreflect.ValueOfBool(g.r.Intn(2) == 0))
	case 4:
		m.Set(f.ByName("struct_value"), protoreflect.ValueOfMessage(g.structValue(f.ByName("struct_value").Message(), depth+1)))
	default:
		m.Set(f.ByName("list_value"), protoreflect.ValueOfMessage(g.listValue(f.ByName("list_value").Message(), depth+1)))
	}
	return m
}

func (g *gen) structValue(md protoreflect.MessageDescriptor, depth int) *dynamicpb.Message {
	m := dynamicpb.NewMessage(md)
	fd := md.Fields().ByName("fields")
	mp := m.Mutable(fd).Map()
	for i, n := 0, g.r.Intn(4); i < n; i++ {
		mp.Set(protoreflect.ValueOfString(fmt.Sprintf("k%d", i)).MapKey(), protoreflect.ValueOfMessage(g.value(valueDesc(md), depth+1)))
	}
	return m
}

func (g *gen) listValue(md protoreflect.MessageDescriptor, depth int) *dynamicpb.Message {
	m := dynamicpb.NewMessage(md)
	fd := md.Fields().ByName("values")
	l := m.Mutable(fd).List()
	for i, n := 0, g.r.Intn(4); i < n; i++ {
		l.Append(protoreflect.ValueOfMessage(g.value(fd.Message(), depth+1)))
	}
	return m
}

func (g *gen) str() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789 -_é日本"
	runes := []rune(alphabet)
	var b strings.Builder
	for i, n := 0, g.r.Intn(8); i < n; i++ {
		b.WriteRune(runes[g.r.Intn(len(runes))])
	}
	return b.String()
}

func (g *gen) scalar(fd protoreflect.FieldDescriptor, key bool) protoreflect.Value {
	if f, ok := g.special[fd.FullName()]; ok {
		return f(g.r)
	}
	r := g.r
	lim := func(lo, hi int64) int64 {
		if rg, ok := g.ranges[fd.FullName()]; ok {
			lo, hi = rg[0], rg[1]
		}
		return lo + r.Int63n(hi-lo+1)
	}
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(r.Intn(2) == 0)
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		if r.Intn(4) == 0 && !key && g.ranges[fd.FullName()] == [2]int64{} {
			return protoreflect.ValueOfInt32([]int32{0, -1, math.MaxInt32, math.MinInt32}[r.Intn(4)])
		}
		return protoreflect.ValueOfInt32(int32(lim(math.MinInt32, math.MaxInt32)))
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		if r.Intn(4) == 0 && g.ranges[fd.FullName()] == [2]int64{} {
			return protoreflect.ValueOfInt64([]int64{0, -1, math.MaxInt64, math.MinInt64}[r.Intn(4)])
		}
		return protoreflect.ValueOfInt64(r.Int63() - r.Int63())
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		if rg, ok := g.ranges[fd.FullName()]; ok {
			return protoreflect.ValueOfUint32(uint32(rg[0] + r.Int63n(rg[1]-rg[0]+1)))
		}
		return protoreflect.ValueOfUint32(r.Uint32())
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(r.Uint64())
	case protoreflect.FloatKind:
		return protoreflect.ValueOfFloat32(float32(r.Intn(2000)-1000) / 8)
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(float64(r.Int63n(1<<40)-1<<39) / 1024)
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(g.str())
	case protoreflect.BytesKind:
		b := make([]byte, r.Intn(6))
		r.Read(b)
		return protoreflect.ValueOfBytes(b)
	case protoreflect.EnumKind:
		vs := fd.Enum().Values()
		return protoreflect.ValueOfEnum(vs.Get(r.Intn(vs.Len())).Number())
	}
	panic("scalar: " + fd.Kind().String())
}
