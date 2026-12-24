package wire_test

import (
	"errors"
	"fmt"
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

// wb builds wire bytes by hand.
type wb []byte

func (b wb) varint(num protowire.Number, v uint64) wb {
	return protowire.AppendVarint(protowire.AppendTag(b, num, protowire.VarintType), v)
}

func (b wb) i32(num protowire.Number, v int32) wb { return b.varint(num, uint64(int64(v))) }

func (b wb) fixed32(num protowire.Number, v uint32) wb {
	return protowire.AppendFixed32(protowire.AppendTag(b, num, protowire.Fixed32Type), v)
}

func (b wb) fixed64(num protowire.Number, v uint64) wb {
	return protowire.AppendFixed64(protowire.AppendTag(b, num, protowire.Fixed64Type), v)
}

func (b wb) bytes(num protowire.Number, v []byte) wb {
	return protowire.AppendBytes(protowire.AppendTag(b, num, protowire.BytesType), v)
}

func (b wb) str(num protowire.Number, v string) wb { return b.bytes(num, []byte(v)) }

func (b wb) msg(num protowire.Number, inner wb) wb { return b.bytes(num, inner) }

// packed writes a packed repeated varint field.
func (b wb) packed(num protowire.Number, vals ...int32) wb {
	var p []byte
	for _, v := range vals {
		p = protowire.AppendVarint(p, uint64(int64(v)))
	}
	return b.bytes(num, p)
}

// errKeys renders errors as "type@message.loc" for comparison.
func errKeys(errs []schema.ErrorDetail) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		parts := make([]string, len(e.Loc))
		for j, l := range e.Loc {
			parts[j] = fmt.Sprint(l)
		}
		out[i] = e.Type + "@" + strings.Join(parts, ".")
	}
	return out
}

func wantErrs(t *testing.T, errs []schema.ErrorDetail, want ...string) {
	t.Helper()
	got := errKeys(errs)
	if !reflect.DeepEqual(got, want) && (len(got) != 0 || len(want) != 0) {
		t.Errorf("errors = %v, want %v", got, want)
	}
}

// decodeAs decodes b into a new T.
func decodeAs[T any](t *testing.T, m *wire.Message, b []byte) (*T, []schema.ErrorDetail) {
	t.Helper()
	p, v := newOf[T]()
	errs, err := m.Decode(b, v)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return p, errs
}

// Small has one field of each shape the tests poke at.
type Small struct {
	A int32            `pb:"1"`
	B string           `pb:"2"`
	C []int32          `pb:"3"`
	D map[string]int32 `pb:"4"`
	E *Merge           `pb:"5"`
	F Status           `pb:"6"`
}

// Merge is a message whose two fields are set by different occurrences.
type Merge struct {
	X int64   `pb:"1"`
	Y int64   `pb:"2"`
	L []int32 `pb:"3"`
}

// Defaults has defaults.
type Defaults struct {
	N      int64              `pb:"1" default:"5"`
	S      string             `pb:"2" default:"hello"`
	O      schema.Opt[int]    `pb:"3" default:"3"`
	P      *int32             `pb:"4" default:"9"`
	NoDef  int64              `pb:"5"`
	Sub    Merge              `pb:"6" default:"{\"x\":4,\"y\":0,\"l\":[]}"`
	OptNil schema.Opt[string] `pb:"7"`
}

// Required has required members.
type Required struct {
	P  *int64                     `pb:"1" required:"true"`
	O  schema.Opt[string]         `pb:"2" required:"true"`
	M  *Merge                     `pb:"3" required:"true"`
	Q  *int64                     `pb:"4"`
	U  schema.Union2[Cat, Dog]    `pb:"5|6"`
	PU *schema.Union2[Lion, Wolf] `pb:"7|8" required:"true"`
}

// Lion and Wolf are more members of a oneof.
type Lion struct {
	Name  string `pb:"1"`
	Lives int32  `pb:"2"`
}

