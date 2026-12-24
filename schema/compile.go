package schema

import (
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"reflect"
	"sync"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// CompileError is a definition error found while compiling a Go type: an
// unsupported type, a constraint tag that does not fit the field's type, a
// malformed Enum. Compile joins all errors found (errors.Join), so that a
// definition with several mistakes is reported in one go.
type CompileError struct {
	// GoType is the type being compiled when the error was found: the struct
	// that has the bad member, or the type itself.
	GoType reflect.Type
	// Field is the Go name of the member; empty for type-level errors.
	Field string
	// Err is the cause.
	Err error
}

// Error implements error.
func (e *CompileError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("schema: %v: %v", e.GoType, e.Err)
	}
	return fmt.Sprintf("schema: %v.%s: %v", e.GoType, e.Field, e.Err)
}

// Unwrap returns the cause.
func (e *CompileError) Unwrap() error { return e.Err }

var (
	// compiled maps reflect.Type to the *Type of a body model or any other
	// type; compiledSrc holds the source-specific struct nodes (CompileWith).
	// Reads are lock-free (a reflect.Type key does not allocate); compilation is
	// serialised by compileMu so that every type has exactly one node. The lock
	// is taken only on a miss.
	compiled    sync.Map // reflect.Type -> *Type
	compiledSrc sync.Map // srcKey -> *Type
	compileMu   sync.Mutex
)

// srcKey is the cache key of a struct compiled for a source other than body.
type srcKey struct {
	t   reflect.Type
	src Source
}

// Compile returns the compiled form of t (pydantic: building a core schema for
// a type, which TypeAdapter does once). It is CompileWith(t, SourceBody).
//
// Results are cached per reflect.Type: a cache hit is one lock-free map load and
// does not allocate. Every type reachable from t is compiled and cached too, and
// a recursive type's node refers back to itself, so compiling a tree or mutually
// recursive structs terminates.
//
// Supported: bool, the integer and float kinds, string, []byte, time.Time,
// time.Duration, UUID, netip.Addr, netip.Prefix, url.URL, json.RawMessage and
// any; named types implementing Enum; types whose pointer implements
// encoding.TextUnmarshaler (custom scalars); pointers, Opt[T], slices, arrays,
// maps with scalar keys; structs (embedded structs are flattened); the unions
// Union2 ... Union8 (docs/design/union.md). Other types
// (chan, func, complex, uintptr, non-empty interfaces, pointer types that never
// reach a value) and constraint tags that do not apply to the field's type are
// errors, reported as *CompileError.
//
// A *Type is immutable and safe for concurrent use. Compile calls user code
// (Enum.EnumValues) while holding a package lock, so EnumValues must not call
// Compile.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func Compile(t reflect.Type) (*Type, error) { return CompileWith(t, SourceBody) }

// CompileWith compiles the struct t as a model of the given source. Member
// names follow docs/design/api.md §4: the json tag name, else snake_case, and
// for SourceHeader kebab-case (FastAPI: convert_underscores). SourceNone and
// SourceBody are the body (JSON) rules and mean Compile(t); any other source
// except SourceDepends and SourceSecurity needs a struct. Nodes of types the
// model refers to are the ordinary body nodes. The cache key is (type, source),
// so the same struct compiled for a body and for a header model gives two
// nodes.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func CompileWith(t reflect.Type, src Source) (*Type, error) {
	return compileWith(t, src, true)
}

