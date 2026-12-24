package wire

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// segment kinds of a location.
const (
	segName uint8 = iota
	segIdx
	segKey
)

// seg is one element of a location: a field name, a list index or a map key.
type seg struct {
	kind uint8
	// tid is the position of the segment in the trie of the conversion errors (0:
	// not looked up, or no error at or below it).
	tid  uint32
	name string
	idx  int
	kv   reflect.Value // the map key, formatted only when a location is built
}

// text is the element as it appears in a location (a string or an int).
func (s seg) text() string {
	switch s.kind {
	case segIdx:
		return strconv.Itoa(s.idx)
	case segKey:
		return keyText(s.kv)
	}
	return s.name
}

func (s seg) item() any {
	switch s.kind {
	case segIdx:
		return s.idx
	case segKey:
		return keyText(s.kv)
	}
	return s.name
}

func keyText(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	}
	return ""
}

func locOf(prefix schema.Loc, segs []seg) schema.Loc {
	loc := make(schema.Loc, 0, len(prefix)+len(segs)+2)
	loc = append(loc, prefix...)
	for _, s := range segs {
		loc = append(loc, s.item())
	}
	return loc
}

// bits is a set of small integers: the fields whose presence was seen.
type bits struct {
	lo uint64
	hi []uint64
}

func (b *bits) set(i int) {
	if i < 64 {
		b.lo |= 1 << uint(i)
		return
	}
	w := (i - 64) / 64
	for len(b.hi) <= w {
		b.hi = append(b.hi, 0)
	}
	b.hi[w] |= 1 << uint((i-64)%64)
}

func (b *bits) has(i int) bool {
	if i < 64 {
		return b.lo&(1<<uint(i)) != 0
	}
	w := (i - 64) / 64
	return w < len(b.hi) && b.hi[w]&(1<<uint((i-64)%64)) != 0
}

// An instance is one message value that a Decode call is filling: the root, an
// element of a list, the value of a map entry, a member of a oneof, the target of
// a singular field. It has a number so that what is kept per message (the counts
// of its fixed-size arrays) is found by the number and not by the address of the
// value, which moves (a slice that grows) or is copied (a map value, a union
// member) while the message is read. Only the messages that need it (Message.track)
// have one; the others use 0.
//
// An instRef is what the parent tells a message about itself: its number, and
// whether it is a second occurrence that merges into a value the first one made
// (then the defaults of its fields were applied already and must not be again).
type instRef struct {
	id     uint32
	merged bool
}

// site is the field a value is read for: the instance it belongs to, the field,
// and the member of a oneof (-1 for a field that is not one).
type site struct {
	inst uint32
	f    *field
	mem  int
}

// instKey identifies the singular field (or oneof member) of an instance.
type instKey site

type arrKey struct {
	inst uint32
	f    *field
}

// arrayAcc counts the elements of one fixed-size array that were read.
type arrayAcc struct {
	n     *node
	count int
	pos   uint32 // the position of the array in the trie
}

// The estimated Go memory (bytes) of what a Decode call keeps besides the values it
// decodes; they are added to the expansion limit so that a request cannot make
// the bookkeeping (positions, errors, counters) the thing that is large.
const (
	trieNodeCost = 96
	errorCost    = 384
	instCost     = 64
	accCost      = 96
)

// decoder is the state of one Decode call.
type decoder struct {
	lim Limits
	// tr holds the conversion errors (a value that does not fit its Go type, a
	// text that does not parse) by position. The validation walk reports each at
	// the position of its field.
	tr *trie
	// errs are the errors that have no place in the walk (extra_forbidden); locUsed
	// is the number of elements of their locations.
	errs    []schema.ErrorDetail
	locUsed int
	// nconv is the number of conversion errors recorded.
	nconv    int
	arrays   map[arrKey]*arrayAcc
	accs     []*arrayAcc // in the order of creation
	insts    map[instKey]uint32
	nextInst uint32
	// mem is the Go memory the message has made so far (lists, maps, pointers, the
	// bookkeeping), by the sizes of the values; limit stops a message of a few bytes
	// per element from making gigabytes (see Limits.MaxExpansion).
	mem, limit int64
	// stack is the location of the value being read, for the errors. The first idv
	// elements have their position in the trie.
	stack []seg
	idv   int
}

func (d *decoder) push(s seg) { d.stack = append(d.stack, s) }
func (d *decoder) pop() {
	n := len(d.stack) - 1
	d.stack = d.stack[:n]
	if d.idv > n {
		d.idv = n
	}
}

