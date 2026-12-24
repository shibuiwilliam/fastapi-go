package wire_test

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"runtime/debug"
	"strconv"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/internal/racecheck"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Models of the hardening tests (the review of P11-04).

// Chain is a recursive message whose every level breaks the range of int8.
type Chain struct {
	V    int8   `pb:"1"`
	Next *Chain `pb:"2"`
}

// ChainChk breaks a constraint at every level.
type ChainChk struct {
	V    int32     `pb:"1" ge:"1"`
	Next *ChainChk `pb:"2"`
}

// ChainArr has an array that is too long at every level.
type ChainArr struct {
	A    [2]int32  `pb:"1"`
	Next *ChainArr `pb:"2"`
}

// Box has an array.
type Box struct {
	A [3]int32 `pb:"1"`
}

// Boxes has arrays inside the temporaries of the decoder: map values, union
// members and slice elements.
type Boxes struct {
	M map[string]Box             `pb:"1"`
	L []Box                      `pb:"2"`
	U *schema.Union2[Box, int32] `pb:"3|4"`
	P *Box                       `pb:"6"`
}

// MD has a default.
type MD struct {
	X int64 `pb:"1" default:"5"`
	Y int64 `pb:"2"`
}

// Mid is a message that has messages with defaults and arrays inside.
type Mid struct {
	E *MD `pb:"1"`
	B Box `pb:"2"`
}

// Merges has the singular message shapes that a message may occur twice in.
type Merges struct {
	E *MD                       `pb:"1"`
	S MD                        `pb:"2"`
	O schema.Opt[MD]            `pb:"3"`
	U *schema.Union2[MD, int32] `pb:"4|5"`
	L []MD                      `pb:"6"`
	M map[string]MD             `pb:"7"`
	P *Mid                      `pb:"8"`
}

// EmptyPacked has the optional lists and maps.
type EmptyPacked struct {
	P     *[]int32                      `pb:"1"`
	O     schema.Opt[[]int32]           `pb:"2"`
	PM    *map[string]int32             `pb:"3"`
	Plain []int32                       `pb:"4"`
	OS    schema.Opt[[]string]          `pb:"5"`
	OM    schema.Opt[map[string]string] `pb:"6"`
}

func hardEnv(t testing.TB) *env {
	types := []reflect.Type{
		reflect.TypeFor[Chain](), reflect.TypeFor[ChainChk](), reflect.TypeFor[ChainArr](), reflect.TypeFor[Boxes](),
		reflect.TypeFor[Merges](), reflect.TypeFor[EmptyPacked](), reflect.TypeFor[Narrow](), reflect.TypeFor[Strict](),
	}
	var methods []protogen.MethodDef
	for _, ty := range types {
		methods = append(methods, protogen.MethodDef{Name: ty.Name(), Out: ty})
	}
	return build(t, protogen.ServiceDef{FullName: "h.v1.Hard", Methods: methods})
}

// nested wraps inner in `depth` levels of field 2; level(i) returns the other
// fields of level i, counted from the innermost (0).
func nested(depth int, level func(i int) wb) []byte {
	var inner []byte
	for i := 0; i < depth; i++ {
		cur := level(i)
		if i > 0 {
			cur = cur.msg(2, inner)
		}
		inner = cur
	}
	return inner
}

// measure runs f and returns its time and the bytes it allocated.
func measure(f func()) (time.Duration, uint64) {
	runtime.GC()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	f()
	d := time.Since(start)
	runtime.ReadMemStats(&b)
	return d, b.TotalAlloc - a.TotalAlloc
}

func slack() time.Duration {
	if raceEnabled {
		return 4
	}
	return 1
}

