package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// shape is how a Go value wraps the value of a node: not at all, behind a
// pointer, or in a schema.Opt.
type shape uint8

const (
	shPlain shape = iota
	shPtr
	shOpt
)

// kind is what a node reads and writes.
type kind uint8

const (
	kBool kind = iota + 1
	kInt32
	kSint32
	kSfixed32
	kInt64
	kSint64
	kSfixed64
	kUint32
	kFixed32
	kUint64
	kFixed64
	kFloat
	kDouble
	kEnum   // varint, int32
	kString // string, or a Go type whose kind is string
	kBytes
	kText      // a string on the wire that schema converts (UUID, Email, Date ...)
	kMsg       // a struct
	kTimestamp // google.protobuf.Timestamp <-> time.Time
	kDuration  // google.protobuf.Duration <-> time.Duration
	kValue     // google.protobuf.Value <-> any, json.RawMessage
	kStruct    // google.protobuf.Struct <-> map[string]any
	kListValue // google.protobuf.ListValue <-> []any
	kWrapper   // google.protobuf.XxxValue around the scalar elem
	kList      // repeated: slice, array or schema.Set
	kMap       // map<K, V>
	kUnion     // a oneof: schema.Union2 ... Union8
)

// node is the plan of one value position: a field, a list element, a map key or
// value, a member of a union.
type node struct {
	k     kind
	shape shape
	// typ is the schema type at this position, with the field's constraint tags
	// (it may be a pointer or an Opt); in is typ without that wrapper.
	typ *schema.Type
	in  *schema.Type
	// gt is the Go type of in.
	gt reflect.Type
	// wt is the wire type of one unpacked value.
	wt protowire.Type
	// cost is the Go memory of one value of the node (a list element, a map key or
	// value, the target of a pointer), for the decoder's limit.
	cost int64
	// unsigned is true for an enum whose Go type is unsigned.
	unsigned bool
	// raw is true for a json.RawMessage (kValue).
	raw bool

	elem *node // list element, map value, wrapped scalar
	key  *node // map key
	// listKind is KindSlice, KindArray or KindSet for a kList; size is the length
	// of an array.
	listKind schema.Kind
	size     int
	packed   bool

	msg     *Message
	members []member

	// check says that schema.CheckValue has something to look at here; hook that
	// the type has a Validate method; self that schema's decoder did both while
	// converting (a text type); deep that this node, or something below it, needs
	// the validation walk.
	check, hook, self, deep bool

	decOnce sync.Once
	dec     *schema.Decoder
	decErr  error
}

// member is one member of a union.
type member struct {
	num  protowire.Number
	name string
	tag  []byte
	n    *node
}

// field is one member of a message.
type field struct {
	name  string
	num   protowire.Number // the smallest number of a union
	index []int
	n     *node
	tag   []byte // the tag of one unpacked value (for a list, of an element)
	ptag  []byte // the tag of a packed list
	// required: a missing value is a validation error.
	required bool
	// skipZero: a scalar without presence, which is not written when it is zero.
	skipZero bool
	// def stores the default; defBit is its position in the "seen" bits, -1 for
	// no default.
	def    func(reflect.Value)
	defBit int
	deep   bool
}

type slot struct {
	f   *field
	mem int
}

// Message is the plan of one struct type and one message descriptor. It is
// immutable once compiled and safe for concurrent use.
type Message struct {
	gt  reflect.Type
	md  protoreflect.MessageDescriptor
	typ *schema.Type // nil for an input struct
	// via is the path of the pb:"*" field of an input struct: the message is read
	// into and written from that field (of struct type viaType... the In type).
	via     []int
	viaType reflect.Type
	viaPtr  bool
	name    string

	fields []*field // declaration order
	enc    []*field // by number
	dense  []slot
	sparse map[protowire.Number]slot
	defs   []*field

	forbid bool
	hook   bool
	deep   bool
	// track says that Decode must give the messages of this type an instance
	// (see instRef): it has defaults, or a fixed-size array, or something inside
	// does.
	track bool
	// lim are the limits of a call that starts at this message (see WithLimits).
	lim Limits
}