// compileWith is CompileWith. checkRoot says that a union at the root of t (behind
// pointers, Opt, slices, arrays and maps) is used without a discriminator tag and
// so has its members' marks checked; CompileField turns it off for a field that
// has a discriminator tag.
func compileWith(t reflect.Type, src Source, checkRoot bool) (*Type, error) {
	if t == nil {
		return nil, errors.New("schema: Compile called with a nil type")
	}
	if src == SourceNone {
		src = SourceBody
	}
	if src == SourceBody {
		if v, ok := compiled.Load(t); ok {
			return v.(*Type), nil
		}
	} else if v, ok := compiledSrc.Load(srcKey{t, src}); ok {
		return v.(*Type), nil
	}
	if src == reflectx.SourceDepends || src == reflectx.SourceSecurity {
		return nil, &CompileError{GoType: t, Err: fmt.Errorf("%v is not a model source", src)}
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	// Re-check: another goroutine may have compiled it while we waited.
	if src == SourceBody {
		if v, ok := compiled.Load(t); ok {
			return v.(*Type), nil
		}
	} else if v, ok := compiledSrc.Load(srcKey{t, src}); ok {
		return v.(*Type), nil
	}
	c := &compiler{local: map[srcKey]*Type{}}
	root := c.compileRoot(t, src)
	if checkRoot && root != nil && src == SourceBody {
		c.late = append(c.late, func() { c.checkUnionUses(site{typ: t}, root, false, 0) })
	}
	for _, f := range c.deferred { // constraint application needs complete nodes
		f()
	}
	for _, f := range c.late { // the union checks need the constraints applied
		f()
	}
	if err := errors.Join(c.errs...); err != nil {
		return nil, err
	}
	bad := c.marksBad()
	for k, n := range c.local {
		if bad[n] {
			continue // a union with invalid marks is only valid under a discriminator tag; see marksBad
		}
		if k.src == SourceBody {
			compiled.Store(k.t, n)
		} else {
			compiledSrc.Store(k, n)
		}
	}
	return root, nil
}

// CompileFor is Compile(reflect.TypeFor[T]()).
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func CompileFor[T any]() (*Type, error) { return Compile(reflect.TypeFor[T]()) }

// site is where a type was found, for error messages.
type site struct {
	typ   reflect.Type
	field string
}

type compiler struct {
	local    map[srcKey]*Type // nodes built by this run (complete when Compile returns)
	errs     []error
	deferred []func()
	// late runs after deferred: the union checks read the members' fields, whose
	// constraint tags (the Literal of a discriminator) deferred applies.
	late []func()
	// hasUnion: a union node was created, so marksBad has something to look at.
	hasUnion bool
}

func (c *compiler) errorf(s site, format string, args ...any) {
	c.errs = append(c.errs, &CompileError{GoType: s.typ, Field: s.field, Err: fmt.Errorf(format, args...)})
}

var (
	typeTime      = reflect.TypeFor[time.Time]()
	typeDuration  = reflect.TypeFor[time.Duration]()
	typeUUID      = reflect.TypeFor[UUID]()
	typeAddr      = reflect.TypeFor[netip.Addr]()
	typePrefix    = reflect.TypeFor[netip.Prefix]()
	typeURL       = reflect.TypeFor[url.URL]()
	typeRawJSON   = reflect.TypeFor[json.RawMessage]()
	typeEnum      = reflect.TypeFor[Enum]()
	typeValidator = reflect.TypeFor[Validator]()
	typeTextUnm   = reflect.TypeFor[encoding.TextUnmarshaler]()
	typeTextMar   = reflect.TypeFor[encoding.TextMarshaler]()
	typeJSONUnm   = reflect.TypeFor[json.Unmarshaler]()
	typeJSONMar   = reflect.TypeFor[json.Marshaler]()
)

// special maps types with a built-in meaning to their kinds. They are matched
// by identity before any interface is looked at, because time.Time, netip.Addr
// and UUID implement encoding.TextUnmarshaler too.
var special = map[reflect.Type]Kind{
	typeTime: KindTime, typeDuration: KindDuration, typeUUID: KindUUID,
	typeAddr: KindIP, typePrefix: KindPrefix, typeURL: KindURL, typeRawJSON: KindAny,
	typeDate: KindDate, typeTimeOfDay: KindTimeOfDay, typeEmail: KindEmail, typeHTTPURL: KindWebURL, typeAnyURL: KindWebURL,
}

// compileRoot compiles the requested type. For a source other than body, t must
// be a model struct and gets its own node with the source's member names.
func (c *compiler) compileRoot(t reflect.Type, src Source) *Type {
	s := site{typ: t}
	base := c.compile(t, s)
	if src == SourceBody || base == nil {
		return base
	}
	if base.Kind != KindStruct {
		c.errorf(s, "a %v model must be a struct, not %v (%v)", src, t, base.Kind)
		return nil
	}
	n := &Type{GoType: t, Name: base.Name, Kind: KindStruct, Hooks: base.Hooks}
	c.local[srcKey{t, src}] = n
	c.compileStruct(n, t, src)
	return n
}

// compile returns the node of t, creating it (and the nodes it refers to) on
// first use. It returns nil after recording an error for an unsupported type.
// A node is registered before its children are compiled, which is what makes
// recursive types terminate.
func (c *compiler) compile(t reflect.Type, s site) *Type {
	if v, ok := compiled.Load(t); ok {
		return v.(*Type)
	}
	if n, ok := c.local[srcKey{t, SourceBody}]; ok {
		return n
	}
	n := &Type{GoType: t}
	if t.PkgPath() != "" && t.Name() != "" {
		n.Name = parseTypeName(t.PkgPath(), t.Name())
	}
	c.local[srcKey{t, SourceBody}] = n

	if k, ok := special[t]; ok {
		n.Kind = k
		c.setHooks(n, t)
		return n
	}
	if reflectx.DefaultIsOpt(t) {
		n.Kind = KindOpt
		n.Elem = c.compile(t.Field(0).Type, s)
		return c.valid(n, t, s)
	}
	if isUnionType(t) {
		return c.compileUnion(n, t, s)
	}
	if isSetType(t) {
		n.Kind = KindSet
		n.Elem = c.compile(t.Key(), s)
		if n.Elem == nil {
			return c.fail(t)
		}
		if !scalarKey(n.Elem.Kind) {
			c.errorf(s, "the items of a %v must compare by value: a string, number, bool, enum, UUID, Date, TimeOfDay, Email or URL type, not %v (%v)", t, t.Key(), n.Elem.Kind)
			return c.fail(t)
		}
		return n
	}
	if isUnionShape(t) {
		c.errorf(s, "%v has the underlying type of a schema.UnionN but none of its methods: declare it with a type alias (type %s = schema.Union2[...]), not a defined type", t, t.Name())
		return c.fail(t)
	}
	if t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface {
		if c.isEnum(t) {
			c.compileEnum(n, t, s)
			c.setHooks(n, t)
			return c.valid(n, t, s)
		}
		if reflect.PointerTo(t).Implements(typeTextUnm) {
			n.Kind = KindText
			c.setHooks(n, t)
			return n
		}
	}
	c.setHooks(n, t)

	switch t.Kind() {
	case reflect.Bool:
		n.Kind = KindBool
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n.Kind, n.Bits = KindInt, t.Bits()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n.Kind, n.Bits = KindUint, t.Bits()
	case reflect.Float32, reflect.Float64:
		n.Kind, n.Bits = KindFloat, t.Bits()
	case reflect.String:
		n.Kind = KindString
	case reflect.Interface:
		if t.NumMethod() != 0 {
			c.errorf(s, "unsupported type %v (interface kind): only the empty interface is supported", t)
			return c.fail(t)
		}
		n.Kind = KindAny
	case reflect.Pointer:
		// A pointer type that only refers to itself (type P *P) never reaches a value.
		u := t
		for i := 0; u.Kind() == reflect.Pointer; i, u = i+1, u.Elem() {
			if i > maxWrapperDepth {
				c.errorf(s, "pointer type %v does not lead to a value", t)
				return c.fail(t)
			}
		}
		n.Kind = KindPtr
		n.Elem = c.compile(t.Elem(), s)
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			n.Kind = KindBytes
			break
		}
		n.Kind = KindSlice
		n.Elem = c.compile(t.Elem(), s)
	case reflect.Array:
		n.Kind, n.Len = KindArray, t.Len()
		n.Elem = c.compile(t.Elem(), s)
	case reflect.Map:
		n.Kind = KindMap
		n.Key = c.compile(t.Key(), s)
		n.Elem = c.compile(t.Elem(), s)
		if n.Key != nil && !scalarKey(n.Key.Kind) {
			c.errorf(s, "map key type %v (%v) must be a scalar", t.Key(), n.Key.Kind)
		}
	case reflect.Struct:
		n.Kind = KindStruct
		c.compileStruct(n, t, SourceBody)
	default:
		c.errorf(s, "unsupported type %v (%v kind)", t, t.Kind())
		return c.fail(t)
	}
	return c.valid(n, t, s)
}