// pos returns the position of the value being read in the trie, adding what is
// missing (the cost is that of the elements since the last call).
func (d *decoder) pos() uint32 {
	parent := d.trie().root()
	if d.idv > 0 {
		parent = d.stack[d.idv-1].tid
	}
	for i := d.idv; i < len(d.stack); i++ {
		var created bool
		parent, created = d.tr.intern(parent, d.stack[i])
		if created {
			d.mem += trieNodeCost
		}
		d.stack[i].tid = parent
	}
	d.idv = len(d.stack)
	return parent
}

// where is the dotted name of the current field, for wire error messages.
func (d *decoder) where() string {
	parts := make([]string, len(d.stack))
	for i, s := range d.stack {
		parts[i] = s.text()
	}
	return strings.Join(parts, ".")
}

func (d *decoder) newInst() uint32 {
	d.nextInst++
	return d.nextInst
}

// freshRef is the reference of a message that is new: an element, a map value.
func (d *decoder) freshRef(n *node) instRef {
	if n.k == kMsg && n.msg.track {
		return instRef{id: d.newInst()}
	}
	return instRef{}
}

// singularRef is the reference of the message that the singular field st holds: the
// same one every time the field occurs, so that the second occurrence merges. For a
// member of a oneof, a different member in between starts a new one (switched).
func (d *decoder) singularRef(st site, n *node, switched bool) instRef {
	if n.k != kMsg || !n.msg.track {
		return instRef{}
	}
	key := instKey(st)
	if !switched {
		if id, ok := d.insts[key]; ok {
			return instRef{id: id, merged: true}
		}
	}
	if d.insts == nil {
		d.insts = map[instKey]uint32{}
	}
	id := d.newInst()
	d.insts[key] = id
	d.mem += instCost
	return instRef{id: id}
}

// Decode reads the message b into dst, which must be an addressable struct value
// of m.GoType() (or a non-nil pointer to one), and validates the result. Fields
// that b does not mention keep their value (and get their default, when the
// message is a new one); repeated fields are appended to and a message that occurs
// twice is merged, as the protobuf rules say, and the second occurrence does not
// apply the defaults again. An empty packed list is not a list that is there: a
// *[]T or Opt[[]T] stays nil or unset.
//
// A malformed message is an error of type *DecodeError and dst is unspecified. So
// is a message that would take more Go memory than the limit allows (the cause is
// ErrExpansion, see Limits). A well-formed message with values that do not satisfy
// the declarations of the types (constraints, enum members, required fields,
// Validate methods, conversions) gives validation errors with locations that start
// with LocPrefix, in declaration order, and decoding runs to the end so that the
// caller can go on (grpcx still resolves dependencies; docs/design/grpc.md section
// 9.7). At most Limits.MaxErrors errors are returned (see there).
func (m *Message) Decode(b []byte, dst reflect.Value) ([]schema.ErrorDetail, error) {
	if dst.Kind() == reflect.Pointer {
		dst = dst.Elem()
	}
	root, _ := m.root(dst, true)
	lim := m.lim.resolved()
	d := decoder{lim: lim, limit: lim.MemoryFloor + lim.MaxExpansion*int64(len(b)), nextInst: 1}
	if err := d.message(m, b, root, 0, instRef{id: 1}); err != nil {
		return nil, err
	}
	d.finishArrays()
	if d.mem > d.limit {
		return nil, errExpansion
	}
	conv := d.tr != nil && len(d.tr.errs) > 0
	if !m.deep && !conv && len(d.errs) == 0 {
		return nil, nil
	}
	st := getStack()
	w := walker{prefix: schema.Loc{LocPrefix}, stack: *st, errs: d.errs, max: lim.MaxErrors, maxLoc: lim.MaxLocElements, locUsed: d.locUsed}
	if conv {
		w.tr = d.tr
	}
	w.message(m, root)
	putStack(st, w.stack)
	if len(w.errs) == 0 {
		return nil, nil
	}
	return w.errs, nil
}

// root returns the struct the message lives in: dst, or for an input struct with a
// pb:"*" field that field.
func (m *Message) root(dst reflect.Value, alloc bool) (reflect.Value, bool) {
	if m.via == nil {
		return dst, true
	}
	v, ok := fieldValue(dst, m.via, alloc)
	if !ok {
		return v, false
	}
	if m.viaPtr {
		if v.IsNil() {
			if !alloc {
				return v, false
			}
			v.Set(reflect.New(v.Type().Elem()))
		}
		v = v.Elem()
	}
	return v, true
}

