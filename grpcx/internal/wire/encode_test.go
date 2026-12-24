package wire_test

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

func appendOf[T any](t *testing.T, m *wire.Message, v T) []byte {
	t.Helper()
	b, err := m.Append(nil, reflect.ValueOf(&v).Elem())
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	return b
}

func TestEncodeGoldens(t *testing.T) {
	e := testEnv(t)
	small := model[Small](e)
	cases := []struct {
		name string
		v    Small
		want wb
	}{
		{"zero", Small{}, nil},
		{"varint", Small{A: 150}, wb{}.varint(1, 150)},
		{"negative int32 is ten bytes", Small{A: -1}, wb{}.varint(1, math.MaxUint64)},
		{"string", Small{B: "hi"}, wb{}.str(2, "hi")},
		{"packed", Small{C: []int32{1, 2, 3}}, wb{}.bytes(3, []byte{1, 2, 3})},
		{"packed negative", Small{C: []int32{-1}}, wb{}.bytes(3, protowire.AppendVarint(nil, math.MaxUint64))},
		{"map is sorted by key", Small{D: map[string]int32{"b": 2, "a": 1}},
			wb{}.msg(4, wb{}.str(1, "a").varint(2, 1)).msg(4, wb{}.str(1, "b").varint(2, 2))},
		{"map zero value is written", Small{D: map[string]int32{"": 0}}, wb{}.msg(4, wb{}.str(1, "").varint(2, 0))},
		{"empty pointer message", Small{E: &Merge{}}, wb{}.msg(5, nil)},
		{"merge fields", Small{E: &Merge{X: 1, L: []int32{7}}}, wb{}.msg(5, wb{}.varint(1, 1).bytes(3, []byte{7}))},
		{"enum", Small{F: StatusActive}, wb{}.varint(6, 1)},
		{"fields come in number order", Small{F: StatusActive, A: 1, B: "x", C: []int32{4}},
			wb{}.varint(1, 1).str(2, "x").bytes(3, []byte{4}).varint(6, 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := appendOf(t, small, c.v)
			if !bytes.Equal(got, c.want) {
				t.Errorf("got % x, want % x", got, []byte(c.want))
			}
		})
	}
}

func TestEncodeScalarKinds(t *testing.T) {
	m := model[Scalars](kitchenEnv(t))
	v := Scalars{
		B: true, I: -2, I8: -3, U: 4, F32: 1.5, F64: -2.5, S: "é", Raw: []byte{1, 2}, Cnt: 7,
		Z32: -1, Z64: 1, ZI: -64, FS32: -2, FS64: -3, FU32: 5, FU64: 6, FU: 7, Old: "o",
	}
	want := wb{}.varint(1, 1).varint(2, uint64(math.MaxUint64-1)).varint(3, uint64(math.MaxUint64-2)).varint(7, 4).
		fixed32(12, math.Float32bits(1.5)).fixed64(13, math.Float64bits(-2.5)).str(14, "é").bytes(15, []byte{1, 2}).varint(16, 7).
		varint(17, 1).varint(18, 2).varint(19, 127).fixed32(20, 0xfffffffe).fixed64(21, 0xfffffffffffffffd).
		fixed32(22, 5).fixed64(23, 6).fixed32(24, 7).str(25, "o")
	got := appendOf(t, m, v)
	if !bytes.Equal(got, want) {
		t.Errorf("got  % x\nwant % x", got, []byte(want))
	}
	// and back
	back, errs := decodeAs[Scalars](t, m, got)
	wantErrs(t, errs)
	if !reflect.DeepEqual(*back, v) {
		t.Errorf("back = %+v", *back)
	}
}

