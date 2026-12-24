package protogen

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Types that must not make a descriptor. Every one is the response of a unary
// method; the error has to say what is wrong and where.

type eMissing struct {
	A int64 `pb:"1"`
	B int64 `json:"b"`
}
type eMissingEmbedded struct {
	eMissingInner
}
type eMissingInner struct {
	C int64
}
type eDupNumber struct {
	A int64 `pb:"1"`
	B int64 `pb:"1"`
}
type eDupName struct {
	A int64 `pb:"1,name=x"`
	B int64 `pb:"2,name=x"`
}
type eDupNameDerived struct {
	A int64 `pb:"1,name=b"`
	B int64 `pb:"2"`
}
type eZigzagString struct {
	A string `pb:"1,zigzag"`
}
type eZigzagUint struct {
	A uint32 `pb:"1,zigzag"`
}
type eFixedFloat struct {
	A float64 `pb:"1,fixed"`
}
type eZigzagFixed struct {
	A int64 `pb:"1,zigzag,fixed"`
}
type eWrapperPlain struct {
	A int64 `pb:"1,wrapper"`
}
type eWrapperTime struct {
	A *time.Time `pb:"1,wrapper"`
}
type eWrapperSint struct {
	A *int64 `pb:"1,zigzag,wrapper"`
}
type eDefaultRepeated struct {
	A []string `pb:"1" default:"[]"`
}
type eDefaultMap struct {
	A map[string]string `pb:"1" default:"{}"`
}
type ePtrElems struct {
	A []*int64 `pb:"1"`
}
type eOptElems struct {
	A []schema.Opt[string] `pb:"1"`
}
type eMapOfSlice struct {
	A map[string][]string `pb:"1"`
}
type eMapOfMap struct {
	A map[string]map[string]string `pb:"1"`
}
type eMapFloatKey struct {
	A map[float64]string `pb:"1"`
}
type eMapBytesKey struct {
	A map[string]*int64 `pb:"1"`
}
type eSliceOfSlice struct {
	A [][]string `pb:"1"`
}
type eArrayOfArray struct {
	A [2][2]string `pb:"1"`
}
type eComplex struct {
	A complex128 `pb:"1"`
}
type eChan struct {
	A chan int `pb:"1"`
}
type eFunc struct {
	A func() `pb:"1"`
}
type eIface struct {
	A error `pb:"1"`
}
type eUintptr struct {
	A uintptr `pb:"1"`
}

// NoZero has no member with the value 0.
type NoZero int

// EnumValues implements schema.Enum.
func (NoZero) EnumValues() []any { return []any{NoZero(1), NoZero(2)} }

// BigEnum has a member that does not fit in int32.
type BigEnum int64

// EnumValues implements schema.Enum.
func (BigEnum) EnumValues() []any { return []any{BigEnum(0), BigEnum(1 << 40)} }

// FloatEnum is an enum of floats.
type FloatEnum float64

// EnumValues implements schema.Enum.
func (FloatEnum) EnumValues() []any { return []any{FloatEnum(0), FloatEnum(1.5)} }

type eNoZero struct {
	A NoZero `pb:"1"`
}
type eBigEnum struct {
	A BigEnum `pb:"1"`
}
type eFloatEnum struct {
	A FloatEnum `pb:"1"`
}
type eEnumZigzag struct {
	A Status `pb:"1,zigzag"`
}
type eUnionCount struct {
	A schema.Union2[Cat, Dog] `pb:"1"`
}
type eUnionTooMany struct {
	A schema.Union2[Cat, Dog] `pb:"1|2|3"`
}
type eUnionRepeated struct {
	A schema.Union2[Cat, []string] `pb:"1|2"`
}
type eUnionMap struct {
	A schema.Union2[Cat, map[string]string] `pb:"1|2"`
}
type eUnionAny struct {
	A schema.Union2[Cat, any] `pb:"1|2"`
}
type eUnionClash struct {
	A schema.Union2[Cat, Dog] `pb:"2|3"`
	B schema.Union2[Cat, Dog] `pb:"4|5"`
}
type eUnionDupNumber struct {
	A schema.Union2[Cat, Dog] `pb:"1|2"`
	B int32                   `pb:"2"`
}
type eUnionOneofName struct {
	A int64 `pb:"1,oneof=x"`
}
type eNumberOnScalarList struct {
	A int64 `pb:"1|2"`
}
type eJSONSkip struct {
	A int64 `pb:"1" json:"-"`
}
type eEmbeddedTag struct {
	Base `pb:"3"`
}
type eStarOnField struct {
	A Inner `pb:"*"`
}
type eNameClashNested struct {
	Anon struct {
		A int32 `pb:"1"`
	} `pb:"1,name=anon"`
	Other struct {
		A int32 `pb:"1"`
	} `pb:"2,name=anon"`
}
type eEntryClash struct {
	M      map[string]string `pb:"1,name=m"`
	MEntry struct {
		A int32 `pb:"1"`
	} `pb:"2,name=m_entry"`
}