// Wolf is the second member.
type Wolf struct {
	Name string `pb:"1"`
	Howl bool   `pb:"2"`
}

// Narrow has integers that are narrower than their protobuf type.
type Narrow struct {
	I8  int8   `pb:"1"`
	I16 int16  `pb:"2"`
	U8  uint8  `pb:"3"`
	U16 uint16 `pb:"4"`
	P8  *int8  `pb:"5"`
	L   []int8 `pb:"6"`
	E8  Small8 `pb:"7"`
}

// Small8 is an enum that is narrower than int32.
type Small8 int8

// EnumValues implements schema.Enum.
func (Small8) EnumValues() []any { return []any{Small8(0), Small8(1)} }

// Texty has the text types.
type Texty struct {
	ID    schema.UUID             `pb:"1"`
	Mail  schema.Email            `pb:"2"`
	Day   schema.Date             `pb:"3"`
	Opt   schema.Opt[schema.UUID] `pb:"4"`
	Many  []schema.UUID           `pb:"5"`
	ByKey map[string]schema.Date  `pb:"6"`
}

// Times has Timestamp and Duration.
type Times struct {
	At  time.Time     `pb:"1"`
	Dur time.Duration `pb:"2"`
	P   *time.Time    `pb:"3"`
}

// Fixed has an array.
type Fixed struct {
	A [3]int32   `pb:"1"`
	P *[2]string `pb:"2"`
}

// Strict forbids unknown fields.
type Strict struct {
	_ struct{} `extra:"forbid"`
	A int32    `pb:"1"`
	N *Strict  `pb:"2"`
}

// Hooked has a Validate method.
type Hooked struct {
	Lo int32 `pb:"1"`
	Hi int32 `pb:"2"`
}

// Validate implements schema.Validator.
func (h Hooked) Validate() error {
	if h.Lo > h.Hi {
		return errors.New("lo must not exceed hi")
	}
	return nil
}

// Ordered has constraints, a list of hooked structs and its own hook, to see the
// order of the errors.
type Ordered struct {
	A     int32                   `pb:"1" ge:"0"`
	Items []Hooked                `pb:"2"`
	B     int32                   `pb:"3" ge:"0"`
	Name  string                  `pb:"4" min_length:"2" max_length:"4"`
	Tags  []string                `pb:"5" min_length:"1" items_min_length:"2"`
	Map   map[string]Hooked       `pb:"6"`
	Pet   schema.Union2[Cat, Dog] `pb:"7|8"`
	Sum   *Hooked                 `pb:"9"`
}

var orderedCalled bool

// Validate implements schema.Validator; it must run only when nothing inside failed.
func (o Ordered) Validate() error {
	orderedCalled = true
	return nil
}

func testEnv(t testing.TB) *env {
	types := []reflect.Type{
		reflect.TypeFor[Small](), reflect.TypeFor[Defaults](), reflect.TypeFor[Required](), reflect.TypeFor[Narrow](),
		reflect.TypeFor[Texty](), reflect.TypeFor[Times](), reflect.TypeFor[Fixed](), reflect.TypeFor[Strict](),
		reflect.TypeFor[Ordered](), reflect.TypeFor[Tree](),
	}
	var methods []protogen.MethodDef
	for _, ty := range types {
		methods = append(methods, protogen.MethodDef{Name: ty.Name(), Out: ty})
	}
	return build(t, protogen.ServiceDef{FullName: "t.v1.Test", Methods: methods})
}

func TestUnknownFieldsAndWireTypes(t *testing.T) {
	m := model[Small](testEnv(t))
	b := wb{}.varint(99, 5).fixed32(98, 1).bytes(97, []byte("x")).varint(1, 7).str(1, "wrong wire type").str(2, "ok")
	got, errs := decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	if got.A != 7 || got.B != "ok" {
		t.Errorf("got %+v", got)
	}
	// a group is skipped too
	g := protowire.AppendTag(nil, 50, protowire.StartGroupType)
	g = protowire.AppendVarint(protowire.AppendTag(g, 1, protowire.VarintType), 1)
	g = protowire.AppendTag(g, 50, protowire.EndGroupType)
	got, errs = decodeAs[Small](t, m, append(g, wb{}.varint(1, 3)...))
	wantErrs(t, errs)
	if got.A != 3 {
		t.Errorf("after a group: %+v", got)
	}
}

