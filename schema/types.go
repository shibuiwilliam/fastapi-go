package schema

import (
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// Kind classifies a compiled type. It is the discriminator that the decoder,
// the validator, the serializer and the JSON Schema generator switch on.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Kind uint8

// The kinds of compiled types.
const (
	KindInvalid   Kind = iota
	KindAny            // any (the empty interface) and json.RawMessage; JSON Schema {}
	KindBool           // bool
	KindInt            // int, int8 ... int64
	KindUint           // uint, uint8 ... uint64
	KindFloat          // float32, float64
	KindString         // string
	KindBytes          // []byte (a slice of bytes; arrays of bytes are KindArray)
	KindTime           // time.Time (pydantic: datetime)
	KindDuration       // time.Duration (pydantic: timedelta)
	KindUUID           // schema.UUID (pydantic: UUID)
	KindIP             // netip.Addr (pydantic: IPvAnyAddress)
	KindPrefix         // netip.Prefix (pydantic: IPvAnyNetwork)
	KindURL            // url.URL (pydantic: AnyUrl)
	KindText           // a custom scalar: *T implements encoding.TextUnmarshaler
	KindEnum           // a named type implementing Enum (pydantic: Enum)
	KindPtr            // *T (pydantic: Optional[T])
	KindOpt            // Opt[T] (unset / null / value)
	KindSlice          // []T (pydantic: list[T])
	KindArray          // [N]T (pydantic: tuple[T, ...N])
	KindMap            // map[K]V (pydantic: dict[K, V])
	KindStruct         // a struct (pydantic: BaseModel)
	KindUnion          // schema.Union2 ... Union8 (pydantic: Union / tagged union)
	KindSet            // schema.Set[T] (pydantic: set[T])
	KindDate           // schema.Date (pydantic: datetime.date)
	KindTimeOfDay      // schema.TimeOfDay (pydantic: datetime.time)
	KindEmail          // schema.Email (pydantic: EmailStr)
	KindWebURL         // schema.HTTPURL, schema.AnyURL (pydantic: HttpUrl, AnyUrl)
)

var kindNames = [...]string{
	KindInvalid: "invalid", KindAny: "any", KindBool: "bool", KindInt: "int", KindUint: "uint",
	KindFloat: "float", KindString: "string", KindBytes: "bytes", KindTime: "time",
	KindDuration: "duration", KindUUID: "uuid", KindIP: "ip", KindPrefix: "prefix", KindURL: "url",
	KindText: "text", KindEnum: "enum", KindPtr: "ptr", KindOpt: "opt", KindSlice: "slice",
	KindArray: "array", KindMap: "map", KindStruct: "struct", KindUnion: "union", KindSet: "set", KindDate: "date", KindTimeOfDay: "time_of_day", KindEmail: "email", KindWebURL: "weburl",
}

// String returns the lower-case name of the kind.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("Kind(%d)", k)
}

// TypeName is the declared name of a defined Go type, or a type expression
// inside the type arguments of one. It is metadata only: the naming rules for
// JSON Schema components are applied by the JSON Schema generator (see Namer). The zero value
// means the type is unnamed (a predeclared type, a literal slice, an anonymous
// struct ...).
//
// Type arguments are parsed from the string reflect prints, because reflect
// cannot return them as types. An argument is itself a TypeName:
//
//   - a defined type: PkgPath "github.com/x/m", Name "Item" (and Args for a
//     generic one);
//   - a predeclared type: PkgPath "", Name "int";
//   - a composite type: Name "*" (one Arg), "[]" (one Arg), "[N]" such as "[3]"
//     (one Arg) or "map" (two Args: key, value);
//   - func, struct, interface and chan types: Name is the literal text, with no
//     Args.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type TypeName struct {
	// PkgPath is the import path of the declaring package.
	PkgPath string
	// Name is the type name without type arguments ("Page" for Page[Item]).
	Name string
	// Args holds the type arguments of an instantiated generic type.
	Args []TypeName
}

// String returns the name as Go would write it without package qualifiers:
// "Item", "Page[Item]", "Pair[string,[]Item]".
func (n TypeName) String() string {
	arg := func(i int) string {
		if i < len(n.Args) {
			return n.Args[i].String()
		}
		return ""
	}
	switch {
	case n.PkgPath == "" && n.Name == "*" && len(n.Args) == 1:
		return "*" + arg(0)
	case n.PkgPath == "" && n.Name == "[]" && len(n.Args) == 1:
		return "[]" + arg(0)
	case n.PkgPath == "" && n.Name == "map" && len(n.Args) == 2:
		return "map[" + arg(0) + "]" + arg(1)
	case n.PkgPath == "" && len(n.Args) == 1 && isArrayName(n.Name):
		return n.Name + arg(0)
	case len(n.Args) == 0:
		return n.Name
	}
	parts := make([]string, len(n.Args))
	for i := range n.Args {
		parts[i] = n.Args[i].String()
	}
	return n.Name + "[" + strings.Join(parts, ",") + "]"
}