func TestModelErrors(t *testing.T) {
	cases := []struct {
		name string
		typ  any
		want []string // all of these must appear
	}{
		{"missing tag", eMissing{}, []string{"eMissing", "B", `pb:"N"`}},
		{"missing in embedded", eMissingEmbedded{}, []string{"C", `pb:"N"`}},
		{"duplicate number", eDupNumber{}, []string{"eDupNumber", "number 1", "A", "B"}},
		{"duplicate name", eDupName{}, []string{"eDupName", `"x"`}},
		{"duplicate derived name", eDupNameDerived{}, []string{"eDupNameDerived", `"b"`}},
		{"zigzag on string", eZigzagString{}, []string{"zigzag", "string"}},
		{"zigzag on uint", eZigzagUint{}, []string{"zigzag", "uint32"}},
		{"fixed on float", eFixedFloat{}, []string{"fixed", "float64"}},
		{"zigzag and fixed", eZigzagFixed{}, []string{"zigzag", "fixed"}},
		{"wrapper on plain", eWrapperPlain{}, []string{"wrapper"}},
		{"wrapper on time", eWrapperTime{}, []string{"wrapper"}},
		{"wrapper with zigzag", eWrapperSint{}, []string{"wrapper"}},
		{"default on repeated", eDefaultRepeated{}, []string{"default", "repeated"}},
		{"default on map", eDefaultMap{}, []string{"default"}},
		{"pointer elements", ePtrElems{}, []string{"repeated", "presence"}},
		{"opt elements", eOptElems{}, []string{"repeated", "presence"}},
		{"map of slice", eMapOfSlice{}, []string{"map", "wrap"}},
		{"map of map", eMapOfMap{}, []string{"map", "wrap"}},
		{"map float key", eMapFloatKey{}, []string{"key"}},
		{"map pointer scalar value", eMapBytesKey{}, []string{"map", "presence"}},
		{"slice of slice", eSliceOfSlice{}, []string{"repeated", "wrap"}},
		{"array of array", eArrayOfArray{}, []string{"repeated", "wrap"}},
		{"complex", eComplex{}, []string{"complex128"}},
		{"chan", eChan{}, []string{"chan"}},
		{"func", eFunc{}, []string{"func"}},
		{"interface", eIface{}, []string{"error"}},
		{"uintptr", eUintptr{}, []string{"uintptr"}},
		{"enum without zero", eNoZero{}, []string{"NoZero", "0"}},
		{"enum too big", eBigEnum{}, []string{"BigEnum", "int32"}},
		{"float enum", eFloatEnum{}, []string{"FloatEnum"}},
		{"zigzag on enum", eEnumZigzag{}, []string{"zigzag"}},
		{"union too few numbers", eUnionCount{}, []string{"2", "member"}},
		{"union too many numbers", eUnionTooMany{}, []string{"2", "member"}},
		{"union with a slice", eUnionRepeated{}, []string{"oneof", "repeated"}},
		{"union with a map", eUnionMap{}, []string{"oneof"}},
		{"union with any", eUnionAny{}, []string{"any"}},
		{"union member name clash", eUnionClash{}, []string{"cat"}},
		{"union number clash", eUnionDupNumber{}, []string{"number 2"}},
		{"oneof on a plain field", eUnionOneofName{}, []string{"oneof"}},
		{"several numbers on a plain field", eNumberOnScalarList{}, []string{"union"}},
		{"json skip with a number", eJSONSkip{}, []string{"json", "A"}},
		{"embedded struct with a number", eEmbeddedTag{}, []string{"embedded"}},
		{"star in a message", eStarOnField{}, []string{`"*"`}},
		{"nested name clash", eNameClashNested{}, []string{"anon"}},
		{"nested entry clash", eEntryClash{}, []string{"MEntry"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Build([]ServiceDef{{FullName: "e.v1.S", Methods: []MethodDef{{Name: "M", Out: reflect.TypeOf(c.typ)}}}})
			if err == nil {
				t.Fatal("no error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error does not contain %q:\n%v", w, err)
				}
			}
		})
	}
}

// Rules of an In struct (docs/design/grpc.md section 9.4).