// fieldValue returns the field at index in v, going through embedded structs. A nil
// embedded pointer is allocated when alloc is true, else ok is false.
func fieldValue(v reflect.Value, index []int, alloc bool) (reflect.Value, bool) {
	if len(index) == 1 {
		return v.Field(index[0]), true
	}
	for i, x := range index {
		if i > 0 {
			for v.Kind() == reflect.Pointer {
				if v.IsNil() {
					if !alloc {
						return v, false
					}
					v.Set(reflect.New(v.Type().Elem()))
				}
				v = v.Elem()
			}
		}
		v = v.Field(x)
	}
	return v, true
}

func (d *decoder) message(m *Message, b []byte, v reflect.Value, depth int, ref instRef) error {
	if depth > d.lim.MaxDepth {
		return decodeErrorf("exceeded the maximum nesting depth of %d", d.lim.MaxDepth)
	}
	var seen bits
	for len(b) > 0 {
		num, wt, k := protowire.ConsumeTag(b)
		if k < 0 {
			return parseError(k)
		}
		b = b[k:]
		s := m.lookup(num)
		used := -1
		if s.f != nil {
			var err error
			used, err = d.readField(s.f, s.mem, wt, b, v, depth, ref.id)
			if err != nil {
				return err
			}
			if used >= 0 && s.f.defBit >= 0 {
				seen.set(s.f.defBit)
			}
			if d.mem > d.limit {
				return errExpansion
			}
		}
		if used < 0 { // an unknown field, or a known one with another wire type
			k := protowire.ConsumeFieldValue(num, wt, b)
			if k < 0 {
				return parseError(k)
			}
			if s.f == nil && m.forbid {
				d.extra(num)
			}
			used = k
		}
		b = b[used:]
	}
	// The defaults go to a message that is new. A second occurrence merges into the
	// first, which has them (or the values that replaced them) already.
	if !ref.merged {
		for _, f := range m.defs {
			if !seen.has(f.defBit) {
				fv, _ := fieldValue(v, f.index, true)
				f.def(fv)
			}
		}
	}
	return nil
}

func (d *decoder) extra(num protowire.Number) {
	// A message may have unknown fields at every level of a very deep nesting, each
	// with a long location: stop before the work, not after.
	n := len(d.stack) + 2
	if len(d.errs) >= d.lim.MaxErrors || d.locUsed+n > d.lim.MaxLocElements {
		return
	}
	e := schema.NewErrorDetail("extra_forbidden", nil, nil)
	e.Loc = append(locOf(schema.Loc{LocPrefix}, d.stack), strconv.Itoa(int(num)))
	d.errs = append(d.errs, e)
	d.locUsed += len(e.Loc)
	d.mem += errorCost
}

// convFull reports that as many conversion errors as are reported were recorded.
func (d *decoder) convFull() bool { return d.nconv >= d.lim.MaxErrors }

// addConv records the conversion errors of the value being read.
func (d *decoder) addConv(errs []schema.ErrorDetail) {
	if d.convFull() {
		return
	}
	d.addConvAt(d.pos(), errs)
}

func (d *decoder) trie() *trie {
	if d.tr == nil {
		d.tr = &trie{}
	}
	return d.tr
}

func (d *decoder) addConvAt(pos uint32, errs []schema.ErrorDetail) {
	if d.convFull() {
		return
	}
	d.trie().add(pos, errs)
	d.nconv += len(errs)
	d.mem += int64(len(errs)) * errorCost
}

// readField reads the value of field f that starts at b. It returns the number of
// bytes used, or -1 when the wire type is not the one the field has (the caller
// then treats the value as unknown).
func (d *decoder) readField(f *field, mem int, wt protowire.Type, b []byte, v reflect.Value, depth int, inst uint32) (int, error) {
	n := f.n
	switch n.k {
	case kList:
		if wt != n.elem.wt && (!n.packed || wt != protowire.BytesType) {
			return -1, nil
		}
	case kUnion:
		if wt != n.members[mem].n.wt {
			return -1, nil
		}
	default:
		if wt != n.wt {
			return -1, nil
		}
	}
	fv, _ := fieldValue(v, f.index, true)
	d.push(seg{kind: segName, name: f.name})
	st := site{inst: inst, f: f, mem: mem}
	var used int
	var err error
	switch n.k {
	case kList:
		used, err = d.readList(n, wt, b, fv, depth, st)
	case kMap:
		used, err = d.readMap(n, b, fv, depth)
	case kUnion:
		used, err = d.readUnion(n, mem, b, fv, depth, st)
	default:
		used, err = d.readSingular(n, fv, b, depth, d.singularRef(st, n, false))
	}
	d.pop()
	return used, err
}