func TestLastWinsAndMerge(t *testing.T) {
	m := model[Small](testEnv(t))
	b := wb{}.i32(1, 1).i32(1, 2).
		msg(5, wb{}.varint(1, 10).packed(3, 1)).msg(5, wb{}.varint(2, 20).i32(3, 2).packed(3, 3, 4))
	got, errs := decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	if got.A != 2 {
		t.Errorf("A = %d, want the last value", got.A)
	}
	want := &Merge{X: 10, Y: 20, L: []int32{1, 2, 3, 4}}
	if !reflect.DeepEqual(got.E, want) {
		t.Errorf("E = %+v, want %+v (merged)", got.E, want)
	}
}

func TestPackedAndUnpackedMix(t *testing.T) {
	m := model[Small](testEnv(t))
	b := wb{}.i32(3, 1).packed(3, 2, 3, -4).i32(3, 5).packed(3)
	got, errs := decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	if !reflect.DeepEqual(got.C, []int32{1, 2, 3, -4, 5}) {
		t.Errorf("C = %v", got.C)
	}
}

func TestMapEntries(t *testing.T) {
	m := model[Small](testEnv(t))
	entry := func(k string, v int32) wb { return wb{}.str(1, k).i32(2, v) }
	b := wb{}.msg(4, entry("a", 1)).msg(4, entry("a", 2)).
		msg(4, wb{}.i32(2, 7).str(1, "b")). // value before key
		msg(4, wb{}.str(1, "nov")).         // value missing: the zero value
		msg(4, wb{}.i32(2, 9)).             // key missing: the zero key
		msg(4, wb{}.varint(9, 1).str(1, "c").i32(2, 3))
	got, errs := decodeAs[Small](t, m, b)
	wantErrs(t, errs)
	want := map[string]int32{"a": 2, "b": 7, "nov": 0, "": 9, "c": 3}
	if !reflect.DeepEqual(got.D, want) {
		t.Errorf("D = %v, want %v", got.D, want)
	}
}

func TestDefaults(t *testing.T) {
	m := model[Defaults](testEnv(t))
	got, errs := decodeAs[Defaults](t, m, nil)
	wantErrs(t, errs)
	if got.N != 5 || got.S != "hello" || got.P == nil || *got.P != 9 || got.NoDef != 0 || got.Sub.X != 4 {
		t.Errorf("defaults = %+v", got)
	}
	if st, _ := schema.OptStateOf(reflect.ValueOf(got.O)); st != schema.OptStateDefault {
		t.Errorf("Opt default: state %v", st)
	}
	if v, _ := got.O.Get(); v != 3 {
		t.Errorf("Opt default value %v", v)
	}
	if got.OptNil.IsSet() {
		t.Errorf("an Opt without default must stay unset")
	}
	// An explicit zero is a value, not an absence.
	b := wb{}.varint(1, 0).str(2, "").i32(4, 0).msg(6, nil)
	got, errs = decodeAs[Defaults](t, m, b)
	wantErrs(t, errs)
	if got.N != 0 || got.S != "" || got.P == nil || *got.P != 0 || got.Sub.X != 0 {
		t.Errorf("explicit zeros were replaced by defaults: %+v", got)
	}
	// What is written for the defaulted Opt: nothing (it is not set).
	out, err := m.Append(nil, reflect.ValueOf(&Defaults{}).Elem())
	if err != nil {
		t.Fatal(err)
	}
	_ = out
}