type inStarOther struct {
	Body Inner `pb:"*"`
	N    int32 `pb:"2"`
}
type inTwoStars struct {
	A Inner `pb:"*"`
	B Inner `pb:"*"`
}
type inStarScalar struct {
	A int64 `pb:"*"`
}
type inMetadata struct {
	A string `pb:"1" metadata:"x"`
}
type inDepends struct {
	A string `pb:"1" depends:""`
}
type inMissing struct {
	A string `pb:"1"`
	B string `query:"b"`
	C string `header:"c" pb:"-"`
	D int    `path:"d"`
}
type inEmbeddedOK struct {
	Base
	Q int32 `query:"q" pb:"2"`
}
type inDuplicate struct {
	A int32 `query:"a" pb:"1"`
	B int32 `query:"b" pb:"1"`
}
type inDefaultOK struct {
	A int64 `query:"a" pb:"1" default:"3"`
}

func TestInputRules(t *testing.T) {
	cases := []struct {
		name   string
		in     reflect.Type
		stream bool // client stream: In must not have message fields
		want   string
	}{
		{"star with other fields", reflect.TypeFor[inStarOther](), false, `"*"`},
		{"two stars", reflect.TypeFor[inTwoStars](), false, `"*"`},
		{"star on a scalar", reflect.TypeFor[inStarScalar](), false, "struct"},
		{"pb with metadata", reflect.TypeFor[inMetadata](), false, "metadata"},
		{"pb with depends", reflect.TypeFor[inDepends](), false, "depends"},
		{"duplicate number", reflect.TypeFor[inDuplicate](), false, "number 1"},
		{"client stream with message fields", reflect.TypeFor[inStarOther](), true, "stream"},
		{"client stream with a number", reflect.TypeFor[inMissing](), true, "stream"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := MethodDef{Name: "M", In: c.in, Out: reflect.TypeFor[Inner]()}
			if c.stream {
				m.ClientStream, m.Req = true, reflect.TypeFor[Inner]()
			}
			_, err := Build([]ServiceDef{{FullName: "e.v1.S", Methods: []MethodDef{m}}})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}

	t.Run("fields without pb are not part of the request", func(t *testing.T) {
		res := mustBuild(t, ServiceDef{FullName: "e.v1.S", Methods: []MethodDef{{Name: "M", In: reflect.TypeFor[inMissing](), Out: reflect.TypeFor[Inner]()}}})
		req := res.Files[0].Services[0].Methods[0].Request
		if req.Fields().Len() != 1 || req.Fields().Get(0).Name() != "a" {
			t.Errorf("request fields = %v", req.Fields())
		}
	})
	t.Run("embedded and defaults", func(t *testing.T) {
		res := mustBuild(t, ServiceDef{FullName: "e.v1.S", Methods: []MethodDef{
			{Name: "A", In: reflect.TypeFor[inEmbeddedOK](), Out: reflect.TypeFor[Inner]()},
			{Name: "B", In: reflect.TypeFor[inDefaultOK](), Out: reflect.TypeFor[Inner]()},
		}})
		ms := res.Files[0].Services[0].Methods
		if n := ms[0].Request.Fields().Len(); n != 2 {
			t.Errorf("embedded request has %d fields", n)
		}
		f := ms[1].Request.Fields().Get(0)
		if !f.HasOptionalKeyword() {
			t.Error("a default makes the scalar optional")
		}
	})
	t.Run("star uses the field's message", func(t *testing.T) {
		res := mustBuild(t, ServiceDef{FullName: "e.v1.S", Methods: []MethodDef{{Name: "M", In: reflect.TypeFor[struct {
			Token string `metadata:"t"`
			Body  *Cat   `pb:"*"`
		}](), Out: reflect.TypeFor[Inner]()}}})
		if got := res.Files[0].Services[0].Methods[0].Request.FullName(); got != "e.v1.Cat" {
			t.Errorf("request = %s", got)
		}
	})
	t.Run("an In with no message fields is Empty", func(t *testing.T) {
		res := mustBuild(t, ServiceDef{FullName: "e.v1.S", Methods: []MethodDef{{Name: "M", In: reflect.TypeFor[ImportIn](), Out: reflect.TypeFor[Inner]()}}})
		if got := res.Files[0].Services[0].Methods[0].Request.FullName(); got != "google.protobuf.Empty" {
			t.Errorf("request = %s", got)
		}
	})
}

func TestTagErrorIsTyped(t *testing.T) {
	_, err := Build([]ServiceDef{{FullName: "e.v1.S", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[eMissing]()}}}})
	var te *TagError
	if !errors.As(err, &te) {
		t.Fatalf("not a *TagError: %v", err)
	}
	if te.Syntax || te.Field != "B" || te.Type != reflect.TypeFor[eMissing]() {
		t.Errorf("TagError = %+v", te)
	}
}