// A request of a few tens of KB must not make thousands of errors with locations of
// thousands of elements (an O(depth^2) cost in time and memory).
func TestErrorFloodDeepChain(t *testing.T) {
	e := hardEnv(t)
	cases := []struct {
		name  string
		m     *wire.Message
		typ   reflect.Type
		level func(i int) wb
	}{
		{"conversion", model[Chain](e), reflect.TypeFor[Chain](), func(int) wb { return wb{}.varint(1, 200) }},
		{"constraint", model[ChainChk](e), reflect.TypeFor[ChainChk](), func(int) wb { return wb{}.i32(1, -1) }},
		{"array", model[ChainArr](e), reflect.TypeFor[ChainArr](), func(int) wb { return wb{}.packed(1, 1, 2, 3) }},
		{"deep only", model[Chain](e), reflect.TypeFor[Chain](), func(i int) wb {
			if i < wire.MaxDepth/2 {
				return wb{}.varint(1, 200)
			}
			return wb{}.varint(1, 1)
		}},
		{"extra", model[Strict](e), reflect.TypeFor[Strict](), func(int) wb { return wb{}.varint(99, 1) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := nested(wire.MaxDepth, c.level)
			var errs []schema.ErrorDetail
			var derr error
			d, alloc := measure(func() {
				errs, derr = c.m.Decode(data, reflect.New(c.typ).Elem())
			})
			if derr != nil {
				t.Fatalf("Decode: %v", derr)
			}
			if len(errs) == 0 || len(errs) > wire.MaxErrors {
				t.Errorf("%d errors, want between 1 and %d", len(errs), wire.MaxErrors)
			}
			total := 0
			for _, e := range errs {
				total += len(e.Loc)
			}
			if total > wire.MaxLocElements {
				t.Errorf("the locations have %d elements in all", total)
			}
			t.Logf("%d bytes -> %d errors in %v, %d MiB", len(data), len(errs), d, alloc>>20)
			if d > 3*time.Second*slack() {
				t.Errorf("took %v", d)
			}
			if alloc > 96<<20 {
				t.Errorf("allocated %d MiB for a request of %d KiB", alloc>>20, len(data)>>10)
			}
		})
	}
}

// 4 MiB of packed int8 values that all break the range: two million errors.
func TestErrorFloodPackedList(t *testing.T) {
	m := model[Narrow](hardEnv(t))
	packed := make([]byte, 0, 4<<20)
	for len(packed) < 4<<20-2 {
		packed = protowire.AppendVarint(packed, 200)
	}
	data := wb{}.bytes(6, packed)
	var errs []schema.ErrorDetail
	var derr error
	d, alloc := measure(func() {
		errs, derr = m.Decode(data, reflect.New(reflect.TypeFor[Narrow]()).Elem())
	})
	if derr != nil {
		t.Fatalf("Decode: %v", derr)
	}
	if len(errs) != wire.MaxErrors {
		t.Errorf("%d errors, want %d", len(errs), wire.MaxErrors)
	}
	for i, e := range errs {
		if e.Type != "less_than_equal" || len(e.Loc) != 3 || e.Loc[2] != i {
			t.Errorf("error %d = %+v", i, e)
			break
		}
	}
	t.Logf("%d bytes -> %d errors in %v, %d MiB", len(data), len(errs), d, alloc>>20)
	// The flood must cost about as much as a message of the same size with no
	// errors at all (the decoder reads the values but stops recording errors at the
	// limit). The comparison does not depend on the speed of the machine or on the
	// race detector; the absolute limit is only a backstop for a stuck decoder.
	ok := wb{}.bytes(6, bytes.Repeat([]byte{100}, len(packed)))
	base, _ := measure(func() {
		if _, err := m.Decode(ok, reflect.New(reflect.TypeFor[Narrow]()).Elem()); err != nil {
			t.Errorf("Decode (no errors): %v", err)
		}
	})
	t.Logf("the same size without errors: %v", base)
	if limit := 10*base + time.Second; d > limit {
		t.Errorf("took %v, but %v without errors (limit %v)", d, base, limit)
	}
	if d > racecheck.Scale(10*time.Second) {
		t.Errorf("took %v", d)
	}
	if alloc > 64<<20 {
		t.Errorf("allocated %d MiB", alloc>>20)
	}
}

// The errors are the first ones, and a message with fewer errors than the limit
// reports all of them.
func TestErrorLimitSemantics(t *testing.T) {
	m := model[Narrow](hardEnv(t))
	var packed []byte
	for i := 0; i < 10; i++ {
		packed = protowire.AppendVarint(packed, 200)
	}
	errs, err := m.Decode(wb{}.bytes(6, packed), reflect.New(reflect.TypeFor[Narrow]()).Elem())
	if err != nil || len(errs) != 10 {
		t.Fatalf("10 errors: %d %v", len(errs), err)
	}
	lim := m.WithLimits(wire.Limits{MaxErrors: 3})
	errs, err = lim.Decode(wb{}.bytes(6, packed), reflect.New(reflect.TypeFor[Narrow]()).Elem())
	if err != nil {
		t.Fatal(err)
	}
	wantErrs(t, errs, "less_than_equal@message.l.0", "less_than_equal@message.l.1", "less_than_equal@message.l.2")
	// the original is untouched
	errs, _ = m.Decode(wb{}.bytes(6, packed), reflect.New(reflect.TypeFor[Narrow]()).Elem())
	if len(errs) != 10 {
		t.Errorf("WithLimits changed the original: %d errors", len(errs))
	}
	// Check obeys the limit as well
	chk := model[ChainChk](hardEnv(t)).WithLimits(wire.Limits{MaxErrors: 2})
	root := &ChainChk{Next: &ChainChk{Next: &ChainChk{}}}
	if got := chk.Check(reflect.ValueOf(root), nil); len(got) != 2 {
		t.Errorf("Check gave %d errors, want 2", len(got))
	}
}

