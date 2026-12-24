package wire_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

func TestInvalidWire(t *testing.T) {
	e := testEnv(t)
	small := model[Small](e)
	texty := model[Texty](e)
	k := kitchenEnv(t)
	wk := model[WellKnown](k)

	long := make([]byte, 11)
	for i := range long {
		long[i] = 0xff
	}
	groupOpen := protowire.AppendTag(nil, 50, protowire.StartGroupType)
	groupEnd := protowire.AppendTag(nil, 5, protowire.EndGroupType)
	hugeLen := protowire.AppendVarint(protowire.AppendTag(nil, 2, protowire.BytesType), 1<<40)
	nearMax := protowire.AppendVarint(protowire.AppendTag(nil, 2, protowire.BytesType), 1<<63-1)

	cases := []struct {
		name string
		m    *wire.Message
		in   []byte
	}{
		{"truncated tag", small, []byte{0x80}},
		{"tag varint overflow", small, long},
		{"field number zero", small, []byte{0x00, 0x01}},
		{"truncated varint value", small, []byte{0x08, 0x80}},
		{"varint value overflow", small, append([]byte{0x08}, long...)},
		{"length beyond the data", small, []byte{0x12, 0x05, 'a'}},
		{"length with no data", small, []byte{0x12}},
		{"huge length", small, hugeLen},
		{"length near the maximum", small, nearMax},
		{"truncated fixed32 of an unknown field", small, append(protowire.AppendTag(nil, 98, protowire.Fixed32Type), 1, 2)},
		{"truncated fixed64 of an unknown field", small, append(protowire.AppendTag(nil, 98, protowire.Fixed64Type), 1, 2, 3)},
		{"invalid UTF-8 in a string", small, wb{}.bytes(2, []byte{0xff, 0xfe})},
		{"truncated UTF-8 in a string", small, wb{}.bytes(2, []byte{0xe6, 0x97})},
		{"invalid UTF-8 in a map key", small, wb{}.msg(4, wb{}.bytes(1, []byte{0xc0}).i32(2, 1))},
		{"truncated nested message", small, wb{}.bytes(5, []byte{0x08})},
		{"nested length beyond the entry", small, wb{}.msg(4, []byte{0x0a, 0x09, 'a'})},
		{"unmatched end group", small, groupEnd},
		{"group that never closes", small, groupOpen},
		{"packed element truncated", small, wb{}.bytes(3, []byte{0x80})},
		{"invalid UTF-8 in a text field", texty, wb{}.bytes(1, []byte{0xff})},
		{"invalid UTF-8 in a Value", wk, wb{}.msg(5, wb{}.bytes(3, []byte{0xff}))},
		{"truncated Timestamp", wk, wb{}.bytes(1, []byte{0x08, 0x80})},
		{"truncated Struct entry", wk, wb{}.msg(7, wb{}.bytes(1, []byte{0x0a, 0x05}))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := reflect.New(c.m.GoType()).Elem()
			errs, err := c.m.Decode(c.in, v)
			if err == nil {
				t.Fatalf("no error (validation errors: %v)", errs)
			}
			var we *wire.DecodeError
			if !errors.As(err, &we) || !wire.IsDecodeError(err) {
				t.Fatalf("err = %T %v, want a *DecodeError", err, err)
			}
			if !strings.HasPrefix(err.Error(), "proto: cannot parse invalid wire-format data") {
				t.Errorf("message = %q", err.Error())
			}
		})
	}
}

func nestTree(depth int) []byte {
	var inner []byte
	for i := 0; i < depth; i++ {
		inner = wb{}.msg(3, inner)
	}
	return inner
}

