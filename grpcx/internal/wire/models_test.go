package wire_test

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The models of the tests: the kitchen sink of docs/design/grpc.md section 9.5.

// Count is a named integer type.
type Count int

// Status is an integer enum.
type Status int32

// The members of Status.
const (
	StatusUnspecified Status = 0
	StatusActive      Status = 1
	StatusOnHold      Status = 2
)

// EnumValues implements schema.Enum.
func (Status) EnumValues() []any { return []any{StatusUnspecified, StatusActive, StatusOnHold} }

func (s Status) String() string {
	switch s {
	case StatusActive:
		return "active"
	case StatusOnHold:
		return "on-hold"
	}
	return "unspecified"
}

// Color is a string enum.
type Color string

// EnumValues implements schema.Enum.
func (Color) EnumValues() []any { return []any{Color("red"), Color("green")} }

// Base is embedded, untagged.
type Base struct {
	ID int64 `pb:"1"`
}

// Cat and Dog are members of a oneof.
type Cat struct {
	Name  string `pb:"1"`
	Lives int32  `pb:"2"`
}

// Dog is the second member.
type Dog struct {
	Name string `pb:"1"`
	Bark bool   `pb:"2"`
}

// Inner is a plain message.
type Inner struct {
	V int64 `pb:"1"`
}

// Page is generic.
type Page[T any] struct {
	Items []T   `pb:"1"`
	Total int64 `pb:"2"`
}

// Scalars has one field per scalar row.
type Scalars struct {
	B    bool    `pb:"1"`
	I    int     `pb:"2"`
	I8   int8    `pb:"3"`
	I16  int16   `pb:"4"`
	I32  int32   `pb:"5"`
	I64  int64   `pb:"6"`
	U    uint    `pb:"7"`
	U8   uint8   `pb:"8"`
	U16  uint16  `pb:"9"`
	U32  uint32  `pb:"10"`
	U64  uint64  `pb:"11"`
	F32  float32 `pb:"12"`
	F64  float64 `pb:"13"`
	S    string  `pb:"14"`
	Raw  []byte  `pb:"15"`
	Cnt  Count   `pb:"16"`
	Z32  int32   `pb:"17,zigzag"`
	Z64  int64   `pb:"18,zigzag"`
	ZI   int     `pb:"19,zigzag"`
	FS32 int32   `pb:"20,fixed"`
	FS64 int64   `pb:"21,fixed"`
	FU32 uint32  `pb:"22,fixed"`
	FU64 uint64  `pb:"23,fixed"`
	FU   uint8   `pb:"24,fixed"`
	Old  string  `pb:"25,name=legacy_name" deprecated:"true"`
	Doc  string  `pb:"26"`
}

// Presence has the presence rows.
type Presence struct {
	Plain     int64              `pb:"1"`
	Defaulted int64              `pb:"2" default:"5"`
	Ptr       *int64             `pb:"3"`
	O         schema.Opt[string] `pb:"4"`
	PtrW      *int64             `pb:"5,wrapper"`
	OptW      schema.Opt[bool]   `pb:"6,wrapper"`
	PtrEnum   *Status            `pb:"7"`
	PtrBytes  *[]byte            `pb:"8"`
	Sub       Inner              `pb:"9"`
	SubPtr    *Inner             `pb:"10"`
	SubOpt    schema.Opt[Inner]  `pb:"11"`
	WStr      *string            `pb:"12,wrapper"`
	WI32      *int32             `pb:"13,wrapper"`
	WU32      *uint32            `pb:"14,wrapper"`
	WU64      *uint64            `pb:"15,wrapper"`
	WF32      *float32           `pb:"16,wrapper"`
	WF64      *float64           `pb:"17,wrapper"`
	WBytes    *[]byte            `pb:"18,wrapper"`
	DefStr    string             `pb:"19" default:"x"`
}

// Containers has repeated, map, set and array fields.
type Containers struct {
	Strs     []string             `pb:"1"`
	Nums     []int32              `pb:"2"`
	Fixed    [3]float64           `pb:"3"`
	Set      schema.Set[string]   `pb:"4"`
	M        map[string]int64     `pb:"5"`
	MI       map[int32]Inner      `pb:"6"`
	MP       map[string]*Inner    `pb:"7"`
	MB       map[bool]string      `pb:"8"`
	MU       map[uint64]Status    `pb:"9"`
	Ptrs     []*Inner             `pb:"10"`
	Structs  []Inner              `pb:"11"`
	Enums    []Status             `pb:"12"`
	PtrSlice *[]string            `pb:"13"`
	OptSlice schema.Opt[[]string] `pb:"14"`
	PtrMap   *map[string]string   `pb:"15"`
	Bytes    [][]byte             `pb:"16"`
	Z        []int64              `pb:"17,zigzag"`
	Anon     []struct {
		A int32 `pb:"1"`
	} `pb:"18"`
	MA     map[string]any `pb:"19"`
	Page   Page[Inner]    `pb:"20"`
	Colors []Color        `pb:"21"`
}