// GoType returns the Go struct type the message is read into and written from.
func (m *Message) GoType() reflect.Type {
	if m.via != nil {
		return m.viaType
	}
	return m.gt
}

// Descriptor returns the message descriptor.
func (m *Message) Descriptor() protoreflect.MessageDescriptor { return m.md }

func (m *Message) lookup(num protowire.Number) slot {
	if int(num) < len(m.dense) {
		return m.dense[num]
	}
	if m.sparse != nil {
		return m.sparse[num]
	}
	return slot{}
}

type msgKey struct {
	t    reflect.Type
	name protoreflect.FullName
}

// Compiler compiles messages. The plans of the messages it has compiled are
// shared, so a type reached from several methods is compiled once. It is for
// Build time and is not safe for concurrent use; the plans it returns are.
type Compiler struct {
	cache map[msgKey]*Message
	all   []*Message
}

// NewCompiler returns an empty Compiler.
func NewCompiler() *Compiler { return &Compiler{cache: map[msgKey]*Message{}} }

// Model compiles the struct type t (or a pointer to it) against the message md
// that protogen generated for it. The fields are bound by the numbers of their pb
// tags.
func (c *Compiler) Model(t reflect.Type, md protoreflect.MessageDescriptor) (*Message, error) {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	m, err := c.model(t, md)
	if err != nil {
		return nil, err
	}
	c.finish()
	return m, nil
}

// Input compiles the In struct of a method (the pb fields are the request
// message md). With a pb:"*" field the message is that field's struct type, read
// into and written from that field.
func (c *Compiler) Input(in reflect.Type, md protoreflect.MessageDescriptor) (*Message, error) {
	for in != nil && in.Kind() == reflect.Pointer {
		in = in.Elem()
	}
	if in == nil || in.Kind() != reflect.Struct {
		return nil, fmt.Errorf("grpcx: the In type %v is not a struct", in)
	}
	fields, star, err := protogen.InputFields(in)
	if err != nil {
		return nil, err
	}
	if star != nil {
		ft := star.Field.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		inner, err := c.model(ft, md)
		if err != nil {
			return nil, err
		}
		c.finish()
		cp := *inner
		cp.via = star.Index
		cp.viaType = in
		cp.viaPtr = star.Field.Type.Kind() == reflect.Pointer
		return &cp, nil
	}
	key := msgKey{in, md.FullName()}
	if m, ok := c.cache[key]; ok && m.typ == nil {
		return m, nil
	}
	m := &Message{gt: in, md: md, name: in.String()}
	c.cache[key] = m
	c.all = append(c.all, m)
	if err := c.fill(m, md, fields, nil); err != nil {
		return nil, err
	}
	c.finish()
	return m, nil
}

func (c *Compiler) model(t reflect.Type, md protoreflect.MessageDescriptor) (*Message, error) {
	key := msgKey{t, md.FullName()}
	if m, ok := c.cache[key]; ok {
		return m, nil
	}
	st, err := schema.Compile(t)
	if err != nil {
		return nil, err
	}
	if st.Kind != schema.KindStruct {
		return nil, fmt.Errorf("grpcx: %v is not a message type (it is a %v)", t, st.Kind)
	}
	infos, err := protogen.ModelFields(st)
	if err != nil {
		return nil, err
	}
	m := &Message{gt: t, md: md, typ: st, name: t.String(), hook: st.Hooks.Validate}
	c.cache[key] = m
	c.all = append(c.all, m)
	if err := c.fill(m, md, infos, st); err != nil {
		return nil, err
	}
	return m, nil
}