func TestNestingDepth(t *testing.T) {
	m := model[Tree](testEnv(t))
	ok := nestTree(wire.MaxDepth)
	if _, err := m.Decode(ok, reflect.New(reflect.TypeFor[Tree]()).Elem()); err != nil {
		t.Errorf("depth %d: %v", wire.MaxDepth, err)
	}
	tooDeep := nestTree(wire.MaxDepth + 1)
	_, err := m.Decode(tooDeep, reflect.New(reflect.TypeFor[Tree]()).Elem())
	if !wire.IsDecodeError(err) || !strings.Contains(err.Error(), "nesting depth") {
		t.Errorf("depth %d: err = %v", wire.MaxDepth+1, err)
	}
	// unknown groups are limited by protowire
	small := model[Small](testEnv(t))
	var g []byte
	for i := 0; i < wire.MaxDepth+2; i++ {
		g = protowire.AppendTag(g, 50, protowire.StartGroupType)
	}
	for i := 0; i < wire.MaxDepth+2; i++ {
		g = protowire.AppendTag(g, 50, protowire.EndGroupType)
	}
	if _, err := small.Decode(g, reflect.New(reflect.TypeFor[Small]()).Elem()); !wire.IsDecodeError(err) {
		t.Errorf("deep groups: err = %v", err)
	}
	// a Value that nests lists too deep
	wk := model[WellKnown](kitchenEnv(t))
	val := wb{}.varint(4, 1)
	for i := 0; i < wire.MaxDepth+5; i++ {
		val = wb{}.msg(6, wb{}.msg(1, val))
	}
	if _, err := wk.Decode(wb{}.msg(5, val), reflect.New(reflect.TypeFor[WellKnown]()).Elem()); !wire.IsDecodeError(err) {
		t.Errorf("deep Value: err = %v", err)
	}
	// Encoding a structure that is that deep fails too, instead of overflowing the stack.
	root := &Tree{}
	cur := root
	for i := 0; i < wire.MaxDepth+5; i++ {
		cur.Parent = &Tree{}
		cur = cur.Parent
	}
	if _, err := m.Append(nil, reflect.ValueOf(root)); err == nil {
		t.Errorf("a tree deeper than the limit was written")
	}
}

// A message of a few bytes per element must not make gigabytes of Go values.
func TestExpansionLimit(t *testing.T) {
	m := model[Containers](kitchenEnv(t))
	one := wb{}.msg(11, nil) // an empty Inner in `structs`: 2 bytes, 8 bytes of memory
	var b []byte
	for i := 0; i < 1000; i++ {
		b = append(b, one...)
	}
	if _, err := m.Decode(b, reflect.New(reflect.TypeFor[Containers]()).Elem()); err != nil {
		t.Errorf("a modest message: %v", err)
	}
	// Ptrs (`[]*Inner`) cost a pointer and an Inner each.
	big := wb{}.msg(10, nil)
	b = b[:0]
	for i := 0; i < 1<<20; i++ { // 2 MiB of input for 16 MiB of values: under the floor plus factor
		b = append(b, big...)
	}
	if _, err := m.Decode(b, reflect.New(reflect.TypeFor[Containers]()).Elem()); err != nil {
		t.Errorf("2 MiB of empty pointers: %v", err)
	}
	// Containers is 600 bytes or so: 100000 empty Containers in a Kitchen-like list expands too much.
	tm := model[Page[Containers]](build(t, protogen.ServiceDef{FullName: "p.v1.P", Methods: []protogen.MethodDef{{Name: "G", Out: reflect.TypeFor[Page[Containers]]()}}}))
	elem := wb{}.msg(1, nil)
	b = b[:0]
	for i := 0; i < 400000; i++ { // 800 KB of input
		b = append(b, elem...)
	}
	_, err := tm.Decode(b, reflect.New(reflect.TypeFor[Page[Containers]]()).Elem())
	if !errors.Is(err, wire.ErrExpansion) {
		t.Errorf("err = %v, want ErrExpansion", err)
	}
}

// ---------------------------------------------------------------------------
// input structs

// Common is embedded without a tag: its fields are fields of the In.
type Common struct {
	Tag string `pb:"4"`
}

// GetIn mixes the sources.
type GetIn struct {
	Common
	ItemID int64           `path:"item_id" pb:"1" ge:"1"`
	Token  string          `metadata:"x-token"`
	Name   string          `pb:"2" default:"anon"`
	Limit  *int32          `pb:"3" le:"10"`
	Skip   string          `query:"skip" pb:"-"`
	Opt    schema.Opt[int] `pb:"5" default:"7"`
}

// Body is the message of a pb:"*" input.
type Body struct {
	Name string `pb:"1" min_length:"2"`
	N    int32  `pb:"2"`
	Sub  *Inner `pb:"3"`
}

// StarIn makes Body the request.
type StarIn struct {
	Body  Body   `pb:"*"`
	Token string `metadata:"t"`
}

// StarPtrIn is the same through a pointer.
type StarPtrIn struct {
	Body *Body `pb:"*"`
}