func TestRequiredAndUnion(t *testing.T) {
	m := model[Required](testEnv(t))
	_, errs := decodeAs[Required](t, m, nil)
	wantErrs(t, errs, "missing@message.p", "missing@message.o", "missing@message.m", "missing@message.u", "missing@message.pu")

	b := wb{}.i32(1, 0).str(2, "x").msg(3, nil).msg(5, wb{}.str(1, "tom")).msg(8, wb{}.str(1, "rex").varint(2, 1))
	got, errs := decodeAs[Required](t, m, b)
	wantErrs(t, errs)
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(got.U)); i != 0 || v.Interface().(Cat).Name != "tom" {
		t.Errorf("U = %d %v", i, v)
	}
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(*got.PU)); i != 1 || !v.Interface().(Wolf).Howl {
		t.Errorf("PU = %d %v", i, v)
	}
	// A later member replaces an earlier one; the same message member merges.
	b = wb{}.i32(1, 0).str(2, "x").msg(3, nil).msg(5, wb{}.str(1, "tom")).msg(6, wb{}.str(1, "rex")).
		msg(7, wb{}.str(1, "a").i32(2, 5)).msg(7, wb{}.i32(2, 6))
	got, errs = decodeAs[Required](t, m, b)
	wantErrs(t, errs)
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(got.U)); i != 1 || v.Interface().(Dog).Name != "rex" {
		t.Errorf("U after a later member = %d %v", i, v)
	}
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(*got.PU)); i != 0 || v.Interface().(Lion) != (Lion{Name: "a", Lives: 6}) {
		t.Errorf("PU merged = %d %v", i, v)
	}
}

func TestNarrowIntegers(t *testing.T) {
	m := model[Narrow](testEnv(t))
	b := wb{}.i32(1, 200).i32(2, -40000).varint(3, 300).varint(4, 70000).i32(5, 128).packed(6, 1, 500, -129).i32(7, 1)
	got, errs := decodeAs[Narrow](t, m, b)
	wantErrs(t, errs, "less_than_equal@message.i8", "greater_than_equal@message.i16", "less_than_equal@message.u8",
		"less_than_equal@message.u16", "less_than_equal@message.p8", "less_than_equal@message.l.1", "greater_than_equal@message.l.2")
	if errs[0].Ctx["le"] != int64(127) || errs[1].Ctx["ge"] != int64(-32768) || errs[2].Ctx["le"] != int64(255) {
		t.Errorf("ctx = %v %v %v", errs[0].Ctx, errs[1].Ctx, errs[2].Ctx)
	}
	if got.I8 != 0 || got.L[0] != 1 {
		t.Errorf("an invalid value is not stored; a valid element is: %+v", got)
	}
	// In range values are stored.
	b = wb{}.i32(1, -128).i32(2, 32767).varint(3, 255).varint(4, 65535)
	got, errs = decodeAs[Narrow](t, m, b)
	wantErrs(t, errs)
	if got.I8 != -128 || got.I16 != 32767 || got.U8 != 255 || got.U16 != 65535 {
		t.Errorf("got %+v", got)
	}
}

func TestEnumUnknownNumber(t *testing.T) {
	m := model[Small](testEnv(t))
	got, errs := decodeAs[Small](t, m, wb{}.i32(6, 7))
	wantErrs(t, errs, "enum@message.f")
	if got.F != 7 {
		t.Errorf("an unknown number is kept: %v", got.F)
	}
	if !strings.Contains(errs[0].Msg, "Input should be") {
		t.Errorf("msg = %q", errs[0].Msg)
	}
	// Narrow enum: a number that is not a member (it does not fit the Go type either).
	mn := model[Narrow](testEnv(t))
	_, errs = decodeAs[Narrow](t, mn, wb{}.i32(7, 1000))
	wantErrs(t, errs, "enum@message.e8")
	// a known one is fine, and a negative number never matches
	got, errs = decodeAs[Small](t, m, wb{}.i32(6, 2))
	wantErrs(t, errs)
	if got.F != StatusOnHold {
		t.Errorf("F = %v", got.F)
	}
	_, errs = decodeAs[Small](t, m, wb{}.i32(6, -5))
	wantErrs(t, errs, "enum@message.f")
}