// fill binds the descriptor's fields to the Go fields infos and compiles their
// nodes.
func (c *Compiler) fill(m *Message, md protoreflect.MessageDescriptor, infos []protogen.FieldInfo, st *schema.Type) error {
	if st != nil {
		m.forbid = st.Config.Extra == reflectx.ExtraForbid
	}
	var errs []error
	for _, info := range infos {
		f, err := c.field(m, md, info)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		m.fields = append(m.fields, f)
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	if err := bindDefaults(m, infos, st); err != nil {
		return err
	}
	m.index()
	return nil
}

// index builds the lookup tables.
func (m *Message) index() {
	m.enc = append([]*field(nil), m.fields...)
	sort.SliceStable(m.enc, func(i, j int) bool { return m.enc[i].num < m.enc[j].num })
	maxDense := protowire.Number(255)
	put := func(num protowire.Number, s slot) {
		if num <= maxDense {
			for int(num) >= len(m.dense) {
				m.dense = append(m.dense, slot{})
			}
			m.dense[num] = s
			return
		}
		if m.sparse == nil {
			m.sparse = map[protowire.Number]slot{}
		}
		m.sparse[num] = s
	}
	for _, f := range m.fields {
		if f.n.k == kUnion {
			for i, mem := range f.n.members {
				put(mem.num, slot{f, i})
			}
			continue
		}
		put(f.num, slot{f, -1})
	}
}

func (c *Compiler) field(m *Message, md protoreflect.MessageDescriptor, info protogen.FieldInfo) (*field, error) {
	where := fmt.Sprintf("%v.%s", m.gt, info.Field.Name)
	t := info.Schema.Type
	f := &field{index: info.Index, defBit: -1}
	peeled := t
	for peeled.Kind == schema.KindPtr || peeled.Kind == schema.KindOpt {
		peeled = peeled.Elem
	}
	if peeled.Kind == schema.KindUnion {
		n, err := c.unionNode(t, peeled, md, info, where)
		if err != nil {
			return nil, err
		}
		f.n = n
		f.num = n.members[0].num
		for _, mem := range n.members {
			f.num = min(f.num, mem.num)
		}
		fd := md.Fields().ByNumber(n.members[0].num)
		if oo := fd.ContainingOneof(); oo != nil {
			f.name = string(oo.Name())
		} else {
			f.name = string(fd.Name())
		}
		f.required = info.Schema.Required
		f.deep = f.required || n.deep
		return f, nil
	}
	if len(info.Tag.Numbers) != 1 {
		return nil, fmt.Errorf("grpcx: %s: the pb tag has %d numbers but the field is not a union", where, len(info.Tag.Numbers))
	}
	num := protowire.Number(info.Tag.Numbers[0])
	fd := md.Fields().ByNumber(num)
	if fd == nil {
		return nil, fmt.Errorf("grpcx: %s: the message %s has no field %d", where, md.FullName(), num)
	}
	n, err := c.node(t, fd, false, where)
	if err != nil {
		return nil, err
	}
	f.n, f.num, f.name = n, num, string(fd.Name())
	switch n.k {
	case kList:
		if n.packed {
			f.ptag = protowire.AppendTag(nil, num, protowire.BytesType)
		}
		f.tag = protowire.AppendTag(nil, num, n.elem.wt)
	default:
		f.tag = protowire.AppendTag(nil, num, n.wt)
	}
	f.required = n.shape != shPlain && info.Schema.Required
	f.skipZero = n.shape == shPlain && isScalar(n.k) && info.Schema.Meta.Default == nil
	f.deep = f.required || n.deep
	return f, nil
}

func isScalar(k kind) bool {
	switch k {
	case kBool, kInt32, kSint32, kSfixed32, kInt64, kSint64, kSfixed64, kUint32, kFixed32, kUint64, kFixed64,
		kFloat, kDouble, kEnum, kString, kBytes, kText:
		return true
	}
	return false
}

// packable is true for the kinds a repeated field writes packed.
func packable(k kind) bool {
	switch k {
	case kBool, kInt32, kSint32, kSfixed32, kInt64, kSint64, kSfixed64, kUint32, kFixed32, kUint64, kFixed64,
		kFloat, kDouble, kEnum:
		return true
	}
	return false
}

func (c *Compiler) unionNode(t, peeled *schema.Type, md protoreflect.MessageDescriptor, info protogen.FieldInfo, where string) (*node, error) {
	if len(info.Tag.Numbers) != len(peeled.Members) {
		return nil, fmt.Errorf("grpcx: %s: the union has %d members but the pb tag has %d numbers", where, len(peeled.Members), len(info.Tag.Numbers))
	}
	n := &node{k: kUnion, typ: t, in: peeled, gt: peeled.GoType, wt: protowire.BytesType}
	n.setShape()
	n.hook = peeled.Hooks.Validate
	n.deep = n.hook
	for i, mt := range peeled.Members {
		num := protowire.Number(info.Tag.Numbers[i])
		fd := md.Fields().ByNumber(num)
		if fd == nil {
			return nil, fmt.Errorf("grpcx: %s: the message %s has no field %d", where, md.FullName(), num)
		}
		mn, err := c.node(mt, fd, true, where)
		if err != nil {
			return nil, err
		}
		n.members = append(n.members, member{num: num, name: string(fd.Name()), tag: protowire.AppendTag(nil, num, mn.wt), n: mn})
		n.deep = n.deep || mn.deep
	}
	return n, nil
}

func (n *node) setShape() {
	switch n.typ.Kind {
	case schema.KindPtr:
		n.shape = shPtr
	case schema.KindOpt:
		n.shape = shOpt
	}
}

var (
	timeType     = reflect.TypeFor[time.Time]()
	durationType = reflect.TypeFor[time.Duration]()
	rawType      = reflect.TypeFor[json.RawMessage]()
)

// node compiles the plan of one position. asElem is true for a list element, a
// map key or value and a union member: the descriptor field then describes the
// element, not the list or the map.
func (c *Compiler) node(t *schema.Type, fd protoreflect.FieldDescriptor, asElem bool, where string) (*node, error) {
	n := &node{typ: t, in: t}
	n.setShape()
	if n.shape != shPlain {
		n.in = t.Elem
		if n.in.Kind == schema.KindPtr || n.in.Kind == schema.KindOpt {
			return nil, fmt.Errorf("grpcx: %s: %v wraps a pointer or an Opt in another one; protobuf has no equivalent (use one level)", where, t.GoType)
		}
	}
	n.gt = n.in.GoType
	n.cost = int64(n.gt.Size())
	if n.shape == shPtr {
		n.cost += int64(reflect.TypeFor[uintptr]().Size())
	}
	n.check, n.hook = checkHook(n.in)
	if !asElem {
		switch {
		case fd.IsMap():
			return c.mapNode(n, fd, where)
		case fd.IsList():
			return c.listNode(n, fd, where)
		}
	}
	if err := c.leaf(n, fd, where); err != nil {
		return nil, err
	}
	return n, nil
}

// checkHook reports whether schema.CheckValue and CallHook have something to do
// for the (unwrapped) type node t.
func checkHook(t *schema.Type) (check, hook bool) {
	check = t.Constraints != nil || t.Literal != nil || (t.Kind == schema.KindEnum && t.Enum != nil)
	return check, t.Hooks.Validate
}

func (c *Compiler) listNode(n *node, fd protoreflect.FieldDescriptor, where string) (*node, error) {
	in := n.in
	switch in.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindSet:
	default:
		return nil, fmt.Errorf("grpcx: %s: the field %s is repeated but %v is not a slice, an array or a set", where, fd.FullName(), n.gt)
	}
	n.k = kList
	n.listKind = in.Kind
	n.size = in.Len
	n.wt = protowire.BytesType
	e, err := c.node(in.Elem, fd, true, where)
	if err != nil {
		return nil, err
	}
	n.elem = e
	n.packed = packable(e.k) && e.shape == shPlain
	n.deep = n.check || n.hook || e.deep
	return n, nil
}