// An array inside a value that the decoder copies (a map value, a union member) or moves (a slice element) is counted by the position of its message,
// not by its address: a garbage collection in the middle must not make two arrays one.
func TestArraysInTemporaries(t *testing.T) {
	e := hardEnv(t)
	m := model[Boxes](e)
	old := debug.SetGCPercent(1)
	defer debug.SetGCPercent(old)
	box := wb{}.packed(1, 1, 2, 3)
	for round := 0; round < 6; round++ {
		var b wb
		for i := 0; i < 20000; i++ {
			b = b.msg(1, wb{}.str(1, "k"+strconv.Itoa(i)).msg(2, box))
			b = b.msg(2, box)
		}
		b = b.msg(3, box)
		got, errs := decodeAs[Boxes](t, m, b)
		wantErrs(t, errs)
		if len(got.M) != 20000 || len(got.L) != 20000 {
			t.Fatalf("round %d: %d map entries, %d elements", round, len(got.M), len(got.L))
		}
		runtime.GC()
	}
}

// A duplicate key replaces the value: its array starts again.
func TestArrayInReplacedMapValue(t *testing.T) {
	m := model[Boxes](hardEnv(t))
	ok := wb{}.packed(1, 1, 2, 3)
	b := wb{}.msg(1, wb{}.str(1, "k").msg(2, ok)).msg(1, wb{}.str(1, "k").msg(2, ok))
	got, errs := decodeAs[Boxes](t, m, b)
	wantErrs(t, errs)
	if got.M["k"].A != [3]int32{1, 2, 3} {
		t.Errorf("got %v", got.M)
	}
}

// A singular message that occurs twice is one message: its array grows.
func TestArrayMergedMessage(t *testing.T) {
	m := model[Boxes](hardEnv(t))
	b := wb{}.msg(6, wb{}.packed(1, 1, 2)).msg(6, wb{}.packed(1, 3))
	got, errs := decodeAs[Boxes](t, m, b)
	wantErrs(t, errs)
	if got.P == nil || got.P.A != [3]int32{1, 2, 3} {
		t.Errorf("got %+v", got.P)
	}
	_, errs = decodeAs[Boxes](t, m, wb{}.msg(6, wb{}.packed(1, 1, 2, 3)).msg(6, wb{}.packed(1, 4)))
	wantErrs(t, errs, "too_long@message.p.a")
}

// The same message member of a oneof, read twice, is merged (and so are its arrays).
func TestUnionArrayMerge(t *testing.T) {
	m := model[Boxes](hardEnv(t))
	got, errs := decodeAs[Boxes](t, m, wb{}.msg(3, wb{}.packed(1, 1, 2)).msg(3, wb{}.packed(1, 3)))
	wantErrs(t, errs)
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(*got.U)); i != 0 || v.Interface().(Box).A != [3]int32{1, 2, 3} {
		t.Errorf("held %d %v", i, v)
	}
	// another member in between starts again
	got, errs = decodeAs[Boxes](t, m, wb{}.msg(3, wb{}.packed(1, 9, 9, 9)).i32(4, 5).msg(3, wb{}.packed(1, 1, 2, 3)))
	wantErrs(t, errs)
	if i, v, _ := schema.UnionHeld(reflect.ValueOf(*got.U)); i != 0 || v.Interface().(Box).A != [3]int32{1, 2, 3} {
		t.Errorf("held %d %v", i, v)
	}
}