func TestTextTypes(t *testing.T) {
	m := model[Texty](testEnv(t))
	good := "3f0c5f46-8b2b-4b8e-9a0c-1d5d6f0d9d11"
	b := wb{}.str(1, good).str(2, "a@example.com").str(3, "2024-02-29").str(4, good).str(5, good).str(5, good)
	got, errs := decodeAs[Texty](t, m, b)
	wantErrs(t, errs)
	if got.ID.String() != good || got.Day.String() != "2024-02-29" || !got.Opt.IsSet() || len(got.Many) != 2 {
		t.Errorf("got %+v", got)
	}
	b = wb{}.str(1, "nope").str(2, "not an email").str(3, "2024-13-45").str(4, "x").str(5, good).str(5, "y").
		msg(6, wb{}.str(1, "k").str(2, "bad"))
	_, errs = decodeAs[Texty](t, m, b)
	wantErrs(t, errs, "uuid_parsing@message.id", "value_error@message.mail", "date_from_datetime_parsing@message.day",
		"uuid_parsing@message.opt", "uuid_parsing@message.many.1", "date_from_datetime_parsing@message.by_key.k")
	for _, e := range errs {
		if e.Msg == "" {
			t.Errorf("an error has no message: %+v", e)
		}
	}
}

func TestTimestampAndDuration(t *testing.T) {
	m := model[Times](testEnv(t))
	ts := func(sec int64, nanos int32) wb { return wb{}.varint(1, uint64(sec)).i32(2, nanos) }
	b := wb{}.msg(1, ts(1700000000, 123456789)).msg(2, ts(-3, -500000000)).msg(3, ts(0, 0))
	got, errs := decodeAs[Times](t, m, b)
	wantErrs(t, errs)
	if !got.At.Equal(time.Unix(1700000000, 123456789)) || got.At.Location() != time.UTC {
		t.Errorf("At = %v (%v)", got.At, got.At.Location())
	}
	if got.Dur != -3500*time.Millisecond {
		t.Errorf("Dur = %v", got.Dur)
	}
	if got.P == nil || !got.P.Equal(time.Unix(0, 0)) {
		t.Errorf("P = %v", got.P)
	}
	cases := []struct {
		name string
		in   wb
		want string
	}{
		{"seconds too small", wb{}.msg(1, ts(-62135596801, 0)), "datetime_type@message.at"},
		{"seconds too large", wb{}.msg(1, ts(253402300800, 0)), "datetime_type@message.at"},
		{"nanos negative", wb{}.msg(1, ts(1, -1)), "datetime_type@message.at"},
		{"nanos too large", wb{}.msg(1, ts(1, 1000000000)), "datetime_type@message.at"},
		{"duration signs differ", wb{}.msg(2, ts(5, -1)), "time_delta_type@message.dur"},
		{"duration nanos too large", wb{}.msg(2, ts(5, 1000000000)), "time_delta_type@message.dur"},
		{"duration too long", wb{}.msg(2, ts(1<<40, 0)), "less_than_equal@message.dur"},
		{"duration too short", wb{}.msg(2, ts(-(1<<40), 0)), "greater_than_equal@message.dur"},
		{"pointer", wb{}.msg(3, ts(1<<50, 0)), "datetime_type@message.p"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, errs := decodeAs[Times](t, m, c.in)
			wantErrs(t, errs, c.want)
		})
	}
	// The limits of time.Duration are fine.
	_, errs = decodeAs[Times](t, m, wb{}.msg(2, ts(math.MaxInt64/int64(time.Second), 0)))
	wantErrs(t, errs)
}