func (c *Compiler) mapNode(n *node, fd protoreflect.FieldDescriptor, where string) (*node, error) {
	in := n.in
	if in.Kind != schema.KindMap {
		return nil, fmt.Errorf("grpcx: %s: the field %s is a map but %v is not", where, fd.FullName(), n.gt)
	}
	n.k = kMap
	n.wt = protowire.BytesType
	k, err := c.node(in.Key, fd.MapKey(), true, where)
	if err != nil {
		return nil, err
	}
	v, err := c.node(in.Elem, fd.MapValue(), true, where)
	if err != nil {
		return nil, err
	}
	if k.shape != shPlain {
		return nil, fmt.Errorf("grpcx: %s: a map key cannot be a pointer or an Opt", where)
	}
	n.key, n.elem = k, v
	n.deep = n.check || n.hook || v.deep
	return n, nil
}

func goKindIn(t reflect.Type, kinds ...reflect.Kind) bool {
	for _, k := range kinds {
		if t.Kind() == k {
			return true
		}
	}
	return false
}

var (
	signedKinds   = []reflect.Kind{reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64}
	unsignedKinds = []reflect.Kind{reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64}
)

// leaf compiles a singular value.
func (c *Compiler) leaf(n *node, fd protoreflect.FieldDescriptor, where string) error {
	bad := func(what string) error {
		return fmt.Errorf("grpcx: %s: the field %s (%v) cannot hold %v (%s)", where, fd.FullName(), fd.Kind(), n.gt, what)
	}
	need := func(kinds ...reflect.Kind) error {
		if !goKindIn(n.gt, kinds...) {
			return bad("the Go kind does not fit")
		}
		return nil
	}
	set := func(k kind, wt protowire.Type, kinds ...reflect.Kind) error {
		n.k, n.wt = k, wt
		return need(kinds...)
	}
	var err error
	switch fd.Kind() {
	case protoreflect.BoolKind:
		err = set(kBool, protowire.VarintType, reflect.Bool)
	case protoreflect.Int32Kind:
		err = set(kInt32, protowire.VarintType, signedKinds...)
	case protoreflect.Sint32Kind:
		err = set(kSint32, protowire.VarintType, signedKinds...)
	case protoreflect.Sfixed32Kind:
		err = set(kSfixed32, protowire.Fixed32Type, signedKinds...)
	case protoreflect.Int64Kind:
		err = set(kInt64, protowire.VarintType, signedKinds...)
	case protoreflect.Sint64Kind:
		err = set(kSint64, protowire.VarintType, signedKinds...)
	case protoreflect.Sfixed64Kind:
		err = set(kSfixed64, protowire.Fixed64Type, signedKinds...)
	case protoreflect.Uint32Kind:
		err = set(kUint32, protowire.VarintType, unsignedKinds...)
	case protoreflect.Fixed32Kind:
		err = set(kFixed32, protowire.Fixed32Type, unsignedKinds...)
	case protoreflect.Uint64Kind:
		err = set(kUint64, protowire.VarintType, unsignedKinds...)
	case protoreflect.Fixed64Kind:
		err = set(kFixed64, protowire.Fixed64Type, unsignedKinds...)
	case protoreflect.FloatKind:
		err = set(kFloat, protowire.Fixed32Type, reflect.Float32, reflect.Float64)
	case protoreflect.DoubleKind:
		err = set(kDouble, protowire.Fixed64Type, reflect.Float32, reflect.Float64)
	case protoreflect.EnumKind:
		err = set(kEnum, protowire.VarintType, append(append([]reflect.Kind{}, signedKinds...), unsignedKinds...)...)
		n.unsigned = goKindIn(n.gt, unsignedKinds...)
	case protoreflect.BytesKind:
		n.k, n.wt = kBytes, protowire.BytesType
		if n.gt.Kind() != reflect.Slice || n.gt.Elem().Kind() != reflect.Uint8 {
			err = bad("bytes needs []byte")
		}
	case protoreflect.StringKind:
		n.wt = protowire.BytesType
		switch {
		case n.gt.Kind() == reflect.String && (n.in.Kind == schema.KindString || n.in.Kind == schema.KindEnum):
			n.k = kString
		case isTextKind(n.in.Kind):
			n.k, n.self = kText, true
			n.check, n.hook = false, false
		default:
			err = bad("string needs a string type or a text type")
		}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		err = c.messageLeaf(n, fd, where)
	default:
		err = bad("unsupported protobuf type")
	}
	if err != nil {
		return err
	}
	// A conversion error found while decoding makes the walk visit everything, so
	// only the checks decide whether a node needs the walk by itself. A struct's
	// answer comes from its message (see finish).
	n.deep = n.check || n.hook
	return nil
}

