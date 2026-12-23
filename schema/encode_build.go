package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// encOp is the operation an encoder performs. It is chosen once, when the
// encoder of a type node is built, from the node's Kind and the hooks of its Go
// type, so that encoding switches on one small integer.
type encOp uint8

const (
	opBool encOp = iota
	opInt
	opUint
	opFloat
	opString
	opBytes
	opBytesBase64 // ser_json_bytes="base64"
	opBytesHex    // ser_json_bytes="hex"
	opTime
	opDate
	opTimeOfDay
	opDuration
	opUUID
	opIP
	opPrefix
	opURL
	opText   // encoding.TextMarshaler
	opJSON   // json.Marshaler
	opNumber // json.Number
	opRaw    // json.RawMessage
	opAny
	opPtr
	opOpt
	opSlice
	opSet
	opArray
	opMap
	opStruct
	opUnion  // schema.Union2 ... Union8: the held member, by its own encoder
	opObject // Object (a Python dict that keeps its order): the members by the dynamic type of each value
)

// encoder is the compiled serializer of one type node (the StageEncode artifact).
// It is immutable once the build that created it has returned.
type encoder struct {
	op     encOp
	goType reflect.Type
	bits   int // float size
	n      int // array length

	elem   *encoder // ptr, opt, slice, array, map value
	key    *encoder // map key
	fields []encField

	members []*encoder // union: the encoder of each member, in type-argument order

	keyClass keyClass // map: how entries are ordered
}

// keyClass is how the entries of a map are ordered by key.
type keyClass uint8

const (
	keyString keyClass = iota // by the written (quoted) text
	keyInt
	keyUint
	keyFloat
	keyBool
)

// encField is a struct member of an encoder.
type encField struct {
	name, pyName string // the external name and snake_case(GoName)
	key, pyKey   []byte // `"name":`
	sa, pySa     bool   // the name starts with "_sa" (jsonable_encoder drops those)
	idx          []int
	enc          *encoder

	omitEmpty, omitZero, quoted bool
	zeroer                      bool // the type has IsZero() bool
	// ctxOf: the member is ErrorDetail.Ctx, which is written in the order of
	// ErrorCtxKeys of the error's type (pydantic's declaration order), not sorted.
	ctxOf bool

	def    defaultKind
	defVal reflect.Value
}

type zeroer interface{ IsZero() bool }

var (
	typeZeroer      = reflect.TypeFor[zeroer]()
	typeJSONNumber  = reflect.TypeFor[json.Number]()
	typeObject      = reflect.TypeFor[jsonx.Object]()
	typeErrorDetail = reflect.TypeFor[ErrorDetail]()
)

// encoders builds the serializer of a type node. Recursive types work through the
// Session: a node refers to the encoder of itself or of an ancestor by pointer
// and the pointer is filled in before Build returns.
var encoders = NewBuilder(StageEncode, fillEncoder)

func fillEncoder(s *Session[encoder], t *Type, out *encoder) error {
	out.goType = t.GoType
	op, err := opFor(t)
	if err != nil {
		return err
	}
	out.op = op
	switch op {
	case opFloat:
		out.bits = t.GoType.Bits()
	case opPtr, opOpt, opSlice, opArray, opSet:
		if out.elem, err = s.Build(t.Elem); err != nil {
			return err
		}
		out.n = t.Len
	case opMap:
		if out.elem, err = s.Build(t.Elem); err != nil {
			return err
		}
		if out.key, err = keyEncoder(t.Key); err != nil {
			return err
		}
		out.keyClass = classOfKey(out.key)
	case opStruct:
		return fillStruct(s, t, out)
	case opUnion:
		out.members = make([]*encoder, len(t.Members))
		for i, m := range t.Members {
			if out.members[i], err = s.Build(m); err != nil {
				return err
			}
		}
	}
	return nil
}