func TestArrays(t *testing.T) {
	m := model[Fixed](testEnv(t))
	got, errs := decodeAs[Fixed](t, m, wb{}.packed(1, 1, 2, 3))
	wantErrs(t, errs)
	if got.A != [3]int32{1, 2, 3} || got.P != nil {
		t.Errorf("got %+v", got)
	}
	got, errs = decodeAs[Fixed](t, m, wb{}.packed(1, 1, 2, 3, 4).str(2, "a").str(2, "b"))
	wantErrs(t, errs, "too_long@message.a")
	if got.A != [3]int32{1, 2, 3} || got.P == nil || got.P[1] != "b" {
		t.Errorf("got %+v", got)
	}
	_, errs = decodeAs[Fixed](t, m, wb{}.packed(1, 1, 2).str(2, "a"))
	wantErrs(t, errs, "missing@message.a.2", "missing@message.p.1")
}

func TestExtraForbidden(t *testing.T) {
	m := model[Strict](testEnv(t))
	_, errs := decodeAs[Strict](t, m, wb{}.i32(1, 1).varint(99, 1).msg(2, wb{}.str(7, "x")))
	wantErrs(t, errs, "extra_forbidden@message.99", "extra_forbidden@message.n.7")
	// a known field with another wire type is a mismatch, not an extra
	_, errs = decodeAs[Strict](t, m, wb{}.str(1, "x"))
	wantErrs(t, errs)
}

func TestValidationOrder(t *testing.T) {
	m := model[Ordered](testEnv(t))
	ok := wb{}.i32(1, 1).msg(2, wb{}.i32(1, 1).i32(2, 2)).i32(3, 1).str(4, "abc").str(5, "xy")
	orderedCalled = false
	_, errs := decodeAs[Ordered](t, m, append(append(wb{}, ok...), wb{}.msg(7, wb{}.str(1, "c")).msg(9, wb{}.i32(1, 1).i32(2, 1))...))
	wantErrs(t, errs)
	if !orderedCalled {
		t.Errorf("the Validate method of the message did not run on a valid message")
	}

	bad := wb{}.i32(1, -1).
		msg(2, wb{}.i32(1, 1).i32(2, 2)).msg(2, wb{}.i32(1, 3).i32(2, 2)). // element 1 fails its hook
		i32(3, -2).str(4, "a").str(5, "x").str(5, "okay").
		msg(6, wb{}.str(1, "m2").msg(2, wb{}.i32(1, 9).i32(2, 1))).msg(6, wb{}.str(1, "m1").msg(2, wb{}.i32(1, 9).i32(2, 1))).
		msg(7, wb{}.str(1, "c")).msg(9, wb{}.i32(1, 5).i32(2, 1))
	orderedCalled = false
	_, errs = decodeAs[Ordered](t, m, bad)
	wantErrs(t, errs,
		"greater_than_equal@message.a",
		"value_error@message.items.1",
		"greater_than_equal@message.b",
		"string_too_short@message.name",
		"string_too_short@message.tags.0",                          // an element's constraint; the list's own are fine
		"value_error@message.map.m1", "value_error@message.map.m2", // by key
		"value_error@message.sum",
	)
	if orderedCalled {
		t.Errorf("Validate of the message ran although fields failed")
	}
	for _, e := range errs {
		if e.Type == "value_error" && !strings.Contains(e.Msg, "lo must not exceed hi") {
			t.Errorf("hook message = %q", e.Msg)
		}
	}
}

func TestListConstraints(t *testing.T) {
	m := model[Ordered](testEnv(t))
	// an empty list breaks min_length of the list
	_, errs := decodeAs[Ordered](t, m, wb{}.str(4, "abc"))
	wantErrs(t, errs, "too_short@message.tags", "missing@message.pet")
}