func isTextKind(k schema.Kind) bool {
	switch k {
	case schema.KindUUID, schema.KindEmail, schema.KindIP, schema.KindPrefix, schema.KindURL, schema.KindText,
		schema.KindDate, schema.KindTimeOfDay, schema.KindWebURL:
		return true
	}
	return false
}

// wrapperKinds maps a google.protobuf wrapper message to the kind of its value.
var wrapperKinds = map[protoreflect.FullName]bool{
	"google.protobuf.BoolValue": true, "google.protobuf.Int32Value": true, "google.protobuf.Int64Value": true,
	"google.protobuf.UInt32Value": true, "google.protobuf.UInt64Value": true, "google.protobuf.FloatValue": true,
	"google.protobuf.DoubleValue": true, "google.protobuf.StringValue": true, "google.protobuf.BytesValue": true,
}

func (c *Compiler) messageLeaf(n *node, fd protoreflect.FieldDescriptor, where string) error {
	md := fd.Message()
	n.wt = protowire.BytesType
	bad := func(want string) error {
		return fmt.Errorf("grpcx: %s: the field %s is %s but the Go type is %v", where, fd.FullName(), md.FullName(), n.gt)
	}
	switch name := md.FullName(); {
	case name == "google.protobuf.Timestamp":
		if n.gt != timeType {
			return bad("time.Time")
		}
		n.k = kTimestamp
	case name == "google.protobuf.Duration":
		if n.gt.Kind() != reflect.Int64 || n.in.Kind != schema.KindDuration {
			return bad("time.Duration")
		}
		n.k = kDuration
	case name == "google.protobuf.Value":
		n.k = kValue
		switch {
		case n.gt == rawType:
			n.raw = true
		case n.gt.Kind() == reflect.Interface && n.gt.NumMethod() == 0:
		default:
			return bad("any")
		}
	case name == "google.protobuf.Struct":
		if n.gt.Kind() != reflect.Map || n.gt.Key().Kind() != reflect.String || n.gt.Elem().Kind() != reflect.Interface {
			return bad("map[string]any")
		}
		n.k = kStruct
	case name == "google.protobuf.ListValue":
		if n.gt.Kind() != reflect.Slice || n.gt.Elem().Kind() != reflect.Interface {
			return bad("[]any")
		}
		n.k = kListValue
	case wrapperKinds[name]:
		inner := &node{typ: n.in, in: n.in, gt: n.gt}
		if err := c.leaf(inner, md.Fields().ByNumber(1), where); err != nil {
			return err
		}
		inner.check, inner.hook = checkHook(n.in)
		n.k, n.elem = kWrapper, inner
		n.check, n.hook = inner.check, inner.hook
	default:
		if n.in.Kind != schema.KindStruct {
			return bad("a struct")
		}
		m, err := c.model(n.gt, md)
		if err != nil {
			return err
		}
		n.k, n.msg = kMsg, m
		n.check, n.hook = false, false // a struct is checked by its message
	}
	return nil
}