func TestEncodePresence(t *testing.T) {
	m := model[Presence](kitchenEnv(t))
	// The zero value: Defaulted and DefStr are optional (written even when zero), Sub is a message
	// (always written); the plain Plain and the absent pointers are not.
	got := appendOf(t, m, Presence{})
	want := wb{}.varint(2, 0).msg(9, nil).str(19, "")
	if !bytes.Equal(got, want) {
		t.Errorf("zero: got % x, want % x", got, []byte(want))
	}
	zero64, zeroStr := int64(0), ""
	o, ow, so := schema.Some(""), schema.Some(false), schema.Some(Inner{})
	v := Presence{Ptr: &zero64, O: o, PtrW: &zero64, OptW: ow, WStr: &zeroStr, SubPtr: &Inner{}, SubOpt: so}
	got = appendOf(t, m, v)
	want = wb{}.varint(2, 0).varint(3, 0).str(4, "").msg(5, nil).msg(6, nil).msg(9, nil).msg(10, nil).msg(11, nil).msg(12, nil).str(19, "")
	if !bytes.Equal(got, want) {
		t.Errorf("zeros that are present: got % x, want % x", got, []byte(want))
	}
}

func TestEncodeOptStates(t *testing.T) {
	m := model[Defaults](testEnv(t))
	// decoding an empty message gives the defaults; the defaulted Opt holds its default, which is written
	d, errs := decodeAs[Defaults](t, m, nil)
	wantErrs(t, errs)
	got := appendOf(t, m, *d)
	want := wb{}.varint(1, 5).str(2, "hello").varint(3, 3).varint(4, 9).msg(6, wb{}.varint(1, 4))
	if !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, []byte(want))
	}
	got = appendOf(t, m, Defaults{O: schema.Null[int]()})
	if bytes.Contains(got, []byte{0x1a}) { // field 3
		t.Errorf("a null Opt was written: % x", got)
	}
}

func TestEncodeUnion(t *testing.T) {
	m := model[Required](testEnv(t))
	var v Required
	v.U.Set2(Wolf2{Name: "w"}.dog())
	got := appendOf(t, m, v)
	want := wb{}.msg(6, wb{}.str(1, "w"))
	if !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, []byte(want))
	}
	var pu schema.Union2[Lion, Wolf]
	pu.Set1(Lion{})
	v = Required{PU: &pu}
	got = appendOf(t, m, v)
	if !bytes.Equal(got, wb{}.msg(7, nil)) {
		t.Errorf("an empty member is still written: % x", got)
	}
}

// Wolf2 builds a Dog for the union test.
type Wolf2 struct{ Name string }

func (w Wolf2) dog() Dog { return Dog{Name: w.Name} }

func TestEncodeWellKnown(t *testing.T) {
	m := model[Times](testEnv(t))
	at := time.Unix(1700000000, 5).UTC()
	d := -3500 * time.Millisecond
	got := appendOf(t, m, Times{At: at, Dur: d})
	want := wb{}.msg(1, wb{}.varint(1, 1700000000).varint(2, 5)).msg(2, wb{}.varint(1, uint64(math.MaxUint64-2)).varint(2, uint64(math.MaxUint64-499999999)))
	if !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, []byte(want))
	}
	// a naive datetime is sent as its wall clock in UTC
	naive := time.Date(2024, 1, 2, 3, 4, 5, 0, schema.NaiveLocation)
	got = appendOf(t, m, Times{At: naive})
	back, errs := decodeAs[Times](t, m, got)
	wantErrs(t, errs)
	if !back.At.Equal(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("naive time = %v", back.At)
	}
	// out of range
	if _, err := m.Append(nil, reflect.ValueOf(Times{At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)})); err == nil {
		t.Errorf("year 10000 was written as a Timestamp")
	} else {
		var ee *wire.EncodeError
		if !errorsAs(err, &ee) {
			t.Errorf("err = %T %v", err, err)
		}
	}
}

func errorsAs(err error, target **wire.EncodeError) bool {
	e, ok := err.(*wire.EncodeError)
	if ok {
		*target = e
	}
	return ok
}

