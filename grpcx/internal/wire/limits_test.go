package wire_test

import (
	"reflect"
	"strconv"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
)

// More than 64 defaults: the "seen" bits spill into a second word.
func TestManyDefaults(t *testing.T) {
	const n = 70
	fields := make([]reflect.StructField, n)
	for i := range fields {
		fields[i] = reflect.StructField{
			Name: "F" + strconv.Itoa(i), Type: reflect.TypeFor[int32](),
			Tag: reflect.StructTag(`pb:"` + strconv.Itoa(i+1) + `" default:"` + strconv.Itoa(100+i) + `"`),
		}
	}
	typ := reflect.StructOf(fields)
	e := build(t, protogen.ServiceDef{FullName: "m.v1.M", Methods: []protogen.MethodDef{{Name: "Get", Out: typ}}})
	m, err := e.comp.Model(typ, e.desc(typ))
	if err != nil {
		t.Fatal(err)
	}
	b := wb{}.i32(3, 0).i32(66, 0).i32(70, 7)
	v := reflect.New(typ).Elem()
	errs, err := m.Decode(b, v)
	if err != nil || len(errs) > 0 {
		t.Fatal(errs, err)
	}
	for i := 0; i < n; i++ {
		want := int64(100 + i)
		switch i + 1 {
		case 3, 66:
			want = 0
		case 70:
			want = 7
		}
		if got := v.Field(i).Int(); got != want {
			t.Errorf("field %d = %d, want %d", i+1, got, want)
		}
	}
}

// The hot paths do not allocate more than the generated code does.
func TestAllocations(t *testing.T) {
	if raceEnabled {
		t.Skip("allocation counts are not stable under the race detector")
	}
	e, typ := benchCodecT(t)
	m, err := e.comp.Model(typ, e.desc(typ))
	if err != nil {
		t.Fatal(err)
	}
	data := benchBytes(t)
	var val Method
	v := reflect.ValueOf(&val).Elem()
	if _, err := m.Decode(data, v); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 0, 1024)
	enc := testing.AllocsPerRun(50, func() { buf, _ = m.Append(buf[:0], v) })
	if enc != 0 {
		t.Errorf("Append allocates %v times for a message of scalars, strings and a list; want 0", enc)
	}
	dec := testing.AllocsPerRun(50, func() {
		var x Method
		_, _ = m.Decode(data, reflect.ValueOf(&x).Elem())
	})
	if dec > 45 { // protoc generated code: 38 (BenchmarkCodec/Decode)
		t.Errorf("Decode allocates %v times; the generated code needs 38", dec)
	}
	if chk := testing.AllocsPerRun(50, func() { m.Check(v, nil) }); chk != 0 {
		t.Errorf("Check allocates %v times for a message with nothing to check; want 0", chk)
	}
}

// A Message is shared by all the requests: decoding and encoding with one from many
// goroutines is safe (run with -race).
func TestConcurrentUse(t *testing.T) {
	e := kitchenEnv(t)
	m := model[Kitchen](e)
	md := e.desc(reflect.TypeFor[Kitchen]())
	var datas [][]byte
	for seed := int64(0); seed < 8; seed++ {
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(kitchenGen(seed).message(md, 0))
		if err != nil {
			t.Fatal(err)
		}
		datas = append(datas, b)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Go(func() {
			for i := 0; i < 50; i++ {
				b := datas[(g+i)%len(datas)]
				v := reflect.New(reflect.TypeFor[Kitchen]()).Elem()
				if errs, err := m.Decode(b, v); err != nil || len(errs) > 0 {
					t.Error(errs, err)
					return
				}
				if _, err := m.Append(nil, v); err != nil {
					t.Error(err)
					return
				}
				m.Check(v, nil)
			}
		})
	}
	wg.Wait()
}