// finish propagates "deep" through the messages until nothing changes (the
// types may refer to themselves), and makes every node point at the answer.
func (c *Compiler) finish() {
	for changed := true; changed; {
		changed = false
		for _, m := range c.all {
			deep := m.hook
			for _, f := range m.fields {
				if !f.deep && nodeDeep(f.n) {
					f.deep, changed = true, true
				}
				deep = deep || f.deep
			}
			if deep && !m.deep {
				m.deep, changed = true, true
			}
			track := len(m.defs) > 0
			for _, f := range m.fields {
				track = track || nodeTrack(f.n)
			}
			if track && !m.track {
				m.track, changed = true, true
			}
		}
	}
	for _, m := range c.all {
		for _, f := range m.fields {
			settle(f.n)
		}
	}
}

// nodeTrack reports that a node is, or holds, something a decoder keeps state for
// per message instance: a fixed-size array, or a message that has defaults or such
// a thing inside.
func nodeTrack(n *node) bool {
	switch n.k {
	case kMsg:
		return n.msg.track
	case kList:
		return n.listKind == schema.KindArray || nodeTrack(n.elem)
	case kMap:
		return nodeTrack(n.elem)
	case kUnion:
		for i := range n.members {
			if nodeTrack(n.members[i].n) {
				return true
			}
		}
	}
	return false
}