func TestEncodeValueTypes(t *testing.T) {
	m := model[WellKnown](kitchenEnv(t))
	v := WellKnown{
		Color: "red",
		Any:   map[string]any{"a": []any{1, "x", true, nil, 2.5}, "b": struct{ N int }{3}},
		Raw:   json.RawMessage(`{"k":[1,2,{"z":null}]}`),
		Obj:   map[string]any{"n": int64(7)},
		List:  []any{"s", float32(1.5), uint8(2)},
	}
	b := appendOf(t, m, v)
	back, errs := decodeAs[WellKnown](t, m, b)
	wantErrs(t, errs)
	wantAny := map[string]any{"a": []any{1.0, "x", true, nil, 2.5}, "b": map[string]any{"N": 3.0}}
	if !reflect.DeepEqual(back.Any, wantAny) {
		t.Errorf("Any = %#v", back.Any)
	}
	if string(back.Raw) != `{"k":[1,2,{"z":null}]}` {
		t.Errorf("Raw = %s", back.Raw)
	}
	if !reflect.DeepEqual(back.Obj, map[string]any{"n": 7.0}) || !reflect.DeepEqual(back.List, []any{"s", 1.5, 2.0}) {
		t.Errorf("Obj = %#v, List = %#v", back.Obj, back.List)
	}
	// invalid raw JSON is an encode error
	if _, err := m.Append(nil, reflect.ValueOf(WellKnown{Raw: json.RawMessage(`{`)})); err == nil {
		t.Errorf("invalid json.RawMessage was written")
	}
}

func TestEncodeErrors(t *testing.T) {
	e := testEnv(t)
	cont := model[Containers](kitchenEnv(t))
	cases := []struct {
		name string
		do   func() error
		want string
	}{
		{"invalid UTF-8", func() error {
			_, err := model[Small](e).Append(nil, reflect.ValueOf(Small{B: "\xff"}))
			return err
		}, "UTF-8"},
		{"nil pointer element", func() error {
			_, err := cont.Append(nil, reflect.ValueOf(Containers{Ptrs: []*Inner{nil}}))
			return err
		}, "nil element"},
		{"nil map value", func() error {
			_, err := cont.Append(nil, reflect.ValueOf(Containers{MP: map[string]*Inner{"a": nil}}))
			return err
		}, "nil element"},
		{"nil message", func() error {
			var p *Small
			_, err := model[Small](e).Append(nil, reflect.ValueOf(p))
			return err
		}, "nil"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.do()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestEncodeCycleIsAnError(t *testing.T) {
	m := model[Tree](testEnv(t))
	a := &Tree{Name: "a"}
	a.Parent = a
	if _, err := m.Append(nil, reflect.ValueOf(a)); err == nil || !strings.Contains(err.Error(), "deeper") {
		t.Errorf("a cycle: err = %v", err)
	}
}

func TestEncodeDeterministic(t *testing.T) {
	m := model[Containers](kitchenEnv(t))
	v := Containers{
		M:   map[string]int64{"z": 1, "y": 2, "x": 3, "w": 4, "v": 5},
		MU:  map[uint64]Status{9: 1, 1: 2, 5: 0},
		MB:  map[bool]string{true: "t", false: "f"},
		Set: schema.NewSet("c", "a", "b"),
	}
	first := appendOf(t, m, v)
	for i := 0; i < 20; i++ {
		if got := appendOf(t, m, v); !bytes.Equal(got, first) {
			t.Fatalf("output changed between runs")
		}
	}
}

func TestPackedLongList(t *testing.T) {
	// A packed list of 200 bytes needs a two byte length: the value is moved.
	m := model[Small](testEnv(t))
	var c []int32
	for i := 0; i < 200; i++ {
		c = append(c, int32(i%100))
	}
	b := appendOf(t, m, Small{C: c})
	got, errs := decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	if !reflect.DeepEqual(got.C, c) {
		t.Errorf("round trip of a long packed list failed")
	}
	// a long nested message too
	big := Merge{L: c}
	b = appendOf(t, m, Small{E: &big})
	got, errs = decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	if !reflect.DeepEqual(got.E.L, c) {
		t.Errorf("round trip of a long nested message failed")
	}
	_ = protogen.Tag{}
}