// valid returns n, or nil when an unsupported child left it without an element.
// The broken node is forgotten, so that a second reference to the same type in
// this run fails again instead of finding a node with a nil element.
func (c *compiler) valid(n *Type, t reflect.Type, _ site) *Type {
	broken := false
	switch n.Kind {
	case KindPtr, KindOpt, KindSlice, KindArray:
		broken = n.Elem == nil
	case KindMap:
		broken = n.Elem == nil || n.Key == nil
	case KindUnion:
		broken = len(n.Members) == 0
	}
	if broken {
		return c.fail(t)
	}
	return n
}

// fail forgets the node of an unsupported type.
func (c *compiler) fail(t reflect.Type) *Type {
	delete(c.local, srcKey{t, SourceBody})
	return nil
}

// mayHoldUnion reports whether a node of kind k can lead to a union without
// passing through a struct (the kinds checkUnionUses looks through).
func mayHoldUnion(k Kind) bool {
	switch k {
	case KindInvalid, KindPtr, KindOpt, KindSlice, KindArray, KindMap, KindUnion, KindSet:
		return true
	}
	return false
}

func scalarKey(k Kind) bool {
	switch k {
	case KindBool, KindInt, KindUint, KindFloat, KindString, KindEnum, KindUUID, KindText,
		KindIP, KindPrefix, KindTime, KindDuration, KindDate, KindTimeOfDay, KindEmail, KindWebURL:
		return true
	}
	return false
}