func TestCheckResponse(t *testing.T) {
	m := model[Ordered](testEnv(t))
	v := &Ordered{A: -1, Items: []Hooked{{1, 2}, {3, 2}}, B: 1, Name: "abc", Tags: []string{"ok"}}
	v.Pet = schema.Union2[Cat, Dog]{}
	errs := m.Check(reflect.ValueOf(v), schema.Loc{"response"})
	wantErrs(t, errs, "greater_than_equal@response.a", "value_error@response.items.1", "missing@response.pet")
	if errs[0].Loc[0] != "response" {
		t.Errorf("loc = %v", errs[0].Loc)
	}
}

func TestMessageHookRunsAfterFields(t *testing.T) {
	m := model[Ordered](testEnv(t))
	// all fields valid but the union is absent: missing, and no Validate call
	orderedCalled = false
	_, errs := decodeAs[Ordered](t, m, wb{}.str(4, "abc").str(5, "xx"))
	wantErrs(t, errs, "missing@message.pet")
	if orderedCalled {
		t.Errorf("Validate ran after a field error")
	}
}

func TestDeepAndRecursive(t *testing.T) {
	m := model[Tree](testEnv(t))
	b := wb{}.str(1, "root").msg(2, wb{}.str(1, "a").msg(2, wb{}.str(1, "a1"))).msg(2, wb{}.str(1, "b")).msg(3, wb{}.str(1, "up"))
	got, errs := decodeAs[Tree](t, m, b)
	wantErrs(t, errs)
	if got.Name != "root" || len(got.Children) != 2 || got.Children[0].Children[0].Name != "a1" || got.Parent.Name != "up" {
		t.Errorf("got %+v", got)
	}
	out, err := m.Append(nil, reflect.ValueOf(got))
	if err != nil {
		t.Fatal(err)
	}
	back, errs := decodeAs[Tree](t, m, out)
	wantErrs(t, errs)
	if !reflect.DeepEqual(back, got) {
		t.Errorf("round trip: %+v", back)
	}
}

// CatD and DogD are members of a tagged union: the discriminator field says which.
type CatD struct {
	Kind string `pb:"1" enum:"cat" discriminator:""`
	Name string `pb:"2"`
}

// DogD is the second member.
type DogD struct {
	Kind string `pb:"1" enum:"dog" discriminator:""`
	Bark bool   `pb:"2"`
}

// Pets has a tagged union.
type Pets struct {
	Pet schema.Union2[CatD, DogD] `pb:"1|2"`
}

func TestTaggedUnionLiteral(t *testing.T) {
	e := build(t, protogen.ServiceDef{FullName: "p.v1.P", Methods: []protogen.MethodDef{
		{Name: "Get", Out: reflect.TypeFor[Pets]()}, {Name: "Ping", Out: reflect.TypeFor[struct{}]()},
	}})
	m := model[Pets](e)
	got, errs := decodeAs[Pets](t, m, wb{}.msg(2, wb{}.str(1, "dog").varint(2, 1)))
	wantErrs(t, errs)
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(got.Pet)); i != 1 || !v.Interface().(DogD).Bark {
		t.Errorf("held %d %v", i, v)
	}
	_, errs = decodeAs[Pets](t, m, wb{}.msg(1, wb{}.str(1, "dog")))
	wantErrs(t, errs, "literal_error@message.pet.cat_d.kind")
}

func TestEmptyMessage(t *testing.T) {
	e := build(t, protogen.ServiceDef{FullName: "p.v1.P", Methods: []protogen.MethodDef{{Name: "Ping", Out: reflect.TypeFor[struct{}]()}}})
	var md = e.res.Files[0].Services[0].Methods[0].Response
	m, err := e.comp.Model(reflect.TypeFor[struct{}](), md)
	if err != nil {
		t.Fatal(err)
	}
	v := reflect.New(reflect.TypeFor[struct{}]()).Elem()
	errs, err := m.Decode(wb{}.varint(1, 1).str(2, "x"), v)
	if err != nil || len(errs) > 0 {
		t.Fatal(errs, err)
	}
	if b, err := m.Append(nil, v); err != nil || len(b) != 0 {
		t.Errorf("empty message = % x, %v", b, err)
	}
}