// opFor picks the operation for a node. Built-in kinds come first (they have
// marshalers of their own that must not be used), then user hooks, then the shape
// of the type.
func opFor(t *Type) (encOp, error) {
	gt := t.GoType
	switch gt {
	case typeJSONNumber:
		return opNumber, nil
	case typeRawJSON:
		return opRaw, nil
	case typeObject:
		return opObject, nil
	}
	switch t.Kind {
	case KindTime:
		return opTime, nil
	case KindDate:
		return opDate, nil
	case KindTimeOfDay:
		return opTimeOfDay, nil
	case KindDuration:
		return opDuration, nil
	case KindUUID:
		return opUUID, nil
	case KindIP:
		return opIP, nil
	case KindPrefix:
		return opPrefix, nil
	case KindURL:
		return opURL, nil
	case KindAny:
		return opAny, nil
	case KindPtr:
		return opPtr, nil
	case KindOpt:
		return opOpt, nil
	case KindEnum:
		return opByGoKind(gt)
	case KindUnion:
		// A union takes none of the hooks below: UnionN.MarshalJSON ignores the
		// schema's rules (field names, include / exclude, exclude_none).
		return opUnion, nil
	}
	if t.Hooks.JSONMarshal {
		return opJSON, nil
	}
	if t.Hooks.TextMarshal {
		return opText, nil
	}
	switch t.Kind {
	case KindBool, KindInt, KindUint, KindFloat, KindString, KindText, KindEmail, KindWebURL:
		return opByGoKind(gt)
	case KindBytes:
		switch t.SerBytes {
		case BytesBase64:
			return opBytesBase64, nil
		case BytesHex:
			return opBytesHex, nil
		}
		return opBytes, nil
	case KindSlice:
		return opSlice, nil
	case KindSet:
		return opSet, nil
	case KindArray:
		return opArray, nil
	case KindMap:
		return opMap, nil
	case KindStruct:
		return opStruct, nil
	}
	return 0, fmt.Errorf("schema: cannot serialize %v (%v)", gt, t.Kind)
}

// opByGoKind maps the underlying Go kind of a scalar to its operation.
func opByGoKind(gt reflect.Type) (encOp, error) {
	switch gt.Kind() {
	case reflect.Bool:
		return opBool, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return opInt, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return opUint, nil
	case reflect.Float32, reflect.Float64:
		return opFloat, nil
	case reflect.String:
		return opString, nil
	}
	return 0, fmt.Errorf("schema: cannot serialize %v: it has no MarshalJSON or MarshalText and is a %v", gt, gt.Kind())
}

// keyEncoder returns the encoder of a map key. Keys follow encoding/json: a key
// type's MarshalJSON is ignored (its result would not have to be a string) and
// encoding.TextMarshaler is used; otherwise the key is a string, integer, float,
// bool or one of the built-in scalar types. The encoder is a leaf: it has no
// children and is not shared with the value encoder of the same type.
func keyEncoder(t *Type) (*encoder, error) {
	k := &encoder{goType: t.GoType}
	switch t.Kind {
	case KindTime:
		k.op = opTime
	case KindDate:
		k.op = opDate
	case KindTimeOfDay:
		k.op = opTimeOfDay
	case KindDuration:
		k.op = opDuration
	case KindUUID:
		k.op = opUUID
	case KindIP:
		k.op = opIP
	case KindPrefix:
		k.op = opPrefix
	default:
		op, err := keyOpByHooks(t)
		if err != nil {
			return nil, err
		}
		k.op = op
	}
	if k.op == opFloat {
		k.bits = t.GoType.Bits()
	}
	return k, nil
}

func keyOpByHooks(t *Type) (encOp, error) {
	if t.Kind != KindEnum && t.Hooks.TextMarshal {
		return opText, nil
	}
	return opByGoKind(t.GoType)
}

func classOfKey(k *encoder) keyClass {
	switch k.op {
	case opInt:
		return keyInt
	case opUint:
		return keyUint
	case opFloat:
		return keyFloat
	case opBool:
		return keyBool
	}
	return keyString
}

func fillStruct(s *Session[encoder], t *Type, out *encoder) error {
	out.fields = make([]encField, 0, len(t.Fields))
	for _, f := range t.Fields {
		fe, err := s.Build(f.Type)
		if err != nil {
			return fmt.Errorf("%w (field %s of %v)", err, f.GoName, t.GoType)
		}
		py := reflectx.SnakeCase(f.GoName)
		ef := encField{
			name: f.Name, pyName: py,
			key: fieldKey(f.Name), pyKey: fieldKey(py),
			sa: strings.HasPrefix(f.Name, "_sa"), pySa: strings.HasPrefix(py, "_sa"),
			idx: f.Index, enc: fe,
			omitEmpty: f.JSON.OmitEmpty, omitZero: f.JSON.OmitZero,
		}
		ft := f.Type.GoType
		ef.zeroer = ft.Implements(typeZeroer) || reflect.PointerTo(ft).Implements(typeZeroer)
		switch fe.op {
		case opBool, opInt, opUint, opFloat, opString:
			ef.quoted = f.JSON.String
		}
		ef.def, ef.defVal = fieldDefault(f)
		ef.ctxOf = t.GoType == typeErrorDetail && f.GoName == "Ctx"
		out.fields = append(out.fields, ef)
	}
	return nil
}

func fieldKey(name string) []byte {
	return append(jsonx.AppendString(nil, name), ':')
}