func (c *compiler) setHooks(n *Type, t reflect.Type) {
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface {
		return
	}
	p := reflect.PointerTo(t)
	n.Hooks = Hooks{
		Validate:      p.Implements(typeValidator),
		TextUnmarshal: p.Implements(typeTextUnm),
		TextMarshal:   p.Implements(typeTextMar),
		JSONUnmarshal: p.Implements(typeJSONUnm),
		JSONMarshal:   p.Implements(typeJSONMar),
	}
}

func (c *compiler) isEnum(t reflect.Type) bool {
	return t.Implements(typeEnum) || reflect.PointerTo(t).Implements(typeEnum)
}

// compileEnum fills n for a type implementing Enum. EnumValues is called on the
// zero value (or a new value, for a pointer receiver).
func (c *compiler) compileEnum(n *Type, t reflect.Type, s site) {
	n.Kind = KindEnum
	var base Kind
	switch t.Kind() {
	case reflect.String:
		base = KindString
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		base, n.Bits = KindInt, t.Bits()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		base, n.Bits = KindUint, t.Bits()
	case reflect.Float32, reflect.Float64:
		base, n.Bits = KindFloat, t.Bits()
	default:
		c.errorf(s, "enum type %v: the underlying kind %v is not supported (use a string, integer or float type)", t, t.Kind())
		return
	}
	vals, err := enumValues(t)
	if err != nil {
		c.errorf(s, "enum type %v: %v", t, err)
		return
	}
	if len(vals) == 0 {
		c.errorf(s, "enum type %v: EnumValues returned no values", t)
		return
	}
	info := &EnumInfo{Base: base}
	seen := map[any]bool{}
	for i, v := range vals {
		ev, err := enumMember(t, base, v)
		if err != nil {
			c.errorf(s, "enum type %v: value %d (%v): %v", t, i, v, err)
			continue
		}
		if seen[ev.Value] {
			c.errorf(s, "enum type %v: duplicate value %v", t, v)
			continue
		}
		seen[ev.Value] = true
		info.Values = append(info.Values, ev)
	}
	n.Enum = info
}

func enumValues(t reflect.Type) (vals []any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("EnumValues panicked: %v", r)
		}
	}()
	var e Enum
	if t.Implements(typeEnum) {
		e = reflect.Zero(t).Interface().(Enum)
	} else {
		e = reflect.New(t).Interface().(Enum)
	}
	return e.EnumValues(), nil
}