// Hooks records which customisation interfaces a type implements. The method
// set of the pointer type is consulted, so a pointer-receiver method counts:
// decoding always has an addressable destination.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Hooks struct {
	// Validate: the type implements Validator.
	Validate bool
	// TextUnmarshal / TextMarshal: encoding.TextUnmarshaler / TextMarshaler.
	TextUnmarshal, TextMarshal bool
	// JSONUnmarshal / JSONMarshal: json.Unmarshaler / json.Marshaler.
	JSONUnmarshal, JSONMarshal bool
}

// EnumValue is one member of an Enum type.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type EnumValue struct {
	// Value is the canonical value: string, int64, uint64 or float64 according
	// to the enum's base kind.
	Value any
	// Go is the member as a value of the enum type itself.
	Go reflect.Value
}

// EnumInfo describes a type that implements Enum.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type EnumInfo struct {
	// Base is KindString, KindInt, KindUint or KindFloat.
	Base Kind
	// Values are the members in declaration (EnumValues) order.
	Values []EnumValue
}

// Field is one member of a struct type (pydantic: a model field).
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Field struct {
	// Name is the external name: the json tag name, else snake_case of GoName
	// (docs/design/api.md §4.1).
	Name string
	// GoName is the Go field name.
	GoName string
	// Index is the path for reflect.Value.FieldByIndex; it has more than one
	// element for fields promoted from embedded structs.
	Index []int
	// Type is the field's type with the field's constraint tags applied. It is
	// the shared canonical node when there are no constraints, otherwise a
	// derived copy (see Type.Base).
	Type *Type
	// Required follows docs/design/api.md §4.2: not a pointer or Opt and no
	// default, or a pointer / Opt tagged required.
	Required bool
	// Meta holds default, title, description, examples, format, deprecated and
	// hidden. Defaults are kept as the raw tag text; they are converted when
	// the decoder is built.
	Meta reflectx.Meta
	// JSON holds the options of the json tag (omitempty, omitzero, string).
	JSON reflectx.JSONTag
	// Source is the source tag of a field returned by CompileField (path,
	// query, ...); SourceNone for a member of a model.
	Source Source
	// DiscriminatorMark reports the `discriminator:""` tag: this field holds the
	// tag (a Literal) of a union member, and a union of structs that all mark the
	// same field is a tagged union wherever it is used (docs/design/union.md §3.3).
	DiscriminatorMark bool
}

// Value returns the field's value inside root (a struct value), following Index
// through embedded structs. A nil embedded pointer on the way is allocated when
// alloc is true (root must then be addressable); otherwise ok is false.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (f *Field) Value(root reflect.Value, alloc bool) (v reflect.Value, ok bool) {
	rf := reflectx.Field{Index: f.Index}
	return rf.Value(root, alloc)
}

// Type is a compiled Go type: the common representation that decoding,
// validation, serialization and JSON Schema generation are built on. Nodes are
// immutable after Compile returns, shared between all types that mention them
// and compared by pointer identity: Compile returns the same node for the same
// reflect.Type, and a recursive type's node refers back to itself.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Type struct {
	// Kind is the kind of the type.
	Kind Kind
	// GoType is the Go type this node describes.
	GoType reflect.Type
	// Name is the declared name; zero for unnamed types.
	Name TypeName
	// Bits is the size in bits of KindInt, KindUint and KindFloat (and of a
	// numeric KindEnum); 0 for the others.
	Bits int
	// Len is the length of a KindArray.
	Len int
	// Elem is the pointee (KindPtr), the Opt's value type (KindOpt), the
	// element (KindSlice, KindArray, KindSet) or the value type (KindMap).
	Elem *Type
	// Key is the key type of a KindMap.
	Key *Type
	// Fields are the members of a KindStruct in declaration order, with
	// untagged embedded structs flattened.
	Fields []*Field
	// Config is the model configuration of a KindStruct (the blank field).
	Config reflectx.ModelConfig
	// Enum describes a KindEnum.
	Enum *EnumInfo
	// Constraints holds the constraint tags of the field this node was derived
	// for (gt, ge, min_length, pattern, ...). Always nil on canonical nodes. The
	// items_ tags are not here: they are the Constraints of the element node (Elem) of
	// the derived slice, array or map.
	Constraints *reflectx.Constraints
	// Literal lists the members of an `enum:"a,b"` tag converted to the type
	// (string, int64, uint64, float64 or bool): pydantic's Literal.
	Literal []any
	// Hooks records the customisation interfaces the type implements.
	Hooks Hooks
	// ValBytes and SerBytes are how a KindBytes node is read from and written to a
	// JSON string (BytesUTF8 unless the model or the member says otherwise). A node
	// with another mode is derived from the canonical one.
	ValBytes, SerBytes BytesMode
	// Base is the canonical node a field-specific node was derived from; nil
	// on canonical nodes.
	Base *Type
	// Members are the member types of a KindUnion in type-argument order. They
	// are canonical nodes: a member never carries constraint tags.
	Members []*Type
	// Discriminator makes a KindUnion a tagged union (pydantic: tagged_union_schema);
	// nil for the smart and left-to-right unions. A canonical union node has one
	// when its members carry the `discriminator:""` mark; a node derived for a
	// field has the one of the field's `discriminator` tag.
	Discriminator *Discriminator
	// UnionMode is the matching mode of a KindUnion that has no Discriminator
	// (the `union_mode` tag).
	UnionMode UnionMode

	// cons is the compiled check of Constraints (P1-05), built with the node by
	// constrain; nil when the node has no constraint tags.
	cons *constraintPlan

	byName map[string]int
	cells  [numStages]atomic.Pointer[cell]
}

