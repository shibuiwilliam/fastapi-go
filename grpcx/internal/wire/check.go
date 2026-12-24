package wire

import (
	"reflect"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Check validates the message v (a struct value of m.GoType(), or a pointer to
// one) the way Decode validates a received message: every field in declaration
// order, a struct inside before its own Validate method, the elements of a list
// before the list itself, the keys of a map in ascending order. Locations start with
// loc. It is for the response of a handler (docs/design/grpc.md section 9.6.3), and
// returns nil when the value is valid.
func (m *Message) Check(v reflect.Value, loc schema.Loc) []schema.ErrorDetail {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if !m.deep {
		return nil
	}
	root, ok := m.root(v, false)
	if !ok {
		return nil
	}
	lim := m.lim.resolved()
	st := getStack()
	w := walker{prefix: loc, stack: *st, max: lim.MaxErrors, maxLoc: lim.MaxLocElements}
	w.message(m, root)
	putStack(st, w.stack)
	return w.errs
}

var stackPool = sync.Pool{New: func() any { s := make([]seg, 0, 32); return &s }}

func getStack() *[]seg { return stackPool.Get().(*[]seg) }

// putStack returns a stack (possibly grown to s) to the pool; pop cleared what it held.
func putStack(p *[]seg, s []seg) {
	*p = s[:0]
	stackPool.Put(p)
}

// walker is the validation walk (docs/design/grpc.md section 9.6.2, item 3).
type walker struct {
	prefix schema.Loc
	stack  []seg
	errs   []schema.ErrorDetail
	// tr holds the conversion errors recorded while decoding, by position; the
	// walk visits every node that has one at or below it, to report each at its
	// position. It is nil when there is none.
	tr *trie
	// max is the number of errors at most reported and maxLoc the number of
	// elements of their locations together (locUsed so far); once either is
	// reached full is set and the walk stops.
	max, maxLoc, locUsed int
	full                 bool
}

func (w *walker) loc() schema.Loc { return locOf(w.prefix, w.stack) }

// cur is the position of the node the walk is at in the trie of the conversion
// errors: 0 when there is no error at or below it.
func (w *walker) cur() uint32 {
	if w.tr == nil {
		return 0
	}
	if n := len(w.stack); n > 0 {
		return w.stack[n-1].tid
	}
	return rootID
}

func (w *walker) push(s seg) {
	if p := w.cur(); p != 0 {
		s.tid = w.tr.find(p, s)
	}
	w.stack = append(w.stack, s)
}

func (w *walker) pop() {
	n := len(w.stack) - 1
	w.stack[n] = seg{} // do not keep the map key the segment held
	w.stack = w.stack[:n]
}

// emit adds errors found at the current position; their own locations are
// relative to it.
func (w *walker) emit(errs []schema.ErrorDetail) {
	for _, e := range errs {
		if w.full {
			return
		}
		if len(w.errs) >= w.max {
			w.full = true
			return
		}
		l := w.loc()
		if w.locUsed+len(l)+len(e.Loc) > w.maxLoc {
			w.full = true
			return
		}
		e.Loc = append(l, e.Loc...)
		w.locUsed += len(e.Loc)
		w.errs = append(w.errs, e)
	}
}

// convAt reports the conversion errors recorded for the current position.
func (w *walker) convAt() bool {
	id := w.cur()
	if id == 0 {
		return false
	}
	errs, ok := w.tr.errs[id]
	if !ok {
		return false
	}
	w.emit(errs)
	return true
}

func (w *walker) message(m *Message, v reflect.Value) {
	if w.full || (!m.deep && w.cur() == 0) {
		return
	}
	before := len(w.errs)
	for _, f := range m.fields {
		if w.full {
			return
		}
		if !f.deep && w.tr == nil {
			continue
		}
		fv, ok := fieldValue(v, f.index, false)
		if !ok {
			continue
		}
		w.push(seg{kind: segName, name: f.name})
		if f.deep || w.cur() != 0 {
			w.field(f, fv)
		}
		w.pop()
	}
	if m.hook && m.typ != nil && len(w.errs) == before {
		w.emit(m.typ.CallHook(v, nil, nil))
	}
}

func (w *walker) field(f *field, fv reflect.Value) {
	if f.required && absent(f.n, fv) {
		w.emit([]schema.ErrorDetail{schema.NewErrorDetail("missing", nil, nil)})
		return
	}
	w.value(f.n, fv)
}

// absent reports a pointer that is nil, an Opt that has no value and a union that
// holds nothing.
func absent(n *node, v reflect.Value) bool {
	switch n.shape {
	case shPtr:
		return v.IsNil()
	case shOpt:
		st, _ := schema.OptStateOf(v)
		return st != schema.OptStateValue && st != schema.OptStateDefault
	}
	if n.k == kUnion {
		i, _, _ := schema.UnionHeld(v)
		return i < 0
	}
	return false
}

// value walks the value v at the current position.
func (w *walker) value(n *node, v reflect.Value) {
	if w.full || w.convAt() {
		return
	}
	iv, ok := unwrapForWalk(n, v)
	if !ok {
		return
	}
	switch n.k {
	case kMsg:
		w.message(n.msg, iv)
		return
	case kList:
		w.list(n, v, iv)
		return
	case kMap:
		w.mapValue(n, v, iv)
		return
	case kUnion:
		w.union(n, v, iv)
		return
	}
	if n.self {
		return
	}
	w.leaf(n, v)
}

// unwrapForWalk looks through a pointer or an Opt. A default (an Opt that holds one)
// is a value for the walk.
func unwrapForWalk(n *node, v reflect.Value) (reflect.Value, bool) {
	switch n.shape {
	case shPtr:
		if v.IsNil() {
			return v, false
		}
		return v.Elem(), true
	case shOpt:
		in, ok := schema.OptInner(v)
		return in, ok
	}
	return v, true
}

// leaf checks a scalar: the constraints, then the Validate method if they passed.
func (w *walker) leaf(n *node, v reflect.Value) {
	if !n.check && !n.hook {
		return
	}
	before := len(w.errs)
	if n.check {
		w.emit(n.typ.CheckValue(v, nil, nil))
	}
	if n.hook && len(w.errs) == before {
		w.emit(n.typ.CallHook(v, nil, nil))
	}
}

func (w *walker) list(n *node, v, iv reflect.Value) {
	before := len(w.errs)
	e := n.elem
	if e.deep || w.cur() != 0 {
		if n.listKind == schema.KindSet {
			for i, k := range sortedKeys(iv) {
				if !w.element(seg{kind: segIdx, idx: i}, e, k) {
					break
				}
			}
		} else {
			for i := 0; i < iv.Len(); i++ {
				if !w.element(seg{kind: segIdx, idx: i}, e, iv.Index(i)) {
					break
				}
			}
		}
	}
	w.container(n, v, before)
}

// element walks one element of a list or map; it returns false once the walk is
// over (the limit on errors).
func (w *walker) element(s seg, e *node, v reflect.Value) bool {
	w.push(s)
	if e.deep || w.cur() != 0 {
		w.value(e, v)
	}
	w.pop()
	return !w.full
}

func (w *walker) mapValue(n *node, v, iv reflect.Value) {
	before := len(w.errs)
	if n.elem.deep || w.cur() != 0 {
		for _, k := range sortedKeys(iv) {
			if !w.element(seg{kind: segKey, kv: k}, n.elem, iv.MapIndex(k)) {
				break
			}
		}
	}
	w.container(n, v, before)
}

func (w *walker) union(n *node, v, iv reflect.Value) {
	before := len(w.errs)
	if i, mv, ok := schema.UnionHeld(iv); ok && i >= 0 {
		mem := &n.members[i]
		w.push(seg{kind: segName, name: mem.name})
		w.value(mem.n, mv)
		w.pop()
	}
	if n.hook && len(w.errs) == before {
		w.emit(n.typ.CallHook(v, nil, nil))
	}
}

// container checks the constraints of a list or a map itself, and its Validate
// method when nothing inside failed.
func (w *walker) container(n *node, v reflect.Value, before int) {
	if n.check {
		w.emit(n.typ.CheckValue(v, nil, nil))
	}
	if n.hook && len(w.errs) == before {
		w.emit(n.typ.CallHook(v, nil, nil))
	}
}