// The default of a field is applied once, when the target is new; a second
// occurrence of a message merges into it and does not apply the defaults again.
func TestMergeKeepsValuesAgainstDefaults(t *testing.T) {
	m := model[Merges](hardEnv(t))
	cases := []struct {
		name string
		in   wb
		get  func(*Merges) MD
	}{
		{"pointer", wb{}.msg(1, wb{}.i32(1, 10)).msg(1, wb{}.i32(2, 3)), func(v *Merges) MD { return *v.E }},
		{"value", wb{}.msg(2, wb{}.i32(1, 10)).msg(2, wb{}.i32(2, 3)), func(v *Merges) MD { return v.S }},
		{"opt", wb{}.msg(3, wb{}.i32(1, 10)).msg(3, wb{}.i32(2, 3)), func(v *Merges) MD { x, _ := v.O.Get(); return x }},
		{"union", wb{}.msg(4, wb{}.i32(1, 10)).msg(4, wb{}.i32(2, 3)), func(v *Merges) MD {
			_, x, _ := schema.UnionHeld(reflect.ValueOf(*v.U))
			return x.Interface().(MD)
		}},
		{"another field in between", wb{}.msg(1, wb{}.i32(1, 10)).i32(5, 1).msg(1, wb{}.i32(2, 3)), func(v *Merges) MD { return *v.E }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, errs := decodeAs[Merges](t, m, c.in)
			wantErrs(t, errs)
			if x := c.get(got); x != (MD{X: 10, Y: 3}) {
				t.Errorf("got %+v, want X=10 Y=3", x)
			}
		})
	}
	// the default still applies to a message that occurs once, and to each element
	got, errs := decodeAs[Merges](t, m, wb{}.msg(1, wb{}.i32(2, 3)).msg(2, wb{}.i32(2, 4)).msg(6, wb{}.i32(2, 1)).msg(6, nil).
		msg(7, wb{}.str(1, "a").msg(2, wb{}.i32(2, 7))).msg(7, wb{}.str(1, "b").msg(2, nil)))
	wantErrs(t, errs)
	if *got.E != (MD{X: 5, Y: 3}) || got.S != (MD{X: 5, Y: 4}) || got.L[0] != (MD{X: 5, Y: 1}) || got.L[1] != (MD{X: 5}) ||
		got.M["a"] != (MD{X: 5, Y: 7}) || got.M["b"] != (MD{X: 5}) {
		t.Errorf("got %+v %+v %+v %+v", got.E, got.S, got.L, got.M)
	}
	// the other order: the second occurrence gives the value the first left to the default
	got, _ = decodeAs[Merges](t, m, wb{}.msg(1, wb{}.i32(2, 3)).msg(1, wb{}.i32(1, 10)))
	if *got.E != (MD{X: 10, Y: 3}) {
		t.Errorf("E = %+v", got.E)
	}
	// an explicit zero is a value
	got, _ = decodeAs[Merges](t, m, wb{}.msg(1, wb{}.i32(1, 0)).msg(1, wb{}.i32(2, 3)))
	if *got.E != (MD{X: 0, Y: 3}) {
		t.Errorf("E = %+v", got.E)
	}
}

// The same, when the parent of the message occurs twice as well.
func TestMergeThroughMergedParent(t *testing.T) {
	m := model[Merges](hardEnv(t))
	b := wb{}.msg(8, wb{}.msg(1, wb{}.i32(1, 10)).msg(2, wb{}.packed(1, 1, 2))).
		msg(8, wb{}.msg(1, wb{}.i32(2, 3)).msg(2, wb{}.packed(1, 3)))
	got, errs := decodeAs[Merges](t, m, b)
	wantErrs(t, errs)
	if got.P == nil || *got.P.E != (MD{X: 10, Y: 3}) || got.P.B.A != [3]int32{1, 2, 3} {
		t.Errorf("got %+v %+v", got.P, got.P.E)
	}
	// each parent frame that does not mention the array leaves it missing only once
	_, errs = decodeAs[Merges](t, m, wb{}.msg(8, wb{}.msg(2, wb{}.packed(1, 1))).msg(8, wb{}.msg(1, nil)))
	wantErrs(t, errs, "missing@message.p.b.a.1", "missing@message.p.b.a.2")
}

// MergeIn is an input struct with a message that has defaults, and arrays.
type MergeIn struct {
	E     *MD      `pb:"1"`
	N     int32    `pb:"2" default:"3"`
	Box   Box      `pb:"3"`
	Arr   [2]int32 `pb:"4"`
	Token string   `metadata:"t"`
}

// MDStar is a pb:"*" input whose message has a default.
type MDStar struct {
	Body MD     `pb:"*"`
	Tok  string `metadata:"t"`
}

