package wire_test

import (
	"bytes"
	"reflect"
	"runtime"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
)

// fuzzModels are the messages the fuzz targets read: the models, and the request
// messages of input structs (with and without pb:"*").
func fuzzModels(t testing.TB) []*wire.Message {
	k := kitchenEnv(t)
	e := testEnv(t)
	h := hardEnv(t)
	ms := []*wire.Message{
		model[Kitchen](k), model[Small](e), model[Texty](e), model[Times](e), model[Ordered](e),
		model[Required](e), model[Defaults](e), model[Fixed](e), model[Strict](e), model[Tree](e),
		model[Chain](h), model[ChainChk](h), model[ChainArr](h), model[Boxes](h), model[Merges](h),
		model[EmptyPacked](h), model[Narrow](h),
	}
	ie := inputEnv(t)
	for _, c := range []struct {
		in   reflect.Type
		name string
	}{{reflect.TypeFor[GetIn](), "Get"}, {reflect.TypeFor[StarIn](), "Star"}, {reflect.TypeFor[StarPtrIn](), "StarPtr"}} {
		m, err := ie.comp.Input(c.in, ie.request("in.v1.In", c.name))
		if err != nil {
			t.Fatal(err)
		}
		ms = append(ms, m)
	}
	return ms
}

// bounds measures what the decodes of one fuzz input took, to check that it is no
// more than the limits allow (Limits.MaxExpansion).
type bounds struct {
	start time.Time
	alloc uint64
	n     int
	size  int
}

func startBounds(size int) *bounds {
	b := &bounds{start: time.Now(), size: size}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	b.alloc = m.TotalAlloc
	return b
}

func (b *bounds) decoded() { b.n++ }

// check fails when one input made the process take much more time or memory than
// the limits say. The memory is the allocation of all the decodes of one input (the
// garbage of slices that grew included), so the bound is a few times the limit.
func (b *bounds) check(t *testing.T) {
	t.Helper()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	alloc := m.TotalAlloc - b.alloc
	limit := uint64(b.n) * uint64(3*(wire.MemoryFloor+wire.MaxExpansion*int64(b.size))+4<<20)
	if alloc > limit {
		t.Fatalf("an input of %d bytes made %d MiB of allocations in %d decodes (limit %d MiB)", b.size, alloc>>20, b.n, limit>>20)
	}
	longest := 5 * time.Second
	if raceEnabled {
		longest = 30 * time.Second
	}
	if d := time.Since(b.start); d > longest {
		t.Fatalf("an input of %d bytes took %v", b.size, d)
	}
}

func addSeeds(f *testing.F) {
	k := kitchenEnv(f)
	md := k.desc(reflect.TypeFor[Kitchen]())
	opts := proto.MarshalOptions{Deterministic: true}
	for seed := int64(0); seed < 8; seed++ {
		b, err := opts.Marshal(kitchenGen(seed).message(md, 0))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte{})
	f.Add([]byte(wb{}.i32(1, 7).str(2, "ok").packed(3, 1, 2).msg(5, wb{}.varint(1, 1))))
	f.Add([]byte(wb{}.msg(1, wb{}.varint(1, 1700000000).varint(2, 5)).msg(2, wb{}.varint(1, 5))))
	f.Add(nestTree(50))
	f.Add(nested(40, func(int) wb { return wb{}.varint(1, 200) }))
	f.Add(nested(40, func(int) wb { return wb{}.packed(1, 1, 2, 3) }))
	f.Add([]byte(wb{}.msg(1, wb{}.str(1, "k").msg(2, wb{}.packed(1, 1, 2, 3))).msg(2, wb{}.packed(1, 1, 2)).msg(3, wb{}.packed(1, 1)).msg(3, wb{}.packed(1, 2, 3)).msg(6, wb{}.packed(1, 1)).msg(6, wb{}.packed(1, 2, 3))))
	f.Add([]byte(wb{}.msg(1, wb{}.i32(1, 10)).msg(1, wb{}.i32(2, 3)).msg(2, wb{}.i32(2, 1)).msg(4, wb{}.i32(1, 2)).msg(4, wb{}.i32(2, 3))))
	f.Add([]byte(wb{}.bytes(1, nil).bytes(2, nil).packed(1, 1).msg(3, nil)))
	f.Add([]byte(wb{}.i32(1, 5).str(2, "bob").i32(3, 11).str(4, "t").i32(5, 2)))
	f.Add([]byte{0x12, 0xff, 0xff, 0xff, 0xff, 0x0f})
}

// FuzzDecode: whatever the bytes are, Decode does not panic and gives either a wire
// error or a value; a valid value can be written again.
func FuzzDecode(f *testing.F) {
	addSeeds(f)
	models := fuzzModels(f)
	f.Fuzz(func(t *testing.T, b []byte) {
		bd := startBounds(len(b))
		defer func() { bd.check(t) }()
		for _, m := range models {
			v := reflect.New(m.GoType()).Elem()
			errs, err := m.Decode(b, v)
			bd.decoded()
			if len(errs) > wire.MaxErrors {
				t.Fatalf("%v: %d errors, more than the limit", m.GoType(), len(errs))
			}
			if err != nil {
				if !wire.IsDecodeError(err) {
					t.Fatalf("%v: decode error of another type: %T %v", m.GoType(), err, err)
				}
				continue
			}
			for _, e := range errs {
				if e.Type == "" || e.Msg == "" || len(e.Loc) == 0 || e.Loc[0] != wire.LocPrefix {
					t.Fatalf("%v: malformed validation error %+v", m.GoType(), e)
				}
			}
			_ = m.Check(v, nil)
			if len(errs) > 0 {
				continue // the value of an invalid message may not have a text form (a zero Date in a map)
			}
			if _, err := m.Append(nil, v); err != nil {
				t.Fatalf("%v: a valid decoded value cannot be written: %v", m.GoType(), err)
			}
		}
	})
}

// FuzzRoundTrip: what Decode reads, Append writes, and reading that again and
// writing it gives the same bytes.
func FuzzRoundTrip(f *testing.F) {
	addSeeds(f)
	models := fuzzModels(f)
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, m := range models {
			v1 := reflect.New(m.GoType()).Elem()
			if errs, err := m.Decode(b, v1); err != nil || len(errs) > 0 {
				continue
			}
			b1, err := m.Append(nil, v1)
			if err != nil {
				t.Fatalf("%v: Append: %v", m.GoType(), err)
			}
			v2 := reflect.New(m.GoType()).Elem()
			if _, err := m.Decode(b1, v2); err != nil {
				t.Fatalf("%v: the codec's own output does not decode: %v\n% x", m.GoType(), err, b1)
			}
			b2, err := m.Append(nil, v2)
			if err != nil {
				t.Fatalf("%v: Append of the second round: %v", m.GoType(), err)
			}
			if !bytes.Equal(b1, b2) {
				t.Fatalf("%v: not stable\n first % x\nsecond % x", m.GoType(), b1, b2)
			}
		}
	})
}