// Nullable reports whether the type accepts null: a pointer, an Opt or any.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) Nullable() bool {
	return t.Kind == KindPtr || t.Kind == KindOpt || t.Kind == KindAny
}

// FieldByName returns the struct member with the external name, or nil.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) FieldByName(name string) *Field {
	if i, ok := t.byName[name]; ok {
		return t.Fields[i]
	}
	return nil
}

// derive returns a copy of the canonical node t that the caller specialises
// (Constraints, Literal, Elem). Base points at t. The copy gets its own stage
// cells. Fields are copied one by one rather than with *t = *u because Type
// contains atomics (go vet copylocks); the test
// TestDeriveCopiesEveryField keeps this list in step with the struct.
func (t *Type) derive() *Type {
	return &Type{
		Kind: t.Kind, GoType: t.GoType, Name: t.Name, Bits: t.Bits, Len: t.Len,
		Elem: t.Elem, Key: t.Key, Fields: t.Fields, Config: t.Config, Enum: t.Enum,
		Constraints: t.Constraints, Literal: t.Literal, Hooks: t.Hooks,
		ValBytes: t.ValBytes, SerBytes: t.SerBytes, cons: t.cons, Base: t, byName: t.byName,
		Members: t.Members, Discriminator: t.Discriminator, UnionMode: t.UnionMode,
	}
}

// Source identifies where a value comes from (path, query, header, cookie,
// body, form, file). It is the tag-key enumeration of the analysis layer,
// re-exported so that callers of CompileWith and CompileField can name it.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Source = reflectx.Source

// The sources. SourceNone and SourceBody both mean a body (JSON) model.
const (
	SourceNone   = reflectx.SourceNone
	SourcePath   = reflectx.SourcePath
	SourceQuery  = reflectx.SourceQuery
	SourceHeader = reflectx.SourceHeader
	SourceCookie = reflectx.SourceCookie
	SourceBody   = reflectx.SourceBody
	SourceForm   = reflectx.SourceForm
	SourceFile   = reflectx.SourceFile
)

// UnionMode is how a KindUnion without a discriminator matches an input to its
// members (pydantic: union_mode).
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type UnionMode uint8

// The union modes.
const (
	// UnionSmart is pydantic's smart mode, the default: every member is tried and
	// the best match wins (an exact match first, then the most fields set).
	UnionSmart UnionMode = iota
	// UnionLeftToRight uses the first member that accepts the input.
	UnionLeftToRight
)

// String returns the tag value of the mode ("smart", "left_to_right").
func (m UnionMode) String() string {
	switch m {
	case UnionSmart:
		return "smart"
	case UnionLeftToRight:
		return "left_to_right"
	}
	return fmt.Sprintf("UnionMode(%d)", m)
}

// Discriminator describes a tagged union (pydantic: tagged_union_schema): the
// members are structs that each have a field, named Name in the input, whose
// Literal value (an `enum` tag) says which member the input is.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Discriminator struct {
	// Name is the external (json) name of the members' tag field.
	Name string
	// Choices map the tag values to members, in member order and, within a member,
	// in the order of its enum tag (pydantic's expected_tags order).
	Choices []DiscriminatorChoice
}

// DiscriminatorChoice is one tag value of a Discriminator.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type DiscriminatorChoice struct {
	// Value is the Literal value: a string or an int64.
	Value any
	// Member is the index into Type.Members.
	Member int
}