func inputEnv(t testing.TB) *env {
	return build(t, protogen.ServiceDef{FullName: "in.v1.In", Methods: []protogen.MethodDef{
		{Name: "Get", In: reflect.TypeFor[GetIn](), Out: reflect.TypeFor[Inner]()},
		{Name: "Star", In: reflect.TypeFor[StarIn](), Out: reflect.TypeFor[Inner]()},
		{Name: "StarPtr", In: reflect.TypeFor[StarPtrIn](), Out: reflect.TypeFor[Inner]()},
	}})
}

func TestInputStruct(t *testing.T) {
	e := inputEnv(t)
	m, err := e.comp.Input(reflect.TypeFor[GetIn](), e.request("in.v1.In", "Get"))
	if err != nil {
		t.Fatal(err)
	}
	if m.GoType() != reflect.TypeFor[GetIn]() {
		t.Errorf("GoType = %v", m.GoType())
	}
	// defaults (also through the embedded struct's neighbours) and the constraint on ItemID
	got, errs := decodeAs[GetIn](t, m, wb{}.str(4, "t"))
	wantErrs(t, errs, "greater_than_equal@message.item_id")
	if got.Name != "anon" || got.Tag != "t" || got.Limit != nil || got.Token != "" {
		t.Errorf("got %+v", got)
	}
	if v, _ := got.Opt.Get(); v != 7 {
		t.Errorf("Opt default = %v", v)
	}
	got, errs = decodeAs[GetIn](t, m, wb{}.i32(1, 5).str(2, "bob").i32(3, 11).i32(5, 2))
	wantErrs(t, errs, "less_than_equal@message.limit")
	if got.ItemID != 5 || got.Name != "bob" || !got.Opt.IsSet() {
		t.Errorf("got %+v", got)
	}
	// encoding reads the same fields
	b, err := m.Append(nil, reflect.ValueOf(&GetIn{ItemID: 9, Name: "n", Common: Common{Tag: "x"}, Token: "ignored"}))
	if err != nil {
		t.Fatal(err)
	}
	want := wb{}.varint(1, 9).str(2, "n").str(4, "x")
	if string(b) != string(want) {
		t.Errorf("got % x, want % x", b, []byte(want))
	}
}

func TestInputStar(t *testing.T) {
	e := inputEnv(t)
	type starCase struct {
		name string
		in   reflect.Type
		m    string
	}
	cases := []starCase{{"value", reflect.TypeFor[StarIn](), "Star"}, {"pointer", reflect.TypeFor[StarPtrIn](), "StarPtr"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := e.comp.Input(c.in, e.request("in.v1.In", c.m))
			if err != nil {
				t.Fatal(err)
			}
			if m.GoType() != c.in {
				t.Errorf("GoType = %v", m.GoType())
			}
			v := reflect.New(c.in).Elem()
			errs, err := m.Decode(wb{}.str(1, "x").i32(2, 4).msg(3, wb{}.i32(1, 8)), v)
			if err != nil {
				t.Fatal(err)
			}
			wantErrs(t, errs, "string_too_short@message.name")
			var body Body
			switch in := v.Addr().Interface().(type) {
			case *StarIn:
				body = in.Body
			case *StarPtrIn:
				body = *in.Body
			}
			if body.N != 4 || body.Sub == nil || body.Sub.V != 8 {
				t.Errorf("body = %+v", body)
			}
			out, err := m.Append(nil, v)
			if err != nil {
				t.Fatal(err)
			}
			want := wb{}.str(1, "x").i32(2, 4).msg(3, wb{}.i32(1, 8))
			if string(out) != string(want) {
				t.Errorf("got % x, want % x", out, []byte(want))
			}
		})
	}
}

func TestCompileMismatch(t *testing.T) {
	// a descriptor of another message: the numbers do not exist
	e := testEnv(t)
	if _, err := e.comp.Model(reflect.TypeFor[Narrow](), e.desc(reflect.TypeFor[Fixed]())); err == nil {
		t.Errorf("compiled a struct against the descriptor of another message")
	}
	if _, err := wire.NewCompiler().Input(reflect.TypeFor[int](), e.desc(reflect.TypeFor[Fixed]())); err == nil {
		t.Errorf("compiled a non-struct input")
	}
}