// WellKnown has the well-known types and the text-like scalars.
type WellKnown struct {
	At     time.Time         `pb:"1"`
	AtPtr  *time.Time        `pb:"2"`
	Dur    time.Duration     `pb:"3"`
	DurPtr *time.Duration    `pb:"4"`
	Any    any               `pb:"5"`
	Raw    json.RawMessage   `pb:"6"`
	Obj    map[string]any    `pb:"7"`
	List   []any             `pb:"8"`
	UUID   schema.UUID       `pb:"9"`
	Email  schema.Email      `pb:"10"`
	URL    schema.HTTPURL    `pb:"11"`
	Addr   netip.Addr        `pb:"12"`
	Prefix netip.Prefix      `pb:"13"`
	U      url.URL           `pb:"14"`
	Date   schema.Date       `pb:"15"`
	TOD    schema.TimeOfDay  `pb:"16"`
	AnyURL schema.AnyURL     `pb:"17"`
	Color  Color             `pb:"18"`
	Raws   []json.RawMessage `pb:"19"`
}

// Unions has oneof fields.
type Unions struct {
	Tax   *float64                           `pb:"1"`
	Pet   schema.Union2[Cat, Dog]            `pb:"2|3"`
	Prims schema.Union3[bool, int64, string] `pb:"4|5|6"`
	Opt   *schema.Union2[Inner, Count]       `pb:"7|8"`
	Named schema.Union2[Page[Inner], Color]  `pb:"9|10,oneof=choice,name=pick"`
	Z     schema.Union2[int32, []byte]       `pb:"11|12,zigzag"`
	Maybe *string                            `pb:"13"`
}

// Kitchen reaches all of the above.
type Kitchen struct {
	_ struct{} `description:"Everything at once."`
	Base
	Scalars    Scalars    `pb:"2"`
	Presence   Presence   `pb:"3"`
	Containers Containers `pb:"4"`
	WellKnown  WellKnown  `pb:"5"`
	Unions     Unions     `pb:"6"`
	Status     Status     `pb:"7"`
	Nested     struct {
		X int32 `pb:"1"`
		Y struct {
			Z string `pb:"1"`
		} `pb:"2"`
	} `pb:"8"`
	Tree *Tree `pb:"9"`
}

// Tree refers to itself.
type Tree struct {
	Name     string  `pb:"1"`
	Children []*Tree `pb:"2"`
	Parent   *Tree   `pb:"3"`
}

// env is a built set of descriptors and a compiler.
type env struct {
	t    testing.TB
	res  *protogen.Result
	comp *wire.Compiler
}

func build(t testing.TB, defs ...protogen.ServiceDef) *env {
	t.Helper()
	res, err := protogen.Build(defs)
	if err != nil {
		t.Fatalf("protogen.Build: %v", err)
	}
	return &env{t: t, res: res, comp: wire.NewCompiler()}
}

func (e *env) desc(typ reflect.Type) protoreflect.MessageDescriptor {
	e.t.Helper()
	for _, f := range e.res.Files {
		if d := f.MessageOf(typ); d != nil {
			return d
		}
	}
	e.t.Fatalf("no message for %v", typ)
	return nil
}

// model compiles the codec of the message type T.
func model[T any](e *env) *wire.Message {
	e.t.Helper()
	typ := reflect.TypeFor[T]()
	m, err := e.comp.Model(typ, e.desc(typ))
	if err != nil {
		e.t.Fatalf("Compiler.Model(%v): %v", typ, err)
	}
	return m
}

// request returns the request message of the method name of the service svc.
func (e *env) request(svc, name string) protoreflect.MessageDescriptor {
	e.t.Helper()
	for _, f := range e.res.Files {
		for _, s := range f.Services {
			if s.FullName != svc {
				continue
			}
			for _, m := range s.Methods {
				if m.Name == name {
					return m.Request
				}
			}
		}
	}
	e.t.Fatalf("no method %s.%s", svc, name)
	return nil
}

func kitchenEnv(t testing.TB) *env {
	return build(t, protogen.ServiceDef{
		FullName: "kitchen.v1.KitchenService",
		Methods:  []protogen.MethodDef{{Name: "Get", Out: reflect.TypeFor[*Kitchen]()}},
	})
}

func newOf[T any]() (*T, reflect.Value) {
	p := new(T)
	return p, reflect.ValueOf(p).Elem()
}