// enumMember converts one EnumValues entry to the canonical and the typed value.
func enumMember(t reflect.Type, base Kind, v any) (EnumValue, error) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return EnumValue{}, errors.New("nil is not allowed")
	}
	zero := reflect.New(t).Elem()
	var canon any
	switch base {
	case KindString:
		if rv.Kind() != reflect.String {
			return EnumValue{}, fmt.Errorf("kind %v does not match the type's kind %v", rv.Kind(), t.Kind())
		}
		canon = rv.String()
	case KindInt:
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		default:
			return EnumValue{}, fmt.Errorf("kind %v does not match the type's kind %v", rv.Kind(), t.Kind())
		}
		if zero.OverflowInt(rv.Int()) {
			return EnumValue{}, fmt.Errorf("overflows %v", t)
		}
		canon = rv.Int()
	case KindUint:
		switch rv.Kind() {
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			return EnumValue{}, fmt.Errorf("kind %v does not match the type's kind %v", rv.Kind(), t.Kind())
		}
		if zero.OverflowUint(rv.Uint()) {
			return EnumValue{}, fmt.Errorf("overflows %v", t)
		}
		canon = rv.Uint()
	case KindFloat:
		if rv.Kind() != reflect.Float32 && rv.Kind() != reflect.Float64 {
			return EnumValue{}, fmt.Errorf("kind %v does not match the type's kind %v", rv.Kind(), t.Kind())
		}
		if zero.OverflowFloat(rv.Float()) {
			return EnumValue{}, fmt.Errorf("overflows %v", t)
		}
		canon = rv.Float()
		if t.Bits() == 32 {
			canon = float64(float32(rv.Float())) // the value the type can hold
		}
	}
	return EnumValue{Value: canon, Go: rv.Convert(t)}, nil
}

// compileStruct fills the members of a struct node. Member types are compiled
// right away (registering recursion); the constraint tags are applied after the
// whole compilation, when every node is complete.
func (c *compiler) compileStruct(n *Type, t reflect.Type, src Source) {
	ms := reflectx.SourceNone
	if src == SourceHeader {
		ms = reflectx.SourceHeader
	}
	plan, err := reflectx.ModelOf(t, ms, reflectx.Options{})
	if err != nil {
		c.errs = append(c.errs, &CompileError{GoType: t, Err: err})
		return
	}
	n.Config = plan.Config
	n.byName = make(map[string]int, len(plan.Fields))
	marks := 0
	for i := range plan.Fields {
		pf := &plan.Fields[i]
		s := site{typ: t, field: pf.GoName}
		ft := c.compile(pf.Type, s)
		if ft == nil {
			continue
		}
		f := &Field{
			Name: pf.Alias, GoName: pf.GoName, Index: pf.Index, Type: ft,
			Required: pf.Required, Meta: pf.Tags.Meta, JSON: pf.Tags.JSON,
		}
		ut := pf.Tags.Union
		switch {
		case ut.Discriminator != nil && *ut.Discriminator == "":
			// the mark `discriminator:""`: this field tags a union member
			marks++
			if marks > 1 {
				c.errorf(s, `more than one field of %v carries the discriminator mark (discriminator:""); a member has one tag field`, t)
			}
			f.DiscriminatorMark = c.checkMark(s, pf)
		case ut.Discriminator != nil || ut.Mode != "" || mayHoldUnion(ft.Kind):
			// A union found through this field: apply its tags, then check the
			// members' discriminator marks unless a discriminator tag replaces them.
			// Both need the complete nodes.
			c.late = append(c.late, func() {
				if ut.Discriminator != nil || ut.Mode != "" {
					d := c.applyUnionTags(s, f.Type, &ut, 0)
					if d == nil {
						return
					}
					f.Type = d
				}
				c.checkUnionUses(s, f.Type, ut.Discriminator != nil, 0)
			})
		}
		n.byName[f.Name] = len(n.Fields)
		n.Fields = append(n.Fields, f)
		if val, ser, ok := bytesModesOf(&plan.Config, &pf.Tags.Meta); ok {
			_, byFormat := bytesFormat(f.Meta.Format)
			c.deferred = append(c.deferred, func() {
				if bytesLeaf(f.Type, map[*Type]bool{}) {
					f.Type = withBytesMode(f.Type, val, ser, map[*Type]bool{})
					if byFormat {
						f.Meta.Format = nil // the tag stood for the bytes mode: it is not a JSON Schema format
					}
				}
			})
		}
		if hasConstraints(&pf.Tags.Constraints) {
			cs := pf.Tags.Constraints
			c.deferred = append(c.deferred, func() {
				if d := c.constrain(s, f.Type, &cs, 0); d != nil {
					f.Type = d
				}
			})
		}
	}
}