// open returns the value a node holds inside v, allocating the pointer or setting
// the Opt when there is none yet.
func (d *decoder) open(n *node, v reflect.Value) reflect.Value {
	switch n.shape {
	case shPtr:
		if v.IsNil() {
			d.mem += n.cost
			v.Set(reflect.New(n.gt))
		}
		return v.Elem()
	case shOpt:
		if st, _ := schema.OptStateOf(v); st == schema.OptStateValue {
			in, _ := schema.OptInner(v)
			return in
		}
		in, _ := schema.OptSetValue(v)
		return in
	}
	return v
}

// readSingular reads one value of node n (a scalar, a message, an element) from b,
// which starts at the value (after the tag), into v.
func (d *decoder) readSingular(n *node, v reflect.Value, b []byte, depth int, ref instRef) (int, error) {
	return d.readValue(n, d.open(n, v), b, depth, ref)
}

// readAt is readSingular for the element, key or member that the segment names.
func (d *decoder) readAt(s seg, n *node, v reflect.Value, b []byte, depth int, ref instRef) (int, error) {
	d.push(s)
	used, err := d.readSingular(n, v, b, depth, ref)
	d.pop()
	return used, err
}

func (d *decoder) readValue(n *node, v reflect.Value, b []byte, depth int, ref instRef) (int, error) {
	switch n.wt {
	case protowire.VarintType:
		x, k := protowire.ConsumeVarint(b)
		if k < 0 {
			return 0, parseError(k)
		}
		d.setVarint(n, v, x)
		return k, nil
	case protowire.Fixed32Type:
		x, k := protowire.ConsumeFixed32(b)
		if k < 0 {
			return 0, parseError(k)
		}
		d.setFixed32(n, v, x)
		return k, nil
	case protowire.Fixed64Type:
		x, k := protowire.ConsumeFixed64(b)
		if k < 0 {
			return 0, parseError(k)
		}
		d.setFixed64(n, v, x)
		return k, nil
	}
	x, k := protowire.ConsumeBytes(b)
	if k < 0 {
		return 0, parseError(k)
	}
	if err := d.setBytes(n, v, x, depth, ref); err != nil {
		return 0, err
	}
	return k, nil
}

func (d *decoder) setVarint(n *node, v reflect.Value, x uint64) {
	switch n.k {
	case kBool:
		v.SetBool(x != 0)
	case kInt32:
		d.setInt(n, v, int64(int32(x)))
	case kSint32:
		d.setInt(n, v, int64(int32(protowire.DecodeZigZag(x&math.MaxUint32))))
	case kInt64:
		d.setInt(n, v, int64(x))
	case kSint64:
		d.setInt(n, v, protowire.DecodeZigZag(x))
	case kUint32:
		d.setUint(n, v, uint64(uint32(x)))
	case kUint64:
		d.setUint(n, v, x)
	case kEnum:
		i := int64(int32(x))
		if n.unsigned {
			if i < 0 {
				d.overflow(n, v, i)
				return
			}
			d.setUint(n, v, uint64(i))
			return
		}
		d.setInt(n, v, i)
	}
}

func (d *decoder) setFixed32(n *node, v reflect.Value, x uint32) {
	switch n.k {
	case kFixed32:
		d.setUint(n, v, uint64(x))
	case kSfixed32:
		d.setInt(n, v, int64(int32(x)))
	case kFloat:
		v.SetFloat(float64(math.Float32frombits(x)))
	}
}

func (d *decoder) setFixed64(n *node, v reflect.Value, x uint64) {
	switch n.k {
	case kFixed64:
		d.setUint(n, v, x)
	case kSfixed64:
		d.setInt(n, v, int64(x))
	case kDouble:
		v.SetFloat(math.Float64frombits(x))
	}
}

func (d *decoder) setInt(n *node, v reflect.Value, i int64) {
	if v.OverflowInt(i) {
		d.overflow(n, v, i)
		return
	}
	v.SetInt(i)
}

func (d *decoder) setUint(n *node, v reflect.Value, u uint64) {
	if v.OverflowUint(u) {
		d.overflow(n, v, u)
		return
	}
	v.SetUint(u)
}