func TestInputMergeAndDefaults(t *testing.T) {
	e := build(t, protogen.ServiceDef{FullName: "mi.v1.M", Methods: []protogen.MethodDef{
		{Name: "M", In: reflect.TypeFor[MergeIn](), Out: reflect.TypeFor[Inner]()},
		{Name: "S", In: reflect.TypeFor[MDStar](), Out: reflect.TypeFor[Inner]()},
	}})
	m, err := e.comp.Input(reflect.TypeFor[MergeIn](), e.request("mi.v1.M", "M"))
	if err != nil {
		t.Fatal(err)
	}
	b := wb{}.msg(1, wb{}.i32(1, 10)).msg(1, wb{}.i32(2, 3)).msg(3, wb{}.packed(1, 1, 2)).msg(3, wb{}.packed(1, 3)).packed(4, 7, 8)
	got, errs := decodeAs[MergeIn](t, m, b)
	wantErrs(t, errs)
	if *got.E != (MD{X: 10, Y: 3}) || got.N != 3 || got.Box.A != [3]int32{1, 2, 3} || got.Arr != [2]int32{7, 8} {
		t.Errorf("got %+v", got)
	}
	_, errs = decodeAs[MergeIn](t, m, wb{}.packed(4, 1, 2, 3).msg(3, wb{}.packed(1, 1)))
	wantErrs(t, errs, "missing@message.box.a.1", "missing@message.box.a.2", "too_long@message.arr")
	got, errs = decodeAs[MergeIn](t, m, nil) // an array that is not sent at all is left as it is (no elements, no errors)
	wantErrs(t, errs)
	if got.N != 3 {
		t.Errorf("default: %+v", got)
	}

	sm, err := e.comp.Input(reflect.TypeFor[MDStar](), e.request("mi.v1.M", "S"))
	if err != nil {
		t.Fatal(err)
	}
	st, errs := decodeAs[MDStar](t, sm, wb{}.i32(2, 4))
	wantErrs(t, errs)
	if st.Body != (MD{X: 5, Y: 4}) {
		t.Errorf("body = %+v", st.Body)
	}
	st, _ = decodeAs[MDStar](t, sm, wb{}.i32(1, 10).i32(2, 4))
	if st.Body != (MD{X: 10, Y: 4}) {
		t.Errorf("body = %+v", st.Body)
	}
}

// An empty packed list does not make a list that is optional present.
func TestEmptyPackedStaysAbsent(t *testing.T) {
	m := model[EmptyPacked](hardEnv(t))
	got, errs := decodeAs[EmptyPacked](t, m, wb{}.bytes(1, nil).bytes(2, nil).bytes(4, nil))
	wantErrs(t, errs)
	if got.P != nil || got.O.IsSet() || got.Plain != nil {
		t.Errorf("an empty packed list was taken as present: %+v", got)
	}
	// with elements it is present, and an empty map entry is an entry
	got, errs = decodeAs[EmptyPacked](t, m, wb{}.packed(1, 1).packed(2, 2).msg(3, nil).str(5, "").bytes(1, nil))
	wantErrs(t, errs)
	if got.P == nil || len(*got.P) != 1 || !got.O.IsSet() || got.PM == nil || len(*got.PM) != 1 || !got.OS.IsSet() {
		t.Errorf("got %+v", got)
	}
}

// The limits are settable, and the original message keeps its own.
func TestLimitsAreConfigurable(t *testing.T) {
	e := hardEnv(t)
	tree := model[Chain](e)
	deep := nested(20, func(int) wb { return wb{}.varint(1, 1) })
	if _, err := tree.Decode(deep, reflect.New(reflect.TypeFor[Chain]()).Elem()); err != nil {
		t.Fatal(err)
	}
	shallow := tree.WithLimits(wire.Limits{MaxDepth: 10})
	if _, err := shallow.Decode(deep, reflect.New(reflect.TypeFor[Chain]()).Elem()); !wire.IsDecodeError(err) {
		t.Errorf("depth 20 with MaxDepth 10: %v", err)
	}
	// a small memory limit: 1000 elements of 12 bytes are over 1 KiB + 1 * 2 KB
	boxes := model[Boxes](e)
	var elems wb
	for i := 0; i < 1000; i++ {
		elems = elems.msg(2, nil)
	}
	if _, err := boxes.Decode(elems, reflect.New(reflect.TypeFor[Boxes]()).Elem()); err != nil {
		t.Fatal(err)
	}
	tiny := boxes.WithLimits(wire.Limits{MemoryFloor: 1 << 10, MaxExpansion: 1})
	if _, err := tiny.Decode(elems, reflect.New(reflect.TypeFor[Boxes]()).Elem()); !errors.Is(err, wire.ErrExpansion) {
		t.Errorf("err = %v, want ErrExpansion", err)
	}
	if d := wire.DefaultLimits(); d.MaxDepth != wire.MaxDepth || d.MemoryFloor != wire.MemoryFloor || d.MaxExpansion != wire.MaxExpansion || d.MaxErrors != wire.MaxErrors {
		t.Errorf("DefaultLimits = %+v", d)
	}
}