// settle stores the final deep flag in every node of a field's tree.
func settle(n *node) {
	n.deep = nodeDeep(n)
	switch n.k {
	case kList, kMap:
		settle(n.elem)
	case kUnion:
		for i := range n.members {
			settle(n.members[i].n)
		}
	}
}

// nodeDeep recomputes deep for a node whose messages may have changed.
func nodeDeep(n *node) bool {
	if n.deep {
		return true
	}
	switch n.k {
	case kMsg:
		return n.msg.deep
	case kList, kMap:
		return nodeDeep(n.elem)
	case kUnion:
		for i := range n.members {
			if nodeDeep(n.members[i].n) {
				return true
			}
		}
	}
	return false
}

// decoder returns the schema decoder of the node's type, built once.
func (n *node) decoder() (*schema.Decoder, error) {
	n.decOnce.Do(func() { n.dec, n.decErr = n.in.Decoder() })
	return n.dec, n.decErr
}

// bindDefaults finds the function that stores the default of each field that has
// one. For a model it asks the decoder of the struct type; for an input struct,
// whose fields are not members of one type, it builds a struct type with the same
// field types and default tags and asks that decoder (the function only stores a
// converted value into a field of the same type).
func bindDefaults(m *Message, infos []protogen.FieldInfo, st *schema.Type) error {
	var with []int
	for i, info := range infos {
		if info.Schema.Meta.Default != nil {
			with = append(with, i)
		}
	}
	if len(with) == 0 {
		return nil
	}
	var dec *schema.Decoder
	fieldOf := make(map[int]*schema.Field, len(with))
	if st != nil {
		d, err := st.Decoder()
		if err != nil {
			return err
		}
		dec = d
		for _, i := range with {
			fieldOf[i] = infos[i].Schema
		}
	} else {
		sfs := make([]reflect.StructField, len(with))
		for j, i := range with {
			info := infos[i]
			tag := "default:" + strconv.Quote(*info.Schema.Meta.Default)
			if info.Schema.Meta.Format != nil {
				tag += " format:" + strconv.Quote(*info.Schema.Meta.Format)
			}
			sfs[j] = reflect.StructField{Name: "F" + strconv.Itoa(j), Type: info.Field.Type, Tag: reflect.StructTag(tag)}
		}
		synth, err := schema.Compile(reflect.StructOf(sfs))
		if err != nil {
			return fmt.Errorf("grpcx: %v: the defaults of the fields cannot be compiled: %w", m.gt, err)
		}
		d, err := synth.Decoder()
		if err != nil {
			return fmt.Errorf("grpcx: %v: %w", m.gt, err)
		}
		dec = d
		for j, i := range with {
			fieldOf[i] = synth.Fields[j]
		}
	}
	for _, i := range with {
		f := m.fields[i]
		apply, ok := dec.FieldDefault(fieldOf[i])
		if !ok {
			return fmt.Errorf("grpcx: %v.%s: no default was compiled for the field", m.gt, infos[i].Field.Name)
		}
		f.def = apply
		f.defBit = len(m.defs)
		m.defs = append(m.defs, f)
	}
	return nil
}