// overflow records the error of a number that does not fit its Go type (nothing is
// stored), unless as many errors as are reported were recorded already.
func (d *decoder) overflow(n *node, v reflect.Value, input any) {
	if d.convFull() {
		return
	}
	d.slow(n, v, input)
}

// slow lets schema's decoder convert input into v and records what it reports. It
// is the path of the values that need schema's rules: a number that does not fit
// the Go type (its error is the REST one) and the text types.
func (d *decoder) slow(n *node, v reflect.Value, input any) {
	dec, err := n.decoder()
	if err != nil {
		e := schema.NewErrorDetail("value_error", input, map[string]any{"error": err})
		d.addConv([]schema.ErrorDetail{e})
		return
	}
	if errs := dec.Decode(v, input, nil); len(errs) > 0 {
		d.addConv(errs)
	}
}

func (d *decoder) setBytes(n *node, v reflect.Value, x []byte, depth int, ref instRef) error {
	switch n.k {
	case kString:
		if !utf8.Valid(x) {
			return decodeErrorf("invalid UTF-8 in the string field %s", d.where())
		}
		v.SetString(string(x))
	case kBytes:
		v.SetBytes(append(make([]byte, 0, len(x)), x...))
	case kText:
		if !utf8.Valid(x) {
			return decodeErrorf("invalid UTF-8 in the string field %s", d.where())
		}
		d.slow(n, v, string(x))
	case kMsg:
		return d.message(n.msg, x, v, depth+1, ref)
	case kTimestamp:
		return d.timestamp(v, x)
	case kDuration:
		return d.duration(n, v, x)
	case kValue:
		val, err := d.valueMsg(x, depth+1)
		if err != nil {
			return err
		}
		d.setAny(n, v, val)
	case kStruct:
		m, err := d.structMsg(x, depth+1)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(m).Convert(n.gt))
	case kListValue:
		l, err := d.listMsg(x, depth+1)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(l).Convert(n.gt))
	case kWrapper:
		return d.wrapper(n, v, x, depth)
	}
	return nil
}

// consumeValue returns the size of the value of the wire type wt at the start of b
// (the length prefix included for a length-delimited value), or a negative error.
func consumeValue(wt protowire.Type, b []byte) int {
	switch wt {
	case protowire.VarintType:
		_, n := protowire.ConsumeVarint(b)
		return n
	case protowire.Fixed32Type:
		_, n := protowire.ConsumeFixed32(b)
		return n
	case protowire.Fixed64Type:
		_, n := protowire.ConsumeFixed64(b)
		return n
	case protowire.BytesType:
		_, n := protowire.ConsumeBytes(b)
		return n
	}
	return -4 // protowire: reserved wire type
}

func (d *decoder) readList(n *node, wt protowire.Type, b []byte, v reflect.Value, depth int, st site) (int, error) {
	if n.packed && wt == protowire.BytesType {
		x, k := protowire.ConsumeBytes(b)
		if k < 0 {
			return 0, parseError(k)
		}
		if len(x) == 0 { // an empty list is not a list that is there
			return k, nil
		}
		list := d.open(n, v)
		for len(x) > 0 {
			used, err := d.listElem(n, list, x, depth, st)
			if err != nil {
				return 0, err
			}
			x = x[used:]
		}
		return k, nil
	}
	return d.listElem(n, d.open(n, v), b, depth, st)
}

// listElem reads one element of a repeated field and adds it to list.
func (d *decoder) listElem(n *node, list reflect.Value, b []byte, depth int, st site) (int, error) {
	e := n.elem
	switch n.listKind {
	case schema.KindSlice:
		d.mem += e.cost
		i := list.Len()
		list.Grow(1)
		list.SetLen(i + 1)
		return d.readAt(seg{kind: segIdx, idx: i}, e, list.Index(i), b, depth, d.freshRef(e))
	case schema.KindArray:
		acc := d.arrayOf(n, st)
		i := acc.count
		acc.count++
		if i >= n.size { // too many: the walk reports it; the value is skipped
			used := consumeValue(e.wt, b)
			if used < 0 {
				return 0, parseError(used)
			}
			return used, nil
		}
		return d.readAt(seg{kind: segIdx, idx: i}, e, list.Index(i), b, depth, d.freshRef(e))
	}
	// schema.Set
	if list.IsNil() {
		list.Set(reflect.MakeMap(n.gt))
	}
	d.mem += e.cost + setEntryOverhead
	ev := reflect.New(n.gt.Key()).Elem()
	used, err := d.readAt(seg{kind: segIdx, idx: list.Len()}, e, ev, b, depth, instRef{})
	if err != nil {
		return 0, err
	}
	list.SetMapIndex(ev, emptyStruct)
	return used, nil
}

var emptyStruct = reflect.ValueOf(struct{}{})

// arrayOf returns the counter of the array field st names, in the message
// instance it belongs to (made when the field is first read).
func (d *decoder) arrayOf(n *node, st site) *arrayAcc {
	key := arrKey{inst: st.inst, f: st.f}
	if d.arrays == nil {
		d.arrays = map[arrKey]*arrayAcc{}
	}
	a := d.arrays[key]
	if a == nil {
		a = &arrayAcc{n: n, pos: d.pos()}
		d.arrays[key] = a
		d.accs = append(d.accs, a)
		d.mem += accCost
	}
	return a
}

// finishArrays records the length errors of the fixed-size arrays: too many
// elements, or an element that is missing.
func (d *decoder) finishArrays() {
	for _, a := range d.accs {
		if d.convFull() {
			return
		}
		if a.count > a.n.size {
			e := schema.NewErrorDetail("too_long", nil, map[string]any{"field_type": "Tuple", "max_length": a.n.size, "actual_length": a.count})
			d.addConvAt(a.pos, []schema.ErrorDetail{e})
			continue
		}
		for i := a.count; i < a.n.size && !d.convFull(); i++ {
			pos, created := d.trie().intern(a.pos, seg{kind: segIdx, idx: i})
			if created {
				d.mem += trieNodeCost
			}
			d.addConvAt(pos, []schema.ErrorDetail{schema.NewErrorDetail("missing", nil, nil)})
		}
	}
}

func (d *decoder) readMap(n *node, b []byte, v reflect.Value, depth int) (int, error) {
	x, k := protowire.ConsumeBytes(b)
	if k < 0 {
		return 0, parseError(k)
	}
	m := d.open(n, v)
	if m.IsNil() {
		m.Set(reflect.MakeMap(n.gt))
	}
	var kb, vb []byte
	var haveK, haveV bool
	for len(x) > 0 {
		num, wt, c := protowire.ConsumeTag(x)
		if c < 0 {
			return 0, parseError(c)
		}
		x = x[c:]
		var used int
		switch {
		case num == 1 && wt == n.key.wt:
			if used = consumeValue(wt, x); used >= 0 {
				kb, haveK = x[:used], true
			}
		case num == 2 && wt == n.elem.wt:
			if used = consumeValue(wt, x); used >= 0 {
				vb, haveV = x[:used], true
			}
		default:
			used = protowire.ConsumeFieldValue(num, wt, x)
		}
		if used < 0 {
			return 0, parseError(used)
		}
		x = x[used:]
	}
	d.mem += n.key.cost + n.elem.cost + mapEntryOverhead
	kv := reflect.New(n.gt.Key()).Elem()
	if haveK {
		if _, err := d.readSingular(n.key, kv, kb, depth, instRef{}); err != nil {
			return 0, err
		}
	}
	vv := reflect.New(n.gt.Elem()).Elem()
	switch {
	case haveV:
		if _, err := d.readAt(seg{kind: segKey, kv: kv}, n.elem, vv, vb, depth, d.freshRef(n.elem)); err != nil {
			return 0, err
		}
	case n.elem.shape == shPtr:
		vv.Set(reflect.New(n.elem.gt))
	}
	m.SetMapIndex(kv, vv)
	return k, nil
}

func (d *decoder) readUnion(n *node, mem int, b []byte, v reflect.Value, depth int, st site) (int, error) {
	u := d.open(n, v)
	mm := &n.members[mem]
	d.mem += mm.n.cost
	tmp := reflect.New(n.in.Members[mem].GoType).Elem()
	// The same message member again is merged into the one held; any other member
	// replaces what is held and starts again.
	merge := false
	if cur, held, ok := schema.UnionHeld(u); ok && cur == mem && mm.n.k == kMsg {
		tmp.Set(held)
		merge = true
	}
	ref := d.singularRef(site{inst: st.inst, f: st.f, mem: mem}, mm.n, !merge)
	if merge {
		ref.merged = true
	}
	used, err := d.readAt(seg{kind: segName, name: mm.name}, mm.n, tmp, b, depth, ref)
	if err != nil {
		return 0, err
	}
	if err := schema.UnionSet(u, mem, tmp); err != nil {
		return 0, err
	}
	return used, nil
}
